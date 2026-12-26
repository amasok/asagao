// The service worker's side of what is shown inside Asana's pages (ADR 0015). It alone
// decides what is read: the frames (inline.html) ask for "what belongs to this frame", and
// the address is the one of the tab the message came from. The content script (inline.js) is
// told only where a frame may be, whether there is something to show there, and how high it
// is: no name, no text, no time, not why something failed, not whether it is hidden. Only
// when the user chose the marks of the rows of a list (MARKS, off at first), it is given the
// numbers of the tasks of the project in front that have something local on them, and how
// much each ("marks"): those are written into Asana's page.

import { sender, sendable } from "./compose.js";
import { onHidden, readHidden } from "./hidden.js";
import { checkLocal, checkMine, checkPage, pageURL } from "./lib.js";

const ASANA = "https://app.asana.com";

// PLACES are the places a frame may be at, each with the setting (storage.local) that turns
// it off: it is on unless that is false.
export const PLACES = { task: "inlineTask", project: "inlineProject", side: "inlineSide" };

// EMPTY is the setting (storage.local) that has the detail of a task with nothing local
// show one line, with "write here": on unless it is false.
export const EMPTY = "inlineEmpty";

// MARKS is the setting (storage.local) that has the rows of a list show how much is local
// on their task: off unless it is true, since the count is written into Asana's own page.
export const MARKS = "inlineMarks";
export const MAX_MARKS = 100; // the tasks of one project the content script is given, at most

// ASKED is what asagao is asked for each place, about the address of the tab: the task of
// the address; the project of the address, also when a task is open before its list (so
// that the frame above the list stays as it is); what is local, whatever the address.
const ASKED = {
  task: (url) => ["page", { url }],
  project: (url) => ["page", { url, of: "project" }],
  side: () => ["local"],
  marks: (url) => ["page", { url, of: "project" }], // (the marks of the rows of its list)
};

// about is what the answer for a place of a tab at the address url holds for: the address
// (pageURL), but for the sidebar, which has the same on every page of Asana. null when the
// address is none of Asana's.
const about = (at, url) => (pageURL(url) === null ? null : at === "side" ? "" : pageURL(url));

// listOf is what the marks of the rows of a list hold for: the project the address url of
// a tab names, whatever of it is open (its list, or a task before the list). null when it
// is none of Asana's, or names no project: there is nothing to mark then.
const listOf = (url) => /^(https:\/\/app\.asana\.com\/(?:[^/]+\/)*?project\/[0-9]+)(?:\/|$)/.exec(pageURL(url) ?? "")?.[1] ?? null;

export const PER_MINUTE = 60; // asagao is started that often for one place, at most
export const KEEP = 3000; // what was read for "ready" is that long the answer to the frame's first "read"
export const MAX_HEIGHT = 640;

// PASSING are the failures that may be over in a moment (the store is locked, no answer in
// time): "ready" reads again after each of AGAIN, since the content script, which is told
// only "no", asks no more for a minute. Any other (no asagao, no store) stays as it is.
const PASSING = ["busy", "timeout"];
export const AGAIN = [1000, 3000, 9000];

const MOVED = Symbol("moved"); // the tab went on meanwhile: nothing was read for it

// from tells who sent a message: "script" for the content script of a page of Asana, "frame"
// for a frame of the extension in such a page, null for anybody else (who is not answered).
// A frame opened as a tab of its own, or in a page that is not Asana's, is nobody.
export function from(chrome, sender) {
  if (sender?.id !== chrome.runtime.id || !sender.tab || !Number.isInteger(sender.tab.id)) return null;
  const own = `chrome-extension://${chrome.runtime.id}`;
  if (sender.frameId === 0) return sender.origin === ASANA ? "script" : null;
  if (!Number.isInteger(sender.frameId) || sender.origin !== own) return null;
  let url;
  try {
    url = new URL(sender.url);
  } catch {
    return null;
  }
  if (url.protocol !== "chrome-extension:" || url.host !== chrome.runtime.id || url.pathname !== "/inline.html") return null;
  return pageURL(sender.tab.url) === null ? null : "frame";
}

// has tells whether data, asagao's answer for the place, has something local to show there:
// something on the task; local tasks placed in the project; local projects. With empty (the
// setting), a task that is on this computer has the line to write a comment from.
export function has(at, data, empty = false) {
  if (at === "side") return (checkLocal(data)?.projects.length ?? 0) > 0;
  const page = checkPage(data);
  if (at === "project") return page?.kind === "project" && page.project.tasksTotal > 0;
  if (at !== "task" || page?.kind !== "task") return false;
  const { subtasksTotal, commentsTotal, pullsTotal, kept, mine } = page.task;
  return subtasksTotal > 0 || commentsTotal > 0 || pullsTotal > 0 || (empty && kept && mine !== null);
}

// marksOf are the marks of the rows of a list, of data, asagao's answer about the project:
// the number of each task something local is on, with how many incomplete local subtasks
// and comments it has. No name, no text, not whether a reply is awaited.
export function marksOf(data) {
  const page = checkPage(data);
  if (page?.kind !== "project") return [];
  return page.project.anchored
    .map((a) => [a.gid, Math.max(a.subtasks - a.subtasksDone, 0) + a.comments])
    .filter(([gid, n]) => /^[0-9]{1,32}$/.test(gid) && n > 0)
    .slice(0, MAX_MARKS);
}

// serve answers the content scripts and the frames. ask(cmd, args) asks asagao once. What it
// counts is in variables: when Chrome stops the service worker, the counting begins anew.
// wrote is called when a frame wrote a comment.
export function serve(chrome, ask, wrote = () => {}) {
  const slots = new Map(); // "tab place" → { url, running, waiting, kept, trying }
  const starts = new Map(); // place → the times asagao was started for it, of the last minute
  const send = sender(chrome, (args) => ask("add_comment", args));

  // empty is the setting EMPTY. When it cannot be read, it is off.
  async function empty() {
    try {
      return (await chrome.storage.local.get(EMPTY))[EMPTY] !== false;
    } catch {
      return false;
    }
  }

  // shown are the places that may have a frame now. When that cannot be read, none.
  async function shown() {
    try {
      if (await readHidden(chrome)) return [];
      const set = await chrome.storage.local.get(Object.values(PLACES));
      return Object.keys(PLACES).filter((at) => set[PLACES[at]] !== false);
    } catch {
      return [];
    }
  }

  // marking is whether the rows of a list may have marks: the setting MARKS, and not while
  // hidden. When that cannot be read, they may not.
  async function marking() {
    try {
      if (await readHidden(chrome)) return false;
      return (await chrome.storage.local.get(MARKS))[MARKS] === true;
    } catch {
      return false;
    }
  }

  function allowed(at) {
    const now = Date.now();
    const times = (starts.get(at) ?? []).filter((t) => Math.abs(now - t) < 60_000); // (a clock set back does not keep it shut)
    const ok = times.length < PER_MINUTE;
    if (ok) times.push(now);
    starts.set(at, times);
    return ok;
  }

  // read asks asagao about url for one place of one tab: { data }, { busy } when it was
  // asked too often, or { error } with the kind of the failure. It does not throw.
  async function read(at, url) {
    if (url === null || !allowed(at)) return { busy: true };
    try {
      return { data: await ask(...ASKED[at](url)) };
    } catch (e) {
      return { error: typeof e?.code === "string" ? e.code : "internal" };
    }
  }

  // pageOf is what asagao has about url, for one place of one tab. Those who ask about the
  // same address while it is read share one answer. One is read at a time: while it is, only
  // the last other address waits, and those before it get MOVED. asked is the address
  // asagao is given, where the answer holds for more than that one (the marks: for all of
  // a project).
  function pageOf(tab, at, url, asked = url) {
    const slot = slotOf(tab, at);
    if (slot.running && slot.url === url) return slot.running;
    if (!slot.running) return run(slot, at, url, asked);
    if (slot.waiting?.url === url) return slot.waiting.answer;
    slot.waiting?.give(MOVED);
    const waiting = { url, asked };
    waiting.answer = new Promise((resolve) => (waiting.give = resolve));
    slot.waiting = waiting;
    return waiting.answer;
  }

  function slotOf(tab, at) {
    const key = `${tab} ${at}`;
    if (!slots.has(key)) slots.set(key, {});
    return slots.get(key);
  }

  // kept takes what "ready" just read about url, which made the content script put the
  // frame: the frame's first "read" has it without starting asagao again. It is given once,
  // and for a short time only, so that nothing older than the frame is shown.
  function kept(tab, at, url) {
    const slot = slotOf(tab, at);
    const k = slot.kept;
    slot.kept = null;
    return k && k.url === url && Math.abs(Date.now() - k.at) < KEEP ? k.got : null;
  }

  function run(slot, at, url, asked = url) {
    slot.url = url;
    slot.kept = null;
    const running = read(at, asked);
    slot.running = running;
    running.then((got) => {
      slot.running = null;
      const next = slot.waiting;
      slot.waiting = null;
      if (next) run(slot, at, next.url, next.asked).then(next.give);
    });
    return running;
  }

  // still tells whether tab still shows url, at a place that may still have a frame.
  async function still(tab, at, url) {
    if (!(await shown()).includes(at)) return "off";
    try {
      return about(at, (await chrome.tabs.get(tab)).url) === url ? "same" : "moved";
    } catch {
      return "moved";
    }
  }

  // patient is pageOf for "ready", read again a few times while it fails with one of PASSING
  // and the tab stays there. Those who ask about the same address meanwhile share it.
  function patient(tab, at, url) {
    const slot = slotOf(tab, at);
    if (slot.trying?.url === url) return slot.trying.got;
    const trying = { url };
    slot.trying = trying;
    trying.got = (async () => {
      for (const wait of AGAIN) {
        const got = await pageOf(tab, at, url);
        if (!PASSING.includes(got.error)) return got;
        await new Promise((resolve) => setTimeout(resolve, wait));
        if ((await still(tab, at, url)) !== "same") return got;
      }
      return pageOf(tab, at, url);
    })().finally(() => {
      if (slot.trying === trying) slot.trying = null;
    });
    return trying.got;
  }

  const answers = {
    script: {
      // inline: where a frame may be.
      async inline() {
        return { show: await shown(), marks: await marking() };
      },
      // marks: how much is local on the tasks of the project of the tab's page, for the rows
      // of its list. Without the setting asagao is not asked, and nothing is said; nor is
      // why there is nothing. The answer is the project's: it holds while the tab stays
      // in that project, whichever task is opened meanwhile.
      async marks(_m, sender) {
        const list = listOf(sender.tab.url);
        if (list === null || !(await marking())) return {};
        const got = await pageOf(sender.tab.id, "marks", list, pageURL(sender.tab.url));
        if (got === MOVED || got.data === undefined || !(await marking())) return {};
        try {
          if (listOf((await chrome.tabs.get(sender.tab.id)).url) !== list) return {};
        } catch {
          return {};
        }
        return { marks: marksOf(got.data) };
      },
      // ready: whether there is something to show at the place, on the page of the tab.
      async ready(m, sender) {
        if (typeof m.at !== "string" || !Object.hasOwn(PLACES, m.at)) return { put: false };
        const url = about(m.at, sender.tab.url);
        if (url === null || !(await shown()).includes(m.at)) return { put: false };
        const got = await patient(sender.tab.id, m.at, url);
        if (got === MOVED || got.data === undefined || (await still(sender.tab.id, m.at, url)) !== "same") return { put: false };
        const put = has(m.at, got.data, m.at === "task" && (await empty()));
        if (put) slotOf(sender.tab.id, m.at).kept = { url, got, at: Date.now() };
        return { put };
      },
      // placed: where the content script could put a frame. Only the names are kept.
      async placed(m, sender) {
        const at = Array.isArray(m.at) ? Object.keys(PLACES).filter((p) => m.at.includes(p)) : [];
        await chrome.storage.session.set({ [`placed:${sender.tab.id}`]: at });
      },
    },
    frame: {
      // read: what there is for the frame's place, on the page of its tab (page), or what is
      // local for the sidebar (local). The frame names no address, and one it names is not
      // read.
      async read(m, sender) {
        if (typeof m.at !== "string" || !Object.hasOwn(PLACES, m.at)) return undefined;
        const { id: tabId, windowId } = sender.tab;
        const where = { tabId, windowId };
        const url = about(m.at, sender.tab.url);
        if (!(await shown()).includes(m.at)) return { off: true, ...where };
        const got = kept(tabId, m.at, url) ?? (await pageOf(tabId, m.at, url));
        if (got === MOVED) return { moved: true, ...where };
        const now = await still(tabId, m.at, url);
        if (now === "off") return { off: true, ...where };
        if (now === "moved") return { moved: true, ...where };
        if (got.busy) return { busy: true, ...where };
        if (got.error) return { error: got.error, ...where };
        if (m.at === "task") where.empty = await empty();
        return { [m.at === "side" ? "local" : "page"]: got.data, ...where };
      },
      // add: writes a local comment on the task the frame showed (gid), which is to be the
      // one of its tab still: the address is the tab's, and asagao compares the two. The
      // answer is what sender's send gives: no text, and of a failure only its kind.
      async add(m, sender) {
        if (typeof m.gid !== "string" || !/^[0-9]{1,32}$/.test(m.gid) || !sendable(m.text) || checkMine(m.mine) === null) return { error: "bad_request" };
        if (!(await shown()).includes("task")) return { error: "off" };
        // (the address is read each time it is sent: what was for the page before is refused)
        const url = async () => pageURL((await chrome.tabs.get(sender.tab.id)).url);
        const result = await send({ url, gid: m.gid, text: m.text, mine: checkMine(m.mine) });
        if (result.ok) wrote();
        return result;
      },
      // size: how high the frame is, for the content script to make it so.
      async size(m, sender) {
        if (typeof m.at !== "string" || !Object.hasOwn(PLACES, m.at) || !Number.isInteger(m.height) || m.height < 0 || m.height > MAX_HEIGHT) return;
        await chrome.tabs.sendMessage(sender.tab.id, { type: "size", at: m.at, height: m.height }, { frameId: 0 });
      },
    },
  };

  chrome.runtime.onMessage.addListener((m, sender, answer) => {
    const who = from(chrome, sender);
    const f = who && typeof m?.type === "string" && Object.hasOwn(answers[who], m.type) ? answers[who][m.type] : null;
    if (!f) return undefined; // (nobody, or nothing they may ask: not answered)
    f(m, sender).then(answer, () => answer(undefined));
    return true;
  });

  // tell says to the content scripts of the open pages of Asana where a frame may be: they
  // take away the others, and ask anew whether there is something to show; and whether the
  // rows of a list may have marks. Only to the page itself (frame 0): else the frames in it
  // would hear it too.
  async function tell(hidden = false) {
    try {
      const say = { type: "inline", show: hidden ? [] : await shown(), marks: hidden ? false : await marking() };
      const tabs = await chrome.tabs.query({ url: `${ASANA}/*` });
      for (const tab of tabs) chrome.tabs.sendMessage(tab.id, say, { frameId: 0 }).catch(() => {}); // (no script there)
    } catch {
      // (the frames clear themselves too)
    }
  }

  // Hidden: the frames are taken out of the pages, whatever the storage says by now.
  onHidden(chrome, (hidden) => tell(hidden));
  chrome.storage.onChanged.addListener((changes, area) => {
    // a setting changed, or (a panel says) something local did
    if (area === "local" ? [...Object.values(PLACES), EMPTY, MARKS].some((k) => changes[k]) : area === "session" && changes.rev) tell();
  });
  chrome.tabs.onRemoved.addListener((tab) => {
    for (const key of [...slots.keys()]) if (key.startsWith(`${tab} `)) slots.delete(key);
    chrome.storage.session.remove(`placed:${tab}`).catch(() => {});
  });
}

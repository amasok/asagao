// The side panel: what this computer has about the page the user looks at (design-panel.md).

import { BUILD } from "./build.js";
import { onHidden, readHidden, writeHidden } from "./hidden.js";
import { HostError, PROTOCOL, connect } from "./host.js";
import { GUIDES, checkPage, connection, language, pageURL, screenOf, taskURL } from "./lib.js";
import { makeViews } from "./views.js";

export const POLL = 2000; // between two looks at whether something changed
export const RETRY = 10_000; // while the panel says what to do for asagao to answer
export const REREAD = 60_000; // after that long the page is read again: a poll does not tell of pull requests
export const SLOW = 300; // what is shown stays that long while another page is read

export const PULL_TIMEOUT = 80_000; // longer than the host takes to get a task: 60 and 10 seconds, and some
export const PULL_SLOW = 3000; // after that long, a window may wait for the user

// After these, asagao is started anew once before anything is said of it: an asagao that ran
// on over an upgrade answers so, and the one installed now may do.
const START_ANEW = ["unreachable", "timeout", "new_store", "old_store"];

const DROPPED = Symbol("dropped"); // thrown for an answer nobody waits for any more

export function start(document, chrome) {
  const lang = language(chrome.i18n.getUILanguage());
  const t = (key, ...args) => chrome.i18n.getMessage(key, args.map(String));
  const [hideButton, status, notice, main, foot] = ["hide", "status", "notice", "main", "foot"].map((id) => document.getElementById(id));
  const views = makeViews(document, { t, lang, act: { again, reload: () => chrome.runtime.reload(), show, back: again, copy, openTask, pull } });

  document.documentElement.lang = lang;
  hideButton.append(views.icon("hide"), t("hide"));
  hideButton.addEventListener("click", hideAll);

  // ---- Hidden or not. Until it is known, only the name of the panel is there.

  let hidden; // undefined until it was read
  let hides = 0; // how many times it was hidden, so that what began before one ends there
  let presses = 0; // of "Hide" and "Show again" in this panel
  let writing = 0; // how many times "hidden" is being written
  let unsaved = false; // it could not be written: only this panel, and those it told, know
  let showFailed = false;

  onHidden(chrome, (now, { unsaved: u = false }) => (now ? hide(u) : recheck()));
  recheck();

  // recheck reads whether it is hidden, rather than trust the news of it: that may be of
  // before the user hid it here.
  async function recheck() {
    if (writing > 0 || unsaved) return;
    const mine = hides;
    const now = await readHidden(chrome);
    if (mine !== hides || writing > 0) return;
    if (!now) reveal();
    else if (hidden !== true) hide(); // (else a "Show again" under way would be dropped)
  }

  // hide takes everything away at once: what is shown, what was read, what is waited for.
  function hide(notSaved = false) {
    hides++;
    if (hidden !== true) {
      main.replaceChildren();
      put(notice, []);
      put(foot, []);
      status.textContent = "";
      hideButton.hidden = true;
      drawn = "";
      hidden = true;
    }
    stop();
    unsaved ||= notSaved;
    draw();
  }

  async function hideAll() {
    hide();
    const mine = ++presses;
    const tell = (m) => chrome.runtime.sendMessage({ type: "hide", ...m }).catch(() => {}); // (nobody else is open)
    tell({});
    writing++;
    const written = await writeHidden(chrome, true, () => mine === presses);
    writing--;
    if (written || mine !== presses) return;
    hide(true);
    tell({ unsaved: true });
  }

  async function show() {
    const before = hides;
    const mine = ++presses;
    const written = await writeHidden(chrome, false, () => mine === presses);
    if (mine !== presses || before !== hides) return; // hidden again meanwhile
    if (written) {
      reveal();
    } else {
      showFailed = true;
      draw();
    }
  }

  function reveal() {
    unsaved = showFailed = false;
    if (hidden === false) return;
    hidden = false;
    hideButton.hidden = false;
    begin();
  }

  // ---- asagao

  let epoch; // of the present run of all below: what began in another is dropped
  let conn; // the running asagao, null when none is
  let timer;
  let ticking; // a tick is under way
  let connecting; // the user asked to connect again

  let hello; // the last answer to hello, null before the first
  let helloConn; // who gave it
  let trouble; // the error whose guide is shown, else null
  let lastError; // of the last reading, null when it worked
  let oldWorker; // Chrome still runs an earlier service worker

  let target; // the address of the page in front, null when it is none of Asana's, undefined before it is known
  let looks = 0;
  let answer; // what is known of page shownFor, null when nothing is
  let shownFor;
  let loads = 0;
  let slow;
  let stale; // the page is to be read again
  let readAt; // when it was read last
  let rev;
  let turn;
  let drawn = ""; // what main shows, as a string to compare
  let drawnOf; // the gid of the task or project it shows

  let pulling = null; // the task being got from Asana: { gid, conn, timer, slow }
  let pullFailed = null; // the last one that could not be: { gid, error }

  // stop forgets everything, and ends asagao.
  function stop() {
    epoch = (epoch ?? 0) + 1;
    loads++;
    looks++;
    drop(conn);
    endPull(pulling);
    pulling = pullFailed = null;
    clearTimeout(timer);
    clearTimeout(slow);
    ticking = connecting = oldWorker = false;
    hello = helloConn = trouble = lastError = answer = null;
    target = shownFor = rev = turn = undefined;
    stale = true;
    readAt = 0;
  }

  function begin() {
    stop();
    slow = setTimeout(draw, SLOW);
    look();
    tick();
    chrome.runtime
      .sendMessage({ type: "build" })
      .then((build) => {
        if (hidden !== false || typeof build !== "string" || build === BUILD) return;
        oldWorker = true;
        draw();
      })
      .catch(() => {}); // (no service worker answered)
  }

  const working = () => hidden === false && document.visibilityState === "visible";

  function link() {
    if (!conn) {
      const c = connect(chrome, {
        lang,
        onClose() {
          if (conn === c) conn = null;
        },
      });
      conn = c;
    }
    return conn;
  }

  function drop(c) {
    if (!c) return;
    if (conn === c) conn = null;
    c.close();
  }

  // ask sends one command. An asagao that ended, hangs, or does not fit the store is started
  // anew once, unless once is given.
  async function ask(cmd, args, { once = false } = {}) {
    const mine = epoch;
    for (let last = once; ; last = true) {
      const c = link();
      try {
        const data = await c.send(cmd, args);
        if (mine !== epoch) throw DROPPED;
        return data;
      } catch (e) {
        if (mine !== epoch) throw DROPPED;
        const anew = START_ANEW.includes(e.code);
        if (anew) drop(c);
        if (last || !anew) throw e;
      }
    }
  }

  async function sayHello(how) {
    hello = (await ask("hello", undefined, how)) ?? {};
    helloConn = conn;
    if (!hello.last_sync) throw new HostError("no_store"); // there is a store, never synced
  }

  // tick looks whether something changed, and reads the page again if so. One is under way
  // at a time, and the next is set when it ends.
  async function tick() {
    clearTimeout(timer);
    if (!working() || ticking) return;
    ticking = true;
    const mine = epoch;
    look(); // (its events tell of a move; this is for one they did not)
    try {
      let greeted = false;
      if (trouble) {
        drop(conn);
        await sayHello({ once: true });
        greeted = true;
      } else if (!hello) {
        await sayHello();
        greeted = true;
      }
      const now = await ask("poll");
      const nowTurn = JSON.stringify(now?.turn);
      if (greeted || stale || lastError || now?.rev !== rev || nowTurn !== turn || conn !== helloConn || Math.abs(Date.now() - readAt) >= REREAD) {
        if (!greeted) await sayHello();
        trouble = null;
        await load();
        if (mine !== epoch) return;
      }
      rev = now?.rev;
      turn = nowTurn;
      connecting = false;
      draw();
    } catch (e) {
      if (mine === epoch) failed(e);
    } finally {
      if (mine === epoch) {
        ticking = false;
        if (working()) timer = setTimeout(tick, trouble ? RETRY : POLL);
      }
    }
  }

  // load reads the page in front. Of two under way only the last says anything.
  async function load() {
    if (target === undefined) return; // look calls it
    const mine = ++loads;
    const at = target;
    stale = true;
    clearTimeout(slow);
    if (at !== shownFor) {
      slow = setTimeout(() => {
        answer = null;
        draw();
      }, SLOW);
    }
    try {
      const page = at === null ? { kind: "none" } : checkPage(await ask("page", { url: at }));
      if (mine !== loads) return;
      if (!page) throw new HostError("bad_answer");
      answer = page;
      shownFor = at;
      stale = false;
      readAt = Date.now();
      lastError = null;
      clearTimeout(slow);
      draw();
    } catch (e) {
      if (mine !== loads) return;
      clearTimeout(slow);
      throw e;
    }
  }

  function failed(e) {
    if (e === DROPPED) return;
    const error = { code: e.code ?? "internal", supported: e.supported, known: PROTOCOL };
    connecting = false;
    lastError = error;
    if (GUIDES.includes(connection({ error }).state)) {
      trouble = error;
      loads++; // (a page still being read is not to take the guide's place)
      clearTimeout(slow);
      answer = null;
      shownFor = undefined;
    } else if (shownFor !== target) {
      answer = null; // it is of another page
    }
    draw();
  }

  // look sees which page is in front, and reads it when it is another.
  async function look() {
    const mine = ++looks;
    let tab;
    try {
      [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    } catch {
      // (as no page of Asana)
    }
    if (mine !== looks || hidden !== false) return;
    const next = pageURL(tab?.url);
    if (next === target) return;
    target = next;
    stale = true;
    if (!hello || trouble) return; // tick reads it
    if (!working()) {
      loads++;
      answer = null;
      draw();
      return;
    }
    const run = epoch;
    try {
      await load();
    } catch (e) {
      if (run === epoch) failed(e);
    }
  }

  function again() {
    // (what is shown stays until there is an answer)
    epoch++;
    loads++;
    drop(conn);
    ticking = false;
    stale = connecting = true;
    draw();
    tick();
  }

  // ---- Getting a task from Asana

  // pull gets task gid into asagao (pull_task). Only the user's press of its button calls it:
  // nothing here does by itself, not even after a failure (design-pull.md 10.1). It has an
  // asagao of its own, which ends with it: when the panel is hidden, the getting stops.
  async function pull(gid, event) {
    if (event?.isTrusted !== true || hidden !== false || pulling) return;
    const mine = { gid, slow: false };
    pulling = mine;
    pullFailed = null;
    let error = null;
    try {
      mine.timer = setTimeout(() => {
        mine.slow = true;
        draw();
      }, PULL_SLOW);
      mine.conn = connect(chrome, { lang, timeout: PULL_TIMEOUT });
      draw();
      await mine.conn.send("pull_task", { gid });
    } catch (e) {
      error = { code: e.code ?? "internal", supported: e.supported, known: PROTOCOL };
    }
    endPull(mine);
    if (pulling !== mine) return; // hidden meanwhile
    if (!error) {
      stale = true;
      if (!trouble && answer?.task?.gid === gid) {
        const run = epoch;
        try {
          await load();
        } catch (e) {
          if (run === epoch) failed(e);
        }
        if (pulling !== mine) return;
      }
    }
    pulling = null;
    if (error) pullFailed = { gid, error };
    draw();
  }

  function endPull(p) {
    clearTimeout(p?.timer);
    p?.conn?.close();
  }

  // pullOf is how getting task gid goes, for the views.
  function pullOf(gid) {
    if (pulling) return pulling.gid === gid ? { busy: "here", slow: pulling.slow } : { busy: "elsewhere" };
    return pullFailed?.gid === gid ? { error: pullFailed.error } : {};
  }

  chrome.tabs.onActivated.addListener(seen);
  chrome.tabs.onUpdated.addListener((_id, change) => {
    if (change.url !== undefined || change.status !== undefined) seen();
  });
  chrome.windows.onFocusChanged.addListener(seen);
  document.addEventListener("visibilitychange", () => {
    if (!working()) return clearTimeout(timer);
    views.retime(document);
    look();
    tick();
  });
  function seen() {
    if (hidden === false) look();
  }

  // ---- What is shown

  function draw() {
    if (hidden === undefined) return;
    const state = screenOf({
      hidden,
      error: trouble ?? (answer ? null : lastError),
      synced: !hello || Boolean(hello.last_sync),
      page: answer,
    });
    const pull = !hidden && answer?.task ? pullOf(answer.task.gid) : {};
    const now = JSON.stringify([state, answer, unsaved, showFailed, pull]);
    if (now !== drawn) {
      const gid = answer?.[answer.kind]?.gid;
      const top = gid === drawnOf ? main.scrollTop : 0; // (the same page, read again, stays in its place)
      main.replaceChildren(...views.view(state, { page: answer, unsaved, showFailed, pull }));
      main.scrollTop = top;
      drawn = now;
      drawnOf = gid;
    }
    if (hidden) return;
    const guide = GUIDES.includes(state);
    status.textContent = connecting ? t("connectingShort") : hello && !lastError ? t("connectedShort") : "";
    put(notice, guide ? [] : views.notices({
      failed: Boolean(lastError && answer),
      files: Boolean(hello && connection({ hello, build: BUILD }).reload),
      reload: oldWorker,
    }));
    put(foot, answer && answer.kind !== "none" && hello?.last_sync ? views.foot(hello.last_sync) : []);
    views.retime(document);
  }

  // put puts children in e, unless it has the same already (they are read out when put).
  function put(e, children) {
    const text = children.map((c) => (typeof c === "string" ? c : (c.dataset.at ?? c.textContent))).join("\n");
    if (e.dataset.shown === text) return;
    e.dataset.shown = text;
    e.replaceChildren(...children);
  }

  // ---- What the buttons do

  async function copy(text, button) {
    let done = "copied";
    try {
      await document.defaultView.navigator.clipboard.writeText(text);
    } catch {
      done = "copyFailed";
    }
    button.textContent = t(done);
    setTimeout(() => (button.textContent = t("copy")), 2000);
  }

  // openTask moves the page in front to the task, if it still is the page the task was
  // listed for.
  async function openTask(gid) {
    const url = taskURL(gid);
    const from = shownFor;
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (!url || !tab || hidden !== false || pageURL(tab.url) !== from) return;
    await chrome.tabs.update(tab.id, { url });
  }
}

if (globalThis.document) start(globalThis.document, globalThis.chrome);

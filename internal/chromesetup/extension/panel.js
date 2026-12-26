// The side panel: what this computer has about the page the user looks at (design-panel.md).

import { BUILD } from "./build.js";
import { drafts, keepIn, makeComposer, sender } from "./compose.js";
import { onHidden, readHidden, writeHidden } from "./hidden.js";
import { HostError, PROTOCOL, connect } from "./host.js";
import {
  GUIDES,
  checkAnswer,
  checkLocal,
  checkPage,
  checkProject,
  checkQueue,
  checkTask,
  checkTurn,
  connection,
  isLocal,
  language,
  listed,
  pageURL,
  screenOf,
  showsTask,
  tally,
  taskURL,
  turnList,
} from "./lib.js";
import { onTurn, readMarks, readTurn, saveTurn, writeMark } from "./turn.js";
import { makeViews } from "./views.js";

export const POLL = 2000; // between two looks at whether something changed
export const RETRY = 10_000; // while the panel says what to do for asagao to answer
export const REREAD = 60_000; // after that long the page is read again: a poll does not tell of pull requests
export const SLOW = 300; // what is shown stays that long while another page is read

export const PULL_TIMEOUT = 80_000; // longer than the host takes to get a task: 60 and 10 seconds, and some
export const PULL_SLOW = 3000; // after that long, a window may wait for the user

export const GOTO_FRESH = 10_000; // where a frame inside Asana's page said to go is followed that long
// INSIDE are the places inside Asana's page the panel says something of, each with its setting.
const INSIDE = { task: "inlineTask", project: "inlineProject" };
export const INSIDE_WAIT = 5000; // a page of Asana has that long to say where its frame is

// After these, asagao is started anew once before anything is said of it: an asagao that ran
// on over an upgrade answers so, and the one installed now may do.
const START_ANEW = ["unreachable", "timeout", "new_store", "old_store"];

const DROPPED = Symbol("dropped"); // thrown for an answer nobody waits for any more

export function start(document, chrome) {
  const lang = language(chrome.i18n.getUILanguage());
  const t = (key, ...args) => chrome.i18n.getMessage(key, args.map(String));
  const [hideButton, status, tabs, notice, main, foot] = ["hide", "status", "tabs", "notice", "main", "foot"].map((id) => document.getElementById(id));
  const act = { again, reload: () => chrome.runtime.reload(), show, back, copy, openTask, openLocal, openReply, moveTo, readAnswer, choose, unfold, go, pull, inlineOff };
  const views = makeViews(document, { t, lang, act });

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
  recheck().then(follow);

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
      put(tabs, []);
      tabs.hidden = true;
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

  let tab; // the one in front: "page", "local" or "turn"
  let over; // what was opened over it, the last in front: { kind: "desk", gid } or { kind: "answer", id, end }, with top, how far what is below was scrolled
  let chosen; // the gid of the local project whose tasks are listed, undefined for the first
  let unfolded; // the answers read before are listed
  let wanted; // the user pressed "write" in the frame inside a page: { url (of the page), at }, until the box is shown
  let moved; // the user went to another screen, which is not drawn yet: { top }

  let target; // the address of the page in front, null when it is none of Asana's, undefined before it is known
  let looks = 0;
  let answer; // what is known of screen shownFor, null when nothing is
  let shownFor;
  let shownOver; // it was opened over a tab
  let loads = 0;
  let slow;
  let stale; // the screen is to be read again
  let readAt; // when it was read last
  let rev;
  let polled; // the turn asagao gave last, as JSON
  let drawn = ""; // what main shows, as a string to compare
  let drawnOf; // the gid of the task or project it shows, or the screen

  let turn; // what awaits the user, by the storage: null when it is not known
  let marks; // the answers read here or in another window
  let counts = 0;
  let marking; // the answer whose mark was tried last: { key, failed }

  let front; // the tab in front: { id, done (it is loaded) }, null when there is none
  let inside; // what its page says of the frames in it: { id, places (null: it said nothing), on (the setting) }
  let lack; // since when a frame is missed in it: { of, at }
  let lackTimer;
  let revTold; // the rev the frames were told last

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
    clearTimeout(lackTimer);
    ticking = connecting = oldWorker = false;
    hello = helloConn = trouble = lastError = answer = turn = marking = moved = wanted = front = inside = lack = null;
    target = shownFor = rev = polled = chosen = revTold = undefined;
    tab = "page";
    over = [];
    unfolded = false;
    marks = {};
    counts++;
    stale = true;
    readAt = 0;
  }

  function begin() {
    stop();
    slow = setTimeout(draw, SLOW);
    recount();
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
    if (hidden !== false) throw DROPPED;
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
      const given = checkTurn(now?.turn);
      const nowTurn = JSON.stringify(given);
      const anew = greeted || stale || lastError || now?.rev !== rev || nowTurn !== polled || conn !== helloConn || Math.abs(Date.now() - readAt) >= REREAD;
      if (given) {
        polled = nowTurn;
        // (the list and the counts are to change together: the list brings its own turn)
        if (!anew || here().kind !== "turn") count(given);
      }
      if (anew) {
        if (!greeted) await sayHello();
        trouble = null;
        await load();
        if (mine !== epoch) return;
      }
      rev = now?.rev;
      tellRev(rev);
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

  // here is the screen in front; key tells it from any other.
  function here() {
    const { kind, gid, id } = over.at(-1) ?? { kind: tab };
    const of = kind === "page" ? target : (gid ?? id ?? "");
    return { kind, gid, id, key: `${kind} ${of}` };
  }

  // load reads the screen in front. Of two under way only the last says anything.
  async function load() {
    const { key: at, ...screen } = here();
    if (screen.kind === "page" && target === undefined) return; // look calls it
    const mine = ++loads;
    stale = true;
    clearTimeout(slow);
    if (at !== shownFor) {
      slow = setTimeout(() => {
        answer = null;
        draw();
      }, SLOW);
    }
    try {
      const page = await read(screen, () => {
        if (mine !== loads) throw DROPPED;
      });
      if (mine !== loads) return;
      if (!page) throw new HostError("bad_answer");
      answer = page;
      shownFor = at;
      shownOver = over.length > 0;
      if (page.kind === "turn") count(page.turn);
      stale = lacking();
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

  // read is what asagao has for a screen, checked; null when it answers something else. still
  // throws when the screen is no longer waited for.
  async function read({ kind, gid, id }, still) {
    switch (kind) {
      case "page":
        return target === null ? { kind: "none" } : checkPage(await ask("page", { url: target }));
      case "local":
        return readLocal(still);
      case "turn":
        return readQueue(still);
    }
    try {
      if (kind === "desk") return checkTask(await ask("task", { gid }));
      const found = checkAnswer(await ask("answer", { id }));
      return found && { kind: "answer", answer: found };
    } catch (e) {
      if (e.code !== "not_found") throw e;
      return { kind: kind === "desk" ? "not_found" : "gone" };
    }
  }

  async function readLocal(still) {
    const local = checkLocal(await ask("local"));
    if (!local) return null;
    still();
    const gid = (local.projects.find((p) => p.gid === chosen) ?? local.projects[0])?.gid;
    let project = null;
    if (isLocal(gid)) {
      try {
        project = checkProject(await ask("project", { gid }));
        if (!project) return null;
      } catch (e) {
        if (e.code !== "not_found") throw e; // (deleted since)
      }
    }
    return { kind: "local", ...local, project };
  }

  // readQueue asks for the answers of the last turn, and once more when the turn that comes
  // with them has others.
  async function readQueue(still) {
    let now = checkTurn(JSON.parse(polled ?? "null")) ?? turn;
    let queue = null;
    for (let i = 0; i < 2; i++) {
      const made = await readMarks(chrome);
      still();
      marks = made;
      const ids = now ? listed(now, marks, unfolded).map((a) => a.id) : [];
      if (queue && ids.every((id) => queue.answers.some((a) => a.id === id))) break;
      queue = checkQueue(await ask("queue", { answers: ids }));
      if (!queue) return null;
      still();
      now = queue.turn;
    }
    return { kind: "turn", ...queue };
  }

  // lacking is whether the list has an answer whose name is not here yet.
  function lacking() {
    if (answer?.kind !== "turn") return false;
    const { items, reads } = turnList(answer, marks, unfolded);
    return [...items, ...reads].some((x) => x.loading);
  }

  // ---- What awaits the user: the counts, and the answers read

  onTurn(chrome, recount);

  // count is told each turn asagao gives.
  function count(given) {
    turn = given;
    saveTurn(chrome, given).catch(() => {}); // (the other windows learn of it by a poll of their own)
  }

  // recount reads anew what all windows share.
  async function recount() {
    if (hidden !== false) return;
    const mine = ++counts;
    try {
      const [now, made] = await Promise.all([readTurn(chrome), readMarks(chrome)]);
      if (mine !== counts) return;
      // (the service worker takes it away when it cannot reach asagao: this panel may)
      if (now || !polled || trouble) turn = now;
      marks = made;
    } catch {
      return; // (what is known stays)
    }
    stale ||= lacking();
    if (answer || lastError) draw(); // (else what is read draws)
  }

  // mark marks the answer in front as read, once it is seen: the counts go by the mark, so
  // that they stay when it cannot be written.
  async function mark() {
    const { kind, id, key } = here();
    if (kind !== "answer" || shownFor !== key || !answer || trouble || !working() || marking?.key === key) return;
    const mine = { key, failed: false };
    marking = mine;
    const end = answer.answer?.end ?? over.at(-1).end; // (gone, it is as the list said)
    if (marks[id]?.end === end) return;
    try {
      await writeMark(chrome, id, end);
    } catch {
      if (marking !== mine) return;
      mine.failed = true;
      draw();
    }
  }

  // ---- Going from screen to screen

  // enter shows the screen in front now, which the user went to; top is how far down.
  function enter(top = 0) {
    moved = { top };
    wanted = null;
    marking = lastError = null; // (they were of the screen before)
    loads++; // (what was being read is not waited for)
    clearTimeout(slow);
    draw();
    if (hello && !trouble) loadNow();
  }

  async function loadNow() {
    const run = epoch;
    try {
      await load();
    } catch (e) {
      if (run === epoch) failed(e);
    }
  }

  function go(to) {
    if (hidden !== false || (tab === to && over.length === 0)) return;
    tab = to;
    over = [];
    enter();
  }

  function cover(screen) {
    if (hidden !== false) return;
    const { kind, gid, id } = here();
    if (kind === screen.kind && gid === screen.gid && id === screen.id) return; // (pressed twice)
    over.push({ ...screen, top: main.scrollTop });
    enter();
  }

  function back() {
    if (hidden !== false || over.length === 0) return;
    enter(over.pop().top);
  }

  function openLocal(gid) {
    if (isLocal(gid)) cover({ kind: "desk", gid });
  }

  function readAnswer({ id, end }) {
    cover({ kind: "answer", id, end });
  }

  // choose lists the tasks of another local project.
  function choose(gid) {
    if (hidden !== false) return;
    chosen = gid;
    if (hello && !trouble) loadNow();
  }

  function unfold() {
    if (hidden !== false) return;
    unfolded = !unfolded;
    draw();
    if (unfolded && hello && !trouble) loadNow();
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
    } else if (shownFor !== here().key) {
      answer = null; // it is of another screen
    }
    draw();
  }

  // look sees which page is in front, and reads it when it is another.
  async function look() {
    const mine = ++looks;
    let seen;
    try {
      [seen] = await chrome.tabs.query({ active: true, currentWindow: true });
    } catch {
      // (as no page of Asana)
    }
    if (mine !== looks || hidden !== false) return;
    front = Number.isInteger(seen?.id) ? { id: seen.id, done: seen.status === "complete" } : null;
    seeInside();
    const next = pageURL(seen?.pendingUrl || seen?.url);
    if (next === target) return;
    target = next;
    if (wanted?.url !== next) wanted = null; // (it was for the page before)
    if (tab !== "page") return; // (it is read when the user goes there)
    if (over.length > 0) {
      over = [];
      moved = null;
    }
    stale = true;
    if (!hello || trouble) return; // tick reads it
    if (!working()) {
      loads++;
      answer = null;
      draw();
      return;
    }
    await loadNow();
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

  // ---- What is inside Asana's page (inline.js and inline.html)

  // tellRev leaves the number of the last change where the frames inside Asana's pages see
  // it (storage.session): they read anew when it is another. It says nothing of what changed.
  function tellRev(r) {
    if (typeof r !== "string" || r === revTold) return;
    revTold = r;
    chrome.storage.session.set({ rev: r }).catch(() => (revTold = undefined));
  }

  // follow goes where a frame inside Asana's page said to, when the user pressed something
  // in it: only what was said for this window, a moment ago. Hidden, nothing is followed.
  async function follow() {
    if (hidden === undefined) return;
    try {
      const { goto } = await chrome.storage.session.get("goto");
      if (goto === null || typeof goto !== "object") return;
      const fresh = Math.abs(Date.now() - goto.at) <= GOTO_FRESH;
      if (fresh && (await chrome.windows.getCurrent()).id !== goto.windowId) return; // (for the panel of another window)
      await chrome.storage.session.remove("goto");
      if (!fresh || hidden !== false) return;
      if (goto.kind === "local") {
        // (with the local project that was pressed chosen, when one was)
        if (!isLocal(goto.gid)) return go("local");
        if (tab === "local" && over.length === 0) return choose(goto.gid);
        chosen = goto.gid;
        return go("local");
      }
      go("page");
      if (goto.kind === "desk") openLocal(goto.gid);
      if (goto.kind === "write") await toWrite(goto);
    } catch {
      // (it stays where it is)
    }
  }

  // toWrite has the box to write in opened for the task of the page in front, as soon as it
  // is shown (draw). Which task that is, only the address of the tab tells; from is the
  // address of the page the button was on, to compare. When the tab went on since, or the
  // user goes elsewhere in the panel, no box is opened.
  async function toWrite({ at, url: from }) {
    const run = epoch;
    const [seen] = await chrome.tabs.query({ active: true, currentWindow: true });
    const url = pageURL(seen?.pendingUrl || seen?.url);
    if (run !== epoch || url === null || (from !== undefined && from !== url) || tab !== "page" || over.length > 0) return;
    wanted = { url, at };
    draw();
    look();
  }

  // seeInside reads where the content script of the page in front could put a frame.
  async function seeInside() {
    const of = front;
    if (!of || hidden !== false) return;
    const key = `placed:${of.id}`;
    let now;
    try {
      const [session, local] = await Promise.all([chrome.storage.session.get(key), chrome.storage.local.get(Object.values(INSIDE))]);
      const on = Object.keys(INSIDE).filter((at) => local[INSIDE[at]] !== false);
      now = { id: of.id, places: Array.isArray(session[key]) ? session[key] : null, on };
    } catch {
      return; // (nothing is said of it)
    }
    if (front?.id !== of.id || hidden !== false || JSON.stringify(now) === JSON.stringify(inside)) return;
    inside = now;
    draw();
  }

  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "session" && changes.goto?.newValue) follow();
    if (area === "session" ? Object.keys(changes).some((k) => k.startsWith("placed:")) : area === "local" && Object.values(INSIDE).some((k) => changes[k])) seeInside();
  });

  // insidePlace is the place of the frame the page in front would have for what the panel
  // shows of it, null for none: the detail of a task that has something local, or the list
  // (or the board) of a project that has local tasks placed in it. Other views of a project
  // (a calendar, an overview) have no place for it.
  function insidePlace(state) {
    if (state === "task") return "task";
    return state === "project" && answer?.project?.tasksTotal > 0 && /\/(?:list|board)(?:\/[0-9]+)?$/.test(target ?? "") ? "project" : null;
  }

  // insideNote is what to say of the frame that is not inside the page in front, null for
  // nothing: "reload" when the page said nothing of it (it was open before the extension was
  // loaded), "failed" when it found no place for it. Only where there is something to show
  // (insidePlace), with the setting on, and once the page had its time to say it.
  function insideNote(state) {
    clearTimeout(lackTimer);
    const at = insidePlace(state);
    const told = at && tab === "page" && over.length === 0 && shownFor === here().key && front?.done && inside?.id === front.id && inside.on.includes(at);
    const note = !told ? null : inside.places === null ? "reload" : inside.places.includes(at) ? null : "failed";
    if (!note) {
      lack = null;
      return null;
    }
    const of = `${shownFor} ${JSON.stringify(inside.places)}`; // (what the page says anew has its time again)
    if (lack?.of !== of) lack = { of, at: Date.now() };
    const left = INSIDE_WAIT - Math.abs(Date.now() - lack.at);
    if (left <= 0) return note;
    lackTimer = setTimeout(draw, left);
    return null;
  }

  // inlineOff turns the frame of a place off (the setting of options.html).
  function inlineOff(at) {
    if (Object.hasOwn(INSIDE, at)) chrome.storage.local.set({ [INSIDE[at]]: false }).catch(() => {});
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
        await loadNow();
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

  // ---- Writing a local comment on the task of the page (design-write.md)

  // The box to write in is made once and stays where it is while the rest is drawn anew. A
  // comment goes to an asagao of its own, as pull_task does: one add_comment, and it ends.
  // The address is the one this panel read the task for.
  const send = sender(chrome, async (args) => {
    const c = connect(chrome, { lang });
    try {
      await c.send("add_comment", args);
    } finally {
      c.close();
    }
  });
  const composer = makeComposer(views.composer(), {
    t,
    kept: drafts(chrome),
    send: ({ gid, text, mine }) => send({ url: () => (hidden === false && target ? target : null), gid, text, mine }),
    changed: wrote,
    mac: /mac/i.test(document.defaultView?.navigator?.platform ?? ""),
  });

  // wrote reads the page again, now that its conversation has one more.
  function wrote() {
    if (hidden !== false) return;
    stale = true;
    if (hello && !trouble) loadNow();
  }

  // composing is the task a comment can be written on: the Asana task of the page in front,
  // when it is on this computer and nothing is opened over it.
  function composing(state) {
    if (hidden !== false || tab !== "page" || shownOver || shownFor !== `page ${target}` || !["task", "nothing"].includes(state)) return null;
    const of = answer?.kind === "task" ? answer.task : null;
    return of && of.kept && of.mine ? of : null;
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
    const about = { page: answer, unsaved, showFailed };
    const writable = composing(state);
    if (writable) about.compose = true;
    if (!hidden) {
      about.back = answer ? shownOver : over.length > 0;
      if (answer?.task) about.pull = pullOf(answer.task.gid);
      if (answer?.kind === "turn") Object.assign(about, { list: turnList(answer, marks, unfolded), unfolded, where: hello?.approval });
    }
    const now = JSON.stringify([state, about]);
    if (now !== drawn) {
      const of = answer?.task?.gid ?? answer?.project?.gid ?? shownFor;
      // (the same page, read again, stays in its place)
      const top = of === drawnOf || answer?.kind === "local" ? main.scrollTop : 0;
      const held = focused();
      keepIn(main, composer.node, views.view(state, about));
      main.scrollTop = top;
      refocus(held);
      drawn = now;
      drawnOf = of;
    }
    composer.show(writable && composer.node.parentNode === main ? { gid: writable.gid, name: writable.name, mine: writable.mine } : null);
    if (hidden) return;
    if (moved && answer && shownFor === here().key) {
      main.scrollTop = moved.top;
      main.focus({ preventScroll: true }); // (what was pressed is gone)
      moved = null;
    }
    if (wanted && Math.abs(Date.now() - wanted.at) > GOTO_FRESH) wanted = null;
    if (wanted && wanted.url === target && composer.shown) {
      wanted = null;
      document.defaultView?.focus?.(); // (the panel was open: the keys still go to the page)
      composer.write();
    }
    const guide = GUIDES.includes(state);
    tabs.hidden = guide;
    put(tabs, guide ? [] : views.tabs(tab, turn ? tally(turn, marks).count : 0));
    status.textContent = connecting ? t("connectingShort") : hello && !lastError ? t("connectedShort") : "";
    put(notice, guide ? [] : views.notices({
      failed: Boolean(lastError && answer),
      files: Boolean(hello && connection({ hello, build: BUILD }).reload),
      reload: oldWorker,
      unmarked: Boolean(marking?.failed),
      inline: guide ? null : insideNote(state),
      place: insidePlace(state) ?? undefined,
    }));
    put(foot, views.foot(state, hello?.last_sync));
    views.retime(document);
    mark();
  }

  // focused is the button of main that has the focus, by its place and text: main is made
  // anew when something in it changes, and the same button is to have it again.
  function focused() {
    const at = [...main.querySelectorAll("button")].indexOf(document.activeElement);
    return at < 0 ? null : { at, text: label(document.activeElement) };
  }
  function refocus(held) {
    const b = held && main.querySelectorAll("button")[held.at];
    if (b && label(b) === held.text) b.focus({ preventScroll: true });
  }
  const label = (b) => b.textContent.replace(/^[▸▾]/, "");

  // put puts children in e, unless it has the same already (they are read out when put).
  function put(e, children) {
    const text = children.map((c) => (typeof c === "string" ? c : (c.dataset.at ?? c.dataset.is ?? c.textContent))).join("\n");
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

  // openReply shows the task whose conversation awaits a reply: a local one here, one of Asana
  // on its page.
  function openReply(gid) {
    if (isLocal(gid)) openLocal(gid);
    else moveTo(gid);
  }

  // moveTo shows Asana's task gid and what is here about it: in the tab in front when that is
  // one of Asana, else in a new one, so that no page of another site is lost. Only a press of
  // the user calls it.
  async function moveTo(gid) {
    const url = taskURL(gid);
    if (!url || hidden !== false) return;
    const run = epoch;
    const from = here().key;
    try {
      const [front] = await chrome.tabs.query({ active: true, currentWindow: true });
      if (!front || run !== epoch || hidden !== false) return;
      const page = pageURL(front.pendingUrl || front.url);
      if (!page) await chrome.tabs.create({ url });
      // (loading the page anew could lose what the user was writing in it)
      else if (!showsTask(page, gid)) await chrome.tabs.update(front.id, { url });
    } catch {
      return; // (the page cannot be shown: the list stays)
    }
    if (run !== epoch || hidden !== false || here().key !== from) return; // (gone elsewhere meanwhile)
    await look();
    if (run === epoch) go("page");
  }

  // openTask moves the page in front to the task, if it still is the page the task was
  // listed for.
  async function openTask(gid) {
    const url = taskURL(gid);
    const from = shownFor;
    const [front] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (!url || !front || hidden !== false || `page ${pageURL(front.url)}` !== from) return;
    await chrome.tabs.update(front.id, { url });
  }
}

if (globalThis.document) start(globalThis.document, globalThis.chrome);

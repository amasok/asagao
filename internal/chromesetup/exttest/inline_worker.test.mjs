// The service worker's side of what is inside Asana's pages (inline-worker.js; Issue #436,
// design.md 3 and design-test.md): who is answered, what is read, and what the content
// script is told.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { KEEP, MAX_HEIGHT, MAX_MARKS, PER_MINUTE, from, marksOf, serve } from "../extension/inline-worker.js";
import { ID, OWN, fakeBrowser, fakeChrome, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const NONE = "https://app.asana.com/1/1/project/9/task/1200000000000003";
const LIST = "https://app.asana.com/1/1/project/9/list";
const INBOX = "https://app.asana.com/1/1/inbox/2/item/1200000000000001";
const TAB = { id: 7, windowId: 3, url: TASK };

// The senders, as Chrome names them.
const script = (tab = TAB) => ({ id: ID, frameId: 0, origin: "https://app.asana.com", url: tab.url, tab });
const frame = (tab = TAB, at = "task") => ({ id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#${at}`, tab });

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

// start serves, with a host that answers as asagao does. asked is what it was asked: the
// command and the address, with " of project" where the project of the address was asked
// for, or "local"; hold makes it wait until release is called.
function start() {
  const chrome = fakeBrowser().open();
  const w = { chrome, asked: [], told: [], waiting: [], hold: false, fail: null };
  chrome.tab = { ...TAB };
  chrome.tabs.get = async (id) => {
    if (id !== chrome.tab.id) throw new Error("no tab");
    return { ...chrome.tab };
  };
  chrome.tabs.query = async (q) => {
    w.queried = q;
    return [{ id: 7 }, { id: 8 }];
  };
  chrome.tabs.sendMessage = async (id, m, options) => void w.told.push([id, m, options]);
  const answer = (url) => sample({ [TASK]: "page-task", [OTHER]: "page-task-other" }[url] ?? "page-none");
  // (the project of an address is the one in it, as internal/chromehost reads it)
  const project = (url) => (/\/project\/9(\/|$)/.test(url) ? ("project" in w ? w.project : sample("page-project")) : sample("page-none"));
  serve(chrome, async (cmd, args) => {
    w.asked.push(cmd === "local" ? `local${args === undefined ? "" : " with arguments"}` : `${cmd} ${args.url}${args.of ? ` of ${args.of}` : ""}`);
    if (w.hold) await new Promise((resolve) => w.waiting.push(resolve));
    if (w.fail) throw Object.assign(new Error(w.fail), { code: w.fail });
    if (cmd === "local") return "local" in w ? w.local : sample("local");
    return args.of === "project" ? project(args.url) : answer(args.url);
  });
  // send is what the sender gets for m: "nobody" when it is not answered at all.
  w.send = async (m, sender) => {
    let got = "nobody";
    const [waits] = chrome.runtime.onMessage.fire(m, sender, (a) => (got = a));
    if (waits !== true) return "nobody";
    for (let i = 0; i < 20 && got === "nobody"; i++) await settled();
    return got;
  };
  // begin sends without waiting for the answer.
  w.begin = (m, sender) => {
    const box = {};
    chrome.runtime.onMessage.fire(m, sender, (a) => (box.got = a));
    return box;
  };
  w.release = async () => {
    for (const r of w.waiting.splice(0)) r();
    for (let i = 0; i < 20; i++) await settled();
  };
  return w;
}

test("who sends: the content script of a page of Asana, a frame of the extension in one, or nobody", () => {
  const chrome = fakeChrome();
  assert.equal(from(chrome, script()), "script");
  assert.equal(from(chrome, frame()), "frame");
  const not = {
    "no sender": undefined,
    "another extension": { ...frame(), id: "another" },
    "another extension's script": { ...script(), id: "another" },
    "no tab (a panel, the service worker)": { ...OWN },
    "a script in a frame of the page": { ...script(), frameId: 4 },
    "a script of another site": { ...script(), origin: "https://evil.example" },
    "a script of a site that looks alike": { ...script(), origin: "https://app.asana.com.evil.example" },
    "the frame's page opened as a tab": { ...frame(), frameId: 0 },
    "a frame in a page that is not Asana's": frame({ ...TAB, url: "https://evil.example/" }),
    "a frame in a tab without an address": frame({ ...TAB, url: undefined }),
    "another page of the extension in a frame": { ...frame(), url: `${OWN.origin}/panel.html` },
    "a path that only begins so": { ...frame(), url: `${OWN.origin}/inline.html/x` },
    "a frame of Asana's own": { ...frame(), origin: "https://app.asana.com", url: "https://app.asana.com/inline.html" },
    "an address that is none": { ...frame(), url: "inline.html" },
    "a frame without a number": { ...frame(), frameId: undefined },
    "a tab without a number": frame({ ...TAB, id: undefined }),
  };
  for (const [name, sender] of Object.entries(not)) assert.equal(from(chrome, sender), null, name);
});

test("nobody is answered, and each is answered only what it may ask", async () => {
  const w = start();
  const all = [{ type: "inline" }, { type: "ready", at: "task" }, { type: "placed", at: ["task"] }, { type: "read", at: "task" }, { type: "size", at: "task", height: 10 }];
  for (const sender of [undefined, { ...OWN }, { ...frame(), id: "another" }, { ...frame(), frameId: 0 }, frame({ ...TAB, url: "https://evil.example/" })]) {
    for (const m of all) assert.equal(await w.send(m, sender), "nobody");
  }
  for (const m of [{ type: "read", at: "task" }, { type: "size", at: "task", height: 10 }, { type: "hide" }, { type: "toString" }, { type: "constructor" }, { type: 1 }, null, "read"]) {
    assert.equal(await w.send(m, script()), "nobody", JSON.stringify(m));
  }
  for (const m of [{ type: "inline" }, { type: "ready", at: "task" }, { type: "placed", at: ["task"] }, { type: "__proto__" }, {}]) {
    assert.equal(await w.send(m, frame()), "nobody", JSON.stringify(m));
  }
  assert.deepEqual(w.asked, []);
  assert.deepEqual(w.told, []);
  assert.deepEqual(w.chrome.storage.session.data, {});
});

test("the content script learns where a frame may be: nowhere while hidden, or with the setting off, or when that is not known", async () => {
  const w = start();
  const { local, session } = w.chrome.storage;
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: ["task", "project", "side"], marks: false });
  await local.set({ inlineTask: false });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: ["project", "side"], marks: false });
  await local.set({ inlineProject: false, inlineSide: false });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [], marks: false });
  await local.set({ inlineSide: true });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: ["side"], marks: false });
  assert.deepEqual(await w.send({ type: "ready", at: "project" }, script()), { put: false });
  assert.deepEqual(await w.send({ type: "read", at: "project" }, frame(TAB, "project")), { off: true, tabId: 7, windowId: 3 });
  assert.deepEqual(w.asked, []);
  await local.set({ inlineTask: true, inlineProject: true, hidden: true });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [], marks: false });
  await local.set({ hidden: false });
  await session.set({ hidden: true }); // (hidden by a panel that could not write it)
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [], marks: false });
  await session.remove("hidden");
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: ["task", "project", "side"], marks: false });
  local.fail.get = true;
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [], marks: false });
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script()), { put: false });
  assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { off: true, tabId: 7, windowId: 3 });
  assert.deepEqual(w.asked, []);
});

test("ready: only whether there is something local on the page of the tab", async () => {
  const w = start();
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script()), { put: true });
  w.chrome.tab.url = NONE;
  assert.deepEqual(await w.send({ type: "ready", at: "task", url: TASK, gid: "1200000000000001" }, script({ ...TAB, url: `${NONE}?focus=true#x` })), { put: false });
  assert.deepEqual(w.asked, [`page ${TASK}`, `page ${NONE}`]);
  for (const at of ["later", undefined, "__proto__", "toString", ["task"]]) assert.deepEqual(await w.send({ type: "ready", at }, script()), { put: false });
  w.fail = "no_store";
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script({ ...TAB, url: NONE })), { put: false });
  assert.equal(w.asked.length, 3);
});

test("read: the frame names no address, and gets what there is for the page of its tab", async () => {
  const w = start();
  const got = await w.send({ type: "read", at: "task", url: OTHER, gid: "1200000000000002", tabId: 9 }, frame());
  assert.deepEqual(got, { page: sample("page-task"), tabId: 7, windowId: 3, empty: true });
  assert.deepEqual(w.asked, [`page ${TASK}`]);
  for (const at of ["later", undefined, "__proto__", "toString"]) assert.equal(await w.send({ type: "read", at }, frame()), undefined);
  w.fail = "busy";
  assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { error: "busy", tabId: 7, windowId: 3 });
  w.fail = { not: "a code" };
  assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { error: "internal", tabId: 7, windowId: 3 });
});

test("what ready read is the frame's first read, once and for a short time; asagao starts once", async () => {
  const w = start();
  await w.send({ type: "ready", at: "task" }, script());
  assert.equal((await w.send({ type: "read", at: "task" }, frame())).page.kind, "task");
  assert.equal(w.asked.length, 1);
  await w.send({ type: "read", at: "task" }, frame());
  assert.equal(w.asked.length, 2, "once");

  await w.send({ type: "ready", at: "task" }, script());
  mock.timers.tick(KEEP);
  await w.send({ type: "read", at: "task" }, frame());
  assert.equal(w.asked.length, 4, "not when it is old");

  // not for another page, nor for another tab
  await w.send({ type: "ready", at: "task" }, script());
  w.chrome.tab.url = OTHER;
  const got = await w.send({ type: "read", at: "task" }, frame({ ...TAB, url: OTHER }));
  assert.equal(got.page.task.gid, sample("page-task-other").task.gid);
  assert.equal(w.asked.length, 6);
});

test("the tab moves on, is hidden, or the setting is turned off while it is read: nothing of the page before is given", async () => {
  const changes = {
    moved: [(w) => (w.chrome.tab.url = OTHER), { moved: true }],
    "moved by the query only": [(w) => (w.chrome.tab.url = `${TASK}?focus=true`), "page"],
    "the tab is closed": [(w) => (w.chrome.tab.id = 99), { moved: true }],
    hidden: [(w) => w.chrome.storage.local.set({ hidden: true }), { off: true }],
    "hidden, not written": [(w) => w.chrome.storage.session.set({ hidden: true }), { off: true }],
    "turned off": [(w) => w.chrome.storage.local.set({ inlineTask: false }), { off: true }],
  };
  for (const [name, [change, want]] of Object.entries(changes)) {
    const w = start();
    w.hold = true;
    const read = w.begin({ type: "read", at: "task" }, frame());
    const ready = w.begin({ type: "ready", at: "task" }, script());
    await settled();
    await change(w);
    await w.release();
    if (want === "page") {
      assert.equal(read.got.page.kind, "task", name);
      assert.deepEqual(ready.got, { put: true }, name);
      continue;
    }
    assert.deepEqual(read.got, { ...want, tabId: 7, windowId: 3 }, name);
    assert.deepEqual(ready.got, { put: false }, name);
    assert.ok(!JSON.stringify(read.got).includes("page"), name);
  }
});

test("many frames ask about one page: asagao is started once", async () => {
  const w = start();
  w.hold = true;
  const reads = Array.from({ length: 50 }, () => w.begin({ type: "read", at: "task" }, frame()));
  await settled();
  await w.release();
  assert.equal(w.asked.length, 1);
  for (const r of reads) assert.equal(r.got.page.kind, "task");
});

test("the tab goes through ten pages while one is read: only the first and the last are read", async () => {
  const w = start();
  w.hold = true;
  const urls = Array.from({ length: 10 }, (_, i) => `https://app.asana.com/1/1/task/130000000000000${i}`);
  const reads = [];
  for (const url of urls) {
    w.chrome.tab.url = url;
    reads.push(w.begin({ type: "read", at: "task" }, frame({ ...TAB, url })));
    await settled();
  }
  await w.release();
  await w.release();
  assert.deepEqual(w.asked, [`page ${urls[0]}`, `page ${urls[9]}`]);
  for (const r of reads.slice(0, 9)) assert.deepEqual(r.got, { moved: true, tabId: 7, windowId: 3 });
  assert.equal(reads[9].got.page.kind, "none");
});

test("asagao is started 60 times a minute for a place at most; then the frame is told so", async () => {
  const w = start();
  for (let i = 0; i < PER_MINUTE; i++) {
    assert.ok((await w.send({ type: "read", at: "task" }, frame())).page, `read ${i + 1}`);
    mock.timers.tick(100);
  }
  assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { busy: true, tabId: 7, windowId: 3 });
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script()), { put: false });
  assert.equal(w.asked.length, PER_MINUTE);
  mock.timers.tick(60_000 - PER_MINUTE * 100 + 1); // (a minute after the first)
  assert.ok((await w.send({ type: "read", at: "task" }, frame())).page);
  assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { busy: true, tabId: 7, windowId: 3 });
});

test("the height goes to the page of the tab only (frame 0), within bounds", async () => {
  const w = start();
  for (const height of [0, 1, 212, MAX_HEIGHT]) await w.send({ type: "size", at: "task", height }, frame());
  assert.deepEqual(w.told, [0, 1, 212, MAX_HEIGHT].map((height) => [7, { type: "size", at: "task", height }, { frameId: 0 }]));
  w.told.length = 0;
  for (const m of [{ at: "task", height: MAX_HEIGHT + 1 }, { at: "task", height: -1 }, { at: "task", height: 1.5 }, { at: "task", height: "10" }, { at: "task" }, { at: "later", height: 10 }, { height: 10 }]) {
    await w.send({ type: "size", ...m, text: "名前" }, frame());
  }
  assert.deepEqual(w.told, []);
});

test("where a frame could be put is kept by tab, the names only, until the tab is closed", async () => {
  const w = start();
  const { session } = w.chrome.storage;
  await w.send({ type: "placed", at: ["task"] }, script());
  assert.deepEqual(session.data, { "placed:7": ["task"] });
  await w.send({ type: "placed", at: ["side", "task", "task", "名前", { gid: "1" }, 5, "later"] }, script({ ...TAB, id: 8 }));
  assert.deepEqual(session.data["placed:8"], ["task", "side"]);
  for (const at of [[], "task", undefined, { 0: "task", length: 1 }]) {
    await w.send({ type: "placed", at }, script());
    assert.deepEqual(session.data["placed:7"], [], JSON.stringify(at));
  }
  w.chrome.tabs.onRemoved.fire(7);
  await settled();
  assert.deepEqual(Object.keys(session.data), ["placed:8"]);
});

test("hidden, shown again, a setting changed, something local changed: the pages of Asana are told, the page itself only", async () => {
  const w = start();
  const { local, session } = w.chrome.storage;
  const told = async () => {
    for (let i = 0; i < 5; i++) await settled();
    return w.told.splice(0);
  };
  await local.set({ hidden: true });
  assert.deepEqual(await told(), [7, 8].map((id) => [id, { type: "inline", show: [], marks: false }, { frameId: 0 }]));
  assert.deepEqual(w.queried, { url: "https://app.asana.com/*" });
  await local.set({ hidden: false });
  assert.deepEqual(await told(), [7, 8].map((id) => [id, { type: "inline", show: ["task", "project", "side"], marks: false }, { frameId: 0 }]));
  // a panel that could not write it says so: whatever the storage has by now, no frame stays
  w.chrome.runtime.onMessage.fire({ type: "hide", unsaved: true }, OWN, () => {});
  assert.deepEqual((await told()).map(([, m]) => m.show), [[], []]);
  // (but not when the content script says so)
  w.chrome.runtime.onMessage.fire({ type: "hide" }, script(), () => {});
  assert.deepEqual(await told(), []);
  const rest = ["project", "side"];
  await local.set({ inlineTask: false });
  assert.deepEqual((await told()).map(([, m]) => m.show), [rest, rest]);
  await local.set({ inlineProject: false });
  assert.deepEqual((await told()).map(([, m]) => m.show), [["side"], ["side"]]);
  await local.set({ inlineSide: false });
  assert.deepEqual((await told()).map(([, m]) => m.show), [[], []]);
  await local.set({ inlineTask: true, inlineProject: true });
  await local.set({ inlineSide: true });
  await told();
  await session.set({ rev: "2" });
  const all = ["task", "project", "side"];
  assert.deepEqual((await told()).map(([, m]) => m.show), [all, all]);
  await local.set({ inlineFolded: true }); // (the frames see that themselves)
  assert.deepEqual(await told(), []);
  await local.set({ badge: false });
  await session.set({ turn: {}, goto: {}, "placed:7": [] });
  assert.deepEqual(await told(), []);
  // a tab without the script, or tabs that cannot be listed: nothing breaks
  w.chrome.tabs.sendMessage = async () => {
    throw new Error("Could not establish connection. Receiving end does not exist.");
  };
  await session.set({ rev: "3" });
  w.chrome.tabs.query = async () => {
    throw new Error("no tabs");
  };
  await session.set({ rev: "4" });
  await settled();
});

test("the border: nothing of what asagao has reaches the content script, whatever it asks", async () => {
  const w = start();
  const heard = [];
  const ask = async (m) => heard.push(await w.send(m, script()));
  await ask({ type: "inline" });
  await ask({ type: "ready", at: "task" });
  await ask({ type: "placed", at: ["task"] });
  await ask({ type: "read", at: "task" });
  await ask({ type: "marks" }); // (the marks of the rows are off, as at first: nothing is said)
  await w.send({ type: "read", at: "task" }, frame());
  await w.send({ type: "size", at: "task", height: 300, name: "ログイン", page: sample("page-task") }, frame());
  await w.chrome.storage.session.set({ rev: "9" });
  w.fail = "no_store";
  await ask({ type: "ready", at: "task" });
  await w.chrome.storage.local.set({ hidden: true });
  await ask({ type: "inline" });
  await ask({ type: "ready", at: "task" });
  for (let i = 0; i < 5; i++) await settled();
  const all = JSON.stringify([heard, w.told]);
  // (every text of the sample, its keys aside: names, comments, who wrote them, times, gids)
  const texts = [];
  JSON.stringify(sample("page-task"), (_k, v) => (typeof v === "string" && v.length > 3 && v !== "task" ? (texts.push(v), v) : v));
  assert.ok(texts.length > 5);
  for (const text of texts) assert.ok(!all.includes(text), text);
  for (const word of ["no_store", "hidden", "error", "busy", "off", "1200000000000001"]) assert.ok(!all.includes(word), word);
  assert.deepEqual(
    [...new Set(all.match(/"\w+":/g))].sort(),
    ['"at":', '"frameId":', '"height":', '"marks":', '"put":', '"show":', '"type":'],
  );
});

// ---- The page of a project and the sidebar (design.md 3.3 and 7, design-view.md 2)

const projectFrame = (tab = TAB) => frame(tab, "project");
const sideFrame = (tab = TAB) => frame(tab, "side");

test("above the list: the project of the tab's address is asked for, also behind an open task, and only local tasks placed there count", async () => {
  const w = start();
  assert.deepEqual(await w.send({ type: "ready", at: "project" }, script()), { put: true });
  assert.deepEqual(await w.send({ type: "read", at: "project", url: OTHER, of: "task", gid: "9" }, projectFrame()), { page: sample("page-project"), tabId: 7, windowId: 3 });
  assert.deepEqual(w.asked, [`page ${TASK} of project`], "the frame has what ready read");
  w.chrome.tab.url = LIST;
  assert.deepEqual(await w.send({ type: "read", at: "project" }, projectFrame({ ...TAB, url: `${LIST}?x=1` })), { page: sample("page-project"), tabId: 7, windowId: 3 });
  assert.deepEqual(w.asked.at(-1), `page ${LIST} of project`);
  // an address that names no project (the inbox): nothing is put
  w.chrome.tab.url = INBOX;
  assert.deepEqual(await w.send({ type: "ready", at: "project" }, script({ ...TAB, url: INBOX })), { put: false });
  assert.deepEqual(w.asked.at(-1), `page ${INBOX} of project`);
  // no local task placed in it: what is local on Asana's tasks of it is the panel's
  w.chrome.tab.url = LIST;
  w.project = sample("page-project");
  Object.assign(w.project.project, { sections: [], tasks_total: 0 });
  assert.ok(w.project.project.anchored_total > 0);
  assert.deepEqual(await w.send({ type: "ready", at: "project" }, script({ ...TAB, url: LIST })), { put: false });
  for (const data of [sample("page-task"), sample("local"), null, { kind: "project" }, { kind: "project", project: { tasks_total: "3" } }]) {
    w.project = data;
    assert.deepEqual(await w.send({ type: "ready", at: "project" }, script({ ...TAB, url: LIST })), { put: false }, JSON.stringify(data).slice(0, 60));
  }
});

test("above the list: the answer of the page before is not given once the tab went on", async () => {
  const w = start();
  w.hold = true;
  const first = w.begin({ type: "read", at: "project" }, projectFrame());
  await settled();
  w.chrome.tab.url = OTHER; // (another task of the same list: still another address)
  await w.release();
  assert.deepEqual(first.got, { moved: true, tabId: 7, windowId: 3 });
  w.hold = false;
  assert.deepEqual(await w.send({ type: "read", at: "project" }, projectFrame({ ...TAB, url: OTHER })), { page: sample("page-project"), tabId: 7, windowId: 3 });
});

test("the sidebar: what is local is asked for, whatever the address, and stays the answer when the tab goes on", async () => {
  const w = start();
  assert.deepEqual(await w.send({ type: "ready", at: "side" }, script()), { put: true });
  assert.deepEqual(await w.send({ type: "read", at: "side", url: OTHER, gid: "desk:00000000000000a1" }, sideFrame()), { local: sample("local"), tabId: 7, windowId: 3 });
  assert.deepEqual(w.asked, ["local"], "with no argument, and once");
  w.hold = true;
  const read = w.begin({ type: "read", at: "side" }, sideFrame());
  await settled();
  w.chrome.tab.url = INBOX;
  await w.release();
  assert.deepEqual(read.got, { local: sample("local"), tabId: 7, windowId: 3 }, "the address changed: the same holds");
  // the tab left Asana, or is closed, meanwhile: nothing is given
  const left = w.begin({ type: "read", at: "side" }, sideFrame({ ...TAB, url: INBOX }));
  await settled();
  w.chrome.tab.url = "https://evil.example/";
  await w.release();
  assert.deepEqual(left.got, { moved: true, tabId: 7, windowId: 3 });
  w.hold = false;
  w.chrome.tab.url = TASK;
  // no local project: nothing is put (what was done lately is the panel's)
  w.local = sample("local");
  Object.assign(w.local, { projects: [], projects_total: 0 });
  assert.ok(w.local.activity.length > 0);
  assert.deepEqual(await w.send({ type: "ready", at: "side" }, script()), { put: false });
  for (const data of [sample("page-task"), null, { projects: "2" }, {}]) {
    w.local = data;
    assert.deepEqual(await w.send({ type: "ready", at: "side" }, script()), { put: false }, JSON.stringify(data).slice(0, 60));
  }
});

test("each place has its own count of how often asagao is started, and its own answer", async () => {
  const w = start();
  for (let i = 0; i < PER_MINUTE; i++) {
    w.chrome.tab.url = `${LIST}/${i}`;
    await w.send({ type: "read", at: "project" }, projectFrame({ ...TAB, url: w.chrome.tab.url }));
  }
  w.chrome.tab.url = `${LIST}/x`;
  assert.deepEqual(await w.send({ type: "read", at: "project" }, projectFrame({ ...TAB, url: w.chrome.tab.url })), { busy: true, tabId: 7, windowId: 3 });
  w.chrome.tab.url = TASK;
  assert.deepEqual(await w.send({ type: "read", at: "side" }, sideFrame()), { local: sample("local"), tabId: 7, windowId: 3 });
  assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { page: sample("page-task"), tabId: 7, windowId: 3, empty: true });
  for (const at of ["project", "side"]) {
    await w.send({ type: "size", at, height: 120 }, frame(TAB, at));
    assert.deepEqual(w.told.at(-1), [7, { type: "size", at, height: 120 }, { frameId: 0 }]);
  }
});

test("the border, with the three places: the content script gets the names of the places, yes or no, and heights", async () => {
  const w = start();
  const got = [];
  for (const at of ["task", "project", "side"]) {
    got.push(await w.send({ type: "ready", at }, script()), await w.send({ type: "placed", at: [at] }, script()));
    await w.send({ type: "read", at }, frame(TAB, at));
    await w.send({ type: "size", at, height: 200 }, frame(TAB, at));
  }
  got.push(await w.send({ type: "inline" }, script()), await w.send({ type: "marks" }, script()));
  await w.chrome.storage.session.set({ rev: "9" });
  for (let i = 0; i < 5; i++) await settled();
  const reached = JSON.stringify([got, w.told]);
  const words = [sample("page-task"), sample("page-project"), sample("local")].flatMap((d) => JSON.stringify(d).match(/"(?:name|text|by|gid|at)":"[^"]+"/g)).map((s) => JSON.parse(`{${s}}`)).flatMap(Object.values);
  assert.ok(words.length > 20);
  for (const s of words) assert.ok(!reached.includes(s), s);
  assert.deepEqual(got.filter((g) => g !== undefined), [{ put: true }, { put: true }, { put: true }, { show: ["task", "project", "side"], marks: false }, {}]);
});

// ---- The marks of the rows of a list (design-view.md 3)

test("the marks of the rows: only with the setting, the numbers of the tasks of the tab's project and how much is local on each", async () => {
  const w = start();
  const { local, session } = w.chrome.storage;
  const list = script({ ...TAB, url: LIST });
  w.chrome.tab.url = LIST;
  // off, as at first: nothing is said, and asagao is not asked
  assert.deepEqual(await w.send({ type: "marks" }, list), {});
  for (const off of [false, "true", 1, null]) {
    await local.set({ inlineMarks: off });
    assert.deepEqual(await w.send({ type: "marks" }, list), {}, String(off));
    assert.deepEqual(await w.send({ type: "inline" }, list), { show: ["task", "project", "side"], marks: false }, String(off));
  }
  assert.deepEqual(w.asked, []);
  w.told.length = 0;

  // on: the open pages are told, and the one that asks gets the task and its count (2 of 3
  // subtasks are incomplete, and 2 comments), nothing else of it
  await local.set({ inlineMarks: true });
  for (let i = 0; i < 5; i++) await settled();
  assert.deepEqual(w.told, [7, 8].map((id) => [id, { type: "inline", show: ["task", "project", "side"], marks: true }, { frameId: 0 }]));
  assert.deepEqual(await w.send({ type: "inline" }, list), { show: ["task", "project", "side"], marks: true });
  const got = await w.send({ type: "marks", url: "https://app.asana.com/1/1/project/10/list", at: "task" }, list);
  assert.deepEqual(got, { marks: [["1200000000000001", 4]] });
  assert.deepEqual(w.asked, [`page ${LIST} of project`]); // (the tab's address, not one that is named)
  // with a task open before the list, the project of the address is asked for
  w.chrome.tab.url = TASK;
  assert.deepEqual(await w.send({ type: "marks" }, script()), { marks: [["1200000000000001", 4]] });
  assert.equal(w.asked.at(-1), `page ${TASK} of project`);
  // the frames stay off without it, and a frame, or anybody else, is not answered
  await local.set({ inlineTask: false, inlineProject: false, inlineSide: false });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [], marks: true });
  assert.equal((await w.send({ type: "marks" }, script())).marks.length, 1);
  assert.equal(await w.send({ type: "marks" }, frame()), "nobody");
  assert.equal(await w.send({ type: "marks" }, { ...script(), origin: "https://example.com" }), "nobody");
  assert.equal(await w.send({ type: "marks" }, { ...script(), id: "another" }), "nobody");

  // no page of Asana, no project in the address, a failure: nothing, and not why
  const before = w.asked.length;
  assert.deepEqual(await w.send({ type: "marks" }, script({ ...TAB, url: "https://app.asana.com.example.com/1/1/project/9/list" })), {});
  w.chrome.tab.url = INBOX; // (asagao is not started for an address that names no project)
  assert.deepEqual(await w.send({ type: "marks" }, script({ ...TAB, url: INBOX })), {});
  assert.equal(w.asked.length, before);
  const empty = "https://app.asana.com/1/1/project/10/list"; // (a project with nothing local)
  w.chrome.tab.url = empty;
  assert.deepEqual(await w.send({ type: "marks" }, script({ ...TAB, url: empty })), { marks: [] });
  w.fail = "no_store";
  assert.deepEqual(await w.send({ type: "marks" }, script({ ...TAB, url: empty })), {});
  w.fail = null;
  assert.equal(w.asked.length, before + 2);

  // hidden: nothing, asagao is not asked, and the pages are told to take the marks away
  w.chrome.tab.url = LIST;
  w.told.length = 0;
  await local.set({ hidden: true });
  for (let i = 0; i < 5; i++) await settled();
  assert.deepEqual(w.told.map(([, m]) => m), [{ type: "inline", show: [], marks: false }, { type: "inline", show: [], marks: false }]);
  assert.deepEqual(await w.send({ type: "marks" }, list), {});
  assert.deepEqual(await w.send({ type: "inline" }, list), { show: [], marks: false });
  assert.equal(w.asked.length, before + 2);
  await local.set({ hidden: false });
  await session.set({ hidden: true }); // (hidden by a panel that could not write it)
  assert.deepEqual(await w.send({ type: "marks" }, list), {});
  await session.remove("hidden");
  local.fail.get = true; // (what the setting is, is not known)
  assert.deepEqual(await w.send({ type: "marks" }, list), {});
  assert.equal(w.asked.length, before + 2);
});

test("the marks of the rows: read while the tab moved on, or while they were turned off or hidden, they are not given", async () => {
  for (const [name, meanwhile] of Object.entries({
    moved: (w) => (w.chrome.tab.url = "https://app.asana.com/1/1/project/10/list"),
    closed: (w) => (w.chrome.tab.id = 99),
    off: (w) => w.chrome.storage.local.set({ inlineMarks: false }),
    hidden: (w) => w.chrome.storage.local.set({ hidden: true }),
  })) {
    const w = start();
    await w.chrome.storage.local.set({ inlineMarks: true });
    w.chrome.tab.url = LIST;
    w.hold = true;
    const box = w.begin({ type: "marks" }, script({ ...TAB, url: LIST }));
    for (let i = 0; i < 5; i++) await settled();
    assert.deepEqual(w.asked, [`page ${LIST} of project`], name);
    await meanwhile(w);
    await w.release();
    assert.deepEqual(box.got, {}, name);
  }
  // a task of the same project opened meanwhile: the answer is the project's, and is given;
  // asked again from there, asagao is not started a second time while it reads
  const w = start();
  await w.chrome.storage.local.set({ inlineMarks: true });
  w.chrome.tab.url = LIST;
  w.hold = true;
  const first = w.begin({ type: "marks" }, script({ ...TAB, url: LIST }));
  for (let i = 0; i < 5; i++) await settled();
  w.chrome.tab.url = TASK;
  const second = w.begin({ type: "marks" }, script());
  for (let i = 0; i < 5; i++) await settled();
  await w.release();
  assert.deepEqual([first.got, second.got], [{ marks: [["1200000000000001", 4]] }, { marks: [["1200000000000001", 4]] }]);
  assert.deepEqual(w.asked, [`page ${LIST} of project`]);
});

test("the marks of the rows: asagao is started for them so often a minute, and they share no answer with the frame of the project", async () => {
  const w = start();
  await w.chrome.storage.local.set({ inlineMarks: true });
  w.chrome.tab.url = LIST;
  const list = script({ ...TAB, url: LIST });
  for (let i = 0; i < PER_MINUTE; i++) assert.equal((await w.send({ type: "marks" }, list)).marks.length, 1, String(i));
  assert.deepEqual(await w.send({ type: "marks" }, list), {});
  assert.equal(w.asked.length, PER_MINUTE);
  // (the frame above the list has its own count)
  assert.deepEqual(await w.send({ type: "ready", at: "project" }, list), { put: true });
  mock.timers.tick(60_000);
  assert.equal((await w.send({ type: "marks" }, list)).marks.length, 1);
});

test("the marks of the rows are numbers only: no name, not what awaits, no task without something to do, at most so many", () => {
  const project = sample("page-project");
  assert.deepEqual(marksOf(project), [["1200000000000001", 4]]);
  assert.ok(!JSON.stringify(marksOf(project)).includes(project.project.anchored[0].name));
  const row = (gid, more) => ({ gid, name: "名前", completed: false, subtasks: 0, subtasks_done: 0, comments: 0, ...more });
  const of = (anchored) => marksOf({ kind: "project", project: { ...project.project, anchored } });
  assert.deepEqual(
    of([
      row("1", { comments: 3 }),
      row("2", { subtasks: 4, subtasks_done: 4 }), // (all done, no comment: nothing to mark)
      row("3", { subtasks: 2, subtasks_done: 5, comments: 1 }), // (never below what the comments are)
      row("desk:00000000000000b1", { comments: 2 }),
      row("4 <b>", { comments: 2 }),
      row("5", { subtasks: 250, comments: 1, awaiting: true }),
      row(6, { comments: 1 }),
    ]),
    [["1", 3], ["3", 1], ["5", 251]],
  );
  assert.equal(of(Array.from({ length: 150 }, (_, i) => row(String(1000 + i), { comments: 1 }))).length, MAX_MARKS);
  for (const none of [null, "x", {}, sample("page-none"), sample("page-task"), sample("local")]) assert.deepEqual(marksOf(none), []);
});

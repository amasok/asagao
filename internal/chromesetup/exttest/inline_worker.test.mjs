// The service worker's side of what is inside Asana's pages (inline-worker.js; Issue #436,
// design.md 3 and design-test.md): who is answered, what is read, and what the content
// script is told.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { KEEP, MAX_HEIGHT, PER_MINUTE, from, serve } from "../extension/inline-worker.js";
import { ID, OWN, fakeBrowser, fakeChrome, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const NONE = "https://app.asana.com/1/1/project/9/task/1200000000000003";
const TAB = { id: 7, windowId: 3, url: TASK };

// The senders, as Chrome names them.
const script = (tab = TAB) => ({ id: ID, frameId: 0, origin: "https://app.asana.com", url: tab.url, tab });
const frame = (tab = TAB) => ({ id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab });

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

// start serves, with a host that answers as asagao does. asked are the addresses it was
// asked about; hold makes it wait until release is called.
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
  serve(chrome, async (cmd, args) => {
    w.asked.push(`${cmd} ${args.url}`);
    if (w.hold) await new Promise((resolve) => w.waiting.push(resolve));
    if (w.fail) throw Object.assign(new Error(w.fail), { code: w.fail });
    return answer(args.url);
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
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: ["task"] });
  await local.set({ inlineTask: false });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [] });
  await local.set({ inlineTask: true, hidden: true });
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [] });
  await local.set({ hidden: false });
  await session.set({ hidden: true }); // (hidden by a panel that could not write it)
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [] });
  await session.remove("hidden");
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: ["task"] });
  local.fail.get = true;
  assert.deepEqual(await w.send({ type: "inline" }, script()), { show: [] });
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
  for (const at of ["side", "project", undefined, "__proto__", ["task"]]) assert.deepEqual(await w.send({ type: "ready", at }, script()), { put: false });
  w.fail = "no_store";
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script({ ...TAB, url: NONE })), { put: false });
  assert.equal(w.asked.length, 3);
});

test("read: the frame names no address, and gets what there is for the page of its tab", async () => {
  const w = start();
  const got = await w.send({ type: "read", at: "task", url: OTHER, gid: "1200000000000002", tabId: 9 }, frame());
  assert.deepEqual(got, { page: sample("page-task"), tabId: 7, windowId: 3 });
  assert.deepEqual(w.asked, [`page ${TASK}`]);
  for (const at of ["side", undefined, "__proto__"]) assert.equal(await w.send({ type: "read", at }, frame()), undefined);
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
  for (const m of [{ at: "task", height: MAX_HEIGHT + 1 }, { at: "task", height: -1 }, { at: "task", height: 1.5 }, { at: "task", height: "10" }, { at: "task" }, { at: "side", height: 10 }, { height: 10 }]) {
    await w.send({ type: "size", ...m, text: "名前" }, frame());
  }
  assert.deepEqual(w.told, []);
});

test("where a frame could be put is kept by tab, the names only, until the tab is closed", async () => {
  const w = start();
  const { session } = w.chrome.storage;
  await w.send({ type: "placed", at: ["task"] }, script());
  assert.deepEqual(session.data, { "placed:7": ["task"] });
  await w.send({ type: "placed", at: ["side", "task", "task", "名前", { gid: "1" }, 5] }, script({ ...TAB, id: 8 }));
  assert.deepEqual(session.data["placed:8"], ["task"]);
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
  assert.deepEqual(await told(), [7, 8].map((id) => [id, { type: "inline", show: [] }, { frameId: 0 }]));
  assert.deepEqual(w.queried, { url: "https://app.asana.com/*" });
  await local.set({ hidden: false });
  assert.deepEqual(await told(), [7, 8].map((id) => [id, { type: "inline", show: ["task"] }, { frameId: 0 }]));
  // a panel that could not write it says so: whatever the storage has by now, no frame stays
  w.chrome.runtime.onMessage.fire({ type: "hide", unsaved: true }, OWN, () => {});
  assert.deepEqual((await told()).map(([, m]) => m.show), [[], []]);
  // (but not when the content script says so)
  w.chrome.runtime.onMessage.fire({ type: "hide" }, script(), () => {});
  assert.deepEqual(await told(), []);
  await local.set({ inlineTask: false });
  assert.deepEqual((await told()).map(([, m]) => m.show), [[], []]);
  await local.set({ inlineTask: true });
  await session.set({ rev: "2" });
  assert.deepEqual((await told()).map(([, m]) => m.show), [["task"], ["task"], ["task"], ["task"]]);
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
    ['"at":', '"frameId":', '"height":', '"put":', '"show":', '"type":'],
  );
});

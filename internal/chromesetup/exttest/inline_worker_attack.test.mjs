// Attacks on the service worker's side of what is inside Asana's pages (inline-worker.js;
// Issue #436): senders that are not what they look like, answers that come too late, and
// values that are not of the expected kind.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { KEEP, MAX_HEIGHT, PER_MINUTE, from, serve } from "../extension/inline-worker.js";
import { ID, OWN, fakeBrowser, fakeChrome, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const TAB = { id: 7, windowId: 3, url: TASK };

const script = (tab = TAB) => ({ id: ID, frameId: 0, origin: "https://app.asana.com", url: tab.url, tab });
const frame = (tab = TAB) => ({ id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab });

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

const calm = async () => {
  for (let i = 0; i < 20; i++) await settled();
};

// start serves. answer(url) is what asagao gives; with hold set, it waits until release.
function start(answer) {
  const chrome = fakeBrowser().open();
  const w = { chrome, asked: [], told: [], waiting: [], hold: false };
  chrome.tab = { ...TAB };
  chrome.tabs.get = async (id) => {
    if (w.closed || id !== chrome.tab.id) throw new Error("no tab");
    return { ...chrome.tab };
  };
  chrome.tabs.query = async () => [{ id: 7 }];
  chrome.tabs.sendMessage = async (id, m, options) => void w.told.push([id, m, options]);
  const give = answer ?? ((url) => sample({ [TASK]: "page-task", [OTHER]: "page-task-other" }[url] ?? "page-none"));
  serve(chrome, async (cmd, args) => {
    w.asked.push(`${cmd} ${args.url}`);
    if (w.hold) await new Promise((resolve) => w.waiting.push(resolve));
    return give(args.url);
  });
  w.send = async (m, sender) => {
    let got = "nobody";
    const [waits] = chrome.runtime.onMessage.fire(m, sender, (a) => (got = a));
    if (waits !== true) return "nobody";
    for (let i = 0; i < 20 && got === "nobody"; i++) await settled();
    return got;
  };
  w.begin = (m, sender) => {
    const box = {};
    chrome.runtime.onMessage.fire(m, sender, (a) => (box.got = a));
    return box;
  };
  w.release = async () => {
    for (const r of w.waiting.splice(0)) r();
    await calm();
  };
  return w;
}

test("senders that only look like the frame or the content script", () => {
  const chrome = fakeChrome();
  const not = {
    "a data: address": { ...frame(), url: "data:text/html,/inline.html" },
    "a blob of the page": { ...frame(), url: "blob:https://app.asana.com/inline.html" },
    "another extension's page of the same name": { ...frame(), url: "chrome-extension://other/inline.html" },
    "the id as userinfo": { ...frame(), url: `chrome-extension://${ID}@other/inline.html` },
    "an https page with the path": { ...frame(), url: `https://${ID}/inline.html` },
    "a sandboxed frame (origin null)": { ...frame(), origin: "null" },
    "no origin": { ...frame(), origin: undefined },
    "a frame number that is a string": { ...frame(), frameId: "5" },
    "a script whose frame number is a string": { ...script(), frameId: "0" },
    "a tab number that is a string": frame({ ...TAB, id: "7" }),
    "an http Asana tab": frame({ ...TAB, url: "http://app.asana.com/0/0/1/f" }),
    "a tab of a lookalike site": frame({ ...TAB, url: "https://app.asana.com.evil.example/0/0/1/f" }),
    "a tab with userinfo": frame({ ...TAB, url: "https://app.asana.com@evil.example/0/0/1/f" }),
    "an encoded path to inline.html": { ...frame(), url: `${OWN.origin}/x/../panel.html#/inline.html` },
  };
  for (const [name, sender] of Object.entries(not)) assert.equal(from(chrome, sender), null, name);
});

test("a type or a place that is not a string reaches nothing and carries nothing", async () => {
  const w = start();
  for (const type of [["read"], { toString: "read" }, null, 0, true]) assert.equal(await w.send({ type, at: "task" }, frame()), "nobody", JSON.stringify(type));
  for (const at of ["__proto__", "constructor", "toString", { toString: 1 }, null, 0]) {
    assert.equal(await w.send({ type: "read", at }, frame()), undefined, JSON.stringify(at));
    assert.equal(await w.send({ type: "size", at, height: 10 }, frame()), undefined, JSON.stringify(at));
  }
  assert.deepEqual(w.asked, []);
  assert.deepEqual(w.told, []);
  await w.send({ type: "placed", at: { includes: true } }, script());
  assert.deepEqual(w.chrome.storage.session.data, { "placed:7": [] });
  await w.send({ type: "placed", at: ["task", "secret text", ["x"], { name: "x" }] }, script());
  assert.deepEqual(w.chrome.storage.session.data, { "placed:7": ["task"] });
});

test("a height that is not a whole number within bounds goes nowhere; what goes has only the place and the height", async () => {
  const w = start();
  for (const height of [-1, 1.5, "100", [100], null, undefined, MAX_HEIGHT + 1, 1e300, Number.MAX_SAFE_INTEGER, { valueOf: 1 }]) {
    await w.send({ type: "size", at: "task", height }, frame());
  }
  assert.deepEqual(w.told, []);
  await w.send({ type: "size", at: "task", height: MAX_HEIGHT, name: "secret", page: {} }, frame());
  assert.deepEqual(w.told, [[7, { type: "size", at: "task", height: MAX_HEIGHT }, { frameId: 0 }]]);
});

test("whatever asagao answers, ready says yes or no and nothing else", async () => {
  for (const data of [null, 5, "secret", [], { kind: "task" }, { kind: "task", task: { subtasksTotal: "9", name: "secret" } }, { kind: "task", task: { subtasks_total: -1 } }, { kind: "project", project: {} }, { kind: "task", task: { comments_total: 1, extra: "secret" }, show: "secret" }]) {
    const w = start(() => data);
    const got = await w.send({ type: "ready", at: "task" }, script());
    assert.deepEqual(Object.keys(got), ["put"], JSON.stringify(data));
    assert.equal(typeof got.put, "boolean", JSON.stringify(data));
  }
});

test("hidden or turned off while ready is read: no frame, and nothing kept for a later read", async () => {
  for (const change of [{ hidden: true }, { inlineTask: false }]) {
    const w = start();
    w.hold = true;
    const box = w.begin({ type: "ready", at: "task" }, script());
    await calm();
    await w.chrome.storage.local.set(change);
    await w.release();
    assert.deepEqual(box.got, { put: false }, JSON.stringify(change));
    w.hold = false;
    await w.chrome.storage.local.set({ hidden: false, inlineTask: true });
    await w.send({ type: "read", at: "task" }, frame());
    assert.equal(w.asked.length, 2, "read anew");
  }
});

test("what ready read for one address is not the answer for another, nor after KEEP, and another tab does not get it", async () => {
  const w = start();
  await w.send({ type: "ready", at: "task" }, script());
  w.chrome.tab.url = OTHER;
  const got = await w.send({ type: "read", at: "task" }, frame({ ...TAB, url: OTHER }));
  assert.deepEqual(got.page, sample("page-task-other"));
  w.chrome.tab.url = TASK;
  await w.send({ type: "read", at: "task" }, frame());
  assert.equal(w.asked.length, 3, "the kept one was dropped");

  const late = start();
  await late.send({ type: "ready", at: "task" }, script());
  mock.timers.tick(KEEP);
  await late.send({ type: "read", at: "task" }, frame());
  assert.equal(late.asked.length, 2);
});

test("the tab is closed while a frame or the content script waits: nothing is given", async () => {
  const w = start();
  w.hold = true;
  const read = w.begin({ type: "read", at: "task" }, frame());
  const ready = w.begin({ type: "ready", at: "task" }, script());
  await calm();
  w.closed = true;
  w.chrome.tabs.onRemoved.fire(7);
  await w.release();
  assert.deepEqual(read.got, { moved: true, tabId: 7, windowId: 3 });
  assert.deepEqual(ready.got, { put: false });
});

test("two frames of one tab, and the tab moves on: neither gets the page before", async () => {
  const w = start();
  w.hold = true;
  const a = w.begin({ type: "read", at: "task" }, frame());
  const b = w.begin({ type: "read", at: "task" }, frame());
  await calm();
  w.chrome.tab.url = OTHER;
  await w.release();
  assert.deepEqual(a.got, { moved: true, tabId: 7, windowId: 3 });
  assert.deepEqual(b.got, a.got);
  assert.equal(w.asked.length, 1);
});

test("over the limit: busy to the frame, no to the content script, asagao not started; after a minute it is again", async () => {
  const w = start();
  for (let i = 0; i < PER_MINUTE; i++) await w.send({ type: "read", at: "task" }, frame());
  assert.equal(w.asked.length, PER_MINUTE);
  for (let i = 0; i < 5; i++) assert.deepEqual(await w.send({ type: "read", at: "task" }, frame()), { busy: true, tabId: 7, windowId: 3 });
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script()), { put: false });
  assert.equal(w.asked.length, PER_MINUTE);
  mock.timers.tick(60_000);
  assert.deepEqual(await w.send({ type: "ready", at: "task" }, script()), { put: true });
  assert.equal(w.asked.length, PER_MINUTE + 1);
});

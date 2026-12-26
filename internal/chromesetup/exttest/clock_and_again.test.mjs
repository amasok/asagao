// What was left of the frames in Asana's pages (Issue #436): a failure that is over in a
// moment, a mark given up although nothing fights for its place, a draft read before it is
// kept, and a clock that is set back. No test waits: the clock is the test's.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { KEPT, OLD, drafts, makeComposer, sender } from "../extension/compose.js";
import { serve } from "../extension/inline-worker.js";
import { makeViews } from "../extension/views.js";
import { ROWS, asanaPage, runInline, scriptChrome } from "./asana.mjs";
import { ID, fakeBrowser, fakeTalk, panelDocument, sample, settled } from "./fakes.mjs";

const LIST = "https://app.asana.com/1/1/project/9/list";
const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER_TASK = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const GID = "1200000000000001";
const OTHER = "1200000000000002";
const NOW = Date.parse("2026-12-24T09:00:00Z");
const HOUR = 3_600_000;
const AGAIN = [1000, 3000, 9000]; // (as inline-worker.js has them)
const SAVED_WITHIN = 1000; // (as compose.js)

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: NOW });
});

const calm = async () => {
  for (let i = 0; i < 20; i++) await settled();
};
async function after(ms) {
  for (let left = ms; left > 0; left -= 100) {
    mock.timers.tick(Math.min(left, 100));
    await settled();
  }
}

// ---- 1. The marks of the rows of a list

async function list() {
  const page = asanaPage();
  const chrome = scriptChrome((m) => (m.type === "inline" ? { show: [], marks: true } : m.type === "marks" ? { marks: [[ROWS[0], 4]] } : undefined));
  runInline(page, chrome, LIST);
  await after(300);
  assert.equal(page.spans().length, 1);
  return page;
}

// puts has the mark taken away again and again, every ms, and tells how often it was put.
async function puts(page, ms, times, take = () => page.spans()[0].remove()) {
  let n = 1;
  for (let i = 0; i < times && page.spans().length > 0; i++) {
    take();
    await after(ms);
    n += page.spans().length;
  }
  return n;
}

test("a row drawn anew now and then keeps its mark, however often", async () => {
  assert.equal(await puts(await list(), 40_000, 60), 61);
});

test("a mark taken away each time is given up, also when that is slow", async () => {
  // (at once, and every three seconds)
  for (const [ms, most] of [[300, 5], [3000, 20]]) {
    const page = await list();
    assert.equal(await puts(page, ms, 60), most, `every ${ms} ms`);
    await after(20 * 60_000);
    page.body.append(page.h("div", "Toast"));
    await after(300);
    assert.equal(page.spans().length, 0, "it stays so");
  }
});

test("a row made anew each time because of its mark is a fight too", async () => {
  const page = await list();
  const anew = () => {
    const row = page.rows()[0];
    const next = row.copy();
    const span = next.all.find((e) => e.tagName === "span");
    span?.parentNode.children.splice(span.parentNode.children.indexOf(span), 1);
    row.replaceWith(next);
  };
  assert.equal(await puts(page, 300, 60, anew), 5);
  anew();
  await after(300);
  assert.equal(page.spans().length, 0);
});

test("the clock set back: what was put before it does not make a fight", async () => {
  const page = await list();
  assert.equal(await puts(page, 300, 3), 4);
  await after(300); // (no timer is left: those of the mock go by its clock)
  mock.timers.setTime(NOW - HOUR);
  assert.equal(await puts(page, 300, 3), 4);
});

// ---- 2. "ready"

const script = (url = TASK) => ({ id: ID, frameId: 0, origin: "https://app.asana.com", url, tab: { id: 7, windowId: 3, url } });

// worker serves with an asagao that fails with each of fails, and then answers.
function worker(...fails) {
  const chrome = fakeBrowser().open();
  const w = { chrome, asked: 0 };
  chrome.tab = { id: 7, windowId: 3, url: TASK };
  serve(chrome, async () => {
    w.asked++;
    const code = fails.shift();
    if (code) throw Object.assign(new Error(code), { code });
    return sample("page-task");
  });
  w.ready = () => {
    const box = {};
    chrome.runtime.onMessage.fire({ type: "ready", at: "task" }, script(), (a) => (box.got = a));
    return box;
  };
  return w;
}

test("ready: a failure that may be over in a moment is read again soon, a few times, further and further apart", async () => {
  for (const code of ["busy", "timeout"]) {
    const w = worker(code);
    const box = w.ready();
    await calm();
    assert.equal(box.got, undefined);
    await after(AGAIN[0]);
    await calm();
    assert.deepEqual(box.got, { put: true }, code);
    assert.equal(w.asked, 2);
  }
  const w = worker(...Array(20).fill("busy"));
  const box = w.ready();
  await calm();
  const same = w.ready(); // (who asks meanwhile shares it)
  await calm();
  for (const [i, wait] of AGAIN.entries()) {
    await after(wait - 100);
    assert.equal(w.asked, i + 1);
    await after(100);
    await calm();
    assert.equal(w.asked, i + 2);
  }
  assert.deepEqual([box.got, same.got], [{ put: false }, { put: false }]);
  await after(120_000);
  assert.equal(w.asked, AGAIN.length + 1);
});

test("ready: what stays as it is, is not read again; nor is a page the tab left, or one hidden", async () => {
  for (const code of ["unreachable", "no_store", "old_store", "protocol", "internal"]) {
    const w = worker(code);
    const box = w.ready();
    await calm();
    assert.deepEqual(box.got, { put: false }, code);
    await after(60_000);
    assert.equal(w.asked, 1, code);
  }
  for (const change of [(w) => (w.chrome.tab.url = OTHER_TASK), (w) => w.chrome.storage.local.set({ hidden: true })]) {
    const w = worker("busy", "busy");
    const box = w.ready();
    await calm();
    await change(w);
    await after(60_000);
    assert.deepEqual(box.got, { put: false });
    assert.equal(w.asked, 1);
  }
});

test("the content script: with no answer it asks again soon, a few times; with one it does not", async () => {
  const open = async (answer) => {
    const page = asanaPage();
    let n = 0;
    const chrome = scriptChrome((m) => (m.type === "inline" ? { show: ["task"] } : m.type === "ready" ? answer(++n) : undefined));
    const location = runInline(page, chrome, TASK);
    await after(300);
    return { page, location, asked: () => n };
  };
  const late = await open((n) => {
    if (n < 3) throw new Error("the message port closed before a response was received");
    return { put: true };
  });
  assert.equal(late.page.frames().length, 0);
  await after(5000);
  assert.equal(late.page.frames().length, 1);
  assert.equal(late.asked(), 3);

  const never = await open(() => null);
  await after(50_000);
  assert.equal(never.asked(), 4);

  const no = await open(() => ({ put: false }));
  await after(50_000);
  assert.equal(no.asked(), 1);

  // the page went on while it waits: only the new one is asked about
  const moved = await open((n) => (n === 1 ? undefined : { put: true }));
  moved.location.href = OTHER_TASK;
  moved.page.body.append(moved.page.h("div", "Toast"));
  await after(20_000);
  assert.equal(moved.asked(), 2);
  assert.equal(moved.page.frames().length, 1);
});

// ---- 3. The draft that comes back

function box(browser) {
  const chrome = browser.open();
  const ui = makeViews(panelDocument(), { t: (name) => name, lang: "ja", act: {} }).composer();
  const composer = makeComposer(ui, { t: (name) => name, kept: drafts(chrome), send: async () => ({ ok: true }) });
  const show = (gid) => composer.show({ gid, name: gid, mine: { count: 0, last: "" } });
  const type = (text) => {
    ui.text.value = text;
    ui.text.fire("input");
  };
  return { ui, show, type };
}

// slow has each write of the storage wait until the function it gives is called.
function slow(area) {
  const { set } = area;
  const waiting = [];
  area.set = async (items) => {
    await new Promise((resolve) => waiting.push(resolve));
    return set.call(area, items);
  };
  return async () => {
    area.set = set;
    for (const go of waiting.splice(0)) go();
    await calm();
  };
}

test("back at a task while its draft is still being kept: the newest text comes back, not the one before", async () => {
  const browser = fakeBrowser();
  const b = box(browser);
  b.show(GID);
  b.type("古い");
  mock.timers.tick(300);
  await calm();
  const go = slow(browser.session);
  b.type("新しい");
  b.show(OTHER);
  b.show(GID);
  await calm();
  assert.equal(b.ui.text.value, "", "nothing old");
  await go();
  assert.equal(b.ui.text.value, "新しい");
  assert.equal(b.ui.box.hidden, false);
});

test("the storage hangs: the newest text comes back all the same, and what was given up does not", async () => {
  const browser = fakeBrowser();
  const b = box(browser);
  b.show(GID);
  b.type("古い");
  mock.timers.tick(300);
  await calm();
  slow(browser.session);
  b.type("新しい");
  b.show(OTHER);
  await calm();
  b.show(GID);
  await after(SAVED_WITHIN);
  await calm();
  assert.equal(b.ui.text.value, "新しい");
  b.ui.cancel.fire("click");
  b.show(OTHER);
  b.show(GID);
  await after(SAVED_WITHIN);
  await calm();
  assert.equal(b.ui.text.value, "");
  // (and the box still opens)
  b.ui.open.fire("click");
  assert.equal(b.ui.box.hidden, false);
});

// ---- 4. The clock is set back

test("sent, not known, and the clock set back by hours: pressed again it is still one comment", async () => {
  const chrome = fakeBrowser().open();
  const talk = fakeTalk();
  let lost = true;
  const send = sender(chrome, async (args) => {
    talk.add(args); // (the first is written, and its answers never come)
    if (lost) throw Object.assign(new Error("timeout"), { code: "timeout" });
  });
  const what = () => ({ url: TASK, gid: GID, text: "はい", mine: talk.mine() });
  assert.deepEqual(await send(what()), { unknown: true });
  assert.equal(talk.comments.length, 1);
  mock.timers.setTime(NOW - 5 * HOUR);
  lost = false;
  assert.deepEqual(await send(what()), { ok: true });
  assert.equal(talk.comments.length, 1);
});

test("the clock set back: the newest drafts are still the ones that stay, and they go an hour later", async () => {
  const browser = fakeBrowser();
  const kept = drafts(browser.open());
  for (let i = 1; i <= KEPT; i++) {
    await kept.save(String(i), `文 ${i}`);
    mock.timers.tick(1000);
  }
  mock.timers.setTime(NOW - 2 * HOUR);
  const mine = { count: 1, last: "desk:00000000000000aa" };
  await kept.save("6", "文 6", mine);
  await kept.save("7", "文 7");
  await kept.save("8", "文 8");
  assert.deepEqual(Object.keys(browser.session.data).sort(), ["draft:4", "draft:5", "draft:6", "draft:7", "draft:8"]);
  assert.deepEqual(await kept.read("6"), { text: "文 6", mine });
  mock.timers.setTime(NOW + OLD + 10_000);
  assert.equal(await kept.read("6"), null);
});

// Attacks on the content script in Asana's pages (inline.js; Issue #436): a page that makes
// things that look like the frame, answers that are not of the expected kind, and an
// extension that goes away under it.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { asanaPage, runInline, scriptChrome } from "./asana.mjs";
import { ID, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

async function after(ms) {
  for (let left = ms; left > 0; left -= 100) {
    mock.timers.tick(Math.min(left, 100));
    await settled();
  }
}

async function open({ change = () => {}, answer } = {}) {
  const page = asanaPage("pane");
  change(page);
  const chrome = scriptChrome(answer ?? ((m) => (m.type === "inline" ? { show: ["task"] } : m.type === "ready" ? { put: true } : undefined)));
  runInline(page, chrome, TASK);
  await after(300);
  return { page, chrome, asked: (type) => chrome.sent.filter((m) => m.type === type) };
}

const remake = (page) => page.find(".TaskPaneBody").replaceWith(page.find(".TaskPaneBody").copy());

test("a frame of the page's own with the same title is left alone, and is not taken for ours", async () => {
  const p = await open({
    change: (page) => {
      const fake = page.h("iframe", "");
      fake.title = "inlineTitle";
      fake.src = "chrome-extension://dynamic/inline.html#task";
      const feed = page.find(".TaskPane-feed");
      feed.parentNode.insertBefore(fake, feed);
    },
  });
  const [fake, ours, ...more] = p.page.frames();
  assert.equal(more.length, 0);
  assert.equal(ours.nextElementSibling, p.page.find(".TaskPane-feed"));
  p.chrome.tell({ type: "size", at: "task", height: 120 });
  assert.equal(ours.style.height, "120px");
  assert.equal(fake.style.height, undefined);
  p.chrome.tell({ type: "inline", show: [] });
  await after(300);
  assert.deepEqual(p.page.frames(), [fake]);
});

test("something put between the frame and the feed again and again: it gives up, and writes no more", async () => {
  const p = await open();
  for (let i = 0; i < 20; i++) {
    const feed = p.page.find(".TaskPane-feed");
    feed.parentNode.insertBefore(p.page.h("div", "Other"), feed);
    await after(300);
  }
  assert.equal(p.page.frames().length, 0);
  assert.deepEqual(p.asked("placed").at(-1).at, []);
  const sent = p.chrome.sent.length;
  const drawn = p.page.drawn();
  for (let i = 0; i < 20; i++) {
    remake(p.page);
    await after(300);
  }
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.page.drawn(), drawn);
  assert.equal(p.chrome.sent.length, sent);
});

test("messages of another extension, or of a kind or a place not known, change nothing", async () => {
  const p = await open();
  const [frame] = p.page.frames();
  p.chrome.tell({ type: "inline", show: [] }, { id: "another" });
  p.chrome.tell({ type: "size", at: "task", height: 500 }, { id: "another" });
  p.chrome.tell({ type: "size", at: "task", height: 500 }, {});
  for (const at of ["__proto__", "toString", ["task"], undefined]) p.chrome.tell({ type: "size", at, height: 500 }, { id: ID });
  for (const height of [-1, 1.5, "500", NaN, Infinity, 641, 1e300, null]) p.chrome.tell({ type: "size", at: "task", height });
  p.chrome.tell(null);
  p.chrome.tell("inline");
  await after(300);
  assert.deepEqual(p.page.frames(), [frame]);
  assert.equal(frame.style.height, "0");
});

test("sending throws once the extension is gone: it stops quietly and takes its frame away", async () => {
  const p = await open();
  assert.equal(p.page.frames().length, 1);
  p.chrome.runtime.id = undefined;
  remake(p.page);
  await after(2000);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.page.observers.length, 0);
});

test("sending fails while the extension is still there: nothing breaks, and nothing is put", async () => {
  const p = await open({
    answer: (m) => {
      if (m.type === "inline") return { show: ["task"] };
      throw new Error("no receiver");
    },
  });
  await after(2000);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.page.observers.length, 2, "it goes on looking");
});

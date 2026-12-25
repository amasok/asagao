// The content script in Asana's pages (inline.js; Issue #436, design.md 2 and design-test.md):
// where it puts the frame, when it puts it again, and when it gives up.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { OPENED, asanaPage, runInline, scriptChrome } from "./asana.mjs";
import { settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

// after lets ms pass, in steps, so that what a timer started can set the next one.
async function after(ms) {
  for (let left = ms; left > 0; left -= 100) {
    mock.timers.tick(Math.min(left, 100));
    await settled();
  }
}

// open runs the script in a page of Asana. say has what the service worker answers: show,
// the places it lets, and put, whether there is something to show.
async function open({ opened = "pane", url = TASK, change = () => {}, say = {} } = {}) {
  const page = asanaPage(opened);
  change(page);
  const worker = { show: ["task"], put: true, ...say };
  const chrome = scriptChrome((m) => (m.type === "inline" ? { show: worker.show } : m.type === "ready" ? { put: worker.put } : undefined));
  const before = page.drawn();
  const location = runInline(page, chrome, url);
  await after(300);
  const asked = (type) => chrome.sent.filter((m) => m.type === type);
  return { page, chrome, worker, before, location, asked, placed: () => asked("placed").at(-1)?.at };
}

// remake is what Asana does to the detail: its body is made anew, without what was put in it.
const remake = (page) => page.find(".TaskPaneBody").replaceWith(page.find(".TaskPaneBody").copy());

test("however the task is opened, one frame goes right before the feed, and nothing else changes", async () => {
  for (const opened of Object.keys(OPENED)) {
    const p = await open({ opened });
    const [frame, ...more] = p.page.frames();
    assert.ok(frame && more.length === 0, opened);
    assert.equal(frame.nextElementSibling, p.page.find(".TaskPane-feed"), opened);
    assert.equal(frame.parentNode, p.page.find(".TaskPaneBody"), opened);
    assert.equal(frame.src, "chrome-extension://dynamic/inline.html#task");
    assert.equal(frame.title, "inlineTitle");
    assert.deepEqual({ ...frame.style, setProperty: undefined }, { setProperty: undefined, display: "block", width: "100%", height: "0", border: "0", "color-scheme": "light" });
    assert.equal(p.page.drawn(), p.before, opened);
    assert.deepEqual(p.chrome.sent, [{ type: "inline" }, { type: "ready", at: "task" }, { type: "placed", at: ["task"] }], opened);
  }
});

test("with a mark missing, or two of one, nothing is put, nothing is asked and the page is as it was", async () => {
  const marks = {
    "no pane": (p) => (p.find(".TaskPane").className = "TaskPaneNext"),
    "the pane is no dialog": (p) => (p.find(".TaskPane").attrs = {}),
    "the pane is not seen": (p) => (p.find(".TaskPane").shown = false),
    "what the pane is in is not seen": (p) => (p.find(".TaskPane").parentNode.shown = false),
    "two panes": (p) => p.body.append(p.find(".TaskPane").copy()),
    "no body": (p) => (p.find(".TaskPaneBody").className = "DynamicBorderScrollable"),
    "two bodies": (p) => p.find(".TaskPane").append(p.find(".TaskPaneBody").copy()),
    "no feed": (p) => (p.find(".TaskPane-feed").className = "TaskPane-stories"),
    "two feeds": (p) => p.find(".TaskPaneBody").append(p.h("div", "TaskPane-feed")),
    "the feed is not right in the body": (p) => p.find(".TaskPaneSubtasks").append(p.find(".TaskPane-feed")),
    "no footer": (p) => (p.find(".TaskPane-footerContainer").className = "TaskPane-composer"),
    "the footer is in the body": (p) => p.find(".TaskPaneBody").append(p.find(".TaskPane-footerContainer")),
    "the footer is outside the pane": (p) => p.body.append(p.find(".TaskPane-footerContainer")),
  };
  for (const [name, change] of Object.entries(marks)) {
    const p = await open({ change });
    await after(1000);
    assert.equal(p.page.frames().length, 0, name);
    assert.equal(p.page.drawn(), p.before, name);
    assert.deepEqual(p.chrome.sent, [{ type: "inline" }, { type: "placed", at: [] }], name);
  }
  // a pane that is not seen besides the one that is: that one has the frame
  const p = await open({ change: (page) => (page.body.append(page.find(".TaskPane").copy()).children.at(-1).shown = false) });
  assert.equal(p.page.frames().length, 1);
});

test("a mark that goes away takes the frame with it, and brings it back when it returns", async () => {
  const p = await open();
  const footer = p.page.find(".TaskPane-footerContainer");
  const pane = footer.parentNode;
  footer.remove();
  await after(300);
  assert.equal(p.page.frames().length, 0);
  assert.deepEqual(p.placed(), []);
  pane.append(footer);
  await after(300);
  assert.equal(p.page.frames().length, 1);
  assert.deepEqual(p.placed(), ["task"]);
});

test("no frame where the service worker lets none, gives no answer, or has nothing to show", async () => {
  for (const say of [{ show: [] }, { show: undefined }, { show: "task" }, { show: ["side", "project"] }, { put: false }, { put: undefined }, { put: "yes" }, { put: 1 }]) {
    const p = await open({ say });
    assert.equal(p.page.frames().length, 0, JSON.stringify(say));
    assert.equal(p.page.drawn(), p.before);
    assert.equal(p.asked("ready").length, "put" in say ? 1 : 0, JSON.stringify(say));
  }
});

test("where there was nothing to show it asks again after a minute, while the page is seen", async () => {
  const p = await open({ say: { put: false } });
  remake(p.page); // (however the page changes meanwhile)
  await after(59_000);
  assert.equal(p.asked("ready").length, 1);
  p.page.see("hidden");
  await after(120_000);
  remake(p.page);
  await after(300);
  assert.equal(p.asked("ready").length, 1, "not while it is not seen");
  p.worker.put = true;
  p.page.see("visible");
  await after(300);
  assert.equal(p.asked("ready").length, 2);
  assert.equal(p.page.frames().length, 1);
});

test("the body made anew gets the frame again; after 5 times in 10 seconds it gives up until another page", async () => {
  const p = await open();
  for (let i = 1; i <= 4; i++) {
    remake(p.page);
    await after(300);
    assert.equal(p.page.frames().length, 1, `put again ${i}`);
    assert.equal(p.page.frames()[0].parentNode, p.page.find(".TaskPaneBody"));
  }
  assert.equal(p.asked("ready").length, 1, "the same page is asked about once");
  remake(p.page);
  await after(300);
  assert.equal(p.page.frames().length, 0, "the 5th");
  assert.deepEqual(p.placed(), []);
  remake(p.page);
  await after(60_000);
  assert.equal(p.page.frames().length, 0, "it stays so");
  assert.equal(p.page.drawn(), p.before);

  p.location.href = OTHER;
  remake(p.page);
  await after(300);
  assert.equal(p.page.frames().length, 1, "another page");
  assert.deepEqual(p.placed(), ["task"]);
  // (the query alone is no other page)
  for (let i = 1; i <= 5; i++) {
    p.location.href = `${OTHER}?focus=${i}`;
    remake(p.page);
    await after(300);
  }
  assert.equal(p.page.frames().length, 0, "the query is the same page");
});

test("put again slowly, it gives up at the 20th time", async () => {
  const p = await open();
  for (let i = 1; i <= 19; i++) {
    remake(p.page);
    await after(3000); // (never 5 in 10 seconds)
    assert.equal(p.page.frames().length, 1, `put again ${i}`);
  }
  remake(p.page);
  await after(3000);
  assert.equal(p.page.frames().length, 0);
});

test("many changes of the page are looked at once in 200 ms, and a frame in its place costs no search", async () => {
  const p = await open();
  let searches = 0;
  const search = p.page.querySelectorAll;
  p.page.querySelectorAll = (q) => (searches++, search(q));
  for (let i = 0; i < 500; i++) p.page.find(".SpreadsheetGridScroller").append(p.page.h("div", "Row"));
  await after(1000);
  assert.equal(searches, 0);
  assert.equal(p.page.frames().length, 1);
});

test("Asana's theme changes: the frame is made anew in its colors, and that is no fight", async () => {
  const p = await open();
  for (let i = 0; i < 8; i++) {
    p.page.theme(i % 2 === 0);
    await after(300);
    const [frame, ...more] = p.page.frames();
    assert.equal(more.length, 0);
    assert.equal(frame.src, `chrome-extension://dynamic/inline.html#task${i % 2 === 0 ? ",dark" : ""}`);
    assert.equal(frame.style["color-scheme"], i % 2 === 0 ? "dark" : "light");
  }
  // a color that is not read is light
  p.page.theme(true, "color(srgb 1 1 1)");
  await after(300);
  assert.equal(p.page.frames()[0].src, "chrome-extension://dynamic/inline.html#task");
});

test("the height comes from the service worker only, within bounds; 0 takes the frame away", async () => {
  const p = await open();
  const frame = p.page.frames()[0];
  p.chrome.tell({ type: "size", at: "task", height: 212 });
  assert.equal(frame.style.height, "212px");
  for (const m of [
    { type: "size", at: "task", height: 641 },
    { type: "size", at: "task", height: -1 },
    { type: "size", at: "task", height: 1.5 },
    { type: "size", at: "task", height: "300" },
    { type: "size", at: "side", height: 300 },
    { type: "size", height: 300 },
    null,
  ]) {
    p.chrome.tell(m);
  }
  p.chrome.tell({ type: "size", at: "task", height: 300 }, { id: "another" });
  p.chrome.tell({ type: "size", at: "task", height: 0 }, { id: "another" });
  p.chrome.tell({ type: "inline", show: [] }, null);
  p.chrome.tell({ type: "inline", show: [] }, {});
  await after(300);
  assert.equal(frame.style.height, "212px");
  assert.equal(p.page.frames().length, 1);
  assert.equal(p.page.drawn(), p.before);

  // nothing to show any more: the frame goes, and the same page is not asked about at once
  p.chrome.tell({ type: "size", at: "task", height: 0 });
  remake(p.page);
  await after(1000);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.asked("ready").length, 1);
  await after(60_000);
  assert.equal(p.asked("ready").length, 2, "after a minute");
  assert.equal(p.page.frames().length, 1);

  // on another page it is asked at once
  p.location.href = OTHER;
  p.chrome.tell({ type: "size", at: "task", height: 0 });
  await after(300);
  assert.equal(p.asked("ready").length, 3);
  assert.equal(p.page.frames().length, 1);
});

test("told that no place may have a frame, it takes them away; told otherwise, it asks anew", async () => {
  const p = await open();
  p.chrome.tell({ type: "inline", show: [] });
  await after(300);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.page.drawn(), p.before);
  remake(p.page);
  await after(300);
  assert.equal(p.page.frames().length, 0);
  p.chrome.tell({ type: "inline", show: ["task"] });
  await after(300);
  assert.equal(p.page.frames().length, 1);
  assert.equal(p.asked("ready").length, 2);

  // (something local changed: where there is a frame, the frame reads for itself)
  p.chrome.tell({ type: "inline", show: ["task"] });
  await after(300);
  assert.equal(p.asked("ready").length, 2);
  assert.equal(p.page.frames().length, 1);
});

test("the extension is gone (loaded again): the frames are taken away and nothing is looked at any more", async () => {
  const p = await open();
  p.chrome.runtime.id = undefined;
  remake(p.page);
  await after(300);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.page.observers.length, 0);
  const sent = p.chrome.sent.length;
  remake(p.page);
  p.page.theme(true);
  p.chrome.tell({ type: "inline", show: ["task"] }, {});
  await after(120_000);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.chrome.sent.length, sent);
  assert.equal(p.page.drawn().replace("darkMode", "lightMode"), p.before);

  // gone before it began: nothing at all
  const page = asanaPage();
  const chrome = scriptChrome();
  chrome.runtime.id = undefined;
  runInline(page, chrome, TASK);
  await after(1000);
  assert.equal(page.frames().length, 0);
  assert.equal(page.observers.length, 0);
});

test("an answer that comes after the page moved on puts nothing for the page before", async () => {
  const page = asanaPage();
  const answers = [];
  const chrome = scriptChrome((m) => (m.type === "inline" ? { show: ["task"] } : m.type === "ready" ? new Promise((resolve) => answers.push(resolve)) : undefined));
  const location = runInline(page, chrome, TASK);
  await after(300);
  location.href = OTHER;
  remake(page);
  await after(300);
  assert.equal(answers.length, 2);
  answers[0]({ put: true }); // (of the page before)
  await after(300);
  assert.equal(page.frames().length, 0);
  answers[1]({ put: false });
  await after(300);
  assert.equal(page.frames().length, 0);
});

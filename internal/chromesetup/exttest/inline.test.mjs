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
  for (const say of [{ show: [] }, { show: undefined }, { show: "task" }, { show: ["later", "__proto__"] }, { put: false }, { put: undefined }, { put: "yes" }, { put: 1 }]) {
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

// ---- The page of a project and the sidebar (design.md 2.1, design-view.md 2)

const LIST = "https://app.asana.com/1/1/project/9/list/77";
const TOOLBAR = ".PageToolbarStructure";
const frameOf = (p, at) => p.page.frames().find((f) => f.src.split("#")[1].split(",")[0] === at);
const projects = (p) => p.page.find(".SidebarProjectsSection");

test("above the list: one frame right after the toolbar of the page of a project, and nothing else changes", async () => {
  const p = await open({ url: LIST, say: { show: ["project"] } });
  const [frame, ...more] = p.page.frames();
  assert.ok(frame && more.length === 0);
  assert.equal(frame.previousElementSibling, p.page.find(TOOLBAR));
  assert.equal(frame.nextElementSibling, p.page.find(".SpreadsheetGridScroller"), "the list comes below it");
  assert.equal(frame.src, "chrome-extension://dynamic/inline.html#project");
  assert.equal(frame.title, "inlineTitle");
  assert.equal(p.page.drawn(), p.before);
  assert.deepEqual(p.chrome.sent, [{ type: "inline" }, { type: "ready", at: "project" }, { type: "placed", at: ["project"] }]);
  // the toolbar as the last in its part: the frame is still right after it
  const q = await open({ url: LIST, say: { show: ["project"] }, change: (page) => page.find(".SpreadsheetGridScroller").remove() });
  assert.equal(q.page.frames()[0].previousElementSibling, q.page.find(TOOLBAR));
  assert.equal(q.page.frames()[0].nextElementSibling, null);
});

test("in the sidebar: one frame right after the group that has the projects, and nothing else changes", async () => {
  const p = await open({ say: { show: ["side"] } });
  const [frame, ...more] = p.page.frames();
  assert.ok(frame && more.length === 0);
  assert.equal(frame.previousElementSibling, projects(p));
  assert.equal(frame.parentNode, p.page.find(".SidebarModesSection"));
  assert.equal(frame.src, "chrome-extension://dynamic/inline.html#side");
  assert.equal(p.page.drawn(), p.before);
  assert.deepEqual(p.chrome.sent, [{ type: "inline" }, { type: "ready", at: "side" }, { type: "placed", at: ["side"] }]);
});

test("the three places each have their frame, and each only where the service worker has something to show", async () => {
  const all = await open({ say: { show: ["task", "project", "side"] } });
  assert.deepEqual(all.page.frames().map((f) => f.src.split("#")[1]).sort(), ["project", "side", "task"]);
  assert.deepEqual(all.placed(), ["task", "project", "side"]);
  assert.equal(all.page.drawn(), all.before);
  const chrome = scriptChrome((m) => (m.type === "inline" ? { show: ["task", "project", "side"] } : m.type === "ready" ? { put: m.at === "side" } : undefined));
  const page = asanaPage();
  runInline(page, chrome, TASK);
  await after(300);
  assert.deepEqual(page.frames().map((f) => f.src.split("#")[1]), ["side"]);
});

test("a mark of the list or of the sidebar missing, or two of one: nothing is put there, and nothing is asked", async () => {
  const marks = {
    project: {
      "no main part": (p) => (p.find(".FullWidthPageStructureWithDetailsOverlay-mainContent").className = "PageNext"),
      "the main part is not seen": (p) => (p.find(".FullWidthPageStructureWithDetailsOverlay-mainContent").shown = false),
      "two main parts": (p) => p.body.append(p.find(".FullWidthPageStructureWithDetailsOverlay-mainContent").copy()),
      "no toolbar": (p) => (p.find(TOOLBAR).className = "PageToolbar"),
      "two toolbars": (p) => p.find(".SpreadsheetGridScroller").append(p.h("div", "PageToolbarStructure")),
      "the toolbar is outside the main part": (p) => p.body.append(p.find(TOOLBAR)),
    },
    side: {
      "no group": (p) => (p.find(".SidebarProjectsSection").className = "SidebarProjectsSection"),
      "the group is no nav": (p) => (p.find(".SidebarProjectsSection").tagName = "div"),
      "no link to a project in a group": (p) => p.find(".SidebarProjectsSection").children.splice(0),
      "two groups with projects (as the favorites)": (p) => p.find(".SidebarCollapsibleSection").append(p.h("a", "", { href: "/1/1/project/11/list" })),
      "links without an address": (p) => p.find(".SidebarProjectsSection").children.forEach((a) => (a.attrs = {})),
    },
  };
  for (const [at, cases] of Object.entries(marks)) {
    for (const [name, change] of Object.entries(cases)) {
      const p = await open({ url: LIST, say: { show: [at] }, change });
      await after(1000);
      assert.equal(p.page.frames().length, 0, name);
      assert.equal(p.page.drawn(), p.before, name);
      assert.deepEqual(p.chrome.sent, [{ type: "inline" }, { type: "placed", at: [] }], name);
    }
  }
});

test("a task of the list is opened and closed: the frame above the list stays as it is, and nothing is asked", async () => {
  const p = await open({ url: LIST, say: { show: ["project"] } });
  const frame = p.page.frames()[0];
  for (const url of [TASK, OTHER, LIST]) {
    p.location.href = url;
    p.page.find(".TaskPaneBody").replaceWith(p.page.find(".TaskPaneBody").copy()); // (the detail is made anew)
    await after(300);
    assert.deepEqual(p.page.frames(), [frame], url);
  }
  assert.equal(p.asked("ready").length, 1);
  // the toolbar made anew with the frame still after it: the frame stays (it reads anew itself)
  p.location.href = "https://app.asana.com/1/1/project/10/list";
  p.page.find(TOOLBAR).replaceWith(p.page.find(TOOLBAR).copy());
  await after(300);
  assert.deepEqual([p.page.frames(), p.asked("ready").length], [[frame], 1]);
  // the whole part made anew, on the page of another project: it is asked about that one
  p.location.href = "https://app.asana.com/1/1/project/11/list";
  p.worker.put = false;
  const main = p.page.find(".FullWidthPageStructureWithDetailsOverlay-mainContent");
  main.replaceWith(main.copy());
  await after(300);
  assert.equal(p.asked("ready").length, 2);
  assert.equal(p.page.frames().length, 0);
});

test("the sidebar is asked about once, whatever page the tab goes to", async () => {
  const p = await open({ say: { show: ["side"], put: false } });
  for (const url of [OTHER, LIST, "https://app.asana.com/1/1/home"]) {
    p.location.href = url;
    remake(p.page);
    await after(300);
  }
  assert.equal(p.asked("ready").length, 1);
  p.worker.put = true;
  await after(60_000);
  assert.equal(p.asked("ready").length, 2, "again after a minute");
  assert.equal(p.page.frames().length, 1);
  // taken away by Asana on another page, it is put again without asking
  p.location.href = TASK;
  p.page.frames()[0].remove();
  await after(300);
  assert.deepEqual([p.asked("ready").length, p.page.frames().length], [2, 1]);
});

test("a sidebar folded to less than 160px has no frame; wide again, it has, and that is no fight", async () => {
  const p = await open({ say: { show: ["side"] } });
  for (let i = 0; i < 8; i++) {
    projects(p).resize(159);
    await after(300);
    assert.equal(p.page.frames().length, 0, `narrow ${i}`);
    projects(p).resize(160);
    await after(300);
    assert.equal(p.page.frames().length, 1, `wide ${i}`);
  }
  assert.equal(p.asked("ready").length, 1, "what there is to show did not change");
  assert.deepEqual(p.placed(), ["side"], "the place is there all along");
  assert.equal(p.page.drawn(), p.before);
  // narrow from the first: nothing is asked until it is wide
  const q = await open({ say: { show: ["side"] }, change: (page) => (page.find(".SidebarProjectsSection").width = 48) });
  assert.deepEqual([q.page.frames().length, q.asked("ready").length], [0, 0]);
  projects(q).resize(240);
  await after(300);
  assert.deepEqual([q.page.frames().length, q.asked("ready").length], [1, 1]);
  // the extension gone: the width is not watched any more
  q.chrome.runtime.id = undefined;
  q.page.body.append(q.page.h("div", "x"));
  await after(300);
  assert.equal(q.page.resizes.length, 0);
});

test("the frames above the list and in the sidebar take their height, and go when there is nothing to show", async () => {
  const p = await open({ url: LIST, say: { show: ["project", "side"] } });
  p.chrome.tell({ type: "size", at: "project", height: 170 });
  p.chrome.tell({ type: "size", at: "side", height: 96 });
  assert.deepEqual([frameOf(p, "project").style.height, frameOf(p, "side").style.height], ["170px", "96px"]);
  p.chrome.tell({ type: "size", at: "project", height: 0 });
  await after(300);
  assert.deepEqual(p.page.frames().map((f) => f.src.split("#")[1]), ["side"]);
  p.chrome.tell({ type: "size", at: "side", height: 0 });
  await after(300);
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.asked("ready").length, 2, "the same page is not asked about again at once");
  // in the dark, each frame has the colors of where it is
  const q = await open({ url: LIST, say: { show: ["project", "side"] }, change: (page) => page.theme(true) });
  assert.deepEqual(q.page.frames().map((f) => f.src.split("#")[1]).sort(), ["project,dark", "side,dark"]);
});

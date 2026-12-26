// Attacks on the frames above the list of a project and in the sidebar (Issue #436, 段 2):
// senders that are not what they look like, answers of another kind, marks of the page that
// come and go, and answers that come after the tab went on.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { serve } from "../extension/inline-worker.js";
import { start } from "../extension/inline-page.js";
import { asanaPage, runInline, scriptChrome } from "./asana.mjs";
import { ID, OWN, fakeBrowser, fakeChrome, frameDocument, realTexts, sample, settled } from "./fakes.mjs";

const LIST = "https://app.asana.com/1/1/project/9/list";
const LIST2 = "https://app.asana.com/1/1/project/10/list";
const LIST3 = "https://app.asana.com/1/1/project/11/list";
const TAB = { id: 7, windowId: 3, url: LIST };

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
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

// ---- The service worker

const script = (tab = TAB) => ({ id: ID, frameId: 0, origin: "https://app.asana.com", url: tab.url, tab });
const frame = (tab = TAB, at = "project") => ({ id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#${at}`, tab });

function worker({ give, tab = TAB } = {}) {
  const chrome = fakeBrowser().open();
  const w = { chrome, asked: [], told: [] };
  chrome.tab = { ...tab };
  chrome.tabs.get = async () => ({ ...chrome.tab });
  chrome.tabs.query = async () => [{ id: 7 }];
  chrome.tabs.sendMessage = async (id, m) => void w.told.push(m);
  serve(chrome, async (cmd, args) => {
    w.asked.push([cmd, args]);
    return give ? give(cmd, args) : sample(cmd === "local" ? "local" : "page-project");
  });
  w.send = async (m, sender) => {
    let answer;
    let done = false;
    const kept = chrome.runtime.onMessage.fire(m, sender, (a) => ((answer = a), (done = true))).some((r) => r === true);
    if (!kept) return undefined;
    for (let i = 0; i < 100 && !done; i++) await settled();
    return answer;
  };
  return w;
}

test("a content script cannot read or size, and a frame cannot say ready or placed, for the new places", async () => {
  const w = worker();
  for (const at of ["project", "side"]) {
    assert.equal(await w.send({ type: "read", at }, script()), undefined);
    await w.send({ type: "size", at, height: 100 }, script());
    assert.equal(await w.send({ type: "ready", at }, frame(TAB, at)), undefined);
    await w.send({ type: "placed", at: [at] }, frame(TAB, at));
  }
  await calm();
  assert.deepEqual([w.asked, w.told, w.chrome.storage.session.data], [[], [], {}]);
});

test("a place that is none, a tab that is not on Asana, a setting off, hidden, or nothing to be read: asagao is not asked", async () => {
  const odd = ["__proto__", "constructor", "toString", "hasOwnProperty", "Side", "side ", "", null, 1, ["side"], { toString: () => "side" }, undefined];
  const w = worker();
  for (const at of odd) {
    assert.deepEqual(await w.send({ type: "ready", at }, script()), { put: false }, String(at));
    assert.equal(await w.send({ type: "read", at }, frame()), undefined, String(at));
  }
  assert.deepEqual(w.asked, []);

  for (const url of ["https://app.asana.com.evil.example/x", "http://app.asana.com/", "chrome://newtab", "", undefined]) {
    const away = worker({ tab: { ...TAB, url } });
    for (const at of ["project", "side"]) {
      assert.deepEqual(await away.send({ type: "ready", at }, script({ ...TAB, url })), { put: false }, `${at} ${url}`);
      assert.equal(await away.send({ type: "read", at }, frame({ ...TAB, url }, at)), undefined);
    }
    assert.deepEqual(away.asked, []);
  }

  const cases = {
    off: async (x) => x.chrome.storage.local.set({ inlineProject: false, inlineSide: false }),
    hidden: async (x) => x.chrome.storage.local.set({ hidden: true }),
    "not read": async (x) => (x.chrome.storage.local.fail.get = true),
  };
  for (const [name, change] of Object.entries(cases)) {
    const x = worker();
    await change(x);
    await calm();
    for (const at of ["project", "side"]) {
      assert.deepEqual(await x.send({ type: "ready", at }, script()), { put: false }, `${name} ${at}`);
      const read = await x.send({ type: "read", at }, frame(TAB, at));
      assert.deepEqual(read, { off: true, tabId: 7, windowId: 3 }, `${name} ${at}`);
    }
    assert.deepEqual(x.asked, [], name);
  }
});

test("an answer of another kind, or a broken one, is never yes, and the content script gets only yes or no", async () => {
  const bad = {
    project: [sample("page-task"), sample("page-none"), sample("local"), null, "x", 5, {}, { kind: "project" }, { kind: "project", project: null }, { kind: "project", project: { tasks_total: "3", sections: "x" } }, { kind: "project", project: { tasks_total: -1, sections: [null, 7] } }, { kind: "project", project: { anchored: [{ gid: "1" }], anchored_total: 9 } }],
    side: [sample("page-project"), null, "x", 5, {}, { projects: null }, { projects: "abc" }, { projects: { length: 3 } }, { projects: [null, 5, "x"] }, { projects: [], projects_total: 9 }],
  };
  for (const [at, list] of Object.entries(bad)) {
    for (const data of list) {
      const w = worker({ give: () => data });
      assert.deepEqual(await w.send({ type: "ready", at }, script()), { put: false }, `${at} ${JSON.stringify(data)?.slice(0, 80)}`);
    }
    const failing = worker({ give: () => Promise.reject(Object.assign(new Error("/Users/x secret"), { code: "busy" })) });
    let got;
    failing.chrome.runtime.onMessage.fire({ type: "ready", at }, script(), (a) => (got = a));
    await after(14_000); // (it is read again a few times first)
    await calm();
    assert.deepEqual(got, { put: false }, at);
  }
});

test("an address, or what to ask, that a frame names is not read", async () => {
  const w = worker();
  await w.send({ type: "read", at: "project", url: LIST2, of: "task", cmd: "pull_task", args: { url: LIST2 } }, frame());
  await w.send({ type: "read", at: "side", url: LIST2, cmd: "pull_task" }, frame(TAB, "side"));
  assert.deepEqual(w.asked, [
    ["page", { url: LIST, of: "project" }],
    ["local", undefined],
  ]);
});

// ---- The content script

const HEADS = { project: ".PageToolbarStructure", side: ".SidebarProjectsSection" };

async function inPage({ show = ["task", "project", "side"], url = "https://app.asana.com/1/1/project/9/task/1200000000000001" } = {}) {
  const page = asanaPage();
  const w = { show, put: true };
  const chrome = scriptChrome((m) => (m.type === "inline" ? { show: w.show } : m.type === "ready" ? { put: w.put } : undefined));
  const location = runInline(page, chrome, url);
  await after(300);
  return { page, chrome, location, worker: w, asked: () => chrome.sent.filter((m) => m.type === "ready").length };
}

test("frames taken away again and again: it gives up all, watches no width and asks no more", async () => {
  const p = await inPage();
  assert.equal(p.page.frames().length, 3);
  for (let i = 0; i < 10; i++) {
    for (const f of p.page.frames()) f.remove();
    await after(300);
  }
  assert.equal(p.page.frames().length, 0);
  assert.equal(p.page.resizes.length, 0);
  assert.deepEqual(p.chrome.sent.filter((m) => m.type === "placed").at(-1).at, []);
  const asked = p.asked();
  await after(130_000);
  assert.deepEqual([p.page.frames().length, p.asked()], [0, asked]);
});

test("one width is watched however often the sidebar is made anew, goes away, or is turned off and on", async () => {
  const p = await inPage({ show: ["side"] });
  const nav = () => p.page.find(HEADS.side);
  for (let i = 0; i < 4; i++) {
    nav().replaceWith(nav().copy());
    await after(3000);
    assert.equal(p.page.resizes.length, 1, `made anew ${i}`);
    assert.deepEqual(p.page.resizes[0].targets, [nav()]);
    for (const show of [[], ["side"]]) {
      p.chrome.tell({ type: "inline", show });
      await after(300);
      assert.equal(p.page.resizes.length, show.length, `show ${show}`);
    }
    await after(12_000);
  }
  const gone = nav();
  gone.remove();
  await after(300);
  assert.deepEqual([p.page.frames().length, p.page.resizes.length], [0, 0]);
});

test("a narrow sidebar and back, many times over a long time, is never a fight, also with the other frames", async () => {
  const p = await inPage();
  for (let i = 0; i < 30; i++) {
    p.page.find(HEADS.side).resize(i % 2 === 0 ? 0 : 159.9);
    await after(300);
    assert.equal(p.page.frames().length, 2, `narrow ${i}`);
    p.page.find(HEADS.side).resize(240);
    await after(300);
    assert.equal(p.page.frames().length, 3, `wide ${i}`);
  }
});

// ---- The page in the frame

async function inFrame(at, { say, stored, fail = {}, url = LIST } = {}) {
  const browser = fakeBrowser();
  if (stored !== undefined) await browser.local.set({ inlineFolded: stored });
  Object.assign(browser.local.fail, fail);
  const chrome = browser.open({ ui: "ja", messages: realTexts("ja") });
  chrome.tab = { ...TAB, url };
  chrome.sidePanel = { open: async () => {} };
  const w = { say: say ?? (at === "side" ? { local: sample("local") } : { page: sample("page-project") }), sizes: [], reads: 0 };
  chrome.runtime.sendMessage = async (m) => {
    if (m.type === "size") return void w.sizes.push(m.height);
    w.reads++;
    const got = typeof w.say === "function" ? await w.say() : w.say;
    return got && typeof got === "object" ? { tabId: 7, windowId: 3, ...got } : got;
  };
  const document = frameDocument({ hash: `#${at}` });
  start(document, chrome);
  await calm();
  return {
    browser,
    chrome,
    document,
    worker: w,
    get text() {
      return document.main.textContent;
    },
    async go(next) {
      chrome.tab.url = next;
      chrome.tabs.onUpdated.fire(7, { url: next });
      await calm();
    },
  };
}

// projectPage is the sample with that many local tasks in one section, each with name(i).
function projectPage(n, name = (i) => `T${i};`, total = n) {
  const page = sample("page-project");
  page.project.sections = [{ name: "S", tasks: Array.from({ length: n }, (_, i) => ({ gid: `desk:${i.toString(16).padStart(16, "0")}`, name: name(i) })) }];
  page.project.tasks_total = total;
  return page;
}

const bad = '<img src=x onerror=alert(1)><script>1</script>\u001b[31m\u0000\u202e';

test("above the list: none, the most that is listed and one more, and names that look like markup", async () => {
  const none = await inFrame("project", { say: { page: projectPage(0) } });
  assert.deepEqual([none.text, none.worker.sizes], ["", [0]]);
  const five = await inFrame("project", { say: { page: projectPage(5) } });
  assert.equal(five.text.match(/T\d+;/g).length, 5);
  const six = await inFrame("project", { say: { page: projectPage(6) } });
  assert.equal(six.text.match(/T\d+;/g).length, 5);
  const many = await inFrame("project", { say: { page: projectPage(5000, (i) => `${bad}T${i};${"長".repeat(1000)}`, 1e9) } });
  assert.equal(many.text.match(/T\d+;/g).length, 5);
  assert.ok(many.text.includes(bad));
  for (const tag of ["img", "script"]) assert.equal(many.document.querySelectorAll(tag).length, 0, tag);
});

test("in the sidebar: the most that is listed and one more; what is no local project opens nothing by its gid", async () => {
  const projects = (n) => Array.from({ length: n }, (_, i) => ({ gid: `desk:${i.toString(16).padStart(16, "0")}`, name: `P${i};`, open: i }));
  const eight = await inFrame("side", { say: { local: { projects: projects(8), projects_total: 8 } } });
  assert.equal(eight.text.match(/P\d+;/g).length, 8);
  assert.equal(eight.document.querySelectorAll("button").length, 8);
  const nine = await inFrame("side", { say: { local: { projects: projects(9), projects_total: 9 } } });
  assert.equal(nine.text.match(/P\d+;/g).length, 8);
  assert.equal(nine.document.querySelectorAll("button").length, 9, "and one for the rest");

  const odd = await inFrame("side", { say: { local: { projects: [{ gid: "1200000000000009", name: bad, open: -1 }, { gid: "desk:../x", name: "", open: "3" }], projects_total: -5 } } });
  assert.ok(odd.text.includes(bad));
  assert.equal(odd.document.querySelectorAll("button").length, 0);
  assert.equal(odd.document.querySelectorAll("img").length, 0);
});

test("an answer that is not of the frame's place shows nothing", async () => {
  const says = {
    project: [{ page: sample("page-task") }, { page: sample("page-none") }, { local: sample("local") }, { page: null }, { page: "x" }, {}],
    side: [{ page: sample("page-project") }, { local: null }, { local: "x" }, { local: { projects: "x" } }, {}],
  };
  for (const [at, list] of Object.entries(says)) {
    for (const say of list) {
      const p = await inFrame(at, { say });
      assert.deepEqual([p.text, p.worker.sizes], ["", [0]], `${at} ${JSON.stringify(say).slice(0, 80)}`);
    }
  }
});

test("a fold kept as anything but true is not folded; a storage that fails still shows and folds", async () => {
  for (const stored of ["true", 1, {}, [true], null]) {
    const p = await inFrame("project", { stored });
    assert.ok(p.document.querySelectorAll("button").find((b) => b.textContent === "▾"), JSON.stringify(stored));
  }
  const p = await inFrame("project", { fail: { get: true, set: true } });
  const open = p.text.length;
  assert.ok(open > 0);
  p.document.button("▾").click();
  await calm();
  assert.ok(p.text.length < open && p.text.length > 0);
  p.document.button("▸").click();
  await calm();
  assert.equal(p.text.length, open);
});

test("the address changes again and again: a late answer of a page before is not shown, and a failure takes the old away", async () => {
  const p = await inFrame("project", { say: { page: projectPage(1, () => "of-A;") } });
  const waiting = [];
  p.worker.say = () => new Promise((resolve) => waiting.push(resolve));
  await p.go(LIST2);
  await p.go(LIST3);
  await p.go(LIST2);
  assert.ok(p.text.includes("of-A;"), "kept until the answer is there");
  assert.equal(waiting.length, 1, "one at a time");
  waiting.shift()({ page: projectPage(1, () => "of-B-late;") });
  await calm();
  assert.ok(!p.text.includes("of-B-late;"), p.text);
  assert.equal(waiting.length, 1);
  waiting.shift()({ error: "busy" });
  await calm();
  assert.equal(p.text, "");
  assert.equal(p.worker.sizes.at(-1), 0);
});

test("hidden while the old list is kept: it goes at once, and the answer on its way is dropped", async () => {
  const p = await inFrame("project");
  const waiting = [];
  p.worker.say = () => new Promise((resolve) => waiting.push(resolve));
  await p.go(LIST2);
  await p.browser.local.set({ hidden: true });
  await calm();
  assert.equal(p.text, "");
  waiting.shift()({ page: projectPage(1, () => "late;") });
  await calm();
  assert.equal(p.text, "");
});

// ---- Each place gives up by itself

test("all three frames taken away together 4 times: each is put again (5 times in 10 seconds is each place's own)", async () => {
  const p = await inPage();
  for (let i = 0; i < 4; i++) {
    for (const f of p.page.frames()) f.remove();
    await after(300);
    assert.equal(p.page.frames().length, 3, `taken away ${i + 1} times`);
  }
  assert.deepEqual(p.chrome.sent.filter((m) => m.type === "placed").at(-1).at, ["task", "project", "side"]);
});

test("only the frame of the sidebar is taken away again and again: the others stay, and are still said to be placed", async () => {
  const p = await inPage();
  const others = p.page.frames().filter((f) => !f.src.includes("#side"));
  assert.equal(others.length, 2);
  for (let i = 0; i < 10; i++) {
    for (const f of p.page.frames()) if (f.src.includes("#side")) f.remove();
    await after(300);
  }
  assert.deepEqual(p.page.frames(), others); // (the same frames: not put anew)
  assert.equal(p.page.resizes.length, 0);
  assert.deepEqual(p.chrome.sent.filter((m) => m.type === "placed").at(-1).at, ["task", "project"]);
});

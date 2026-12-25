// The page in the frame inside Asana's page (inline-page.js and the inline view; Issue #436,
// design.md 3 to 5, design-view.md 1): what it shows, when it reads, and when it shows nothing.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { BUSY, MAX_HEIGHT, REREAD, start } from "../extension/inline-page.js";
import { OWN, fakeBrowser, frameDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const LIST = "https://app.asana.com/1/1/project/9/list";
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const calm = async () => {
  for (let i = 0; i < 5; i++) await settled();
};

// open starts the page in a frame. worker.say is what the service worker answers to "read"
// (a function, or the answer); reads are those asked for, sizes the heights told.
async function open(options = {}) {
  const { ui = "ja", frame = {}, browser = fakeBrowser() } = options;
  const chrome = browser.open({ ui, messages: realTexts(ui) });
  chrome.tab = { id: 7, windowId: 3, url: TASK };
  const worker = { say: "say" in options ? options.say : { page: sample("page-task") }, reads: [], sizes: [], other: [], adds: [] };
  worker.add = async (m) => {
    worker.adds.push(m);
    return typeof options.add === "function" ? options.add(m, worker.adds.length) : (options.add ?? { ok: true });
  };
  chrome.runtime.sendMessage = async (m) => {
    if (m.type === "size") return void worker.sizes.push(m);
    if (m.type === "build") return "build" in options ? options.build : "dev";
    if (m.type === "add") return worker.add(m);
    if (m.type !== "read") return void worker.other.push(m);
    worker.reads.push(m);
    const got = typeof worker.say === "function" ? await worker.say(m) : worker.say;
    return got && typeof got === "object" ? { tabId: 7, windowId: 3, ...got } : got;
  };
  const panels = [];
  chrome.sidePanel = { open: async (o) => void panels.push(o) };
  const document = frameDocument(frame);
  start(document, chrome);
  await calm();
  return {
    browser,
    chrome,
    document,
    worker,
    panels,
    get text() {
      return document.main.textContent;
    },
    async after(ms) {
      for (let left = ms; left > 0; left -= 1000) {
        mock.timers.tick(Math.min(left, 1000));
        await calm();
      }
    },
    async go(url) {
      chrome.tab.url = url;
      chrome.tabs.onUpdated.fire(7, { url });
      await calm();
    },
    async press(label) {
      const b = document.button(label);
      assert.ok(b, `no button ${label} in ${document.body.textContent}`);
      b.click();
      await calm();
    },
  };
}

test("it shows the local subtasks and the last of the conversation, and asks with the name of its place only", async () => {
  const p = await open();
  assert.deepEqual(p.worker.reads, [{ type: "read", at: "task" }]);
  assert.equal(p.document.documentElement.dataset.theme, "light");
  assert.equal(p.document.documentElement.lang, "ja");
  const section = p.document.querySelectorAll("section")[0];
  assert.equal(section.attributes["aria-label"], "asagao のローカルの欄");
  assert.equal(p.document.querySelectorAll("h2")[0].textContent, "ローカル");
  // the subtasks not done first, each with whose it is; the conversation with the oldest first
  const order = ["自分だけに見えます", "パネルで全部見る", "英語の画面の文字数を測る", "AI", "レビューで見せる画面を撮る", "あなた", "文言の一覧を作る", "一覧ができたら教えてください。", "AI claude", "返事待ち", "「Sign in」にそろえてよいですか。", "ローカルに書く", "結び付けた PR $N$ 件 2", "パネルで見る"]; // (the stand-in puts the number after the text)
  let at = 0;
  for (const s of order) {
    const found = p.text.indexOf(s, at);
    assert.ok(found >= 0, `${s} after ${p.text.slice(0, at)} in ${p.text}`);
    at = found + s.length;
  }
  assert.ok(!p.text.includes("ほかに"), "nothing is left out");
  // times are told as in the panel, with the time itself when pointed at
  const times = p.document.querySelectorAll("time");
  assert.deepEqual(times.map((t) => t.textContent), ["1 時間前", "12 分前"]);
  assert.ok(times[0].title.includes("2026"));
  // how high it is is told once it is known, and again only when it changes
  assert.deepEqual(p.worker.sizes, []);
  p.document.resize(211.2);
  p.document.resize(211.4);
  p.document.resize(300);
  p.document.resize(MAX_HEIGHT + 500);
  assert.deepEqual(p.worker.sizes.map((m) => m.height), [212, 300, MAX_HEIGHT]);
  assert.deepEqual(p.worker.sizes[0], { type: "size", at: "task", height: 212 });
  assert.deepEqual(p.worker.other, []);
});

test("in English, and dark when the frame is told so", async () => {
  const p = await open({ ui: "en", frame: { hash: "#task,dark" } });
  assert.equal(p.document.documentElement.dataset.theme, "dark");
  for (const s of ["Local", "Only you see this", "See all in the panel", "$N$ linked pull requests 2", "See in the panel"]) assert.ok(p.text.includes(s), s);
});

test("more than it lists: 5 subtasks, 3 comments, and how many more the panel has", async () => {
  const page = sample("page-task");
  page.task.subtasks = Array.from({ length: 8 }, (_, i) => ({ gid: `desk:00000000000000a${i}`, name: `サブタスク${i}`, completed: i < 2 }));
  page.task.subtasks_total = 12;
  page.task.comments = Array.from({ length: 6 }, (_, i) => ({ by: "あなた", at: "2026-12-24T08:00:00Z", text: `発言${i}`, cut: i === 5 }));
  page.task.comments_total = 9;
  page.task.pulls = [];
  page.task.pulls_total = 0;
  const p = await open({ say: { page } });
  for (const i of [2, 3, 4, 5, 6]) assert.ok(p.text.includes(`サブタスク${i}`), i);
  for (const i of [0, 1, 7]) assert.ok(!p.text.includes(`サブタスク${i}`), i);
  assert.ok(!p.text.includes("発言2") && p.text.indexOf("発言3") < p.text.indexOf("発言4") && p.text.indexOf("発言4") < p.text.indexOf("発言5"));
  assert.ok(p.text.includes("ほかに $N$ 件 13"), p.text); // (7 subtasks and 6 comments)
  assert.ok(!p.text.includes("結び付けた PR"));
  // a text the host cut says so; one that fits has the button hidden
  const more = p.document.querySelectorAll("button").filter((b) => b.textContent === "続きはパネルで");
  assert.deepEqual(more.map((b) => b.hidden), [true, true, false]);

  // only pull requests
  const only = sample("page-task");
  Object.assign(only.task, { subtasks: [], subtasks_total: 0, comments: [], comments_total: 0, awaiting: false });
  const q = await open({ say: { page: only } });
  assert.ok(q.text.includes("結び付けた PR $N$ 件 2") && !q.text.includes("返事"), q.text);
});

test("anywhere but right in a page of Asana, or told a place it does not know, it does nothing", async () => {
  const frames = {
    "a tab of its own": { top: "itself" },
    "in another site": { above: ["https://evil.example"] },
    "in a frame of another site in Asana": { above: ["https://evil.example", "https://app.asana.com"] },
    "in Asana in another site": { above: ["https://app.asana.com", "https://evil.example"] },
    "in nothing": { above: [] },
    "no place": { hash: "" },
    "a place of later": { hash: "#marks" },
    "an unknown place": { hash: "#__proto__" },
    "an unknown color": { hash: "#task,light" },
    "more than place and color": { hash: "#task,dark,x" },
  };
  for (const [name, frame] of Object.entries(frames)) {
    const p = await open({ frame });
    p.chrome.storage.session.set({ rev: "2" });
    p.chrome.tabs.onUpdated.fire(7, { url: OTHER });
    await p.after(REREAD * 2);
    assert.deepEqual([p.worker.reads, p.worker.sizes, p.text], [[], [], ""], name);
  }
});

test("nothing local, or nothing for this place: nothing is shown and the frame is said to be empty", async () => {
  for (const page of [sample("page-none"), sample("page-task-absent"), sample("page-project"), { kind: "task" }, null, "task", { kind: "task", task: "x" }]) {
    const p = await open({ say: { page } });
    assert.equal(p.text, "", JSON.stringify(page));
    assert.deepEqual(p.worker.sizes, [{ type: "size", at: "task", height: 0 }]);
  }
});

test("turned off, moved, failed: nothing new is shown, and why is not said", async () => {
  for (const say of [{ off: true }, { error: "no_store" }, { error: "unreachable" }, undefined, null, "page", { busy: true, page: sample("page-task") }]) {
    const p = await open({ say });
    assert.equal(p.text, "", String(JSON.stringify(say)));
    if (say?.busy) continue; // (it waits to read once more)
    assert.equal(p.worker.sizes.at(-1)?.height, 0, String(JSON.stringify(say)));
  }
  // what was shown of the same page stays when a later reading fails; off, it goes
  const p = await open();
  const before = p.text;
  p.worker.say = { error: "timeout" };
  await p.after(REREAD);
  assert.equal(p.worker.reads.length, 2);
  assert.equal(p.text, before);
  assert.deepEqual(p.worker.sizes, []);
  assert.ok(!p.text.includes("timeout"));
  p.worker.say = undefined;
  await p.after(REREAD);
  assert.equal(p.text, before);
  p.worker.say = { off: true };
  await p.after(REREAD);
  assert.equal(p.text, "");
  assert.equal(p.worker.sizes.at(-1).height, 0);
});

test("moved while it read: it reads again, three times at most", async () => {
  const p = await open({ say: { moved: true } });
  assert.equal(p.worker.reads.length, 4);
  assert.equal(p.text, "");
  let n = 0;
  const q = await open({ say: () => (++n === 1 ? { moved: true } : { page: sample("page-task") }) });
  assert.equal(q.worker.reads.length, 2);
  assert.ok(q.text.includes("ローカル"));
});

test("asked too often: once more after 5 seconds, and then not until the next time", async () => {
  const p = await open({ say: { busy: true } });
  assert.deepEqual(p.worker.sizes, [], "the frame stays for the second reading");
  await p.after(BUSY - 1000);
  assert.equal(p.worker.reads.length, 1);
  await p.after(1000);
  assert.equal(p.worker.reads.length, 2);
  assert.equal(p.worker.sizes.at(-1).height, 0);
  await p.after(REREAD - 1000);
  assert.equal(p.worker.reads.length, 2);
  p.worker.say = { page: sample("page-task") };
  await p.after(1000);
  assert.equal(p.worker.reads.length, 3);
  assert.ok(p.text.includes("ローカル"));
});

test("the tab goes to another page: what is shown goes at once, before anything is read", async () => {
  const p = await open();
  let answer;
  p.worker.say = () => new Promise((resolve) => (answer = resolve));
  await p.go(OTHER);
  assert.equal(p.text, "", "at once");
  assert.deepEqual(p.worker.sizes, [{ type: "size", at: "task", height: 0 }]);
  assert.equal(p.worker.reads.length, 2);
  answer({ page: sample("page-task-other") });
  await calm();
  assert.ok(p.text.includes("手元で調べる") && !p.text.includes("文言の一覧を作る"));

  // the query or the fragment alone is no other page: nothing is read, nothing goes
  const before = p.text;
  for (const url of [`${OTHER}?focus=true`, `${OTHER}#x`, OTHER]) await p.go(url);
  p.chrome.tabs.onUpdated.fire(7, { status: "complete" });
  p.chrome.tabs.onUpdated.fire(8, { url: TASK }); // (another tab)
  await calm();
  assert.equal(p.worker.reads.length, 2);
  assert.equal(p.text, before);
});

test("an answer asked for before the tab moved on is not shown", async () => {
  const p = await open();
  const answers = [];
  p.worker.say = () => new Promise((resolve) => answers.push(resolve));
  p.chrome.storage.session.set({ rev: "2" }); // it reads
  await calm();
  await p.go(OTHER); // and the tab moves on meanwhile
  assert.equal(p.text, "");
  answers[0]({ page: sample("page-task") }); // (of the page before)
  await calm();
  assert.equal(p.text, "", "the page before is not shown");
  assert.equal(answers.length, 2, "it reads again");
  answers[1]({ page: sample("page-task-other") });
  await calm();
  assert.ok(p.text.includes("手元で調べる"));
});

test("hidden: what is shown goes at once, also what is on its way", async () => {
  for (const how of ["storage", "session", "message"]) {
    const p = await open();
    const answers = [];
    p.worker.say = () => new Promise((resolve) => answers.push(resolve));
    p.chrome.storage.session.set({ rev: "2" });
    await calm();
    if (how === "storage") await p.chrome.storage.local.set({ hidden: true });
    else if (how === "session") await p.chrome.storage.session.set({ hidden: true });
    else p.chrome.runtime.onMessage.fire({ type: "hide", unsaved: true }, OWN, () => {});
    assert.equal(p.text, "", how);
    assert.equal(p.worker.sizes.at(-1).height, 0, how);
    answers[0]({ page: sample("page-task") });
    await calm();
    assert.equal(p.text, "", `${how}: what was on its way`);
    answers[1]?.({ off: true });
    await calm();
    assert.equal(p.text, "", how);
  }
  // (the content script cannot hide it, nor anybody else)
  const p = await open();
  p.chrome.runtime.onMessage.fire({ type: "hide" }, { id: OWN.id, origin: "https://app.asana.com", frameId: 0 }, () => {});
  p.chrome.runtime.onMessage.fire({ type: "hide" }, { id: "another", origin: OWN.origin }, () => {});
  assert.ok(p.text.includes("ローカル"));
});

test("it reads again when a panel says something changed, each minute, and when it is seen again; the same is not drawn anew", async () => {
  const p = await open();
  const drawn = p.document.querySelectorAll("section")[0];
  const list = p.document.querySelectorAll("ul")[0];
  await p.chrome.storage.session.set({ rev: "2" });
  await calm();
  assert.equal(p.worker.reads.length, 2);
  await p.chrome.storage.session.set({ turn: {}, goto: {}, "placed:7": [] });
  await p.chrome.storage.local.set({ rev: "x", badge: false });
  await calm();
  assert.equal(p.worker.reads.length, 2);
  await p.after(REREAD);
  assert.equal(p.worker.reads.length, 3);
  assert.equal(p.document.querySelectorAll("section")[0], drawn, "the same elements");
  assert.deepEqual(p.document.querySelectorAll("time").map((t) => t.textContent), ["1 時間前", "13 分前"]);

  p.document.see("hidden");
  await p.chrome.storage.session.set({ rev: "3" });
  await p.after(REREAD * 3);
  assert.equal(p.worker.reads.length, 3, "not while it is not seen");
  const changed = sample("page-task");
  changed.task.comments.push({ by: "AI claude", ai: true, at: "2026-12-24T09:00:00Z", text: "直しました。" });
  changed.task.comments_total = 3;
  p.worker.say = { page: changed };
  p.document.see("visible");
  await calm();
  assert.equal(p.worker.reads.length, 4);
  assert.ok(p.text.includes("直しました。"));
  // (the frame of the box to write in stays; what is in it but the box is made anew)
  assert.notEqual(p.document.querySelectorAll("ul")[0], list);
});

test("a press opens the panel of its window, and leaves where to go: the kind and a local gid, no name", async () => {
  const p = await open();
  await p.press("パネルで全部見る");
  assert.deepEqual(p.panels, [{ windowId: 3 }]);
  assert.deepEqual(p.browser.session.data.goto, { windowId: 3, kind: "page", at: now });
  await p.press("英語の画面の文字数を測る");
  assert.deepEqual(p.browser.session.data.goto, { windowId: 3, kind: "desk", gid: "desk:00000000000000e2", at: now });
  await p.press("パネルで見る");
  assert.equal(p.browser.session.data.goto.kind, "page");
  assert.equal(p.panels.length, 3);
  assert.ok(!JSON.stringify(p.browser.session.data).includes("英語"));
  assert.deepEqual(p.worker.other, []);

  // a subtask that is not local cannot be pressed; before the window is known nothing opens
  const page = sample("page-task");
  page.task.subtasks[1].gid = "1200000000000077";
  const q = await open({ say: () => ({ page, windowId: "3" }) });
  assert.equal(q.document.button("英語の画面の文字数を測る"), undefined);
  await q.press("パネルで全部見る");
  assert.deepEqual([q.panels, q.browser.session.data.goto], [[], undefined]);

  // the panel cannot be opened, the storage cannot be written: nothing breaks
  const r = await open();
  r.chrome.sidePanel.open = () => {
    throw new Error("no gesture");
  };
  r.browser.session.fail.set = true;
  await r.press("パネルで全部見る");
  assert.ok(r.text.includes("ローカル"));
});

test("names and texts of any kind stay texts", async () => {
  const bad = ['<img src=x onerror=alert(1)>', "<script>alert(1)</script>", '"><iframe src=javascript:alert(1)>', "\u202e反対向き", "javascript:alert(1)", "a".repeat(5000), "__proto__", "\u0000\u001b[31m"];
  for (const s of bad) {
    const page = sample("page-task");
    page.task.name = s;
    page.task.subtasks = [{ gid: s, name: s, completed: false, assignee: s }, { gid: "desk:00000000000000e2", name: s, completed: false }];
    page.task.comments = [{ by: s, ai: false, at: s, text: s }];
    page.task.pulls = [{ repo: s, number: 1, url: s, title: s, status: s }];
    const p = await open({ say: { page } });
    const tags = new Set(p.document.main.all.map((e) => e.tagName));
    for (const tag of tags) assert.ok(["section", "div", "svg", "path", "h2", "span", "button", "ul", "li", "b", "time", "p", "textarea"].includes(tag), `${tag} for ${s}`);
    assert.ok(p.text.includes(s), s);
    for (const e of p.document.main.all) {
      for (const [k, v] of Object.entries(e.attributes)) assert.ok(!String(v).includes(s) || k === "datetime", `${k} of ${e.tagName}`);
      assert.ok(!("href" in e) && !("src" in e), e.tagName);
    }
  }
});

test("the tab moved on before the first answer came: the answer of the page before is not shown", async () => {
  const answers = [];
  const p = await open({ say: () => new Promise((resolve) => answers.push(resolve)) });
  assert.equal(answers.length, 1);
  await p.go(OTHER); // (the frame does not know its tab yet)
  answers[0]({ page: sample("page-task"), tabId: 7, windowId: 3 });
  await calm();
  assert.equal(p.text, "", "the page before is not shown");
  assert.equal(answers.length, 2, "it reads again");
  answers[1]({ page: sample("page-task-other"), tabId: 7, windowId: 3 });
  await calm();
  assert.ok(p.text.includes("手元で調べる") && !p.text.includes("文言の一覧を作る"));
});

// ---- Above the list of a project, and in the sidebar (design-view.md 2)

const project = (options = {}) => open({ frame: { hash: "#project" }, say: { page: sample("page-project") }, ...options });
const side = (options = {}) => open({ frame: { hash: "#side" }, say: { local: sample("local") }, ...options });

// many is the sample of a project with n local tasks placed in it, of which the host gives m.
function many(n, m = n) {
  const page = sample("page-project");
  const tasks = Array.from({ length: m }, (_, i) => ({ gid: `desk:00000000000000${String(i).padStart(2, "0")}`, name: `タスク${i + 1}`, assignee: i % 2 ? "me" : "", awaiting: i === 1 }));
  Object.assign(page.project, { sections: [{ name: "作業中", tasks: tasks.slice(0, 2) }, { name: "", tasks: tasks.slice(2) }], tasks_total: n });
  return page;
}

test("above the list: the local tasks placed in the project, each with its section and whose it is", async () => {
  const p = await project({ say: { page: many(3) } });
  assert.deepEqual(p.worker.reads, [{ type: "read", at: "project" }]);
  assert.equal(p.document.querySelectorAll("section")[0].attributes["aria-label"], "asagao のローカルの欄");
  const order = ["ローカル", "自分だけに見えます", "このプロジェクトに置いたタスク $N$ 件 3", "パネルで全部見る", "タスク1", "作業中 ・ 未設定", "タスク2", "返事待ち", "作業中 ・ あなた", "タスク3", "未設定"];
  let at = 0;
  for (const s of order) {
    const found = p.text.indexOf(s, at);
    assert.ok(found >= 0, `${s} after ${p.text.slice(0, at)} in ${p.text}`);
    at = found + s.length;
  }
  assert.ok(!p.text.includes("ほかに"));
  // what is local on Asana's tasks of the project is not listed here (the panel has it)
  const sampled = await project();
  for (const a of sample("page-project").project.anchored) assert.ok(!sampled.text.includes(a.name), a.name);
  for (const s of sample("page-project").project.sections) for (const t of s.tasks) assert.ok(sampled.text.includes(t.name), t.name);
  const en = await project({ ui: "en", say: { page: many(3) } });
  assert.ok(en.text.includes("Only you see this") && en.text.includes("$N$ local tasks placed in this project 3") && en.text.includes("Unassigned"), en.text);
});

test("above the list: 5 tasks at most, and how many more the panel has", async () => {
  const p = await project({ say: { page: many(12, 8) } });
  assert.ok(p.text.includes("タスク5") && !p.text.includes("タスク6"), p.text);
  assert.ok(p.text.includes("ほかに $N$ 件 7"), p.text);
  assert.ok(p.text.includes("このプロジェクトに置いたタスク $N$ 件 12"));
  await p.press("パネルで見る");
  assert.deepEqual(p.browser.session.data.goto, { windowId: 3, kind: "page", at: now });
  await p.press("タスク2");
  assert.deepEqual(p.browser.session.data.goto, { windowId: 3, kind: "desk", gid: "desk:0000000000000001", at: now });
  await p.press("パネルで全部見る");
  assert.equal(p.browser.session.data.goto.kind, "page");
  assert.equal(p.panels.length, 3);
});

test("above the list: nothing placed there, or an answer of another kind, shows nothing", async () => {
  const none = sample("page-project");
  Object.assign(none.project, { sections: [], tasks_total: 0 });
  for (const say of [{ page: none }, { page: sample("page-task") }, { page: sample("page-none") }, { local: sample("local") }, { page: { kind: "project" } }, {}]) {
    const p = await project({ say });
    assert.equal(p.text, "", JSON.stringify(say).slice(0, 80));
    assert.deepEqual(p.worker.sizes, [{ type: "size", at: "project", height: 0 }]);
  }
});

test("above the list: the heading folds it, in every project and from now on", async () => {
  const p = await project({ say: { page: many(3) } });
  const fold = () => p.document.querySelectorAll("button").find((b) => "fold" in b.dataset);
  assert.deepEqual([fold().attributes["aria-expanded"], fold().attributes["aria-label"]], ["true", "畳む"]);
  fold().click();
  await calm();
  assert.equal(p.browser.local.data.inlineFolded, true);
  assert.ok(p.text.includes("このプロジェクトに置いたタスク $N$ 件 3") && !p.text.includes("タスク1"), p.text);
  assert.deepEqual([fold().attributes["aria-expanded"], fold().attributes["aria-label"]], ["false", "広げる"]);
  assert.equal(p.worker.reads.length, 1, "nothing is read for it");
  // another frame (another tab, another project) folds with it, and one opened later is folded from the first
  const q = await project({ say: { page: many(2) } });
  assert.ok(q.text.includes("タスク1"));
  await p.chrome.storage.local.set({ inlineFolded: true });
  q.chrome.storage.onChanged.fire({ inlineFolded: { newValue: true } }, "local");
  await calm();
  assert.ok(!q.text.includes("タスク1"), q.text);
  const later = fakeBrowser();
  later.local.data.inlineFolded = true;
  const r = await open({ frame: { hash: "#project" }, say: { page: many(3) }, browser: later });
  assert.ok(r.text.includes("ローカル") && !r.text.includes("タスク1"), r.text);
  r.document.querySelectorAll("button").find((b) => "fold" in b.dataset).click();
  await calm();
  assert.deepEqual([later.local.data.inlineFolded, r.text.includes("タスク1")], [false, true]);
  // the storage cannot be written: it folds here all the same
  const s = await project({ say: { page: many(3) } });
  s.browser.local.fail.set = true;
  s.document.querySelectorAll("button").find((b) => "fold" in b.dataset).click();
  await calm();
  assert.ok(!s.text.includes("タスク1"));
  // the frames of the other places do not fold
  const t = await open();
  t.chrome.storage.onChanged.fire({ inlineFolded: { newValue: true } }, "local");
  await calm();
  assert.ok(t.text.includes("英語の画面の文字数を測る"));
  assert.equal(t.document.querySelectorAll("button").find((b) => "fold" in b.dataset), undefined);
});

test("above the list: a task of the list is opened: what is shown stays, and is not drawn anew when the answer is the same", async () => {
  const p = await project();
  const drawn = p.document.querySelectorAll("section")[0];
  const before = p.text;
  let release;
  p.worker.say = () => new Promise((resolve) => (release = () => resolve({ page: sample("page-project") })));
  await p.go(OTHER);
  assert.equal(p.text, before, "while it is read");
  assert.deepEqual(p.worker.sizes, [], "the height is not touched");
  release();
  await calm();
  assert.equal(p.document.querySelectorAll("section")[0], drawn);
  assert.equal(p.worker.reads.length, 2);
  assert.deepEqual(p.worker.sizes, []);
});

test("above the list: on the page of another project its own is shown, or nothing; never the one before for long", async () => {
  const p = await project();
  p.worker.say = { page: many(2) };
  await p.go("https://app.asana.com/1/1/project/10/list");
  assert.ok(p.text.includes("タスク1") && !p.text.includes(sample("page-project").project.sections[0].tasks[0].name), p.text);
  p.worker.say = { page: sample("page-none") };
  await p.go("https://app.asana.com/1/1/inbox/5");
  assert.equal(p.text, "");
  assert.equal(p.worker.sizes.at(-1).height, 0);

  // the answer for the new page fails, is "asked too often", or keeps being of before: what is of the page before goes
  for (const say of [{ error: "timeout" }, undefined, { busy: true }, { moved: true }, { off: true }]) {
    const q = await project();
    q.worker.say = say;
    await q.go("https://app.asana.com/1/1/project/10/list");
    await q.after(1000);
    assert.equal(q.text, "", String(JSON.stringify(say)));
    assert.equal(q.worker.sizes.at(-1).height, 0, String(JSON.stringify(say)));
  }
  // but a later reading of the same page that fails leaves what is shown
  const r = await project();
  const before = r.text;
  r.worker.say = { error: "timeout" };
  await r.after(REREAD);
  assert.equal(r.text, before);
  // moved once while it read, then the answer: it stayed all along
  const s = await project();
  let n = 0;
  s.worker.say = () => (n++ === 0 ? { moved: true } : { page: sample("page-project") });
  await s.go(OTHER);
  assert.equal(s.text, before);
  assert.deepEqual(s.worker.sizes, []);
});

test("in the sidebar: the local projects with how many of their tasks are open; a press opens the panel with that one chosen", async () => {
  const p = await side();
  assert.deepEqual(p.worker.reads, [{ type: "read", at: "side" }]);
  assert.equal(p.document.querySelectorAll("section")[0].attributes["aria-label"], "asagao のローカルのプロジェクト");
  const local = sample("local");
  const order = ["ローカル", "自分だけ", ...local.projects.flatMap((x) => [x.name, String(x.open)])];
  let at = 0;
  for (const s of order) {
    const found = p.text.indexOf(s, at);
    assert.ok(found >= 0, `${s} after ${p.text.slice(0, at)} in ${p.text}`);
    at = found + s.length;
  }
  assert.ok(!p.text.includes("ほかに") && !p.text.includes(local.activity[0].name), "no activity, nothing left out");
  await p.press(local.projects[1].name);
  assert.deepEqual(p.panels, [{ windowId: 3 }]);
  assert.deepEqual(p.browser.session.data.goto, { windowId: 3, kind: "local", gid: local.projects[1].gid, at: now });
  assert.ok(!JSON.stringify(p.browser.session.data).includes(local.projects[1].name));
  // more than 8: the rest is in the panel's "local", with none chosen
  const more = sample("local");
  more.projects = Array.from({ length: 10 }, (_, i) => ({ gid: `desk:00000000000000${String(i).padStart(2, "0")}`, name: `プロジェクト${i + 1}`, open: i }));
  more.projects_total = 14;
  const q = await side({ say: { local: more } });
  assert.ok(q.text.includes("プロジェクト8") && !q.text.includes("プロジェクト9"), q.text);
  await q.press("ほかに $N$ 件 6");
  assert.deepEqual(q.browser.session.data.goto, { windowId: 3, kind: "local", at: now });
  // a project whose gid is not of something local cannot be pressed
  more.projects[0].gid = "1200000000000009";
  const r = await side({ say: { local: more } });
  assert.equal(r.document.button("プロジェクト1"), undefined);
  const en = await side({ ui: "en" });
  assert.ok(en.text.includes("Only you"), en.text);
  assert.equal(en.document.querySelectorAll("section")[0].attributes["aria-label"], "asagao's local projects");
});

test("in the sidebar: no local project, or an answer of another kind, shows nothing", async () => {
  const none = sample("local");
  Object.assign(none, { projects: [], projects_total: 0 });
  for (const say of [{ local: none }, { page: sample("page-project") }, { local: sample("page-task") }, { local: null }, {}]) {
    const p = await side({ say });
    assert.equal(p.text, "", JSON.stringify(say).slice(0, 80));
    assert.deepEqual(p.worker.sizes, [{ type: "size", at: "side", height: 0 }]);
  }
});

test("in the sidebar: the tab goes to other pages: nothing is read for that, and what is shown stays", async () => {
  const p = await side();
  const drawn = p.document.querySelectorAll("section")[0];
  for (const url of [OTHER, LIST, "https://app.asana.com/1/1/inbox/5"]) await p.go(url);
  assert.equal(p.worker.reads.length, 1);
  assert.deepEqual(p.worker.sizes, []);
  assert.equal(p.document.querySelectorAll("section")[0], drawn);
  // it reads again when something local changed, and each minute
  await p.chrome.storage.session.set({ rev: "5" });
  await calm();
  await p.after(REREAD);
  assert.equal(p.worker.reads.length, 3);
  assert.equal(p.document.querySelectorAll("section")[0], drawn, "the same is not drawn anew");
  // hidden: it goes at once
  await p.chrome.storage.local.set({ hidden: true });
  await calm();
  assert.equal(p.text, "");
});

test("the names of local tasks and projects of any kind stay texts", async () => {
  const bad = '<img src=x onerror=alert(1)>"><script>x</script>';
  const page = many(2);
  page.project.sections[0].name = bad;
  page.project.sections[0].tasks[0].name = bad;
  const p = await project({ say: { page } });
  const local = sample("local");
  local.projects[0].name = bad;
  const q = await side({ say: { local } });
  for (const d of [p, q]) {
    assert.ok(d.text.includes(bad));
    assert.deepEqual(d.document.querySelectorAll("img").length + d.document.querySelectorAll("script").length, 0);
  }
});

test("above the list: while the answer for another page is awaited, what is of the page before is not seen, and keeps its height", async () => {
  const p = await project();
  const before = p.text;
  let answer;
  p.worker.say = () => new Promise((r) => (answer = r));
  await p.go("https://app.asana.com/1/1/project/10/list");
  assert.equal(p.document.main.style.visibility, "hidden"); // (of project 9, on the page of project 10)
  assert.equal(p.text, before); // (still there: the list does not jump)
  assert.deepEqual(p.worker.sizes, []);
  answer({ page: many(2) });
  await calm();
  assert.equal(p.document.main.style.visibility, "");
  assert.ok(p.text.includes("タスク1"), p.text);

  // no answer for the new page: it goes, and what comes next is seen again
  const q = await project();
  q.worker.say = { error: "timeout" };
  await q.go("https://app.asana.com/1/1/project/10/list");
  assert.deepEqual([q.text, q.document.main.style.visibility], ["", ""]);
});

test("above the list: a line has the name as its title, for what is cut", async () => {
  const p = await project();
  const name = sample("page-project").project.sections[0].tasks[0].name;
  assert.ok(p.document.querySelectorAll("button").some((b) => b.title === name));
});

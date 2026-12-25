// The page in the frame inside Asana's page (inline-page.js and the inline view; Issue #436,
// design.md 3 to 5, design-view.md 1): what it shows, when it reads, and when it shows nothing.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { BUSY, MAX_HEIGHT, REREAD, start } from "../extension/inline-page.js";
import { OWN, fakeBrowser, frameDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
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
  const { ui = "ja", frame = {} } = options;
  const browser = fakeBrowser();
  const chrome = browser.open({ ui, messages: realTexts(ui) });
  chrome.tab = { id: 7, windowId: 3, url: TASK };
  const worker = { say: "say" in options ? options.say : { page: sample("page-task") }, reads: [], sizes: [], other: [] };
  chrome.runtime.sendMessage = async (m) => {
    if (m.type === "size") return void worker.sizes.push(m);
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
  const order = ["自分だけに見えます", "パネルで全部見る", "英語の画面の文字数を測る", "AI", "レビューで見せる画面を撮る", "あなた", "文言の一覧を作る", "一覧ができたら教えてください。", "AI claude", "返事待ち", "「Sign in」にそろえてよいですか。", "返事は TUI で書けます", "結び付けた PR $N$ 件 2", "パネルで見る"]; // (the stand-in puts the number after the text)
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
    "a place of later": { hash: "#project" },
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
  assert.notEqual(p.document.querySelectorAll("section")[0], drawn);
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
    for (const tag of tags) assert.ok(["section", "div", "svg", "path", "h2", "span", "button", "ul", "li", "b", "time", "p"].includes(tag), `${tag} for ${s}`);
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

// The side panel (design-panel.md 2, 4, 5 and 6), with the answers of internal/chromehost.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { GOTO_FRESH, INSIDE_WAIT, POLL, REREAD, RETRY, SLOW, start } from "../extension/panel.js";
import { fakeBrowser, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/0/0/1200000000000001/f";
const OTHER = "https://app.asana.com/0/0/1200000000000002/f";
const PROJECT = "https://app.asana.com/1/1/project/1200000000000009/list";
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

// Host answers as asagao does; what a test puts in say is answered in its place.
function newHost() {
  const host = {
    say: {},
    calls: [],
    rev: "1",
    count: (cmd) => host.calls.filter((c) => c === cmd).length,
    answer(cmd, args, port) {
      host.calls.push(cmd);
      if (cmd in host.say) {
        const said = host.say[cmd];
        return typeof said === "function" ? said(args, port) : said;
      }
      if (cmd === "poll") return { ...sample("poll"), rev: host.rev };
      if (cmd === "hello") return sample("hello");
      return sample({ [TASK]: "page-task", [OTHER]: "page-task-other", [PROJECT]: "page-project" }[args.url] ?? "page-none");
    },
  };
  return host;
}

async function open({ url = TASK, browser = fakeBrowser(), host = newHost(), ui = "ja" } = {}) {
  const chrome = browser.open({ ui, messages: realTexts(ui.slice(0, 2)), host: host.answer });
  chrome.tab.url = url;
  const document = panelDocument();
  const by = (id) => document.getElementById(id);
  start(document, chrome);
  const p = {
    browser,
    host,
    chrome,
    document,
    by,
    get main() {
      return by("main").textContent;
    },
    async after(ms) {
      // (the steps let what a timer started set the next one)
      for (let left = ms; left > 0; left -= 100) {
        mock.timers.tick(Math.min(left, 100));
        await calm();
      }
    },
    async go(to) {
      chrome.tab.url = to;
      chrome.tabs.onUpdated.fire(7, { url: to });
      await calm();
    },
    async press(label) {
      const b = document.button(label);
      assert.ok(b, `no button ${label} in ${document.body.textContent}`);
      b.click();
      await calm();
    },
  };
  await calm();
  return p;
}

async function calm() {
  for (let i = 0; i < 12; i++) await settled();
}

const chips = (p) => p.document.body.all.filter((e) => e.className.startsWith("chip")).map((e) => e.textContent);

test("a task: its local subtasks, conversation and pull requests", async () => {
  const p = await open();
  for (const s of ["ログイン画面の文言を直す", "Web サイト改修 ・ この PC にだけあるもの", "1/3", "文言の一覧を作る", "AI claude", "12 分前", "「Sign in」にそろえてよいですか。", "ローカルに書く", "PR #128", "文言をそろえる"]) {
    assert.ok(p.main.includes(s), s);
  }
  assert.deepEqual(chips(p), ["ローカル", "ローカル", "返事待ち", "CI 失敗", "要修正", "まだ取っていません"]);
  const [link, ...more] = p.document.querySelectorAll("a");
  assert.deepEqual([link.href, link.target, link.rel, more.length], ["https://github.com/example/web/pull/128", "_blank", "noopener noreferrer", 0]);
  assert.equal(p.by("status").textContent, "接続中");
  assert.equal(p.by("foot").textContent, "最後の同期: 8 分前");
  assert.deepEqual(p.host.calls, ["hello", "poll", "page"]);
  const order = p.document.querySelectorAll("time").map((e) => e.textContent);
  assert.deepEqual(order, ["1 時間前", "12 分前", "8 分前"]); // the older comment first
});

test("a task not on this computer, with something local on it", async () => {
  const p = await open({ url: OTHER });
  assert.ok(p.main.includes("Asana の中身は、まだ同期していません"));
  assert.ok(p.main.includes("asagao task show 1200000000000002"));
  assert.ok(p.main.includes("手元で調べる"));
});

test("a project: what is placed in it by section, and the tasks with something local", async () => {
  const p = await open({ url: PROJECT });
  assert.deepEqual(p.document.querySelectorAll("h3").map((e) => e.textContent), ["進行中", "レビュー", "ローカルのものが付いたタスク"]);
  assert.ok(p.main.includes("このプロジェクトに置いた、ローカルのタスク"));
  await p.press("ログイン画面の文言を直す");
  assert.deepEqual(p.chrome.moved, [[7, { url: "https://app.asana.com/0/0/1200000000000001/f" }]]);
  // the page in front is another by now, though nothing told of it
  p.chrome.tab.url = "https://example.com/";
  await p.press("ログイン画面の文言を直す");
  assert.equal(p.chrome.moved.length, 1);
});

test("what is left out is said", async () => {
  const host = newHost();
  const { task } = sample("page-task");
  const { project } = sample("page-project");
  host.say.page = ({ url }) =>
    url === TASK
      ? { kind: "task", task: { ...task, subtasks_total: 140, comments_total: 500, pulls_total: 25, comments: [{ ...task.comments[0], cut: true }] } }
      : { kind: "project", project: { ...project, tasks_total: 203, anchored_total: 101 } };
  const p = await open({ host });
  for (const s of ["TUI で見られます) 137", "TUI で読めます) 499", "続きは TUI で", "TUI で見られます) 23"]) assert.ok(p.main.includes(s), s);
  await p.go(PROJECT);
  for (const s of ["TUI で見られます) 200", "TUI で見られます) 100"]) assert.ok(p.main.includes(s), s);
});

test("a name of which nothing is seen is said to be none", async () => {
  const host = newHost();
  const { task } = sample("page-task");
  const unseen = "\u200b\u2060 \u3164";
  host.say.page = () => ({ kind: "task", task: { ...task, name: unseen, project: unseen, parent: unseen, subtasks: [{ ...task.subtasks[0], name: unseen }] } });
  const p = await open({ host });
  assert.equal(p.document.querySelectorAll("h2")[0].textContent, "(名前なし)");
  assert.ok(!p.main.includes("\u200b"));
  assert.equal(p.main.split("(名前なし)").length - 1, 3); // the heading, the subtask, and the box to write in
});

test("texts others wrote stay texts", async () => {
  const bad = ["<img src=x onerror=alert(1)>", "javascript:alert(1)", "\u202eabc", "あ".repeat(4000), "<script>x</script>"];
  for (const s of bad) {
    const host = newHost();
    const { task } = sample("page-task");
    const { project } = sample("page-project");
    const row = { gid: s, name: s, completed: false, assignee: s };
    host.say.page = ({ url }) =>
      url === TASK
        ? { kind: "task", task: { ...task, gid: s, kept: false, name: s, project: s, parent: s, subtasks: [row], comments: [{ by: s, ai: true, at: s, text: s }], pulls: [{ repo: s, number: 1, url: s, title: s, status: s }] } }
        : { kind: "project", project: { ...project, name: s, sections: [{ name: s, tasks: [row] }], anchored: [{ ...row, subtasks: 1, subtasks_done: 0, comments: 0 }] } };
    const p = await open({ host });
    const has = () => p.main.split(s).length - 1;
    assert.equal(has(), 7, s); // name, project, parent, subtask, who, what, the pull request's title
    const tags = () => p.document.body.all.map((e) => e.tagName);
    const allowed = ["a", "b", "button", "code", "div", "footer", "h2", "h3", "li", "main", "nav", "p", "path", "section", "span", "svg", "time", "ul"];
    assert.deepEqual(tags().filter((x) => !allowed.includes(x)), []);
    assert.ok(!tags().includes("a") && !tags().includes("code"), "a link or a command was made of it");
    await p.go(PROJECT);
    assert.equal(has(), 4, s);
    assert.ok(!tags().includes("a"));
    assert.equal(p.document.querySelectorAll("li").some((li) => li.childNodes[0].tagName === "button"), false);
  }
});

test("the other screens", async () => {
  const at = async (url, page) => {
    const host = newHost();
    if (page) host.say.page = page;
    return open({ url, host });
  };
  assert.ok((await at("https://example.com/")).main.includes("Asana のタスクかプロジェクトを開いてください"));
  const absent = await at(TASK, sample("page-task-absent"));
  assert.ok(absent.main.includes("まだ同期していません") && absent.main.includes("asagao task show 1200000000000003"));
  await absent.press("写す");
  assert.deepEqual(absent.document.copied, ["asagao task show 1200000000000003"]);
  assert.ok((await at(PROJECT, { kind: "project", project: { gid: "9", kept: false } })).main.includes("TUI で開くと"));
  assert.ok((await at(TASK, { kind: "task", task: { gid: "9", kept: true, name: "空の" } })).main.includes("ローカルのものは、まだありません"));
  const none = await at("https://example.com/");
  assert.equal(none.host.count("page"), 0); // the address of another site is told to nobody
});

test("English", async () => {
  const p = await open({ ui: "en-US" });
  assert.ok(p.main.includes("Only on this computer") && p.main.includes("12 minutes ago"));
  assert.equal(p.document.documentElement.lang, "en");
});

test("another page takes the place of the one before, and a late answer does not", async () => {
  const p = await open();
  let late;
  const port = p.chrome.ports[0];
  p.host.say.page = () => undefined;
  await p.go(OTHER);
  late = port.sent.at(-1);
  assert.ok(p.main.includes("ログイン画面")); // (no flicker while it is read)
  await p.after(SLOW);
  assert.ok(!p.main.includes("ログイン画面"), "the page before stayed");
  delete p.host.say.page;
  await p.go(PROJECT);
  port.onMessage.fire({ v: 3, id: late.id, ok: true, data: sample("page-task-other") });
  await calm();
  assert.ok(p.main.includes("Web サイト改修") && !p.main.includes("手元で調べる"));
});

test("the same page by another address is not made anew", async () => {
  const p = await open();
  const [first] = p.by("main").childNodes;
  await p.go(`${TASK}?focus=true`);
  assert.equal(p.host.count("page"), 1);
  p.host.say.page = sample("page-task");
  await p.go("https://app.asana.com/1/1/project/1200000000000009/task/1200000000000001");
  assert.equal(p.host.count("page"), 2);
  assert.equal(p.by("main").childNodes[0], first);
});

test("it is read again when the revision or the counts change, or a minute went by; else not", async () => {
  const p = await open();
  await p.after(10 * POLL);
  assert.equal(p.host.count("page"), 1);
  assert.equal(p.host.count("poll"), 11);
  p.host.rev = "2";
  await p.after(POLL);
  assert.equal(p.host.count("page"), 2);
  p.host.say.poll = () => ({ rev: "2", turn: { ...sample("poll").turn, replies: 0 } });
  await p.after(2 * POLL);
  assert.equal(p.host.count("page"), 3);
  await p.after(REREAD);
  assert.equal(p.host.count("page"), 4);
  assert.ok(p.main.includes("14 分前") || p.main.includes("13 分前")); // the times go on
});

test("polls do not overlap, and none is sent while the window is covered", async () => {
  const p = await open();
  p.host.say.poll = () => undefined;
  await p.after(4 * POLL);
  assert.equal(p.host.count("poll"), 2);
  delete p.host.say.poll;

  const q = await open();
  q.document.see("hidden");
  await q.after(20 * POLL);
  assert.equal(q.host.count("poll"), 1);
  assert.ok(q.main.includes("ログイン画面"), "what is shown went away");
  await q.go(PROJECT); // moved meanwhile, by another window say
  assert.equal(q.host.count("page"), 1);
  assert.ok(!q.main.includes("ログイン画面"));
  q.document.see("visible");
  await calm();
  assert.equal(q.host.count("poll"), 2);
  assert.ok(q.main.includes("進行中"));
  await q.after(POLL);
  assert.equal(q.host.count("poll"), 3);
});

test("an asagao that ended while the window was covered is started again without a word", async () => {
  const p = await open();
  p.document.see("hidden");
  p.chrome.ports[0].die();
  await p.after(RETRY);
  assert.equal(p.chrome.ports.length, 1);
  p.document.see("visible");
  await calm();
  assert.equal(p.chrome.ports.length, 2);
  assert.ok(p.main.includes("ログイン画面"));
  assert.equal(p.by("notice").textContent, "");
});

test("started anew once before anything is said; the guide when that is no better", async () => {
  for (const [code, title] of [
    ["new_store", "asagao が古いので"],
    ["old_store", "asagao のデータが前の版"],
  ]) {
    // an earlier asagao that ran on: the one started anew answers
    const p = await open();
    const first = p.chrome.ports[0];
    p.host.say.poll = (_, port) => (port === first ? code : { rev: "2", turn: {} });
    await p.after(POLL);
    assert.ok(p.main.includes("ログイン画面"), code);
    assert.ok(first.disconnected);
    assert.equal(p.chrome.ports.length, 2);
    assert.equal(p.host.count("hello"), 2);

    // the new one says the same
    p.host.say.poll = p.host.say.hello = code;
    await p.after(POLL);
    assert.ok(p.main.includes(title), code);
    assert.ok(!p.main.includes("ログイン画面"));

    // it is tried again by itself, and gets well by itself
    const tried = p.host.count("hello");
    await p.after(RETRY - 100);
    assert.equal(p.host.count("hello"), tried);
    await p.after(100);
    assert.equal(p.host.count("hello"), tried + 1);
    p.host.say = {};
    await p.after(RETRY);
    assert.ok(p.main.includes("ログイン画面"), code);
    assert.equal(p.chrome.ports.filter((x) => !x.disconnected).length, 1);
  }
});

test("asagao cannot be started: what to do, and the button", async () => {
  const host = newHost();
  host.say.hello = (_, port) => void port.die();
  const p = await open({ host });
  assert.ok(p.main.includes("この PC の asagao を呼べません") && p.main.includes("asagao chrome install"));
  assert.equal(p.chrome.ports.length, 2);
  assert.equal(p.by("status").textContent, "");
  host.say = {};
  await p.press("もう一度つなぐ");
  assert.ok(p.main.includes("ログイン画面"));
});

test("the other guides", async () => {
  for (const [code, title] of [
    ["no_store", "まだ同期していません"],
    ["bad_config", "設定ファイルに誤り"],
    ["protocol", "asagao が古いので"],
  ]) {
    const host = newHost();
    host.say.hello = code;
    const p = await open({ host });
    assert.ok(p.main.includes(title), code);
    assert.ok(p.document.button("もう一度つなぐ"), code);
    assert.equal(host.count("page"), 0);
  }
  const host = newHost();
  host.say.hello = { version: "1", extension: "h" }; // a store, but never synced
  assert.ok((await open({ host })).main.includes("まだ同期していません"));
});

test("busy: what is shown stays, with a line, until it works again", async () => {
  const p = await open();
  p.host.rev = "2";
  p.host.say.page = "busy";
  await p.after(POLL);
  assert.ok(p.main.includes("ログイン画面"));
  assert.equal(p.by("notice").textContent, "更新できませんでした");
  await p.go(PROJECT); // what is of another page does not stay
  assert.ok(!p.main.includes("ログイン画面") && p.main.includes("更新できませんでした"));
  p.host.say = {};
  await p.after(POLL);
  assert.ok(p.main.includes("進行中"));
  assert.equal(p.by("notice").textContent, "");
});

test("no answer in time: once more on another asagao, then a line", async () => {
  const p = await open();
  p.host.say.poll = () => undefined;
  await p.after(POLL + 12_000);
  assert.equal(p.chrome.ports.length, 2);
  assert.equal(p.by("notice").textContent, "");
  await p.after(12_000);
  assert.ok(p.main.includes("ログイン画面"));
  assert.equal(p.by("notice").textContent, "更新できませんでした");
  assert.ok(p.chrome.ports.every((x) => x.disconnected));
});

test("Chrome still runs an earlier service worker: the button loads the extension again", async () => {
  const browser = fakeBrowser();
  browser.open().runtime.onMessage.addListener((m, _s, answer) => m.type === "build" && answer("earlier"));
  const p = await open({ browser });
  assert.ok(p.by("notice").textContent.includes("前の拡張"));
  assert.ok(p.main.includes("ログイン画面"));
  await p.press("読み込み直す");
  assert.equal(p.chrome.reloads, 1);
});

// ---- Hidden

const nothingShown = (p, why) => {
  assert.ok(p.main.includes("中身を隠しています"), why);
  assert.equal(p.by("notice").textContent + p.by("foot").textContent + p.by("status").textContent, "", why);
  assert.ok(!p.document.body.textContent.includes("ログイン"), why);
  assert.ok(p.chrome.ports.every((x) => x.disconnected), why);
};

test("hide takes all away at once, in every window, and asks nothing until it is shown again", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const q = await open({ browser });
  p.document.button("隠す").click();
  nothingShown(p, "at once");
  await calm();
  nothingShown(q, "the other window");
  assert.equal(browser.local.data.hidden, true);
  const calls = p.host.calls.length + q.host.calls.length;
  for (const x of [p, q]) {
    await x.go(PROJECT);
    x.document.see("hidden");
    x.document.see("visible");
    await x.after(REREAD);
    nothingShown(x, "later");
  }
  assert.equal(p.host.calls.length + q.host.calls.length, calls);
  assert.equal(p.document.button("隠す"), undefined);

  await q.press("もう一度出す");
  assert.ok(p.main.includes("進行中") && q.main.includes("進行中"));
  assert.equal(browser.local.data.hidden, false);
});

test("an answer that comes after it was hidden shows nothing", async () => {
  for (const cmd of ["hello", "poll", "page"]) {
    const host = newHost();
    host.say[cmd] = () => undefined;
    const p = await open({ host });
    const port = p.chrome.ports[0];
    const { id } = port.sent.at(-1);
    await p.press("隠す");
    port.onMessage.fire({ v: 3, id, ok: true, data: sample({ hello: "hello", poll: "poll", page: "page-task" }[cmd]) });
    await calm();
    await p.after(RETRY);
    nothingShown(p, cmd);
    assert.equal(p.chrome.ports.length, 1, cmd);
  }
});

test("until it is known whether it is hidden, nothing is shown nor asked; unread is hidden", async () => {
  const browser = fakeBrowser();
  let tell;
  const { get } = browser.local;
  browser.local.get = () => new Promise((resolve) => (tell = resolve));
  const p = await open({ browser });
  await p.after(RETRY);
  assert.equal(p.document.body.textContent, "隠す"); // (the button, not shown)
  assert.ok(p.by("hide").hidden);
  assert.equal(p.chrome.ports.length, 0);
  tell({ hidden: true });
  await calm();
  nothingShown(p, "read");
  assert.equal(p.chrome.ports.length, 0);

  browser.local.get = get;
  browser.local.fail.get = true;
  const q = await open({ browser });
  nothingShown(q, "unread");
  assert.equal(q.chrome.ports.length, 0);
});

test("hidden though it could not be written, here and in the other window, whatever else is told", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const q = await open({ browser });
  browser.local.fail.set = true;
  await p.press("隠す");
  for (const x of [p, q]) {
    nothingShown(x, "not written");
    assert.ok(x.main.includes("Chrome を起動し直すと、また出ます"));
    x.chrome.storage.onChanged.fire({ hidden: { newValue: false } }, "local");
    await calm();
    nothingShown(x, "late news");
  }
  await p.press("もう一度出す");
  nothingShown(p, "still not written");
  assert.ok(p.main.includes("もう一度出せませんでした"));
  browser.local.fail.set = false;
  await p.press("もう一度出す");
  assert.ok(p.main.includes("ログイン画面"));
});

test("shown and hidden again at once stays hidden, whatever order the news come in", async () => {
  const p = await open();
  await p.press("隠す");
  p.document.button("もう一度出す").click();
  p.chrome.runtime.onMessage.fire({ type: "hide" }); // another window, meanwhile
  p.browser.local.data.hidden = true;
  await calm();
  p.chrome.storage.onChanged.fire({ hidden: { newValue: false } }, "local"); // of before
  await calm();
  nothingShown(p, "late news");
});

test("only what the panel shows is asked of asagao", async () => {
  const p = await open();
  await p.go(PROJECT);
  await p.after(REREAD);
  assert.deepEqual([...new Set(p.host.calls)].sort(), ["hello", "page", "poll"]);
});

test("a panel opened after a hiding that could not be written is hidden too, until it is shown", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  browser.local.fail.set = true;
  await p.press("隠す");
  const q = await open({ browser });
  nothingShown(q, "opened after");
  assert.equal(q.chrome.ports.length, 0);

  // it is not shown while that cannot be told to all
  browser.local.fail.set = false;
  browser.session.fail.remove = true;
  await q.press("もう一度出す");
  nothingShown(q, "still told hidden");
  browser.session.fail.remove = false;
  await q.press("もう一度出す");
  assert.ok(q.main.includes("ログイン画面"));
  assert.ok((await open({ browser })).main.includes("ログイン画面"));
});

test("one press shows it again though the news of it are read before all is written", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  browser.local.fail.set = true;
  await p.press("隠す");
  const q = await open({ browser });
  browser.local.fail.set = false;
  const { remove } = browser.session;
  browser.session.remove = async (key) => {
    await settled();
    await settled();
    // (nobody hears of this one: the press alone is to show it)
    q.chrome.storage.onChanged = p.chrome.storage.onChanged = { fire() {} };
    return remove(key);
  };
  await q.press("もう一度出す");
  assert.ok(q.main.includes("ログイン画面"));
});

test("the clock set back does not stop the reading each minute", async () => {
  const p = await open();
  const { now: clock } = Date;
  const set = mock.method(Date, "now", () => clock() - 3_600_000);
  await p.after(POLL);
  set.mock.restore();
  assert.equal(p.host.count("page"), 2);
});

// ---- With what is inside Asana's page (Issue #436, design-view.md 1 and 4)

test("the number of the last change is left for the frames inside Asana's pages, and only that", async () => {
  const p = await open();
  assert.equal(p.browser.session.data.rev, "1");
  p.host.rev = "2";
  await p.after(POLL);
  assert.equal(p.browser.session.data.rev, "2");
  p.host.say.poll = { ...sample("poll"), rev: { name: "ログイン" } };
  await p.after(POLL);
  assert.equal(p.browser.session.data.rev, "2", "only a text is one");
});

test("it goes where a frame inside Asana's page said to: for its window, within 10 seconds, and not while hidden", async () => {
  const p = await open();
  p.host.say.task = sample("task");
  const { session } = p.browser;
  const gid = "desk:00000000000000e2";
  await session.set({ goto: { windowId: 1, kind: "desk", gid, at: Date.now() } });
  await calm();
  assert.ok(p.host.calls.includes("task"), "the local task is opened");
  assert.ok(p.document.button("戻る"));
  assert.equal(session.data.goto, undefined, "followed once");

  const tasks = p.host.count("task");
  await session.set({ goto: { windowId: 2, kind: "desk", gid, at: Date.now() } });
  await calm();
  assert.deepEqual([p.host.count("task"), session.data.goto.windowId], [tasks, 2], "of another window: left for its panel");
  await session.set({ goto: { windowId: 1, kind: "page", at: Date.now() - GOTO_FRESH - 1 } });
  await calm();
  assert.ok(p.document.button("戻る"), "too old");
  assert.equal(session.data.goto, undefined);
  await session.set({ goto: { windowId: 1, kind: "page", at: Date.now() } });
  await calm();
  assert.equal(p.document.button("戻る"), undefined, "back to the page");
  for (const bad of [{ windowId: 1, kind: "desk", gid: "1200000000000001", at: Date.now() }, { windowId: 1, kind: "desk", at: Date.now() }, { windowId: 1, kind: "turn", gid, at: "x" }, "desk", null]) {
    await session.set({ goto: bad });
    await calm();
    assert.equal(p.document.button("戻る"), undefined, JSON.stringify(bad));
  }
  assert.equal(p.host.count("task"), tasks);

  await p.press("隠す");
  await session.set({ goto: { windowId: 1, kind: "desk", gid, at: Date.now() } });
  await calm();
  assert.equal(session.data.goto, undefined, "hidden: taken away");
  assert.equal(p.host.count("task"), tasks, "and not followed");

  // what was said just before the panel opened is followed when it opens
  const browser = fakeBrowser();
  await browser.session.set({ goto: { windowId: 1, kind: "desk", gid, at: Date.now() } });
  const host = newHost();
  host.say.task = sample("task");
  const q = await open({ browser, host });
  assert.ok(q.host.calls.includes("task"));
  assert.equal(browser.session.data.goto, undefined);
});

test("no frame inside the page of a task that has something local: the panel says why, after the page had its time", async () => {
  const p = await open();
  const { session, local } = p.browser;
  const notice = () => p.by("notice").textContent;
  p.chrome.tab.status = "complete";
  await p.after(POLL + INSIDE_WAIT - 1000);
  assert.equal(notice(), "");
  await p.after(3000);
  assert.ok(notice().includes("Asana のページを読み込み直すと、ページの中にも出ます。"), notice());

  await session.set({ "placed:7": [] });
  await calm();
  assert.equal(notice(), "", "it has its time again");
  await p.after(INSIDE_WAIT + 1000);
  assert.ok(notice().includes("このページには欄を置けませんでした。Asana の画面が変わったようです。中身はここで見られます。"), notice());
  await session.set({ "placed:8": ["task"] }); // (another tab's)
  await calm();
  assert.ok(notice().includes("置けませんでした"));
  await session.set({ "placed:7": ["task"] });
  await calm();
  assert.equal(notice(), "");

  await session.set({ "placed:7": [] });
  await p.after(INSIDE_WAIT + 1000);
  await p.press("出さない");
  assert.equal(local.data.inlineTask, false);
  assert.equal(notice(), "", "turned off: nothing is missed");
  await local.set({ inlineTask: true });
  await p.after(INSIDE_WAIT + 1000);
  assert.ok(notice().includes("置けませんでした"));

  // on another screen of the panel, and on a page that is still loading, nothing is said
  Object.assign(p.host.say, { local: sample("local"), project: sample("project") });
  await p.press("ローカル");
  assert.equal(notice(), "");
  await p.press("このページ");
  await p.after(INSIDE_WAIT + 1000);
  assert.ok(notice().includes("置けませんでした"));
  p.chrome.tab.status = "loading";
  await p.after(POLL);
  assert.equal(notice(), "");
});

test("nothing is said of the frame where there is nothing local, or no task", async () => {
  const unplaced = sample("page-project"); // (local things on its Asana tasks only: no frame is there for those)
  Object.assign(unplaced.project, { sections: [], tasks_total: 0 });
  const views = ["", "/overview", "/calendar", "/timeline/77", "/list/77/x"].map((v) => PROJECT.replace("/list", v)); // (no list, no board)
  for (const [url, page] of [[OTHER.replace("2/f", "3/f")], [PROJECT, unplaced], ...views.map((v) => [v, sample("page-project")]), ["https://example.com/"]]) {
    const host = newHost();
    if (page) host.say.page = page;
    const p = await open({ url, host });
    p.chrome.tab.status = "complete";
    await p.browser.session.set({ "placed:7": [] });
    await p.after(POLL + INSIDE_WAIT * 2);
    assert.equal(p.by("notice").textContent, "", url);
  }
});

test("no frame above the list of a project that has local tasks placed in it: the panel says so, for the list and the board only", async () => {
  for (const url of [PROJECT, `${PROJECT}/77`, PROJECT.replace("/list", "/board"), "https://app.asana.com/0/1200000000000009/list"]) {
    const host = newHost();
    host.say.page = sample("page-project");
    const p = await open({ url, host });
    const notice = () => p.by("notice").textContent;
    p.chrome.tab.status = "complete";
    await p.browser.session.set({ "placed:7": ["task", "side"] });
    await p.after(POLL + INSIDE_WAIT - 1000);
    assert.equal(notice(), "", url);
    await p.after(3000);
    assert.ok(notice().includes("このページには欄を置けませんでした。"), `${url}: ${notice()}`);
    await p.browser.session.set({ "placed:7": ["project"] });
    await calm();
    assert.equal(notice(), "", url);
    // "don't show" turns the frame above the list off, and not the one in the detail of a task
    await p.browser.session.set({ "placed:7": [] });
    await p.after(INSIDE_WAIT + 1000);
    await p.press("出さない");
    assert.deepEqual(p.browser.local.data, { inlineProject: false });
    assert.equal(notice(), "");
    await p.after(INSIDE_WAIT + 1000);
    assert.equal(notice(), "", "turned off: nothing is missed");
  }
  // with the frame of the task turned off, the one of the project is still spoken of; and the other way round
  const p = await open({ url: PROJECT });
  p.chrome.tab.status = "complete";
  await p.browser.local.set({ inlineTask: false });
  await p.after(POLL + INSIDE_WAIT + 1000);
  assert.ok(p.by("notice").textContent.includes("読み込み直すと"), p.by("notice").textContent);
  const q = await open();
  q.chrome.tab.status = "complete";
  await q.browser.local.set({ inlineProject: false });
  await q.after(POLL + INSIDE_WAIT + 1000);
  assert.ok(q.by("notice").textContent.includes("読み込み直すと"));
});

test("a local project pressed in the sidebar's frame: the panel goes to what is local with that project chosen", async () => {
  const p = await open();
  const local = sample("local");
  const asked = [];
  Object.assign(p.host.say, { local, project: (args) => (asked.push(args.gid), sample("project")) });
  const { session } = p.browser;
  const second = local.projects[1].gid;
  await session.set({ goto: { windowId: 1, kind: "local", gid: second, at: Date.now() } });
  await calm();
  assert.ok(p.main.includes(local.projects[0].name) && p.main.includes("ローカルの動き"), p.main);
  assert.deepEqual(asked, [second], "the one pressed, not the first");
  assert.equal(session.data.goto, undefined);
  // already there: the other one is chosen
  await session.set({ goto: { windowId: 1, kind: "local", gid: local.projects[0].gid, at: Date.now() } });
  await calm();
  assert.deepEqual(asked, [second, local.projects[0].gid]);
  // "more": what is local, with what was chosen left as it is
  await p.press("このページ");
  await session.set({ goto: { windowId: 1, kind: "local", at: Date.now() } });
  await calm();
  assert.deepEqual(asked.at(-1), local.projects[0].gid);
  assert.ok(p.main.includes("ローカルの動き"));
  // a gid that is not of something local chooses nothing
  for (const gid of ["1200000000000009", "desk:../x", { gid: second }, 5]) {
    const before = asked.length;
    await p.press("このページ");
    await session.set({ goto: { windowId: 1, kind: "local", gid, at: Date.now() } });
    await calm();
    assert.ok(asked.slice(before).every((g) => g === local.projects[0].gid), JSON.stringify(gid));
  }
});

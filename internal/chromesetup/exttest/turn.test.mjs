// The panel's other screens (design-panel.md 2.3 to 2.6): what is local, what awaits the
// user, and the answers read.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { POLL, start } from "../extension/panel.js";
import { fakeBrowser, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/0/0/1200000000000001/f";
const PROJECT = "https://app.asana.com/1/1/project/1200000000000009/list";
const ELSEWHERE = "https://example.com/";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

const req = (n) => `req:${n.toString(16).padStart(16, "0")}`;
const ended = (n, end = "answered") => ({ id: req(n), end, at: new Date(Date.parse("2026-12-24T00:00:00Z") + n * 1000).toISOString() });

// newHost answers as asagao does. answers are the requests that ended, the newest first.
function newHost({ replies = 1, approvals = 2, answers = sample("poll").turn.answers } = {}) {
  const host = {
    say: {},
    calls: [],
    asked: [],
    approval: "web",
    turn: { replies, approvals, answers, answers_cut: false },
    count: (cmd) => host.calls.filter((c) => c === cmd).length,
    answer(cmd, args, port) {
      host.calls.push(cmd);
      host.asked.push([cmd, args]);
      if (cmd in host.say) {
        const said = host.say[cmd];
        return typeof said === "function" ? said(args, port) : said;
      }
      const { turn } = host;
      switch (cmd) {
        case "hello":
          return { ...sample("hello"), approval: host.approval };
        case "poll":
          return { rev: "1", turn: structuredClone(turn) };
        case "queue": {
          const q = sample("queue");
          const rows = args.answers.map((id) => turn.answers.find((a) => a.id === id)).filter(Boolean);
          return {
            turn: structuredClone(turn),
            replies: q.replies.slice(0, turn.replies),
            approvals: q.approvals.slice(0, turn.approvals),
            answers: rows.map((a) => ({ ...a, name: `名前 ${parseInt(a.id.slice(4), 16)}`, question: "問い" })),
          };
        }
        case "answer":
          return { ...sample("answer-answered"), ...(turn.answers.find((a) => a.id === args.id) ?? { id: args.id }) };
        case "page":
          return sample({ [TASK]: "page-task", [PROJECT]: "page-project" }[args.url] ?? "page-none");
        default:
          return sample(cmd);
      }
    },
  };
  return host;
}

async function calm() {
  for (let i = 0; i < 20; i++) await settled();
}

async function open({ url = TASK, browser = fakeBrowser(), host = newHost(), ui = "ja" } = {}) {
  const chrome = browser.open({ ui, messages: realTexts(ui), host: host.answer });
  chrome.tab.url = url;
  chrome.tabs.update = async (id, change) => {
    chrome.moved.push([id, change]);
    chrome.tab.pendingUrl = change.url;
  };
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
    get count() {
      return document.body.all.find((e) => e.className === "count")?.textContent ?? "";
    },
    get cards() {
      return document.body.all.filter((e) => e.className === "card asked").length;
    },
    get front() {
      return document.body.all.find((e) => e.attributes["aria-current"] === "page")?.textContent;
    },
    async after(ms) {
      for (let left = ms; left > 0; left -= 100) {
        mock.timers.tick(Math.min(left, 100));
        await calm();
      }
    },
    async press(label, within = document.body) {
      const b = within.querySelectorAll("button").find((x) => !x.hidden && x.textContent.includes(label));
      assert.ok(b, `no button ${label} in ${document.body.textContent}`);
      b.click();
      await calm();
    },
    tab: (label) => p.press(label, by("tabs")),
    has(...all) {
      for (const s of all) assert.ok(p.main.includes(s), `no ${s} in ${p.main}`);
    },
  };
  await calm();
  return p;
}

const marks = (b) => Object.keys(b.local.data).filter((k) => k.startsWith("read:"));

test("what is local, from a page that is not Asana's: the projects, the tasks of one, what was done", async () => {
  const p = await open({ url: ELSEWHERE });
  p.has("Asana のタスクかプロジェクトを開いてください");
  await p.press("ローカルを見る");
  assert.equal(p.front, "ローカル");
  p.has("プロジェクト2", "リリースの準備", "作業メモ", "未完了 $N$ 4", "進行中", "画面を撮る", "ローカルの動き", "AI claude が $VERB$: 完了 ログインの文言の候補", "(プロジェクト)", "15 分前");
  assert.equal(p.by("foot").textContent, "");

  await p.press("作業メモ");
  assert.deepEqual(p.host.asked.at(-1), ["project", { gid: "desk:00000000000000a2" }]);
  await p.after(POLL);
  assert.deepEqual(p.host.asked.filter(([c]) => c === "project").length, 2);

  // a task of it opens in the panel; the page does not move
  await p.press("画面を撮る");
  assert.deepEqual(p.host.asked.at(-1), ["task", { gid: "desk:00000000000000b5" }]);
  p.has("リリースの手順を書く", "- 版を上げる", "控えを取る", "控えは毎回取りますか。", "PR #128");
  assert.equal(p.front, "ローカル");
  await p.press("控えを取る"); // its subtask, over it
  assert.deepEqual(p.host.asked.at(-1), ["task", { gid: "desk:00000000000000b3" }]);
  await p.press("← 戻る");
  assert.deepEqual(p.host.asked.at(-1), ["task", { gid: "desk:00000000000000b5" }]);
  await p.press("← 戻る");
  p.has("ローカルの動き");
  assert.deepEqual(p.chrome.moved, []);
});

test("the project chosen is gone: the first; none at all: how to make one", async () => {
  const p = await open();
  await p.tab("ローカル");
  await p.press("作業メモ");
  p.host.say.local = { ...sample("local"), projects: sample("local").projects.slice(0, 1), projects_total: 1 };
  p.host.turn.replies = 0; // (something changed)
  await p.after(POLL);
  assert.deepEqual(p.host.asked.filter(([c]) => c === "project").at(-1), ["project", { gid: "desk:00000000000000a1" }]);
  p.host.say.project = "not_found"; // deleted between the two
  p.host.turn.replies = 1;
  await p.after(POLL);
  p.has("ローカルの動き");
  p.host.say.local = { projects: [], projects_total: 0, activity: [] };
  p.host.turn.replies = 0;
  await p.after(POLL);
  p.has("ローカルのプロジェクトは、まだありません");
});

test("a subtask of the page opens over it; another page in front takes its place", async () => {
  const p = await open();
  await p.press("文言の一覧を作る");
  p.has("← 戻る", "リリースの手順を書く");
  p.chrome.tab.url = PROJECT;
  p.chrome.tabs.onUpdated.fire(7, { url: PROJECT });
  await calm();
  p.has("ローカルのものが付いたタスク");
  assert.ok(!p.main.includes("戻る"));
  await p.press("画面を撮る");
  p.has("リリースの手順を書く");
  await p.press("← 戻る");
  p.has("ローカルのものが付いたタスク");

  // while another tab is in front, the page moving changes nothing there
  await p.tab("ローカル");
  const pages = p.host.count("page");
  p.chrome.tab.url = TASK;
  p.chrome.tabs.onUpdated.fire(7, { url: TASK });
  await calm();
  p.has("ローカルの動き");
  assert.equal(p.host.count("page"), pages);
  await p.tab("このページ");
  p.has("ログイン画面の文言を直す");
});

test("a local task that went to Asana, and one that is gone", async () => {
  const p = await open();
  p.host.say.task = sample("task-moved");
  await p.press("文言の一覧を作る");
  p.has("Asana に送りました");
  await p.press("開く");
  assert.deepEqual(p.chrome.moved, []); // (its page is in front already)
  p.has("ログイン画面の文言を直す");
  p.host.say.task = "not_found";
  await p.press("文言の一覧を作る");
  p.has("見つかりません");
  assert.equal(p.by("notice").textContent, "");
  await p.press("← 戻る");
  p.has("ログイン画面の文言を直す");
});

test("what awaits the user: the oldest first, with the commands to approve", async () => {
  const p = await open({ url: PROJECT });
  assert.equal(p.count, "6");
  await p.tab("あなたの番");
  const kinds = p.document.body.all.filter((e) => e.className.startsWith("chip")).map((e) => e.textContent);
  assert.deepEqual(kinds, ["期限が切れました", "戻されました", "返事待ち", "答えが来ました", "承認待ち", "保留"]);
  p.has("「Sign in」にそろえてよいですか。", "AI claude: 期日 2026-12-25 → 2026-12-27", "作成: 英語の画面を撮る", "ほか $N$ 件 1", "asagao web open apv_aaaaaaaaaaaaaaaaaaaa");
  assert.ok(p.by("foot").textContent.includes("承認はパネルではできません"));
  await p.press("写す");
  assert.deepEqual(p.document.copied, ["asagao web open apv_aaaaaaaaaaaaaaaaaaaa"]);

  await p.press("開く"); // the reply: the page in front moves, and the panel shows it
  assert.deepEqual(p.chrome.moved, [[7, { url: TASK }]]);
  assert.equal(p.front, "このページ");
  p.has("ログイン画面の文言を直す", "返事は TUI で書けます");

  const host = newHost({ answers: [] });
  host.approval = "tui";
  const local = sample("queue").replies[0];
  host.say.queue = { ...sample("queue"), turn: host.turn, replies: [{ ...local, gid: "desk:00000000000000b1" }] };
  const q = await open({ host });
  await q.tab("あなたの番");
  q.has("asagao open --approval apv_aaaaaaaaaaaaaaaaaaaa");
  await q.press("開く"); // a local one: the page stays
  assert.deepEqual(q.chrome.moved, []);
  q.has("控えは毎回取りますか。");
});

test("nothing awaits the user; no command of an id of another form", async () => {
  const p = await open({ host: newHost({ replies: 0, approvals: 0, answers: [] }) });
  assert.equal(p.count, "");
  await p.tab("あなたの番");
  p.has("あなたの番のものはありません");

  const q = await open();
  const [a] = sample("queue").approvals;
  q.host.say.queue = { ...sample("queue"), approvals: ["apv_a; rm -rf x", "", "apv_AAAAAAAAAAAAAAAAAAAA", `${a.id}\n`].map((id) => ({ ...a, id })) };
  await q.tab("あなたの番");
  assert.equal(q.document.querySelectorAll("code").length, 0);
});

test("an answer read leaves the list and the counts of every window, and can be read again", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const q = await open({ browser });
  await p.tab("あなたの番");
  assert.deepEqual([p.count, p.cards, q.count], ["6", 6, "6"]);
  await p.press("答えを読む");
  p.has("英語の文言の候補を 3 つ出して", "2. Log in", "AI claude-code", "読んだ印は、この拡張の中だけに残ります");
  assert.deepEqual(browser.local.data["read:req:00000000000000c1"], { end: "answered", at: Date.now() });
  assert.deepEqual([p.count, q.count], ["5", "5"]);
  await p.press("← 戻る");
  assert.equal(p.cards, 5);
  assert.ok(!p.main.includes("答えを読む"));

  await p.press("読んだ答え");
  assert.equal(p.cards, 6);
  p.has("名前 193", "TUI の「答え」の数は");
  await p.press("もう一度読む");
  p.has("2. Log in");
  assert.equal(p.count, "5");

  // the same request ending another way, and a new one, are to read again
  p.host.turn.answers = [ended(200), { ...p.host.turn.answers[0], end: "returned" }, ...p.host.turn.answers.slice(1)];
  await p.after(POLL);
  assert.equal(p.count, "7");
});

test("given back, expired, with proposals: what is said", async () => {
  for (const [name, ...texts] of [
    ["answer-returned", "戻されました", "リポジトリを開けませんでした"],
    ["answer-expired", "期限が切れました", "受け取りましたが"],
    ["answer-proposals", "提案は TUI で見られます"],
  ]) {
    const { id, end, at } = sample(name);
    const p = await open({ host: newHost({ replies: 0, approvals: 0, answers: [{ id, end, at }] }) });
    p.host.say.answer = sample(name);
    await p.tab("あなたの番");
    await p.press(end === "answered" ? "答えを読む" : "わけを読む");
    p.has(...texts);
    assert.equal(p.count, "", name);
  }
});

test("not read: not there yet, failed, hidden before it came, covered, or the mark not written", async () => {
  const reading = async (host = newHost()) => {
    const p = await open({ host });
    await p.tab("あなたの番");
    return p;
  };
  const failed = await reading();
  failed.host.say.answer = "busy";
  await failed.press("答えを読む");
  failed.has("更新できませんでした", "← 戻る");
  assert.deepEqual([marks(failed.browser), failed.count], [[], "6"]);
  delete failed.host.say.answer; // it is read by itself later, and counts then
  await failed.after(POLL);
  assert.equal(failed.count, "5");

  const hidden = await reading();
  hidden.host.say.answer = () => undefined;
  await hidden.press("答えを読む");
  const port = hidden.chrome.ports[0];
  const { id } = port.sent.at(-1);
  await hidden.press("隠す");
  port.onMessage.fire({ v: 1, id, ok: true, data: sample("answer-answered") });
  await calm();
  assert.deepEqual(marks(hidden.browser), []);

  const covered = await reading();
  covered.host.say.answer = () => {
    covered.document.visibilityState = "hidden";
    return sample("answer-answered");
  };
  await covered.press("答えを読む");
  assert.deepEqual(marks(covered.browser), []);
  covered.document.see("visible");
  await calm();
  assert.deepEqual(marks(covered.browser), ["read:req:00000000000000c1"]);

  const unwritten = await reading();
  unwritten.browser.local.fail.set = true;
  await unwritten.press("答えを読む");
  unwritten.has("2. Log in");
  assert.ok(unwritten.by("notice").textContent.includes("読んだ印を残せませんでした"));
  assert.equal(unwritten.count, "6");
  await unwritten.press("← 戻る");
  assert.deepEqual([unwritten.cards, unwritten.by("notice").textContent], [6, ""]);
});

test("an answer that is gone is said so, and counts as read", async () => {
  const p = await open();
  p.host.say.answer = "not_found";
  await p.tab("あなたの番");
  await p.press("答えを読む");
  p.has("答えはもう残っていません");
  assert.equal(p.count, "5");
  assert.equal(p.browser.local.data["read:req:00000000000000c1"].end, "answered");
});

test("two windows read one each: both marks stay", async () => {
  const browser = fakeBrowser();
  const [p, q] = [await open({ browser }), await open({ browser })];
  for (const x of [p, q]) await x.tab("あなたの番");
  p.document.button("答えを読む").click();
  q.document.button("わけを読む").click();
  await calm();
  assert.equal(marks(browser).length, 2);
  assert.deepEqual([p.count, q.count], ["4", "4"]);
});

test("many: 50 of a kind, what is left out, and a new one among many read", async () => {
  const many = Array.from({ length: 60 }, (_, i) => ended(60 - i));
  const host = newHost({ replies: 0, approvals: 0, answers: many });
  const p = await open({ host });
  await p.tab("あなたの番");
  assert.deepEqual([p.count, p.cards], ["60", 50]);
  p.has("ほかに $N$ 件 (TUI で見られます) 10", "名前 1問い"); // the oldest first
  assert.ok(!p.main.includes("名前 51"));

  // all read, then a new one
  for (const a of many) await p.browser.local.set({ [`read:${a.id}`]: { end: a.end, at: 1 } });
  await calm();
  assert.deepEqual([p.count, p.cards], ["", 0]);
  host.turn.answers = [ended(99), ...many];
  await p.after(POLL);
  assert.deepEqual([p.count, p.cards], ["1", 1]);
  p.has("名前 99");
  await p.press("読んだ答え");
  assert.equal(p.cards, 51);
  p.has("名前 60", "TUI で見られます) 10");
  assert.ok(host.asked.filter(([c]) => c === "queue").every(([, a]) => a.answers.length <= 100));

  host.turn.answers_cut = true;
  await p.after(POLL);
  p.has("これより古い答えは TUI で見られます");
});

test("the list and the counts change together: a second queue gets the name of what came meanwhile", async () => {
  const p = await open({ host: newHost({ replies: 0, approvals: 0, answers: [ended(1)] }) });
  await p.tab("あなたの番");
  const { answer } = p.host;
  p.host.turn.answers = [ended(2), ended(1)];
  let queues = 0;
  p.host.say.queue = (args) => {
    if (++queues === 1) p.host.turn.answers = [ended(3), ended(2), ended(1)]; // between the poll and it
    assert.deepEqual([p.count, p.cards], ["1", 1], "one changed before the other");
    const { queue } = p.host.say;
    delete p.host.say.queue;
    const said = answer("queue", args);
    p.host.say.queue = queue;
    return said;
  };
  await p.after(POLL);
  assert.deepEqual([queues, p.count, p.cards], [2, "3", 3]);
  assert.ok(!p.main.includes("読み込み中"));

  // it never gives the name: a line stands for it, and the next poll fills it
  const all = p.host.turn.answers;
  p.host.say.queue = () => ({ turn: { ...p.host.turn, answers: [ended(4), ...all] }, replies: [], approvals: [], answers: all });
  p.host.turn.answers = [ended(4), ...all];
  await p.after(POLL);
  assert.deepEqual([p.count, p.cards], ["4", 4]);
  p.has("(読み込み中)");
  delete p.host.say.queue;
  await p.after(POLL);
  p.has("名前 4");
});

test("an old turn another wrote is put right by the next poll", async () => {
  const p = await open();
  await p.browser.session.set({ turn: { replies: 0, approvals: 0, answers: [], answers_cut: false } });
  await calm();
  assert.equal(p.count, "");
  await p.after(POLL);
  assert.equal(p.count, "6");
});

test("only counts, ids and times are kept in the storage", async () => {
  const p = await open();
  await p.tab("あなたの番");
  await p.press("答えを読む");
  await p.tab("ローカル");
  const kept = JSON.stringify([p.browser.local.data, p.browser.session.data]);
  assert.doesNotMatch(kept, /ログイン|Sign|AI|文言|desk:|apv_/);
});

test("hidden: the tabs and the counts go at once, in every window, and nothing is asked on the way back", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const q = await open({ browser });
  await p.tab("あなたの番");
  const { get } = browser.local;
  let go;
  // the marks are being read when it is hidden
  browser.local.get = async (key) => {
    if (key === null) await new Promise((resolve) => (go = resolve));
    return get(key);
  };
  await q.tab("あなたの番");
  p.document.button("隠す").click();
  await calm();
  const calls = p.host.calls.length + q.host.calls.length;
  go();
  await calm();
  browser.local.get = get;
  for (const x of [p, q]) {
    await x.after(POLL);
    assert.ok(x.main.includes("中身を隠しています"));
    assert.ok(x.by("tabs").hidden);
    assert.equal(x.by("tabs").textContent + x.by("foot").textContent, "");
    assert.equal(x.chrome.ports.filter((y) => !y.disconnected).length, 0);
  }
  assert.equal(p.host.calls.length + q.host.calls.length, calls);
  await p.press("もう一度出す");
  assert.equal(p.front, "このページ");
  assert.equal(p.count, "6");
});

test("a late answer of a screen left is not shown", async () => {
  const p = await open();
  p.host.say.local = () => undefined;
  await p.tab("ローカル");
  const port = p.chrome.ports[0];
  const { id } = port.sent.at(-1);
  await p.tab("あなたの番");
  port.onMessage.fire({ v: 1, id, ok: true, data: sample("local") });
  await calm();
  p.has("古い順");
  assert.ok(!p.main.includes("ローカルの動き"));
});

test("asagao cannot be reached: no tabs, and back where it was once it can", async () => {
  const p = await open();
  await p.tab("ローカル");
  p.host.say.poll = p.host.say.hello = "old_store";
  await p.after(POLL);
  p.has("asagao のデータが前の版");
  assert.ok(p.by("tabs").hidden);
  p.host.say = {};
  await p.press("もう一度つなぐ");
  p.has("ローカルの動き");
  assert.ok(!p.by("tabs").hidden);
});

test("texts others wrote stay texts on these screens too", async () => {
  for (const s of ["<img src=x onerror=alert(1)>", "javascript:alert(1)", "\u202eabc", "あ".repeat(4000)]) {
    const row = { gid: s, name: s, completed: false, assignee: s };
    const host = newHost({ replies: 1, approvals: 1, answers: [ended(1)] });
    host.say.local = { projects: [{ gid: s, name: s, open: 1 }, sample("local").projects[0]], projects_total: 2, activity: [{ by: s, verb: s, name: s, note: s, at: s }] };
    host.say.project = { gid: s, name: s, open: 1, sections: [{ name: s, tasks: [row, { ...row, gid: "desk:00000000000000b1" }] }], tasks_total: 2 };
    host.say.task = { task: { ...row, project: s, section: s, parent: { gid: s, name: s }, notes: s, subtasks: [row], comments: [], pulls: [{ title: s, url: s, status: s }] } };
    host.say.queue = {
      turn: host.turn,
      replies: [{ gid: s, name: s, by: s, at: s, text: s }],
      approvals: [{ id: s, state: s, name: s, by: s, at: s, changes: s }],
      answers: [{ ...ended(1), name: s, question: s }],
    };
    host.say.answer = { ...ended(1), name: s, question: s, by: s, answer: s, reason: s };
    const p = await open({ host });
    const allowed = ["b", "bdi", "button", "div", "footer", "h2", "h3", "li", "main", "nav", "p", "path", "section", "span", "svg", "time", "ul"];
    const clean = (n, where) => {
      assert.equal(p.main.split(s).length - 1, n, `${where} ${s}`);
      assert.deepEqual(p.document.body.all.map((e) => e.tagName).filter((x) => !allowed.includes(x)), [], where);
    };
    await p.tab("ローカル");
    clean(5, "local"); // (the first project cannot be asked for)
    host.say.local.projects.shift();
    host.turn.replies = 2;
    await p.after(POLL);
    clean(8, "project");
    await p.press(s, p.by("main"));
    clean(7, "task");
    await p.tab("あなたの番");
    clean(7, "queue");
    assert.equal(p.document.button("開く"), undefined);
    await p.press("答えを読む");
    clean(4, "answer");
  }
});

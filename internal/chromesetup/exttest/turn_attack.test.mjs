// Attacks on the panel's other screens, the counts and the service worker
// (design-panel.md 2.3 to 2.6, 4 to 6): hiding in the middle of things, storage that is slow
// or fails, the bounds of the counts and of the marks, and answers of broken forms.
import assert from "node:assert/strict";
import { afterEach, beforeEach, mock, test } from "node:test";

import { POLL, REREAD, RETRY, SLOW, start } from "../extension/panel.js";
import { sweepMarks } from "../extension/turn.js";
import { fakeBrowser, fakeWorker, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/0/0/1200000000000001/f";
const NOW = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: NOW });
});
afterEach(() => delete globalThis.chrome);

async function calm() {
  for (let i = 0; i < 40; i++) await settled();
}

const req = (n) => `req:${n.toString(16).padStart(16, "0")}`;
const ended = (n, end = "answered") => ({ id: req(n), end, at: new Date(NOW - 3_600_000 + n * 1000).toISOString() });
const marks = (b) => Object.keys(b.local.data).filter((k) => k.startsWith("read:"));

// gate holds what is said until open is called.
function gate() {
  let open;
  const wait = new Promise((resolve) => (open = resolve));
  return { wait, open };
}

function newHost({ replies = 1, approvals = 2, answers = sample("poll").turn.answers } = {}) {
  const host = {
    say: {},
    calls: [],
    asked: [],
    turn: { replies, approvals, answers, answers_cut: false },
    held: [],
    // hold keeps the answers to cmd back; release sends them.
    hold(cmd) {
      host.say[cmd] = (args, port) => {
        host.held.push({ cmd, args, port, id: port.sent.at(-1).id });
      };
    },
    release() {
      const held = host.held.splice(0);
      for (const cmd of held.map((h) => h.cmd)) delete host.say[cmd];
      for (const h of held) h.port.onMessage.fire({ v: 2, id: h.id, ok: true, data: host.data(h.cmd, h.args) });
    },
    data(cmd, args) {
      const { turn } = host;
      switch (cmd) {
        case "hello":
          return sample("hello");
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
          return sample(args.url === TASK ? "page-task" : "page-none");
        default:
          return sample(cmd);
      }
    },
    answer(cmd, args, port) {
      host.calls.push(cmd);
      host.asked.push([cmd, args]);
      if (cmd in host.say) {
        const said = host.say[cmd];
        return typeof said === "function" ? said(args, port) : said;
      }
      return host.data(cmd, args);
    },
  };
  return host;
}

async function open({ url = TASK, browser = fakeBrowser(), host = newHost() } = {}) {
  const chrome = browser.open({ messages: realTexts("ja"), host: host.answer });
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
    async after(ms) {
      for (let left = ms; left > 0; left -= 1000) {
        mock.timers.tick(Math.min(left, 1000));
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
  };
  await calm();
  return p;
}

// worker starts the service worker in browser. say is what asagao answers: data, or a code.
async function worker({ browser = fakeBrowser(), say = sample("poll"), prepare } = {}) {
  const w = {
    browser,
    say,
    asked: 0,
    async alarm() {
      chrome.alarms.onAlarm.fire({ name: "poll" });
      await calm();
    },
  };
  const chrome = browser.open({
    messages: realTexts("ja"),
    async native() {
      w.asked++;
      const said = typeof w.say === "function" ? await w.say() : w.say;
      return typeof said === "string" ? { v: 2, id: 1, ok: false, error: { code: said } } : { v: 2, id: 1, ok: true, data: said };
    },
  });
  Object.assign(w, fakeWorker(chrome), { chrome });
  prepare?.(w, chrome);
  await w.started();
  await calm();
  return w;
}

async function nothingLeft(p, w, what) {
  assert.ok(p.main.includes("中身を隠しています"), `${what}: ${p.main}`);
  assert.equal(p.by("tabs").textContent + p.by("foot").textContent + p.by("notice").textContent + p.by("status").textContent, "", what);
  assert.ok(p.by("tabs").hidden, what);
  assert.equal(p.chrome.ports.filter((x) => !x.disconnected).length, 0, what);
  assert.equal(p.browser.session.data.turn, undefined, what);
  if (w) {
    assert.equal(w.icon.text, "", what);
    assert.equal(w.icon.title, "asagao を開く", what);
    assert.equal(await w.chrome.alarms.get("poll"), undefined, what);
  }
}

// The ways into each screen: what is held back, and the presses that ask for it.
const SCREENS = [
  ["local", "local", async (p) => p.tab("ローカル")],
  ["the project of local", "project", async (p) => p.tab("ローカル")],
  ["a local task", "task", async (p) => p.press("文言の一覧を作る")],
  ["what awaits", "queue", async (p) => p.tab("あなたの番")],
  [
    "an answer",
    "answer",
    async (p) => {
      await p.tab("あなたの番");
      await p.press("答えを読む");
    },
  ],
  [
    "back to the list",
    "queue",
    async (p, hold) => {
      await p.tab("あなたの番");
      await p.press("答えを読む");
      hold();
      await p.press("← 戻る");
    },
    true,
  ],
  [
    "a reply opened",
    "page",
    async (p, hold) => {
      await p.tab("あなたの番");
      p.chrome.tab.url = "https://example.com/";
      p.chrome.tabs.onUpdated.fire(7, { url: p.chrome.tab.url });
      await calm();
      hold();
      await p.press("開く");
    },
    true,
  ],
];

for (const [what, cmd, go, late] of SCREENS) {
  test(`hidden in the middle of ${what}: nothing is left, and nothing more is asked`, async () => {
    const browser = fakeBrowser();
    const w = await worker({ browser });
    await w.alarm();
    const host = newHost();
    const p = await open({ browser, host });
    const hold = () => host.hold(cmd);
    if (!late) hold();
    await go(p, hold);
    assert.equal(host.held.length, 1, "nothing is held");
    await p.press("隠す");
    const calls = host.calls.length;
    const asked = w.asked;
    const before = marks(browser);
    host.release();
    await calm();
    await w.alarm();
    await p.after(Math.max(POLL, RETRY, REREAD));
    await nothingLeft(p, w, what);
    assert.deepEqual([host.calls.length, w.asked, marks(browser)], [calls, asked, before], what);
    assert.doesNotMatch(p.document.body.textContent, /ログイン|文言|名前|控え/);
  });
}

test("hidden while the page is being moved by a reply: it does not come back", async () => {
  for (const at of ["query", "update", "create"]) {
    const browser = fakeBrowser();
    const w = await worker({ browser }); // (it clears what is in storage.session)
    const p = await open({ browser, url: at === "create" ? "https://example.com/" : "https://app.asana.com/0/home" });
    await p.tab("あなたの番");
    const g = gate();
    const before = p.chrome.tabs[at];
    p.chrome.tabs[at] = async (...args) => {
      await g.wait;
      return before(...args);
    };
    await p.press("開く");
    await p.press("隠す");
    const calls = p.host.calls.length;
    g.open();
    await calm();
    await p.after(RETRY);
    await nothingLeft(p, w, at);
    assert.equal(p.host.calls.length, calls, at);
    if (at === "query") assert.deepEqual([p.chrome.moved, p.chrome.opened], [[], []]);
  }
});

test("hidden while the worker is in the middle of a look, at each step", async () => {
  for (const [what, slow] of [
    ["asagao", (w, c, g) => (w.say = async () => (await g.wait, sample("poll")))],
    ["the turn written", (w, c, g) => wrap(w.browser.session, "set", g)],
    ["the marks read", (w, c, g) => wrap(w.browser.local, "get", g, (key) => key === null)],
    ["the number written", (w, c, g) => wrap(c.action, "setBadgeText", g, (o) => o.text !== "")],
    ["the title written", (w, c, g) => wrap(c.action, "setTitle", g, (o) => o.title.includes("6"))],
    ["the alarm made", (w, c, g) => wrap(c.alarms, "create", g)],
  ]) {
    const w = await worker();
    const g = gate();
    if (what === "the alarm made") await w.chrome.alarms.clearAll(); // (gone: it is made anew)
    slow(w, w.chrome, g);
    await w.alarm();
    await w.browser.local.set({ hidden: true });
    await calm();
    g.open();
    await calm();
    assert.deepEqual([w.icon.text, w.browser.session.data.turn, await w.chrome.alarms.get("poll")], ["", undefined, undefined], what);
  }
});

// wrap makes the first call of o[name] that fits wait for g.
function wrap(o, name, g, fits = () => true) {
  const before = o[name];
  let held = false;
  o[name] = async (...args) => {
    if (!held && fits(...args)) {
      held = true;
      await g.wait;
    }
    return before(...args);
  };
}

test("the bounds: 50, 51, 100 and 500 answers, read and not", async () => {
  for (const [n, read, cards, badge] of [
    [50, 0, 50, "50"],
    [51, 0, 50, "51"],
    [100, 0, 50, "99+"],
    [100, 1, 50, "99"],
    [500, 0, 50, "99+"],
    [500, 450, 50, "50"],
    [500, 500, 0, ""],
  ]) {
    const answers = Array.from({ length: n }, (_, i) => ended(n - i));
    const host = newHost({ replies: 0, approvals: 0, answers });
    host.turn.answers_cut = n === 500;
    const browser = fakeBrowser();
    for (const a of answers.slice(0, read)) await browser.local.set({ [`read:${a.id}`]: { end: a.end, at: NOW } });
    const w = await worker({ browser, say: { turn: host.turn } });
    await w.alarm();
    const p = await open({ browser, host });
    await p.tab("あなたの番");
    const what = `${n} with ${read} read`;
    assert.deepEqual([p.count, w.icon.text, p.cards], [badge, badge, cards], what);
    const rest = n - read - cards;
    assert.equal(p.main.includes("ほかに"), rest > 0, what);
    if (rest > 0) assert.ok(p.main.includes(`10`) || p.main.includes(String(rest)), what);
    assert.equal(p.main.includes("これより古い答えは"), n === 500, what);
    if (read > 0) {
      await p.press("読んだ答え");
      assert.equal(p.cards, cards + Math.min(read, 50), what);
      assert.ok(!p.main.includes("読み込み中"), what);
    }
    assert.ok(host.asked.filter(([c]) => c === "queue").every(([, a]) => a.answers.length <= 100), what);
  }
});

test("a mark is cleared only past the minute before the poll was sent; never when the list is cut", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open({});
  const marked = async () => {
    for (const [n, at] of [[1, NOW - 60_000], [2, NOW - 60_001], [3, NOW + 3_600_000], [4, 0], [5, 0]]) {
      await browser.local.set({ [`read:${req(n)}`]: { end: "answered", at } });
    }
    await browser.local.set({ [`read:${req(6)}`]: { end: "answered" }, badge: true });
  };
  await marked();
  await sweepMarks(chrome, { answers: [ended(5)], answers_cut: true }, NOW);
  assert.equal(marks(browser).length, 6);
  await sweepMarks(chrome, { answers: [ended(5)], answers_cut: false }, NOW);
  assert.deepEqual(marks(browser).sort(), [1, 3, 5].map((n) => `read:${req(n)}`));
  assert.equal(browser.local.data.badge, true);
});

test("the worker clears by the time it asked, not by when the answer came; a failed remove is tried again", async () => {
  const w = await worker();
  await w.browser.local.set({ [`read:${req(9)}`]: { end: "answered", at: NOW - 59_000 } });
  const g = gate();
  w.say = async () => (await g.wait, sample("poll"));
  await w.alarm();
  mock.timers.tick(10_000); // (slow)
  g.open();
  await calm();
  assert.equal(marks(w.browser).length, 1);

  w.say = sample("poll");
  mock.timers.tick(60_000);
  w.browser.local.fail.remove = true;
  await w.alarm();
  assert.deepEqual([marks(w.browser).length, w.icon.text, (await w.chrome.alarms.get("poll")).periodInMinutes], [1, "6", 1]);
  delete w.browser.local.fail.remove;
  await w.alarm();
  assert.equal(marks(w.browser).length, 0);
});

test("storage that fails in the worker: no number that may be wrong, and it recovers", async () => {
  const w = await worker();
  await w.alarm();
  w.browser.local.fail.get = true;
  await w.browser.local.set({ [`read:${req(0xc1)}`]: { end: "answered", at: NOW } });
  await calm();
  assert.equal(w.icon.text, "");
  delete w.browser.local.fail.get;
  await w.alarm();
  await w.browser.local.set({ [`read:${req(0xc2)}`]: { end: "returned", at: NOW } });
  await calm();
  assert.equal(w.icon.text, "4");

  w.browser.session.fail.set = true;
  w.say = { turn: { replies: 9, approvals: 0, answers: [] } };
  await w.alarm();
  delete w.browser.session.fail.set;
  await w.alarm();
  assert.equal(w.icon.text, "9");
});

test("a panel whose storage fails keeps its counts and marks nothing it could not", async () => {
  const p = await open();
  await p.tab("あなたの番");
  assert.equal(p.count, "6");
  p.browser.session.fail.set = true;
  p.host.turn.replies = 3;
  await p.after(POLL);
  assert.deepEqual([p.count, p.cards], ["8", 6 + 0]);
  delete p.browser.session.fail.set;
  await p.after(POLL);
  assert.equal(p.browser.session.data.turn.replies, 3);
});

test("the alarm: 1 minute, 15 after a failure, none while the number is not wanted", async () => {
  const w = await worker();
  await w.browser.local.set({ badge: false });
  await calm();
  assert.equal(await w.chrome.alarms.get("poll"), undefined);
  const asked = w.asked;
  await w.alarm();
  w.chrome.runtime.onStartup.fire();
  await w.browser.session.set({ turn: sample("poll").turn }); // (a panel)
  await calm();
  assert.deepEqual([w.asked, w.icon.text, await w.chrome.alarms.get("poll")], [asked, "", undefined]);

  w.say = "unreachable";
  await w.browser.local.set({ badge: true });
  await calm();
  assert.deepEqual([w.icon.text, (await w.chrome.alarms.get("poll")).periodInMinutes], ["", 15]);

  // off while asagao is being asked
  const g = gate();
  w.say = async () => (await g.wait, sample("poll"));
  await w.alarm();
  await w.browser.local.set({ badge: false });
  await calm();
  g.open();
  await calm();
  assert.deepEqual([w.icon.text, await w.chrome.alarms.get("poll")], ["", undefined]);
});

test("switching before the answers come: the last screen is shown, and nothing is marked read", async () => {
  const p = await open();
  await p.tab("あなたの番");
  p.host.hold("answer");
  await p.press("答えを読む");
  await p.after(SLOW);
  await p.press("← 戻る");
  await p.tab("ローカル");
  await p.tab("あなたの番");
  p.host.release();
  await calm();
  assert.deepEqual([marks(p.browser), p.count], [[], "6"]);
  assert.ok(p.main.includes("古い順"));

  // pressed again and again while it is slow: one back is enough
  p.host.hold("answer");
  const b = p.document.button("答えを読む");
  b.click();
  b.click();
  b.click();
  await calm();
  await p.after(SLOW);
  await p.press("← 戻る");
  assert.ok(p.main.includes("古い順"));
  assert.ok(!p.main.includes("← 戻る"));
});

test("a failure and then the guide, then back: the screen and the count are the same", async () => {
  const p = await open();
  await p.tab("あなたの番");
  p.host.say.poll = "busy";
  await p.after(POLL);
  assert.ok(p.by("notice").textContent.includes("更新できませんでした"));
  assert.equal(p.cards, 6);
  p.host.say.poll = p.host.say.hello = p.host.say.queue = "bad_config";
  await p.after(POLL);
  assert.ok(p.by("tabs").hidden);
  p.document.see("hidden");
  const calls = p.host.calls.length;
  await p.after(RETRY * 3);
  assert.equal(p.host.calls.length, calls);
  p.host.say = {};
  p.document.see("visible");
  await calm();
  await p.after(RETRY);
  assert.deepEqual([p.by("tabs").hidden, p.count, p.cards, p.by("notice").textContent], [false, "6", 6, ""]);
});

const NASTY = ["<img src=x onerror=alert(1)>", "javascript:alert(1)", "\u202egnp.exe", "__proto__", "constructor", "x".repeat(100_000)];
const BROKEN = [null, 0, 1, true, "", "__proto__", [], [null, 1, "a", []], {}, JSON.parse('{"__proto__":{"polluted":1}}')];

// broken gives copies of v with one value anywhere in it replaced by another.
function* broken(v) {
  for (const b of [...BROKEN, ...NASTY]) yield b;
  if (v === null || typeof v !== "object") return;
  for (const k of Object.keys(v)) {
    for (const b of broken(v[k])) {
      const copy = Array.isArray(v) ? [...v] : { ...v };
      copy[k] = b;
      yield copy;
    }
  }
}

test("answers of broken forms: no link, no command and no pressable row of them", async () => {
  const lib = await import("../extension/lib.js");
  const { makeViews } = await import("../extension/views.js");
  const document = panelDocument();
  const pressed = [];
  const act = new Proxy({}, { get: (_, name) => (arg) => pressed.push([name, arg]) });
  const views = makeViews(document, { t: (k) => k, lang: "ja", act });
  const main = document.getElementById("main");
  let seen = 0;
  const show = (state, about) => {
    main.replaceChildren(...views.view(state, about));
    seen++;
    for (const e of main.all) {
      assert.ok(!["img", "script", "iframe"].includes(e.tagName));
      if (e.tagName === "a") assert.match(e.href, /^https:\/\/github\.com\//);
      if (e.tagName === "code") assert.match(e.textContent, /^asagao( (web open|open --approval|task show|chrome status|chrome install)( (apv_[a-z2-7]{20}|[0-9]{1,32}))?)?$/);
    }
    pressed.length = 0;
    for (const b of main.querySelectorAll("button")) if (b.on.click && b.className === "row open") b.click();
    for (const [name, arg] of pressed) {
      if (name === "openLocal" || name === "choose") assert.match(arg, /^desk:[0-9a-f]{16}$/);
      if (name === "openTask") assert.match(String(arg), /^[0-9]{1,32}$/);
    }
  };
  for (const d of broken(sample("local"))) {
    const local = lib.checkLocal(d);
    if (local) show("local", { page: { ...local, project: null } });
  }
  for (const d of broken(sample("project"))) {
    const project = lib.checkProject(d);
    if (project) show("local", { page: { projects: [], projectsTotal: 0, activity: [{ by: "a", verb: "b", name: "c", note: "", at: "" }], project } });
  }
  for (const name of ["task", "task-moved"]) {
    for (const d of broken(sample(name))) {
      const page = lib.checkTask(d);
      if (page) show(lib.screenOf({ hidden: false, synced: true, page }), { page });
    }
  }
  for (const name of ["answer-answered", "answer-returned", "answer-expired", "answer-proposals"]) {
    for (const d of broken(sample(name))) {
      const answer = lib.checkAnswer(d);
      if (answer) show("answer", { page: { kind: "answer", answer } });
    }
  }
  // (the rows of the answers are left as they are: see the report)
  const q = sample("queue");
  for (const d of broken({ ...q, answers: [] })) {
    const queue = lib.checkQueue(d);
    if (queue) show("turn", { list: lib.turnList(queue, {}, true), unfolded: true, where: "web" });
  }
  assert.ok(seen > 1000, String(seen));
  assert.equal({}.polluted, undefined);
});

test("broken answers in a running panel and worker: nothing of them is kept, and nothing breaks", async () => {
  const browser = fakeBrowser();
  const w = await worker({ browser });
  const host = newHost();
  const p = await open({ browser, host });
  await p.tab("あなたの番");
  for (const b of [...BROKEN, ...NASTY]) {
    for (const turn of [b, { replies: b, approvals: b, answers: b, answers_cut: b, name: "秘密" }, { replies: 1, approvals: 0, answers: [{ id: b, end: b, at: b }] }]) {
      host.say.poll = w.say = { rev: String(Math.random()), turn };
      host.say.queue = { turn, replies: b, approvals: b, answers: b };
      await w.alarm();
      await p.after(POLL);
      const kept = JSON.stringify(browser.session.data.turn ?? {});
      assert.doesNotMatch(kept, /秘密|alert|javascript|xxxx/);
      assert.match(w.icon.text, /^([1-9][0-9]?|99\+)?$/);
    }
  }
  host.say = {};
  w.say = sample("poll");
  await w.alarm();
  await p.after(POLL);
  assert.deepEqual([p.count, p.cards, w.icon.text], ["6", 6, "6"]);
});

test("hidden while the number is written, with a turn that cannot be taken away: still no number", async () => {
  const w = await worker();
  const g = gate();
  w.browser.session.fail.remove = true; // (so that no later painting puts it right)
  await w.alarm();
  wrap(w.chrome.action, "setBadgeText", g, (o) => o.text !== "");
  await w.browser.local.set({ [`read:${req(0xc1)}`]: { end: "answered", at: NOW } }); // (one painting only)
  await calm();
  await w.browser.local.set({ hidden: true });
  await calm();
  g.open();
  await calm();
  assert.equal(w.icon.text, "");
});

test("a row of an answer with an end of another kind", async () => {
  const host = newHost();
  host.say.queue = (args) => {
    const d = host.data("queue", args);
    return { ...d, answers: d.answers.map((a) => ({ ...a, end: "declined" })) };
  };
  const p = await open({ host });
  await p.tab("あなたの番");
  await p.after(POLL * 2);
  assert.equal(p.cards, 6, p.main);
});

test("show again that cannot be written leaves the others hidden", async () => {
  const browser = fakeBrowser();
  const w = await worker({ browser });
  const p = await open({ browser });
  browser.local.fail.set = true;
  await p.press("隠す");
  await p.press("もう一度出す");
  assert.ok(p.main.includes("中身を隠しています"));
  await w.alarm();
  const q = await open({ browser });
  assert.deepEqual([w.asked, w.icon.text, q.main.includes("中身を隠しています")], [0, "", true]);
});

test("another tab chosen while the page is moved", async () => {
  const p = await open();
  await p.tab("あなたの番");
  const g = gate();
  const before = p.chrome.tabs.update;
  p.chrome.tabs.update = async (...a) => (await g.wait, before(...a));
  await p.press("開く");
  await p.tab("ローカル");
  g.open();
  await calm();
  assert.ok(p.main.includes("ローカルの動き"), p.main);
});

test("the failure of one screen is not said of the next while it is read", async () => {
  const p = await open();
  p.host.say.local = "busy";
  await p.tab("ローカル");
  p.host.say.queue = () => undefined;
  await p.tab("あなたの番");
  await p.after(1000);
  assert.ok(!p.main.includes("更新できません") && p.main.includes("読み込"), p.main);
});

test("a turn that is none of its shape clears no mark", async () => {
  const browser = fakeBrowser();
  const w = await worker({ browser, say: { turn: [] } });
  await browser.local.set({ [`read:${req(1)}`]: { end: "answered", at: NOW - 120_000 } });
  await w.alarm();
  assert.equal(marks(browser).length, 1);
});

test("open, of the task that is in front already: the page is not loaded anew", async () => {
  for (const url of [TASK, "https://app.asana.com/1/1/project/1200000000000009/task/1200000000000001?focus=true"]) {
    const p = await open({ url });
    await p.tab("あなたの番");
    await p.press("開く");
    assert.deepEqual(p.chrome.moved, []);
    assert.equal(p.document.body.all.find((e) => e.attributes["aria-current"] === "page").textContent, "このページ");
  }
});

test("open, from a page that is not Asana's: a new tab, and that page stays", async () => {
  for (const url of ["https://example.com/form", undefined, "https://app.asana.com.evil.example/0/0/1/f"]) {
    const p = await open({ url: TASK });
    await p.tab("あなたの番");
    p.chrome.tab.url = url; // (undefined: Chrome does not tell the extension of other sites)
    p.chrome.tabs.onUpdated.fire(7, { status: "complete" });
    await calm();
    await p.press("開く");
    assert.deepEqual([p.chrome.moved, p.chrome.opened], [[], [TASK]], url);
    assert.equal(p.document.body.all.find((e) => e.attributes["aria-current"] === "page").textContent, "このページ");
    assert.equal(p.host.asked.filter(([c]) => c === "page").at(-1)[1].url, TASK);
  }
});

test("open, from another page of Asana: that tab moves, and no other opens", async () => {
  for (const tab of [{ url: "https://app.asana.com/0/home" }, { url: "https://example.com/", pendingUrl: "https://app.asana.com/0/home" }]) {
    const p = await open();
    await p.tab("あなたの番");
    Object.assign(p.chrome.tab, tab);
    await p.press("開く");
    assert.deepEqual([p.chrome.moved, p.chrome.opened], [[[7, { url: TASK }]], []]);
  }
});

test("open, and no tab can be made: the list stays", async () => {
  const p = await open({ url: "https://example.com/" });
  await p.tab("あなたの番");
  p.chrome.tabs.create = async () => {
    throw new Error("no window");
  };
  await p.press("開く");
  assert.equal(p.cards, 6, p.main);
  assert.deepEqual(p.chrome.moved, []);
});

test("no answer in time, once: the number by the icon stays", async () => {
  const w = await worker();
  await w.alarm();
  w.say = () => new Promise(() => {});
  w.chrome.alarms.onAlarm.fire({ name: "poll" });
  await calm();
  mock.timers.tick(12_000);
  await calm();
  assert.deepEqual([w.icon.text, w.alarms.poll.periodInMinutes], ["6", 1]);
});

test("the service worker cannot reach asagao, but the panel does: its count stays", async () => {
  const p = await open();
  await p.browser.session.remove("turn");
  await calm();
  assert.equal(p.count, "6");
});

test("the button pressed keeps the focus when the screen is made anew", async () => {
  const p = await open();
  await p.tab("ローカル");
  const find = () => p.by("main").querySelectorAll("button").find((b) => b.textContent.includes("作業メモ"));
  let held;
  const { focus } = Object.getPrototypeOf(find());
  Object.getPrototypeOf(find()).focus = function () {
    held = this;
  };
  try {
    const before = (p.document.activeElement = find());
    p.host.say.local = { ...sample("local"), activity: [] };
    p.host.turn.replies = 0;
    await p.after(POLL);
    assert.notEqual(find(), before);
    assert.equal(held, find());
  } finally {
    Object.getPrototypeOf(find()).focus = focus;
  }
});

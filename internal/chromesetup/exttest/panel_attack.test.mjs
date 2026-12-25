// Attacks on the side panel (Issue #367): slow storage, two windows, presses in a row, answers
// that come late, never or broken, and a panel that is covered and seen again.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { POLL, REREAD, RETRY, SLOW, start } from "../extension/panel.js";
import { OWN, fakeBrowser, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/0/0/1200000000000001/f";
const OTHER = "https://app.asana.com/0/0/1200000000000002/f";
const PROJECT = "https://app.asana.com/1/1/project/1200000000000009/list";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

async function calm() {
  for (let i = 0; i < 12; i++) await settled();
}

// newHost answers as asagao does; say[cmd] answers in its place (undefined: no answer).
function newHost() {
  const host = {
    say: {},
    calls: [],
    count: (cmd) => host.calls.filter((c) => c === cmd).length,
    answer(cmd, args, port) {
      host.calls.push(cmd);
      if (cmd in host.say) {
        const said = host.say[cmd];
        return typeof said === "function" ? said(args, port) : said;
      }
      if (cmd !== "page") return sample(cmd);
      return sample({ [TASK]: "page-task", [OTHER]: "page-task-other", [PROJECT]: "page-project" }[args.url] ?? "page-none");
    },
  };
  return host;
}

async function open({ url = TASK, browser = fakeBrowser(), host = newHost() } = {}) {
  const chrome = browser.open({ messages: realTexts("ja"), host: host.answer });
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
    get live() {
      return chrome.ports.filter((x) => !x.disconnected).length;
    },
    async after(ms) {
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

// slowWrites makes each write of storage.local wait for the test.
function slowWrites(browser) {
  const { set } = browser.local;
  const waiting = [];
  browser.local.set = (items) =>
    new Promise((resolve, reject) => {
      waiting.push({
        items,
        async done() {
          await set.call(browser.local, items);
          resolve();
          await calm();
        },
        async fail() {
          reject(new Error("no storage"));
          await calm();
        },
      });
    });
  return waiting;
}

const nothingShown = (p, why) => {
  assert.ok(p.main.includes("中身を隠しています"), why);
  assert.equal(p.by("notice").textContent + p.by("foot").textContent + p.by("status").textContent, "", why);
  assert.ok(!p.document.body.textContent.includes("ログイン"), why);
  assert.equal(p.live, 0, why);
};

// ---- Hidden

test("hide then show with slow writes: nothing is shown nor asked before the show is written", async () => {
  for (const written of [true, false]) {
    const browser = fakeBrowser();
    const p = await open({ browser });
    const writes = slowWrites(browser);
    await p.press("隠す");
    await p.press("もう一度出す");
    const calls = p.host.calls.length;
    nothingShown(p, "nothing written yet");
    await writes[0].done(); // hidden: true
    await p.after(REREAD);
    nothingShown(p, "the hide is written, the show is not");
    assert.equal(p.host.calls.length, calls);
    if (written) {
      await writes[1].done();
      assert.ok(p.main.includes("ログイン画面"));
      assert.equal(p.live, 1);
    } else {
      await writes[1].fail();
      nothingShown(p, "the show could not be written");
      assert.equal(p.host.calls.length, calls);
    }
  }
});

test("a hide that fails to be written after the show was pressed does not undo the show", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const writes = slowWrites(browser);
  await p.press("隠す");
  await p.press("もう一度出す");
  await writes[0].fail();
  nothingShown(p, "the show is not written yet");
  await writes[1].done();
  assert.ok(p.main.includes("ログイン画面"));
});

test("two windows: one hides while the show of the other is being written", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const q = await open({ browser });
  await p.press("隠す");
  const writes = slowWrites(browser);
  await p.press("もう一度出す"); // p asks to show
  q.chrome.runtime.onMessage.fire({ type: "hide" }, OWN);
  await writes[0].done();
  // q was told to hide again, after p asked: it reads what p wrote only on news of it
  p.chrome.runtime.onMessage.fire({ type: "hide" }, OWN);
  await calm();
  nothingShown(p, "told to hide");
});

test("show fails to be written: still hidden, said, nothing called, in both windows", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  const q = await open({ browser });
  await p.press("隠す");
  const calls = p.host.calls.length + q.host.calls.length;
  browser.local.fail.set = true;
  await p.press("もう一度出す");
  await p.press("もう一度出す");
  for (const x of [p, q]) nothingShown(x, "not shown");
  assert.ok(p.main.includes("もう一度出せませんでした"));
  assert.equal(p.host.calls.length + q.host.calls.length, calls);
});

test("hidden while another page is read: no timer of it shows anything afterwards", async () => {
  const p = await open();
  p.host.say.page = () => undefined;
  await p.go(PROJECT);
  await p.press("隠す");
  const calls = p.host.calls.length;
  await p.after(SLOW + 12_000 + RETRY);
  await p.go(OTHER);
  nothingShown(p, "after all the timers");
  assert.equal(p.host.calls.length, calls);
});

test("hidden while the guide is shown or connecting again: nothing is tried", async () => {
  const host = newHost();
  host.say.hello = "bad_config";
  const p = await open({ host });
  host.say.hello = () => undefined;
  await p.press("もう一度つなぐ");
  await p.press("隠す");
  const calls = host.calls.length;
  await p.after(3 * RETRY);
  p.document.see("hidden");
  p.document.see("visible");
  await p.after(REREAD);
  nothingShown(p, "guide");
  assert.equal(host.calls.length, calls);
});

test("hidden while the page in front is asked for: a press on a row moves nothing", async () => {
  const p = await open({ url: PROJECT });
  let tell;
  p.chrome.tabs.query = () => new Promise((resolve) => (tell = resolve));
  p.document.button("ログイン画面の文言を直す").click();
  await p.press("隠す");
  tell([{ ...p.chrome.tab }]);
  await calm();
  assert.deepEqual(p.chrome.moved, []);
});

test("covered and hidden: seeing it again neither shows nor asks", async () => {
  const p = await open();
  p.document.see("hidden");
  await p.press("隠す");
  const calls = p.host.calls.length;
  p.document.see("visible");
  await p.after(REREAD);
  nothingShown(p, "seen again");
  assert.equal(p.host.calls.length, calls);
});

// ---- One asagao, one poll at a time, and never stuck

test("covered and seen again many times while a poll waits: one poll, and polls go on", async () => {
  const p = await open();
  p.host.say.poll = () => undefined;
  await p.after(POLL);
  const asked = p.host.count("poll");
  for (let i = 0; i < 10; i++) {
    p.document.see("hidden");
    p.document.see("visible");
    await calm();
  }
  assert.equal(p.host.count("poll"), asked);
  const port = p.chrome.ports[0];
  delete p.host.say.poll;
  port.onMessage.fire({ v: 1, id: port.sent.at(-1).id, ok: true, data: sample("poll") });
  await calm();
  await p.after(5 * POLL);
  assert.equal(p.host.count("poll"), asked + 5);
  assert.equal(p.live, 1);
});

test("connect again pressed many times: one asagao is left, and it polls once an interval", async () => {
  const host = newHost();
  host.say.hello = "bad_config";
  const p = await open({ host });
  host.say.hello = () => undefined;
  for (let i = 0; i < 5; i++) await p.press("もう一度つなぐ");
  assert.equal(p.live, 1);
  delete host.say.hello;
  await p.press("もう一度つなぐ");
  assert.ok(p.main.includes("ログイン画面"));
  const polls = host.count("poll");
  await p.after(5 * POLL);
  assert.equal(host.count("poll"), polls + 5);
  assert.equal(p.live, 1);
});

test("a page that never answers while the pages change: the last one is shown in the end", async () => {
  const p = await open();
  p.host.say.page = () => undefined;
  for (const url of [OTHER, PROJECT, OTHER, PROJECT]) await p.go(url);
  await p.after(SLOW);
  assert.ok(!p.main.includes("ログイン画面"));
  await p.after(30_000);
  delete p.host.say.page;
  await p.after(30_000);
  assert.ok(p.main.includes("進行中"), p.main);
  assert.equal(p.live, 1);
});

test("asagao ends between polls, again and again: never more than one, and it recovers", async () => {
  const p = await open();
  for (let i = 0; i < 4; i++) {
    p.chrome.ports.at(-1).die();
    await p.after(POLL);
    assert.equal(p.live, 1);
    assert.ok(p.main.includes("ログイン画面"));
    assert.equal(p.by("notice").textContent, "");
  }
});

// ---- Answers of a broken shape

const elements = (p) => p.document.body.all.filter((e) => ["a", "code", "img", "script", "iframe"].includes(e.tagName));

test("an answer to page of a broken shape leaves a line, no element, and gets well", async () => {
  const broken = [null, 0, "<img src=x>", [], {}, { kind: "task" }, { kind: "task", task: null }, { kind: "task", task: "x" }, { kind: "project", task: {} }, { kind: "__proto__" }];
  for (const data of broken) {
    const p = await open();
    // ({ ok: true, data } even when data is null or a string, which the helper takes for an error)
    p.host.say.page = () => undefined;
    await p.go(OTHER);
    const port = p.chrome.ports[0];
    port.onMessage.fire({ v: 1, id: port.sent.at(-1).id, ok: true, data });
    await calm();
    assert.ok(p.main.includes("更新できませんでした"), JSON.stringify(data));
    assert.ok(!p.main.includes("ログイン画面"), JSON.stringify(data));
    assert.deepEqual(elements(p), []);
    delete p.host.say.page;
    await p.after(POLL);
    assert.ok(p.main.includes("手元で調べる"), JSON.stringify(data));
  }
});

test("lists and numbers of a broken shape make no link, no command, no row to press", async () => {
  const gids = ["1\n", " 1", "1;rm -rf ~", "１２３", "1".repeat(33), "-1", "1e3", ["1", "2"], { gid: 1 }, 12, null];
  const urls = [
    "https://github.com/a/b/pull/1\n",
    "https://github.com.evil.example/a/b/pull/1",
    "https://github.com@evil.example/a/b/pull/1",
    "https://github.com/a/b/pull/1?x",
    "HTTPS://GITHUB.COM/a/b/pull/1",
    "//github.com/a/b/pull/1",
    "data:text/html,x",
    { href: "x" },
  ];
  for (const gid of gids) {
    const host = newHost();
    host.say.page = ({ url }) =>
      url === TASK
        ? { kind: "task", task: { gid, kept: false, subtasks: "x", comments: [null, 1, "x"], pulls: urls.map((url) => ({ url, number: -1, status: "__proto__" })), subtasks_total: -5, comments_total: 1.5, pulls_total: "9" } }
        : { kind: "project", project: { gid, kept: true, sections: [null, { tasks: {} }], anchored: [{ gid, name: "row" }], tasks_total: 1e99 } };
    const p = await open({ host });
    assert.deepEqual(elements(p), [], JSON.stringify(gid));
    assert.ok(!p.main.includes("asagao task show"), JSON.stringify(gid));
    await p.go(PROJECT);
    assert.equal(p.document.button("row"), undefined, JSON.stringify(gid));
  }
});

test("news read before a hide was told does not show again", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  await p.press("隠す");
  let tell;
  browser.local.get = () => new Promise((resolve) => (tell = resolve));
  p.chrome.storage.onChanged.fire({ hidden: { newValue: false } }, "local"); // it reads
  p.chrome.runtime.onMessage.fire({ type: "hide" }, OWN); // meanwhile another window hides
  tell({ hidden: false });
  await calm();
  nothingShown(p, "read before the hide");
});

test("hidden and shown again while a page is read: the wait of before does not blank it", async () => {
  const p = await open();
  p.host.say.page = () => undefined;
  await p.go(PROJECT);
  await p.press("隠す");
  delete p.host.say.page;
  await p.press("もう一度出す");
  assert.ok(p.main.includes("進行中"));
  await p.after(SLOW);
  assert.ok(p.main.includes("進行中"), p.main);
});

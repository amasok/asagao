// Attacks on what the panel reads from storage.session for what is inside Asana's page
// (panel.js; Issue #436): "goto" and "placed:<tab>" that are not as they should be.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { INSIDE_WAIT, POLL, start } from "../extension/panel.js";
import { fakeBrowser, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/0/0/1200000000000001/f";
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const calm = async () => {
  for (let i = 0; i < 12; i++) await settled();
};

async function open() {
  const calls = [];
  const browser = fakeBrowser();
  const chrome = browser.open({
    ui: "ja",
    messages: realTexts("ja"),
    host: (cmd) => {
      calls.push(cmd);
      return cmd === "poll" ? { ...sample("poll"), rev: "1" } : sample(cmd === "hello" ? "hello" : cmd === "task" ? "task" : "page-task");
    },
  });
  chrome.tab.url = TASK;
  chrome.tab.status = "complete";
  const document = panelDocument();
  start(document, chrome);
  await calm();
  return {
    browser,
    calls,
    document,
    notice: () => document.getElementById("notice").textContent,
    async after(ms) {
      for (let left = ms; left > 0; left -= 100) {
        mock.timers.tick(Math.min(left, 100));
        await calm();
      }
    },
  };
}

test("a goto that names no local task, or is not of this window or time, opens no task", async () => {
  const p = await open();
  const { session } = p.browser;
  const gid = sample("task").task?.gid ?? "desk:1";
  const bad = [
    { windowId: "1", kind: "desk", gid, at: now },
    { kind: "desk", gid, at: now },
    { windowId: 1, kind: "desk", gid: "1200000000000001", at: now },
    { windowId: 1, kind: "desk", gid: { toString: "x" }, at: now },
    { windowId: 1, kind: "desk", gid: `desk:${"a".repeat(100_000)}`, at: now },
    { windowId: 1, kind: "desk", gid: `${gid}; rm -rf /`, at: now },
    { windowId: 1, kind: "desk", gid, at: now + 3_600_000 },
    { windowId: 1, kind: "desk", gid, at: null },
    { windowId: 1, kind: "desk", gid, at: {} },
    [{ windowId: 1, kind: "desk", gid, at: now }],
    "desk",
    7,
    true,
  ];
  for (const goto of bad) {
    await session.set({ goto });
    await calm();
    assert.ok(!p.calls.includes("task"), JSON.stringify(goto).slice(0, 100));
    assert.equal(p.document.button("戻る"), undefined, JSON.stringify(goto).slice(0, 100));
  }
});

test("a placed:<tab> that is not a list of places does not break the panel", async () => {
  const p = await open();
  const { session } = p.browser;
  await p.after(POLL);
  for (const [value, says] of [
    ["task", "読み込み直す"],
    [{ 0: "task" }, "読み込み直す"],
    [7, "読み込み直す"],
    [null, "読み込み直す"],
    [[["task"]], "置けませんでした"],
    [[{ name: "task" }], "置けませんでした"],
    [Array.from({ length: 100_000 }, () => "x"), "置けませんでした"],
  ]) {
    await session.set({ "placed:7": value });
    await p.after(INSIDE_WAIT + 1000);
    assert.ok(p.notice().includes(says), `${JSON.stringify(value).slice(0, 80)}: ${p.notice()}`);
  }
});

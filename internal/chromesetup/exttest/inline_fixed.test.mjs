// What the first review and the attack tests found, kept fixed (Issue #436).
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { PER_MINUTE, serve } from "../extension/inline-worker.js";
import { asanaPage, runInline, scriptChrome } from "./asana.mjs";
import { ID, OWN, fakeBrowser, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";
const tab = { id: 7, windowId: 3, url: TASK };
const frame = { id: ID, frameId: 5, origin: OWN.origin, url: OWN.origin + "/inline.html#task", tab };

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

async function after(ms) {
  for (let left = ms; left > 0; left -= 100) {
    mock.timers.tick(Math.min(left, 100));
    await settled();
  }
}

function worker() {
  const chrome = fakeBrowser().open();
  chrome.tab = { ...tab };
  const told = [];
  chrome.tabs.sendMessage = async (_id, m) => void told.push(m);
  serve(chrome, async () => sample("page-task"));
  const send = async (m, sender) => {
    let got = "none";
    chrome.runtime.onMessage.fire(m, sender, (a) => (got = a));
    for (let i = 0; i < 20 && got === "none"; i++) await settled();
    return got;
  };
  return { send, told };
}

async function open(answer) {
  const page = asanaPage("pane");
  const chrome = scriptChrome(answer ?? ((m) => (m.type === "inline" ? { show: ["task"] } : m.type === "ready" ? { put: true } : undefined)));
  runInline(page, chrome, TASK);
  await after(300);
  return { page, chrome };
}

test("the clock is set back by an hour: the limit still ends after a minute", async () => {
  const w = worker();
  for (let i = 0; i < PER_MINUTE; i++) await w.send({ type: "read", at: "task" }, frame);
  mock.timers.setTime(Date.parse("2026-12-24T08:00:00Z"));
  mock.timers.setTime(Date.parse("2026-12-24T08:02:00Z"));
  const got = await w.send({ type: "read", at: "task" }, frame);
  assert.equal(got.busy, undefined);
});

test("hidden and shown again a few times: the frame is still put", async () => {
  const p = await open();
  for (let i = 0; i < 6; i++) {
    p.chrome.tell({ type: "inline", show: [] });
    await after(300);
    p.chrome.tell({ type: "inline", show: ["task"] });
    await after(300);
  }
  assert.equal(p.page.frames().length, 1);
});

test("shown again while the first 'inline' is on its way: the older answer does not win", async () => {
  let give;
  const p = await open((m) => (m.type === "inline" ? new Promise((r) => (give = r)) : m.type === "ready" ? { put: true } : undefined));
  p.chrome.tell({ type: "inline", show: ["task"] });
  give({ show: [] });
  await after(1000);
  assert.equal(p.page.frames().length, 1);
});

test("a place that is not a string does not reach the content script", async () => {
  const w = worker();
  await w.send({ type: "size", at: [["task"]], height: 10 }, frame);
  assert.deepEqual(w.told, []);
});

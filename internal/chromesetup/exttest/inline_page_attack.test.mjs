// Attacks on the page in the frame inside Asana's page (inline-page.js; Issue #436): parents
// that are not Asana, answers that are not of the expected kind, far too much to list, and
// a tab that moves on again and again.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { REREAD, start } from "../extension/inline-page.js";
import { fakeBrowser, frameDocument, realTexts, sample, settled } from "./fakes.mjs";

const TASK = "https://app.asana.com/1/1/project/9/task/1200000000000001";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

const calm = async () => {
  for (let i = 0; i < 10; i++) await settled();
};

async function open({ say = { page: sample("page-task") }, frame = {} } = {}) {
  const chrome = fakeBrowser().open({ messages: realTexts("ja") });
  chrome.tab = { id: 7, windowId: 3, url: TASK };
  const worker = { say, reads: 0, sizes: [] };
  chrome.runtime.sendMessage = async (m) => {
    if (m.type === "size") return void worker.sizes.push(m.height);
    if (m.type === "build") return "dev";
    worker.reads++;
    return worker.say && typeof worker.say === "object" ? { tabId: 7, windowId: 3, ...worker.say } : worker.say;
  };
  const document = frameDocument(frame);
  start(document, chrome);
  await calm();
  return { chrome, document, worker, get text() {
    return document.main.textContent;
  } };
}

test("a parent that is not exactly Asana, or a fragment that is not exactly a place: nothing is read", async () => {
  const frames = [
    { above: [] },
    { above: ["null"] },
    { above: ["https://app.asana.com.evil.example"] },
    { above: ["http://app.asana.com"] },
    { above: ["https://app.asana.com", "https://evil.example"] },
    { above: ["https://evil.example", "https://app.asana.com"] },
    { top: "itself" },
    { hash: "" },
    { hash: "#" },
    { hash: "#__proto__" },
    { hash: "#task,light" },
    { hash: "#task,dark,x" },
    { hash: "#task%2Cdark" },
  ];
  for (const frame of frames) {
    const p = await open({ frame });
    assert.equal(p.worker.reads, 0, JSON.stringify(frame));
    assert.deepEqual(p.worker.sizes, [], JSON.stringify(frame));
    assert.equal(p.text, "", JSON.stringify(frame));
  }
});

test("markup and control characters stay text, and far too many are cut to 5 subtasks and 3 comments", async () => {
  const page = sample("page-task");
  const bad = '<img src=x onerror=alert(1)><script>1</script>\u001b[31m\u0000\u202e';
  page.task.subtasks = Array.from({ length: 5000 }, (_, i) => ({ gid: `desk:${i}`, name: `${bad}S${i};`, completed: false }));
  page.task.subtasks_total = 5000;
  page.task.comments = Array.from({ length: 5000 }, (_, i) => ({ by: bad, at: "not a time", text: `${bad}C${i};${"長".repeat(1000)}` }));
  page.task.comments_total = 5000;
  const p = await open({ say: { page } });
  const names = p.text.match(/S\d+;/g);
  assert.deepEqual(names, ["S0;", "S1;", "S2;", "S3;", "S4;"]);
  assert.deepEqual(p.text.match(/C\d+;/g), ["C4997;", "C4998;", "C4999;"]);
  assert.ok(p.text.includes(bad));
  for (const tag of ["img", "script"]) assert.equal(p.document.querySelectorAll(tag).length, 0, tag);
  assert.ok(p.text.includes("9992"), p.text.slice(-200)); // 4995 subtasks and 4997 comments more
});

test("an answer of no known kind shows nothing, and is said to be empty", async () => {
  const says = [
    "",
    null,
    7,
    "secret",
    {},
    { page: null },
    { page: "secret" },
    { page: { kind: "project", project: {} } },
    { page: { kind: "task" } },
    { page: { kind: "task", task: null } },
    { page: { kind: "task", task: { subtasks: "x", comments: 5, pulls: {}, subtasks_total: "3", comments_total: -1, pulls_total: 1.5 } } },
    { error: "" },
  ];
  for (const say of says) {
    const p = await open({ say });
    assert.equal(p.text, "", String(JSON.stringify(say)));
    assert.deepEqual(p.worker.sizes, [0], String(JSON.stringify(say)));
  }
});

test("moved again and again, also with news in between: it does not go round, and reads once a minute", async () => {
  const p = await open({ say: { moved: true } });
  assert.equal(p.worker.reads, 4);
  await p.chrome.storage.onChanged.fire({ rev: { newValue: "2" } }, "session");
  await calm();
  assert.equal(p.worker.reads, 5);
  for (let i = 0; i < 3; i++) {
    mock.timers.tick(REREAD);
    await calm();
  }
  assert.equal(p.worker.reads, 8);
  assert.equal(p.text, "");
});

test("another tab going elsewhere, or an address that is no string, takes nothing away", async () => {
  const p = await open();
  const shown = p.text;
  assert.ok(shown.length > 0);
  p.chrome.tabs.onUpdated.fire(8, { url: "https://example.com/" });
  p.chrome.tabs.onUpdated.fire(7, { url: 5 });
  p.chrome.tabs.onUpdated.fire(7, { status: "loading" });
  p.chrome.tabs.onUpdated.fire(7, { url: `${TASK}?focus=true#x` });
  await calm();
  assert.equal(p.text, shown);
  assert.equal(p.worker.reads, 1);
});

test("the tab goes away from Asana: what is shown goes at once", async () => {
  const p = await open();
  p.worker.say = { moved: true };
  p.chrome.tabs.onUpdated.fire(7, { url: "https://evil.example/" });
  assert.equal(p.text, "");
});

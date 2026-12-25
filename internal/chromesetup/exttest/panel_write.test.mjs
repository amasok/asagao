// Writing a local comment from the panel, and what the service worker does about what is
// written (Issue #436, design-write.md 1, 4 and 5): the same box as in the frame, sent to an
// asagao of its own; the drafts go when the user hides; a comment written in a frame is
// counted at once.
import assert from "node:assert/strict";
import { afterEach, beforeEach, mock, test } from "node:test";

import { SAVE_AFTER } from "../extension/compose.js";
import { TIMEOUT } from "../extension/host.js";
import { start } from "../extension/panel.js";
import { ID, OWN, fakeBrowser, fakeTalk, fakeWorker, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const TASK = `https://app.asana.com/0/0/${GID}/f`;
const OTHER = "https://app.asana.com/0/0/1200000000000002/f";
const PROJECT = "https://app.asana.com/1/1/project/1200000000000009/list";
const DRAFT = `draft:${GID}`;
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});
afterEach(() => delete globalThis.chrome);

async function calm() {
  for (let i = 0; i < 14; i++) await settled();
}

// open starts a panel beside the page url. The asagao behind it keeps the conversation of
// TASK; adds is what it does with each add_comment: "ok", a code, or "silent" for no answer.
async function open({ url = TASK, bare = false, browser = fakeBrowser() } = {}) {
  const talk = fakeTalk();
  const host = { calls: [], adds: [], rev: 1 };
  const answer = (cmd, args, port) => {
    host.calls.push({ cmd, args, port });
    if (cmd === "hello") return sample("hello");
    if (cmd === "poll") return { ...sample("poll"), rev: String(host.rev) };
    if (cmd === "task") return sample("task");
    if (cmd === "local") return sample("local");
    if (cmd === "queue") return sample("queue");
    if (cmd === "add_comment") {
      const how = host.adds.shift() ?? "ok";
      if (how === "silent") return undefined;
      if (how !== "ok") return how;
      try {
        talk.add(args);
      } catch (e) {
        return e.code;
      }
      host.rev++;
      return {};
    }
    if (args.url !== TASK) return sample({ [OTHER]: "page-task-other", [PROJECT]: "page-project" }[args.url] ?? "page-none");
    const p = sample("page-task");
    if (bare) Object.assign(p.task, { subtasks: [], subtasks_total: 0, subtasks_done: 0, comments: [], comments_total: 0, pulls: [], pulls_total: 0, awaiting: false });
    p.task.mine = talk.mine();
    for (const c of talk.comments) p.task.comments.push({ by: "Chrome", ai: false, at: "2026-12-24T09:00:00Z", text: c.text });
    p.task.comments_total = p.task.comments.length;
    return p;
  };
  const chrome = browser.open({ messages: realTexts("ja"), host: answer });
  chrome.tab.url = url;
  const document = panelDocument();
  start(document, chrome);
  await calm();
  const main = document.getElementById("main");
  const p = {
    browser,
    chrome,
    document,
    host,
    talk,
    get text() {
      return main.seen;
    },
    get area() {
      return main.querySelectorAll("textarea")[0];
    },
    get put() {
      return main.querySelectorAll("button").find((b) => b.className === "primary" && b.textContent.includes("ローカルに置く"));
    },
    adds: () => host.calls.filter((c) => c.cmd === "add_comment"),
    async press(label) {
      const b = document.button(label);
      assert.ok(b, `no button ${label} in ${main.seen}`);
      b.click();
      await calm();
    },
    async type(text) {
      p.area.value = text;
      p.area.fire("input");
      await calm();
    },
    async after(ms) {
      for (let left = ms; left > 0; left -= 500) {
        mock.timers.tick(Math.min(left, 500));
        await calm();
      }
    },
    async go(to) {
      chrome.tab.url = to;
      chrome.tabs.onUpdated.fire(7, { url: to });
      await calm();
    },
  };
  return p;
}

test("the panel: the box below the conversation of the task; a comment goes to an asagao of its own, with the address of the page", async () => {
  const p = await open();
  assert.ok(p.text.indexOf("＋ ローカルに書く") > p.text.indexOf("「Sign in」にそろえてよいですか。"));
  assert.ok(p.text.indexOf("＋ ローカルに書く") < p.text.indexOf("PR #128"), "above the pull requests");
  assert.ok(!p.text.includes("返事は TUI で書けます"));
  await p.press("ローカルに書く");
  assert.ok(p.text.includes("「$NAME$」のローカルの会話に ログイン画面の文言を直す") && p.text.includes("Asana には送りません"));
  assert.equal(p.put.disabled, true);
  await p.type("はい、そろえてください。");
  assert.equal(p.put.disabled, false, "the panel is not inside a page: nothing is to be seen first");
  p.put.fire("click", { isTrusted: false });
  await calm();
  assert.deepEqual(p.adds(), [], "not for a click the user did not make");
  await p.press("ローカルに置く");
  const [add] = p.adds();
  assert.deepEqual(add.args, { url: TASK, gid: GID, text: "はい、そろえてください。", mine: { count: 0, last: "" } });
  assert.deepEqual(add.port.sent.map((m) => m.cmd), ["add_comment"], "alone on its asagao");
  assert.equal(add.port.disconnected, true);
  assert.notEqual(add.port, p.chrome.ports[0]);
  assert.equal(p.chrome.ports[0].disconnected, false, "the one that reads goes on");
  // read again at once: the comment is there, the box closed, no draft left
  assert.ok(p.text.includes("はい、そろえてください。") && p.text.includes("＋ ローカルに書く") && !p.text.includes("のローカルの会話に"));
  assert.deepEqual(Object.keys(p.browser.session.data).filter((k) => k.startsWith("draft")), []);
  assert.equal(p.talk.comments.length, 1);
});

test("the panel: the keys send too, and what is written stays while the page is read again", async () => {
  const p = await open();
  await p.press("ローカルに書く");
  await p.type("途中");
  const area = p.area;
  let moved = 0;
  const box = area.parentNode.parentNode;
  const remove = box.remove.bind(box);
  box.remove = () => {
    moved++;
    remove();
  };
  p.talk.add({ text: "TUI で足した", mine: p.talk.mine() });
  p.host.rev++;
  await p.after(2000); // (the next poll sees the change)
  assert.ok(p.text.includes("TUI で足した"));
  assert.equal(p.area, area);
  assert.equal(area.value, "途中");
  assert.equal(moved, 0);
  area.fire("keydown", { key: "Enter", ctrlKey: true, isComposing: true });
  await calm();
  assert.equal(p.adds().length, 0);
  area.fire("keydown", { key: "Enter", ctrlKey: true });
  await calm();
  assert.deepEqual(p.adds()[0].args.mine, { count: 1, last: "desk:0000000000000001" });
  assert.deepEqual(p.talk.comments.map((c) => c.text), ["TUI で足した", "途中"]);
});

test("the panel: where the box is, and where it is not", async () => {
  const bare = await open({ bare: true });
  assert.ok(bare.text.includes("ローカルのものは、まだありません") && bare.text.includes("＋ ローカルに書く"), bare.text);
  await bare.press("ローカルに書く");
  await bare.type("最初の一言");
  await bare.press("ローカルに置く");
  assert.ok(bare.text.includes("最初の一言") && !bare.text.includes("ローカルのものは、まだありません"));

  const away = await open({ url: OTHER }); // (not on this computer)
  assert.ok(!away.text.includes("ローカルに書く"));
  const project = await open({ url: PROJECT });
  assert.ok(!project.text.includes("ローカルに書く"));
  const p = await open();
  await p.press("文言の一覧を作る"); // a local task, opened over the page
  assert.ok(!p.text.includes("ローカルに書く"), p.text);
  await p.press("戻る");
  assert.ok(p.text.includes("＋ ローカルに書く"));
  for (const tab of ["ローカル", "あなたの番"]) {
    await p.document.querySelectorAll("nav")[0].querySelectorAll("button").find((b) => b.textContent.includes(tab)).click();
    await calm();
    assert.ok(!p.text.includes("ローカルに書く"), tab);
  }
});

test("the panel: failures say what happened and keep what was written; no answer is tried once more", async () => {
  const p = await open();
  await p.press("ローカルに書く");
  await p.type("はい");
  p.host.adds.push("limit");
  await p.press("ローカルに置く");
  assert.ok(p.text.includes("短い間にたくさん書いたので、少し待ってください"));
  assert.equal(p.area.value, "はい");
  p.host.adds.push("silent", "silent");
  await p.press("ローカルに置く");
  assert.ok(p.text.includes("置いています…"));
  await p.after(TIMEOUT * 2);
  assert.equal(p.adds().length, 3);
  assert.deepEqual(p.adds()[2].args, p.adds()[1].args);
  assert.ok(p.adds().every((a) => a.port.disconnected));
  assert.ok(p.text.includes("置けませんでした"));
  assert.equal(p.document.button("パネルで書く"), undefined, "this is the panel");
  assert.deepEqual(p.browser.session.data[DRAFT].mine, { count: 0, last: "" });
  await p.press("ローカルに置く");
  assert.equal(p.talk.comments.length, 1);
});

test("the panel: another page, or hidden, while something is written", async () => {
  const p = await open();
  await p.press("ローカルに書く");
  await p.type("書きかけ");
  await p.after(SAVE_AFTER);
  assert.equal(p.browser.session.data[DRAFT].text, "書きかけ");
  const { put } = p;
  await p.go(OTHER);
  assert.ok(!p.text.includes("のローカルの会話に"));
  put.fire("click");
  await calm();
  assert.deepEqual(p.adds(), []);
  await p.go(TASK);
  assert.ok(p.text.includes("のローカルの会話に"));
  assert.equal(p.area.value, "書きかけ");
  await p.type("書きかけ、続き");
  await p.press("隠す");
  await p.after(SAVE_AFTER * 2);
  assert.ok(!p.text.includes("書きかけ") && !p.text.includes("ローカルに書く"));
  assert.notEqual(p.browser.session.data[DRAFT]?.text, "書きかけ、続き", "nothing is kept once it is hidden");
  put.fire("click");
  await calm();
  assert.deepEqual(p.adds(), []);
});

// worker starts the service worker (sw.js) with an asagao that counts what it is asked.
async function worker(browser = fakeBrowser()) {
  const w = { browser, asked: [] };
  const chrome = browser.open({
    messages: realTexts("ja"),
    async native(_name, m) {
      w.asked.push(m.cmd);
      if (m.cmd === "poll") return { v: 3, id: 1, ok: true, data: sample("poll") };
      if (m.cmd === "add_comment") return { v: 3, id: 1, ok: true, data: {} };
      return { v: 3, id: 1, ok: true, data: sample("page-task") };
    },
  });
  chrome.tab = { id: 7, windowId: 3, url: TASK };
  Object.assign(w, fakeWorker(chrome), { chrome });
  await w.started();
  for (let i = 0; i < 30; i++) await settled();
  return w;
}

test("the service worker: hidden, the drafts go, and nothing else of the session does", async () => {
  const w = await worker();
  await w.browser.session.set({ [DRAFT]: { text: "書きかけ", at: now }, "draft:1200000000000002": { text: "もう一つ", at: now }, "placed:7": ["task"], rev: "3" });
  await w.browser.local.set({ hidden: true });
  for (let i = 0; i < 30; i++) await settled();
  assert.deepEqual(Object.keys(w.browser.session.data).sort(), ["placed:7", "rev"]);
});

test("the service worker: a comment written in a frame is counted at once", async () => {
  const w = await worker();
  const frame = { id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab: w.chrome.tab };
  const got = await new Promise((resolve) => w.chrome.runtime.onMessage.fire({ type: "add", gid: GID, text: "はい", mine: { count: 0, last: "" } }, frame, resolve));
  for (let i = 0; i < 30; i++) await settled();
  assert.deepEqual(got, { ok: true });
  assert.deepEqual(w.asked, ["add_comment", "poll"]);
  assert.equal(w.icon.text, "6");
});

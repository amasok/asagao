// The box in the panel pushed at (Issue #436, design-write.md 2): what is said stays while
// the page is read again, and a page that went on between the two tries is not written on.
import assert from "node:assert/strict";
import { afterEach, beforeEach, mock, test } from "node:test";

import { TIMEOUT } from "../extension/host.js";
import { start } from "../extension/panel.js";
import { fakeBrowser, fakeTalk, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const TASK = `https://app.asana.com/0/0/${GID}/f`;
const OTHER = "https://app.asana.com/0/0/1200000000000002/f";
const DRAFT = `draft:${GID}`;
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});
afterEach(() => delete globalThis.chrome);

const calm = async () => {
  for (let i = 0; i < 14; i++) await settled();
};

// open starts a panel beside TASK. adds says how each add_comment ends: a code, or
// "silent" for no answer.
async function open() {
  const talk = fakeTalk();
  const host = { calls: [], adds: [], rev: 1 };
  const browser = fakeBrowser();
  const chrome = browser.open({
    messages: realTexts("ja"),
    host(cmd, args) {
      host.calls.push({ cmd, args });
      if (cmd === "hello") return sample("hello");
      if (cmd === "poll") return { ...sample("poll"), rev: String(host.rev) };
      if (cmd === "add_comment") {
        if (!args.url.includes(`/${args.gid}/`)) return "moved";
        const how = host.adds.shift() ?? "ok";
        if (how === "silent") return undefined;
        if (how !== "ok") return how;
        talk.add(args);
        return {};
      }
      if (args?.url !== TASK) return sample("page-task-other");
      const p = sample("page-task");
      p.task.mine = talk.mine();
      for (const c of talk.comments) p.task.comments.push({ by: "Chrome", ai: false, at: "2026-12-24T09:00:00Z", text: c.text });
      p.task.comments_total = p.task.comments.length;
      return p;
    },
  });
  chrome.tab.url = TASK;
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
    adds: () => host.calls.filter((c) => c.cmd === "add_comment"),
    async press(label) {
      document.button(label).click();
      await calm();
    },
    async write(text) {
      await p.press("ローカルに書く");
      p.area.value = text;
      p.area.fire("input");
      await calm();
    },
  };
  return p;
}

for (const [code, said] of [
  ["comment_changed", "会話が変わったので、置いていません"],
  ["agent", "エージェントが起動した Chrome からは書けません"],
  ["full", "ローカルの会話がいっぱいです"],
]) {
  test(`the panel: ${code} is still said after the page is read again, with what was written`, async () => {
    const p = await open();
    await p.write("はい");
    p.host.adds.push(code);
    await p.press("ローカルに置く");
    p.host.rev++;
    for (let i = 0; i < 8; i++) {
      mock.timers.tick(500);
      await calm();
    }
    assert.ok(p.text.includes(said), p.text);
    assert.equal(p.area.value, "はい");
    assert.equal(p.adds().length, 1);
  });
}

test("the panel: the tab goes to another task while no answer comes: the second try has its address, with the task that was shown", async () => {
  const p = await open();
  await p.write("はい");
  p.host.adds.push("silent");
  await p.press("ローカルに置く");
  p.chrome.tab.url = OTHER;
  p.chrome.tabs.onUpdated.fire(7, { url: OTHER });
  await calm();
  mock.timers.tick(TIMEOUT);
  await calm();
  assert.deepEqual(p.adds().map((a) => [a.args.url, a.args.gid]), [[TASK, GID], [OTHER, GID]], "asagao compares the two");
  assert.equal(p.talk.comments.length, 0);
  assert.equal(p.browser.session.data[DRAFT].text, "はい");
  assert.deepEqual(p.browser.session.data[DRAFT].mine, { count: 0, last: "" });
});

test("the panel: hidden between the two tries: nothing is sent again, and no draft is left or made again", async () => {
  const p = await open();
  await p.write("はい");
  p.host.adds.push("silent");
  await p.press("ローカルに置く");
  await p.press("隠す");
  await p.browser.session.remove(DRAFT); // (as sw.js does)
  mock.timers.tick(TIMEOUT);
  await calm();
  mock.timers.tick(TIMEOUT);
  await calm();
  assert.equal(p.adds().length, 1);
  assert.equal(p.browser.session.data[DRAFT], undefined);
});

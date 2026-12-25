// The box in the frame and the service worker's side pushed at (Issue #436, design-write.md):
// a tab that is closed while it sends, hiding between the two tries, a box covered again
// after it was closed, and the setting of the line turned off while something is written.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { SAVE_AFTER, VISIBLE_FOR } from "../extension/compose.js";
import { start } from "../extension/inline-page.js";
import { serve } from "../extension/inline-worker.js";
import { ID, OWN, fakeBrowser, fakeTalk, frameDocument, realTexts, sample, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const TASK = `https://app.asana.com/1/1/project/9/task/${GID}`;
const DRAFT = `draft:${GID}`;
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const calm = async () => {
  for (let i = 0; i < 14; i++) await settled();
};
const after = async (ms) => {
  mock.timers.tick(ms);
  await calm();
};
const failing = (code) => Object.assign(new Error(code), { code });

// world is a browser with the service worker's side, an asagao and one frame in the tab.
// host.answers are functions run for each add_comment before it writes.
async function world({ bare = false } = {}) {
  const browser = fakeBrowser();
  const wc = browser.open();
  wc.tab = { id: 7, windowId: 3, url: TASK };
  wc.tabs.get = async () => ({ ...wc.tab });
  const talk = fakeTalk();
  const host = { calls: [], answers: [] };
  serve(wc, async (cmd, args) => {
    if (cmd === "add_comment") {
      host.calls.push(structuredClone(args));
      await host.answers.shift()?.();
      talk.add(args);
      return {};
    }
    const p = sample("page-task");
    if (bare) Object.assign(p.task, { subtasks: [], subtasks_total: 0, subtasks_done: 0, comments: [], comments_total: 0, pulls: [], pulls_total: 0, awaiting: false });
    p.task.mine = talk.mine();
    return p;
  });
  const ask = (m, sender) =>
    new Promise((resolve) => {
      const waits = wc.runtime.onMessage.fire(m, sender, resolve);
      if (!waits.includes(true)) resolve("nobody");
    });
  const chrome = browser.open({ messages: realTexts("ja") });
  chrome.tabs.get = async () => ({ ...wc.tab });
  const sender = { id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task` };
  chrome.runtime.sendMessage = async (m) => (m.type === "build" ? "dev" : ask(m, { ...sender, tab: { ...wc.tab } }));
  chrome.sidePanel = { open: async () => {} };
  const document = frameDocument();
  start(document, chrome);
  await calm();
  const f = {
    browser,
    wc,
    talk,
    host,
    document,
    get area() {
      return document.querySelectorAll("textarea")[0];
    },
    get put() {
      return document.querySelectorAll("button").find((b) => b.className === "primary");
    },
    async write(text) {
      document.button("ローカルに書く")?.click();
      await calm();
      f.area.value = text;
      f.area.fire("input");
      await calm();
    },
    async press() {
      f.put.fire("click");
      await calm();
    },
  };
  return f;
}

test("the tab is closed while it sends: nothing is thrown, one comment at most, and the draft stays", async () => {
  const f = await world();
  await f.write("はい");
  f.document.sees(1, true);
  await after(VISIBLE_FOR);
  f.host.answers.push(async () => {
    f.wc.tabs.get = async () => {
      throw new Error("No tab with id: 7");
    };
    throw failing("timeout");
  });
  await f.press();
  assert.equal(f.talk.comments.length, 0);
  assert.equal(f.host.calls.length, 1, "no second try without an address");
  assert.equal(f.browser.session.data[DRAFT].text, "はい");
});

test("hidden between the two tries: what was pressed is one comment, and no draft is left or made again", async () => {
  const f = await world();
  await f.write("はい");
  f.document.sees(1, true);
  await after(VISIBLE_FOR);
  f.host.answers.push(async () => {
    await f.browser.local.set({ hidden: true });
    await f.browser.session.remove(DRAFT); // (as sw.js does)
    throw failing("timeout");
  });
  await f.press();
  await after(SAVE_AFTER * 3);
  assert.equal(f.talk.comments.length, 1);
  assert.deepEqual(Object.keys(f.browser.session.data).filter((k) => k.startsWith("draft")), []);
});

test("closed, told that the box is gone, and opened again: it is to be seen for the half second anew", async () => {
  const f = await world();
  await f.write("はい");
  f.document.sees(1, true);
  await after(VISIBLE_FOR);
  f.area.fire("keydown", { key: "Escape" });
  f.document.sees(0, false); // (what the browser tells of a box that is not there)
  await calm();
  f.document.button("ローカルに書く").click();
  await f.press();
  f.document.sees(1, true);
  await after(VISIBLE_FOR - 1);
  await f.press();
  assert.deepEqual(f.host.calls, []);
  await after(1);
  await f.press();
  assert.equal(f.host.calls.length, 1);
});

test("the line turned off while something is written on a task with nothing local: the text is the draft, and comes back with it on", async () => {
  const f = await world({ bare: true });
  await f.write("最初の一言"); // (not saved yet)
  await f.browser.local.set({ inlineEmpty: false });
  await calm();
  assert.equal(f.document.querySelectorAll("textarea").length, 0);
  assert.equal(f.browser.session.data[DRAFT]?.text, "最初の一言");
  await f.browser.local.set({ inlineEmpty: true });
  await calm();
  assert.equal(f.area.value, "最初の一言");
  assert.deepEqual(f.host.calls, []);
});

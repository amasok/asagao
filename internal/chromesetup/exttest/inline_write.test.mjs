// The button to write in the frame inside Asana's page (Issue #436, design-write.md 3): it
// opens the panel with the box to write in, for the task of the tab. Nothing can be written
// from the frame itself: it has no box, and the service worker takes no text from it.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { start } from "../extension/inline-page.js";
import { serve } from "../extension/inline-worker.js";
import { GOTO_FRESH, start as startPanel } from "../extension/panel.js";
import { ID, OWN, fakeBrowser, fakeTalk, frameDocument, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const TASK = `https://app.asana.com/1/1/project/9/task/${GID}`;
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002"; // (not on this computer)
const THIRD = "https://app.asana.com/1/1/project/9/task/1200000000000003";
const LIST = "https://app.asana.com/1/1/project/9/list";
const DRAFT = `draft:${GID}`;
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const calm = async () => {
  for (let i = 0; i < 16; i++) await settled();
};

// world is a browser with one window: a tab at w.tab.url, the service worker's side, and an
// asagao (w.calls is what it was asked to write). frame() puts a frame in the tab; panel()
// opens the panel, which is given a page only once w.held (when set) is over.
function world({ bare = false, kept = true } = {}) {
  const browser = fakeBrowser();
  const talk = fakeTalk();
  const w = { browser, talk, tab: { id: 7, windowId: 1, url: TASK }, calls: [], asked: [], opened: [], chromes: [] };
  const page = (url) => {
    if (url === OTHER) return sample("page-task-other");
    if (url === LIST) return sample("page-project");
    const p = sample("page-task");
    if (bare) Object.assign(p.task, { subtasks: [], subtasks_total: 0, subtasks_done: 0, comments: [], comments_total: 0, pulls: [], pulls_total: 0, awaiting: false });
    if (url === THIRD) Object.assign(p.task, { gid: "1200000000000003", name: "三つ目" });
    p.task.kept = kept;
    p.task.mine = talk.mine();
    return p;
  };
  const answer = (cmd, args) => {
    if (cmd === "page") return page(args.url);
    if (cmd === "add_comment") {
      w.calls.push(structuredClone(args));
      talk.add(args);
      return {};
    }
    return sample(cmd);
  };
  // late is answer, but for a page once w.held is over.
  const late = (cmd, args, port) => {
    if (cmd !== "page" || !w.held) return answer(cmd, args);
    const { id } = port.sent.at(-1);
    w.held.then(() => port.disconnected || port.onMessage.fire({ v: 3, id, ok: true, data: page(args.url) }));
    return undefined;
  };
  const open = (options) => {
    const chrome = browser.open({ messages: realTexts("ja"), ...options });
    chrome.tabs.get = async () => ({ ...w.tab });
    chrome.tabs.query = async () => [{ ...w.tab }];
    w.chromes.push(chrome);
    return chrome;
  };
  const wc = open();
  serve(wc, async (cmd, args) => {
    w.asked.push(cmd);
    return answer(cmd, args);
  });
  // ask is what the worker answers to m from sender.
  w.ask = (m, sender) =>
    new Promise((resolve) => {
      const waits = wc.runtime.onMessage.fire(m, sender, resolve);
      if (!waits.includes(true)) resolve("nobody");
    });
  w.sender = (more) => ({ id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab: { ...w.tab }, ...more });
  w.frame = async () => {
    const chrome = open();
    const sent = [];
    chrome.runtime.sendMessage = async (m) => {
      sent.push(structuredClone(m));
      const got = await w.ask(m, w.sender());
      return got === "nobody" ? undefined : got;
    };
    chrome.sidePanel = { open: async (o) => void w.opened.push(o) };
    const document = frameDocument();
    start(document, chrome);
    await calm();
    return {
      chrome,
      document,
      sent,
      get text() {
        return document.main.seen;
      },
      async press(event) {
        document.button("パネルで書く").fire("click", event);
        await calm();
      },
    };
  };
  w.panel = async () => {
    const chrome = open({ host: late });
    const document = panelDocument();
    startPanel(document, chrome);
    await calm();
    const main = document.getElementById("main");
    const p = {
      document,
      get text() {
        return main.seen;
      },
      get area() {
        return main.querySelectorAll("textarea")[0];
      },
      // writing: the box is open, and the keys go to it.
      get writing() {
        return main.seen.includes("のローカルの会話に") && document.activeElement === p.area;
      },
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
    };
    return p;
  };
  w.go = async (url) => {
    w.tab.url = url;
    for (const c of w.chromes) c.tabs.onUpdated.fire(7, { url });
    await calm();
  };
  return w;
}

test("the frame has a button and no box: pressed, it opens the panel of its window in the press itself, and says of which page only", async () => {
  const w = world();
  const f = await w.frame();
  assert.ok(f.text.includes("パネルで書く") && !f.text.includes("ローカルに書く") && !f.text.includes("返事は TUI で書けます"), f.text);
  assert.equal(f.document.querySelectorAll("textarea").length, 0);
  f.document.button("パネルで書く").fire("click");
  assert.deepEqual(w.opened, [{ windowId: 1 }], "not after something was waited for: Chrome would refuse it");
  await calm();
  assert.deepEqual(w.browser.session.data.goto, { windowId: 1, kind: "write", at: now, url: TASK });
  assert.deepEqual(f.sent, [{ type: "read", at: "task" }], "the service worker is sent nothing");
});

test("a click a script made does nothing", async () => {
  const w = world();
  const f = await w.frame();
  for (const isTrusted of [false, undefined]) await f.press({ isTrusted });
  assert.deepEqual([w.opened, w.browser.session.data.goto], [[], undefined]);
});

test("no button where nothing can be written: a task that is not on this computer, an asagao that does not say what to send with", async () => {
  const away = await world({ kept: false }).frame();
  assert.ok(!away.text.includes("パネルで書く") && away.text.includes("返事は TUI で書けます"), away.text);
  const w = world();
  w.talk.mine = () => ({ count: 2, last: "x" });
  assert.ok(!(await w.frame()).text.includes("パネルで書く"));
});

test("the service worker takes no comment, whoever sends it: neither a frame nor the script in the page", async () => {
  const w = world();
  const add = { type: "add", gid: GID, text: "はい", mine: { count: 0, last: "" } };
  const script = { frameId: 0, origin: "https://app.asana.com", url: TASK };
  for (const type of ["add", "write", "add_comment", "draft"]) {
    assert.equal(await w.ask({ ...add, type }, w.sender()), "nobody", type);
    assert.equal(await w.ask({ ...add, type }, w.sender(script)), "nobody", type);
  }
  assert.deepEqual([w.asked, w.calls, w.browser.session.data], [[], [], {}]);
});

test("a task with nothing local: one line with the button, unless the setting is off", async () => {
  const w = world({ bare: true });
  const script = w.sender({ frameId: 0, origin: "https://app.asana.com", url: TASK });
  assert.deepEqual(await w.ask({ type: "ready", at: "task" }, script), { put: true });
  const f = await w.frame();
  assert.equal(f.text, "ローカルまだ何もありませんパネルで書く");
  assert.equal(f.document.querySelectorAll("section")[0].className, "inline bare");
  await f.press();
  assert.equal(w.browser.session.data.goto.kind, "write");

  // off: no frame is put, and one that is there goes
  await w.browser.local.set({ inlineEmpty: false });
  await calm();
  assert.equal(f.text, "");
  assert.deepEqual(f.sent.at(-1), { type: "size", at: "task", height: 0 });
  assert.deepEqual(await w.ask({ type: "ready", at: "task" }, script), { put: false });
  // a task with something local is shown as before, with the button
  const full = world();
  await full.browser.local.set({ inlineEmpty: false });
  assert.ok((await full.frame()).text.includes("パネルで書く"));
  // not on this computer: nothing to write on, so no line
  const away = world({ bare: true, kept: false });
  assert.deepEqual(await away.ask({ type: "ready", at: "task" }, script), { put: false });
  assert.equal((await away.frame()).text, "");
});

test("the panel opens with the box open and the cursor in it, for the task of the tab; what is written there is sent as ever", async () => {
  const w = world();
  const f = await w.frame();
  await f.press();
  const p = await w.panel();
  assert.ok(p.writing, p.text);
  assert.ok(p.text.includes("ログイン画面の文言を直す"));
  assert.equal(w.browser.session.data.goto, undefined, "followed once");
  assert.deepEqual(w.calls, [], "nothing is sent by that");
  await p.type("はい");
  await p.press("ローカルに置く");
  assert.deepEqual(w.calls, [{ url: TASK, gid: GID, text: "はい", mine: { count: 0, last: "" } }]);
  // opened by the icon, the box is closed as ever
  const q = await world().panel();
  assert.ok(q.text.includes("＋ ローカルに書く") && !q.text.includes("のローカルの会話に"));
  assert.notEqual(q.document.activeElement, q.area);
});

test("the panel is open already: on the page, on another of its screens, or with a local task over the page", async () => {
  const w = world();
  const f = await w.frame();
  const p = await w.panel();
  assert.ok(!p.writing);
  assert.equal(p.document.focused, 0);
  await f.press();
  assert.ok(p.writing, "on the page");
  assert.equal(p.document.focused, 1, "the keys go to the panel, not to the page");
  await p.press("やめる");
  assert.ok(!p.writing);
  const tab = async (label) => {
    p.document.querySelectorAll("nav")[0].querySelectorAll("button").find((b) => b.textContent.includes(label)).click();
    await calm();
  };
  for (const label of ["ローカル", "あなたの番"]) {
    await tab(label);
    assert.ok(!p.text.includes("ローカルに書く"), label);
    await f.press();
    assert.ok(p.writing, label);
    await p.press("やめる");
  }
  await p.press("文言の一覧を作る");
  assert.ok(p.document.button("戻る"));
  await f.press();
  assert.ok(p.writing && !p.document.button("戻る"), "over the page");
});

test("what was being written is there again, and pressed once more nothing of it is touched", async () => {
  const w = world();
  await w.browser.session.set({ [DRAFT]: { text: "書きかけ", at: now } });
  const f = await w.frame();
  await f.press();
  const p = await w.panel();
  assert.ok(p.writing);
  assert.equal(p.area.value, "書きかけ");
  await p.type("書きかけの続き"); // (not kept yet)
  p.document.activeElement = null;
  await f.press();
  assert.ok(p.writing);
  assert.equal(p.area.value, "書きかけの続き");
  // closed with Esc, the text is still there
  p.area.fire("keydown", { key: "Escape" });
  await calm();
  assert.ok(!p.writing);
  await f.press();
  assert.ok(p.writing);
  assert.equal(p.area.value, "書きかけの続き");
});

test("the tab went on before the box could be shown: none is opened, there or when the user comes back", async () => {
  // the panel opens on a page with nothing to write on
  const w = world();
  const f = await w.frame();
  await f.press();
  w.tab.url = OTHER;
  const p = await w.panel();
  assert.ok(!p.text.includes("ローカルに書く"), p.text);
  await w.go(THIRD);
  assert.ok(p.text.includes("＋ ローカルに書く") && !p.writing, "of another task");
  await w.go(TASK);
  assert.ok(p.text.includes("＋ ローカルに書く") && !p.writing, "gone by then");
});

test("the tab went to another task that can be written on, before the panel read where to go: no box is opened", async () => {
  const w = world();
  const f = await w.frame();
  await f.press(); // (of TASK)
  w.tab.url = THIRD;
  const p = await w.panel();
  assert.ok(p.text.includes("三つ目") && p.text.includes("＋ ローカルに書く") && !p.writing, p.text);
});

test("the user goes elsewhere in the panel before the box is shown: it is not opened when they come back", async () => {
  const w = world();
  const f = await w.frame();
  await f.press();
  let release;
  w.held = new Promise((resolve) => (release = resolve));
  const p = await w.panel();
  assert.ok(!p.text.includes("ローカルに書く"), "the page is not there yet");
  const tab = async (label) => {
    p.document.querySelectorAll("nav")[0].querySelectorAll("button").find((b) => b.textContent.includes(label)).click();
    await calm();
  };
  await tab("あなたの番");
  release();
  await calm();
  await tab("このページ");
  assert.ok(p.text.includes("＋ ローカルに書く") && !p.writing, p.text);
});

test("the panel has not heard yet that the tab went on: the box is of the task the tab shows", async () => {
  const w = world();
  const p = await w.panel();
  w.tab.url = THIRD; // (no event yet)
  await w.browser.session.set({ goto: { windowId: 1, kind: "write", at: now, url: THIRD } });
  await calm();
  assert.ok(p.writing, p.text);
  assert.ok(p.text.includes("「$NAME$」のローカルの会話に 三つ目"), p.text);
});

test("no box is opened for a press of another window, of long ago, while hidden, or on a page that is no task", async () => {
  for (const goto of [{ windowId: 2, kind: "write", at: now }, { windowId: 1, kind: "write", at: now - GOTO_FRESH - 1 }, { windowId: 1, kind: "write", at: "x" }, { windowId: 1, kind: "Write", at: now }]) {
    const w = world();
    const p = await w.panel();
    await w.browser.session.set({ goto });
    await calm();
    assert.ok(p.text.includes("＋ ローカルに書く") && !p.writing, JSON.stringify(goto));
  }
  const w = world();
  const p = await w.panel();
  await p.press("隠す");
  await w.browser.session.set({ goto: { windowId: 1, kind: "write", at: now } });
  await calm();
  await p.press("もう一度出す");
  assert.ok(p.text.includes("＋ ローカルに書く") && !p.writing, "hidden");

  await w.go(LIST);
  await w.browser.session.set({ goto: { windowId: 1, kind: "write", at: now } });
  await calm();
  mock.timers.tick(GOTO_FRESH + 1);
  await calm();
  await w.go(TASK);
  assert.ok(p.text.includes("＋ ローカルに書く") && !p.writing, "a list");
});

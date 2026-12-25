// Writing a local comment from the frame inside Asana's page (Issue #436, design-write.md):
// the frame (inline-page.js), the box (compose.js) and the service worker's side
// (inline-worker.js) together, with an asagao that keeps the conversation as the real one
// does. What the page could make the user do unawares, what is kept of a text being written,
// and that one press writes one comment whatever is lost on the way.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { MAX, SAVE_AFTER, VISIBLE_FOR, WHY_AFTER } from "../extension/compose.js";
import { start } from "../extension/inline-page.js";
import { has, serve } from "../extension/inline-worker.js";
import { ID, OWN, fakeBrowser, fakeTalk, frameDocument, realTexts, sample, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const TASK = `https://app.asana.com/1/1/project/9/task/${GID}`;
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const now = Date.parse("2026-12-24T09:00:00Z");
const DRAFT = `draft:${GID}`;

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const calm = async () => {
  for (let i = 0; i < 12; i++) await settled();
};
const after = async (ms) => {
  mock.timers.tick(ms);
  await calm();
};
const failing = (code) => Object.assign(new Error(code), { code });

// world is a browser with the service worker's side and an asagao. host.answers are what it
// does with each add_comment: "ok" writes; "lost" writes and gives no answer in time; a code
// fails with it; a function is awaited first, then it writes. bare: the task has nothing
// local but what is written here. frame() puts a frame in the tab.
function world({ bare = false, kept = true, ui = "ja", platform } = {}) {
  const browser = fakeBrowser();
  const wc = browser.open();
  wc.tab = { id: 7, windowId: 3, url: TASK };
  wc.tabs.get = async () => ({ ...wc.tab });
  const talk = fakeTalk();
  const host = { calls: [], answers: [], pages: 0, wrote: 0 };
  const page = (url) => {
    host.pages++;
    if (url !== TASK) return sample("page-task-other");
    const p = sample("page-task");
    if (bare) Object.assign(p.task, { subtasks: [], subtasks_total: 0, subtasks_done: 0, comments: [], comments_total: 0, pulls: [], pulls_total: 0, awaiting: false });
    p.task.kept = kept;
    p.task.mine = talk.mine();
    for (const c of talk.comments) p.task.comments.push({ by: "Chrome", ai: false, at: "2026-12-24T09:00:00Z", text: c.text });
    p.task.comments_total = p.task.comments.length;
    if (talk.comments.length > 0) p.task.awaiting = false;
    return p;
  };
  serve(
    wc,
    async (cmd, args) => {
      if (cmd === "page") return page(args.url);
      assert.equal(cmd, "add_comment");
      host.calls.push(structuredClone(args));
      const how = host.answers.shift() ?? "ok";
      if (typeof how === "function") await how();
      if (!args.url.endsWith(`/${args.gid}`)) throw failing("moved");
      if (typeof how === "function" || how === "ok" || how === "lost") talk.add(args);
      if (how === "lost") throw failing("timeout");
      if (typeof how === "string" && how !== "ok") throw failing(how);
    },
    () => host.wrote++,
  );
  const frames = [];
  const w = { browser, wc, talk, host };
  // ask is what the worker answers to m from sender.
  w.ask = (m, sender) =>
    new Promise((resolve) => {
      const waits = wc.runtime.onMessage.fire(m, sender, resolve);
      if (!waits.includes(true)) resolve("nobody");
    });
  w.frame = async (options = {}) => {
    const chrome = browser.open({ ui, messages: realTexts(ui) });
    chrome.tabs.get = wc.tabs.get;
    const sender = { id: ID, frameId: 5 + frames.length, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab: wc.tab };
    const sent = [];
    chrome.runtime.sendMessage = async (m) => {
      if (m.type === "build") return "build" in options ? options.build : "dev";
      sent.push(structuredClone(m));
      const got = await w.ask(m, { ...sender, tab: { ...wc.tab } });
      return got === "nobody" ? undefined : got;
    };
    chrome.sidePanel = { open: async () => {} };
    const document = frameDocument({ platform });
    start(document, chrome);
    await calm();
    const f = {
      chrome,
      document,
      sent,
      get text() {
        return document.main.seen;
      },
      get area() {
        return document.querySelectorAll("textarea")[0];
      },
      button: (label) => document.button(label),
      get put() {
        return document.querySelectorAll("button").find((b) => b.className === "primary");
      },
      async open() {
        f.button("ローカルに書く").click();
        await calm();
      },
      async type(text) {
        f.area.value = text;
        f.area.fire("input");
        await calm();
      },
      // seen: the browser says the box is in the window whole with nothing over it, and
      // that lasts.
      async seen() {
        document.sees(1, true);
        await after(VISIBLE_FOR);
      },
      async press(event) {
        f.put.fire("click", event);
        await calm();
      },
      async key(event) {
        f.area.fire("keydown", event);
        await calm();
      },
    };
    frames.push(f);
    return f;
  };
  // go has the tab be at url, as all its frames hear.
  w.go = async (url) => {
    wc.tab.url = url;
    for (const f of frames) f.chrome.tabs.onUpdated.fire(7, { url });
    await calm();
  };
  return w;
}

// writing is a world with a frame whose box is open, seen, and has text.
async function writing(text = "はい、そろえてください。", options) {
  const w = world(options);
  const f = await w.frame();
  await f.open();
  await f.type(text);
  await f.seen();
  return { w, f };
}

test("the box: closed at first; opened, it names the task and says that nothing goes to Asana", async () => {
  const w = world();
  const f = await w.frame();
  assert.ok(f.text.includes("＋ ローカルに書く"));
  assert.ok(!f.text.includes("のローカルの会話に") && !f.text.includes("返事は TUI で書けます"));
  await f.open();
  assert.ok(f.text.includes("「$NAME$」のローカルの会話に ログイン画面の文言を直す"), f.text);
  assert.ok(f.text.includes("ローカルに置く ⌘⏎") && f.text.includes("やめる") && f.text.includes("Asana には送りません"));
  assert.ok(!f.text.includes("＋ ローカルに書く"));
  assert.equal(f.area.attributes["aria-label"], "ローカルのコメント");
  assert.equal(f.put.disabled, true, "nothing written yet");
  const other = await world({ platform: "Win32" }).frame();
  await other.open();
  assert.ok(other.text.includes("ローカルに置く Ctrl+⏎"));
});

test("one press writes one comment: the address is the tab's, the frame names only the task it showed", async () => {
  const { w, f } = await writing();
  assert.equal(f.put.disabled, false);
  await f.press();
  assert.deepEqual(f.sent.at(-2), { type: "add", gid: GID, text: "はい、そろえてください。", mine: { count: 0, last: "" } });
  assert.deepEqual(w.host.calls, [{ url: TASK, gid: GID, text: "はい、そろえてください。", mine: { count: 0, last: "" } }]);
  assert.deepEqual(w.talk.comments.map((c) => c.text), ["はい、そろえてください。"]);
  assert.equal(w.host.wrote, 1, "what awaits the user is counted anew");
  // the box is closed, and the conversation, read again, has it at the end
  assert.ok(f.text.includes("＋ ローカルに書く") && !f.text.includes("のローカルの会話に"));
  assert.ok(f.text.indexOf("はい、そろえてください。") > f.text.indexOf("「Sign in」にそろえてよいですか。"));
  assert.equal(f.area.value, "");
  assert.deepEqual(Object.keys(w.browser.session.data).filter((k) => k.startsWith("draft")), []);
  // the next goes with what the conversation is now
  await f.open();
  await f.type("もう一つ");
  await f.seen();
  await f.press();
  assert.deepEqual(w.host.calls[1].mine, { count: 1, last: "desk:0000000000000001" });
  assert.equal(w.talk.comments.length, 2);
});

test("while it is sent the buttons are off, and it says so", async () => {
  const { w, f } = await writing();
  let release;
  w.host.answers.push(() => new Promise((resolve) => (release = resolve)));
  await f.press();
  assert.ok(f.text.includes("置いています…"));
  assert.equal(f.put.disabled, true);
  assert.equal(f.area.readOnly, true);
  await f.press(); // (pressed again: nothing more)
  await f.key({ key: "Enter", metaKey: true });
  release();
  await calm();
  assert.equal(w.host.calls.length, 1);
  assert.equal(w.talk.comments.length, 1);
  assert.equal(f.area.readOnly, false);
});

test("what the user did not do sends nothing: a click or a key made by a script", async () => {
  const w = world();
  const f = await w.frame();
  f.button("ローカルに書く").fire("click", { isTrusted: false });
  await calm();
  assert.ok(f.text.includes("＋ ローカルに書く"), "it does not even open");
  await f.open();
  await f.type("はい");
  await f.seen();
  await f.press({ isTrusted: false });
  await f.press({ isTrusted: undefined });
  await f.key({ key: "Enter", metaKey: true, isTrusted: false });
  assert.deepEqual(w.host.calls, []);
  assert.ok(!f.sent.some((m) => m.type === "add"));
  await f.key({ key: "Enter", metaKey: true });
  assert.equal(w.host.calls.length, 1);
});

test("the box is to be seen whole, with nothing over it, for half a second: else neither the button nor the keys send", async () => {
  const w = world();
  const f = await w.frame();
  await f.open();
  await f.type("はい");
  const [watch] = f.document.watched;
  assert.deepEqual(watch.options, { threshold: [1], trackVisibility: true, delay: 100 });
  assert.equal(watch.of.className, "box", "what is written and the buttons");
  const tries = async () => {
    await f.press();
    await f.key({ key: "Enter", metaKey: true });
    return w.host.calls.length;
  };
  // nothing told yet
  assert.equal(f.put.disabled, true);
  assert.equal(await tries(), 0);
  // seen, but not for long enough
  f.document.sees(1, true);
  await after(VISIBLE_FOR - 1);
  assert.equal(f.put.disabled, true);
  assert.equal(await tries(), 0);
  // covered again before the time is over: the time begins anew
  f.document.sees(1, false);
  await after(VISIBLE_FOR);
  assert.equal(await tries(), 0);
  f.document.sees(1, true);
  await after(VISIBLE_FOR - 1);
  assert.equal(await tries(), 0);
  // partly out of the window
  f.document.sees(0.99, true);
  await after(VISIBLE_FOR * 2);
  assert.equal(await tries(), 0);
  // a browser that does not say whether it is covered
  f.document.sees(1, undefined);
  await after(VISIBLE_FOR * 2);
  assert.equal(await tries(), 0);
  assert.equal(f.area.value, "はい", "what is written stays");
  // seen for long enough: the button comes on by itself
  f.document.sees(1, true);
  await after(VISIBLE_FOR);
  assert.equal(f.put.disabled, false);
  assert.equal(await tries(), 1);
});

test("why it cannot send is said: out of the window, or something over it; not in the moment after opening", async () => {
  const w = world();
  const f = await w.frame();
  await f.open();
  await f.type("はい");
  const outside = "入力欄とボタンが全部見えるように、スクロールしてください";
  const covered = "枠の上に何か重なっています。パネルで書けます";
  f.document.sees(0.5, false);
  await calm();
  assert.ok(!f.text.includes(outside) && !f.text.includes(covered), "the frame is still growing");
  await after(WHY_AFTER);
  assert.ok(f.text.includes(outside) && !f.text.includes(covered));
  assert.ok(f.button("パネルで書く"));
  f.document.sees(1, false);
  await calm();
  assert.ok(f.text.includes(covered) && !f.text.includes(outside));
  f.document.sees(1, true);
  await calm();
  assert.ok(!f.text.includes(covered) && !f.text.includes(outside), "seen: nothing is said while the half second runs");
  assert.equal(f.button("パネルで書く"), undefined);
});

test("no IntersectionObserver at all: nothing is sent from the frame, and the panel is named", async () => {
  const w = world();
  const chrome = w.browser.open({ messages: realTexts("ja") });
  chrome.tabs.get = w.wc.tabs.get;
  const sender = { id: ID, frameId: 9, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab: w.wc.tab };
  chrome.runtime.sendMessage = async (m) => (m.type === "build" ? "dev" : w.ask(m, sender));
  const document = frameDocument();
  delete document.defaultView.IntersectionObserver;
  start(document, chrome);
  await calm();
  document.button("ローカルに書く").click();
  const area = document.querySelectorAll("textarea")[0];
  area.value = "はい";
  area.fire("input");
  await after(WHY_AFTER);
  area.fire("keydown", { key: "Enter", metaKey: true });
  await calm();
  assert.deepEqual(w.host.calls, []);
  assert.ok(document.main.seen.includes("パネルで書けます"));
});

test("the keys: ⌘⏎ sends, Enter is a new line, Esc closes and keeps what is written", async () => {
  const { w, f } = await writing("はい");
  let prevented = 0;
  const key = (event) => f.key({ preventDefault: () => prevented++, ...event });
  await key({ key: "Enter" });
  await key({ key: "Enter", ctrlKey: true }); // (on a Mac, Asana's own key for another thing)
  await key({ key: "Enter", shiftKey: true });
  await key({ key: "a", metaKey: true });
  assert.deepEqual([w.host.calls.length, prevented], [0, 0]);
  await key({ key: "Escape" });
  assert.ok(f.text.includes("＋ ローカルに書く"));
  assert.equal(f.area.value, "はい");
  await key({ key: "Enter", metaKey: true });
  assert.equal(w.host.calls.length, 0, "closed, the keys send nothing");
  await f.open();
  assert.equal(f.area.value, "はい");
  await f.seen();
  await key({ key: "Enter", metaKey: true });
  assert.deepEqual([w.host.calls.length, prevented], [1, 2]);

  const other = await writing("はい", { platform: "Linux x86_64" });
  await other.f.key({ key: "Enter", metaKey: true });
  assert.equal(other.w.host.calls.length, 0);
  await other.f.key({ key: "Enter", ctrlKey: true });
  assert.equal(other.w.host.calls.length, 1);
});

test("while a character is being composed, the keys are the composition's: nothing is sent, nothing closes", async () => {
  const { w, f } = await writing("はい");
  await f.key({ key: "Enter", metaKey: true, isComposing: true });
  await f.key({ key: "Escape", isComposing: true });
  assert.ok(f.text.includes("のローカルの会話に"));
  f.area.fire("compositionstart");
  await f.key({ key: "Enter", metaKey: true }); // (a browser that does not mark the key itself)
  await f.key({ key: "Escape" });
  await f.press();
  assert.equal(w.host.calls.length, 0);
  assert.ok(f.text.includes("のローカルの会話に"));
  f.area.fire("compositionend");
  await f.key({ key: "Enter", metaKey: true });
  assert.equal(w.host.calls.length, 1);
});

test("how much may be written: the rest is said near the end, too much or nothing cannot be sent", async () => {
  const { w, f } = await writing("あ".repeat(1800));
  assert.ok(!f.text.includes("あと $N$ 文字"));
  await f.type("あ".repeat(1801));
  assert.ok(f.text.includes("あと $N$ 文字 199"));
  await f.type("👍".repeat(MAX));
  assert.ok(f.text.includes("あと $N$ 文字 0"));
  assert.equal(f.put.disabled, false);
  await f.type("あ".repeat(MAX + 1));
  assert.ok(f.text.includes("$N$ 文字多すぎます 1"));
  assert.equal(f.put.disabled, true);
  await f.key({ key: "Enter", metaKey: true });
  for (const blank of ["", "  \n\t ", "\u202e\u0000"]) {
    await f.type(blank);
    assert.equal(f.put.disabled, true, JSON.stringify(blank));
    await f.key({ key: "Enter", metaKey: true });
  }
  assert.equal(w.host.calls.length, 0);
  // what the host would refuse is taken out before it is sent
  await f.type("一行目\r\n二行目\u202e\u0007");
  await f.press();
  assert.equal(w.host.calls[0].text, "一行目\n二行目");
});

test("each failure says what happened, and what was written stays", async () => {
  for (const [how, says, calls = 1] of [
    ["limit", "短い間にたくさん書いたので、少し待ってください"],
    ["full", "ローカルの会話がいっぱいです"],
    ["agent", "エージェントが起動した Chrome からは書けません。Chrome を終了して、自分で開き直してください"],
    ["moved", "ページが変わったので、置いていません"],
    ["bad_request", "置けませんでした"],
    ["no_store", "置けませんでした"],
    ["busy", "置けませんでした", 2],
  ]) {
    const { w, f } = await writing("はい");
    for (let i = 0; i < calls; i++) w.host.answers.push(how);
    await f.press();
    assert.ok(f.text.includes(says), `${how}: ${f.text}`);
    assert.equal(w.host.calls.length, calls, how);
    assert.equal(f.area.value, "はい", how);
    assert.ok(f.text.includes("のローカルの会話に"), "still open");
    assert.equal(w.talk.comments.length, 0);
    assert.equal(Boolean(f.button("パネルで書く")), says === "置けませんでした", how);
    // writing on takes the line away; pressing again sends again
    await f.type("はい。");
    assert.ok(!f.text.includes(says));
    await f.press();
    assert.equal(w.talk.comments.length, 1, how);
  }
});

test("the conversation changed: it is read again and shown, and nothing is sent until the user presses again", async () => {
  const { w, f } = await writing("はい");
  w.talk.add({ text: "別の窓から", mine: w.talk.mine() }); // (written elsewhere after the frame read)
  const pages = w.host.pages;
  await f.press();
  assert.ok(f.text.includes("会話が変わったので、置いていません。確かめて、もう一度押してください"));
  assert.ok(f.text.includes("別の窓から"), "the conversation is shown as it is now");
  assert.equal(w.host.pages, pages + 1);
  assert.deepEqual([w.host.calls.length, w.talk.comments.length], [1, 1]);
  assert.equal(f.area.value, "はい");
  await after(60_000);
  assert.equal(w.host.calls.length, 1, "nothing by itself");
  await f.press();
  assert.deepEqual(w.host.calls[1].mine, { count: 1, last: "desk:0000000000000001" });
  assert.deepEqual(w.talk.comments.map((c) => c.text), ["別の窓から", "はい"]);
});

test("not known whether it was written: sent once more by itself; still not known, it says so and keeps all", async () => {
  // the first was written and its answer lost: one comment, and the box closes
  let { w, f } = await writing("はい");
  w.host.answers.push("lost");
  await f.press();
  assert.deepEqual([w.host.calls.length, w.talk.comments.length], [2, 1]);
  assert.deepEqual(w.host.calls[1], w.host.calls[0]);
  assert.ok(f.text.includes("＋ ローカルに書く"));

  // neither answer came, and the first was written after all
  ({ w, f } = await writing("はい"));
  w.host.answers.push("lost", "busy");
  await f.press();
  assert.ok(f.text.includes("置けませんでした"));
  assert.equal(f.area.value, "はい");
  assert.deepEqual(w.browser.session.data[DRAFT], { text: "はい", at: Date.now(), mine: { count: 0, last: "" } });
  await f.press(); // pressed again: with what the first went with, so asagao says it is there
  assert.deepEqual(w.host.calls[2].mine, { count: 0, last: "" });
  assert.equal(w.talk.comments.length, 1);
  assert.ok(f.text.includes("＋ ローカルに書く"));

  // the page went on before the second try
  ({ w, f } = await writing("はい"));
  w.host.answers.push(async () => {
    w.wc.tab.url = OTHER; // (the frames are not told yet)
    throw failing("timeout");
  });
  await f.press();
  assert.ok(f.text.includes("置けたか確かめられませんでした"), f.text);
  assert.ok(!f.text.includes("ページが変わったので、置いていません"));
  assert.equal(f.area.value, "はい");
  assert.deepEqual(w.browser.session.data[DRAFT].mine, { count: 0, last: "" });

  // the service worker does not answer at all
  ({ w, f } = await writing("はい"));
  f.chrome.runtime.sendMessage = async () => {
    throw new Error("no receiver");
  };
  await f.press();
  assert.ok(f.text.includes("置けませんでした"));
  assert.equal(f.area.value, "はい");
});

test("the frame goes right after sending, the user comes back and presses again: one comment", async () => {
  // asagao had not finished: the second press joins the first
  {
    const { w, f } = await writing("はい");
    let release;
    w.host.answers.push(() => new Promise((resolve) => (release = resolve)));
    await f.press();
    const back = await w.frame(); // (Asana made the detail anew: another frame)
    assert.ok(back.text.includes("のローカルの会話に"), "open again, with what was written");
    assert.equal(back.area.value, "はい");
    await back.seen();
    await back.press();
    release();
    await calm();
    assert.deepEqual([w.host.calls.length, w.talk.comments.length], [1, 1]);
    assert.ok(back.text.includes("＋ ローカルに書く"));
    assert.deepEqual(Object.keys(w.browser.session.data).filter((k) => k.startsWith("draft")), []);
  }
  // asagao had written it, and no answer came: the draft still says what it went with
  {
    const { w, f } = await writing("はい");
    w.host.answers.push("lost", "unreachable");
    await f.press();
    const back = await w.frame();
    assert.equal(back.area.value, "はい");
    assert.ok(back.text.includes("はい"), "the conversation has it already");
    await back.seen();
    await back.press();
    assert.deepEqual(w.host.calls.at(-1).mine, { count: 0, last: "" }, "not what the page says now");
    assert.equal(w.talk.comments.length, 1);
    assert.ok(back.text.includes("＋ ローカルに書く"));
  }
});

test("what is being written is not touched when the conversation changes", async () => {
  const w = world();
  const f = await w.frame();
  await f.open();
  await f.type("書いている途中");
  const area = f.area;
  const box = area.parentNode.parentNode;
  let touched = 0;
  for (const e of [box, area, area.parentNode]) {
    const remove = e.remove.bind(e);
    e.remove = () => {
      touched++;
      remove();
    };
  }
  const list = f.document.querySelectorAll("ul").at(-1);
  w.talk.add({ text: "AI が返事を足した", mine: w.talk.mine() });
  await f.chrome.storage.session.set({ rev: "2" }); // (a panel says something changed)
  await calm();
  assert.ok(f.text.includes("AI が返事を足した"));
  assert.notEqual(f.document.querySelectorAll("ul").at(-1), list, "the conversation is made anew");
  assert.equal(f.area, area);
  assert.equal(area.value, "書いている途中");
  assert.equal(touched, 0, "not taken out and put back: the cursor and a composition stay");
  assert.ok(f.text.includes("のローカルの会話に"));
  // and what it is sent with is the new state
  await f.seen();
  await f.press();
  assert.deepEqual(w.host.calls[0].mine, { count: 1, last: "desk:0000000000000001" });
});

test("a text being written is kept as a draft, in storage.session only, and comes back with the frame", async () => {
  const w = world();
  const f = await w.frame();
  await f.open();
  await f.type("書きかけ");
  await after(SAVE_AFTER - 1);
  assert.equal(w.browser.session.data[DRAFT], undefined);
  await f.type("書きかけの文"); // (typing on: the time begins anew)
  await after(SAVE_AFTER - 1);
  assert.equal(w.browser.session.data[DRAFT], undefined);
  await after(1);
  assert.deepEqual(w.browser.session.data[DRAFT], { text: "書きかけの文", at: now + 2 * SAVE_AFTER - 1 });
  assert.ok(!JSON.stringify(w.browser.local.data).includes("書きかけ"));
  const back = await w.frame();
  assert.equal(back.area.value, "書きかけの文");
  assert.ok(back.text.includes("のローカルの会話に"));
  // "cancel" takes it away, here and there
  back.button("やめる").click();
  await calm();
  assert.equal(back.area.value, "");
  assert.equal(w.browser.session.data[DRAFT], undefined);
  assert.ok(!(await w.frame()).text.includes("のローカルの会話に"));
  // all of it deleted: no draft of nothing
  await back.open();
  await back.type("x");
  await after(SAVE_AFTER);
  await back.type("");
  await after(SAVE_AFTER);
  assert.equal(w.browser.session.data[DRAFT], undefined);
});

test("written: a save that was on its way does not bring the draft back", async () => {
  const { w, f } = await writing("はい");
  await f.type("はい。"); // (the save is due in 300 ms)
  await f.press();
  assert.equal(w.talk.comments.length, 1);
  await after(SAVE_AFTER * 4);
  assert.deepEqual(Object.keys(w.browser.session.data).filter((k) => k.startsWith("draft")), []);
  assert.ok(!(await w.frame()).text.includes("のローカルの会話に"));
});

test("the tab goes to another task while something is written: nothing is sent there, and the draft waits", async () => {
  const { w, f } = await writing("ここに書いた");
  const { put, area } = f;
  await w.go(OTHER);
  assert.ok(!f.text.includes("のローカルの会話に") && !f.text.includes("ローカルに書く"), "the box is gone with what was shown");
  assert.equal(area.value, "");
  assert.deepEqual(w.browser.session.data[DRAFT], { text: "ここに書いた", at: now + VISIBLE_FOR });
  put.fire("click"); // (a press that was on its way)
  area.fire("keydown", { key: "Enter", metaKey: true });
  await calm();
  assert.deepEqual(w.host.calls, []);
  await w.go(TASK);
  assert.equal(f.area.value, "ここに書いた");
  assert.ok(f.text.includes("のローカルの会話に"));
});

test("the tab moves on while it is sent: asagao refuses what was for the page before", async () => {
  const { w, f } = await writing("はい");
  w.wc.tab.url = OTHER; // (the tab is elsewhere already; the frame has not heard)
  await f.press();
  assert.deepEqual(w.host.calls, [{ url: OTHER, gid: GID, text: "はい", mine: { count: 0, last: "" } }]);
  assert.equal(w.talk.comments.length, 0);
  assert.ok(f.text.includes("ページが変わったので、置いていません"));
  assert.equal(f.area.value, "はい");
});

test("hidden while something is written: the box goes, nothing is sent, and no draft is written after", async () => {
  const { w, f } = await writing("隠す前の文");
  await f.type("隠す前の文、続き"); // (not saved yet)
  const { put } = f;
  await w.browser.local.set({ hidden: true });
  await calm();
  assert.equal(f.text, "");
  await after(SAVE_AFTER * 2);
  assert.equal(w.browser.session.data[DRAFT]?.text, "隠す前の文", "only what was there (the service worker takes it away: worker.test.mjs)");
  await w.browser.session.remove(DRAFT);
  put.fire("click");
  await calm();
  assert.deepEqual(w.host.calls, []);
  // the worker refuses too, whatever a frame sends
  const sender = { id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab: w.wc.tab };
  assert.deepEqual(await w.ask({ type: "add", gid: GID, text: "はい", mine: { count: 0, last: "" } }, sender), { error: "off" });
  assert.deepEqual(w.host.calls, []);
  assert.equal(w.browser.session.data[DRAFT], undefined);
});

test("who may have a comment written: a frame of the extension in a page of Asana, with a task, a text and a state of the right form", async () => {
  const w = world();
  const tab = w.wc.tab;
  const frame = { id: ID, frameId: 5, origin: OWN.origin, url: `${OWN.origin}/inline.html#task`, tab };
  const good = { type: "add", gid: GID, text: "はい", mine: { count: 0, last: "" } };
  for (const [name, sender] of [
    ["the content script", { id: ID, frameId: 0, origin: "https://app.asana.com", url: TASK, tab }],
    ["the page as a frame", { id: ID, frameId: 5, origin: "https://app.asana.com", url: TASK, tab }],
    ["another extension", { ...frame, id: "other" }],
    ["a frame in another site", { ...frame, tab: { ...tab, url: "https://evil.example/" } }],
    ["another page of the extension as a frame", { ...frame, url: `${OWN.origin}/panel.html` }],
    ["the frame as a tab", { ...frame, frameId: 0 }],
  ]) {
    assert.equal(await w.ask(good, sender), "nobody", name);
  }
  for (const [name, m] of [
    ["an address in it", { ...good, gid: OTHER }],
    ["a local task", { ...good, gid: "desk:00000000000000aa" }],
    ["no task", { ...good, gid: undefined }],
    ["no text", { ...good, text: undefined }],
    ["blank", { ...good, text: " \n" }],
    ["too long", { ...good, text: "あ".repeat(MAX + 1) }],
    ["a control character", { ...good, text: "a\u001b[2Jb" }],
    ["turned round", { ...good, text: "a\u202eb" }],
    ["no state", { ...good, mine: undefined }],
    ["a state of another form", { ...good, mine: { count: 1, last: "" } }],
    ["a state that names something else", { ...good, mine: { count: 1, last: "1200000000000001" } }],
  ]) {
    assert.deepEqual(await w.ask(m, frame), { error: "bad_request" }, name);
  }
  assert.deepEqual(w.host.calls, []);
  assert.deepEqual(w.browser.session.data, {});
  // an address the frame names is not used, nor anything else it adds
  assert.deepEqual(await w.ask({ ...good, url: OTHER, by: "tui", mine: { count: 0, last: "", more: 1 } }, frame), { ok: true });
  assert.deepEqual(w.host.calls, [{ url: TASK, gid: GID, text: "はい", mine: { count: 0, last: "" } }]);
  // the setting of the place off: nothing is written
  await w.browser.local.set({ inlineTask: false });
  assert.deepEqual(await w.ask({ ...good, mine: w.talk.mine() }, frame), { error: "off" });
  assert.equal(w.host.calls.length, 1);
});

test("no box: a service worker of other files, a task that is not on this computer, an asagao that does not say what to send with", async () => {
  const old = await world().frame({ build: "another" });
  assert.ok(!old.text.includes("ローカルに書く") && old.text.includes("返事は TUI で書けます"));
  assert.equal(old.area, undefined);
  const none = await world().frame({ build: undefined });
  assert.ok(!none.text.includes("ローカルに書く"));
  const away = await world({ kept: false }).frame();
  assert.ok(!away.text.includes("ローカルに書く") && away.text.includes("返事は TUI で書けます"));
  for (const mine of [undefined, null, {}, { count: "0", last: "" }, { count: 2, last: "x" }]) {
    const page = sample("page-task");
    page.task.mine = mine;
    assert.equal(has("task", page), true);
    const w = world();
    const f = await w.frame();
    w.talk.mine = () => mine;
    await f.chrome.storage.session.set({ rev: "9" });
    await calm();
    assert.ok(!f.text.includes("ローカルに書く"), JSON.stringify(mine));
  }
});

test("a task with nothing local: one line to write from, unless the setting is off", async () => {
  const w = world({ bare: true });
  const script = { id: ID, frameId: 0, origin: "https://app.asana.com", url: TASK, tab: w.wc.tab };
  assert.deepEqual(await w.ask({ type: "ready", at: "task" }, script), { put: true });
  const f = await w.frame();
  assert.equal(f.text, "ローカルまだ何もありません＋ ローカルに書く");
  assert.equal(f.document.querySelectorAll("section")[0].className, "inline bare");
  await f.open();
  await f.type("最初の一言");
  await f.seen();
  await f.press();
  assert.deepEqual(w.talk.comments.map((c) => c.text), ["最初の一言"]);
  assert.ok(f.text.includes("自分だけに見えます") && f.text.includes("最初の一言") && !f.text.includes("まだ何もありません"));
  assert.equal(f.document.querySelectorAll("section")[0].className, "inline");

  // off: no frame is put, and one that is there goes
  const off = world({ bare: true });
  const g = await off.frame();
  assert.ok(g.text.includes("まだ何もありません"));
  const told = [];
  off.wc.tabs.query = async () => [{ id: 7 }];
  off.wc.tabs.sendMessage = async (id, m) => void told.push(m);
  await off.browser.local.set({ inlineEmpty: false });
  await calm();
  assert.equal(g.text, "");
  assert.deepEqual(g.sent.at(-1), { type: "size", at: "task", height: 0 });
  assert.deepEqual(told.filter((m) => m.type === "inline"), [{ type: "inline", show: ["task", "project", "side"], marks: false }], "the pages ask anew");
  assert.deepEqual(await off.ask({ type: "ready", at: "task" }, { ...script, tab: off.wc.tab }), { put: false });
  // a task with something local is shown as before, with the box
  const full = world();
  await full.browser.local.set({ inlineEmpty: false });
  assert.ok((await full.frame()).text.includes("＋ ローカルに書く"));
  // not on this computer: nothing to write on, so no line
  const away = world({ bare: true, kept: false });
  assert.deepEqual(await away.ask({ type: "ready", at: "task" }, { ...script, tab: away.wc.tab }), { put: false });
  assert.equal((await away.frame()).text, "");
});

test("the content script learns nothing of what is written: only yes or no, and heights", async () => {
  const { w, f } = await writing("だれにも見せない文");
  await after(SAVE_AFTER);
  const script = { id: ID, frameId: 0, origin: "https://app.asana.com", url: TASK, tab: w.wc.tab };
  const told = [];
  w.wc.tabs.sendMessage = async (id, m) => void told.push(m);
  const got = [];
  for (const m of [{ type: "read", at: "task" }, { type: "add", gid: GID, text: "x", mine: { count: 0, last: "" } }, { type: "draft", gid: GID }, { type: "build" }, { type: "ready", at: "task" }, { type: "inline" }]) {
    got.push(await w.ask(m, script));
  }
  await f.press();
  f.document.resize(200);
  await calm();
  assert.ok(!JSON.stringify([got, told]).includes("見せない"), JSON.stringify([got, told]));
  assert.deepEqual(got.slice(0, 4), ["nobody", "nobody", "nobody", "nobody"]);
  assert.ok(told.every((m) => JSON.stringify(Object.keys(m)) === '["type","at","height"]'));
});

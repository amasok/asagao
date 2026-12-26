// The box to write a local comment in, in the panel (compose.js and panel.js; Issue #436,
// design-write.md), with an asagao that keeps the conversation as the real one does: what
// only the user can do, the keys, what is said of a failure, what is kept of a text being
// written, and that one press writes one comment whatever is lost on the way.
import assert from "node:assert/strict";
import { afterEach, beforeEach, mock, test } from "node:test";

import { MAX, SAVE_AFTER } from "../extension/compose.js";
import { start } from "../extension/panel.js";
import { fakeBrowser, fakeTalk, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const TASK = `https://app.asana.com/1/1/project/9/task/${GID}`;
const OTHER = "https://app.asana.com/1/1/project/9/task/1200000000000002";
const now = Date.parse("2026-12-24T09:00:00Z");
const DRAFT = `draft:${GID}`;

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});
afterEach(() => delete globalThis.chrome);

const calm = async () => {
  for (let i = 0; i < 16; i++) await settled();
};
const after = async (ms) => {
  mock.timers.tick(ms);
  await calm();
};

// world is a browser and an asagao. host.answers are what it does with each add_comment:
// "ok" writes; "lost" writes and fails as when no answer came in time; a code fails with it;
// "silent" gives no answer, and host.end(how) says later how it ends. panel() opens a panel
// beside the page at w.url.
function world({ platform = "MacIntel" } = {}) {
  const browser = fakeBrowser();
  const talk = fakeTalk();
  const host = { calls: [], answers: [], pages: 0, rev: 1 };
  const w = { browser, talk, host, url: TASK };
  const page = (url) => {
    host.pages++;
    if (url !== TASK) return sample("page-task-other");
    const p = sample("page-task");
    p.task.mine = talk.mine();
    for (const c of talk.comments) p.task.comments.push({ by: "Chrome", ai: false, at: "2026-12-24T09:00:00Z", text: c.text });
    p.task.comments_total = p.task.comments.length;
    return p;
  };
  const add = (args, how) => {
    if (!args.url.endsWith(`/${args.gid}`)) return "moved";
    if (how !== "ok" && how !== "lost") return how;
    try {
      talk.add(args);
    } catch (e) {
      return e.code;
    }
    return how === "lost" ? "timeout" : {};
  };
  const answer = (cmd, args, port) => {
    if (cmd === "hello") return sample("hello");
    if (cmd === "poll") return { ...sample("poll"), rev: String(host.rev) };
    if (cmd === "page") return page(args.url);
    assert.equal(cmd, "add_comment");
    host.calls.push(structuredClone(args));
    const how = host.answers.shift() ?? "ok";
    if (how !== "silent") return add(args, how);
    host.end = async (then) => {
      const said = add(args, then);
      port.onMessage.fire({ v: 3, id: port.sent.at(-1).id, ...(typeof said === "string" ? { ok: false, error: { code: said } } : { ok: true, data: said }) });
      await calm();
    };
    return undefined;
  };
  w.panels = [];
  w.panel = async () => {
    const chrome = browser.open({ messages: realTexts("ja"), host: answer });
    chrome.tab.url = w.url;
    const document = panelDocument({ platform });
    start(document, chrome);
    await calm();
    const main = document.getElementById("main");
    const f = {
      chrome,
      document,
      get text() {
        return main.seen;
      },
      get area() {
        return main.querySelectorAll("textarea")[0];
      },
      button: (label) => document.button(label),
      get put() {
        return main.querySelectorAll("button").find((b) => b.className === "primary");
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
      async press(event) {
        f.put.fire("click", event);
        await calm();
      },
      async key(event) {
        f.area.fire("keydown", event);
        await calm();
      },
      async go(url) {
        chrome.tab.url = url;
        chrome.tabs.onUpdated.fire(7, { url });
        await calm();
      },
    };
    w.panels.push(f);
    return f;
  };
  return w;
}

// writing is a world with a panel whose box is open and has text.
async function writing(text = "はい、そろえてください。", options) {
  const w = world(options);
  const f = await w.panel();
  await f.open();
  await f.type(text);
  return { w, f };
}

test("the box: closed at first; opened, it names the task and says that nothing goes to Asana", async () => {
  const w = world();
  const f = await w.panel();
  assert.ok(f.text.includes("＋ ローカルに書く"));
  assert.ok(!f.text.includes("のローカルの会話に") && !f.text.includes("返事は TUI で書けます"));
  await f.open();
  assert.ok(f.text.includes("「$NAME$」のローカルの会話に ログイン画面の文言を直す"), f.text);
  assert.ok(f.text.includes("ローカルに置く ⌘⏎") && f.text.includes("やめる") && f.text.includes("Asana には送りません"));
  assert.ok(!f.text.includes("＋ ローカルに書く"));
  assert.equal(f.area.attributes["aria-label"], "ローカルのコメント");
  assert.equal(f.put.disabled, true, "nothing written yet");
  const other = await world({ platform: "Win32" }).panel();
  await other.open();
  assert.ok(other.text.includes("ローカルに置く Ctrl+⏎"));
});

test("one press writes one comment: the address is the page's, with the task that was shown", async () => {
  const { w, f } = await writing();
  assert.equal(f.put.disabled, false);
  await f.press();
  assert.deepEqual(w.host.calls, [{ url: TASK, gid: GID, text: "はい、そろえてください。", mine: { count: 0, last: "" } }]);
  assert.deepEqual(w.talk.comments.map((c) => c.text), ["はい、そろえてください。"]);
  // the box is closed, and the conversation, read again, has it at the end
  assert.ok(f.text.includes("＋ ローカルに書く") && !f.text.includes("のローカルの会話に"));
  assert.ok(f.text.indexOf("はい、そろえてください。") > f.text.indexOf("「Sign in」にそろえてよいですか。"));
  assert.equal(f.area.value, "");
  assert.deepEqual(Object.keys(w.browser.session.data).filter((k) => k.startsWith("draft")), []);
  // the next goes with what the conversation is now
  await f.open();
  await f.type("もう一つ");
  await f.press();
  assert.deepEqual(w.host.calls[1].mine, { count: 1, last: "desk:0000000000000001" });
  assert.equal(w.talk.comments.length, 2);
});

test("while it is sent the buttons are off, and it says so", async () => {
  const { w, f } = await writing();
  w.host.answers.push("silent");
  await f.press();
  assert.ok(f.text.includes("置いています…"));
  assert.equal(f.put.disabled, true);
  assert.equal(f.area.readOnly, true);
  await f.press(); // (pressed again: nothing more)
  await f.key({ key: "Enter", metaKey: true });
  await w.host.end("ok");
  assert.equal(w.host.calls.length, 1);
  assert.equal(w.talk.comments.length, 1);
  assert.equal(f.area.readOnly, false);
});

test("what the user did not do sends nothing: a click or a key made by a script", async () => {
  const w = world();
  const f = await w.panel();
  f.button("ローカルに書く").fire("click", { isTrusted: false });
  await calm();
  assert.ok(f.text.includes("＋ ローカルに書く"), "it does not even open");
  await f.open();
  await f.type("はい");
  await f.press({ isTrusted: false });
  await f.press({ isTrusted: undefined });
  await f.key({ key: "Enter", metaKey: true, isTrusted: false });
  assert.deepEqual(w.host.calls, []);
  await f.key({ key: "Enter", metaKey: true });
  assert.equal(w.host.calls.length, 1);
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
    // writing on takes the line away; pressing again sends again
    await f.type("はい。");
    assert.ok(!f.text.includes(says));
    await f.press();
    assert.equal(w.talk.comments.length, 1, how);
  }
});

test("the conversation changed: it is read again and shown, and nothing is sent until the user presses again", async () => {
  const { w, f } = await writing("はい");
  w.talk.add({ text: "別の窓から", mine: w.talk.mine() }); // (written elsewhere after the panel read)
  const pages = w.host.pages;
  await f.press();
  assert.ok(f.text.includes("会話が変わったので、置いていません。確かめて、もう一度押してください"));
  assert.ok(f.text.includes("別の窓から"), "the conversation is shown as it is now");
  assert.equal(w.host.pages, pages + 1);
  assert.deepEqual([w.host.calls.length, w.talk.comments.length], [1, 1]);
  assert.equal(f.area.value, "はい");
  await after(5000);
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
  w.host.answers.push("lost", "moved");
  await f.press();
  assert.ok(f.text.includes("置けたか確かめられませんでした"), f.text);
  assert.ok(!f.text.includes("ページが変わったので、置いていません"));
  assert.equal(f.area.value, "はい");
  assert.deepEqual(w.browser.session.data[DRAFT].mine, { count: 0, last: "" });
});

test("the panel is closed right after sending, the user opens it again and presses again: one comment", async () => {
  // asagao had not finished: whichever of the two ends first writes, and the other is told
  // that it is there
  {
    const { w, f } = await writing("はい");
    w.host.answers.push("silent");
    await f.press();
    const back = await w.panel();
    assert.ok(back.text.includes("のローカルの会話に"), "open again, with what was written");
    assert.equal(back.area.value, "はい");
    await back.press();
    await w.host.end("ok");
    assert.deepEqual([w.host.calls.length, w.talk.comments.length], [2, 1]);
    assert.deepEqual(w.host.calls[1], w.host.calls[0]);
    assert.ok(back.text.includes("＋ ローカルに書く"));
    assert.deepEqual(Object.keys(w.browser.session.data).filter((k) => k.startsWith("draft")), []);
  }
  // asagao had written it, and no answer came: the draft still says what it went with
  {
    const { w, f } = await writing("はい");
    w.host.answers.push("lost", "unreachable");
    await f.press();
    const back = await w.panel();
    assert.equal(back.area.value, "はい");
    assert.ok(back.text.includes("はい"), "the conversation has it already");
    await back.press();
    assert.deepEqual(w.host.calls.at(-1).mine, { count: 0, last: "" }, "not what the page says now");
    assert.equal(w.talk.comments.length, 1);
    assert.ok(back.text.includes("＋ ローカルに書く"));
  }
});

test("a text being written is kept as a draft, in storage.session only, and comes back with the panel", async () => {
  const w = world();
  const f = await w.panel();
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
  const back = await w.panel();
  assert.equal(back.area.value, "書きかけの文");
  assert.ok(back.text.includes("のローカルの会話に"));
  // "cancel" takes it away, here and there
  back.button("やめる").click();
  await calm();
  assert.equal(back.area.value, "");
  assert.equal(w.browser.session.data[DRAFT], undefined);
  assert.ok(!(await w.panel()).text.includes("のローカルの会話に"));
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
  assert.ok(!(await w.panel()).text.includes("のローカルの会話に"));
});

test("the tab goes to another task while something is written: nothing is sent there, and the draft waits", async () => {
  const { w, f } = await writing("ここに書いた");
  const { put, area } = f;
  await f.go(OTHER);
  assert.ok(!f.text.includes("のローカルの会話に") && !f.text.includes("ローカルに書く"), "the box is gone with what was shown");
  assert.equal(area.value, "");
  assert.deepEqual(w.browser.session.data[DRAFT], { text: "ここに書いた", at: now });
  put.fire("click"); // (a press that was on its way)
  area.fire("keydown", { key: "Enter", metaKey: true });
  await calm();
  assert.deepEqual(w.host.calls, []);
  await f.go(TASK);
  assert.equal(f.area.value, "ここに書いた");
  assert.ok(f.text.includes("のローカルの会話に"));
});

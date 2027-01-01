// Writing a local comment (compose.js; Issue #436, design-write.md 2 and 4): the text as the
// host takes it, the drafts, and what is done when it is not known whether it was written.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { KEPT, MAX, OLD, clean, drafts, keepIn, length, place, sendable, sender } from "../extension/compose.js";
import { fakeBrowser, fakeTalk, panelDocument } from "./fakes.mjs";

const GID = "1200000000000001";
const URL = "https://app.asana.com/0/0/1200000000000001/f";
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const failing = (code) => Object.assign(new Error(code), { code });

test("the text is sent as the host takes it: no control characters, nothing that turns the text round, nothing unseen", () => {
  assert.equal(clean("a\r\nb\rc\n\td"), "a\nb\nc\n\td");
  assert.equal(clean("a\u0000b\u001b[31mc\u007fd\u0085e"), "ab[31mcde");
  assert.equal(clean("a\u2028b\u2029c\u202ed\u2066e\u2069f\u{e0041}g"), "abcdefg");
  assert.equal(clean("\ufeffは\u200bい\u2060"), "はい", "what has no width goes");
  assert.ok(!sendable(clean("\u200b\ufeff")));
  assert.equal(clean("家族 👨‍👩‍👧 と"), "家族 👨‍👩‍👧 と", "the joiner of emoji stays");
  assert.equal(clean("a\ud800b"), "a\ufffdb", "half a character is none");
  assert.equal(length("👍a"), 2);
  assert.ok(sendable("はい"));
  assert.ok(sendable("あ".repeat(MAX)) && sendable("👍".repeat(MAX)));
  for (const bad of ["", " \n\t ", "あ".repeat(MAX + 1), "a\rb", "a\u202eb", 5, null, undefined]) assert.ok(!sendable(bad), JSON.stringify(bad));
});

test("a draft is kept in storage.session only, by task, and read back; hidden, none is kept", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const kept = drafts(chrome);
  assert.equal(await kept.read(GID), null);
  assert.equal(await kept.save(GID, "書きかけ"), true);
  assert.deepEqual(browser.session.data, { [`draft:${GID}`]: { text: "書きかけ", at: now } });
  assert.deepEqual(browser.local.data, {}, "nothing of it where the settings are");
  assert.deepEqual(await kept.read(GID), { text: "書きかけ", mine: null });
  await kept.remove(GID);
  assert.equal(await kept.read(GID), null);

  browser.local.data.hidden = true;
  assert.equal(await kept.save(GID, "書きかけ"), false);
  assert.deepEqual(browser.session.data, {});
  // hidden while it is written: it is taken away again
  delete browser.local.data.hidden;
  const set = browser.session.set;
  browser.session.set = async (items) => {
    await set(items);
    browser.local.data.hidden = true;
  };
  assert.equal(await kept.save(GID, "書きかけ"), false);
  assert.deepEqual(browser.session.data, {});
  // the storage fails: it is not kept, and nothing is thrown
  delete browser.local.data.hidden;
  browser.session.set = set;
  browser.session.fail.set = true;
  assert.equal(await kept.save(GID, "書きかけ"), false);
});

test("what a draft was sent with stays while it is written on, until it is taken away", async () => {
  const chrome = fakeBrowser().open();
  const kept = drafts(chrome);
  const mine = { count: 2, last: "desk:00000000000000aa" };
  await kept.save(GID, "一", mine);
  assert.deepEqual(await kept.read(GID), { text: "一", mine });
  await kept.save(GID, "一二");
  assert.deepEqual(await kept.read(GID), { text: "一二", mine });
  await kept.save(GID, "一二", null);
  assert.deepEqual(await kept.read(GID), { text: "一二", mine: null });
  // one that is not of the form is none
  await chrome.storage.session.set({ [`draft:${GID}`]: { text: "x", at: now, mine: { count: -1, last: "<b>" } } });
  assert.deepEqual(await kept.read(GID), { text: "x", mine: null });
});

test("the newest five drafts stay; one of an hour ago is gone; far more than can be sent is not kept", async () => {
  const browser = fakeBrowser();
  const kept = drafts(browser.open());
  for (let i = 1; i <= KEPT + 2; i++) {
    await kept.save(String(i), `文 ${i}`);
    mock.timers.tick(1000);
  }
  assert.deepEqual(Object.keys(browser.session.data).sort(), ["draft:3", "draft:4", "draft:5", "draft:6", "draft:7"]);
  await browser.session.set({ rev: "5", turn: {} });
  mock.timers.tick(OLD - 3000);
  assert.equal(await kept.read("5"), null, "an hour old");
  assert.deepEqual(await kept.read("6"), { text: "文 6", mine: null });
  await kept.save("9", "x".repeat(100_000));
  assert.equal(browser.session.data["draft:9"].text.length, 4 * MAX);
  assert.deepEqual(Object.keys(browser.session.data).sort(), ["draft:6", "draft:7", "draft:9", "rev", "turn"], "the old ones went, nothing else did");
  await kept.clear();
  assert.deepEqual(Object.keys(browser.session.data).sort(), ["rev", "turn"]);
});

// host is an asagao whose answers to add_comment are told one by one: "ok" writes, "lost"
// writes and then gives no answer in time, a code fails with it.
function host(talk, ...answers) {
  const calls = [];
  const ask = async (args) => {
    calls.push(structuredClone(args));
    const how = answers.shift() ?? "ok";
    if (how === "ok" || how === "lost") talk.add(args);
    if (how === "lost") throw failing("timeout");
    if (how !== "ok") throw failing(how);
  };
  return { ask, calls };
}

test("not known whether it was written: the same is sent once more, and asagao decides", async () => {
  const args = (talk) => ({ url: URL, gid: GID, text: "はい", mine: talk.mine() });
  // written, and the answer was lost: the second says it is there, and writes no other
  let talk = fakeTalk();
  let h = host(talk, "lost");
  assert.deepEqual(await place(h.ask, args(talk)), { ok: true });
  assert.deepEqual([talk.comments.length, h.calls.length], [1, 2]);
  assert.deepEqual(h.calls[1], h.calls[0], "the same mine and the same text");
  // not written: the second writes it
  talk = fakeTalk();
  h = host(talk, "timeout");
  assert.deepEqual(await place(h.ask, args(talk)), { ok: true });
  assert.deepEqual([talk.comments.length, h.calls.length], [1, 2]);
  // not known again: said so, and no third is sent
  talk = fakeTalk();
  h = host(talk, "unreachable", "busy");
  assert.deepEqual(await place(h.ask, args(talk)), { unknown: true });
  assert.deepEqual([talk.comments.length, h.calls.length], [0, 2]);
  // the page went on before the second: it is not said that nothing was written
  talk = fakeTalk();
  h = host(talk, "lost", "moved");
  assert.deepEqual(await place(h.ask, args(talk)), { unknown: true, moved: true });
  assert.equal(talk.comments.length, 1);
  // the conversation is another by the second: nothing is sent by itself after that
  talk = fakeTalk();
  h = host(talk, "timeout", "comment_changed");
  assert.deepEqual(await place(h.ask, args(talk)), { error: "comment_changed" });
  assert.equal(h.calls.length, 2);
});

test("surely not written: nothing is sent again, and why is told", async () => {
  for (const code of ["bad_request", "moved", "limit", "full", "comment_changed", "agent", "no_store", "old_store", "new_store", "protocol", "unknown_command"]) {
    const talk = fakeTalk();
    const h = host(talk, code);
    assert.deepEqual(await place(h.ask, { url: URL, gid: GID, text: "はい", mine: talk.mine() }), { error: code });
    assert.equal(h.calls.length, 1, code);
  }
  // an error that is no code is as one not known
  const calls = [];
  const odd = async () => {
    calls.push(1);
    throw { code: 5 };
  };
  assert.deepEqual(await place(odd, {}), { unknown: true });
  assert.equal(calls.length, 2);
});

test("before it is sent, the draft has what it is sent with; written, the draft goes", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const talk = fakeTalk();
  const seen = [];
  const send = sender(chrome, async (args) => {
    seen.push(structuredClone(browser.session.data[`draft:${GID}`]));
    talk.add(args);
  });
  assert.deepEqual(await send({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { ok: true });
  assert.deepEqual(seen, [{ text: "はい", at: now, mine: { count: 0, last: "" } }]);
  assert.deepEqual(browser.session.data, {});
  assert.deepEqual(talk.comments.map((c) => c.text), ["はい"]);
});

test("the draft cannot be kept (the storage fails, or it is hidden): nothing is sent", async () => {
  for (const spoil of [(b) => (b.session.fail.set = true), (b) => (b.local.data.hidden = true)]) {
    const browser = fakeBrowser();
    spoil(browser);
    const calls = [];
    const send = sender(browser.open(), async (args) => void calls.push(args));
    assert.deepEqual(await send({ url: URL, gid: GID, text: "はい", mine: { count: 0, last: "" } }), { error: "unsaved" });
    assert.deepEqual(calls, []);
  }
});

test("sent, not known, and pressed again later: it goes with what the first went with, and is one comment", async () => {
  // whether asagao had written the first (lost) or not (timeout)
  for (const first of ["lost", "timeout"]) {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const talk = fakeTalk();
    const h = host(talk, "timeout", "timeout");
    const before = talk.mine();
    const late = host(talk, first); // the first attempt reaches asagao only now, after both were given up
    assert.deepEqual(await sender(chrome, h.ask)({ url: URL, gid: GID, text: "はい", mine: before }), { unknown: true });
    assert.deepEqual(browser.session.data[`draft:${GID}`].mine, before, "kept with what it was sent with");
    await late.ask({ url: URL, gid: GID, text: "はい", mine: before }).catch(() => {});
    const count = talk.comments.length;
    // the frame is another by now, and the page gives a newer mine: the draft's is used
    const again = host(talk);
    assert.deepEqual(await sender(chrome, again.ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { ok: true });
    assert.deepEqual(again.calls[0].mine, before);
    assert.equal(talk.comments.length, first === "lost" ? count : count + 1, first);
    assert.equal(talk.comments.filter((c) => c.text === "はい").length, 1, first);
    assert.deepEqual(browser.session.data, {});
  }
});

test("the text was changed after one that is not known: asagao says the conversation changed, and the next goes anew", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const talk = fakeTalk();
  const before = talk.mine();
  // written, but neither answer says so
  assert.deepEqual(await sender(chrome, host(talk, "lost", "busy").ask)({ url: URL, gid: GID, text: "はい", mine: before }), { unknown: true });
  assert.equal(talk.comments.length, 1);
  const h = host(talk);
  const send = sender(chrome, h.ask);
  assert.deepEqual(await send({ url: URL, gid: GID, text: "はい、どうぞ", mine: before }), { error: "comment_changed" });
  assert.deepEqual(h.calls[0].mine, before, "still with what the first went with");
  assert.equal(talk.comments.length, 1, "not written by itself");
  // the user saw the conversation, and presses again
  assert.deepEqual(await send({ url: URL, gid: GID, text: "はい、どうぞ", mine: talk.mine() }), { ok: true });
  assert.deepEqual(talk.comments.map((c) => c.text), ["はい", "はい、どうぞ"]);
});

test("surely not written: the draft stays, without what it was sent with", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const talk = fakeTalk();
  const old = { count: 1, last: "desk:00000000000000aa" };
  const h = host(talk, "comment_changed");
  assert.deepEqual(await sender(chrome, h.ask)({ url: URL, gid: GID, text: "はい", mine: old }), { error: "comment_changed" });
  assert.deepEqual(browser.session.data[`draft:${GID}`], { text: "はい", at: now });
  // the next goes with what the conversation is then
  assert.deepEqual(await sender(chrome, h.ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { ok: true });
  assert.deepEqual(h.calls[1].mine, { count: 0, last: "" });
});

test("two of the same task at a time are one; another text meanwhile is not sent", async () => {
  const chrome = fakeBrowser().open();
  const talk = fakeTalk();
  let release;
  const calls = [];
  const send = sender(chrome, async (args) => {
    calls.push(args);
    await new Promise((resolve) => (release = resolve));
    talk.add(args);
  });
  const what = { url: URL, gid: GID, text: "はい", mine: talk.mine() };
  const one = send(what);
  const two = send({ ...what });
  const other = await send({ ...what, text: "いいえ" });
  assert.deepEqual(other, { error: "busy" });
  for (let i = 0; i < 10 && !release; i++) await new Promise((resolve) => setImmediate(resolve));
  release();
  assert.deepEqual([await one, await two], [{ ok: true }, { ok: true }]);
  assert.equal(calls.length, 1);
  assert.equal(talk.comments.length, 1);
});

test("the box stays where it is while what is around it is made anew", () => {
  const document = panelDocument();
  const el = (tag, slot = false) => {
    const e = document.createElement(tag);
    if (slot) e.dataset.slot = "";
    return e;
  };
  const parent = el("main");
  const box = el("div");
  const first = [el("p"), el("div", true), el("ul")];
  keepIn(parent, box, first);
  assert.deepEqual(parent.childNodes, [first[0], box, first[2]]);
  // made anew around it: it is not taken out and put back
  let moved = 0;
  const remove = box.remove.bind(box);
  box.remove = () => {
    moved++;
    remove();
  };
  const second = [el("h2"), el("p"), el("div", true)];
  keepIn(parent, box, second);
  assert.deepEqual(parent.childNodes, [second[0], second[1], box]);
  assert.equal(moved, 0);
  // no place left for it: it goes
  const third = [el("p")];
  keepIn(parent, box, third);
  assert.deepEqual(parent.childNodes, third);
  assert.equal(box.parentNode, null);
});

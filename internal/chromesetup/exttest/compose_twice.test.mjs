// No second comment of one text (compose.js; Issue #436, design-write.md 2 and 4): a box
// elsewhere that still shows what was written, what an answer from before the host looked
// tells of an older message, and a draft that went while its text was on the way.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { drafts, makeComposer, place, sender } from "../extension/compose.js";
import { makeViews } from "../extension/views.js";
import { fakeBrowser, fakeTalk, panelDocument, settled } from "./fakes.mjs";

const GID = "1200000000000001";
const OTHER = "1200000000000002";
const URL = "https://app.asana.com/0/0/1200000000000001/f";
const DRAFT = `draft:${GID}`;
const now = Date.parse("2026-12-24T09:00:00Z");

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now });
});

const calm = async () => {
  for (let i = 0; i < 14; i++) await settled();
};
const failing = (code) => Object.assign(new Error(code), { code });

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

// box is a composer of one more page of browser, over the real views, sending to ask.
function box(browser, ask, extra = {}) {
  const chrome = browser.open();
  const views = makeViews(panelDocument(), { t: (name) => name, lang: "ja", act: {} });
  const ui = views.composer();
  const send = sender(chrome, ask);
  const composer = makeComposer(ui, { t: (name) => name, kept: drafts(chrome), send: (what) => send({ url: URL, ...what }), ...extra });
  const type = async (text) => {
    ui.text.value = text;
    ui.text.fire("input");
    mock.timers.tick(300);
    await calm();
  };
  return { chrome, ui, composer, type };
}

// M1: the frame was made anew while its message was on the way, and the same text is in
// the box of the panel too. Written from one, the other lets it go.
test("written from one place: another box that shows the same text is emptied and closed, and writes no second", async () => {
  const browser = fakeBrowser();
  const talk = fakeTalk();
  const h = host(talk);
  let read = 0;
  const one = box(browser, h.ask);
  const two = box(browser, h.ask, { changed: () => read++ });
  for (const b of [one, two]) b.composer.show({ gid: GID, name: "一つ目", mine: talk.mine() });
  one.ui.open.fire("click");
  await one.type("はい");
  two.composer.show(null);
  two.composer.show({ gid: GID, name: "一つ目", mine: talk.mine() }); // (it comes back with the draft)
  await calm();
  assert.equal(two.ui.text.value, "はい");
  one.ui.put.fire("click");
  await calm();
  assert.equal(talk.comments.length, 1);
  assert.equal(two.ui.text.value, "");
  assert.equal(two.ui.box.hidden, true);
  assert.equal(read, 1, "the conversation is read again there");
  assert.deepEqual(browser.session.data, {});
  two.ui.put.fire("click");
  two.ui.text.fire("keydown", { key: "Enter", ctrlKey: true });
  await calm();
  assert.equal(h.calls.length, 1);
});

test("written from one place: a box with another text, of another task, or sending keeps what it has", async () => {
  const browser = fakeBrowser();
  const talk = fakeTalk();
  const mine = talk.mine();
  const other = box(browser, async () => {});
  other.composer.show({ gid: GID, name: "一つ目", mine });
  other.ui.open.fire("click");
  await other.type("はい、ただし来週から");
  const far = box(browser, async () => {});
  far.composer.show({ gid: OTHER, name: "二つ目", mine });
  far.ui.open.fire("click");
  await far.type("はい");
  let release;
  const busy = box(browser, () => new Promise((resolve) => (release = resolve)));
  busy.composer.show({ gid: GID, name: "一つ目", mine });
  busy.ui.open.fire("click");
  busy.ui.text.value = "はい";
  busy.ui.text.fire("input");
  busy.ui.put.fire("click");
  await calm();
  await drafts(browser.open()).written(GID, "はい");
  await calm();
  assert.equal(other.ui.text.value, "はい、ただし来週から");
  assert.equal(far.ui.text.value, "はい");
  assert.equal(busy.ui.text.value, "はい");
  for (const b of [other, far, busy]) assert.equal(b.ui.box.hidden, false);
  release();
});

// A draft that only goes (the oldest of more than five, the hour) is not one that was
// written: what is seen stays.
test("a draft that is only taken away closes no box; one that was written reads as none", async () => {
  const browser = fakeBrowser();
  const b = box(browser, async () => {});
  b.composer.show({ gid: GID, name: "一つ目", mine: { count: 0, last: "" } });
  b.ui.open.fire("click");
  await b.type("はい");
  assert.equal(browser.session.data[DRAFT].text, "はい");
  await drafts(b.chrome).remove(GID);
  await calm();
  assert.equal(b.ui.text.value, "はい");
  assert.equal(b.ui.box.hidden, false);
  // the mark, were it left behind, is no draft
  await b.chrome.storage.session.set({ [DRAFT]: { text: "はい", at: now, sent: true } });
  assert.equal(await drafts(b.chrome).read(GID), null);
});

// M2: the second try tells that the first was not written only when the host compared.
test("not known, and the second try ends before asagao looked: it is still not known", async () => {
  for (const code of ["no_store", "old_store", "new_store", "not_found", "bad_request", "agent", "bad_config", "protocol", "unknown_command"]) {
    const talk = fakeTalk();
    const h = host(talk, "lost", code);
    assert.deepEqual(await place(h.ask, { url: URL, gid: GID, text: "はい", mine: talk.mine() }), { unknown: true }, code);
  }
  for (const code of ["comment_changed", "limit", "full"]) {
    const talk = fakeTalk();
    const h = host(talk, "timeout", code);
    assert.deepEqual(await place(h.ask, { url: URL, gid: GID, text: "はい", mine: talk.mine() }), { error: code }, code);
  }
});

test("not known, then refused before asagao looked: the next still goes with what the first went with, and is one comment", async () => {
  for (const code of ["moved", "old_store", "no_store", "not_found"]) {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const talk = fakeTalk();
    const before = talk.mine();
    // written, but neither answer says so
    assert.deepEqual(await sender(chrome, host(talk, "lost", "busy").ask)({ url: URL, gid: GID, text: "はい", mine: before }), { unknown: true });
    assert.deepEqual(await sender(chrome, host(talk, code).ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { error: code });
    assert.deepEqual(browser.session.data[DRAFT].mine, before, code);
    const h = host(talk);
    assert.deepEqual(await sender(chrome, h.ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { ok: true });
    assert.deepEqual(h.calls[0].mine, before, code);
    assert.equal(talk.comments.length, 1, code);
  }
});

test("refused after asagao looked, or with none in doubt: the draft stays without what it was sent with", async () => {
  // one in doubt, and asagao looked: it was not written
  for (const code of ["comment_changed", "limit", "full"]) {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const talk = fakeTalk();
    assert.deepEqual(await sender(chrome, host(talk, "timeout", "busy").ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { unknown: true });
    assert.deepEqual(await sender(chrome, host(talk, code).ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { error: code });
    assert.deepEqual(browser.session.data[DRAFT], { text: "はい", at: now }, code);
  }
  // none in doubt: whatever refused it, nothing was written
  for (const code of ["moved", "old_store", "limit"]) {
    const browser = fakeBrowser();
    const talk = fakeTalk();
    assert.deepEqual(await sender(browser.open(), host(talk, code).ask)({ url: URL, gid: GID, text: "はい", mine: talk.mine() }), { error: code });
    assert.deepEqual(browser.session.data[DRAFT], { text: "はい", at: now }, code);
  }
});

// held is a sender whose first message waits for end(how) to say how it ends; the second
// try, when there is one, ends with then.
function held(chrome, talk, then) {
  let release;
  let first;
  const send = sender(chrome, async (args) => {
    const how = first === undefined ? (first = await new Promise((resolve) => (release = resolve))) : (then ?? first);
    if (how === "ok" || how === "lost") talk.add(args);
    if (how === "lost") throw failing("timeout");
    if (how !== "ok") throw failing(how);
  });
  return { send, end: async (how) => (await calm(), release(how)) };
}

// M3: what was written on while the older text was on its way keeps its text; only what it
// is sent with is seen to.
test("written on while the older text is on its way: the newer text stays, with mine only while the older is in doubt", async () => {
  const cases = [
    { first: "ok", mine: false },
    { first: "limit", mine: false },
    { first: "comment_changed", mine: false },
    { first: "moved", mine: false }, // (none was in doubt before)
    { first: "lost", then: "busy", mine: true },
    { first: "lost", then: "old_store", mine: true },
  ];
  for (const c of cases) {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const talk = fakeTalk();
    const before = talk.mine();
    const { send, end } = held(chrome, talk, c.then);
    const result = send({ url: URL, gid: GID, text: "はい", mine: before });
    await calm();
    assert.equal(await drafts(chrome).save(GID, "はい、ただし来週から"), true);
    await end(c.first);
    await result;
    const d = browser.session.data[DRAFT];
    assert.equal(d?.text, "はい、ただし来週から", JSON.stringify(c));
    assert.deepEqual(d.mine, c.mine ? before : undefined, JSON.stringify(c));
  }
});

test("written on while the older text is on its way, and the older was written: the newer does not go by itself", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const talk = fakeTalk();
  const before = talk.mine();
  const { send, end } = held(chrome, talk, "busy");
  const result = send({ url: URL, gid: GID, text: "はい", mine: before });
  await calm();
  await drafts(chrome).save(GID, "はい、ただし来週から");
  await end("lost");
  assert.deepEqual(await result, { unknown: true });
  const h = host(talk);
  const next = sender(chrome, h.ask);
  assert.deepEqual(await next({ url: URL, gid: GID, text: "はい、ただし来週から", mine: before }), { error: "comment_changed" });
  assert.equal(talk.comments.length, 1);
  assert.equal(browser.session.data[DRAFT].text, "はい、ただし来週から");
});

// The frame was made anew while "はい" was on its way: the new frame and the panel both came
// back with it, and it was written on in the frame only. The panel still shows the older text.
test("written on in one box while the older text is on its way: another box that still shows the older lets it go", async () => {
  const browser = fakeBrowser();
  const talk = fakeTalk();
  const before = talk.mine();
  const { send, end } = held(browser.open(), talk);
  const h = host(talk);
  const frame = box(browser, h.ask);
  const panel = box(browser, h.ask);
  const result = send({ url: URL, gid: GID, text: "はい", mine: before });
  await calm();
  for (const b of [frame, panel]) b.composer.show({ gid: GID, name: "一つ目", mine: before });
  await calm();
  assert.deepEqual([frame.ui.text.value, panel.ui.text.value], ["はい", "はい"]);
  await frame.type("はい、ただし来週から");
  await end("ok");
  assert.deepEqual(await result, { ok: true });
  await calm();
  assert.equal(panel.ui.text.value, "");
  assert.equal(panel.ui.box.hidden, true);
  assert.equal(frame.ui.text.value, "はい、ただし来週から");
  assert.equal(frame.ui.box.hidden, false);
  assert.equal(browser.session.data[DRAFT].text, "はい、ただし来週から");
  assert.equal(browser.session.data[DRAFT].mine, undefined);
  panel.composer.show({ gid: GID, name: "一つ目", mine: talk.mine() }); // (the conversation was read again)
  panel.ui.put.fire("click");
  await calm();
  assert.deepEqual(talk.comments.map((c) => c.text), ["はい"]);
});

// The draft lost what it went with while the text was on the way (taken away and typed
// again in a frame made anew): in doubt, it has it again.
test("the draft lost what it went with while the text was on the way, and it is not known whether it was written: it has it again", async () => {
  for (const again of ["はい", "はい、どうぞ"]) {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const talk = fakeTalk();
    const before = talk.mine();
    const { send, end } = held(chrome, talk, "busy");
    const result = send({ url: URL, gid: GID, text: "はい", mine: before });
    await calm();
    await drafts(chrome).remove(GID);
    await drafts(chrome).save(GID, again);
    await end("lost");
    assert.deepEqual(await result, { unknown: true });
    assert.deepEqual(browser.session.data[DRAFT], { text: again, at: now, mine: before });
    // pressed again, with what the conversation is by then: no second of the same text
    const h = host(talk);
    const next = await sender(chrome, h.ask)({ url: URL, gid: GID, text: again, mine: talk.mine() });
    assert.deepEqual(next, again === "はい" ? { ok: true } : { error: "comment_changed" });
    assert.equal(talk.comments.length, 1, again);
  }
});

test("the draft went while its text was on the way, and it is not known whether it was written: it is back with what it was sent with", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const talk = fakeTalk();
  const before = talk.mine();
  const { send, end } = held(chrome, talk, "busy");
  const result = send({ url: URL, gid: GID, text: "はい", mine: before });
  await calm();
  await drafts(chrome).remove(GID);
  await end("lost");
  assert.deepEqual(await result, { unknown: true });
  assert.deepEqual(browser.session.data[DRAFT], { text: "はい", at: now, mine: before });
});

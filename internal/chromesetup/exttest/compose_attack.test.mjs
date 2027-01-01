// compose.js pushed at (Issue #436, design-write.md 1, 2 and 4): the text over every code
// point, a draft written on while an older text is still on its way, and the box when what
// it shows goes while it sends.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { clean, drafts, makeComposer, sender } from "../extension/compose.js";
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

// The host refuses a text with what internal/termsafe drops, or leaves it out when it has no
// width: what clean leaves is exactly the rest, whatever is pasted.
test("clean takes out exactly what the host does not write, over every code point", () => {
  const refused = (c) =>
    c !== 0x09 && c !== 0x0a && (c < 0x20 || (c >= 0x7f && c <= 0x9f) || c === 0x200b || (c >= 0x2028 && c <= 0x202e) || (c >= 0x2060 && c <= 0x2064) || c === 0xfeff || (c >= 0x2066 && c <= 0x2069) || (c >= 0xe0000 && c <= 0xe007f));
  const wrong = [];
  for (let c = 0; c <= 0x10ffff; c++) {
    if (c === 0x0d || (c >= 0xd800 && c <= 0xdfff)) continue; // (a line end; half a character)
    const s = String.fromCodePoint(c);
    if (clean(s) !== (refused(c) ? "" : s)) wrong.push(c.toString(16));
  }
  assert.deepEqual(wrong, []);
});

// held is a sender whose first message waits for how() to say how it ends.
function held(chrome, talk) {
  let release;
  let how;
  const send = sender(chrome, async (args) => {
    how ??= await new Promise((resolve) => (release = resolve)); // (a second try ends as the first)
    if (how !== "ok") throw failing(how);
    talk.add(args);
  });
  return { send, end: async (how) => (await calm(), release(how)) };
}

// The frame went while its message was on the way; the one that came back has the text, and
// the user wrote on in it. What became of the older message is not to take what was written
// since (design-write.md 4: a text being written is not lost).
for (const how of ["ok", "limit"]) {
  test(`written on while the older text is on its way (${how}): the draft keeps the newer text`, async () => {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const talk = fakeTalk();
    const { send, end } = held(chrome, talk);
    const result = send({ url: URL, gid: GID, text: "はい", mine: talk.mine() });
    await calm();
    assert.equal(await drafts(chrome).save(GID, "はい、ただし来週から"), true);
    await end(how);
    await result;
    assert.equal(browser.session.data[DRAFT]?.text, "はい、ただし来週から");
  });
}

// box is a composer over the real views, sending with send.
function box(send, extra = {}) {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const document = panelDocument();
  const views = makeViews(document, { t: (name) => name, lang: "ja", act: {} });
  const ui = views.composer();
  const composer = makeComposer(ui, { t: (name) => name, kept: drafts(chrome), send, ...extra });
  const type = async (text) => {
    ui.text.value = text;
    ui.text.fire("input");
    await calm();
  };
  return { browser, ui, composer, type };
}

test("another task is shown while it sends: the old answer changes nothing there", async () => {
  for (const answer of [{ ok: true }, { error: "limit" }]) {
    let release;
    let changed = 0;
    const b = box(() => new Promise((resolve) => (release = resolve)), { changed: () => changed++ });
    b.composer.show({ gid: GID, name: "一つ目", mine: { count: 0, last: "" } });
    b.ui.open.fire("click");
    await b.type("一つ目への返事");
    b.ui.put.fire("click");
    await calm();
    b.composer.show({ gid: OTHER, name: "二つ目", mine: { count: 0, last: "" } });
    b.ui.open.fire("click");
    await b.type("二つ目への返事");
    release(answer);
    await calm();
    assert.equal(b.ui.text.value, "二つ目への返事");
    assert.equal(b.ui.box.hidden, false);
    assert.equal(b.ui.note.hidden, true);
    assert.equal(b.ui.put.disabled, false);
    assert.equal(changed, 0);
  }
});

test("shown none while it sends: nothing is thrown, and the box of none sends nothing", async () => {
  const sent = [];
  const b = box(async (what) => (sent.push(what), { ok: true }));
  b.composer.show({ gid: GID, name: "一つ目", mine: { count: 0, last: "" } });
  b.ui.open.fire("click");
  await b.type("はい");
  b.ui.put.fire("click");
  b.composer.show(null); // (before the save in hand is over)
  await calm();
  b.ui.put.fire("click");
  b.ui.text.fire("keydown", { key: "Enter", ctrlKey: true });
  await calm();
  assert.ok(sent.every((w) => w.gid === GID), JSON.stringify(sent));
  assert.equal(b.ui.node.hidden, true);
});

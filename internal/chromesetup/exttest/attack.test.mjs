// Attacks on the extension's skeleton (Issue #367): cut off, late, broken and odd answers.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { HostError, connect, once } from "../extension/host.js";
import { connection } from "../extension/lib.js";
import { start } from "../extension/pages.js";
import { event, fakeBrowser, fakeChrome, fakeDocument, settled } from "./fakes.mjs";

const file = (name) => readFileSync(new URL(`../extension/${name}`, import.meta.url), "utf8");
const is = (code) => (e) => e instanceof HostError && e.code === code;

test("an answer that is no answer fails what waits for it, never resolves it", async () => {
  for (const data of [{}, { ok: true }, { ok: 1, v: 1 }, { ok: true, v: "1" }, { ok: false, v: 1, error: null }, { ok: false, v: 1, error: "busy" }]) {
    const chrome = fakeChrome();
    const asked = connect(chrome, { lang: "ja" }).send("hello");
    chrome.ports[0].onMessage.fire({ id: 1, ...data });
    await assert.rejects(asked, is("bad_answer"), JSON.stringify(data));
  }
});

test("a message with no id that can be read fails all that wait", async () => {
  for (const answer of [null, undefined, 5, "text", [], {}, { id: "1" }, { id: 1.5 }, { id: -1 }]) {
    const chrome = fakeChrome();
    const c = connect(chrome, { lang: "ja" });
    const all = [c.send("hello"), c.send("poll")];
    chrome.ports[0].onMessage.fire(answer);
    for (const p of all) await assert.rejects(p, is("bad_answer"), String(JSON.stringify(answer)));
  }
});

test("answers after close or after the end are dropped", async () => {
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "ja" });
  const asked = c.send("hello");
  c.close();
  chrome.ports[0].onMessage.fire({ v: 1, id: 1, ok: true, data: "late" });
  await assert.rejects(asked, is("unreachable"));
  c.close();
});

test("postMessage that throws", async () => {
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "ja" });
  chrome.ports[0].disconnected = true; // gone, and onDisconnect not yet fired
  await assert.rejects(c.send("hello"), is("unreachable"));
});

test("once: a late answer after the time is up changes nothing", async () => {
  let answer;
  const chrome = fakeChrome({ native: () => new Promise((resolve) => (answer = resolve)) });
  await assert.rejects(once(chrome, { lang: "en", timeout: 5 }, "poll"), is("timeout"));
  answer({ v: 1, id: 1, ok: true, data: 1 });
  await settled();
});

test("versions that differ", () => {
  const of = (supported) => connection({ error: { code: "protocol", supported, known: 1 } });
  assert.equal(of(2).state, "old_extension");
  for (const older of [0, 1, undefined, NaN]) assert.equal(of(older).state, "old_asagao", String(older));
});

const page = () => fakeDocument(["status", "again", "reload"]);
const state = (document) => document.getElementById("status").dataset.state;

test("asagao cannot be started: the page says so, and asking again works once it can", async () => {
  const chrome = fakeChrome();
  const document = page();
  start(document, chrome);
  await settled();
  chrome.ports[0].die(); // as Chrome does when there is no setting
  await settled();
  assert.equal(state(document), "unreachable");
  document.getElementById("again").click();
  await settled();
  chrome.ports[1].onMessage.fire({ v: 1, id: 1, ok: true, data: { version: "1", extension: "x" } });
  await settled();
  assert.equal(state(document), "connected");
});

test("an old port that ends after it was asked again says nothing", async () => {
  const chrome = fakeChrome();
  const document = page();
  start(document, chrome);
  await settled();
  document.getElementById("again").click();
  await settled();
  chrome.ports[1].onMessage.fire({ v: 1, id: 1, ok: true, data: { version: "1", extension: "x" } });
  await settled();
  chrome.ports[0].onDisconnect.fire(chrome.ports[0]);
  chrome.ports[0].onMessage.fire({ v: 1, id: 1, ok: false, error: { code: "old_store" } });
  await settled();
  assert.equal(state(document), "connected");
});

test("what asagao said before it ended by itself stays", async () => {
  for (const [code, want] of [["new_store", "old_asagao"], ["too_large", "failed"]]) {
    const chrome = fakeChrome();
    const document = page();
    start(document, chrome);
    await settled();
    chrome.ports[0].onMessage.fire({ v: 1, id: 1, ok: false, error: { code } });
    await settled();
    chrome.ports[0].die();
    await settled();
    assert.equal(state(document), want, code);
  }
  // the answer and the end at once: it is not connected
  const chrome = fakeChrome();
  const document = page();
  start(document, chrome);
  await settled();
  chrome.ports[0].onMessage.fire({ v: 1, id: 1, ok: true, data: { version: "1", extension: "x" } });
  chrome.ports[0].die();
  await settled();
  assert.equal(state(document), "unreachable");
});

test("every page has the elements its script looks for", () => {
  for (const [name, script, ids] of [
    ["panel.html", "panel.js", ["hide", "status", "notice", "main", "foot"]],
    ["setup.html", "pages.js", ["status", "again", "reload"]],
  ]) {
    const html = file(name);
    assert.ok(html.includes(`<script type="module" src="${script}">`), name);
    for (const id of ids) assert.ok(html.includes(`id="${id}"`), `${name} ${id}`);
    assert.doesNotMatch(html, /<script(?![^>]*src=)|\son\w+=|style=/, `${name}: what the CSP stops`);
  }
});

test("the service worker sets everything as it is read, and opens setup.html only when added", async () => {
  const did = [];
  const note = (name) => async (x) => void did.push([name, x]);
  const chrome = fakeBrowser().open();
  Object.assign(chrome.runtime, { onInstalled: event(), getURL: (p) => `chrome-extension://x/${p}` });
  chrome.tabs.create = note("open");
  chrome.sidePanel = { setPanelBehavior: note("behavior") };
  chrome.action = { setBadgeText: () => Promise.reject(new Error("fails")), setTitle: note("title") };
  chrome.alarms = { clearAll: note("alarms") };
  chrome.storage.session.data.turn = { replies: 1 };
  globalThis.chrome = chrome;
  try {
    await import("../extension/sw.js");
    assert.deepEqual(did.splice(0), [["behavior", { openPanelOnActionClick: true }]]);
    for (const reason of ["update", "chrome_update", "shared_module_update"]) chrome.runtime.onInstalled.fire({ reason });
    assert.deepEqual(did, []);
    chrome.runtime.onInstalled.fire({ reason: "install" });
    assert.deepEqual(did.splice(0), [["open", { url: "chrome-extension://x/setup.html" }]]);

    // which files it runs
    const answers = [];
    for (const m of [{ type: "build" }, { type: "hide" }, null, "build"]) chrome.runtime.onMessage.fire(m, {}, (a) => answers.push(a));
    assert.deepEqual(answers, ["dev"]);
    await settled();
    did.length = 0;

    // hidden, by the storage and by a panel that could not write it: all is cleared, even
    // when one of them fails
    const cleared = [["title", { title: "actionTitle" }], ["alarms", undefined]];
    await chrome.storage.local.set({ hidden: true });
    await settled();
    assert.deepEqual(did.splice(0), cleared);
    assert.deepEqual(chrome.storage.session.data, {});
    chrome.runtime.onMessage.fire({ type: "hide", unsaved: true }, {}, () => {});
    await settled();
    assert.deepEqual(did.splice(0), cleared);
    await chrome.storage.local.set({ hidden: false });
    await settled();
    assert.deepEqual(did, []);
    assert.equal(chrome.ports.length, 0);
  } finally {
    delete globalThis.chrome;
  }
});

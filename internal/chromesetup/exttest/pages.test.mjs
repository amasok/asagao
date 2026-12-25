import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { connection, language } from "../extension/lib.js";
import { start } from "../extension/pages.js";
import { fakeBrowser, fakeChrome, fakeDocument, settled } from "./fakes.mjs";

const file = (name) => readFileSync(new URL(`../extension/${name}`, import.meta.url), "utf8");
const texts = (lang) => JSON.parse(file(`_locales/${lang}/messages.json`));

test("the language is one of the two", () => {
  for (const [ui, want] of [["ja", "ja"], ["ja-JP", "ja"], ["en-US", "en"], ["fr", "en"], ["jav", "en"], ["", "en"]]) {
    assert.equal(language(ui), want, ui);
  }
});

test("how the extension stands with asagao", () => {
  const of = (code, supported) => connection({ error: { code, supported, known: 1 } });
  assert.deepEqual(of("protocol", 2), { state: "old_extension", message: "oldExtension", reload: true });
  assert.equal(of("protocol", 0).state, "old_asagao");
  assert.equal(of("new_store").state, "old_asagao");
  for (const c of ["no_store", "old_store", "bad_config", "unreachable"]) assert.equal(of(c).state, c);
  for (const c of ["busy", "internal", "timeout", "bad_answer", "anything"]) assert.equal(of(c).state, "failed");

  const hello = { version: "1.2.3", extension: "abc" };
  assert.equal(connection({ hello, build: "abc" }).reload, undefined);
  assert.equal(connection({ hello, build: "dev" }).reload, undefined);
  assert.equal(connection({ hello, build: "old" }).reload, true);
  assert.equal(connection({ hello: { version: "1" }, build: "old" }).reload, undefined);
});

test("both languages have every text the files name, with the same placeholders", () => {
  const ja = texts("ja");
  const en = texts("en");
  assert.deepEqual(Object.keys(ja), Object.keys(en));
  for (const k of Object.keys(ja)) {
    assert.ok(ja[k].message && en[k].message, k);
    assert.deepEqual(ja[k].placeholders, en[k].placeholders, k);
  }
  const named = [
    ...["panel.html", "setup.html", "options.html"].flatMap((f) => [...file(f).matchAll(/data-msg="(\w+)"/g)]),
    ...file("manifest.json").matchAll(/__MSG_(\w+)__/g),
    ...["lib.js", "views.js", "panel.js", "pages.js", "inline.js", "inline-page.js", "compose.js"].flatMap((f) => [
      ...file(f).matchAll(/"(compose[A-Z]\w+)"/g),
      ...file(f).matchAll(/\b(?:message|title|text|more|label|done): "(\w+)"/g),
      ...file(f).matchAll(/\bt\("(\w+)"/g),
      ...file(f).matchAll(/"(fetching|fetchTask)"/g),
      ...file(f).matchAll(/getMessage\("(\w+)"/g),
      ...file(f).matchAll(/"(copied|copyFailed|nothingProject|nothingTask)"/g),
    ]),
    ...file("sw.js").matchAll(/getMessage\("(\w+)"/g),
  ].map((m) => m[1]);
  assert.ok(named.length > 15);
  assert.deepEqual([...new Set(named)].filter((k) => !(k in ja)), []);
  assert.deepEqual(Object.keys(ja).filter((k) => !named.includes(k)), []);
});

const page = () => fakeDocument(["status", "again", "reload"]);

test("the page says it is connected, then that asagao ended, and asks again", async () => {
  const chrome = fakeChrome();
  const document = page();
  const status = document.getElementById("status");
  start(document, chrome);
  await settled();
  assert.equal(document.documentElement.lang, "ja");
  chrome.ports[0].onMessage.fire({ v: 3, id: 1, ok: true, data: { version: "1.2.3", extension: "x" } });
  await settled();
  assert.equal(status.dataset.state, "connected");
  assert.equal(status.textContent, "connected 1.2.3");
  assert.equal(document.getElementById("reload").hidden, true);

  chrome.ports[0].die();
  assert.equal(status.dataset.state, "unreachable");
  document.getElementById("again").click();
  await settled();
  chrome.ports[1].onMessage.fire({ v: 3, id: 1, ok: false, error: { code: "protocol", supported: 4 } });
  await settled();
  assert.equal(status.dataset.state, "old_extension");
  document.getElementById("reload").click();
  assert.equal(chrome.reloads, 1);
});

test("an earlier asking says nothing once it was asked again", async () => {
  const chrome = fakeChrome();
  const document = page();
  start(document, chrome);
  await settled();
  document.getElementById("again").click();
  assert.ok(chrome.ports[0].disconnected);
  await settled();
  assert.notEqual(document.getElementById("status").dataset.state, "unreachable");
  chrome.ports[1].onMessage.fire({ v: 3, id: 1, ok: true, data: { version: "2", extension: "x" } });
  await settled();
  assert.equal(document.getElementById("status").dataset.state, "connected");
});

test("while it is hidden the first page does not ask asagao, and says so", async () => {
  for (const how of ["before", "after", "unread"]) {
    const browser = fakeBrowser();
    const chrome = browser.open();
    const document = page();
    if (how === "before") browser.local.data.hidden = true;
    if (how === "unread") browser.local.fail.get = true;
    start(document, chrome);
    await settled();
    if (how === "after") {
      await chrome.storage.local.set({ hidden: true });
      assert.ok(chrome.ports[0].disconnected);
    } else {
      assert.equal(chrome.ports.length, 0, how);
    }
    const asked = chrome.ports.length;
    document.getElementById("again").click();
    await settled();
    assert.equal(chrome.ports.length, asked, how);
    assert.equal(document.getElementById("status").dataset.state, "hidden", how);
    if (how === "unread") continue;
    await chrome.storage.local.set({ hidden: false });
    await settled();
    assert.equal(chrome.ports.length, asked + 1, how);
  }
});

test("told of a hiding that could not be written, the first page does not ask when pressed", async () => {
  const browser = fakeBrowser();
  const chrome = browser.open();
  const document = page();
  start(document, chrome);
  await settled();
  await browser.open().runtime.sendMessage({ type: "hide", unsaved: true });
  assert.ok(chrome.ports[0].disconnected);
  document.getElementById("again").click();
  await settled();
  assert.equal(chrome.ports.length, 1);
  assert.equal(document.getElementById("status").dataset.state, "hidden");
});

// ---- setup.html and options.html

test("setup.html opens Asana and the settings", async () => {
  const chrome = fakeChrome();
  const opened = [];
  chrome.tabs.create = async ({ url }) => opened.push(url);
  chrome.runtime.openOptionsPage = async () => opened.push("options");
  const document = fakeDocument(["status", "again", "reload", "settings", "asana"]);
  start(document, chrome);
  document.getElementById("asana").click();
  document.getElementById("settings").click();
  assert.deepEqual(opened, ["https://app.asana.com/", "options"]);
});

const optionsPage = async (browser = fakeBrowser(), shortcut = "⌃⇧A") => {
  const chrome = browser.open();
  chrome.commands = { getAll: async () => [{ name: "_execute_action", shortcut }] };
  const opened = [];
  chrome.tabs.create = async ({ url }) => opened.push(url);
  const document = fakeDocument(["status", "again", "reload", "badge", "inlineTask", "inlineEmpty", "inlineProject", "inlineSide", "inlineMarks", "unsaved", "key", "change"]);
  const by = (id) => document.getElementById(id);
  by("unsaved").hidden = true;
  start(document, chrome);
  await settled();
  return { browser, by, opened, async tick(checked) {
    by("badge").checked = checked;
    by("badge").change();
    await settled();
  } };
};

test("options.html: the number by the icon, and the keys", async () => {
  const p = await optionsPage();
  assert.equal(p.by("badge").checked, true);
  assert.equal(p.by("key").textContent, "⌃⇧A");
  await p.tick(false);
  assert.equal(p.browser.local.data.badge, false);
  const q = await optionsPage(p.browser, "");
  assert.equal(q.by("badge").checked, false);
  assert.equal(q.by("key").textContent, "optionsNoKey");
  await q.tick(true); // in one window, seen in the other
  assert.equal(p.by("badge").checked, true);
  q.by("change").click();
  assert.deepEqual(q.opened, ["chrome://extensions/shortcuts"]);

  // the frame in the detail of a task (Issue #436): on unless turned off
  assert.equal(p.by("inlineTask").checked, true);
  p.by("inlineTask").checked = false;
  p.by("inlineTask").change();
  await settled();
  assert.equal(p.browser.local.data.inlineTask, false);
  assert.equal(q.by("inlineTask").checked, false);
  assert.equal(p.browser.local.data.badge, true); // (each its own key)
  // the frames above the list of a project and in the sidebar: each its own, on unless turned off
  for (const name of ["inlineEmpty", "inlineProject", "inlineSide"]) {
    assert.deepEqual([p.by(name).checked, p.by(name).disabled], [true, false], name);
    p.by(name).checked = false;
    p.by(name).change();
    await settled();
    assert.equal(p.browser.local.data[name], false);
    assert.equal(q.by(name).checked, false, name);
  }
  assert.deepEqual(p.browser.local.data, { badge: true, inlineTask: false, inlineEmpty: false, inlineProject: false, inlineSide: false });
  assert.ok(["inlineEmpty", "inlineProject", "inlineSide"].every((id) => file("options.html").includes(`<input id="${id}" type="checkbox" checked disabled />`)));

  // the marks of the rows of a list are written into Asana's page: off unless turned on
  assert.deepEqual([p.by("inlineMarks").checked, p.by("inlineMarks").disabled, q.by("inlineMarks").checked], [false, false, false]);
  assert.ok(file("options.html").includes(`<input id="inlineMarks" type="checkbox" disabled />`));
  for (const on of [true, false]) {
    p.by("inlineMarks").checked = on;
    p.by("inlineMarks").change();
    await settled();
    assert.equal(p.browser.local.data.inlineMarks, on);
    assert.equal(q.by("inlineMarks").checked, on);
  }
  await p.browser.local.set({ inlineMarks: "yes" }); // (anything but true is off)
  await settled();
  assert.equal(p.by("inlineMarks").checked, false);
  for (const lang of ["ja", "en"]) assert.match(texts(lang).optionsInlineMarksText.message, lang === "ja" ? /Asana の側から見えます。名前と文は出しません/ : /Asana's side can see it\. No name and no text/);

  p.browser.local.fail.set = true;
  await p.tick(false);
  assert.equal(p.by("unsaved").hidden, false);
  assert.equal(p.by("badge").checked, true); // as it is
});

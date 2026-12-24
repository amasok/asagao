import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { connection, language } from "../extension/lib.js";
import { start } from "../extension/pages.js";
import { fakeChrome, fakeDocument, settled } from "./fakes.mjs";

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
    ...["panel.html", "setup.html"].flatMap((f) => [...file(f).matchAll(/data-msg="(\w+)"/g)]),
    ...file("manifest.json").matchAll(/__MSG_(\w+)__/g),
    ...file("lib.js").matchAll(/message: "(\w+)"/g),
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
  assert.equal(document.documentElement.lang, "ja");
  chrome.ports[0].onMessage.fire({ v: 1, id: 1, ok: true, data: { version: "1.2.3", extension: "x" } });
  await settled();
  assert.equal(status.dataset.state, "connected");
  assert.equal(status.textContent, "connected 1.2.3");
  assert.equal(document.getElementById("reload").hidden, true);

  chrome.ports[0].die();
  assert.equal(status.dataset.state, "unreachable");
  document.getElementById("again").click();
  chrome.ports[1].onMessage.fire({ v: 1, id: 1, ok: false, error: { code: "protocol", supported: 2 } });
  await settled();
  assert.equal(status.dataset.state, "old_extension");
  document.getElementById("reload").click();
  assert.equal(chrome.reloads, 1);
});

test("an earlier asking says nothing once it was asked again", async () => {
  const chrome = fakeChrome();
  const document = page();
  start(document, chrome);
  document.getElementById("again").click();
  assert.ok(chrome.ports[0].disconnected);
  await settled();
  assert.notEqual(document.getElementById("status").dataset.state, "unreachable");
  chrome.ports[1].onMessage.fire({ v: 1, id: 1, ok: true, data: { version: "2", extension: "x" } });
  await settled();
  assert.equal(document.getElementById("status").dataset.state, "connected");
});

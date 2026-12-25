import assert from "node:assert/strict";
import { test } from "node:test";

import { HOST, HostError, PROTOCOL, connect, once } from "../extension/host.js";
import { fakeChrome } from "./fakes.mjs";

const code = (want, supported) => (e) =>
  e instanceof HostError && e.code === want && e.supported === supported;

test("a command gets the answer with its id, in whatever order they come", async () => {
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "ja" });
  const [port] = chrome.ports;
  const hello = c.send("hello");
  const page = c.send("page", { url: "x" });
  assert.equal(port.host, HOST);
  assert.deepEqual(port.sent, [
    { v: 3, id: 1, lang: "ja", cmd: "hello" },
    { v: 3, id: 2, lang: "ja", cmd: "page", args: { url: "x" } },
  ]);
  port.onMessage.fire({ v: 3, id: 2, ok: true, data: "two" });
  port.onMessage.fire({ v: 3, id: 1, ok: true, data: "one", more: "ignored" });
  assert.equal(await hello, "one");
  assert.equal(await page, "two");
});

test("an answer nothing waits for is dropped", async () => {
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "en" });
  const [port] = chrome.ports;
  const hello = c.send("hello");
  port.onMessage.fire({ v: 3, id: 9, ok: true, data: "not mine" });
  port.onMessage.fire({ v: 3, id: 1, ok: true, data: "mine" });
  port.onMessage.fire({ v: 3, id: 1, ok: true, data: "again" });
  assert.equal(await hello, "mine");
});

test("the messages are of version 3 (2 added the argument of of page, 3 add_comment)", () => {
  assert.equal(PROTOCOL, 3);
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "ja" });
  c.send("page", { url: "x", of: "project" }).catch(() => {});
  assert.deepEqual(chrome.ports[0].sent, [{ v: 3, id: 1, lang: "ja", cmd: "page", args: { url: "x", of: "project" } }]);
  c.close();
});

test("the host's errors, and answers that are none", async () => {
  for (const [answer, want, supported] of [
    [{ v: 3, id: 1, ok: false, error: { code: "old_store" } }, "old_store"],
    [{ v: 3, id: 1, ok: false, error: { code: "protocol", supported: 4 } }, "protocol", 4],
    [{ v: 1, id: 1, ok: false, error: { code: "protocol", supported: 1 } }, "protocol", 1], // (an asagao of before)
    [{ v: 3, id: 1, ok: false, error: { code: "protocol", supported: "2" } }, "protocol"],
    [{ v: 3, id: 1, ok: false }, "bad_answer"],
    [{ v: 3, id: 1, ok: false, error: { code: 3 } }, "bad_answer"],
    [{ v: 1, id: 1, ok: true, data: {} }, "bad_answer"], // (in the version before, which the host answers only when asked in it)
    [{ v: 4, id: 1, ok: true, data: {} }, "bad_answer"],
    [{ v: 3, id: 1, ok: "true", data: {} }, "bad_answer"],
  ]) {
    const chrome = fakeChrome();
    const asked = connect(chrome, { lang: "ja" }).send("hello");
    chrome.ports[0].onMessage.fire(answer);
    await assert.rejects(asked, code(want, supported), JSON.stringify(answer));
  }
});

test("an answer with id 0, or none, is the failure of all that wait", async () => {
  for (const answer of [{ v: 3, id: 0, ok: false, error: { code: "too_large" } }, { v: 3, ok: false, error: { code: "too_large" } }]) {
    const chrome = fakeChrome();
    const c = connect(chrome, { lang: "ja" });
    const all = [c.send("hello"), c.send("poll")];
    chrome.ports[0].onMessage.fire(answer);
    for (const p of all) await assert.rejects(p, code("too_large"));
  }
});

test("asagao ends: what waits fails, onClose is called once, nothing more is sent", async () => {
  const chrome = fakeChrome();
  let closed = 0;
  const c = connect(chrome, { lang: "ja", onClose: () => closed++ });
  const asked = c.send("hello");
  chrome.ports[0].die();
  await assert.rejects(asked, code("unreachable"));
  await assert.rejects(c.send("poll"), code("unreachable"));
  c.close();
  assert.equal(closed, 1);
  assert.equal(chrome.ports[0].sent.length, 1);
});

test("close ends the port without onClose", async () => {
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "ja", onClose: () => assert.fail("called") });
  const asked = c.send("hello");
  c.close();
  await assert.rejects(asked, code("unreachable"));
  assert.ok(chrome.ports[0].disconnected);
});

test("no answer in time, then one that comes late", async () => {
  const chrome = fakeChrome();
  const c = connect(chrome, { lang: "ja", timeout: 5 });
  await assert.rejects(c.send("hello"), code("timeout"));
  chrome.ports[0].onMessage.fire({ v: 3, id: 1, ok: true, data: "late" });
  const poll = c.send("poll");
  chrome.ports[0].onMessage.fire({ v: 3, id: 2, ok: true, data: "in time" });
  assert.equal(await poll, "in time");
});

test("once: one command, its answer or its failure", async () => {
  let sent;
  const answering = (answer) => fakeChrome({ native: async (host, m) => ((sent = [host, m]), answer) });
  assert.equal(await once(answering({ v: 3, id: 1, ok: true, data: 7 }), { lang: "en" }, "poll"), 7);
  assert.deepEqual(sent, [HOST, { v: 3, id: 1, lang: "en", cmd: "poll" }]);
  await assert.rejects(once(answering(undefined), { lang: "en" }, "poll"), code("bad_answer"));
  await assert.rejects(once(answering({ v: 3, id: 1, ok: false, error: { code: "busy" } }), { lang: "en" }, "poll"), code("busy"));
  const gone = fakeChrome({ native: async () => Promise.reject(new Error("Specified native messaging host not found.")) });
  await assert.rejects(once(gone, { lang: "en" }, "poll"), code("unreachable"));
  const silent = fakeChrome({ native: () => new Promise(() => {}) });
  await assert.rejects(once(silent, { lang: "en", timeout: 5 }, "poll"), code("timeout"));
});

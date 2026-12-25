// Attacks on the button that gets one task (Issue #367, design-pull.md 10.1): late and broken
// answers, a page that cannot be read again, hiding and moving at any time.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { POLL, PULL_SLOW, PULL_TIMEOUT, REREAD, start } from "../extension/panel.js";
import { fakeBrowser, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const url = (gid) => `https://app.asana.com/0/0/${gid}/f`;
const ABSENT = "1200000000000003";
const ABSENT2 = "1200000000000004";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

async function calm() {
  for (let i = 0; i < 12; i++) await settled();
}

async function open({ browser = fakeBrowser() } = {}) {
  const p = {
    pulls: [],
    kept: new Set(),
    say: {}, // cmd → an error code, or null for no answer
    get main() {
      return document.getElementById("main").textContent;
    },
    get button() {
      return document.querySelectorAll("button").find((b) => b.className === "primary" && b.shown);
    },
    async after(ms) {
      for (let left = ms; left > 0; left -= 100) {
        mock.timers.tick(Math.min(left, 100));
        await calm();
      }
    },
    async press() {
      p.button.click();
      await calm();
    },
    async go(to) {
      chrome.tab.url = to;
      chrome.tabs.onUpdated.fire(7, { url: to });
      await calm();
    },
    // fire sends what, as it is, on the port of pull n.
    async fire(n, what) {
      p.pulls[n].port.onMessage.fire(what);
      await calm();
    },
    ok: (n) => ({ v: 3, id: p.pulls[n].id, ok: true, data: {} }),
    open: () => chrome.ports.filter((x) => !x.disconnected).length,
  };
  const chrome = browser.open({
    messages: realTexts("ja"),
    host(cmd, args, port) {
      if (cmd === "pull_task") {
        p.pulls.push({ port, id: port.sent.at(-1).id, gid: args.gid });
        return undefined;
      }
      if (cmd in p.say) return p.say[cmd] ?? undefined;
      if (cmd !== "page") return sample(cmd);
      const gid = /\/0\/0\/(\d+)\//.exec(args.url)?.[1];
      return p.kept.has(gid) ? { kind: "task", task: { gid, kept: true, name: `取れた ${gid}` } } : { kind: "task", task: { gid, kept: false } };
    },
  });
  chrome.tab.url = url(ABSENT);
  const document = panelDocument();
  start(document, chrome);
  await calm();
  return Object.assign(Object.defineProperties(p, {}), { chrome, document });
}

test("an answer or an end of a pull that was stopped says nothing of the next one", async () => {
  const p = await open();
  await p.press();
  p.document.getElementById("hide").click();
  await calm();
  p.document.button("もう一度出す").click();
  await calm();
  await p.press();
  assert.equal(p.pulls.length, 2);
  const [old] = p.pulls;
  await p.fire(0, p.ok(0));
  await p.fire(0, { v: 3, id: old.id, ok: false, error: { code: "offline" } });
  old.port.onDisconnect.fire(old.port);
  await calm();
  assert.equal(p.button.disabled, true);
  assert.equal(p.button.textContent, "取っています…");
  assert.ok(!p.main.includes("つながりません"));
  await p.after(PULL_SLOW);
  assert.ok(p.main.includes("許可の窓"));
  p.kept.add(ABSENT);
  await p.fire(1, p.ok(1));
  assert.ok(p.main.includes(`取れた ${ABSENT}`), p.main);
});

test("hidden by another window and shown again at once: the old pull is gone", async () => {
  const browser = fakeBrowser();
  const p = await open({ browser });
  await p.press();
  await browser.local.set({ hidden: true });
  await calm();
  assert.ok(p.pulls[0].port.disconnected);
  assert.equal(p.open(), 0);
  await browser.local.set({ hidden: false });
  await calm();
  assert.equal(p.button.disabled, false);
  await p.after(PULL_TIMEOUT);
  assert.ok(!p.main.includes("時間内"));
  assert.equal(p.pulls.length, 1);
});

test("broken answers: said or waited out, never a button that stays off", async () => {
  for (const [name, what] of [
    ["null", () => null],
    ["a string", () => "ok"],
    ["no id", () => ({ v: 3, ok: false })],
    ["id 0", () => ({ v: 3, id: 0, ok: false, error: { code: "bad_request" } })],
    ["another id", (p) => ({ v: 3, id: p.pulls[0].id + 5, ok: true, data: {} })],
    ["no error", (p) => ({ v: 3, id: p.pulls[0].id, ok: false })],
    ["no version", (p) => ({ id: p.pulls[0].id, ok: true })],
    ["ok as text", (p) => ({ v: 3, id: p.pulls[0].id, ok: "true" })],
    ["a code that is no text", (p) => ({ v: 3, id: p.pulls[0].id, ok: false, error: { code: 5 } })],
    ["a code of the prototype", (p) => ({ v: 3, id: p.pulls[0].id, ok: false, error: { code: "__proto__" } })],
  ]) {
    mock.timers.reset();
    mock.timers.enable({ apis: ["setTimeout", "Date"] });
    const p = await open();
    await p.press();
    await p.fire(0, what(p));
    await p.after(PULL_TIMEOUT);
    assert.equal(p.button?.disabled, false, name);
    assert.ok(p.pulls[0].port.disconnected, name);
    assert.ok(p.main.includes("取れませんでした"), `${name}: ${p.main}`);
    assert.equal(p.pulls.length, 1, name);
  }
});

test("asagao cannot be started for it: said, and it can be pressed again", async () => {
  const p = await open();
  const connect = p.chrome.runtime.connectNative;
  p.chrome.runtime.connectNative = () => {
    throw new Error("Error when communicating with the native messaging host.");
  };
  await p.press();
  assert.equal(p.button.disabled, false);
  assert.ok(p.main.includes("取れませんでした"), p.main);
  await p.after(PULL_SLOW);
  assert.ok(!p.main.includes("許可の窓"));
  p.chrome.runtime.connectNative = connect;
  await p.press();
  assert.equal(p.pulls.length, 1);
});

test("got, but the page cannot be read again: the button does not stay off", async () => {
  for (const say of ["internal", "unreachable", null]) {
    mock.timers.reset();
    mock.timers.enable({ apis: ["setTimeout", "Date"] });
    const p = await open();
    await p.press();
    p.say.page = say;
    await p.fire(0, p.ok(0));
    await p.after(30_000); // (a page not answered is asked anew once)
    delete p.say.page;
    await p.go(url(ABSENT2));
    await p.after(REREAD);
    assert.equal(p.button?.disabled, false, `${say}: ${p.main}`);
    p.kept.add(ABSENT);
    await p.go(url(ABSENT));
    await p.after(REREAD);
    assert.ok(p.main.includes(`取れた ${ABSENT}`), `${say}: ${p.main}`);
    assert.equal(p.pulls.length, 1);
  }
});

test("hidden or moved while the got task is being read", async () => {
  for (const how of ["hide", "move"]) {
    mock.timers.reset();
    mock.timers.enable({ apis: ["setTimeout", "Date"] });
    const p = await open();
    await p.press();
    p.say.page = null; // no answer for now
    await p.fire(0, p.ok(0));
    delete p.say.page;
    p.kept.add(ABSENT);
    if (how === "hide") {
      p.document.getElementById("hide").click();
      await calm();
      await p.after(30_000);
      assert.ok(p.main.includes("中身を隠しています") && !p.main.includes("取れた"), p.main);
      p.document.button("もう一度出す").click();
      await calm();
      assert.ok(p.main.includes(`取れた ${ABSENT}`), p.main);
    } else {
      await p.go(url(ABSENT2));
      await p.after(30_000);
      assert.equal(p.button.disabled, false, p.main);
      await p.press();
      assert.equal(p.pulls[1].gid, ABSENT2);
    }
  }
});

test("shown again, moving, coming back to the window and messages send nothing", async () => {
  const p = await open();
  await p.press();
  await p.fire(0, { v: 3, id: p.pulls[0].id, ok: false, error: { code: "offline" } });
  for (let i = 0; i < 3; i++) {
    await p.go(url(ABSENT2));
    await p.go(url(ABSENT));
    p.document.see("hidden");
    p.document.see("visible");
    p.chrome.windows.onFocusChanged.fire(1);
    p.chrome.tabs.onActivated.fire({ tabId: 7 });
    for (const type of ["pull", "pull_task", "build"]) p.chrome.runtime.onMessage.fire({ type, gid: ABSENT }, {}, () => {});
    await p.after(3 * POLL);
  }
  p.document.getElementById("hide").click();
  await calm();
  p.document.button("もう一度出す").click();
  await calm();
  await p.after(2 * REREAD);
  assert.equal(p.pulls.length, 1);
  assert.equal(p.button.disabled, false);
});

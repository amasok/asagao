// The service worker (design-panel.md 2.6, 4 and 6): the number by the icon, the alarm, and
// the marks that are cleared away.
import assert from "node:assert/strict";
import { afterEach, beforeEach, mock, test } from "node:test";

import { fakeBrowser, fakeWorker, realTexts, sample, settled } from "./fakes.mjs";

const NOW = Date.parse("2026-12-24T09:00:00Z");
const READ = "read:req:00000000000000c1";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: NOW });
});
afterEach(() => delete globalThis.chrome);

async function calm() {
  for (let i = 0; i < 30; i++) await settled();
}

// worker starts the service worker. say is what asagao answers: its data, or the code of an
// error; asked how many times it was called.
async function worker({ browser = fakeBrowser(), say = sample("poll") } = {}) {
  const w = {
    browser,
    say,
    asked: 0,
    async alarm() {
      chrome.alarms.onAlarm.fire({ name: "poll" });
      await calm();
    },
  };
  const chrome = browser.open({
    messages: realTexts("ja"),
    async native(_name, m) {
      w.asked++;
      assert.equal(m.cmd, "poll");
      const said = typeof w.say === "function" ? await w.say() : w.say;
      if (said === "unreachable") throw new Error("Specified native messaging host not found.");
      return typeof said === "string" ? { v: 2, id: 1, ok: false, error: { code: said } } : { v: 2, id: 1, ok: true, data: said };
    },
  });
  Object.assign(w, fakeWorker(chrome), { chrome });
  // (what fakeWorker changes in its own object is read there)
  await w.started();
  await calm();
  return w;
}

test("the alarm counts what awaits the user", async () => {
  const w = await worker();
  assert.equal(w.asked, 0);
  assert.equal(w.alarms.poll.periodInMinutes, 1);
  await w.alarm();
  assert.equal(w.asked, 1);
  assert.equal(w.icon.text, "6");
  assert.ok(w.icon.title.includes("あなたの番"));
  assert.deepEqual(w.browser.session.data.turn, sample("poll").turn);
  assert.equal(w.chrome.ports.length, 0); // (a port would keep it awake)

  // read in a panel: one less, without asking
  await w.browser.local.set({ [READ]: { end: "answered", at: NOW } });
  await calm();
  assert.deepEqual([w.icon.text, w.asked], ["5", 1]);
  w.say = { rev: "2", turn: { replies: 0, approvals: 0, answers: [] } };
  await w.alarm();
  assert.equal(w.icon.text, "");
  assert.equal(w.icon.title, "asagao を開く");
  w.say = { rev: "3", turn: { replies: 60, approvals: 40, answers: [] } };
  await w.alarm();
  assert.equal(w.icon.text, "99+");
});

test("started with Chrome, and added or upgraded, it counts at once", async () => {
  const w = await worker();
  w.chrome.runtime.onStartup.fire();
  await calm();
  assert.deepEqual([w.asked, w.icon.text], [1, "6"]);
  w.chrome.runtime.onInstalled.fire({ reason: "update" });
  await calm();
  assert.equal(w.asked, 2);
});

test("asagao cannot be reached: no number, and a longer wait until it can", async () => {
  for (const code of ["unreachable", "old_store", "no_store", "bad_config", "internal"]) {
    const w = await worker();
    await w.alarm();
    w.say = code;
    await w.alarm();
    assert.deepEqual([w.icon.text, w.browser.session.data.turn, w.alarms.poll.periodInMinutes], ["", undefined, 15], code);
    w.say = sample("poll");
    if (code === "unreachable") {
      await w.browser.session.set({ turn: sample("poll").turn }); // a panel reached it
      await calm();
    } else {
      await w.alarm();
    }
    assert.deepEqual([w.icon.text, w.alarms.poll.periodInMinutes], ["6", 1], code);
  }
  const w = await worker();
  await w.alarm();
  w.say = "busy"; // for a while only
  await w.alarm();
  assert.deepEqual([w.icon.text, w.alarms.poll.periodInMinutes], ["6", 1]);
});

test("an alarm that is there already is not set back by each look", async () => {
  const w = await worker();
  let made = 0;
  const { create } = w.chrome.alarms;
  w.chrome.alarms.create = (...a) => (made++, create(...a));
  await w.alarm();
  await w.alarm();
  assert.equal(made, 0);
});

test("hidden: never asked, whatever wakes it, and no number", async () => {
  const w = await worker();
  await w.alarm();
  await w.browser.local.set({ hidden: true });
  await calm();
  assert.deepEqual([w.icon.text, w.browser.session.data.turn], ["", undefined]);
  await w.alarm();
  w.chrome.runtime.onStartup.fire();
  w.chrome.runtime.onInstalled.fire({ reason: "update" });
  await w.browser.local.set({ badge: true });
  await w.browser.session.set({ turn: sample("poll").turn }); // late, by a panel
  await calm();
  await w.started();
  await calm();
  assert.equal(w.asked, 1);
  assert.equal(w.icon.text, "");
  assert.equal(await w.chrome.alarms.get("poll"), undefined);

  await w.browser.local.set({ hidden: false });
  await calm();
  assert.equal((await w.chrome.alarms.get("poll")).periodInMinutes, 1);

  w.browser.local.fail.get = true; // not known: as hidden
  await w.alarm();
  assert.equal(w.asked, 1);
});

test("hidden while it counts: no number, and nothing kept", async () => {
  const w = await worker();
  let tell;
  w.say = () => new Promise((resolve) => (tell = resolve));
  w.chrome.alarms.onAlarm.fire({ name: "poll" });
  await calm();
  await w.browser.local.set({ hidden: true });
  tell(sample("poll"));
  await calm();
  assert.deepEqual([w.icon.text, w.browser.session.data.turn], ["", undefined]);
  assert.equal(await w.chrome.alarms.get("poll"), undefined);
});

test("hidden just as the number is written: it is taken away again", async () => {
  const w = await worker();
  const { setBadgeText } = w.chrome.action;
  w.chrome.action.setBadgeText = async (o) => {
    if (o.text) w.browser.local.data.hidden = true; // (the news of it is still on its way)
    return setBadgeText(o);
  };
  await w.alarm();
  assert.equal(w.icon.text, "");
  assert.equal(w.icon.title, "asagao を開く");
});

test("the user wants no number: not asked, not shown; and again when it is wanted", async () => {
  const w = await worker();
  await w.alarm();
  await w.browser.local.set({ badge: false });
  await calm();
  assert.equal(w.icon.text, "");
  assert.equal(w.alarms.poll, undefined);
  await w.alarm();
  assert.equal(w.asked, 1);
  await w.browser.local.set({ badge: true });
  await calm();
  assert.deepEqual([w.asked, w.icon.text, w.alarms.poll.periodInMinutes], [2, "6", 1]);
});

test("marks of answers that are no more are cleared away, but not when that is not sure", async () => {
  const GONE = "read:req:00000000000000ff";
  const JUST = "read:req:00000000000000fe";
  const before = { [GONE]: { end: "answered", at: NOW - 61_000 }, [JUST]: { end: "answered", at: NOW - 59_000 }, [READ]: { end: "answered", at: 1 } };
  const left = async (say) => {
    const w = await worker({ say });
    Object.assign(w.browser.local.data, structuredClone(before), { badge: true });
    await w.alarm();
    return Object.keys(w.browser.local.data).sort();
  };
  assert.deepEqual(await left(sample("poll")), ["badge", READ, JUST].sort());
  const { turn } = sample("poll");
  for (const say of ["unreachable", "busy", { rev: "1" }, { rev: "1", turn: { ...turn, answers_cut: true } }]) {
    assert.deepEqual(await left(say), ["badge", READ, GONE, JUST].sort(), JSON.stringify(say));
  }
});

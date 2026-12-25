// The service worker. Chrome stops it when it has nothing to do: nothing is kept in a
// variable, and every listener is set here, as the file is read.

import { BUILD } from "./build.js";
import { drafts } from "./compose.js";
import { onHidden, readHidden } from "./hidden.js";
import { once } from "./host.js";
import { serve } from "./inline-worker.js";
import { badge, checkTurn, language, tally } from "./lib.js";
import { onTurn, readMarks, readTurn, saveTurn, sweepMarks } from "./turn.js";

const ALARM = "poll";
const EVERY = 1; // minutes between two looks at how much awaits the user
const AFTER_FAILURE = 15;

// The content script in Asana's pages (inline.js) is not to read or write storage.local (it
// may by default): there are only what is hidden, the settings and the marks of what was
// read in it, but one who can write there can show what the user hid. storage.session is
// closed to it already. It is said each time the service worker starts.
chrome.storage.local.setAccessLevel({ accessLevel: "TRUSTED_CONTEXTS" }).catch(() => {});

const lang = () => language(chrome.i18n.getUILanguage());

// What is shown inside Asana's pages. A comment written there may be the reply that was
// awaited: it is counted anew at once.
serve(chrome, (cmd, args) => once(chrome, { lang: lang() }, cmd, args), () => look());

// The icon opens the panel.
chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true });

chrome.runtime.onInstalled.addListener((details) => {
  if (details.reason === "install") {
    chrome.tabs.create({ url: chrome.runtime.getURL("setup.html") });
  }
  look();
});
chrome.runtime.onStartup.addListener(look);
chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === ALARM) look();
});

// Hidden: nothing stays by the icon either, and nothing asks asagao.
onHidden(chrome, (hidden) => {
  if (!hidden) {
    schedule(EVERY);
    paint();
    return;
  }
  clearIcon();
  // (the drafts are texts of the user: none stays while hidden)
  for (const clear of [() => chrome.alarms.clearAll(), () => chrome.storage.session.remove("turn"), () => drafts(chrome).clear()]) {
    // (one that fails does not keep the others from being cleared)
    Promise.resolve().then(clear).catch(() => {});
  }
});

onTurn(chrome, async () => {
  paint();
  // a panel reached asagao: no need to wait the longer time any more
  if (await readTurn(chrome).catch(() => null)) schedule(EVERY);
});

// The setting of options.html.
chrome.storage.onChanged.addListener((changes, area) => {
  if (area !== "local" || !changes.badge) return;
  paint();
  look();
});

// A panel asks which files the service worker runs: Chrome may keep an earlier one after
// "asagao chrome install".
chrome.runtime.onMessage.addListener((m, _sender, answer) => {
  if (m?.type === "build") answer(BUILD);
});

function clearIcon() {
  for (const clear of [
    () => chrome.action.setBadgeText({ text: "" }),
    () => chrome.action.setTitle({ title: chrome.i18n.getMessage("actionTitle") }),
  ]) {
    Promise.resolve().then(clear).catch(() => {});
  }
}

// counting is whether the icon is to have the number: not while hidden, nor when the user
// does not want it.
async function counting() {
  if (await readHidden(chrome)) return false;
  return (await chrome.storage.local.get("badge")).badge !== false;
}

// paint writes the number by the icon. One is under way at a time, so that the last to begin,
// which read the latest, is the last to write.
let painting = Promise.resolve();
function paint() {
  painting = painting.then(paintNow).catch(clearIcon);
}

async function paintNow() {
  const turn = (await counting()) ? await readTurn(chrome) : null;
  const n = turn ? tally(turn, await readMarks(chrome)).count : 0;
  if (n === 0) return clearIcon();
  await chrome.action.setBadgeBackgroundColor({ color: "#8a2f78" });
  await chrome.action.setBadgeTextColor({ color: "#fff" });
  await chrome.action.setBadgeText({ text: badge(n) });
  await chrome.action.setTitle({ title: chrome.i18n.getMessage("actionTitleCount", [badge(n)]) });
  if (!(await counting())) clearIcon(); // (hidden meanwhile)
}

// schedule has the next looks come every so many minutes, unless they do already; none while
// nothing is counted.
async function schedule(minutes) {
  try {
    if (await counting()) {
      const alarm = await chrome.alarms.get(ALARM);
      if (alarm?.periodInMinutes !== minutes) await chrome.alarms.create(ALARM, { periodInMinutes: minutes });
      if (await counting()) return;
    }
    await chrome.alarms.clear(ALARM);
  } catch {
    // (it is tried again when the service worker is started next)
  }
}

// look asks asagao, once, how much awaits the user.
async function look() {
  try {
    if (!(await counting())) return schedule(EVERY); // (which takes the alarm away)
    const asked = Date.now();
    let turn;
    try {
      const data = await once(chrome, { lang: lang() }, "poll");
      turn = checkTurn(data?.turn);
    } catch (e) {
      // for a while only, as when the store is locked: what was counted stays
      if (["busy", "timeout"].includes(e.code)) return schedule(EVERY);
    }
    if (!turn) {
      await chrome.storage.session.remove("turn");
      paint();
      return schedule(AFTER_FAILURE);
    }
    await saveTurn(chrome, turn);
    await schedule(EVERY);
    paint();
    await sweepMarks(chrome, turn, asked);
  } catch {
    // (the storage failed: the next look tries again)
  }
}

// An alarm may be gone, as after the extension was turned off and on.
chrome.alarms
  .get(ALARM)
  .then((alarm) => alarm || schedule(EVERY))
  .catch(() => {});

// The service worker. Chrome stops it when it has nothing to do: nothing is kept in a
// variable, and every listener is set here, as the file is read.

import { BUILD } from "./build.js";
import { onHidden } from "./hidden.js";

// The icon opens the panel.
chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true });

chrome.runtime.onInstalled.addListener((details) => {
  if (details.reason === "install") {
    chrome.tabs.create({ url: chrome.runtime.getURL("setup.html") });
  }
});

// Hidden: nothing stays by the icon either, and nothing asks asagao.
onHidden(chrome, (hidden) => {
  if (!hidden) return;
  for (const clear of [
    () => chrome.action.setBadgeText({ text: "" }),
    () => chrome.action.setTitle({ title: chrome.i18n.getMessage("actionTitle") }),
    () => chrome.alarms.clearAll(),
    () => chrome.storage.session.remove("turn"),
  ]) {
    // (one that fails does not keep the others from being cleared)
    Promise.resolve().then(clear).catch(() => {});
  }
});

// A panel asks which files the service worker runs: Chrome may keep an earlier one after
// "asagao chrome install".
chrome.runtime.onMessage.addListener((m, _sender, answer) => {
  if (m?.type === "build") answer(BUILD);
});

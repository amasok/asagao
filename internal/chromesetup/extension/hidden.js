// Whether the user hid what the panel shows ("Hide"), as storage.local has it: until it is
// known to be shown, nothing is shown and asagao is not called. storage.session has it too
// when storage.local could not be written: then it is hidden until Chrome restarts, also in
// what is opened after.

import { isHidden } from "./lib.js";

// readHidden is whether it is hidden. When it cannot be read, it is.
export async function readHidden(chrome) {
  try {
    const [local, session] = await Promise.all([chrome.storage.local.get("hidden"), chrome.storage.session.get("hidden")]);
    return isHidden(local.hidden) || isHidden(session.hidden);
  } catch {
    return true;
  }
}

// writeHidden is whether storage.local could be told that it is hidden, or that it is shown.
// It is not shown unless both could be told, storage.local first: else what the other one
// hid would be shown elsewhere. still is whether the user has not pressed
// otherwise since.
export async function writeHidden(chrome, hidden, still) {
  try {
    await chrome.storage.local.set({ hidden });
    if (!hidden) await chrome.storage.session.remove("hidden");
    return true;
  } catch {
    if (hidden && still()) await chrome.storage.session.set({ hidden }).catch(() => {});
    return false;
  }
}

// onHidden calls f with whether it is hidden now, each time that changes: here, in another
// window, or by the message of a panel that could not write it. Only a page of the extension
// is heard: the content script in Asana's pages (inline.js) sends messages the same way, and
// is not to say what is hidden.
export function onHidden(chrome, f) {
  chrome.storage.onChanged.addListener((changes, area) => {
    if ((area === "local" || area === "session") && changes.hidden) f(isHidden(changes.hidden.newValue), {});
  });
  chrome.runtime.onMessage.addListener((m, sender) => {
    if (m?.type === "hide" && ownPage(chrome, sender)) f(true, { unsaved: m.unsaved === true });
  });
}

// ownPage tells whether a message came from a page of the extension itself.
export function ownPage(chrome, sender) {
  const id = chrome.runtime.id;
  return typeof id === "string" && sender?.id === id && sender.origin === `chrome-extension://${id}`;
}

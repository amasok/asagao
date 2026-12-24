// Whether the user hid what the panel shows ("Hide"), as storage.local has it: until it is
// known to be shown, nothing is shown and asagao is not called.

import { isHidden } from "./lib.js";

// readHidden is whether it is hidden. When it cannot be read, it is.
export async function readHidden(chrome) {
  try {
    return isHidden((await chrome.storage.local.get("hidden")).hidden);
  } catch {
    return true;
  }
}

// onHidden calls f with whether it is hidden now, each time that changes: here, in another
// window, or by the message of a panel that could not write it.
export function onHidden(chrome, f) {
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "local" && changes.hidden) f(isHidden(changes.hidden.newValue), {});
  });
  chrome.runtime.onMessage.addListener((m) => {
    if (m?.type === "hide") f(true, { unsaved: m.unsaved === true });
  });
}

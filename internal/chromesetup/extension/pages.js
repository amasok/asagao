// The page shown when the extension is added (setup.html) and the settings (options.html).
// Both say whether asagao answers.

import { BUILD } from "./build.js";
import { onHidden, readHidden } from "./hidden.js";
import { PROTOCOL, connect } from "./host.js";
import { connection, language } from "./lib.js";
import { localize } from "./views.js";

// start fills the page in and shows in #status whether asagao answers; #again asks again,
// #reload loads the extension again. While the user hides what asagao has, it is not asked.
export function start(document, chrome) {
  localize(document, chrome);
  const status = document.getElementById("status");
  const reload = document.getElementById("reload");
  const lang = language(chrome.i18n.getUILanguage());
  let port;
  let asked = 0;
  let unsaved = false; // hidden by a panel that could not write it

  function show(c, version = "") {
    status.dataset.state = c.state;
    status.textContent = chrome.i18n.getMessage(c.message, [version]);
    reload.hidden = !c.reload;
  }

  function hide() {
    asked++;
    port?.close();
    port = undefined;
    show({ state: "hidden", message: "hiddenTitle" });
  }

  async function ask() {
    const mine = ++asked;
    port?.close();
    port = undefined;
    const hidden = await readHidden(chrome);
    if (mine !== asked) return; // asked again meanwhile, or hidden
    if (hidden || unsaved) return hide();
    let closed = false;
    let failed = false;
    const c = connect(chrome, {
      lang,
      onClose() {
        closed = true;
        // (asagao ends by itself after some errors: what it said stays)
        if (mine === asked && !failed) show(connection({ error: { code: "unreachable" } }));
      },
    });
    port = c;
    try {
      const hello = await c.send("hello");
      if (mine !== asked || closed) return;
      show(connection({ hello, build: BUILD }), String(hello?.version ?? ""));
    } catch (e) {
      failed = true;
      if (mine !== asked) return;
      show(connection({ error: { code: e.code, supported: e.supported, known: PROTOCOL } }));
    }
  }

  onHidden(chrome, (hidden, { unsaved: u = false }) => {
    unsaved = hidden && (unsaved || u);
    if (hidden) hide();
    else ask();
  });
  document.getElementById("again").addEventListener("click", ask);
  reload.addEventListener("click", () => chrome.runtime.reload());
  if (document.getElementById("asana")) setup(document, chrome);
  if (document.getElementById("badge")) options(document, chrome);
  return ask();
}

function setup(document, chrome) {
  document.getElementById("asana").addEventListener("click", () => chrome.tabs.create({ url: "https://app.asana.com/" }));
  document.getElementById("settings").addEventListener("click", () => chrome.runtime.openOptionsPage());
}

// SETTINGS are the settings of options.html: each a box with the id of its key in
// storage.local, on unless that is false. "badge" is whether the icon has the number (sw.js
// reads it), "inlineTask", "inlineProject" and "inlineSide" whether the detail of a task,
// the page of a project and the sidebar of Asana's page have the frame (inline-worker.js),
// "inlineEmpty" whether the detail of a task with nothing local has one line to write from.
// "inlineMarks" is whether the rows of a list have the count of what is local on their task:
// that one is off unless it is true (OFF), since the count is written into Asana's page.
const SETTINGS = ["badge", "inlineTask", "inlineEmpty", "inlineProject", "inlineSide", "inlineMarks"];
const OFF = ["inlineMarks"];

// options shows the settings and writes them, and says which keys open the panel.
function options(document, chrome) {
  const boxes = SETTINGS.map((name) => [name, document.getElementById(name)]);
  const unsaved = document.getElementById("unsaved");
  const key = document.getElementById("key");

  async function read() {
    try {
      const set = await chrome.storage.local.get(SETTINGS);
      for (const [name, box] of boxes) {
        box.checked = OFF.includes(name) ? set[name] === true : set[name] !== false;
        box.disabled = false;
      }
    } catch {
      for (const [, box] of boxes) box.disabled = true; // (what it is is not known)
    }
  }
  for (const [name, box] of boxes) {
    box.addEventListener("change", async () => {
      unsaved.hidden = true;
      try {
        await chrome.storage.local.set({ [name]: box.checked });
      } catch {
        unsaved.hidden = false;
        read();
      }
    });
  }
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "local" && SETTINGS.some((name) => changes[name])) read();
  });
  read();

  async function keys() {
    const all = await chrome.commands.getAll();
    const { shortcut } = all.find((c) => c.name === "_execute_action") ?? {};
    key.textContent = shortcut || chrome.i18n.getMessage("optionsNoKey");
  }
  keys();
  document.addEventListener("visibilitychange", keys); // (changed in Chrome's own page meanwhile)
  document.getElementById("change").addEventListener("click", () => chrome.tabs.create({ url: "chrome://extensions/shortcuts" }));
}

if (globalThis.document) start(globalThis.document, globalThis.chrome);

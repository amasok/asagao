// What the panel and the first page share: their texts, and whether asagao answers.

import { BUILD } from "./build.js";
import { PROTOCOL, connect } from "./host.js";
import { connection, language } from "./lib.js";

// localize puts the texts of _locales in the elements that name one (data-msg).
export function localize(document, chrome) {
  document.documentElement.lang = language(chrome.i18n.getUILanguage());
  for (const el of document.querySelectorAll("[data-msg]")) {
    el.textContent = chrome.i18n.getMessage(el.dataset.msg);
  }
}

// start fills the page in and shows in #status whether asagao answers; #again asks again,
// #reload loads the extension again.
export function start(document, chrome) {
  localize(document, chrome);
  const status = document.getElementById("status");
  const reload = document.getElementById("reload");
  const lang = language(chrome.i18n.getUILanguage());
  let port;

  function show(c, version = "") {
    status.dataset.state = c.state;
    status.textContent = chrome.i18n.getMessage(c.message, [version]);
    reload.hidden = !c.reload;
  }

  async function ask() {
    port?.close();
    let closed = false;
    let failed = false;
    const mine = connect(chrome, {
      lang,
      onClose() {
        closed = true;
        // (asagao ends by itself after some errors: what it said stays)
        if (port === mine && !failed) show(connection({ error: { code: "unreachable" } }));
      },
    });
    port = mine;
    try {
      const hello = await mine.send("hello");
      if (port !== mine || closed) return; // asked again meanwhile, or it ended
      show(connection({ hello, build: BUILD }), String(hello?.version ?? ""));
    } catch (e) {
      failed = true;
      if (port !== mine) return;
      show(connection({ error: { code: e.code, supported: e.supported, known: PROTOCOL } }));
    }
  }

  document.getElementById("again").addEventListener("click", ask);
  reload.addEventListener("click", () => chrome.runtime.reload());
  return ask();
}

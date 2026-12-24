// The page shown when the extension is added (setup.html): whether asagao answers.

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
  return ask();
}

if (globalThis.document) start(globalThis.document, globalThis.chrome);

// The page in a frame inside Asana's page (inline.html, ADR 0015): what is local about the
// task that page shows. It asks the service worker for "what belongs to this frame" and
// names no task and no address: the service worker reads them off the tab. Asana's page can
// see that the frame is there and how high it is, and nothing in it.

import { onHidden } from "./hidden.js";
import { checkPage, isLocal, language, pageURL } from "./lib.js";
import { makeViews } from "./views.js";

export const REREAD = 60_000; // it is read again after that long, whatever happens
export const BUSY = 5000; // asked too often, it is read once more after that long
export const MAX_HEIGHT = 640; // higher than that, the frame scrolls

const ASANA = "https://app.asana.com";
const PLACES = ["task"];
const MOVES = 3; // read again that often in a row because the tab went on meanwhile

export function start(document, chrome, window = document.defaultView) {
  // Only as a frame right in a page of Asana (the manifest lets no other page have it; this
  // is said once more here). The fragment says which place and which colors: whoever
  // rewrites it changes those, not what is read.
  const above = [...(window.location.ancestorOrigins ?? [])];
  if (window.top === window || above.length !== 1 || above[0] !== ASANA) return;
  const [at, theme, ...more] = window.location.hash.slice(1).split(",");
  if (!PLACES.includes(at) || more.length > 0 || (theme !== undefined && theme !== "dark")) return;

  const lang = language(chrome.i18n.getUILanguage());
  const t = (key, ...args) => chrome.i18n.getMessage(key, args.map(String));
  const main = document.getElementById("main");
  const views = makeViews(document, { t, lang, act: { panel } });
  document.documentElement.lang = lang;
  document.documentElement.dataset.theme = theme ?? "light";

  let epoch = 0; // an answer asked for before the tab moved on, or before it was hidden, is dropped
  let reading = false;
  let again = false; // something happened while reading: it is read once more
  let tabId; // of the tab this frame is in, as the service worker says
  let windowId;
  let url; // the address of that tab (pageURL), undefined before it is known
  let drawn = ""; // what main shows, as a string to compare; "" for nothing
  let height = 0; // as the content script was told last
  let timer;
  let busy; // the one reading after "asked too often"
  let wasBusy = false;
  let moves = 0;

  // tell says how high the frame is to be. 0 says that there is nothing to show: the content
  // script takes the frame away, so it is said each time, also when it was 0 already.
  function tell(h) {
    const now = Math.min(MAX_HEIGHT, Math.max(0, Math.ceil(h)));
    if (now === height && now > 0) return;
    height = now;
    chrome.runtime.sendMessage({ type: "size", at, height: now }).catch(() => {}); // (the extension is gone)
  }

  // empty shows nothing, at once.
  function empty() {
    if (drawn !== "") main.replaceChildren();
    drawn = "";
    tell(0);
  }

  async function read() {
    if (document.visibilityState !== "visible") return;
    if (reading) {
      again = true;
      return;
    }
    reading = true;
    const mine = epoch;
    let got;
    try {
      got = await chrome.runtime.sendMessage({ type: "read", at });
    } catch {
      got = undefined;
    }
    reading = false;
    clearTimeout(timer);
    timer = setTimeout(read, REREAD);
    if (mine === epoch) take(got);
    else again = true; // (it was of before)
    if (again) {
      again = false;
      read();
    }
  }

  function take(got) {
    if (got === null || typeof got !== "object") return failed();
    if (Number.isInteger(got.tabId) && tabId === undefined) {
      tabId = got.tabId;
      chrome.tabs
        .get(tabId)
        .then((tab) => (url ??= pageURL(tab.url)))
        .catch(() => {});
    }
    if (Number.isInteger(got.windowId)) windowId = got.windowId;
    if (got.off === true) return empty();
    if (got.moved === true) {
      empty();
      if (++moves <= MOVES) again = true;
      return;
    }
    moves = 0;
    if (got.busy === true) {
      if (wasBusy) return failed();
      wasBusy = true;
      clearTimeout(busy);
      busy = setTimeout(read, BUSY);
      return;
    }
    wasBusy = false;
    if (got.error !== undefined) return failed();
    const page = checkPage(got.page);
    const inside = page?.kind === at ? views.inline(page[at]) : [];
    if (inside.length === 0) return empty();
    const now = JSON.stringify(page);
    if (now === drawn) return views.retime(main); // (the same: nothing is touched but the times)
    main.replaceChildren(...inside);
    drawn = now;
    cut();
    measure();
  }

  // failed: what is shown of this page stays; with nothing shown, the frame goes. Why it
  // failed is not said here: the panel does.
  function failed() {
    if (drawn === "") tell(0);
  }

  // cut shows "more in the panel" below each text that does not fit in its lines.
  function cut() {
    for (const b of main.querySelectorAll("button")) {
      const said = b.previousElementSibling;
      if (b.hidden && "more" in b.dataset && said && said.scrollHeight > said.clientHeight + 1) b.hidden = false;
    }
  }

  function measure() {
    const h = main.getBoundingClientRect?.().height;
    if (drawn !== "" && h > 0) tell(h);
  }
  if (window.ResizeObserver) new window.ResizeObserver(measure).observe(main);

  // The tab went to another page: what is shown is of the page before, and goes at once.
  // (Asana makes the detail anew for another task, but whether that or the address comes
  // first is not known.) A change of the query or the fragment only is none.
  chrome.tabs.onUpdated.addListener((id, change) => {
    if (typeof change?.url !== "string") return;
    // Before the first answer the frame does not know its tab: an answer on its way may be
    // of the page before, so it is dropped and asked for again (whichever tab moved).
    if (tabId === undefined) return void epoch++;
    if (id !== tabId) return;
    const next = pageURL(change.url);
    if (next === url) return;
    url = next;
    epoch++;
    empty();
    read();
  });

  // A panel that is open looks every two seconds whether something local changed, and says
  // so with a number (no content) in storage.session.
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "session" && changes.rev) read();
  });

  // Hidden: what is shown goes at once, and what was asked for is dropped. The service
  // worker gives nothing while it is hidden, and has the frame taken out of the page.
  onHidden(chrome, (hidden) => {
    epoch++;
    if (hidden) empty();
    else read();
  });

  document.addEventListener("visibilitychange", () => {
    views.retime(main);
    read();
  });

  // panel opens the side panel at to. It is called in the press itself: Chrome opens the
  // panel only for something the user did. Where to go is left in storage.session for the
  // panel to read: which window, the kind of screen, and the gid of a local task, no name.
  function panel(to) {
    if (!Number.isInteger(windowId)) return;
    try {
      chrome.sidePanel.open({ windowId }).catch(() => {});
    } catch {
      // (it stays closed: the icon opens it too)
    }
    const goto = { windowId, kind: to.kind === "desk" && isLocal(to.gid) ? "desk" : "page", at: Date.now() };
    if (goto.kind === "desk") goto.gid = to.gid;
    chrome.storage.session.set({ goto }).catch(() => {});
  }

  read();
}

if (globalThis.document) start(globalThis.document, globalThis.chrome);

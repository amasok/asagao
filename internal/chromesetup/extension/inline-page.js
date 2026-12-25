// The page in a frame inside Asana's page (inline.html, ADR 0015): what is local about the
// task that page shows ("task"), the local tasks placed in the project it shows ("project"),
// or the local projects ("side"). It asks the service worker for "what belongs to this
// frame" and names no task and no address: the service worker reads them off the tab.
// Asana's page can see that the frame is there and how high it is, and nothing in it.

import { BUILD } from "./build.js";
import { VISIBLE_FOR, drafts, keepIn, makeComposer } from "./compose.js";
import { onHidden } from "./hidden.js";
import { checkLocal, checkPage, isLocal, language, pageURL } from "./lib.js";
import { makeViews } from "./views.js";

export const REREAD = 60_000; // it is read again after that long, whatever happens
export const BUSY = 5000; // asked too often, it is read once more after that long
export const MAX_HEIGHT = 640; // higher than that, the frame scrolls

const ASANA = "https://app.asana.com";
const PLACES = ["task", "project", "side"];
const FOLDED = "inlineFolded"; // in storage.local: the frames above the lists show their heading only
const EMPTY = "inlineEmpty"; // in storage.local: a task with nothing local has one line (the service worker reads it)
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
  const views = makeViews(document, { t, lang, act: { panel, fold } });
  document.documentElement.lang = lang;
  document.documentElement.dataset.theme = theme ?? "light";

  let epoch = 0; // an answer asked for before the tab moved on, or before it was hidden, is dropped
  let reading = false;
  let again = false; // something happened while reading: it is read once more
  let tabId; // of the tab this frame is in, as the service worker says
  let windowId;
  let url; // the address of that tab (pageURL), undefined before it is known
  let drawn = ""; // what main shows, as a string to compare; "" for nothing
  let shown = null; // the answer main shows, to draw it anew when it is folded
  let folded = false; // (of "project")
  let old = false; // the tab went on, and what main shows was read before that
  let height = 0; // as the content script was told last
  let timer;
  let busy; // the one reading after "asked too often"
  let wasBusy = false;
  let moves = 0;
  let writes = false; // the service worker is of the same files, and takes a comment
  let composer = null; // the box to write a comment in (of "task"), made when first shown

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
    composer?.show(null);
    if (drawn !== "") main.replaceChildren();
    drawn = "";
    shown = null;
    stale(false);
    tell(0);
  }

  // stale notes that what is shown is of the page before (or no more): it keeps its height,
  // so that the list below does not jump, but is not seen, and cannot be pressed, until the
  // answer for the page in front is there (design.md 4).
  function stale(yes) {
    old = yes;
    main.style.visibility = yes ? "hidden" : "";
  }

  // inside is what the frame shows of the answer got, and all that it is made of, as a
  // string: only an answer of the frame's own place and kind is shown.
  function inside(got) {
    if (at === "side") {
      const local = checkLocal(got.local);
      return [local ? views.inlineSide(local) : [], JSON.stringify(local)];
    }
    const page = checkPage(got.page);
    if (page?.kind !== at) return [[], ""];
    if (at === "task") {
      const how = { compose: writes, empty: got.empty === true };
      return [views.inline(page.task, how), JSON.stringify([page, how]), page.task];
    }
    return [views.inlineProject(page.project, { folded }), JSON.stringify([page, folded])];
  }

  // guard watches whether block (what is written and the buttons) is seen whole, with
  // nothing over it, not see-through and not transformed, for VISIBLE_FOR: only then a
  // comment is sent. Asana's page could lay the frame under something else, or make it
  // clear, to have the user press or type in it unawares (design-write.md 3). A browser that
  // does not tell says "covered": the panel writes then.
  function guard(block, changed) {
    let known = false;
    let whole = false;
    let seen = false;
    let since = null;
    let timer;
    if (window.IntersectionObserver) {
      const watching = new window.IntersectionObserver(
        (entries) => {
          const last = entries.at(-1);
          if (!last) return;
          known = true;
          whole = last.intersectionRatio >= 1;
          seen = last.isVisible === true;
          clearTimeout(timer);
          if (!(whole && seen)) since = null;
          else if (since === null) since = Date.now();
          if (since !== null) timer = setTimeout(changed, Math.max(0, since + VISIBLE_FOR - Date.now()));
          changed();
        },
        { threshold: [1], trackVisibility: true, delay: 100 },
      );
      watching.observe(block);
    } else {
      known = true;
      whole = true;
    }
    return {
      ok: () => since !== null && Date.now() - since >= VISIBLE_FOR,
      why: () => (!known || since !== null ? null : whole ? "covered" : "outside"),
    };
  }

  // write has the service worker write the comment: it takes the address from the tab.
  async function write({ gid, text, mine }) {
    return chrome.runtime.sendMessage({ type: "add", gid, text, mine });
  }

  // put shows nodes. The box to write in stays where it is while the rest is made anew
  // around it, so that what is being written, the cursor and a character being composed are
  // not touched.
  function put(nodes) {
    const [next] = nodes;
    const now = main.childNodes[0];
    if (!composer || nodes.length !== 1) return main.replaceChildren(...nodes);
    if (now && composer.node.parentNode === now) {
      keepIn(now, composer.node, [...next.childNodes]);
      now.className = next.className;
      return;
    }
    keepIn(next, composer.node, [...next.childNodes]);
    main.replaceChildren(next);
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
      // (above a list, what is shown stays while it is read again: most times the tab went
      // to a task of the same project, and the list is not to jump)
      const more = ++moves <= MOVES;
      if (at !== "project" || !more) empty();
      if (more) again = true;
      return;
    }
    moves = 0;
    if (got.busy === true) {
      if (old) empty();
      if (wasBusy) return failed();
      wasBusy = true;
      clearTimeout(busy);
      busy = setTimeout(read, BUSY);
      return;
    }
    wasBusy = false;
    if (got.error !== undefined) return failed();
    shown = got;
    stale(false);
    draw();
  }

  // draw shows the answer last taken.
  function draw() {
    if (!shown) return;
    const [nodes, now, task] = inside(shown);
    if (nodes.length === 0) return empty();
    if (now === drawn) return views.retime(main); // (the same: nothing is touched but the times)
    if (at === "task" && writes) {
      composer ??= makeComposer(views.composer(), {
        t,
        kept: drafts(chrome),
        send: write,
        guard,
        changed: read,
        mac: /mac/i.test(window.navigator?.platform ?? ""),
      });
    }
    const folding = document.activeElement?.dataset?.fold !== undefined;
    put(nodes);
    if (folding) main.querySelector("[data-fold]")?.focus(); // (the button pressed was made anew)
    drawn = now;
    // (only where the view left a place for it; of another task, what was written is the
    // draft's, and the box begins anew)
    const can = composer && task && composer.node.parentNode === main.childNodes[0];
    composer?.show(can ? { gid: task.gid, name: task.name, mine: task.mine } : null);
    cut();
    measure();
  }

  // failed: what is shown of this page stays; with nothing shown, or with what is of the
  // page before, the frame goes. Why it failed is not said here: the panel does.
  function failed() {
    if (old) empty();
    else if (drawn === "") tell(0);
  }

  // fold shows only the heading of the frame above a list, or all of it again: in every
  // project, and from now on (storage.local).
  function fold() {
    folded = !folded;
    draw();
    chrome.storage.local.set({ [FOLDED]: folded }).catch(() => {}); // (then only here, until it is read again)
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
  // first is not known.) A change of the query or the fragment only is none. Above a list,
  // what is shown keeps its place, unseen, until the answer for the new page is there (the
  // same, when a task of the list was opened), so that the list does not jump; when none
  // comes, it goes. The sidebar is the same on every page.
  chrome.tabs.onUpdated.addListener((id, change) => {
    if (typeof change?.url !== "string" || at === "side") return;
    // Before the first answer the frame does not know its tab: an answer on its way may be
    // of the page before, so it is dropped and asked for again (whichever tab moved).
    if (tabId === undefined) return void epoch++;
    if (id !== tabId) return;
    const next = pageURL(change.url);
    if (next === url) return;
    url = next;
    epoch++;
    if (at === "project" && drawn !== "") stale(true);
    else empty();
    read();
  });

  // A panel that is open looks every two seconds whether something local changed, and says
  // so with a number (no content) in storage.session.
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "session" && changes.rev) read();
    if (area === "local" && changes[EMPTY] && at === "task") read();
    if (area === "local" && changes[FOLDED] && at === "project") {
      folded = changes[FOLDED].newValue === true;
      draw();
    }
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
  // panel to read: which window, the kind of screen, and the gid of a local task or of a
  // local project, no name.
  function panel(to) {
    if (!Number.isInteger(windowId)) return;
    try {
      chrome.sidePanel.open({ windowId }).catch(() => {});
    } catch {
      // (it stays closed: the icon opens it too)
    }
    const kind = to.kind === "local" ? "local" : to.kind === "desk" && isLocal(to.gid) ? "desk" : "page";
    const goto = { windowId, kind, at: Date.now() };
    if (kind !== "page" && isLocal(to.gid)) goto.gid = to.gid; // (a local task, or a local project)
    chrome.storage.session.set({ goto }).catch(() => {});
  }

  if (at === "task") {
    // (a service worker of other files, as after "asagao chrome install" before the
    // extension is loaded again, would not take what this frame sends: nothing is written)
    chrome.runtime
      .sendMessage({ type: "build" })
      .then((build) => (writes = build === BUILD))
      .catch(() => {})
      .then(read);
    return;
  }
  if (at !== "project") return void read();
  // (whether it is folded is known before the first is shown, so that it does not jump)
  chrome.storage.local
    .get(FOLDED)
    .then((set) => (folded = set[FOLDED] === true))
    .catch(() => {})
    .then(read);
}

if (globalThis.document) start(globalThis.document, globalThis.chrome);

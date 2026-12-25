// The content script, in Asana's pages (ADR 0015). It finds the place for what is local and
// puts an empty frame there: a page of the extension (inline.html), which Asana's page cannot
// read. Nothing of what asagao has comes here: no name, no text, no time. The service worker
// says which places may have a frame ("inline"), whether there is something to show at one
// ("ready": yes or no, which the height of the frame tells anyway), and how high the frame
// is ("size"). Besides its frames, it adds, moves and rewrites nothing in the page.
//
// A content script is no module: all of it is in this file.

(() => {
  "use strict";

  const visible = (e) => e.getClientRects().length > 0;
  const only = (list) => (list.length === 1 ? list[0] : null);

  // PLACES are the marks of each place, by its name: what must all be there. Each gives the
  // element the frame goes before, and the marks it went by. The names of Asana's classes are written here only. When one mark
  // is missing, or there are two of it, nothing is put: nothing near or alike is looked for
  // (a frame among the comments, which go to Asana, would do more harm than none).
  const PLACES = {
    // The detail of a task: the one pane that is seen, its one body, the one feed (the
    // comments) right in the body, and the footer (where a comment for Asana is written)
    // outside the body. The frame goes before the feed.
    task(document) {
      const pane = only([...document.querySelectorAll(".TaskPane")].filter((e) => e.getAttribute("role") === "dialog" && visible(e)));
      const body = pane && only([...pane.querySelectorAll(".TaskPaneBody")]);
      const feed = body && only([...body.children].filter((e) => e.classList.contains("TaskPane-feed")));
      if (!feed) return null;
      const footers = [...pane.querySelectorAll(".TaskPane-footerContainer")].filter((e) => !body.contains(e));
      return footers.length > 0 ? { before: feed, marks: [pane, body, feed, footers[0]] } : null;
    },
  };
  const NAMES = Object.keys(PLACES);

  const EVERY = 200; // the page is looked at once in that long, however much it changes
  const ASK_AGAIN = 60_000; // where there was nothing to show, it is asked again after that long
  const FIGHT = { within: 10_000, times: 5, total: 20 }; // put again that often, it is given up
  const MAX_HEIGHT = 640;

  let show = []; // the places that may have a frame
  let said = false; // the service worker said which, by itself
  const frames = new Map(); // place → { frame, before, marks, dark }
  const asked = new Map(); // place → { page, state: "pending" | "yes" | "no" }
  let fights = { page: "", puts: new Map(), times: [], total: 0, gaveUp: false };
  let told = null; // the places last told to the service worker, as JSON
  let timer = null;
  let themeChanged = false;
  let observers = [];
  let dead = false;

  // page is the address without what names no task (the query and the fragment).
  const page = () => location.origin + location.pathname;

  // alive is whether the extension this script came with is still there: after it is loaded
  // again or removed, this script goes on running, and can reach nothing.
  function alive() {
    try {
      return Boolean(chrome.runtime?.id);
    } catch {
      return false;
    }
  }

  // quit takes away all that was put, and stops looking.
  function quit() {
    if (dead) return;
    dead = true;
    for (const o of observers) o.disconnect();
    clearTimeout(timer);
    for (const at of NAMES) drop(at);
  }

  async function send(m) {
    if (!alive()) return void quit();
    try {
      return await chrome.runtime.sendMessage(m);
    } catch {
      if (!alive()) quit();
      return undefined; // (as no answer)
    }
  }

  const places = (list) => (Array.isArray(list) ? NAMES.filter((at) => list.includes(at)) : []);

  function drop(at) {
    frames.get(at)?.frame.remove();
    frames.delete(at);
  }

  // isDark tells whether the screen around e is dark: its text is light then. Asana's own
  // names for its themes are not read, so that a new name changes nothing.
  function isDark(e) {
    const m = /^rgba?\(\s*(\d+)[,\s]+(\d+)[,\s]+(\d+)/.exec(getComputedStyle(e).color);
    return m ? 0.299 * m[1] + 0.587 * m[2] + 0.114 * m[3] > 128 : false;
  }

  function put(at, { before, marks }, dark) {
    const frame = document.createElement("iframe");
    frame.title = chrome.i18n.getMessage("inlineTitle");
    frame.src = `${chrome.runtime.getURL("inline.html")}#${at}${dark ? ",dark" : ""}`;
    const style = { display: "block", width: "100%", height: "0", border: "0", "color-scheme": dark ? "dark" : "light" };
    for (const [k, v] of Object.entries(style)) frame.style.setProperty(k, v);
    before.parentNode.insertBefore(frame, before);
    frames.set(at, { frame, before, marks, dark });
  }

  const inPlace = (held, before) => held.frame.isConnected && held.frame.nextElementSibling === before;

  // fought counts one more frame put where one was put before, on the same page: Asana, or
  // another extension, takes it away each time. It is whether to give up, until another page.
  function fought() {
    const now = Date.now();
    fights.total++;
    fights.times = [...fights.times.filter((t) => now - t < FIGHT.within), now];
    if (fights.times.length >= FIGHT.times || fights.total >= FIGHT.total) fights.gaveUp = true;
    return fights.gaveUp;
  }

  // ask asks whether there is something to show at the place, for the page in front.
  async function ask(at) {
    const mine = { page: page(), state: "pending" };
    asked.set(at, mine);
    const got = await send({ type: "ready", at });
    if (dead || asked.get(at) !== mine) return;
    if (got?.put === true) mine.state = "yes";
    else none(at, mine);
    clearTimeout(timer);
    look();
  }

  // none notes that there is nothing to show at the place on this page. It is asked again
  // later (something may come to be there); while the page is not seen, when it is seen.
  function none(at, mine = { page: page() }) {
    mine.state = "no";
    asked.set(at, mine);
    setTimeout(() => {
      if (asked.get(at) !== mine) return;
      asked.delete(at);
      if (document.visibilityState === "visible") schedule();
    }, ASK_AGAIN);
  }

  function schedule() {
    if (timer === null && !dead) timer = setTimeout(look, EVERY);
  }

  // look sees whether each frame is still where it belongs, and puts it (again) if not.
  function look() {
    timer = null;
    if (dead) return;
    if (!alive()) return quit();
    const here = page();
    if (fights.page !== here) fights = { page: here, puts: new Map(), times: [], total: 0, gaveUp: false };
    const retheme = themeChanged;
    themeChanged = false;
    const found = [];
    for (const at of NAMES) {
      const held = frames.get(at);
      if (!show.includes(at) || fights.gaveUp) {
        drop(at);
        continue;
      }
      // (most times: a look at whether it, and what it was put by, is still there)
      if (held && !retheme && inPlace(held, held.before) && held.marks.every((e) => e.isConnected)) {
        found.push(at);
        continue;
      }
      const spot = PLACES[at](document);
      if (!spot) {
        drop(at);
        continue;
      }
      found.push(at);
      const dark = isDark(spot.before.parentNode);
      if (held && inPlace(held, spot.before) && held.dark === dark) {
        held.marks = spot.marks;
        continue;
      }
      const recolor = Boolean(held) && held.frame.isConnected && held.dark !== dark;
      drop(at);
      const was = asked.get(at);
      if (was?.page !== here) {
        if (document.visibilityState === "visible") ask(at); // (a page that is not seen waits until it is)
        continue;
      }
      if (was.state !== "yes") continue;
      const puts = fights.puts.get(at) ?? 0;
      if (puts > 0 && !recolor && fought()) {
        found.pop();
        continue;
      }
      fights.puts.set(at, puts + 1);
      put(at, spot, dark);
    }
    if (fights.gaveUp) for (const at of NAMES) drop(at);
    tell(fights.gaveUp ? [] : found);
  }

  // tell says where a frame can be put, each time that changes: the panel says so when it
  // cannot (design-view.md 4).
  function tell(found) {
    const now = JSON.stringify(found);
    if (now === told) return;
    told = now;
    send({ type: "placed", at: found });
  }

  chrome.runtime.onMessage.addListener((m, sender) => {
    if (dead || !alive() || sender?.id !== chrome.runtime.id) return;
    if (m?.type === "inline") {
      const next = places(m.show);
      // (frames taken out for "hide" or a setting are not Asana taking them away)
      if (JSON.stringify(next) !== JSON.stringify(show)) fights = { ...fights, puts: new Map() };
      show = next;
      said = true;
      asked.clear(); // (what there is to show may have changed)
      schedule();
    } else if (m?.type === "size" && frames.has(m.at) && Number.isInteger(m.height) && m.height >= 0 && m.height <= MAX_HEIGHT) {
      if (m.height > 0) return void frames.get(m.at).frame.style.setProperty("height", `${m.height}px`);
      // Nothing is shown there (any more): no frame stays. Another page is asked about at
      // once; the same one later (the answer would be the same).
      drop(m.at);
      const was = asked.get(m.at);
      asked.delete(m.at);
      if (was?.page === page()) none(m.at);
      schedule();
    }
  });

  async function begin() {
    const got = await send({ type: "inline" });
    if (dead) return;
    if (!said) show = places(got?.show); // (what was said meanwhile is newer than this answer)
    const changed = new MutationObserver(schedule);
    changed.observe(document.body, { childList: true, subtree: true });
    // (the class of body changes with Asana's theme: the frames are made anew in its colors)
    const themed = new MutationObserver(() => {
      themeChanged = true;
      schedule();
    });
    themed.observe(document.body, { attributes: true, attributeFilter: ["class"] });
    observers = [changed, themed];
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") schedule();
    });
    look();
  }

  begin();
})();

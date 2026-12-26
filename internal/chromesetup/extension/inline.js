// The content script, in Asana's pages (ADR 0015). It finds the place for what is local and
// puts an empty frame there: a page of the extension (inline.html), which Asana's page cannot
// read. Nothing of what asagao has comes here: no name, no text, no time. The service worker
// says which places may have a frame ("inline"), whether there is something to show at one
// ("ready": yes or no, which the height of the frame tells anyway), and how high the frame
// is ("size"). Besides its frames, it adds, moves and rewrites nothing in the page. There are
// three places: the detail of a task, above the list of a project, and below the projects
// of the sidebar.
//
// The one thing written into Asana's page itself is the mark of a row of a list: a number,
// how much is local on the task of the row. Only when the user chose so in the settings
// ("inlineMarks", off at first) the service worker gives the numbers of the tasks and those
// counts ("marks"), and nothing else of them.
//
// A content script is no module: all of it is in this file.

(() => {
  "use strict";

  const visible = (e) => e.getClientRects().length > 0;
  const only = (list) => (list.length === 1 ? list[0] : null);

  // PLACES are the marks of each place, by its name: what must all be there. Each gives the
  // element the frame goes before, or after, and the marks it went by. The names of Asana's
  // classes are written here only. When one mark is missing, or there are two of it, nothing
  // is put: nothing near or alike is looked for (a frame among the comments, which go to
  // Asana, would do more harm than none).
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
    // The page of a project: the one main part that is seen, and the one toolbar in it. The
    // frame goes after the toolbar, above the list (which is that much lower).
    project(document) {
      const main = only([...document.querySelectorAll(".FullWidthPageStructureWithDetailsOverlay-mainContent")].filter(visible));
      const bar = main && only([...main.querySelectorAll(".PageToolbarStructure")]);
      return bar ? { after: bar, marks: [main, bar] } : null;
    },
    // The sidebar: the one group (a nav) that has links to projects. With two such groups
    // (as when the favorites have projects too) it is not known which is meant. The frame
    // goes after the group. In a sidebar folded to less than SIDE_WIDTH there is no room
    // for it: it is not put, and put when the sidebar is wide again (watch).
    side(document) {
      const link = (a) => (a.getAttribute("href") ?? "").includes("/project/");
      const nav = only([...document.querySelectorAll(".SidebarCollapsibleSection")].filter((e) => e.localName === "nav" && [...e.querySelectorAll("a")].some(link)));
      return nav ? { after: nav, marks: [nav], watch: nav, fits: nav.getBoundingClientRect().width >= SIDE_WIDTH } : null;
    },
  };
  const NAMES = Object.keys(PLACES);

  // ROW are the marks of a row of a list, as the list of a project has them: the row, and
  // the one field of the name in it, whose id ends in the number of the task. Where they
  // are not found (another view, or a page Asana changed), no row has a mark.
  const ROW = { row: ".SpreadsheetRow", name: ".SpreadsheetTaskName-input", id: /^[^.\s]{1,16}\.\d+_\d+_([0-9]{1,32})$/ };

  const EVERY = 200; // the page is looked at once in that long, however much it changes
  const ASK_AGAIN = 60_000; // where there was nothing to show, it is asked again after that long
  const FIGHT = { within: 10_000, times: 5, total: 20 }; // put again that often, it is given up
  const MAX_HEIGHT = 640;
  const SIDE_WIDTH = 160; // a sidebar narrower than that has no frame
  const MAX_MARKS = 100; // the tasks of one list that have a mark, at most
  // The mark of a task put that often in that long: something takes it away each time, and
  // the row has none any more. The first is one that does so at once, the second one that
  // does so every few seconds. Asana drawing a row anew now and then is neither.
  const MARK_FIGHTS = [{ within: 10_000, puts: 5 }, { within: 600_000, puts: 20 }];
  const MARKS_AGAIN = 10_000; // with no answer about the counts, it is asked again after that long
  const READY_AGAIN = [1000, 3000, 9000]; // with no answer to "ready", it is asked again after each of these

  let show = []; // the places that may have a frame
  let said = false; // the service worker said which, by itself
  const frames = new Map(); // place → { frame, before or after, marks, dark }
  const watched = new Map(); // place → { element, observer }: whose width is watched
  const asked = new Map(); // place → { page, state: "pending" | "yes" | "no" }
  let fights = { page: "", by: new Map() }; // by: place → { puts, times, total, gaveUp }, each place by itself
  let told = null; // the places last told to the service worker, as JSON
  let timer = null;
  let themeChanged = false;
  let resized = false;
  let observers = [];
  let dead = false;

  let marking = false; // the rows of a list may have marks (the setting, off at first)
  let counts = null; // { key, at, by: number of a task → how much is local on it }, as answered
  let counting = null; // { key }: what is asked for now
  let ids = null; // the observer of the ids: a row used again for another task changes only that
  const badges = new Map(); // row → { gid, n, span (null once given up), puts: when it was put }

  // page is the address without what names no task (the query and the fragment).
  const page = () => location.origin + location.pathname;

  // pageOf is what the answer to "is there something to show at the place" holds for: the
  // address, but for the sidebar, which has the same on every page.
  const pageOf = (at) => (at === "side" ? "" : page());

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
    for (const at of NAMES) {
      drop(at);
      watch(at, null);
    }
    mayMark(false);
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

  // watch has a change of the width of element looked at (null: of nothing, any more).
  function watch(at, element = null) {
    const w = watched.get(at);
    if ((w?.element ?? null) === element) return;
    w?.observer.disconnect();
    watched.delete(at);
    if (!element || typeof ResizeObserver !== "function") return;
    const observer = new ResizeObserver(() => {
      resized = true;
      schedule();
    });
    observer.observe(element);
    watched.set(at, { element, observer });
  }

  function put(at, { before, after, marks }, dark) {
    const frame = document.createElement("iframe");
    frame.title = chrome.i18n.getMessage("inlineTitle");
    frame.src = `${chrome.runtime.getURL("inline.html")}#${at}${dark ? ",dark" : ""}`;
    const style = { display: "block", width: "100%", height: "0", border: "0", "color-scheme": dark ? "dark" : "light" };
    for (const [k, v] of Object.entries(style)) frame.style.setProperty(k, v);
    if (before) before.parentNode.insertBefore(frame, before);
    else after.parentNode.insertBefore(frame, after.nextElementSibling);
    frames.set(at, { frame, before, after, marks, dark });
  }

  // inPlace tells whether the frame held is where spot says: right before, or right after.
  const inPlace = (held, spot) =>
    held.frame.isConnected && (spot.before ? held.frame.nextElementSibling === spot.before : held.frame.previousElementSibling === spot.after);

  // fightOf is the count of the place: how often its frame was put on this page.
  function fightOf(at) {
    let f = fights.by.get(at);
    if (!f) fights.by.set(at, (f = { puts: 0, times: [], total: 0, gaveUp: false }));
    return f;
  }

  // fought counts one more frame put where one was put before, on the same page: Asana, or
  // another extension, takes it away each time. It is whether to give up that place, until
  // another page. The other places are not given up with it.
  function fought(f) {
    const now = Date.now();
    f.total++;
    f.times = [...f.times.filter((t) => now - t < FIGHT.within), now];
    if (f.times.length >= FIGHT.times || f.total >= FIGHT.total) f.gaveUp = true;
    return f.gaveUp;
  }

  // ask asks whether there is something to show at the place, for the page in front.
  async function ask(at) {
    const mine = { page: pageOf(at), state: "pending" };
    asked.set(at, mine);
    let got;
    for (const wait of [...READY_AGAIN, null]) {
      got = await send({ type: "ready", at });
      if (dead || asked.get(at) !== mine) return;
      // (an answer, also "no", is not asked for again: the service worker tried by itself)
      if ((got ?? null) !== null || wait === null) break;
      await new Promise((resolve) => setTimeout(resolve, wait));
      if (dead || asked.get(at) !== mine) return;
      if (mine.page !== pageOf(at)) break; // (another page: look asks about that one)
    }
    if (got?.put === true) mine.state = "yes";
    else none(at, mine);
    clearTimeout(timer);
    look();
  }

  // none notes that there is nothing to show at the place on this page. It is asked again
  // later (something may come to be there); while the page is not seen, when it is seen.
  function none(at, mine = { page: pageOf(at) }) {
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
    if (fights.page !== here) fights = { page: here, by: new Map() };
    const anew = themeChanged || resized; // (each place is looked for again)
    themeChanged = resized = false;
    const found = [];
    for (const at of NAMES) {
      const held = frames.get(at);
      if (!show.includes(at) || fights.by.get(at)?.gaveUp) {
        drop(at);
        watch(at, null);
        continue;
      }
      // (most times: a look at whether it, and what it was put by, is still there)
      if (held && !anew && inPlace(held, held) && held.marks.every((e) => e.isConnected)) {
        found.push(at);
        continue;
      }
      const spot = PLACES[at](document);
      watch(at, spot?.watch);
      if (!spot) {
        drop(at);
        continue;
      }
      found.push(at);
      if (spot.fits === false) {
        drop(at);
        fights.by.delete(at); // (taken out here, not by Asana)
        continue;
      }
      const dark = isDark((spot.before ?? spot.after).parentNode);
      if (held && inPlace(held, spot) && held.dark === dark) {
        held.marks = spot.marks;
        continue;
      }
      const recolor = Boolean(held) && held.frame.isConnected && held.dark !== dark;
      drop(at);
      const was = asked.get(at);
      if (was?.page !== pageOf(at)) {
        if (document.visibilityState === "visible") ask(at); // (a page that is not seen waits until it is)
        continue;
      }
      if (was.state !== "yes") continue;
      const f = fightOf(at);
      if (f.puts > 0 && !recolor && fought(f)) {
        found.pop();
        watch(at, null);
        continue;
      }
      f.puts++;
      put(at, spot, dark);
    }
    mark(anew);
    tell(found);
  }

  // listKey is what the counts of the marks hold for: the project the address names
  // (opening a task before its list asks nothing). null when it names none: there is
  // nothing to ask about then, and no row has a mark.
  const listKey = () => /^(.*?\/project\/\d+)(?:\/|$)/.exec(location.pathname)?.[1] ?? null;

  // rowOf reads a row of a list: the number of its task, and what the mark goes after (what
  // the field of the name is in). null when it is not made as ROW says.
  function rowOf(row) {
    const name = only([...row.querySelectorAll(ROW.name)].filter((e) => e.localName === "textarea"));
    const gid = name && ROW.id.exec(name.getAttribute("id") ?? "")?.[1];
    const after = name?.parentNode;
    return gid && after && after !== row && row.contains(after) ? { gid, after } : null;
  }

  function unmark() {
    for (const held of badges.values()) held.span?.remove();
    badges.clear();
  }

  // mayMark turns the marks on or off. Off, none stays, and nothing is asked or kept.
  function mayMark(on) {
    if (marking === on) return;
    marking = on;
    ids?.disconnect();
    ids = null;
    if (!on) {
      unmark();
      counts = counting = null;
      return;
    }
    ids = new MutationObserver(schedule);
    ids.observe(document.body, { attributes: true, attributeFilter: ["id"], subtree: true });
  }

  // count asks how much is local on the tasks of the list in front.
  async function count(key) {
    const mine = { key };
    counting = mine;
    const got = await send({ type: "marks" });
    if (dead || counting !== mine) return;
    counting = null;
    if (!Array.isArray(got?.marks)) {
      // No answer (asagao failed or was asked too often, or the tab went on): what was
      // counted for this list before stays, and it is asked again soon. (Turned off or
      // hidden, the service worker says so, and nothing stays.)
      counts = { key, by: counts?.key === key ? counts.by : new Map(), at: Date.now() - ASK_AGAIN + MARKS_AGAIN };
    } else {
      // (changed while it was read: the answer may be the one from before, and is asked for again)
      counts = { key, at: mine.old ? -Infinity : Date.now(), by: new Map() };
      for (const m of got.marks.slice(0, MAX_MARKS)) {
        if (Array.isArray(m) && typeof m[0] === "string" && /^[0-9]{1,32}$/.test(m[0]) && Number.isSafeInteger(m[1]) && m[1] > 0) counts.by.set(m[0], m[1]);
      }
    }
    clearTimeout(timer);
    look();
  }

  // badge puts the mark of a row: the number n, after the name. Only a number is written
  // (append, with a text made of n here): nothing the service worker says is.
  function badge(after, n) {
    const dark = isDark(after.parentNode);
    const span = document.createElement("span");
    span.title = chrome.i18n.getMessage("inlineMarkTitle", [n > 99 ? "99+" : String(n)]);
    span.append(`\u2302 ${n > 99 ? "99+" : n}`);
    const style = {
      flex: "none",
      "margin-left": "6px",
      padding: "0 6px",
      "border-radius": "9px",
      font: "11px/18px sans-serif",
      "white-space": "nowrap",
      color: dark ? "#f0b3e3" : "#8a2f78",
      background: dark ? "#4a2a48" : "#f3d9ec",
    };
    for (const [k, v] of Object.entries(style)) span.style.setProperty(k, v);
    after.parentNode.insertBefore(span, after.nextElementSibling);
    return span;
  }

  // fighting tells whether a mark put at these times is one that is taken away each time.
  // (a time after now is from before the clock was set back, and does not count)
  const fighting = (puts, now) => MARK_FIGHTS.some((f) => puts.filter((t) => t <= now && now - t < f.within).length >= f.puts);

  // mark has each row of the list that is seen carry the mark of its own task, and no other:
  // Asana uses a row again for another task as the list is scrolled.
  function mark(anew) {
    if (!marking) return;
    if (anew) unmark(); // (in the colors of the theme)
    const key = listKey();
    if (counts && counts.key !== key) counts = null; // (another list: its counts are not these)
    const rows = [...document.querySelectorAll(ROW.row)].map((row) => [row, rowOf(row)]).filter(([, r]) => r);
    const old = !counts || Math.abs(Date.now() - counts.at) >= ASK_AGAIN;
    if (key === null) counting = null;
    else if (rows.length > 0 && old && counting?.key !== key && document.visibilityState === "visible") count(key);
    // The rows that went since the last look. One made anew for the same task at the same
    // time goes on with the count of its puts: it may be made anew because of the mark.
    const now = Date.now();
    const there = new Set(rows.map(([row]) => row));
    const went = new Map();
    for (const [row, held] of badges) {
      if (there.has(row)) continue;
      held.span?.remove();
      badges.delete(row);
      went.set(held.gid, held);
    }
    for (const [row, { gid, after }] of rows) {
      const n = counts?.by.get(gid);
      let held = badges.get(row);
      if (held && (held.gid !== gid || held.n !== n)) {
        held.span?.remove();
        badges.delete(row);
        held = null;
      }
      if (n === undefined) continue;
      if (held && (held.span === null || (held.span.isConnected && held.span.previousElementSibling === after))) continue;
      // (taken away, or not after the name any more; one that is taken away each time is given up)
      held?.span.remove();
      const before = held ?? went.get(gid);
      const puts = (before?.puts ?? []).slice(-MARK_FIGHTS.at(-1).puts);
      const over = before?.span === null || fighting(puts, now);
      badges.set(row, { gid, n, puts: over ? puts : [...puts, now], span: over ? null : badge(after, n) });
    }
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
      if (JSON.stringify(next) !== JSON.stringify(show)) for (const f of fights.by.values()) f.puts = 0;
      show = next;
      said = true;
      asked.clear(); // (what there is to show may have changed)
      mayMark(m.marks === true);
      if (counts) counts.at = -Infinity; // (asked anew; the marks stay until the answer)
      if (counting) counting.old = true;
      schedule();
    } else if (m?.type === "size" && frames.has(m.at) && Number.isInteger(m.height) && m.height >= 0 && m.height <= MAX_HEIGHT) {
      if (m.height > 0) return void frames.get(m.at).frame.style.setProperty("height", `${m.height}px`);
      // Nothing is shown there (any more): no frame stays. Another page is asked about at
      // once; the same one later (the answer would be the same).
      drop(m.at);
      const was = asked.get(m.at);
      asked.delete(m.at);
      if (was?.page === pageOf(m.at)) none(m.at);
      schedule();
    }
  });

  async function begin() {
    const got = await send({ type: "inline" });
    if (dead) return;
    // (what was said meanwhile is newer than this answer)
    if (!said) {
      show = places(got?.show);
      mayMark(got?.marks === true);
    }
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

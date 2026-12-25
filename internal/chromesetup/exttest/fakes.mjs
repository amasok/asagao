// Small stand-ins for Chrome and for a page, for the tests of the extension.

import { readFileSync } from "node:fs";

export function event() {
  const listeners = [];
  return {
    addListener: (f) => listeners.push(f),
    fire: (...args) => listeners.map((f) => f(...args)),
  };
}

// fakeStorage is a storage area shared by the pages of a browser. fail, when set, is thrown
// by what is named in it ("get", "set").
function fakeStorage(name, all) {
  const data = {};
  const area = {
    data,
    fail: {},
    async get(key) {
      if (area.fail.get) throw new Error("no storage");
      if (key === null) return structuredClone(data);
      return Object.fromEntries([key].flat().filter((k) => k in data).map((k) => [k, structuredClone(data[k])]));
    },
    async set(items) {
      if (area.fail.set) throw new Error("no storage");
      for (const [key, newValue] of Object.entries(items)) {
        const oldValue = data[key];
        data[key] = structuredClone(newValue);
        if (JSON.stringify(oldValue) !== JSON.stringify(newValue)) for (const c of all) c.storage.onChanged.fire({ [key]: { oldValue, newValue } }, name);
      }
    },
    async setAccessLevel(level) {
      area.access = level.accessLevel;
    },
    async remove(keys) {
      if (area.fail.remove) throw new Error("no storage");
      for (const key of [keys].flat()) {
        const oldValue = data[key];
        delete data[key];
        if (oldValue !== undefined) for (const c of all) c.storage.onChanged.fire({ [key]: { oldValue } }, name);
      }
    },
  };
  return area;
}

// ID is the id of the extension in the stand-ins; OWN is a page of it, as the sender of a
// message.
export const ID = "x";
export const OWN = { id: ID, origin: `chrome-extension://${ID}`, url: `chrome-extension://${ID}/panel.html` };

// fakeBrowser has pages that share its storage and hear each other's messages: open gives
// the chrome of one more. A message comes from chrome.sender, a page of the extension unless
// set otherwise.
export function fakeBrowser() {
  const all = [];
  const local = fakeStorage("local", all);
  const session = fakeStorage("session", all);
  return {
    local,
    session,
    open(options) {
      const chrome = fakeChrome(options);
      all.push(chrome);
      chrome.storage = { local, session, onChanged: event() };
      chrome.runtime.sendMessage = async (m) => {
        let answer;
        for (const c of all) if (c !== chrome) c.runtime.onMessage.fire(m, chrome.sender ?? OWN, (a) => (answer = a));
        return answer;
      };
      return chrome;
    },
  };
}

// fakeChrome keeps the ports that were opened and the messages posted to each. With host,
// each message is answered by what host(cmd, args) gives: its data, a string for an error of
// that code, or undefined for no answer.
export function fakeChrome({ ui = "ja", messages = {}, native, host } = {}) {
  const ports = [];
  const chrome = {
    ports,
    reloads: 0,
    tab: { id: 7, url: "https://app.asana.com/0/0/1200000000000001/f" },
    moved: [],
    opened: [],
    i18n: {
      getUILanguage: () => ui,
      getMessage: (name, args = []) => [messages[name] ?? name, ...args].join(" ").trim(),
    },
    tabs: {
      onActivated: event(),
      onUpdated: event(),
      onRemoved: event(),
      query: async () => [{ ...chrome.tab }],
      get: async () => ({ ...chrome.tab }),
      sendMessage: async () => undefined,
      update: async (id, change) => chrome.moved.push([id, change]),
      // the new tab is in front, and has no address yet
      create: async ({ url }) => {
        chrome.opened.push(url);
        chrome.tab = { id: chrome.tab.id + 1, url: "", pendingUrl: url };
      },
    },
    windows: { onFocusChanged: event(), getCurrent: async () => ({ id: 1 }) },
    storage: { local: fakeStorage("local", []), session: fakeStorage("session", []), onChanged: event() },
    runtime: {
      id: ID,
      onMessage: event(),
      sendMessage: async () => undefined,
      connectNative(name) {
        const port = {
          host: name,
          sent: [],
          disconnected: false,
          onMessage: event(),
          onDisconnect: event(),
          postMessage(m) {
            if (port.disconnected) throw new Error("Attempting to use a disconnected port object");
            port.sent.push(m);
            if (!host) return;
            const said = host(m.cmd, m.args, port);
            if (said === undefined) return;
            const res = typeof said === "string" ? { ok: false, error: { code: said } } : { ok: true, data: said };
            queueMicrotask(() => port.disconnected || port.onMessage.fire({ v: 3, id: m.id, ...res }));
          },
          disconnect() {
            port.disconnected = true;
          },
          // what Chrome does when the program ends
          die() {
            port.disconnected = true;
            port.onDisconnect.fire(port);
          },
        };
        ports.push(port);
        return port;
      },
      sendNativeMessage: native,
      reload: () => chrome.reloads++,
    },
  };
  return chrome;
}

// fakeDocument has the elements a page looks for, by id.
export function fakeDocument(ids) {
  const els = new Map(
    ids.map((id) => {
      const on = {};
      return [
        id,
        {
          dataset: { msg: id },
          hidden: false,
          textContent: "",
          addEventListener: (name, f) => (on[name] = f),
          click: () => on.click(),
          change: () => on.change(),
        },
      ];
    }),
  );
  return {
    documentElement: {},
    addEventListener() {},
    getElementById: (id) => els.get(id),
    querySelectorAll: () => [...els.values()],
  };
}

// Element is as much of an element as the views use. Its text is kept as text: whatever is
// in it makes no element.
class Element {
  constructor(tag) {
    this.tagName = tag;
    this.childNodes = [];
    this.dataset = {};
    this.attributes = {};
    this.className = "";
    this.hidden = false;
    this.style = {};
    this.scrollTop = 0;
    this.on = {};
    this.parentNode = null;
    if (tag === "textarea") this.value = "";
  }
  // take is n as a child of this one, taken out of where it was.
  take(n) {
    if (n === null || n === undefined) throw new Error("append of nothing: it would show the word");
    if (!(n instanceof Element)) return String(n);
    n.remove();
    n.parentNode = this;
    return n;
  }
  append(...nodes) {
    for (const n of nodes) this.childNodes.push(this.take(n));
  }
  replaceChildren(...nodes) {
    for (const c of this.childNodes) if (c instanceof Element) c.parentNode = null;
    this.childNodes = [];
    this.append(...nodes);
  }
  remove() {
    const from = this.parentNode;
    if (!from) return;
    from.childNodes.splice(from.childNodes.indexOf(this), 1);
    this.parentNode = null;
  }
  before(...nodes) {
    const all = this.parentNode.childNodes;
    for (const n of nodes) {
      const child = this.parentNode.take(n);
      all.splice(all.indexOf(this), 0, child);
    }
  }
  after(...nodes) {
    const all = this.parentNode.childNodes;
    let at = this;
    for (const n of nodes) {
      const child = this.parentNode.take(n);
      all.splice(all.indexOf(at) + 1, 0, child);
      at = child;
    }
  }
  // fire is something done to the element: by the user, unless the event says otherwise.
  fire(name, event = {}) {
    return this.on[name]?.({ isTrusted: true, preventDefault() {}, ...event });
  }
  setAttribute(k, v) {
    this.attributes[k] = v;
  }
  addEventListener(name, f) {
    this.on[name] = f;
  }
  focus() {}
  click() {
    return this.on.click({ isTrusted: true });
  }
  get textContent() {
    return this.childNodes.map((n) => (typeof n === "string" ? n : n.textContent)).join("");
  }
  set textContent(s) {
    this.childNodes = [String(s)];
  }
  // shown tells whether neither it nor what it is in is hidden.
  get shown() {
    return !this.hidden && (this.parentNode?.shown ?? true);
  }
  // seen is the text of what is shown in it.
  get seen() {
    return this.hidden ? "" : this.childNodes.map((n) => (typeof n === "string" ? n : n.seen)).join("");
  }
  // all are the elements in this one, itself not included.
  get all() {
    return this.childNodes.flatMap((n) => (n instanceof Element ? [n, ...n.all] : []));
  }
  querySelectorAll(tag) {
    return this.all.filter((e) => e.tagName === tag);
  }
}

// panelDocument is the document of panel.html.
export function panelDocument() {
  const body = new Element("body");
  const ids = { hide: "button", status: "span", tabs: "nav", notice: "div", main: "main", foot: "footer" };
  const els = new Map(Object.entries(ids).map(([id, tag]) => [id, new Element(tag)]));
  els.get("hide").hidden = els.get("tabs").hidden = true;
  body.append(...els.values());
  const on = {};
  const document = {
    body,
    documentElement: {},
    visibilityState: "visible",
    copied: [],
    getElementById: (id) => els.get(id),
    querySelectorAll: (q) => body.querySelectorAll(q),
    createElement: (tag) => new Element(tag),
    createElementNS: (_ns, tag) => new Element(tag),
    addEventListener: (name, f) => (on[name] = f),
    see(state) {
      document.visibilityState = state;
      on.visibilitychange();
    },
    // button is the one whose text has s.
    button: (s) => body.querySelectorAll("button").find((b) => b.shown && b.textContent.includes(s)),
  };
  document.defaultView = { navigator: { clipboard: { writeText: async (s) => document.copied.push(s) } } };
  return document;
}

// frameDocument is the document of inline.html, with its window: a frame right in a page of
// Asana, unless above (the origins of what it is in) or top says otherwise. resize is what
// the browser does when what is in main got that high.
export function frameDocument({ hash = "#task", above = ["https://app.asana.com"], top = {}, platform = "MacIntel" } = {}) {
  const body = new Element("body");
  const main = new Element("main");
  body.append(main);
  const on = {};
  const observed = [];
  const watched = []; // the IntersectionObservers: { f, options, of }
  const window = {
    top,
    location: { hash, ancestorOrigins: above },
    navigator: { platform },
    IntersectionObserver: class {
      constructor(f, options) {
        Object.assign(this, { f, options });
        watched.push(this);
      }
      observe(of) {
        this.of = of;
      }
    },
    ResizeObserver: class {
      constructor(f) {
        this.f = f;
      }
      observe() {
        observed.push(this.f);
      }
    },
  };
  if (top === "itself") window.top = window;
  const document = {
    body,
    main,
    documentElement: { dataset: {} },
    visibilityState: "visible",
    defaultView: window,
    getElementById: (id) => (id === "main" ? main : undefined),
    querySelectorAll: (q) => body.querySelectorAll(q),
    createElement: (tag) => new Element(tag),
    createElementNS: (_ns, tag) => new Element(tag),
    addEventListener: (name, f) => (on[name] = f),
    see(state) {
      document.visibilityState = state;
      on.visibilitychange();
    },
    resize(height) {
      main.getBoundingClientRect = () => ({ height });
      for (const f of observed) f([]);
    },
    watched,
    // sees is what the browser tells of what is watched: how much of it is in the window
    // (ratio), and whether nothing is over it (visible).
    sees(ratio, visible) {
      for (const w of watched) w.f([{ intersectionRatio: ratio, isVisible: visible }]);
    },
    button: (s) => body.querySelectorAll("button").find((b) => b.shown && b.textContent.includes(s)),
  };
  return document;
}

let workers = 0;

// fakeWorker makes chrome what the service worker has:
// icon has what is by the icon, alarms the alarms by name. started reads sw.js anew.
export function fakeWorker(chrome) {
  const w = { icon: { text: "", title: "" }, alarms: {}, opened: [], fail: {} };
  Object.assign(chrome.runtime, { onInstalled: event(), onStartup: event(), getURL: (p) => `chrome-extension://${ID}/${p}` });
  chrome.tabs.create = async ({ url }) => void w.opened.push(url);
  chrome.sidePanel = { setPanelBehavior: async (b) => void (w.behavior = b) };
  const set = (name, k) => async (o) => {
    if (w.fail[name]) throw new Error("fails");
    w.icon[k] = o[k];
  };
  chrome.action = {
    setBadgeText: set("text", "text"),
    setTitle: set("title", "title"),
    setBadgeBackgroundColor: async () => {},
    setBadgeTextColor: async () => {},
  };
  chrome.alarms = {
    onAlarm: event(),
    get: async (name) => w.alarms[name],
    create: async (name, a) => void (w.alarms[name] = { name, ...a }),
    clear: async (name) => delete w.alarms[name],
    clearAll: async () => void (w.alarms = {}),
  };
  w.started = async () => {
    globalThis.chrome = chrome;
    await import(`../extension/sw.js?${++workers}`);
    await settled();
  };
  return w;
}

// settled lets what was resolved run on.
export const settled = () => new Promise((resolve) => setImmediate(resolve));

// fakeTalk is the conversation of one task as asagao keeps it, for add_comment: add writes
// text when mine is how it stands, says nothing more when the comment after mine.last is
// that text already (it was written before), and else throws comment_changed
// (internal/cli/chrome_comment.go).
export function fakeTalk() {
  const talk = { comments: [] };
  talk.mine = () => ({ count: talk.comments.length, last: talk.comments.at(-1)?.gid ?? "" });
  talk.add = ({ text, mine }) => {
    const now = talk.mine();
    if (mine.count === now.count && mine.last === now.last) {
      talk.comments.push({ gid: `desk:${String(talk.comments.length + 1).padStart(16, "0")}`, text });
      return;
    }
    const at = mine.last === "" ? -1 : talk.comments.findIndex((c) => c.gid === mine.last);
    const known = mine.last === "" || at >= 0;
    if (known && talk.comments.length > at + 1 && talk.comments.at(-1).text === text) return;
    throw Object.assign(new Error("comment_changed"), { code: "comment_changed" });
  };
  return talk;
}

// sample is the data of an answer of the host, as its Go tests wrote it.
export const sample = (name) =>
  JSON.parse(readFileSync(new URL(`../../chromehost/testdata/${name}.json`, import.meta.url), "utf8")).data;

// realTexts are the messages of _locales, for fakeChrome's messages. Their one argument is
// put after them.
export function realTexts(lang) {
  const all = JSON.parse(readFileSync(new URL(`../extension/_locales/${lang}/messages.json`, import.meta.url), "utf8"));
  return Object.fromEntries(Object.entries(all).map(([k, v]) => [k, v.message]));
}

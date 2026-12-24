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
      return key in data ? { [key]: structuredClone(data[key]) } : {};
    },
    async set(items) {
      if (area.fail.set) throw new Error("no storage");
      for (const [key, newValue] of Object.entries(items)) {
        const oldValue = data[key];
        data[key] = structuredClone(newValue);
        if (JSON.stringify(oldValue) !== JSON.stringify(newValue)) for (const c of all) c.storage.onChanged.fire({ [key]: { oldValue, newValue } }, name);
      }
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

// fakeBrowser has pages that share its storage and hear each other's messages: open gives
// the chrome of one more.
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
        for (const c of all) if (c !== chrome) c.runtime.onMessage.fire(m, {}, (a) => (answer = a));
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
      query: async () => [{ ...chrome.tab }],
      update: async (id, change) => chrome.moved.push([id, change]),
      // the new tab is in front, and has no address yet
      create: async ({ url }) => {
        chrome.opened.push(url);
        chrome.tab = { id: chrome.tab.id + 1, url: "", pendingUrl: url };
      },
    },
    windows: { onFocusChanged: event() },
    storage: { local: fakeStorage("local", []), session: fakeStorage("session", []), onChanged: event() },
    runtime: {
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
            queueMicrotask(() => port.disconnected || port.onMessage.fire({ v: 1, id: m.id, ...res }));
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
    this.scrollTop = 0;
    this.on = {};
  }
  append(...nodes) {
    for (const n of nodes) {
      if (n === null || n === undefined) throw new Error("append of nothing: it would show the word");
      this.childNodes.push(n instanceof Element ? n : String(n));
    }
  }
  replaceChildren(...nodes) {
    this.childNodes = [];
    this.append(...nodes);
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
    button: (s) => body.querySelectorAll("button").find((b) => !b.hidden && b.textContent.includes(s)),
  };
  document.defaultView = { navigator: { clipboard: { writeText: async (s) => document.copied.push(s) } } };
  return document;
}

let workers = 0;

// fakeWorker makes chrome what the service worker has:
// icon has what is by the icon, alarms the alarms by name. started reads sw.js anew.
export function fakeWorker(chrome) {
  const w = { icon: { text: "", title: "" }, alarms: {}, opened: [], fail: {} };
  Object.assign(chrome.runtime, { onInstalled: event(), onStartup: event(), getURL: (p) => `chrome-extension://x/${p}` });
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

// sample is the data of an answer of the host, as its Go tests wrote it.
export const sample = (name) =>
  JSON.parse(readFileSync(new URL(`../../chromehost/testdata/${name}.json`, import.meta.url), "utf8")).data;

// realTexts are the messages of _locales, for fakeChrome's messages. Their one argument is
// put after them.
export function realTexts(lang) {
  const all = JSON.parse(readFileSync(new URL(`../extension/_locales/${lang}/messages.json`, import.meta.url), "utf8"));
  return Object.fromEntries(Object.entries(all).map(([k, v]) => [k, v.message]));
}

// A small stand-in for a page of Asana, for the tests of the content script (inline.js): the
// classes and the nesting of the detail of a task, of the page of a project and of the
// sidebar, and the rows of a list, as Asana's page has them, and no more of a DOM than the
// script uses. The names and the numbers are made up.

import { readFileSync } from "node:fs";
import vm from "node:vm";

import { ID, event } from "./fakes.mjs";

class Node {
  constructor(document, tag, className = "", attrs = {}) {
    this.ownerDocument = document;
    this.tagName = tag;
    this.className = className;
    this.attrs = attrs;
    this.children = [];
    this.parentNode = null;
    this.shown = true;
    this.width = 240;
    this.style = { setProperty: (k, v) => void (this.style[k] = v) };
    this.texts = []; // the texts appended to it
  }
  get classList() {
    return { contains: (c) => this.className.split(" ").includes(c) };
  }
  get localName() {
    return this.tagName;
  }
  getAttribute(k) {
    return this.attrs[k] ?? null;
  }
  // (as the page does it: those who watch that attribute hear of it)
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    for (const o of this.ownerDocument.observers) if (o.options.attributes && o.options.subtree && o.options.attributeFilter.includes(k)) o.f([]);
  }
  getBoundingClientRect() {
    return { width: this.getClientRects().length > 0 ? this.width : 0 };
  }
  // resize is what the browser does when the element gets that wide.
  resize(width) {
    this.width = width;
    for (const o of this.ownerDocument.resizes) if (o.targets.includes(this)) o.f([]);
  }
  // (seen unless it, or something it is in, is not shown)
  getClientRects() {
    for (let e = this; e; e = e.parentNode) if (!e.shown) return [];
    return this.isConnected ? [{}] : [];
  }
  get isConnected() {
    for (let e = this; e; e = e.parentNode) if (e === this.ownerDocument.body) return true;
    return false;
  }
  contains(other) {
    for (let e = other; e; e = e.parentNode) if (e === this) return true;
    return false;
  }
  get all() {
    return this.children.flatMap((c) => [c, ...c.all]);
  }
  // (only ".Class" and "a", which is all the script asks for)
  querySelectorAll(q) {
    if (q === "a") return this.all.filter((e) => e.tagName === "a");
    if (!/^\.[\w-]+$/.test(q)) throw new Error(`the stand-in knows no ${q}`);
    return this.all.filter((e) => e.classList.contains(q.slice(1)));
  }
  get nextElementSibling() {
    const among = this.parentNode?.children ?? [];
    return among[among.indexOf(this) + 1] ?? null;
  }
  get previousElementSibling() {
    const among = this.parentNode?.children ?? [];
    return among[among.indexOf(this) - 1] ?? null;
  }
  // (before null: at the end)
  insertBefore(node, before) {
    node.remove();
    const at = before === null ? this.children.length : this.children.indexOf(before);
    if (at < 0) throw new Error("not a child");
    this.children.splice(at, 0, node);
    node.parentNode = this;
    this.ownerDocument.changed();
  }
  append(...nodes) {
    for (const n of nodes) {
      if (typeof n === "string") {
        this.texts.push(n);
        continue;
      }
      n.remove();
      this.children.push(n);
      n.parentNode = this;
    }
    this.ownerDocument.changed();
    return this;
  }
  remove() {
    if (!this.parentNode) return;
    this.parentNode.children.splice(this.parentNode.children.indexOf(this), 1);
    this.parentNode = null;
    this.ownerDocument.changed();
  }
  replaceWith(node) {
    this.parentNode.insertBefore(node, this);
    this.remove();
  }
  // copy is this with all in it, but the frames.
  copy() {
    const c = new Node(this.ownerDocument, this.tagName, this.className, { ...this.attrs });
    for (const child of this.children) {
      if (child.tagName === "iframe") continue;
      const cc = child.copy();
      c.children.push(cc);
      cc.parentNode = c;
    }
    return c;
  }
  // drawn is this and all in it as a text, the frames left out: what Asana's page is.
  drawn() {
    if (this.tagName === "iframe") return "";
    return `<${this.tagName} ${this.className} ${JSON.stringify(this.attrs)} ${JSON.stringify(this.style)}>${this.children.map((c) => c.drawn()).join("")}</>`;
  }
}

// OPENED are the ways a task is opened in Asana, each with what is around its detail.
export const OPENED = {
  pane: ["FullWidthPageStructureWithDetailsOverlay-detailsOverlay"],
  full: ["FullWidthPageStructureWithDetailsOverlay-fullWidth", "TaskPaneFullScreen"],
  board: ["BoardBody", "BoardCardDetails-overlay"],
  inbox: ["InboxPanesOrEmptyState-detailsPane", "InboxPanesOrEmptyState-pane"],
};

// ROWS are the numbers of the tasks of the rows of the list, from the top.
export const ROWS = ["1200000000000001", "1200000000000002", "1200000000000003"];

// asanaPage is a page with the sidebar, the list of a project (three rows) and the detail of
// one task, opened so. It has find(".Class") for the first element of a class, frames() for the
// frames in it, and drawn() for all but those.
export function asanaPage(opened = "pane") {
  const observers = [];
  const resizes = [];
  const document = {
    resizes,
    visibilityState: "visible",
    color: "rgb(30, 31, 33)",
    on: {},
    changed: () => observers.filter((o) => o.options.childList).forEach((o) => o.f([])),
    createElement: (tag) => new Node(document, tag),
    addEventListener: (name, f) => (document.on[name] = f),
    querySelectorAll: (q) => document.body.querySelectorAll(q),
    find: (q) => document.body.querySelectorAll(q)[0],
    frames: () => document.body.all.filter((e) => e.tagName === "iframe"),
    rows: () => document.body.querySelectorAll(".SpreadsheetRow"),
    spans: () => document.body.all.filter((e) => e.tagName === "span"),
    drawn: () => document.body.drawn(),
    // theme is what Asana does when the user changes its theme.
    theme(dark, color = dark ? "rgb(245, 244, 243)" : "rgb(30, 31, 33)") {
      document.color = color;
      document.body.className = `DesignTokenThemeSelectors-theme--${dark ? "dark" : "light"}Mode`;
      observers.filter((o) => o.options.attributes && o.options.attributeFilter.includes("class")).forEach((o) => o.f([]));
    },
    see(state) {
      document.visibilityState = state;
      document.on.visibilitychange?.();
    },
  };
  const h = (tag, className, attrs, ...children) => new Node(document, tag, className, attrs ?? {}).append(...children);
  document.h = h;
  document.body = new Node(document, "body", "DesignTokenThemeSelectors-theme--lightMode");
  const pane = h(
    "div",
    "TaskPane",
    { role: "dialog" },
    h("div", "TaskPaneToolbar"),
    h(
      "div",
      "TaskPaneBody DynamicBorderScrollable",
      null,
      h("div", "TaskPane-titleRow"),
      h("div", "TaskPaneFields"),
      h("div", "TaskPane-descriptionRow"),
      h("div", "TaskPaneSubtasks", null, h("div", "SubtaskGrid")),
      h("div", "TaskPane-feed", null, h("div", "TaskStoryFeed"), h("div", "TaskStoryFeed-blockStory")),
    ),
    h("div", "TaskPane-footerContainer", null, h("div", "TaskPaneFooter", null, h("div", "CommentComposer"))),
  );
  const around = OPENED[opened].reduceRight((inside, c) => h("div", c, null, inside), pane);
  // A row of the list: the field of the name, whose id ends in the number of the task, is
  // somewhere in it (what is between the two is not copied), with the other cells after it.
  const row = (gid) =>
    h("div", "SpreadsheetRow DraggableSpreadsheetTaskRow", null, h("div", "", null, h("div", "", null, h("textarea", "SpreadsheetTaskName-input", { id: `a.1_2_${gid}` }))), h("div", ""));
  const link = (href) => h("a", "SidebarNavigationLinkCard", { href });
  document.body.append(
    h(
      "div",
      "SidebarModesSection",
      null,
      h("nav", "SidebarCollapsibleSection", null, link("/1/1/home"), link("/1/1/inbox")),
      h("nav", "SidebarCollapsibleSection SidebarProjectsSection", null, link("/1/1/project/9/list"), link("/1/1/project/10/list")),
      h("div", "SidebarTeamsSection"),
    ),
    h("div", "FullWidthPageStructureWithDetailsOverlay-mainContent", null, h("div", "PageToolbarStructure"), h("div", "SpreadsheetGridScroller", null, ...ROWS.map(row))),
    around,
  );

  class MutationObserver {
    constructor(f) {
      this.f = f;
    }
    observe(target, options) {
      if (target !== document.body) throw new Error("only body is watched");
      this.options = options;
      observers.push(this);
    }
    disconnect() {
      observers.splice(observers.indexOf(this), 1);
    }
  }
  // (how wide an element is, is watched: resize of the element says that it changed)
  class ResizeObserver {
    constructor(f) {
      this.f = f;
      this.targets = [];
      resizes.push(this);
    }
    observe(target) {
      this.targets.push(target);
    }
    disconnect() {
      resizes.splice(resizes.indexOf(this), 1);
    }
  }
  document.observers = observers;
  document.MutationObserver = MutationObserver;
  document.ResizeObserver = ResizeObserver;
  return document;
}

const source = readFileSync(new URL("../extension/inline.js", import.meta.url), "utf8");

// scriptChrome is Chrome as a content script has it. Each message it sends is kept in sent
// and answered by answer(m); heard is all that came to it, answers included.
export function scriptChrome(answer = () => undefined) {
  const chrome = {
    sent: [],
    heard: [],
    runtime: {
      id: ID,
      onMessage: event(),
      getURL: (p) => `chrome-extension://dynamic/${p}`,
      async sendMessage(m) {
        if (!chrome.runtime.id) throw new Error("Extension context invalidated.");
        const told = JSON.parse(JSON.stringify(m));
        chrome.sent.push(told);
        const got = await answer(told);
        chrome.heard.push(got);
        return got;
      },
    },
    i18n: { getMessage: (k) => k },
    // tell is a message of the service worker.
    tell(m, sender = { id: ID }) {
      chrome.heard.push(m);
      chrome.runtime.onMessage.fire(m, sender, () => {});
    },
  };
  return chrome;
}

// runInline runs the content script in document, at the address url, which the test may
// change (page.location). The timers and the clock are the test's.
export function runInline(document, chrome, url) {
  const location = new URL(url);
  vm.runInNewContext(source, {
    document,
    chrome,
    location,
    MutationObserver: document.MutationObserver,
    ResizeObserver: document.ResizeObserver,
    getComputedStyle: () => ({ color: document.color }),
    setTimeout: (...a) => setTimeout(...a),
    clearTimeout: (t) => clearTimeout(t),
    Date: { now: () => Date.now() },
  });
  return location;
}

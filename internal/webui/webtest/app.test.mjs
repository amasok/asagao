// The page of asagao web (assets/app.js) over a small document of its own and a server's
// answers: what is chosen to be approved, and what the dialog before the passkey says.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import vm from "node:vm";

const code = readFileSync(new URL("../assets/app.js", import.meta.url), "utf8");
const A = "apv_aaaaaaaaaaaaaaaaaaaa";
const B = "apv_bbbbbbbbbbbbbbbbbbbb";

class Element {
  childNodes = [];
  dataset = {};
  on = {};
  hidden = false;
  appendChild(e) {
    this.childNodes.push(e);
    return e;
  }
  removeChild(e) {
    this.childNodes.splice(this.childNodes.indexOf(e), 1);
  }
  get firstChild() {
    return this.childNodes[0];
  }
  get textContent() {
    return this.childNodes.map((n) => (typeof n === "string" ? n : n.textContent)).join("");
  }
  set textContent(s) {
    this.childNodes = [String(s)];
  }
  addEventListener(name, f) {
    this.on[name] = f;
  }
  showModal() {
    this.open = true;
  }
}

const calm = async () => {
  for (let i = 0; i < 10; i++) await new Promise((ok) => setImmediate(ok));
};

// open opens the page at path; begun are the screens its begins chose.
async function open(path, state = null) {
  const ids = new Map();
  const by = (id) => ids.get(id) ?? ids.set(id, new Element()).get(id);
  const begun = [];
  const window = { PublicKeyCredential: class {}, addEventListener: (name, f) => (window[name] = f) };
  const location = { pathname: path };
  const history = {
    state,
    pushState(state, _title, to) {
      history.state = state;
      location.pathname = to;
    },
  };
  let ready;
  const answer = (path, body) => {
    if (path === "/api/approvals") return { items: [A, B].map((id) => ({ id, approvable: true, summary: "コメント: 直す", ops: 1 })) };
    if (path === "/api/screens") return { screen: "s-" + body.approval, fingerprint: "f", content: { entries: [] }, edit: [] };
    begun.push(body.screens);
    const items = body.screens.map((s) => ({ approval: s.slice(2), summary: "コメント: 直す", fingerprint: "f", heads: ["<b>本文</b> " + s] }));
    return { begin: "b", items, excluded: [] };
  };
  vm.runInNewContext(code, {
    document: {
      documentElement: { lang: "ja" },
      getElementById: by,
      querySelector: () => ({ getAttribute: () => "csrf" }),
      querySelectorAll: () => [],
      createElement: () => new Element(),
      createTextNode: (s) => s,
      addEventListener: (_, f) => (ready = f),
    },
    window,
    navigator: { credentials: {} },
    location,
    history,
    fetch: async (path, opt) => ({ ok: true, json: async () => answer(path, opt.body && JSON.parse(opt.body)) }),
    setInterval: () => 0,
  });
  ready();
  await calm();
  const row = (i) => by("list-body").childNodes[i].childNodes;
  return {
    by,
    begun,
    location,
    history,
    check: (i) => row(i)[0].childNodes[0],
    async look(i) {
      row(i).at(-1).childNodes[0].on.click();
      await calm();
    },
    async press(id, event = "click") {
      by(id).on[event]();
      await calm();
    },
    async goTo(path) {
      location.pathname = path;
      window.popstate();
      await calm();
    },
  };
}

test("looking at an approval from the list does not choose it", async () => {
  const p = await open("/");
  await p.look(0);
  assert.equal(p.location.pathname, "/a/" + A);
  assert.equal(p.by("detail-pick").checked, false);
  assert.equal(p.by("detail-pick").disabled, false);
  await p.press("back");
  assert.equal(p.check(0).checked, false);
  assert.equal(p.check(0).disabled, false); // (it may be chosen now)
  assert.equal(p.by("approve").disabled, true);
  await p.goTo("/a/" + B); // back and forward of the browser
  assert.equal(p.by("detail-pick").checked, false);
  assert.equal(p.by("approve").disabled, true);
});

test("one opened from the list is not chosen by reading its page again", async () => {
  const p = await open("/");
  await p.look(0);
  const again = await open(p.location.pathname, p.history.state);
  assert.equal(again.by("detail-pick").checked, false);
  assert.equal(again.by("approve").disabled, true);
});

test("one chosen on its screen is approved alone", async () => {
  const p = await open("/");
  await p.look(0);
  await p.press("back");
  await p.look(1);
  p.by("detail-pick").checked = true;
  await p.press("detail-pick", "change");
  await p.press("approve");
  assert.equal(JSON.stringify(p.begun), JSON.stringify([["s-" + B]]));
  assert.equal(p.by("confirm").open, true);
});

test("one opened by its URL is chosen from the start", async () => {
  const p = await open("/a/" + A);
  assert.equal(p.by("detail-pick").checked, true);
  await p.press("approve");
  assert.equal(JSON.stringify(p.begun), JSON.stringify([["s-" + A]]));
});

test("the dialog says how the text of each starts, as text", async () => {
  const p = await open("/");
  for (const i of [0, 1]) {
    await p.look(i);
    p.by("detail-pick").checked = true;
    await p.press("detail-pick", "change");
    await p.press("back");
  }
  await p.press("approve");
  const lines = p.by("confirm-list").childNodes.map((li) => li.childNodes.at(-1).textContent);
  assert.deepEqual(lines, ["<b>本文</b> s-" + A, "<b>本文</b> s-" + B]);
});

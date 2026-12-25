// The marks of the rows of a list (inline.js; Issue #436, design-view.md 3): only with the
// setting, each row has the count of its own task and no other, and nothing else is written.
import assert from "node:assert/strict";
import { beforeEach, mock, test } from "node:test";

import { ROWS, asanaPage, runInline, scriptChrome } from "./asana.mjs";
import { settled } from "./fakes.mjs";

const LIST = "https://app.asana.com/1/1/project/9/list";
const [FIRST, SECOND, THIRD] = ROWS;

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-25T09:00:00Z") });
});

async function after(ms) {
  for (let left = ms; left > 0; left -= 100) {
    mock.timers.tick(Math.min(left, 100));
    await settled();
  }
}

// open runs the script in a page of Asana with the list of a project. say has what the
// service worker answers: on, whether the rows may have marks, and marks, the counts.
async function open({ url = LIST, change = () => {}, say = {} } = {}) {
  const page = asanaPage();
  change(page);
  const worker = { on: true, marks: [[FIRST, 4]], ...say };
  const chrome = scriptChrome((m) => (m.type === "inline" ? { show: [], marks: worker.on } : m.type === "marks" ? { marks: worker.marks } : undefined));
  chrome.i18n.getMessage = (k, args = []) => [k, ...args].join(" ");
  const before = page.drawn();
  const location = runInline(page, chrome, url);
  await after(300);
  const asked = () => chrome.sent.filter((m) => m.type === "marks").length;
  // marks are the texts of the marks, by the number of the task of the row each is in.
  const marks = () =>
    Object.fromEntries(
      page.spans().map((span) => {
        const row = page.rows().find((r) => r.contains(span));
        return [row.querySelectorAll(".SpreadsheetTaskName-input")[0].getAttribute("id").split("_").at(-1), span.texts.join("")];
      }),
    );
  // name is the field of the name of the i-th row.
  const name = (i) => page.rows()[i].querySelectorAll(".SpreadsheetTaskName-input")[0];
  return { page, chrome, worker, before, location, asked, marks, name };
}

test("at first the rows have no mark: nothing is asked, and the page is as it was", async () => {
  for (const on of [false, undefined, "true", 1]) {
    const p = await open({ say: { on } });
    await after(120_000);
    p.page.rows()[0].setAttribute("id", "row");
    await after(1000);
    assert.equal(p.page.spans().length, 0, String(on));
    assert.equal(p.asked(), 0, String(on));
    assert.deepEqual(p.chrome.sent.map((m) => m.type), ["inline", "placed"], String(on));
    assert.equal(p.page.observers.length, 2, String(on)); // (the ids are not watched either)
  }
});

test("with the setting, the row of a task with something local has its count after the name, and no other row", async () => {
  const p = await open();
  assert.equal(p.asked(), 1);
  assert.deepEqual(p.chrome.sent.find((m) => m.type === "marks"), { type: "marks" });
  const [span, ...more] = p.page.spans();
  assert.equal(more.length, 0);
  assert.deepEqual(span.texts, ["\u2302 4"]);
  assert.equal(span.title, "inlineMarkTitle 4");
  assert.equal(span.previousElementSibling, p.name(0).parentNode); // right after what the name is in
  assert.ok(p.page.rows()[0].contains(span));
  assert.equal(span.style.color, "#8a2f78");
  assert.equal(p.page.frames().length, 0);
  // the mark aside, the page is as it was; taken away with the setting, all of it is
  p.chrome.tell({ type: "inline", show: [], marks: false });
  await after(300);
  assert.equal(p.page.spans().length, 0);
  assert.equal(p.page.drawn(), p.before);
  assert.equal(p.page.observers.length, 2);
  // (and nothing more is asked while it is off)
  await after(120_000);
  p.name(1).setAttribute("id", `a.1_2_${FIRST}`);
  await after(1000);
  assert.equal(p.asked(), 1);
  assert.equal(p.page.spans().length, 0);
});

test("a row used again for another task loses the mark of the one before, and gets its own", async () => {
  const p = await open({ say: { marks: [[FIRST, 4], [THIRD, 120]] } });
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 4", [THIRD]: "\u2302 99+" });
  assert.equal(p.page.spans()[1].title, "inlineMarkTitle 99+");
  // scrolled: Asana writes other tasks into the same rows (only the id of the field changes)
  const rows = p.page.rows();
  p.name(0).setAttribute("id", "a.1_2_1200000000000004");
  p.name(1).setAttribute("id", `a.1_2_${FIRST}`);
  p.name(2).setAttribute("id", `a.1_2_${SECOND}`);
  await after(300);
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 4" });
  assert.ok(rows[1].contains(p.page.spans()[0]) && p.page.spans().length === 1);
  // a row taken out of the page, and one put in
  rows[1].remove();
  await after(300);
  assert.equal(p.page.spans().length, 0);
  p.page.find(".SpreadsheetGridScroller").append(rows[1]);
  await after(300);
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 4" });
  assert.equal(p.asked(), 1); // (all of that from the one answer)
  // each row has one mark at most, however often the page changes
  for (let i = 0; i < 10; i++) {
    p.page.body.append(p.page.h("div", "Toast"));
    await after(300);
  }
  assert.equal(p.page.spans().length, 1);
});

test("a row that is not made as expected has no mark, and the page is as it was", async () => {
  const shapes = {
    "the field of the name is no textarea": (p) => (p.find(".SpreadsheetTaskName-input").tagName = "input"),
    "no field of the name": (p) => (p.find(".SpreadsheetTaskName-input").className = "SpreadsheetTaskName-field"),
    "two fields of the name": (p) => p.find(".SpreadsheetTaskName-input").parentNode.append(p.find(".SpreadsheetTaskName-input").copy()),
    "the field is right in the row": (p) => p.find(".SpreadsheetRow").append(p.find(".SpreadsheetTaskName-input")),
    "the row has another name": (p) => (p.find(".SpreadsheetRow").className = "GridRow"),
    "no id": (p) => (p.find(".SpreadsheetTaskName-input").attrs = {}),
    "the id is the number alone": (p) => (p.find(".SpreadsheetTaskName-input").attrs.id = FIRST),
    "the id ends otherwise": (p) => (p.find(".SpreadsheetTaskName-input").attrs.id = `a.1_2_${FIRST}_x`),
    "the id has no number at the end": (p) => (p.find(".SpreadsheetTaskName-input").attrs.id = "a.1_2_name"),
    "the id has a number too long": (p) => (p.find(".SpreadsheetTaskName-input").attrs.id = `a.1_2_${"1".repeat(33)}`),
  };
  for (const [name, change] of Object.entries(shapes)) {
    const p = await open({ change });
    await after(1000);
    assert.equal(p.page.spans().length, 0, name);
    assert.equal(p.page.drawn(), p.before, name);
  }
  // a list with no row at all is not asked about
  const p = await open({ change: (page) => page.rows().forEach((r) => r.remove()) });
  assert.equal(p.asked(), 0);
});

test("only numbers are written: whatever the answer has besides is not", async () => {
  const marks = [
    [SECOND, "3"],
    [SECOND, 2.5],
    [SECOND, 0],
    [SECOND, -1],
    [SECOND, Number.MAX_VALUE],
    [SECOND],
    { 0: SECOND, 1: 3 },
    [1200000000000002, 3],
    [`${SECOND} `, 3],
    null,
    [FIRST, 7, "ログイン画面の文言を直す", { text: "返事を待っています" }],
  ];
  const p = await open({ say: { marks } });
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 7" });
  const [span] = p.page.spans();
  assert.deepEqual([span.texts, span.title, span.children.length, Object.keys(span.attrs)], [["\u2302 7"], "inlineMarkTitle 7", 0, []]);
  for (const bad of [null, "all", { [FIRST]: 3 }, 7]) {
    const q = await open({ say: { marks: bad } });
    assert.equal(q.page.spans().length, 0, JSON.stringify(bad));
  }
  // more than a list is given are not taken
  const many = await open({ say: { marks: [...Array.from({ length: 100 }, (_, i) => [String(5000 + i), 1]), [FIRST, 2]] } });
  assert.equal(many.page.spans().length, 0);
});

test("the counts are of the list in front: another project is asked about, a task opened before the list is not", async () => {
  const p = await open();
  p.location.pathname = "/1/1/project/9/task/1200000000000002";
  p.page.body.append(p.page.h("div", "Toast"));
  await after(1000);
  assert.equal(p.asked(), 1);
  assert.equal(p.page.spans().length, 1);
  // another project: the marks go at once, before the answer, and come with it
  let give;
  p.chrome.runtime.sendMessage = async (m) => {
    p.chrome.sent.push(m);
    return m.type === "marks" ? new Promise((resolve) => (give = resolve)) : undefined;
  };
  p.location.pathname = "/1/1/project/10/list";
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.asked(), 2);
  assert.equal(p.page.spans().length, 0);
  // (an answer that comes after the page went on is for no list)
  const late = give;
  p.location.pathname = "/1/1/project/11/list";
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.asked(), 3);
  late({ marks: [[FIRST, 9], [SECOND, 9]] });
  await after(300);
  assert.equal(p.page.spans().length, 0);
  give({ marks: [[SECOND, 1]] });
  await after(300);
  assert.deepEqual(p.marks(), { [SECOND]: "\u2302 1" });
});

test("the counts are asked for again after a while, when something local changed, and not while the page is not seen", async () => {
  const p = await open();
  await after(59_000);
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.asked(), 1);
  // after a minute, when the page changes next: until the answer the marks stay
  p.worker.marks = [[SECOND, 2]];
  await after(1000);
  assert.equal(p.asked(), 1);
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.asked(), 2);
  assert.deepEqual(p.marks(), { [SECOND]: "\u2302 2" });
  // the service worker says that something changed
  p.worker.marks = [[SECOND, 3]];
  p.chrome.tell({ type: "inline", show: [], marks: true });
  await after(300);
  assert.equal(p.asked(), 3);
  assert.deepEqual(p.marks(), { [SECOND]: "\u2302 3" });
  assert.equal(p.page.spans().length, 1);
  // not seen: asked when it is seen again
  p.page.see("hidden");
  p.chrome.tell({ type: "inline", show: [], marks: true });
  await after(120_000);
  assert.equal(p.asked(), 3);
  p.worker.marks = [];
  p.page.see("visible");
  await after(300);
  assert.equal(p.asked(), 4);
  assert.equal(p.page.spans().length, 0);
  // no answer (asagao failed, or the tab went on while it read): what was counted stays,
  // and it is asked again soon, not a minute later
  p.worker.marks = [[FIRST, 1]];
  p.chrome.tell({ type: "inline", show: [], marks: true });
  await after(300);
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 1" });
  p.worker.marks = undefined;
  p.chrome.tell({ type: "inline", show: [], marks: true });
  await after(300);
  assert.equal(p.asked(), 6);
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 1" });
  await after(5000);
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.asked(), 6);
  p.worker.marks = [[FIRST, 2]];
  await after(5000);
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.asked(), 7);
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 2" });
  // with no answer from the first, there is no mark, and it is asked again as soon
  const q = await open({ say: { marks: undefined } });
  assert.deepEqual([q.asked(), q.page.spans().length], [1, 0]);
  q.worker.marks = [[FIRST, 3]];
  await after(10_000);
  q.page.body.append(q.page.h("div", "Toast"));
  await after(300);
  assert.deepEqual([q.asked(), q.marks()], [2, { [FIRST]: "\u2302 3" }]);
});

test("something local changed while the counts were read: they are asked for once more", async () => {
  const p = await open();
  const gives = [];
  p.chrome.runtime.sendMessage = async (m) => {
    p.chrome.sent.push(m);
    return m.type === "marks" ? new Promise((resolve) => gives.push(resolve)) : undefined;
  };
  p.chrome.tell({ type: "inline", show: [], marks: true });
  await after(300);
  assert.equal(gives.length, 1);
  p.chrome.tell({ type: "inline", show: [], marks: true }); // (changed again: the answer under way may be the older)
  await after(300);
  assert.equal(gives.length, 1);
  gives[0]({ marks: [[FIRST, 5]] });
  await after(300);
  assert.equal(gives.length, 2);
  gives[1]({ marks: [[FIRST, 6]] });
  await after(1000);
  assert.deepEqual([gives.length, p.marks()], [2, { [FIRST]: "\u2302 6" }]);
});

test("a list of no project (as \"my tasks\") is not asked about, however many tasks are opened in it", async () => {
  const p = await open({ url: "https://app.asana.com/1/1/task/1200000000000001" });
  for (const path of ["/1/1/task/1200000000000002", "/0/9/list", "/1/1/inbox/2/item/3", "/1/1/projects/9/list", "/1/1/project/x9/list"]) {
    p.location.pathname = path;
    p.page.body.append(p.page.h("div", "Toast"));
    await after(1000);
  }
  assert.deepEqual([p.asked(), p.page.spans().length], [0, 0]);
  // from a project to such a list: the marks of the project go
  p.location.pathname = "/1/1/project/9/list";
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.deepEqual([p.asked(), p.page.spans().length], [1, 1]);
  p.location.pathname = "/1/1/task/1200000000000001";
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.deepEqual([p.asked(), p.page.spans().length], [1, 0]);
});

test("a mark that is taken away each time is given up for that row; one moved is put back after the name", async () => {
  const p = await open();
  const first = p.page.spans()[0];
  p.page.rows()[0].append(first); // (moved to the end of the row)
  await after(300);
  assert.equal(p.page.spans().length, 1);
  assert.equal(p.page.spans()[0].previousElementSibling, p.name(0).parentNode);
  let puts = 2;
  for (let i = 0; i < 10 && p.page.spans().length > 0; i++, puts++) {
    p.page.spans()[0].remove();
    await after(300);
  }
  assert.equal(puts, 6); // (put five times in all)
  assert.equal(p.page.spans().length, 0);
  assert.equal(p.page.drawn(), p.before);
  // the row used for another task is tried anew
  p.name(0).setAttribute("id", `a.1_2_${SECOND}`);
  p.name(1).setAttribute("id", `a.1_2_${FIRST}`);
  await after(300);
  assert.deepEqual(p.marks(), { [FIRST]: "\u2302 4" });
});

test("the marks follow the theme, and go when the extension is gone or says nothing may be shown", async () => {
  const p = await open();
  p.page.theme(true);
  await after(300);
  assert.deepEqual(p.page.spans().map((s) => [s.style.color, s.style.background]), [["#f0b3e3", "#4a2a48"]]);
  assert.equal(p.asked(), 1);
  // from somebody else: nothing changes
  p.chrome.tell({ type: "inline", show: [], marks: false }, { id: "another" });
  await after(300);
  assert.equal(p.page.spans().length, 1);
  p.chrome.runtime.id = undefined; // (the extension was loaded again)
  p.page.body.append(p.page.h("div", "Toast"));
  await after(300);
  assert.equal(p.page.spans().length, 0);
  assert.equal(p.page.observers.length, 0);
});

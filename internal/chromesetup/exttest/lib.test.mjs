import assert from "node:assert/strict";
import { test } from "node:test";

import { ago, approveCommand, badge, checkPage, checkQueue, checkTurn, isBlank, isHidden, listed, pageURL, pullURL, screenOf, showCommand, showsTask, tally, taskURL, turnList } from "../extension/lib.js";
import { sample } from "./fakes.mjs";

const page = (name) => checkPage(sample(name));

test("each state of design-panel.md 5 is one screen, the first that is the case", () => {
  const error = (code, supported) => ({ code, supported, known: 1 });
  const task = page("page-task");
  const of = (o) => screenOf({ hidden: false, synced: true, page: task, ...o });
  for (const [want, given] of [
    ["hidden", { hidden: true, error: error("unreachable"), synced: false, page: null }],
    ["unreachable", { error: error("unreachable") }],
    ["old_asagao", { error: error("new_store") }],
    ["old_asagao", { error: error("protocol", 0) }],
    ["old_extension", { error: error("protocol", 2) }],
    ["no_store", { error: error("no_store") }],
    ["no_store", { synced: false }],
    ["old_store", { error: error("old_store") }],
    ["bad_config", { error: error("bad_config") }],
    ["not_found", { error: error("not_found") }],
    ...["busy", "internal", "too_large", "bad_request", "unknown_command", "timeout", "bad_answer"].map((c) => ["failed", { error: error(c) }]),
    ["loading", { page: null }],
    ["none", { page: page("page-none") }],
    ["absent_task", { page: page("page-task-absent") }],
    ["task", { page: page("page-task-other") }],
    ["task", {}],
    ["project", { page: page("page-project") }],
  ]) {
    assert.equal(of(given), want, JSON.stringify(given));
  }
  const empty = (kind, kept) => checkPage({ kind, [kind]: { gid: "1", kept } });
  assert.equal(of({ page: empty("task", true) }), "nothing");
  assert.equal(of({ page: empty("project", true) }), "nothing");
  assert.equal(of({ page: empty("project", false) }), "absent_project");
});

test("only what was written to show it is not hidden", () => {
  for (const v of [undefined, false]) assert.equal(isHidden(v), false);
  for (const v of [true, null, 0, "", "false", {}]) assert.equal(isHidden(v), true, String(v));
});

test("only Asana's address is told, without its query", () => {
  assert.equal(pageURL("https://app.asana.com/1/2/project/3/task/4?focus=true#x"), "https://app.asana.com/1/2/project/3/task/4");
  for (const url of [
    undefined,
    "",
    "chrome://newtab/",
    "http://app.asana.com/0/1/2",
    "https://app.asana.com.evil.example/0/1/2",
    "https://app.asana.com:8443/0/1/2",
    "https://me@app.asana.com/0/1/2",
    "https://example.com/?https://app.asana.com/0/1/2",
    `https://app.asana.com/0/${"1".repeat(3000)}`,
  ]) {
    assert.equal(pageURL(url), null, String(url));
  }
});

test("commands and links are made only of what has the right form", () => {
  assert.equal(showCommand("1209"), "asagao task show 1209");
  assert.equal(taskURL("1209"), "https://app.asana.com/0/0/1209/f");
  for (const gid of ["", "desk:00000000000000a1", "1; rm x", "1\n2", "1\n", "-1", "a1", "1".repeat(33), undefined, null]) {
    assert.equal(showCommand(gid), null, String(gid));
    assert.equal(taskURL(gid), null, String(gid));
  }
  const url = "https://github.com/example/web/pull/128";
  assert.equal(pullURL(url), url);
  for (const bad of ["javascript:alert(1)", "http://github.com/a/b/pull/1", "https://github.com.evil.example/a/b/pull/1", `${url}/files`, `${url}\n`, "https://github.com/a/b/issues/1", "https://github.com/a/b/pull/0", "https://github.com/a%2fb/c/pull/1", undefined, 5]) {
    assert.equal(pullURL(bad), null, String(bad));
  }
});

test("how long ago", () => {
  const now = Date.parse("2026-12-24T09:00:00Z");
  const of = (at, lang = "ja") => ago(at, now, lang);
  assert.equal(of("2026-12-24T08:59:01Z"), null);
  assert.equal(of("2026-12-24T09:05:00Z"), null); // (another clock)
  assert.equal(of("2026-12-24T08:48:00Z"), "12 分前");
  assert.equal(of("2026-12-24T08:48:00Z", "en"), "12 minutes ago");
  assert.equal(of("2026-12-24T06:00:30Z"), "2 時間前");
  assert.equal(of("2026-12-23T08:00:00Z"), "昨日");
  assert.match(of("2026-10-01T08:00:00Z"), /2026/);
  assert.equal(of("nonsense"), "");
});

test("an answer of any form is made into texts and lists, or is none", () => {
  for (const data of [null, undefined, 5, "x", [], {}, { kind: "task" }, { kind: "task", task: null }, { kind: "project", task: {} }, { kind: "other" }]) {
    assert.equal(checkPage(data), null, JSON.stringify(data));
  }
  const { task } = checkPage({
    kind: "task",
    task: { gid: 5, kept: "yes", name: {}, subtasks: [null, 3, { name: ["x"], assignee: "root" }], subtasks_total: -4, comments: "no", comments_total: 1e99, pulls: [{ status: "odd", url: "javascript:x", number: "1" }] },
  });
  assert.deepEqual(task, {
    gid: "",
    kept: false,
    name: "",
    project: "",
    parent: "",
    subtasks: [{ gid: "", name: "", completed: false, assignee: "", subtasks: 0, awaiting: false }],
    subtasksTotal: 1,
    subtasksDone: 0,
    comments: [],
    commentsTotal: 0,
    awaiting: false,
    pulls: [{ repo: "", number: 0, url: null, title: "", status: "", ciFailed: false }],
    pullsTotal: 1,
    mine: null,
  });
});

test("the command to approve is made only of an id of an approval", () => {
  const id = "apv_abcdefghij234567abcd";
  assert.equal(approveCommand(id, "web"), `asagao web open ${id}`);
  for (const where of ["tui", undefined, "odd"]) assert.equal(approveCommand(id, where), `asagao open --approval ${id}`);
  for (const bad of ["", `${id}\n`, `${id} x`, `${id}#1`, "apv_ABCDEFGHIJ234567ABCD", "apv_abc", `x${id}`, null, undefined, 5]) assert.equal(approveCommand(bad, "web"), null, String(bad));
});

test("a turn of any form has one form, or is none", () => {
  for (const x of [null, undefined, 5, "x"]) assert.equal(checkTurn(x), null);
  const a = { id: "req:00000000000000c1", end: "answered", at: "x" };
  const odd = [null, { ...a, id: "__proto__" }, { ...a, id: "req:1" }, { ...a, end: "cancelled" }, a];
  assert.deepEqual(checkTurn({ answers_cut: 1, answers: odd, approvals: -1, replies: "2", name: "x" }), { replies: 0, approvals: 0, answers: [a], answers_cut: false });
  // (the storage of Chrome does not keep the order of the keys)
  const { turn } = sample("poll");
  const turned = Object.fromEntries(Object.entries(turn).reverse());
  assert.equal(JSON.stringify(checkTurn(turned)), JSON.stringify(checkTurn(turn)));
});

test("what is counted, listed and left out adds up", () => {
  const answers = Array.from({ length: 130 }, (_, i) => ({ id: `req:${String(i).padStart(16, "0")}`, end: "answered", at: "" }));
  const turn = checkTurn({ replies: 70, approvals: 3, answers });
  const marks = Object.fromEntries(answers.slice(0, 60).map((a) => [a.id, { end: "answered" }]));
  marks[answers[0].id].end = "returned"; // read when it had ended another way
  const { count, unread, read } = tally(turn, marks);
  assert.deepEqual([count, unread.length, read.length], [144, 71, 59]);
  assert.equal(unread[0].id, answers[129].id); // the oldest
  assert.equal(listed(turn, marks, false).length, 50);
  assert.equal(listed(turn, marks, true).length, 100);
  const queue = checkQueue({ turn, replies: Array(50).fill({ at: "2026-12-24T08:00:00Z" }), approvals: Array(3).fill({}), answers: [] });
  const list = turnList(queue, marks, true);
  assert.equal(list.items.length + list.others, count);
  assert.deepEqual([list.reads.length, list.readTotal], [50, 59]);
  assert.deepEqual([0, 1, 99, 100].map(badge), ["", "1", "99", "99+"]);
});

test("which page is of a task", () => {
  for (const url of ["https://app.asana.com/0/0/12/f", "https://app.asana.com/0/9/12", "https://app.asana.com/1/1/project/9/task/12", "https://app.asana.com/1/1/task/12/comment/5", "https://app.asana.com/1/1/inbox/7/item/12/story/5", "https://app.asana.com/1/1/inbox/7/item/12"]) {
    assert.equal(showsTask(url, "12"), true, url);
  }
  for (const [url, gid] of [["https://app.asana.com/1/1/project/12/list", "12"], ["https://app.asana.com/0/12/list", "12"], ["https://app.asana.com/0/0/123/f", "12"], [null, "12"], ["https://app.asana.com/1/1/inbox/12/item/7/story/5", "12"], ["https://app.asana.com/1/1/inbox/7/item/9/story/12", "12"], ["https://app.asana.com/1/1/task", undefined]]) {
    assert.equal(showsTask(url, gid), false, String(url));
  }
});

test("a name of which nothing is seen is blank", () => {
  for (const s of ["", undefined, " \n\u3000", "\u200b", "\u2060\ufeff", "\u202e\u2066", "\u3164", "\u2800", "\ufe0f", "\u{e0041}", "\u00ad\u200d"]) {
    assert.equal(isBlank(s), true, JSON.stringify(s));
  }
  for (const s of ["a", "\u200bあ", "0", "👨‍👩‍👧", "-", "\ufffd"]) assert.equal(isBlank(s), false, s);
});

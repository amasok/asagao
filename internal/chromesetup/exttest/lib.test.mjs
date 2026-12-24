import assert from "node:assert/strict";
import { test } from "node:test";

import { ago, checkPage, isHidden, pageURL, pullURL, screenOf, showCommand, taskURL } from "../extension/lib.js";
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
  });
});

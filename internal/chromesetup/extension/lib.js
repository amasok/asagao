// Pure functions: nothing here reads the page or calls Chrome.

// language is the one of the two the extension has.
export function language(ui) {
  return /^ja\b/i.test(ui) ? "ja" : "en";
}

// connection says how the extension stands with asagao, by its answer to hello or by the
// error in its place: the message to show, and whether the extension is to be loaded again.
export function connection({ hello, error, build }) {
  if (error) {
    switch (error.code) {
      case "protocol":
        // (the host knows a newer version of the messages, or only an older one)
        return error.supported > error.known
          ? { state: "old_extension", message: "oldExtension", reload: true }
          : { state: "old_asagao", message: "oldAsagao" };
      case "new_store":
        return { state: "old_asagao", message: "oldAsagao" };
      case "no_store":
        return { state: "no_store", message: "noStore" };
      case "old_store":
        return { state: "old_store", message: "oldStore" };
      case "bad_config":
        return { state: "bad_config", message: "badConfig" };
      case "unreachable":
        return { state: "unreachable", message: "unreachable" };
      case "not_found":
        return { state: "not_found", message: "notFoundTitle" };
      default:
        return { state: "failed", message: "failed" };
    }
  }
  if (build !== "dev" && typeof hello?.extension === "string" && hello.extension !== build) {
    return { state: "connected", message: "newerFiles", reload: true };
  }
  return { state: "connected", message: "connected" };
}

// GUIDES are the states of connection that need something done outside the panel. In one of
// them the panel shows what to do in place of what it had, and tries again by itself.
export const GUIDES = ["unreachable", "old_asagao", "old_extension", "no_store", "old_store", "bad_config"];

// screenOf is the one thing the panel shows (design-panel.md 5): the first of these that is
// the case. hidden is what the storage has: anything but "not hidden" is hidden. error is a
// HostError with known, the version of the messages here; synced whether asagao ever synced;
// page what checkPage gave.
export function screenOf({ hidden, error, synced, page }) {
  if (isHidden(hidden)) return "hidden";
  if (error) return connection({ error }).state;
  if (!synced) return "no_store";
  if (!page) return "loading";
  if (page.kind === "none") return "none";
  const it = page[page.kind];
  if (page.kind === "project") {
    if (it.tasksTotal > 0 || it.anchoredTotal > 0) return "project";
    return it.kept ? "nothing" : "absent_project";
  }
  if (it.subtasksTotal > 0 || it.commentsTotal > 0 || it.pullsTotal > 0) return "task";
  return it.kept ? "nothing" : "absent_task";
}

// isHidden tells what storage.local has under "hidden". Only what the extension writes to show
// (or nothing, before it was ever hidden) is not hidden.
export function isHidden(value) {
  return value !== undefined && value !== false;
}

// pageURL is the address of a tab as the host is asked about it: null for one that is not
// Asana's. The query and the fragment name no task, and are not told.
export function pageURL(url) {
  let u;
  try {
    u = new URL(url);
  } catch {
    return null;
  }
  if (u.origin !== "https://app.asana.com" || u.username || u.password) return null;
  const s = u.origin + u.pathname;
  return s.length <= 2048 ? s : null; // (commitref.MaxURLBytes: no address of a task is longer)
}

const digits = /^[0-9]{1,32}$/;

// taskURL is the address of an Asana task, null when gid is not of the form of one.
export function taskURL(gid) {
  return digits.test(gid) ? `https://app.asana.com/0/0/${gid}/f` : null;
}

// showCommand is the command that gets an Asana task, null when gid is not of the form of one.
export function showCommand(gid) {
  return digits.test(gid) ? `asagao task show ${gid}` : null;
}

// pullURL is url when it is the address of a pull request, else null.
export function pullURL(url) {
  return /^https:\/\/github\.com\/[\w.-]{1,100}\/[\w.-]{1,100}\/pull\/[1-9][0-9]{0,18}$/.test(url) ? url : null;
}

// ago is how long before now the time at (RFC 3339) was, in words of lang: "" when at is no
// time, null when it is less than a minute (or in the future, by another clock).
export function ago(at, now, lang) {
  const t = Date.parse(at);
  if (Number.isNaN(t)) return "";
  const minutes = Math.floor((now - t) / 60_000);
  if (minutes < 1) return null;
  const words = new Intl.RelativeTimeFormat(lang, { numeric: "auto" });
  if (minutes < 60) return words.format(-minutes, "minute");
  if (minutes < 24 * 60) return words.format(-Math.floor(minutes / 60), "hour");
  const days = Math.floor(minutes / (24 * 60));
  if (days < 30) return words.format(-days, "day");
  return new Date(t).toLocaleDateString(lang);
}

// What the host answers, checked: whatever comes, the views get texts where they show texts
// and lists where they list.

const text = (v) => (typeof v === "string" ? v : "");
const count = (v) => (Number.isSafeInteger(v) && v > 0 ? v : 0);
const list = (v, of) => (Array.isArray(v) ? v.filter((x) => x !== null && typeof x === "object").map(of) : []);
const one = (v, of) => (of.includes(v) ? v : "");

const taskRow = (t) => ({
  gid: text(t.gid),
  name: text(t.name),
  completed: t.completed === true,
  assignee: one(t.assignee, ["me", "agent"]),
  subtasks: count(t.subtasks),
  awaiting: t.awaiting === true,
});

const comment = (c) => ({
  by: text(c.by),
  ai: c.ai === true,
  at: text(c.at),
  text: text(c.text),
  cut: c.cut === true,
});

const PULLS = ["draft", "changes_requested", "approved", "in_review", "open", "merged", "closed", "pending", "missing"];

const pull = (p) => ({
  repo: text(p.repo),
  number: count(p.number),
  url: pullURL(p.url),
  title: text(p.title),
  status: one(p.status, PULLS),
  ciFailed: p.ci_failed === true,
});

function asanaTask(t) {
  const subtasks = list(t.subtasks, taskRow);
  const comments = list(t.comments, comment);
  const pulls = list(t.pulls, pull); // (none too when GitHub is not in use)
  return {
    gid: text(t.gid),
    kept: t.kept === true,
    name: text(t.name),
    project: text(t.project),
    parent: text(t.parent),
    subtasks,
    subtasksTotal: Math.max(count(t.subtasks_total), subtasks.length),
    subtasksDone: count(t.subtasks_done),
    comments,
    commentsTotal: Math.max(count(t.comments_total), comments.length),
    awaiting: t.awaiting === true,
    pulls,
    pullsTotal: Math.max(count(t.pulls_total), pulls.length),
  };
}

function asanaProject(p) {
  const sections = list(p.sections, (s) => ({ name: text(s.name), tasks: list(s.tasks, taskRow) }));
  const anchored = list(p.anchored, (a) => ({
    gid: text(a.gid),
    name: text(a.name),
    completed: a.completed === true,
    subtasks: count(a.subtasks),
    subtasksDone: count(a.subtasks_done),
    comments: count(a.comments),
    awaiting: a.awaiting === true,
  }));
  const tasks = sections.reduce((n, s) => n + s.tasks.length, 0);
  return {
    gid: text(p.gid),
    kept: p.kept === true,
    name: text(p.name),
    sections,
    tasksShown: tasks,
    tasksTotal: Math.max(count(p.tasks_total), tasks),
    anchored,
    anchoredTotal: Math.max(count(p.anchored_total), anchored.length),
  };
}

// checkPage is the answer to "page" as the views read it, null when it is not one.
export function checkPage(data) {
  const has = (k) => data[k] !== null && typeof data[k] === "object";
  if (data === null || typeof data !== "object") return null;
  if (data.kind === "none") return { kind: "none" };
  if (data.kind === "task" && has("task")) return { kind: "task", task: asanaTask(data.task) };
  if (data.kind === "project" && has("project")) return { kind: "project", project: asanaProject(data.project) };
  return null;
}

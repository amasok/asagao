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
// page what checkPage gave, or what another screen of the panel shows: its kind names it.
export function screenOf({ hidden, error, synced, page }) {
  if (isHidden(hidden)) return "hidden";
  if (error) return connection({ error }).state;
  if (!synced) return "no_store";
  if (!page) return "loading";
  if (page.kind !== "task" && page.kind !== "project") return page.kind;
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

// showsTask tells whether url, as pageURL gave it, is of the Asana task gid.
export function showsTask(url, gid) {
  if (!url || !digits.test(gid)) return false;
  const parts = new URL(url).pathname.split("/").filter(Boolean);
  if (parts[0] === "1" && parts[2] === "inbox") return parts[4] === "item" && parts[5] === gid; // (opened in the inbox)
  return (parts[0] === "0" && parts[2] === gid) || (parts.includes("task") && parts[parts.indexOf("task") + 1] === gid);
}

// showCommand is the command that gets an Asana task, null when gid is not of the form of one.
export function showCommand(gid) {
  return digits.test(gid) ? `asagao task show ${gid}` : null;
}

// approveCommand is the command that opens approval id where the user approves ("web" or
// "tui"), null when id is not of the form of one.
export function approveCommand(id, where) {
  if (!/^apv_[a-z2-7]{20}$/.test(id)) return null;
  return where === "web" ? `asagao web open ${id}` : `asagao open --approval ${id}`;
}

// isLocal tells whether gid is of the form of something local.
export function isLocal(gid) {
  return /^desk:[0-9a-f]{16}$/.test(gid);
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

const localSections = (v) => list(v, (s) => ({ name: text(s.name), tasks: list(s.tasks, taskRow) }));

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

// checkMine is how many comments of the extension a task has, and the gid of the last of
// them, as "page" gives it and add_comment takes it back; null when it is not that.
export function checkMine(m) {
  if (m === null || typeof m !== "object" || !Number.isSafeInteger(m.count) || m.count < 0) return null;
  if (m.count === 0 ? m.last !== "" : !isLocal(m.last)) return null;
  return { count: m.count, last: m.last };
}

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
    mine: checkMine(t.mine),
  };
}

function asanaProject(p) {
  const sections = localSections(p.sections);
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

// checkLocal is the answer to "local", null when it is not one.
export function checkLocal(data) {
  if (data === null || typeof data !== "object" || !Array.isArray(data.projects)) return null;
  const projects = list(data.projects, (p) => ({ gid: text(p.gid), name: text(p.name), open: count(p.open) }));
  return {
    projects,
    projectsTotal: Math.max(count(data.projects_total), projects.length),
    activity: list(data.activity, (a) => ({ by: text(a.by), verb: text(a.verb), name: text(a.name), note: text(a.note), at: text(a.at) })),
  };
}

// checkProject is the answer to "project", null when it is not one.
export function checkProject(data) {
  if (data === null || typeof data !== "object" || !Array.isArray(data.sections)) return null;
  const sections = localSections(data.sections);
  const shown = sections.reduce((n, s) => n + s.tasks.length, 0);
  return { gid: text(data.gid), name: text(data.name), open: count(data.open), sections, tasksShown: shown, tasksTotal: Math.max(count(data.tasks_total), shown) };
}

// checkTask is the answer to "task", as a screen: the local task, or where it went; null when
// it is not one.
export function checkTask(data) {
  if (data === null || typeof data !== "object") return null;
  if (taskURL(data.moved_to)) return { kind: "moved", gid: data.moved_to };
  const t = data.task;
  if (t === null || typeof t !== "object") return null;
  return {
    kind: "desk",
    desk: {
      ...asanaTask({ ...t, parent: t.parent?.name }),
      completed: t.completed === true,
      assignee: one(t.assignee, ["me", "agent"]),
      section: text(t.section),
      notes: text(t.notes),
      notesCut: t.notes_cut === true,
    },
  };
}

// ---- What awaits the user (design-panel.md 2.5 and 2.6)

// SHOWN is how many answers are listed: the oldest of those to read, the newest of those read.
export const SHOWN = 50;

const requestID = /^req:[0-9a-f]{16}$/;
const ENDS = ["answered", "returned", "expired"];

const answerEnd = (a) => ({ id: text(a.id), end: one(a.end, ENDS), at: text(a.at) });
const isEnd = (a) => requestID.test(a.id) && a.end !== "";

// checkTurn is the turn of an answer (or of the storage) in one form, null when it is none:
// two that say the same are the same as JSON. It has no name and no text, only counts, ids
// and times.
export function checkTurn(turn) {
  if (!Array.isArray(turn?.answers)) return null;
  return {
    replies: count(turn.replies),
    approvals: count(turn.approvals),
    answers: list(turn.answers, answerEnd).filter(isEnd),
    answers_cut: turn.answers_cut === true,
  };
}

// tally counts what awaits the user: the list, its heading and the icon all go by it. marks
// are the answers read in the extension, by their ids. unread has the oldest first, read the
// newest.
export function tally(turn, marks) {
  const read = [];
  const unread = [];
  for (const a of turn.answers) (marks[a.id]?.end === a.end ? read : unread).push(a);
  unread.reverse(); // (the host gives the newest first)
  return { count: turn.replies + turn.approvals + unread.length, unread, read };
}

// badge is how a count is written by the icon.
export function badge(n) {
  return n > 99 ? "99+" : n > 0 ? String(n) : "";
}

// listed are the answers the list has: read ones only when they are unfolded.
export function listed(turn, marks, unfolded) {
  const { unread, read } = tally(turn, marks);
  return [...unread.slice(0, SHOWN), ...(unfolded ? read.slice(0, SHOWN) : [])];
}

// checkQueue is the answer to "queue", null when it is not one.
export function checkQueue(data) {
  const turn = checkTurn(data?.turn);
  if (!turn) return null;
  return {
    turn,
    replies: list(data.replies, (r) => ({ gid: text(r.gid), name: text(r.name), by: text(r.by), at: text(r.at), text: text(r.text) })),
    approvals: list(data.approvals, (a) => ({
      id: text(a.id),
      state: one(a.state, ["awaiting_approval", "held", "failed"]),
      name: text(a.name),
      others: count(a.others),
      by: text(a.by),
      at: text(a.at),
      changes: text(a.changes),
    })),
    answers: list(data.answers, (a) => ({ ...answerEnd(a), name: text(a.name), question: text(a.question) })),
  };
}

// turnList is what the list shows of queue: items, the three kinds together, the oldest
// first; others, how many more there are; reads, the answers read before (when unfolded), of
// readTotal. An answer whose row did not come yet has no name (loading).
export function turnList(queue, marks, unfolded) {
  const { count: all, unread, read } = tally(queue.turn, marks);
  const rows = new Map(queue.answers.map((a) => [a.id, a]));
  const answers = (ends) => ends.slice(0, SHOWN).map((a) => ({ ...(rows.get(a.id) ?? { name: "", question: "", loading: true }), ...a, kind: "answer" }));
  const items = [
    ...queue.replies.map((r) => ({ kind: "reply", ...r })),
    ...queue.approvals.map((a) => ({ kind: "approval", ...a })),
    ...answers(unread),
  ];
  const time = (x) => Date.parse(x.at) || 0;
  items.sort((a, b) => time(a) - time(b));
  return { items, others: Math.max(all - items.length, 0), reads: unfolded ? answers(read) : [], readTotal: read.length, cut: queue.turn.answers_cut };
}

// checkAnswer is the answer to "answer", null when it is not one.
export function checkAnswer(data) {
  if (data === null || typeof data !== "object") return null;
  const end = answerEnd(data);
  if (!isEnd(end)) return null;
  return {
    ...end,
    name: text(data.name),
    question: text(data.question),
    questionCut: data.question_cut === true,
    by: text(data.by),
    answer: text(data.answer),
    answerCut: data.answer_cut === true,
    proposals: data.proposals === true,
    reason: text(data.reason),
    taken: data.taken === true,
  };
}

// isBlank tells whether nothing of a name would be seen: it is empty, or only of spaces,
// control characters and characters that are not drawn.
export function isBlank(name) {
  return /^[\s\p{Z}\p{Cc}\p{Default_Ignorable_Code_Point}\u2800\ufff9-\ufffb]*$/u.test(name ?? "");
}

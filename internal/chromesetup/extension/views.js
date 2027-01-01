// Makes the elements of the panel from what lib.js checked. Names, comments and titles were
// written by agents and by others: they are only ever set as text, and a link or a command
// is made only of what lib.js found to have the right form.

import { GUIDES, ago, approveCommand, badge, connection, isBlank, isLocal, language, pullURL, showCommand, taskURL } from "./lib.js";

const SVG = "http://www.w3.org/2000/svg";
const ICONS = {
  local: "M4 11l8-7 8 7M6 10v10h12V10M10 20v-6h4v6",
  ai: "M5 9h14v10H5zM12 9V5M9 13.5v1M15 13.5v1",
  you: "M12 4a4 4 0 100 8 4 4 0 000-8M5 20c0-4 3-6 7-6s7 2 7 6",
  hide: "M3 12s3.5-6 9-6 9 6 9 6-3.5 6-9 6-9-6-9-6M12 10a2 2 0 100 4 2 2 0 000-4",
  project: "M6 3h8l4 4v14H6zM14 3v4h4",
  done: "M5 12.5l4.5 4.5L19 7.5",
};

const PULLS = {
  draft: { label: "pullDraft", tone: "" },
  changes_requested: { label: "pullChanges", tone: "warn" },
  approved: { label: "pullApproved", tone: "good" },
  in_review: { label: "pullInReview", tone: "info" },
  open: { label: "pullOpen", tone: "info" },
  merged: { label: "pullMerged", tone: "accent" },
  closed: { label: "pullClosed", tone: "" },
  pending: { label: "pullPending", tone: "" },
  missing: { label: "pullMissing", tone: "" },
};

const APPROVALS = {
  awaiting_approval: { label: "approvalAwaiting", tone: "bad" },
  held: { label: "approvalHeld", tone: "bad" },
  failed: { label: "approvalFailed", tone: "bad" },
};

const ENDS = {
  answered: { label: "answered", tone: "good" },
  returned: { label: "returned", tone: "warn" },
  expired: { label: "expired", tone: "" },
};

// What to do in each state that has only that to show. link is a page of asagao's own
// documents, by language.
const GUIDE = {
  unreachable: { title: "unreachableTitle", text: "runInTerminal", command: "asagao chrome install", more: "unreachableMore", check: "asagao chrome status" },
  old_asagao: { title: "oldAsagaoTitle", text: "runInTerminal", command: "brew upgrade asagao", more: "oldAsagaoMore" },
  old_extension: { title: "oldExtensionTitle", text: "runThenReload", command: "asagao chrome install", reload: true },
  no_store: {
    title: "noStoreTitle",
    text: "noStoreText",
    command: "asagao",
    link: {
      label: "gettingStarted",
      ja: "https://github.com/amasok/asagao/blob/main/docs/getting-started.md",
      en: "https://github.com/amasok/asagao/blob/main/docs/en/getting-started.md",
    },
  },
  old_store: { title: "oldStoreTitle", text: "oldStoreText", command: "asagao" },
  bad_config: { title: "badConfigTitle", text: "badConfigText", command: "asagao chrome status" },
  failed: { title: "failedTitle", text: "failedText" },
};

// Why a task could not be got from Asana (pull_task), and what to do: the codes that are only
// of that. Below each comes the command that gets it in a terminal, unless noCommand.
const NOT_GOT = {
  offline: { title: "fetchOffline" },
  login_needed: { title: "fetchLogin", command: "asagao auth login", more: "fetchLoginMore" },
  login_unreadable: { title: "fetchUnreadable", more: "fetchWindow" },
  no_access: { title: "fetchNoAccess" },
  timeout: { title: "fetchTimeout", more: "fetchWindow" },
  pending_delete: { title: "fetchPendingDelete", noCommand: true },
};

// localize puts the texts of _locales in the elements that name one (data-msg).
export function localize(document, chrome) {
  document.documentElement.lang = language(chrome.i18n.getUILanguage());
  for (const el of document.querySelectorAll("[data-msg]")) {
    el.textContent = chrome.i18n.getMessage(el.dataset.msg);
  }
}

// makeViews gives the functions that make each view. t is the text of a key; act has what the
// buttons do: again, reload, show, back, copy(text, button), openTask(gid), pull(gid, event),
// openLocal(gid), openReply(gid), moveTo(gid), readAnswer({ id, end }), choose(gid), unfold,
// go(tab), inlineOff(place). The frames inside Asana's page (inline, inlineProject,
// inlineSide) have only panel(to), which opens the panel at to: { kind: "page" }, { kind:
// "desk", gid } or { kind: "local", gid } (a local project, or none), write(event), which opens
// it with the box to write in, and fold.
// Where a comment can be written (compose), the views leave a slot (data-slot) for the box to
// write in, which is made once (composer) and put there by the panel (compose.js).
export function makeViews(document, { t, lang, act }) {
  const dot = lang === "ja" ? " ・ " : " · ";

  // el makes an element: props are its properties, but data (dataset) and attrs (attributes).
  function el(tag, props = {}, ...children) {
    const e = document.createElement(tag);
    const { data = {}, attrs = {}, ...rest } = props;
    Object.assign(e, rest);
    Object.assign(e.dataset, data);
    for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
    e.append(...children.filter((c) => c !== null && c !== undefined));
    return e;
  }

  function icon(name) {
    const svg = document.createElementNS(SVG, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    const path = document.createElementNS(SVG, "path");
    path.setAttribute("d", ICONS[name]);
    svg.append(path);
    return svg;
  }

  // said is a text that others wrote: whichever way it is written, it keeps to its place.
  const said = (tag, className, s) => el(tag, { className, dir: "auto", textContent: s });
  const small = (s) => el("span", { className: "small", textContent: s });
  const chip = (tone, ...children) => el("span", { className: `chip ${tone}`.trim() }, ...children);
  const localChip = () => chip("info", icon("local"), t("local"));
  const awaitingChip = () => chip("warn", t("awaiting"));
  const button = (label, onclick, className = "") => {
    const b = el("button", { type: "button", className, textContent: label });
    b.addEventListener("click", onclick);
    return b;
  };
  const joined = (names) => names.filter((s) => !isBlank(s)).join(dot);
  const named = (name) => (isBlank(name) ? t("noName") : name);
  const who = (assignee) => ({ agent: t("ai"), me: t("you") })[assignee] ?? "";

  // when is how long ago at was; retime keeps it so.
  function when(at) {
    const e = el("time", { className: "small", dateTime: at, data: { at } });
    setTime(e, Date.now());
    const d = new Date(at);
    if (!Number.isNaN(d.getTime())) e.title = d.toLocaleString(lang);
    return e;
  }
  function setTime(e, now) {
    const s = ago(e.dataset.at, now, lang) ?? t("justNow");
    if (e.textContent !== s) e.textContent = s;
  }

  // copyable is a command and the button that copies it, after lead if any.
  function copyable(command, lead = null) {
    const b = button(t("copy"), () => act.copy(command, b), "little");
    return el("div", { className: "command" }, lead, el("code", { textContent: command }), b);
  }

  // mark is the square before a task. It cannot be pressed: the panel only shows.
  const mark = (completed) =>
    el(
      "span",
      { className: completed ? "mark done" : "mark", attrs: { role: "img", "aria-label": completed ? t("done") : t("notDone") } },
      completed ? icon("done") : null,
    );

  const card = (head, ...children) => el("section", { className: "card" }, head && el("div", { className: "head" }, ...head), ...children);
  const rows = (items) => el("ul", {}, ...items);
  const others = (n) => (n > 0 ? el("p", { className: "small rest", textContent: t("others", n) }) : null);

  const heading = (name, sub) => el("div", { className: "title" }, said("h2", "", named(name)), said("p", "small", joined(sub)));

  // pressable is a row that does something, plain one that does not (onclick null).
  function pressable(onclick, props, ...inside) {
    if (!onclick) return el("li", { className: "row" }, ...inside);
    const b = el("button", { type: "button", className: "row open", ...props }, ...inside);
    b.addEventListener("click", onclick);
    return el("li", {}, b);
  }
  const opens = (gid) => (isLocal(gid) ? () => act.openLocal(gid) : null);

  const subtaskRow = (s) =>
    pressable(opens(s.gid), {}, mark(s.completed), said("span", "grow", named(s.name)), s.awaiting ? awaitingChip() : null, small(who(s.assignee)));

  function placedRow(s) {
    const sub = [who(s.assignee), s.subtasks > 0 ? t("subtaskCount", s.subtasks) : ""].filter(Boolean).join(dot);
    return pressable(
      opens(s.gid),
      {},
      mark(s.completed),
      el("div", { className: "grow" }, said("div", "", named(s.name)), sub ? small(sub) : null),
      s.awaiting ? awaitingChip() : null,
    );
  }

  function anchoredRow(a) {
    const sub = [
      a.completed ? t("done") : "",
      a.subtasks > 0 ? t("subtaskProgress", `${a.subtasksDone}/${a.subtasks}`) : "",
      a.comments > 0 ? t("commentCount", a.comments) : "",
    ];
    return pressable(
      taskURL(a.gid) ? () => act.openTask(a.gid) : null,
      { title: t("openInAsana") },
      el("div", { className: "grow" }, said("div", "", named(a.name)), small(sub.filter(Boolean).join(dot))),
      a.awaiting ? awaitingChip() : null,
    );
  }

  function commentItem(c) {
    return el(
      "li",
      { className: "comment" },
      el("span", { className: c.ai ? "face ai" : "face" }, icon(c.ai ? "ai" : "you")),
      el(
        "div",
        { className: "grow" },
        el("div", { className: "by" }, said("b", "", c.by), " ", when(c.at)),
        said("p", "said", c.text),
        c.cut ? el("p", { className: "small", textContent: t("cut") }) : null,
      ),
    );
  }

  function pullItem(p) {
    const label = [p.number ? el("b", { textContent: `PR #${p.number}` }) : el("b", { textContent: "PR" }), " ", said("span", "muted", p.title || p.repo)];
    const url = pullURL(p.url);
    const name = url
      ? el("a", { className: "grow", href: url, target: "_blank", rel: "noopener noreferrer", title: p.repo }, ...label)
      : el("span", { className: "grow" }, ...label);
    const status = PULLS[p.status];
    return el(
      "li",
      { className: "card row" },
      name,
      p.ciFailed ? chip("bad", t("ciFailed")) : null,
      status ? chip(status.tone, t(status.label)) : null,
    );
  }

  // unkept says, above what is local, that the rest of it is not on this computer.
  const unkept = (...children) => el("div", { className: "aside" }, el("p", { textContent: t("notKept") }), ...children);

  // fetcher is what gets Asana task gid: the button, how it goes, and the command that does
  // the same. busy is "here" while this task is got, "elsewhere" while another is; slow, it
  // takes long; error is why it failed.
  function fetcher(gid, { busy, slow, error } = {}) {
    const command = showCommand(gid);
    if (!command) return [];
    const why = error ? fetchError(error) : {};
    const b = button(t(busy === "here" ? "fetching" : "fetchTask"), (event) => act.pull(gid, event), "primary");
    b.disabled = Boolean(busy);
    return [
      ...(why.title ? [el("b", { textContent: t(why.title) }), ...steps(why)] : []),
      b,
      slow ? p(t("fetchSlow")) : null,
      p(t("fetchReadOnly"), "small"),
      why.noCommand ? null : copyable(command, small(t("fetchOr"))),
    ];
  }
  function fetchError(error) {
    if (Object.hasOwn(NOT_GOT, error.code)) return NOT_GOT[error.code];
    const { state } = connection({ error });
    return GUIDES.includes(state) ? GUIDE[state] : { title: "fetchFailed" };
  }

  function task(d, pull, compose) {
    const out = [heading(d.name, [d.project, d.parent, t("onThisComputer")])];
    if (!d.kept) out.push(unkept(...fetcher(d.gid, pull)));
    return [...out, ...attached(d, compose && canCompose(d))];
  }

  // desk is a task that is only local.
  function desk(d) {
    const state = [d.completed ? t("done") : t("notDone"), who(d.assignee)].filter(Boolean).join(dot);
    return [
      heading(d.name, [d.project, d.section, d.parent]),
      el("div", { className: "line" }, localChip(), mark(d.completed), small(state)),
      d.notes ? el("div", { className: "notes" }, said("p", "said", d.notes), d.notesCut ? p(t("cut"), "small") : null) : null,
      ...attached(d),
    ];
  }

  // attached is what is on a task: subtasks, conversation and pull requests.
  function attached(d, compose = false) {
    const out = [];
    if (d.subtasksTotal > 0) {
      out.push(
        card(
          [localChip(), el("h3", { textContent: t("subtasks") }), small(`${d.subtasksDone}/${d.subtasksTotal}`)],
          rows(d.subtasks.map(subtaskRow)),
          others(d.subtasksTotal - d.subtasks.length),
        ),
      );
    }
    if (d.commentsTotal > 0) {
      const before = d.commentsTotal - d.comments.length;
      out.push(
        card(
          [localChip(), el("h3", { textContent: t("comments") }), d.awaiting ? awaitingChip() : null],
          before > 0 ? el("p", { className: "small rest", textContent: t("earlier", before) }) : null,
          rows(d.comments.map(commentItem)),
          d.awaiting && !compose ? el("p", { className: "small rest", textContent: t("replyInTUI") }) : null,
        ),
      );
    }
    if (compose) out.push(slot());
    if (d.pullsTotal > 0) {
      out.push(el("ul", { className: "pulls" }, ...d.pulls.map(pullItem)), others(d.pullsTotal - d.pulls.length));
    }
    return out;
  }

  function project(d) {
    const out = [heading(d.name, [d.tasksTotal > 0 ? t("placedHere") : t("onThisComputer")])];
    if (!d.kept) out.push(unkept());
    for (const s of d.sections) {
      if (s.tasks.length === 0) continue;
      // (those in no section, or in one Asana named by itself, have no heading)
      const head = !isBlank(s.name) ? [localChip(), said("h3", "", s.name), small(String(s.tasks.length))] : null;
      out.push(card(head, rows(s.tasks.map(placedRow))));
    }
    out.push(others(d.tasksTotal - d.tasksShown));
    if (d.anchoredTotal > 0) {
      out.push(
        card(
          [el("h3", { textContent: t("anchored") }), small(String(d.anchoredTotal))],
          rows(d.anchored.map(anchoredRow)),
          others(d.anchoredTotal - d.anchored.length),
        ),
      );
    }
    return out;
  }

  function local(d) {
    if (d.projects.length === 0 && d.activity.length === 0) return center(h2(t("noProjects")), p(t("noProjectsText")));
    const out = [
      card(
        [el("h3", { textContent: t("projects") }), small(String(d.projectsTotal))],
        rows(
          d.projects.map((x) =>
            pressable(
              isLocal(x.gid) ? () => act.choose(x.gid) : null,
              x.gid === d.project?.gid ? { attrs: { "aria-current": "true" } } : {},
              icon("project"),
              said("b", "grow", named(x.name)),
              chip("", String(x.open)),
            ),
          ),
        ),
        others(d.projectsTotal - d.projects.length),
      ),
    ];
    if (d.project) {
      const { name, open, sections, tasksTotal, tasksShown } = d.project;
      const lists = sections.filter((s) => s.tasks.length > 0);
      const list = card(
        [said("h3", "", named(name)), small(t("openCount", open))],
        ...lists.flatMap((s) => [!isBlank(s.name) ? said("p", "small rest", s.name) : null, rows(s.tasks.map(placedRow))]),
        tasksTotal === 0 ? el("p", { className: "small rest", textContent: t("noOpenTasks") }) : null,
        others(tasksTotal - tasksShown),
      );
      list.className = "card chosen";
      out.push(list);
    }
    if (d.activity.length > 0) out.push(card([el("h3", { textContent: t("activity") })], rows(d.activity.map(activityItem))));
    return out;
  }

  const activityItem = (a) =>
    el(
      "li",
      { className: "row" },
      el("div", { className: "grow" }, said("bdi", "", a.by), " ", t("did", a.verb), " ", said("bdi", "", named(a.name)), a.note ? ` ${a.note}` : null),
      when(a.at),
    );

  // ---- What awaits the user

  const queueCard = ({ label, tone }, at, ...children) =>
    el("li", { className: "card asked" }, el("div", { className: "line" }, chip(tone, label), el("span", { className: "grow" }), when(at)), ...children);

  function replyCard(r) {
    const can = isLocal(r.gid) || taskURL(r.gid);
    return queueCard(
      { label: t("awaiting"), tone: "warn" },
      r.at,
      said("b", "", named(r.name)),
      said("p", "said", r.text),
      can ? button(t("open"), () => act.openReply(r.gid), "little") : null,
    );
  }

  function approvalCard(a, where) {
    const state = APPROVALS[a.state];
    const command = approveCommand(a.id, where);
    const changes = el("p", {}, said("bdi", "", a.by), isBlank(a.name) ? "" : ": ", isBlank(a.name) ? null : said("bdi", "said", a.changes));
    return queueCard(
      { label: t(state ? state.label : "approvalAwaiting"), tone: "bad" },
      a.at,
      // (what it is about is not always known: the changes say it then)
      el("div", {}, said("b", "", isBlank(a.name) ? named(a.changes) : a.name), a.others > 0 ? small(` ${t("andOthers", a.others)}`) : null),
      changes,
      command ? copyable(command) : null,
    );
  }

  function answerCard(a, again = false) {
    const end = ENDS[a.end];
    if (a.loading) return queueCard({ label: t(end.label), tone: end.tone }, a.at, p(t("loadingRow"), "muted"));
    return queueCard(
      { label: t(end.label), tone: end.tone },
      a.at,
      said("b", "", named(a.name)),
      a.question ? said("p", "said muted", a.question) : null,
      el(
        "div",
        { className: "line" },
        button(again ? t("readAgain") : a.end === "answered" ? t("readAnswer") : t("readWhy"), () => act.readAnswer(a), "little"),
        again ? null : small(t("goesOnceRead")),
      ),
    );
  }

  function queue({ items, others: more, reads, readTotal, cut }, unfolded, where) {
    const out = [el("div", { className: "title" }, h2(t("yourTurn")), p(t("yourTurnText"), "small"))];
    const cards = { reply: replyCard, approval: (a) => approvalCard(a, where), answer: (a) => answerCard(a) };
    if (items.length > 0) out.push(el("ul", { className: "cards" }, ...items.map((x) => cards[x.kind](x))));
    else if (more === 0) out.push(p(t("nothingAwaits")));
    if (more > 0) out.push(p(t("others", more), "small"));
    if (cut) out.push(p(t("answersCut"), "small"));
    if (readTotal > 0) {
      const fold = button(`${unfolded ? "▾" : "▸"} ${t("readBefore", readTotal)}`, act.unfold, "fold");
      fold.setAttribute("aria-expanded", String(unfolded));
      out.push(fold);
      if (unfolded) {
        out.push(p(t("readOnlyHere"), "small"), el("ul", { className: "cards" }, ...reads.map((a) => answerCard(a, true))));
        if (readTotal > reads.length) out.push(p(t("others", readTotal - reads.length), "small"));
      }
    }
    return out;
  }

  // answered is how a request ended, with what was asked.
  function answered(a) {
    const end = ENDS[a.end];
    const why = {
      answered: () => [
        a.answer ? said("p", "said", a.answer) : null,
        a.answerCut ? p(t("cut"), "small") : null,
        a.proposals ? p(t("proposalsInTUI"), a.answer ? "small" : "") : null,
        !a.answer && !a.proposals ? p(t("emptyAnswer")) : null,
      ],
      returned: () => [p(t("returnedText")), a.reason ? said("p", "said", a.reason) : null],
      expired: () => [p(a.taken ? t("expiredTaken") : t("expiredUntaken"))],
    }[a.end]();
    return [
      heading(a.name, []),
      card(
        [el("h3", { textContent: t("youAsked") })],
        el("div", { className: "body" }, said("p", "said", a.question), a.questionCut ? p(t("cut"), "small") : null),
      ),
      card(
        [chip(end.tone, t(end.label)), said("h3", "", a.by), when(a.at)],
        el("div", { className: "body" }, ...why),
      ),
      p(t("readOnlyHere"), "small"),
    ];
  }

  // ---- Inside Asana's page (inline.html, design-view.md 1 and 2)

  const INLINE = { subtasks: 5, comments: 3, tasks: 5, projects: 8 }; // how many of each a frame lists

  const toPanel = (label, to = { kind: "page" }) => button(label, () => act.panel(to), "link");

  const inlineSubtask = (s) =>
    pressable(
      isLocal(s.gid) ? () => act.panel({ kind: "desk", gid: s.gid }) : null,
      {},
      mark(s.completed),
      said("span", "grow", named(s.name)),
      s.awaiting ? awaitingChip() : null,
      small(who(s.assignee)),
    );

  // (more is shown when the text is cut, here or by the host: inline-page.js sees which)
  function inlineComment(c, awaiting) {
    const more = toPanel(t("inlineMore"));
    more.hidden = !c.cut;
    more.dataset.more = "";
    return el(
      "li",
      { className: "comment" },
      el("span", { className: c.ai ? "face ai" : "face" }, icon(c.ai ? "ai" : "you")),
      el(
        "div",
        { className: "grow" },
        el("div", { className: "by" }, said("b", "", c.by), " ", when(c.at), awaiting ? " " : null, awaiting ? awaitingChip() : null),
        said("p", "said clamp", c.text),
        more,
      ),
    );
  }

  // canCompose tells whether a comment can be written on Asana task d: it is on this
  // computer, and asagao said what to send it with.
  const canCompose = (d) => d.kept && d.mine !== null && d.mine !== undefined;
  const slot = () => el("div", { data: { slot: "" } });

  // composer is the box to write a local comment in, closed: its elements, for makeComposer
  // (compose.js) to bring to life.
  function composer() {
    const open = el("button", { type: "button", className: "little", textContent: `＋ ${t("composeOpen")}` });
    const target = el("p", { className: "small", dir: "auto" });
    const text = el("textarea", { rows: 2, dir: "auto", attrs: { "aria-label": t("composeLabel") } });
    const put = el("button", { type: "button", className: "primary" });
    const cancel = el("button", { type: "button", className: "little", textContent: t("composeCancel") });
    const count = el("span", { className: "small", hidden: true });
    const note = el("p", { className: "small note", hidden: true, attrs: { role: "status" } });
    const box = el("div", { className: "box", hidden: true }, target, text, el("div", { className: "line" }, put, cancel, count, el("span", { className: "grow" }), small(t("composeNotSent"))));
    const node = el("div", { className: "compose", hidden: true }, open, box, note);
    return { node, open, box, target, text, put, cancel, count, note };
  }

  // inline is what the frame in the detail of a task shows of d: the subtasks not done
  // first, the last of the conversation with the oldest first, and how much more the panel
  // has. Below the conversation is the button that opens the panel to write. Nothing when
  // there is nothing local, but one line with that button when empty is set.
  function inline(d, { empty = false } = {}) {
    const can = canCompose(d);
    const write = can ? button(t("composeInPanel"), (event) => act.write(event), "little") : null;
    const label = { className: "inline", attrs: { "aria-label": t("inlineLabel") } };
    if (!(d.subtasksTotal > 0 || d.commentsTotal > 0 || d.pullsTotal > 0)) {
      if (!can || !empty) return [];
      return [el("section", { ...label, className: "inline bare" }, el("div", { className: "head" }, icon("local"), h2(t("local")), el("span", { className: "muted", textContent: t("inlineNothing") })), write)];
    }
    const subtasks = [...d.subtasks.filter((s) => !s.completed), ...d.subtasks.filter((s) => s.completed)].slice(0, INLINE.subtasks);
    const comments = d.comments.slice(-INLINE.comments);
    const rest = d.subtasksTotal - subtasks.length + (d.commentsTotal - comments.length);
    const line = (text) => el("p", { className: "small more" }, text, " ", toPanel(t("inlineSee")));
    return [
      el(
        "section",
        label,
        el("div", { className: "head" }, icon("local"), h2(t("local")), chip("accent", t("inlineOnlyYou")), el("span", { className: "grow" }), toPanel(t("inlineAll"))),
        subtasks.length > 0 ? rows(subtasks.map(inlineSubtask)) : null,
        comments.length > 0 ? el("ul", { className: "talk" }, ...comments.map((c, i) => inlineComment(c, d.awaiting && i === comments.length - 1))) : null,
        d.awaiting && !can ? p(t("replyInTUI"), "small more") : null,
        write,
        rest > 0 ? line(t("inlineRest", rest)) : null,
        d.pullsTotal > 0 ? line(t("inlinePulls", d.pullsTotal)) : null,
      ),
    ];
  }

  // inlineProject is what the frame above the list of a project shows of d: the first of the
  // incomplete local tasks placed in it, as the panel orders them, each with its section and
  // who has it. Folded, only the heading. Nothing when no local task is placed there (what is
  // local on Asana's tasks is the panel's to show).
  function inlineProject(d, { folded = false } = {}) {
    if (!(d.tasksTotal > 0)) return [];
    const tasks = d.sections.flatMap((s) => s.tasks.map((x) => ({ ...x, section: s.name }))).slice(0, INLINE.tasks);
    const rest = d.tasksTotal - tasks.length;
    const fold = button(folded ? "▸" : "▾", () => act.fold(), "fold");
    fold.setAttribute("aria-expanded", String(!folded));
    fold.setAttribute("aria-label", folded ? t("inlineUnfold") : t("inlineFold"));
    fold.dataset.fold = "";
    const row = (x) =>
      pressable(
        isLocal(x.gid) ? () => act.panel({ kind: "desk", gid: x.gid }) : null,
        { title: named(x.name) },
        mark(x.completed),
        said("span", "grow", named(x.name)),
        x.awaiting ? awaitingChip() : null,
        said("span", "small", joined([x.section, who(x.assignee) || t("inlineNoAssignee")])),
      );
    return [
      el(
        "section",
        { className: folded ? "inline strip folded" : "inline strip", attrs: { "aria-label": t("inlineLabel") } },
        el(
          "div",
          { className: "head" },
          fold,
          icon("local"),
          h2(t("local")),
          chip("accent", t("inlineOnlyYou")),
          el("span", { className: "muted", textContent: t("inlineProjectCount", d.tasksTotal) }),
          el("span", { className: "grow" }),
          toPanel(t("inlineAll")),
        ),
        !folded && tasks.length > 0 ? rows(tasks.map(row)) : null,
        !folded && rest > 0 ? el("p", { className: "small more" }, t("inlineRest", rest), " ", toPanel(t("inlineSee"))) : null,
      ),
    ];
  }

  // inlineSide is what the frame in the sidebar shows of d (what is local): the first of the
  // local projects, each with how many of its tasks are incomplete. A press opens the panel
  // with that project chosen. Nothing when there is no local project.
  function inlineSide(d) {
    if (d.projects.length === 0) return [];
    const projects = d.projects.slice(0, INLINE.projects);
    const rest = d.projectsTotal - projects.length;
    return [
      el(
        "section",
        { className: "inline side", attrs: { "aria-label": t("inlineSideLabel") } },
        el("div", { className: "head" }, icon("local"), el("b", { className: "grow", textContent: t("local") }), small(t("inlineOnlyYouShort"))),
        rows(
          projects.map((x) =>
            pressable(
              isLocal(x.gid) ? () => act.panel({ kind: "local", gid: x.gid }) : null,
              { title: named(x.name) },
              icon("local"),
              said("span", "grow", named(x.name)),
              small(String(x.open)),
            ),
          ),
        ),
        rest > 0 ? toPanel(t("inlineRest", rest), { kind: "local" }) : null,
      ),
    ];
  }

  const center = (...children) => [el("div", { className: "center" }, ...children.filter(Boolean))];
  const h2 = (s) => el("h2", { textContent: s });
  const p = (s, className = "") => el("p", { textContent: s, className });

  // steps are what g (of GUIDE or NOT_GOT) says to do, below its title.
  const steps = (g) => [
    g.text ? p(t(g.text)) : null,
    g.command ? copyable(g.command) : null,
    g.more ? p(t(g.more), "muted") : null,
    g.check ? copyable(g.check) : null,
    g.link ? el("a", { href: g.link[lang], target: "_blank", rel: "noopener noreferrer", textContent: t(g.link.label) }) : null,
    g.reload ? button(t("reload"), act.reload) : null,
  ];

  function guide(state) {
    const g = GUIDE[state] ?? GUIDE.failed;
    return center(h2(t(g.title)), ...steps(g), button(t("again"), act.again));
  }

  function nothing(page, compose) {
    const { name } = page[page.kind];
    const out = center(name ? said("p", "muted", name) : null, h2(t("nothingTitle")), p(t(page.kind === "project" ? "nothingProject" : "nothingTask")));
    return compose && page.kind === "task" && canCompose(page.task) ? [...out, slot()] : out;
  }

  function absentTask(gid, pull) {
    const get = fetcher(gid, pull);
    return center(h2(t("absentTaskTitle")), get.length > 0 ? p(t("absentTaskText")) : null, ...get);
  }

  // view is the elements of the state screenOf gave. pull is how getting the task goes
  // (fetcher); back, it was opened over another; list is what awaits the user (turnList), of
  // which the read ones are unfolded or not; where, where the user approves; compose, a
  // comment can be written on the task of the page.
  function view(state, about = {}) {
    const inside = screen(state, about).filter(Boolean);
    if (!about.back || state === "hidden" || GUIDES.includes(state)) return inside;
    return [button(t("back"), act.back, "back"), ...inside];
  }

  function screen(state, { page, unsaved, showFailed, pull, back, list, unfolded, where, compose }) {
    switch (state) {
      case "hidden":
        return center(
          h2(t("hiddenTitle")),
          p(t("hiddenText")),
          unsaved ? p(t("hideUnsaved")) : null,
          showFailed ? p(t("showFailed")) : null,
          button(t("show"), act.show),
        );
      case "loading":
        return center(p(t("loading"), "muted"));
      case "none":
        return center(h2(t("noneTitle")), button(t("seeLocal"), () => act.go("local")));
      case "not_found":
        return center(h2(t("notFoundTitle")), back ? null : button(t("again"), act.again));
      case "gone":
        return center(h2(t("answerGone")));
      case "moved":
        return center(h2(t("sentToAsana")), button(t("open"), () => act.moveTo(page.gid)));
      case "desk":
        return desk(page.desk);
      case "local":
        return local(page);
      case "turn":
        return queue(list, unfolded, where);
      case "answer":
        return answered(page.answer);
      case "absent_task":
        return absentTask(page.task.gid, pull);
      case "absent_project":
        return center(h2(t("absentProjectTitle")), p(t("absentProjectText")), copyable("asagao"));
      case "nothing":
        return nothing(page, compose);
      case "task":
        return task(page.task, pull, compose);
      case "project":
        return project(page.project);
      default:
        return guide(state);
    }
  }

  return {
    view,
    inline,
    composer,
    inlineProject,
    inlineSide,
    icon,
    // tabs are the three, of which now is in front; n is how much awaits the user.
    tabs(now, n) {
      const tab = (name, label, ...inside) => {
        const b = el("button", { type: "button", data: { is: `${label} ${name === now}${name === "turn" ? n : ""}` } }, ...inside);
        if (name === now) b.setAttribute("aria-current", "page");
        b.addEventListener("click", () => act.go(name));
        return b;
      };
      return [
        tab("page", t("thisPage"), t("thisPage")),
        tab("local", t("local"), icon("local"), t("local")),
        tab("turn", t("yourTurn"), t("yourTurn"), n > 0 ? el("span", { className: "count", textContent: badge(n) }) : null),
      ];
    },
    // foot is the line below: how old what is shown of the page may be, or where to approve.
    foot(state, lastSync) {
      if (state === "turn") return [p(t("approveElsewhere"))];
      if (!lastSync || !["task", "project", "nothing", "absent_task", "absent_project"].includes(state)) return [];
      return [`${t("lastSync")} `, when(lastSync)];
    },
    // notices are the lines above the rest: failed, the last reading did not work; files,
    // asagao has a newer extension; reload, Chrome still runs the earlier one;
    // unmarked, that the answer was read could not be kept; inline, why nothing is inside
    // Asana's page: "failed" when no place was found for it, "reload" when the page is from
    // before the extension was loaded; place, which place that is ("task" or "project").
    notices({ failed, files, reload, unmarked, inline: inside, place = "task" }) {
      const out = [];
      if (inside === "failed") out.push(el("div", { className: "aside" }, p(t("inlineFailed")), button(t("inlineOff"), () => act.inlineOff(place), "little")));
      if (inside === "reload") out.push(el("div", { className: "aside" }, p(t("inlineReload"))));
      if (unmarked) out.push(el("div", { className: "aside" }, p(t("markFailed"))));
      if (failed) out.push(el("div", { className: "aside" }, p(t("notUpdated"))));
      if (files) out.push(el("div", { className: "aside" }, p(t("newerExtension")), copyable("asagao chrome install"), button(t("reload"), act.reload, "little")));
      else if (reload) out.push(el("div", { className: "aside" }, p(t("reloadExtension")), button(t("reload"), act.reload, "little")));
      return out;
    },
    // retime says anew, in root, how long ago each time was.
    retime(root) {
      const now = Date.now();
      for (const e of root.querySelectorAll("time")) setTime(e, now);
    },
  };
}

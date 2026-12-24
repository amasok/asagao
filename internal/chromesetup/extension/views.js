// Makes the elements of the panel from what lib.js checked. Names, comments and titles were
// written by agents and by others: they are only ever set as text, and a link or a command
// is made only of what lib.js found to have the right form.

import { GUIDES, ago, connection, language, pullURL, showCommand, taskURL } from "./lib.js";

const SVG = "http://www.w3.org/2000/svg";
const ICONS = {
  local: "M4 11l8-7 8 7M6 10v10h12V10M10 20v-6h4v6",
  ai: "M5 9h14v10H5zM12 9V5M9 13.5v1M15 13.5v1",
  you: "M12 4a4 4 0 100 8 4 4 0 000-8M5 20c0-4 3-6 7-6s7 2 7 6",
  hide: "M3 12s3.5-6 9-6 9 6 9 6-3.5 6-9 6-9-6-9-6M12 10a2 2 0 100 4 2 2 0 000-4",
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
// buttons do: again, reload, show, back, copy(text, button), openTask(gid), pull(gid, event).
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
  const named = (name) => name || t("noName");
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

  const heading = (name, sub) => el("div", { className: "title" }, said("h2", "", named(name)), said("p", "small", sub.filter(Boolean).join(dot)));

  function subtaskRow(s) {
    return el("li", { className: "row" }, mark(s.completed), said("span", "grow", named(s.name)), s.awaiting ? awaitingChip() : null, small(who(s.assignee)));
  }

  function placedRow(s) {
    const sub = [who(s.assignee), s.subtasks > 0 ? t("subtaskCount", s.subtasks) : ""].filter(Boolean).join(dot);
    return el(
      "li",
      { className: "row" },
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
    const inside = [
      el("div", { className: "grow" }, said("div", "", named(a.name)), small(sub.filter(Boolean).join(dot))),
      a.awaiting ? awaitingChip() : null,
    ];
    if (!taskURL(a.gid)) return el("li", { className: "row" }, ...inside);
    const b = el("button", { type: "button", className: "row open", title: t("openInAsana") }, ...inside.filter(Boolean));
    b.addEventListener("click", () => act.openTask(a.gid));
    return el("li", {}, b);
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

  function task(d, pull) {
    const out = [heading(d.name, [d.project, d.parent, t("onThisComputer")])];
    if (!d.kept) out.push(unkept(...fetcher(d.gid, pull)));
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
          d.awaiting ? el("p", { className: "small rest", textContent: t("replyInTUI") }) : null,
        ),
      );
    }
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
      const head = s.name ? [localChip(), said("h3", "", s.name), small(String(s.tasks.length))] : null;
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

  function nothing(page) {
    const { name } = page[page.kind];
    return center(name ? said("p", "muted", name) : null, h2(t("nothingTitle")), p(t(page.kind === "project" ? "nothingProject" : "nothingTask")));
  }

  function absentTask(gid, pull) {
    const get = fetcher(gid, pull);
    return center(h2(t("absentTaskTitle")), get.length > 0 ? p(t("absentTaskText")) : null, ...get);
  }

  // view is the elements of the state screenOf gave. pull is how getting the task goes (fetcher).
  function view(state, { page, unsaved, showFailed, pull } = {}) {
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
        return center(h2(t("noneTitle")));
      case "not_found":
        return center(h2(t("notFoundTitle")), button(t("back"), act.back));
      case "absent_task":
        return absentTask(page.task.gid, pull);
      case "absent_project":
        return center(h2(t("absentProjectTitle")), p(t("absentProjectText")), copyable("asagao"));
      case "nothing":
        return nothing(page);
      case "task":
        return task(page.task, pull).filter(Boolean);
      case "project":
        return project(page.project).filter(Boolean);
      default:
        return guide(state);
    }
  }

  return {
    view,
    icon,
    // foot says how old what is shown may be.
    foot: (lastSync) => [`${t("lastSync")} `, when(lastSync)],
    // notices are the lines above the rest: failed, the last reading did not work; files,
    // asagao has a newer extension; reload, Chrome still runs the earlier one.
    notices({ failed, files, reload }) {
      const out = [];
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

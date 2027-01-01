// asagao web (openspec/changes/web-passkey-approval design.md 2 章, design-web.md 1・2・6
// 章): the list of the approvals, an approval's content, and the approval of those whose
// content was opened, with a passkey. The page draws with textContent only (no HTML from
// text, no Markdown drawn), and the dialog lists what the server's begin returned, not
// what the page chose.
"use strict";

(function () {
  const ja = document.documentElement.lang !== "en";
  const W = ja ? {
    title: "asagao — 承認待ち",
    colID: "承認", colState: "状態", colBy: "書き手", colAt: "積んだ時刻", colSummary: "中身",
    empty: "承認待ちのものはありません。",
    hintOpen: "中身を開いた承認だけ選べます。",
    open: "中身", back: "← 一覧",
    pickThis: "この承認を選ぶ",
    approveN: (n) => "選んだ " + n + " 件を Touch ID で承認",
    results: "結果",
    ownTouch: "自分で押していない Touch ID の確かめには触れないでください。",
    cancel: "やめる", touch: "Touch ID で承認",
    confirmTitle: (n) => "Touch ID で " + n + " 件を承認します",
    excluded: "外したもの: ",
    nothingLeft: "承認できるものが残りませんでした",
    noPasskey: "このブラウザは passkey を使えません",
    cancelled: "やめました",
    waiting: "承認しています…",
    failed: (s) => "失敗しました (" + s + ")",
    scope: "ワークスペース", by: "書き手", at: "積んだ時刻", kind: "呼び出し", reason: "わけ",
    field: "欄", after: "後", before: "前",
    links: "リンク", mentions: "知らせる人", notifies: "通知が飛びます", deletes: "消します",
    fingerprint: "指紋", offline: "Asana を読めませんでした。前の値はキャッシュのものです",
    unsafe: "⚠ http・https・mailto 以外",
    none: "(なし)",
    why: (who) => "承認してほしい理由 (" + who + " が書いた文。asagao は中身を確かめていません)", ops: (n) => n + " 件", group: "組",
    edited: "✎ 書き換え", agentValue: "AI の値", agentText: (f) => "AI の" + f + " (開く)",
    editOpen: "書き換える", editTitle: "書き換え",
    editHint: "値を変えた欄だけを送ります。人・プロジェクト・タスクなどは gid を入れるか「候補」から選びます。保存したあと、もう一度中身を見て承認してください。",
    editCheck: "変更を確かめる", editConfirmTitle: "書き換える内容", editBack: "戻る", editSave: "passkey で保存する",
    notEditable: "この変更は書き換えられません", drop: "送らない", excludeThis: "この変更を外す",
    plus: "＋ 欄・変更を足す", plusField: "(欄)", plusRow: "(行)", candidates: "候補", undo: "×",
    nothingToSave: "変えたところがありません", saving: "保存しています…",
    hiddenNote: "(見えない文字・制御文字を含むので、ここでは書き換えられません。TUI で書き換えてください)",
    colLane: "レーン", lane: "レーン", laneAll: "(全部)", laneNone: "(レーンなし)", laneSeeAll: "全部を見る", lanePick: "レーンで絞る",
    laneBand: (l, n) => "レーン " + l + " で絞っています (" + n + " 件)", laneBandNone: (n) => "レーンなしで絞っています (" + n + " 件)",
    laneOthers: (n) => "ほかに " + n + " 件",
    laneEmpty: "このレーンの承認待ちはありません。",
  } : {
    title: "asagao — awaiting approval",
    colID: "Approval", colState: "State", colBy: "Writer", colAt: "Queued", colSummary: "What",
    empty: "Nothing awaits approval.",
    hintOpen: "Only approvals whose content was opened can be chosen.",
    open: "Content", back: "← List",
    pickThis: "Choose this approval",
    approveN: (n) => "Approve the " + n + " chosen with Touch ID",
    results: "Results",
    ownTouch: "Do not touch a Touch ID prompt you did not start.",
    cancel: "Cancel", touch: "Approve with Touch ID",
    confirmTitle: (n) => "Approve " + n + " with Touch ID",
    excluded: "Left out: ",
    nothingLeft: "Nothing was left to approve",
    noPasskey: "This browser cannot use passkeys",
    cancelled: "Cancelled",
    waiting: "Approving…",
    failed: (s) => "Failed (" + s + ")",
    scope: "Workspace", by: "Writer", at: "Queued", kind: "Call", reason: "Why",
    field: "Field", after: "After", before: "Before",
    links: "Links", mentions: "Mentions", notifies: "This notifies people", deletes: "This deletes",
    fingerprint: "Fingerprint", offline: "Asana could not be read: the values before are the local ones",
    unsafe: "⚠ not http, https nor mailto",
    none: "(none)",
    why: (who) => "Why approve these (written by " + who + "; asagao has not checked it)", ops: (n) => n + (n === 1 ? " write" : " writes"), group: "group",
    edited: "✎ changed", agentValue: "AI value", agentText: (f) => "AI's " + f + " (open)",
    editOpen: "Change", editTitle: "Change",
    editHint: "Only the fields whose value you changed are sent. For a person, a project, a task and the like, type its gid or pick it from “Options”. Once saved, look at the content again and approve it.",
    editCheck: "Check the changes", editConfirmTitle: "What changes", editBack: "Back", editSave: "Save with a passkey",
    notEditable: "This write cannot be changed", drop: "Do not send", excludeThis: "Take this write out",
    plus: "+ Add a field or a write", plusField: "(field)", plusRow: "(write)", candidates: "Options", undo: "×",
    nothingToSave: "Nothing was changed", saving: "Saving…",
    hiddenNote: "(holds invisible or control characters: change it in the TUI)",
    colLane: "Lane", lane: "Lane", laneAll: "(all)", laneNone: "(no lane)", laneSeeAll: "See all", lanePick: "Filter by lane",
    laneBand: (l, n) => "Filtered by lane " + l + " (" + n + ")", laneBandNone: (n) => "Filtered to those with no lane (" + n + ")",
    laneOthers: (n) => n + " more not shown",
    laneEmpty: "Nothing of this lane awaits approval.",
  };
  const csrf = document.querySelector('meta[name="asagao-csrf"]').getAttribute("content");
  const $ = (id) => document.getElementById(id);
  const screens = new Map(); // approval ID -> screen id (opened in this page)
  const picked = new Set(); // approval IDs
  let items = [];
  let current = null; // the approval shown
  let begun = null;
  // The lane filter (Issue #303, design.md 7 章): null for all, "" for those with no lane,
  // else a lane (/l/<lane>). The server lists all; the page hides the others and counts
  // them. Lanes are a mark only, unchecked: they go in with textContent like the rest.
  let lane = null;
  const laneRE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
  // listPath is the path of a filter: / for all and for no lane (which has no path of its
  // own: history.state keeps it), /l/<lane> else.
  function listPath(l) { return typeof l === "string" && l !== "" ? "/l/" + l : "/"; }
  function shown(it) { return lane === null || (it.lane || "") === lane; }
  // setLane changes the filter; what was chosen is let go when it changes (design.md 8 章:
  // nothing hidden is approved together).
  function setLane(l) {
    if (l === lane) return;
    lane = l;
    picked.clear();
    updateButton();
  }

  function el(tag, text, cls) {
    const e = document.createElement(tag);
    if (text !== undefined && text !== null) e.textContent = String(text);
    if (cls) e.className = cls;
    return e;
  }
  function clear(e) { while (e.firstChild) e.removeChild(e.firstChild); }
  function status(text, bad) { const s = $("status"); s.textContent = text || ""; s.className = bad ? "ng" : ""; }
  function short(id) { return id.length > 8 ? id.slice(0, 8) + "…" : id; }

  async function call(method, path, body) {
    const opt = { method: method, credentials: "same-origin", headers: { "X-Asagao-CSRF": csrf } };
    if (body !== undefined) {
      opt.headers["Content-Type"] = "application/json";
      opt.body = JSON.stringify(body);
    }
    const r = await fetch(path, opt);
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(typeof j.error === "string" ? j.error : W.failed(r.status));
    return j;
  }
  const post = (path, body) => call("POST", path, body);

  function b64urlToBuf(s) {
    const b = atob(s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4));
    const u = new Uint8Array(b.length);
    for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i);
    return u.buffer;
  }
  function bufToB64url(buf) {
    const u = new Uint8Array(buf);
    let s = "";
    for (let i = 0; i < u.length; i++) s += String.fromCharCode(u[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function updateButton() {
    for (const id of Array.from(picked)) if (!screens.has(id)) picked.delete(id);
    const b = $("approve");
    b.textContent = W.approveN(picked.size);
    b.disabled = picked.size === 0;
    if (current) $("detail-pick").checked = picked.has(current);
  }

  function pick(id, on) {
    if (on && screens.has(id)) picked.add(id); else picked.delete(id);
    updateButton();
    renderList();
  }

  // renderLane draws the lane's choice (when an approval has a lane, or a filter is set) and
  // the band (when filtered): the lane, how many are shown, how many are hidden, "see all".
  function renderLane(visible) {
    const counts = new Map();
    let none = 0;
    for (const it of items) {
      if (it.lane) counts.set(it.lane, (counts.get(it.lane) || 0) + 1); else none++;
    }
    if (typeof lane === "string" && lane !== "" && !counts.has(lane)) counts.set(lane, 0);
    const box = $("lane-box");
    box.hidden = counts.size === 0 && lane === null;
    const sel = $("lane-pick");
    const opts = [["all", W.laneAll + "  " + items.length]];
    for (const l of Array.from(counts.keys()).sort()) opts.push(["l:" + l, l + "  " + counts.get(l)]);
    if (none > 0 || lane === "") opts.push(["none", W.laneNone + "  " + none]);
    const want = lane === null ? "all" : lane === "" ? "none" : "l:" + lane;
    // the choice is made again only when what it lists changed (the list is read every 5
    // seconds: a choice being made is not closed under the hand)
    const key = JSON.stringify(opts);
    if (sel.dataset.key !== key) {
      clear(sel);
      for (const [value, text] of opts) { const o = el("option", text); o.value = value; sel.appendChild(o); }
      sel.dataset.key = key;
      sel.value = want;
    } else if (document.activeElement !== sel) {
      sel.value = want;
    }
    const band = $("lane-band");
    band.hidden = lane === null;
    $("lane-all").hidden = lane === null;
    if (lane !== null) {
      band.textContent = (lane === "" ? W.laneBandNone(visible.length) : W.laneBand(lane, visible.length)) +
        " · " + W.laneOthers(items.length - visible.length);
    }
  }

  // chooseLane is a filter chosen in the page: the path becomes the filter's.
  function chooseLane(l) {
    setLane(l);
    history.pushState({ lane: l }, "", listPath(l));
    renderList();
  }

  function renderList() {
    const body = $("list-body");
    clear(body);
    const visible = items.filter(shown);
    renderLane(visible);
    $("list-empty").hidden = visible.length > 0;
    $("list-empty").textContent = lane === null ? W.empty : W.laneEmpty;
    for (const it of visible) {
      const tr = el("tr");
      const td0 = el("td");
      const cb = el("input");
      cb.type = "checkbox";
      cb.disabled = !it.approvable || !screens.has(it.id);
      cb.checked = picked.has(it.id) && !cb.disabled;
      cb.addEventListener("change", () => pick(it.id, cb.checked));
      td0.appendChild(cb);
      tr.appendChild(td0);
      tr.appendChild(el("td", short(it.id), "mono"));
      tr.appendChild(el("td", it.state_word));
      tr.appendChild(el("td", it.lane || "", "mono"));
      tr.appendChild(el("td", it.created_by));
      tr.appendChild(el("td", it.created_at));
      const sum = el("td", it.summary + "  (" + W.ops(it.ops || 0) + ")");
      if (it.reason) sum.appendChild(el("div", W.reason + ": " + it.reason, "ng"));
      tr.appendChild(sum);
      const td = el("td");
      if (it.approvable) {
        const b = el("button", W.open);
        b.type = "button";
        b.addEventListener("click", () => openDetail(it.id, true));
        td.appendChild(b);
      }
      tr.appendChild(td);
      body.appendChild(tr);
    }
  }

  async function loadList() {
    try {
      const j = await call("GET", "/api/approvals");
      items = j.items || [];
      const live = new Set(items.filter((x) => x.approvable).map((x) => x.id));
      for (const id of Array.from(screens.keys())) if (!live.has(id)) screens.delete(id);
      updateButton();
      renderList();
    } catch (e) { status(e.message, true); }
  }

  function row(tbl, cells, cls) {
    const tr = el("tr", null, cls);
    for (const c of cells) tr.appendChild(el("td", c, "pre"));
    tbl.appendChild(tr);
  }

  function renderContent(sc, read, fp) {
    const box = $("detail-body");
    clear(box);
    const meta = el("p");
    meta.textContent = (sc.lane ? W.lane + " " + sc.lane + "   " : "") + W.by + " " + sc.created_by + "   " + W.at + " " + sc.created_at + "   " + W.kind + " " + sc.kind +
      "   " + W.scope + " " + sc.scope;
    box.appendChild(meta);
    box.appendChild(el("p", sc.state_word + (sc.reason ? ": " + sc.reason : ""), sc.reason ? "ng" : ""));
    if ((sc.rationale || []).length) { // the agent's words, in a frame of their own (text only)
      const why = el("div", null, "why");
      why.appendChild(el("p", W.why(sc.created_by), "dim"));
      for (const line of sc.rationale) why.appendChild(el("p", line, "why-line"));
      box.appendChild(why);
    }
    if (sc.edited) box.appendChild(el("p", sc.edited, "warn")); // a person changed it (Issue #294)
    box.appendChild(el("p", W.ops(sc.ops || 0), "dim"));
    if (read.offline) box.appendChild(el("p", W.offline, "warn"));
    for (const w of sc.warnings || []) box.appendChild(el("p", w, "warn"));
    (sc.entries || []).forEach((e, i) => {
      const sec = el("section", null, "entry");
      sec.appendChild(el("h3", "[" + e.seq + "] " + e.target + (e.edited ? "   " + W.edited : "")));
      if (e.group) sec.appendChild(el("p", W.group + ": " + e.group, "dim"));
      sec.appendChild(el("p", e.what, e.deletes ? "ng" : ""));
      if (e.deletes) sec.appendChild(el("p", W.deletes, "ng"));
      if (e.notifies) sec.appendChild(el("p", W.notifies, "warn"));
      if (e.form === "fields") {
        const t = el("table");
        row(t, [W.field, (read.before || [])[i] || W.before, W.after], "head");
        for (const f of e.fields || []) row(t, [f.label, f.before, f.after]);
        sec.appendChild(t);
      }
      if (e.title) sec.appendChild(el("p", e.title));
      if (e.before !== undefined) {
        sec.appendChild(el("p", W.before, "dim"));
        sec.appendChild(el("pre", e.before, "box dim"));
        sec.appendChild(el("p", W.after));
      }
      if (e.body !== undefined) sec.appendChild(el("pre", e.body, "box"));
      if (e.form === "body" || (e.links || []).length || (e.mentions || []).length) {
        const ul = el("ul");
        if (!(e.links || []).length && !e.more) ul.appendChild(el("li", W.links + ": " + W.none));
        for (const l of e.links || []) ul.appendChild(el("li", (l.unsafe ? W.unsafe + " " : "") + l.text + " → " + l.href, l.unsafe ? "ng" : ""));
        sec.appendChild(ul);
        if ((e.mentions || []).length || !e.more) sec.appendChild(el("p", W.mentions + ": " + ((e.mentions || []).join(", ") || W.none)));
      }
      if (e.attached) sec.appendChild(el("p", e.attached));
      if ((e.items || []).length) {
        const t = el("table");
        for (const it of e.items) row(t, [it.key, it.value]);
        sec.appendChild(t);
      }
      for (const a of e.agent || []) { // the agent's values of what a person changed: a long one folded
        if (a.value.length > 80 || a.value.includes("\n")) {
          const d = el("details", null, "dim");
          d.appendChild(el("summary", W.agentText(a.key)));
          d.appendChild(el("pre", a.value, "box dim"));
          sec.appendChild(d);
        } else {
          sec.appendChild(el("p", W.agentValue + " (" + a.key + "): " + a.value, "dim"));
        }
      }
      box.appendChild(sec);
    });
    for (const x of sc.excluded || []) box.appendChild(el("p", x, "dim"));
    box.appendChild(el("p", W.fingerprint + " " + fp + "…", "mono"));
  }

  // openDetail opens the content of approval id. direct: the page itself was opened on it
  // (its URL), not from the list.
  async function openDetail(id, push, direct) {
    current = id;
    $("list-box").hidden = true;
    $("detail").hidden = false;
    $("detail-title").textContent = W.colID + " " + id;
    clear($("detail-body"));
    closeEdit();
    $("edit-open").hidden = true;
    $("detail-pick").disabled = true;
    if (push) history.pushState({ from: "list" }, "", "/a/" + id); // (so that a reload is not taken for its URL opened)
    status("");
    try {
      const j = await post("/api/screens", { approval: id });
      if (current !== id) return;
      // what is opened from the list is chosen by the user only, not by looking at it
      if (direct) picked.add(id);
      showScreen(id, j);
    } catch (e) {
      if (current === id) status(e.message, true);
    }
  }

  // showScreen draws a screen the server made (and bound to this session) of approval id.
  function showScreen(id, j) {
    screens.set(id, j.screen);
    $("detail-title").textContent = W.colID + " " + id + (j.content && j.content.lane ? "  ·  " + W.lane + " " + j.content.lane : "");
    renderContent(j.content, j.read || {}, j.fingerprint);
    specs = j.edit || [];
    closeEdit();
    $("edit-open").hidden = !specs.some((s) => s.editable);
    $("detail-pick").disabled = false;
    updateButton();
    if (j.message) status(j.message);
  }

  // --- a person's change (Issue #294 段 5, design-web-edit.md) ---
  // The inputs are made from the screen's specs; only the fields whose value changed are
  // sent, as gids and texts. Every value goes in with textContent or .value.

  let specs = []; // what each entry of the screen shown may change
  let editRows = []; // the inputs of the change being written: {seq, collect()}
  let editPreview = null; // the server's preview id
  let editBegun = null;

  function closeEdit() {
    $("edit-box").hidden = true;
    clear($("edit-body"));
    editRows = [];
  }

  // optionsFor fetches the values to choose for field of entry seq (kind: of a write
  // added), narrowed by what ctx() gives (project, custom type, field).
  async function optionsFor(seq, field, kind, extra, q) {
    const p = new URLSearchParams({ screen: screens.get(current) || "", seq: String(seq), field: field, q: q || "" });
    if (kind) p.set("kind", kind);
    for (const k of Object.keys(extra || {})) if (extra[k]) p.set(k, extra[k]);
    const j = await call("GET", "/api/edit/options?" + p.toString());
    return j.options || [];
  }

  // input makes the input of a field of type typ with value v: {node, get()}. A value to
  // choose has a list filled from the options (its name shown next to it).
  function input(seq, f, kind, v, name, extra) {
    const wrap = el("span");
    let node;
    switch (f.type) {
      case "long":
        node = el("textarea"); node.rows = 6; node.cols = 60; node.value = v; break;
      case "date":
        node = el("input"); node.type = "date"; node.value = v; break;
      case "bool":
        node = el("input"); node.type = "checkbox"; node.checked = v === "true"; break;
      case "text": case "number":
        node = el("input"); node.type = "text"; node.size = 40; node.value = v; break;
      default: { // a value to choose: its gid (or a fixed value)
        node = el("input"); node.type = "text"; node.size = 24; node.value = v;
        const shown = el("span", name || "", "dim");
        const btn = el("button", W.candidates); btn.type = "button";
        const sel = el("select"); sel.hidden = true;
        btn.addEventListener("click", async () => {
          try {
            const opts = await optionsFor(seq, f.field, kind, extra ? extra() : {}, node.value === v ? "" : node.value);
            clear(sel);
            sel.appendChild(el("option", "—"));
            for (const o of opts) {
              const op = el("option", o.name + " (" + o.gid + ")");
              op.value = o.gid;
              sel.appendChild(op);
            }
            sel.hidden = false;
          } catch (e) { status(e.message, true); }
        });
        sel.addEventListener("change", () => {
          if (!sel.value || sel.selectedIndex === 0) return;
          node.value = sel.value;
          shown.textContent = sel.options[sel.selectedIndex].textContent;
        });
        wrap.appendChild(node); wrap.appendChild(document.createTextNode(" ")); wrap.appendChild(btn);
        wrap.appendChild(document.createTextNode(" ")); wrap.appendChild(sel);
        wrap.appendChild(document.createTextNode(" ")); wrap.appendChild(shown);
        return { node: wrap, get: () => node.value };
      }
    }
    wrap.appendChild(node);
    return { node: wrap, get: () => (f.type === "bool" ? String(node.checked) : node.value) };
  }

  function openEdit() {
    const box = $("edit-body");
    clear(box);
    editRows = [];
    for (const sp of specs) {
      const sec = el("section", null, "entry");
      sec.appendChild(el("h3", "[" + sp.seq + "] " + sp.target));
      if (!sp.editable) {
        sec.appendChild(el("p", W.notEditable, "dim"));
        box.appendChild(sec);
        continue;
      }
      const t = el("table");
      sec.appendChild(t);
      const inputs = {}; // the inputs of the entry's fields, by field
      const fieldRow = (f, v, name, plus, extra) => {
        const tr = el("tr");
        tr.appendChild(el("td", f.label + (plus ? " ＋" : "")));
        // (a value holding invisible or control characters is shown in another form: not
        // changed here, so that form is never sent; it may still be left out)
        const inp = f.hidden ? { node: el("span", v + "  " + W.hiddenNote, "pre dim"), get: () => v }
          : input(sp.seq, f, "", v, name, extra);
        inputs[f.field] = inp;
        const td = el("td");
        td.appendChild(inp.node);
        tr.appendChild(td);
        const td2 = el("td");
        let drop = null;
        if (f.droppable) {
          const lab = el("label");
          drop = el("input"); drop.type = "checkbox";
          lab.appendChild(drop); lab.appendChild(document.createTextNode(" " + W.drop));
          td2.appendChild(lab);
        }
        if (plus) {
          const x = el("button", W.undo); x.type = "button";
          x.addEventListener("click", () => { tr.remove(); editRows = editRows.filter((r) => r !== row); });
          td2.appendChild(x);
        }
        tr.appendChild(td2);
        t.appendChild(tr);
        const row = { seq: sp.seq, collect: (out) => {
          const val = inp.get();
          if (drop && drop.checked) out.changes.push({ seq: sp.seq, field: f.field, value: "", drop: true });
          else if (plus || val !== v) out.changes.push({ seq: sp.seq, field: f.field, value: val, plus: !!plus });
        } };
        editRows.push(row);
        return inp;
      };
      const project = () => (inputs.project ? inputs.project.get() : ""); // as written now (for its sections)
      for (const f of sp.fields) fieldRow(f, f.value, f.name, false, () => ({ project: project() }));
      // + a field it lacks, or a write next to it
      const plus = el("select");
      plus.appendChild(el("option", W.plus));
      for (const f of sp.addable) { const o = el("option", f.label + "  " + W.plusField); o.value = "f:" + f.field; plus.appendChild(o); }
      for (const r of sp.rows) { const o = el("option", r.label + "  " + W.plusRow); o.value = "r:" + r.kind; plus.appendChild(o); }
      plus.hidden = !sp.addable.length && !sp.rows.length;
      plus.addEventListener("change", () => {
        const v = plus.value;
        plus.selectedIndex = 0;
        if (v.startsWith("f:")) {
          const f = sp.addable.find((x) => x.field === v.slice(2));
          if (!f) return;
          if (f.type === "custom_field") { addCustomField(sp, t); return; }
          fieldRow(f, "", "", true, () => ({ project: project() }));
        } else if (v.startsWith("r:")) {
          const r = sp.rows.find((x) => x.kind === v.slice(2));
          if (r) addWrite(sp, r, t);
        }
      });
      sec.appendChild(plus);
      const lab = el("label");
      const ex = el("input"); ex.type = "checkbox";
      lab.appendChild(ex); lab.appendChild(document.createTextNode(" " + W.excludeThis));
      sec.appendChild(el("p")).appendChild(lab);
      editRows.push({ seq: sp.seq, collect: (out) => { if (ex.checked) out.exclude.push(sp.seq); } });
      box.appendChild(sec);
    }
    $("edit-box").hidden = false;
  }

  // addCustomField adds a custom field to a create: the field chosen, then its value.
  function addCustomField(sp, t) {
    const tr = el("tr");
    const fieldIn = input(sp.seq, { field: "custom_field", type: "custom_field" }, "", "", "", null);
    const valueIn = el("input"); valueIn.type = "text"; valueIn.size = 24;
    const td = el("td"); td.appendChild(fieldIn.node);
    const td2 = el("td"); td2.appendChild(valueIn);
    const x = el("button", W.undo); x.type = "button";
    tr.appendChild(td); tr.appendChild(td2); tr.appendChild(el("td")).appendChild(x);
    t.appendChild(tr);
    const row = { seq: sp.seq, collect: (out) => {
      const g = fieldIn.get().trim();
      if (g) out.changes.push({ seq: sp.seq, field: "custom_fields." + g, value: valueIn.value, plus: true });
    } };
    x.addEventListener("click", () => { tr.remove(); editRows = editRows.filter((r) => r !== row); });
    editRows.push(row);
  }

  // addWrite adds a write of kind r next to entry sp (to its task).
  function addWrite(sp, r, t) {
    const tr = el("tr");
    tr.appendChild(el("td", "＋ " + r.label));
    const td = el("td");
    const ins = {};
    for (const f of r.fields) {
      const extra = () => ({ project: ins.project ? ins.project.get() : "", field_gid: ins.field ? ins.field.get() : "" });
      ins[f.field] = input(sp.seq, f, r.kind, "", "", extra);
      td.appendChild(el("div", f.label)).appendChild(ins[f.field].node);
    }
    tr.appendChild(td);
    const x = el("button", W.undo); x.type = "button";
    tr.appendChild(el("td")).appendChild(x);
    t.appendChild(tr);
    const row = { seq: sp.seq, collect: (out) => {
      const fields = {};
      for (const k of Object.keys(ins)) fields[k] = ins[k].get();
      out.add_rows.push({ kind: r.kind, target: sp.target, fields: fields });
    } };
    x.addEventListener("click", () => { tr.remove(); editRows = editRows.filter((q) => q !== row); });
    editRows.push(row);
  }

  async function checkEdit() {
    const id = current;
    const out = { screen: screens.get(id) || "", changes: [], exclude: [], add_rows: [] };
    for (const r of editRows) r.collect(out);
    if (!out.changes.length && !out.exclude.length && !out.add_rows.length) { status(W.nothingToSave, true); return; }
    try {
      const j = await post("/api/edit/preview", out);
      editPreview = j.preview;
      const ul = $("edit-lines");
      clear(ul);
      for (const line of j.lines || []) ul.appendChild(el("li", line));
      $("edit-note").textContent = j.note || "";
      $("edit-confirm").showModal();
    } catch (e) { status(e.message, true); }
  }

  async function saveEdit() {
    const id = current;
    if (!editPreview || !id) return;
    if (!window.PublicKeyCredential || !navigator.credentials) { status(W.noPasskey, true); return; }
    $("edit-save").disabled = true;
    try {
      const b = await post("/api/edit/begin", { preview: editPreview });
      editBegun = b;
      let cred;
      try {
        cred = await navigator.credentials.get({ publicKey: {
          challenge: b64urlToBuf(b.challenge), rpId: b.rp_id, timeout: b.timeout_ms,
          userVerification: "required",
          allowCredentials: (b.allow || []).map((x) => ({ type: "public-key", id: b64urlToBuf(x) })),
        } });
      } catch (e) {
        editBegun = null;
        $("edit-confirm").close();
        status(W.cancelled);
        return;
      }
      $("edit-confirm").close();
      status(W.saving);
      const j = await post("/api/edit/finish", {
        begin: b.begin, id: bufToB64url(cred.rawId),
        clientDataJSON: bufToB64url(cred.response.clientDataJSON),
        authenticatorData: bufToB64url(cred.response.authenticatorData),
        signature: bufToB64url(cred.response.signature),
      });
      editBegun = null;
      editPreview = null;
      if (current === id) showScreen(id, j);
      loadList();
    } catch (e) {
      if ($("edit-confirm").open) $("edit-confirm").close();
      status(e.message, true);
    } finally {
      $("edit-save").disabled = false;
    }
  }

  function showList(push) {
    current = null;
    closeEdit();
    $("detail").hidden = true;
    $("list-box").hidden = false;
    if (push) history.pushState({ lane: lane }, "", listPath(lane));
    // what the filter hides is not kept chosen (an approval opened by its path, then the
    // list of another lane)
    for (const it of items) if (!shown(it)) picked.delete(it.id);
    updateButton();
    renderList();
  }

  async function approve() {
    const ids = Array.from(picked).filter((id) => screens.has(id));
    if (!ids.length) return;
    if (!window.PublicKeyCredential || !navigator.credentials) { status(W.noPasskey, true); return; }
    $("approve").disabled = true;
    try {
      const j = await post("/api/approve/begin", { screens: ids.map((id) => screens.get(id)) });
      const list = $("confirm-list"), ex = $("confirm-excluded");
      clear(list); clear(ex);
      for (const it of j.items || []) {
        const li = el("li", short(it.approval) + "  " + it.summary + "  " + it.fingerprint, "mono");
        for (const h of it.heads || []) li.appendChild(el("div", h, "head-line")); // (two may have the same summary)
        list.appendChild(li);
      }
      for (const x of j.excluded || []) ex.appendChild(el("li", W.excluded + short(x.approval) + " " + x.message));
      for (const x of j.excluded || []) { picked.delete(x.approval); screens.delete(x.approval); }
      if (!j.begin) { status(W.nothingLeft, true); updateButton(); renderList(); return; }
      begun = j;
      $("confirm-title").textContent = W.confirmTitle((j.items || []).length);
      $("confirm").showModal();
    } catch (e) {
      status(e.message, true);
      updateButton();
    }
  }

  async function cancel() {
    $("confirm").close();
    if (begun) { const b = begun; begun = null; try { await post("/api/approve/cancel", { begin: b.begin }); } catch (e) { /* (the challenge expires) */ } }
    status(W.cancelled);
    updateButton();
  }

  async function touch() {
    const b = begun;
    if (!b) return;
    $("confirm-ok").disabled = true;
    let cred;
    try {
      cred = await navigator.credentials.get({ publicKey: {
        challenge: b64urlToBuf(b.challenge), rpId: b.rp_id, timeout: b.timeout_ms,
        userVerification: "required",
        allowCredentials: (b.allow || []).map((id) => ({ type: "public-key", id: b64urlToBuf(id) })),
      } });
    } catch (e) {
      $("confirm-ok").disabled = false;
      await cancel();
      return;
    }
    $("confirm-ok").disabled = false;
    $("confirm").close();
    begun = null;
    status(W.waiting);
    try {
      await post("/api/approve/finish", {
        begin: b.begin, id: bufToB64url(cred.rawId),
        clientDataJSON: bufToB64url(cred.response.clientDataJSON),
        authenticatorData: bufToB64url(cred.response.authenticatorData),
        signature: bufToB64url(cred.response.signature),
      });
      for (const it of b.items || []) { picked.delete(it.approval); screens.delete(it.approval); }
      await results(b.begin);
    } catch (e) {
      status(e.message, true);
    }
    updateButton();
    loadList();
  }

  async function results(id) {
    for (;;) {
      const j = await call("GET", "/api/results/" + encodeURIComponent(id));
      if (j.done) {
        const ul = $("results");
        clear(ul);
        for (const r of j.results || []) {
          ul.appendChild(el("li", short(r.approval) + "  " + r.summary + "  " + r.message,
            r.outcome === "sent" || r.outcome === "queued" ? "ok" : "ng"));
        }
        $("results-box").hidden = false;
        status("");
        return;
      }
      await new Promise((ok) => setTimeout(ok, 1000));
    }
  }

  // route shows what the path names: an approval (/a/<ID>; the filter stays, so "back"
  // returns to the list it came from), the list of a lane (/l/<lane>) or all (/; or those
  // with no lane, when history.state says so).
  function route(push, direct) {
    const m = /^\/a\/([A-Za-z0-9_]{1,64})$/.exec(location.pathname);
    if (m) { openDetail(m[1], push, direct); return; }
    const l = /^\/l\/(.+)$/.exec(location.pathname);
    if (l && laneRE.test(l[1])) setLane(l[1]);
    else setLane(history.state && history.state.lane === "" ? "" : null);
    showList(push);
  }

  document.addEventListener("DOMContentLoaded", () => {
    for (const e of document.querySelectorAll("[data-t]")) e.textContent = W[e.getAttribute("data-t")];
    $("back").addEventListener("click", () => showList(true));
    $("lane-pick").addEventListener("change", () => {
      const v = $("lane-pick").value;
      chooseLane(v === "all" ? null : v === "none" ? "" : v.slice(2));
    });
    $("lane-all").addEventListener("click", () => chooseLane(null));
    $("detail-pick").addEventListener("change", () => { if (current) pick(current, $("detail-pick").checked); });
    $("approve").addEventListener("click", approve);
    $("confirm-cancel").addEventListener("click", cancel);
    $("confirm").addEventListener("cancel", (ev) => { ev.preventDefault(); cancel(); });
    $("confirm-ok").addEventListener("click", touch);
    $("edit-open").addEventListener("click", openEdit);
    $("edit-cancel").addEventListener("click", closeEdit);
    $("edit-check").addEventListener("click", checkEdit);
    $("edit-back").addEventListener("click", () => $("edit-confirm").close());
    $("edit-save").addEventListener("click", saveEdit);
    window.addEventListener("popstate", () => route(false));
    updateButton();
    loadList();
    route(false, !(history.state && history.state.from === "list"));
    setInterval(loadList, 5000);
  });
})();

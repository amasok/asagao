// Writing a local comment on the Asana task in front (add_comment; design-write.md): the
// text as the host takes it, the drafts, the sending, and what the box to write in does. The
// frame inside Asana's page and the panel share it. Nothing here goes to Asana.

import { readHidden } from "./hidden.js";
import { checkMine } from "./lib.js";

export const MAX = 2000; // characters of one comment (desk.ChromeCommentMax)
export const NEAR = 1800; // above that many, how many are left is said
export const SAVE_AFTER = 300; // a draft is kept that long after the last key
export const KEPT = 5; // drafts, the newest
export const OLD = 3_600_000; // a draft older than that is gone
export const VISIBLE_FOR = 500; // the box is to be seen whole that long before it sends
export const WHY_AFTER = 1000; // why it cannot send yet is said that long after it was opened (the frame grows first)

const DRAFT = "draft:"; // and the gid of the task, in storage.session
const KEEP_CHARS = 4 * MAX; // of a draft: more than can be sent is not kept

// clean is s as the host takes it: line ends as "\n", and without what it refuses (control
// characters, the separators U+2028 and U+2029, what changes the direction of text, tag
// characters; internal/termsafe).
export function clean(s) {
  const out = String(s)
    .replace(/\r\n?/g, "\n")
    .replace(/[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u2028\u2029\u202a-\u202e\u2066-\u2069\u{e0000}-\u{e007f}]/gu, "");
  return typeof out.toWellFormed === "function" ? out.toWellFormed() : out;
}

// length counts as the host does: characters, not the units of JavaScript.
export const length = (s) => [...s].length;

// sendable tells whether the host takes text as it is.
export const sendable = (text) => typeof text === "string" && clean(text) === text && text.trim() !== "" && length(text) <= MAX;

// drafts are the texts being written, one for a task, in storage.session: { text, at, mine }
// with mine only once it was sent (what add_comment was given, so that sending it again
// cannot write it twice). They are the one text the extension keeps: in memory only, not
// where the content script or the page reads, and not while hidden.
export function drafts(chrome, now = Date.now) {
  const area = chrome.storage.session;
  const key = (gid) => DRAFT + gid;
  const fresh = (d) => d !== null && typeof d === "object" && typeof d.text === "string" && Number.isFinite(d.at) && Math.abs(now() - d.at) < OLD;

  async function all() {
    return Object.entries(await area.get(null)).filter(([k]) => k.startsWith(DRAFT));
  }

  const kept = {
    // read is the draft of task gid, null when there is none.
    async read(gid) {
      try {
        const d = (await area.get(key(gid)))[key(gid)];
        if (d === undefined) return null;
        if (fresh(d)) return { text: d.text, mine: checkMine(d.mine) };
        await area.remove(key(gid));
      } catch {
        // (as none)
      }
      return null;
    },
    // save keeps text for task gid, and tells whether it is kept. mine is what it was sent
    // with; null takes that away, and undefined leaves what is there.
    async save(gid, text, mine) {
      try {
        if (await readHidden(chrome)) return false;
        const d = { text: text.slice(0, KEEP_CHARS), at: now() };
        const with_ = mine === undefined ? (await kept.read(gid))?.mine : mine;
        if (with_) d.mine = with_;
        await area.set({ [key(gid)]: d });
        const others = (await all()).filter(([k]) => k !== key(gid));
        const young = others.filter(([, v]) => fresh(v)).sort(([, a], [, b]) => b.at - a.at);
        const gone = others.map(([k]) => k).filter((k) => !young.slice(0, KEPT - 1).some(([y]) => y === k));
        if (gone.length > 0) await area.remove(gone);
        if (!(await readHidden(chrome))) return true;
        await area.remove(key(gid)); // (hidden meanwhile)
      } catch {
        // (not kept)
      }
      return false;
    },
    async remove(gid) {
      await area.remove(key(gid)).catch(() => {});
    },
    // clear takes all of them away.
    async clear() {
      const keys = (await all()).map(([k]) => k);
      if (keys.length > 0) await area.remove(keys);
    },
  };
  return kept;
}

// What the host says when it surely wrote nothing. After anything else (no answer in time,
// asagao ended, the store was busy) it is not known whether the comment is there.
const NOT_WRITTEN = ["bad_request", "moved", "limit", "full", "comment_changed", "agent", "not_found", "no_store", "old_store", "new_store", "bad_config", "protocol", "unknown_command"];

async function attempt(ask, args) {
  try {
    await ask(args);
    return null;
  } catch (e) {
    return typeof e?.code === "string" ? e.code : "internal";
  }
}

// place has the host write the comment: ask(args) sends one add_comment to an asagao of its
// own. When it is not known whether it was written, the same is sent once more, with the
// same mine: the host then says that it is there (and writes no second), or writes it. It
// gives { ok: true }, { error } when nothing was written, or { unknown: true } when it is
// still not known (with moved, when the page went on meanwhile).
export async function place(ask, args) {
  const first = await attempt(ask, args);
  if (first === null) return { ok: true };
  if (NOT_WRITTEN.includes(first)) return { error: first };
  const second = await attempt(ask, args);
  if (second === null) return { ok: true };
  if (second === "moved") return { unknown: true, moved: true };
  return NOT_WRITTEN.includes(second) ? { error: second } : { unknown: true };
}

// sender gives send({ url, gid, text, mine }), which writes a comment and keeps its draft in
// step. url is the address of the page, or a function that gives it each time it is sent
// (null when the page is no more one of Asana): a page that went on meanwhile is refused.
// Of the draft: before it is sent the draft has what it is sent with, and one sent before and not
// known to be written is sent with what that had. Nothing is sent when the draft cannot be
// kept. Written, the draft goes; surely not written, it stays without mine, so that the next
// goes with what the conversation is then. Two of the same task at a time are one.
export function sender(chrome, ask, now = Date.now) {
  const kept = drafts(chrome, now);
  const flights = new Map(); // gid → { text, result }

  async function run({ url, gid, text, mine }) {
    const use = (await kept.read(gid))?.mine ?? mine;
    if (!(await kept.save(gid, text, use))) return { error: "unsaved" };
    const result = await place(
      async (args) => {
        const at = typeof url === "function" ? await url() : url;
        if (typeof at !== "string") throw Object.assign(new Error("moved"), { code: "moved" });
        return ask({ url: at, ...args });
      },
      { gid, text, mine: use },
    );
    if (result.ok) await kept.remove(gid);
    else if (result.error) await kept.save(gid, text, null);
    return result;
  }

  return function send(what) {
    const flying = flights.get(what.gid);
    if (flying) return flying.text === what.text ? flying.result : Promise.resolve({ error: "busy" });
    const result = run(what)
      .catch(() => ({ unknown: true }))
      .finally(() => flights.delete(what.gid));
    flights.set(what.gid, { text: what.text, result });
    return result;
  };
}

// keepIn puts nodes in parent, with keep in the place of the one of them that is the slot
// (data-slot). When keep is in parent already it is not touched: what is written in it, where
// the cursor is and what is being composed stay. Without a slot, keep goes.
export function keepIn(parent, keep, nodes) {
  const at = nodes.findIndex((n) => n?.dataset?.slot !== undefined);
  if (at < 0) return parent.replaceChildren(...nodes);
  const before = nodes.slice(0, at);
  const after = nodes.slice(at + 1);
  if (keep.parentNode !== parent) return parent.replaceChildren(...before, keep, ...after);
  for (const c of [...parent.childNodes]) if (c !== keep) c.remove();
  keep.before(...before);
  keep.after(...after);
}

// What is said when it could not be written, by what send gave.
const ERRORS = { limit: "composeLimit", full: "composeFull", comment_changed: "composeChanged", agent: "composeAgent", moved: "composeMoved" };

// makeComposer is the box to write in: ui is its elements (views.composer). It is made once
// and shown for one task at a time: show({ gid, name, mine }), or show(null) for none.
//   send({ gid, text, mine })  writes it: what sender's send gives
//   guard(block, changed)      watches whether the block is seen: { ok(), why() }, why being
//                              "outside", "covered" or null. Without it, it is taken as seen
//   changed()                  is called when the conversation is to be read again
// One function sends, for the button and for the keys: only for something the user did
// (isTrusted), not while a character is being composed, and only while the block is seen.
export function makeComposer(ui, { t, kept, send, guard = null, changed = () => {}, mac = false }) {
  let task = null;
  let opened = false;
  let sending = false;
  let composing = false;
  let error = null; // the key of what is said
  let epoch = 0; // of the task shown: what began for another is dropped
  let timer;
  let quiet; // the timer of the time after opening in which why it is not seen is not said
  let saving = Promise.resolve();
  const watch = guard ? guard(ui.box, render) : null;
  const label = `${t("composePut")} ${mac ? "⌘⏎" : "Ctrl+⏎"}`;

  function render() {
    ui.node.hidden = !task;
    ui.node.className = opened ? "compose opened" : "compose";
    ui.open.hidden = opened;
    ui.box.hidden = !opened;
    if (!task) return;
    const name = t("composeTo", task.name || t("noName"));
    if (ui.target.textContent !== name) ui.target.textContent = name;
    const text = clean(ui.text.value);
    const n = length(text);
    const why = opened && watch && quiet === undefined ? watch.why() : null;
    ui.count.hidden = n <= NEAR;
    ui.count.textContent = n > MAX ? t("composeOver", n - MAX) : t("composeLeft", MAX - n);
    ui.put.disabled = sending || text.trim() === "" || n > MAX || Boolean(watch && !watch.ok());
    ui.put.textContent = sending ? t("composePutting") : label;
    ui.text.readOnly = sending;
    ui.cancel.disabled = sending;
    const said = why === "outside" ? t("composeOutside") : why === "covered" ? t("composeCovered") : error ? t(error) : "";
    if (ui.note.textContent !== said) ui.note.textContent = said;
    ui.note.hidden = said === "";
    if (ui.panel) ui.panel.hidden = !(opened && (why || error === "composeFailed" || error === "composeUnsure"));
  }

  // save keeps what is written as the draft, or takes the draft away when nothing is.
  function save() {
    clearTimeout(timer);
    timer = undefined;
    if (!task) return;
    const { gid } = task;
    const text = ui.text.value;
    saving = saving.then(() => (text.trim() === "" ? kept.remove(gid) : kept.save(gid, text))).catch(() => {});
  }

  // open shows the box; why it cannot send is said only when that lasts.
  function open() {
    opened = true;
    error = null;
    clearTimeout(quiet);
    quiet = setTimeout(() => {
      quiet = undefined;
      render();
    }, WHY_AFTER);
    render();
  }

  async function restore() {
    const mine = epoch;
    const d = await kept.read(task.gid);
    if (mine !== epoch || !d || d.text === "" || ui.text.value !== "") return;
    ui.text.value = d.text;
    open();
  }

  async function submit(event) {
    if (event?.isTrusted !== true || event.isComposing || composing || sending || !task || !opened) return;
    const text = clean(ui.text.value);
    if (!sendable(text)) return;
    if (watch && !watch.ok()) return render();
    const mine = epoch;
    const { gid } = task;
    sending = true;
    error = null;
    clearTimeout(timer); // (the draft is the sender's from here on)
    timer = undefined;
    render();
    await saving;
    let result;
    try {
      result = await send({ gid, text, mine: task.mine });
    } catch {
      result = null;
    }
    if (mine !== epoch) return;
    sending = false;
    const ok = result?.ok === true;
    if (ok) {
      opened = false;
      ui.text.value = "";
    } else if (typeof result?.error === "string") {
      error = ERRORS[result.error] ?? "composeFailed";
    } else {
      error = result?.moved === true ? "composeUnsure" : "composeFailed";
    }
    render();
    if (ok || result?.error === "comment_changed") changed();
  }

  ui.open.addEventListener("click", (event) => {
    if (event?.isTrusted !== true || !task) return;
    open();
    ui.text.focus();
  });
  ui.put.addEventListener("click", submit);
  ui.cancel.addEventListener("click", () => {
    if (!task || sending) return;
    const { gid } = task;
    clearTimeout(timer);
    timer = undefined;
    opened = false;
    error = null;
    ui.text.value = "";
    saving = saving.then(() => kept.remove(gid));
    render();
  });
  ui.text.addEventListener("compositionstart", () => (composing = true));
  ui.text.addEventListener("compositionend", () => (composing = false));
  ui.text.addEventListener("input", () => {
    if (!task || sending) return;
    error = null;
    clearTimeout(timer);
    timer = setTimeout(save, SAVE_AFTER);
    render();
  });
  ui.text.addEventListener("keydown", (event) => {
    if (event.isComposing || composing) return; // (the key is the composition's)
    if (event.key === "Escape") {
      if (sending) return;
      opened = false; // (what is written stays, here and as the draft)
      render();
      ui.open.focus();
    } else if (event.key === "Enter" && (mac ? event.metaKey : event.ctrlKey)) {
      event.preventDefault();
      submit(event);
    }
  });
  render();

  return {
    node: ui.node,
    // show has the box be of task next, or of none. Of the same task, only what it is sent
    // with (and the name) changes: what is written is not touched.
    show(next) {
      if ((next?.gid ?? null) === (task?.gid ?? null)) {
        if (task) Object.assign(task, { name: next.name, mine: next.mine });
        return render();
      }
      if (timer !== undefined) save(); // (of the task before)
      epoch++;
      task = next ? { gid: next.gid, name: next.name, mine: next.mine } : null;
      opened = sending = composing = false;
      error = null;
      ui.text.value = "";
      render();
      if (task) restore();
    },
  };
}

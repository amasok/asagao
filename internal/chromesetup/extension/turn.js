// What awaits the user, as the panels and the service worker share it (design-panel.md 2.6):
// the last turn asagao gave, in storage.session, and the marks of the answers read in the
// extension, in storage.local. There are only counts, ids and times in them.

import { readHidden } from "./hidden.js";
import { checkTurn } from "./lib.js";

const MARK = "read:"; // and the id of the request: a key each, so that two windows lose none

const MINUTE = 60_000;

// readMarks are the marks by the ids of their requests: { end, at (when it was read) }.
export async function readMarks(chrome) {
  const all = await chrome.storage.local.get(null);
  const marks = {};
  for (const [key, m] of Object.entries(all)) {
    if (key.startsWith(MARK) && m !== null && typeof m === "object") marks[key.slice(MARK.length)] = m;
  }
  return marks;
}

// writeMark marks the answer id, which ended so, as read. It throws when it could not.
export async function writeMark(chrome, id, end) {
  await chrome.storage.local.set({ [MARK + id]: { end, at: Date.now() } });
}

// sweepMarks removes the marks of what turn, asked for at asked, has no more. One made since
// a minute before that stays: turn may be older than it.
export async function sweepMarks(chrome, turn, asked) {
  if (turn.answers_cut) return;
  const there = new Set(turn.answers.map((a) => a.id));
  const marks = await readMarks(chrome);
  const old = Object.keys(marks).filter((id) => !there.has(id) && !(marks[id].at >= asked - MINUTE));
  if (old.length > 0) await chrome.storage.local.remove(old.map((id) => MARK + id));
}

// readTurn is the last turn, null when there is none.
export async function readTurn(chrome) {
  return checkTurn((await chrome.storage.session.get("turn")).turn);
}

// saveTurn puts turn where all read it, unless it is there. Hidden, there is none.
export async function saveTurn(chrome, turn) {
  if (await readHidden(chrome)) return;
  if (JSON.stringify(await readTurn(chrome)) === JSON.stringify(turn)) return;
  await chrome.storage.session.set({ turn });
  if (await readHidden(chrome)) await chrome.storage.session.remove("turn");
}

// onTurn calls f each time the turn or a mark changes.
export function onTurn(chrome, f) {
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === "session" ? changes.turn : area === "local" && Object.keys(changes).some((k) => k.startsWith(MARK))) f();
  });
}

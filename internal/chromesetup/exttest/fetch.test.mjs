// The button that gets one task from Asana (Issue #367, design-pull.md 10.1, 10.2, 10.6).
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { beforeEach, mock, test } from "node:test";

import { POLL, PULL_SLOW, PULL_TIMEOUT, REREAD, RETRY, start } from "../extension/panel.js";
import { fakeBrowser, panelDocument, realTexts, sample, settled } from "./fakes.mjs";

const url = (gid) => `https://app.asana.com/0/0/${gid}/f`;
const ABSENT = "1200000000000003"; // not synced
const ABSENT2 = "1200000000000004";
const LOCAL = "1200000000000002"; // not synced, with something local
const KEPT = "1200000000000001";
const PROJECT = "https://app.asana.com/1/1/project/1200000000000009/list";

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ["setTimeout", "Date"], now: Date.parse("2026-12-24T09:00:00Z") });
});

async function calm() {
  for (let i = 0; i < 12; i++) await settled();
}

// open opens a panel at at. pull_task has no answer until answer gives one.
async function open(at = url(ABSENT), { browser = fakeBrowser(), ui = "ja" } = {}) {
  const p = {
    pulls: [], // the ports pull_task came on, with its arguments
    kept: new Set(),
    say: {},
    asked: [],
    get main() {
      return document.getElementById("main").textContent;
    },
    get fetchButton() {
      return document.querySelectorAll("button").find((b) => b.className === "primary" && b.shown);
    },
    // answer answers the last pull_task: "" when it worked, else the code.
    async answer(code) {
      const { port, id, gid } = p.pulls.at(-1);
      if (!code) p.kept.add(gid);
      port.onMessage.fire(code ? { v: 3, id, ok: false, error: { code } } : { v: 3, id, ok: true, data: {} });
      if (!port.disconnected) port.die(); // (the host ends once it answered)
      await calm();
    },
    async after(ms) {
      for (let left = ms; left > 0; left -= 100) {
        mock.timers.tick(Math.min(left, 100));
        await calm();
      }
    },
    async go(to) {
      chrome.tab.url = to;
      chrome.tabs.onUpdated.fire(7, { url: to });
      await calm();
    },
    async press(b = p.fetchButton) {
      b.click();
      await calm();
    },
    label: (s) => document.button(s),
  };
  const page = (to) => {
    if (to === PROJECT) return { kind: "project", project: { gid: "9", kept: false } };
    const gid = /\/0\/0\/(\d+)\//.exec(to)?.[1];
    if (gid === LOCAL) return sample("page-task-other");
    if (gid === KEPT) return sample("page-task");
    return p.kept.has(gid) ? { kind: "task", task: { gid, kept: true, name: "取れたタスク" } } : { kind: "task", task: { gid, kept: false } };
  };
  const chrome = browser.open({
    ui,
    messages: realTexts(ui),
    host(cmd, args, port) {
      p.asked.push(cmd);
      if (cmd === "pull_task") {
        p.pulls.push({ port, id: port.sent.at(-1).id, gid: args.gid, args });
        return undefined;
      }
      if (cmd in p.say) return p.say[cmd];
      return cmd === "page" ? page(args.url) : sample(cmd);
    },
  });
  chrome.tab.url = at;
  const document = panelDocument();
  start(document, chrome);
  await calm();
  return Object.defineProperties(p, { chrome: { value: chrome }, document: { value: document } });
}

test("pressed, it gets the task on a port of its own, and the page is read again", async () => {
  const p = await open();
  for (const s of ["このタスクは、まだ同期していません", "Asana から読むだけです。Asana には書きません", "または:", `asagao task show ${ABSENT}`]) assert.ok(p.main.includes(s), s);
  assert.equal(p.fetchButton.textContent, "このタスクを取る");
  await p.press();
  assert.deepEqual(p.pulls.map((x) => x.args), [{ gid: ABSENT }]);
  const [{ port }] = p.pulls;
  assert.notEqual(port, p.chrome.ports[0]);
  assert.deepEqual(port.sent.map((m) => m.cmd), ["pull_task"]);
  assert.equal(p.fetchButton.textContent, "取っています…");
  assert.equal(p.fetchButton.disabled, true);

  assert.ok(!p.main.includes("許可の窓"));
  await p.after(PULL_SLOW);
  assert.ok(p.main.includes("鍵を使う許可の窓が出ていないか、見てください"));

  await p.answer("");
  assert.ok(p.main.includes("取れたタスク"));
  assert.equal(p.fetchButton, undefined);
  assert.equal(p.chrome.ports.filter((x) => !x.disconnected).length, 1);
});

test("only a press of the user sends it, and once", async () => {
  const p = await open();
  await p.after(3 * REREAD);
  await p.go(url(LOCAL));
  await p.go(url(ABSENT));
  p.chrome.ports.at(-1).die(); // connected again
  await p.after(2 * POLL);
  p.say.poll = "unreachable"; // the guide, and connecting again
  await p.after(3 * RETRY);
  delete p.say.poll;
  await p.after(3 * RETRY);
  p.document.see("hidden");
  p.document.see("visible");
  await calm();
  assert.ok(p.fetchButton);
  for (const event of [{ isTrusted: false }, {}, undefined, { isTrusted: 1 }]) p.fetchButton.on.click(event);
  await calm();
  assert.equal(p.pulls.length, 0);

  const b = p.fetchButton;
  b.click();
  b.click();
  await calm();
  p.fetchButton.click(); // (the page's own would do nothing: it is disabled)
  await calm();
  assert.equal(p.pulls.length, 1);

  await p.answer("offline");
  await p.after(3 * REREAD);
  assert.equal(p.pulls.length, 1, "it was tried again by itself");
  assert.ok(p.main.includes("Asana につながりません"), "what failed went away by itself");
  await p.press();
  assert.equal(p.pulls.length, 2);
  assert.ok(!p.main.includes("Asana につながりません"));
});

test("only the panel's own code knows of it", () => {
  const dir = new URL("../extension/", import.meta.url);
  const of = readdirSync(dir).filter((f) => /\.(js|html|json)$/.test(f) && readFileSync(new URL(f, dir), "utf8").includes('"pull_task"'));
  assert.deepEqual(of, ["panel.js"]);
});

test("hidden or closed while it goes on: it stops, and says nothing afterwards", async () => {
  const p = await open();
  await p.press();
  p.document.getElementById("hide").click();
  assert.ok(p.pulls[0].port.disconnected);
  await calm();
  await p.after(PULL_TIMEOUT);
  assert.ok(p.main.includes("中身を隠しています") && !p.main.includes("取"));
  await p.press(p.label("もう一度出す"));
  assert.equal(p.fetchButton.disabled, false);
  assert.ok(!p.main.includes("時間内"));
  await p.after(REREAD);
  assert.equal(p.pulls.length, 1);
  await p.press();
  assert.equal(p.pulls.length, 2);
});

test("another window hides: it stops here too", async () => {
  const browser = fakeBrowser();
  const p = await open(url(ABSENT), { browser });
  const q = await open(url(KEPT), { browser });
  await p.press();
  q.document.getElementById("hide").click();
  await calm();
  assert.ok(p.pulls[0].port.disconnected);
});

test("moved to another task meanwhile: it goes on, and the other's button waits", async () => {
  const p = await open();
  await p.press();
  await p.go(url(ABSENT2));
  assert.equal(p.fetchButton.textContent, "このタスクを取る");
  assert.equal(p.fetchButton.disabled, true);
  await p.after(PULL_SLOW);
  assert.ok(!p.main.includes("許可の窓"));
  const read = p.asked.filter((c) => c === "page").length;
  p.fetchButton.click();
  await p.answer("");
  assert.equal(p.pulls.length, 1);
  assert.equal(p.fetchButton.disabled, false);
  assert.equal(p.asked.filter((c) => c === "page").length, read);
  await p.go(url(ABSENT));
  assert.ok(p.main.includes("取れたタスク"));

  // a failure is told of only at the task it is of
  await p.go(url(ABSENT2));
  await p.press();
  await p.go(url(LOCAL));
  await p.answer("no_access");
  assert.ok(!p.main.includes("見つからないか"));
  await p.go(url(ABSENT2));
  assert.ok(p.main.includes("見つからないか"));
});

test("beside what is local; not for a project, nor for a task that is there", async () => {
  const p = await open(url(LOCAL));
  assert.ok(p.main.includes("手元で調べる") && p.fetchButton);
  await p.press();
  assert.deepEqual(p.pulls[0].args, { gid: LOCAL });
  assert.ok(p.main.includes("手元で調べる") && p.main.includes("取っています…"));
  assert.equal((await open(PROJECT)).fetchButton, undefined);
  assert.equal((await open(url(KEPT))).fetchButton, undefined);
});

test("each failure: what is said, and the command that does the same", async () => {
  const window = "パスワードを求める窓が出ていたら閉じてください";
  for (const [code, says, command = true] of [
    ["offline", ["Asana につながりません"]],
    ["login_needed", ["asagao のログインが要ります", "asagao auth login", "ASANA_TOKEN を使っているなら、下のコマンドで取れます"]],
    ["login_unreadable", ["Chrome からはログインを読めませんでした", window]],
    ["no_access", ["見つからないか、asagao のログインでは見られません"]],
    ["timeout", ["時間内に取れませんでした", window]],
    ["pending_delete", ["消す変更を送るところなので、取りません"], false],
    ["pull_failed", ["取れませんでした"]],
    ["busy", ["取れませんでした"]],
    ["internal", ["取れませんでした"]],
    ["toString", ["取れませんでした"]],
    ["old_store", ["asagao のデータが前の版のままです", "ターミナルで asagao を 1 度起動してください。"]],
    ["new_store", ["asagao が古いので、つなげません", "brew upgrade asagao"]],
    ["bad_config", ["asagao の設定ファイルに誤りがあります", "asagao chrome status"]],
    ["no_store", ["asagao は、まだ同期していません"]],
  ]) {
    const p = await open();
    await p.press();
    await p.answer(code);
    for (const s of says) assert.ok(p.main.includes(s), `${code}: ${p.main}`);
    assert.equal(p.main.includes(`asagao task show ${ABSENT}`), command, code);
    assert.equal(p.fetchButton.disabled, false, code);
  }
});

test("no answer at all, or asagao ends: it is said, and the port is closed", async () => {
  const p = await open();
  await p.press();
  await p.after(PULL_TIMEOUT);
  assert.ok(p.main.includes("時間内に取れませんでした"));
  assert.ok(p.pulls[0].port.disconnected);
  await p.press();
  p.pulls[1].port.die();
  await calm();
  assert.ok(p.main.includes("この PC の asagao を呼べません") && p.main.includes("asagao chrome install"));
  assert.equal(p.fetchButton.disabled, false);
});

test("the texts say of what is synced, and not where it is", () => {
  for (const [k, s] of Object.entries(realTexts("ja"))) assert.ok(!s.includes("手元"), k);
});

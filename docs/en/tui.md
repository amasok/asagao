# TUI

```sh
asagao            # start the TUI (syncs in the background, and on its own every 5 minutes)
asagao --offline  # start with the local store only, without syncing
```

![asagao's TUI. On the left, the sidebar with My Tasks, recent changes, the blue "⌂ 手元" (local) part (local activity, work notes, blog drafts) and the projects under the "Asana" heading; in the middle, tasks by section; on the right, the detail of the selected task](../images/tui.png)

<sub>The projects, tasks and people's names on the screen are made up for explanation (made with [scripts/demodata](../../scripts/demodata/screenshot.sh)).</sub>

- [Screen layout](#screen-layout) / [Marks and colors](#marks-and-colors)
- [Keys](#keys)
- [Screen by screen](#screen-by-screen): [Task list](#task-list) / [Bulk actions](#bulk-actions) / [Adding tasks](#adding-tasks) / [Board](#board) / [Timeline](#timeline) / [Calendar](#calendar) / [Detail](#detail) / [Changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts) / [Inbox](#inbox) / [Recent changes](#recent-changes) / [Local projects](#local-projects) / [Local activity](#local-activity) / [The local screen](#the-local-screen) / [Progress and place not found](#progress-and-place-not-found) / [GitHub Projects](#github-projects) / [Confirming send, copy and move](#confirming-send-copy-and-move) / [Project overview and brief](#project-overview-and-brief) / [Goals and portfolios](#goals-and-portfolios)
- [Quick add](#quick-add) / [Editing in an editor](#editing-in-an-editor) / [Showing images](#showing-images) / [Appearance and key settings](#appearance-and-key-settings)

## Screen layout

From the left, there are three panes: "projects / task list / detail". In terminals narrower than 100 columns, one pane is shown at a time.

| Pane | What is in it | Switching and size |
|---|---|---|
| Projects (sidebar) | From the top: My Tasks, the inbox (or recent changes), the "⌂ 手元" (local) part (local activity, local projects), favorites and projects by team under the "Asana" heading, and last, GitHub Projects under the "◇ GitHub" heading (only when set up) | `b` hides / shows it |
| Task list | The tasks of the selected project (list, board, timeline, calendar) | `v` switches the view |
| Detail | The selected task's fields, description, subtasks and comments | `<` / `>` change the width, `z` / `enter` full screen |

- The "⌂ 手元" (local) part is where [local-only tasks](local.md), never sent to Asana, are kept. Even with no local projects, the one row "⌂ 手元の動き" (local activity) is shown. It is shown offline and without being logged in too.
- When the local part is there, the "Asana" heading is always shown before the Asana projects (even with one team).
- The numbers in the sidebar are aligned to the right, and names are cut first. A local project's number is its incomplete tasks; the number of "⌂ 手元の動き" (local activity) is the AI changes not looked at yet.

`tab` moves between panes. At the top right are when AI last changed local data (`⌂ AI 2分`, AI, 2 min ago), the number of changes not sent yet (`↑ 未送信` not sent, `⚠ 競合` conflict, `✗ 失敗` failed; `!` opens them), and the sync state (`● 同期済み 15:04` synced at 15:04, `⟳ 同期中` syncing, `○ オフライン` offline). When the width is not enough, the local project's name (also in the pane title), `⌂ AI`, and the numbers such as not sent are left out in that order; the sync state and the filter (`[未完了]`, incomplete, and so on) stay.

`v` switches the view as follows. The board and timeline are for projects only; in My Tasks, `v` goes to the calendar.

```mermaid
flowchart LR
    L["list"] -- v --> B["board"] -- v --> T["timeline"] -- v --> C["calendar"] -- v --> L
    L -- "enter / z" --> D["detail (full screen)"]
    D -- "esc / z" --> L
```

## Marks and colors

Some marks mean different things depending on where they appear (`●` and others). They are grouped here by place. Each mark has one meaning only: `⌂` is "local only, not sent", and `↑` is "not sent yet, will be sent".

### Sidebar

| Mark | Meaning |
|---|---|
| `★ My Tasks` | Your tasks |
| `✉ 受信トレイ` (inbox) | Asana's notifications ([Inbox](#inbox)) |
| `◷ 最近の更新` (recent changes) | When notifications cannot be fetched, the tasks changed in the last 7 days ([Recent changes](#recent-changes)) |
| `⌂ 手元` (local; a blue bold heading) | The part for local-only data ([Local-only tasks](local.md)) |
| `⌂ 手元の動き 3` (local activity) | The list of changes to local data. The number (blue) is the AI changes not looked at yet ([Local activity](#local-activity)) |
| `⌂ 進み具合  2` (progress) | The Asana tasks with local subtasks or a thread attached. The number is the incomplete tasks. Shown only when something is attached ([Progress](#progress-and-place-not-found)) |
| `⌂ 置き場所が見つからない  1` (place not found) | Those whose Asana task is not in the cache. Shown only when there are some |
| `⌂ 作業メモ  4` (work notes) | A local project. The number on the right is its incomplete tasks |
| `Asana` (a dim heading) | Asana projects from here down |
| `新居プロジェクト  ⌂2` | An Asana project. `⌂2` (blue) on the right is the incomplete local tasks placed in it, subtasks included ([Placing in an Asana project](local.md#placing-in-an-asana-project)) |
| `★ お気に入り` (favorites), team names (dim headings) | Favorite projects / projects by team |
| `◌` | A project whose tasks are not fetched yet ([A project's tasks are fetched when you open it](sync.md#a-projects-tasks-are-fetched-when-you-open-it)) |
| `◇ GitHub  3 分前` (3 min ago; a purple bold heading) | [GitHub Projects](#github-projects) from here down (only Item fields can be changed). On the right, when they were last fetched, or why they cannot be (red) |
| `◇ amasok/1 asagao  12` | A GitHub Project. The number on the right is the Items not closed. Closed Projects have dim names |
| `◇ my-org/7 見つかりません` (not found; red), `SSO の許可が要ります` (SSO authorization needed), `権限がありません` (no permission) | A Project that could not be fetched. Selecting it shows the reason and what to do |

### Left of the list

| Mark | Meaning |
|---|---|
| `☐` / `☑` | Incomplete / completed (completed is dim with a strikethrough) |
| `⇡` (the whole row dim) | A local task being sent to Asana. After the name, `→ 行き先 (上げています)` (→ destination (being sent)) |
| `└` | An opened subtask (opened with `l`) |
| `●` | The mark of bulk actions ([Bulk actions](#bulk-actions)) |
| `⌂` (blue) | A local task. Added only in lists where local and Asana are mixed, such as search (not inside local projects, where the title already tells) |
| `▾` / `▸` | A section (group) heading. Open / collapsed (`▸` with the count) |
| `●` (colored, before a heading) | The group's color (the color of the Asana project or option) |
| `●` / `↑` (inbox) | Unread / a read or unread change not sent yet |

### After the name in the list

| Mark | Meaning |
|---|---|
| `↑` | There are changes not sent to Asana yet (never on local tasks) |
| `↳3` / `▾3` | The number of subtasks. Closed / opened below |
| `◆` | A milestone |
| `[承認待ち]` (waiting for approval), `[バグ: 対応中]` (bug: in progress) | The approval state / the custom type and its status |
| `[待ち2]` (waiting 2) | The number of incomplete tasks it is waiting on (dependencies) |
| `[高]` (high) | The value of an important custom field (single or multi select) |
| `[PR 要修正 2 CI失敗]`, `[PR レビュー中 +1]` | Of the linked GitHub PRs, the one that most needs attention ([GitHub PRs](github.md)). The state is `要修正` (changes requested; red), `承認済` (approved; green), `レビュー中` (in review; yellow), `オープン` (open), `下書き` (draft), `マージ済` (merged; dim). The number is unresolved threads, `CI失敗` (CI failed) is red, ` 外` is a PR by an outside person, `+1` is other PRs. All dim if the information was fetched more than an hour ago |
| `⊂ 親の名前` (parent's name) | In My Tasks or search, the parent when only the subtask is shown |
| A project name (dim) | In My Tasks or search, the task's project |
| `◇ amasok/1` (dim) | In search, the Project of a GitHub Project Item |
| `@amasok @bob +1  enhancement · Iteration 3  外` | A GitHub Item's assignees (up to 2), labels (up to 2) and Iteration. `外` is an Issue or PR by an outside person ([GitHub Projects](#github-projects)) |
| `Asana にあるか確かめ中` (checking whether it is in Asana) | When the width is narrow, shown here instead of in the right column (below) |
| `⌂ 2/4 AI·2分`, `⌂ 会話 3` (thread 3; blue) | Local things attached to an Asana task ([Local-only tasks](local.md#attaching-to-an-asana-task)). Local subtasks (direct) completed / all; with no subtasks, the number of messages in the thread. When AI or the CLI wrote last, who and when |

### Right of the list

| What you see | Meaning |
|---|---|
| `AI·2分`, `CLI·昨日` (AI, 2 min ago; CLI, yesterday) | When AI or the CLI last changed a local task. AI changes within 10 minutes are blue, others dim. Your (TUI) changes are not shown. Not shown when the inside of the list is narrower than 40 columns; shown in the detail instead |
| `Asana にあるか確かめ中` (checking whether it is in Asana; dim) | A local task whose last send has an unknown result, being checked in Asana on the next sync ([Local-only tasks](local.md#it-cannot-be-sent-asana-にあるか確かめ中-checking-whether-it-is-in-asana)) |
| Due date (`今日` today, `明日` tomorrow, `金曜` Friday, `12/10`) | Red is overdue, orange is today |

### Header (top right)

| What you see | Meaning |
|---|---|
| `⌂ 作業メモ` (work notes; left, blue) | The open local project or local activity |
| `[未完了]` (incomplete), `[ボード]` (board), `#タグ` (tag) and so on (left) | The current filter and view |
| `⌂ AI 2分` (AI, 2 min ago) | When AI last changed local data. Blue within 10 minutes, dim within 24 hours, not shown before that |
| `↑ 未送信 3` (not sent; orange) | Changes not sent yet |
| `⚠ 競合 1` (conflict; red) | Changes that also changed in Asana, where you choose which to take |
| `✗ 失敗 1` (failed; red) | Changes Asana did not accept. `(!)` means `!` opens them |
| `⟳ 同期中` (syncing) / `● 同期済み 15:04` (synced at 15:04) | Syncing / when it last synced |
| `○ オフライン` (offline; red) | Asana cannot be reached (when not logged in, or when you need to log in again, `○` shows the reason too) |

### Pane titles

| What you see | Meaning |
|---|---|
| `⌂ 作業メモ — Asana には送りません (4)` (work notes, not sent to Asana; blue) | A local project. The same in the list, board, timeline, calendar and the single pane at narrow widths |
| `⌂ 手元の動き` (local activity; blue) | The list of changes to local data |
| `◇ amasok/1 asagao · Status で分ける (4)` (grouped by Status) | A GitHub Project, and what it is grouped by |
| `● 列の名前` (column name; board) | The column's color (Asana's color) |
| `印 3 件` (3 marked) | The number of marks for bulk actions |
| `タスク (6 ⌂2)`, `家具 (2 ⌂1)` (board columns) | The total, and of those, the local tasks placed in the Asana project (`⌂2`). Counts what the list shows (subtasks excluded) |

### In the detail

| What you see | Meaning |
|---|---|
| `⌂ 手元だけ — Asana には送りません` (local only, not sent to Asana; blue bold) | A local task. Below it, "作った人" (created by) and "最後に変えた人" (changed last by) (`AI claude`, `あなた` (you), `CLI`, and the time) |
| `⇡ Asana に上げています。…` (being sent to Asana) | Being sent. It cannot be changed until sending is done |
| "前に上げたときの結果が分からないので、…" (the result of the last send is unknown, so …) | Checking whether it is in Asana (it is sent after checking) |
| `◇ GitHub の Item — フィールドを変えられます` (GitHub Item, fields can be changed; purple bold) | A GitHub Project Item (`— 読み取りだけです`, read-only, without the right to change it). `[外の人]` (outside person; light red) is an Issue, PR or comment by an outside person. To the right of `本文` (body), when the detail was fetched, or why it cannot be (red) |
| `⌂ 手元のサブタスク — Asana には送りません 2/4` (local subtasks, not sent to Asana), `⌂ 手元の会話 — Asana には送りません 5 件` (local thread, not sent to Asana, 5 messages; blue bold) | Local things attached to an Asana task. The thread shows the newest 2 messages, 2 lines each (all of it with `;`). On tasks with things attached, the headings of the Asana parts get `(Asana)` |
| `♥ 2` / `♡ なし` (none) | The number of likes / no one has liked it yet |
| `プルリクエスト (2)` (pull requests) and `GitHub · 3 分前` (3 min ago) on the right | The part for linked PRs. On the right, when they were fetched, or why they cannot be (red). `(AI が結んだ)` (linked by AI) is a link made by MCP or the CLI; `外の人の PR (@name)` (an outside person's PR; light red) is one made by an outside person |
| `◆`, `◀` / `▶`, `前` (before), `後` (after), `待` (waiting) in the timeline | The [timeline](#timeline)'s table |

### Colors

| Color | Light background / dark background | Where it is used |
|---|---|---|
| Blue (`local`) | `#1565c0` / `#64b5f6` | Local things. Always with `⌂`, never shown by color alone (it stays clear even if `accent` is blue) |
| Purple (`github`) | `#6f42c1` / `#b392f0` | GitHub Projects and their Items. Always with `◇` |
| Accent (`accent`) | `#d1407a` / `#f06a99` (can be changed with `[ui] accent`) | Pane titles, the border of the selected pane, the app name |
| Red | `#c62828` / `#ff6b6b` | Overdue, conflicts and failures, offline, errors |
| Orange | `#b26a00` / `#ffb74d` | Due today, `↑ 未送信` (not sent) |
| Green | `#2e7d32` / `#81c784` | Tags, the timeline's `前` (before) and `後` (after) |
| Light gray | `#8a8a8a` / `#6c6c6c` | Completed, notes, headings, rows being sent |

## Keys

Keys are arranged in three layers. When in doubt, press **`space`** (a menu of what you can do on that screen) or **`?`** (help).

| Layer | Where | Keys |
|---|---|---|
| 1. Moving | The same on every screen | The table below |
| 2. Common actions | The same on every screen | `x` `a` `e` `c` `/` |
| 3. Everything else | The `space` menu | Pressing `space` lists the actions you can use there at the bottom of the screen (which-key style). Pressing a key next runs it |

### Moving

| Key | Action |
|---|---|
| `j` / `k`, `↑` / `↓` | Up and down |
| `h` / `l`, `←` / `→` | Close / open |
| `g` / `G` | Top / bottom |
| `ctrl+d` / `ctrl+u` | Half a page |
| `enter` | Open / confirm |
| `esc` / `backspace` | Back |
| `tab` | Switch panes |
| `q` | Quit |

### Common actions

| Key | Action |
|---|---|
| `x` | Complete |
| `a` | Add |
| `e` | Edit (editor) |
| `c` | Comment |
| `/` | Search |

### The space menu

![After pressing space. At the bottom of the screen are the task actions (with ^ 手元に写す, copy to local, because an Asana task is selected), view, project and other actions](../images/tui-space.png)

The keys in the "Direct key" column work as they are, without pressing `space`.

#### Task

| After space | Action | Direct key |
|---|---|---|
| `a` / `s` | Add a task / subtask | `a` / `S` |
| `x` | Complete / incomplete | `x` |
| `e` | Edit the name and description in the editor | `e` |
| `d` | Change the due date (choose from a list) | |
| `u` | Change the assignee (choose from a list) | `@` |
| `t` | Add / remove tags (choose from a list, or create one) | |
| `y` | Rename / recolor / delete a tag (not shown when the plan does not have it) | |
| `m` | Move to another section (when grouped by a custom field with `\|`, changes that value; when grouped by assignee, changes the assignee) | `m` |
| `$` | Edit fields (choose the assignee, due date, section, tags, custom fields and so on, and change them. With marks, on the marked tasks; [Editing fields](#editing-fields)) | |
| | (On a text custom field's row in the detail) append to its value ([Custom fields](#custom-fields)) | `+` |
| `c` / `C` | Comment (one line / editor) | `c` / `C` |
| `L` / `w` | Like / add or remove followers | |
| `P` | Add to / remove from other projects | |
| `p` | Change the parent task (choose from the tasks of the same project, or remove it from its parent) | |
| `Z` | Delete the task (subtasks too) ※ | |
| `^ (上向き)` (upward) | Send a local task to Asana / copy or move an Asana task to local ([Confirming send, copy and move](#confirming-send-copy-and-move)). Only one of them is shown, depending on the selected task. When a local project is selected in the sidebar, sends that project (online only) | `u` |
| `;` | The "⌂ 手元" (local) screen of an Asana task (local subtasks and thread; [explained below](#the-local-screen)) | `;` |
| `.` | Ask an agent (hand the question and the task's content to the command in the `[agent]` setting and see the answer; [explained below](#asking-an-agent)) | |
| `D` / `A` | Duplicate / attach a file | |
| `h` | See / record time worked ([Time tracking](features.md#time-tracking); not shown when the plan does not have it) | |
| `i` / `o` | See images full screen / open in the browser | `i` / `o` |

※ Deleting is queued after you confirm. Until sent, it can be undone from "[changes not sent yet](#changes-not-sent-yet-and-conflicts)". A local task is gone at once, and can be restored from "[local activity](#local-activity)".

The letters of the `space` menu are all taken, so send and copy use the symbol `^`. The help shows "^ (上向き)" (upward) so that it is not read as Ctrl. When a local task is selected, actions that cannot be used locally (assignee, tags, fields, duplicate, attach and so on) are shown neither in the menu nor in the help ([Local projects](#local-projects)).

#### View

| After space | Action | Direct key |
|---|---|---|
| `f` / `T` | Filter / filter by tag (choose from a list) | `f` / `T` |
| `F` | Filter by a custom field's value | |
| `/` | Open a saved search ([Saved searches](features.md#saved-searches); move in the sidebar or choose "解除" (clear) to go back) | |
| `g` | Search Asana too (after entering words with `/`; [Finding tasks the cache lacks](sync.md#finding-tasks-the-cache-lacks)) | |
| `v` / `z` | Switch the view (list → board → timeline → calendar) / detail full screen | `v` / `z` |
| `\|` | What to group by (section, a single-select custom field, assignee; remembered per project; local projects by section only) | `\|` |
| `-` / `_` / `+` | Collapse or open this section / collapse all / open all (`=` works for `+` too) | The same |
| `b` / `<` / `>` | Hide the project list / narrow the detail / widen it | The same |
| `V` / `*` | Mark or unmark / mark or unmark all tasks shown ([Bulk actions](#bulk-actions)) | The same |
| `&` | Mark / unmark all visible tasks in the section (group) under the cursor | `ctrl+v` |
| | Mark and move down / up (holding it marks a range) | `J` / `K` (`shift+↓` / `shift+↑`) |
| `R` / `Y` | (In the inbox) mark a notification read or unread / mark all read | `R` |

#### Project

| After space | Action | Direct key |
|---|---|---|
| `E` | Rename the section | `E` |
| `n` | Add a section (after this one) ※ | |
| `K` / `J` | Move the section up (left) / down (right) ※ | |
| `H` | Delete an empty section ※ | |
| `O` | The project's overview (description, owner, dates, progress, latest status, brief; [explained below](#project-overview-and-brief)) | |
| `U` / `W` | Read / write status updates (editor) | |
| `N` | A new project. First choose "⌂ 手元に作る" (create locally) or "Asana に作る" (create in Asana), then enter the name ("Asana に作る" is shown only online; choose the team if there are several) | |
| `M` / `X` | Members / archive (online only; archiving a local project works offline too. To undo, `asagao project archive --undo <name>`) | |
| `Z` | (When a local project is selected in the sidebar) delete the local project with its tasks (with a confirmation; it can be restored from "[local activity](#local-activity)") | |
| `Q` / `l` | Goals / your portfolios (Advanced plan and above; [explained below](#goals-and-portfolios)) | |
| `G` / `B` / `S` | Create a task from a template / create a project from a template / duplicate this project (online only; [Templates](features.md#templates)) | |
| `#` | Add / remove custom fields (choose from the workspace's fields; removing asks first; queued even offline) | |

※ Shown only when a project is open in the list or board view.

#### Other

| After space | Action | Direct key |
|---|---|---|
| `r` / `!` | Sync now / [changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts) | `r` / `!` |
| `Z` | (In "⌂ 進み具合" (progress) and "⌂ 置き場所が見つからない" (place not found)) remove that task's local subtasks and thread together (with a confirmation; [Progress and place not found](#progress-and-place-not-found)) | |
| `I` | Reset the local data (when using another account and so on). Local-only tasks are not removed (the confirmation says "手元だけのタスク N 件は消えません", N local-only tasks are not removed; those being sent go back to local) | |
| `?` / `q` | Help (all keys) / quit | `?` / `q` |

## Screen by screen

### Task list

![The task list. Tasks by section, with the selected task's subtasks opened as a tree. Tasks with changes not sent yet have ↑](../images/tui.png)

My Tasks is shown by due date, and projects by section.

| Key | Action |
|---|---|
| `l` | Show subtasks as a tree |
| `h` | Close / go to the parent |
| `enter` | Open the detail full screen |
| `-` / `_` / `+` | Collapse a section / collapse all / open all |

`↑` in the list marks tasks with changes not sent yet. The other marks are in [Marks and colors](#marks-and-colors).

> [!NOTE]
> Collapsed sections, the width of the detail pane, and whether the project list is shown are remembered.

### Bulk actions

![The task list with 3 tasks marked. Marked tasks have ● on their left, and the bottom line shows the keys that act on the marks](../images/tui-bulk.png)

In the task list (and the timeline), you can apply the same action to several tasks at once. It is like "Edit fields" when you select several tasks on Asana's web.

1. Put marks (`●`) on them.

   | Key | How it marks |
   |---|---|
   | `V` | Marks the task under the cursor (unmarks it if marked) and moves to the next |
   | `J` / `K` (`shift+↓` / `shift+↑`) | Marks the task under the cursor and the task it moves to below / above. Holding it marks a range. Marked tasks stay marked (not unmarked) |
   | `ctrl+v` (`space &`) | Marks all visible tasks in the section (group) under the cursor (unmarks them if all are marked) |
   | `*` | Marks all tasks shown (unmarks them if all are marked) |
   | `esc` | Removes all marks |

2. While there are marks, press one of the keys below.
3. After asking "N 件の…します (y/n)" (do … to N tasks?), the changes are queued one by one as changes not sent yet (this works offline too). The marks stay, so you can change other fields next (`esc` removes them).

| Key | On the marked tasks |
|---|---|
| `space $` | Edit fields (see below) |
| `x` | Complete (if all are completed, mark them incomplete again) |
| `m` | Move to another section (when grouped by a custom field with `\|`, changes that value; when grouped by assignee, changes the assignee) |
| `@` | Change the assignee |
| `space d` | Change the due date |

- Tasks already in that state are not counted, and the confirmation adds "（1 件はすでに…）" (1 is already …).
- Even when some tasks cannot be queued, the rest are queued, and the count and reasons are shown on the bottom line. Changes queued on a task with a conflict (waiting to be resolved in [Changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts)) are not sent until it is resolved, so that count is shown too.

#### Editing fields

![After marking 3 tasks and pressing space $. The task's fields are listed, with "ばらばら" (mixed), "すべて未完了" (all incomplete) and the current values on the right](../images/tui-bulk-edit.png)

`space $` lets you choose a field first, then a value.

| Heading | Fields | How to choose the value |
|---|---|---|
| タスクの項目 (task fields) | Assignee, due date, start date, section, completed / incomplete, tags | The same lists as for one task. For tags, choose "付ける" (add) / "外す" (remove) |
| カスタムフィールド (custom fields) | Those on the project that can be written | Single and multi select from a list; numbers, text, dates and users are entered as in the detail screen (empty clears it) |

- The current value is shown to the right of each field. If the marked tasks all have the same value, "すべて〇〇" (all 〇〇); if they differ, "ばらばら" (mixed).
- Multi select **replaces** the values with the chosen ones (not add or remove; other values are removed). Choose options with `enter` / `space`, and decide with "→ 選んだ値に置き換える" (→ replace with the chosen values). "（未設定にする）" (set to none) removes them all.
- The start date is not shown when the plan does not have it. It cannot be set on tasks without a due date, so those are counted with the reason.
- When grouped with `\|`, the cursor starts on the field you are grouping by.
- In My Tasks and the like, when the marked tasks are not all in one project, sections and custom fields cannot be chosen (the reason is shown). Open the project first.
- Bulk edits do not create new tags or options (they can be created with `space t` on one task, or in the detail screen).
- Without marks, the one task under the cursor is changed at once, chosen the same way as in the detail screen (without asking).

> [!NOTE]
> Marks on tasks that are no longer visible in the list because of search, filters, collapsing or reloading are removed, so tasks you cannot see are not changed. Marks have no effect on the board, the calendar and the detail, which act on one task as before.
>
> Some terminals use `shift+↑` / `shift+↓` (macOS's Terminal.app and others) or `ctrl+v` (paste) themselves. In that case, use `J` / `K` and `space &`.

### Adding tasks

![Pressing a and writing the assignee, due date and tags at the end of the name](../images/tui-quickadd.png)

Add with `a` (subtasks with `S`). You can write the assignee, due date and tags at the end of the name ([Quick add](#quick-add)).

In an Asana project, the input starts with `Asana に追加 ▸` (add to Asana). Pressing `tab` switches it to `⌂ 手元に追加 ▸` (add locally; blue), and the task is placed in that project's section as a local task (not sent to Asana; [Placing in an Asana project](local.md#placing-in-an-asana-project)). Pressing `S` on an Asana task also becomes a local subtask with `tab`. The default is always Asana, and the previous choice is not remembered. Locally, only the due date is read.

### Board

![The board. Sections are columns, and tasks are lined up as cards](../images/tui-board.png)

Pressing `v` once in a project shows a board with sections as columns.

| Key | Action |
|---|---|
| `h` / `l` | Move between columns |
| `j` / `k` | Move between cards |
| `H` / `L` | Move the card to the column on the left / right (in the list, `m` chooses the same value) |

Local tasks placed in an Asana project line up after the Asana tasks in each section, with `⌂` at the start of the row (on the board, at the start of the card). Moving them to another section with `H` / `L` or `m` keeps them local ("手元のタスクを「手続き」に移しました（Asana には送りません）", moved the local task to "手続き" (not sent to Asana)). When a section is removed or can no longer be seen in Asana, only those tasks appear under the heading / in the column "⌂ セクションが見つかりません（元: 名前）" (section not found (was: name)) at the end. Tasks cannot be moved into that column (they can be moved from it to another column).

When you change what to group by with `|`, the list headings and the board columns become the values of a single-select custom field, or assignees (tasks without a value go in "未設定", not set, at the end). Meanwhile `H` / `L` change that value or assignee, and the section actions (`E`, `n`, `K`, `J`, `H`) cannot be used.

### Timeline

![The timeline. Tasks on the left, bars along a horizontal date axis on the right, and a vertical line at today](../images/tui-timeline.png)

Pressing `v` twice in a project lines up sections and tasks in the same order as the list, and draws a Gantt chart with dates across on the right.

| What you see | Meaning |
|---|---|
| A bar | From the start date to the due date (with no start date, the due date's one day) |
| A dim bar | A completed task |
| A red bar | An incomplete task past its due date |
| `◆` | A milestone |
| The vertical line | Today |
| `◀` / `▶` | The bar is outside the range (left / right) |
| `前` (before) | A task the selected task waits on (dependencies) |
| `後` (after) | A task that waits on the selected task |
| `待` (waiting) | Other tasks still waiting on something |

| Key | Action |
|---|---|
| `l` / `h` | Open subtasks indented / close them |
| `[` / `]` | Shift by a week |
| `{` / `}` | Change the width of a day (1 to 4 characters) |
| `.` | Back to today |
| `enter` | Open the detail full screen (also `l` on a task with no subtasks, or one already open) |
| `x`, `e`, `m`, `V` and so on | The list's keys work as they are |

- The date range starts a week before today and is as wide as the screen. When the selected task's bar is outside the range, it shifts there on its own.

> [!NOTE]
> For now it is only for looking; you cannot change dates by dragging bars.

### Calendar

![The calendar. A month view, with task names on days with due dates](../images/tui-calendar.png)

Shows tasks with due dates by month. Press `v` three times in a project, or once in My Tasks.

| Key | Action |
|---|---|
| `h` / `l` | Previous day / next day |
| `j` / `k` | Next week / previous week |
| `n` / `p` | Next month / previous month (`]` / `[` too) |
| `.` | Today |
| `enter` | The tasks of that day (choosing one opens its detail) |
| `a` | Add a task due on that day |

### Detail

![The detail, full screen. Fields such as assignee, due date, start date, project and tags, the description, attachments and subtasks](../images/tui-detail.png)

Pressing `enter` in the list or board opens the task's detail full screen. Choose a field with `j` / `k`, and change it with `enter`.

| Field | With `enter` |
|---|---|
| Assignee, due date, start date, section, tags | Choose from a list (due and start dates can also be typed freely with "日付を入力…", enter a date) |
| Projects, followers, likes, state, parent task | Change it |
| Name, description | Edit in the editor ([Editing in an editor](#editing-in-an-editor)) |
| Type | Choose from task, milestone, approval, and the project's [custom types](features.md#custom-types) |
| Status (only tasks with a custom type) | Choose from that type's statuses |
| Custom fields | Change the value (see "Custom fields" below) |
| Attachments | Open them (see "Attachments" below) |
| Subtasks | Open that subtask (`backspace` goes back to the parent) |
| Pull requests (when GitHub is in use) | A list of actions (see "Pull requests" below) |
| "＋追加" (+ add) | Add one |

Keys in the detail screen:

| Key | Action |
|---|---|
| `j` / `k` | Choose a field (subtasks are chosen as fields too) |
| `enter` | Change the chosen field / open the chosen subtask (`backspace` goes back to the parent) |
| `x` | Complete the chosen subtask |
| `S` | Add a subtask to the task shown |
| `c`, `@`, `m`, `e`, `C` | Act on the task shown |
| `+` | Append to the chosen text field (when the list has focus, "open all") |

#### Custom fields

Pressing `enter` on a custom field's row changes its value. For select fields (single and multi), "＋ 選択肢を足して設定する…" (+ add an option and set it…) in the list of options adds an option that does not exist by name and sets it (queued even offline; on sync, the option is created first and then the value is sent).

Pressing `+` on a text field's row opens an input for appending. Above it, the "今" (now) value is shown, and as you type, the "後" (after) value (the text added with a half-width space; if it is already there, "（変わりません）", unchanged). `tab` switches the separator between a space and a line break (a space when it opens; a line break is shown as " ⏎ " on one line). `enter` appends, `esc` cancels. It is added to Asana's value just before sending, so it does not remove what others added. On rows that are not text, "追記できるのはテキストの項目だけです" (only text fields can be appended to) is shown.

```
 今: https://github.com/o/r/pull/1
 後: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
PR に追記: https://github.com/o/r/pull/2█
 enter 追記  tab 区切り: 空白  esc やめる
```

(`PR に追記` is "append to PR"; the bottom line is "enter append, tab separator: space, esc cancel".)

When saved, the status line shows before and after (for both setting and appending; each cut at 40 characters).

```
「PR」: https://github.com/o/r/pull/1 → https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
```

Writes from the TUI do not use confirm tokens (because you see "before" on the screen). The setting `[write] require_confirm` does not apply to the TUI either ([Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm)). When setting a value disagrees with Asana at sending, it becomes a conflict as before, and you choose which to keep. Appending does not become a conflict; the text is added again to Asana's value at sending (so the value that goes into Asana can differ from "after" on the status line).

#### Attachments

Attachments are opened with `enter` (images in the viewer, others in the OS's app).

> [!NOTE]
> On macOS, files are opened after being marked as downloaded (quarantine), so Gatekeeper checks them. Kinds of files that run programs when opened, such as apps, scripts, `.terminal`, `.webloc` and `.jar`, are not opened; their location is shown in Finder (on Linux, the file manager).

#### Pull requests

When you use [GitHub PRs](github.md), the part for linked PRs is shown between "待っているタスク" (tasks it waits on) and "コメント" (comments) (not shown when GitHub is not in use).

```
 プルリクエスト (2)                                     GitHub · 3 分前
 › amasok/asagao#131 決済の API にタイムアウトを付ける        オープン
     レビュー  変更の依頼 @bob · 承認 @alice · 依頼中 @carol
     CI 失敗 · 未解決のコメント 2
     ┊ internal/pay/api.go:42  @bob  ここはタイムアウトを付けてください (返事 1)
     ┊ internal/pay/api.go:88  @bob  エラーの文が英語のままです
   amasok/asagao#120 決済の下準備                             マージ済み
     レビュー  承認 @alice
   ＋ PR を結び付ける
```

(プルリクエスト is pull requests; オープン open, マージ済み merged; レビュー reviews: 変更の依頼 changes requested, 承認 approved, 依頼中 requested; CI 失敗 CI failed; 未解決のコメント unresolved comments; 返事 replies; ＋ PR を結び付ける, + link a PR.)

- To the right of the heading is when the information was fetched from GitHub, or why it cannot be ([What is shown when PRs cannot be fetched](github.md#what-is-shown-when-prs-cannot-be-fetched)).
- For unresolved threads, the newest 3 per PR are shown, with the first line of the comment. The rest are "ほか n 件" (n more).
- A PR by an outside person has `外の人の PR (@name)` (an outside person's PR) at the start of its second line; a PR linked by AI (MCP or the CLI) has `(AI が結んだ)` (linked by AI) on the right. Links AI removed can be linked again from "AI が外した結び付け (n)" (links removed by AI) at the end of the part.
- `enter` on a PR's row: "レビューを読む" (read reviews: each person's review text and all the comments of unresolved threads, scrolled with `j` / `k`; `esc` goes back), "ブラウザで開く" (open in the browser), "レビューを取り直す" (fetch reviews again), "結び付けを外す" (unlink).
- "＋ PR を結び付ける" (+ link a PR) links one when you enter the PR's URL or `owner/name#number`.
- When you open the detail and the PR review text was fetched more than 5 minutes ago, it is fetched again.

#### Start date

- A start date can be set only on tasks with a due date, and cannot be after the due date.
- While there is a start date, the due date alone cannot be removed; remove the start date first.

> [!NOTE]
> The start date is a feature of Asana's paid plans. When Asana returns 402, only the start date is dropped from that change and the rest (the name, creating the task and so on) is sent, and the dropped start date is reported as a "送れなかった変更" (change that could not be sent). In that workspace, the field for changing the start date is not shown for 24 hours (start dates already set are shown; it tries again after that). A project's start date (`start_on` when editing the overview) is the same: on a 402, only the start date is dropped and the due date, color and description are sent. For those 24 hours, edits that set a start date are refused with the reason (removing it works).

### Changes not sent yet and conflicts

![Changes not sent yet. Changes waiting to be sent, conflicts and failures, and the creation of tasks being sent from local, are listed; conflicts show this side's value and Asana's, and failures the reason. Below are recently discarded changes (those Asana did not accept and that were put back locally)](../images/tui-outbox.png)

`!` lists the changes not sent to Asana yet. How it works is in [Sync and offline](sync.md#offline-edits).

| Mark | State |
|---|---|
| `[未送信]` (not sent) | Sent on the next sync |
| `[競合]` (conflict) | The same field also changed in Asana. This side's and Asana's values are shown side by side |
| `[失敗]` (failed) | Asana did not accept it. The reason is shown |
| `[送信中]` (sending) | Being sent now. Keys have no effect meanwhile |
| `[自動確認中]` (checking automatically) | A change whose sending is uncertain. On the next sync, Asana is checked: if it arrived the change is removed, and if not it is sent again |

| Key | Action |
|---|---|
| `l` | Overwrite with this side's value (conflict) |
| `s` | Take Asana's value (GitHub's for GitHub rows) (conflict) |
| `d` | Discard |
| `R` | Send again (failure) |
| `ctrl+d` / `ctrl+u` | Scroll |
| `esc` | Close |

Changes to GitHub Item fields are in the same list, with `◇` (for example, `[競合]  ◇ asagao#150: GitHub の Status を「Done」に` (conflict: GitHub's Status to "Done") with `Status: こちら=Done / GitHub=In Progress` (this side = Done / GitHub = In Progress) below). The keys are the same as for Asana rows; rows put back with `l` or `R` are sent to GitHub at once. When sending to GitHub is stopped (no permission to write, resting because of limits, the account changed), the reason is shown in red above the list ([When it cannot be sent](github.md#writing-changing-fields)).

Sending a local task to Asana lists it as "タスク「…」の作成" (creating the task "…"). Discarding it with `d` brings the task back to local ([I sent it, but it came back to local](local.md#i-sent-it-but-it-came-back-to-local)).

### Inbox

The second item in the project list. Shows Asana's notifications (comments, assignments, mentions and so on), newest first, by date. When the cursor is on one, the detail pane shows its task.

| Mark | Meaning |
|---|---|
| `●` | Unread |
| `↑` | A read or unread change not sent yet |

| Key | Action |
|---|---|
| `enter` | Open the task and mark the notification read (a project's notification goes to that project) |
| `R` | Toggle read / unread |
| `space Y` | Mark all read |

- On every sync, the latest 100 notifications (per workspace) are saved, so they can be read offline too.
- Read and unread changes are sent as changes not sent yet like other changes (changes in the same direction are sent together, 50 at a time).

> [!NOTE]
> When Asana does not accept read changes (the login lacks `notifications:write`), the change is put back, a message is shown at the top of the list, and opening a notification no longer marks it read (marking it read yourself with `R` and so on tries sending again). Logging in again, or a sent change being accepted, brings it back to normal.

### Recent changes

When notifications cannot be fetched (the login lacks the notification permission `notifications:read`, the plan does not have it, and so on), the tasks changed in the last 7 days are shown instead of the inbox, with the reason and what to do at the top of the list.

> [!TIP]
> If `auth.scopes` is not set in `config.toml` (Full permissions), logging in again with `asagao auth login` turns it into the inbox from the next sync.

### Local projects

![The local project "作業メモ" (work notes). The title is "⌂ 作業メモ — Asana には送りません (4)" (work notes, not sent to Asana). The subtasks of a task AI created are open, with AI·45分 and AI·2分 (AI, 45 min / 2 min ago) on the right, and "API の移行案 → モバイルアプリ v2 (上げています)" (being sent) dimmed. The top of the detail is "⌂ 手元だけ — Asana には送りません" (local only, not sent to Asana), with who created it and who changed it last](../images/tui-local.png)

Opened by choosing it in the "⌂ 手元" (local) part of the sidebar. These are [local-only tasks](local.md), never sent to Asana.

- Adding tasks (`a` / `S`), completing (`x`), editing (`e`), due dates (`space d`), moving sections (`m`; local sections only), comments (`c` / `C`), changing the parent (`space p`; local tasks only), deleting (`space Z`), switching the view (`v`), bulk actions, section actions (`E`, `space n`, `space K` / `J`, `space H`) and archiving the project (`space X`; offline too) work as in Asana projects.
- Grouping (`|`) is by section only (local tasks have no assignees or custom fields). Local tasks placed in an Asana project can have local values for that project's fields ([Custom field values](local.md#custom-field-values)). They can be changed on the field rows of the detail, with `space $`, and in board columns, and are not sent to Asana.
- Descriptions and comments are kept as Markdown, and drawn as Markdown in the detail. Comments can be rewritten or deleted with `enter`, whoever wrote them (deleted comments can be restored from "[local activity](#local-activity)"). When a rewrite or comment cannot be saved because, for example, AI deleted the task meanwhile, what you wrote is kept in a file and its location is shown.
- The editor (`e`) does not show the assignee line.
- `u` sends it to Asana ([Confirming send, copy and move](#confirming-send-copy-and-move)).
- Actions that cannot be used locally (assignee, tags, followers, likes, other projects, fields, duplicate, attach, time tracking, status updates, members, overview, templates, filtering by tag or field, and so on) are not shown in the menu, the help or the bottom line. Only when you press a direct key (such as `@`) is "手元のタスクには使えません。u で Asana に上げてから設定してください" (cannot be used on local tasks; send it to Asana with u, then set it) shown. The detail does not show the assignee, tags, followers, custom fields, attachments or dependencies. Local tasks placed in an Asana project are different: fields and filtering by field can be used, and the detail shows custom fields too.
- When the marked tasks mix local and Asana tasks, actions apply only to those they can. `@` (assignee) applies only to Asana tasks and shows "手元の 2 件は飛ばしました" (skipped 2 local tasks). `space $` (edit fields) applies to local tasks placed in an Asana project as local values, and the confirmation says "Asana 3 件 (送ります)・手元 2 件 (送りません)" (3 in Asana (sent), 2 local (not sent)) (tasks of local projects are skipped).
- `enter` on a task being sent (`⇡`; also shown on board cards) opens the Asana task it is being sent to. `x`, `e`, the board's `H` / `L` and so on are refused with "Asana に上げている途中です" (being sent to Asana). Once sent, it leaves the list. If its detail is open when sending finishes, it switches to the Asana task it was sent to.
- On board cards, a task in "Asana にあるか確かめ中" (checking whether it is in Asana) has `確かめ中` (checking) after its name.
- When AI or the CLI changes local data, the sidebar, list and detail are read again within 2 seconds, and the bottom line shows "AI が手元のタスクを 3 件変えました" (AI changed 3 local tasks) for 5 seconds (for changes by a sync, "同期で手元のタスクが 1 件変わりました", 1 local task changed by a sync; when projects or sections changed too, "手元を N 件", N local things). The TUI's own changes are not counted. When AI deletes the task whose detail is open, "このタスクはもう手元にありません" (this task is no longer local) is shown.
- If AI changed the same task while you were writing in the editor (`e`), your content is saved, AI's content is kept in `backups/desk-overwritten.jsonl`, and "AI の変更を上書きしました (backups に残しました)" (overwrote AI's change (kept in backups)) is shown.

### Local activity

![Local activity. When, who (AI claude, あなた (you), システム (system)), what (change, complete, comment, add, delete, send, restore, create), the task and the project are listed, newest first](../images/tui-local-activity.png)

Opened with "⌂ 手元の動き" (local activity) in the sidebar. Lists changes to local data, newest first (up to the newest 500).

| Column | What is in it |
|---|---|
| When | `15:02` for today, `昨日 15:02` (yesterday 15:02) for yesterday, with the date before that |
| Who | `あなた` (you; the TUI), `CLI`, `AI claude` (the MCP client's name shortened; AI is blue), `AI CLI` (the CLI run by an agent), `システム` (system; sync and so on) |
| What | Add, change, complete, delete, comment, send, sent, copy, move, restore (with the reason) and so on |
| Which and where | The task's name and the local project (left out at narrow widths). Things attached to an Asana task show as `Asana: ソファを買う` (Asana: buy a sofa); a message in a thread as `発言` (message), the task's name and `Asana` |

| Key | Action |
|---|---|
| `enter` | Go to that task or project (for a sent task, the Asana task it was sent to). **On a delete row (with `(enter で戻す)`, enter to restore, after the name, and "enter 戻す" on the bottom line), restores what was deleted** (after asking "「調査メモ」とサブタスク 2 件を戻しますか？" (restore "調査メモ" and 2 subtasks?), it goes back with the same gid to the original project, or to "作業メモ" (work notes) if that is gone. The count is what that row deleted). On a comment delete row, restores the comment to its task |

- In this list, task actions (`x`, `a`, `u` and so on) are not shown.
- Trying to restore something already restored shows "もう戻してあります" (already restored).
- Opening it clears the unread number in the sidebar (just passing the cursor over it counts as opening).

### The local screen

Selecting an Asana task and pressing `;` (`space ;`) opens the local subtasks and thread attached to that task on one screen. Nothing is sent to Asana. No one is notified.

| From the top | What is in it |
|---|---|
| Title | `⌂ ソファを買う の手元 — Asana には送りません` (local of "buy a sofa", not sent to Asana). For a task not in the cache, `(見つかりません)` (not found) after the name |
| Local subtasks `1/2` | Completed / all. On the right, who changed them last and when |
| Thread `5 件` (5 messages) | Oldest first. Each message has a line with who wrote it and when, and the text (each line starting with `│`; long messages show up to 20 lines, then "… 続きがあります（enter で全文）" (… there is more; enter for the full text)). When opened, the bottom (newest) message is selected |

| Key | Action |
|---|---|
| `j` / `k`, `g` / `G` | Choose a row / go to the top or bottom |
| `enter` | Show the chosen message in full / back to 20 lines |
| `ctrl+d` / `ctrl+u` | Scroll forward / back inside a message longer than the screen |
| `a` | Add a local subtask |
| `c` / `C` | Write a message (one line / editor) |
| `x` | Complete / mark incomplete the chosen subtask |
| `e` | Fix the chosen subtask in the editor. Of messages, only those you (the TUI) wrote can be fixed (for other writers' messages, "ほかの書き手 (AI claude) の発言は直せません。新しい発言として書いてください", another writer's (AI claude) message cannot be fixed; write it as a new message) |
| `m` | Move the chosen subtask to a local project (with its subtasks) |
| `u` | Send the chosen message to that Asana task as your comment (with a confirmation; [below](#sending-a-message-in-a-thread-to-asana)) |
| `space Z` | Delete the chosen subtask or message (with a confirmation; it can be restored from "⌂ 手元の動き", local activity). Anyone's messages can be deleted |
| `esc` / `q` / `;` | Close |

- When AI or another process writes, it is read again within 2 seconds. If the bottom is selected, it moves to the new message.
- A sent message stays, and `→ Asana に送りました 15:06 (あなた)` (sent to Asana at 15:06 (you)) is shown to the right of its line with who wrote it and when. While being sent, `⇡ Asana に送っています` (sending to Asana); when it is unknown whether it arrived, `Asana に届いたか確かめています` (checking whether it reached Asana) (on the next sync, Asana is checked and matched); when Asana refused, `送れませんでした (もう一度送れます)` (could not be sent (it can be sent again)). Sent messages cannot be fixed (fix the Asana comment). They can be deleted; the Asana comment stays.
- Choosing a subtask and pressing `u` sends it as a subtask of the Asana task it is attached to (with the tree below it; with a confirmation; [Confirming send, copy and move](#confirming-send-copy-and-move)).
- Field values that the place moved to with `m` does not have are kept in "外れたフィールド" (removed fields), and the bottom line says so.

#### Sending a message in a thread to Asana

Choosing a message and pressing `u` shows a confirmation.

```
Asana のコメントとして送りますか？
  行き先: ソファを買う (新居)
  書いた人: AI claude   あなたのコメントとして送られ、メンバーに通知が飛びます。
  │ 原因が分かりました。今日中に直します
  > やめる
    送る
    直してから送る
```

(Send it as an Asana comment? 行き先 is the destination; 書いた人 is who wrote it, followed by "it is sent as your comment, and members are notified". The choices are やめる (cancel), 送る (send) and 直してから送る (fix, then send).)

- The default is "やめる" (cancel). Up to 8 lines of the text are shown, and the rest as "（ほか 3 行は省略。全文は会話の画面で見られます）" (3 more lines left out; the full text is on the thread screen).
- "直してから送る" (fix, then send) opens the editor, **adds the saved text to the thread as your new message**, then shows the same confirmation again (AI's message itself is not rewritten).
- Anyone's message can be sent. No signature is added, and it is not counted (because you check it and send it). Once sent, the bottom line shows "Asana に送ります" (sending to Asana) (offline, "次の同期で Asana に送ります", sent to Asana on the next sync).
- When the Asana task it is attached to is not in the cache, it is refused with "Asana のタスクが見つからないので送れません" (cannot send because the Asana task is not found).
- When AI sent it itself (MCP's `send_comment_to_asana`), the bottom line shows "AI claude が「ソファを買う」に Asana のコメントを送りました" (AI claude sent an Asana comment to "buy a sofa") for 5 seconds, and a `送る (AI だけ)` (send (AI alone)) row stays in "⌂ 手元の動き" (local activity).
- When the task it is attached to is not in the cache, reading, fixing, moving and deleting work, but adding new things does not.

### Asking an agent

Selecting a task and pressing `space .` opens an input for a question on the bottom line. The question and the task's details, comments, subtasks and parent are handed together to the agent in the `[agent]` setting (settings and limits are in [Using asagao from AI agents](agents.md#ask-an-agent-about-a-task-agent)). Without `[agent]`, "`[agent]` がありません" (there is no `[agent]`) is shown. Not shown for GitHub Items.

```
エージェントに聞く: このタスクで何を決めればいい？█        Enter で送る / Esc でやめる（claude）
```

(Ask the agent: "what should be decided in this task?"; Enter sends / Esc cancels (claude).)

- The task asked about is the one selected when the input was opened. Even if a sync reorders the list while waiting, the answer's heading and where `d` puts it do not change.
- If the details are being fetched, it asks once they are fetched (with the comments in the text). When Asana cannot be reached, it asks with the text saying it is the cache's content.

The waiting screen (keys other than Esc have no effect):

```
┌ エージェントに質問中 ─────────────────────────┐
│ 発注先との打ち合わせの議事録                    │
│ 「このタスクで何を決めればいい？」              │
│ ⠋ 待っています… 12 秒 (上限 5 分)               │
│ Esc やめる                                      │
└─────────────────────────────────────────────────┘
```

(Asking the agent; the task's name; the question; waiting… 12 seconds (limit 5 minutes); Esc cancels.)

- `Esc` stops the command and goes back to the previous screen. If you close the TUI while waiting, it stops the command and waits up to 5 seconds for it to stop before exiting.
- When the command of the previous question has not fully stopped yet, a new question is refused with "少し待ってから" (wait a little) (only one runs at a time).

The answer screen:

| Key | Action |
|---|---|
| `j` / `k`, `ctrl+d` / `ctrl+u`, `g` | Move |
| `d` | Put the answer in that task's local thread as your (`tui`) message (a draft; not sent to Asana) |
| `a` | Ask about the same task again (the previous question and answer are not handed over) |
| `esc` / `q` | Close (the answer is thrown away) |

- The answer is shown as Markdown like comments, with "※ エージェントの答えです。中身を確かめてから使ってください" (this is an agent's answer; check its content before using it) at the end. Terminal control characters are removed.
- When it could not ask (timeout, the command failed and so on), the reason (and the end of standard error) is shown instead of the answer. `d` is not shown then.
- Putting it with `d` shows "手元の会話に置きました（Asana には送っていません）" (put in the local thread (not sent to Asana)) and closes the answer screen. For an Asana task, it opens [the local screen](#the-local-screen); for a local task, it shows in the detail's thread. Sending to Asana is only the usual action of choosing a message in the local thread and sending it ([with a confirmation](#sending-a-message-in-a-thread-to-asana)).
- When it cannot be put (the task was deleted and so on), the reason is shown without closing the answer screen (the answer is not lost).
- One message in a local thread is up to 65,000 characters. Answers longer than that, and answers cut on the agent's side (64 KiB), are confirmed with "途中で切れた答えです。置きますか (y/n)" (this answer was cut off; put it? (y/n)) before being put.

### Progress and place not found

"⌂ 進み具合" (progress) in the sidebar lists the Asana tasks with local subtasks or a thread attached, most recently changed first.

```
⌂ 進み具合 — 手元のサブタスクと会話のある Asana のタスク (2)
#123 ログインが落ちる          Webサイト改修  ■■□□ 2/4  AI claude 2分
  │ テストは 3 件足しました。
#124 画像の遅延読み込み        Webサイト改修  会話 3  AI gemini 1時間
```

(The title is "progress: Asana tasks with local subtasks and threads"; `会話 3` is thread 3.)

- Rows: the task's name, the project, the progress of local subtasks (`■□`; with no subtasks, the number of messages), who wrote last and when. The line below is the start of the newest message in the thread.
- The default filter is "未完了" (incomplete; completed tasks are hidden). `f` changes it.
- `enter` opens [the local screen](#the-local-screen). `space Z` removes the local subtasks and messages attached to that task together (with a confirmation; they can be restored together from the one row (`まとめて削除`, deleted together) in "⌂ 手元の動き", local activity).

"⌂ 置き場所が見つからない" (place not found) appears only when the Asana task things are attached to is not in the cache (deleted in Asana, permission lost, another account, a reset). They are listed by the last name seen with `(見つかりません)` (not found), and the actions are the same as "⌂ 進み具合" (progress).

### GitHub Projects

Opened by choosing it in the "◇ GitHub" part at the end of the sidebar. These are the [GitHub Projects (v2)](github.md#projects) written in `[github] projects` of `config.toml`; asagao can change only Item fields (Status, Iteration, dates, numbers, text). When no Project is written, or GitHub is not in use, the whole part is not shown.

```
 ◇ amasok/1 asagao · Status で分ける (4)
 ▾ ● Todo
 ☐ asagao#142 GitHub Projects を読めるようにする  @amasok @bob  enhancement · Iteration 3
 ☐ 下書き 設計を書く
 ▾ ● In Progress
 ☐ PR asagao#131 決済の API にタイムアウトを付ける  @amasok [PR レビュー中]
 ▾ 未設定
 ☐ web#8 README を書く
 見る権利の無い Item 2 件 (GitHub で見てください)
```

(`Status で分ける` is grouped by Status; `下書き` is a draft; `未設定` is not set; the last line is "2 Items you have no right to see (see them on GitHub)".)

- A row is: the kind (`PR ` for PRs, `下書き ` (draft) for drafts, nothing for Issues), `<repository>#<number>`, the title, assignees, labels, Iteration and due date. PR Items also show the `[PR …]` mark when asagao has fetched the PR. Closed and merged Items are treated as completed (`☑`), and follow the current filter (`f`).
- By default they are grouped by the single-select field named `Status` (if none, the first single-select field; if none, not grouped). `|` chooses another single-select field, an Iteration, or "分けない" (no grouping) (remembered per Project). The headings' colors are the options' colors, and Iterations are in order of their start dates.
- `v` switches only between list and board (for the timeline and calendar, "GitHub の Project ではリストとボードだけです", GitHub Projects have only list and board).
- The detail shows the fields (in the Project's order), the body, the newest 30 comments, and the PRs that close the Issue, as plain text. When opened, if they were fetched more than 5 minutes ago, they are fetched from GitHub again.
- `o` opens GitHub in the browser.
- **Fields can be changed** (when you have the right to change the Project; [Writing](github.md#writing-changing-fields)). A changed value shows in the list and detail at once, and is sent to GitHub in the background. The bottom line shows "Status を Done にしました (GitHub に送ります)" (set Status to Done (sending to GitHub)), then "(GitHub に送りました)" (sent to GitHub) once sent, or offline "(次の同期で GitHub に送ります)" (sent to GitHub on the next sync). Fields not sent yet have `↑`.
  - In the detail, move to a field's row (`—` for those without a value) with `j` / `k`, and change it with `enter`. Single select and Iteration are chosen from a list (`いま`, now, on the current value, and "値を消す", clear the value, last; for Iterations, the current and next first, and finished ones at the end); dates, numbers and text use an input on the bottom line (empty clears it).
  - When grouped by a single-select or Iteration field, moving a card to the next column with the board's `H` / `L` changes it to that value (moving it to the "未設定" (not set) column clears it). In the list, `m` chooses the value from a list.
  - `space $` (edit fields) chooses a field, then a value. When applying it to Items marked with `V`, `*` and so on, it asks "2 件の Status を Done にします。GitHub に 2 件の変更を送ります (約 1 秒) (y/n)" (set Status of 2 Items to Done; send 2 changes to GitHub (about 1 second) (y/n)). Marked Items must be in one Project, up to 50.
- The title, state, assignees, labels, body and comments cannot be changed. Other writing actions (`x`, `e`, `c`, `a`, `@`, `u` and so on), filtering by tag or field, and `m` and `H` / `L` when not grouped are not shown in the menu, the help or the bottom line. When pressed, "GitHub のものは読み取りだけです (o でブラウザで開けます)" (GitHub things are read-only (o opens them in the browser)) is shown, and nothing changes.
- Without the right to change the Project (GitHub answered `viewerCanUpdate` as false), the detail's heading becomes "読み取りだけです (この Project を変える権利がありません。…)" (read-only (you have no right to change this Project. …)), and neither fields nor marks can be changed.
- Projects that could not be fetched (`見つかりません` not found, `SSO の許可が要ります` SSO authorization needed, `権限がありません` no permission) show the reason and what to do instead of the list ([When Projects cannot be fetched](github.md#when-projects-cannot-be-fetched)).
- Items show in `/` search too (with `◇ amasok/1` after the name). `enter` opens the detail.

### Confirming send, copy and move

![The send confirmation. The title is "Asana に上げますか？" (send to Asana?). It shows "#123 を直す手順" → 採用 2027, that 3 subtasks are sent too and 1 comment stays local, and that once sent it is visible to Asana members and leaves local; the choices are cancel, send, and send with 1 comment](../images/tui-send.png)

`u` (`space ^`) is one of the following, depending on what is selected. Every confirmation starts on "やめる" (cancel).

| What is selected | Flow | Choices in the confirmation |
|---|---|---|
| A local task | The destination (★ My Tasks or an Asana project) → the section (when there are 2 or more) → "Asana に上げますか？" (send to Asana?) | やめる (cancel) / 上げる (send) / コメント N 件も上げる (send N comments too) |
| A local task (placed in an Asana project, or attached to an Asana task) | "Asana に上げますか？" (send to Asana?) without asking for the destination (to where it was placed, with its subtasks) | やめる (cancel) / 上げる (send) / コメント N 件も上げる (send N comments too) / 値も送る（サブタスクを「X」にも入れる） (send the values too (add the subtasks to "X" too)) |
| A local task (destination: a GitHub Project) | The form (a draft, or an Issue in a repository of the `repos` setting; only when there is `repos`) → Status (when the Project has Status) → "GitHub に送りますか？" (send to GitHub?) | やめる (cancel) / 送る (send) |
| A local project (sidebar) | The team (when there are 2 or more) → "Asana に上げますか？" (send to Asana?) (online only) | やめる (cancel) / 上げる (send) / コメント N 件も上げる (send N comments too) |
| An Asana task | Fetch it from Asana again (when online) → "手元に写しますか？" (copy to local?) | やめる (cancel) / 手元に写す (Asana にも残す) (copy to local (keep it in Asana too)) / 手元に移す (Asana からは削除) (move to local (delete it from Asana)) |

- The send confirmation shows the destination, the number of subtasks sent along (for a project, the number of tasks), the number of comments that stay local, and "上げると Asana のメンバーに見え、手元からは外れます。" (once sent, it is visible to Asana members and leaves local). "コメント N 件も上げる" (send N comments too) can be chosen only when there are comments.
- Local custom field values that are not sent (the destination does not have them, the options cannot be used and so on) are shown under "送らない手元の値（メモに残します）" (local values not sent (kept in the notes)), and subtasks' values as "サブタスク N 件の手元の値は送らず、メモに残します。" (the local values of N subtasks are not sent and are kept in the notes). Choosing "値も送る（サブタスクを「X」にも入れる）" (send the values too (add the subtasks to "X" too)) adds the subtasks to that project too and sends the values.
- When the terminal is not tall enough, the confirmation's explanation is cut with "…", and the choices are kept.
- When some tasks of a local project could not be sent, `u` again continues from where it stopped (if you changed the key, the message names that key).
- The copy confirmation shows what cannot be copied (attachments, assignee, tags, custom fields). It is copied to "⌂ 作業メモ" (work notes) (to copy to another project, the CLI's `task copy-local --project`).
- "手元に移す" (move to local) is shown only when the task could be fetched again online (so as not to delete in Asana subtasks the cache lacks). For a task that is also in other projects, it adds that it disappears from those too. Before it is sent, the deletion can be undone with `!`.
- Pressing `u` on a task in "Asana にあるか確かめ中" (checking whether it is in Asana) shows that it cannot be sent until the check is done, and why.
- When GitHub Projects are synced, the list of destinations has the headings "Asana" and "◇ GitHub", and the Projects are listed under "◇ GitHub" as `◇ owner/number name`. Projects you have no right to change show "変える権利がありません" (no right to change) and cannot be chosen ([GitHub's "Sending local-only tasks"](github.md#sending-local-only-tasks)).

```
 上げる先を選ぶ — #123 を直す手順
   ★ マイタスク
   Asana
     決済チーム
   ◇ GitHub
     ◇ amasok/1 asagao
     ◇ my-org/5 Q4 の計画          変える権利がありません
```

(Choose where to send "#123 を直す手順"; ★ マイタスク is My Tasks.)

- The send-to-GitHub confirmation shows the destination, the form, Status and due date, the number of subtasks turned into the body's checklist, the number of comments not sent, and "送ると、この Project を見られる人に見えます。" (once sent, it is visible to people who can see this Project). Offline, it adds "次の同期で GitHub に送ります" (sent to GitHub on the next sync).
- As soon as it is sent, the local row becomes `⇡ … → ◇ owner/number`, and a temporary Item with `⇡` shows in the Project's list and board. Once sent, it leaves local. While it is being sent, the local task cannot be changed.
- A task that came back without knowing the result of sending shows "GitHub にあるかもしれません" (it may be in GitHub). Sending it again to the same Project as before searches GitHub before sending.
- Deleting a local task or project (`space Z`) shows "消しますか？" (delete?), what will be removed ("「作業メモ」とタスク 12 件", "作業メモ" and 12 tasks), and "Asana には残っていません。消したものは「⌂ 手元の動き」から戻せます" (it is not in Asana; what you delete can be restored from "⌂ 手元の動き", local activity). It cannot be deleted when it includes tasks being sent.

### Project overview and brief

`space O` opens the project's overview (description, owner, dates, progress, latest status, brief). Keys in the overview:

| Key | Action |
|---|---|
| `e` | Change the description, owner, dates and color in the editor |
| `b` | Write the brief (created if there is none) |
| `B` | Delete the brief (with a confirmation) |

All of them are queued even offline. The brief can also be created, rewritten and deleted with the CLI's `asagao project brief` and MCP's `update_project_brief`.

#### Matching when sending

Changes are queued in the outbox like other changes and sent on sync. When sending, the brief is compared with Asana's, and if it also changed in Asana while you were rewriting it (including being deleted or created separately), it is not overwritten but made a "conflict". Choose this side or Asana in "[changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts)" with `!`, or with `asagao outbox resolve`.

#### Writing the body

| How it is written | How it is handled |
|---|---|
| Markdown | Headings (`#` `##`), rules, and images (attached to the brief) can be used too |
| Markdown tables (a `\| a \| b \|` line and a `\| - \| - \|` line; a blank line is needed before) | Sent as an Asana table. The header row is sent as the first row too (Asana's tables have no header cells) |
| ` ```asana-html ` blocks | Tables and embeds (external media, milestones, goals) in Asana cannot be fully expressed in Markdown, so they are shown in Asana's HTML as they are. Leaving the block sends it back as it is, and the table's text can be fixed inside the block. Removing the block removes the table or embed too |

- When a block has tags or attributes Asana does not accept (`<p>`, an image with only `src` and so on), it is refused before being queued.

> [!NOTE]
> Asana treats the brief API as a preview. When Asana returns 402 (not in the plan), briefs are neither fetched nor written in that workspace for a day, and then it tries again. On a 403 (no permission for that project and so on), only that project's brief is treated as unreadable and unwritable, and changes are stopped with the reason (opening the overview again checks again).

### Goals and portfolios

Opened with `space Q` (goals) / `space l` (portfolios). They are read-only.

| List | What is shown | Opening with `enter` shows |
|---|---|---|
| Goals | Status, progress, period, owner | The description, and what supports it (subgoals, projects, portfolios, tasks) |
| Portfolios | The latest status | What is in it (projects and portfolios) |

| Key | Action |
|---|---|
| `enter` | Open a subgoal or portfolio (`esc` goes back). A project goes to that project, and a task opens its detail |
| `c` | Only the goals of periods that include today |
| `tab` | Switch between goals and portfolios |
| `r` | Fetch again |

- When opened online, they are fetched from Asana again; offline, what was fetched before is shown.
- Because of the rules of Asana's API, only portfolios you own are listed.

> [!NOTE]
> When the workspace's plan does not have them (Asana returned 402), they are hidden from the menu for a day, and then it tries again (upgrading the plan makes them usable without doing anything).

## Quick add

When adding a task (`a`, subtasks `S`), you can write the assignee, due date and tags at the end of the name. In the CLI, they are read with `asagao task create --quick "<name> @assignee due #tag"`.

```
牛乳を買う @hanako 明日 #買い物
```

(Buy milk, assigned to hanako, due tomorrow (明日), tag 買い物 (shopping).)

| How to write it | Meaning | Example |
|---|---|---|
| `@name` | The assignee. `@me` is you | `@hanako`, `@me` |
| Due date | A relative or absolute date | `今日` (today), `明日` (tomorrow), `明後日` (the day after tomorrow), `昨日` (yesterday), `today`, `tomorrow`, `+3d`, `-1d`, `2026-12-01`, `due:明日` |
| `#name` | An existing tag (new tags are not created). Any number | `#買い物` |

- `@name` matches a person whose name (the whole name without spaces, or one space-separated word) or the part of their email before `@` matches (with 2 or more characters, a match at the start too). When it does not narrow down to one person, it is not read.
- It is read from the end, and stops at any other word. Words in the middle of the name, as in "明日の準備をする" (prepare for tomorrow) or "#12 の件" (about #12), are not read.
- When something cannot be read (no match, several matches and so on), it stops there, leaves it in the name, and shows the reason on the status line (in the CLI, in the output).
- Full-width `＠` and `＃` are read the same. Writing `\@` or `\#` puts the symbol into the name as it is.
- `due:明日` in the middle of the name is not read (write it at the end; the status line says it was not read).
- Online, Asana is asked by name only when the cache has no matching person or tag ([Finding tasks the cache lacks](sync.md#finding-tasks-the-cache-lacks)).
- In [local projects](#local-projects), only the due date is read. Local tasks cannot have assignees or tags, so `@name` and `#name` are left as part of the name, and "手元のタスクには担当とタグを付けられないので、名前に残しました" (local tasks cannot have assignees or tags, so they were left in the name) is shown.

## Editing in an editor

Pressing `e` turns the task into a Markdown file like the one below and opens it in `$EDITOR`. When you save and close it, only the changed fields are applied (offline too).

```markdown
---
name: ソファを買う
due: 2026-11-20
assignee: me
completed: false
section: 家具
---

候補は **ニトリ**

![画像](asana:1220507679870013)
```

- The description is converted from Markdown to Asana's rich text before sending, so bold, lists, headings and so on are kept in Asana too. Do not remove the image lines.
- The file's extension is `.md`, so the editor's Markdown plugins (markview.nvim, markdown-preview.nvim and others for Neovim) work as they are.
- The editor is looked for in this order: `[ui] editor` in `config.toml`, `$VISUAL`, `$EDITOR`, nvim, vi.
- For [local tasks](#local-projects), the `assignee:` line is not shown (local tasks cannot have assignees), and the description is saved locally as Markdown (not sent to Asana).

## Showing images

Images pasted into a task's description or comments are shown at their place in the text. Together with image attachments, they can also be shown full screen with `i`.

| Key in full screen | Action |
|---|---|
| `n` / `p` | Next / previous image |
| `o` | Open in the OS's viewer |
| `q` | Back |

### By terminal

| Environment | Full screen (`i`) | In the text |
|---|---|---|
| iTerm2, WezTerm | Shown in the terminal (iTerm2 protocol) | Shown as `[画像1]` (image 1) |
| kitty, Ghostty (also through herdr) | Shown in the terminal (kitty protocol) | Shown at its place (the kitty protocol's "Unicode placeholders") |
| Inside a multiplexer such as tmux or zellij | Opened in the OS's image viewer (Preview on macOS) ※1 | With `auto`, shown as `[画像N]（i で表示）` (image N (shown with i)) ※2 |
| Other terminals | Opened in the OS's image viewer | Shown as `[画像1]` (image 1) |

※1 Because multiplexers often do not pass image data through. herdr passes the kitty protocol through, so images are shown in the terminal.
※2 Inside a multiplexer, the full screen of `i` may show while images in the text are blank, so with `auto` they are not shown even if `image_protocol = "kitty"` is set. If your environment can show images in the text, set `inline_images = "on"`.

### Settings

If the automatic detection does not work well, you can set it in `config.toml`:

```toml
[ui]
image_protocol = "kitty"   # auto / iterm / kitty / open
inline_images = "auto"     # whether to show images in the text: auto / on / off
```

### Other

- Images shown once are saved in `~/.cache/asagao/attachments/`, and can be shown offline too.
- When editing in the editor, images are written as the paths of the downloaded files, so image plugins such as snacks.nvim can show them too.
- When an image in the text cannot be loaded, `[画像N]（表示できません: 理由）` (image N (cannot be shown: reason)) is shown, and the reason is shown in the status bar.

> [!NOTE]
> The size of an image is checked before sending it to the terminal, and images over 50 million pixels are not shown. Formats whose size cannot be checked (HEIC, BMP and so on) are not sent to the terminal in full screen; they are opened in the OS's viewer.

## Appearance and key settings

```toml
[ui]
theme = "auto"       # auto (follow the terminal's background) / dark / light
accent = "#7aa2f7"   # the accent color (the default pink when left out)

[keys]               # change direct keys (check the action names with `asagao keys`)
complete = "d"
due = ["D", "ctrl+t"]
```

To use another key for `u` (send, copy), change the two action names together. On a local task only `send_to_asana` is shown, and on an Asana task only `copy_to_local`, so the same key is fine.

```toml
[keys]
send_to_asana = "U"
copy_to_local = "U"
```

- If you give a key that another action shown in the same situation uses (for example, `complete = "u"`), `asagao keys` and the TUI at startup warn "[keys] complete と send_to_asana が同じキー「u」です（先に並ぶ complete だけが動きます）" ([keys] complete and send_to_asana have the same key "u" (only complete, listed first, works)).
- Even if `accent` is blue, local things are always shown with `⌂`, so they stay clear.

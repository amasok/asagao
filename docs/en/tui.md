# TUI

```sh
asagao            # start the TUI (syncs in the background, and on its own every 5 minutes)
asagao --offline  # start with the local store only, without syncing
asagao --project "Front desk"                # start at the local project "Front desk"
asagao --project 1203455468597469 --view "This week"  # open the project with the view "This week"
asagao --project "Front desk" --view "This week"  # open the local project "Front desk" with its view "This week"
asagao --task desk:3f9a0c1e7b2d4a68           # open the task's project and select it
```

The same store can be used by two TUIs at once, or by the TUI with the CLI and the MCP server. When another process syncs, sends or queues a change, the sidebar, the list, the open detail and the count of unsent changes are read again within 2 seconds (without reaching Asana, and with nothing said on the bottom line). The TUI's own syncs and changes are read again right after them.

![asagao's TUI. On the left, the sidebar with My Tasks, recent changes, the blue "⌂ Local" part (local activity, work notes, blog drafts) and the projects under the "Asana" heading; in the middle, tasks by section; on the right, the detail of the selected task](../images/en/tui.png)

<sub>The projects, tasks and people's names on the screen are made up for explanation (made with [scripts/demodata](../../scripts/demodata/screenshot.sh)).</sub>

- [Choosing where to start](#choosing-where-to-start) / [Handing the running TUI a place to open](#handing-the-running-tui-a-place-to-open)
- [Screen layout](#screen-layout) / [Marks and colors](#marks-and-colors)
- [Keys](#keys)
- [Screen by screen](#screen-by-screen): [Task list](#task-list) / [Bulk actions](#bulk-actions) / [Adding tasks](#adding-tasks) / [Board](#board) / [Timeline](#timeline) / [Calendar](#calendar) / [Detail](#detail) / [Changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts) / [Inbox](#inbox) / [Recent changes](#recent-changes) / [Local projects](#local-projects) / [Local activity](#local-activity) / [The local screen](#the-local-screen) / [Progress and place not found](#progress-and-place-not-found) / [Awaiting reply](#awaiting-reply) / [Agents waiting](#agents-waiting) / [GitHub Projects](#github-projects) / [Confirming send, copy and move](#confirming-send-copy-and-move) / [Project overview and brief](#project-overview-and-brief) / [Goals and portfolios](#goals-and-portfolios)
- [Quick add](#quick-add) / [Editing in an editor](#editing-in-an-editor) / [Showing images](#showing-images) / [Appearance and key settings](#appearance-and-key-settings)

## Choosing where to start

With `--project`, `--view` and `--task` the TUI starts with that project, view and task open (to put "this task of this project" in a workspace of herdr and the like). They go with `--offline` too.

| Flag | Takes |
|---|---|
| `--project <P>` | An Asana project's gid, name or URL; a local project's `desk:…` or name; a GitHub Project's `gh:PVT_…`, `owner/number` or title |
| `--view <name>` | The name of a [named view](#named-views) of the project opened (the whole name) |
| `--task <T>` | An Asana task's gid or URL, a local task's `desk:…`, a GitHub Project item's `gh:PVTI_…` |

| Given | Starts at |
|---|---|
| `--project P` | P open, at the top of its list |
| `--project P --view V` | P open with view V |
| `--task T` | T's project open, T selected and its detail focused. A subtask, a task in no project, or one whose project is not in the sidebar opens in the full-screen detail |
| `--task T --view V` | T's project open with V, T selected (the full-screen detail when V's conditions hide T) |
| `--project P --task T` | P open, T selected; when P's list does not have T, T's full-screen detail over P |
| `--view V` alone | An error at start (views belong to a project) |

- The project is looked for among those in the sidebar: by its gid, then `owner/number`, its whole name, its whole name in any case, then a part of its name. The first step that finds one decides (with Asana's "Front desk revamp" and a local "Front desk", `--project "Front desk"` opens the local "Front desk").
- When it matches more than one, the TUI stays at My Tasks and the status line shows up to 2 of them (name and gid): give the gid instead (`asagao project list --all` lists them).
- What is not found is looked for once more after the sync at start ends; if still not found, the TUI opens at My Tasks and says so. A key or a click while it waits drops the start (nothing jumps later).
- A GitHub Project (which has no named views), a view of another name, or `--view` when no project is opened, opens without a view, and the status line says so.
- A GitHub Project item (`gh:PVTI_…`) is selected in the list `--project` opens when it is there, else shown in the full-screen detail (its Project is not looked for).
- An empty value, one over 256 bytes, one with control characters, a line break or a tab, a name given to `--task` (it takes a gid or a URL: to find a task by name, open the TUI and press `/`), or `local:…` or `gh:new:…` given to `--task` (a temporary gid that changes once sent) is an error: the TUI does not open. The error does not show the value given.
- `.asana.json` does not choose where it starts (only the flags do).

## Handing the running TUI a place to open

From another terminal (an agent, a launcher, a script), the running TUI can be made to open a task, a project or an approval awaiting approval (`asagao open`; its arguments, output and exit codes are in [CLI](cli.md#asagao-open)).

```sh
asagao open --task 1203455468597469            # a task (an Asana URL, desk:… or gh:PVTI_… too)
asagao open --project Renovation --view "This week"  # a project and a view
asagao open --approval apv_k3m9x2b7q4h8d1w6c5ra # an approval awaiting approval
asagao open --approvals --approvals-lane prj-a  # the approvals, filtered by a lane
asagao open --list                             # only list the running TUIs
```

What `--task`, `--project` and `--view` take, and how they go together, is as in [Choosing where to start](#choosing-where-to-start).

### Giving a TUI a lane and handing it places by its lane

When a TUI runs for each project, give it a lane when it starts, and name the lane when handing it a place. A lane is the same label the agents put on their approvals (`asagao mcp --lane <lane>` and `ASAGAO_LANE`). What lanes are, with the usual setup, is in [Telling projects' approvals apart by lane](agents.md#telling-projects-approvals-apart-by-lane-lane).

```sh
asagao --lane prj-security --project "Security audit"  # start it with a lane
asagao open --lane prj-security --task 1203455468597469  # hand it to that TUI only
```

- A lane is 1 to 64 letters, digits, `-`, `_` and `.`, starting with a letter or a digit. Upper and lower case make different lanes. It is not shown on the bottom line (`--list` and the approvals' section show it).
- The local activity rows of what is written in that TUI carry its lane (`lane` in `local activity --json` and `watch --jsonl`; [Reading the local activity from outside](local.md#reading-the-local-activity-from-outside)). The "⌂ Local activity" screen does not show it.
- When no TUI of the lane given with `--lane` runs, it ends with exit code 3, and never hands it to another TUI.
- When a TUI of the lane runs already, `asagao --lane <lane>` ends with exit code 4 without opening the TUI (it says "to open in it, asagao open --lane …"). The lane is let go when the TUI ends (even when it crashes).
- A TUI with a lane is never chosen by an `asagao open` without a lane (only `--lane` or `--to` reach it).
- The TUI's `--lane` does not read the environment variable `ASAGAO_LANE`.

A launcher that opens a project's tab by its lane, as with herdr, can do this:

```sh
asagao open --lane prj-security --task "$T"
if [ $? -eq 3 ]; then
  # only when none runs (3), start one in a new tab (with your own command for the tab)
  asagao --lane prj-security --task "$T"
fi
```

Do not start another on exit code 2 (refused, or does not answer): the TUI of the lane runs.

### Which TUI is handed it

Without `--lane` and `--to`, it is chosen among the TUIs without a lane, in this order:

1. The only one, when one runs
2. The one started in a folder that holds the folder it is called in (`--folder` changes it). A TUI's folder is the folder of the `.asana.json` where it started, else the root of the git repository, else the folder itself. When several match, the deepest
3. The one where a key was last pressed, clicked or whose tab was last brought to the front

`--to <pid>` names the TUI by its pid, or by the pid of its parent (its pane's shell).

### Moving, or only holding it

The TUI usually moves there at once, and the bottom line says "Opened from outside: …". In these cases it does not move but **only holds** the place, with `↪ a place to open arrived (ctrl+o)` on the right of the bottom line (`↪ (ctrl+o)` or `↪` when it is narrow):

- Something is being written: an input on the bottom line (a comment, a name, a due date and so on), the search, a chooser, a y/n question, an editor, an approval being sent, the passkeys' screen, the screen of a question to the agent, the draft of an approval's change, tasks marked or approvals chosen
- Within 2 seconds of the last key (a key being typed does not act on the screen that replaced the one it was meant for)
- `--approval` while the list of the approvals or an approval's screen is open
- A second one within a second of moving
- From an agent (MCP's `open_in_tui`)
- Received while an editor or the full-screen images ran

`ctrl+o` moves to the place held at any time (not while something is being written; `open_arrived` in `[keys]` changes the key). One place is held: a newer one takes its place. It is dropped without a word after 10 minutes.

What was held while something was being written (an editor too) is asked about on the bottom line once that closes:

```
 A place to open arrived: move to task 1203455468597469? (y/N)                          ↪ (ctrl+o)
```

- `y` moves. `n`, `esc` and any other key do not (that key does nothing else). The mark stays: `ctrl+o` moves later.
- The keys in the first 0.4 seconds of the question are dropped (a key typed on after the `enter` that sent a comment is not the answer).
- For 0.4 seconds after moving, keys and clicks are dropped.

> [!NOTE]
> What was handed may be replaced by what comes after it. When another place arrives after `asagao open` answered "handed" (`held`, `queued`), the TUI holds only the newer one.

### Opening an approval awaiting approval

`--approval` opens the list of the approvals with the cursor on it, but does not choose it.

- `a` on the list only says "Look at it first (enter or j/k), then a approves". Read it full screen with `enter`, or choose it again with `j` and `k`; once its preview is drawn, `a` approves.
- For a second after it opened, the keys that decide (`a`, `enter`, `d`, `x`, `e`, `y`, `space`) are not taken.
- When it is not awaiting approval (approved, discarded, other data), the cursor stays at the top, and it says "Approval apv_k3m9… is not awaiting approval".

### The socket and its safety

- The TUI puts its socket (0600) in a folder only the user may use (`~/.local/state/asagao/tui/`, 0700), and takes requests only from the same OS user's processes. A TUI of other data (an asagao of another `XDG_DATA_HOME`) is not handed anything.
- The TUI checks the values it receives again, and refuses those of the wrong form (control characters, values over 256 bytes and so on) without showing anything. What the bottom line shows has its control characters removed and is cut to 24 columns.
- Past 10 `open`s in a minute, it refuses.
- To take none, turn it off in the settings (`asagao open` ends with exit code 2):

```toml
[ui]
remote_open = false   # true by default
```

- On Windows and systems where the socket's other end cannot be checked, the TUI does not listen, and `asagao open` ends with exit code 3. Starting with `--lane` is refused.

## Screen layout

From the left, there are three panes: "projects / task list / detail". In terminals narrower than 100 columns, one pane is shown at a time.

| Pane | What is in it | Switching and size |
|---|---|---|
| Projects (sidebar) | From the top: My Tasks, the inbox (or recent changes), the "⌂ Local" part (local activity, local projects), favorites and projects by team under the "Asana" heading, and last, GitHub Projects under the "◇ GitHub" heading (only when set up) | `b` hides / shows it |
| Task list | The tasks of the selected project (list, board, timeline, calendar) | `v` switches the view, `Z` shows the list alone full screen / back |
| Detail | The selected task's fields, description, subtasks and comments | `<` / `>` change the width, `\` hides it, `z` / `enter` full screen |

`Z` hides the project list and the detail for a while and shows the list alone across the whole terminal (the header shows `[List only · Z to go back]`). `Z` again, or `esc`, `backspace` or `q`, goes back to the panes as they were (`q` does not quit; with marks or a search, `esc` clears those first). While the list is alone, `b`, `\`, `<` and `>` only end the full screen and leave the remembered layout as it was. Closing the full-screen detail opened from it goes back to the list alone. It is not remembered: a restart begins with three panes. A terminal narrower than 100 columns shows one pane at a time anyway, so `Z` there only tells you so. Narrowing the terminal below 100 columns while the list is alone ends the full screen; widening it again does not bring it back.

- The "⌂ Local" part is where [local-only tasks](local.md), never sent to Asana, are kept. Even with no local projects, the one row "⌂ Local activity" is shown. It is shown offline and without being logged in too.
- When the local part is there, the "Asana" heading is always shown before the Asana projects (even with one team).
- The numbers in the sidebar are aligned to the right, and names are cut first. A local project's number is its incomplete tasks; the number of "⌂ Local activity" is the AI changes not looked at yet.

Each task in the list takes two lines. The first has its name and, on the right, a chip (the first of `Approve`, `Pending`, `PR to fix` and `Reply`); the second has its due date, where it is, the [items shown](#what-is-shown) and so on, dim and joined by ` · `.

```
│ ▾ Overdue                                      │
│ ┃ ☐ Submit the change of address ↑    Approve  │
│ ┃   11/10 · New home                           │
│                                                │
│ ▾ Today                                        │
│ │ ☐ Electricity contract                       │
│ │   Today · New home                           │
│   ↓ 3 more                                     │
```

- Each item has a bar on its left and a background over it all. The chosen item has a thick bar (`┃`) in the accent color and a purplish background; while another pane has the focus, a thick gray bar and a gray background.
- A blank line goes between items, and between an item and a heading (none right under a heading). When there are more items below, `↓ N more` is shown at the bottom. It scrolls by whole items and never shows half of one.
- `'` switches to one line per task (in "View" of the `space` menu; the list and the board each remember their own). One line still shows the chosen item by its bar and background, with no blank lines between items. The timeline, and a list lower than 12 lines inside, are always one line.
- The inbox, awaiting reply and progress are two-line items too; the local activity and the list of conversations are one-line items (a bar and a background only). Board cards, the calendar, the detail, pickers and menus do not change.
- On a terminal without colors (`NO_COLOR` and the like), the bars `│` / `┃` and the chosen item's name in bold tell them apart. Chips are in brackets, like `[Approve]`.

`tab` moves between panes. At the top right are when AI last changed local data (`⌂ AI 2m`, AI, 2 min ago), the number of changes not sent yet (`↑ Unsent`, `⚠ conflicts`, `✗ failed`; `!` opens them), and the sync state (`● Synced 15:04`, `⟳ Syncing`, `○ Offline`). When the width is not enough, the local project's name (also in the pane title), `⌂ AI`, and the numbers such as not sent are left out in that order; the sync state and the filter (`[open]` and so on) stay.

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
| `✉ Inbox` | Asana's notifications ([Inbox](#inbox)) |
| `◷ Recent updates` | When notifications cannot be fetched, the tasks changed in the last 7 days ([Recent changes](#recent-changes)) |
| `⌂ Local` (a blue bold heading) | The part for local-only data ([Local-only tasks](local.md)) |
| `⌂ Local activity 3` | The list of changes to local data. The number (blue) is the AI changes not looked at yet ([Local activity](#local-activity)) |
| `⌂ Awaiting reply  2` | The tasks where AI asked something in a local conversation and you have not replied yet. The number is those tasks. The line stays at 0 ([Awaiting reply](#awaiting-reply)) |
| `⌂ Agents waiting  1` | Your tasks (local tasks assigned to you) that keep an AI task waiting. The line stays at 0 ([Agents waiting](#agents-waiting)) |
| `⌂ Progress  2` | The Asana tasks with local subtasks or a thread attached. The number is the incomplete tasks. Shown only when something is attached ([Progress](#progress-and-place-not-found)) |
| `⌂ Not found  1` | Those whose Asana task is not in the cache. Shown only when there are some |
| `⌂ Work notes  4` | A local project. The number on the right is its incomplete tasks |
| `Asana` (a dim heading) | Asana projects from here down |
| `Moving house  ⌂2` | An Asana project. `⌂2` (blue) on the right is the incomplete local tasks placed in it, subtasks included ([Placing in an Asana project](local.md#placing-in-an-asana-project)) |
| `★ Favorites`, team names (dim headings) | Favorite projects / projects by team |
| `◌` | A project whose tasks are not fetched yet ([A project's tasks are fetched when you open it](sync.md#a-projects-tasks-are-fetched-when-you-open-it)) |
| `◇ GitHub  3m` (3 min ago; a purple bold heading) | [GitHub Projects](#github-projects) from here down (only Item fields can be changed). On the right, when they were last fetched, or why they cannot be (red) |
| `◇ amasok/1 asagao  12` | A GitHub Project. The number on the right is the Items not closed. Closed Projects have dim names |
| `◇ my-org/7 not found` (red), `SSO needed`, `no access` | A Project that could not be fetched. Selecting it shows the reason and what to do |

### Left of the list

| Mark | Meaning |
|---|---|
| `☐` / `☑` | Incomplete / completed (completed is dim with a strikethrough) |
| `⇡` (the whole row dim) | A local task being sent to Asana. After the name, `→ destination (sending)` |
| `└` | An opened subtask (opened with `l`) |
| `●` | The mark of bulk actions ([Bulk actions](#bulk-actions)) |
| `⌂` (blue) | A local task. Added only in lists where local and Asana are mixed, such as search and Asana projects (their calendar too) (not inside local projects, where the title already tells) |
| `▾` / `▸` | A section (group) heading. Open / collapsed (`▸` with the count) |
| `●` (colored, before a heading) | The group's color (the color of the Asana project or option) |
| `●` / `↑` (inbox) | Unread / a read or unread change not sent yet |
| `│` / `┃` (the bar left of an item) | An item of the list / the chosen item (a thick bar and a purplish background; the bar's shape tells them apart without colors too) |

### After the name in the list

| Mark | Meaning |
|---|---|
| `↑` | There are changes not sent to Asana yet (never on local tasks) |
| `⏳` | In the detail, a field an agent's change awaiting your approval changes (in the list, the chip `Approve` on the right) |
| `↳3` / `▾3` | The number of subtasks. Closed / opened below |
| `◆` (gold) | A milestone (before the name) |
| `Bug: In progress` (second line, dim) | The custom type and its status (without brackets on the second line in the two-line form; the approval state is a chip on the right) |
| `waits 2` (second line) | The number of incomplete tasks it is waiting on (dependencies) |
| `High` (second line) | The value of an important custom field (single or multi select) |
| `PR Changes 2 CI failed`, `PR In review +1` (second line; in brackets on board cards, like `[PR Changes 2 CI failed]`) | Of the linked GitHub PRs, the one that most needs attention ([GitHub PRs](github.md)). The state is `Changes` (changes requested; red), `Approved` (green), `In review` (yellow), `Open`, `Draft`, `Merged` (dim). The number is unresolved threads, `CI failed` is red, ` ext` is a PR by an outside person, `+1` is other PRs. All dim if the information was fetched more than an hour ago |
| `⊂ parent's name` | In My Tasks or search, the parent when only the subtask is shown |
| `⇢` | An Asana task [listed in a local project by reference](local.md#listing-asana-tasks-by-reference) (at the head of the row and on board cards). Dimmed with `(not found in Asana)`: a reference whose task cannot be seen |
| A project name (dim) | In My Tasks or search, the task's project |
| `◇ amasok/1` (dim) | In search, the Project of a GitHub Project Item |
| `@amasok @bob +1  enhancement · Iteration 3  ext` | A GitHub Item's assignees (up to 2), labels (up to 2) and Iteration. `ext` is an Issue or PR by an outside person ([GitHub Projects](#github-projects)) |
| `checking Asana` | When the width is narrow, shown here instead of in the right column (below) |
| `?` (blue) | The mark of awaiting a reply: at the head of a row of [Awaiting reply](#awaiting-reply) in the one-line form (`'`), and on a thread attached to an Asana task (below). A task in the two-line form gets the chip `Reply` on the right |
| `⌂ thread 3 ? AI·2m` (blue) | An Asana task's local thread awaits your reply. The time is AI's last comment's |
| `⌂ 2/4 AI·2m`, `⌂ thread 3` (blue) | Local things attached to an Asana task ([Local-only tasks](local.md#attaching-to-an-asana-task)). Local subtasks (direct) completed / all; with no subtasks, the number of messages in the thread. When AI or the CLI wrote last, who and when |

### Right of the list

In the two-line form, one chip goes on the right of the first line and the rest on the second line, dim. In the one-line form, the chip goes on the right and the rest after the name.

| What you see | Meaning |
|---|---|
| `Approve` (purple background) | An agent's change awaits your approval (look at it and approve or discard it under "[Awaiting approval](#awaiting-approval)" in `!`) |
| `Pending` (purple text) | An Asana approval task not decided yet |
| `PR to fix` (red background) | A linked PR has changes requested or its CI failed |
| `Reply` (yellow background) | A local task's conversation [awaits your reply](#awaiting-reply). With more than one chip, the first in this order goes on the right and the others at the head of the second line. Without colors, in brackets like `[Approve]` |
| `AI·2m`, `CLI·1d` (AI, 2 min ago; CLI, yesterday; second line) | When AI or the CLI last changed a local task. AI changes within 10 minutes are blue, others dim. Your (TUI) changes are not shown. In the one-line form, not shown when the inside of the list is narrower than 40 columns; shown in the detail instead |
| `@me`, `@AI`, `@me←AI` (second line) | A local task's [assignee](local.md#assignee-and-prerequisites). `@me←AI`: an agent asked you. In the one-line form, not shown when the inside of the list is narrower than 24 columns. In the assignee column when the list shows it |
| `⧗AI 2` (second line, blue) | 2 incomplete AI tasks wait on your task. Shown even when narrow |
| `waits 1` (second line) | A prerequisite (dependency) is not done |
| `checking Asana` (second line, dim) | A local task whose last send has an unknown result, being checked in Asana on the next sync ([Local-only tasks](local.md#it-cannot-be-sent-checking-asana)) |
| Due date (`Today`, `Tomorrow`, `Fri`, `12/10`; at the head of the second line) | Red is overdue, orange is today, dim otherwise |

### Header (top right)

| What you see | Meaning |
|---|---|
| `⌂ Work notes` (left, blue) | The open local project or local activity |
| `[open]`, `[List only · Z to go back]`, `[⌂ Local only]`, `[Board]`, `[No detail]`, `#tag` and so on (left) | The current filter and view (`[List only · Z to go back]` while `Z` shows the list alone (the key rebound in `[keys]`; `esc` when it has no direct key); `[⌂ Local only]` (blue) and `[Asana only]` when "Show tasks" is changed, only on the screens where it applies; `[No detail]` while `\` hides the detail pane; the labels of tags, custom fields and assignees are in [Filtering](#filtering)) |
| `⌂ AI 2m` (AI, 2 min ago) | When AI last changed local data. Blue within 10 minutes, dim within 24 hours, not shown before that |
| `↑ Unsent 3` (orange) | Changes not sent yet |
| `⚠ conflicts 1` (red) | Changes that also changed in Asana, where you choose which to take |
| `✗ failed 1` (red) | Changes Asana did not accept. `(!)` means `!` opens them |
| `⟳ Syncing` / `● Synced 15:04` | Syncing / when it last synced |
| `○ Offline` (red) | Asana cannot be reached (when not logged in, or when you need to log in again, `○` shows the reason too) |

### Pane titles

| What you see | Meaning |
|---|---|
| `⌂ Work notes — not sent to Asana (4)` (blue) | A local project. The same in the list, board, timeline, calendar and the single pane at narrow widths |
| `⌂ Local activity` (blue) | The list of changes to local data |
| `◇ amasok/1 asagao · by Status (4)` | A GitHub Project, and what it is grouped by |
| `● column name` (board) | The column's color (Asana's color) |
| `3 marked` | The number of marks for bulk actions |
| `Tasks (6 ⌂2)`, `Furniture (2 ⌂1)` (board columns) | The total, and of those, the local tasks placed in the Asana project (`⌂2`). Counts what the list shows (subtasks excluded) |

### In the detail

| What you see | Meaning |
|---|---|
| `Assignee  me (decided by mcp:claude-code at 12/18 10:02)` | A local task's [assignee](local.md#assignee-and-prerequisites), and who set it when |
| `Prerequisites (waiting on 1 / 2)`, `Waiting on it (1)` | A local task's prerequisites and the tasks waiting on it. Rows show `@me` or `@AI`; a prerequisite whose destination is not synced says "waiting in Asana (not synced, so not known; enter takes it off)". Add with `+ Add a prerequisite` and `+ Add a task waiting on it`, take off with `enter` on a row |
| `⌂ Local only — not sent to Asana` (blue bold) | A local task. Below it, "Created by" and "Last changed by" (`AI claude`, `You`, `CLI`, and the time) |
| `⇡ Sending to Asana: …` | Being sent. It cannot be changed until sending is done |
| "The result of the last send is unknown, so …" | Checking whether it is in Asana (it is sent after checking) |
| `◇ GitHub Item — its fields can be changed` (purple bold) | A GitHub Project Item (`— read only` without the right to change it). `[outside]` (light red) is an Issue, PR or comment by an outside person. To the right of `Body`, when the detail was fetched, or why it cannot be (red) |
| `⌂ Local subtasks — not sent to Asana 2/4`, `⌂ Local thread — not sent to Asana 5 posts` (blue bold) | Local things attached to an Asana task. The thread shows the newest 2 messages, 2 lines each (all of it with `;`). On tasks with things attached, the headings of the Asana parts get `(Asana)` |
| `♥ 2` / `♡ none` | The number of likes / no one has liked it yet |
| `Pull requests (2)` and `GitHub · 3 minutes ago` on the right | The part for linked PRs. On the right, when they were fetched, or why they cannot be (red). `(linked by AI)` is a link made by MCP or the CLI; `An outsider's PR (@name)` (light red) is one made by an outside person |
| `◆`, `◀` / `▶`, `B` (before), `A` (after), `W` (waiting) in the timeline | The [timeline](#timeline)'s table |

### Colors

| Color | Light background / dark background | Where it is used |
|---|---|---|
| Blue (`local`) | `#1565c0` / `#64b5f6` | Local things. Always with `⌂`, never shown by color alone (it stays clear even if `accent` is blue) |
| Purple (`github`) | `#6f42c1` / `#b392f0` | GitHub Projects and their Items. Always with `◇` |
| Accent (`accent`) | `#d1407a` / `#f06a99` (can be changed with `[ui] accent`) | Pane titles, the border of the selected pane, the app name |
| Red | `#c62828` / `#ff6b6b` | Overdue, conflicts and failures, offline, errors |
| Orange | `#b26a00` / `#ffb74d` | Due today, `↑ Unsent` |
| Green | `#2e7d32` / `#81c784` | Tags, the timeline's `B` (before) and `A` (after) |
| Light gray | `#8a8a8a` / `#6c6c6c` | Completed, notes, headings, rows being sent |
| Difference red and green (backgrounds) | Removed characters `#f5b3b3` / `#7d2c34`, added ones `#a9dfb0` / `#2f6b3c` (the lines' backgrounds are lighter) | What an [approval](#awaiting-approval) changes, and the values of a conflict (yours changed characters green, Asana's or GitHub's red). Without colors, removed characters in `[-…-]` and added ones in `{+…+}` (no such marks on a pair whose values hold one of them) |

## Keys

Keys are arranged in three layers. When in doubt, press **`space`** (a menu of what you can do on that screen) or **`?`** (help). When the help does not fit the screen, `tab` / `j`, `k` / `pgdn`, `pgup` / `ctrl+f`, `ctrl+b` turn its pages, as in the menu. `esc` / `q` / `?` close it.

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
| `ctrl+f` / `ctrl+b` | A page forward / back |
| `ctrl+d` / `ctrl+u` | Half a page forward / back |
| `(` / `)` | Previous / next group (list) |
| `1`-`9` | Switch to the project's N-th [view](#named-views) (list, board, timeline, calendar) |
| `enter` | Open / confirm |
| `esc` / `backspace` | Back |
| `tab` | Switch panes |
| `q` | Quit |

`ctrl+f` / `ctrl+b` and `ctrl+d` / `ctrl+u` work the same in the list, the detail, the board, the sidebar, the screens for choosing, and the screens that scroll (not in the calendar). `(` goes to the start of the current group (of the previous one when already there), and `)` to the start of the next group (a collapsed group stops on its heading).

> [!NOTE]
> tmux's default prefix is `ctrl+b`. Inside tmux, use `pgup`, or change tmux's prefix.

### Common actions

| Key | Action |
|---|---|
| `x` | Complete |
| `a` | Add |
| `e` | Edit (editor) |
| `c` | Comment |
| `/` | Search |

### The space menu

![After pressing space. At the bottom of the screen are the task actions (with ^ Copy to local, because an Asana task is selected), view, project and other actions](../images/en/tui-space.png)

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
| `m` | Move to another section (when grouped by a custom field with `\|`, changes that value; when grouped by assignee, changes the assignee; with two levels, first choose which level) | `m` |
| `$` | Edit fields (choose the assignee, due date, section, tags, custom fields and so on, and change them. With marks, on the marked tasks; [Editing fields](#editing-fields)) | |
| | (On a text custom field's row in the detail) append to its value ([Custom fields](#custom-fields)) | `+` |
| `c` / `C` | Comment (one line / editor) | `c` / `C` |
| `L` / `w` | Like / add or remove followers | |
| `P` | Add to / remove from other projects | |
| `p` | Change the parent task (choose from the tasks of the same project, or remove it from its parent) | |
| `Z` | Delete the task (subtasks too) ※ | |
| `^ (caret)` | Send a local task to Asana / copy or move an Asana task to local ([Confirming send, copy and move](#confirming-send-copy-and-move)). Only one of them is shown, depending on the selected task. When a local project is selected in the sidebar, sends that project (online only) | `~` |
| `;` | The "⌂ Local" screen of an Asana task (local subtasks and thread; [explained below](#the-local-screen)) | `;` |
| `.` | Ask an agent (hand the question and the task's content to the command in the `[agent]` setting and see the answer; with a project chosen in the sidebar, ask about that project; [explained below](#asking-an-agent)) | |
| `D` / `A` | Duplicate / attach a file | |
| `h` | See / record time worked ([Time tracking](features.md#time-tracking); not shown when the plan does not have it) | |
| `i` / `o` | See images full screen / open in the browser | `i` / `o` |
| `:` | Copy (choose the URL, a Markdown link or the gid; in the sidebar on a project, the project's. [See below](#copying)) | `y` |

※ Deleting is queued after you confirm. Until sent, it can be undone from "[changes not sent yet](#changes-not-sent-yet-and-conflicts)". A local task is gone at once, and can be restored from "[local activity](#local-activity)".

The letters of the `space` menu are all taken, so send and copy use the symbol `^`. The help shows "^ (caret)" so that it is not read as Ctrl. The direct key is `~` (`space u` is the assignee, so `u` alone does nothing). When a local task is selected, actions that cannot be used locally (assignee, tags, fields, duplicate, attach and so on) are shown neither in the menu nor in the help ([Local projects](#local-projects)).

#### View

| After space | Action | Direct key |
|---|---|---|
| `f` / `T` | Filter / filter by tag (choose several from a list; [Filtering](#filtering)) | `f` / `T` |
| `F` | Filter by a custom field's value (several can be chosen) | |
| `%` | Filter by assignee (several can be chosen; not in My Tasks) | |
| `/` | Open a saved search ([Saved searches](features.md#saved-searches); move in the sidebar or choose "(clear)" to go back) | |
| `g` | Search Asana too (after entering words with `/`; [Finding tasks the cache lacks](sync.md#finding-tasks-the-cache-lacks)) | |
| `v` / `z` | Switch the view (list → board → timeline → calendar) / detail full screen | `v` / `z` |
| `` ` `` | The project's [named views](#named-views) (switch, save what is shown, overwrite, delete; Asana and local projects; `shift+@` on a JIS keyboard) | `` ` `` |
| `\|` | What to group by (section, a single-select custom field, assignee; up to two levels ([Two levels of grouping](#two-levels-of-grouping)); remembered per project; local projects by section only) | `\|` |
| `'` | Show the list as two lines / one line per task, the board as cards / one line per task (remembered apart for the list and the board; `shift+7` on a JIS keyboard) | `'` |
| `"` | Choose and order [what is shown](#what-is-shown) on the cards and the list (with a project open; remembered per project or view; `shift+2` on a JIS keyboard) | `"` |
| `-` / `_` / `+` | Collapse or open this section / collapse all (with two levels, the second, then the first) / open all (`=` works for `+` too) | The same |
| `b` / `<` / `>` | Hide the project list / narrow the detail / widen it | The same |
| `\` | Hide / show the detail pane (the list gets wider; list screens only. `¥` too on a JIS keyboard) | `\` (`¥`) |
| | List full screen / back (hides the sidebar and the detail for a while; not remembered; `esc` goes back too) | `Z` |
| `V` / `*` | Mark or unmark / mark or unmark all tasks shown ([Bulk actions](#bulk-actions)) | The same |
| `&` | Mark / unmark all visible tasks in the section (group) under the cursor (with two levels: a task's second-level group, or everything under a first-level heading) | `ctrl+v` |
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
| `N` | A new project. First choose "⌂ Make it here" or "Make it in Asana", then enter the name ("Make it in Asana" is shown only online; choose the team if there are several) | |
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
| `Z` | (In "⌂ Progress" and "⌂ Not found") remove that task's local subtasks and thread together (with a confirmation; [Progress and place not found](#progress-and-place-not-found)) | |
| `I` | Reset the local data (when using another account and so on). Local-only tasks are not removed (the confirmation says "The N local-only tasks stay."; those being sent go back to local) | |
| `,` | The list of the conversations with the agent (kept locally on this computer; [the list of conversations](#the-list-of-conversations)) | |
| | Move to the place handed from outside ([Handing the running TUI a place to open](#handing-the-running-tui-a-place-to-open)) | `ctrl+o` |
| `?` / `q` | Help (all keys) / quit | `?` / `q` |

## Screen by screen

### Task list

![The task list. Tasks by section, with the selected task's subtasks opened as a tree. Tasks with changes not sent yet have ↑](../images/en/tui.png)

My Tasks is shown by due date, and projects by section.

| Key | Action |
|---|---|
| `l` | Show subtasks as a tree |
| `h` | Close / go to the parent |
| `enter` | Open the detail full screen |
| `-` / `_` / `+` | Collapse a section / collapse all / open all |
| `(` / `)` | To the start of the current (previous) / next group |

`↑` in the list marks tasks with changes not sent yet. The other marks are in [Marks and colors](#marks-and-colors).

> [!NOTE]
> Collapsed sections, the width of the detail pane and whether it is hidden, whether the project list is shown, the width of the board's columns, and whether the board shows cards or one line per task are remembered. The list shown alone with `Z` is not (a restart begins with three panes).
>
> While `\` hides the detail pane, `tab` moves only between the project list and the list, and `l` / `→` on a task without subtasks opens the detail full screen (`esc` to go back). Pressing `<` / `>` shows the detail pane again at the same width.

### Filtering

**`f`** opens a list to choose the status and which tasks to show. Choosing one closes the list and reloads (one change at a time). The current values are marked "current", and the cursor is on the current status.

```
┌ Filter ──────────────────────────┐
│ Status                           │
│ > Open                   current │
│   Due in 7 days                  │
│   Overdue                        │
│   Completed                      │
│   All                            │
│ Show tasks                       │
│   Asana and local        current │
│   ⌂ Local only                   │
│   Asana only                     │
└──────────────────────────────────┘
```

- "Show tasks" applies only where Asana's tasks and local tasks are mixed: an Asana project's list, board, timeline and calendar, and a search (started from any screen). "⌂ Local only" shows only the [local tasks](local.md#placing-in-an-asana-project) placed there, "Asana only" only Asana's tasks (in a search, no GitHub items either). "Asana and local" shows both (GitHub items too in a search).
- It applies together with the status ("Overdue" and "⌂ Local only").
- It does not apply on My Tasks, the inbox, recent changes, saved searches, local projects and GitHub Projects; there the list shows it dimmed with "Projects and search only", and it cannot be chosen. The value is kept and applies again when you are back where it applies. It goes back to "Asana and local" when asagao closes.
- While it applies, the header shows `[⌂ Local only]` (blue) or `[Asana only]`. An empty list says "Showing ⌂ Local only (f to change)".
- An Asana project's calendar shows the local tasks placed in it too, with `⌂` (blue) (the day's list too).
- With "⌂ Local only", `g` (search Asana too) does not search and says "Showing local tasks only (f to change)".

Where local tasks are listed (local projects, Asana projects with local tasks placed in them, and searches), the `f` list has two more groups.

| Group | Values |
|---|---|
| Assignee (local) | All / Me / AI / Not set |
| Prerequisites | All / Waiting on a prerequisite / Waited on / Agents waiting |

- They narrow by [assignee and prerequisites](local.md#assignee-and-prerequisites). On Asana tasks only "Waiting on a prerequisite" (a dependency not done) applies; with the other values Asana tasks are not shown.
- Where no local task is listed (My Tasks, the inbox, …), they are dimmed with "only where local tasks are listed" and cannot be chosen.
- While they apply, the header shows `[@AI]`, `[Agents waiting]` and the like.

You can filter the list by tag (`T`), custom field (`space F`) and assignee (`space %`; it has no direct key). Each lets you choose several from a list.

```
┌ Filter by tag (2, any) ────────────────────────┐
│   Clear this filter                            │
│   Match: any ⇄ all           (enter to switch) │
│ > [✓] #urgent                          12 open │
│   [✓] #waiting                          4 open │
│   [ ] #design                           7 open │
│ enter/space toggle   / narrow   esc cancel     │
└────────────────────────────────────────────────┘
```

- `enter` / `space` toggles an item. The chooser stays open and the list behind it is read again at once. `esc` closes it (what you chose stays).
- Press `/` and type to keep only the items whose name contains what you type (case is ignored). What you chose and "Clear this filter" stay however you narrow. While you type, the bottom line shows `/words`; `enter` ends the typing, and `j` / `k` move through what is left. `esc` clears the words first, and closes the chooser when there are none. When nothing matches, it says "Nothing matches". The words stay when the list is read again after a toggle. This works the same in **every chooser** (changing the assignee, adding tags, the card fields and so on).
- "Clear this filter" at the top removes all the conditions of that kind (tags, custom fields or assignees).
- What you chose is gathered at the top (so it is easy to take off). The title shows how many are chosen ("Filter by tag (2, any)", "Filter by a custom field (3)", "Filter by assignee (2)").
- The tag chooser has a "Match: any ⇄ all" row; `enter` switches it (the current one is bold). With one tag, the title never says "all".
- The assignee chooser has "me" first, then the others by name. In My Tasks it does not open and says "My Tasks cannot be filtered by assignee" (also while searching). The condition is kept and works again when you go back to a project or another list. While in My Tasks, the assignee label is not shown in the header.

The rule is: **within one kind, any (OR); between kinds, all (AND)** (only tags can be switched to "all"). Each custom field is a kind of its own (priority is high or medium, and status is in progress).

The header shows one label per kind. Inside a label, `|` means any and `&` means all.

```
  [open]  #urgent|#waiting  Priority=High|Medium  Status=In progress  @me|@Tanaka
```

With tags set to "all" it is `#urgent&#waiting`. A label wider than a third of the width is cut to its first value and how many more (`#urgent|…(+3)`).

- While a [saved search](features.md#saved-searches) is shown, a kind you choose in the TUI replaces all of the search's conditions of that kind (choosing one tag replaces the search's tags and its match). The search's other kinds stay. Choosing a saved search clears all the conditions chosen in the TUI.
- When the filters leave the list empty, it says why ("Narrowed by an assignee" and so on). Tasks of [GitHub Projects](#github-projects) and [local projects](#local-projects) have no assignee or tag, so such a condition shows nothing there, and the empty list says so.

### Named views

For each project you can save, under a name, a set of the mode (`v`), the status filter and the tasks shown (`f`), tags (`T`), custom fields (`space F`), assignees (`space %`) and grouping (`|`, up to two levels), and switch to it with one key (Asana and local projects; not My Tasks, the inbox or GitHub Projects). They are kept in `views.toml` in the settings folder, the same file the CLI and MCP use ([Named views of a project](features.md#named-views-of-a-project)). Sort order, search words and collapsed groups are not part of a view.

A project with views shows a line of tabs under the header (a project without views does not, so the list moves by one line).

```
 [1 By assignee]  2 Overdue board  3 Urgent calendar                ` views
```

- **`1`-`9`** switch to the N-th view (in the file's order; from the 10th on, choose it from the list). The mode, status, tasks shown, tags, fields, assignees and grouping all become the view's (a view without the tasks shown: "Asana and local"); the search words go and the cursor goes to the top. The grouping is remembered per project, as when chosen with `|`.
- The highlighted tab is the current view. Changing what is shown after switching (`f`, `T`, `v`, `|`, ...) adds `*` (the view itself does not change). Pressing the same digit goes back to what was saved. Until you choose one, the first view whose content is what is shown is highlighted.
- Opening a project puts nothing in (moving in the sidebar does not change the filters).
- Tab names are cut at 12 columns (6 wide characters). When the tabs still do not fit, those around the current one are shown, with `‹` and `›` at the ends. While search words are typed or a saved search is shown, the tabs are not drawn (`1`-`9` still work).
- When a view's tag was deleted, or a field or person is not found, only that value is left out, and the status line says so ("Left out what view “By assignee” has that is not found (1 tag(s))"). The file is not changed.
- A digit with no views says "This project has no views"; one past the last view says "There is no view N".
- A [local project](#local-projects)'s view keeps the mode, the status filter and the columns (the due date only; [Views of a local project](features.md#views-of-a-local-project)). Tags, fields, assignees, grouping and the tasks shown are not part of it, and are not saved even when set (a local project always lists its local tasks). Switching to a local project's view leaves the tasks shown that you chose in Asana projects ("Local only" and the like) as they are.

**`` ` ``** opens the list of views (also in the View group of the `space` menu). `views.toml` is read again each time it opens and each time a digit is pressed, so views the CLI or MCP added show at once.

```
┌ Views: New home ──────────────────────────────────────────┐
│ > 1 By assignee     List   Assignee › Priority  current   │
│   2 Overdue board   Board  Overdue                        │
│   ────────                                                │
│   + Save what is shown as a new view                      │
│   ↻ Overwrite “By assignee” with what is shown            │
│   ✕ Delete a view…                                        │
└───────────────────────────────────────────────────────────┘
```

- "Save as a new view" asks for a name and saves what is shown (you are written as `me`). A name is at most 40 characters, without spaces at either end or control characters, and not one the project's views already have. A project has at most 20 views. When it cannot be saved, the reason is shown and the name is asked again. While a [saved search](features.md#saved-searches) is shown, nothing can be saved or overwritten (it has conditions a view cannot hold).
- "Overwrite" is offered only when the current view has `*`. It overwrites without asking, and the old content cannot be brought back. Values left out because they were not found (a deleted tag, ...) stay in the view.
- "Delete" asks which view, then "Delete “By assignee”?". It deletes without switching, so what is shown and the grouping stay.
- When `views.toml` cannot be read (not TOML, an unknown key, a value against the rules), no tabs are shown and `` ` `` shows the error (the file's path and why). Nothing is saved or deleted. Saving rewrites the file, so comments written by hand are lost.
- `` ` `` is often tmux's prefix. Then rebind it with `views` in `[keys]`, or open it from the `space` menu. A digit bound to another action in `[keys]` runs that action, and that digit no longer chooses a view.

### Bulk actions

![The task list with 3 tasks marked. Marked tasks have ● on their left, and the bottom line shows the keys that act on the marks](../images/en/tui-bulk.png)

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
3. After asking, for example, "Complete N tasks (y/n)", the changes are queued one by one as changes not sent yet (this works offline too). The marks stay, so you can change other fields next (`esc` removes them).

| Key | On the marked tasks |
|---|---|
| `space $` | Edit fields (see below) |
| `x` | Complete (if all are completed, mark them incomplete again) |
| `m` | Move to another section (when grouped by a custom field with `\|`, changes that value; when grouped by assignee, changes the assignee; with two levels, first choose which level) |
| `@` | Change the assignee. When only local tasks are marked, choose their own assignee (me / AI / not set). When mixed, it applies to the Asana tasks only, and the confirmation says the local ones were left out |
| `space d` | Change the due date |

- Tasks already in that state are not counted, and the confirmation adds, for example, "(1 already complete)".
- Even when some tasks cannot be queued, the rest are queued, and the count and reasons are shown on the bottom line. Changes queued on a task with a conflict (waiting to be resolved in [Changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts)) are not sent until it is resolved, so that count is shown too.

#### Editing fields

![After marking 3 tasks and pressing space $. The task's fields are listed, with "mixed", "all open" and the current values on the right](../images/en/tui-bulk-edit.png)

`space $` lets you choose a field first, then a value.

| Heading | Fields | How to choose the value |
|---|---|---|
| Task | Assignee, due date, start date, section, completed / incomplete, tags | The same lists as for one task. For tags, choose add or remove |
| Custom fields | Those on the project that can be written | Single and multi select from a list; numbers, text, dates and users are entered as in the detail screen (empty clears it) |

- The current value is shown to the right of each field. If the marked tasks all have the same value, "all <value>"; if they differ, "mixed".
- Multi select **replaces** the values with the chosen ones (not add or remove; other values are removed). Choose options with `enter` / `space`, and decide with "→ Replace with the values chosen". "(clear)" removes them all.
- The start date is not shown when the plan does not have it. It cannot be set on tasks without a due date, so those are counted with the reason.
- When grouped with `\|`, the cursor starts on the field you are grouping by (with two levels, the first level's).
- In My Tasks and the like, when the marked tasks are not all in one project, sections and custom fields cannot be chosen (the reason is shown). Open the project first.
- Bulk edits do not create new tags or options (they can be created with `space t` on one task, or in the detail screen).
- Without marks, the one task under the cursor is changed at once, chosen the same way as in the detail screen (without asking).

> [!NOTE]
> Marks on tasks that are no longer visible in the list because of search, filters, collapsing or reloading are removed, so tasks you cannot see are not changed. Marks have no effect on the board, the calendar and the detail, which act on one task as before.
>
> Some terminals use `shift+↑` / `shift+↓` (macOS's Terminal.app and others) or `ctrl+v` (paste) themselves. In that case, use `J` / `K` and `space &`.

### Adding tasks

![Pressing a and writing the assignee, due date and tags at the end of the name](../images/en/tui-quickadd.png)

Add with `a` (subtasks with `S`). You can write the assignee, due date and tags at the end of the name ([Quick add](#quick-add)).

In an Asana project, the input starts with `Add to Asana ▸`, and right above it is a guide line, `tab ⇄ ⌂ switch to local (not sent to Asana; placed in this project)` (it stays while you type). Pressing `tab` switches it to `⌂ Add locally ▸` (blue), and the guide becomes `tab ⇄ back to Asana`. The task is not sent to Asana and is placed as a local task ([Placing in an Asana project](local.md#placing-in-an-asana-project)). Pressing `S` on an Asana task also becomes a local subtask with `tab`. The default is always Asana, and the previous choice is not remembered. Locally, only the due date is read.

The screens where `tab` switches, and where the local task goes:

| Screen | Where the local task goes |
|---|---|
| An Asana project (list, board, calendar, while searching) | That project (the section is chosen as for Asana; in the calendar, the due date is the day selected) |
| My Tasks, the inbox, recent changes | The local "Work notes" (made if there is none) |
| A local project | No switch; the input starts with `⌂ Add locally ▸` only |

After it is made, the bottom line says where it went (`⌂ Added to the local "Work notes" (not sent to Asana): …`). When it is not on the screen (Work notes, the calendar), it says so and the selection does not move (while searching the selection does not move either; it is shown if it matches the search). In an Asana project made offline and not sent yet, and when local data cannot be used, there is no switch. If the screen changes while the input is open (another process removed the local project, say), nothing is made: it says `Not created: where it goes has changed` and keeps what you typed. What was typed as local is not made in Asana after the input is reopened either (on a screen with no local place, it says `Not created: a local task cannot go here`).

### Board

![The board. Sections are columns, and tasks are lined up as cards](../images/en/tui-board.png)

Pressing `v` once in a project shows a board with sections as columns.

Tasks line up as framed cards. A card holds, in this order: the name (wrapped onto a second line when it does not fit, and cut with `…` beyond that), the assignee and the due date (on the right), the tags (up to 2 lines), and the fields. Lines with nothing in them are left out, so a card is 3 to 8 lines high. The selected card has a bold border.

```
┏━━━━━━━━━━━━━━━━━━━━━━━━┓  ← bold gold border (selected milestone)
┃☐ ◆ Prepare and check   ┃
┃  the first release     ┃
┃@Taro Yamada       12/18┃  ← blue-green / green
┃ urgent   external      ┃  ← tags as colored chips
┃ review  +2             ┃
┃[High] Estimate:3       ┃  ← gray
┗━━━━━━━━━━━━━━━━━━━━━━━━┛
```

Card colors:

| Part | Color |
|---|---|
| Name | The terminal's text color |
| Assignee (`@Taro`) | Blue-green |
| Due date | Green ahead, orange today, red when overdue |
| Fields (`[High] Estimate:3`) | Gray |
| Tags | Chips on the tag's Asana color (` urgent `). Tags without a color and GitHub labels are gray chips |
| Border | Gold for a milestone (`◆` before the name), purple for an approval task (its `[Pending]` mark too), blue for a local task among Asana tasks (`⌂` before the name; gold with `⌂ ◆` for a local milestone), gray for others (GitHub items included) |

- Completed tasks (`☑`) and tasks being sent (`⇡`) are dimmed (the assignee, due date, `◆` and approval mark are gray, and tags are gray chips). The border keeps its kind's color.
- The selected card's bold border is in its kind's color. Only gray cards turn to the accent color when the board has the focus.
- Tags are packed from the left and move to the next line when they do not fit (up to 2 lines). The count of tags that do not fit is shown at the end of the second line, like `+2`.
- On terminals without colors (`NO_COLOR` and the like), tags are shown as `#urgent #external`. The kinds can be told by the marks `◆`, `[Pending]` and `⌂`.
- Cards that do not fit in a column are not drawn; the column's title shows how many are hidden above and below (`In progress (12) ↑3↓4`). A page for `ctrl+f` and the like is the number of cards shown in the selected column.
- When a column is too low, lines are left out from the bottom (fields → the tags' second line → tags → assignee and due date → the name's second line). When the tags' second line is left out, `+n` is shown at the end of the first. When the assignee and the due date do not fit side by side, only the due date is shown.
- When columns are too narrow (less than 8 characters inside) or the screen is too low (not even the 3 lines of a frame), the board is drawn one line per task. Widening the terminal brings the cards back without pressing anything.
- Cards are the default. `'` switches back to one line per task (remembered).

| Key | Action |
|---|---|
| `h` / `l` | Move between columns |
| `0` / `$` | To the first / last column (the card stays) |
| `j` / `k` | Move between cards |
| `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u` | A page / half a page forward or back in the column |
| `H` / `L` | Move the card to the column on the left / right (in the list, `m` chooses the same value) |
| `{` / `}` | Narrower / wider columns (16 to 60 wide; remembered. Until you choose one, the width follows the screen, up to 4 columns) |
| `'` | Switch between cards (the default) and one line per task (remembered) |
| `"` | Choose and order what the cards show (see "What is shown" below) |

#### What is shown

A card shows the assignee and the due date under the name, the tags, and a line of fields. What it shows ("what is shown") can be chosen and ordered per project with `"`. `"` opens on the board and on the list (only with a project open; on My Tasks and the like it does nothing).

- The items are "Assignee", "Due date", "Tags" ("Labels" in a GitHub Project) and the project's fields.
- Until you choose ("the default"), the assignee, the due date, the tags and the important fields (single- and multi-select fields marked important in Asana) are shown. An important field's value is shown as `[High]`. A GitHub Project shows no fields.
- The assignee, the due date or the tags taken off are not shown on the cards nor one line per task (one line per task, the due date at the right goes when it is taken off, and a GitHub item's `@login` when the assignee is).

```
╭ Shown · Dev (4 chosen) ─────────────────────────────╮
│ Back to the default                                 │
│ ☑ Due date                                          │
│ ☑ Assignee                                          │
│ ☑ Priority                    Single select · important │
│ ☑ Tags                                              │
│ ☐ Estimate                    Number                │
│ ☐ Team                        Text                  │
│ J/K or shift+↑↓ to reorder · or drag                │
╰─────────────────────────────────────────────────────╯
```

- The items shown (`☑`) come first in the order they are shown, then the items not shown (`☐`) in a fixed order (assignee, due date, tags, then the project's fields in its order). The dim text on the right is a field's type, and "important" for those the default shows.
- `enter` / `space` shows an item or takes it off. An item shown goes last. The chooser stays open and the screen behind it is drawn again at once. `esc` closes it.
- **`K` / `shift+↑`** moves the item under the cursor one up, **`J` / `shift+↓`** one down. Only the items shown can be moved ("Only the shown items can be reordered" on another). While the chooser is searched with `/`, it says "Clear the search to reorder" and nothing moves. While you type after `/`, `J` and `K` are letters.
- **The mouse** reorders too: press a shown item's row, move up or down, and let go on the row to put it at; it moves there and is written once. While you drag, the help line says "Release to put it here · esc to cancel", and `esc` puts the order back (the chooser stays open). Pressing an item not shown only moves the cursor, and letting go where you pressed changes nothing. Nothing moves while the chooser is searched with `/`. The mouse is taken only while this chooser is open: elsewhere the terminal's own selection of text works as usual.
- The fields are shown when they have a value, whatever their type, in the line of fields in their order: a single- or multi-select field (on GitHub, single select and iteration) as `[value]`, others as `name:value` (e.g. `[High] Estimate:3`). Up to 30 fields can be shown.
- "Back to the default" drops the choice (shown only when you have chosen). "Column width back to automatic" is shown only on the board when you chose a width with `{` / `}`.
- In a GitHub Project, the due date field cannot be chosen (the card shows it as the due date). A local project has the assignee, the due date and the tags only. A field no longer in the project is not shown, and goes from the choice the next time you change it.
- The choice is remembered per project on this computer. The list shows the same items as columns after the name (see "The list's columns" below).

##### The list's columns

In a project's list, the items shown are columns after the name, in the order they are chosen (one column per field).

```
☐ Review the API design [waits 1] ▸2   @Sato      12/18   urgent  external +1   [High]   Estimate:3
☐ ◆ First release                      @Suzuki    Today                         [Mid]
☑ Login screen                         @Sato      12/01   UI                             Estimate:1
```

- The assignee is `@name` (a GitHub item's `@login`s) up to 14 wide, the due date 7 to 10 wide on the right, the tags as chips on one line up to 24 wide (`+n` for those that do not fit), and a field `[value]` or `name:value` up to 16 wide. Longer ones are cut with `…`.
- A column is as wide as its longest value among the list's tasks (the tasks of folded sections count too, so opening one does not move the columns). A column no task has a value for is not shown.
- Colors: the assignee teal; the due date green ahead, orange today, red past; the tags on their colors (gray for a tag without one and a GitHub label); the fields gray. A done task and a local task being sent have every column dim. On a terminal without colors the tags are `#urgent`. The selected row is reversed, its columns in the same places.
- A row with columns does not put an important field's `[High]` or a GitHub item's assignees and labels after the name (the columns show them; nor those taken off). The iteration stays after the name unless it is a column. An outsider's item's `ext` and the other marks (an approval's mark, the pull requests' mark, `↑`, the number of subtasks and so on) stay as before. Who changed a local task and when is right after the name, before the columns.
- In a narrow list the name keeps 20 and the last columns are left out. To keep the due date, put it first with `"`.
- Only the lists of projects (Asana, a GitHub Project, a local project) show columns. My Tasks, Recent, the inbox, a saved search, typed search words and the timeline show the due date at the right and `[High]` after the name, as before.
- In a [local project](#local-projects), `"` lists the due date only (its tasks have no assignee, tags or fields). Opening it does not rewrite the project's choice (an assignee or tags chosen before are just not shown; turning the due date on or off with `"` makes the choice the due date only).
- When a [named view](#named-views) is chosen and has columns (`columns`), its items are shown. The chooser's title is "Shown · view "<name>"", and changing them with `"` puts `*` on the view's tab (they are not written to this computer's settings; "Overwrite" saves them in the view). "Follow the project's choice" at the top stops using the view's items. When the chosen view has no columns, `"` changes the project's choice (the title ends with "· view "<name>" follows the project"); "Give this view its own choice" at the top makes the items shown the view's.
- Going back and forth with an older asagao: an older one reads only the chosen fields, so the order and the assignee, due date or tags taken off do not apply there. Using `"` in an older one brings the assignee, the due date and the tags back to the top in this one.

Local tasks placed in an Asana project line up after the Asana tasks in each section, with `⌂` at the start of the row (on the board, at the start of the card). Moving them to another section with `H` / `L` or `m` keeps them local ("Moved the local task to "Paperwork" (not sent to Asana)"). When a section is removed or can no longer be seen in Asana, only those tasks appear under the heading / in the column "⌂ Section not found (was: name)" at the end. Tasks cannot be moved into that column (they can be moved from it to another column).

When you change what to group by with `|`, the list headings and the board columns become the values of a single-select custom field, or assignees (tasks without a value go in "Not set" at the end). Meanwhile `H` / `L` change that value or assignee, and the section actions (`E`, `n`, `K`, `J`, `H`) cannot be used.

#### Two levels of grouping

In an Asana project, `|` can choose up to two levels (assignee → priority, section → assignee, a field → another field, and so on).

- `enter` in the `|` list (the first level) shows the list of the second ("Group by (second level: inside Assignee)"). "No second level" at the top keeps one level; another one makes two. What the first level groups by is not offered. `enter` there remembers the choice; `esc` leaves it as it was. Local projects and GitHub Projects have one level only.
- The list puts the second level's headings under each heading of the first, indented by 2, and their tasks indented by 2 more. The second level is made from the tasks of that first-level group only; combinations without tasks are not shown. A first-level heading counts all the tasks under it.
- The cursor stops on first-level headings. When a project is opened the cursor is on the first task. When you scroll down past a first-level heading, it stays on the top line.
- The status line shows "[Group: Assignee › Priority]" (even when the first level is sections).

| Key | Cursor on | What it does |
|---|---|---|
| `-` | A task | Collapses the second-level group of that task |
| `-` | A collapsed second-level heading | Opens it |
| `-` | A first-level heading | Collapses / opens it (when opened, the second level stays as it was) |
| `_` | Anywhere | If an open second-level group is under an open first-level one, collapses every second-level group (a two-level outline); otherwise collapses every first-level group |
| `+` | Anywhere | Opens everything |

- `m` ("Change a grouped value" in the menu) first asks which level to change ("Level 1: Assignee", "Level 2: Priority"; the cursor starts on level 1). Then it shows the same list as with one level for that level (sections, the field's values, or assignees). Only the chosen level's value changes; the other level's stays. With marks, it acts on the marked tasks after the confirmation. Pressed on a heading with no marks, it opens nothing and says so in the status line.
- `ctrl+v` (`space &`) on a task marks its second-level group; on a first-level heading, every visible task under it. Tasks inside collapsed groups are not marked.
- The section operations (`E`, `n`, `K`, `J`, `H`) work only when the first level is sections, on the section of the first-level heading the cursor is under (even on a second-level heading or a task). When the first level is not sections, they do not work even if the second level is.

The board uses the first level only for its columns (the status line says "[Group: Assignee (board: first level only)]"). `H` / `L` change the first level's value. The timeline indents the headings as the list does.

### Timeline

![The timeline. Tasks on the left, bars along a horizontal date axis on the right, and a vertical line at today](../images/en/tui-timeline.png)

Pressing `v` twice in a project lines up sections and tasks in the same order as the list, and draws a Gantt chart with dates across on the right.

| What you see | Meaning |
|---|---|
| A bar | From the start date to the due date (with no start date, the due date's one day) |
| A dim bar | A completed task |
| A red bar | An incomplete task past its due date |
| `◆` | A milestone |
| The vertical line | Today |
| `◀` / `▶` | The bar is outside the range (left / right) |
| `B` (before) | A task the selected task waits on (dependencies) |
| `A` (after) | A task that waits on the selected task |
| `W` (waiting) | Other tasks still waiting on something |

| Key | Action |
|---|---|
| `l` / `h` | Open subtasks indented / close them |
| `[` / `]` | Shift by a week |
| `{` / `}` | Change the width of a day (1 to 4 characters) |
| `.` | Back to today |
| `(` / `)` | To the start of the current (previous) / next section |
| `enter` | Open the detail full screen (also `l` on a task with no subtasks, or one already open) |
| `x`, `e`, `m`, `V` and so on | The list's keys work as they are |

- The date range starts a week before today and is as wide as the screen. When the selected task's bar is outside the range, it shifts there on its own.

> [!NOTE]
> For now it is only for looking; you cannot change dates by dragging bars.

### Calendar

![The calendar. A month view, with task names on days with due dates](../images/en/tui-calendar.png)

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

![The detail, full screen. Fields such as assignee, due date, start date, project and tags, the description, attachments and subtasks](../images/en/tui-detail.png)

Pressing `enter` in the list or board opens the task's detail full screen. Choose a field with `j` / `k`, and change it with `enter`.

| Field | With `enter` |
|---|---|
| Assignee, due date, start date, section, tags | Choose from a list (due and start dates can also be typed freely with "Type a date…") |
| Projects, followers, likes, state, parent task | Change it |
| Name, description | Edit in the editor ([Editing in an editor](#editing-in-an-editor)) |
| Type | Choose from task, milestone, approval, and the project's [custom types](features.md#custom-types) (only task and milestone for a local task) |
| Status (only tasks with a custom type) | Choose from that type's statuses |
| Custom fields | Change the value (see "Custom fields" below) |
| Attachments | Open them (see "Attachments" below) |
| Subtasks | Open that subtask (`backspace` goes back to the parent) |
| Pull requests (when GitHub is in use) | A list of actions (see "Pull requests" below) |
| The "+ Add …" rows | Add one |

An Asana task [listed in local projects by reference](local.md#listing-asana-tasks-by-reference) has, under its projects, the line "⌂ Local  API desk / This week, Release desk / Waiting  (not sent to Asana)" (not an item to choose; list or take off with `~`).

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

Pressing `enter` on a custom field's row changes its value. For select fields (single and multi), "+ Add an option and set it…" in the list of options adds an option that does not exist by name and sets it (queued even offline; on sync, the option is created first and then the value is sent).

Pressing `+` on a text field's row opens an input for appending. Above it, the "Now" value is shown, and as you type, the "After" value (the text added with a half-width space; if it is already there, "(unchanged)"). `tab` switches the separator between a space and a line break (a space when it opens; a line break is shown as " ⏎ " on one line). `enter` appends, `esc` cancels. It is added to Asana's value just before sending, so it does not remove what others added. On rows that are not text, it says that only a text field can be appended to.

```
 Now: https://github.com/o/r/pull/1
 After: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
Append to PR: https://github.com/o/r/pull/2█
 enter append  tab separator: space  esc cancel
```

When saved, the status line shows before and after (for both setting and appending; each cut at 40 characters).

```
"PR": https://github.com/o/r/pull/1 → https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
```

Writes from the TUI do not use confirm tokens (because you see "before" on the screen). The setting `[write] require_confirm` does not apply to the TUI either ([Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm)). When setting a value disagrees with Asana at sending, it becomes a conflict as before, and you choose which to keep. Appending does not become a conflict; the text is added again to Asana's value at sending (so the value that goes into Asana can differ from "after" on the status line).

#### Attachments

Attachments are opened with `enter` (images in the viewer, others in the OS's app).

> [!NOTE]
> On macOS, files are opened after being marked as downloaded (quarantine), so Gatekeeper checks them. Kinds of files that run programs when opened, such as apps, scripts, `.terminal`, `.webloc` and `.jar`, are not opened; their location is shown in Finder (on Linux, the file manager).

#### Pull requests

When you use [GitHub PRs](github.md), the part for linked PRs is shown between "Waiting on" and "Comments" (not shown when GitHub is not in use). [Local-only tasks](local.md) have it too (before "Comments", as they have no "Waiting on"). A local-only task being sent to Asana has no "+ Link a PR".

```
 Pull requests (2)                                GitHub · 3 minutes ago
 › amasok/asagao#131 Add a timeout to the payment API      Open
     Reviews  Changes requested @bob · Approved @alice · Requested @carol
     CI failed · Unresolved comments 2
     ┊ internal/pay/api.go:42  @bob  Please add a timeout here (1 replies)
     ┊ internal/pay/api.go:88  @bob  The error message is still in Japanese
   amasok/asagao#120 Prepare the payment work               Merged
     Reviews  Approved @alice
   + Link a PR
```

- To the right of the heading is when the information was fetched from GitHub, or why it cannot be ([What is shown when PRs cannot be fetched](github.md#what-is-shown-when-prs-cannot-be-fetched)).
- For unresolved threads, the newest 3 per PR are shown, with the first line of the comment. The rest are "n more (Enter: read the reviews)".
- A PR by an outside person has `An outsider's PR (@name)` at the start of its second line; a PR linked by AI (MCP or the CLI) has `(linked by AI)` on the right. Links AI removed can be linked again from "Links removed by AI (n)" at the end of the part.
- `enter` on a PR's row: "Read the reviews" (each person's review text and all the comments of unresolved threads, scrolled with `j` / `k`; `esc` goes back), "Open in the browser", "Fetch the reviews again", "Unlink".
- "+ Link a PR" links one when you enter the PR's URL or `owner/name#number`.
- When you open the detail and the PR review text was fetched more than 5 minutes ago, it is fetched again.

#### Start date

- A start date can be set only on tasks with a due date, and cannot be after the due date.
- While there is a start date, the due date alone cannot be removed; remove the start date first.

> [!NOTE]
> The start date is a feature of Asana's paid plans. When Asana returns 402, only the start date is dropped from that change and the rest (the name, creating the task and so on) is sent, and the dropped start date is reported as a change that could not be sent. In that workspace, the field for changing the start date is not shown for 24 hours (start dates already set are shown; it tries again after that). A project's start date (`start_on` when editing the overview) is the same: on a 402, only the start date is dropped and the due date, color and description are sent. For those 24 hours, edits that set a start date are refused with the reason (removing it works).

### Changes not sent yet and conflicts

![Changes not sent yet. Changes waiting to be sent, conflicts and failures, and the creation of tasks being sent from local, are listed; conflicts show this side's value and Asana's, and failures the reason. Below are recently discarded changes (those Asana did not accept and that were put back locally)](../images/en/tui-outbox.png)

`!` lists the changes not sent to Asana yet. How it works is in [Sync and offline](sync.md#offline-edits).

```
╭─ Unsent changes ─────────────────────────────────────────────────────────────────────────────────╮
│   ↑ Unsent 1 · Conflict 1 · Failed 1                                                             │
│                                                                                                  │
│ ┃ Buy a sofa                                                                           Conflict  │
│ ┃ Change the due date to 2026-12-19                                                              │
│ ┃ here 2026-12-19   Asana 2026-12-18      l mine • s Asana's                                     │
│                                                                                                  │
│ │ Release notes                                                                          Failed  │
│ │ Rename to "Release notes"                                                                      │
│ │ 403 You do not have permission to change this task      R resend                               │
│                                                                                                  │
│ │ Electricity contract                                                                   Unsent  │
│ │ Change the due date to 2026-12-22                                                              │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 j/k move • l keep mine • s take Asana's • d cancel • R resend • P passkey • esc close
```

Each change is an item of two or three lines (the same bar and background as the list). The first line has the task it changes and, on the right, its state's chip; the second, what it changes, dim. The line at the top counts them by state.

| Chip | State |
|---|---|
| `Unsent` (gray) | Sent on the next sync |
| `Conflict` (yellow) | The same field also changed in Asana. The third line shows this side's ("here") and Asana's values, and the keys that settle it |
| `Failed` (red) | Asana did not accept it. The third line shows the reason in red, and `R resend` |
| `Sending` (gray) | Being sent now. Keys have no effect meanwhile |
| `Checking` (gray) | A change whose sending is uncertain. On the next sync, Asana is checked: if it arrived the change is removed, and if not it is sent again (the third line says, dim, that nothing needs doing) |

- The values of a conflict have their changed characters colored (yours green, Asana's red; without colors `{+…+}` and `[-…-]`). When they do not fit on one line, "here" and "Asana" go on a line each. A value longer than 512 characters is shown and compared up to there. When more than one field is in conflict, each gets a line with its name.
- Control characters and characters that change the direction of text are never shown. Invisible characters (a zero-width space and the like) are shown as their code, such as `⟨U+200B⟩`, so that different values do not look the same.
- A value that does not fit even on a line of its own is shown from a little before where the two first differ (with `…` before it).
- Recently discarded changes are listed under the items, dim, with neither background nor bar.

| Key | Action |
|---|---|
| `j` / `k` | Move between items (scrolling so that all the lines of the chosen one show) |
| `l` | Overwrite with this side's value (conflict) |
| `s` | Take Asana's value (GitHub's for GitHub rows) (conflict) |
| `d` | Discard |
| `R` | Send again (failure) |
| `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u` | Scroll a page / half a page |
| `tab` | To the approvals' section (when there are approvals) |
| `esc` | Close |

The keys are shown on the line at the bottom (`s` says "take Asana's" or "take GitHub's" by where the chosen item goes).

Changes to GitHub Item fields are in the same list, with `◇` before the name (for example, `◇ asagao#150 …` on the first line, `Set Status on GitHub to "Done"` on the second, `here Done   GitHub In Progress      l mine • s GitHub's` on the third). The keys are the same as for Asana rows; rows put back with `l` or `R` are sent to GitHub at once. When sending to GitHub is stopped (no permission to write, resting because of limits, the account changed), the reason is shown in red above the list ([When it cannot be sent](github.md#writing-changing-fields)).

Sending a local task to Asana lists it as "Create task "…"". Discarding it with `d` brings the task back to local ([I sent it, but it came back to local](local.md#i-sent-it-but-it-came-back-to-local)).

#### Awaiting approval

When AI's writes must be approved before they are sent (`[write] approval = "required"`, `asagao mcp --require-approval`, the CLI's `--require-approval`, `ASAGAO_REQUIRE_APPROVAL`, [Setup](setup.md#approve-ais-writes-before-they-are-sent-optional)), AI's writes are not sent but queued awaiting approval. The status line at the bottom shows `⏳ awaiting approval 2` (with `· held 1` when some are held or failed), and `!` shows an "Awaiting approval" section above the others (`tab` switches to the "Unsent" section). The tasks a change awaiting approval changes get the chip `Approve` in the list, and the fields it changes `⏳` in the detail.

When the terminal is 20 lines high or more, the approvals' section is split: the approvals above, and what the chosen one holds below (the same lines as the full screen of `enter`). `j` / `k` move between them, and what is below follows.

```
╭─ Unsent changes ─────────────────────────────────────────────────────────────────────────────────╮
│ Awaiting approval (3)    Unsent (5)    [tab switches]                                            │
│                                                                                                  │
│ ┃ Fix the login screen's wording                                                      4 fields   │
│ ┃   cli:agent · 12/16 22:31                                                                      │
│                                                                                                  │
│ │ Make the page load faster                                                                      │
│ │   cli:agent · 12/16 22:20                                                                      │
│                                                                                                  │
│ │ Build the header and footer                                                       held         │
│ │   cli:agent · 12/16 22:20 · Asana's due date changed after it was queued                       │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
╭──────────────────────────────────────────────────────────────────────────────────────────────────╮
│ What it changes  Fix the login screen's wording                             4 fields · apv_k2m9 │
│ Name    Fix the button's wording → Fix the login screen's wording                                │
│ Due     12/18 (Fri) → 12/17 (Thu)                                                                │
│                                                                                                  │
│ Notes   1 line removed · 2 added                                                                 │
│           Make the login screen's wording consistent.                                            │
│         - The button says "Send".                                                                │
│         + The button says "Log in" instead of "Send".                                            │
│         + The English screen says "Sign in".                                                     │
│ ↓ 5 more lines  J/K scroll                                                                       │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 a approve • d discard • space select • J/K scroll the change • enter full screen • P passkey • tab unsent • esc close
```

- The size of the upper pane follows the terminal's height: 5 approvals (two lines each) at 40 lines or more, 3 at 30 to 39, 3 of one line each at 20 to 29; the rest shows what one holds. When that is too low, the next smaller form is used; below 20 lines the section is not split, and shows the list alone (`enter` for the full screen).
- An approval's first line has its summary and, on the right, its state's chip (held and failed in red, a sent one dim as "sent") and, once read, how many fields it changes (`4 fields`). The second line has who wrote it and when (and why it is held or failed, in red). One chosen with `space` gets `●`.
- What is below is read again from Asana (the values before) once the cursor stops ("Reading…" meanwhile). No line is left out: what does not fit scrolls with `J` / `K` and `ctrl+d` / `ctrl+u`.
- Differences: a short field is one line "before → after", the changed characters of before on red and of after on green. A long field (with line breaks, or too wide for a line) is "N lines removed · M added" and then the lines' difference: unchanged lines dim, removed lines with `- ` on red, added lines with `+ ` on green, the characters changed in them on a deeper color. An empty before is `(none) → after`.
- On a terminal without colors, the `- ` and `+ ` at the head of the lines and the marks around changed characters (`[-…-]` removed, `{+…+}` added) tell them. When a value holds one of these marks, its pair is not marked (so that an agent cannot copy the marks to make what does not change look changed).
- Working out a difference is bounded. When the values are too big to compare (a value over 5,000 lines or 256 KiB, too many changes and so on), it says "Too large to compare: the before and the after are shown as they are" and shows every line before as removed and every line after as added. Characters are colored by line only for long values (over 2,000 characters) and for the fields left when the work runs over its limit.
- Unchanged lines are shown only within 3 lines of a change; the rest of a run of them is one line "… N lines unchanged" (so the changed lines come first).
- The difference of one field is drawn in up to 2,000 lines (counted as wrapped); past them, only "… N more lines" is shown (N: the lines of the difference not shown). When a changed line is among those not shown, `a` on the list does not approve it and the bottom line says "Too large to show it all: not approved here. …". In the full screen (`enter`), a warning that does not scroll away is shown at the top, and `a` approves it. `asagao approval show <ID>` shows all of it.

| Key | Action |
|---|---|
| `j` / `k` | Move between approvals (what is below follows) |
| `J` / `K` | Scroll what is below a line at a time (only when split) |
| `space` | Choose (with none chosen, the one under the cursor) |
| `enter` | See what it holds on the full screen. The values before are read again from Asana (when they cannot be, the cache's, and the heading says why). For one sent, the values read back after it was sent. Once what is below has been read, that is used (read again when older than 5 minutes) |
| `a` | Approve; an approved one is sent at once. With some chosen with `space`, look at them one after the other on the full screen and approve. With none chosen, approve the one under the cursor as shown below (only after you chose it with a key and what it holds was shown once; while it is being read, could not be read, or is older than 5 minutes, it is read again instead). One whose content changed while you looked is not approved, and is shown again |
| `d` | Discard the chosen ones (asks `y`). The cache's view goes back too |
| `e` | Change one line before approving. Asks for its number `[n]` (at once when only one line can be changed) and shows the list of its fields ("Changing and taking out" below). On the list, it opens the full screen of the one under the cursor first |
| `x` | Take lines out before approving. Asks for the number, says what goes out with it, and takes them out on `y`. When every line would go, it asks whether to discard the approval |
| `u` | Put back lines taken out. Asks for the number (at once when only one was taken out) and puts back with it the lines taken out together |
| `v` | On the full screen, show or hide the difference "AI's text → the text changed" of a changed description or comment |
| `P` | The passkey screen (also from the "Unsent" section): `a` registers a key for approving in [asagao web](web.md), `x` removes one. With `[web_approval]` off it only says so |
| `n` | Filter by lane (below, "Filtering the approvals by lane") |

##### Filtering the approvals by lane

Agents can give the approvals they queue a lane ([Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval): `asagao mcp --lane <lane>`, `ASAGAO_LANE`). The second line of each approval in the list starts with its lane (`prj-a · mcp:claude · 12/16 22:31`), and the change's heading shows `Lane prj-a` too.

- A [TUI given a lane](#giving-a-tui-a-lane-and-handing-it-places-by-its-lane) (`asagao --lane prj-a`) shows the approvals of `!` filtered by its lane. The heading says how many are shown, of all, and how many are hidden: `Awaiting approval (2/5)    Unsent (3)    lane prj-a only · 3 more  n switches`. A TUI without a lane shows all of them.
- `n` opens a chooser: `All`, this TUI's lane, the other lanes (by name) and `no lane`, each with how many.
- Changing the filter takes off what you chose with `space` (no hidden approval is approved or discarded with them).
- The status line's `⏳ awaiting approval 5 (prj-a 2)` counts all of them whatever the filter, with this TUI's lane's beside.
- When an approval cannot be approved because one queued earlier must be decided first, its ID and lane are named, with "n shows all" when the filter hides it.
- `asagao open --approval <ID>` of an approval the filter hides changes the filter to its lane (`All` when it has none), and the bottom line says "The filter is now prj-b". `asagao open --approvals [--approvals-lane <lane>]` opens the list filtered by `--approvals-lane`, else by this TUI's lane (a TUI without a lane keeps its filter).
- A lane is what the agent says of itself, unchecked. The filter only changes what is shown, never what may be approved.

##### Changing and taking out

Before approving, you can change the values of an agent's changes, add fields and lines, or take out fields and lines you do not want (`e`, `x`). Both write only while the approval holds what was shown; when it changed while you looked, nothing is written and it is read again. After writing, it is read again and its fingerprint changes: look at it again, then approve with `a`.

```
 Changing [4] Update the task Fix the login bug   ✎ 2 fields changed
 ───────────────────────────────────────────────
 > Due          2026-12-24 → 2026-12-26 ✎
   Notes        (3 lines) Every time you log in…
   Completed    false
   Assignee     (none) → Hanako Sato +
 enter change   E all in the editor   d do not send   u put this field back   + add   s save   esc cancel
```

- What can be changed: the fields of a task's line (creating, updating, moving, changing the parent, projects, tags, followers, dependencies, custom fields), the text of a comment, and the fields of the lines of a project (description, owner, start and due dates, color), a brief (title, text), a status update (title, text, status), a section (name, position), a tag (name, color), a field option's name, a My Tasks section, a time entry (minutes, date) and GitHub (a field's value; a draft's or Issue's title, body and repository). `enter` changes a name, a date, a number or a short text on one line in place, a description or text in `$EDITOR`, and turns completed and the like. An assignee, a project, a section, a task, a tag, a type, an approval status, a custom type and its status, a field's option, a color, a status, a GitHub single select or iteration, and a repository are chosen from a list of what the cache has (colors and statuses are fixed lists; typing narrows it; the task list shows first the tasks this approval creates, as `[1] v1.0 (created by this approval)`). Minutes can be written as `1h30m` too. The marker at the end of a GitHub body (`<!-- asagao:send:… -->`) is not shown in the editor and is put back on saving (markers written in are dropped). GitHub lines cannot be changed once the gh login has changed. `E` writes the texts, dates and truth values all in the editor. `s` saves them all at once, `esc` leaves without saving. Dates take `tomorrow` or `+3d` too.
- `d` makes the field under the cursor not sent (only a field the line can go without). `u` puts what you are typing back as it was when the list opened, and for a field changed, added or not sent before, puts the AI's value back with `s` (a field a person added goes).
- `+` chooses a field the line may take (assignee, start date, …) or a change to the same task (add a tag, add a follower, add to a project, a custom field, …). A field added is shown with `+` and saved with `s`. A change added asks its values one by one and is added at once as the approval's last number (save the fields you are writing with `s` first). Only the tasks the approval changes or creates take them, and an approval holds 100 lines at most.
- When fields no longer go together (a created task's project changed, and its section or custom field is not the new project's, …), saving is refused and the fields to choose again say "choose again": choose them again, or make them not sent with `d`, and save. A person of another workspace, the task itself or a cycle as the parent, a task created outside the approval, and an option that cannot be used are refused.
- When the editor's file cannot be read (a field added or removed, not of its form, over 256 KiB), the file is kept and its place shown: open it again with `E` and fix it.
- A changed line shows `✎ changed` and the AI's value of each field changed (for a description or text, only "the difference from AI's …"; `v` shows it). A field not sent shows "✎ … is not sent (AI's value …)", a field added "+ … was added by you", and a line added has "+ added by you" in its heading. The top says who changed it and when, the fingerprint line says "(changed by the change)", and the list's line has `✎`.
- When taking out, it says apart the lines of the same group ("[4] of group v1") and the lines naming a task the line creates ("[2], which name it"). Changing and taking out are refused when something outside the approval is concerned (a local subtask, another approval's line, …), when a line may have reached Asana (`may have been sent`), or when a later change is stacked on the same field. The lines taken out are listed above the fingerprint as "Taken out".
- Lines taken out are put back with `u`, together with those taken out with them (the same group, those naming it), with their values and changes as they were. A line a person added goes when taken out (it cannot be put back).

- A batch's approval (an agent's `write_batch` or `batch run`) shows its reason first, in a frame headed by the writer's name ("Why approve these": the agent's words, not checked by asagao). Each line starts with `│`, invisible characters shown as `⟨U+…⟩`. The content below shows 3 lines of it; read the rest in the full screen (`enter`). The list's second line has the number of entries and, at 30 lines high or more, the reason's first line, faint.
- Each change has its number in the approval (`[n]`) and, when it has one, its group (`group v1`: when the user takes one line out, the group's other lines go out too). A batch stopped on the way (failed or held) shows `sent 2/5` in the list and the full screen, `sent` on the lines sent, and `may have been sent` on those stopped while sent.
- A batch that failed to be built (`build failed`, never approved) can only be discarded. When discarding it with `d` would also remove what is not the approval's (a local subtask, another approval's line, ...), those are named first and `y` confirms.
- Everything it holds is shown in full, never cut. Control characters, characters that change the direction of text and invisible ones are shown as their code, such as `⟨U+202E⟩`. Links show where they go; mentions, assignees and workspaces show their cached name and gid.
- While an approval queued earlier on the same field is not decided (awaiting, held or failed), a later one cannot be approved (the ID to decide first is shown). Discarding the earlier one makes the later one's value before again from Asana's.
- When you edit a field awaiting approval yourself, the input starts from Asana's value now (not the AI's). So do the "Now" and "After" of an append to a text field (`+`).
- A task awaiting approval is not counted as `pending` (not sent yet) in `--json` and MCP; it has `awaiting_approval: true`.
- When you register a passkey (`P` then `a`), the registration page opens in the browser. When the TUI asks whether the system's Touch ID (fingerprint) dialog appeared and you touched it, press `y` only if so. While registering, turn off browser automation extensions and remote debugging ([asagao web](web.md#register-tui)).

### Inbox

The second item in the project list. Shows Asana's notifications (comments, assignments, mentions and so on), newest first, by date. When the cursor is on one, the detail pane shows its task.

| Mark | Meaning |
|---|---|
| `●` | Unread |
| `↑` | A read or unread change not sent yet |

Each notification takes two lines: who did what (bold when unread) with the time on the right, and under it, dim, its task and the head of the comment (one without a task, such as a reminder, has its text on the first line). In the one-line form (`'`), one line each as before.

| Key | Action |
|---|---|
| `enter` | Open the task and mark the notification read (a project's notification goes to that project) |
| `R` | Toggle read / unread |
| `space Y` | Mark all read |
| `(` / `)` | Move by date heading |

- On every sync, the latest 100 notifications (per workspace) are saved, so they can be read offline too.
- Read and unread changes are sent as changes not sent yet like other changes (changes in the same direction are sent together, 50 at a time).

> [!NOTE]
> When Asana does not accept read changes (the login lacks `notifications:write`), the change is put back, a message is shown at the top of the list, and opening a notification no longer marks it read (marking it read yourself with `R` and so on tries sending again). Logging in again, or a sent change being accepted, brings it back to normal.

### Recent changes

When notifications cannot be fetched (the login lacks the notification permission `notifications:read`, the plan does not have it, and so on), the tasks changed in the last 7 days are shown instead of the inbox, with the reason and what to do at the top of the list.

> [!TIP]
> If `auth.scopes` is not set in `config.toml` (Full permissions), logging in again with `asagao auth login` turns it into the inbox from the next sync.

### Local projects

![The local project of work notes. The title is "⌂ Work notes — not sent to Asana (4)". The subtasks of a task AI created are open, with when AI changed them (AI·45m / AI·2m) on the right, and "API migration plan → Mobile app v2 (sending)" dimmed. The top of the detail is "⌂ Local only — not sent to Asana", with who created it and who changed it last](../images/en/tui-local.png)

Opened by choosing it in the "⌂ Local" part of the sidebar. These are [local-only tasks](local.md), never sent to Asana.

- Adding tasks (`a` / `S`), completing (`x`), editing (`e`), due dates (`space d`), moving sections (`m`; local sections only), comments (`c` / `C`), changing the parent (`space p`; local tasks only), deleting (`space Z`), switching the view (`v`), bulk actions, section actions (`E`, `space n`, `space K` / `J`, `space H`) and archiving the project (`space X`; offline too) work as in Asana projects.
- Grouping (`|`) is by section only (local tasks have no assignees or custom fields). Local tasks placed in an Asana project can have local values for that project's fields ([Custom field values](local.md#custom-field-values)). They can be changed on the field rows of the detail, with `space $`, and in board columns, and are not sent to Asana.
- Descriptions and comments are kept as Markdown, and drawn as Markdown in the detail. With `enter`, comments you wrote in the TUI can be rewritten or deleted, and those of other writers (AI, the CLI) only deleted ([the rule](local.md#who-can-edit-and-delete-local-comments); deleted comments can be restored from "[local activity](#local-activity)"). When a rewrite or comment cannot be saved because, for example, AI deleted the task meanwhile, what you wrote is kept in a file and its location is shown.
- The editor (`e`) does not show the assignee line.
- A local task can be a [milestone](local.md#milestones) too. Its name starts with a gold `◆`. Put `type:milestone` at the end in quick add to create one, or press `enter` on "Type" in the details to change it later. The chooser has "Task" and "Milestone" only, and the line below says "A local task can be a task or a milestone only". Trying to make a task with a start date a milestone is refused and changes nothing (remove the start date first).
- `~` sends it to Asana ([Confirming send, copy and move](#confirming-send-copy-and-move)).
- The Asana tasks [listed in it by reference](local.md#listing-asana-tasks-by-reference) follow the local tasks of each section, marked `⇢`. The calendar and the timeline show them by their Asana due dates. `f`'s "where" shows the local tasks only or the references only (kept apart from the Asana projects' where).
- On a reference's row, `m` and the board's `H` / `L` only move its section (nothing is sent to Asana). `space Z` asks "Take "X" off this project? The Asana task does not change." and takes it off. Completing, the due date and the other edits go to the Asana task. With marked rows of both kinds, `m` moves the local tasks, changes the references' section, and tells that the Asana subtasks opened under them were left out.
- On an Asana subtask opened under a reference, `m` and `H` / `L` refuse ("An Asana subtask cannot be moved here"); `space Z` is Asana's delete, asked with "It is deleted in Asana".
- On a reference `(not found in Asana)`, only taking it off (`space Z`), moving its section (`m`) and `enter` (fetching it again, online) work; the other keys say "The Asana task is not found".
- Actions that cannot be used locally (assignee, tags, followers, likes, other projects, fields, duplicate, attach, time tracking, status updates, members, overview, templates, filtering by tag or field, and so on) are not shown in the menu, the help or the bottom line. Only when you press a direct key (such as `@`) is "Not available for a local task. Send it to Asana with ~ first" shown. The detail does not show the assignee, tags, followers, custom fields, attachments or dependencies. Local tasks placed in an Asana project are different: fields and filtering by field can be used, and the detail shows custom fields too.
- When the marked tasks mix local and Asana tasks, actions apply only to those they can. `@` (assignee) applies only to Asana tasks and shows "2 local tasks skipped". `space $` (edit fields) applies to local tasks placed in an Asana project as local values, and the confirmation says "(Asana: 3, sent; local: 2, not sent)" (tasks of local projects are skipped).
- `enter` on a task being sent (`⇡`; also shown on board cards) opens the Asana task it is being sent to. `x`, `e`, the board's `H` / `L` and so on are refused, as it is being sent to Asana. Once sent, it leaves the list. If its detail is open when sending finishes, it switches to the Asana task it was sent to.
- On board cards, a task in "checking Asana" has `checking` after its name.
- When AI or the CLI changes local data, the sidebar, list and detail are read again within 2 seconds, and the bottom line shows "AI changed 3 local tasks" for 5 seconds (for changes by a sync, "The sync changed 1 local task"; when projects or sections changed too, "N local items"). The TUI's own changes are not counted. When AI deletes the task whose detail is open, "This task is no longer here: another screen or an AI deleted it …" is shown.
- If AI changed the same task while you were writing in the editor (`e`), your content is saved, AI's content is kept in `backups/desk-overwritten.jsonl`, and "Overwrote the AI's change (kept in backups)" is shown.

### Local activity

![Local activity. When, who (AI claude, You, System), what (changed, completed, commented, added, deleted, sending, returned, created), the task and the project are listed, newest first](../images/en/tui-local-activity.png)

Opened with "⌂ Local activity" in the sidebar. Lists changes to local data, newest first (up to the newest 500). So that the columns line up, each stays one line (a bar and a background only), with no blank lines between them.

| Column | What is in it |
|---|---|
| When | `15:02` for today, `yesterday 15:02` for yesterday, with the date before that |
| Who | `You` (the TUI), `CLI`, `AI claude` (the MCP client's name shortened; AI is blue), `AI CLI` (the CLI run by an agent), `System` (sync and so on) |
| What | Add, change, complete, delete, comment, send, sent, copy, move, restore (with the reason) and so on |
| Which and where | The task's name and the local project (left out at narrow widths). Things attached to an Asana task show as `Asana: Buy a sofa`; a message in a thread as `commented`, the task's name and `Asana` |

| Key | Action |
|---|---|
| `enter` | Go to that task or project (for a sent task, the Asana task it was sent to). **On a delete row (with `(enter restores)` after the name, and "enter restore" on the bottom line), restores what was deleted** (after asking "Put back "Research notes" and 2 subtasks?", it goes back with the same gid to the original project, or to the work notes project if that is gone. The count is what that row deleted). On a comment delete row, restores the comment to its task |

- In this list, task actions (`x`, `a`, `~` and so on) are not shown.
- Trying to restore something already restored shows "It was put back already (it is here)".
- Opening it clears the unread number in the sidebar (just passing the cursor over it counts as opening).

### The local screen

Selecting an Asana task and pressing `;` (`space ;`) opens the local subtasks and thread attached to that task on one screen. Nothing is sent to Asana. No one is notified.

| From the top | What is in it |
|---|---|
| Title | `⌂ Local on Buy a sofa — not sent to Asana`. For a task not in the cache, `(not found)` after the name |
| Local subtasks `1/2` | Completed / all. On the right, who changed them last and when |
| Thread `5 posts` | Oldest first. Each message has a line with who wrote it and when, and the text (each line starting with `│`; long messages show up to 20 lines, then "... more (enter: all of it)"). When opened, the bottom (newest) message is selected |

| Key | Action |
|---|---|
| `j` / `k`, `g` / `G` | Choose a row / go to the top or bottom |
| `enter` | Show the chosen message in full / back to 20 lines |
| `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u` | Scroll a page / half a page forward or back inside a message longer than the screen |
| `a` | Add a local subtask |
| `c` / `C` | Write a message (one line / editor) |
| `x` | Complete / mark incomplete the chosen subtask |
| `e` | Fix the chosen subtask in the editor. Of messages, only those you (the TUI) wrote can be fixed (for other writers' messages, "Cannot edit what another writer (AI claude) said: write it as a new comment") |
| `m` | Move the chosen subtask to a local project (with its subtasks) |
| `~` | Send the chosen message to that Asana task as your comment (with a confirmation; [below](#sending-a-message-in-a-thread-to-asana)) |
| `space Z` | Delete the chosen subtask or message (with a confirmation; it can be restored from "⌂ Local activity"). Anyone's messages can be deleted |
| `esc` / `q` / `;` | Close |

- When AI or another process writes, it is read again within 2 seconds. If the bottom is selected, it moves to the new message.
- A sent message stays, and `→ Sent to Asana 15:06 (You)` is shown to the right of its line with who wrote it and when. While being sent, `⇡ Sending to Asana`; when it is unknown whether it arrived, `Checking whether Asana got it` (on the next sync, Asana is checked and matched); when Asana refused, `Could not send (it can be sent again)`. Sent messages cannot be fixed (fix the Asana comment). They can be deleted; the Asana comment stays.
- Choosing a subtask and pressing `~` sends it as a subtask of the Asana task it is attached to (with the tree below it; with a confirmation; [Confirming send, copy and move](#confirming-send-copy-and-move)).
- Field values that the place moved to with `m` does not have are kept in "Fields it no longer has", and the bottom line says so.

#### Sending a message in a thread to Asana

Choosing a message and pressing `~` shows a confirmation.

```
Send it as an Asana comment?
  To: Buy a sofa (Moving house)
  By: AI claude   Sent as your comment: the members are notified.
  │ Found the cause. I will fix it today
  > Cancel
    Send
    Edit, then send
```

- The default is "Cancel". Up to 8 lines of the text are shown, and the rest as "(3 more lines left out: the thread's screen shows it all)".
- "Edit, then send" opens the editor, **adds the saved text to the thread as your new message**, then shows the same confirmation again (AI's message itself is not rewritten).
- Anyone's message can be sent. No signature is added, and it is not counted (because you check it and send it). Once sent, the bottom line shows "Sending to Asana: …" (offline, "Sent to Asana at the next sync: …").
- When the Asana task it is attached to is not in the cache, it is refused with "the Asana task is not found, so this cannot be sent".
- When AI sent it itself (MCP's `send_comment_to_asana`), the bottom line shows "AI claude sent an Asana comment on "Buy a sofa"" for 5 seconds, and a `sent (AI alone)` row stays in "⌂ Local activity".
- When the task it is attached to is not in the cache, reading, fixing, moving and deleting work, but adding new things does not.

### Copying

Select a task and press `y` (`space :`) to open a menu of what to copy. It acts on the same task as `o`: the detail's task while the detail has the focus. In the sidebar on a project, it copies the project.

```
╭─ Copy: Send the estimate ─────────────────────────────────────╮
│ › u  URL            https://app.asana.com/0/120998…/12105…    │
│   m  Markdown link  [Send the estimate](https://app.asana.co… │
│   g  gid            1210512345678901                          │
╰───────────────────────────────────────────────────────────────╯
```

- `u` / `m` / `g` copy that row at once. `enter` and `y` copy the cursor's row, so `y` `y` copies the URL. `esc` cancels.
- The Markdown link is `[name](URL)`. Line breaks in the name become spaces, and `[` `]` `<` `>` `` ` `` `*` `_` `|` `!` `&` `\` get a `\` before them (so that they do not become a link or emphasis where it is pasted). A name over 200 characters is cut.
- A local task or project has no URL, so only its gid (`desk:…`) can be copied. A GitHub Issue or PR gives its URL; a draft item only its gid.
- A URL is used only when it starts with `https://app.asana.com/` (`https://github.com/` for GitHub's). Nor is one holding spaces, parentheses or characters such as `;` `$` `!` `*` `'` (so that it does not split a command in a shell it is pasted into). Otherwise the row says "The URL is not well formed" and cannot be chosen.
- What is copied goes both to the terminal (OSC 52) and to the OS's command: `pbcopy` on macOS, one of `wl-copy`, `xclip` or `xsel` on Linux (it has to be installed). With none of them, or on the far side of SSH, it goes to the terminal only (a terminal that ignores OSC 52 does not take it).
- Whether asagao runs on the far side of SSH is told by `SSH_CONNECTION` and `SSH_TTY` when it starts. In a tmux or screen started on the machine itself and reattached to later over SSH, they are not there, so what is copied goes to the clipboard of that machine (the one tmux or screen runs on) too (and so when `sudo` dropped the SSH variables).
- Inside tmux, OSC 52 needs `set -g set-clipboard on` in tmux's settings.
- The action's name for `[keys]` is `copy_link`. If you have already bound `y` to another action in `[keys]`, that one wins.

### Asking an agent

Selecting a task and pressing `space .` opens an input for a question on the bottom line. With a project (a local one too) chosen in the sidebar, `space .` asks about that project. The question and the content of the scope are handed together to the agent in the `[agent]` setting (settings and limits are in [Using asagao from AI agents](agents.md#ask-an-agent-about-a-task-agent)). Without `[agent]`, "No [agent] is set: see docs/agents.md" is shown. Not shown for GitHub Items and Projects.

`tab` on the input switches the scope handed over (task → tree → project → task).

| Scope | What is handed over |
|---|---|
| task | The task's details, comments, subtasks and parent |
| tree | The task and every subtask under it (at most 500) |
| project | The task's first project (for a local task, the project it is placed in): its tasks directly in it and the local tasks placed in it (at most 1,000). Skipped for a task with no project |

```
Ask the agent [tree ▸ Choosing a supplier (14 subtasks)]: what is likely to be late?█
                                    tab: scope / Enter: send / Esc: cancel (claude)
```

- The counts are counted from the cache. Above the limit, it says `(up to 500)` and so on.
- Opened from a project in the sidebar, the scope stays the project (`tab` does not switch it).
- What is asked about and the scope are fixed when the question is sent, and stay for the conversation. Even if a sync reorders the list, or another task is selected, while waiting, the conversation's heading and where `d` puts an answer do not change.
- If the details are being fetched, it asks once they are fetched (with the comments in the text). When Asana cannot be reached, it asks with the text saying it is the cache's content.

The waiting screen (keys other than Esc have no effect):

```
┌ Asking the agent ─────────────────────────────┐
│ tree: Choosing a supplier                       │
│ "What is likely to be late?"                    │
│ ⠋ waiting… 12s (limit 5m)                       │
│ Esc stop                                        │
└─────────────────────────────────────────────────┘
```

- `Esc` stops the command and goes back to the previous screen (asking on, to the conversation screen). If you close the TUI while waiting, it stops the command and waits up to 5 seconds for it to stop before exiting.
- When the command of the previous question has not fully stopped yet, a new question is refused with "The previous question's command is stopping. Ask again in a moment" (only one runs at a time).

#### The conversation screen

When the answer comes back, the conversation screen is shown. A turn whose answer came back is kept locally on this computer as a conversation (not sent to Asana; 30 days, at most 200; [Using asagao from AI agents](agents.md)). Older turns are folded, and the current one is shown open.

```
┌ Conversation with the agent — tree: Choosing a supplier (turn 2) ──────┐
│ ▸ Turn 1 "What should be decided?" (answer 1.2 KB)                      │
│ ▾ Turn 2 "What is likely to be late?" claude · 34s                      │
│                                                                         │
│   The most likely to be late is "Collect quotes". Company A is off …    │
│                                                                         │
│   * An agent's answer: check it before using it                         │
│   3 proposals — p: pick and make them locally                           │
└─────────────────────────────────────────────────────────────────────────┘
 j/k move  ctrl+d/u scroll  [ ] prev/next turn  p proposals  d put on local notes  a ask on  n new chat  l chats  esc close
```

| Key | Action |
|---|---|
| `j` / `k`, `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u`, `g` | Move |
| `[` / `]` | Open the previous / next turn (the turn open is what `p` and `d` act on) |
| `p` | Pick the proposals of the open turn's answer and make them locally ([Picking proposals](#picking-proposals)). With neither proposals nor a list: "This answer has no proposals" |
| `d` | Put the open turn's answer in that task's local thread as your (`tui`) message (a draft; not sent to Asana). Not shown for the project scope |
| `a` | Ask on. The input reads `Ask on (turn 3) [tree ▸ Choosing a supplier]:`, and `tab` does not work. The questions and answers of the turns so far are handed to the agent |
| `n` | Start a new conversation about the same thing (the input; `tab` works) |
| `l` | [The list of conversations](#the-list-of-conversations) about this one |
| `esc` / `q` | Close (the conversation is kept, so it can be opened again from the list) |

- While the waiting screen or the conversation screen is open, the bottom line shows the keys that work there.
- The answer is shown as Markdown like comments, with "* An agent's answer: check it before using it" at the end. Terminal control characters are removed.
- A conversation holds at most 30 turns. After the 30th, `a` is not shown, and "A conversation holds at most 30 turns. Press n for a new one" is.
- A turn that could not be asked (timeout, the command failed, stopped) shows the reason (and the end of standard error) in its place instead of the answer. It is not kept, and `d` is not shown. `a` asks again (that turn is not handed to the next question).
- When the answer could not be kept, the turn says "This turn could not be kept in the conversation" (the next question does not get it). When the conversation was deleted or filled elsewhere (while waiting, or before `a`), the turn is kept in a new conversation, and it says so.
- The heading's name of what was asked about is the one in the cache now (else the one kept).
- Putting it with `d` shows "Put on the local notes (not sent to Asana)" and closes the conversation screen. For an Asana task, it opens [the local screen](#the-local-screen); for a local task, it shows in the detail's thread. Sending to Asana is only the usual action of choosing a message in the local thread and sending it ([with a confirmation](#sending-a-message-in-a-thread-to-asana)).
- When it cannot be put (the task was deleted and so on), the reason is shown without closing the conversation screen (the answer is not lost).
- One message in a local thread is up to 65,000 characters. Answers longer than that, and answers cut on the agent's side (64 KiB), are confirmed with "The answer was cut. Put it? (y/n)" before being put.

#### Picking proposals

`p` on the conversation screen picks the proposals in the open turn's answer (the `asagao-proposals` block the agent is asked for; without one, the outermost list items) and makes them as local subtasks and notes (messages of local threads). Nothing is sent to Asana ([Local-only tasks](local.md#making-them-from-the-proposals-of-a-conversation-with-the-agent)). The conversation screen says "3 proposals — p: pick and make them locally".

```
┌ Pick proposals — from turn 2's answer (3) ──────────────────────────────┐
│ [ ] 1 subtask  Ask company B for a quote                                 │
│                → Choosing a supplier                                     │
│ [x] 2 note     Company A is off until the new year.           made       │
│                → local notes of Choosing a supplier                      │
│  ✗  3 subtask  A task of another project…                                │
│                where it goes is not in the conversation's material       │
│                                                                          │
│ ── Proposal 1 ────────────────────────────────────────────────────────── │
│ By 12/20                                                                 │
│ … 0 more characters                                                      │
└──────────────────────────────────────────────────────────────────────────┘
 j/k move  space choose  A all  e rename  v full  enter make  esc back
```

| Key | Action |
|---|---|
| `j` / `k` | Move. The part below shows the head of the notes or text of the line under the cursor (up to 6 lines, and how many characters are left) |
| `space` | Pick or unpick. A proposal marked `✗` (where it goes is not in the conversation's material, or it is being made now) cannot be picked |
| `A` | Pick every proposal that can be picked (unpick them all when they all are) |
| `e` | Rename the line under the cursor (a note: its first line). The notes and text are edited on the local screens once made |
| `v` | The line under the cursor in full (Markdown; `j` / `k` move, `esc` goes back) |
| `enter` | Make those picked. It asks "Make 1 subtask and 1 note locally? Nothing is sent to Asana. (y/n)" first |
| `esc` / `q` | Back to the conversation screen |

- Nothing is picked when it opens.
- A proposal made before is marked `made`. Making it again, the question adds "1 was made already: it is made again."
- `y` makes them, says "Made 2 (desk:…, desk:…)" with the gids made, and goes back to the conversation screen (with "Could not make 1: proposal 3: <reason>" for any that could not be made). What was made shows on the local screens and in the detail at once. It is written as `tui`.
- Proposals taken from the list are headed "Pick proposals — from the list in turn 2's answer", and they are all subtasks.
- The proposals of a turn that could not be kept cannot be made.

#### The list of conversations

Opened with `l` on the conversation screen (that one's conversations; `tab` for all) or `space ,` (all; anywhere).

```
┌ Conversations with the agent (this one: 3 / all: 18) ───────────────────┐
│ 12-15 10:24  tree      Choosing a supplier       4 turns  What is likel… │
│ 12-14 18:02  task      Choosing a supplier       1 turn   What should b… │
│ 12-12 09:40  project   Website redesign          7 turns  What is missi… │
│                                                                          │
│ A conversation not used for 30 days goes (kept locally on this computer) │
└──────────────────────────────────────────────────────────────────────────┘
 j/k move  enter open  x delete  tab this one/all  esc close
```

- Newest first. Each line is the time of the last turn, the scope, the name of what was asked about, the number of turns and the head of the last question. The chosen line is shown by a thick bar and a background, as in the list.
- `enter` opens it on the conversation screen (with its last turn open). `a` there goes on with it.
- `x` asks "Delete this conversation (4 turns)? (y/n)" first. Deleted, it cannot be brought back (unlike local tasks, it is not shown in "⌂ Local activity").
- A conversation 30 days old goes when a turn is next added, not when the list is opened.

### Progress and place not found

"⌂ Progress" in the sidebar lists the Asana tasks with local subtasks or a thread attached, most recently changed first.

```
⌂ Progress — Asana tasks with local subtasks or a thread (2)
┃ #123 Login crashes                                        ■■□□ 2/4
┃ Website redesign · AI claude 2m · │ Added 3 tests.

│ #124 Lazy-load images                                     thread 3
│ Website redesign · AI gemini 1h
```

- Two lines each: the task's name and, on the right, the progress of local subtasks (`■□`; with no subtasks, the number of messages); under it, dim, where it is (the project), who wrote last and when, and the start of the newest message in the thread. In the one-line form (`'`), one row as before, with the message's start on the line below.
- The default filter is "open" (completed tasks are hidden). `f` changes it.
- `enter` opens [the local screen](#the-local-screen). `space Z` removes the local subtasks and messages attached to that task together (with a confirmation; they can be restored together from the one row (`deleted all`) in "⌂ Local activity").

"⌂ Not found" appears only when the Asana task things are attached to is not in the cache (deleted in Asana, permission lost, another account, a reset). They are listed by the last name seen with `(not found)`, and the actions are the same as "⌂ Progress".

### Awaiting reply

"⌂ Awaiting reply" in the sidebar lists the tasks where AI asked something in a local conversation (a local task's conversation, or the thread attached to an Asana task) and you have not replied yet, AI's last comment newest first (the rule is in [Local-only tasks](local.md#awaiting-reply)).

```
⌂ Awaiting reply (2)
┃ API migration plan                                         Reply
┃ AI claude 2m · ⌂ Work notes · │ Shall we split the migration in 2 steps? Or at once…

│ #124 Lazy-load images                                      Reply
│ AI claude 1h · Website redesign ⌂ thread · │ May the threshold be 200px?
```

- Two lines each: the task's name and the chip `Reply`; under it, dim, who asked and when, where it is (the local project, or the Asana project and `⌂ thread`) and the first line of the question. In the one-line form (`'`), one row starting with `?` as before, with the question on the line below.
- `enter` opens a local task's detail, or [the local screen](#the-local-screen) of an Asana task. This list offers no task actions (`x`, `e` and so on): act where it opens.
- Replying, completing the task or deleting AI's comment takes it off the list within 2 seconds (an Asana task completed in Asana or elsewhere: after the next sync). Opening it does not.
- In a local task's detail, the conversation's heading says "? Awaiting reply — c to reply" on its right. In an Asana task's detail, "? Awaiting reply — ; to reply" is under the heading of "⌂ Local thread", and on the `;` screen "? Awaiting reply — c to reply" is on the right of the thread's heading.
- With none: "Nothing awaits your reply".

### Agents waiting

"⌂ Agents waiting" in the sidebar lists the local tasks assigned to you that an incomplete AI task (assigned to `agent`) waits on, the most waited on first ([Assignee and prerequisites](local.md#assignee-and-prerequisites)). The tasks an agent asked you to check show here.

```
⌂ Agents waiting (1)
┃ ☐ Check the spec                                   @me←AI ⧗AI 2
    ⧗ Fix the API, Add tests
```

- Under each row, up to 2 names of the AI tasks waiting, dim ("+1 more" for more).
- The rows take the usual list actions (`x` completes, `enter` opens the detail). Once completed, it leaves the list within 2 seconds, and the waiting agent notices with `complete_task` in `watch --jsonl`.
- A local task's assignee is changed with `@` (me / AI / not set; not sent to Asana).
- With none: "No agent waits on your tasks".

### GitHub Projects

Opened by choosing it in the "◇ GitHub" part at the end of the sidebar. These are the [GitHub Projects (v2)](github.md#projects) written in `[github] projects` of `config.toml`; asagao can change only Item fields (Status, Iteration, dates, numbers, text). When no Project is written, or GitHub is not in use, the whole part is not shown.

```
 ◇ amasok/1 asagao · by Status (4)
 ▾ ● Todo
 ☐ asagao#142 Read GitHub Projects  @amasok @bob  enhancement · Iteration 3
 ☐ draft Write the design
 ▾ ● In Progress
 ☐ PR asagao#131 Add a timeout to the payment API  @amasok [PR In review]
 ▾ Not set
 ☐ web#8 Write the README
 2 items you cannot see (see them on GitHub)
```

- A row is: the kind (`PR ` for PRs, `draft ` for drafts, nothing for Issues), `<repository>#<number>`, the title, assignees, labels, Iteration and due date. PR Items also show the `[PR …]` mark when asagao has fetched the PR. Closed and merged Items are treated as completed (`☑`), and follow the current filter (`f`).
- By default they are grouped by the single-select field named `Status` (if none, the first single-select field; if none, not grouped). `|` chooses another single-select field, an Iteration, or "No grouping" (remembered per Project). The headings' colors are the options' colors, and Iterations are in order of their start dates.
- `v` switches only between list and board (for the timeline and calendar, "A GitHub Project has only the list and the board").
- The detail shows the fields (in the Project's order), the body, the newest 30 comments, and the PRs that close the Issue, as plain text. When opened, if they were fetched more than 5 minutes ago, they are fetched from GitHub again.
- `o` opens GitHub in the browser.
- **Fields can be changed** (when you have the right to change the Project; [Writing](github.md#writing-changing-fields)). A changed value shows in the list and detail at once, and is sent to GitHub in the background. The bottom line shows "Set Status to Done (sending to GitHub)", then that it was sent, or offline "(sent to GitHub at the next sync)". Fields not sent yet have `↑`.
  - In the detail, move to a field's row (`—` for those without a value) with `j` / `k`, and change it with `enter`. Single select and Iteration are chosen from a list (`current` on the current value, and "Clear the value" last; for Iterations, the current and next first, and finished ones at the end); dates, numbers and text use an input on the bottom line (empty clears it).
  - When grouped by a single-select or Iteration field, moving a card to the next column with the board's `H` / `L` changes it to that value (moving it to the "Not set" column clears it). In the list, `m` chooses the value from a list.
  - `space $` (edit fields) chooses a field, then a value. When applying it to Items marked with `V`, `*` and so on, it asks "Set Status of 2 items to Done. Sends 2 changes to GitHub (about 1 s) (y/n)". Marked Items must be in one Project, up to 50.
- The title, state, assignees, labels, body and comments cannot be changed. Other writing actions (`x`, `e`, `c`, `a`, `@`, `~` and so on), filtering by tag or field, and `m` and `H` / `L` when not grouped are not shown in the menu, the help or the bottom line. When pressed, "GitHub's things are read only (o opens them in the browser)" is shown, and nothing changes.
- Without the right to change the Project (GitHub answered `viewerCanUpdate` as false), the detail's heading becomes "— read only (no right to change it; o opens GitHub)", and neither fields nor marks can be changed.
- Projects that could not be fetched (`not found`, `SSO needed`, `no access`) show the reason and what to do instead of the list ([When Projects cannot be fetched](github.md#when-projects-cannot-be-fetched)).
- Items show in `/` search too (with `◇ amasok/1` after the name). `enter` opens the detail.

### Confirming send, copy and move

![The send confirmation. The title is "Send it to Asana?". It shows "Steps to fix #123" → Hiring 2027, that 3 subtasks are sent too and 1 comment stays local, and that once sent it is visible to Asana members and leaves local; the choices are Cancel, Send, and Send it with its 1 comment](../images/en/tui-send.png)

`~` (`space ^`) is one of the following, depending on what is selected. Every confirmation starts on "Cancel".

| What is selected | Flow | Choices in the confirmation |
|---|---|---|
| A local task | The destination (★ My Tasks or an Asana project) → the section (when there are 2 or more) → "Send it to Asana?" | Cancel / Send / Send it with its N comments |
| A local task (placed in an Asana project, or attached to an Asana task) | "Send it to Asana?" without asking for the destination (to where it was placed, with its subtasks) | Cancel / Send / Send it with its N comments / Send the values too (put the subtasks in "X" too) |
| A local task (destination: a GitHub Project) | The form (a draft, or an Issue in a repository of the `repos` setting; only when there is `repos`) → Status (when the Project has Status) → "Send it to GitHub?" | Cancel / Send |
| A local project (sidebar) | The team (when there are 2 or more) → "Send it to Asana?" (online only) | Cancel / Send / Send it with its N comments / Put the references in too (a switch; when Asana tasks are listed in it) |
| An Asana task | Fetch it from Asana again (when online) → "Copy it here?" | Cancel / Copy it here (keep it in Asana) / Move it here (delete it from Asana) / ⌂ List in a local project |
| A reference's row in a local project | "Copy it here?" (no move) | Cancel / Copy it here / ⌂ List in a local project / ⇢ Take it off this project |

- The send confirmation shows the destination, the number of subtasks sent along (for a project, the number of tasks), the number of comments that stay local, and "Once sent, the Asana members see it, and it leaves here." "Send it with its N comments" can be chosen only when there are comments.
- If the task is a milestone, "◆ It is sent as a milestone." is shown; if some subtasks are milestones, "Its 3 subtasks are sent too (milestones: 1)." The type is kept in Asana.
- Local custom field values that are not sent (the destination does not have them, the options cannot be used and so on) are shown under "Local values not sent (kept in the notes)", and subtasks' values as "The local values of N subtasks are not sent but kept in their notes." Choosing "Send the values too (put the subtasks in "X" too)" adds the subtasks to that project too and sends the values.
- When the terminal is not tall enough, the confirmation's explanation is cut with "…", and the choices are kept.
- When some tasks of a local project could not be sent, `~` again continues from where it stopped (if you changed the key, the message names that key).
- The copy confirmation shows what cannot be copied (attachments, assignee, tags, custom fields). It is copied to "⌂ Work notes" (to copy to another project, the CLI's `task copy-local --project`).
- "Move it here (delete it from Asana)" is shown only when the task could be fetched again online (so as not to delete in Asana subtasks the cache lacks). For a task that is also in other projects, it adds that it disappears from those too. Before it is sent, the deletion can be undone with `!`.
- Pressing `~` on a task in "checking Asana" shows that it cannot be sent until the check is done, and why.
- "⌂ List in a local project" opens the chooser of the local project (those not sent; archived ones last; `✓` on those it is listed in), then of its section when it has 2 or more, and says "⇢ Listed "X" in desk / This week (not sent to Asana)". With Asana tasks marked, it lists them together. Choosing a project it is listed in moves it to the section ([listing by reference](local.md#listing-asana-tasks-by-reference)).
- In a local project, `~` on an Asana task (a reference, or a subtask opened under one) does not offer "Move it here".
- The confirmation of sending a local project shows how many Asana tasks are listed in it, and whether they go in the new project (by default they are taken off). Choosing "Put the references in too" switches it. The delete confirmation shows how many references are taken off, and restoring says how many could not be put back over the limits.
- When GitHub Projects are synced, the list of destinations has the headings "Asana" and "◇ GitHub", and the Projects are listed under "◇ GitHub" as `◇ owner/number name`. Projects you have no right to change show "no permission to change it" and cannot be chosen ([GitHub's "Sending local-only tasks"](github.md#sending-local-only-tasks)).

```
 Send "Steps to fix #123" to
   ★ My Tasks
   Asana
     Payments team
   ◇ GitHub
     ◇ amasok/1 asagao
     ◇ my-org/5 Q4 plan          no permission to change it
```

- The send-to-GitHub confirmation shows the destination, the form, Status and due date, the number of subtasks turned into the body's checklist, the number of comments not sent, and "Once sent, whoever can see this Project sees it." Offline, it adds "(Offline: the next sync sends it to GitHub)".
- As soon as it is sent, the local row becomes `⇡ … → ◇ owner/number`, and a temporary Item with `⇡` shows in the Project's list and board. Once sent, it leaves local. While it is being sent, the local task cannot be changed.
- A task that came back without knowing the result of sending shows "may be on GitHub". Sending it again to the same Project as before searches GitHub before sending.
- Deleting a local task or project (`space Z`) shows "Delete it?", what will be removed (""Work notes" and 12 tasks"), and "It is not in Asana. What is deleted can be put back from "⌂ Local activity"". It cannot be deleted when it includes tasks being sent.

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

When adding a task (`a`, subtasks `S`), you can write the assignee, due date, tags and type at the end of the name. In the CLI, they are read with `asagao task create --quick "<name> @assignee due #tag type:type"`.

```
Buy milk @hanako tomorrow #groceries
```

(Buy milk, assigned to hanako, due tomorrow, tag groceries.)

| How to write it | Meaning | Example |
|---|---|---|
| `@name` | The assignee. `@me` is you | `@hanako`, `@me` |
| Due date | A relative or absolute date | `today`, `tomorrow`, `+3d`, `-1d`, `2026-12-01`, `due:tomorrow` (the Japanese words `今日` (today), `明日` (tomorrow), `明後日` (the day after tomorrow) and `昨日` (yesterday) are read too) |
| `#name` | An existing tag (new tags are not created). Any number | `#groceries` |
| `type:type` | The task type: `task`, `milestone` or `approval` (the Japanese names `マイルストーン` and `承認` are read too), or the name of a [custom type](features.md#custom-types) of the project you are looking at (one without spaces) | `type:milestone`, `type:Bug` |

- `@name` matches a person whose name (the whole name without spaces, or one space-separated word) or the part of their email before `@` matches (with 2 or more characters, a match at the start too). When it does not narrow down to one person, it is not read.
- It is read from the end, and stops at any other word. Words in the middle of the name, as in "tomorrow's meeting notes" or "#12 follow-up", are not read.
- When something cannot be read (no match, several matches and so on), it stops there, leaves it in the name, and shows the reason on the status line (in the CLI, in the output).
- Full-width `＠` and `＃` are read the same. Writing `\@` or `\#` puts the symbol into the name as it is.
- A `type:` whose value cannot be read, or a second one (the one nearer the end is used), stops the reading there and stays in the name; the status line lists the values that can be used. Outside a project (My Tasks, subtasks with `S`), the names of custom types are not read, only the three task types. The type read is shown on the status line, as "type: Milestone". In the CLI, `type:` and `--type` cannot be used together.
- `due:tomorrow` in the middle of the name is not read (write it at the end; the status line says it was not read).
- Online, Asana is asked by name only when the cache has no matching person or tag ([Finding tasks the cache lacks](sync.md#finding-tasks-the-cache-lacks)).
- In [local projects](#local-projects), only the due date and the type are read. Local tasks cannot have assignees or tags, so `@name` and `#name` are left as part of the name, and "a local task has no assignee or tags, so they were kept in its name" is shown. A local task is a task or a milestone only, so `type:milestone` (`type:task`) is read, while `type:approval` and custom type names are left in the name, and "a local task can be a task or a milestone only, so type: was kept in its name" is shown.

## Editing in an editor

Pressing `e` turns the task into a Markdown file like the one below and opens it in `$EDITOR`. When you save and close it, only the changed fields are applied (offline too).

```markdown
---
name: Buy a sofa
due: 2026-11-20
assignee: me
completed: false
section: Furniture
---

Candidate: **IKEA**

![画像](asana:1220507679870013)
```

- The description is converted from Markdown to Asana's rich text before sending, so bold, lists, headings and so on are kept in Asana too. Do not remove the image lines (`![画像](asana:…)`, "画像" meaning image, is the same form in either display language).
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
| iTerm2, WezTerm | Shown in the terminal (iTerm2 protocol) | Shown as `[image 1]` |
| kitty, Ghostty (also through herdr) | Shown in the terminal (kitty protocol) | Shown at its place (the kitty protocol's "Unicode placeholders") |
| Inside a multiplexer such as tmux or zellij | Opened in the OS's image viewer (Preview on macOS) ※1 | With `auto`, shown as `[image N] (i shows it)` ※2 |
| Other terminals | Opened in the OS's image viewer | Shown as `[image 1]` |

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
- When an image in the text cannot be loaded, `[image N] (cannot show it: reason)` is shown, and the reason is shown in the status bar.

> [!NOTE]
> The size of an image is checked before sending it to the terminal, and images over 50 million pixels are not shown. Formats whose size cannot be checked (HEIC, BMP and so on) are not sent to the terminal in full screen; they are opened in the OS's viewer.

## Appearance and key settings

```toml
[ui]
theme = "auto"       # auto (follow the terminal's background) / dark / light
accent = "#7aa2f7"   # the accent color (the default pink when left out)
language = "auto"    # the display language: auto (follow the locale) / ja / en ([Display language](setup.md#display-language))
remote_open = true   # take places to open from asagao open ([Handing the running TUI a place to open](#handing-the-running-tui-a-place-to-open))

[keys]               # change direct keys (check the action names with `asagao keys`)
complete = "d"
due = ["D", "ctrl+t"]
```

To use another key for `~` (send, copy), change the two action names together. On a local task only `send_to_asana` is shown, and on an Asana task only `copy_to_local`, so the same key is fine.

```toml
[keys]
send_to_asana = "U"
copy_to_local = "U"
```

- If you give a key that another action shown in the same situation uses (for example, `complete = "~"`), `asagao keys` and the TUI at startup warn "[keys] complete and send_to_asana have the same key "~" (only complete, listed first, works)".
- Even if `accent` is blue, local things are always shown with `⌂`, so they stay clear.

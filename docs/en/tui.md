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

![asagao's TUI. On the left, the sidebar with My Tasks, recent changes, the blue "⌂ Local" part (local activity, work notes, blog drafts) and Asana projects; in the middle, tasks by section; on the right, the detail of the selected task](../images/en/tui.png)

<sub>The projects, tasks and people's names on the screen are made up for explanation (made with [scripts/demodata](../../scripts/demodata/screenshot.sh)).</sub>

- [Choosing where to start](#choosing-where-to-start) / [Handing the running TUI a place to open](#handing-the-running-tui-a-place-to-open)
- [Screen layout](#screen-layout) / [Marks and colors](#marks-and-colors)
- [Keys](#keys) / [The classic keys, and what replaced them](#the-classic-keys-and-what-replaced-them)
- [By what you do](#by-what-you-do): [1 Decide what to do today](#1-decide-what-to-do-today) / [2 Work on tasks](#2-work-on-tasks) / [3 See them your way](#3-see-them-your-way) / [4 Change many at once](#4-change-many-at-once) / [5 Move things](#5-move-things) / [6 Decide what AI wrote](#6-decide-what-ai-wrote) / [7 Work with an agent](#7-work-with-an-agent) / [8 Run a project](#8-run-a-project) / [9 Look back, or when stuck](#9-look-back-or-when-stuck)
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

- Something is being written: an input on the bottom line (a comment, a name, a due date and so on), the search, a chooser, a y/n question, an editor, an approval being sent, the passkeys' screen, the screen of a question to the agent (and the list of conversations opened from it, while an answer that could not be saved or a question that could not be asked is left there), the draft of an approval's change, tasks marked or approvals chosen
- The bottom line tells of text that could not be saved, or of the file it was left in (until the next key, which asks whether to move)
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

- `y` on the list only says "Look at it first (enter or j/k), then y approves". Read it full screen with `enter`, or choose it again with `j` and `k`; once its preview is drawn, `y` approves.
- For a second after it opened, the keys that decide (`a`, `enter`, `d`, `x`, `e`, `y`, `space`) are not taken.
- When it is not awaiting approval (approved, discarded, other data), the cursor stays at the top, and it says "Approval apv_k3m9… is not awaiting approval".

### Ending it from outside

`asagao quit` ends a running TUI from outside (its arguments, output and exit codes are in [CLI](cli.md#asagao-quit)): to start again the TUIs left open after a new version was installed, for one.

```sh
asagao open --list               # see the versions and the states (idle, writing, busy)
asagao quit --lane prj-security  # end that TUI, only when nothing would be lost
```

The TUI ends as `q` does only when none of these holds. When one does, it goes on running with its screen and what is being written unchanged, and it does not end later either.

- **Something is being written** (`writing`): what ending it would lose. An input on the bottom line, a search being typed, a chooser, a y/n question, an editor, the passkeys' screen and marks count, and so do these:
  - A proposal changed with `e` and not made with that text yet (even after leaving the proposals' screen), and what was chosen on that screen
  - Marks on approvals, and the approvals being gone through one after another
  - A place that arrived from outside and was not opened yet (`↪`)
  - Text, or a file's place, that only the bottom line shows because saving failed (until the next key)
  - A question whose answer could not be saved
- **Something is under way** (`busy`): a local write, a sending to Asana or GitHub, a question to the `[agent]` agent. The background sync while it only fetches, and waiting for a watching agent's answer, do not count (the answer shows in the TUI opened next).
- **A key was just pressed** (`recent_input`): within 2 seconds of the last key or click. So are the 2 seconds after coming back from an editor or the full-screen images. While the full-screen images run, the TUI cannot answer, and stays too (`not_answering`).

Once it decided to end, the background sync starts sending nothing more. The changes waiting to be sent stay, and the next sync sends them.

When it ended at a request from outside, the terminal says so in one line, back in the shell. It did not crash.

```
Ended at a request from outside (asagao quit)
```

Keys typed right after it ended go to the shell, not to the TUI.

### The socket and its safety

- The TUI puts its socket (0600) in a folder only the user may use (`~/.local/state/asagao/tui/`, 0700), and takes requests only from the same OS user's processes. A TUI of other data (an asagao of another `XDG_DATA_HOME`) is not handed anything.
- The TUI checks the values it receives again, and refuses those of the wrong form (control characters, values over 256 bytes and so on) without showing anything. What the bottom line shows has its control characters removed and is cut to 24 columns.
- Past 10 `open`s in a minute, it refuses.
- `asagao quit` comes through the same socket. Only the same OS user's processes can ask, and all they can do is end a TUI that has nothing to lose. The answers never hold what is being written.
- To take none, turn it off in the settings (`asagao open` and `asagao quit` end with exit code 2; `asagao open --list` still shows the TUI):

```toml
[ui]
remote_open = false   # true by default
```

- On Windows and systems where the socket's other end cannot be checked, the TUI does not listen, and `asagao open` and `asagao quit` end with exit code 3. Starting with `--lane` is refused.

## Screen layout

From the left, there are three panes: "projects / task list / detail". In terminals narrower than 100 columns, one pane is shown at a time.

| Pane | What is in it | Switching and size |
|---|---|---|
| Projects (sidebar) | From the top: My Tasks, the inbox (or recent changes), the "⌂ Local" part (local activity, local projects), favorites and Asana projects by team, and last, GitHub Projects under the "◇ GitHub" heading (only when set up). Selecting a project shows its [overview](#project-overview-and-brief) in the right pane | `v b` hides / shows it |
| Task list | The tasks of the selected project (list, board, timeline, calendar) | `v v` for the next layout, `v z` shows the list alone full screen / back |
| Detail | The selected task's fields, description, subtasks and comments. While tasks are marked, the list of marks and the keys that act on them | `{` / `}` change the width, `v d` hides it, `enter` full screen |

`v z` hides the project list and the detail for a while and shows the list alone across the whole terminal (the header shows `List only`). `v z` again, or `esc`, `backspace` or `q`, goes back to the panes as they were (`q` does not quit; with marks or a search, `esc` clears those first). While the list is alone, `v b`, `v d`, `{` and `}` only end the full screen and leave the remembered layout as it was. Closing the full-screen detail opened from it goes back to the list alone. It is not remembered: a restart begins with three panes. A terminal narrower than 100 columns shows one pane at a time anyway, so it only tells you so. Narrowing the terminal below 100 columns while the list is alone ends the full screen; widening it again does not bring it back.

- The "⌂ Local" part is where [local-only tasks](local.md), never sent to Asana, are kept. Even with no local projects, the one row "⌂ Local activity" is shown. It is shown offline and without being logged in too.
- When the local part is there, an "Asana" heading is shown before the Asana projects even with one team.
- The numbers in the sidebar are aligned to the right, and names are cut first. A number is the incomplete tasks in the cache; the inbox's is what is unread, and that of "⌂ Local activity" (blue) is the AI changes not looked at yet. There is none for 0, nor for a project whose tasks are not fetched yet (`◌`).

Each task in the list takes two lines. The first has its name and, on the right, a chip (the first of `Approve`, `PR to fix`, `Reply` and so on); the second has its due date, where it is, the [items shown](#what-is-shown) and so on, dim and joined by ` · `.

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

- Each item has a bar on its left and a background over it all. The chosen item has a thick pink bar (`┃`), a purplish background and its name in bold; while another pane has the focus, a gray background. The pane with the focus has its border and title in the accent color.
- A blank line goes between items, and between an item and a heading (none right under a heading). When there are more items below, `↓ N more` is shown at the bottom. It scrolls by whole items and never shows half of one.
- `v l` switches to one line per task (the list and the board each remember their own). One line still shows the chosen item by its bar and background, with no blank lines between items. The timeline, and a list lower than 12 lines inside, are always one line.
- The inbox, what is waiting, the local activity and progress are two-line items too. The list of conversations is a table of one line each.
- On a terminal without colors (`NO_COLOR` and the like), the bars `│` / `┃` and the chosen item's name in bold tell them apart. Chips are in brackets, like `[Approve]`.

`tab` moves between panes. At the top right are how many things wait for you to decide (`! 3 waiting`; [What is waiting](#what-is-waiting)) and the sync state (`● Synced 15:04`, `⟳ Syncing`, `○ Offline`). The bottom line has up to 6 keys (4 on a narrow terminal) often used where you are.

`v v` switches the layout as follows (`v 1` to `v 4` choose one). The board and timeline are for projects only; My Tasks has the list and the calendar.

```mermaid
flowchart LR
    L["list"] -- "v v" --> B["board"] -- "v v" --> T["timeline"] -- "v v" --> C["calendar"] -- "v v" --> L
    L -- "enter" --> D["detail (full screen)"]
    D -- "esc" --> L
```

## Marks and colors

Some marks mean different things depending on where they appear (`●` and others). They are grouped here by place. Each mark has one meaning only: `⌂` is "local only, not sent", and `↑` is "not sent yet, will be sent".

### Sidebar

| Mark | Meaning |
|---|---|
| `★ My Tasks` | Your tasks |
| `✉ Inbox` | Asana's notifications ([Inbox](#inbox)) |
| `◷ Recent updates` | When notifications cannot be fetched, the tasks changed in the last 7 days ([Recent changes](#recent-changes)) |
| `⌂ Local` (a heading) | The part for local-only data ([Local-only tasks](local.md)) |
| `⌂ Local activity 3` | The list of changes to local data. The number (blue) is the AI changes not looked at yet ([Local activity](#local-activity)) |
| `⌂ Work notes  4` | A local project. The number on the right is its incomplete tasks |
| `Asana` (a dim heading) | Asana projects from here down |
| `Moving house  12` | An Asana project. The number on the right is the incomplete tasks in the cache |
| `Favorites`, team names (dim headings) | Favorite projects / projects by team |
| `◌` | A project whose tasks are not fetched yet ([A project's tasks are fetched when you open it](sync.md#a-projects-tasks-are-fetched-when-you-open-it)) |
| `◇ GitHub` (a heading) | [GitHub Projects](#github-projects) from here down (only Item fields can be changed, and Issues and PRs can be commented on). When they cannot be fetched, the reason is on the right (red) |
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
| `●` / `↑` (inbox) | Unread / a read or unread change not sent yet. While some are marked, a column of marks (`●`) is on its left |
| `│` / `┃` (the bar left of an item) | An item of the list / the chosen item (a thick pink bar and a purplish background; the bar's shape tells them apart without colors too) |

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
| `↕` | The task being moved up and down with `j` / `k` after `m` (at the head of the row and on board cards). `enter` sets its place, `esc` puts it back |
| A project name (dim) | In My Tasks or search, the task's project |
| `◇ amasok/1` (dim) | In search, the Project of a GitHub Project Item |
| `@amasok @bob +1  enhancement · Iteration 3  ext` | A GitHub Item's assignees (up to 2), labels (up to 2) and Iteration. `ext` is an Issue or PR by an outside person ([GitHub Projects](#github-projects)) |
| `checking Asana` | When the width is narrow, shown here instead of in the right column (below) |
| `Reply` (a chip) | An agent asked something in a local conversation and you have not replied yet ([Awaiting reply](#awaiting-reply)) |
| `⌂ 2/4`, `⌂ thread 3` (blue) | Local things attached to an Asana task ([Local-only tasks](local.md#attaching-to-an-asana-task)). Local subtasks (direct) completed / all; with no subtasks, the number of messages in the thread. The chip `Reply` is on the right when it awaits your reply |

### Right of the list

In the two-line form, one chip goes on the right of the first line and the rest on the second line, dim. In the one-line form, the chip goes on the right and the rest after the name.

| What you see | Meaning |
| `Approve` (yellow background) | An agent's change awaits your approval (look at it and decide under "[Awaiting approval](#awaiting-approval)" in `!`) |
| `Pending` (purple text) | An Asana approval task not decided yet |
| `PR to fix` (red background; `PR` on a narrow terminal) | A linked PR has changes requested or its CI failed |
| `Reply`, `In review` (blue background) | A local task's conversation [awaits your reply](#awaiting-reply); a linked PR is in review. With more than one chip, the first in this order goes on the right and the others at the head of the second line. Without colors, in brackets like `[Approve]` |
| `↑ unsent` (second line, yellow text) | A change not sent yet (see it in the tab [Unsent](#changes-not-sent-yet-and-conflicts)) |
| `CI passed` (green text) | The CI of a linked PR passed (only without another chip) |
| `AI·2m`, `CLI·1d` (AI, 2 min ago; CLI, yesterday; second line) | When AI or the CLI last changed a local task. AI changes within 10 minutes are blue, others dim. Your (TUI) changes are not shown. In the one-line form, not shown when the inside of the list is narrower than 40 columns; shown in the detail instead |
| `AI·2m`, `CLI·1d` (AI, 2 min ago; CLI, yesterday; second line) | When AI or the CLI last changed a local task. AI changes within 10 minutes are blue, others dim. Your (TUI) changes are not shown. In the one-line form, not shown when the inside of the list is narrower than 40 columns; shown in the detail instead |
| `@me`, `@AI`, `@me←AI` (second line) | A local task's [assignee](local.md#assignee-and-prerequisites). `@me←AI`: an agent asked you. In the one-line form, not shown when the inside of the list is narrower than 24 columns. In the assignee column when the list shows it |
| `⧗AI 2` (second line, blue) | 2 incomplete AI tasks wait on your task. Shown even when narrow |
| `waits 1` (second line) | A prerequisite (dependency) is not done |
| `checking Asana` (second line, dim) | A local task whose last send has an unknown result, being checked in Asana on the next sync ([Local-only tasks](local.md#it-cannot-be-sent-checking-asana)) |
| Due date (`Today`, `Tomorrow`, `Fri`, `12/10`; at the head of the second line) | Red is overdue, yellow is today, dim otherwise |

### Header

| What you see | Meaning |
|---|---|
| `⌂ Work notes  Local` (left, blue) | The name of the open project or screen |
| `Open`, `Board`, `List only`, `⌂ Local only`, `#tag`, `3 marked` and so on (left, after the name) | The current filter and layout. The assignees, tags and fields chosen are chips ([Filtering](#filtering)); `⌂ Local only` (blue) and `Asana only` when "Place" is changed, only on the screens where it applies |
| `! 3 waiting` (right) | How many things wait for you to decide (approvals, replies, what agents wait for, conflicts, failures). Red with a conflict or a failure, yellow otherwise. `!` opens them. Changes that are only not sent yet are not counted |
| `◉ watching 2` (right, dim) | How many agents watch: they wait for what you ask, or work on it. `◉ 2` on a narrow terminal |
| `answers 1` (right, yellow) | How many things you asked a watching agent were answered, given back or expired, and not seen yet |
| `⟳ Syncing` / `● Synced 15:04` (right) | Syncing / when it last synced |
| `○ Offline` and when it last synced (red; right) | Asana cannot be reached (when not logged in, or when you need to log in again, `○` shows the reason too) |

On a narrow terminal only the name, the number and `○` or `●` are left.

### Warnings

| Mark | Meaning |
|---|---|
| `⚠` | In what awaits approval, something to check (the value in Asana changed after it was queued, too large to show every change, and the like) |
| `✗` (AI's proposals) | A proposal that cannot be made now ([Picking proposals](#picking-proposals)) |

### Pane titles

| What you see | Meaning |
|---|---|
| `⌂ Work notes` (blue), and how many tasks on the right | A local project. The same in the list, board, timeline, calendar and the single pane at narrow widths |
| `⌂ Local activity` (blue) | The list of changes to local data |
| The layout and the order (right, dim) | How the list is shown now, such as `List · manual order`. A project grouped by section is in manual order, My Tasks `by due date`. For a GitHub Project, when it was last fetched |
| `3 marked` | The marks for bulk actions. The right pane lists them and the keys that act on them |
| `6 ⌂2`, `2 ⌂1` (right of a board column's title) | The total, and of those, the local tasks placed in the Asana project (`⌂2`). Counts what the list shows (subtasks excluded) |

### In the detail

| What you see | Meaning |
|---|---|
| `[Fields]  Comments 2   ⌂ Local   PR` | The detail's four [tabs](#detail). The one shown is in `[ ]`. A 0 is left out |
| `Assignee  me (decided by mcp:claude-code at 12/18 10:02)` | A local task's [assignee](local.md#assignee-and-prerequisites), and who set it when |
| `Prerequisites (waiting on 1 / 2)`, `Waiting on it (1)` | A local task's prerequisites and the tasks waiting on it. Rows show `@me` or `@AI`; a prerequisite whose destination is not synced says "waiting in Asana (not synced, so not known; enter takes it off)". Add with `+ Add a prerequisite` and `+ Add a task waiting on it`, take off with `enter` on a row |
| `⌂ Local only — not sent to Asana` (blue) | A local task. Below it, "Created by" and "Last changed by" (`AI claude`, `You`, `CLI`, and the time) |
| `⇡ Sending to Asana: …` | Being sent. It cannot be changed until sending is done |
| "The result of the last send is unknown, so …" | Checking whether it is in Asana (it is sent after checking) |
| `◇ GitHub Item — its fields can be changed` (purple) | A GitHub Project Item (`— read only` without the right to change it). On an Issue or PR it also says that `c` comments on it. `[outside]` (light red) is an Issue, PR or comment by an outside person. To the right of `Body`, when the detail was fetched, or why it cannot be (red) |
| `⌂ Local subtasks — not sent to Asana 2/4`, `⌂ Local thread — not sent to Asana 5 posts` (blue) | Local things attached to an Asana task. All of it is in the tab "⌂ Local". On tasks with things attached, the headings of the Asana parts get `(Asana)` |
| `◉ Asked AI claude-code (2m)`, `Answer: AI claude-code answered at 15:06` (under the name) | The newest thing you [asked a watching agent](#asking-an-agent-that-is-watching) about this task. Only while it goes on or its result is not seen yet (also when it was given back, expired, or the agent is gone). When narrow, in the form `answered 15:06 AI claude-code` |
| `♥ 2` / `♡ none` | The number of likes / no one has liked it yet |
| `Pull requests (2)` and `GitHub · 3 minutes ago` on the right | The part for linked PRs. On the right, when they were fetched, or why they cannot be (red). `(linked by AI)` is a link made by MCP or the CLI; `An outsider's PR (@name)` (light red) is one made by an outside person |
| `◆`, `◀` / `▶`, `B` (before), `A` (after), `W` (waiting) in the timeline | The [timeline](#timeline)'s table |

### Colors

| Color | Light background / dark background | Where it is used |
|---|---|---|
| Blue (`local`) | `#1f55c4` / `#86adff` | Local things. Always with `⌂`, never shown by color alone (it stays clear even if `accent` is blue) |
| Purple (`github`) | `#6f42c1` / `#b392f0` | GitHub Projects and their Items. Always with `◇` |
| Accent (`accent`) | `#6a4fc4` / `#b9a7ff` (can be changed with `[ui] accent`) | The title of the pane with the focus, the keys at the bottom, the titles of windows |
| Pink | `#c2318a` / `#ff7ac6` (the same as `[ui] accent` when that is set) | The bar of the chosen item, the mark `●`, a value you changed in an approval |
| Red | `#c62828` / `#ff9090` | Overdue, conflicts and failures, offline, errors |
| Yellow | `#8a6100` / `#e9c46a` | Due today, `◆`, what is not sent yet |
| Green | `#2e7d32` / `#7fd99a` | Synced, the timeline's `B` (before) and `A` (after) |
| Dim | `#666b87` / `#8d92b3` | Completed, notes, headings, rows being sent |
| Difference red and green (backgrounds) | Removed characters `#f5b3b3` / `#7d2c34`, added ones `#a9dfb0` / `#2f6b3c` | What an [approval](#awaiting-approval) changes. Without colors, removed characters in `[-…-]` and added ones in `{+…+}` (no such marks on a pair whose values hold one of them) |

## Keys

The keys are **verbs**. On every screen the same verb is the same key, and it acts on what is under the cursor: a task, a heading, a project in the sidebar, a message, a notification. When in doubt, press **`?`** (the keys that work on this screen) or **`space`** (what is needed now and then; `/` there finds it by name).

![After pressing ?. The keys that work on this screen, in three columns: do, look, and ask or decide](../images/en/tui-help.png)

### Do

| Key | Verb | More |
|---|---|---|
| `a` | Add | `enter` adds and goes on, as many as you like. `tab` in the window chooses a task, a subtask or ⌂ local |
| `e` | Edit | The name and description in your editor. On a heading its name, on a message its text, in the sidebar the overview or a status |
| `c` | Comment | `tab` chooses "Send to Asana" or "Keep in ⌂ Local". `ctrl+e` opens your editor for a long one. GitHub Issues and PRs too ([GitHub Projects](#github-projects)) |
| `x` | Done | A task complete / incomplete; in the inbox, read; in the local activity, seen; awaiting reply, no reply needed |
| `d` | Delete | Always asks first. What is waiting is discarded with `x` ([Ask and decide](#ask-and-decide)) |
| `s` | Set | Choose the field in a window. `s s` due date, `s a` assignee, `s t` tags, `s b` start date, `s m` section, `1` and up custom fields, `s w` followers, `s l` like, `s k` type |
| `m` | Move | `m j` / `m k` down / up ([Moving a task up and down](#moving-a-task-up-and-down)), `m m` section, `m p` project, `m o` parent task, `m u` send up to Asana, `m g` send to a GitHub Project, `m l` copy to local |
| `V` / `*` | Mark | `*` marks all shown. `V` on a heading marks all in it. With marks, `s` `m` `x` `d` `@` `o` act on all of them ([Bulk actions](#bulk-actions)) |

### Look

| Key | Verb | More |
|---|---|---|
| `f` | Filter | Status, assignee, tags, fields, place, prerequisites and saved searches in one window. `f f` clears them all |
| `v` | View | `v v` next layout, `v 1` to `v 4` choose one, `v g` grouping, `v p` what is shown, `v l` lines per task, `v b` sidebar, `v d` detail, `v z` the list alone, `v s` save as a view. In the detail pane, `v f` full screen |
| `1`-`9` | Views | The project's N-th [view](#named-views) |
| `/` | Search | `tab` while typing searches Asana too |
| `[` / `]` | Previous / next | A heading in the list, a column on the board, a period in the timeline and calendar, a tab in the detail, a question in a conversation |
| `{` / `}` | Width | The detail narrower / wider. On the board the columns, in the timeline a day |
| `-` / `_` / `+` | Fold | This heading / all / open all (`+` is also `=`) |
| `o` | Open or copy | `o o` browser, `o u` URL, `o l` Markdown link, `o g` gid, `o i` images, `o a` attachments; with `[explain]` set, `o p` opens the explanation ([Copying](#copying)) |

### Ask and decide

| Key | Verb | More |
|---|---|---|
| `@` | Ask the agent | Choose what it is about and the question ([Asking an agent](#asking-an-agent)) |
| `!` | What is waiting | Four tabs: approvals, replies, what agents wait for, unsent ([What is waiting](#what-is-waiting)) |
| `y` / `e` / `x` | Approve and send / fix / discard | On the approvals and the unsent changes, these three decide |
| `r` | Sync | Sync now. On what is waiting: reply (To reply), send all (Not sent) |
| `A` | The conversations | Those with the agent ([The list of conversations](#the-list-of-conversations)). The same on what is waiting and on the conversation screen |
| `ctrl+o` | Open what arrived | [Handing the running TUI a place to open](#handing-the-running-tui-a-place-to-open) |
| `?` | Help | `tab` for "This screen", "All keys" and "Marks and colors". `/` finds a key |

A key that cannot be used says why, or which key to press instead, on the bottom line, and changes nothing.

### Moving

| Key | Action |
|---|---|
| `j` / `k`, `↑` / `↓` | Up and down |
| `h` / `l`, `←` / `→` | Fold and open (subtasks, headings). On the board, columns; in the calendar, days |
| `g` / `G` | First / last |
| `ctrl+f` / `ctrl+b` (`pgdn` / `pgup`) | One page down / up |
| `ctrl+d` / `ctrl+u` | Half a page down / up. On what is waiting, scrolls what is shown below |
| `enter` | Open, decide |
| `esc` / `backspace` | One step back |
| `tab` / `shift+tab` | The next pane or tab / the previous one |
| `q` | Close; on the outermost screen, quit |

> [!NOTE]
> tmux's default prefix is `ctrl+b`. Inside tmux, use `pgup` or change tmux's prefix.

### More actions (space)

![After pressing space. What is needed now and then, in four columns: task, project, go to, other](../images/en/tui-space.png)

Press `space`, the letter of a group, and the letter of the action. `space /` finds any action by its name, those of the verbs above too ("due", "duplicate", "gid"), and shows which key it is on. What cannot be used is dim, with the reason.

| Group | Actions |
|---|---|
| `space t` Task | `d` duplicate, `h` time ([Time tracking](features.md#time-tracking)), `a` attach a file, `p` link a PR, `n` from a template ([Templates](features.md#templates)) |
| `space p` Project | `m` members, `u` write a status, `f` add / remove a field, `d` duplicate, `x` archive, `o` the [overview](#project-overview-and-brief) full screen, `l` the statuses, `g` tag names and colors, `n` from a template |
| `space g` Go to | `l` [local activity](#local-activity), `c` [the conversations](#the-list-of-conversations) (also `A`), `g` [goals](#goals-and-portfolios), `f` portfolios, `p` [⌂ progress](#progress-and-place-not-found) |
| Other | `space r` sync now, `space k` key settings, `space w` passkey, `space i` clear the cache (to use another account and the like; local-only tasks are kept), `space q` quit |

What your plan or being offline rules out is not in the columns (`space /` shows it dim, with the reason). `asagao project archive --undo <name>` brings an archived project back.

### On a heading and in the sidebar

The same verbs act on what is under the cursor. `[` / `]` move to the headings.

| Key | A heading (section) | A project in the sidebar |
|---|---|---|
| `a` | Add a section after it (with no task in the list, add a task to that section) | Make a project (local or Asana) |
| `e` | Rename it | Choose what to write (a status, the brief, the description or dates) |
| `m` | Move it up or down (`j` / `k` as far as you like, `enter` ends) | Send a local project up to Asana |
| `d` | Delete an empty section (asks first) | Delete a local project with its tasks (asks first; it can be put back from [Local activity](#local-activity)) |
| `x` | Complete all in it (asks first) | |
| `V` | Mark all in it | |
| `@` | Ask about the whole project | The same |
| `o` | | The project's URL and so on |
| `enter` | Fold / open | To the list |

What is done to a heading works in a list grouped by section and on an empty column of the board, where your plan has it. On the date headings of My Tasks, `a` opens the window to add a task.

In a project without a task, `a` on a heading opens the window to add a task too, so that you can add the first one. It is the same when none is shown because the completed ones are hidden (the list says "a to add a task"). When a search, a tag, an assignee and the like leave none, `a` adds a section. A section can always be added by its name: `space /`, then "section".

## The classic keys, and what replaced them

v0.20.0 changed the keys to the verbs above. If you used asagao before, a window tells you once that they changed.

The classic keys **went away in v0.22.0**. asagao still starts, with the keys above, when `[ui]` of your settings has a `keymap` line. If it says `classic`, the bottom line at every start and `asagao keys` tell you so: delete the line.

An action with a key of your own in `[keys]` still works with that key ([Key bindings](#appearance-and-key-settings)).

Pressing a direct key that is gone says the new one on the bottom line. Where each went:

| Classic key | Action | Now |
|---|---|---|
| `S` | Add a subtask | `a`, then `tab` |
| `C` | Comment in the editor | `c`, then `ctrl+e` |
| `@` | Change the assignee | `s a` (`@` asks the agent) |
| `+` (detail) | Append to a text field | `s`, choose the field, `tab` in the input |
| `m` | Move to another section | `m m` |
| `~` | Send up / copy to local | `m u` / `m l` |
| `;` | The ⌂ Local screen | The detail's tab "⌂ Local" (`[` / `]`) |
| `i` / `o` / `y` | Images / browser / copy | `o i` / `o o` / `o u`, `o l`, `o g` |
| `f` / `T` | Filter / filter by tag | The window of `f` |
| `v` / `z` | Next layout / detail full screen | `v v` / `enter` (`v f` in the detail pane) |
| `` ` `` | The list of views | The window of `v`; `v s` saves |
| `\|` / `'` / `"` | Grouping / lines per task / what is shown | `v g` / `v l` / `v p` |
| `b` / `\` / `Z` | Sidebar / detail / the list alone | `v b` / `v d` / `v z` |
| `<` / `>` | The detail's width | `{` / `}` |
| `(` / `)` | Previous / next heading | `[` / `]` (still `(` / `)` in the timeline) |
| `J` / `K` | Mark and go on | `V` again and again (`shift+↓` / `shift+↑` stay) |
| `ctrl+v` | Mark the group | `V` on its heading |
| `R` | Mark a notification read | `x`; for all, `*` then `x` |
| `E` | Rename the section | `e` on its heading |
| `H` / `L` (board) | A card to the next column | `m m`, and choose the column |
| `l` / `s` / `R` on unsent changes | Send yours / keep Asana's / send again | `y` / `x` / `y` |
| `space` / `J` `K` / `x` / `n` on approvals | Choose / scroll what is in it / leave out / lane | `V` / `ctrl+d` `ctrl+u` / `x` in the table of `e` / `f` |
| `p` / `a` / `n` / `d` / `l` in a conversation | Proposals / go on / a new one / keep in local / the list | `enter` / `@` / `@` / `m` / `tab`, `A` |
| `space` / `A` / `enter` / `v` on proposals | Choose / all / make / full text | `V` / `*` / `a` / `enter` |

"⌂ Awaiting reply" and "⌂ Agents waiting" of the sidebar are now tabs of `!`, and "⌂ Progress" is `space g p`.

In v0.26.0 the keys that approve and send, and that discard, changed too. The old `a` and `d` do nothing there but tell the new key on the bottom line.

| Where | Old key | Action | Now |
|---|---|---|---|
| Approvals, the table that changes one | `a` | Approve and send | `y` |
| Not sent | `a` | Send, send again | `y` (overwriting a conflict asks, and `enter` answers) |
| Approvals, Not sent, choosing proposals | `d` | Discard | `x` |
| The table that changes an approval | `d` | Leave the field out | `x` |

The same version added `r` to reply on To reply, and `A` for the list of conversations. The keys before (`c` on To reply, `space g c`, `tab` on the conversation screen) still work.

Two lines in the settings bring the old keys that send and discard back ([Appearance and key settings](#appearance-and-key-settings)).

### The space menu

Every key of the earlier `space` menu, and what it is now.

#### Task

| After space | Action | Now |
|---|---|---|
| `a` / `s` | Add a task / subtask | `a` / `a`, then `tab` |
| `x` | Complete / incomplete | `x` |
| `e` | Edit the name and description in the editor | `e` |
| `d` / `u` / `t` | Due date / assignee / tags | `s s` / `s a` / `s t` |
| `y` | Rename, recolor or delete tags | `space p g`, or the bottom of the window of `s t` |
| `m` | Move to another section | `m m` |
| `$` | Edit fields | `s` |
| `c` / `C` | Comment (one line / editor) | `c` / `c`, then `ctrl+e` |
| `L` / `w` | Like / followers | `s l` / `s w` |
| `P` / `p` | Other projects / parent task | `m p` / `m o` |
| `Z` | Delete the task | `d` |
| `^ (caret)` | Send up to Asana / copy to local | `m u` / `m l` |
| `;` | The ⌂ Local screen | The detail's tab "⌂ Local" |
| `.` | Ask an agent | `@` |
| `D` / `A` | Duplicate / attach a file | `space t d` / `space t a` |
| `h` | Time tracking | `space t h` |
| `i` / `o` | Images / browser | `o i` / `o o` |
| `:` | Copy | `o u`, `o l`, `o g` |

#### View

| After space | Action | Now |
|---|---|---|
| `f` / `T` / `%` | Filter by status / tag / assignee | The window of `f` |
| `F` | Filter by a custom field | The window of `f` |
| `/` | Saved searches | The bottom of the window of `f` |
| `g` | Search Asana too | `tab` while typing after `/` |
| `v` / `z` | Next layout / detail full screen | `v v` / `enter` |
| `` ` `` | Named views | The window of `v`, `v s` |
| `\|` / `'` / `"` | Grouping / lines per task / what is shown | `v g` / `v l` / `v p` |
| `-` / `_` / `+` | Fold / fold all / open all | The same |
| `b` / `<` / `>` / `\` | Sidebar / width / hide the detail | `v b` / `{` / `}` / `v d` |
| `V` / `*` / `&` | Mark / mark all / mark the group | `V` / `*` / `V` on its heading |
| `R` / `Y` | Read / all read | `x` / `*`, then `x` |

#### Project

| After space | Action | Now |
|---|---|---|
| `E` / `n` / `H` | Rename / add / delete a section | `e` / `a` / `d` on a heading |
| `K` / `J` | Move the section up / down | `m` on its heading, then `k` / `j` |
| `O` | Project overview | Select it in the sidebar; `space p o` |
| `U` / `W` | See / write a status | `space p l` / `space p u` |
| `N` | New project | `a` in the sidebar |
| `M` / `X` | Members / archive | `space p m` / `space p x` |
| `Z` | Delete the local project | `d` in the sidebar |
| `Q` / `l` | Goals / portfolios | `space g g` / `space g f` |
| `G` / `B` / `S` | Task from a template / project from a template / duplicate | `space t n` / `space p n` / `space p d` |
| `#` | Add / remove a custom field | `space p f` |

#### Other

| After space | Action | Now |
|---|---|---|
| `r` / `!` | Sync now / unsent changes and conflicts | `r` / `!` |
| `Z` | (In progress) delete all that is attached | `d` there |
| `I` | Clear the cache | `space i` |
| `,` | The conversations with agents | `A` (also `space g c`) |
| `?` / `q` | Help / quit | `?` / `q` |

## By what you do

Split into nine things you do, so that you can start from what you want. The keys are those of [Keys](#keys).

### 1 Decide what to do today

#### What is waiting

`!` gathers on one screen what is waiting for your decision or answer. `! 3 waiting` at the top right is how many.

| Tab | What is in it | What you do |
|---|---|---|
| [To approve](#awaiting-approval) | What AI wants to write, not sent yet | Look, then approve and send, change or discard |
| [To reply](#awaiting-reply) | What AI asked in a local conversation | Reply |
| [AI is waiting](#agents-waiting) | Tasks AI goes on with once you finish them | Complete them |
| [Not sent](#changes-not-sent-yet-and-conflicts) | Changes that have not reached Asana, conflicts and failures first | Send, fix or drop |

`tab` goes to the next tab, `!` or `esc` closes it. `A` opens [the list of conversations](#the-list-of-conversations) from any tab. Each tab remembers its cursor.

#### Awaiting reply

The tasks where AI asked something in a local conversation (a local task's, or one attached to an Asana task) and you have not replied yet. They are in the tab "To reply" of `!`, oldest first (the rule is in [Local-only tasks](local.md#awaiting-reply)).

```
│  To approve 3  [To reply 2]  AI is waiting 1   Not sent 3                │
│ AI is waiting for your reply. Oldest first.                              │
│ ┃ ☐ Load images lazily                                           Reply   │
│ ┃   AI claude · 1h ago · ⌂ thread of Website                             │
│    │ May I make the threshold 200px?                                     │
```

| Key | Action |
|---|---|
| `r` / `c` | Reply |
| `enter` | Open the conversation |
| `x` | No reply needed (`x` again undoes it) |
| `@` | Ask the agent |

- Replying, completing the task or deleting AI's comment takes it off the list (an Asana task completed in Asana or elsewhere: after the next sync). Opening it does not.
- After "no reply needed", it is back when AI asks something new.
- The chip `Reply` is in the list and in the detail's ⌂ Local tab too.

#### Agents waiting

The local tasks assigned to you that an incomplete AI task (assigned to `agent`) waits on. They are in the tab "AI is waiting" of `!`, the most waited on first ([Assignee and prerequisites](local.md#assignee-and-prerequisites)). The tasks an agent asked you to check show here.

- The second line has where the task is and the names of the AI tasks waiting.
- The keys of a task in the list work: `x` completes it, `s` sets a field, and `e`, `c`, `enter` and so on. Once completed, it leaves the list, and the waiting agent notices with `complete_task` in `watch --jsonl`.
- A local task's assignee is changed with `s a` (me / AI / not set; not sent to Asana).

#### Inbox

Near the top of the sidebar. Shows Asana's notifications (comments, assignments, mentions and so on), newest first, by date. When the cursor is on one, the right pane shows where its task is and its new comments.

```
│ ▾ Today  3                                           │
│ ┃ ● Fix the login text                       Unread │
│ ┃   Ichiro Suzuki commented · 14:20                  │
│ │ ● Decide the top page                      Unread │
│ │   Taro Yamada changed the due date to 12/25 · 11:02 │
```

| Mark | Meaning |
|---|---|
| `●` | Unread. While something is marked, a column with the mark's `●` is on its left |
| `↑` | A read/unread change not sent yet |

Each notification takes two lines: its task's name with the chip "Unread" on the right, then who did what and when (one without a task, such as a reminder, has its text on the first line). `v l` shows them on one line each.

| Key | Action |
|---|---|
| `x` | Read / unread; with marks, all of them |
| `c` | Reply on its task |
| `enter` | Open its task and mark it read (a project's notification goes to that project) |
| `V` / `*` | Mark / mark all (`* x` marks all read) |
| `[` / `]` | To the previous / next date's heading |

- On every sync, the latest 100 notifications (per workspace) are saved, so they can be read offline too.
- Read and unread changes are sent as changes not sent yet like other changes (changes in the same direction are sent together, 50 at a time).

> [!NOTE]
> When Asana does not accept read changes (the login lacks `notifications:write`), the change is put back, a message is shown at the top of the list, and opening a notification no longer marks it read (marking it read yourself with `x` tries sending again). Logging in again, or a sent change being accepted, brings it back to normal.

#### Recent changes

When notifications cannot be fetched (the login lacks the notification permission `notifications:read`, the plan does not have it, and so on), the tasks changed in the last 7 days are shown instead of the inbox, with the reason and what to do at the top of the list.

> [!TIP]
> If `auth.scopes` is not set in `config.toml` (Full permissions), logging in again with `asagao auth login` turns it into the inbox from the next sync.

### 2 Work on tasks

#### Task list

![The task list. Tasks by section, with the selected task's subtasks opened as a tree, and its detail in the right pane](../images/en/tui.png)

My Tasks is shown by due date, and projects by section. For another project, go to the sidebar with `esc` (or `tab`), choose with `j` / `k` and press `enter`.

| Key | Action |
|---|---|
| `l` | Show subtasks as a tree |
| `h` | Close / go to the parent |
| `enter` | Open the detail full screen |
| `-` / `_` / `+` | Collapse a section / collapse all / open all |
| `[` / `]` | To the previous / next heading (it stays on the heading, where [the keys of a heading](#on-a-heading-and-in-the-sidebar) work) |

`↑` in the list marks tasks with changes not sent yet. The other marks are in [Marks and colors](#marks-and-colors).

> [!NOTE]
> Collapsed sections, the width of the detail pane and whether it is hidden, whether the project list is shown, the width of the board's columns, and whether the board shows cards or one line per task are remembered. The list shown alone with `v z` is not (a restart begins with three panes).
>
> While `v d` hides the detail pane, `tab` moves only between the project list and the list, and `l` / `→` on a task without subtasks opens the detail full screen (`esc` to go back). Pressing `{` / `}` shows the detail pane again at the same width.

#### Adding tasks

![Pressing a and writing the assignee, due date and tags with the name. Below, the window shows the place, due date, assignee and tags it read](../images/en/tui-quickadd.png)

`a` opens the window "Add". Write the assignee, due date and tags with the name, and the lines below show at once what was read ([Quick add](#quick-add)).

| Key | Action |
|---|---|
| `enter` | Add it, and go on with the window open |
| `tab` | Where to make it: `Task` → `Subtask` → `⌂ Local` |
| `ctrl+e` | Write the name and description in your editor |
| `esc` | Close |

- `Subtask` adds it under the task at the cursor.
- `⌂ Local` is not sent to Asana and is placed as a local task ([Placing in an Asana project](local.md#placing-in-an-asana-project)). The default is always Asana, and the previous choice is not remembered. Locally, only the due date is read.
- A line break in pasted text does not send it.

Where a local task goes:

| Screen | Where the local task goes |
|---|---|
| An Asana project (list, board, calendar, while searching) | That project (the section is chosen as for Asana; in the calendar, the due date is the day selected) |
| My Tasks, the inbox, recent changes | The local "Work notes" (made if there is none) |
| A local project | That project (always local) |

After it is made, the bottom line says where it went (`⌂ Added to the local "Work notes" (not sent to Asana): …`). When it is not on the screen (Work notes, the calendar), it says so and the selection does not move (while searching the selection does not move either; it is shown if it matches the search). In an Asana project made offline and not sent yet, and when local data cannot be used, there is no switch. If the screen changes while the window is open (another process removed the local project, say), nothing is made: it says `Not created: where it goes has changed` and keeps what you typed. What was typed as local is not made in Asana after the window is reopened either (on a screen with no local place, it says `Not created: a local task cannot go here`).

#### Detail

![The detail on the full screen: on the left the tabs Fields, Comments and ⌂ Local with the fields, the notes and the subtasks, on the right the comments](../images/en/tui-detail.png)

Pressing `enter` in the list or board opens the task's detail full screen. With three panes, `tab` to the right pane gives the same keys. It has four tabs.

| Tab | What is in it |
|---|---|
| Fields | Assignee, due date, place, tags, custom fields, description, subtasks and attachments. Under "More", the type, followers, likes, projects, dependencies and the rows that add something |
| Comments | Asana's comments (for a local task, its conversation) |
| ⌂ Local | Local subtasks and conversation attached to an Asana task ([The ⌂ Local tab](#the-local-tab)). For a local task, "Subtasks" |
| PR | The linked pull requests (only when GitHub is used) |

Full screen, `tab` moves between the tabs; in the right pane, `[` / `]`. When there is room, the comments are shown to the right of "Fields". `enter` on a row of "Fields" changes it:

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

An Asana task [listed in local projects by reference](local.md#listing-asana-tasks-by-reference) has, under its projects, the line "⌂ Local  API desk / This week, Release desk / Waiting  (not sent to Asana)" (not an item to choose; list or take off with `m l`).

Keys in the detail:

| Key | Fields | Comments | ⌂ Local, Subtasks | PR |
|---|---|---|---|---|
| `j` / `k` | Choose a row | Choose a message | Choose a subtask or a message | Choose a row |
| `enter` | Change or open it (`backspace` goes back from a subtask to its parent) | A list: rewrite, delete | The message in full | A list: read, take off and so on |
| `s` | Set a field | The same | The same | The same |
| `e` | Name and description in the editor | Rewrite your message | Edit the subtask or your message | The editor |
| `c` | Write a comment | The same | Write in the local conversation | Write a comment |
| `x` | Complete (on a subtask's row, that one) | Complete | A subtask complete; for an agent's message, no reply needed | Complete |
| `a` | Add (on a subtask's row, a subtask) | Add | Add a local subtask | Link a PR |
| `d` | Delete the task; on a subtask's or an attachment's row, that | Delete your message | Delete the chosen subtask or message | Take off the link |
| `m` | Move | The same | A message is sent to Asana, a subtask is moved | Move |

`d` says in its question what it deletes. If there are more subtasks by the time you answer, it deletes nothing and says so.

##### Writing a comment

`c` opens a window to write in.

| Key | Action |
|---|---|
| `tab` | Choose "Send to Asana" or "Keep in ⌂ Local" |
| `enter` | Send it / keep it |
| `ctrl+e` | Go on in your editor (Markdown works) |
| `esc` | Cancel |

For Asana, the window says how many followers are notified. Type a name after `@` to choose whom to mention.

What you keep locally is shown as soon as it is written.

- Written from the detail (in your editor too), it turns to [the ⌂ Local tab](#the-local-tab) with your message selected.
- Written from the list, you stay in the list, and the bottom line says "Wrote it locally (not sent to Asana) — see the tab ⌂ Local of its detail". The same when you moved to another task before it was saved.
- When it could not be saved, the tab does not change; the text is kept in a file, and the bottom line says where.

##### Custom fields

Pressing `enter` on a custom field's row changes its value. For select fields (single and multi), "+ Add an option and set it…" in the list of options adds an option that does not exist by name and sets it (queued even offline; on sync, the option is created first and then the value is sent).

On a text field's row, press `enter` (or `s`), then `tab` in the input: it goes from replacing the text to adding to its end after a space, then after a line break. Above it, the "Now" value is shown, and as you type, the "After" value (the text added with a half-width space; if it is already there, "(unchanged)"). A line break is shown as " ⏎ " on one line. `enter` appends, `esc` cancels. It is added to Asana's value just before sending, so it does not remove what others added. Only a text field can be added to.

```
 Now: https://github.com/o/r/pull/1
 After: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
Append to PR: https://github.com/o/r/pull/2█
 enter append  tab how to add  esc cancel
```

When saved, the status line shows before and after (for both setting and appending; each cut at 40 characters).

```
"PR": https://github.com/o/r/pull/1 → https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
```

Writes from the TUI do not use confirm tokens (because you see "before" on the screen). The setting `[write] require_confirm` does not apply to the TUI either ([Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm)). When setting a value disagrees with Asana at sending, it becomes a conflict as before, and you choose which to keep. Appending does not become a conflict; the text is added again to Asana's value at sending (so the value that goes into Asana can differ from "after" on the status line).

##### Attachments

Attachments are opened with `enter` (or `o a`) and deleted with `d` (images in the viewer, others in the OS's app).

> [!NOTE]
> On macOS, files are opened after being marked as downloaded (quarantine), so Gatekeeper checks them. Kinds of files that run programs or scripts, change settings or lead to other places when opened (apps, scripts, `.terminal`, `.webloc`, `.jar`, disk images such as `.dmg` and `.iso`, what a browser opens such as `.html`, `.svg` and `.xml`, configuration profiles, certificates and so on) are not opened; their location is shown in Finder (on Linux, the file manager). On Linux, where the content can decide the application, the start of the content is looked at too, whatever the name is: HTML, XML, a script, a program and so on have their location shown in the same way (so does a text with HTML tags in it).

##### Pull requests

When you use [GitHub PRs](github.md), the tab "PR" of the detail shows the linked PRs (there is no such tab when GitHub is not in use). [Local-only tasks](local.md) have it too. A local-only task being sent to Asana has no "+ Link a PR".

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
- `a` (the row "+ Link a PR" and `space t p` too) links one when you enter the PR's URL or `owner/name#number`.
- When you open the detail and the PR review text was fetched more than 5 minutes ago, it is fetched again.

##### Start date

- A start date can be set only on tasks with a due date, and cannot be after the due date.
- While there is a start date, the due date alone cannot be removed; remove the start date first.

> [!NOTE]
> The start date is a feature of Asana's paid plans. When Asana returns 402, only the start date is dropped from that change and the rest (the name, creating the task and so on) is sent, and the dropped start date is reported as a change that could not be sent. In that workspace, the field for changing the start date is not shown for 24 hours (start dates already set are shown; it tries again after that). A project's start date (`start_on` when editing the overview) is the same: on a 402, only the start date is dropped and the due date, color and description are sent. For those 24 hours, edits that set a start date are refused with the reason (removing it works).

#### Copying

Select a task and press `o` to open the window "Open or copy". It acts on the detail's task while the detail has the focus, and on the project in the sidebar.

```
╭ Open or copy ──────────────────────── Fix the login text ╮
│ o  Open in the browser                                   │
│ u  Copy the URL               https://app.asana.com/0/…  │
│ l  Copy a link (Markdown)     [Fix the login text](htt…  │
│ g  Copy the gid                        1210512345678901  │
│ i  View the images                                    2  │
│ a  Open an attachment                 list-of-texts.png  │
╰──────────────────────────────────────────────────────────╯
```

- A letter acts at once (`o o` for the browser, `o u` for the URL). With marks, `u`, `l` and `g` copy one per line, in the order of the list.
- To copy text you see, select it with the mouse.
- The Markdown link is `[name](URL)`. Line breaks in the name become spaces, and `[` `]` `<` `>` `` ` `` `*` `_` `|` `!` `&` `\` get a `\` before them (so that they do not become a link or emphasis where it is pasted). A name over 200 characters is cut.
- A local task or project has no URL, so only its gid (`desk:…`) can be copied. A GitHub Issue or PR gives its URL; a draft item only its gid.
- A URL is used only when it starts with `https://app.asana.com/` (`https://github.com/` for GitHub's). Nor is one holding spaces, parentheses or characters such as `;` `$` `!` `*` `'` (so that it does not split a command in a shell it is pasted into). Otherwise the row says "The URL is not well formed" and cannot be chosen.
- What is copied goes both to the terminal (OSC 52) and to the OS's command: `pbcopy` on macOS, one of `wl-copy`, `xclip` or `xsel` on Linux (it has to be installed). With none of them, or on the far side of SSH, it goes to the terminal only (a terminal that ignores OSC 52 does not take it).
- Whether asagao runs on the far side of SSH is told by `SSH_CONNECTION` and `SSH_TTY` when it starts. In a tmux or screen started on the machine itself and reattached to later over SSH, they are not there, so what is copied goes to the clipboard of that machine (the one tmux or screen runs on) too (and so when `sudo` dropped the SSH variables).
- Inside tmux, OSC 52 needs `set -g set-clipboard on` in tmux's settings.
- The old `y` no longer copies (pressing it tells the new key).

**Open the explanation (`o p`)**: only when the settings have `[explain] command` ([Open a task's explanation with your own command](setup.md#open-a-tasks-explanation-with-your-own-command-optional)), a `p` row is shown under the `g` row. On its right is the name of the command it runs. Without the setting there is no row and no hint.

```
│ g  Copy the gid                        1210512345678901  │
│ p  Open the explanation                      my-explain  │
│ i  View the images                                    2  │
```

- `p` closes the window and runs the command, handing it the task's gid and nothing else. The status line says `Opening the explanation…`, and that goes away when the command ends with 0 (nothing is said).
- When it ends other than with 0, the first line the command wrote to its standard error is shown, as `The explanation cannot be opened: page for 1210512345678901 not found`. When it wrote nothing: `The explanation cannot be opened: my-explain ended with 3`; when there is no such command: `The explanation cannot be opened: my-explain is not found`.
- When it has not ended after 10 seconds, the line says `The explain command is still running (it is not stopped)` and the TUI stops waiting. The command is not stopped. The TUI works as before, and the command lives on when the TUI is closed. If it ends other than with 0 later, the line above is shown then.
- At most 4 run at once. A fifth is not run: `4 explain commands are running; wait for one to end`.
- It is about the task under the cursor in the list (the subtask, on the row of a subtask opened there), and the detail's task in the detail. With the detail's cursor on a subtask's row (a local subtask of the "⌂ Local" tab too), the `p` row alone is about that subtask: it is named `Open the subtask's explanation` and has the subtask's name on its right (decided by the cursor when `o` was pressed; the other rows stay about the detail's task).
- A local task is handed as `desk:…`, as it is.
- When it cannot be chosen (the row is dim, with the reason on its right): a task not sent yet (`a task not sent to Asana yet`; its gid changes when it is sent), a GitHub item or PR (`not for GitHub's items`), several marked tasks (`one at a time`), a settings file others can write (`not used: others can write the settings file`). On a project of the sidebar there is no row.

### 3 See them your way

#### Filtering

**`f`** opens the window "Filter". Every filter is in this one window, and the list behind changes as you choose. The number at the top right is how many tasks the list shows now.

```
╭ Filter ─────────────────────────────────────────── 4 tasks ╮
│ Status                                                one  │
│   Open · Due in 7 days · Overdue · Completed · All   Open  │
│ Assignee                                       any number  │
│   [✓] Me                                                5  │
│   [ ] Taro Yamada                                       4  │
│ Tags                                                  any  │
│   [✓] #urgent                                           3  │
│   [ ] #design                                           7  │
│ Fields      Priority · Team                 enter opens it │
│ Place       Asana and ⌂ local                        both  │
│ Waiting on  All                             enter opens it │
│ Saved searches  Urgent, unassigned +2       enter opens it │
│ The list behind changes as you choose                      │
╰────────────────────────────────────────────────────────────╯
```

| Key | Action |
|---|---|
| `enter` | Choose or take off an assignee or a tag. Opens fields, prerequisites and saved searches |
| `h` / `l` | Choose the status or the place (applies at once) |
| `/` | Find assignees and tags by name, those not in the window too |
| `f` | Clear everything and close (`f f` clears without looking at the window) |
| `esc` | Close (what you chose stays) |

- `f f` puts the status back to "Open" and the place to "both", and clears the rest and the saved search. The words of `/` stay.
- Assignees and tags show those chosen first, then the 5 with the most tasks. `enter` on the row "N more …" opens the rest.
- `enter` on the heading "Tags" switches between "any" and "all".
- "Place" applies only where Asana's tasks and local tasks are mixed (an Asana project's list, board, timeline and calendar, and a search). "⌂ Local only" shows only the [local tasks](local.md#placing-in-an-asana-project) placed there, "Asana only" only Asana's tasks (in a search, no GitHub items either). The value is kept and applies again when you are back where it applies. It goes back to "both" when asagao closes.
- "⌂ Me · AI · Not set" under "Assignee", and "Waiting on" (waiting on a prerequisite, waited on, agents waiting), are there only where local tasks are listed. They narrow by [assignee and prerequisites](local.md#assignee-and-prerequisites). On Asana tasks only "waiting on a prerequisite" (a dependency not done) applies; with the other values Asana tasks are not shown.
- What cannot be used is dim, with the reason (assignees in My Tasks, say). An assignee left out in My Tasks is kept, and works again when you go back to a project.
- With "⌂ Local only", searching Asana too (`tab` while typing after `/`) cannot be used.

**Every window that chooses by name** works the same way (assignees, tags, what is shown and so on). Press `/` and type to keep only the items whose name contains what you type (case is ignored). `enter` ends the typing, and `j` / `k` move through what is left. `esc` clears the words first, and closes the window when there are none.

The rule is: **within one kind, any (OR); between kinds, all (AND)** (only tags can be switched to "all"). Each custom field is a kind of its own (priority is high or medium, and status is in progress).

The header shows one chip per kind. Inside a chip, `|` means any and `&` means all.

```
 Website  Open   #urgent | #waiting    Priority=High | Medium    @me | @Tanaka
```

With tags set to "all" it is `#urgent & #waiting`. A chip wider than a third of the width is cut to its first value and how many more.

- While a [saved search](features.md#saved-searches) is shown, a kind you choose in the TUI replaces all of the search's conditions of that kind (choosing one tag replaces the search's tags and its match). The search's other kinds stay. Choosing a saved search clears all the conditions chosen in the TUI.
- When the filters leave the list empty, it says why ("Narrowed by an assignee" and so on). Tasks of [GitHub Projects](#github-projects) and [local projects](#local-projects) have no assignee or tag, so such a condition shows nothing there, and the empty list says so.

#### Named views

For each project you can save, under a name, a set of the layout, the filters (status, place, tags, fields, assignees), the grouping (up to two levels) and what is shown, and switch to it with one key (Asana and local projects; not My Tasks, the inbox or GitHub Projects). They are kept in `views.toml` in the settings folder, the same file the CLI and MCP use ([Named views of a project](features.md#named-views-of-a-project)). Sort order, search words and collapsed groups are not part of a view.

- **`1`-`9`** switch to the N-th view (in the file's order; from the 10th on, choose it under "Views" in the window of `v`). The layout, filters, grouping and what is shown all become the view's (a view without a place: "both"); the search words go and the cursor goes to the top. The grouping is remembered per project, as when chosen with `v g`.
- The name of the current view is in the header. Changing what is shown with `f` or `v` after switching adds `*` (the view itself does not change). Pressing the same digit goes back to what was saved.
- Opening a project puts nothing in (moving in the sidebar does not change the filters).
- When a view's tag was deleted, or a field or person is not found, only that value is left out, and the status line says so ("Left out what view “By assignee” has that is not found (1 tag(s))"). The file is not changed.
- A digit with no views says "This project has no views"; one past the last view says "There is no view N".
- A [local project](#local-projects)'s view keeps the mode, the status filter and the columns (the due date only; [Views of a local project](features.md#views-of-a-local-project)). Tags, fields, assignees, grouping and the place are not part of it, and are not saved even when set (a local project always lists its local tasks). Switching to a local project's view leaves the place that you chose in Asana projects ("Local only" and the like) as they are.

**`v s`** opens the frame "Save to a view" (`tab` from the window of `v p`). `views.toml` is read again each time it opens and each time a digit is pressed, so views the CLI or MCP added show at once.

```
╭ Save to a view ────────────────────────╮
│ 1  By assignee                   List  │
│ 2  Overdue board                Board  │
│ 3  Urgent calendar           Calendar  │
│ 4  Name                        a new one │
│ enter save   e rename   d delete       │
╰────────────────────────────────────────╯
```

- `enter` on the bottom row asks for a name and saves what is shown (you are written as `me`). A name is at most 40 characters, without spaces at either end or control characters, and not one the project's views already have. A project has at most 20 views. While a [saved search](features.md#saved-searches) is shown, nothing can be saved (it has conditions a view cannot hold).
- `enter` on a view overwrites it with what is shown, after asking. The old content cannot be brought back. Values left out because they were not found (a deleted tag, ...) stay in the view.
- `e` renames a view, and `d` deletes it after asking. What is shown does not change.
- When `views.toml` cannot be read (not TOML, an unknown key, a value against the rules), the error is shown (the file's path and why), and nothing is saved or deleted. Saving rewrites the file, so comments written by hand are lost.
- A digit bound to another action in `[keys]` runs that action, and that digit no longer chooses a view.

#### Board

![The board. Sections are columns, and tasks are lined up as cards](../images/en/tui-board.png)

`v 2` (or `v v`) in a project shows a board with sections as columns.

Tasks line up as framed cards. A card holds, in this order: the name (wrapped onto a second line when it does not fit, and cut with `…` beyond that), the due date and the assignee (`Today · Taro Yamada`), then a chip, the tags and the fields' values (one after another, up to 2 lines). Lines with nothing in them are left out, so the height of a card depends on what it holds. The selected card has a bold border. A card to do has no `☐` (`✓` is a completed one, `⇡` one being sent).

```
┏━━━━━━━━━━━━━━━━━━━━━━━━┓  ← bold pink border (selected)
┃Fix the login wording   ┃
┃Today · Hanako Sato     ┃  ← due date (yellow today) · assignee
┃#wording High           ┃  ← tags (blue-green), fields' values
┗━━━━━━━━━━━━━━━━━━━━━━━━┛
╭────────────────────────╮  ← gold border (milestone)
│◆ First release         │
│Fri · Unassigned        │
╰────────────────────────╯
```

Card colors:

| Part | Color |
|---|---|
| Name | The terminal's text color |
| Due date | Yellow today, red overdue, dim otherwise. `No due date` when there is none |
| Assignee (after the due date) | Dim. `Unassigned` when there is none |
| A chip (`Approve`, `Reply` and so on) | As [right of the list](#right-of-the-list), one at most, before the tags |
| Tags (`#urgent`) | Blue-green (GitHub labels in the same color, without `#`) |
| Fields' values (`High`, `Estimate:3`) | The option's color for a single- or multi-select field, dim otherwise |
| Border | Gold for a milestone (`◆` before the name), purple for an approval task (its `[Pending]` mark too), blue for a local task among Asana tasks (`⌂` before the name; gold with `⌂ ◆` for a local milestone), gray for others (GitHub items included) |

- Completed tasks (`✓`) and tasks being sent (`⇡`) are dimmed (the due date, assignee, tags, fields, `◆` and approval mark). The border keeps its kind's color.
- The selected card's bold border is in its kind's color. Only gray cards turn pink (your `accent`, if you set one) when the board has the focus.
- The chip, the tags and the fields' values are packed from the left and move to the next line when they do not fit (up to 2 lines). What still does not fit is shown as `…` at the end.
- On terminals without colors (`NO_COLOR` and the like), a chip is shown as `[Approve]`. The kinds can be told by the marks `◆`, `[Pending]` and `⌂`.
- Cards that do not fit in a column are not drawn; how many are hidden below is on the column's last line (`↓ 4 more`), and how many above after the count at the right of its title (`12 ↑3`; `↓4` too when there is no room for that line). A page for `ctrl+f` and the like is the number of cards shown in the selected column.
- When a column is too low, lines are left out from the bottom (the second line of tags and fields → the first → due date and assignee → the name's second line). When the due date and the assignee do not fit side by side, only the due date is shown.
- When columns are too narrow (less than 8 characters inside) or the screen is too low (not even the 3 lines of a frame), the board is drawn one line per task. Widening the terminal brings the cards back without pressing anything.
- Cards are the default. `v l` switches back to one line per task (remembered).

| Key | Action |
|---|---|
| `h` / `l` | Move between columns |
| `0` / `$` | To the first / last column (the card stays) |
| `j` / `k` | Move between cards |
| `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u` | A page / half a page forward or back in the column |
| `[` / `]` | To the previous / next column |
| `m m` | Move the card to another column (choose it) |
| `{` / `}` | Narrower / wider columns (16 to 60 wide; remembered. Until you choose, they fit the screen, 4 columns at most) |
| `a` | Add to that column |

The keys of the verbs (`s`, `x`, `e`, `c`, `d`, `@` and so on) act on the chosen card. On an empty column, `e`, `d` and `m` act on its section. To change the section of a column with cards, find it with `space /` and "section".

##### What is shown

A card, and the second line of a task in the list, shows the assignee, the due date, the tags and fields. What they show can be chosen and ordered per project with `v p` (only with a project open).

- The items are "Assignee", "Due date", "Tags" ("Labels" in a GitHub Project) and the project's fields.
- Until you choose ("the default"), the assignee, the due date, the tags and the important fields (single- and multi-select fields marked important in Asana) are shown. Only the value is shown (`High`). A GitHub Project shows no fields.
- The assignee, the due date or the tags taken off are not shown on the cards nor one line per task (one line per task, the due date at the right goes when it is taken off, and a GitHub item's `@login` when the assignee is).

```
╭ View › What is shown ──────────── 4 ───╮
│ Back to the default                    │
│ [✓] Due date                           │
│ [✓] Assignee                           │
│ [✓] Tags                               │
│ [✓] Priority             single select │
│ [ ] Estimate             number        │
│ [ ] Team                 text          │
│ K J change the order                   │
╰────────────────────────────────────────╯
```

- The items shown (`[✓]`) come first in the order they are shown, then the items not shown (`[ ]`) in a fixed order (assignee, due date, tags, then the project's fields in its order). The dim text on the right is a field's type, and "important" for those the default shows.
- `enter` / `space` shows an item or takes it off. An item shown goes last. The chooser stays open and the screen behind it is drawn again at once. `s` (or `tab`) goes to the frame that [saves a view](#named-views), and `esc` closes it.
- **`K` / `shift+↑`** moves the item under the cursor one up, **`J` / `shift+↓`** one down. Only the items shown can be moved ("Only the shown items can be reordered" on another). While the chooser is searched with `/`, it says "Clear the search to reorder" and nothing moves. While you type after `/`, `J` and `K` are letters.
- **The mouse** reorders too: press a shown item's row, move up or down, and let go on the row to put it at; it moves there and is written once. While you drag, the help line says "Release to put it here · esc to cancel", and `esc` puts the order back (the chooser stays open). Pressing an item not shown only moves the cursor, and letting go where you pressed changes nothing. Nothing moves while the chooser is searched with `/`. The mouse is taken only while this chooser is open: elsewhere the terminal's own selection of text works as usual.
- The fields are shown when they have a value, whatever their type, in their order: a single- or multi-select field (on GitHub, single select and iteration) as its value, others as `name:value` (e.g. `High Estimate:3`; one line per task with `v l`, `[High] Estimate:3`). Up to 30 fields can be shown.
- "Back to the default" drops the choice (shown only when you have chosen). "Column width back to automatic" is shown only on the board when you chose a width with `{` / `}`.
- In a GitHub Project, the due date field cannot be chosen (the card shows it as the due date). A local project has the assignee, the due date and the tags only. A field no longer in the project is not shown, and goes from the choice the next time you change it.
- The choice is remembered per project on this computer. The list shows the same items on the second line, joined with ` · `; one line per task with `v l`, as columns after the name (see "The list's columns" below).

###### The list's columns

This is a project's list one line per task (`v l`); the default two lines have the items on the second line, not in columns. The items shown are columns after the name, in the order they are chosen (one column per field).

```
☐ Review the API design [waits 1] ▸2   @Sato      12/18   urgent  external +1   [High]   Estimate:3
☐ ◆ First release                      @Suzuki    Today                         [Mid]
☑ Login screen                         @Sato      12/01   UI                             Estimate:1
```

- The assignee is `@name` (a GitHub item's `@login`s) up to 14 wide, the due date 7 to 10 wide on the right, the tags as chips on one line up to 24 wide (`+n` for those that do not fit), and a field `[value]` or `name:value` up to 16 wide. Longer ones are cut with `…`.
- A column is as wide as its longest value among the list's tasks (the tasks of folded sections count too, so opening one does not move the columns). A column no task has a value for is not shown.
- Colors: the assignee teal; the due date yellow today, red past, dim otherwise; the tags on their colors (gray for a tag without one and a GitHub label); the fields gray. A done task and a local task being sent have every column dim. On a terminal without colors the tags are `#urgent`. The selected row keeps its colors and its columns in the same places.
- A row with columns does not put an important field's `[High]` or a GitHub item's assignees and labels after the name (the columns show them; nor those taken off). The iteration stays after the name unless it is a column. An outsider's item's `ext` and the other marks (an approval's mark, the pull requests' mark, `↑`, the number of subtasks and so on) stay as before. Who changed a local task and when is right after the name, before the columns.
- In a narrow list the name keeps 20 and the last columns are left out. To keep the due date, put it first with `v p`.
- Only the lists of projects (Asana, a GitHub Project, a local project) show columns. My Tasks, Recent, the inbox, a saved search, typed search words and the timeline show the due date at the right and `[High]` after the name, as before.
- In a [local project](#local-projects), `v p` lists the due date only (its tasks have no assignee, tags or fields). Opening it does not rewrite the project's choice (an assignee or tags chosen before are just not shown; turning the due date on or off with `v p` makes the choice the due date only).
- When a [named view](#named-views) is chosen and has columns (`columns`), its items are shown. The window's title names the view, and changing them with `v p` puts `*` on the view's name (they are not written to this computer's settings; overwriting it with `v s` saves them in the view). "Follow the project's choice" at the top stops using the view's items. When the chosen view has no columns, `v p` changes the project's choice; "Give this view its own choice" at the top makes the items shown the view's.

Local tasks placed in an Asana project line up after the Asana tasks in each section, with `⌂` at the start of the row (on the board, at the start of the card). Moving them to another section with `m m` keeps them local ("Moved the local task to "Paperwork" (not sent to Asana)"). When a section is removed or can no longer be seen in Asana, only those tasks appear under the heading / in the column "⌂ Section not found (was: name)" at the end. Tasks cannot be moved into that column (they can be moved from it to another column).

When you change the grouping with `v g`, the list headings and the board columns become the values of a single-select custom field, or assignees (tasks without a value go in "Not set" at the end). Meanwhile `m m` changes that value or assignee, and what is done to a section on its heading (add, rename, move, delete) cannot be used.

##### Two levels of grouping

In an Asana project, `v g` can choose up to two levels (assignee → priority, section → assignee, a field → another field, and so on).

- `enter` in the list of `v g` (the first level) shows the list of the second ("Group by (second level: inside Assignee)"). "No second level" at the top keeps one level; another one makes two. What the first level groups by is not offered. `enter` there remembers the choice; `esc` leaves it as it was. Local projects and GitHub Projects have one level only.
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

- `m m` ("Change a grouped value" in the window) first asks which level to change ("Level 1: Assignee", "Level 2: Priority"; the cursor starts on level 1). Then it shows the same list as with one level for that level (sections, the field's values, or assignees). Only the chosen level's value changes; the other level's stays. With marks, it acts on the marked tasks after the confirmation. Pressed on a heading with no marks, it opens nothing and says so in the status line.
- `V` on a second-level heading marks its group; on a first-level heading, every visible task under it. Tasks inside collapsed groups are not marked.
- What is done to a section on its heading (`a`, `e`, `m`, `d`) works only when the first level is sections, on the section of the first-level heading the cursor is on. When the first level is not sections, it does not work even if the second level is.

The board uses the first level only for its columns (the status line says "[Group: Assignee (board: first level only)]"). `m m` changes the first level's value. The timeline indents the headings as the list does.

#### Timeline

![The timeline. Tasks on the left, bars along a horizontal date axis on the right, and a vertical line at today](../images/en/tui-timeline.png)

`v 3` in a project lines up sections and tasks in the same order as the list, and draws a Gantt chart with dates across on the right. The assignee is right after the bar, and the number of tasks without a due date is at the bottom.

| What you see | Meaning |
|---|---|
| A bar | From the start date to the due date (only the due date if there is no start date). Blue and green take turns by heading, and the chosen task is purple |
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
| `[` / `]` | To the previous / next period, by as many days as are shown |
| `{` / `}` | Change the width of a day (when narrow, only Mondays have a date) |
| `.` | Back to today |
| `(` / `)` | To the start of the current (previous) / next section |
| `enter` | Open the detail full screen (also `l` on a task with no subtasks, or one already open) |
| `s s`, `m`, `x`, `e`, `V` and so on | The list's keys work as they are |

- It opens from 3 days before today, as wide as the screen. If the chosen task's bar is outside the range, it moves there by itself.

> [!NOTE]
> For now it is only for looking; you cannot change dates by dragging bars.

#### Calendar

![The calendar. A month view, with task names on days with due dates](../images/en/tui-calendar.png)

Shows tasks with due dates by month. `v 4` opens it. Milestones have `◆` and local tasks `⌂`. While the filter is "Open", completed tasks are not shown.

| Key | Action |
|---|---|
| `h` / `l` | Previous day / next day |
| `j` / `k` | Next week / previous week |
| `[` / `]` | Previous month / next month |
| `.` | Today |
| `enter` | The tasks of that day (choosing one opens its detail) |
| `a` | Add a task due on that day |

### 4 Change many at once

#### Bulk actions

![The task list with 3 tasks marked. Marked tasks have ● on their left, and the right pane lists them and the keys that act on them](../images/en/tui-bulk.png)

With marks, the keys you use on one task act on all of them. There are no keys to learn only for bulk actions.

1. Put marks (`●`) on them.

   | Key | How it marks |
   |---|---|
   | `V` | Marks the task under the cursor (unmarks it if marked) and moves to the next. On a heading, all visible tasks in it |
   | `shift+↓` / `shift+↑` | Marks the task under the cursor and the task it moves to below / above. Holding it marks a range |
   | `*` | Marks all tasks shown (unmarks them if all are marked) |
   | `esc` | Removes all marks |

2. Press one of these. The right pane shows the marks and these keys too.

   | Key | On the marked tasks |
   |---|---|
   | `s` | [Set a field](#editing-fields) |
   | `m` | Move them (section, project, parent task and so on) |
   | `x` | Complete (if all are completed, mark them incomplete again) |
   | `d` | Delete (a reference listed in a local project is only taken off) |
   | `@` | [Ask the agent](#asking-an-agent) about the N tasks (up to 20) |
   | `o` | Copy the URLs, links or gids of all of them |

3. A window shows what changes, before and after. `enter` decides, `esc` goes back. The changes are queued one by one as changes not sent yet, so this works offline too.

```
╭ Change the due date to 12/25 (Fri)? ─────────────────────────╮
│ Task                          Now          Then              │
│ Fix the login text            12/22 (Tue)  12/25 (Fri)       │
│ Decide the top page           12/25 (Fri)  Same (not sent)   │
│ 1 will be sent. Until then it can be cancelled in Unsent.    │
╰──────────────────────────────────────────────────────────────╯
```

- With marks it asks even for one task. Tasks that already have the value are not sent.
- The marks of what was done come off; those of what could not be done stay. The count and reasons are on the bottom line. Changes queued on a task with a conflict (waiting to be resolved under [Unsent](#changes-not-sent-yet-and-conflicts)) are not sent until it is resolved, so that count is shown too.
- GitHub items and tasks being sent are left out of a deletion, with their number.
- The inbox and what is waiting take marks too (in the inbox, `x` marks them read).

##### Editing fields

![After marking 3 tasks and pressing s. The fields are listed, with "differs in 3" or the current value on the right](../images/en/tui-bulk-edit.png)

`s` opens the window of fields; choose a field, then a value. Without marks, the task under the cursor is changed at once (without asking).

| Key | Field |
|---|---|
| `s` / `a` / `t` / `b` / `m` | Due date / assignee / tags / start date / section |
| `1`-`9` | The project's custom fields (from the 10th on, `↑` / `↓` or `/`) |
| `w` / `l` / `k` | Followers / like / type (like and type on one task only) |
| `u` | Status (only with a custom type's status or an approval's state) |
| `x` | Completed / incomplete (to make mixed marks the same) |

- The due date is chosen from today, tomorrow, Friday this week, Monday next week, a date you type, and none.
- If the marked tasks all have the same value it is shown; if not, "differs in 3".
- Multi select **replaces** the values with the chosen ones (not add or remove; other values are removed). Choose options with `enter` / `space`, and decide with "→ Replace with the values chosen". "(clear)" removes them all.
- The start date is dim when the plan does not have it. It cannot be set on tasks without a due date, so those are counted with the reason.
- For a text field, `tab` in the input chooses to replace the text or to add to its end ([Custom fields](#custom-fields)).
- In My Tasks and the like, when the marked tasks are not all in one project, sections and custom fields cannot be chosen (the reason is shown). Open the project first.
- Bulk edits do not create new tags or options (they can be created on one task).
- When only local tasks are marked, the assignee is their own (me / AI / not set). When mixed, it applies to the Asana tasks only, and the confirmation says the local ones were left out.

> [!NOTE]
> Marks on tasks that are no longer visible in the list because of search, filters, collapsing or reloading are removed, so tasks you cannot see are not changed. Marks have no effect on the board, the calendar and the detail, which act on one task.
>
> Some terminals use `shift+↑` / `shift+↓` themselves (macOS's Terminal.app and others). In that case, press `V` again and again.

### 5 Move things

#### Confirming send, copy and move

![The send confirmation, "Send it to Asana?". It shows where it goes, who sees it, what is sent and what stays; the choices are Cancel, Send, Send it with its comments, and Edit, then send](../images/en/tui-send.png)

`m` opens the window "Move".

| Key | Action |
|---|---|
| `m` | To another section (`m m`; when grouped by assignee and the like, change that value) |
| `p` | To another project (an Asana task is added to or removed from projects, a local task goes to a local project) |
| `j` / `k` | Down / up here ([Moving a task up and down](#moving-a-task-up-and-down)) |
| `o` | Change the parent |
| `u` | Send to Asana (local tasks only) |
| `g` | Send to a GitHub Project (local tasks only) |
| `l` | Copy to Local (Asana tasks only) |

What cannot be used is dim, with the reason. `u` and `g` work on one task at a time. On a local project in the sidebar, `m` sends the whole project. Sending and copying always go through one of the confirmations below. Every one starts on "Cancel".

| What is selected | Flow | Choices in the confirmation |
|---|---|---|
| A local task | The destination (★ My Tasks or an Asana project) → the section (when there are 2 or more) → "Send it to Asana?" | Cancel / Send / Send it with its N comments / Edit, then send |
| A local task (placed in an Asana project, or attached to an Asana task) | "Send it to Asana?" without asking for the destination (to where it was placed, with its subtasks) | Cancel / Send / Send it with its N comments / Send the values too (put the subtasks in "X" too) |
| A local task (destination: a GitHub Project) | The form (a draft, or an Issue in a repository of the `repos` setting; only when there is `repos`) → Status (when the Project has Status) → "Send it to GitHub?" | Cancel / Send |
| A local project (sidebar) | The team (when there are 2 or more) → "Send it to Asana?" (online only) | Cancel / Send / Send it with its N comments / Put the references in too (a switch; when Asana tasks are listed in it) |
| An Asana task | Fetch it from Asana again (when online) → "Copy it here?" | Cancel / Copy it here (keep it in Asana) / Move it here (delete it from Asana) / ⌂ List in a local project |
| A reference's row in a local project | "Copy it here?" (no move) | Cancel / Copy it here / ⌂ List in a local project / ⇢ Take it off this project |

- The send confirmation shows the destination, how many people see it, the number of subtasks sent along (for a project, the number of tasks), the number of comments that stay local, and "Once sent, the Asana members see it, and it leaves here." "Send it with its N comments" can be chosen only when there are comments. When what is sent has a word of the setting `[local] send_warn_words`, a red line such as `! "internal" is in the notes; 1 more word` is shown (it only tells you; [Choosing the words](setup.md#words-to-be-warned-about-before-sending-optional)). "Edit, then send" (`e`) opens the editor and comes back to the same confirmation (saving alone does not send it).
- If the task is a milestone, "◆ It is sent as a milestone." is shown; if some subtasks are milestones, "Its 3 subtasks are sent too (milestones: 1)." The type is kept in Asana.
- Local custom field values that are not sent (the destination does not have them, the options cannot be used and so on) are shown under "Local values not sent (kept in the notes)", and subtasks' values as "The local values of N subtasks are not sent but kept in their notes." Choosing "Send the values too (put the subtasks in "X" too)" adds the subtasks to that project too and sends the values.
- When the terminal is not tall enough, the confirmation's explanation is cut with "…", and the choices are kept.
- When some tasks of a local project could not be sent, `m u` again continues from where it stopped (if you changed the key, the message names that key).
- The copy confirmation shows what cannot be copied (attachments, assignee, tags, custom fields). It is copied to "⌂ Work notes" (to copy to another project, the CLI's `task copy-local --project`).
- "Move it here (delete it from Asana)" is shown only when the task could be fetched again online (so as not to delete in Asana subtasks the cache lacks). For a task that is also in other projects, it adds that it disappears from those too. Before it is sent, the deletion can be undone with `!`.
- Pressing `m u` on a task in "checking Asana" shows that it cannot be sent until the check is done, and why.
- "⌂ List in a local project" opens the chooser of the local project (those not sent; archived ones last; `✓` on those it is listed in), then of its section when it has 2 or more, and says "⇢ Listed "X" in desk / This week (not sent to Asana)". With Asana tasks marked, it lists them together. Choosing a project it is listed in moves it to the section ([listing by reference](local.md#listing-asana-tasks-by-reference)).
- In a local project, `m l` on an Asana task (a reference, or a subtask opened under one) does not offer "Move it here".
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
- Deleting a local task or project (`d`) shows "Delete it?", what will be removed (""Work notes" and 12 tasks"), and "It is not in Asana. What is deleted can be put back from "⌂ Local activity"". It cannot be deleted when it includes tasks being sent.

#### Moving a task up and down

In a list grouped by section, and on a board whose columns are sections, you can change the order of the tasks. `m j` moves the task down one, `m k` up one, and you are then moving it (`↕` at the start of the row).

| Key | Action |
|---|---|
| `j` / `k` (`↓` / `↑`) | Keep moving it down / up, one at a time |
| `enter` | Leave it there |
| `esc` | Put it back where it was |

- Until you settle it, only the screen changes and nothing is written. An Asana task moves in Asana's order, a local task in the local order.
- It moves within its section, one task at a time. To another section, use `m m`.
- When it cannot be used, its row in the window of `m` is dim, with the reason.

| Where it cannot be used | What to do |
|---|---|
| Grouped by assignee and the like, or on two levels | Group by section again with `v g` |
| My Tasks | Change the order in Asana |
| While searching or narrowed (by tag, assignee, due date, local only and so on) | Stop narrowing (switching between incomplete and all tasks is fine) |
| In the detail, the tabs of `!`, the timeline | Move it in its project's list |
| The calendar | `m` moves the task to another day there. Move it in its project's list |
| Subtasks, Asana tasks listed by reference, GitHub Items | They cannot be moved |

- Tasks whose place is not known yet are at the end of the list. They cannot be moved until a sync, and no task can be moved below them.
- If the order changes while you are moving (by a sync, for example), "The order changed meanwhile, so it was not moved" is shown and nothing is written. Move it again.

#### Local projects

![The local project "Work notes". The subtasks of the task AI made are open, with AI·2m and the like on their second line; "API migration plan", on its way to Asana, says "→ Mobile app v2 (sending)"](../images/en/tui-local.png)

Opened by choosing it in the "⌂ Local" part of the sidebar. These are [local-only tasks](local.md), never sent to Asana.

- Adding (`a`), completing (`x`), editing (`e`), setting a field (`s`), moving (`m`; to local sections and projects), comments (`c`), deleting (`d`), the view (`v`), bulk actions and what is done to a section on its heading work as in Asana projects. A project is deleted with `d` in the sidebar, and archived with `space p x` (offline too).
- Grouping (`v g`) is by section only (local tasks have no assignees or custom fields). Local tasks placed in an Asana project can have local values for that project's fields ([Custom field values](local.md#custom-field-values)). They can be changed on the field rows of the detail, with `s`, and in board columns, and are not sent to Asana.
- Descriptions and comments are kept as Markdown, and drawn as Markdown in the detail. Comments you wrote in the TUI can be rewritten with `e` and deleted with `d`, and those of other writers (AI, the CLI) only deleted ([the rule](local.md#who-can-edit-and-delete-local-comments); deleted comments can be restored from "[local activity](#local-activity)"). When a rewrite or comment cannot be saved because, for example, AI deleted the task meanwhile, what you wrote is kept in a file and its location is shown.
- The editor (`e`) does not show the assignee line.
- A local task can be a [milestone](local.md#milestones) too. Its name starts with a gold `◆`. Put `type:milestone` at the end in quick add to create one, or press `s k` to change it later. The chooser has "Task" and "Milestone" only, and the line below says "A local task can be a task or a milestone only". Trying to make a task with a start date a milestone is refused and changes nothing (remove the start date first).
- `m u` sends it to Asana, and `m g` to a GitHub Project ([Confirming send, copy and move](#confirming-send-copy-and-move)).
- The Asana tasks [listed in it by reference](local.md#listing-asana-tasks-by-reference) follow the local tasks of each section, marked `⇢`. The calendar and the timeline show them by their Asana due dates. `f`'s "where" shows the local tasks only or the references only (kept apart from the Asana projects' where).
- On a reference's row, `m m` only moves its section (nothing is sent to Asana). `d` asks "Take "X" off this project? The Asana task does not change." and takes it off. Completing, the due date and the other edits go to the Asana task. With marked rows of both kinds, `m m` moves the local tasks, changes the references' section, and tells that the Asana subtasks opened under them were left out.
- On an Asana subtask opened under a reference, `m m` refuses ("An Asana subtask cannot be moved here"); `d` is Asana's delete, asked with "It is deleted in Asana".
- On a reference `(not found in Asana)`, only taking it off (`d`), moving its section (`m m`) and `enter` (fetching it again, online) work; the other keys say "The Asana task is not found".
- What a local task cannot have (tags, followers, likes and so on) is dim in the window of `s`, with the reason. What only Asana has, such as duplicating, attaching, time tracking and members, is not in the window of `space` or the help. On local tasks placed in an Asana project, fields and filtering by field can be used, and the detail shows custom fields too.
- When the marked tasks mix local and Asana tasks, actions apply only to those they can, and the number skipped is shown. Setting a field with `s` applies to local tasks placed in an Asana project as local values, and the confirmation says apart how many are sent and how many are not (tasks of local projects are skipped).
- `enter` on a task being sent (`⇡`; also shown on board cards) opens the Asana task it is being sent to. `x`, `e`, `m m` and so on are refused, as it is being sent to Asana. Once sent, it leaves the list. If its detail is open when sending finishes, it switches to the Asana task it was sent to.
- On board cards, a task in "checking Asana" has `checking` after its name.
- When AI or the CLI changes local data, the sidebar, list and detail are read again within 2 seconds, and the bottom line shows "AI changed 3 local tasks" for 5 seconds (for changes by a sync, "The sync changed 1 local task"; when projects or sections changed too, "N local items"). The TUI's own changes are not counted. When AI deletes the task whose detail is open, "This task is no longer here: another screen or an AI deleted it …" is shown.
- If AI changed the same task while you were writing in the editor (`e`), your content is saved, AI's content is kept in `backups/desk-overwritten.jsonl`, and "Overwrote the AI's change (kept in backups)" is shown.

### 6 Decide what AI wrote

#### Awaiting approval

When AI's writes must be approved before they are sent (`[write] approval = "required"`, `asagao mcp --require-approval`, the CLI's `--require-approval`, `ASAGAO_REQUIRE_APPROVAL`, [Setup](setup.md#approve-ais-writes-before-they-are-sent-optional)), AI's writes are not sent but queued in the tab "To approve" of `!`. The tasks a change awaiting approval changes get the chip `Approve` in the list, and the detail says which fields AI wants to change.

When the terminal is 20 lines high or more, the tab "To approve" is split: the approvals above, and what the chosen one holds below (in the order it is sent). `j` / `k` move between them, and what is below follows.

```
╭──────────────────────────────────────────────────────────────────────────╮
│ [To approve 3]  To reply 2   AI is waiting 1   Not sent 3                │
│ │ ☐ Build the header and footer                                   held   │
│ │   cli:agent · Today 14:19 · The due date changed in Asana since        │
│ ┃ ☐ Fix the button text                                       4 fields   │
│ ┃   cli:agent · Today 14:31 · Website                                    │
╰──────────────────────────────────────────────────────────────────────────╯
╭ What it changes ───────────────────────────────────────────── 4 fields ──╮
│ Name         Fix the button text → Fix the login text                    │
│ Due date     12/25 (Fri) → 12/22 (Tue)                                   │
│ Description  1 line removed · 2 added                                    │
│              Make the login screen's text the same everywhere.           │
│            - The button says "Submit".                                   │
│            + The button says "Log in" instead of "Submit".               │
│            + The English screen says "Sign in".                          │
│ ↓ 5 more lines  ctrl+d scrolls                                           │
╰──────────────────────────────────────────────────────────────────────────╯
 y approve   e change   x discard   V mark   tab next tab   ? help
```

- The oldest is first. A task goes by its name in Asana now (even when an approval renames it, AI's name for it is not used).
- The size of the upper pane follows the terminal's height: 5 approvals (two lines each) at 40 lines or more, 3 at 30 to 39, 3 of one line each at 20 to 29; the rest shows what one holds. When that is too low, the next smaller form is used; below 20 lines the section is not split, and shows the list alone (`enter` for the full screen).
- An approval's first line has its summary and, on the right, its state's chip (held and failed in red, a sent one dim as "sent") and, once read, how many fields it changes (`4 fields`). The second line has who wrote it and when (and why it is held or failed, in red). One marked with `V` gets `●`.
- What is below is read again from Asana (the values before) once the cursor stops ("Reading…" meanwhile). No line is left out: what does not fit scrolls with `ctrl+d` / `ctrl+u`.
- Differences: a short field is one line "before → after", the changed characters of before on red and of after on green. A long field (with line breaks, or too wide for a line) is "N lines removed · M added" and then the lines' difference: unchanged lines dim, removed lines with `- ` in red, added lines with `+ ` in green, the characters changed in them on a background. An empty before is `(none) → after`.
- A description is shown once, as Markdown, from the rich text that is sent to Asana. When the plain description queued with it says something else, both are shown, and the one sent is marked "Description (rich text; this one is sent)". Where the links of a description or a text go is on the "Links" line, and whom it mentions on the "Mentions" line, by name and gid. In the text itself a mention is `@name`, or the gid when the cache has no name for it or the name could be taken for something else. When the Markdown cannot say all of the HTML, the HTML sent is shown as it is too. Projects and sections are `name (gid)`, and a field asagao does not know is shown by its key.
- On a terminal without colors, the `- ` and `+ ` at the head of the lines and the marks around changed characters (`[-…-]` removed, `{+…+}` added) tell them. When a value holds one of these marks, its pair is not marked (so that an agent cannot copy the marks to make what does not change look changed).
- Working out a difference is bounded. When the values are too big to compare (a value over 5,000 lines or 256 KiB, too many changes and so on), it says "Too large to compare: the before and the after are shown as they are" and shows every line before as removed and every line after as added. Characters are colored by line only for long values (over 2,000 characters) and for the fields left when the work runs over its limit.
- Unchanged lines are shown only within 3 lines of a change; the rest of a run of them is one line "… N lines unchanged" (so the changed lines come first).
- The difference of one field is drawn in up to 2,000 lines (counted as wrapped); past them, only "… N more lines" is shown (N: the lines of the difference not shown). When a changed line is among those not shown, `y` on the list does not approve it and the bottom line says "Too large to show it all: not approved here. …". In the full screen (`enter`), a warning that does not scroll away is shown at the top, and `y` approves it. `asagao approval show <ID>` shows all of it.

| Key | Action |
|---|---|
| `j` / `k` | Move between approvals (what is below follows) |
| `ctrl+d` / `ctrl+u` | Scroll what is below |
| `enter` | See it full screen. The values before are read again from Asana (if they cannot be, the cached ones, with the reason in the heading). For one sent, the values read after sending |
| `y` | Approve; it is sent at once. One you moved to with a key and whose content is shown below is approved as it is. While it is being read, when it could not be read, is older than 5 minutes, or was changed by you, its content is read again and shown full screen, and `y` again approves it. If it changed while you looked, it is not approved but opened again |
| `e` | [Change it](#changing-and-taking-out) before approving |
| `x` | Discard (`y` confirms). The cache is put back too |
| `V` / `*` | Mark / mark all. `y` shows the marked ones one by one full screen to approve, `x` discards all of them |
| `f` | Filter by lane (see "Filtering the approvals by lane" below) |
| `tab` | To the next tab |

Holding `y` down, or pressing it again and again, approves one only. For the next one, let go of `y` and wait a second before pressing it (a `y` before that is not taken). `y` in the table and on the unsent changes is the same.

Holding `enter` down after it answered a confirmation does nothing more once that closed (it does not open the task under it). `enter` let go and pressed again is taken; only the first one within 0.7 seconds of the closing is dropped, as it cannot be told from a repeat (where a key is set to repeat only after more than 0.7 seconds, a held `enter` is taken too).

The screen of the passkeys that approve in [asagao web](web.md) opens anywhere with `space w`: `a` registers one, `x` deletes one. When `[web_approval]` is off, it only says so.

##### Filtering the approvals by lane

Agents can give the approvals they queue a lane ([Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval): `asagao mcp --lane <lane>`, `ASAGAO_LANE`). The second line of each approval in the list starts with its lane (`prj-a · mcp:claude · 12/16 22:31`), and the change's heading shows `Lane prj-a` too.

- A [TUI given a lane](#giving-a-tui-a-lane-and-handing-it-places-by-its-lane) (`asagao --lane prj-a`) shows the approvals of `!` filtered by its lane. It says the lane it is filtered by and how many are hidden. A TUI without a lane shows all of them.
- `f` opens a chooser: `All`, this TUI's lane, the other lanes (by name) and `no lane`, each with how many.
- Changing the filter takes off the marks (no hidden approval is approved or discarded with them).
- When an approval cannot be approved because one queued earlier must be decided first, its ID and lane are named, with the key that shows all when the filter hides it.
- `asagao open --approval <ID>` of an approval the filter hides changes the filter to its lane (`All` when it has none), and the bottom line says "The filter is now prj-b". `asagao open --approvals [--approvals-lane <lane>]` opens the list filtered by `--approvals-lane`, else by this TUI's lane (a TUI without a lane keeps its filter).
- A lane is what the agent says of itself, unchecked. The filter only changes what is shown, never what may be approved.

##### Changing and taking out

Before approving, you can change the values of an agent's changes, add fields and lines, or take out fields and lines you do not want. `e` shows every field of the approval in one table. Each value is written as you decide it, only while the approval holds what was shown; when it changed while you looked, nothing is written and it is read again. After writing, it is read again and its fingerprint changes: `y` shows what is sent once more, and `y` again approves it. Until then nothing is sent to Asana.

```
╭ What is sent ────────────────────────────────────────────────────────────╮
│ Field       Now                  AI's proposal      Sent                 │
│ [1] Update the task  Fix the button text                                 │
│ Name        Fix the button text  Fix the login…     Fix the login…       │
│ Due date    12/25 (Fri)          12/22 (Tue)        12/24 (Thu)  changed by you │
│ Assignee    none                 none               Hanako Sato  added by you │
│ Start date  12/21 (Mon)          unchanged          unchanged            │
│ [2] Set a custom field  Fix the button text                              │
│ Priority    Medium               High               High                 │
│ + Add a change…                                                          │
╰──────────────────────────────────────────────────────────────────────────╯
╭ Due date  AI's proposal → Sent ──────────────────────────────────────────╮
│ 12/22 (Tue) → 12/24 (Thu)                                                │
╰──────────────────────────────────────────────────────────────────────────╯
 y check, then approve   enter change value   e all in editor   x leave field out   esc back   ? help
```

| Key | Action |
|---|---|
| `enter` | Change the field's value; add a dim one (`unchanged`). On `+ Add a change…`, add a change to the same task (a tag, a follower, a project, a custom field, …) |
| `e` | Write the text, date and yes/no fields together in the editor |
| `x` | Leave the field out (only a field the line can go without); again puts AI's value back. On a heading `[n]`, take the change out (what goes with it is listed, `y` confirms); again puts it back |
| `y` | Show what is sent, and approve it |
| `esc` | Back to the list (your changes stay) |

- What can be changed: the fields of a task's line (creating, updating, moving, changing the parent, projects, tags, followers, dependencies, custom fields), the text of a comment, and the fields of the lines of a project (description, owner, start and due dates, color), a brief (title, text), a status update (title, text, status), a section (name, position), a tag (name, color), a field option's name, a My Tasks section, a time entry (minutes, date) and GitHub (a field's value; a draft's or Issue's title, body and repository). You change a name, a date, a number or a short text on one line in place, a description or text in `$EDITOR`, and turns completed and the like. An assignee, a project, a section, a task, a tag, a type, an approval status, a custom type and its status, a field's option, a color, a status, a GitHub single select or iteration, and a repository are chosen from a list of what the cache has (colors and statuses are fixed lists; typing narrows it; the task list shows first the tasks this approval creates, as `[1] v1.0 (created by this approval)`). Minutes can be written as `1h30m` too. The marker at the end of a GitHub body (`<!-- asagao:send:… -->`) is not shown in the editor and is put back on saving (markers written in are dropped). GitHub lines cannot be changed once the gh login has changed. `E` writes the texts, dates and truth values all in the editor. `s` saves them all at once, `esc` leaves without saving. Dates take `tomorrow` or `+3d` too.
- A change added asks its values one by one and is added as the approval's last number. Only the tasks the approval changes or creates take them, and an approval holds 100 lines at most.
- When fields no longer go together (a created task's project changed, and its section or custom field is not the new project's, …), saving is refused and the fields to choose again say "choose again": choose them again, or make them not sent with `x`, and save. A person of another workspace, the task itself or a cycle as the parent, a task created outside the approval, and an option that cannot be used are refused.
- When the editor's file cannot be read (a field added or removed, not of its form, over 256 KiB), the file is kept and its place shown: open it again with `e` and fix it.
- A changed line shows `✎ changed` and the AI's value of each field changed (for a description or text, only "the difference from AI's …"; the frame under the table shows it, and `v` in the full screen). A field not sent shows "✎ … is not sent (AI's value …)", a field added "+ … was added by you", and a line added has "+ added by you" in its heading. The top says who changed it and when, the fingerprint line says "(changed by the change)", and the list's line has `✎`.
- When taking out, it says apart the lines of the same group ("[4] of group v1") and the lines naming a task the line creates ("[2], which name it"). Taking out a line that adds a custom field to a project also takes out, as lines that name it, the lines that set a value of that field (they stay when the task has the field by another project too). Changing and taking out are refused when something outside the approval is concerned (a local subtask, another approval's line, …), when a line may have reached Asana (`may have been sent`), or when a later change is stacked on the same field. The lines taken out are listed above the fingerprint as "Taken out".
- Lines taken out stay dim in the table. Putting one back also puts back those taken out with it (the same group, those naming it), with their values and changes as they were. A line a person added goes when taken out (it cannot be put back).

- A batch's approval (an agent's `write_batch` or `batch run`) shows its reason first, in a frame headed by the writer's name ("Why approve these": the agent's words, not checked by asagao). Each line starts with `│`, invisible characters shown as `⟨U+…⟩`. The content below shows 3 lines of it; read the rest in the full screen (`enter`). The list's second line has the number of entries and, at 30 lines high or more, the reason's first line, faint.
- Each change has its number in the approval (`[n]`) and, when it has one, its group (`group v1`: when the user takes one line out, the group's other lines go out too). A batch stopped on the way (failed or held) shows `sent 2/5` in the list and the full screen, `sent` on the lines sent, and `may have been sent` on those stopped while sent.
- A batch that failed to be built (`build failed`, never approved) can only be discarded. When discarding it with `x` would also remove what is not the approval's (a local subtask, another approval's line, ...), those are named first and `y` confirms. What was added under a local task on its way to Asana is not removed: it goes back to local with the task, and is listed under a heading of its own.
- Everything it holds is shown in full, never cut. Control characters, characters that change the direction of text and invisible ones are shown as their code, such as `⟨U+202E⟩`. So are U+2800, which looks like a space, and U+3000 and U+00A0 at the ends of a line; the U+200D that joins emoji stays as it is. Links show where they go; mentions, assignees and workspaces show their cached name and gid. The values of custom fields and GitHub fields are those that are sent: a number is not rounded (`0.49 (≈ 0)` when the field shows another), an option or a person has its name and gid.
- While an approval queued earlier on the same field is not decided (awaiting, held or failed), a later one cannot be approved (the ID to decide first is shown). Discarding the earlier one makes the later one's value before again from Asana's.
- When you edit a field awaiting approval yourself, the input starts from Asana's value now (not the AI's). So do the "Now" and "After" of an append to a text field.
- A task awaiting approval is not counted as `pending` (not sent yet) in `--json` and MCP; it has `awaiting_approval: true`.
- When you register a passkey (`space w` then `a`), the registration page opens in the browser. When the TUI asks whether the system's Touch ID (fingerprint) dialog appeared and you touched it, press `y` only if so. While registering, turn off browser automation extensions and remote debugging ([asagao web](web.md#register-tui)).

#### Changes not sent yet and conflicts

![The tab Not sent. Conflicts, failures and unsent changes, two lines each, with the keys that act on each under it. A conflict shows your value and Asana's, a failure its reason](../images/en/tui-outbox.png)

The tab "Not sent" of `!` lists the changes not sent to Asana yet. How it works is in [Sync and offline](sync.md#offline-edits).

```
╭──────────────────────────────────────────────────────────────────────────╮
│  To approve 3   To reply 2   AI is waiting 1  [Not sent 3]               │
│ ┃ ☐ Decide the top page                                       Conflict   │
│ ┃   Set the due date to 12/24 · Today 13:55                              │
│    Ours  12/24 (Thu)   Asana  12/25 (Fri)  changed by Taro Yamada, 13:58 │
│    y Send ours (12/24)   e Pick another day   x Drop ours, keep 12/25    │
│ │ ☐ Announce the launch                                         Failed   │
│ │   Rename to "Announce the launch (January)" · Today 11:20              │
│    403  You do not have the right to change this task                    │
│    y Send again   e Fix and send   x Cancel                              │
╰──────────────────────────────────────────────────────────────────────────╯
 y send   e fix   x drop   V mark   tab next tab   ? help
```

Each change takes two lines: the task it changes with its state's chip on the right, then, dim, what it changes and when. Conflicts and failures are counted in red in the header.

| Chip | State |
|---|---|
| `Unsent` (green) | Sent on the next sync |
| `Conflict` (red) | The same field also changed in Asana. The third line shows this side's ("here") and Asana's values, and the keys that settle it |
| `Failed` (red) | Asana did not accept it. The third line shows the reason in red |
| `Sending` (green) | Being sent now. Keys have no effect meanwhile |
| `Checking` (green) | A change whose sending is uncertain. On the next sync, Asana is checked: if it arrived the change is removed, and if not it is sent again (the third line says, dim, that nothing needs doing) |

- The values of a conflict are shown side by side, "here" and "Asana". When they do not fit on one line they are wrapped apart, both whole. When more than one field is in conflict, each is shown with its name.
- Control characters and characters that change the direction of text are never shown. Invisible characters (a soft hyphen and the like) are shown as their code, such as `⟨U+00AD⟩`, so that different values do not look the same.
- In the window that asks after `y` or `x`, a value that does not fit is shown from a little before where the two first differ (with `…` before it).
- Recently discarded changes are listed under the items, dim, with neither background nor bar.

| Key | Action |
|---|---|
| `y` | Send: a conflict sends your value (it overwrites Asana's, so it asks and `enter` answers; `y` does not), a failure is sent again, and before sending, that one change (or the marked ones) is sent now |
| `r` | Send everything not sent yet (a sync) |
| `e` | Fix the value and send it (a change of one field, or a comment's text. Cancel other changes and make them again) |
| `x` | Drop: a conflict keeps Asana's value (GitHub's on a GitHub row), others are cancelled (`y` confirms) |
| `V` / `*` | Mark / mark all. `y` and `x` act on all that is marked. `y` lists them and asks first when a conflict or one that cannot be sent is among them (`enter` answers), `x` always |
| `enter` | Open the task's detail |
| `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u` | Scroll by a page / half a page |
| `tab` | To the next tab |
| `esc` / `!` | Close |

The bottom line shows only the keys that work on the chosen change.

Sending just one with `y` works like this.

- What must go before it (creating its task, for example) is sent with it, and is shown under "Sent first" in the pane below. If that is in conflict, failed or awaiting approval, nothing is sent, and you are told what to settle first.
- At the end, the bottom line says how many were sent, how many went with them, and how many are left.
- **It does not hold the others back.** What was not sent goes with the next sync. Cancel a change you do not want to send with `x`.

Changes to the fields of GitHub Items, and comments on GitHub, are in the same list, with `◇` before the name. The keys are the same as on Asana's rows, and a row sent with `y` goes to GitHub at once. While sending to GitHub is stopped (no right to write, resting at a limit, the account changed), the reason is shown in red above the list ([When it cannot be sent](github.md#writing-changing-fields)).

Sending a local task to Asana lists it as "Create task "…"". Discarding it with `x` brings the task back to local, with the subtasks and comments added under it. The question says how many come back, and how many things local data cannot hold are taken off ([I sent it, but it came back to local](local.md#i-sent-it-but-it-came-back-to-local)).

### 7 Work with an agent

#### Asking an agent

![The window Ask the agent, with the scope, four set questions, a row to ask in your own words, whom to ask (an agent that is watching), and what it gets](../images/en/tui-ask.png)

`@` opens the window "Ask the agent". The question and the content of the scope are handed together to the agent in the `[agent]` setting (settings and limits are in [Using asagao from AI agents](agents.md#ask-an-agent-about-a-task-agent)). With neither `[agent]` nor an agent that watches, it says so. It cannot be used on GitHub Items and Projects. **The assignee is changed with `s a`.**

| Key | Action |
|---|---|
| `n` | What should I do next? |
| `m` | What work is missing? |
| `r` | What is likely to slip? |
| `s` | Sum up what has happened |
| `@` | Ask in my own words (an input opens; `@ @` starts it) |
| `c` | Go on with the last one (when there is a conversation about the same thing with the same scope) |
| `t` | Choose whom to ask (when [an agent watches](#asking-an-agent-that-is-watching)) |
| `tab` | Change the scope |
| `enter` | Ask (a letter only chooses its row) |

| Scope | What it gets |
|---|---|
| This task and below | The task and all the subtasks under it (up to 500) |
| This task | The task's details, comments, subtasks and parent |
| Whole project | The tasks directly in the task's first project (a local task: the project it is placed in) and the local tasks placed there (up to 1,000) |
| N marked | Each of the marked tasks (up to 20; not GitHub Items) |

It starts with "This task and below", with "N marked" when there are marks, and with "Whole project" in the sidebar and on a heading. The row "What it gets" says what is really handed over.

- The counts are counted from the cache. Above the limit, it says `(up to 500)` and so on.
- Opened from a project in the sidebar, the only scope is the project.
- What is asked about and the scope are fixed when the question is sent, and stay for the conversation. Even if a sync reorders the list, or another task is selected, while waiting, the conversation's heading and where `m` puts an answer do not change.
- If the details are being fetched, it asks once they are fetched (with the comments in the text). When Asana cannot be reached, it asks with the text saying it is the cache's content.

The screen that waits for the command in `[agent]` (keys other than Esc have no effect):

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

##### Asking an agent that is watching

When an agent watches asagao ([Asking an agent that is watching](agents.md#asking-an-agent-that-is-watching)), the window has the row `t`, "To": you can ask an agent's open session just as it is.

```
│ t  To                       ◉ AI claude-code  app  for 3m  2 more        │
│ What it gets  name, notes, subtasks, 2 comments                          │
├──────────────────────────────────────────────────────────────────────────┤
│ This AI has tools. Its writes to Asana wait for your approval            │
```

- At first it is a watching agent that fits, or else the command in `[agent]`. A TUI with a lane (`asagao --lane app`) chooses only agents of the same lane. Going on with a conversation, the agent that answered it comes first.
- `enter` on the row `t` opens a window to choose whom to ask. Agents of another lane or project are listed with the reason, and can be chosen. Those that are read-only or not waiting for requests cannot. The usual command in `[agent]` can be chosen too.
- Names, lanes and folders are what the agents say they are.
- An agent that watches has tools. The bottom of the window says whether its writes to Asana wait for your approval (from this TUI's settings only).

Once asked, a screen waits for the answer.

```
╭ Asking the agent ────────────────────────────────────────────────────────────╮
│ This task and below: Fix the login text                                      │
│ "What work is missing?"                                                      │
│ Given to  ◉ AI claude-code  app                                              │
│                                                                              │
│ ⠋ Waiting for it to be taken… 12s (expires after 10m)                        │
╰──────────────────────────────────────────────────────────────────────────────╯
 esc close, keep waiting   d cancel   @ ask another
```

| Key | Action |
|---|---|
| `esc` | Close and keep waiting. The request goes on, and the bottom line tells you when the answer comes |
| `d` | Cancel. Work already begun does not stop |
| `@` | Ask another in its place ("ask again" when it was given back or expired) |

- When the answer comes, it becomes the conversation screen, with `AI <name>` as who answered. Choosing proposals, putting the answer in the local thread and so on are the same as with an answer of `[agent]`.
- If it was closed, the bottom line says `AI claude-code answered "Fix the login text" (A)` and the header shows `answers 1`. While you are writing something, it tells you after that. The request goes on and its answer is kept even if you close the TUI.
- An agent may give a request back with a reason (`Given back`). A request expires when no one takes it for 10 minutes, or when no answer comes for 24 hours after it was taken. When nothing is heard from the agent, it says "It is gone".
- Requests still going on and answers you have not seen are at the top of [the list of conversations](#the-list-of-conversations), and under the task's name in its detail.

##### The conversation screen

When the answer comes back, the conversation screen is shown. A turn whose answer came back is kept locally on this computer as a conversation (not sent to Asana; 30 days, at most 200; [Using asagao from AI agents](agents.md)). Older turns are folded, and the current one is shown open.

```
╭ [This one 2]  All 5 ────────╮╭ What work is missing? ──────────────────────────╮
│ Turn 1  Yesterday 18:02     ││ Three things seem to be missing.                │
│ What should I do next?      ││ 1. The English text. No due date or assignee.   │
│                             ││ …                                               │
│ Turn 2  15:03               ││ * An agent's answer: check it before using it   │
│ What work is missing?       ││ ◆ 3 proposals  subtasks 2 · notes 1   enter choose │
╰─────────────────────────────╯╰─────────────────────────────────────────────────╯
 enter proposals   @ ask on   [ ] prev/next turn   o copy   tab all of them   ? help
```

Under 100 columns, older turns are folded and everything is in one column.

| Key | Action |
|---|---|
| `j` / `k`, `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u`, `g` | Move |
| `[` / `]` | Open the previous / next turn (the other keys act on the open one) |
| `enter` | [Pick proposals](#picking-proposals) in the open turn's answer; without any, it says so |
| `@` | Ask on, handing over the turns so far. Choosing anything but "Go on with the last one" in the window starts a new conversation |
| `o` | Copy the open turn's answer |
| `m` | Put the open turn's answer in the task's local conversation as your message (`tui`; not sent to Asana). Not when the scope is a project or marked tasks |
| `tab` / `A` | [The list of conversations](#the-list-of-conversations) |
| `esc` / `q` | Close (the conversation is kept: open it again from the list) |

- While the waiting screen or the conversation screen is open, the bottom line shows the keys that work there.
- The answer is shown as Markdown like comments, with "* An agent's answer: check it before using it" at the end. Terminal control characters are removed.
- A conversation holds at most 30 turns. After the 30th, start a new one.
- A turn that could not be asked (timeout, the command failed, stopped) shows the reason (and the end of standard error) in its place instead of the answer. It is not kept. `@` asks again (that turn is not handed to the next question).
- When the answer could not be kept, the turn says "This turn could not be kept in the conversation" (the next question does not get it). When the conversation was deleted or filled elsewhere (while waiting, say), the turn is kept in a new conversation, and it says so.
- The heading's name of what was asked about is the one in the cache now (else the one kept).
- Putting it with `m` shows "Put on the local notes (not sent to Asana)" and closes the conversation screen. For an Asana task, it opens [the ⌂ Local tab](#the-local-tab); for a local task, it shows in the detail's thread. Sending to Asana is only the usual action of choosing a message in the local thread and sending it ([with a confirmation](#sending-a-message-in-a-thread-to-asana)).
- When it cannot be put (the task was deleted and so on), the reason is shown without closing the conversation screen (the answer is not lost).
- One message in a local thread is up to 65,000 characters. Answers longer than that, and answers cut on the agent's side (64 KiB), are confirmed with "The answer was cut. Put it? (y/n)" before being put.

##### Picking proposals

`enter` on the conversation screen picks the proposals in the open turn's answer (the `asagao-proposals` block the agent is asked for; without one, the outermost list items) and makes them as local subtasks and notes (messages of local threads). Nothing is sent to Asana ([Local-only tasks](local.md#making-them-from-the-proposals-of-a-conversation-with-the-agent)). They can be sent to Asana later with `m`.

```
╭ Proposals ─────────────────────────────╮╭ Proposal 1 ────────────────────────╮
│ ┃ ☐ Fix the English text        accept ││ Fix the English text               │
│ ┃   subtask → ⌂ of Fix the login…      ││ Change "Submit" to "Sign in".      │
│ │ ☐ The help's picture is old          ││ Due       none                     │
│ │   note → ⌂ thread of Fix the login…  ││ Assignee  me                       │
╰────────────────────────────────────────╯╰────────────────────────────────────╯
 a accept   e fix   x drop   V mark   * mark all   ? help
```

| Key | Action |
|---|---|
| `j` / `k` | Move. The proposal's text is on the right (below on a narrow terminal) |
| `V` / `*` | Mark / mark all. A `✗` proposal (its place is not in what the conversation was about, or it is being made) cannot be marked |
| `a` | Accept: all the marked ones, or the one under the cursor. `y` confirms and makes them |
| `e` | Fix the name (the first line) and the text in the editor. It is remembered until asagao closes |
| `x` | Take it off this screen (it stays in the conversation, and is back when you open it again) |
| `enter` | The proposal in full |
| `esc` / `q` | Back to the conversation screen |

- In a conversation about marked tasks, a proposal that does not say which task it goes under is `✗` and cannot be chosen.
- A proposal made before is marked `made`. Making it again, the question adds "1 was made already: it is made again."
- `y` makes them, says "Made 2 (desk:…, desk:…)" with the gids made (and "Could not make 1: proposal 3: <reason>" for any that could not be made). When none is left, the task's detail opens (on ⌂ Local or its conversation). It is written as `tui`.
- Proposals taken from list items are all subtasks.
- The proposals of a turn that could not be kept cannot be made.

##### The list of conversations

`A` opens it: in the list, the detail and the sidebar, on the four tabs of [what is waiting](#what-is-waiting), and on the conversation screen (not on an approval in full, the table that changes one, or the proposals). `tab` on the conversation screen and `space g c` open it too.

In the list, the detail and the sidebar, `agent_chats` in `[keys]` changes `A` ([Appearance and key settings](#appearance-and-key-settings)). On what is waiting and on the conversation screen it is always `A`.

```
╭──────────────────────────────────────────────────────────────────────────╮
│  This one 2  [All 5]                                                     │
│ Watching  ◉ AI claude-code  app  for 3m                                  │
│ When             About                 Last question                     │
│ answered 15:06   Fix the login text    What work is missing?             │
│ waiting 2m       Decide the top page   What is likely to slip?           │
│ Yesterday 10:24  Decide the top page   What is likely to slip?           │
│ 12/19 09:40      Website               What work is missing?             │
│ Kept on this computer only                                               │
╰──────────────────────────────────────────────────────────────────────────╯
 enter open   / find   d delete   tab this one only   esc close   ? help
```

- At the top are the [agents watching](#asking-an-agent-that-is-watching) now, with their name, lane and since when (`2 more` for those there is no room for).
- Requests to them that are still going on, and results you have not seen, come first, with their state in the column of the time (`waiting 2m`, `busy 4m`, `answered 15:06`, `given back 14:40`, `Expired`, `gone`).
- Below are the conversations, newest first. The scope and the turns are shown only on a wide terminal (without requests, on a somewhat narrower one too). `/` finds by the name of what was asked about and the last question. The scope of a conversation about marked tasks is "N marked". The chosen line is shown by a thick bar and a background, as in the list.
- `enter` opens it on the conversation screen (with its last turn open). `@` there goes on with it. On a request, an answered one opens the conversation screen, any other the waiting screen. A result you opened counts as seen, and leaves the top.
- `d` asks "Delete this conversation (4 turns)? (y/n)" first. Deleted, it cannot be brought back (unlike local tasks, it is not shown in "⌂ Local activity"). On a request still going on, it cancels the request without asking, and one given back or expired is taken off the list.
- A conversation 30 days old goes when a turn is next added, not when the list is opened.

#### The Local tab

![The ⌂ Local tab in the detail of an Asana task: the local subtasks and your own message](../images/en/tui-local-tab.png)

The tab "⌂ Local" of an Asana task's detail shows the local subtasks and the conversation attached to it. Nothing there is sent to Asana, and nobody is notified.

| Key | Action |
|---|---|
| `j` / `k`, `g` / `G` | Choose a subtask or a message / to the first or last |
| `enter` | Show the chosen message in full / back to 20 lines |
| `ctrl+f` / `ctrl+b`, `ctrl+d` / `ctrl+u` | Scroll in a message longer than the screen |
| `a` | Add a local subtask |
| `c` | Write a message |
| `x` | On a subtask, complete / incomplete. On AI's message waiting for a reply, no reply needed |
| `e` | Edit the subtask, or your own (TUI) message. Other writers' messages cannot be edited |
| `m` | On a message, send it to the Asana task as your comment (with a confirmation; [below](#sending-a-message-in-a-thread-to-asana)). On a subtask, move it (`m p` to a local project, `m u` sends it to Asana) |
| `d` | Delete the chosen subtask or message (with a confirmation; it can be put back from "⌂ Local activity"). Anyone's message can be deleted |

- It opens on the newest message. A long message is shown up to 20 lines.
- Writing a message or adding a local subtask in the detail turns to this tab with what was added selected (the add window stays open for the next one).

- When AI or another process writes, it is read again within 2 seconds. If the bottom is selected, it moves to the new message.
- A sent message stays, and `→ Sent to Asana 15:06 (You)` is shown to the right of its line with who wrote it and when. While being sent, `⇡ Sending to Asana`; when it is unknown whether it arrived, `Checking whether Asana got it` (on the next sync, Asana is checked and matched); when Asana refused, `Could not send (it can be sent again)`. Sent messages cannot be fixed (fix the Asana comment). They can be deleted; the Asana comment stays.
- `m u` on a subtask sends it as a subtask of the Asana task it is attached to (with the tree below it; with a confirmation; [Confirming send, copy and move](#confirming-send-copy-and-move)).
- Field values that the place moved to with `m p` does not have are kept in "Fields it no longer has", and the bottom line says so.

##### Sending a message in a thread to Asana

Choosing a message and pressing `m` shows a confirmation.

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

### 8 Run a project

#### Project overview and brief

With a project chosen in the sidebar, the right side shows its overview (owner, dates, progress, latest status, brief, tasks per section). `space p o` shows it full screen.

| Key | Action |
|---|---|
| `e` | What to write: `s` a status, `b` the brief (made if there is none), `i` the description, owner, dates and color |
| `d` | Delete the brief (full screen; with a confirmation) |
| `@` | [Ask the agent](#asking-an-agent) about the whole project |
| `a` | Make a project (in the sidebar) |

`space p l` lists the statuses, `space p m` the members and `space p f` the custom fields.

All of them are queued even offline. The brief can also be created, rewritten and deleted with the CLI's `asagao project brief` and MCP's `update_project_brief`.

##### Matching when sending

Changes are queued in the outbox like other changes and sent on sync. When sending, the brief is compared with Asana's, and if it also changed in Asana while you were rewriting it (including being deleted or created separately), it is not overwritten but made a "conflict". Choose this side or Asana in "[changes not sent yet and conflicts](#changes-not-sent-yet-and-conflicts)" with `!`, or with `asagao outbox resolve`.

##### Writing the body

| How it is written | How it is handled |
|---|---|
| Markdown | Headings (`#` `##`), rules, and images (attached to the brief) can be used too |
| Markdown tables (a `\| a \| b \|` line and a `\| - \| - \|` line; a blank line is needed before) | Sent as an Asana table. The header row is sent as the first row too (Asana's tables have no header cells) |
| ` ```asana-html ` blocks | Tables and embeds (external media, milestones, goals) in Asana cannot be fully expressed in Markdown, so they are shown in Asana's HTML as they are. Leaving the block sends it back as it is, and the table's text can be fixed inside the block. Removing the block removes the table or embed too |

- When a block has tags or attributes Asana does not accept (`<p>`, an image with only `src` and so on), it is refused before being queued.

> [!NOTE]
> Asana treats the brief API as a preview. When Asana returns 402 (not in the plan), briefs are neither fetched nor written in that workspace for a day, and then it tries again. On a 403 (no permission for that project and so on), only that project's brief is treated as unreadable and unwritable, and changes are stopped with the reason (opening the overview again checks again).

#### Goals and portfolios

Opened with `space g g` (goals) / `space g f` (portfolios). They are read-only.

| List | What is shown | Opening with `enter` shows |
|---|---|---|
| Goals | Status, progress, period, owner | The description, and what supports it (subgoals, projects, portfolios, tasks) |
| Portfolios | The latest status | What is in it (projects and portfolios) |

| Key | Action |
|---|---|
| `enter` | Open a subgoal or portfolio (`esc` goes back). A project goes to that project, and a task opens its detail |
| `f` | Only the goals of periods that include today |
| `o` | Open in the browser |
| `tab` | Switch between goals and portfolios |
| `r` | Fetch again |

- When opened online, they are fetched from Asana again; offline, what was fetched before is shown.
- Because of the rules of Asana's API, only portfolios you own are listed.

> [!NOTE]
> When the workspace's plan does not have them (Asana returned 402), they are hidden from the menu for a day, and then it tries again (upgrading the plan makes them usable without doing anything).

#### Progress and place not found

"⌂ Progress" (`space g p`) lists the Asana tasks with local subtasks or a thread attached, most recently changed first.

```
⌂ Progress — Asana tasks with local subtasks or a thread (2)
┃ #123 Login crashes                                        ■■□□ 2/4
┃ Website redesign · AI claude 2m · │ Added 3 tests.

│ #124 Lazy-load images                                     thread 3
│ Website redesign · AI gemini 1h
```

- Two lines each: the task's name and, on the right, the progress of local subtasks (`■□`; with no subtasks, the number of messages); under it, dim, where it is (the project), who wrote last and when, and the start of the newest message in the thread. In the one-line form (`v l`), one row, with the message's start on the line below.
- The default filter is "open" (completed tasks are hidden). `f` changes it.
- `enter` opens [the ⌂ Local tab](#the-local-tab). `c` writes in the local conversation, and `d` removes the local subtasks and messages attached to that task together (with a confirmation; `e` in "⌂ Local activity" puts them back together).

"⌂ Not found" appears only when the Asana task things are attached to is not in the cache (deleted in Asana, permission lost, another account, a reset). They are listed by the last name seen with `(not found)`, and the actions are the same as "⌂ Progress".

#### GitHub Projects

Opened by choosing it in the "◇ GitHub" part at the end of the sidebar. These are the [GitHub Projects (v2)](github.md#projects) written in `[github] projects` of `config.toml`; asagao can change only Item fields (Status, Iteration, dates, numbers, text), and can comment on Issues and PRs. When no Project is written, or GitHub is not in use, the whole part is not shown.

```
 ◇ amasok/1 asagao · by Status (4)
 ▾ ● Todo
 ☐ asagao#142 Read GitHub Projects  @amasok @bob  enhancement · Iteration 3
 ☐ draft Write the design
 ▾ ● In Progress
 ☐ PR asagao#131 Add a timeout to the payment API  @amasok [PR In review]
 ▾ Not set
 ☐ web#8 Write the README
 2 items you cannot see
```

- A row is: the kind (`PR ` for PRs, `draft ` for drafts, nothing for Issues), `<repository>#<number>`, the title, assignees, labels, Iteration and due date. PR Items also show the `[PR …]` mark when asagao has fetched the PR. Closed and merged Items are treated as completed (`☑`), and follow the current filter (`f`).
- By default they are grouped by the single-select field named `Status` (if none, the first single-select field; if none, not grouped). `v g` chooses another single-select field, an Iteration, or "No grouping" (remembered per Project). The headings' colors are the options' colors, and Iterations are in order of their start dates.
- The layouts are the list and the board only (the timeline and the calendar are dim in the window of `v`).
- The detail shows the fields (in the Project's order), the body, the newest 30 comments, and the PRs that close the Issue, as plain text. When opened, if they were fetched more than 5 minutes ago, they are fetched from GitHub again.
- `o o` opens GitHub in the browser.
- **Fields can be changed** (when you have the right to change the Project; [Writing](github.md#writing-changing-fields)). A changed value shows in the list and detail at once, and is sent to GitHub in the background. The bottom line shows "Set Status to Done (sending to GitHub)", then that it was sent, or offline "(sent to GitHub at the next sync)". Fields not sent yet have `↑`.
  - In the detail, move to a field's row (`—` for those without a value) with `j` / `k`, and change it with `enter`. Single select and Iteration are chosen from a list (`current` on the current value, and "Clear the value" last; for Iterations, the current and next first, and finished ones at the end); dates, numbers and text use an input on the bottom line (empty clears it).
  - When grouped by a single-select or Iteration field, `m m` chooses the value from a list ("Not set" clears it).
  - `s` chooses a field, then a value. On Items marked with `V` and `*`, it lists what changes, before and after, and asks. Marked Items must be in one Project, up to 50.
- **You can comment on Issues and PRs** (`c` in the list, on the board and in the detail; [Commenting on Issues and PRs](github.md#commenting-on-issues-and-prs)).
  - The top of the window shows where it goes (`GitHub  acme/web#12`). `enter` sends it, `shift+enter` breaks the line, `esc` cancels. **There is no confirmation.** Everyone who can see the Issue or PR sees it, and those you write as `@name` are notified.
  - Until it is sent, it is at the end of the detail's conversation and in the tab "Not sent" of `!`, where `x` cancels it. Once sent, edit or delete it in GitHub.
  - Even with marks, it goes only to the one at the cursor. Drafts cannot be commented on.
- The title, state, assignees, labels, body and existing comments cannot be changed. Other writing actions (`x`, `e`, `a`, `d`, `@` and so on), filtering by tag or field, and `m` when not grouped are not shown in the help or the bottom line. When pressed, "GitHub's things are read only (o opens them in the browser)" is shown, and nothing changes.
- Without the right to change the Project (GitHub answered `viewerCanUpdate` as false), the detail's heading becomes "— read only (no right to change it; o opens GitHub)", and neither fields nor marks can be changed.
- Projects that could not be fetched (`not found`, `SSO needed`, `no access`) show the reason and what to do instead of the list ([When Projects cannot be fetched](github.md#when-projects-cannot-be-fetched)).
- Items show in `/` search too (with `◇ amasok/1` after the name). `enter` opens the detail.

### 9 Look back, or when stuck

#### Local activity

![Local activity. By date, two lines each: the task's name with the chip New, then who did what and when; the right pane shows what changed](../images/en/tui-local-activity.png)

"⌂ Local activity" in the sidebar (`space g l`) lists the changes to local data, newest first, by date (the newest 500).

| Where | What |
|---|---|
| First line | The name of the task or project. A change by AI you have not seen has "New" on the right |
| Second line | Who (`You`, `CLI`, `AI claude`, `System` and so on), when, and what they did (added, changed, completed, commented, deleted, sent and so on) |
| The right pane, "What changed" | A message's text; for a changed field, its value before and now (`Due date  12/20 → 12/25`; a long text on `was:` and `now:`); for what was deleted, whether it can be put back |

| Key | Action |
|---|---|
| `enter` | Open the task or project (for a task sent to Asana, the Asana task) |
| `c` | Reply (on a row with a conversation) |
| `e` | Put back (after asking). On a row that deleted something, what was deleted, with the same gid, in its project (or in "Work notes" when that is gone). On a row that changed fields, the values from before the change |
| `x` | Mark this row and the older ones seen |
| `f` | By whom (all, AI, you), only new ones. It goes back to all when you open another place |
| `v l` | One line each |
| `[` / `]` | To the previous / next date's heading |

- Opening it does not mark anything seen. The count in the sidebar stays until you press `x`.
- What can be put back to its earlier value: a local task's name, completion, due date, start date, assignee and description, and the text of a message you wrote in the TUI.
  - A field that changed again since is left as it is (the question says so). Put back the newer changes first to reach the older values.
  - Putting back is a change in the list too, so it can be put back in turn.
  - Rows whose earlier value was not kept (changes from before this feature, very long texts, old changes) and rows of tasks sent to Asana cannot be put back ([Undoing a change](local.md#undoing-a-change)).
- Trying to restore something already restored says it has been restored already.

#### When you do not know the key

- `space` lists the other actions. Then `/` finds one by its name.
- `?` shows the keys that work on this screen. `tab` goes on to all the keys, and to the marks and colors.
- A key that cannot be used says why, or which key to use instead, on the bottom line.
- For the old keys, see [The classic keys, and what replaced them](#the-classic-keys-and-what-replaced-them).

## Quick add

In the window that adds a task (`a`), you can write the assignee, due date, tags and type at the end of the name. In the CLI, they are read with `asagao task create --quick "<name> @assignee due #tag type:type"`.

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
- A `type:` whose value cannot be read, or a second one (the one nearer the end is used), stops the reading there and stays in the name; the status line lists the values that can be used. Outside a project (My Tasks, subtasks), the names of custom types are not read, only the three task types. The type read is shown on the status line, as "type: Milestone". In the CLI, `type:` and `--type` cannot be used together.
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

- Closing it without a change changes nothing, and no file is left.
- The file ends with lines of `<!-- asagao: this line is not saved … -->` (a comment's file has them above the text too). They keep the editor from reading what someone else wrote as its own settings (vim's modelines). They are taken off when the file is read back, so leave them as they are; you can write above or below them.
- When it could not be saved (it cannot be read, it is too long, the editor ended with an error and so on), the file you wrote is not removed, and the bottom line says where it is. When the description of a new task is too long, the task is not made either.
- The description is converted from Markdown to Asana's rich text before sending, so bold, lists, headings and so on are kept in Asana too. Do not remove the image lines (`![画像](asana:…)`, "画像" meaning image, is the same form in either display language).
- The file's extension is `.md`, so the editor's Markdown plugins (markview.nvim, markdown-preview.nvim and others for Neovim) work as they are.
- The editor is looked for in this order: `[ui] editor` in `config.toml`, `$VISUAL`, `$EDITOR`, nvim, vi.
- For [local tasks](#local-projects), the `assignee:` line is not shown (local tasks cannot have assignees), and the description is saved locally as Markdown (not sent to Asana).

## Showing images

Images pasted into a task's description or comments are shown at their place in the text. Together with image attachments, they can also be shown full screen with `o i`.

| Key in full screen | Action |
|---|---|
| `n` / `p` | Next / previous image |
| `o` | Open in the OS's viewer |
| `q` | Back |

### By terminal

| Environment | Full screen (`o i`) | In the text |
|---|---|---|
| iTerm2, WezTerm | Shown in the terminal (iTerm2 protocol) | Shown as `[image 1]` |
| kitty, Ghostty (also through herdr) | Shown in the terminal (kitty protocol) | Shown at its place (the kitty protocol's "Unicode placeholders") |
| Inside a multiplexer such as tmux or zellij | Opened in the OS's image viewer (Preview on macOS) ※1 | With `auto`, shown as `[image N]` with the key that shows it ※2 |
| Other terminals | Opened in the OS's image viewer | Shown as `[image 1]` |

※1 Because multiplexers often do not pass image data through. herdr passes the kitty protocol through, so images are shown in the terminal.
※2 Inside a multiplexer, the full screen may show while images in the text are blank, so with `auto` they are not shown even if `image_protocol = "kitty"` is set. If your environment can show images in the text, set `inline_images = "on"`.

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
> The size of an image is checked before sending it to the terminal, and images over 50 million pixels are not shown. Formats whose size cannot be checked (HEIC, BMP and so on) are not sent to the terminal in full screen; they are opened in the OS's viewer. A file whose name is not an image's is not opened by itself, though (in full screen, `o` opens it; where images open in the OS's viewer, its location is shown in Finder or the file manager).
>
> In the text, images are shown up to 25 million pixels (12.5 million for 16-bit color and progressive JPEG), and up to 256MB as PNG for all the images of a task. An image over the limit shows `[image N] (cannot show it: reason)`. The images in the text are loaded two at a time, in order, and moving to another task stops loading the rest.

## Appearance and key settings

```toml
[ui]
theme = "auto"       # auto (follow the terminal's background) / dark / light
accent = "#7aa2f7"   # the accent color (the default purple and pink when left out)
language = "auto"    # the display language: auto (follow the locale) / ja / en ([Display language](setup.md#display-language))
remote_open = true   # take places to open from asagao open, and requests to end from asagao quit ([Handing the running TUI a place to open](#handing-the-running-tui-a-place-to-open))

[keys]               # change direct keys (check the action names with `asagao keys`)
complete = "ctrl+x"
filter = ["f", "F"]
```

- `[keys]` changes the keys pressed once. The letters inside a window (the `a` of `s a`) cannot be changed. An action of two presses such as `s s` (`due` and so on) can be given a key of one press too.
- A key you give wins over another action's default. The action that lost its key is run by name from `space /`. `asagao keys` and the TUI at startup say so, as in `note: "d" is bound to complete: choose "Delete the task (asks first)" with space /`.
- The keys that approve and send, and that discard, can go back to the old `a` and `d`. `waiting_send` takes `y` or `a`, `waiting_discard` takes `x` or `d`, and both (`["y", "a"]`) can be given. With any other letter the default stays, and the TUI at startup and `asagao keys` say so.

  ```toml
  [keys]
  waiting_send = "a"       # approve and send, on the approvals, their table and the unsent changes (default y)
  waiting_discard = "d"    # discard, there and on the proposals (default x)
  ```

  asagao up to v0.25.0 does not know these two names and does not start with them: take the two lines out before going back to an earlier version.
- The `keymap` line that brought back the earlier keys went away in v0.22.0 ([what replaced them](#the-classic-keys-and-what-replaced-them)). asagao still starts with it there.
- Even if `accent` is blue, local things are always shown with `⌂`, so they stay clear.

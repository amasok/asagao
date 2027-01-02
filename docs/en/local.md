# Local-only tasks

Projects and tasks kept only on this computer, never sent to Asana. An AI agent's working notes, or drafts you are not ready to show anyone, can be kept here without cluttering Asana.

![The local project of work notes. The second line of the tasks and subtasks an AI created says when the AI changed them (AI·15m / AI·2m), and that of a task being sent where it goes](../images/en/tui-local.png)

- [What local-only tasks are](#what-local-only-tasks-are) / [When to use them](#when-to-use-them) / [How it works](#how-it-works)
- [Telling them apart on screen](#telling-them-apart-on-screen)
- [How to](#how-to): [Create](#creating) / [Send](#sending-to-asana) / [Copy and move](#copying-and-moving) / [Delete and restore](#deleting-and-restoring)
- [Keeping data safe](#keeping-data-safe) / [Common questions](#common-questions)

## What local-only tasks are

| | Local-only task | Asana task |
|---|---|---|
| Where it is kept | Only in this computer's `store.db` | Asana (`store.db` holds a copy) |
| gid | `desk:` and 16 hexadecimal digits (`desk:8f3a1c0e5b7d2a94`) | Digits only. `local:…` while created offline and not sent yet |
| Sent to Asana? | No. A sync does not take it there | Yes (offline, on the next sync) |
| Mark | `⌂` (a house) and blue | None. `↑` on changes not sent yet |
| Visible to others? | No. No one is notified | Yes |
| Fields it can have | Name, description (Markdown), completed, due date, start date, type (task or milestone), assignee (me, AI, not set), prerequisites among other local tasks, subtasks, comments, sections, links to GitHub PRs | All |

- It cannot have people as assignees, tags, followers, custom fields, attachments or dependencies on Asana tasks (its assignee and prerequisites are [its own](#assignee-and-prerequisites)). Its type cannot be an approval or a [custom type](features.md#custom-types). To add them, [send it](#sending-to-asana) to Asana first.
- It can be read and written offline, and without being logged in.
- When you use GitHub, PRs can be linked to it (write `desk:<id>` in the PR's body, or link it by hand; see [GitHub](github.md#how-tasks-are-linked)). They show in the detail's "Pull requests" part, as the `[PR …]` mark in lists, and in `task show` and `get_task`.
- It is not tied to a workspace or an account. When you send it, you choose the destination in the account you are logged in to at that time.

## When to use them

| Keep it local | Keep it in Asana |
|---|---|
| The steps, checklists and research notes of the current work | What was asked for "in Asana" or "as a ticket" |
| Drafts before showing them to anyone (send them after checking) | What others look at, are assigned to, or track due dates for |
| What means something only on this computer (file locations, commands tried) | Records to keep after the work is done |
| Small things made and thrown away | Changes to tasks already in Asana |

When in doubt, keep it local and send it later. Sending can be done later, but Asana's notifications cannot be taken back.

AI agents are told, by the MCP server's instructions and by `asagao agent-guide`, to keep working notes local ([Using asagao from AI agents](agents.md#use-local-only-tasks-for-working-notes)). An agent creates them with `local_only: true`; with nothing added, it creates them in Asana as before.

## How it works

Local data is kept in tables separate from the cache (`desk_*`). Syncing, resetting and switching accounts do not touch these tables.

```mermaid
flowchart LR
    subgraph PC["this computer (store.db)"]
        D["local (desk_*)<br/>desk:… gids<br/>never sent to Asana"]
        C["cache (tasks and so on)<br/>a copy of Asana"]
        O["outbox<br/>changes not sent yet (including local:…)"]
    end
    A[("Asana")]
    D -- "send (send_to_asana / u)" --> O
    O -- "push" --> A
    A -- "pull (sync)" --> C
    C -- "copy (copy_to_local / u)" --> D
    O -. "back to local if dropped" .-> D
    A -. "not touched by sync, reset or switching accounts" .- D
```

| | Local-only data |
|---|---|
| Sync (pull, full, Events) | Neither read nor written |
| Sending (push) | Not sent. If a `desk:` gid gets into the outbox, it is refused both before queuing and before sending |
| Requests to Asana | A request with a `desk:` gid in its path or fields is not sent; it is an error |
| When it is deleted | Only when you delete it yourself, or delete the whole `store.db` ([Keeping data safe](#keeping-data-safe)) |

When you send a local task, it is queued in the outbox as an Asana task, and once sent it leaves local. If it could not be sent, it comes back to local and nothing is lost.

```mermaid
stateDiagram-v2
    state "local" as Local
    state "being sent" as Sending
    state "waiting to be matched" as Matching
    state "sent mark" as SentMark
    [*] --> Local: create
    Local --> Sending: send (queued in the outbox as local:)
    Sending --> SentMark: the creation was sent (re-pointed to the real gid)
    Sending --> Local: canceled, reset, or refused by Asana (not sent)
    Sending --> Matching: dropped without knowing whether it was sent
    Matching --> SentMark: found in Asana on the next sync
    Matching --> Local: not found
    SentMark --> [*]
    note right of SentMark: comments not sent move to the memo Notes on "<name>"
```

| State | Meaning |
|---|---|
| Local | An ordinary local task. It can be changed freely |
| Being sent | Queued in the outbox as an Asana task with a `local:…` gid. It cannot be changed until sending finishes (`⇡`) |
| Waiting to be matched | When it was sent before, it was not known whether it reached Asana. The next sync looks in Asana to decide ("checking Asana"). Until then it cannot be sent again |
| Sent mark | Sending is done. Only the gid, name and destination stay local, and it is not shown in lists. Reading it by its old `desk:` gid points you to where it was sent |

"Copying" and "moving" bring Asana tasks to local.

```mermaid
flowchart LR
    T["Asana task"] -- "copy" --> W["local copy"]
    T -- "move (TUI, CLI; after fetching the detail again)" --> W
    T -. "move only: the deletion is queued in the outbox (can be canceled with !)" .-> X["deleted from Asana"]
```

## Telling them apart on screen

All the marks and colors are in [the TUI's marks and colors](tui.md#marks-and-colors). Those about local data are as follows.

| What you see | Where | Meaning |
|---|---|---|
| `⌂` (a house) and blue | The "⌂ Local" part of the sidebar, the pane title, the start of rows in mixed lists such as search results, the header | Local only. Not sent to Asana. Not only the color: `⌂` is always added |
| `⌂ Work notes — not sent to Asana (4)` | The title of the list pane | A local project is open. The rows in it do not each get a `⌂` |
| `⌂ Local only — not sent to Asana` | The top of the detail | The detail of a local task. Who created it and who changed it last are below |
| `⇡ name → destination (sending)` (dimmed) | The list of a local project (on a board card, `⇡ name`) | Being sent. `enter` opens the Asana task it is being sent to. Trying to change it is refused, as it is being sent to Asana |
| `AI·2m`, `CLI·1d` (AI, 2 min ago; CLI, yesterday) | The right of the list | Changed last by AI or the CLI. AI changes within 10 minutes are blue. Your changes (TUI) are not shown |
| `checking Asana` (dimmed) | The right of the list (on a board card, `checking` after the name) | Waiting to be matched. The reason shows at the top of the detail too |
| `⇢ ☐ name  project` | The list of a local project (board cards start with `⇢` too) | An Asana task [listed by reference](#listing-asana-tasks-by-reference), in Asana's colors. Dimmed with `(not found in Asana)`: a reference whose task cannot be seen |
| `⌂ Local activity 13` | The sidebar | The number of AI changes not looked at yet. Gone when opened |
| `⌂ 2/4 AI·2m`, `⌂ thread 3` (blue) | After the name of an Asana task's row | The local subtasks (completed / all) or thread attached to that task. Different from the `⌂` at the start of a row (a local task itself) |
| `? AI·2m` (blue) | The right of a local task's row (` ?` after the name when the list has no right column, or shows the columns) | [Awaiting reply](#awaiting-reply): AI asked something in the conversation and you have not replied yet. The time is AI's last comment's |
| `⌂ thread 3 ? AI·2m` (blue) | After the name of an Asana task's row | The task's local thread awaits your reply |
| `⌂ Awaiting reply 2` | The sidebar (under "⌂ Local activity") | How many tasks await your reply (local tasks and Asana tasks' threads together). The line stays at 0 |
| `⌂ Progress 2`, `⌂ Not found 1` | The sidebar | Asana tasks with local things attached / those of them not in the cache |
| `@me`, `@AI`, `@me←AI` | The right of a local task's row (left out when narrow; in the assignee column when there is one) | The [assignee](#assignee-and-prerequisites). `@me←AI`: an agent asked you |
| `⧗AI 2` (blue) | The right of the list, board cards | 2 incomplete AI tasks wait on your task |
| `waits 1` | The right of the list | 1 prerequisite is not done |
| `⌂ Agents waiting 2` | The sidebar (under "⌂ Awaiting reply") | How many of your tasks keep an agent waiting. Open it: they come most waited on first, each with up to 2 names of the agents' tasks under it. The line stays at 0 |
| `⌂ AI 2m` (AI, 2 min ago) | The right of the header | When AI last changed local data. Blue within 10 minutes, dimmed within 24 hours |

How they differ from `↑`:

| Mark | Meaning |
|---|---|
| `↑` | There are changes not sent to Asana yet. **They will be sent** |
| `⌂` | Local only. **Never sent** |
| `⇡` | A local task being sent to Asana. Once sent, it leaves local |

Local things never get `↑`.

When AI changes a task, the TUI notices within 2 seconds, reads it again, and shows "AI changed 3 local tasks" on the bottom line for 5 seconds (for changes by a sync, "The sync changed 1 local task").

While Asana is open in Chrome, a side panel shows the local subtasks and conversation of the open task too, and a "Local" section shows inside Asana's pages (above the comments in the detail of a task, above the list of a project, and in the sidebar; you can write in the local conversation from the panel, and the rest is to look at only: [The Chrome extension](chrome.md)).

## How to

| Action | TUI | CLI | MCP |
|---|---|---|---|
| Create a local project | `a` in the sidebar → "⌂ Make it here" | `project create <name> --local-only` | `local_only: true` in `create_project` |
| Create a local task | `a` in a local project (`a tab` for a subtask) | `task create <name> --local-only [--project <local>]` | `local_only: true` in `create_task` |
| Create a local subtask | `a tab` | `task create <name> --parent desk:…` | `parent: "desk:…"` in `create_task` |
| See them | "⌂ Local" in the sidebar | `task list --where local`, `search --where local` | `where: "local"` in `list_tasks` / `search_tasks` |
| Change them | `x`, `e`, `s`, `m`, `c` and so on | `task complete`, `task move`, `comment add` and so on (with the `desk:` gid as it is) | `update_task`, `move_task`, `add_comment` and so on |
| Send to Asana | `m u` | `task send <desk:…> --project <p>` (check with `--dry-run`) | `send_to_asana` (first with `dry_run: true`) |
| Send to GitHub | `m g` | `task send <desk:…> --github-project <owner/number>` (check with `--dry-run`) | `send_to_github` (group github; first with `dry_run: true`, then with the `confirm` returned) |
| Send a local project | `m` in the sidebar | `project send <local> [--team]` | The project's gid in `send_to_asana` |
| Copy an Asana task | `m l` on an Asana task → "Copy it here (keep it in Asana)" | `task copy-local <gid>` | `copy_to_local` (group local; [Tool groups](mcp.md#tool-groups---tools)) |
| Move from Asana | `m l` → "Move it here (delete it from Asana)" (online only) | `task copy-local <gid> --remove-from-asana --yes` | None (`delete_task` after `copy_to_local`) |
| List an Asana task (by reference) | `m l` on an Asana task → "⌂ List in a local project" (the marked ones too) | `task link <gid>... --project <local> [--section]` | `update_task` with `add_local_projects` |
| Take a listed task off | `d` on the reference's row (or `m l` → "Take it off this project") | `task unlink <gid>... [--project <local>]` | `update_task` with `remove_local_projects` |
| Delete | `d` (for a project, `d` in the sidebar) | `task rm <desk:…> --yes`, `project rm <local> --yes` | `delete_task`, `delete_local_project` |
| Restore what was deleted | `e` on a delete line in "⌂ Local activity". Deleted comments can be restored too | None | None |
| Undo a change | `e` on a change's line in "⌂ Local activity" ([Undoing a change](#undoing-a-change)) | None | None |
| Archive a local project | `space p x` (offline too) | `project archive <local> [--undo]` | `archived` in `update_project` |
| Export | None | `local export [--output <file>]` | None |

Local writes from any entry point return `local_only: true`. `sent: false` means "nothing to send"; there is no need to send again or to sync.

### Creating

- Making a project in the TUI (`a` in the sidebar) first asks "⌂ Make it here / Make it in Asana". When offline or not logged in, "Make it in Asana" is not shown.
- With the CLI's `--local-only` and MCP's `local_only: true`, if no project is given, the task is created in the local project "Work notes" (created on the spot if missing; its name is in the display language at that time, so "作業メモ" in Japanese). It is remembered by its gid, not its name, so renaming it does not make another one.
- With `--local-only`, `--project` (`project`) looks in the local projects first. If there is none locally, the task is placed, still local, in the Asana project (a gid, or the exact name) ([Placing in an Asana project](#placing-in-an-asana-project); not sent to Asana). Part of a name does not match an Asana project; it is an error. If a local project and an Asana project have the same name, the task is created in the local one. The CLI does not use `.asana.json`'s project for local tasks either.
- If the parent (`--parent`, `parent`) is a local task, the task becomes a local subtask even without `--local-only`. Under an Asana task, a local subtask can be created only with `--local-only` (`local_only: true`) ([Attaching to an Asana task, below](#attaching-to-an-asana-task)).
- In the TUI's My Tasks, inbox and recent changes, `a` then `tab` creates the task in "Work notes" (created on the spot if missing; the same place as the CLI's `--local-only` without a project; [Adding tasks in the TUI](tui.md#adding-tasks)).
- Quick add (`a`) in the TUI and the CLI's `task create --quick` read only the due date and the type (`type:task`, `type:milestone`) for local tasks. `@name` and `#tag` stay in the name, and "a local task has no assignee or tags, so they were kept in its name" is shown. `type:approval` and custom type names stay in the name too, and "a local task can be a task or a milestone only, so type: was kept in its name" is shown.
- There are length limits. Names (of projects, sections and tasks) up to 1,024 characters; descriptions and comments up to 65,000 characters. They match what can be sent to Asana. Over the limit, it is refused with a message that says which is too long, and nothing is written.
- A name cannot hold a line break. The CLI and MCP refuse it ("a name cannot hold a line break: write it on one line (the rest can go in the description)") and nothing is written. A line break pasted into the TUI's add window becomes a space.

### Milestones

A local task can be a milestone, as in Asana. When you get a request, you can draft its tasks and milestones locally, check them, and then send them.

| | TUI | CLI | MCP |
|---|---|---|---|
| Create | `type:milestone` at the end in quick add (`a`) | `task create <name> --local-only --type milestone` | `local_only: true` and `resource_subtype: "milestone"` in `create_task` |
| Change | `enter` on "Type" in the details | `task type <desk:…> milestone` (`task` to change it back) | `resource_subtype` in `update_task` |

- The type is a task (`default_task`) or a milestone (`milestone`) only. An approval or a [custom type](features.md#custom-types) is refused with "a local-only task is a task or a milestone only"; send the task to Asana first to give it one.
- A milestone cannot have a start date (as in Asana). A milestone cannot be created with a start date, nor be given one. To make a task with a start date a milestone, remove the start date in the same call (`task type <desk:…> milestone --start ""`; in MCP, pass `start_on: ""` too). The TUI refuses it and changes nothing, so remove the start date first.
- A milestone can have subtasks, and a subtask can be a milestone.
- In the list, board and timeline, the name starts with a gold `◆`, as for Asana milestones. On the board, a card placed in an Asana project shows `⌂ ◆` with a gold border.
- `resource_subtype` in `get_task` and `task show` has the type. `resource_subtype: "milestone"` in `list_tasks` and `task list --type milestone` return local milestones too, when `where` includes local tasks.

### Attaching to an Asana task

While working on an Asana task, you can keep detailed steps and notes along the way only on this computer, without writing them in Asana. They are not sent to Asana, and no one is notified.

- **Local subtasks**: `task create <name> --local-only --parent <Asana task's gid>` (in MCP, `parent` and `local_only: true` in `create_task`). They do not go into a local project; they are attached to that Asana task. More subtasks can be created under them. `task parent <desk:…> <Asana task's gid>` (MCP's `set_parent`) re-attaches a local task with its whole tree.
- **Local thread**: `asagao local comment <Asana task's gid> <text>` (in MCP, `add_local_comment`). `comment add` (`add_comment`) sends an Asana comment as before. Writing with `comment add` on a task that has a thread says that it was sent to Asana and points to the local thread.
- **TUI**: `⌂ 2/4` (local subtasks completed / all) or `⌂ thread 3` after the row's name. The detail has "⌂ Local subtasks" and "⌂ Local thread" parts. On [the ⌂ Local tab](tui.md#the-local-tab) of the detail you can add, write, complete, edit, move and delete. "⌂ Progress" (`space g p`) lists the tasks with things attached.
- **Seeing them**: "⌂ Local subtasks" and "⌂ Local thread" (the newest 10) are shown at the end of `task show <gid>`. To see the whole thread, `asagao local thread <gid> --all`. In MCP, `local_subtasks` and `local_thread` of `get_task`, and `get_local_thread`.
- **The Chrome extension**: while the task is open in Asana, you can write in its local thread from the side panel ("Write in the panel" in the section inside the page opens it too). It is written by `chrome`, shown as "Chrome" ([Writing in the local conversation](chrome.md#writing-in-the-local-conversation)).
- **Editing and deleting**: messages have `desk:` gids. With `comment edit` and `comment delete` (`update_comment`, `delete_comment`), only the writer can edit, and only the writer and you in the TUI can delete. Another agent's message cannot be edited (write a new one). The rule is the same as for [comments on local tasks](#who-can-edit-and-delete-local-comments).
- Only synced Asana tasks (in the cache) can have things attached. A task whose deletion is waiting to be sent cannot. If the task later disappears from Asana or can no longer be seen, the local things stay and are shown with the name last seen.
- Limits: 200 local subtasks (directly under it) and 500 messages for one task, and 20,000 messages in all.
- **Sending to Asana**: sending with no destination (choose it on the TUI's ⌂ Local tab and press `m u`, `task send <desk:…>`, or MCP's `send_to_asana` without `project` and the like) makes it a subtask of the Asana task it is attached to (with the tree under it). When the Asana task is not in the cache, give a destination.

#### Who can edit and delete local comments

The rule is the same for comments on local tasks and for messages in local threads. The TUI, the CLI and MCP all follow it, and `--dry-run` (`dry_run`) and a confirm token are refused for the same reason.

| To | Who can |
|---|---|
| Edit | Only the writer (you in the TUI cannot edit another writer's either: write a new comment) |
| Delete | The writer, and you in the TUI (it can be restored from [local activity](tui.md#local-activity)) |

- The writer is told by name (`tui`, `cli`, `cli:agent`, `mcp:<client name>`, `chrome`). **The TUI and the CLI are different writers.** A comment written in the TUI can be neither edited nor deleted from the CLI. One written with the CLI can be deleted in the TUI, but not edited there. One written in [the Chrome extension](chrome.md#writing-in-the-local-conversation) (`chrome`) can be deleted in the TUI too, but not edited there (the extension can neither edit nor delete).
- Writers with the same name (two `cli:agent`, the same `mcp:<name>`) are not told apart. When an MCP client changes the name it gives, it can no longer edit what it wrote under the old one.
- The writer of a comment copied from Asana is whoever copied it. Deleting and restoring a comment does not change its writer.
- Deleting a task or a project deletes the comments in it, whoever wrote them.
- This is not a protection (the names are not verified, and the file is on the same computer). It prevents rewriting by mistake, and lets you see later who did what.

#### Turning a message in a thread into an Asana comment

One message of a thread can be sent to the Asana task it is attached to, as a comment by you, the logged-in user. Members are notified, and it cannot be taken back. The message sent stays in the thread (as a record of what was sent) and can no longer be edited.

| | Checked and sent by you | Sent by an agent alone |
|---|---|---|
| Where | Choose the message on the ⌂ Local tab in the TUI, press `m`, and confirm. Run the CLI's `local send <desk:…>` in a terminal and answer `y` | MCP's `send_comment_to_asana` (`dry_run` → `confirm`). The CLI's `local send <desk:…> --yes --confirm <token>` (`--dry-run` gives the token) |
| Messages that can be sent | Any message in the thread (AI's drafts too) | Only the writer's own messages |
| How many | Not counted | 10 an hour, 3 for one task (ones that could not be sent count too) |
| The end of the Asana comment | Nothing added | The line of the setting `[write] agent_comment_footer` ([setup](setup.md#add-a-line-at-the-end-of-ais-comments-optional)); without it, `— sent by mcp:claude-code from asagao` |
| Stopping it | — | The setting `[local] agent_send = false` (read again each time something is sent) |

- **The rule**: by default, you check and send. An agent writes a draft of a comment to leave in Asana in the thread, and tells you that you can send it on the ⌂ Local tab in the TUI: choose it and press `m`. An agent may send on its own only when you said "send it" in that thread in a way that makes clear which message to send, or when you left a fixed kind of report to it in advance ("when it is done, write that it is done in Asana").
- **Where the protection lies**: the CLI's `y/N` in a terminal is a handrail (an agent can pretend to be a terminal). The protection is Claude Code's permission prompt; `send_comment_to_asana` is not in the permissions of `asagao hook allow-local-only`. The CLI run with `!` from inside Claude Code has the writer `cli:agent`, so when you check and send yourself, use the TUI.
- When the message has a word of the setting `[local] send_warn_words`, the confirmation and `--dry-run` (`dry_run`) say so ([Choosing the words](setup.md#words-to-be-warned-about-before-sending-optional)).
- Sending the same message twice sends it once. Offline, it is sent on the next sync. If Asana refuses, it goes back to "Could not send (it can be sent again)". If it is no longer known whether it arrived (canceled or reset after sending), the next sync looks in Asana: if there is a comment by you with the same text, it becomes sent; if there still is none after a while, it could not be sent (it is not checked while you are logged in to another account).

### Placing in an Asana project

Local-only tasks can be placed inside an Asana project. They line up in the same project and sections as the Asana tasks, but are not sent to Asana, and no one is notified.

- **Creating**: `task create <name> --local-only --project <Asana project> [--section <section>]` (in MCP, `project` and `local_only: true` in `create_task`). Without a section, the first section is used. With the gid of a synced Asana section, `--section <gid>` alone, without `--project`, also works (the task is placed in that section's project).
- **How the project is looked up**: local projects first, then Asana projects. An Asana project is given by its gid or its exact name (part of a name does not place it). When several Asana projects have the same name, asagao refuses rather than pick one, so give the gid. When both a local and an Asana project have the name, the task is placed in the local one, with "an Asana project of the same name exists too: give its gid to place the task there". The result always says where it was placed ("placed in "This week" of Asana project "Website redesign" as a local-only task (not sent to Asana)").
- **Moving**: `task move <desk:…> --project <Asana project> [--section <section>]` (MCP's `move_task`) moves it, with its subtasks, between local projects and Asana projects and sections. It stays local.
- **TUI**: in an Asana project (list, board, calendar, while searching), press `a`, then `tab` to switch to `⌂ Local`, and create it (the default is always Asana). In each section they line up after the Asana tasks with `⌂`, and `m m` moves them, still local, to another section. `⌂2` in the sidebar and the pane title is the number of local tasks placed there ([the TUI's board](tui.md#board)).
- **Seeing them**: they show in `task list --where local` and `--where all` (`where` of MCP's `list_tasks`). Each row's project and section are the Asana names. They are not in the default (`asana`). `--where local --project <Asana project>` (a gid or the exact name) shows only the local tasks placed there.
- Only synced Asana projects (in the cache) and their sections can be used. Sections created offline and not sent yet, and sections whose deletion is waiting to be sent, cannot. If the project or section later disappears from Asana or can no longer be seen, the local tasks stay and are shown with the names last seen.
- Limit: 1,000 local tasks (subtasks included) in one project.
- **Sending to Asana**: sending with no destination (the TUI's `m u`, `task send <desk:…>`, or MCP's `send_to_asana` without `project` and the like) sends it to the project and section it is placed in. Placed tasks are always sent with their subtasks. If the project or section is gone from the cache, give a destination.

### Custom field values

Local tasks placed in an Asana project, and local subtasks attached to an Asana task, can hold values for the custom fields of where they are placed or attached. The values stay only on this computer and are not sent to Asana (no options are added to fields either).

- **Fields that can be used**: for those placed in an Asana project (and the subtasks under them), that project's fields. For those attached to an Asana task (and those under them), the fields the task has (the task's own fields and the fields of the task's projects). Tasks in local projects have none.
- **Writing when creating**: `task create <name> --local-only --project <Asana project> --field <name>=<value>` (MCP: `create_task` with `local_only: true` and `custom_fields`). They are written with the task as the values of the fields of where it is placed (if one is wrong, nothing is created; nothing is queued for Asana). Creating in a local project with them is refused. A type (`--type`, `resource_subtype`) is refused: a local-only task has none.
- **Writing**: `task field <desk:…> <field> <value>` (`--clear` to empty it), `custom_fields` of MCP's `update_task`, and the field rows of the TUI's detail (`enter`) and `s`. How values are written and checked is the same as for Asana tasks (only options that can be used now, only people in the cache, read-only fields cannot be written). `--add-option` (`add_missing_options`) is refused.
- Limits: text up to 1,024 characters, multi-select and people up to 50 (without repeats), and a value up to 16 KiB as JSON.
- **TUI**: in grouping (`v g`), field filters and board columns, they go into the same groups and columns as the Asana tasks. Moving to another column with `m m` changes the local value. When you mark Asana and local tasks and change them with `s`, the confirmation says "(Asana: 1, sent; local: 1, not sent)"; the Asana tasks are sent and the local tasks are changed locally (assignees and tags apply only to the Asana tasks).
- **When the definitions change**: when a chosen option can no longer be used in Asana, the value stays as it is and the display adds "(an option not usable in Asana)". When a field is removed from where it is placed, deleted, or its type changes, the value is shown separately as a "field that can no longer be used" (`detached_fields` of MCP's `get_task`, "Fields it no longer has" in the TUI's detail), and can only be deleted (in the TUI, `enter` on that row). In grouping and on the board, values with options that can no longer be used go into the "(options no longer offered)" group.
- **When moving**: values for fields the destination does not have stay in "Fields it no longer has" (they are not deleted). After moving, the TUI says so on the bottom line.
- **When sending to Asana**: values that can be used at the destination are sent together with the task when it is created. Values that cannot be sent (fields the destination does not have, options that cannot be used, fields that cannot be changed, detached fields) are shown in the confirmation and in `--dry-run` (MCP's `dropped_fields`), and once sending is done they are left in the local memo named `Notes on "<name>"` as "Local values (not sent to Asana): Priority: High (option not usable)".
- **Values of tasks that become subtasks**: Asana subtasks do not have the project's fields, so by default the values are not sent and are left in the memo (the confirmation says "The local values of N subtasks are not sent but kept in their notes."). `--with-subtask-fields` (MCP's `with_subtask_fields`, the TUI's "Send the values too (put the subtasks in "X" too)") also adds the subtasks to that field's project and sends the values.
- If Asana refuses because of a value, the task comes back to local with "Asana refused the local values (Priority)." ("Asana refused one of the local values." if it is not known which field). Fix or delete the value and send again.
- Deleting a local task deletes its values with it, and restoring it restores them. In an export they are in `field_values` of each item of `placed` (values left by tasks moved from an Asana project to a local project are in `field_values` of each item of `projects`).

### Assignee and prerequisites

A local task can have its own assignee (me, AI, not set), apart from Asana's assignee, and prerequisites among other local tasks. An agent uses them to ask you to check something and wait until you have.

| Assignee | On screen | Default when created |
|---|---|---|
| Me (`me`) | `@me`; `@me←AI` when an agent set it | Made in the TUI or CLI |
| AI (`agent`) | `@AI` | Made by an agent (MCP, `cli:agent`) |
| Not set (`none`) | Nothing | The notes tasks asagao makes, tasks from before |

- **Changing it**: in the TUI, `s a` (a list of me / AI / not set; for several marked local tasks too); in the CLI, `asagao task assign <desk:…> me|agent|none`; in MCP, `update_task`'s `assignee`. A person's name cannot be set.
- **Prerequisites** ("A cannot go on until B is done"): in the TUI, add them with `+ Add a prerequisite` in the detail's "Prerequisites" part and `+ Add a task waiting on it` in its "Waiting on it" part, and take one off with `enter` on its row. In the CLI, `asagao task depend <desk:…> --add <desk:…>` (`--remove`, `--add-dependent`, `--remove-dependent`); in MCP, `update_task`'s `add_dependencies` and the like. Only between local tasks not sent yet; the task itself and loops are refused. A task's prerequisites and the tasks waiting on it are 30 at most together.
- **A prerequisite done**: one completed, or one sent whose Asana task is completed in the cache. While where it went is not synced, it says "waiting in Asana (not synced, so not known)" and counts as not done (you can take it off).
- **How an agent asks you**: when it needs your check or decision, an agent creates a local task assigned to `me` (`@me←AI`) and makes it a prerequisite of its own task. Your list shows `⧗AI 1`, and the sidebar's "⌂ Agents waiting" lists it. Once you check it and complete it, the agent notices with `complete_task` in `watch --jsonl` and goes on.
- **Protected tasks**: a task assigned to me that an incomplete task waits on, or that an agent assigned to me, cannot be completed, deleted, reassigned, taken off as a prerequisite while incomplete, or sent by an agent (the refusal tells it to ask you). A task with such a task as an incomplete prerequisite cannot be completed, deleted or sent by an agent either. You can do all of it from the TUI and CLI as before. A task a person made that nothing waits on can still be tidied up by agents. Agents may assign at most 200 incomplete tasks to you.
- **Limits**: the entry point decides the writer ([the writer](agents.md#the-writer-asagao_actor)). The CLI writes as a person (`cli`) unless it has an agent's mark (`ASAGAO_ACTOR=agent`, `CLAUDECODE`, `GEMINI_CLI`), so an agent that removes the mark can write as a person. The protection is against slips, not against a hostile agent.
- **Narrowing**: the TUI's `f` (the ⌂ row of "Assignee", "Waiting on"), the CLI's `--assignee me|agent|none`, `--blocked`, `--blocking`, `--blocking-agent`, and MCP's arguments of the same names ([CLI](cli.md), [MCP](mcp.md#assignee-and-prerequisites)). Your tasks keeping an agent waiting: `asagao task list --where local --assignee me --blocking-agent`.

### Sending (to Asana)

![The send confirmation. "Steps to fix #123" → Hiring 2027, listing that the 3 subtasks are sent too, that 1 comment stays local, and that once sent it is visible to Asana members, with the choices: Cancel, Send, Send it with its 1 comment](../images/en/tui-send.png)

1. In the TUI, select a local task, press `m u`, and choose the destination (My Tasks or an Asana project, and a section if there are several). In the CLI and MCP, always give the destination (one of `--project`, `--parent`, `--my-tasks`). It is not guessed from `.asana.json`.
2. A confirmation is shown. The default is "Cancel". Subtasks are sent too. Comments are sent only when you choose "Send it with its N comments" in the TUI, with `--with-comments` in the CLI, or with `include_comments: true` in MCP.
3. The task is queued in the outbox as an Asana task, and sent right away when online. Offline, it is sent on the next sync. Until then it stays in the local project with `⇡`.
4. Once sent, it leaves local. `moved` in the CLI's and MCP's results gives the Asana gid for each `desk:` gid.

- When the name, the notes and so on have a word of the setting `[local] send_warn_words`, the confirmation says so in red, as in `! "internal" is in the notes`. `--dry-run` (`dry_run`) says so too. It only tells you; it does not stop the send. After "Edit, then send", it looks again ([Choosing the words](setup.md#words-to-be-warned-about-before-sending-optional)).
- In the TUI, only what was read when the confirmation opened is sent. If an agent or another screen changed something of it (the name, the notes, the dates, the subtasks and so on) before you answered, nothing is sent, and the confirmation is shown again as it is now (with `! It changed, so nothing is sent yet` in red, and the words of `send_warn_words` looked for again). The comments are compared only when you choose to send them too. A task that changes while its project is being sent is not sent and stays local: sending the project again goes on with it.
- Sending twice creates only one in Asana (the second time returns the result of the first).
- Sending a local project works only online. asagao creates a project in Asana, creates sections with the same names, and sends the tasks one by one. If it stops partway, sending again continues from where it stopped. Comments, as with local tasks, are sent only when you choose "Send it with its N comments" in the confirmation.
- Local comments are created in Asana as comments by you, at the time they are sent.
- A local project's [named views](features.md#views-of-a-local-project) do not move to the Asana project it became (`views list` shows "(sent to Asana)"): a local view has few conditions, and in an Asana project it would mean "Asana's and the local ones". Save them again there if you need them.
- Sending only a subtask leaves the parent local.
- The type is kept. A milestone is created as a milestone in Asana (each subtask too). The TUI's confirmation says "◆ It is sent as a milestone." and "Its 3 subtasks are sent too (milestones: 1)." In `--dry-run` and `dry_run`, each task has `resource_subtype`, and the CLI's text puts `◆` before a milestone's name.
- If a milestone with a start date is among them (restored from an old backup, for example), nothing is sent and it is refused. Remove the start date and send it again.
- Its linked PRs move to the Asana task it became once it is sent (with who linked them, and what was unlinked). When it comes back unsent, they stay on the local-only task. While it is being sent, PRs cannot be linked to it or unlinked.
- The [assignee](#assignee-and-prerequisites) (me, AI) is not sent to Asana. The confirmation says "The assignee (me / AI) is not sent to Asana".
- A prerequisite becomes an Asana dependency only between tasks sent together in one send (subtasks; for a project, all its tasks). One with only one side sent stays local, and whether the sent one is done is decided by its Asana task's completion. In a project sent again, links to tasks sent in an earlier run do not become Asana dependencies. The confirmation says "1 prerequisite becomes an Asana dependency" and "1 prerequisite not sent with it stays local".
- Your tasks keeping an agent waiting, and the tasks waiting on them, cannot be sent by an agent (you can send them).

#### The sending flow and matching

When a local task is sent to Asana, it is queued in the outbox as a `local:…` task, like an Asana task created offline, and sent by the usual push. When it is not known whether it was sent, the existing [matching](sync.md#offline-edits) works as it is.

```mermaid
flowchart TD
    U["send<br>(u, task send, send_to_asana)"] --> Q["queued in the outbox as a local:… task<br>the local row is 'being sent'"]
    Q --> P{"push"}
    P -- "the creation was sent" --> R["re-pointed to the real gid<br>only the sent mark stays local"]
    P -- "Asana refused (a 4xx other than 404)" --> B["back to local (reason: Asana refused)"]
    Q -- "canceled with !, or reset" --> B2["back to local"]
    P -- "5xx, connection lost" --> V["checking on its own<br>the next sync looks in Asana to decide"]
    V -- "it had arrived" --> R
    V -- "it had not arrived" --> P
    B2 -. "if it was ever sent" .-> M["checking whether it is in Asana<br>the next sync looks for a task with the same name"]
    M -- "found" --> R
    M -- "not found" --> H["an ordinary local task"]
```

- The right to send is taken inside the write transaction. Sending the same task twice (even from the TUI and MCP at once) creates only one in Asana.
- When it comes back to local, only the fields changed as an Asana task while it was being sent are written back.
- While "checking Asana", sending again is refused (so that it is not created twice). If it cannot be checked, the next sync checks again.
- When an old version of asagao (one that does not know local tasks, running since before the migration) sent the creation of a local task, the check-up after a sync re-points it from the record of what was sent.

### Sending to GitHub

If you sync the Projects in the setting `[github] projects`, a local task can become a draft in a GitHub Project, or an Issue in a repository in the setting `repos` ([GitHub's "Sending local-only tasks"](github.md#sending-local-only-tasks)).

- In the TUI, press `m g`, choose a Project, choose the kind (draft or Issue; asked only when there is `repos`) and the Status, and confirm. In the CLI, `task send <desk:…> --github-project <owner/number> [--issue-repo <owner/name>] [--status <name>]`; in MCP, `send_to_github` (a confirm token from `dry_run` is needed).
- The notes become the body, and subtasks become a checklist at the end of the body. Comments are not sent; when sending is done, they move to the local memo `Notes on "<name>"`.
- When it changed after the TUI's confirmation was shown, it is not sent, and the confirmation is shown again as it is now (as when sending to Asana).
- When what is sent has a word of the setting `[local] send_warn_words`, the confirmation and `--dry-run` (`dry_run`) say so ([Choosing the words](setup.md#words-to-be-warned-about-before-sending-optional)).
- While being sent, it stays local as `⇡ … → ◇ owner/number`. Once sent, it leaves local and becomes an Item in the Project.
- Its linked PRs are not carried over (the confirmation and `--dry-run`/`dry_run` say how many). Once it is sent, those links are no longer shown.
- The type is not sent (GitHub drafts and issues have no type). A milestone becomes a plain draft or issue.
- A task that came back without knowing the result is shown as "may be on GitHub". Sending it again to the same Project as before (the same repository for an Issue) looks in GitHub before sending. It cannot be sent to Asana (if the Project a draft was sent to is gone from GitHub, it can be sent anywhere).

### Copying and moving

- **Copy**: creates an Asana task locally, with its description, subtasks and comments. Asana is not changed. For comments, the writer and the time are put at the start of the text. Assignees, tags, custom fields, attachments, followers and dependencies cannot be copied; they are shown in the confirmation and the result (`dropped`). A milestone is copied as a milestone (without its start date). An approval or a custom type task is copied as a plain task, and `resource_subtype` is in `dropped`.
- **Move**: after copying, deletes the Asana task (the deletion is queued in the outbox, and can be canceled with `!` before it is sent; canceling keeps the local copy). So that subtasks not in the cache are not deleted with it in Asana, moving works only when the task can be fetched again online. MCP has no move.
- The TUI copies into the local project "Work notes" (or "作業メモ" when it was made in Japanese). With the CLI's `--project` and MCP's `project`, you can copy into other local projects too.

### Listing Asana tasks by reference

An Asana task can be listed in a local project without copying it (a reference). A local project then works as a "front desk": its local tasks and tasks from several Asana projects, seen together. The listing stays on this computer; nothing about it is sent to Asana.

```
 ⌂ API desk — Not sent to Asana (5)
 ▾ This week
   ☐ Decide how to measure                      @AI  12/23
   ⇢ ☐ Review the API spec           API move   ↑      12/24
 ▾ Later
   ⇢ ☐ List the old endpoints  (not found in Asana)
```

- Asana tasks in the cache can be listed (subtasks, milestones, approvals and completed ones too). Refused: local tasks (move them with `task move`), tasks not sent yet (`local:…`), tasks whose delete waits to be sent, GitHub items, and gids not in the cache (put them in first, with `search_tasks` and `remote: true` for example).
- They go in a section of a local project not sent to Asana (its first one when none is given); archived ones too. In a section they come after the local tasks, in the order listed. A task listed already moves to the section given, or stays where it is without one.
- One task can be listed in several local projects. The limits: 1,000 in a local project, 10,000 in all, and 20 local projects for one task.
- `⇢` at the head of the row marks a reference; the Asana project's name follows the name. `↑`, `⏳`, `◆` and the other marks are as on Asana's rows.
- **Edits go to the Asana task.** Completing, the due date, the name, the description, the assignee, tags, fields and comments are queued in the outbox and sent to Asana.
- **In a local project, `m m` only moves the reference's section** (on this computer; nothing is queued). `d` only takes the reference off; the Asana task does not change (the confirmation's default is Cancel). `m l` on a reference offers no move (which deletes in Asana).
- An Asana subtask opened under a reference is not listed in the project: `m m` refuses, and `d` is Asana's delete, asked with "It is deleted in Asana". In the record of the changes and the local activity, though, a subtask's row has the project's gid too (`local_project_gids`).
- When the Asana task is deleted or can no longer be seen, the reference stays: its row is dim with "(not found in Asana)", and it can only be taken off, moved to another section, or fetched again with `enter` (online).
- The detail of a listed task has a "⌂ Local" line with the local projects and sections (`local_projects` in the CLI's `task show --json` and MCP's `get_task`).
- A local project's list (the TUI, `task list --project <local>`, `list_tasks`) shows its local tasks and its references by default. `where` `local` shows the local tasks only, `asana` the references only (the TUI's `f` where, kept apart from the Asana projects' one). In `--json`, a reference's row has `linked: true` and `link` (`project_gid`, `section_gid`, `section_name`); one not found has `missing: true`.
- Syncs fetch the Asana projects of the listed tasks too (up to 50 more).
- **Watching a front desk**: when a listed task changes in Asana, it is [recorded](sync.md#the-record-of-the-changes-to-my-tasks) even when it is assigned to someone else, and the row's `local_project_gids` has the local projects that list it. `asagao watch --jsonl --project "API desk"` prints only the local activity of that local project and the changes to the tasks it lists (and their subtasks). A change of comments only may come up to about an hour late ([Changes the record misses](sync.md#changes-the-record-misses)).
- Deleting a local project takes its references off; restoring it lists them again (those over the limits are not, and their number is told). A section with references cannot be deleted.
- Sending a local project to Asana takes its references off by default. Switching "Put the references in too" in the confirmation (the CLI's `project send --include-links`, MCP's `send_to_asana` with `include_links: true`) puts the tasks in the new Asana project's sections of the same names too (sent to Asana); those not in the cache are taken off without it.

### Making them from the proposals of a conversation with the agent

The proposals of an answer in a conversation with the agent (`task ask`, `project ask`) can be made as local subtasks and comments of local threads (the TUI's `enter` on the conversation screen ([Picking proposals](tui.md#picking-proposals)), the CLI's `chat apply`, MCP's `apply_agent_chat_proposals`; [Making the answer's proposals](agents.md#making-the-answers-proposals-on-this-computer)).

- They go only where the conversation's material has it (the target, the tree's or project's tasks and sections). Under an Asana task they hang as local subtasks; in an Asana project they are placed as local tasks (with the limits of [Attaching to an Asana task](#attaching-to-an-asana-task) and [Placing in an Asana project](#placing-in-an-asana-project)).
- Their description or text ends with a line "— from agent chat chat:…, turn N, proposal M (date)". They are written by the entry point that made them.
- What is made is like any local-only thing: delete it one by one, and restore it from "local activity".

### Deleting and restoring

![Local activity. Time, who (AI claude, You, System), what was done (changed, completed, commented, added, deleted, sending, returned, created), the task and the project, newest first](../images/en/tui-local-activity.png)

- A local task is deleted at once with its subtasks and comments, and a local project with everything in it (nothing is queued in the outbox).
- Before deleting, the content is written to `backups/desk-deleted.jsonl`. If it cannot be written, nothing is deleted.
- The TUI's "⌂ Local activity" shows the changes to local data, newest first (who, what, which, in which project). Pressing `e` on a delete line asks "Put back "Research notes" and 2 subtasks?", then puts them back with the same gids in the original project (the work notes project if it is gone). The count is the one from when that line's deletion was made. On a comment's delete line, the comment goes back to its task. Things AI deleted can be restored here too.
- Linked PRs are not shown while the task is deleted, and show again when it is restored (the links are kept).
- Things that include a task being sent cannot be deleted (the reason is shown).
- If there are more subtasks (tasks, for a project) by the time you answer the TUI's confirmation, nothing is deleted and the reason is shown. Deleting it again asks with the number there is now.
- A local project's [named views](features.md#views-of-a-local-project) are kept when it is deleted. Restored, it has the same gid, so they work as before. While it is deleted, `views list` shows "(not found)", and `views rm --project desk:… <name>` deletes them.

#### Undoing a change

`e` on a change's line in "⌂ Local activity" puts the values back to what they were before it, after asking. Use it when AI rewrote a description or a due date and you want the earlier one. It is in the TUI only.

- What can be put back: a task's name, completion, due date, start date, assignee and description, and the text of a message you wrote in the TUI. The type, and messages by others or AI, cannot.
- A field that changed again since is left as it is, so as not to lose the newer value. Put back the newer changes first.
- Putting back is kept as a change too, so it can be put back in turn.
- A task sent to Asana, or being sent, cannot be put back.
- The earlier values are kept only in `store.db`: up to 64 KiB a change and 4 MiB in all. Long texts and old changes past that are not kept ("What it was before is not kept, so it cannot be put back"). They are not shown in `local activity`, MCP, `local export` or the record of the writes.

### Reading the local activity from outside

The record that "⌂ Local activity" shows can be read from outside asagao (by another agent or a script). The CLI is `asagao local activity --json` (`--after`, `--since` and `--limit` choose what to read, `--project` narrows it), and MCP is `list_local_activity` (`after`, `since`, `limit`, `projects`). Both return the same shape.

```json
{
  "items": [
    {"seq": 1043, "at": "2026-12-15T00:51:00Z", "by": "tui", "lane": "prj-b", "op": "approval_sent", "approval_id": "apv_abcdefghijklmnopqrst",
     "kind": "send_to_asana", "task_gid": "desk:8f3a1c0e5b7d2a94", "sent_to": "1209876543299",
     "project_gids": ["desk:0b1c2d3e4f5a6b7c", "1201111111111"]},
    {"seq": 1042, "at": "2026-12-15T00:50:00.123Z", "by": "tui", "lane": "prj-a", "op": "add_comment", "task_gid": "1209876543210",
     "comment_gid": "desk:5c1e7d3b9a2f4e60", "project_gids": ["1201111111111"], "local_project_gids": ["desk:0b1c2d3e4f5a6b7c"]},
    {"seq": 1041, "at": "2026-12-15T00:49:12Z", "by": "mcp:claude-code", "op": "complete_task",
     "task_gid": "desk:8f3a1c0e5b7d2a94", "project_gid": "desk:0b1c2d3e4f5a6b7c", "project_gids": ["desk:0b1c2d3e4f5a6b7c"]}
  ],
  "next_after": 1043,
  "has_more": false,
  "gap": false
}
```

- Each row has `seq` (the record's number), `at` (when it was written, as recorded), `by` (who wrote), `lane` when there is one (the lane of the entry point that wrote it; below), `op` (what was done), the gid it is about (one of `task_gid`, `section_gid`, `project_gid`) and `project_gid` when there is one. `project_gids`, on every row, are the gids of the row's projects (as they were when it was written: a subtask's are those found up its parents, what hangs on an Asana task has that task's, a sent row has those from before and after the send; `[]` for none; `[project_gid]` for a row from before this item). `local_project_gids` is only on the rows about an Asana task [listed by reference](#listing-asana-tasks-by-reference) (its thread, an approval's outcome, ...) and those of the local tasks placed under it (theirs too; 8 tasks up, itself included): the gids of the local projects that list it (as they were when it was written; never sent to Asana). The rows that list, take off or move a reference (`link_task`, `unlink_task`, `move_link`) and those of tasks in a local project have the local project in `project_gids`, and not this item. `comment_gid` is only on the rows of a comment added, edited, deleted or sent to Asana (`add_comment`, `edit_comment`, `delete_comment`, `send_comment`, `send_comment_auto`): the gid of that local comment (`desk:…`; on a sent row too, never the Asana comment's gid), the same as in `get_task`'s `comments[].gid` and `get_local_thread`. Rows from before this item do not have it, nor do the rows of a restore (`restore`) and of a send's outcome (`sent`, `maybe_cleared`, `return` and so on; read the thread to see which message was sent). `sent_to`, on a sent row (`sent`, `send_project`) and an approval's row, is the gid made in Asana (an Item's, for a send to GitHub). **No names nor bodies.** Read a thread's text with `asagao local thread <gid>` (MCP: `get_local_thread`), and a local task with `task show` (`get_task`).
- **Watching**: read first without `--after` nor `--since` (the newest rows and `next_after` to go on from). From then on, pass the last result's `next_after` as `--after`. Every row comes exactly once, none missed and none twice (`seq` grows in the order the writes finished; `at` is not used to go on, as two processes writing at once may record it in the other order).
- **`has_more: true`**: read again at once with `next_after`. Within one read the rows are newest first, but the reads go on from the older side, so the first row is then not the newest of all.
- **`gap: true`** says rows you had not read were dropped (only the newest 500 are kept). Read again the tasks you watch. With old data (a store that dropped rows before this feature), `gap` may be `true` even when no row was dropped (it is approximate).
- `--since <RFC3339>` is for the first read only (the rows written after that time; rows written at the same time by another process are approximate). `--since` never sets `gap`. Use `--after` from the second read on. `--after 0` reads from the oldest row kept, but on a store that ever dropped rows it returns `gap: true` every time: start without arguments instead.
- When the store was made again (deleted), and the `--after` you pass is larger than the newest `seq`, it reads from the start and returns `gap: true`. But if more rows than your `--after` were written after it was made again, this is not noticed (the rows written since then are skipped).
- `--limit` is 1 to 500 (default 100).
- **`--project <name or gid>`** (MCP: `projects`) returns only the rows of that project's tasks and subtasks (those with it in `project_gids` or `local_project_gids`: for a local project, the threads of the Asana tasks it lists and the local tasks under them too). Repeat it for the rows of any of them (at most 10, each at most 256 bytes). It takes Asana's projects and local-only ones, and the `desk:` gid of a local-only project already sent to Asana. A name both have is Asana's, so give the local one by its gid. One not found is an error. With `--after`, `next_after` goes past the rows left out, so a read may return fewer rows than `--limit` and still have `has_more: true`. `gap` is returned whatever the projects.
- **`op`** is the kind of record as it is. For threads: `add_comment` (wrote), `edit_comment` (edited), `delete_comment` (deleted), `delete_anchored` (everything placed on an Asana task deleted at once), `send_comment` (sent to Asana as the user confirmed), `send_comment_auto` (an agent sent it by itself). For tasks: `create_task`, `update_task`, `complete_task`, `reopen_task`, `move_task`, `set_parent`, `delete_task`; and others such as `create_project`, `create_section`, `restore`, `send`, `return`. An approval's outcome ([Waiting for an approval's outcome](#waiting-for-an-approvals-outcome)) is `approval_sent`, `approval_rejected`, `approval_failed` or `approval_held`.
- **`by`** is `tui` (the user in the TUI), `web` (the user in the approval web page), `cli`, `cli:agent`, `mcp`, `mcp:<client name>` or `system`, or `chrome` (what the user wrote in [the Chrome extension](chrome.md#writing-in-the-local-conversation)). `mcp:<name>` is the name an MCP client gave itself (cut at 64 characters), not checked. Use it to tell the user (`tui`) from agents, not as a proof of which agent it was. To notice the user's writes, pick the rows whose `by` is `tui` (a reply written in the Chrome extension is `chrome`). Programs on the same computer can write `chrome` rows too ([Safety of the Chrome extension](chrome.md#safety)).
- **`lane`** is the lane of the TUI, MCP server or CLI that wrote the row (`asagao --lane <lane>`; `asagao mcp --lane <lane>` or a write tool's argument `lane`; the CLI's `--lane` or `ASAGAO_LANE`; see [Telling projects' approvals apart by lane](agents.md#telling-projects-approvals-apart-by-lane-lane)). An approval's row (`approval_*`) has the approval's lane, not that of the entry point that approved it. The rows of an entry point without a lane, those with `by: "system"`, those of the settling after a sync and those from before this item have none. A lane is **an unchecked label**: an agent may give any lane, so use it only to choose whom to wake, and tell the user's writes by `by` (only the rows with `by: "tui"` are the user's in the TUI; an approval's row's lane is the one the agent that asked gave).

#### Watching with watch

`asagao watch` prints a line each time the local-only data changes, until Ctrl-C. Every 2 seconds (`--interval`, 1 second to 1 minute) it reads the local revision, and reads the record only when it changed. The changes a sync found to my Asana tasks and to those listed by reference (lines with `source: "asana"`, [The record of the changes to my tasks](sync.md#the-record-of-the-changes-to-my-tasks)) come out the same way. `--source local` or `--source asana` prints one of them only (both by default). It reaches Asana only with `--sync <dur>` (a sync that only fetches, every 5 minutes to 24 hours; [`watch --sync` and sends delayed](sync.md#watch---sync-and-sends-delayed)).

When the agent itself waits, `asagao agent wait` (`wait_for_activity` with MCP) is simpler ([Noticing the user's writes](agents.md#noticing-the-users-writes)).

| | `asagao watch` | `asagao agent wait` |
|---|---|---|
| Ends | Goes on printing (Ctrl-C ends it) | Returns what is new once and ends |
| Good for | A watcher of your own, keeping lines in a file, other tools | An agent's open session waiting for the next thing |
| Gives | The rows of every writer (choose by `by` yourself) | What the user writes, the outcomes of approvals and Asana's changes (agents' rows with `--include-agents`) |
| Requests from the TUI's `@` | Not given | Can be taken. While it waits, the TUI shows the agent as watching |
| Syncing | With `--sync` | None |

```sh
# The watcher (keep it running, in a herdr workspace for example)
asagao watch --jsonl --state ~/.local/state/asagao-watch.json >> ~/inbox/events.jsonl

# The agent wakes on a new line, leaving out its own writes
tail -n0 -F ~/inbox/events.jsonl | jq -cR --unbuffered 'fromjson? // empty | select(.by != "mcp:claude-code")'
```

```jsonl
{"source":"local","seq":1043,"at":"2026-12-16T09:00:00.123Z","op":"add_comment","task_gid":"desk:8f3a1c0e5b7d2a94","comment_gid":"desk:5c1e7d3b9a2f4e60","project_gid":"desk:0b1c2d3e4f5a6b7c","by":"tui","lane":"prj-a"}
{"source":"local","seq":1044,"at":"2026-12-16T09:01:00Z","op":"approval_rejected","approval_id":"apv_abcdefghijklmnopqrst","kind":"update_task","task_gid":"1209876543211","project_gids":["1201111111111"],"local_project_gids":["desk:0b1c2d3e4f5a6b7c"],"by":"tui","lane":"prj-b"}
{"source":"local","op":"gap","at":"2026-12-16T09:30:00Z","after":1045}
```

- A line of `--jsonl` is an item of `local activity --json` with `source: "local"` added (no names nor bodies; `lane` and `comment_gid` too, only when there is one, never on a `gap` line nor a `source: "asana"` one), oldest first. Without `--jsonl`, the lines are in the same words as `local activity`.
- **Where it starts**: after `--after <seq>` (local) or `--after-asana <seq>` (Asana) when given, after the seq in the `--state` file when there is one, and otherwise from now (older rows are not printed). `--once` stops once it has caught up (for cron, or to check).
- **At least once**: where to go on from is written to the `--state` file after the lines are out. If watch stops halfway, the next run may print the same lines again (none is missed). Drop the repeats by `source` and `seq`. `fromjson? // empty` skips a line written halfway. When the standard output cannot be written (its reader is gone), watch stops with a code other than 0 without writing where it was.
- **A line with `op: "gap"`** says changes not read were dropped (more than 500 changes) or the store was made again; `after` is the seq it had then. Read again the tasks you watch.
- **When the store is made again**, a running `watch` notices it within a minute and stops with a code other than 0. Started again, it begins with a `gap` line. It also stops after 30 failed reads in a row. Have the watcher start it again.
- **The `--state` file** is JSON, `{"local": 1045, "asana": 19}` (the seq of a source not watched with `--source` is left as it is; a file with a bare number is read too; keys it does not know are kept). It is written 0600, replaced from a temporary file. A symbolic link, what is not a regular file, a file over 4 KiB, or contents it cannot read (another JSON file, say) are refused (it does not start from 0 silently; remove the file to start from now). It takes a lock on `<file>.lock`, so that two `watch` do not use the same file. Given with `--after` (`--after-asana`), the file's `local` (`asana`) seq is replaced by it.
- **`--project <name or gid>`** (repeat it) prints only the lines of those projects and the `gap` lines (as `local activity --project`; Asana's lines are narrowed by their `project_gids` and `local_project_gids`, so a local project gives the changes to the tasks it lists too). The seqs in the `--state` file go past the lines left out.
- `events.jsonl` keeps growing. When you rotate it (`mv` it and start a new one), `tail -F` follows the name again.

#### Waiting for an approval's outcome

A write queued for the user's approval (the setting `[write] approval = "required"`, or `--require-approval`) is not sent until the user approves it. Its outcome is a row of the local activity (without `--jsonl`: "approved and sent", "approval discarded", "approved send failed", "approved send held").

| `op` | When | `by` |
|---|---|---|
| `approval_sent` | approved and sent (final) | who approved it (`tui`, `web`) |
| `approval_rejected` | the user discarded it, a reset or a logout dropped it, or Asana refused the task it was to change, which went back to local and left nothing in it (final) | `tui` (`system` when dropped) |
| `approval_failed` | approved, but where it was sent refused it (approved again, `approval_sent` comes later) | `system` |
| `approval_held` | held by the check before sending (it waits until approved again or discarded) | `system` |

- A row has `lane` (the approval's lane, whoever approved it and on a `by: "system"` row too; absent for none), `approval_id` (the id of `approval list --json`), `kind` (the name of the tool or command), `task_gid` (what the first write is about; `desk:…` for a local-only task sent), `sent_to` (the gid of the task made in Asana, when there is one), `project_gids` and `local_project_gids` (the local projects that list what it writes to by reference; absent for none); `edited: true` when the user changed the approval or took lines out of it before approving (absent otherwise; the values are not given). Not the approval's summary, the reason of a failure, nor any text (read them with `asagao approval show <id>`).
- When an approval goes `approval_failed`, approved again, `approval_sent`, there are two rows: tie them by `approval_id`. For a send, the `sent` row (the local task became a mark of the Asana task) comes first, `approval_sent` after it.

```sh
asagao watch --jsonl --state s.json --project "Working notes" --project 1201111111111 \
  | jq -c --unbuffered 'select(.approval_id == "apv_abcdefghijklmnopqrst")'
```

**What a send carries over**: the pull requests linked by hand move to the gid made in Asana once the task is there (`desk:` while it awaits approval; not moved for a send to GitHub). A local thread is sent as Asana comments only with `--with-comments` (`include_comments`); by default it moves to a local task called `Notes on "<name>"`. A conversation with the agent (`ask`) stays on the `desk:` gid.

### Awaiting reply

What an agent asked in a local conversation that you have not replied to yet is marked `?`. Both local tasks' conversations and the local threads of Asana tasks count.

- **The rule**: the last comment of the conversation (not counting `system`'s comments and those copied from Asana) is by AI, and the task is not completed. An Asana task's thread counts only when the task is in the cache and not completed. AI's comment that you checked and sent to Asana counts as yours (one an agent sent by itself stays AI's).
- **How it goes away**: reply in the conversation (in an Asana task's thread, also from [the Chrome extension](chrome.md#writing-in-the-local-conversation)), complete the task, or delete AI's comment. Opening it does not take it away. Editing a comment does not change it.
- **TUI**: the tab "To reply" of `!` lists them, oldest first, with up to two lines of the question. `r` (or `c`) replies, `x` says no reply is needed, `enter` opens the conversation. Once you reply, it leaves the list ([TUI](tui.md#awaiting-reply)).
- **CLI and MCP**: `asagao task list --awaiting-reply --json` (MCP: `list_tasks` with `awaiting_reply: true`). The rows carry `awaiting_reply`, `awaiting_reply_at` (when AI's last comment was written) and `awaiting_reply_by` (who asked). See [CLI](cli.md) and [MCP](mcp.md).
- **What agents are told**: if notes that need no reply go into conversations, they all await a reply. Agents are told to write in a conversation only to ask or tell you something, and to put notes in a local task's description (for an Asana task, a local subtask's attached to it, never the Asana task's description) ([Using asagao from AI agents](agents.md)). Complete the task, or reply briefly, to take away a comment that needs no reply.

## Keeping data safe

### What does not delete it, and when it is deleted

| Event | Local data |
|---|---|
| Incremental and full syncs, Events, Asana's 404 and 403, cleaning up projects and workspaces | Not touched |
| Switching accounts, logging out | Not touched. Local data is not tied to an account |
| Resetting local data (the TUI's `space i`, `asagao reset`) | Not deleted (the confirmation says "The N local-only tasks stay."). Tasks being sent come back to local |
| Rewriting a local task's fields | The earlier values are kept, and can be put back from "⌂ Local activity" ([up to a limit](#undoing-a-change)) |
| Deleting a local task or project | Deleted. Before deleting, it is written to `backups/desk-deleted.jsonl`, and can be restored from "⌂ Local activity" |
| Sending is done | The description is deleted, and only the gid, name and destination stay, as a mark. Comments not sent move to the `Notes on "<name>"` memo |
| Deleting the whole `store.db` | Deleted. Export it first with `asagao local export` |

### Backup files

Both are in `~/.local/share/asagao/backups/` (`$XDG_DATA_HOME/asagao/backups/`), readable only by you (0600), with one line added at a time.

So that they do not grow without end, when a file reaches 500 lines (the same as the number kept in "⌂ Local activity") or 8 MiB, it is renamed `desk-deleted.1.jsonl` (`desk-overwritten.1.jsonl`) and a new file is started. The earlier `.1` is thrown away. Restoring reads both, so at least the newest 500 can be restored (when single entries are large, only as many as fit in 8 MiB). Symbolic links are neither written nor read.

| File | When it is written |
|---|---|
| `desk-deleted.jsonl` | Before deleting a local task, project or comment. Read when restoring from "⌂ Local activity" |
| `desk-overwritten.jsonl` | When you saved in the editor (`e`) and AI had changed that task while it was open (your content is saved, AI's content is left here, and "Overwrote the AI's change (kept in backups)" is shown). When saving failed (it was deleted, or sending had started; what you wrote is left here, and "could not be saved (reason); what was given was kept in <path>" is shown) |

### Exporting

```sh
asagao local export --output desk.json   # the file is 0600; not written through a symbolic link
asagao local export | jq '.projects[].project.name'
```

`store.db` holds local data too. Export it before deleting `store.db` or moving to another computer. Things whose sending is done (sent marks) are not exported. The export writes a temporary file in the same folder and swaps it in when done, so a file in a folder you cannot write to cannot be written (the earlier file's permissions are not kept; it is created again as 0600). There is no command to read it back (`local import`) yet.

The shape of the exported JSON:

```json
{
  "exported_at": "2026-12-01T09:00:00Z",
  "projects": [
    {
      "project":  {"gid": "desk:…", "name": "Work notes", "notes_md": "", "color": "", "archived": false, "…": "…"},
      "sections": [{"gid": "desk:…", "project_gid": "desk:…", "name": "Untitled section", "position": 1}],
      "tasks":    [{"gid": "desk:…", "parent_gid": "", "name": "Steps to fix #123", "notes_md": "…", "completed": false, "due_on": "2026-12-01", "created_by": "mcp:claude-code", "…": "…"}],
      "comments": [{"gid": "desk:…", "task_gid": "desk:…", "text_md": "…", "created_by": "mcp:claude-code", "…": "…"}]
    }
  ],
  "placed": [
    {
      "kind": "task", "gid": "1209876543210", "name": "#123 Login crashes",
      "tasks":    [{"gid": "desk:…", "project_gid": "", "parent_gid": "1209876543210", "name": "Write a test that reproduces it", "…": "…"}],
      "comments": [{"gid": "desk:…", "task_gid": "1209876543210", "text_md": "…", "created_by": "mcp:claude-code", "…": "…"}],
      "field_values": [{"task_gid": "desk:…", "field_gid": "1201111111111", "field_type": "enum", "value": "\"1202222222222\"", "display": "High", "changed_by": "mcp:claude-code", "…": "…"}]
    }
  ]
}
```

`placed` holds the local things placed in Asana. Those attached to an Asana task (`kind` is `task`, [Attaching to an Asana task](#attaching-to-an-asana-task)) are grouped by task, and tasks placed in an Asana project (`kind` is `project`, [Placing in an Asana project](#placing-in-an-asana-project)) by project. `name` is the name last seen.

## Common questions

### I sent it, but it came back to local

When the creation did not reach Asana, the task comes back to local (so that it is not lost). A line with the reason shows in "⌂ Local activity". When Asana refused, "Asana did not take these, so they went back to the desk" is also shown on the TUI's bottom line and after a CLI write (shown separately from changes to things deleted in Asana). When you canceled the send yourself, it says "The send was cancelled, so these went back to the desk".

| Reason | What happened |
|---|---|
| (send cancelled) | The creation was canceled from the changes not sent yet with `!`, with `asagao outbox discard` or with MCP's `resolve_outbox`; or the approval that was to send it was discarded |
| (reset) | The local data was reset before sending |
| (Asana refused) | Asana refused with a 4xx other than 404 (no permission, the project is gone, and so on). Certainly not created |
| (could not send) | No record of sending it was found |

Fields changed as an Asana task (`local:…`) while it was being sent (name, description, completed, due date) are written back to local. If it was only canceled with nothing changed, the local description (headings, links, lists) stays as it was. Fix it and send it again.

When Asana refused, and when you canceled the send yourself, the subtasks made under the task after it was sent (and those under them) and the comments come back to local with it too, where they were made.

- Those from an approval are written by that agent, the others by "System" (it is not known whether you wrote them, or an agent whose writes need no approval). A comment by "System" can be deleted but not edited. The times are those of when they were written.
- What local data cannot hold (attachments, tags, followers, time entries, a like, another person as the assignee, the type and status of an approval or a custom type, values of fields the cache does not know) is not on them. "The desk cannot hold these, so they are no longer on the task" is shown, and each is kept in `!` and in `asagao outbox discarded` (for an attachment, with the place of its copied file). Add again those you need.
- What was moved before it was sent goes back to where it was. The move is kept in `!` with its reason.

When canceling, the question (in the CLI, `outbox discard --dry-run`) says how many tasks under it come back with it, how many moves are undone and how many things are taken off.

When you discard the approval that was to send it, the changes in that approval are dropped, and only what was added under the task from outside it (subtasks and comments you added, changes of other approvals) comes back with it. What was added under a subtask that approval makes goes with that subtask (the question before discarding names it among what is removed). While an agent's approval waits under the task, the send cannot be canceled from the changes not sent yet: approve or discard that approval first.

When Asana refuses a task that was to be made in Asana from the start, it does not come back: it stays in `!` as failed, and its subtasks keep waiting to be sent. Canceling that creation yourself deletes the task with everything under it. A local task that was being sent under it comes back to local, but the subtasks and comments added under that one after it was sent are deleted: to keep them, cancel the creation of the local task first.

### It cannot be sent (checking Asana)

A task that came back to local when it was sent before, without knowing whether it reached Asana (canceled after a 5xx or a lost connection, for example). So that it is not created twice, the next sync looks in Asana for a task with the same name, and until then sending it is refused.

- Found: that task is taken as where it was sent, and it leaves local (it is not created again).
- Not found: the mark is removed. It can be sent again as usual.
- Could not be checked (offline, for example): the next sync checks again.

### What I added moved to a memo

When a task that you added to while it was "checking" is found in Asana, the description and comments you added are not deleted; they move to a local task called `Notes on "<name>"`. Comments kept local without being sent also move to the same memo when sending is done. The memo's description says "Task sent to Asana: <gid>". It is an ordinary local task, so reading, rewriting and deleting work as usual (the comments moved there keep their writer, so [only their writer can edit them](#who-can-edit-and-delete-local-comments)).

### Where are the comments I sent?

- Comments sent ("Send it with its N comments", `--with-comments`, `include_comments: true`) are on the Asana task, as comments by you, at the time they were sent. Messages an AI wrote end with the line of the setting `[write] agent_comment_footer` when it is set (whoever sends them).
- Comments not sent move, when sending is done, to the local `Notes on "<name>"` memo. Giving the old `desk:` gid to MCP's `get_task` returns this memo's gid in `memo_task`.

### `local:` and `desk:`

| gid | What it is | Does it reach Asana? |
|---|---|---|
| `desk:…` | Local-only tasks, projects and comments | No |
| `local:…` | An **Asana** task created offline (a temporary gid before it is sent) | Yes, always, on the next sync. Once it arrives, it is replaced with the real gid |
| Digits only | An Asana task | It is in Asana |

When you send a local task, it is `local:…` while being sent, and a gid of digits once sent. Reading it by its old `desk:` gid after sending points you to where it was sent, and writes are refused, naming the gid it was sent to (so that a write meant to be local does not show up in Asana).

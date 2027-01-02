# Sync and offline

asagao keeps Asana's data cached in a local store (SQLite) and works from it. This page covers what is fetched and when, how offline changes are sent, and how to find what the cache lacks.

```mermaid
flowchart LR
    subgraph local["this computer"]
        UI["TUI / CLI / MCP"]
        DB[("local store<br>store.db")]
        OB["changes not sent yet<br>(outbox)"]
    end
    Asana[("Asana")]
    UI -- "read" --> DB
    UI -- "write" --> DB
    DB -. "queue the change" .-> OB
    OB -- "send (push)" --> Asana
    Asana -- "bring in (pull)" --> DB
```

## A project's tasks are fetched when you open it

With many projects, the first sync that fetches every task takes long and easily hits Asana's request limit (150 a minute on the free plan). So a sync fetches the whole list of projects, but fetches tasks (and sections, statuses and the changes since last time) only for some projects.

```mermaid
flowchart TD
    S["sync"] --> P["the list of projects<br>(all)"]
    S --> M["My Tasks (assigned to you) and the inbox<br>(every time, whatever project the tasks are in)"]
    S --> Q{"fetch this project's tasks?"}
    Q -- "yes" --> Y["tasks, sections, statuses<br>after it is opened, the changes since last time"]
    Q -- "no" --> N["in the list only<br>fetched on the spot when opened"]
```

Tasks are fetched for projects that match any of these.

| Matches | Notes |
|---|---|
| A project opened once | Chosen in the TUI, or given to the CLI's `task list --project` or `search --project`, MCP's `list_tasks` and so on. After it is opened, each sync fetches the changes since last time |
| A favorite project | |
| A project synced by an earlier version | What you could see before stays after updating |
| The projects of the Asana tasks [listed in local projects by reference](local.md#listing-asana-tasks-by-reference) | To keep the listed tasks fresh. Up to 50 projects are added (the projects opened and the favorites are not counted); they are dropped when no longer needed. Listed tasks gone from the cache are tried again, 20 at each sync |
| With `all_projects = true` | Every project |

### Projects whose tasks are not fetched yet

| Where | What is shown |
|---|---|
| The TUI's sidebar | `◌` |
| The CLI's `project list` | `[tasks not fetched]` |
| MCP's `list_projects` | `unfetched: true` |

- Opening one fetches it on the spot (in the TUI, when the cursor stays on it a moment; just passing over it does not fetch it).
- When you open one offline (the TUI's `--offline`, the CLI's `--offline`, or when Asana cannot be reached), "not fetched yet" is shown, and it is fetched on the next sync. Until then, only the tasks in the cache by other routes, such as My Tasks, are shown.
- A cache-only search does not look inside projects not fetched yet (it adds how many). To search in Asana too, use `--remote`.

### How fresh a project is

`tasks_synced_at` tells as of when a project's tasks match Asana's.

| Where | Key |
|---|---|
| The CLI's `project list --json`, MCP's `list_projects` and `get_project` (in `project`) | `tasks_synced_at`: the start of the sync that brought the tasks in line with Asana (UTC) |
| The CLI's `sync status` (`--json` too), MCP's `sync_status` | `skipped`: the projects the last sync could not fetch (`gid`, `name`, `status`, `reason`); `[]` when there are none |

- It advances with every sync that reaches the project, even when nothing changed. A project the last sync brought in line has the same time as `last_sync`. An earlier time means the last sync could not do so (no access, an error of Asana, too many changes to read at once and so on).
- Opening a project fetches it alone, so its time can be later than `last_sync`.
- `tasks_synced_at` is absent when not all of its tasks are fetched yet (none, or the completed ones are missing), when no full sync has run since you updated to a version with this key, and for local and GitHub projects. After an update it appears from the next full sync (every 24 hours); run `asagao sync --full` to have it now.
- Judge freshness by `tasks_synced_at`. Not being in `skipped` does not prove a project is fresh: a project never opened is not fetched, so it is not in `skipped` either. When `skipped` itself is absent, no sync has finished since the update, or an older version of asagao without this key ran the last one.
- **Limits**: a task deleted in Asana or removed from the project can stay until the daily full sync if Asana's change feed did not report it. A change the feed did not deliver is not seen until the hourly refetch. `tasks_synced_at` advances in both cases.
- When Asana fails to return a changed task because of a temporary error, what it did return is stored and the next sync reads the same changes again (`tasks_synced_at` stays until then). If it still fails, the hourly refetch fetches all of the project's tasks. Even then, a deleted subtask that Asana keeps answering with an error for can stay until the daily full sync.

### Completed tasks and settings

- For a project or My Tasks fetched for the first time, open tasks are fetched and shown first, and tasks completed within `completed_days` days are fetched after them. With `completed_days = 0`, completed tasks are not fetched.
- `lazy_projects = false` brings back the earlier behavior (all tasks of the projects you are a member of are fetched from the start, completed ones at the same time).
- At the end, `asagao sync` prints the number of requests to Asana and the number of projects that are in the list only.

| Setting (`[sync]`) | Default | Meaning |
|---|---|---|
| `completed_days` | 14 | How many days of completed tasks to keep (0: completed tasks are not fetched) |
| `lazy_projects` | true | false: fetch all tasks of the projects you are a member of from the start |
| `all_projects` | false | true: fetch the tasks of every project from the start (including ones you are not a member of) |

## Offline edits

Completing, creating and commenting are first applied to the local store, then saved as a "change not sent yet" and sent to Asana right away. When offline, the change is kept and sent on the next sync.

```mermaid
flowchart TD
    E["make a change (complete, create, comment...)"] --> L["applied to the local store<br>saved as a change not sent yet"]
    L --> On{"online?"}
    On -- "yes" --> C["compare with Asana's current values"]
    On -- "no" --> W["keep it"] -- "next sync" --> C
    C -- "no disagreement<br>(or a change to another field)" --> Send["send to Asana"]
    C -- "a field you changed was<br>changed to another value in Asana" --> Conf["conflict<br>kept without sending"]
    Send -- "not accepted" --> Fail["a change that could not be sent<br>kept with the reason"]
    Conf -- "take yours with the TUI's !<br>or outbox resolve" --> Send
    Conf -- "take Asana's" --> Keep["Asana's value stays"]
```

- Before sending, asagao checks the current value in Asana. If a field you changed was also changed to another value in Asana, the change is kept unsent as a **conflict**, and you can choose which to take (the TUI's `!` or `outbox resolve`). A change to a different field is sent as it is. The TUI's screen is in [Changes not sent yet and conflicts](tui.md#changes-not-sent-yet-and-conflicts).
- Of the changes waiting, you can send only the ones you choose first (`y` in the TUI's "Not sent", the CLI's `asagao outbox send <id>...`). What must go before them (creating the task, for example) is sent with them. The others are not held back: they go with the next sync.
- When the connection stays open but no answer comes, asagao gives up once nothing has moved for 60 seconds. A large attachment or a slow line is not cut while it is moving (after an attachment has been handed over, the wait is up to about 3 minutes, depending on its size). A change given up on may have reached Asana, so one that could be made twice is first looked for in Asana at the next sync, and sent only if it is not there.
- When Asana's answer is cut short, sending stops there and the change is sent again at the next sync. If the answer to the same change is cut short again at the next sync, only that change and those that wait for it (changes to the same task, and moves, deletes, tags and others that cannot overtake earlier changes) are left, and the other changes are sent ahead.
- A task created offline gets a temporary ID (`local:...`), which is replaced with the real ID after it is sent.
- For a task with changes not sent yet, the local values are shown even after a sync fetches Asana's values.
- When you move a subtask out of its parent and then delete that parent, the delete waits until the move reaches Asana (Asana deletes the subtasks with the parent). It also waits while the move has failed or awaits approval; the reason is shown with the delete in the changes not sent yet (for an approved delete, in the list of approvals). Other changes are sent without waiting.
  - If the move is discarded, or the new parent is gone, the subtask is back under the old parent, so the delete is withdrawn and the reason is kept in the recently dropped changes (an approval's delete is held). To delete the subtask too, delete the parent again.
  - When the cache alone cannot tell whether the moved subtask was under that parent, asagao reads Asana before sending the delete. If it cannot tell even then (an error from Asana, or a very large tree), the delete stays with the reason and is checked again at the next sync.
- When you move a task under a local-only task waiting to be sent, and Asana then does not accept that parent's creation, the moved task goes back to where it was. The move is kept in the recently dropped changes with the reason.
- The subtasks made under that parent, and the comments, [come back to local](local.md#i-sent-it-but-it-came-back-to-local) with it (they are not taken as deleted in Asana).

### GitHub Project fields

Changes to the fields of an Item in a [GitHub Project](github.md#writing-changing-fields) are queued in the same "changes not sent yet" (`--json` of `asagao outbox list` gives `place: "github"`).

- They are sent during the GitHub sync (before and after fetching) and right after you change them. They are sent under a different lock from Asana's sending, so neither waits for the other.
- Before sending, asagao reads GitHub's current value; if the change has already arrived it is not sent, and if the same field was changed in GitHub, it becomes a conflict. If the Item was removed from the Project, the change is dropped and shown in "Changes dropped lately".
- Even after a sync fetches GitHub's values, the queued values are shown. For 10 minutes after a change is sent, the display does not go back to the old value from before it was sent.
- Resetting Asana (`asagao reset`, the TUI's `space i`) does not touch GitHub changes. Logging out of GitHub, and switching to another account, move the GitHub changes not sent yet to "Changes dropped lately".
- Sending a local-only task to GitHub (`m g`, `task send --github-project`, `send_to_github`) also queues the creation of the draft or Issue and the Status and due date changes in the same outbox, and sends them the same way. When no answer came to a create request, asagao looks for it in GitHub by its marker before sending again, so it is not created twice ([GitHub's "When it is not known whether it was sent"](github.md#when-it-is-not-known-whether-it-was-sent)). [Comments on GitHub Issues and PRs](github.md#commenting-on-issues-and-prs) work the same way.

### When the plan or permissions do not allow sending

Adding an option to a custom field, and adding or removing a field on a project, are handled as follows depending on Asana's answer. A change that could not be sent stays in "changes not sent yet" with the reason.

| Asana's answer | What happens |
|---|---|
| 402 (not in the plan) | Not shown in that workspace for 24 hours (tried again after that) |
| 403 (editing options is restricted, no permission) | Not shown for that field or project |

- A value that uses an option added offline waits, unsent, until the option is created.

### Fetched only by the periodic fetch

- The list of the workspace's custom fields (the ones that can be added to a project).
- The teams you are in and your favorite projects. When they could not be fetched (except 402 and 403, which mean the plan does not allow it), they are fetched again on every following sync (adding 1 or 2 requests each time).

## Finding tasks the cache lacks

A search usually looks only in the local store. Tasks in projects that are not synced ([projects not opened yet](#a-projects-tasks-are-fetched-when-you-open-it) and so on) and old completed tasks can be found by searching in Asana too.

| Where | How to search in Asana too |
|---|---|
| CLI | `asagao search <words> --remote` |
| TUI | Enter the words with `/`, then `tab` |
| MCP | `remote: true` in `search_tasks` |

- The tasks found in Asana are added after the local results (the other filters apply to both). The tasks found go into the cache (tasks that are not synced are removed by the next full sync).
- When offline or when Asana cannot be reached, only the local results are shown, with the reason the search could not be made (the CLI prints it on standard error; the `--json` shape does not change).

### Switching by plan

Asana's search API is only on paid plans (premium and up). When it cannot be used, asagao switches as follows for each workspace.

```mermaid
flowchart LR
    A["search API<br>(also looks in descriptions and comments)"] -- "402" --> B["typeahead for 24 hours<br>(the start of task names only)"]
    B -- "402" --> C["no search in Asana<br>for 24 hours"]
    B -. "tried again after 24 hours" .-> A
    C -. "tried again after 24 hours" .-> A
```

- Typeahead (a search by the start of a name) looks only at task names, so words in descriptions or comments are not found.
- It tries again after 24 hours, so once you upgrade the plan it simply starts to work.

### Resolving names

For `@assignee` and `#tag` in quick add, `task assign` and `task create --assignee`, and the assignee in MCP's `create_task` and `update_task`, asagao asks Asana by name (typeahead) only when nothing in the cache matches, puts the people and tags it found into the cache, and reads again. Offline, it reads from the cache only.

## Local-only data

[Local-only tasks](local.md) (gid `desk:…`) are kept in separate tables of the same `store.db` and are cut off from syncing. A sync neither reads nor writes them (it only notes again the names and projects of the Asana tasks [listed by reference](local.md#listing-asana-tasks-by-reference)), and resetting, switching accounts and logging out do not delete them. They are not sent to Asana. Only when you send one is it queued in the outbox as a `local:…` task, like a task created offline, and sent by the usual push.

The record of the changes to tasks and the local activity also keep the gids of the local projects that list the task by reference (`local_project_gids`). They stay on this computer too, and are never sent to Asana.

The diagrams of how it works are in [How it works](local.md#how-it-works), the sending flow in [The sending flow and matching](local.md#the-sending-flow-and-matching), and backups and exporting in [Keeping data safe](local.md#keeping-data-safe).

## The record of the changes to my tasks

When a sync's fetch finds that a task assigned to me changed, it records it (a task assigned to me before or after the change is recorded, so being taken off a task is recorded too). A task assigned to someone else is recorded too when it is [listed in a local project by reference](local.md#listing-asana-tasks-by-reference) (and a subtask when one above it is). Writes to Asana that were dropped are recorded as well. Every sync records (the TUI's sync every 5 minutes, `asagao sync`, MCP's `sync`, `asagao watch --sync 5m`).

Read the record with `asagao task changes --json` (MCP: `list_task_changes`); to get each change as it comes, use `asagao watch --jsonl` ([CLI](cli.md), [Watching with watch](local.md#watching-with-watch)). The result has the shape of `local activity` (`items` newest first, `next_after`, `has_more`, `gap`). Read first without arguments, then pass `next_after` as `--after` (`after`) each time: every row comes once, none missed.

```jsonl
{"source":"asana","seq":17,"at":"2026-12-16T09:05:01Z","op":"task_changed","task_gid":"1209876543210","project_gids":["1208000000000001"],"changed":["due","completed"],"modified_at":"2026-12-16T09:03:12.456Z"}
{"source":"asana","seq":18,"at":"2026-12-16T09:05:01Z","op":"task_added","task_gid":"1209876543299","project_gids":[],"modified_at":"2026-12-16T09:04:00Z"}
{"source":"asana","seq":19,"at":"2026-12-16T09:10:00Z","op":"write_dropped","task_gid":"1209876543210","write_kind":"update_task","discard_id":42}
{"source":"asana","seq":20,"at":"2026-12-16T09:15:01Z","op":"task_changed","task_gid":"1209876543400","project_gids":["1208000000000009"],"local_project_gids":["desk:0b1c2d3e4f5a6b7c"],"changed":["completed"],"modified_at":"2026-12-16T09:13:40Z"}
```

- **`project_gids`**: the projects the task is in. For a subtask in none, those of the first ancestor in one, up to 8 parents up. A `write_dropped` row has those of its task too (none when not known). `--project <name or gid>` (MCP: `projects`) keeps only the rows with it (repeat it, at most 10; `next_after` goes past the rows left out).
- **`local_project_gids`**: the gids of all the local projects that list the task, or one above it (8 tasks up, itself included), by reference. They are as they were when the row was recorded: listing or taking off later does not change it (`task_changed` has those from before and after the change). Left out when there is none, and on rows from before this item. A row of a task not assigned to me always has it. A row that has it may still be of my task: see the assignee with `asagao task show`. `--project <name or gid>` with a local project keeps the rows with it here. It is never sent to Asana.
- **`op`**: `task_added` (a task of mine that was not here came in; `project_gids`; never for a task assigned to someone else, listed or not), `task_changed` (`changed` names what changed), `task_removed` (Asana said the task is gone or not shown to me, and it was removed here), `write_dropped` (a write to Asana was dropped; `write_kind`, and `discard_id`, the same as the `id` of `asagao outbox discarded`).
- **The names in `changed`**: `name`, `notes`, `completed`, `assignee`, `due`, `start_on`, `resource_subtype`, `parent`, `projects` (projects and sections), `tags`, `custom_fields`, `other` (only Asana's `modified_at` moved: a comment, an attachment, ...). Followers, likes and dependencies are not compared.
- The record has no names nor texts (gids, times and fixed names only). Read a task with `asagao task show <gid> --json` (`get_task`). Who changed it is not known. `at` is when it was recorded here, not Asana's `modified_at`.
- The newest 1000 rows are kept (they fill sooner when tasks of a large board are listed and changed all at once). When rows were dropped before you read them, `gap` is `true` (in `watch`, a line with `op: "gap"`): read again the tasks you watch. A sync with another account (the record is emptied) and a store made again give `gap` too.
- The first sync (also after a reset) records nothing. The clean-up of a full fetch (dropping completed tasks past the days kept, and so on) is not recorded. Writes dropped together by a reset, GitHub's and those dropped by an account change are not `write_dropped`.

### Changes the record misses

- When something other than a sync brings another person's change in first (opening a task, a search, the reread after a send), the sync finds no difference and records nothing.
- Being taken off a task in a project that is not synced is not recorded (My Tasks fetches only the tasks assigned to me).
- Right after you sent a comment or the like, a fetch where only `other` changed is not recorded (so that your own sends do not come back). Another person's comment in that same time is not recorded either. For a listed task not assigned to me, it is left out only when Asana's `modified_at` is within 2 minutes of my send (later than that, an `other` row comes; when this computer's clock is more than 2 minutes slow, my own comments come too).
- For a listed task not assigned to me, a change of comments only (`other`) comes with the hourly fetch, so up to about an hour late. A subtask's comments come only when its parent is fetched again too.
- When a listed task is in a project that is not synced (past the 50 added for references, archived, or not visible) or in no project, its changes are not recorded unless it is assigned to me. `asagao sync` tells when there are more than 50.
- In the full fetch after about 24 hours without a sync, tasks deleted meanwhile, or moved to a project that is not synced, are cleaned up without a row. Nor is there one when a task completed before comes in later, in a project synced for the first time because of a reference.
- When a subtask of a listed task moves under one that is not listed, and a task below it (assigned to someone else) changes in the same sync, the change to the one below may not be recorded (the row of the subtask that moved is).
- In the first fetch after a task is listed, if what was here was old, one row comes with what had changed in Asana before it was listed.

### `watch --sync` and sends delayed

`asagao watch --sync 5m` runs a sync that only fetches (as `asagao sync --pull-only`: changes not sent stay queued) when it starts and every 5 minutes (5 minutes to 24 hours). Use it when the TUI is not open (not with `--source local`). The sync's result is not printed; a failure is one line on the standard error, and it tries again next time (offline, logged out, another asagao syncing). When the logged-in account is not the one the local data belongs to, watch stops with a code other than 0.

While it fetches, it holds the sync's lock: sends by the TUI, `asagao sync` and MCP meanwhile are put off as "another asagao is syncing", and the TUI sends again a little later. They are delayed only while the fetch runs (seconds mostly; tens of seconds with many projects). That is why the shortest is 5 minutes.

## Syncing on a schedule and writing to a file

An agent inside a sandbox (a container) touches neither Asana nor the token. If the host syncs on a schedule and writes a project's tasks out as JSON, the container side only has to read that file. asagao has no scheduler of its own, so run it with the OS's launchd (macOS) or cron (Linux and others).

```sh
#!/bin/sh
# ~/bin/asagao-export.sh
set -eu
A=/usr/local/bin/asagao   # launchd's PATH is narrow, so write an absolute path (find it with `command -v asagao`)
# If the sync fails, do not write. The file's modification time is then the time of the last successful sync.
"$A" sync
"$A" task list --project Prototype --include-subtasks --all \
  --output /work/shared/asagao-out/tasks.json
```

For launchd (every 10 minutes), write `~/Library/LaunchAgents/local.asagao.export.plist` and start it with `launchctl load ~/Library/LaunchAgents/local.asagao.export.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>local.asagao.export</string>
  <key>ProgramArguments</key><array><string>/bin/sh</string><string>/Users/you/bin/asagao-export.sh</string></array>
  <key>StartInterval</key><integer>600</integer>
  <key>StandardErrorPath</key><string>/Users/you/Library/Logs/asagao-export.log</string>
</dict></plist>
```

cron (every 10 minutes):

```
*/10 * * * * $HOME/bin/asagao-export.sh 2>>$HOME/.local/state/asagao-export.log
```

- **The file written** is the same JSON as `--json` (an array of task rows), readable only by you (0600). It is swapped in after it is fully written, so a reader never reads a half-written file. It is not written through a symbolic link.
- **Mount the folder into the container, not the file.** Because the file is swapped in, if only the file is mounted, the container keeps seeing the earlier file.
- **How old it is** shows in the file's modification time (the JSON has no time in it). Whether syncs keep failing shows in the log.
- **The count**: `--json` holds only the array of rows, with no `note`. Things like being cut by `--limit` go to standard error (the log).
- **While the TUI or an MCP server is syncing**, `sync` says "Another asagao is syncing", does nothing and exits with 0. Writing goes ahead (it writes the cache with that sync's results).
- **The token store** must be one that can be read with no screen (keychain, file). 1Password stops when it asks to be unlocked.
- **For milestones only**, use `--type milestone`. With `--type` alone and no `--project`, the assignee defaults to you, so add `--assignee any`.

## After updating asagao

After updating asagao to a new version, restart the running MCP servers (and TUIs). In Claude Code, reopen Claude Code or reconnect asana from `/mcp`.

The first time the new version starts, it moves the local store to the new format (a copy from before the move is kept in `~/.local/share/asagao/backups/`; [the steps to go back to the earlier version](setup.md#going-back-to-an-earlier-version-after-updating)). An MCP server running since before the update is still the old version, so it cannot read and write the moved local store correctly, and syncs and writes may fail until it is restarted. In particular, versions from before GitHub Project fields could be changed keep GitHub changes unsent as unknown changes, but resetting Asana (`asagao reset`) in such a version deletes the GitHub changes too. Versions from before the place that records sent local items changed fail to re-point a local task after its creation was sent (the creation is left as not known whether it was sent, and the new version matches it in Asana, so it is not created twice). After updating, always restart.

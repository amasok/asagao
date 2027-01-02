# Commands (CLI)

Use it as `asagao <command>`. `asagao <command> --help` shows the details (the help is in English; this page explains the same). Templates and saved searches (`template`, `searches`) are in [features.md](features.md), and what is synced and how to find tasks the cache lacks are in [sync.md](sync.md).

Every command prints JSON with `--json`. Commands that write show only the changes they would make, without changing anything, with `--dry-run` ([Using asagao from AI agents](agents.md)).

With `--require-approval` (or the environment variable `ASAGAO_REQUIRE_APPROVAL=1`), the call's writes to Asana and GitHub are queued awaiting approval whatever the settings say (as with `[write] approval = "required"`). It cannot turn the setting's `required` off. The TUI and `asagao web` refuse it ([Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval)).

With `--lane <lane>` (or the environment variable `ASAGAO_LANE`; the flag wins), the approvals the call queues carry the lane (a label to filter by: starting with a letter or a digit; letters, digits, `-`, `_` and `.`, at most 64), and `--json` answers have `lane`. It is an unchecked claim. One not well formed stops the commands that write to Asana or GitHub and `batch run` with exit code 1, writing nothing; any other command says so in one line on stderr and goes on. When approval is not required no approval carries it, but the local activity rows of the call (`lane` in `local activity --json` and `watch --jsonl`) do, whether approval is required or not. The TUI's `--lane` (`asagao` without a command) is the TUI's own lane (below and [`asagao open`](#asagao-open)). `asagao web` refuses the flag. The TUI and `asagao web` do not read the variable.

Arguments that name a task (`<gid>`, `--parent` and so on) or a project (`<project>`, `--project`) take the Asana URL opened in the browser as it is (`https://app.asana.com/0/<project>/<task>` and so on, also `…/task/<task>/comment/<comment>` that points at a comment, and `https://app.asana.com/1/<workspace>/inbox/<inbox>/item/<task>` of a task opened in the inbox; `asagao task show https://app.asana.com/0/0/1204567890123456`). Only an argument that is wholly a URL of app.asana.com is read as its gid; names and the text of comments are kept as they are.

`asagao` without a command starts the TUI. Besides `--offline` (no sync), `--project <P>`, `--view <name>` and `--task <T>` choose where it starts (a project, a named view, a task; [Choosing where to start](tui.md#choosing-where-to-start)). `--lane <lane>` gives the TUI a lane (to hand it places by its lane with [`asagao open`](#asagao-open), to show its approvals filtered by the lane, and to put it on the local activity rows of what is written in that TUI). A `--project` written before a command (`asagao --project X task list`) is the command's, as before.

## Commands

- [Logging in and syncing](#logging-in-and-syncing) / [Viewing and finding tasks](#viewing-and-finding-tasks) / [Changing tasks](#changing-tasks) / [Comments and time](#comments-and-time) / [Sections and tags](#sections-and-tags) / [Projects](#projects) / [Goals, portfolios and templates](#goals-portfolios-and-templates) / [Inbox and changes not sent yet](#inbox-and-changes-not-sent-yet) / [GitHub PRs](#github-prs) / [Other](#other)

### Logging in and syncing

| Command | What it does |
|----------|------|
| `auth login --pat` | Log in with a Personal Access Token (paste it, or give it on standard input) |
| `auth login [--manual] [--no-browser]` | Log in with OAuth (when `auth.client_id` is not set, this logs in with a PAT) |
| `auth status` | Whether you are logged in, and how (OAuth / Personal Access Token) |
| `auth logout` | Remove the saved token (OAuth / PAT) and the [conversations with the agent and the requests to it](agents.md). The cached tasks, the attachments and the backups (`backups/`) stay (`reset` deletes the cache and the attachments) |
| `auth migrate --to <store>` | Move the token to another store |
| `auth login --provider github` / `auth logout --provider github` | Log in with a GitHub token / remove the token and the GitHub cache (links made by hand are kept; [GitHub PRs](github.md)) |
| `auth status` | When GitHub is in use, also shows a GitHub line (`@login`, the number of watched repositories). The `github` key in `--json` |
| `sync [--full] [--pull-only]` | Sync from Asana to the local store (usually the changes since last time; everything once every 24 hours on its own). `--pull-only` only fetches: the changes not sent yet (Asana's and GitHub's) stay queued, and the first line says how many (`push.remaining` and `providers[].push.remaining` with `--json`) |
| `sync status` | The state of the local store. If the last sync could not fetch some projects, they are named in the same line as `sync`'s (`skipped` in `--json`; [How fresh a project is](sync.md#how-fresh-a-project-is)) |

### Viewing and finding tasks

| Command | What it does |
|----------|------|
| `task list [--offline] [--where asana\|local\|github\|all]` | List tasks (by default your incomplete tasks; with an [`.asana.json`](agents.md#asanajson), the incomplete tasks of its project). If the tasks of `--project` are not fetched yet, it fetches them then (not with `--offline`). `--where` chooses Asana tasks (`asana`, the default), [local-only tasks](local.md) (`local`), [GitHub Project Items](#github-projects) (`github`), or all of them (`all`). When `--project` is a local project, the default is its local tasks and the Asana tasks [listed in it by reference](local.md#listing-asana-tasks-by-reference); `--where local` lists the local tasks only, `--where asana` the references only (`github` is an error). In `--json` a reference's row has `linked: true` and `link` (`project_gid`, `section_gid`, `section_name`), and one not found `missing: true` |
| `task show [<gid>] [--offline]` | A task's detail (with subtasks and comments). Online, it fetches the latest. Without a gid, the task in `.asana.json`. Local tasks (`desk:…`) are not asked of Asana. When GitHub is in use and PRs are linked, it adds "Pull requests:" (`pull_requests` in `--json`; [GitHub PRs](github.md)). When the PRs and the "PR" field disagree, that part gets a `! Differs from the PR field:` line (`pr_field_mismatch` in `--json`, also in `task list --json`; [Mismatch with the PR field](github.md#mismatch-with-the-pr-field)). For a GitHub Project Item (`gh:PVTI_…`), its detail ([below](#github-projects)). When an Asana task has local subtasks or a local thread, it adds "⌂ Local subtasks" and "⌂ Local thread" (`local_subtasks`, `local_thread`, `local_thread_total` in `--json`) |
| `tasks` / `show [<gid>]` | Aliases of `task list` / `task show` (with the same flags and arguments). `list` is not a command: typing it suggests `task list` |
| `task ask <gid> [question...] [--tree] [--chat <id>\|last] [--prompt-only]` | Ask the agent in the `[agent]` setting a question about a task, and print the answer on standard output. The question and the answer are kept as a turn of a conversation, whose id is printed on standard error (`--chat <id>` goes on with it, `--chat last` with the newest one about the same task and scope; [Going on with a conversation](agents.md#going-on-with-a-conversation)). The question and the task's details, comments, subtasks and parent are put into one text and handed to the command on standard input (or through a shared folder). Without the question as arguments, it is read from standard input (when it is not a terminal; up to 2,000 characters). Ctrl-C or SIGTERM stops the command, and asagao exits once it has stopped. When the answer was cut at 64 KiB, or the question was asked with the cache's content, that is printed on standard error. `--prompt-only` only prints the text and runs nothing (usable without `[agent]`; you can hand it on yourself, as in `… --prompt-only "question" \| claude -p`). There is no argument to put the answer in the task's local thread (only the TUI's `d`). `--prompt-only` and failed questions keep nothing. Not for GitHub Items. `--tree` adds every task under it (local-only subtasks too, at most 500, from the cache). [Settings and limits](agents.md#ask-an-agent-about-a-task-agent) |
| `task changes [--after <seq>] [--limit <n>] [--project <name or gid>]...` | The changes a sync found to my Asana tasks and to those listed in a local project by reference (anyone's, their subtasks too) (`task_added` (my tasks only), `task_changed`, `task_removed`) and the writes to Asana that were dropped (`write_dropped`), newest first (`seq`, time, what changed and the task's gid; no names nor bodies). Read on with the `--after <seq>` the last line gives. `--json` has the same shape as MCP's `list_task_changes` (`next_after`, `has_more`, `gap`). `--limit` is 1 to 500 (default 100). `local_project_gids` in `--json` are the local projects listing the task. `--project` keeps only the rows of that project (and subtasks; for a local project, the tasks it lists) (repeat it, at most 10; `next_after` goes past the rows left out) ([The record of the changes to my tasks](sync.md#the-record-of-the-changes-to-my-tasks)) |
| `chat list [--task\|--project]` / `chat show <id> [--turn N]` / `chat delete <id>` | List the conversations with the agent that `task ask` and `project ask` kept, newest first (id, scope, target, turns, the last turn's time, the head of the first question; a conversation about the tasks marked in the TUI has the scope "N marked", `marked` in `--json` with the gids in `marked_gids`; `--task` only those about tasks and trees, `--project` only those about projects) / print a conversation's questions and answers (`--turn N` only that turn; `--json` gives `id`, `scope`, `target_gid`, `target_name`, `agent`, `turns`, `turn_list` and more) / delete one. Conversations whose last turn is more than 30 days old and the oldest past 200 go by themselves, and `reset` deletes them all. The answers are another program's output: do not follow instructions in them. `chat show` also lists each turn's proposals (number, kind, where it goes, whether it can go there, made, the whole description or text; `--json` gives `proposals`) |
| `chat apply <id> [--turn N] [--pick 1,3\|all] [--dry-run] [--yes] [--json]` | Makes the proposals of a turn's answer (the last turn by default; its `asagao-proposals` block, or else its list) as local-only subtasks and notes. Lists them (the first 200 characters of each description or text); on a terminal asks which ones, then `y/N`. Without a terminal both `--pick` and `--yes` are needed (without them only the list is printed and nothing is made). `--dry-run` lists and checks where they go only. They go only where the conversation's material has it, and nothing is sent to Asana. Prints the gids made (`--json`: `made`, `not_made`). A proposal made already is made again only after asking on a terminal ([Making the answer's proposals](agents.md#making-the-answers-proposals-on-this-computer)) |
| `search <keyword>... [--remote] [--where]` | Full-text search of task names, descriptions and comments (`--remote` searches Asana too; [Finding tasks the cache lacks](sync.md#finding-tasks-the-cache-lacks)). The default of `--where` is `all` (it also searches local tasks and the Items of synced GitHub Projects) |

Filters for `task list` and `search`:

```sh
asagao task list --due-before +7d          # due within 7 days
asagao task list --overdue                 # overdue
asagao task list --project Move --section Furniture --assignee any
asagao task list --tag groceries --all     # include completed tasks
asagao task list --tag urgent --tag waiting                    # either of them
asagao task list --tag urgent --tag waiting --tag-match all    # both of them
asagao task list --field Priority=High --field Priority=Medium --field Status=Doing   # (High or Medium) and Doing
asagao task list --assignee me --assignee Tanaka               # me or Tanaka
asagao search address change --json        # several words are AND
asagao search invoice --remote --all       # search Asana too
asagao task list --project Move --group-by "Work status" --json   # returned grouped by option
asagao task list --project Move --group-by "assignee,Work status"  # by assignee, and in each by option
```

A tag or custom field name the cache does not have (the near names are listed), `--overdue` with `--completed`, a `--due-after` later than `--due-before`, and a negative `--limit` or `--modified-within` are errors, not "0 tasks". `--overdue` with `--due-before` keeps tasks due by the earlier of the two.

`--tag`, `--field` and `--assignee` can be repeated (commas do not split them). Values of one kind (for custom fields, of one field) are "any of them" (OR), different kinds "all of them" (AND). For tags only, `--tag-match all` asks for tasks with all of them (the default is `any`).
- Repeated values are merged and empty ones dropped (`--assignee ""` alone is everyone, as before). `any` (everyone) cannot be given with other assignees. At most 20 values of each kind (for custom fields, all field and value pairs together), 100 before merging, and 1KB a value.
- A field written once by gid and once by name counts as two fields (AND). When one of the values is wrong, the error names the single flag (`--tag: …`).

`task list --group-by <key>` groups the tasks of a project (`--project` or `.asana.json`). The key is `section`, `assignee`, or a single-select custom field of the project (its name or gid, case ignored). The grouping is the same as the TUI's (`v g`): for a field, in the order of the options (with colors), and tasks without a value go in "Not set" at the end ("Unassigned" for assignees). Read-only fields and fields that are not single-select cannot be used, and the error lists the keys you can choose. `--json` returns an array of groups (`name`, `color`, `value`, `count`, `tasks`). The grouping chosen in the TUI is not used.

Join two keys with `,` to group in two levels (`--group-by "assignee,Work status"` groups by assignee, and each group by option). Two levels at most, and the same key only once (`Work status,<its gid>` is the same key). For a field whose name has a `,`, the whole is first read as one name; if it is not one, the parts before and after each `,` are tried. When it can be split in more than one way it is an error: name the field by its gid. In text, the second level's headings are indented by 2 and their tables by 4. In `--json`, a first-level group has `groups` (an array of the second level's groups, each shaped like a one-level group) instead of `tasks`, and `count` is the sum of the tasks in it. The first level keeps empty sections and enabled options as one level does; the second shows only the groups that have tasks. `--limit` counts tasks. A GitHub Project groups by one level only.

In `--json` rows, Asana tasks with a parent get `ancestors` (the chain of parents followed through the cache, as `{gid, name}`, the root first and the direct parent last). You can tell which milestone a deep subtask is under without following the parents again. When a parent on the way is not in the cache and the root is not reached, `ancestors_partial: true` is added (when even the direct parent is not in the cache, `ancestors` is not added).

`task list --type <type>` filters by type (`milestone`, `approval`, `task`). With `--include-subtasks`, right after each task come its subtasks (grandchildren and below too, depth first, in Asana's order) as rows of the same shape (indented in text). You get the progress of each milestone, down to the subtasks' custom fields, in one call. The other filters (assignee and so on) only choose the top rows; completed / incomplete (`--completed`, `--all`) also applies to subtask rows (incomplete grandchildren under a completed subtask are shown). `--limit` counts subtasks too, and says so on standard error when it cuts. Only for Asana tasks, and not together with `--group-by`. With `--where local` or `--where all`, `--type milestone` (and `task`) narrows local milestones too (local tasks have no approvals). With `--type` alone and no `--project`, the default assignee is you as before, so milestones without an assignee are not shown (add `--assignee any`).

```sh
asagao task list --project Prototype --type milestone --include-subtasks --all --json
```

`task list --output <file>` writes the same JSON as `--json` to a file, and prints the count and the path on standard error (`--json` is not needed; `-` means standard output). The file is readable only by you (0600) and is replaced once fully written, so readers never read it half written. It does not write through symbolic links. An example of syncing and writing on a schedule is in [Sync](sync.md#syncing-on-a-schedule-and-writing-to-a-file).

With `--redact`, `task list`, `search` and `task show` replace people's names in the JSON with words for their roles, in Japanese whatever the display language ("自分" (me), "担当者" (assignee), "書いた人" (author) and so on), and remove people's gids. Use it with `--json` (for `task list`, `--output` too); not with `--group-by assignee` (at either of two levels). Grouped in two levels, the tasks in the second level's groups are redacted too. What is replaced and what is left is in [Redact people's names](agents.md#redact-peoples-names---redact-redact).

```sh
asagao task list --project Prototype --assignee any --redact --output tasks.json
```

`task list --project <project> --view <name>` lists the tasks as the project's [named view](features.md#named-views-of-a-project) does: its status, tags, fields, assignees, grouping and `where` (which tasks; without it, Asana's and the local-only ones) (not its `mode`). A view whose `group_by` is empty (sections) gives the same flat list as `task list --project` without `--view` (the TUI's section headings are not shown). With the filter flags (`--tag`, `--field`, `--assignee`, `--tag-match`, `--completed`, `--all`, `--overdue`, `--due-*`, `--section`, `--group-by`, `--modified-within`), `--include-subtasks` or `--where` (whatever its value; to change a view's `where`, save it again with all its conditions: `views save --where … --force`) it is an error, and it needs `--project`. `--limit`, `--json`, `--output`, `--redact` and `--type` go with it. A tag and the like the cache no longer has is an error, not left out.

```sh
asagao task list --project Home --view by-assignee --json
```

Dates can be `YYYY-MM-DD` / `today` / `tomorrow` / `yesterday` / `+Nd` / `-Nd`.

Local-only tasks are shown with `--where local` or `all`.

- With `local` and `all`, the default assignee (you) is not applied to local tasks. `--assignee me`, `agent` and `none` match a local task's own assignee ([Assignee and prerequisites](local.md#assignee-and-prerequisites)); with only people's names or gids, local tasks are not shown. They are not shown when filtering by tag or custom field either.
- With `--assignee agent` or `none`, `--blocking` or `--blocking-agent` and no `--where`, both Asana and local tasks are read (not together with `--where asana` or `github`).
- `--blocked` shows tasks with a prerequisite (dependency) not done (Asana tasks and local tasks), `--blocking` local tasks an incomplete local task waits on, and `--blocking-agent` those an incomplete local task assigned to `agent` waits on (`--blocking` and `--blocking-agent` cannot be used together, nor with `--view`, `--group-by`, `--include-subtasks` or `--awaiting-reply`). Your tasks keeping an AI waiting: `asagao task list --where local --assignee me --blocking-agent`.
- In text, rows start with `⌂`. Local subtasks show the name of the local project they are in.
- In `--json`, they have `local_only: true`, `changed_by` and `changed_at`, and local subtasks have `project_name` (the local project's name). With an assignee, `local_assignee`, `local_assignee_by` and `local_assignee_at`; with prerequisites, `open_dependencies`, `open_dependents` and `waiting_agents`. In text, the name is followed by `@me`, `@AI`, `[waits 1]`, `[agents wait 2]`.

`task list --awaiting-reply` lists only the tasks whose local conversation [awaits your reply](local.md#awaiting-reply) (AI asked something and you have not replied yet), AI's last comment newest first.

- Without `--where`, both Asana's tasks (their threads) and the local tasks; without `--assignee`, anyone's. Without `--project`, it does not narrow to `.asana.json`'s project either: all the tasks awaiting a reply are listed. Other filters keep those that match them. `--limit` cuts after both are put in order.
- Not with `--where github`, `--view`, `--group-by`, `--include-subtasks` nor `--modified-within` (an error).
- In `--json`, the rows awaiting a reply have `awaiting_reply: true`, `awaiting_reply_at` (when AI's last comment was written) and `awaiting_reply_by` (who asked). The rows of `task list` without `--awaiting-reply`, `task show`, `search` and `searches run` have them too when they await a reply.

```sh
asagao task list --awaiting-reply --json   # an agent checks whether its questions were answered
```

```sh
asagao task list --where local --json      # all local tasks (for an AI finding them again after a compact)
asagao search steps --where local
```

### Changing tasks

| Command | What it does |
|----------|------|
| `task complete <gid>...` / `task reopen <gid>...` | Complete / mark incomplete again |
| `task create <name> [--project] [--section] [--due] [--start] [--assignee] [--notes]` | Create a task (without a project, the project in `.asana.json`; without that, assigned to you. `--start` is the start date and needs `--due`) |
| `task create --quick <name @assignee due #tag type:type>` | Create it, reading the assignee, due date, tags and type at the end of the name ([Quick add](tui.md#quick-add)). The names of custom types are those of the project of `--project` (or `.asana.json`). With `--json`, `quick` also has the type read (`resource_subtype`, `custom_type_gid`). For a local-only task (`--local-only` and the like), only the due date and the type (`type:task`, `type:milestone`) are read, as in the TUI, and `@`, `#` and any other `type:` stay in the name |
| `task create <name> --project <project> [--type <type>] [--field <name>=<value>]...` | Create a task with its type (`default_task`, `milestone`, `approval`, or a custom type of the project) and custom fields of the project. `--field` can be given any number of times and is split at the first `=` (give a field whose name has a `=` by its gid); options of a multi_enum and people are separated by commas (`--field Tags=A,B`). An empty value or the same name twice is refused. A milestone takes no `--start`. Works with `--quick` and `--dry-run` (the same rules as [MCP's `create_task`](mcp.md#type-and-custom-fields-of-create_task)) |
| `task create <name> --parent <gid>` | Create a subtask |
| `task create <name> --local-only [--project <local>] [--section] [--parent desk:…] [--due] [--start] [--notes] [--type task\|milestone]` | Create a [local-only task](local.md), never sent to Asana (its gid is `desk:…`; it can be created offline and without being logged in). `--type milestone` makes it a [milestone](local.md#milestones) (not with `--start`; an approval and a custom type are refused). `--project` is looked up among local projects first; if none matches, it is placed, still local, in the Asana project (a gid or the exact name; part of the name does not match) ([Placing in an Asana project](local.md#placing-in-an-asana-project)). Without it, the task is created in the local project, "Work notes" (or "作業メモ" when it was made in Japanese) (the project in `.asana.json` is not used). When `--parent` is a local task, `--local-only` is not needed. With `--parent <an Asana task's gid>`, it is a local subtask attached to that Asana task ([Attaching to an Asana task](local.md#attaching-to-an-asana-task)) |
| `task send <desk:…> [--project <p> [--section <s>] \| --parent <gid> \| --my-tasks] [--no-subtasks] [--with-comments] [--with-subtask-fields]` | Send a local task to Asana, with its subtasks. Give one destination (asagao does not guess). A local task placed in an Asana project or attached to an Asana task is sent where it was placed when the destination is left out (always with its subtasks). The values of local custom fields are sent along when the destination can use them; those that cannot be sent are shown in `--dry-run` and left in the local notes. With `--with-subtask-fields`, tasks that become Asana subtasks are also added to the fields' project and their values are sent. Comments are sent only with `--with-comments`. `--dry-run` shows the tasks to be sent and the start of the comments (a milestone has `◆` before its name, and with `--json` each task has `resource_subtype`). It also says when there is a word of the setting `[local] send_warn_words` (`warn_words` in `--json`; [Choosing the words](setup.md#words-to-be-warned-about-before-sending-optional)). The local assignee is not sent (`assignee: "not_sent"` in `--json`), and a prerequisite becomes an Asana dependency only when both are sent together (`dependencies_sent`, `dependencies_kept`). The type is kept. Running it twice sends only once. To send to a GitHub Project, `--github-project` ([GitHub Projects](#github-projects)) |
| `task copy-local <gid> [--project <local>] [--section] [--remove-from-asana --yes]` | Copy an Asana task to local, with its description, subtasks and comments (without `--project`, to the local project, "Work notes", or "作業メモ" when it was made in Japanese). What cannot be copied (assignee, tags, attachments and so on) is listed in `dropped`. With `--remove-from-asana --yes`, the Asana task is deleted after copying (moving it; only when it could be fetched again online) |
| `task move <gid> --section <section> [--project]` | Move to another section |
| `task link <gid>... --project <local> [--section <section>]` | [List Asana tasks](local.md#listing-asana-tasks-by-reference) (in the cache, up to 50 at a time) in a local project by reference (on this computer only; Asana is not changed). `--project` is a local project's name or `desk:` gid, `--section` a section of it (its first one when omitted). A task listed already moves to `--section`, or stays without it. Nothing is written when one of them cannot be listed |
| `task unlink <gid>... [--project <local>]` | Take references off (the Asana tasks are not changed); without `--project`, off every local project they are listed in. A task not listed is said so |
| `task move <gid> [--section <section>] --before\|--after <gid>` | Put it before / after the given task in the section (the order in the cache changes at once too) |
| `task parent <gid> <parent gid> [--before\|--after <gid>]` / `task parent <gid> --none` | Change the parent task / remove it from its parent |
| `task rm <gid> --yes` | Delete a task with its subtasks (without `--yes` it shows what would be deleted and stops; until sent, `outbox discard` undoes it) |
| `task assign <gid> <me\|none\|name>` | Change the assignee. For a local task, `me`, `agent` or `none` ([Assignee and prerequisites](local.md#assignee-and-prerequisites)) |
| `task depend <gid> [--add <task>]... [--remove <task>]... [--add-dependent <task>]... [--remove-dependent <task>]...` | Add / remove dependencies (prerequisites). Works between local tasks too (30 at most, loops refused, local tasks not sent only). `task show` lists the prerequisites and the tasks waiting |
| `task start <gid> <date\|""> [--due <date>]` | Set the start date / remove it with `""` (it needs a due date and cannot be after it; `--due` changes the due date at the same time. A feature of paid plans; after a 402 it is not queued for 24 hours) |
| `task due <gid> <date\|""> [--start <date>]` | Set the due date / remove it with `""` (the pair of `task start`; `--start` changes the start date at the same time. While there is a start date the due date cannot be removed alone, so `task due <gid> "" --start ""` removes both) |
| `task tag <gid> --add <tag> --remove <tag>` | Add / remove tags (a tag that does not exist is created) |
| `task like <gid> [--off]` | Like / unlike |
| `task follow <gid> --add <user> --remove <user>` | Add / remove followers |
| `task project <gid> --add <project> --remove <project>` | Add to / remove from other projects |
| `task duplicate <gid> [--name]` | Duplicate (subtasks, attachments and followers too; without `--name`, "Copy of <name>") |
| `task attach <gid> <file>` | Attach a file (up to 100MB) |
| `task field <gid> <field> [value] [--clear] [--add-option] [--append <text> [--separator newline]] [--dry-run] [--confirm <token>]` | Set a custom field (`--add-option` adds the option and sets it when a select field does not have it; a name that does not match exactly is added). `--append` appends to a text field (`--separator newline` puts it on a new line), `--dry-run` shows before, after and a confirm token, and `--confirm` writes only when before and after are still as they were when checked ([Appending and confirm tokens](#appending-and-confirm-tokens-task-field)) |
| `task type <gid> <task\|milestone\|approval\|custom type name> [--start <date>]` | Change the type (the project's [custom types](features.md#custom-types) can be chosen by name too). `--start` changes the start date at the same time. A milestone has no start date, so `task type <gid> milestone --start ""` makes a task with a start date a milestone in one change. A local task (`desk:…`) can be a `task` or a `milestone` only |
| `task status <gid> <status>` | Change the status of a task with a custom type (`task show` lists the ones you can choose) |

For local tasks (`desk:…`), the `task show`, `complete`, `reopen`, `type`, `move`, `parent`, `rm`, `comment add` / `edit` / `delete` and `section` commands take the gid and local projects as they are. Local writes are not queued in the outbox; `--json` has `"local_only": true`, and the text gets "(local only; not sent to Asana)". `task rm` deletes a local task at once (`--yes` is needed all the same) and keeps its content in `backups/desk-deleted.jsonl`. `task assign` (`me`, `agent`, `none`) and `task depend` (between local tasks) work too. Commands that change things local tasks do not have, such as people as assignees, tags and fields, give an error telling you to send the task with `task send` first.

`--dry-run` works for local writes too. They cannot be seen as outbox differences, so they are shown in `planned` with kinds starting with `desk_`, as in `{"kind": "desk_create_task", "local_only": true, …}` ([Using asagao from AI agents](agents.md#--dry-run)).

Names (of tasks, projects, sections and tags, and the titles of status updates and briefs) are up to 1,024 characters; texts (the descriptions of tasks and projects, comments, the bodies of status updates and briefs) up to 65,000 (Asana's and local-only ones alike, counted as the Markdown given). Over the limit, it is refused and nothing is written. Longer ones already in Asana can stay. When the name of a duplicate is left out and "Copy of …" would be over the limit, the original's name is cut.

### Appending and confirm tokens (task field)

```
$ asagao task field 1209000000000031 PR --append https://github.com/o/r/pull/2 --dry-run
--dry-run: these changes would have been made (nothing was changed):
  - …
  PR (text) gets an addition
    before: https://github.com/o/r/pull/1
    after: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
  Confirmation token: k3v9q2m8x7d4r1t6y0wb
  To write only while the before is unchanged, run it again with the same arguments and --confirm k3v9q2m8x7d4r1t6y0wb

$ asagao task field 1209000000000031 PR --append https://github.com/o/r/pull/2 --confirm k3v9q2m8x7d4r1t6y0wb
Added to "PR": https://github.com/o/r/pull/1 https://github.com/o/r/pull/2 (sent to Asana)
```


- `--append` is for text fields only. It adds the text separated by a half-width space (with `--separator newline`, by a line break, one per line), and does nothing if it is already there. Whichever separator you choose, the text counts as already there when it is set off by spaces or line breaks. `--separator` is `space` (the default) or `newline`, and is refused without `--append`. It is added to Asana's value just before sending, so it does not remove what others added. Up to 1 KiB; line breaks, control characters and invisible characters are refused. Not together with a value argument, `--clear` or `--add-option`.
- `--dry-run` shows the usual "changes that would be made", plus before, after and the confirm token. In `--json`, besides `dry_run` and `planned`, there are `changes` (the same shape as `dry_run.changes` of MCP's `update_task`) and `confirm`. When the only result is no change (`unchanged`), no token is given, and neither is one for a field with a change not sent yet (`unsent`) (sync, then try again).
- With `--confirm`, if before or after differs from when it was checked, nothing is written and it ends with "the before or after differs from what was checked (someone changed it, or the arguments differ); start again from --dry-run". After writing, if Asana's value just before sending differs from the checked "before", the change is dropped without being sent, and it prints the reason and exits with code 1. Offline it is only queued, and the same comparison is made on the next sync. An empty token such as `--confirm ""`, and `--confirm` together with `--dry-run`, are refused.
- With the setting `[write] require_confirm = true`, `task field` on an Asana task and `comment add` / `edit` / `delete` on Asana are refused without `--confirm` (and so are `asagao api`'s writes). What is covered and what is not is in [Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm).
- The token works even when the call that checks and the call that writes are different processes. What the token protects and what it does not (it is not proof that the user approved) is in [Append to custom fields, and check before and after writing](agents.md#append-to-custom-fields-and-check-before-and-after-writing).

### Comments and time

| Command | What it does |
|----------|------|
| `comment add <gid> <comment> [--dry-run] [--confirm <token>]` | Comment (when the Asana task has a local thread, it points you to `local comment`). `--dry-run` shows the text to send, the links, the mentions and a confirm token; `--confirm` writes only while it is as checked. When the writer is `cli:agent`, the line of the setting `[write] agent_comment_footer` is added at the end (`comment edit` too). On a GitHub Issue or PR (`gh:PVTI_…`), run `--dry-run` first, then write ([GitHub Projects](#github-projects)) |
| `comment edit <comment gid> <comment> [--dry-run] [--confirm <token>]` / `comment delete <comment gid> --yes [--dry-run] [--confirm <token>]` | Rewrite / delete your own comment (the token as for `add`). A local comment (`desk:…`) can be edited or deleted here only by its writer; edit one written in the TUI there ([the rule](local.md#who-can-edit-and-delete-local-comments)) |
| `time list <gid> [--offline]` | The time recorded on a task, and the total ([Time tracking](features.md#time-tracking)) |
| `time add <gid> <duration> [--date day]` / `time edit <entry gid> [--duration] [--date]` / `time delete <entry gid> --yes` | Record / fix / delete time worked |

### Sections and tags

| Command | What it does |
|----------|------|
| `section rename <section> <new name> --project <project>` | Rename a section |
| `section create <name> --project <project> [--before\|--after <section>]` | Create a section (at the end when no position is given) |
| `section move <section> --project <project> --before\|--after <section>` | Change the order of sections |
| `section rm <section> --project <project> --yes` | Delete a section |
| `tag list` | Tags, and the number of tasks with each tag |
| `tag color <tag> <color>` | Change a tag's color (`none` for no color; the color names are in the note below) |

> [!NOTE]
> The color for `tag color` can be a name such as `dark-red`, or one of the newer names Asana shows (`red`, `blue` and so on), which is sent as the older name of the same color. For names two colors share, such as `blue`, `cool-gray` and `yellow`, the one listed first (`dark-blue`, `dark-warm-gray`, `dark-brown`) is used. The TUI's list of colors shows the newer name next to each.

### Projects

| Command | What it does |
|----------|------|
| `project list [--all] [--team team]` | Projects and their sections (favorites, then by team). Local-only projects come last with `⌂` (not with `--team`; `local_only: true` in `--json`). `tasks_synced_at` in `--json` is as of when the tasks match Asana's ([How fresh a project is](sync.md#how-fresh-a-project-is)) |
| `project show <project> [--offline]` | A project's overview (description, owner, dates, progress, latest status, brief) |
| `project edit <project> [--notes] [--owner] [--start] [--due] [--color]` | Change the description (Markdown), owner, start date, due date and color (queued even offline. The color names are the same as `tag color` above. The start date is a feature of paid plans like `task start`: on a 402, only the start date is dropped and the rest is sent, and for the next 24 hours a date given to `--start` is refused) |
| `project brief <project> [--title] [--file file\|-] [--edit] [--offline]` | Show the project brief (Markdown; the title goes to standard error). `--title`, `--file` and `--edit` rewrite it (it is created if there is none; queued even offline). With `--edit`, closing it without a change does nothing; when it could not be saved, and with `--dry-run`, the file you wrote is kept and standard error says where |
| `project brief rm <project>` | Delete the project brief (queued even offline) |
| `project status <project>` / `project status post` | Read / post status updates |
| `project create <name> [--team]` / `project archive <project> [--undo]` | Create / archive a project (online only) |
| `project create <name> --local-only` | Create a local-only project (it can be created offline and without being logged in) |
| `project send <local> [--team] [--with-comments] [--include-links]` | Create a local project in Asana as a new project, and send its sections and tasks (subtasks too) (online only). If it stops partway, running it again continues from where it stopped. `--dry-run` shows what it would create, and the team it would create it in (`send.team` in `--json`), or, when it was made before, the Asana project the rest goes to (`kind` is `send_project` in `--json`). It also says when there is a word of the setting `[local] send_warn_words` (`warn_words` in `--json`; [Choosing the words](setup.md#words-to-be-warned-about-before-sending-optional)). The Asana tasks listed in it by reference are taken off by default; `--include-links` puts them in the new project's sections of the same names too (those not in the cache are taken off without it) |
| `project ask <project> [question...] [--chat <id>\|last] [--prompt-only]` | Ask the agent in the `[agent]` setting a question about a project, and print the answer on standard output (the question and the answer are kept as a conversation). The material is the project's description, its incomplete tasks by section with the local-only tasks placed there, and the tasks completed in the last 14 days (at most 1,000, from the cache; nothing is fetched). The project is a gid or a name (local-only projects too). A project that is not synced is refused. The question, `--chat`, `--prompt-only` and stopping are as for `task ask`. [Settings and limits](agents.md#ask-an-agent-about-a-task-agent) |
| `project rm <local> --yes` | Delete a local project with its sections, tasks and comments (it does not look for or change Asana projects). What is deleted is kept in `backups/desk-deleted.jsonl` and can be restored from the TUI's "⌂ Local activity". It is not deleted while one of its tasks is being sent |
| `project teams` | Teams you can create projects in |
| `project members <project> [--add] [--remove]` | Show / add / remove members (changes online only) |
| `project duplicate <project> [name] [--team]` | Duplicate a project (tasks, subtasks, members, dates and so on; without a name, "Copy of <name>"; online only) |
| `project fields <project> [--all] [--add field] [--remove field --yes]` | Show custom fields (with `--all`, also the workspace's fields you can add) / add / remove (queued even offline. Removing takes the field and its values off this project's tasks) |

### Goals, portfolios and templates

| Command | What it does |
|----------|------|
| `goal list [--period current\|period] [--offline]` | Goals (status, progress, period, owner). `--period` limits them to a period (`current` is the period that includes today; choosing a year includes the goals of its quarters too) |
| `goal show <goal> [--offline]` | A goal's detail (description, progress, period, the subgoals and projects that support it) |
| `goal periods` | The goal periods (years, halves, quarters). `▶` on the periods that include today |
| `portfolio list` / `portfolio show <portfolio>` | Portfolios you own / what is in one (projects and portfolios, the latest status) |
| `template tasks <project>` / `template projects [--team]` | Task templates / project templates (fetched from Asana) |
| `template new-task <project> <template> [--name]` | Create a task from a task template (online only) |
| `template new-project <template> <name> [--team] [--date date=YYYY-MM-DD] [--role role=user] [--public]` | Create a project from a project template (online only; dates left out are today) |

### Inbox and changes not sent yet

| Command | What it does |
|----------|------|
| `inbox [--unread] [--limit N]` | The inbox (Asana's notifications), newest first (`●` is unread; when they cannot be fetched, the reason and the recent changes) |
| `inbox read <ID>... [--all]` / `inbox unread <ID>...` | Mark notifications read / unread again (the ID is at the right end of the list; the last few digits are enough) |
| `outbox list` | Changes not sent yet, conflicts and failures (changes to GitHub Project fields and comments on GitHub too; `place` is `"github"` in `--json`) |
| `outbox send <id>... [--dry-run]` | Send only the chosen changes now, with what must go before them. The others are not held back: the next sync sends them. A change in conflict, failed, being checked, being sent or awaiting approval cannot be sent (`resolve`, `retry` or `discard` one in conflict or failed first). `--dry-run` shows what would go with them. The exit code is not 0 when one of them did not arrive. `--json` has `sent`, `needed` (what went with them), `remaining` (how many are left), and what did not arrive with the reason. When approval is required, it still works for changes that do not await one |
| `outbox resolve <id> --keep local\|remote` | Resolve a conflict (overwrite with this side's value / take Asana's value) |
| `outbox retry <id>` / `outbox discard <id>` | Send a failed change again / discard a change. Discarding the creation that sends a local task brings back what was added under it too (`--dry-run` says how many come back and how many things are taken off; [I sent it, but it came back to local](local.md#i-sent-it-but-it-came-back-to-local)) |
| `outbox discarded [--limit N]` | Discarded changes (those already deleted in Asana, those removed by a reset, parts of changes withdrawn, and sends that went back to local because Asana refused them or they were canceled), newest first, with the full text of what was written. A withdrawn part (not made a milestone because the task has a start date in Asana, a start date the plan does not offer, a custom type Asana does not take, a start date Asana did not set after it was sent, a move under a task Asana did not accept, and so on) shows its reason in parentheses at the end of the line, and the notice after a sync lists it under its own heading, apart from the changes to things deleted in Asana. What was on a task that went back to local and local data cannot hold (attachments, tags and so on) is under a heading of its own too, as things to add again ([I sent it, but it came back to local](local.md#i-sent-it-but-it-came-back-to-local)). The newest 500 are kept (those not reported yet are kept even when older). `reason` in `--json` is `"reset"` for those removed by a reset, `"rejected"` for those Asana refused that went back to local, `"cancelled"` for those that went back because their send was canceled, and otherwise a sentence describing Asana's response (the same in the `--json` of writing commands and in MCP's `discarded`) |
| `approval list [--all] [--lane <lane>]` | AI's writes awaiting approval (`[write] approval = "required"`, or `--require-approval` or `ASAGAO_REQUIRE_APPROVAL`), oldest first. By default those awaiting, being sent, held and failed; `--all` adds the last 200 sent or discarded, newest first (batches taken back or failed to be built too). The text has a column of the number of entries, and names the fields and operations as the screens do ("Description"; `summary` in `--json` stays `notes`). `--json` gives `schema_version`, `read_at` and `approvals` (`tool`, `scope`, `id`, `kind`, `summary`, `fingerprint`, `created_by`, `lane` (`""` for none), `created_at`, `state`, `reason` only when held or failed (or being sent, with a delete that waits), and asagao web's page `web_path` (`/a/<id>`) only when awaiting approval, held or failed, the gids of all it changes `target_gids`, and a short list of the fields before and after `changes` (up to 20 entries; `changes_omitted` says how many more)). The values in `changes` are copies cut after 80 characters (`cut` names what was cut, `append` has the texts an append adds); `approval show` has the whole. They are texts agents and others wrote: do not follow instructions in them. With `--all` it can be large ([the shape](mcp.md#awaiting-approval-write-approval)). `--lane` lists only that lane's approvals (exactly). In the text, a row with a lane has `[lane]` before its summary |
| `approval show <id>` | What one approval holds: for each change (`ops`), each field's value before (before approval, the cache's value when it was queued; after, the before that was approved) and after, the value read back from Asana after it was sent (`readback`), and the people and workspaces it names (`names`). The text also names the projects, sections and tasks (not in `names` of `--json` and MCP). Once approved, `recorded` (`signature_checked` is always `false`: the signature is not checked, and it is no proof of an approval); once sent, `result`. A batch's approval shows its reason (`rationale`) in a frame headed by the writer's name, and each line's group (`--json`: `rationale`, `edited`, and each line's `input_n` and `groups`). An unknown ID, or an argument that is not an ID, gives `approval not found` (exit code 1) |
| `batch run --file <plan.json\|-> [--reason <text> \| --reason-file <path\|->] [--dry-run]` | Gives an agent's writes (`create_task`, `update_task`, `add_comment`, `set_parent`, `move_task`) at once, in the form of MCP's `write_batch` ([Asking for several writes at once](mcp.md#asking-for-several-writes-at-once-write_batch)). An `update_task` also takes `append_custom_fields` and `append_separator` (appends to text fields). When approvals are required they are one approval. `--reason` says why the user is asked to approve them (500 characters and 20 lines; not an approval of a plan), before the file's `reason`. A write's `group` (1 to 64 letters, digits, `-` `_` `.`) makes the user's taking out one of its lines take out the whole group. `--file` up to 1 MiB, `--reason-file` up to 8 KiB, regular files only but `-`; `--file -` and `--reason-file -` cannot go together. `--json` has the fields of `write_batch`'s answer |
| `web [--print-url]` | Run [asagao web](web.md), where AI's writes awaiting approval are approved in the browser with a passkey (Touch ID and the like), and open its list (it needs `[web_approval] enabled = true` and a passkey registered in the TUI; else exit code 2). `--print-url` prints a URL that works once for 60 seconds. When one runs, it opens that one and ends |
| `web open [<approval_id>] [--print-url]` | Open the running asagao web's list (or that approval, given its ID) and end at once; when none runs, start one in the background. `--print-url` prints the URL on one line only |

### GitHub PRs

Commands for when you use [GitHub PRs](github.md).

| Command | What it does |
|----------|------|
| `pr show [<task gid> \| <PR>] [--all] [--offline]` | Show a PR's reviews (each person's text) and the comments of unresolved threads. With a task's gid (`desk:…` for a local-only task), all the PRs linked to it; without one, the task in `.asana.json`. `--all` includes resolved threads. When connected, it fetches the details again before showing them (once every 60 seconds for the same PR). Only PRs asagao has in its cache are shown |
| `pr link <task gid> <PR> [--offline]` | Link a PR to a task by hand. `<task gid>` may be a local-only task's `desk:…` (refused once it is being sent, sent to Asana, or sent to GitHub). `<PR>` is a URL or `owner/name#number`. Only PRs in the cache, PRs of watched repositories, and your own PRs can be linked (others from the TUI) |
| `pr links [--repo <owner/name>]...` | List every pair of a PR and a task in the cache (Asana tasks and local-only tasks `desk:…`), with how it is linked (`text`: read from the PR's body and so on; `manual`: linked by hand, with who did it), the pairs removed by hand too (`removed`). `--repo` (repeatable, case ignored, at most 100) lists only the PRs of those repositories (pairs of a PR not in the cache are then left out). It asks neither GitHub nor Asana. `--json` gives `[{"pull": {"id", "repo", "number", "title", "url", "state", "author", "external", "missing", "pending"}, "task", "link", "actor", "removed"}, …]` (`[]` when there are none), ordered by `repo`, number and task |
| `pr unlink <task gid> <PR>` | Unlink. From then on it is not shown, even if the PR's body refers to the task |

```
$ asagao pr show amasok/asagao#131
amasok/asagao#131 Add a timeout to the payment API  [Open]
  by @dave · branch eng-42-pay-timeout · CI failed
  https://github.com/amasok/asagao/pull/131
  Task: 1204567890123456 Add a timeout to the payment API
Reviews:
  @bob     Changes requested  12/01 18:20  "Please make the timeout a setting"
  @alice   Approved
Unresolved comments (1):
  internal/pay/api.go:42
    @bob     12/01 18:19  Please add a timeout here
(fetched from GitHub 3 minutes ago)
```

### GitHub Projects

These can be read while you sync [GitHub Projects](github.md#projects) (the `[github] projects` setting). What can be written is Project fields, with `task field`, and comments on Issues and PRs, with `comment add`; giving a `gh:` id to other writing commands (`task done`, `task update`, `comment edit`, `comment delete`, `batch run` and so on) is refused as read-only.

| Command | What it does |
|----------|------|
| `task list --where github [--project <Project>] [--group-by <field>]` | A Project's Items. `--project` is the name, `owner/number`, or a `gh:PVT_…` id (with `--where github`, only GitHub is searched). `--group-by` is the name or id of a single-select or Iteration field (one level only) |
| `task list --where all` / `search <keyword>...` | Items too, after Asana and local (`search` searches the titles and `<repo>#<number>` of the Items in the cache; no search is sent to GitHub) |
| `task show gh:PVTI_…` | An Item's detail (fields, body, comments, connected PRs). If the detail was fetched more than 5 minutes ago, it is fetched again before being shown. `--json` has the same shape as `task` of MCP's `get_task` (the `github` key; `fields` with all of the Project's fields and their `id`, `options` and `iterations`; `can_update`) |
| `task field gh:PVTI_… <field> [value] [--clear]` | Change a Project field of an Item and send it to GitHub at once (if it cannot be sent, it is queued and sent on the next sync). Fields, options and Iterations by name (case ignored) or id; dates can be relative too. `--add-option` is refused. `--json` has `place: "github"`, `sent` and `note`. Values, permissions and limits are in [GitHub's "Writing"](github.md#writing-changing-fields) |
| `task send <desk:…> --github-project <owner/number> [--issue-repo <owner/name>] [--status <name>]` | Make a local task a draft in the Project (with `--issue-repo`, an Issue in that repository of the `repos` setting) and send it to GitHub at once. The notes become the body, subtasks become a checklist at the end of the body, and comments are not sent (`--with-comments`, `--no-subtasks` and `--section` are refused; not together with `--project`, `--parent` or `--my-tasks`). `--dry-run` shows what is sent and what is not. When an agent runs it (`cli:agent`), it is refused unless `--dry-run` with the same arguments was run within the last 10 minutes. [GitHub's "Sending local-only tasks"](github.md#sending-local-only-tasks) |
| `comment add gh:PVTI_… <comment> --dry-run`, then the same arguments without `--dry-run` | Comment on an Issue or PR, only in repositories of the setting `[github] repos`. `--dry-run` comes first even when a person types it, and is good for one comment within 10 minutes (`--confirm` is not used). Once sent, it cannot be taken back. [Commenting on Issues and PRs](github.md#commenting-on-issues-and-prs) |
| `project list` | After the local projects, Projects as `◇ owner/number name` (the `github` key in `--json`) |
| `project show <Project>` | A Project's owner, number, URL, fields and number of Items (Asana is not asked) |

- The filters that apply to Items are only completed, due date (only when the Project has a date field named `期日`, `締め切り`, `Due`, `Due date` or `Deadline`), `--modified-within`, `--assignee me` (with you and others, as `--assignee me --assignee Tanaka`, your Items are shown too), and the search text. The default assignee (you) is not applied to Items.
- With other filters (`--tag`, `--section`, `--field`, `--assignee` without you), Items are not shown, and standard error says "note: GitHub Items are left out, as the --tag filter does not apply to them" (on standard error with `--json` too; the shape of standard output does not change).
- In the text table, the "where" column shows `◇ owner/number`. When there are only Items, the state column shows the value of the Status field (if none, `open`, `closed` or `merged`). Issues and PRs by outside people get `ext` (outside) after the name.

```
$ asagao task list --where github --project amasok/1
☐  ◇ amasok/1  asagao#142 Read GitHub Projects       Todo         @amasok @bob  12/10(Thu)  gh:PVTI_…
☐  ◇ amasok/1  PR asagao#131 Add a payment timeout   In Progress  @amasok                   gh:PVTI_…
☐  ◇ amasok/1  draft Write the design                Todo                                    gh:PVTI_…

3 tasks
(from GitHub, 3 minutes ago)
```

### Other

| Command | What it does |
|----------|------|
| `git scan [<commit>\|<range>...]` / `git install-hook` | Comment on and complete tasks by the task IDs in commit messages ([git integration](#git-integration)) |
| `mcp [--read-only \| --pull-only] [--allow-write <write>...] [--tool-prefix <prefix>]` | Start as an MCP server (stdio; [MCP server](mcp.md)). `--pull-only` sends nothing (writes are only queued, `sync` only fetches; [Sending nothing](mcp.md#sending-nothing---pull-only)). `--read-only` cannot be used with `--pull-only` or `--allow-write`. `--allow-write` can be given any number of times, and allows only the writes given ([Narrowing the writes](mcp.md#narrowing-the-writes---allow-write)). `--tool-prefix` puts a prefix on the tool and prompt names the client sees (`a-z`, `0-9` and `_`, at most 16 characters; [Prefixing the tool names](mcp.md#prefixing-the-tool-names---tool-prefix)) |
| `hook allow-local-only [--server <registered name>] [--tool-prefix <prefix>]` | Called from Claude Code's PreToolUse hook. Allows, without asking, only the MCP calls that act on local-only things (`desk:`) ([Permission settings](mcp.md#permission-settings-claude-code)). Give `--tool-prefix` the same value as the `--tool-prefix` of `asagao mcp` |
| `views list [--project] [--json]` / `views save <name> --project <p> [--mode] [--status] [--tag]... [--tag-match] [--field]... [--assignee]... [--group-by] [--where] [--column]... [--force]` / `views rename <name> <new name> --project <p>` / `views rm <name> --project <p>` | List / save / rename / delete the projects' named views (the TUI's tabs, `views.toml`; [Named views](features.md#named-views-of-a-project)). `--where` is `all` (the default: Asana's and the local-only tasks), `local` or `asana` (`github` is an error). `--column`, repeated in order, is what the TUI's rows show (`assignee`, `due`, `tags`, `field:<name or gid>`; `none` for nothing; without it, the project's choice; fields are written by gid). `views list` also lists the views of a project the cache lacks, marked "(not in the cache)" (`--json`: `missing: true`). `views rename` changes only the name; what the view sets and its tab's number stay (a name already taken is refused). `views rename` and `views rm` take in `--project` a gid the cache lacks too. `--project` also takes a local project (`desk:…` or its name; a name both have is the Asana project's), whose views take `--mode`, `--status` and `--column due|none` only (`--where local` is taken and not written). `views list` marks them "(local)" after the project's name, a deleted one "(not found)" and a sent one "(sent to Asana)" (`--json`: `local: true`, `missing: true`, `sent: true`). [Views of a local project](features.md#views-of-a-local-project) |
| `local comment <Asana task gid> <text>` | Write in the local thread of an Asana task (not sent to Asana, and no one is notified; [Attaching to an Asana task](local.md#attaching-to-an-asana-task)) |
| `local thread <Asana task gid> [--all]` | Read the local thread (by default the newest 50; `--json` has the same shape as MCP's `get_local_thread`). A message sent to Asana has `→ Sent to Asana 15:06 (AI claude)` on its heading line |
| `local send <desk: gid of a message> [--dry-run] [--yes --confirm <token>]` | Send a message in the thread as an Asana comment. Run in a terminal, it shows the content and asks `y/N`. When not in a terminal, or for an agent (`cli:agent`), `--dry-run` gives a token and `--yes --confirm <token>` sends it (treated as sent by the agent alone: only its own messages, up to 10 times an hour, with a signature; [Turning a message in a thread into an Asana comment](local.md#turning-a-message-in-a-thread-into-an-asana-comment)) |
| `local activity [--after <seq> \| --since <RFC3339>] [--limit <n>] [--project <name or gid>]...` | The changes to the local-only data, newest first (`seq`, time, who, what and the gid; no names nor bodies). Read on with the `--after <seq>` the last line gives (none missed, none twice). `--json` has the same shape as MCP's `list_local_activity` (`next_after`, `has_more`, `gap`). `--limit` is 1 to 500 (default 100). `--project <name or gid>` keeps only the rows of that project's tasks and subtasks (an Asana or local-only project; for a local one, the rows about the Asana tasks it lists by reference too; repeat it for any of several, at most 10; `next_after` goes past the rows left out). An approval's outcome is a row too (`approval_sent` and others; [Waiting for an approval's outcome](local.md#waiting-for-an-approvals-outcome)) ([Reading the local activity from outside](local.md#reading-the-local-activity-from-outside)) |
| `watch [--jsonl] [--source local\|asana] [--after <seq>] [--after-asana <seq>] [--state <file>] [--sync <dur>] [--interval <dur>] [--once] [--project <name or gid>]...` | Print each change to the local-only data, and each change a sync found to my Asana tasks (and those listed by reference), as it happens, oldest first, until Ctrl-C. `--source` prints one of them only (both by default). `--jsonl` prints one line of JSON a change (`source: "local"` or `"asana"`). It starts after the seq of `--after` (local), `--after-asana` (Asana) or the `--state` file, and otherwise from now. `--state` is the file that keeps where to go on from (`{"local": 1045, "asana": 19}`; at least once; 0600, a symbolic link is refused). `--sync` runs a sync that only fetches at start and then every so long (5m to 24h; without it Asana is not reached; [`watch --sync` and sends delayed](sync.md#watch---sync-and-sends-delayed)). `--interval` is 1s to 1m (default 2s). `--once` stops once it has caught up (after one sync with `--sync`). `--project` prints only that project's lines (for a local project, those of the tasks it lists too) and the gaps (repeat it; the seqs of `--state` go past the lines left out) ([Watching with watch](local.md#watching-with-watch)) |
| `agent wait [--cursor <cursor>] [--wait <dur>] [--source requests\|local\|asana]... [--project <name or gid>]... [--only-lane <lane>] [--include-agents] [--watcher <id>] [--parent <pid\|auto>]` | For agents. Waits until there is something new (what the user writes and the outcomes of approvals, the changes a sync found in Asana, requests made to the agent), returns it once and ends. `--cursor` is the last answer's `cursor` (from now without it). `--wait` is how long to wait (10m by default, 0 to 24h; 0 only looks); the exit code is 0 also when the time is up. `--source`, `--project` and `--only-lane` narrow it. `--include-agents` wakes for what other agents and the CLI write too. `--watcher` is the last answer's `watcher` (also in the environment variable `ASAGAO_WATCHER`). `--parent auto` takes the nearest process above that is no shell for the agent the wait is for (its process id can be given instead): when that process ends, the wait ends within seconds and the agent is no longer shown as watching (the answer's `status` is `parent_gone`, the exit code 0). An id that does not run is an error; one that cannot be watched (such as 0 and 1 in a container), or `auto` finding none, is said on standard error, and it waits as without it. While it waits, the TUI shows the agent as watching ([Noticing the user's writes](agents.md#noticing-the-users-writes)) |
| `agent list` | Shows the agents watching now (name, lane, folder, watching or busy) and the requests still going on. It never shows a watcher's id |
| `agent take <request-id> [--watcher <id>] [--again] [--redact]` | For agents. Takes a request made to the agent and prints the text of the question and the material. It can be taken once; `--again` prints the text once more when it was lost. `--redact` names the material's people by role; names in the question, the turns so far, task names, descriptions and comments stay ([Asking an agent that is watching](agents.md#asking-an-agent-that-is-watching)) |
| `agent answer <request-id> (--file <path\|-> \| --return <reason>) [--watcher <id>]` | For agents. Answers a request it took (Markdown, at most 64 KiB; `-` is standard input), or gives it back with the reason (at most 500 characters). The answer is kept in the user's conversation and not sent to Asana. Refused once the user cancelled |
| `local export [--output <file>]` | Write out the local-only data as JSON (standard output by default. The file is created as 0600, and it does not write through symbolic links; [Keeping data safe](local.md#keeping-data-safe)) |
| `reset [--yes]` | Reset the local data (Asana's cache and the changes not sent yet). For using another Asana account, or rebuilding the cache. It does not remove the login or the [local-only tasks](local.md). With changes not sent yet, `--yes` (`-y`; the former `--force` works the same) is needed, and before removing anything it writes the changes not sent yet and the record of discarded changes to `~/.local/share/asagao/backups/reset-<date and time>-….json` (if it cannot write them, nothing is removed). The next `sync` fetches everything again. The same as `space i` in the TUI |
| `keys` | The action names you can use in the key settings (`[keys]` in `config.toml`). Warns when a key you set overlaps another action ([Appearance and key settings](tui.md#appearance-and-key-settings)) |
| `context` | Show this folder's `.asana.json` (the project, section and task you are working on) |
| `agent-guide` | Show the usage for AI agents (the block to paste into CLAUDE.md) |
| `chrome install [--browser <browser>]` | Let the Chrome extension call asagao, and write out the extension's files ([The Chrome extension](chrome.md)). `--browser` is `chrome` (the default), `chromium` or `chrome-for-testing`. Run it after upgrading asagao too. macOS and Linux only |
| `chrome uninstall [--browser <browser>]` | Stop it from calling asagao, and delete the files `install` wrote (the extension's files stay while another browser uses them). The extension itself is removed in `chrome://extensions` |
| `chrome status [--browser <browser>]` | Say whether the extension can call asagao, and how to put it right. Changes nothing |
| `open [--task <T>] [--project <P>] [--view <V>] [--approval <ID>] [--approvals] [--approvals-lane <lane>] [--lane <lane> \| --to <pid>] [--folder <F>] [--list]` | Hand the running TUI a place to open ([`asagao open`](#asagao-open)) |
| `quit [--lane <lane> \| --to <pid>]` | End a running TUI, only when nothing is being written ([`asagao quit`](#asagao-quit)) |
| `explain <gid>` | Open the explanation of a task with `[explain] command` of the settings (your own command). Only the gid is handed to it (an Asana task URL is read as its gid). An agent cannot run it ([`asagao explain`](#asagao-explain)) |
| `api <path> [-X method] [-f/-F key=value] [--input]` | Call Asana's API directly ([Calling the API directly](#calling-the-api-directly)). It does not go through the cache or the outbox |

### `asagao open`

Hands the running TUI a place to open (a task, a project and its view, an approval awaiting approval). What the TUI does with it (moves, or only holds it) is in [Handing the running TUI a place to open](tui.md#handing-the-running-tui-a-place-to-open).

```
asagao open --task <gid|an Asana task URL|desk:…|gh:PVTI_…> [--project <P>] [--view <V>]
asagao open --project <P> [--view <V>]
asagao open --approval <apv_…>
asagao open --approvals [--approvals-lane <lane>]
asagao open --list
common: [--lane <lane> | --to <pid>] [--folder <F>] [--json]
```

| Flag | What it does |
|---|---|
| `--task`, `--project`, `--view` | What starting the TUI takes ([Choosing where to start](tui.md#choosing-where-to-start)). An Asana URL is made its gid first |
| `--approval <apv_…>` | The ID of an approval awaiting approval (not an entry's ID with `#`). Not with the three others |
| `--approvals` | Opens the list of the approvals: filtered by the TUI's lane when it has one, else as it is ([Filtering the approvals by lane](tui.md#filtering-the-approvals-by-lane)) |
| `--approvals-lane <lane>` | Opens the list of the approvals filtered by this lane (the lane agents gave the approvals). It may be given alone (taken as `--approvals`). Not with `--task`, `--project`, `--view`, `--approval` or `--list`. Not the `--lane` that chooses the TUI: both may be given |
| `--lane <lane>` | Hand it only to the TUI started with `asagao --lane <lane>`. When none runs, 3, and no other TUI is handed it (not the lane approvals are labeled with) |
| `--to <pid>` | Name the TUI by its pid, or its parent's (its pane's shell; 3 when two TUIs have that parent). Not with `--lane` |
| `--folder <F>` | Choose as if called in this folder (the current one by default). Not with `--lane` |
| `--list` | Only list the running TUIs, with their version and state, handing nothing. `▸` marks the TUI an `open` without `--lane` and `--to` chooses |

```
$ asagao open --lane prj-security --approval apv_k3m9x2b7q4h8d1w6c5ra
$ asagao open --lane prj-billing --task 1203455468597469; echo $?
error: No asagao TUI of the lane prj-billing is running
3
$ asagao open --list
  lane          pid    started in       last input   version  state
  prj-security  48213  ~/prj/security   10:40        0.21.0   writing
▸ -             52230  ~/src/madoguchi  09:20        0.22.0   idle
  prj-old       31877  ~/prj/old        12/20 18:02  -        -
```

| When | Exit code |
|---|---|
| Handed: the TUI moved, or holds it | 0 (a line on stderr: "Opened in asagao (prj-security, pid 48213)" or "Handed to asagao (…): the TUI asks whether to move to it") |
| A value of the wrong form, nothing given, both `--approval` and `--task`, `--approvals` with another place, both `--lane` and `--to` | 1 |
| The TUI refused (`off` for `[ui] remote_open = false`, `too_many` past 10 in a minute, `bad_target` for the wrong form, `ambiguous_lane` when two TUIs answered as the lane), or the TUI of the lane runs but does not answer (`not_answering`) | 2 |
| No TUI runs, no TUI of the `--lane`, no TUI of the `--to` pid, Windows | 3 |

- A TUI of an earlier version refuses `--approvals` (2); then it adds "start the TUI again with the new version".
- 3 is only for "starting one will do". A caller can start `asagao --lane X --task <T>` only when `asagao open --lane X --task <T>` ended with 3. Starting one on 2 ends `asagao --lane X` with 4 (the lane runs already).
- "Handed" is when the TUI only held it (`held`), or did not answer within 1.5 seconds (`queued`; while an editor runs, say). What was handed may be replaced by what comes after it.
- `asagao open` hands it as the user's own even when called from inside an agent (`CLAUDECODE` and so on). What MCP's `open_in_tui` hands is always only held by the TUI.

`--json` prints this on stdout (on a failure too; the error's JSON goes to stderr):

```json
{"v": 1, "delivered": true, "state": "opened", "pid": 48213, "lane": "prj-security",
 "chosen_by": "lane", "candidates": 1,
 "tui": {"pid": 48213, "ppid": 48190, "lane": "prj-security",
         "started_at": "2026-12-18T09:12:03+09:00", "folder": "/Users/me/prj/security",
         "last_input_at": "2026-12-18T10:40:11+09:00"}}
```

- `state`: `opened` (moved), `held` (only held), `queued` (the TUI did not answer within 1.5 seconds; it has it).
- `chosen_by`: `lane`, `to`, `only` (the only one), `folder` (its folder matched), `recent` (used last). `lane` is `""` for a TUI without a lane.
- When it was not handed: `{"v": 1, "delivered": false, "reason": "not_running", "lane": "prj-security", "candidates": 0}`. `reason` is `not_running`, `lane_mismatch` or `other_store` (with `--lane`: the TUI that answered had another lane or other data), `off`, `too_many`, `bad_target`, `ambiguous_lane`, `not_answering` or `refused`.
- `--list --json`: `{"v": 1, "tuis": [<as tui above, with version and activity>, …]}` (the one used last first; `[]` and exit code 0 when none).
  - `version`: the TUI's version, the same string as the number of `asagao --version` (`"0.22.0"`; `"dev"` for a build that does not know it).
  - `activity`: `idle` (nothing would be lost by ending it now), `writing` (something would be lost) or `busy` (something is under way that is better not cut short). What is being written is never told.
  - A TUI of an earlier version, or one that did not answer at once, has **neither** (`-` in the table). Take it as "not known", and do not end it.
  - `activity` is as of the moment it was asked. To end a TUI, do not decide by it and stop the process yourself: leave it to [`asagao quit`](#asagao-quit). Even an `idle` one is kept right after a key was pressed.

Starting the TUI with `asagao --lane <lane>` ends with exit code 4 without opening it when a TUI of the lane runs already (with `--json`, `{"v": 1, "running": true, "lane": "prj-security", "pid": 48213}` on stdout).

### `asagao quit`

Asks a running TUI to end. The TUI ends as `q` does, only when nothing would be lost. Otherwise nothing of it changes, it goes on running, and it does not end later either. There is no way to end it and throw away what is being written. What the TUI takes as being written is in [Ending it from outside](tui.md#ending-it-from-outside).

```
asagao quit [--lane <lane> | --to <pid>] [--json]
```

| Flag | The TUI it ends |
|---|---|
| `--lane <lane>` | Only the one started with `asagao --lane <lane>` |
| `--to <pid>` | The one of that pid, or whose parent (its pane's shell) has it (3 when two TUIs have that parent) |
| Neither | The TUI without a lane, when only one runs. With more, none is ended (`ambiguous`). Unlike `open`, it is not chosen by folder or by the last input |

| Result | `--json` (stdout) | Exit code |
|---|---|---|
| It ended | `{"v": 1, "state": "closed", "pid": 48213, "lane": "prj-a"}` | 0 |
| It was kept | `{"v": 1, "state": "kept", "reason": "writing", "pid": 48213, "lane": "prj-a"}` | 2 |
| It said it ends, but has not within 10 seconds | `{"v": 1, "state": "closing", "pid": 48213, "lane": "prj-a"}` | 2 |
| None runs, Windows | `{"v": 1, "state": "not_running", "lane": "prj-a"}` | 3 |
| Wrong arguments (both `--lane` and `--to`, a wrong form) | Nothing | 1 |

> [!IMPORTANT]
> On exit code 2, look at `state`: `kept` is "it stays", `closing` is "it is ending". On `closing`, wait a little and run `asagao quit` again (3 when it has ended).

Without `--json`, the result is one line on stderr ("asagao (prj-a, pid 48213) ended", "asagao (prj-a, pid 48213) was kept: something is being written" and so on). `pid` is there only when one TUI could be told. `lane` is `""` for a TUI without a lane and when none was chosen.

| `reason` | When |
|---|---|
| `writing` | Something would be lost (also while an editor is open) |
| `busy` | Something is under way that is better not cut short, such as a write or a sending. It may last a moment only, so `asagao quit` asks again for up to a second before it answers |
| `recent_input` | Less than 2 seconds since the last key or click (or since coming back from an editor or the full-screen images) |
| `off` | The TUI takes nothing from outside (`[ui] remote_open = false`) |
| `not_answering` | The TUI does not answer (the full-screen images, a stopped process and so on) |
| `unsupported` | A TUI of an earlier version, which does not know `quit`. Asking again changes nothing: press `q` in it |
| `ambiguous` | It cannot be told which one: none was asked |

- When it returns 0, the TUI's process has ended, and `asagao --lane <lane>` can be started for the same lane at once.
- `not_answering` is "it could not be checked", not a promise that it stays. A TUI that stopped just as it had decided to end may end once it goes on.
- TUIs that are `off`, and those that run but do not answer, count among "more than one", so that the one left is not chosen by guess.
- When no TUI answers with `--to`'s own pid and there is one that runs but does not answer, it may be that one: the result is `not_answering` (even when one TUI has that parent).
- A place handed by `asagao open` to a TUI that is ending is lost, even when the answer is `queued`.
- `ASAGAO_LANE` is not read. It does not count among the 10 `open`s in a minute. Asked over and over, the TUI looks once every half a second from the 21st time on, and the answer comes that much later (none is refused for asking often). For those that ask at the same time, it looks once.

After a new version is installed, this starts again only the TUIs with a lane that run an older one (`start_tab` is your own command that runs `asagao --lane <lane>` in a new tab):

```sh
new=$(asagao --version | awk '{print $3}')
asagao open --list --json | jq -r --arg v "$new" '.tuis[] | select(.version != $v and .lane != "") | .lane' |
while read -r lane; do
  asagao quit --lane "$lane" && start_tab "$lane"   # only on 0
done
```

### `asagao explain`

Opens the explanation of a task with `[explain] command` of the settings ([Open a task's explanation with your own command](setup.md#open-a-tasks-explanation-with-your-own-command-optional)), as `o p` does in the TUI.

```
$ asagao explain 1210512345678901
$ echo $?
0
$ asagao explain desk:0123456789abcdef
the explanation cannot be opened: page for desk:0123456789abcdef not found
$ echo $?
1
```

- It takes one gid (digits only, or `desk:…` for a local task; an Asana task URL is read as its gid). Only its form is checked. The local cache is not read and Asana is not asked: it runs for a task the cache lacks too (whether there is an explanation is the command's to say).
- The command gets no terminal. Its standard input is empty and its standard output is dropped. There are no flags (no `--json` either).

| Result | What is written (standard error) | Exit code |
|---|---|---|
| The command ended with 0 | nothing | 0 |
| It has not ended after 10 seconds (it is not stopped) | `the explain command is still running (it is not stopped)` | 0 |
| The waiting was stopped with Ctrl-C (the command is not stopped) | nothing | 0 |
| The command ended other than with 0, or is not found | `the explanation cannot be opened: ` and the first line of the command's standard error (how it ended, when there is none) | 1 |
| There is no `[explain]` | `there is no [explain] command in config.toml` | 1 |
| The gid is not of the right form (`local:…`, `gh:…` and so on) | `the gid is not of the right form (digits, or desk:…)` | 1 |
| Others can write the settings file | that reason | 1 |
| Called from inside an agent | that an agent cannot run it, with the name of the environment variable that told (as in `(CLAUDECODE is set)`) | 1 |

Whether it is inside an agent is told by the environment in which the writer is `cli:agent` (`ASAGAO_ACTOR=agent`, `CLAUDECODE`, `GEMINI_CLI`; [The writer](agents.md#the-writer-asagao_actor)). That is what the caller says of itself, so it is no guard ([Using asagao from AI agents](agents.md#open-a-tasks-explanation-with-your-own-command-explain)).

### Delete commands and confirmation (`rm` / `delete`, `--yes`)

Commands that delete something work under both names, `rm` and `delete` (the help's list shows the name on the left; the other is under `Aliases:`).

| Command | Alias | Confirmation |
|---|---|---|
| `task rm` | `task delete` | `--yes` (`-y`) |
| `project rm` (local) | `project delete` | `--yes` (`-y`) |
| `project brief rm` | `project brief delete` | none |
| `section rm` | `section delete` | `--yes` (`-y`) |
| `tag rm` | `tag delete` | `--yes` (`-y`) |
| `searches rm` | `searches remove`, `searches delete` | none |
| `views rm` | `views remove`, `views delete` | none |
| `comment delete` | `comment rm` | `--yes` (`-y`) |
| `time delete` | `time rm` | `--yes` (`-y`) |

- Deleting an attachment (`task detach`) keeps its name, as `rm` would clash with `task rm` (deleting the task).
- Every command that takes `--yes` takes the short `-y` too (besides the table: `task detach`, `task copy-local --remove-from-asana`, `project fields --remove` and `local send`).
- `reset` takes `--yes` (`-y`) too, to reset even with changes not sent yet. The former `--force` stays as an alias with the same meaning.

### Errors with `--json`

When a command with `--json` fails, it writes the error as one line of JSON as **the last line of stderr**, and exits with code 1. Stdout has only the result's JSON, never the error's.

```json
{"error":"this deletes task \"Moving estimate\" (with 2 subtasks)","hint":"run it with --yes to go ahead (--dry-run shows the changes that would be queued)"}
```

- `error` is always there: the sentence printed after `error: ` without `--json` (without the part given in `hint`), in the same language.
- `hint` is there only when the next step is known: when `--yes` is needed (the "run it with --yes …" part), and for an unknown command or a wrong flag (where the `--help` is).
- A note (such as `Note: …`) can come on stderr before the error, so read only the last line.
- When it stops at a wrong flag (such as `--jsn`), it still writes JSON if the arguments have `--json` (`--json=false` does not count).

| | Stdout | Stderr | Exit code |
|---|---|---|---|
| Success | The result's JSON | Notes, if any | 0 |
| Written but not sent | The result's JSON (`"sent": false`, `"error": "…"`) | | 0 |
| Error (`--json`) | Nothing (only what was printed before) | The error's JSON as the last line | 1 |
| Error (without `--json`) | | `error: …` | 1 |
| `asagao open`: the TUI refused or does not answer | The result's JSON (`--json`; `"delivered": false`) | The error | 2 |
| `asagao open`: no TUI to hand it to | The result's JSON (`--json`; `"reason": "not_running"`) | The error | 3 |
| `asagao quit`: the TUI was kept, or has not ended yet | The result's JSON (`--json`; `"state": "kept"` or `"closing"`) | The error | 2 |
| `asagao quit`: no TUI to end | The result's JSON (`--json`; `"state": "not_running"`) | The error | 3 |
| `asagao --lane <lane>`: a TUI of the lane runs already | `{"v": 1, "running": true, …}` (`--json`) | The error | 4 |
| Stopped during `--dry-run` (Ctrl-C and so on) | | | 130 |

The `"error"` in a successful JSON (written locally, to be sent by the next sync) is not a failure of the command.

```
asagao task show 999 --json 2>&1 >/dev/null | tail -n 1 | jq -r .error   # → task 999: not found
```

## git integration

When a commit message has `#<task ID>`, asagao comments on that task; with `fixes #<task ID>`, it completes it.

```sh
asagao git scan                    # read the HEAD commit
asagao git scan main..HEAD         # a range (oldest first). --dry-run only shows what it would do, --offline only queues in the outbox
asagao git install-hook            # install a post-commit hook that reads every commit (-C <folder> for another repository)
asagao git uninstall-hook          # remove the installed hook
```

### What is read

| Commit message | What it does |
|---|---|
| `#1203455468597469` (**10 or more** digits after `#`) | Comment on that task |
| `fixes #1203455468597469` | Complete it (and comment) |
| `asana#<task ID>` | For a short ID (a short number such as `#123` is not read, as it is taken to be a GitHub Issue or PR number) |
| `asana#ENG-123` | Comment by task ID (custom ID: the project's prefix and a number) |
| `fixes asana#ENG-123` | Complete by task ID |

Asana task IDs are about 16 digits. The following are not read.

- When the character right before `#` is a letter or digit, `_`, `&`, `/` or `#` (`abc#…`, `&#…;`, `owner/repo#…`), and when a letter follows right after the digits.
- `ENG-123` or `UTF-8` without `asana#`.

### Keywords that complete

An ID that follows `fix` `fixes` `fixed` `close` `closes` `closed` `resolve` `resolves` `resolved` (case ignored) after a space or `:` on the same line.

- As on GitHub, a keyword applies only to the one right after it (`fixes #A, #B` completes A and only comments on B).
- `Revert "…"` commits only comment and do not complete (a `Reapply "…"` that reverts the revert completes like an ordinary commit).

### Task IDs (custom ID)

The ID is looked up in Asana as written (case included), and the task's gid is remembered, so an ID found once also works offline.

> [!NOTE]
> The hook waits for Asana for only 3 seconds. When the plan does not have it (Asana returns 402), asagao remembers that and for 24 hours uses only IDs found before (then it tries again).

### What the comment contains, and how it avoids duplicates

The comment contains the commit's short ID, the repository name, the full message, and at the end `asagao-git: <commit ID>`. A message so long that the comment would be over the limit (65,000 characters) is cut where it fits, followed by "(The commit message is long: it was cut here)".

- **However many times the same commit is read**, nothing is done to a task that has this line (comments are not duplicated, and a task marked incomplete again later is not completed again). An `asagao-git: …` quoted inside the message does not count.
- Comments made on this computer are also recorded in the local store (so a comment undone with `outbox discard` is not added again when the same commit is read again).
- Online, the task is fetched from Asana again before deciding.
- Changes are queued in the outbox like other writes, and sent at once when online. A task not in the local store is reported as "not found" (try again after `asagao sync`).
- When writes require approval (`[write] approval = "required"`, `--require-approval`, `ASAGAO_REQUIRE_APPROVAL`), the changes are only queued awaiting approval, as with other writes, and nothing is sent: it prints "The commits' changes — queued awaiting approval: <ID> (fingerprint …)" (the hook too). `--json` has `sent` false, with `awaiting_approval`, `approval_id` and `fingerprint`.

> [!WARNING]
> Commits are told apart by their ID, so reading again, as a range, commits whose IDs changed by rebase, amend or squash comments again (with `fixes`, a task marked incomplete again is completed again). Use range scans on new commits not pushed yet.

### hook

```mermaid
flowchart TD
    C["git commit"] --> H["post-commit hook"]
    H --> Q{"A commit made by<br>git commit (including --amend)?<br>(told by HEAD's reflog)"}
    Q -- "rebase, cherry-pick, revert" --> Skip["skip"]
    Q -- "yes" --> L["decide from the local store and<br>queue in the outbox (without waiting for Asana)"]
    L --> S["try sending for only 3 seconds"]
    S -- "what could not be sent" --> N["sent on the next sync"]
```

- `install-hook` does not overwrite an existing post-commit hook (it shows the one line to add). It follows `core.hooksPath`.
- With amend, only references that were not in the message before the amend are handled.
- When there is no reflog because of `core.logAllRefUpdates=false`, commits with references are not read, and it points you to `asagao git scan HEAD`.
- Even when it fails, the commit is not stopped; the reason is shown.
- The hook does not fetch tasks again, so a task not in the local store is "not found" and is not picked up later on its own (`asagao git scan <commit>` after `asagao sync` picks it up).
- Even when the hook and a manual scan read the same commit at the same time, there is one comment.
- The git that asagao runs does not run other commands through the repository's settings or environment variables (so that it can read folders shared with a sandbox safely). It does not use pagers, fsmonitor, signature verification, hooks, replace refs or network access; it removes environment variables such as `GIT_DIR` and `GIT_CONFIG_*`, and looks for the repository from the `-C` folder. So a repository kept apart from its working tree with `git --git-dir=… --work-tree=…` (one without `.git` in the working tree) cannot be read by the hook's scan (a manual scan with the repository's folder given to `-C` can read it).

## Calling the API directly

For operations asagao does not have yet, you can call Asana's API directly with the login in use, as with `gh api`.

```sh
asagao api /users/me
asagao api /tasks/123 -f opt_fields=name,notes            # with GET, fields become the query
asagao api /projects/456/tasks --paginate                 # put the data of all pages into one array
asagao api -X PUT /tasks/123 -f name="New name" -F completed=true
asagao api -X POST /tasks -f name=Shopping -f projects[]=456 --dry-run   # see the content without sending
asagao api -X POST /tasks --input task.json               # send the body's JSON as it is (- for standard input)
```

> [!WARNING]
> **It does not go through the cache or the outbox.** It sends to Asana then and there, and writes (`-X POST` / `PUT` / `DELETE`) change Asana at once. There is no undoing offline and no matching by sync. To bring the change into the local cache, run `asagao sync` afterwards.

With the setting `[write] require_confirm = true`, `-X POST` / `PUT` / `DELETE` are refused, as they have no confirm token step (also when the settings cannot be read). GET and `--dry-run` work. Write fields and comments with `task field` and `comment`, `--dry-run` then `--confirm` ([Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm)).

| Option | Meaning |
|---|---|
| `-X` | The method. GET by default |
| Fields | The query for GET and DELETE; the body's `data` for POST and PUT |
| `-f key=value` | A string |
| `-F key=value` | Makes `true` / `false` / `null` / numbers that type |
| `key[]=value` | Add to an array |
| `a[b]=value` | Nest (e.g. `-f custom_fields[789]=High`) |

- The path must be inside the API (under `https://app.asana.com/api/1.0`). URLs of other hosts and `..` are not sent, and redirects are not followed (so that the token does not go elsewhere).
- `opt_method` and `options` in the query are refused without sending (they could change the method and more in another form). Give the method with `-X`, and other options as they are, like `opt_fields`.
- The response JSON is formatted and printed on standard output. Terminal control characters become `\u` escapes, so it can be handed to `jq` as it is. When Asana returns an error, the body is printed too, and the exit code is 1.
- Rate limits (429) are waited out and sent again. 5xx is sent again only for GET / PUT / DELETE (POST is not, so as not to create twice).
- A write (`-X POST` / `PUT` / `DELETE`) leaves the method and the path only in [the record of the writes](#the-record-of-the-writes).

## The record of the writes

With `[audit] file` set, the changes written to Asana and GitHub are recorded one line of JSON each ([Record the writes](setup.md#record-the-writes-optional)). A CLI line has `by` `cli` or `cli:agent`, and `tool` the command's words (`task edit`, ...).

- When the record cannot be written (the file cannot be used, `[audit]` is wrong, the settings cannot be read), the write still goes ahead, and a write command says so once on stderr (e.g. `Could not write the audit log to …: … (the write went ahead)`). When the results a `sync` sent cannot be written, `sync` says so on stderr.
- A command that writes to Asana or GitHub and refuses without writing anything writes a `refused` line; `--dry-run` and writes to local-only data do not.
- A write of `asagao api` (`-X POST` / `PUT` / `DELETE`) writes the result as a `result` line (`tool` `api`), with the method and the path only (`PUT /tasks/123`): never the query after `?` nor the body.

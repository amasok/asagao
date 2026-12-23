# Other features

Features you can use from any of the TUI, the CLI and MCP. Custom types, time tracking and templates are features of Asana's paid plans; when your plan does not have one, asagao remembers that Asana returned 402, hides it on its own, and tries again later.

| Feature | Plan | TUI | CLI | MCP |
|---|---|---|---|---|
| [Custom types](#custom-types) | Paid (from Starter) | The "Kind" and "Status" rows in the detail | `task type` / `task status` | `update_task` (`custom_type`, `custom_type_status`) |
| [Time tracking](#time-tracking) | Paid (from Advanced) | `space t h` | `time` | `*_time_entry` |
| [Templates](#templates) | Depends on the plan | `space t n` / `space p n` / `space p d` | `template` / `project duplicate` | `*_template*` / `duplicate_project` |
| [Saved searches](#saved-searches) | Any | `f` | `searches` | `list_saved_searches` / `run_saved_search` |
| [Named views of a project](#named-views-of-a-project) | Any | The tabs' row (`1`-`9`, `` ` ``) | `views` / `task list --view` | `list_views` / `save_view` / `rename_view` / `delete_view` (group view; [Tool groups](mcp.md#tool-groups---tools)) / `list_tasks`' `view` |

## Custom types

On Asana's paid plans (from Starter), you can create your own kinds of task (bug, request and so on), each with its own statuses. asagao fetches the types and statuses a project can use when it syncs, and shows them as "Kind: Bug" and "Status: In progress" in the detail, and as `[Bug: In progress]` in lists.

- The CLI shows them in `task show`; MCP in `get_task` and `list_tasks` (`custom_type`, `custom_type_status`; `get_task` also gives the types you can choose, `custom_types`).
- To change them: the "Kind" and "Status" rows in the TUI's detail, the CLI's `task type` / `task status`, and MCP's `update_task` (`custom_type`, `custom_type_status`; the type's name in `resource_subtype` works too). The change is queued even offline and sent on the next sync.
- When you change only the type, the status becomes the type's first status (one that is not completed). Choosing a completed status completes the task too. Only the statuses of the task's own type can be chosen.
- When Asana does not accept setting the type (the API does not support it, or the plan does not have it), only the type and status change is dropped, with the reason, and the task's type goes back to what it was. The other fields of the same change (the name and so on) are sent as they are.
- Creating or changing the types and statuses themselves cannot be done through Asana's API (do it in Asana).
- The type of a task created offline is sent after the task is created.
- When the workspace's plan does not have it (Asana returned 402), asagao does not ask in that workspace for 24 hours and does not show it as a choice (it tries again after that).

## Time tracking

On Asana's paid plans (from Advanced), you can record time worked on a task, day by day. Use `h` in the space menu in the TUI, `time` in the CLI, and the `*_time_entry` tools in MCP.

| What you enter | How to write it |
|---|---|
| Time | `90` (minutes), `90m`, `1h30m`, `1.5h`, `1:30` (up to 24 hours for one entry) |
| Day | As for due dates (`2026-11-12`, `yesterday`, `-2d`). Today when left out |
| In the TUI | Enter them in a row, like `1h30m yesterday` |

- Entries are fetched from Asana when you look at them (not by a sync). Recording, changing and deleting are, like other changes, queued even offline and sent on the next sync.
- Only the time and the day are sent. The description, billable status and categories need the Timesheets & Budgets add-on, so they are not handled (the names of categories that could be read are shown).
- When Asana returns 402 (a feature not in the plan), asagao does not ask in that workspace for 24 hours (when every workspace returned it, it does not show it in menus and tools either). It tries again after 24 hours, so once you upgrade the plan it simply starts to work.

## Templates

You can create from Asana's task templates and project templates. Creating is an asynchronous job in Asana, so it works only online (it is not queued in the outbox). asagao waits up to 1 minute for it to finish and brings what was created into the cache. When it takes longer, it brings in what has been created so far, and the rest comes in with the next sync. When the connection drops after the request was sent, asagao looks at Asana's list and uses what was created, if it was (it does not create it twice).

```sh
asagao template tasks "New home"                           # this project's task templates
asagao template new-task "New home" "Weekly review" --name "This week's review"
asagao template projects                                   # project templates, with the dates and roles they ask for
asagao template new-project Moving "The new house" --date "Start date=2026-12-01" --role Owner=me
asagao project duplicate "New home" "New home 2027"        # works without a template too
```

- Whether templates can be used depends on the plan. When Asana returns 402, asagao removes the item from the TUI's menu in that workspace (and checks again after a day). When there are no templates at all, the TUI's menu does not show it either.
- The TUI fetches the list of templates from Asana when the menu opens and after a sync (up to once every 10 minutes).
- When you do not give a date a project template asks for (a start date, for example), it is created with today's date.
- `project duplicate` does not copy forms (a paid feature) or the other projects the tasks are in.

## Saved searches

Give a name to a filter you use often, save it, and call it from the CLI, the TUI (`space` `/`) and MCP. They are saved in `~/.config/asagao/searches.toml` (a separate file from config.toml).

```sh
asagao searches save this-week --due-before +7d             # the same flags as task list
asagao searches save invoices --query invoice --open        # with --query it is like search (everyone's, completed ones too)
asagao searches save this-week --due-before +14d --force    # overwrite the same name with --force
asagao searches list                                        # the list (--json too)
asagao searches run this-week                               # run it (--limit changes the count)
asagao searches rm this-week
```

- A relative due date (`+7d` and so on) is saved as it is and counted from the day it runs. Project names and assignees are looked up when it runs.
- A search without `--query` looks, like `task list`, for your own open tasks (everyone's with `--project`); a search with it looks, like `search`, for everyone's tasks, completed ones included. `--assignee`, `--open`, `--completed` and `--all` change this.
- You may edit searches.toml by hand (a list of `[[search]]` tables, with the keys `name`, `query`, `assignee`, `assignees`, `project`, `section`, `tag`, `tags`, `tag_match`, `field`, `fields`, `due_before`, `due_after`, `completion`, `overdue`, `modified_within_days`, `limit`). Unreadable content or an unknown key is an error, and the file is not rewritten. Saving rewrites the file, so comments are not kept.
- A name is at most 100 characters, there are at most 500 saved searches, one value (`query`, `tag` and so on) is at most 1024 bytes, and the file at most 1MiB. A searches.toml past these limits is an error when read. Past 500 searches, `asagao searches rm` brings the count down (saving more or overwriting is refused). Past 1MiB, delete the `[[search]]` tables you do not need from searches.toml by hand. A value that is too long is fixed by hand too: the error names the search and its key.
- Saved with repeated `--tag`, `--field` or `--assignee` (read as the [CLI](cli.md)'s filters), one value goes in the single key as before (`tag = "urgent"`), two or more in the list key (`tags = ["urgent", "waiting"]`). `tag_match = "all"` is written only with two or more tags and `--tag-match all`. When both the single and the list key are there, the single one comes first.
- With a search that uses a list key (`tags`, `fields`, `assignees`, `tag_match`), an earlier asagao fails to list the saved searches (it never silently shows more). A search of single values is the same file as before, so an earlier asagao reads it too.

## Named views of a project

For each Asana project and [local project](#views-of-a-local-project), save a set of the mode, status, tags, custom fields, assignees, grouping, which tasks to show (Asana's, the local-only ones, or both) and what a row shows (its columns) under a name. The TUI shows them as tabs under the project's heading; the CLI and MCP save, list, rename and delete them, and list the tasks a view shows. They are saved in `~/.config/asagao/views.toml`.

```sh
asagao views save by-assignee --project Home --group-by assignee,Priority
asagao views save overdue-board --project Home --mode board --status overdue
asagao views save urgent --project Home --mode calendar --tag urgent --field Priority=High --assignee me
asagao views save notes --project Home --mode board --where local       # the local-only tasks
asagao views save today --project Home --status due_week --assignee me --column tags --column field:Estimate
asagao views list --project Home                     # the list (--json too)
asagao task list --project Home --view by-assignee   # the tasks a view shows
asagao views rename by-assignee people --project Home   # only the name changes
asagao views rm urgent --project Home
```

```toml
[[view]]
project = "1209876543210"
name = "by-assignee"
group_by = "assignee,field:1203"

[[view]]
project = "1209876543210"
name = "urgent"
mode = "calendar"
tags = ["1201", "1202"]
tag_match = "all"
fields = ["1203=High"]
assignees = ["me"]

[[view]]
project = "1209876543210"
name = "notes"
mode = "board"
where = "local"

[[view]]
project = "1209876543210"
name = "today"
status = "due_week"
assignees = ["me"]
columns = ["tags", "field:1209876543211"]   # no assignee, no due date
```

- The keys are `project` (the Asana project's gid, or a local project's: `desk:` and 16 hex digits), `name`, `mode` (`list`, `board`, `timeline`, `calendar`), `status` (`open`, `due_week`, `overdue`, `completed`, `all`), `tags`, `tag_match` (`any`, `all`), `fields` (`"<field gid>=<value>"` or `"<field gid>"`), `assignees` (`"me"` or people's gids), `group_by` (up to two of `assignee` and `field:<gid>` joined by `,`; empty for sections), `where` (`all`, `local`, `asana`) and `columns` (below). The defaults (`list`, `open`, `any`, `all`, empty) are not written.
- Saving checks the names of tags, fields and people against the cache and writes their gids (so a rename does not break a view). A file written by hand may use names.
- A name is at most 40 characters, and a project has at most 20 views (500 in the file, 16KB a view, 1MiB the file). A project cannot have two views of the same name; `--force` (MCP: `overwrite: true`) overwrites.
- Rename a view with the CLI's `views rename` or MCP's `rename_view`. What it sets and its tab's number stay. A name another view of the project has is refused.
- Names and columns cannot contain control or invisible characters (format characters such as a zero-width space). The zero-width joiner of an emoji (a family emoji, say) is allowed, but a flag made with tag characters (England's flag, say) is not. A view saved by an earlier version with invisible characters in its name is still read and can be removed.
- It is a separate file from the saved searches (`searches.toml`), with another role: a saved search filters across projects, a view is how one project is shown.
- Unreadable content or an unknown key is an error, and the file is not rewritten. Saving rewrites the file, so comments written by hand are lost.
- A view to be overwritten or deleted through the CLI (`views save --force`, `views rm`) or MCP (`save_view` with `overwrite: true`, `delete_view`) is kept first, a line each, in `~/.local/share/asagao/backups/views-kept.jsonl` ([where things are](setup.md)). Renaming keeps nothing there (only the name changes). Both the CLI and MCP write, on every save, rename and delete, a line of `place` `local` and `target` `kind` `view` in the record of the writes (`[audit] file`).
- `where` is which tasks the view shows: `all` (also when it is missing) Asana's tasks and the local-only tasks placed in the project, `local` the local-only ones, `asana` Asana's. `github` cannot be used (a GitHub Project cannot have views). An older file without `where` is read as it is, as `all`.
- A file with a view that has `where` is an error ("unknown key") for an asagao from before `where`; the file is not rewritten. If an older MCP server is still running, restart it.
- `columns` is what the TUI's cards and list rows show, in the order shown: `assignee`, `due` (the due date), `tags` and `field:<field gid>` (a custom field; a hand-written file may give `field:<name>`, and the CLI and MCP save the gid). `["none"]` shows none of them (`none` goes alone). A view without `columns` does not choose: the project's choice is used. At most 33 columns (30 fields), each at most 120 bytes, none given twice.
- A file with a view that has `columns` is an error ("unknown key") for an asagao from before `columns`; the file is not rewritten.
- `task list --view` (MCP: `list_tasks`' `view`) gives a flat list when the view's `group_by` is empty (the TUI's section headings are not shown). The `mode` and `columns` are used by the TUI only.

### Views of a local project

A [local project](local.md) can have named views too. Its `project` is the local project's gid (`desk:` and 16 hex digits), so a rename does not break a view.

```sh
asagao views save this-week --project Research --mode calendar --status due_week --column due
asagao views save open-board --project desk:8f3a1c0e5b7d2a94 --mode board
asagao task list --project Research --view this-week
```

```toml
[[view]]
project = "desk:8f3a1c0e5b7d2a94"
name = "this-week"
mode = "calendar"
status = "due_week"
columns = ["due"]
```

- It takes `mode` (all four), `status` (all five) and `columns` `due` or `none` only. Local tasks have no assignees, tags or custom fields, so `tags`, `tag_match`, `assignees`, `fields` and `group_by` cannot be set (the CLI and MCP refuse them and write nothing).
- `where` is `local` (the local tasks only) or `asana` (only the Asana tasks [listed in it by reference](local.md#listing-asana-tasks-by-reference)); without it, both. The CLI's `--where all` and MCP's `where: "all"` are taken and not written; `github` is an error. The TUI chooses it in `f`'s where, kept apart from the Asana projects' one.
- A hand-written file whose local project's view has a key it cannot have, even a default (`tag_match = "any"`, `assignees = ["any"]`), is an error as a whole (the file is not rewritten). The error names the key, to fix by hand.
- A name that both an Asana project and a local project have is the Asana project's; give the local one by its `desk:…` gid.
- A local project has at most 20 views too, counted in the file's 500.
- Deleting a local project, or sending it to Asana, keeps its views ([Deleting and restoring](local.md#deleting-and-restoring), [Sending](local.md#sending-to-asana)). `views list` shows them as "(not found)" or "(sent to Asana)" (`--json`: `missing: true`, and `sent: true` for a sent one), and `views rm --project desk:… <name>` deletes them. A project that is not there, or was sent, takes no new view.
- A file with a local project's view is an error (in `project`) for an asagao from before local projects' views; the file is not rewritten.

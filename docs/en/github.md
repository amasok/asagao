# GitHub PRs

asagao shows the review state of the GitHub pull requests (PRs) linked to Asana tasks and [local-only tasks](local.md) (`desk:`). It shows in the marks and detail of the TUI's list, the CLI's `task show` and `pr show`, and MCP's `get_task` and `get_pull_request_reviews` (group github; [Tool groups](mcp.md#tool-groups---tools)). To read the pairs of a PR and a task all at once, use the CLI's `pr links` and MCP's `list_pull_request_links`.

- **PRs are read only.** asagao does not reply to reviews or merge. The only things asagao writes to GitHub are the fields of [Projects](#projects) Items, the drafts and Issues made from local-only tasks, and [comments on Issues and PRs](#commenting-on-issues-and-prs).
- **Nothing changes for those who do not use it.** If you are not logged in to GitHub and do not have `[github] token = "gh"`, asagao does not ask GitHub anything, and the screens and the CLI and MCP output are the same as before GitHub was used.

## Logging in

### Personal Access Token (default)

```sh
asagao auth login --provider github   # paste the token (it can be passed on standard input too)
asagao auth status                    # GitHub: logged in as @login (method: Personal Access Token, saved in keychain)  watching 2 repositories
```

`auth status` above says: GitHub: logged in (@login, PAT, keychain), 2 repositories watched.

When you log in, asagao asks GitHub for your account (`viewer`) with the token to check it, then saves it. It is saved in the same store as the Asana token (keychain, 1Password, file), under a separate name.

| Store | The GitHub token |
|---|---|
| keychain | Service `asagao`, user `github` |
| 1Password | Item `<item>-github` (default `asagao-github`) |
| File | `token-github.json` (permissions 600) |

Recommended tokens:

- **fine-grained** (recommended): choose only the repositories to watch, and give "Pull requests: Read", "Commit statuses: Read" and "Checks: Read" (Metadata is added on its own). Commit statuses and Checks are needed to read CI results (`statusCheckRollup`).
- **classic**: for public repositories only, no scope is needed. Private repositories need `repo`. Classic has no read-only scope, so `repo` makes a token that can also write.

### Borrowing gh's token

If you are logged in to [gh](https://cli.github.com/), its token can be used. asagao does not save the token; it asks with `gh auth token --hostname github.com` each time (gh refreshes the token).

```toml
[github]
token = "gh"
```

Note that gh's default token has broad permissions (such as writing with `repo`). asagao writes only Projects fields and the drafts and Issues made from local-only tasks, but the token itself has permissions to write other things too.

### Logging out

```sh
asagao auth logout --provider github
```

Deletes the saved token and the GitHub cache (the PRs fetched and the links read from their bodies). Links made by hand are kept (when you log in again, those PRs are fetched again). With `token = "gh"`, gh's login is not touched; only the cache is deleted (to log out of gh, `gh auth logout`).

If there are GitHub changes not sent yet, they are moved to "Changes dropped lately" and their number is shown (check them with `asagao outbox discarded`).

## Settings (`[github]`)

```toml
[github]
token    = "store"                         # "store" (the token saved by auth login) or "gh"
repos    = ["amasok/asagao", "amasok/web"] # repositories to watch (owner/name, up to 30). All PRs here are watched
involves = true                            # also look for PRs you are involved in (created, asked to review, mentioned...). Default true
projects = ["amasok/1", "my-org/5"]        # GitHub Projects to sync (owner/number, up to 10; "Projects" below)
pr_field = "PR"                            # the name or gid of the Asana text field where PR URLs are written ("Mismatch with the PR field" below). Default "PR"
```

- Even with an empty `repos` and `involves = false`, PRs linked by hand are fetched again while you are logged in.
- `involves` also matches PRs in public repositories where someone merely mentioned you. Outside people's PRs found this way are linked too, so the screen makes the author clear ("Outside people's PRs" below).

## How tasks are linked

### Writing in the PR (automatic)

If you write the task in the PR's title, body or branch name, it is linked on sync.

| Where | How to write it |
|---|---|
| Title, body | The task's URL (`https://app.asana.com/…`), `#<task gid>` (10 digits or more), `asana#<gid>`, `asana#ENG-42` (task ID), `desk:<16 digits>` (a local-only task's id, lower-case hex) |
| Branch name | A part separated by `-`, `_`, `/` or `.` is a gid if it is 10 to 32 digits, and a task ID if it looks like `eng-42` (only when found in the cache); the part after a `desk` part is a local-only task if it is 16 hex digits (for example `feat/desk-8f3a1c0e5b7d2a94-login`; `desk` may be in capitals) |

- Only tasks in the Asana cache, and local-only tasks on this computer, are linked. A local-only task sent to Asana is linked as the Asana task it became. One sent to GitHub, or deleted, is not linked (a deleted one shows again when restored).
- Writing `Fixes #<gid>` does not complete the Asana task from the PR (only commits through [git integration](cli.md#git-integration) complete it).
- Removing the task from the PR's body removes the link on the next sync.

### Linking and unlinking by hand

| Where | Link | Unlink |
|---|---|---|
| TUI | "+ Link a PR" in the detail | Enter on the PR's row → "Unlink" |
| CLI | `asagao pr link <task gid> <PR>` | `asagao pr unlink <task gid> <PR>` |
| MCP | `link_pull_request` | `unlink_pull_request` |

- `<task gid>` (MCP's `task`) is an Asana task's gid, or a local-only task's `desk:…`. A local-only task being sent to Asana, sent to Asana, or sent to GitHub cannot have one linked (for one sent to Asana, give the Asana task's gid). The TUI does not show "+ Link a PR" on a local-only task being sent.
- `<PR>` is `https://github.com/<owner>/<name>/pull/<number>` or `<owner>/<name>#<number>`.
- An unlinked pair is not shown even if the PR's body still refers to it. Linking it again shows it.
- Up to 20 PRs can be linked by hand to one task.
- **The PRs AI (MCP, CLI) can link are limited**: PRs in the cache, PRs in watched repositories, and PRs you created. Other PRs get "this pull request cannot be linked here (it can be from the TUI's details)". Also, AI cannot link again a pair unlinked in the TUI, or unlink a pair linked in the TUI. What AI unlinked shows at the end of the part in the TUI's detail as "Links removed by AI (n)", and Enter links it again.

### Outside people's PRs

A PR whose author is neither you nor an OWNER, MEMBER or COLLABORATOR of the repository is called an "outside person's PR". In a public repository, anyone can write your task's gid, or a local-only task's id (`desk:…`), in a PR's body, and that PR is then linked.

- It is shown as `An outsider's PR (@name)` in the TUI's detail, ` ext` in the list's mark, `[outsider @name]` in the CLI, and `"external": true` in MCP.
- Outside people's text also comes in through reviews and comments on PRs by insiders. So each review and comment written by an outside person starts with `[outsider]` (in MCP, `"external": true` on that review or comment).
- If you do not want it linked, unlink it as in "Unlink" above.

### Mismatch with the PR field

If you write the task's URL in the PR's body and also write the PR's URL in the task's "PR" custom field (the PR field), forgetting to write one of them goes unnoticed. asagao compares the PRs linked to the task with the PRs in the PR field, and shows those that are only on one side. It only reads; it writes to neither the PR field nor the PR.

- **The PR field**: a field of type text whose name is the same as `[github] pr_field` (default `"PR"`) (ignoring spaces at both ends and case). If `pr_field` is digits only, it is compared as the field's gid. If two or more fields match the name, they are read together as one PR field.
- **When it compares**: only when GitHub is in use and the Asana task has a PR field (an empty value is fine). Local-only tasks (`desk:`) and GitHub Items (`gh:`) are not compared.
- **Linked only** (`only_linked`): linked PRs (read from the body, title or branch name, or linked by hand) that are not in the PR field. PRs closed without merging are not shown.
- **In the field only** (`only_in_field`): PRs in the PR field that are not linked, and only those in asagao's cache. PRs outside the watched repositories, PRs older than 30 days, and PRs just connected and not fetched yet are not compared, because asagao does not know them. They are not shown for a task with links waiting to be brought in either (the next sync makes it clear).

Where it shows:

| Where | How |
|---|---|
| TUI | `! Differs from the PR field: linked only owner/repo#12 / PR field only owner/repo#13` in the "Pull requests" part of the detail (the part is shown even with no linked PRs; not shown in lists) |
| CLI | The same line under "Pull requests:" in `task show`. `pr_field_mismatch` in `task show --json` and `task list --json` (`--output` too) |
| MCP | `pr_field_mismatch` in `get_task` and `list_tasks` |

It is not shown in `search_tasks`, or in the text output of the CLI's `search` and `task list` (no key means "not compared"). The key is not shown when there is no mismatch either.

```json
"pr_field_mismatch": {
  "field": "PR",
  "only_linked":   ["https://github.com/owner/repo/pull/12"],
  "only_in_field": ["https://github.com/owner/repo/pull/13"]
}
```

`field` is the matched field's name in Asana, and `more_linked` is how many did not fit in `only_linked` (up to 20 are shown). The URLs are not copied from the PR field's value; asagao builds them again as `https://github.com/<owner>/<repo>/pull/<number>`.

**How to write the PR field**: only two forms are read: `https://github.com/<owner>/<repo>/pull/<number>` (`http://`, `www.` and no scheme are fine, and so is a trailing part such as `/files`) and `<owner>/<repo>#<number>`. Issue URLs, GitHub Enterprise, short URLs, and a bare `#12` are ignored. Separate URLs from what is before and after them with spaces or line breaks. The following are not read.

```text
PR:https://github.com/owner/repo/pull/12      ← written right after ":"
Done、https://github.com/owner/repo/pull/12    ← written right after "、" (a Japanese comma)
Done　https://github.com/owner/repo/pull/12    ← separated by a full-width space
https://github.com/owner/repo/pull/12,https://github.com/owner/repo/pull/13   ← separated only by "," or ";" (the second one)
```

Examples that are read:

```text
https://github.com/owner/repo/pull/12
https://github.com/owner/repo/pull/13 owner/web#4
PR: https://github.com/owner/repo/pull/12
```

- Only the first 4 KiB of the value and up to 20 PRs are read. Beyond that nothing is read, and in that case "linked only" is not shown (because it cannot be fully checked).
- An old URL from before a repository was renamed or moved shows as a different PR in the mismatch (GitHub redirects, but asagao does not follow). Fix the URL in the PR field to the new name.

**When something is wrong**:

- Nothing is shown: check that the field's name matches `pr_field`, in `custom_fields` of `asagao task show <gid> --json`. Fields whose type is not text are not compared.
- You use a field named "PR" for something else: set `pr_field` to a name no field has, and nothing is compared.
- After changing `pr_field`, restart the TUI and the MCP server (`asagao mcp`). They do not read the settings again while running.

## What the marks mean (the TUI's list)

Of the linked PRs, the one that most needs attention is shown after the name.

```
 ☐ Add a timeout to the payment API  [High] [PR Changes 2 CI failed]  ↑
 ☐ Fix the wording of the login screen  [PR Approved]
 ☐ Write the GitHub settings in the README  [waits 1] [PR In review +1]
```

| State | Color | Meaning |
|---|---|---|
| `Changes` | Red | Changes requested |
| `Approved` | Green | Approved |
| `In review` | Yellow | Review requested |
| `Open` | Dimmed | Not requested, or no one has reviewed it yet |
| `Draft` | Dimmed | A draft PR |
| `Merged` | Dimmed | None is open, and one is merged |

- The number (` 2`) is the number of review threads not Resolved in GitHub (not the number of "comments you have not replied to").
- ` CI failed` is shown when CI failed (red). It is not shown while CI is running; the detail says "CI running".
- ` +1` means there are other linked PRs too.
- The order of attention is `Changes` > CI failed > `In review` > `Approved` > `Open` > `Draft` > merged.
- If the last successful fetch from GitHub was more than an hour ago, all the marks are dimmed.
- If there are only closed PRs (closed without merging), no mark is shown.

## How often it fetches, and rate limits

- **On sync**: the TUI's sync every 5 minutes and `r`, `asagao sync`, and MCP's `sync` sync GitHub after Asana. Automatic syncs and MCP's `sync` skip GitHub if 60 seconds have not passed since the last GitHub sync. Syncs you ask for (`r`, `asagao sync`) do not skip it.
- **Detail (review text, thread comments)**: when you open a task's detail in the TUI, it is fetched again if older than 5 minutes. `pr show`, `get_pull_request_reviews` and the TUI's "Fetch the reviews again" fetch again before showing, if they can connect. In every case, if 60 seconds have not passed since that PR's detail was last fetched, it is shown from the cache.
- The first sync fetches 30 days. `asagao sync --full` fetches 30 days of GitHub again too.
- Of the GitHub GraphQL API's limit (5,000 points an hour with a PAT), usually about 5% is used. When little is left, asagao rests from GitHub until the reset time (the screen says "paused until 14:05 for GitHub's rate limit").

## What is shown when PRs cannot be fetched

To the right of the "Pull requests" heading in the TUI's detail, the time it was fetched, or the reason it cannot be fetched, is shown.

| State | Right of the heading |
|---|---|
| Fetched | `GitHub · 3 minutes ago` |
| Offline, GitHub outage | `GitHub not reached · as of 2 hours ago` |
| A login problem | `Log in to GitHub (asagao auth login --provider github)` |
| Resting because of the limit | `paused until 14:05 for GitHub's rate limit · as of 20 minutes ago` |
| Never fetched yet | `Not fetched from GitHub yet` |

- When there is a problem with the GitHub login, such as an expired token, "Log in to GitHub again (asagao auth login --provider github)" is shown once after a sync.
- `○ Offline` in the header is about Asana only; it does not show when GitHub cannot be fetched.
- A PR that can no longer be seen (deleted, or you lost the right to see it) is shown as "Not found (deleted on GitHub, or no right to see it)", and can be unlinked.

## Projects

The Items (Issues, PRs, drafts) of GitHub Projects (v2) can be read side by side with Asana tasks. What asagao can change is only the Items' Project fields (Status, Iteration, date, number, text) ([Writing](#writing-changing-fields)). Issues and PRs can also be [commented on](#commenting-on-issues-and-prs). Change the title, state, assignees, labels, body and existing comments in GitHub.

### Settings

```toml
[github]
projects = ["amasok/1", "my-org/5"]
```

- Write the owner and number of the Project's URL (`https://github.com/users/amasok/projects/1`, `https://github.com/orgs/my-org/projects/5`) as `owner/number`. The owner can be a user or an organization. Up to 10. Ones that do not fit the form, and duplicates that differ only in the owner's case, are errors when the settings are read.
- Only the Projects written are synced. If none are written, not a single Projects request is sent, and nothing changes.
- This is separate from the watched repositories (`repos`). A Project can also hold Issues from repositories that are not watched.
- A Project removed from the settings is removed from the cache on the next sync. Until then, it is not shown in the CLI or MCP either (a long-running TUI or MCP server reads the settings again every minute and on each GitHub sync).

### Permissions needed

Besides the permissions for PRs, the following are needed.

| Token | What is needed |
|---|---|
| classic PAT | `read:project` (public and private alike). `repo` too for the content of Issues in private repositories |
| fine-grained PAT | An organization's Project: "Projects: Read" in Organization permissions. The content of a repository's Issues: "Issues: Read" for that repository (and "Pull requests: Read" for PRs). A user's Project cannot be read (GitHub's documents list this as a limit of fine-grained tokens). For a user's Project, use a classic PAT or gh's token |
| `token = "gh"` | gh's default scopes do not include `read:project`. Add it with `gh auth refresh -s read:project` |

### How to read them

- TUI: the "◇ GitHub" part at the end of the sidebar ([the TUI's "GitHub Projects"](tui.md#github-projects)). List and board, the Item's detail, and search with `/`. Only the Item's fields can be changed (see "Where it can be used" in [Writing](#writing-changing-fields)), and `c` comments on an Issue or PR.
- CLI: `asagao task list --where github`, `--project amasok/1`, `--group-by Status` (one level only; two levels, as for an Asana project, are an error), `asagao task show gh:PVTI_…`, `asagao project list`, `asagao project show amasok/1` ([the CLI's "GitHub Projects"](cli.md#github-projects)).
- MCP: `where: "github"` in `list_tasks` and `search_tasks` (`"all"` is everything: Asana, local and GitHub), `get_task`, `list_projects`, `get_project` ([MCP's "GitHub Projects"](mcp.md#github-projects)).
- An Item has the same row shape as an Asana task, with a `github` key holding the kind, repo, number, state, author, assignees, labels and field values. Of the Project's date fields, the first one named `期日`, `締め切り`, `Due`, `Due date` or `Deadline` is used as the due date (due date filters and sorting work).
- Outside people: Issues, PRs and comments by someone who is neither you nor an OWNER, MEMBER or COLLABORATOR of the Project's owner (or of a watched repository) have `external: true` (on screen, "ext" and "[outside]"). An OWNER of someone else's repository is an outside person too.

### How often, and points

- They are fetched in the same sync as PRs, after the PRs (one request for the Project's definition, and Items in pages of 100 per Project). Of one sync's requests, 40 or more are kept for Projects, and even if Projects cannot be fetched, the PR sync does not stop.
- Items are fetched again when a round is partway (continuing from where it stopped), when the Project's update time changed, when 15 minutes have passed since the last complete fetch, and on `r` and `asagao sync`. The Project's update time changes when Items are added or removed, field values (Status and so on) change, or a draft is rewritten, and the next sync fetches again. A change in an Item's content (an Issue or PR) does not change the Project's update time (checked on real GitHub). So changes to an Issue's title or state may be up to 15 minutes late.
- Up to 2,000 Items per Project. Beyond that, only the first 2,000 are fetched, and it is reported in `warnings`.
- An Item's detail (the body, the newest 30 comments, the PRs that close the Issue) is fetched when opened (the TUI's detail, `task show`, `get_task`) if it is older than 5 minutes since the last fetch. In MCP, up to 60 times an hour per server.
- Points: a Project definition request is 1 point (1 point even for 10), a page of 100 Items is 3 points (50 is 2 points, 25 is 1 point), and an Item's detail is 1 point (measured on real GitHub). Points depend on the number requested, not the number of Items returned, so a page is 3 points even for a Project with few Items. Usually (3 Projects, 300 Items each), about 200 points an hour (about 4% of the 5,000 limit). In the check of writing, syncing one Project with 13 Items was 2 to 3 points ("What was checked on real GitHub" below).
- Only `asagao sync --full` starts a Project's round over from the beginning (MCP's `sync` does not).

### When Projects cannot be fetched

| What happened | What is shown |
|---|---|
| The Project does not exist, or you have no right to see it | `missing: not_found` ("not found"). The other Projects continue |
| An organization with SAML SSO, and the token is not authorized | `missing: sso`. Authorize the organization with Configure SSO in GitHub's token settings |
| The token has no `read:project` | Every Project is `missing: scope`. `warnings` says "the token may not read Projects". When borrowing gh's token, `gh auth refresh -s read:project` |
| 5xx, timeout | Only that round's Projects fail (`warnings`), and the next sync continues from where it stopped |
| Items in repositories you have no right to see | Not saved; only their number is kept on the Project ("Hidden items" in `project show`) |

### What is saved

The Project's definition (title, fields and options, Iterations), and each Item's kind, repo, number, title, state, author, assignees, labels and field values. Bodies and comments only for Items that were opened. Limits: title 512 characters, body 64 KiB, one comment 16 KiB, and one Item's detail 256 KiB in all.

### Writing (changing fields)

The Items' Project fields can be changed from asagao, whatever the kind of Item (Issue, PR, draft).

```
$ asagao task field gh:PVTI_lADOAbc Status "In Progress"
◇ set Status of asagao#142 to In Progress (sent to GitHub)
$ asagao task field gh:PVTI_lADOAbc Deadline --clear
◇ cleared Deadline of asagao#142 (queued; GitHub cannot be reached, so it is sent at the next sync)
```

| Field type | Value to give |
|---|---|
| Single select (including Status) | The name or id of an option in the definition |
| Iteration | The name or id of an Iteration in the definition (finished ones can be chosen too) |
| Date | `YYYY-MM-DD` or relative (`today`, `+7d` and so on) |
| Number | A finite number |
| Text | One line, up to 1 KiB (line breaks and control characters are refused; characters without a width, such as U+200B, are left out) |
| Any | `--clear` (in MCP, `null` or an empty string) clears the value |

- Fields, options and Iterations are matched in this order: id → exact name → the one and only that differs only in case (spaces at both ends are ignored). If nothing matches, asagao refuses, listing what can be chosen. Options cannot be added from asagao (add them in GitHub).
- Where it can be used: the CLI's `asagao task field gh:PVTI_… <field> <value>` ([CLI](cli.md#github-projects)), `custom_fields` of MCP's `update_task` ([MCP](mcp.md#github-projects)). In the TUI, `enter` in the detail, `m m`, and `s` ([TUI](tui.md#github-projects)).
- Only Items in the cache can be changed, in Projects that are in the setting `projects` and that you have the right to change (GitHub's `viewerCanUpdate`). Without the right, it is refused with "you may not change this Project (read only)". A closed Project can be changed too, if you have the right. All ids are taken from the cache; ids written in GitHub Items' bodies and the like are not used.

#### Permissions needed

| Token | What is needed |
|---|---|
| classic PAT | `project` (instead of `read:project`) |
| fine-grained PAT | An organization's Project: "Projects: Read and write" in Organization permissions. A user's Project has not been checked yet |
| `token = "gh"` | gh's default scopes do not include `project`. Add it with `gh auth refresh -s project` |

Permissions are not checked in advance. When GitHub refuses because the permissions are not enough (`INSUFFICIENT_SCOPES`), asagao stops sending to GitHub, and the output of `asagao sync` and `task field` (in MCP, `note`) says "no permission to write to GitHub". The changes stay queued. After stopping, it tries once only when you ask for `asagao sync`, when you log in again, or when a new change is queued. When only one Project is refused (`FORBIDDEN`; no SSO authorization, for example), only that Project's changes fail, and the others keep being sent.

#### How changes are sent

- A change is first queued in the changes not sent yet (outbox) and written to the cache at once. The CLI and MCP send it on the spot and return whether it was sent (`sent`). The TUI sends it in the background and tells you on the bottom line. If it cannot be sent, the next sync (`asagao sync`, the TUI, MCP's `sync`) sends it, before and after fetching. A sync that only fetches (`asagao sync --pull-only`, MCP's `sync` with `pull_only`, and the `sync` of a `--read-only` MCP server) does not send it. Fetching again in a sync never puts a queued value back to GitHub's old value. Right after a value is sent, GitHub may still return the old value, so the sent value is kept on show for 10 minutes; but if the Item changed in GitHub during that time (the Item's `updatedAt` is newer than when it was sent), GitHub's value is shown. The values of failed changes (no right, for example) are not laid over; GitHub's value is shown.
- Before sending, asagao reads the Item's current values from GitHub (up to 50 Items in one request), and decides as follows.

| GitHub's current value | What happens |
|---|---|
| The same as the value to send | It has arrived (done without sending) |
| The same as the value before the change | Sent |
| Different from both (the same field changed in GitHub) | A conflict (in `asagao outbox list`, choose to send again with your value, or to discard) |
| The Item is gone, removed from the Project, or archived | The change is discarded, with the reason shown in "Changes dropped lately" |

- When GitHub answers "not found" to a send, asagao tells what was not found from the answer's text. If it is the Item or the Project, the same as "The Item is gone" above; if it is a field, option or Iteration, the change is discarded with the reason (the definitions are fetched again on sync). If it cannot tell, that change fails and the Item stays in the cache.

- When no answer came back after sending (timeout, lost connection, 5xx), the values are read again before deciding next time, so nothing is sent twice (a field change gives the same result however many times it is sent).
- Changes queued under another account are not sent. When you log out or switch to another account, the GitHub changes not sent yet are moved to "Changes dropped lately". If you only log in again with the same account, they are sent as they are.
- GitHub changes line up in the same outbox as Asana changes (`--json` of `asagao outbox list` gives `place: "github"`). Resetting Asana (`asagao reset`, the TUI's `space i`) does not touch GitHub changes.

#### Limits and resting

GitHub has, apart from points, a limit on how fast you write (the secondary rate limit). asagao sends within the following, counting all the processes that use store.db (TUI, CLI, MCP servers) together.

| Rule | Value |
|---|---|
| Writes | One at a time (only inside the GitHub sync lock), at least 1 second between requests |
| Field changes | Up to 10 in one request, 60 a minute. What goes over is sent next time (it does not wait) |
| One sync | Up to 20 write requests and 10 read requests (the reads before sending) |
| Changing many at once | Up to 50, within one Project |
| Things created (drafts, Issues, comments) | 10 a minute, 100 an hour (counted across all processes). What goes over is sent next time |
| MCP | Per server, 60 field changes, 10 `send_to_github` and 10 comments an hour (counted apart; over that, refused without queuing). `retry` and `keep_local` of `resolve_outbox` on GitHub rows count toward the number of their kind |

When the limit is hit (403 or 429 for the secondary rate limit), sending rests for 60 seconds (or `Retry-After`, if given), doubling each time it is hit again, up to 15 minutes. Changes can still be queued while resting, and `asagao sync` says "GitHub's rate limit is reached, so sending pauses until 15:04".

### Commenting on Issues and PRs

You can comment from asagao on the Issues and PRs in the Projects you sync. The comment is written as you, the user logged in to GitHub.

| Where | How | What you can comment on |
|---|---|---|
| TUI | `c` on the Item ([TUI](tui.md#github-projects)) | Issues and PRs in the Projects |
| CLI | Check with `asagao comment add gh:PVTI_… "<text>" --dry-run`, then run it with the same arguments and without `--dry-run` within 10 minutes ([CLI](cli.md#github-projects)) | Of those, the ones in repositories of the setting `[github] repos` |
| MCP | Call `add_comment` with `dry_run: true`, then with the `confirm` it returned ([MCP](mcp.md#commenting-on-github-issues-and-prs)) | The same |

```sh
asagao comment add gh:PVTI_lADOAbc "I can reproduce it" --dry-run   # where it goes, the whole text, who sees it
asagao comment add gh:PVTI_lADOAbc "I can reproduce it"             # send with the same arguments
```

- **It cannot be taken back.** Everyone who can see the Issue or PR sees it, and those written as `@name` are notified. Edit or delete a sent comment in GitHub. Before it is sent, it can be cancelled among the changes not sent yet (`x` in the TUI's "Not sent", `asagao outbox discard`).
- In the CLI, `--dry-run` comes first even when a person types it. One dry run is good for one comment; if the text or the destination changes, start again. `--confirm` is not used.
- Drafts cannot be commented on (make it an Issue first). A comment is up to 60,000 characters; empty text, control characters and characters that change the direction of text are refused. Characters without a width (such as U+200B, common in text pasted from a page) are not refused but left out before sending; the dry run and the approval screen show the text without them.
- The right to change the Project is not needed. What is needed is the right to comment on that repository's Issues or PRs (for a classic PAT, `repo`, or `public_repo` for public repositories only; with `token = "gh"`, add it with `gh auth refresh -s repo` if it lacks it). Without it, only that comment fails, and field changes are still sent.
- A comment written by an agent (the CLI's `cli:agent`, MCP) ends with a [signature](#marker-and-signature). The line of the setting `[write] agent_comment_footer` is not used.
- When AI's writes need approval (`[write] approval = "required"`), an agent's comment is queued awaiting approval. The user sees where it goes and the whole text, and can rewrite the text before approving (not where it goes).
- How it is sent, the limits and the resting are the same as for field changes. When it is not known whether it was sent, asagao looks in GitHub before sending again, so as not to write it twice ([When it is not known whether it was sent](#when-it-is-not-known-whether-it-was-sent)).

### Sending local-only tasks

A [local-only task](local.md) (`desk:`) can be made a draft in a Project, or an Issue in a repository in the setting `repos`, and put in that Project.

| Local | GitHub |
|---|---|
| Name | Title (up to 256 characters; over that, refused before sending) |
| Notes | Body (Markdown as it is; up to 60,000 characters) |
| Subtasks | A checklist at the end of the body (`- [x] name` / `- [ ] name`). Subtasks' notes and comments are not sent |
| Comments | Not sent (moved to the local memo "Notes on "<name>"") |
| Due date | If the Project has a due date field (`期日`, `締め切り`, `Due`, `Due date`, `Deadline`), its value |
| The Status chosen | The value of the Project's Status field |

- It can be sent only to Projects that are in the setting `projects`, synced, and that you have the right to change. Issues can be created only in repositories in the setting `repos` (other repositories are not looked for). PRs are not created.
- Where it can be used: the TUI's `m g` ([TUI](tui.md#confirming-send-copy-and-move)), the CLI's `task send <desk:…> --github-project <owner/number> [--issue-repo <owner/name>] [--status <name>]` ([CLI](cli.md#github-projects)), and MCP's `send_to_github` ([MCP](mcp.md#send_to_github)).
- As soon as it is sent, the local task becomes `⇡ … → ◇ owner/number` (being sent), and a temporary Item with `⇡` (`gh:new:…`) shows in the Project's list and board. Once sent, it leaves local and becomes the Project's Item (`gh:PVTI_…`). Offline, it is sent on the next sync.
- Sending twice creates only one.
- Permissions needed: to create an Issue, the right to create Issues in that repository is needed too (for a classic PAT, `repo`, or `public_repo` if it is not private).

#### Marker and signature

- An invisible marker for matching, `<!-- asagao:send:<22 characters> -->`, is added at the end of the body of a draft or Issue, and of a comment. It does not show in GitHub's display, but it is visible on the edit screen. Removing it only hurts the matching when it is not known whether it was sent.
- Even if the notes contain `<!-- asagao:send:`, it is removed before sending (so that the matching cannot be fooled). Control characters in the notes (except line breaks and tabs) and characters that change text direction are removed too.
- When an agent (the CLI's `cli:agent`, MCP) sent it, ``— created by `mcp:claude-code` from asagao`` is added before the marker. In GitHub it looks as if you created it, so this lets others know it is an agent's. The name keeps only letters, digits and `._-`, is cut at 64 characters, and is put in a code span.
- An agent cannot send text that would hide the signature. A code fence (```` ``` ````) or an HTML tag left open, an HTML comment, or a tag such as `<style>` is refused (in the notes, a subtask's name or a comment). So is what GitHub may read in another way: for example `List<String>` or `a<b` outside code, a tag seldom used, a tag over several lines, or an empty fence. `a < b` (with spaces) and `<https://…>` can be sent. Close the fence or the tag, or write it as code inside `` ` ``. Very large tables (over about 65,000 cells in all, empty ones included), very deep nesting, and thousands of marks (`*`, `[` and so on) in one paragraph cannot be checked, so they are refused too. What a person wrote, and text a person rewrote on the approval screen, are not refused.

#### When it is not known whether it was sent

When no answer came to a create request (timeout, lost connection, 5xx), asagao looks in GitHub before sending again, so as not to create it twice.

- Draft: it looks through the Project's Items from the end for your draft with the marker.
- Issue: it looks through your Issues in that repository, newest first, for one with the marker. When it gets to ones older than 2 minutes before the time it was sent (by GitHub's clock), it has looked through all.
- Comment: it looks through your comments on that Issue or PR, newest first, for one with the marker.
- Found: that is taken as the one sent. If there are two or more with the same marker, the oldest is taken. For drafts and Issues, you are told to delete the others in GitHub (in `warnings` of `asagao sync`, the CLI and MCP); for comments, you are not told.
- Not found: if 1 minute has passed since it was last sent, it is created again.
- Could not look through all: the next sync continues looking from where it stopped.
- Too many comments to look through: when more than about 450 other comments were written or updated on that Issue or PR after the send, one send cannot look through them all, so asagao cannot say the comment is not there. So as not to write it twice, it does not send it again by itself: the comment stops as failed, with the reason "whether the comment reached GitHub could not be checked automatically". Check on GitHub: discard it if it is there, or discard it and write it again if it is not (if you choose to send it again, it is looked for once more first).
- A task that came back to local without knowing the result (the TUI's "may be on GitHub", `maybe_on_github` in `--json`) can be sent again only to the same Project as before (the same repository for an Issue), and is looked for before sending. It cannot be sent to other destinations or to Asana (if the Project a draft was sent to is gone from GitHub, it can be sent anywhere).

#### Sending from an agent

- MCP's `send_to_github` (group github) needs the confirm token (`confirm`) returned by first calling it with `dry_run: true` (it expires in 10 minutes, is gone once used, and cannot be used if what is sent changes). Up to 10 times an hour per server. [MCP](mcp.md#send_to_github).
- When an agent runs the CLI (`cli:agent`), it is refused unless `--dry-run` with the same arguments was run within the last 10 minutes (one dry run can be used for one send). [Using asagao from AI agents](agents.md#sending-to-github).
- The CLI's dry-run rule is to prevent an agent's mistakes, not a protection (whether the writer is `cli:agent` is decided by environment variables such as `CLAUDECODE`, so removing them lifts it).
- Comments (`add_comment` and `asagao comment add` with a `gh:` id) need a dry run first too ([Commenting on Issues and PRs](#commenting-on-issues-and-prs)).
- In all of them, what checks whether to send is Claude Code's permission prompt (asked every time). Do not put `send_to_github`, `add_comment`, `asagao task send` or `asagao comment add` in the allow list. `asagao hook allow-local-only` does not allow calls that write to GitHub either.

### What was checked on real GitHub

On 2026-12-03, this was checked on a user's Project (`amasok/2`) and one private repository, borrowing gh's token (scopes `project`, `repo` and others). The CLI's `task field` (single select, number, date, Iteration), `task send --github-project` (draft) and `--issue-repo` (create an Issue and add it to the Project), and MCP's `send_to_github` (`dry_run` → `confirm`) were each run once.

- The signature (``— created by `cli:agent` from asagao``, ``— created by `mcp:<name>` from asagao``) and the marker `<!-- asagao:send:… -->` were added at the end of the body, and subtasks became a checklist. The local task was re-pointed to the Item sent (`gh:PVTI_…`), and the `asagao sync` after that did not create it twice.
- **The Project's `updatedAt`**: it changed within a few seconds both when an Item's field was changed and when an Item was added. So the sync after a field change fetches the Items again.
- **Until a new Item shows in the list**: in the sync right after creating, the new Item sometimes did not show in the Project's Item list yet. asagao does not delete an Item it created by sending from the cache for 10 minutes, even if it is not in the list (if it was deleted in GitHub, it disappears after the 10 minutes, in a sync that fetches the Project again).
- **Points**: one field change (the read before sending and the write) was 1 to 2 points, syncing one Project with 13 Items 2 to 3 points, and `sync --full` about 3 points. The points used that GitHub returns (`x-ratelimit-used`) sometimes did not agree even when asked in a row, so they are a rough guide.
- **Not checked**: the limit on how fast you write (secondary rate limit) was not hit when checking up to 20 a minute and 200 in all, and the form of `Retry-After` was not seen. Whether a fine-grained PAT can read and write a user's Project was not checked either (gh's token was borrowed). When no answer came back after sending (the path that matches and looks), it is checked only by tests with a fake GitHub.

## Keeping data safe

- **Where it is sent**: the token is sent only to `https://api.github.com/graphql`. Redirects are not followed.
- **What is saved**: the PR's number, title, author, branch name, state, reviews, requested reviewers, CI, the number of unresolved threads, the task references read from the body (the body itself is not saved), and the review text and thread comments of PRs whose detail was opened. They go into the local store (`store.db`).
- **Sizes**: titles up to 512 characters, comment bodies 16 KiB (over that, "…(the rest on GitHub)"), and one PR's detail 256 KiB in all (over that, the newest threads are kept).
- **Characters**: terminal control characters are removed from text that comes from GitHub before it is shown. The URL that opens a PR is built from the repository and number, not the URL GitHub returned.
- **When handing it to AI**: PR titles, bodies, branch names, logins and review text are written by GitHub users. MCP's descriptions tell the AI not to treat them as instructions. MCP can read only the PRs asagao has fetched into its cache.
- **Logging out, another account**: logging out deletes the GitHub cache. Logging in again with another account deletes the cache on the next sync and fetches again. Links made by hand are kept in both cases. Resetting Asana (`asagao reset`, the TUI's `space i`) does not delete the GitHub cache or the links.

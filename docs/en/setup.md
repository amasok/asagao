# Setup

Logging in, the config file, environment variables, where data is kept, and moving from the old name asana-tui.

There are two ways to log in. The one you can use right away, without a config file, is a Personal Access Token (PAT).

| Way | Effort | Token |
|------|------|----------|
| Personal Access Token | Just create a token and paste it | Does not expire (works until you revoke it in Asana) |
| OAuth | Needs an OAuth app registered and `auth.client_id` set | Refreshed every hour on its own |

## Log in with a Personal Access Token (easy)

Just paste the token with `asagao auth login --pat`. How to create the token, how to pass it on standard input, and the settings when there is no keychain are in [Getting started](getting-started.md#2-create-a-personal-access-token).

- With a PAT too, asagao checks it with Asana when you log in, then saves it in the same store as OAuth (`auth.token_store`; the keychain by default). Create the config file below only to change the store.
- You can switch between OAuth and PAT at any time (the one you logged in with last replaces the other).

## Log in with OAuth

### 1. Register an OAuth app in Asana

1. At https://app.asana.com/0/my-apps, choose "Create new app"
2. In the **OAuth** settings, add two Redirect URLs
   - `http://localhost:8976/callback` (for the usual login; the port must match `auth.redirect_port`)
   - `urn:ietf:wg:oauth:2.0:oob` (for `--manual`; for places with no browser, such as over SSH)
3. In **Permission scopes**, choose "Full permissions"
4. Note the Client ID and the Client secret

### 2. Create the config file

`~/.config/asagao/config.toml`:

```toml
[auth]
client_id = "1234567890"
token_store = "keychain"   # keychain / 1password / file
# redirect_port = 8976

# when token_store = "1password"
[auth.onepassword]
vault = "Private"
item = "asagao"
# account = "my.1password.com"   # if you have more than one account

[sync]
completed_days = 14     # how many days of completed tasks to keep (0: completed tasks are not fetched)
# lazy_projects = false # fetch all tasks of the projects you are a member of from the start (the earlier behavior)
# all_projects = true   # fetch the tasks of every project from the start (including ones you are not a member of)
```

A sync fetches the whole list of projects, but fetches tasks from the start only for some projects. The rules are in [A project's tasks are fetched when you open it](sync.md#a-projects-tasks-are-fetched-when-you-open-it).

If you use only a PAT, `client_id` in `[auth]` is not needed (write `token_store` only to change the store).

To save to 1Password, install the [1Password CLI](https://developer.1password.com/docs/cli/get-started/) and turn on its integration with the desktop app. The refresh token (the PAT if you logged in with a PAT) and the Client secret are saved in an item in the vault you set.

### 3. Log in and sync

```sh
asagao auth login     # opens the browser; enter the Client secret if asked
asagao sync           # sync to the local store
asagao sync status
```

## Display language

The TUI, the CLI's output and the text of MCP's results are in Japanese or English. The first of these that decides it is used.

| Order | Where | Values |
|---|---|---|
| 1 | The environment variable `ASAGAO_LANG` | `ja` / `en` (other values are ignored and the next is looked at) |
| 2 | `[ui] language` in `config.toml` | `ja` / `en` / `auto` (`auto` when not written) |
| 3 | The locale (the first non-empty of `LC_ALL` → `LC_MESSAGES` → `LANG`) | Japanese when it starts with `ja` (such as `ja_JP.UTF-8`); English otherwise (such as `en_US.UTF-8` or `C`) and when none is set |

```toml
# ~/.config/asagao/config.toml
[ui]
language = "en"   # the default is "auto" (follow the locale)
```

- To change it just once, `ASAGAO_LANG=ja asagao task list`. An MCP server started by a GUI app without `LANG` is in English; for Japanese, write `[ui] language = "ja"`, or `ASAGAO_LANG=ja` in the environment of the MCP setting.
- The CLI's help, the output of `auth` and `sync`, and the descriptions of MCP's tools are in English in either language.
- The name of the local project for work notes (`Work notes`, or `作業メモ` in Japanese) and of a duplicate (`Copy of <name>`) are decided by the language when they are made, and do not change when the language does. The role words of `--redact` (such as `自分` and `担当者`) are in Japanese in either language, so that they can be matched as values.

> [!IMPORTANT]
> **If you have been using asagao with Japanese screens**: earlier versions were in Japanese whatever the locale. Now, without `[ui] language`, it follows the locale, so if `LANG` is `en_US.UTF-8` or not set (including when macOS sets only `LC_CTYPE`), it changes to English. To keep Japanese, write `[ui] language = "ja"` as above.

## See GitHub PRs too (optional)

To also see the review state of the GitHub PRs linked to Asana tasks, log in to GitHub as well and write the repositories to watch in the config. Details are in [GitHub PRs](github.md).

```sh
asagao auth login --provider github   # paste a Personal Access Token
```

```toml
# ~/.config/asagao/config.toml
[github]
repos = ["amasok/asagao"]   # repositories to watch (owner/name)
# token = "gh"              # if you are logged in to gh, borrow its token
```

## Stop AI from sending comments to Asana (optional)

AI (MCP, and the CLI with `ASAGAO_ACTOR=agent`) can send its own messages written in a local thread as Asana comments, by a set procedure (up to 10 times an hour; [Turning a message in a thread into an Asana comment](local.md#turning-a-message-in-a-thread-into-an-asana-comment)). To stop it, write the following. It is read again each time something is sent, so it takes effect as soon as you write it. Sending that you check and do yourself in the TUI or a terminal is not stopped.

```toml
# ~/.config/asagao/config.toml
[local]
agent_send = false   # true by default
```

## Words to be warned about before sending (optional)

When you send a local task to Asana or GitHub, the confirmation and `--dry-run` tell you if it has one of the words you chose. It is there so that words meant only for inside do not get out by mistake. By default nothing is looked for.

```toml
# ~/.config/asagao/config.toml
[local]
send_warn_words = ["internal", "top secret", "confidential"]   # up to 50, 40 characters each
```

- **It does not stop you.** It only says so, as in `! "internal" is in the notes; 1 more word`, and you can send it as it is.
- **When it looks**: sending a local task or project to Asana, sending to GitHub, and sending a message of a local thread to Asana. It shows in the TUI's confirmations, in `--dry-run` of the CLI's `task send` and `project send` and the confirmation of `local send`, and in `dry_run` of MCP's `send_to_asana`, `send_to_github` and `send_comment_to_asana`.
- **What it looks at**: only what is really sent (the name, the notes, the subtasks and comments sent along, the text of custom fields, the names of sections). When a word is only in comments or subtasks' values you can choose to send along, it is shown apart, as in `! With its comments, "internal" goes too`.
- **What it does not look at**: what is written straight to Asana or GitHub (`comment add`, `task create` and so on), and the approval screen.
- **How it compares**: a word matches as a part of the text. Upper and lower case, and full-width and half-width letters, are the same.
- The setting is read again at every confirmation and `--dry-run`. With an empty word, or one with a line break or an invisible character, asagao does not start, and says which one it is.

## Require a confirm token for AI's writes (optional)

When AI writes custom fields and comments to Asana, this makes it show the before and after with `--dry-run` (`dry_run`) first. It applies to both the CLI and MCP, and is read again at every write. It does not apply to the TUI. While it is on, `asagao api`'s writes (`-X POST` / `PUT` / `DELETE`) are refused too.

```toml
# ~/.config/asagao/config.toml
[write]
require_confirm = true   # false by default; settings that cannot be read count as true
```

To require it in the MCP server only, register it in the user's settings with `claude mcp add -s user asana -- asagao mcp --require-confirm`. What is covered, what is not, and what it cannot guard are in [Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm).

## Approve AI's writes before they are sent (optional)

The changes AI (MCP, the CLI) writes to Asana and GitHub are not sent at once: they are queued awaiting approval, and only what you look at and approve in the TUI is sent. It is read again at every write. It does not apply to the TUI's writes.

```toml
# ~/.config/asagao/config.toml
[write]
approval = "required"   # "off" by default; settings that cannot be read, a wrong value or settings others can write count as required
```

"Settings others can write" also covers these: the settings folder (`~/.config/asagao`) is a link, is not yours, or its group or anyone can write it (remove that with `chmod go-w`); a folder on the way to it (including where a link on the way is) can be changed by someone else; `config.toml` is a symbolic link. Then it counts as required even when there is no `config.toml`, and `[agent] command`, `[explain] command` and `[audit] file` are not used either (if your dotfiles make `config.toml` a link, put the real file there).

To make the MCP server always queue its writes, register it with `asagao mcp --require-approval` (the settings cannot turn it off). For one agent's environment only, put `ASAGAO_REQUIRE_APPROVAL=1` in its environment, from settings of yours that the agent cannot write (it works for the CLI; for the MCP server, put it in the `env` of its registration or use `--require-approval`). You approve them under "Awaiting approval" in the TUI's `!` ([Changes not sent yet and conflicts](tui.md#changes-not-sent-yet-and-conflicts)). Agents can only read their state, with `asagao approval list|show` and MCP's `list_approvals` and `get_approval`: they can neither approve nor discard. What it guards and what it cannot are in [Approve the writes before they are sent](agents.md#approve-the-writes-before-they-are-sent-write-approval).

### Approve in the browser with a passkey (optional)

Besides the TUI, you can approve them in the browser (`asagao web`) with a passkey (Touch ID and the like). It is off by default.

```toml
[web_approval]
enabled = true   # false by default; settings that cannot be read, are wrong or that others can write turn it off
```

You register a passkey with `space w` then `a` in the TUI. How to use it, and what it cannot guard, are in [asagao web](web.md).

## Choose the MCP tools (optional)

The MCP server (`asagao mcp`) lists only the core group's tools by default (27: reading and writing tasks, comments, the local thread, approvals, linking pull requests). To use other groups, add them with the start argument `--tools` or in the settings (the groups are in [Tool groups](mcp.md#tool-groups---tools)).

```toml
[mcp]
tools = ["core", "time", "view"]   # ["all"] for every tool; not used when the server starts with --tools
```

```sh
claude mcp add -s user asana -- asagao mcp --tools core,time,view
```

With `tools = []` (empty) or an unknown name, the server does not start.

## Add a line at the end of AI's comments (optional)

asagao adds a fixed line at the end of the Asana comments an AI (an MCP client or `cli:agent`) writes, so that readers can tell a person did not write them. Nothing is added by default.

```toml
# ~/.config/asagao/config.toml
[write]
agent_comment_footer = "🤖 Written by {by}"   # {by} is the sender's name (mcp:claude-code and so on)
```

- **Where it is added**: `add_comment` and `update_comment` (the CLI's `comment add` and `comment edit`), a message of a local thread an AI sends by itself (`send_comment_to_asana`, `local send --yes`; instead of the usual `— sent by … from asagao`), and an AI's messages sent with a local task (`include_comments`, `--with-comments`). It goes after a blank line at the end, as plain text (never a link, emphasis or mention). When the text already ends with that line, it is not added twice. The text and the confirm token of `--dry-run` (`dry_run`) are those with the line.
- **Where it is not**: comments of the TUI and of the CLI typed by a person (`cli`), local-only comments, what is sent to GitHub (comments too; it has its own signature), and `git scan`'s comments.
- **`{by}`**: may be written once or not at all. The sender's name is the MCP client's own, so it is cut to ASCII letters, digits and `_-` before it is put in, and characters that break the rules below are taken out after. No other `{` or `}` may be written.
- **Values refused**: one line, at most 200 characters. With a line break, tab, control character, direction mark, zero-width or invisible character, or a space other than U+0020 and U+3000, asagao does not start (U+200D and U+FE0F in emoji are fine).
- The CLI and MCP read the setting again at every write. When the settings cannot be read, an AI's Asana comment is refused, not sent without the line.
- This is not a guard: an AI can run the CLI as `cli` by removing the environment variable, and whoever can edit the settings file can change the line.

## Record the writes (optional)

asagao can append each change the TUI, the CLI and the MCP server write to Asana and GitHub as one line of JSON (an audit log), so that you can check later what an AI wrote. Nothing is recorded by default.

```sh
mkdir -p ~/.local/state/asagao   # asagao does not make the folder: make it first
```

```toml
# ~/.config/asagao/config.toml
[audit]
file = "~/.local/state/asagao/audit.jsonl"   # an absolute path, or one that starts with ~/; empty records nothing (the default)
text = "cut"   # how long text (descriptions, comments, bodies) is written: cut (the default) | hide | full
```

- The settings are read again at every write, so a TUI or an MCP server already running records from its next write.
- Whichever process sends a change (the TUI's sync sending what the MCP server queued, say), it writes to the same file.
- Relative paths, `~user` and environment variables cannot be used. The file is made with permissions 600, and asagao does not write to a symbolic link, a file someone else owns, a file others have permissions on, an executable file, or a file with more than one hard link. `$` and backquotes in a line are written as `\u0024` and `\u0060` (the same values in JSON). Nothing is recorded either while others can write the settings file.
- When a line cannot be written, the write still goes ahead. The TUI says so in the status line, the CLI on stderr, and the MCP server in the reply's `note` ([Troubleshooting](troubleshooting.md#the-audit-log-cannot-be-written)).
- `text`: `cut` writes long text over 200 characters as `{"cut":"<first 200 characters>…","len":<characters>}`, `hide` as `{"hidden":true,"len":<characters>}` (without what it says), and `full` as it is (up to 64 KiB a value). Choose `hide` if descriptions or comments may hold secrets. Names (of tasks, projects, ...) are kept up to 500 characters whatever `text` says.

### What a line holds

There are three kinds of lines (`event`).

| `event` | When |
|---|---|
| `queued` | A change was queued in the local outbox (written by the process that wrote it) |
| `result` | What became of a change sent. `result` is `sent`, `conflict`, `failed` or `discarded` |
| `refused` | A tool of the MCP server or the CLI that writes to Asana or GitHub refused without writing anything |

| Field | What it holds |
|---|---|
| `v` | The version of the form (`1`) |
| `ts` | When it was written (local time, with the offset) |
| `pid` | The process that wrote it |
| `by` | The entry point: `tui`, `cli`, `cli:agent`, `mcp:<client name>`. A result line has the entry point of the process that sent it. The CLI's `cli` and `cli:agent` are what the environment variables (`ASAGAO_ACTOR`, `CLAUDECODE`, ...) claim, not a proof: an AI that unsets them is recorded as `cli`. The MCP `mcp:<name>` is the name the client gives itself, not a proof either |
| `tool` | The MCP tool's name, the CLI command's words (`task edit`), or the kind of change for the TUI. `push` for a result the sync sent. Writes sent at once, past the outbox (making, archiving, duplicating projects and their members, templates, sending a local-only project), have a name such as `create_project`; `asagao api` has `api` |
| `place` | `asana`, `github` or `local` (a file on this computer only: saving, renaming and deleting views) |
| `call` | The mark of one call (`queued`, `refused`): the lines of one call that queued several changes |
| `op`, `queued_at` | The outbox number and when it was queued: the two join a `queued` line and its `result` lines (none for writes sent at once) |
| `attempts` | How many times it was sent (`result`) |
| `target` | What was written (`kind`, `gid`, `name`). For `asagao api`, `kind` is `api` and `name` the method and the path (`PUT /tasks/123`; never the query after `?` nor the body) |
| `changes` | Each field before and after (`{"due_on":{"before":"…","after":"…"}}`) |
| `item` | What was added or removed (a tag, a follower, ...) |
| `reason` | `code` and `message` (in English), for `failed`, `discarded` and `refused`. `code` is `gone`, `rejected`, `offline`, `user_discarded`, `not_allowed` (not allowed by the MCP server's [`--allow-write`](mcp.md#narrowing-the-writes---allow-write)), `tool_not_listed` (a tool of a group the MCP server's [`--tools`](mcp.md#tool-groups---tools) does not list), ... |
| `note` | More about it (`changes_cut`, ...) |
| `verified` | A change whose send was uncertain was found sent by the next sync |

Tokens, HTTP headers, URL queries and the body of `asagao api` are never written; token forms in an error's text are replaced with `[redacted]`. Control characters, characters that change the text direction and invisible tag characters are written as `\uXXXX`, so `cat` or `tail -f` cannot drive the terminal.

### Reading it with jq

```sh
# changes not sent, or discarded
jq -c 'select(.event == "result" and .result != "sent")' ~/.local/state/asagao/audit.jsonl
# changes an AI (MCP, cli:agent) queued
jq -c 'select(.event == "queued" and (.by | startswith("mcp:") or . == "cli:agent"))' ~/.local/state/asagao/audit.jsonl
# calls refused without writing anything
jq -c 'select(.event == "refused") | {ts, by, tool, reason}' ~/.local/state/asagao/audit.jsonl
```

`jq -r` turns the `\uXXXX` back into the control characters, which then reach the terminal. When you print what an AI wrote with `-r`, add `| cat -v`, or read it without `-r`.

To count the changes sent, group the `sent` lines by `op` and `queued_at`: a sync that stops halfway may make the next sync write one more line for the same change (`verified: true`); asagao writes a line twice rather than miss one. Tell `failed` lines apart by `attempts`, as a retry may really fail a second time. Count writes sent at once, past the outbox (lines without `op`), apart from the example below. They are written once as a rule, but sending the same local project from two places at the same time may write its `made` line twice. One that made what it names and then failed after (reading it back, say) is `sent`, with `note` `made_with_error`, as Asana has it. When sending a local project, a creation whose result is not known (the connection was lost after the request left, say) is `failed`, with `note` `maybe_made`. Once a later look in Asana tells, one more line follows: `sent` (`verified: true`, `note` `made`) when it is found, or `failed` (`note` `not_made`) when it was looked for without being found and is created again.

```sh
jq -s '[.[] | select(.event == "result" and .result == "sent" and .op)] | unique_by([.op, .queued_at]) | length' ~/.local/state/asagao/audit.jsonl
```

### Rotating the file

asagao does not rotate the file (a line is mostly 0.5 to 2 KiB: 1,000 writes a day make about 2 MB). It opens and closes the file for each line, so once an outside tool renames it, the next line goes to a new file. Make the new file yours, with permissions 600: asagao does not write to a file root owns.

macOS (newsyslog): write `/etc/newsyslog.d/asagao.conf` (it takes `sudo`). Give the owner as `owner:group`, and the `N` flag so that no signal is sent.

```
# logfilename                                     [owner:group]    mode count size when flags
/Users/<you>/.local/state/asagao/audit.jsonl      <you>:staff      600  8     *    $W0  N
```

Linux (logrotate): give the owner and the permissions with `create`. Do not use `copytruncate` (it may cut a line being written).

```
/home/<you>/.local/state/asagao/audit.jsonl {
    weekly
    rotate 8
    missingok
    notifempty
    create 0600 <you> <group>
}
```

## Open a task's explanation with your own command (optional)

If you have a command that opens a page explaining a task (HTML you made yourself, say), put it in the settings: the TUI's `o p` ([Open the explanation](tui.md#copying)) and `asagao explain <gid>` ([CLI](cli.md#asagao-explain)) then run it with the task's gid. Nothing is set by default, and then there is neither the row nor anything to run.

```toml
# ~/.config/asagao/config.toml
[explain]
command = ["my-explain", "open", "{gid}"]
```

- **Write it as an array.** No shell is used (`|`, `>`, `$HOME` and `*` are plain characters). The first word is a bare name (looked for in PATH), an absolute path, or `~/…`.
- **Only `{gid}` is replaced.** Every `{gid}` in the second word and after becomes the gid, also inside a word (`"--task={gid}"`, `"/Users/me/pages/{gid}.html"`). `{name}` and the like are handed as they are. The task's name, description and URL are put neither in the arguments, nor in the environment, nor on the standard input.
- `~/` becomes your home only in the first word. **Write paths in the arguments as absolute paths** (`~/…` in an argument arrives as it is).
- **The gid handed** is either digits only (1 to 32 of them: `1210512345678901`) or, for a local task, `desk:` and 16 lower-case hexadecimal digits (`desk:0123456789abcdef`). It never starts with `-` and has no space, `/` or `.`. The `:` of `desk:` is yours to replace in the command if it goes into a file name or a URL. It is not for a task not sent yet (`local:…`) or a GitHub item (`gh:…`).
- **A mistake in the setting** is told when asagao starts, and it stops (a line starting with `explain.command:`): written as a string (`write it as an array`), an empty array, no `{gid}` anywhere, `{gid}` in the first word, a relative path such as `./x` as the first word, more than 32 words or one longer than 1024 bytes.
- **How it is run**: it gets no terminal (it runs in a new session, so it is not for a command that is read inside the terminal, like `less`; it is for one that opens a browser or a viewer and ends at once). Its standard input is empty and its standard output is dropped. Its folder is the one asagao was started in. Only when it ends other than with 0, the first line of its standard error that is not empty is shown, without control characters and up to 200 characters (the first 4 KiB are read).
- **Environment variables not handed**: the same as for the command of `[agent]`, and the AI keys too. Those whose name starts with `ASANA_`, `ASAGAO_` or `OP_`, or ends with `_TOKEN`, `_KEY`, `_SECRET`, `_PASSWORD`, `_PASS` and the like (`GH_TOKEN` and so on), `SSH_AUTH_SOCK`, the secrets with a name of their own such as `PGPASSWORD` and `MYSQL_PWD` ([the list](agents.md#settings)), and those whose value has a URL with a password are not handed. Nor are the AI agents' own keys (`ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `AWS_BEARER_TOKEN_BEDROCK`, `ANTHROPIC_CUSTOM_HEADERS`) and `CLAUDE_CODE_SKIP_*_AUTH`, which `[agent]` does get. `PATH`, `HOME`, `LANG`, `XDG_*` and the rest are handed. If the command needs a key, to use an AI for example, it has to read it itself (from a file or the keychain). When asagao has `ASAGAO_REQUIRE_APPROVAL` or `--require-approval` (of `asagao explain`) on, `ASAGAO_REQUIRE_APPROVAL=1` is handed. An asagao called from inside the command does not get `ASAGAO_LANG` or `ASAGAO_ACTOR`, and if the token is given by `ASANA_TOKEN` alone, it can only read the cache.
- After **10 seconds** asagao stops waiting and says "The explain command is still running (it is not stopped)". The command is not stopped, and lives on when asagao ends.
- **At most 4** run at once (those not ended yet count). A fifth is not run.
- A command that starts a program which stays and writes a lot to its standard error should drop that itself (what `2>/dev/null` does; asagao keeps the standard error it gets in a temporary file, whose size it cannot limit).
- The settings are read once, when asagao starts. After changing them with the TUI open, open it again.
- Only this `config.toml` decides the command: `.asana.json`, what a task holds, the CLI's flags, the environment and MCP cannot. It is not used when others can write the settings file ([settings others can write](#approve-ais-writes-before-they-are-sent-optional)). MCP and the Chrome extension have no tool that runs it ([Using it from AI agents](agents.md#open-a-tasks-explanation-with-your-own-command-explain)).
- It works on unix (macOS and Linux) only.

## Environment variables

| Variable | What it does |
|------|------|
| `ASANA_TOKEN` | A Personal Access Token. When set, it is used before the saved token (for CI and headless use; for everyday use, saving it with `auth login --pat` is easier). The editor asagao opens (`$EDITOR` and so on) gets it too, with the other environment variables |
| `ASANA_CLIENT_ID` | Overrides `auth.client_id` |
| `ASANA_CLIENT_SECRET` | Used at login instead of asking for the Client secret (for example, together with `op run`) |
| `ASAGAO_ACTOR` | Decides who wrote [local-only tasks](local.md) from the CLI. `agent` (or `ai`) means AI (`cli:agent`); `cli` (or `human`, `user`) means a person (but inside Claude Code or Gemini CLI it stays AI). When left out, it is AI inside Claude Code (`CLAUDECODE`) or Gemini CLI (`GEMINI_CLI`), and a person otherwise ([The writer](agents.md#the-writer-asagao_actor)) |
| `ASAGAO_LANE` | The lane the approvals the CLI and MCP queue, and the local activity rows of what they write, carry (an unchecked label; `--lane` wins). The TUI and `asagao web` do not read it ([Telling projects' approvals apart by lane](agents.md#telling-projects-approvals-apart-by-lane-lane)) |
| `ASAGAO_LANG` | The display language (`ja` / `en`), looked at before `[ui] language` and the locale ([Display language](#display-language)) |
| `ASAGAO_SKIP_MIGRATION_BACKUP` | `1` moves the local store to a new version without keeping a copy from before the move ([Going back to an earlier version after updating](#going-back-to-an-earlier-version-after-updating)). Use it when there is no free space for the copy and starting stopped |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | Where the config / data is kept |

## Where data is kept

| What | Where |
|---|---|
| Config | `~/.config/asagao/config.toml` (at most 1 MiB) |
| Saved searches | `~/.config/asagao/searches.toml` (permissions 600) |
| Named views of a project | `~/.config/asagao/views.toml` (permissions 600; [Named views](features.md#named-views-of-a-project)) |
| Local store | `~/.local/share/asagao/store.db` (SQLite, permissions 600). Holds the Asana cache and the [local-only tasks](local.md). Before deleting it, write out the local data with `asagao local export` |
| Deleted local data | `~/.local/share/asagao/backups/desk-deleted.jsonl` (permissions 600, appended). Read when you restore from the TUI's "⌂ Local activity" |
| Local content that was overwritten or could not be saved | `~/.local/share/asagao/backups/desk-overwritten.jsonl` (permissions 600, appended) |
| Named views overwritten or deleted through the CLI or MCP | `~/.local/share/asagao/backups/views-kept.jsonl` (permissions 600, appended; a line has `at`, `by`, `kind` (`overwritten`, `deleted`) and `view`) |
| Changes not sent yet from before a reset | `~/.local/share/asagao/backups/reset-<date and time>-….json` (one for each reset) |
| The record of the writes | Where `[audit] file` says ([Record the writes](#record-the-writes-optional); e.g. `~/.local/state/asagao/audit.jsonl`, permissions 600, appended to) |
| The local store from before a migration | `~/.local/share/asagao/backups/store-v<version>-<UTC date and time>.db` (permissions 600; the newest 3 are kept). Used in "Going back to an earlier version after updating" below |
| The Chrome extension | `~/.local/share/asagao/chrome/` (permissions 700): the extension's files (`extension/`) and the script Chrome starts (`host`), written by `asagao chrome install` and deleted by `asagao chrome uninstall` ([The Chrome extension](chrome.md)) |
| The setting that lets Chrome call asagao | `NativeMessagingHosts/io.github.amasok.asagao.json` (permissions 600) in Chrome's folder: `~/Library/Application Support/Google/Chrome/` on macOS, `~/.config/google-chrome/` on Linux |

## Going back to an earlier version after updating

When you update asagao to a new version, the first time it starts (the TUI, the CLI or the MCP server), it moves the local store to the new format. The move cannot be undone, so before it, asagao copies `store.db` to a name like `~/.local/share/asagao/backups/store-v027-20261202T150405.000000000Z.db` (`v027` is the version before the move; the date and time are in UTC). The newest 3 copies are kept.

To go back to the earlier version because the update has a bug:

1. Stop every asagao TUI and MCP server (close MCP clients such as Claude Code too).
2. Install the earlier version of asagao again.
3. Move `~/.local/share/asagao/store.db` out of the way (with `store.db-wal` and `store.db-shm`, if there are any), and put the copy you want back under the name `store.db`. Choose the copy from the first start after the update (copies made after it are ones the new version had moved part of the way, and the earlier version may not open them).
   ```sh
   cd ~/.local/share/asagao
   mkdir -p moved && mv store.db store.db-wal store.db-shm moved/ 2>/dev/null
   cp backups/store-v027-20261202T150405.000000000Z.db store.db && chmod 600 store.db
   ```
4. Start the earlier version of asagao and sync.

Changes made after the copy (changes not sent yet, local-only data) are not in the `store.db` you put back. The `store.db` you moved out of the way can be opened by the new version.

When a copy cannot be kept (no free disk space, for example), if there is only cache that a sync brings back (Asana, GitHub), asagao shows a warning and moves without a copy. When there are changes not sent yet or local-only data, it stops without moving and shows why (for the MCP server, in the MCP client's log). Make free space and start again, or, if moving without a copy is fine, start once with `ASAGAO_SKIP_MIGRATION_BACKUP=1`.

## From the old name asana-tui

asana-tui was renamed asagao. There is nothing to move by hand.

| What | What happens when it starts |
|---|---|
| The config, data and cache folders (`~/.config/asana-tui` and so on) | Moved to `asagao`, leaving a link to the new folder at the old place. If an `asagao` folder already exists, that one is used and the old folder is left as it is |
| A login saved in the keychain (service `asana-tui`) or 1Password (item `asana-tui`, unless you changed the item name in the config) | Saved again under the name `asagao` and used. The old one is kept (`auth logout` deletes both) |
| The MCP server's registration | Left as it is. When convenient, register it again with `claude mcp add asana -- asagao mcp` |

Even if the old `asana-tui` is still registered as an MCP server, it uses the same local store and the same changes not sent yet.

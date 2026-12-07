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

## Require a confirm token for AI's writes (optional)

When AI writes custom fields and comments to Asana, this makes it show the before and after with `--dry-run` (`dry_run`) first. It applies to both the CLI and MCP, and is read again at every write. It does not apply to the TUI. While it is on, `asagao api`'s writes (`-X POST` / `PUT` / `DELETE`) are refused too.

```toml
# ~/.config/asagao/config.toml
[write]
require_confirm = true   # false by default; settings that cannot be read count as true
```

To require it in the MCP server only, register it in the user's settings with `claude mcp add -s user asana -- asagao mcp --require-confirm`. What is covered, what is not, and what it cannot guard are in [Require the confirm token](agents.md#require-the-confirm-token-write-require_confirm).

## Environment variables

| Variable | What it does |
|------|------|
| `ASANA_TOKEN` | A Personal Access Token. When set, it is used before the saved token (for CI and headless use; for everyday use, saving it with `auth login --pat` is easier) |
| `ASANA_CLIENT_ID` | Overrides `auth.client_id` |
| `ASANA_CLIENT_SECRET` | Used at login instead of asking for the Client secret (for example, together with `op run`) |
| `ASAGAO_ACTOR` | Decides who wrote [local-only tasks](local.md) from the CLI. `agent` (or `ai`) means AI (`cli:agent`); `cli` (or `human`, `user`) means a person (but inside Claude Code or Gemini CLI it stays AI). When left out, it is AI inside Claude Code (`CLAUDECODE`) or Gemini CLI (`GEMINI_CLI`), and a person otherwise ([The writer](agents.md#the-writer-asagao_actor)) |
| `ASAGAO_SKIP_MIGRATION_BACKUP` | `1` moves the local store to a new version without keeping a copy from before the move ([Going back to an earlier version after updating](#going-back-to-an-earlier-version-after-updating)). Use it when there is no free space for the copy and starting stopped |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | Where the config / data is kept |

## Where data is kept

| What | Where |
|---|---|
| Config | `~/.config/asagao/config.toml` |
| Saved searches | `~/.config/asagao/searches.toml` (permissions 600) |
| Local store | `~/.local/share/asagao/store.db` (SQLite, permissions 600). Holds the Asana cache and the [local-only tasks](local.md). Before deleting it, write out the local data with `asagao local export` |
| Deleted local data | `~/.local/share/asagao/backups/desk-deleted.jsonl` (permissions 600, appended). Read when you restore from the TUI's "⌂ 手元の動き" (local activity) |
| Local content that was overwritten or could not be saved | `~/.local/share/asagao/backups/desk-overwritten.jsonl` (permissions 600, appended) |
| Changes not sent yet from before a reset | `~/.local/share/asagao/backups/reset-<date and time>-….json` (one for each reset) |
| The local store from before a migration | `~/.local/share/asagao/backups/store-v<version>-<UTC date and time>.db` (permissions 600; the newest 3 are kept). Used in "Going back to an earlier version after updating" below |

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

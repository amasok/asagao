# Getting started

One straight path from installing to the first sync, the TUI, and adding asagao to Claude Code. The side roads (OAuth, 1Password, the config file) are in [Setup](setup.md).

## 1. Install

For macOS and Linux (amd64 and arm64). Pick one:

```sh
brew install amasok/tap/asagao                          # Homebrew
go install github.com/amasok/asagao/cmd/asagao@latest   # Go 1.27.4 or later
```

For a release binary, pick the archive for your OS and CPU (`asagao_<version>_<os>_<arch>.tar.gz`) on the [Releases page](https://github.com/amasok/asagao/releases). The README has an example with `gh` and how to check the checksum ([Release binary](../../README.md#release-binary)).

Then check the version:

```sh
asagao --version
```

If macOS stops it ("cannot be opened because the developer cannot be verified"), remove the quarantine attribute (not needed when you installed with Homebrew: the cask removes it):

```sh
xattr -d com.apple.quarantine "$(command -v asagao)"
```

## 2. Create a Personal Access Token

1. Open https://app.asana.com/0/my-apps in a browser
2. Under "Personal access tokens", create a token with a name (`asagao`, for example)
3. Copy the token (you cannot see it again later)

The token does not expire; it works until you revoke it in Asana. To log in with OAuth instead (refreshed every hour), see [Log in with OAuth](setup.md#log-in-with-oauth).

## 3. Log in

```sh
asagao auth login --pat   # paste the token (it is not shown)
asagao auth status        # shows the account you are logged in as and where the token is saved
```

The CLI help and the output up to the first sync are in English (`Logged in as … (Personal Access Token, saved in keychain)`, for example). So is the MCP server's description.

You can also give the token on standard input. asagao does not take it as a command-line argument, so that it does not stay in your shell history.

```sh
pbpaste | asagao auth login --pat
op read "op://Private/Asana/token" | asagao auth login --pat
```

- At login, asagao asks Asana to check the token before saving it. By default it is saved in the keychain (the macOS keychain, or the Secret Service on Linux).
- Without `auth.client_id` in the settings, `auth login` logs in with a PAT even without `--pat`. You can switch between OAuth and a PAT at any time (the later login replaces the earlier one).

### When there is no keychain

On Linux without the Secret Service (servers, containers, WSL and so on), the token cannot be saved in a keychain. Create the config file `~/.config/asagao/config.toml` (`$XDG_CONFIG_HOME/asagao/config.toml` when `XDG_CONFIG_HOME` is set) with these lines, and log in again:

```toml
[auth]
token_store = "file"
```

The token is saved in `token.json` in the same folder, readable only by you (0600). To keep it in 1Password, see [Create the config file](setup.md#2-create-the-config-file). To move a saved token to another store, run `asagao auth migrate --to file`.

> [!NOTE]
> When the token was revoked or has expired, the TUI, the CLI and the MCP server say so and show `asagao auth login --pat`. Log in again with a new token and the changes not sent yet are sent as they are (the TUI and the MCP server do not need a restart).

> [!WARNING]
> If you log in with a different account than before, asagao stops syncing and tells you what to do, to protect the local data.

## 4. The first sync

```sh
asagao sync
```

The first sync fetches everything: the list of projects, and the tasks of My Tasks (assigned to you), the inbox and some projects (the tasks of other projects are fetched when you open them). It prints its progress to standard error. It takes from tens of seconds to a few minutes, depending on the number of tasks. At the end it prints a line like this:

```text
Synced (full): workspaces 1 / projects 8 (23 more listed only) / tasks fetched 412 / removed 0 / requests 57 (38.2s)
```

From the second time on, only the changes since the last sync are fetched (everything once every 24 hours). Which projects' tasks are fetched and when is in [Sync and offline](sync.md). The TUI syncs on its own when it starts, every 5 minutes, and when you press `r`. With the MCP server, the agent calls the `sync` tool.

## 5. Open the TUI

```sh
asagao
```

The first keys to press:

| Key | Does |
|---|---|
| `!` | What waits for you to decide or answer (waiting) |
| `a` / `s` / `x` | Add a task / change a field (due date, assignee and so on) / mark it done |
| `space` | The other actions; then `/` finds one by name |
| `?` | Help (the keys of this screen; `tab` for every key) |
| `q` | Quit |

Move with `j` / `k` (`↑` / `↓`) and open with `enter`. The TUI is in English or Japanese ([Display language](setup.md#display-language)); the keys are in [TUI](tui.md#keys).

## 6. Add asagao to Claude Code

```sh
claude mcp add asana -- asagao mcp               # read and write
claude mcp add asana -- asagao mcp --read-only   # read only
```

The tools, and how to allow them without being asked each time, are in [MCP server](mcp.md). `asagao agent-guide` prints the usage to paste into your repository's `CLAUDE.md` ([Using asagao from AI agents](agents.md#the-block-to-paste-into-claudemd)).

## 7. What to read next

- From AI agents: [MCP server](mcp.md), [Using asagao from AI agents](agents.md)
- When something goes wrong: [Troubleshooting](troubleshooting.md)
- By keyboard: [TUI](tui.md)
- From scripts: `asagao --help`, and [CLI](cli.md)

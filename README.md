# asagao

[![CI](https://github.com/amasok/asagao/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/amasok/asagao/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/amasok/asagao)](https://github.com/amasok/asagao/releases)
[![License](https://img.shields.io/github/license/amasok/asagao)](LICENSE)
[![Go](https://img.shields.io/github/go-mod/go-version/amasok/asagao)](go.mod)

> Asana in your terminal: a fast offline cache, with a TUI, a CLI and an MCP server for AI agents.

[日本語](README.ja.md)

![asagao's TUI: moving through My Tasks, opening a task, a project and its board, adding a task with an assignee, a due date and a tag, and the space menu](docs/images/en/demo.gif)

<sub>The projects, tasks and people in the recording are made up ([scripts/demodata](scripts/demodata/try.sh)).</sub>

> [!NOTE]
> The TUI, the CLI and the MCP server speak English or Japanese: they follow the locale (`LANG`; Japanese when it starts with `ja`), or `[ui] language` in the config file and `ASAGAO_LANG` ([Display language](docs/en/setup.md#display-language)). CLI help and the descriptions of the MCP server's tools are in English. The [user guides](docs/en/README.md) are in English too (getting started, the TUI, the CLI, setup, sync, local-only tasks, GitHub, other features, MCP, AI agents, troubleshooting).

## Features

- **Fast, and readable offline.** Asana is synced to a local SQLite cache; lists and searches are read from it.
- **Writable offline.** Completing, creating, commenting and other changes are queued and sent on the next sync. When Asana changed the same thing meanwhile, you are shown the conflict and choose. You can send just the urgent ones first.
- **Three ways in.** A keyboard-driven TUI (list, board, timeline and calendar), a CLI for scripts and `--json`, and an MCP server for Claude Code and other agents (see the table below).
- **Works with AI agents.** `.asana.json` ties a repository to a project; `--dry-run` shows what a change would do before it is made.
- **Local-only tasks.** An agent's working notes and drafts can live in a local project (`⌂`) that is never sent to Asana, so Asana stays tidy and nobody is notified. Send them to Asana when they are ready: you are told first if they have a word you chose to watch for. What an AI rewrote can be put back.
- **Append to custom fields, and confirm before writing** (#165). Add a PR URL to a text field without overwriting what others added, and see the before and after first.
- **Redact people's names** (#169). `--redact` (CLI) and `redact` (MCP) take people's names and gids out of the JSON before it is shared.
- **GitHub PRs and Projects next to the tasks**, with a warning when a task's PR field and its linked PRs disagree (#167). You can comment on a Project's issues and PRs too.
- **Ask an agent about a task** (#173) from the TUI (`@`), the CLI (`asagao task ask`) or MCP (the `ask_task` prompt).
- **Open a task's explanation with your own command** (#445): a command you put in `[explain]` is handed the gid and nothing else, from the TUI (`o p`) or the CLI (`asagao explain`) ([settings](docs/en/setup.md#open-a-tasks-explanation-with-your-own-command-optional)).
- **Beside Asana in Chrome** (#367). A side panel shows the local subtasks, conversation and PRs of the task that is open, and what waits for your reply or approval ([the Chrome extension](docs/en/chrome.md)).
- **Edit in your editor.** Task descriptions are written in Markdown in `$EDITOR` and converted to Asana's rich text. Images are shown in the terminal where it can.
- **English and Japanese.** The TUI, the CLI and MCP follow the locale (Japanese when `LANG` starts with `ja`, English otherwise), or `[ui] language` in the config file and `ASAGAO_LANG` ([Display language](docs/en/setup.md#display-language)). CLI help and the descriptions of MCP's tools are in English.

## Install

macOS and Linux, amd64 and arm64.

### Homebrew

```sh
brew install amasok/tap/asagao
```

The cask removes the quarantine attribute on install, so macOS does not stop the unsigned binary.

### Release binary

Pick the archive for your OS and architecture (`asagao_<version>_<os>_<arch>.tar.gz`) on the [Releases page](https://github.com/amasok/asagao/releases), or download the latest with `gh`:

```sh
gh release download --repo amasok/asagao --pattern '*_darwin_arm64.tar.gz' --pattern '*_checksums.txt'
grep darwin_arm64 asagao_*_checksums.txt | shasum -a 256 -c   # Linux: sha256sum -c
tar xzf asagao_*_darwin_arm64.tar.gz asagao
mv asagao ~/.local/bin/                                         # any folder on your PATH
```

For versions after v0.25.0, you can also check that the archive was built by this repository's CI (GitHub artifact attestations):

```sh
gh attestation verify asagao_*_darwin_arm64.tar.gz --repo amasok/asagao
# The archive Homebrew installs
brew update && brew fetch --cask amasok/tap/asagao
gh attestation verify "$(brew --cache --cask amasok/tap/asagao)" --repo amasok/asagao
```

On macOS, a binary downloaded with a browser is stopped the first time it runs ("cannot be opened because the developer cannot be verified"). Remove the quarantine attribute:

```sh
xattr -d com.apple.quarantine ~/.local/bin/asagao
```

### go install

```sh
go install github.com/amasok/asagao/cmd/asagao@latest
```

Requires Go 1.27.4 or later.

Check the installed version with `asagao --version`.

## Quick start (to the first sync)

1. Create a Personal Access Token at https://app.asana.com/0/my-apps ("Personal access tokens") and copy it.
2. Log in, sync, and open the TUI:

```sh
asagao auth login --pat   # paste the token (it is not shown)
asagao sync
asagao                    # the TUI; press space or ? for the keys, q to quit
```

The token is kept in the keychain. Where there is no keychain (Linux without Secret Service, for example), or for OAuth and 1Password, see [getting started](docs/en/getting-started.md).

## Three ways in

| | For | Start | Docs |
|---|---|---|---|
| TUI | Reading and changing tasks by keyboard | `asagao` | [docs/en/tui.md](docs/en/tui.md) |
| CLI | Scripts, `--json` | `asagao --help` | [docs/en/cli.md](docs/en/cli.md) |
| MCP | Claude Code and other agents | `claude mcp add asana -- asagao mcp` (`--read-only` to only read, `--pull-only` to write but send nothing, `--allow-write` to allow only some writes) | [docs/en/mcp.md](docs/en/mcp.md), [for AI agents](docs/en/agents.md) |

## Documentation

- In English: [docs/en/README.md](docs/en/README.md): getting started, the TUI, the CLI, setup, sync and offline, local-only tasks, GitHub PRs and Projects, other features, the MCP server, the Chrome extension, using asagao from AI agents, and troubleshooting.
- All of it, in Japanese: [docs/README.md](docs/README.md) (Japanese): each way in, sync and offline, local-only tasks, GitHub, and more.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Issues and pull requests in Japanese are welcome too.

## License

[MIT](LICENSE)

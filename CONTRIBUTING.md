# Contributing to asagao

Thank you for helping. Issues and pull requests are welcome in English or in Japanese (日本語での Issue・PR も歓迎します).

Before opening an issue, please read [docs/en/troubleshooting.md](docs/en/troubleshooting.md). Do not paste tokens, or the names and contents of your Asana tasks, into an issue: a short description of what you did is enough.

## Development

You need Go (the version in `go.mod`) and, to check the specs, Node.js 20.19 or later.

```sh
gofmt -l ./cmd ./internal        # must print nothing; run gofmt -w before committing
go build ./... && go vet ./...
go test -race ./internal/<pkg>/   # the packages you changed; CI runs them all
npm ci --ignore-scripts          # once: installs OpenSpec, used only in development
npm run -s spec:validate         # when you change openspec/
```

CI checks gofmt too, and fails when it prints a file.

- **Features are designed before they are built.** A change in how asagao is used starts as an OpenSpec change in `openspec/changes/<change>/` (proposal, design with screen mockups, tasks, specs), and is implemented once the design is agreed in the issue. Bug fixes can go straight to a pull request.
- **Never write to a real Asana from tests.** Tests use fake servers (`httptest`; for new tests, the fakes in `internal/testsupport`: `fakeasana`, `fakegithub`). Do not use your own token, keychain or `~/.config/asagao` in tests.
- **Do not open your real store with a development build.** A newer build moves the store's schema forward, and an older asagao can no longer open it. To try a build, point `XDG_DATA_HOME` and `XDG_CONFIG_HOME` at a temporary folder.
- **Screenshots and the README's GIF** are taken with `scripts/demodata/screenshot.sh`, on made-up data in a temporary folder (it does not use your data or token): the Japanese screens to `docs/images/`, the English ones (on English made-up data) to `docs/images/en/` (`screenshot.sh ja` or `screenshot.sh en` takes only one). The one of the Chrome extension (`chrome-panel.png`) is taken by hand, on made-up data too. `scripts/demodata/try.sh` opens the TUI on the same data.
- The documents and the code are checked against each other: `internal/cli/docs_test.go` checks that every `asagao …` command and flag in the README and docs exists, and `internal/mcpserver/docs_test.go` that the MCP pages list every tool and have the server's instructions as they are.

## Documentation

- **The Japanese pages are the originals.** `docs/*.md` and `README.ja.md` are written first. The English pages (`README.md` and `docs/en/`: README, getting-started, troubleshooting, tui, cli, mcp, agents, setup, sync, local, github, features) are their translations. When you change a Japanese page that has an English version, change the English one in the same commit. Pages without an English version are linked from the English ones with "(Japanese)".
- The CLI help (`--help`), the messages up to the first sync, and the MCP server's descriptions and instructions are in English. Other messages and the TUI are in Japanese for now; when an English page quotes one, it gives the meaning too.
- In CLI help, `Short` starts with a capital letter and has no final period (cobra's convention); `Long` is written in sentences.

### Terms

Use the same words as the MCP server's descriptions.

| English | Japanese | Notes |
|---|---|---|
| local-only (task, project) | ローカルだけ (のタスク) | Kept on this computer, never sent to Asana. gid `desk:…` |
| desk | — | Only when explaining `desk:` gids |
| changes not sent yet / outbox | 未送信の変更 | Writes waiting for the next sync. "outbox" in command names and JSON |
| conflict | 競合 | Asana changed the same thing while a change was waiting |
| sync | 同期 | |
| local store / cache | キャッシュ | The SQLite file asagao reads from |
| local thread | ローカルの会話 | Messages on an Asana task kept on this computer |
| working notes | 作業メモ | The local project "作業メモ" is quoted as it is, with "(work notes)" |
| confirm token | 確認札 | `confirm` of a dry run |
| send (to Asana / GitHub) | 上げる・送る | Turning a local-only task into an Asana task or a GitHub draft/issue |
| writer | 書き手 | `changed_by`: `tui`, `cli`, `cli:agent`, `mcp:<name>` |

## Pull requests

- Keep a pull request to one topic, and say in it which issue it closes (`Fixes #123`).
- Add a test for each fix that fails without the fix.
- Fill in the checklist in the pull request template.

## CI

CI runs on pull requests (ubuntu): `go vet`, `go test -race`, govulncheck, the spec validation and the script tests. It also runs for changes to `README.md`, `README.ja.md` and `docs/`, because the documents are checked against the code. Packages that did not change reuse their last passing result. It also runs on `main` after a merge (ubuntu; this fills the cache the next pull requests use), and once a week and by hand on ubuntu and macOS, where every test runs afresh.

## Releases

A `v*` tag builds the binaries with goreleaser (`.goreleaser.yaml`, run by `.github/workflows/release.yml`), publishes them on the Releases page, and updates the Homebrew cask in `amasok/homebrew-tap`. To try the build locally without publishing anything:

```sh
go run github.com/goreleaser/goreleaser/v2@v2.20.2 release --snapshot --clean
```

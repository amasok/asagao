# タスク

段階ごとに `go build ./... && go vet ./... && go test -race ./<変えたパッケージ>/...` が通る単位にする。文書を書き換える段階は並行させない。

## 1. デモのデータと GIF (design.md 7 章)

触るファイル: `scripts/demodata/main.go` (`main`・`seed`・`seedDesk` のあとに `seedArticle` を足す)、`scripts/demodata/env.sh` (新)、`scripts/demodata/screenshot.sh`、`scripts/demodata/try.sh` (新)、`scripts/demodata/demo.tape` (新)、`docs/images/demo.gif` (新)

- [ ] 1.1 `-article`: トップのタスクに架空の人の質問のコメント (`ReplaceStories` に足す)、手元の会話に送っていない発言「実装の担当に共有しました。」(`app.Desk.AddComment`、書き手は TUI)。outbox に積まない
- [ ] 1.2 一時フォルダを作る部分を `env.sh` に分け、`screenshot.sh` と `try.sh` (`-article` を渡せる。TUI を開くだけ) から使う
- [ ] 1.3 `demo.tape` で `docs/images/demo.gif` を作る (15〜25 秒、2MB 以内)。`screenshot.sh` が続けて動かし、大きさを表示する
- [ ] 1.4 確かめる: `go run ./scripts/demodata -article -db <一時>` のあと、一時フォルダの store で `asagao --offline` を開き、トップのタスクにコメントと会話 1 件が出る。本物の名前・会社名がデータにない

## 2. 文書の並べ替えと README (design.md 2・3・6 章)

触るファイル: `README.md` (英語に書き直す)、`README.ja.md` (新)、`docs/README.md` (新)、`docs/getting-started.md` (新)、`docs/troubleshooting.md` (新)、`docs/setup.md`・`docs/sync.md`・`docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/tui.md`・`docs/local.md`・`docs/github.md` (重なりの整理とリンク)、`docs/requirements.md` → `docs/design/requirements.md` (`git mv`)、`internal/cli/docs_test.go` (新)、`internal/mcpserver/docs_test.go` (パスと見出しの表で回す形に)、`.github/workflows/ci.yml` (`paths`)、`.goreleaser.yaml` (`archives.files` に `README.ja.md`・`LICENSE`)

- [ ] 2.1 `docs/README.md` の目次 (2 章の順)。`getting-started.md` と `troubleshooting.md` を書く
- [ ] 2.2 2.2 節の表のとおり重なりを家のページにまとめ、ほかはリンクにする。文書の中のリンクが切れていない (`grep` でアンカーを確かめる)
- [ ] 2.3 README.md (英語、3.1 のモック。バッジの行は段階 5) と README.ja.md。最近の機能 (#165・#169・#167・#173) を一覧に
- [ ] 2.4 `internal/cli/docs_test.go`: 文書の `asagao <コマンド> --<フラグ>` を `root.Find` とフラグで照合する。食い違いが見つかったら文書を直す
- [ ] 2.5 `internal/mcpserver/docs_test.go`: 文書のパスと見出しを表にし、表の道具の名前がサーバーにあることも確かめる
- [ ] 2.6 tui.md の「キー操作」と space メニューの表を `internal/tui` のキーの定義と手で照らし合わせ、食い違いを直す (直した箇所をコミットメッセージに書く)
- [ ] 2.7 CI の `paths` に `docs/**`・`README.md`・`README.ja.md`

## 3. CLI のヘルプと MCP のプロンプトを英語に (design.md 4 章)

触るファイル: `internal/cli/*.go` (テスト以外の全部の `Short`・`Long`・`Example`・フラグの説明。多いのは `write.go`・`task.go`・`desk.go`・`project.go`・`git.go`・`sections.go`・`goals.go`・`api.go`・`ghprojects.go`・`template.go`)、`internal/cli/root.go`・`auth.go`・`sync.go` (最初の同期までの出力)、`internal/cli/agentguide.go` と `docs/agents.md` のブロック、`internal/readmodel` の `ErrNotLoggedIn`、`internal/mcpserver/agent.go` (プロンプト)、`internal/mcpserver/server.go` (`instructions` の日本語の行) と `docs/mcp.md` の `## instructions`、`jsonschema` に日本語の残る `internal/mcpserver/*.go`、それぞれのテスト (`auth_pat_test.go`・`auth_github_test.go`・`auth_github_attack_test.go`・`sync_github_attack_test.go`・`pin_remote*_test.go`・`context_test.go`・`mcpserver/agent_test.go` など)

- [ ] 3.1 ヘルプを英語に (4.3 の書き方)。確かめる: `go run ./cmd/asagao <各コマンド> --help` に日本語が残らない (テストで、全部のコマンドの `Short`・`Long`・`Example`・フラグの説明に日本語の文字がないことを確かめる)
- [ ] 3.2 `auth`・`sync`・root の出力と `ErrNotLoggedIn` を英語に。テストを直す
- [ ] 3.3 MCP のプロンプト・引数の説明・instructions の日本語の行を英語に。docs/mcp.md の `## instructions` も同じに
- [ ] 3.4 `agent-guide` のブロックを英語に (docs/agents.md のブロックも)
- [ ] 3.5 docs/cli.md にヘルプが英語になったことを 1 行。getting-started.md の出力の例を英語の出力に合わせる

## 4. docs の英語版 (design.md 5 章。範囲はユーザーの決めた案)

触るファイル (案 B のとき): `docs/en/README.md`・`docs/en/getting-started.md`・`docs/en/troubleshooting.md`・`docs/en/mcp.md`・`docs/en/agents.md` (新)、`internal/mcpserver/docs_test.go`・`internal/cli/docs_test.go` (`docs/en/` を読む)、`README.md` のリンク、`CLAUDE.md` (守ることに 1 行)

- [ ] 4.1 英語版を書く。日本語だけのページへのリンクには `(Japanese)` を付ける
- [ ] 4.2 照合のテストが `docs/en/` も読む
- [ ] 4.3 確かめる: README.md → docs/en/getting-started.md だけを読んで、一時フォルダ (`XDG_*` を向けた) で `auth login --pat` の前まで英語だけでたどれる (トークンは使わない)

## 5. 公開の準備 (design.md 8 章)

触るファイル: `README.md`・`README.ja.md` (バッジ)、`CONTRIBUTING.md` (新)、`.github/ISSUE_TEMPLATE/bug_report.yml`・`feature_request.yml`・`config.yml` (新)、`.github/pull_request_template.md` (新)

- [ ] 5.1 バッジ 4 つ
- [ ] 5.2 CONTRIBUTING.md (用語の表を含む)
- [ ] 5.3 Issue・PR のテンプレート
- [ ] 5.4 確かめる: `go run github.com/goreleaser/goreleaser/v2@v2.20.2 check` が通る

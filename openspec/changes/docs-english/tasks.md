# タスク

段階ごとに `go build ./... && go vet ./... && go test -race ./<変えたパッケージ>/...` が通る単位にする。文書を書き換える段階は並行させない。段階ごとに main に取り込んでも、文書が事実と食い違わない (リンク切れ・まだない英語の案内を書かない) ようにする (design.md 3.1)。

## 1. デモのデータと GIF (design-demo.md)

触るファイル: `scripts/demodata/main.go` (`main` のフラグ、`seed` の `top` の期限、`seedOutbox` のコメント、`seedDesk` のあとに `seedArticle` を足す)、`scripts/demodata/main_test.go` (新)、`scripts/demodata/env.sh` (新)、`scripts/demodata/screenshot.sh`、`scripts/demodata/try.sh` (新)、`scripts/demodata/demo.tape` (新)、`docs/images/demo.gif` (新)

- [x] 1.1 `-article`: `top` の期限を今日にし、ほかの今日のタスクを明日以降へ (My Tasks の先頭が `top` になる)。`top` に架空の人の質問のコメント (`ReplaceStories`)、手元の会話に送っていない発言「実装の担当に共有しました。」(`app.Desk.AddComment`、書き手は TUI)。`-article` のときは `seedOutbox` の同じ文のコメントを積まない。`-article` なしは今と同じ
- [x] 1.2 テスト (`main_test.go`): 一時フォルダに `-article` で作った store で、My Tasks の先頭が `top`、`top` にコメントと手元の発言が 1 件ずつ、outbox に同じ文のコメントがない。`-article` なしでは今と同じ件数
- [x] 1.3 一時フォルダを作る部分を `env.sh` に分け、`screenshot.sh` と `try.sh` (`-article` を渡せる。TUI を開くだけ) から使う
- [x] 1.4 `demo.tape` で `docs/images/demo.gif` を作る (15〜25 秒、2MB 以内)。`screenshot.sh` が続けて動かし、大きさを表示する。データに本物の人・会社の名前がない

## 2. 文書の並べ替えと README (design.md 2・3・6 章)

触るファイル: `README.md` (英語に書き直す)、`README.ja.md` (新)、`docs/README.md` (新)、`docs/getting-started.md` (新)、`docs/troubleshooting.md` (新)、`docs/setup.md`・`docs/sync.md`・`docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/tui.md`・`docs/local.md`・`docs/github.md` (重なりの整理とリンク)、`docs/requirements.md` → `docs/design/requirements.md` (`git mv`)、`internal/cli/docs_test.go` (新)、`internal/mcpserver/docs_test.go` (パスと見出しの表で回す形に)、`.github/workflows/ci.yml` (`paths`)

- [x] 2.1 `docs/README.md` の目次 (2 章の順)。`getting-started.md` (キーチェーンが使えないときの設定、macOS の quarantine を含む) と `troubleshooting.md` を書く
- [x] 2.2 2.2 節の表のとおり重なりを家のページにまとめ、ほかはリンクにする。プログラムの文言が名指しする節 (`grep -rn 'docs/' internal --include='*.go'`) の見出しを残す。文書の中のリンクとアンカーが切れていない
- [x] 2.3 README.md (英語、3.1 のモック。バッジは段階 5、docs/en へのリンクは段階 4、「CLI のヘルプは英語」は段階 3 で足す。この段階では日本語のページに `(Japanese)` を付けてリンク) と README.ja.md。最近の機能 (#165・#169・#167・#173) を一覧に
- [x] 2.4 `internal/cli/docs_test.go`: design.md 6 章の 1〜5 (区切り、`Find` の後の子と残りの確かめ、`ValidateArgs`、フラグ、テストのテスト)。照合の部分は `checkDocs` に分ける。食い違いが見つかったら文書を直す
- [x] 2.5 `internal/mcpserver/docs_test.go`: 文書のパスと見出しを表にし、表の道具の名前がサーバーにあることも確かめる
- [x] 2.6 tui.md の「キー操作」と space メニューの表を `internal/tui` のキーの定義と手で照らし合わせ、食い違いを直す (直した箇所をコミットメッセージに書く)
- [x] 2.7 CI の `paths` に `docs/**`・`README.md`・`README.ja.md`

## 3a. CLI のヘルプを英語に (design.md 4 章)

触るファイル: `internal/cli/*.go` (テスト以外の全部の `Use`・`Short`・`Long`・`Example`・フラグの説明。多いのは `write.go`・`task.go`・`desk.go`・`project.go`・`git.go`・`sections.go`・`goals.go`・`api.go`・`ghprojects.go`・`template.go`)、`internal/cli/root.go` (ルートの説明と Docs の行)、`internal/cli/help_test.go` (新)

- [x] 3a.1 ヘルプを英語に (4.3 の書き方、4.2 の引用の決まり)
- [x] 3a.2 テスト: root から全部のコマンドをたどって `--help` を出し、日本語の文字がない
- [x] 3a.3 docs/cli.md にヘルプが英語になったことを 1 行

## 3b. 最初の同期までの出力・MCP・agent-guide を英語に (design.md 4 章)

触るファイル: `internal/cli/auth.go`・`sync.go`・`root.go` (出力)、`internal/sync/sync.go`・`lazy.go`・`inbox.go` (進み具合とエラー。`grep` で全部を拾う)、`internal/auth/tokensource.go`・`oauth.go`、`internal/readmodel` の `ErrNotLoggedIn`、`internal/cli/agentguide.go` と `docs/agents.md` のブロック、`internal/mcpserver/agent.go` (プロンプト)、`internal/mcpserver/server.go` (`instructions`) と `docs/mcp.md` の `## instructions`、`jsonschema` に日本語の残る `internal/mcpserver/*.go`、README.md・docs/getting-started.md の出力の例。テスト: `auth_pat_test.go`・`auth_github_test.go`・`auth_github_attack_test.go`・`sync_github_attack_test.go`・`pin_remote*_test.go`・`context_test.go`・`internal/auth/tokensource_test.go`・`internal/sync` の文言を見るテスト・`mcpserver/agent_test.go`・`mcpserver/templates_test.go` など (`grep` で拾う)

- [x] 3b.1 `auth`・`sync`・root の出力、`internal/sync` の進み具合とエラー、`internal/auth` の案内、`ErrNotLoggedIn` を英語に。テストを直す
- [x] 3b.2 テスト: `fakeasana` を相手に `auth login --pat` (標準入力) と `sync` を動かし、stdout と stderr に (Asana から来たデータを除いて) 日本語の文字がない
- [x] 3b.3 MCP のプロンプト・引数の説明・instructions の日本語の行を英語に (実際に出る値は引用)。docs/mcp.md の `## instructions` も同じに。テスト: 説明・instructions・プロンプトに、引用の表にあるもの以外の日本語の文字がない
- [x] 3b.4 `agent-guide` のブロックを英語に (docs/agents.md のブロックも)
- [x] 3b.5 README.md に「CLI help, the first-run messages and the MCP server are in English」の注意を足し、getting-started.md の出力の例を英語の出力に合わせる

## 4. docs の英語版 (design.md 5 章。範囲はユーザーの決めた案)

触るファイル (案 B のとき): `docs/en/README.md`・`docs/en/getting-started.md`・`docs/en/troubleshooting.md`・`docs/en/mcp.md`・`docs/en/agents.md` (新)、`internal/mcpserver/docs_test.go`・`internal/cli/docs_test.go` (`docs/en/` を読む)、`README.md`・`docs/README.md` のリンク (docs/en へ差し替え)、`CLAUDE.md` (守ることに 1 行)

- [x] 4.1 英語版を書く。日本語だけのページへのリンクには `(Japanese)` を付ける
- [x] 4.2 照合のテストが `docs/en/` も読む
- [x] 4.3 確かめる: README.md → docs/en/getting-started.md だけを読んで、一時フォルダ (`XDG_*` を向けた) で、`fakeasana` を相手にしたテスト (3b.2) と同じ手順を英語だけでたどれる (本物のトークンは使わない)

## 5. 公開の準備 (design.md 8 章)

触るファイル: `README.md`・`README.ja.md` (バッジ)、`CONTRIBUTING.md` (新)、`.github/ISSUE_TEMPLATE/bug_report.yml`・`feature_request.yml`・`config.yml` (新)、`.github/pull_request_template.md` (新)、`.goreleaser.yaml` (`archives.files` に `README.ja.md`・`LICENSE`)

- [ ] 5.1 バッジ 4 つ
- [ ] 5.2 CONTRIBUTING.md (用語の表、文書は日本語版が元で英語版も直す、を含む)
- [ ] 5.3 Issue・PR のテンプレート
- [ ] 5.4 goreleaser の `archives.files`。確かめる: `go run github.com/goreleaser/goreleaser/v2@v2.20.2 check` が通る

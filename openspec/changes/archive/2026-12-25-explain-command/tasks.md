# タスク

利用者の承認 (`APPROVED`) のあとに、段ごとに 1 人が実装する。マイグレーションは無い。本物の store・Asana は使わない (一時の `XDG_*`)。ブランチは `explain-command-1`・`explain-command-2`。design.md は、段に書いた章だけを読む。

## 1. 設定・動かす部品・CLI

- [x] 1.1 `internal/settings/settings.go`: `ExplainConfig{Command []string}` (`toml:"command"`)、`Config.Explain` (`toml:"explain"`)、`Config.ExplainRefused string` (`toml:"-"`)、`ExplainConfig.ExpandedCommand()` (`AgentConfig.ExpandedCommand` と同じ中身。共通の関数にまとめる)。design.md 3・8 章
- [x] 1.2 `internal/config`: `explain.go` (新規) に `validateExplain` (design.md 3 章の表)。先頭の語の検査は `agent.go` の `validateAgentCommand` から、文の前置きを引数にした関数に分けて両方から呼ぶ (`sbx` の検査は `[agent]` だけ)。`config.go` の `validate` から呼ぶ。`Load`: `validate` が誤りのとき `cfg.Explain.Command = nil`、`others` のとき `cfg.Explain.Command, cfg.ExplainRefused = nil, …`。`others` のときに空にするのは `len(cfg.Explain.Command) > 0` のときだけ。`parse` の末尾: `[explain] command` を書いてあれば `[]string{}` にする (`[agent]` と同じ。`[]` と書いていないのを見分ける)、値が文字列なら配列で書くようにという文。文は `text.go` (`tExplain…`)
- [x] 1.3 `internal/childenv/childenv.go`: `Narrow(environ []string) []string`。`internal/agentask/command_unix.go` の `dropEnv`・`hasURLPassword`・`agentKeys`・`secretSuffixes`・`secretNames` を移す。`agentask` の `env` は `childenv.Narrow` を呼んで `PWD`・`OLDPWD` だけを自分で扱う。`agentask` の `env_attack_test.go`・`env_url_attack_test.go` のうち `dropEnv`・`hasURLPassword` を直に呼ぶテストは、中身を変えずに `internal/childenv` に移す。`env(…)` を通すテストは残して、変えずに通す。design.md 6 章
- [x] 1.4 `internal/explain/` (新規): `explain.go` (`ValidGID`・`Args`・`Result`・`Patience = 10 * time.Second`・`MaxRunning = 4`・`ErrBadGID`・`ErrBusy`・1 行目を作る `firstLine`)、`run_unix.go` (`Runner`・`New`・`Name`・`Start`・`Run`。`Setsid`、`/dev/null`、標準エラーは名前を消した一時ファイル (先頭の 4 KiB は `Seek` でなく `ReadAt(…, 0)` で読む。子と読み書きの位置を共有するため)、`childenv.Narrow(childenv.Environ())`、`ASAGAO_REQUIRE_APPROVAL=1` の付け直し)、`run_other.go` (使えないと返す)、`text.go`、`testmain_test.go`。design.md 2・4・5 章
- [x] 1.5 `internal/archtest`: `rules_test.go` の層の表に `"internal/explain": layerAdapter` と `entryAdapters`、`texts_test.go` の 2 つの一覧、`checker_test.go` の見本の表 (要るなら)。`mcpserver`・`webui` が `internal/explain` を import しないテストを `deps_test.go` に 1 つ足す (`entryAdapters` は入り口すべてに効くため)。`chromehost` は、`chromehost_test.go` の `chromehostImports` が**許す一覧**なので、何も足さない (足さなければ、import した時点で落ちる)。`CLAUDE.md` と `docs/design/architecture.md` のパッケージの表に 1 行 (`internal/explain`、`internal/childenv` の説明)。**`CLAUDE.md` の 2 行はまだ** (実装担当は `CLAUDE.md` を書き換えないので、リーダーが入れる。`architecture.md` は済み)
- [x] 1.6 `internal/wire/agent.go` (か新規 `explain.go`): `Explainer(cfg settings.Config) (*explain.Runner, error)` (`ExplainRefused` があればその文のエラー、`Command` が空なら `nil, nil`)。`internal/cli/root.go` の `Wiring` に `Explainer` を足し、`cmd/asagao/main.go` の `Wiring` (`Asker: wire.Asker` の隣) と `internal/cli/wiring_test.go` にも入れる (main.go を忘れると、テストは通るのに本物で動かない)
- [x] 1.7 `internal/cli/explain.go` (新規): `explainCmd` (`Use: "explain <gid>"`、`cobra.ExactArgs(1)`、英語のヘルプ)。順に、`a.actor() == desk.ByCLIAgent` なら断る → 設定 (無い・断られた) → `Start` → `Done` と 10 秒と `cmd.Context()` のどれか早いもの。`root.go` の `AddCommand` に足す。文は `text_explain.go`。design.md 1.3 章
- [x] 1.8 `docs/cli.md` の「そのほか」の表に `explain <gid>` を 1 行、`docs/en/cli.md` も (文書と実装の照合のテストのため、この段で入れる。詳しい説明は 2.4)
- [x] 1.9 テスト: design.md 10 章の 1〜6・8。偽のコマンドは `t.TempDir()` に置いたスクリプトかテストのバイナリ自身。gid は数字のものを使う (`t1` のような偽物の gid は通らない)。固定の時間を待たない
- [x] 1.10 確かめ: `gofmt -l ./cmd ./internal`、`go build ./... && go vet ./...`、`go test -race ./internal/explain/ ./internal/wire/ ./internal/childenv/ ./internal/agentask/ ./internal/config/ ./internal/settings/ ./internal/archtest/`、`go test -race ./internal/cli/ -run 'Explain|Docs'`
- [x] 1.11 テストとレビュー (名前を付けないサブエージェント 2 つ。レビューにはセキュリティの観点: 引数の置き換え、環境変数、端末、標準エラーの文字、数の上限)

## 2. TUI・文書・カンプ

- [x] 2.1 `internal/tui/model.go` の `Deps`: `Explain ExplainDeps` (`Start func(gid string) (*explain.Run, error)`、`Name string`、`Refused bool`、時計の差し替え `After`)。`internal/cli/tui.go`: `tuiAgent` の隣に `tuiExplain` を作って渡す (`Start` が nil なら設定なし)
- [x] 2.2 `internal/tui/outwindow.go` の `outRows`: `g` の行のあとに `p` の行 (design.md 1.2 章の 2 つ目の表)。`actWindow` (`actwindow.go`) に `sub *readmodel.TaskSummary` を足し、`openOut` で詳細のサブタスクを覚える (`selectedSubtask`、`detailnav.go`。「⌂ ローカル」のタブは `m.anchorItem(…)` と `anchorSubtask`、`anchor.go`)。形の検査は `explain.ValidGID`。`windowTwice`・`o o` は変えない
- [x] 2.3 `internal/tui/explain.go` (新規): `startExplain(gid)` (下の行に `説明を開いています…`、`Start` の誤り)、`explainDoneMsg`・`explainSlowMsg` と `handle` (design.md 1.2 章の 1 つ目の表、8 章の待ち方)。待つ `tea.Cmd` は `m.background(...)` で包み、`closing_test.go` の `backgroundUses` に関数の名前と理由を足す (足さないとテストが落ちる)。文は `text_explain.go` (ja・en)。コマンドから来た 1 行は `explain` が `termsafe` 済みで返すが、下の行に出す前に `one()` を通す
- [x] 2.4 文書 (日本語と英語を同じコミットで):
  - `docs/tui.md`: 動詞の表の `o` の行に `o p`、「コピー」の節の窓の図の下に「`[explain]` があるとき `p 説明を開く`」の説明と下の行の文
  - `docs/setup.md`: 新しい節「タスクの説明を自分のコマンドで開く（任意）」(設定の例、置き換えは `{gid}` だけ、gid の形と `desk:` の `:`、検査の誤り、動かし方、渡さない環境変数、10 秒、同時 4 個、引数の `~/` は置き換えないので絶対パスで書く、長く残って多く書くプログラムは標準エラーを捨てる)。「他人が書ける設定」の段落に `[explain] command` を足す
  - `docs/cli.md`: `explain <gid>` の行を詳しくする (終了コード、エージェントからは断る)
  - `docs/agents.md`: 「境界の内側」の近くに、`[explain]` はエージェントから動かせず (自己申告で、守りではない)、MCP に道具が無いこと。`docs/mcp.md` の「`[agent]` のコマンドを動かす道具はありません」の行に `[explain]` を足す
  - `docs/features.md`・`README.ja.md` に機能の一覧があれば 1 行
  - `docs/en/` の同じ箇所と `README.md`
- [ ] 2.5 カンプ (artifact 569fb470、リーダー。実装とは別に入れる): 「外で開く・コピー」の窓に `p 説明を開く` の行がある画面、詳細のサブタスクでの `p サブタスクの説明を開く`、下の行の 3 つ (`説明を開いています…`・`説明を開けません: …`・`説明のコマンドがまだ動いています (止めません)`)。レビューで実装と照合する
- [x] 2.6 テスト: design.md 10 章の 7・9。`go test -race ./internal/tui/ -run 'Explain|OutWindow|OutRows'`、`go test -race ./internal/cli/ -run 'Explain|Docs|TUI'`
- [x] 2.7 確かめ: 一時の `XDG_*` と偽のコマンドで、TUI の `o p` (一覧・詳細・サブタスク・ローカルのタスク)、失敗の 1 行、10 秒の知らせ、設定なしで行が出ないこと
- [x] 2.8 テストとレビュー (レビューはカンプとの照合と、文書の英語版)
- [x] 2.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive explain-command -y`)。`openspec/specs/explain-command/spec.md` の `## Purpose` を書き、`npm run spec:index` の差分を含めて、実装とは別のコミットにする。コード・文書の中の `openspec/changes/explain-command` を archive のパスに直す

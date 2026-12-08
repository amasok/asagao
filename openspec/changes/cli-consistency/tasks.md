# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. CLI の別名と確認のフラグ

- [x] 1.1 cli: `task rm` (`taskops.go` `taskRemoveCmd`)・`project brief rm` (`brief.go` `projectBriefRmCmd`) に `Aliases: delete`、`comment delete` (`write.go` `commentCmd`)・`time delete` (`timetracking.go`) に `Aliases: rm` (design.md 2.1)。`writeCommand` が返す `*cobra.Command` の `Aliases` に足す
- [x] 1.2 cli: `--yes` のある 10 か所 (design.md 3.1) を `-y` 付きにする (`BoolVarP` / `BoolP`)。短いフラグがぶつからないことを確かめる
- [x] 1.3 cli (`reset.go` `resetCmd`): `--yes`・`-y` を足し、`--force` は同じ変数に入れる。`tResetUnsent` の「--force」を「--yes」に。ヘルプの文 (design.md 3.2)
- [x] 1.4 テスト (design.md 8 章の CLI 別名・`-y`・`reset`)

## 2. --json のときのエラー

- [x] 2.1 cli (`root.go` `Execute`): `run(w, args, stdout, stderr) int` に分ける。`--json` のとき (フラグの値か、`args` の `--` より前の真の `--json`)、標準エラーの最後の行に 1 行の `{"error", "hint"}` を `termsafe.JSON` を通して出し、終了コード 1 (design.md 4.1・4.2・4.4)
- [x] 2.2 cli: `hinted` のエラー。design.md 4.3 の表のとおり (知らないコマンドは `\n\n` で分ける、引数の数は分けない、フラグの誤りは JSON のときだけ hint、`--yes` の文は組に分ける。`tTagAsk` は数で変わる版)。テキストの出し方は今の文と同じにする
- [x] 2.3 テスト (design.md 8 章の `--json` のエラー)。今のエラー文のテストがそのまま通ること

## 3. MCP の削除の dry_run

- [x] 3.1 app: `Tags.PlanDelete`・`Sections.PlanDelete`・`TimeTracking.PlanDelete`・`Copies.PlanDetach` (design.md 5.2)。セクションは `sectionBackend.checkDelete` (Asana: `ofSection`・空・最後、手元: `Desk.ready`・`writableSection`・空・最後) を本番と dry_run の両方で使う。store: 空・最後を読む部分を `DeleteSectionLocal`・`DeskDeleteSection` から分ける、添付と `parent_gid` を読む関数を足す
- [x] 3.2 mcpserver (`sections.go`・`timetracking.go`・`attachments.go`・`io.go`): 4 つの入力に `dry_run`、返事の型 (`WriteOutput` を埋め込み、`dry_run` の bool と対象。`DeleteInput` は `DeleteAttachmentInput` に名前を変えてよい)、説明 (design.md 5.1・5.5)
- [x] 3.3 mcpserver (`audit.go`): `dryRunTools` に 4 つを足す (design.md 5.4)
- [x] 3.4 テスト (design.md 8 章の MCP)

## 4. 文書

- [ ] 4.1 docs/cli.md・docs/mcp.md・docs/agents.md と、それぞれの docs/en/ の版 (design.md 7 章)。`agent-guide` (`agentguide.go`) の 1 行。文書と実装の照合のテストを通す

# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. CLI の別名と確認のフラグ

- [ ] 1.1 cli: `task rm` (`taskops.go` `taskRemoveCmd`)・`project brief rm` (`brief.go` `projectBriefRmCmd`) に `Aliases: delete`、`comment delete` (`write.go` `commentCmd`)・`time delete` (`timetracking.go`) に `Aliases: rm` (design.md 2.1)。`writeCommand` が返す `*cobra.Command` の `Aliases` に足す
- [ ] 1.2 cli: `--yes` のある 10 か所 (design.md 3.1) を `-y` 付きにする (`BoolVarP` / `BoolP`)。短いフラグがぶつからないことを確かめる
- [ ] 1.3 cli (`reset.go` `resetCmd`): `--yes`・`-y` を足し、`--force` は同じ変数に入れる。`tResetUnsent` の「--force」を「--yes」に。ヘルプの文 (design.md 3.2)
- [ ] 1.4 テスト (design.md 8 章の CLI 別名・`-y`・`reset`)

## 2. --json のときのエラー

- [ ] 2.1 cli (`root.go` `Execute`): `--json` のとき (フラグの値か、`os.Args` の `--` より前の `--json`)、標準エラーに `{"error", "hint"}` を `writeSafeJSON` で出し、終了コード 1 (design.md 4.2・4.4)
- [ ] 2.2 cli: `hinted` のエラー。使い方の誤り (cobra の引数・フラグ・知らないコマンド。`SetFlagErrorFunc` と `Args` の誤りを包む) と、design.md 4.3 の `--yes` の文を「error と hint」の組に分ける。テキストの出し方は今の文と同じにする (`cliMessage` がつなぐ)
- [ ] 2.3 テスト (design.md 8 章の `--json` のエラー)。今のエラー文のテストがそのまま通ること

## 3. MCP の削除の dry_run

- [ ] 3.1 app: `Tags.PlanDelete`・`Sections.PlanDelete`・`TimeTracking.PlanDelete`・`Copies.PlanDetach` (design.md 5.2)。セクションの「空か・最後か」は store の `DeleteSectionLocal` から読む部分を分けて (手元のセクションは desk の削除と同じ条件)、本番と dry_run で同じものを使う
- [ ] 3.2 mcpserver (`sections.go`・`timetracking.go`・`attachments.go`・`io.go`): 4 つの入力に `dry_run`、返事の型 (`WriteOutput` を埋め込み、`dry_run` の bool と対象。`DeleteInput` は `DeleteAttachmentInput` に名前を変えてよい)、説明 (design.md 5.1・5.5)
- [ ] 3.3 mcpserver (`audit.go`): `dryRunTools` に 4 つを足す (design.md 5.4)
- [ ] 3.4 テスト (design.md 8 章の MCP)

## 4. 文書

- [ ] 4.1 docs/cli.md・docs/mcp.md・docs/agents.md と、それぞれの docs/en/ の版 (design.md 7 章)。`agent-guide` (`agentguide.go`) の 1 行。文書と実装の照合のテストを通す

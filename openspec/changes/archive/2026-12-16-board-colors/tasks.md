# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も `go test -race ./internal/tui/...` (段 1 は `./internal/store/...` も) と `go build ./... && go vet ./...` が通る単位にする。

## 1. タグの色を読み、カードを色分けする (design.md 2〜5 章・7〜8 章)

- [x] 1.1 readmodel (`internal/readmodel/tasks.go` `TaskSummary`): `TagColors []string \`json:"-"\``。store (`internal/store/read.go` のタグを読む SQL、434 行あたり): `COALESCE(g.color, '')` も読み、`Tags` と同じ順に積む。268 行の初期化で `TagColors` も空に
- [x] 1.2 tui (`internal/tui/styles.go`): `who`・`due`・`approval`・`milestone`・`approvalColor`・`chipGray`・`chipFg` (design.md 8 章)
- [x] 1.3 tui (`internal/tui/model.go` `Update`): `tea.ColorProfileMsg` で `m.noColor` を覚える
- [x] 1.4 tui (`internal/tui/boardcard.go`): `chipTextDark`・`tagChip`・`cardKind`・`kindBorder`・`(m *Model) dueStyle`。`cardTags` を札の並び (2 行・`+n`・`…`) に、`cardRowTags2`、削る順。`cardName` の `◆` を頭に、`cardRow` の色の区間 (design.md 4 章)。`cardBox` の色 (担当者・期日・承認の印・札・枠・選んだ枠)
- [x] 1.5 テスト: design.md 10 章の「文字の色」「札」「折り返し」「削る順」「種類」「色の無い端末」「store」「名前の色の区間」。今のカードのテストの期待と、`TaskSummary` を DeepEqual で比べる store・app のテストを直す (`go test -race ./internal/store/... ./internal/app/... ./internal/mcpserver/...`)
- [x] 1.6 docs: docs/tui.md・docs/en/tui.md のボードの節 (カードの絵・高さ 3〜8 行・色と札と枠の表・削る順)

## 2. 一覧の行とボードの 1 行の表示 (design.md 6 章)

- [x] 2.1 tui (`internal/tui/view.go` `taskLine`): 名前の頭に金の `◆ `、後ろの `◆` を外す、承認の印を紫、期日を `m.dueStyle`。選んでいる行も `◆` を頭に
- [x] 2.2 tui (`internal/tui/board.go` `cardLine`): 部分ごとに描く形に組み直し、2.1 と同じ色 (design.md 6 章)
- [x] 2.3 テスト: design.md 10 章の「一覧」。今のリストの行のテストの期待 (名前の後ろの `◆`、灰の期日) を直す
- [x] 2.4 docs: docs/tui.md・docs/en/tui.md の印の表 (`◆`・`[承認待ち]`)

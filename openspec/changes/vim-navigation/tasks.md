# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、`go test -race ./internal/tui/...` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. ページ移動をそろえる (design.md 2 章)

- [ ] 1.1 tui: 新しいファイル `pagekeys.go` に `pageDelta(key string, half, page int) (int, bool)` (design.md 2.2)
- [ ] 1.2 tui: `view.go` に `bodyHeight()` (`render` も使う)・`sidebarRows()`、`board.go` に `boardRows()`・`pickerRows()` を足し、`renderBoardColumns`・`renderPicker` もそれを使う。オーバーレイの見える行の数を返す関数 (`outboxHeight` に倣う、無いものは足す) (design.md 2.4)
- [ ] 1.3 tui: `model.go` `handleKey` の `ctxList` と `ctxSidebar`、`board.go` `handleBoardKey`・`handlePickerKey` で `pageDelta` を使う。`detailnav.go` `handleDetailKey` は `pageDelta` を使わず、`ctrl+f` / `ctrl+b` に viewport の `PageDown` / `PageUp` (design.md 2.3 の表)
- [ ] 1.4 tui: オーバーレイの `ctrl+d` / `ctrl+u` を `pageDelta` に置き換える: `anchor.go` `handleAnchorKey`・`approval.go` `handleApprovalKey` と `handleApprovalScreenKey`・`ask.go` `handleAskKey`・`goals.go` `handleGoalKey`・`project_overview.go` `handleOverviewKey`・`projects.go` `handleStatusKey`・`pulls.go` `handlePullReviewsKey`・`write.go` `handleOutboxKey`。`half` は今の量のまま、`page` は見える行の数、`space` は残す
- [ ] 1.5 tui: `keymap.go` の `menuNext` に `ctrl+f`、`menuPrev` に `ctrl+b`
- [ ] 1.6 テスト (design.md 8 章の `pageDelta`・リスト・詳細・ボードのページ・サイドバー・ピッカー・オーバーレイ・ヘルプ)

## 2. ボードの端の列・リストのグループ・ヘルプと文書 (design.md 3〜5 章)

- [ ] 2.1 tui: `board.go` `handleBoardKey` に `0` / `$` (design.md 3 章)
- [ ] 2.2 tui: `collapse.go` に `jumpGroup(dir int) tea.Cmd`、`model.go` `handleKey` の `ctxList` に `(` / `)` (design.md 4 章)
- [ ] 2.3 tui: `keymap.go` `navHelp` の行と、`text_keymap.go` の文言 (design.md 5.1)
- [ ] 2.4 docs: docs/tui.md と docs/en/tui.md (design.md 5.2)。文書と実装の照合のテスト (`docs_test.go`) を通す
- [ ] 2.5 テスト (design.md 8 章のボードの端の列・グループ・`navHelp`)

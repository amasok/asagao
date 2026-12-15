# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、`go test -race ./internal/tui/...` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. ボードの列幅 (design.md 2 章・4 章)

- [x] 1.1 tui (`internal/tui/board.go`): `minBoardColumn` を `boardColumnWidths`・`defaultBoardColumn` に置き換え、`(m *Model) boardColumnWidth() int` を足して `renderBoardColumns` で使う。`internal/tui/viewmode.go` の `boardState` に `colW int`
- [x] 1.2 tui (`internal/tui/board.go` `handleBoardKey`): `"{"`・`"}"` で段を 1 つ動かし `m.saveLayout()` を返す
- [x] 1.3 tui (`internal/tui/layout.go`): `layoutState.BoardColumn` (`board_column,omitempty`)、`applyLayout` (段に無い値は既定)、`saveLayout`
- [x] 1.4 tui (`internal/tui/keymap.go` `navHelp` の `ctxBoard`、`internal/tui/text_keymap.go`): `{ / }` と `tNavColumnWidth`
- [x] 1.5 テスト (design.md 8 章のボードと記憶)

## 2. 詳細ペインを隠す・文書 (design.md 3〜6 章)

- [ ] 2.1 tui (`internal/tui/model.go`): `Model.hideDetail bool`。`layout.go`: `layoutState.HideDetail` (`hide_detail,omitempty`)、`applyLayout`・`saveLayout`、`detailHidden()`・`fixDetailFocus()`、`layoutKey` に `"\\"` と、`detailHidden()` のときだけ `<` / `>` で `hideDetail` を外す。`fixDetailFocus` を `applyLayout` と `model.go` の `tea.WindowSizeMsg` からも呼ぶ (design.md 3.2)
- [ ] 2.2 tui (`internal/tui/view.go` `paneWidths`): `detailHidden()` のときの幅。`layoutDetail` は詳細の幅 0 で幅を変えない。`view.go` のヘッダー (`[ボード]` の隣) に `tHeadNoDetail` (`internal/tui/text_view.go`)
- [ ] 2.3 tui (`internal/tui/model.go` `handleKey` の `"tab", "shift+tab"`): `detailHidden()` のときは詳細を飛ばす。`internal/tui/subtasks.go` `expandOrOpen`: `detailHidden()` のときは `openDetail`
- [ ] 2.4 tui (`internal/tui/keymap.go` `actions`): `hide_detail` (`\`・`¥`) と `(m *Model) detailPaneToggleable() bool`、`deskActivityAction` に `hide_detail`、`runMenuKey` で `¥` を `\` として探す、`text_keymap.go` の `tActHideDetail`。`internal/tui/docs_test.go` `TestSpaceMenuInDocs` が文書の表を見るので、2.4 と 2.5 は同じコミットにする
- [ ] 2.5 docs: docs/tui.md と docs/en/tui.md (design.md 6 章、段 1 の `{` / `}` も)。`internal/tui/docs_test.go`・`internal/cli/docs_test.go` を通す。#244 も docs/tui.md のボードの表・`navHelp`・`handleBoardKey`・`renderBoardColumns`・`handleKey` を変えるので、取り込みの順番をリーダーに確かめる
- [ ] 2.6 テスト (design.md 8 章の詳細を隠す・隠しているあいだ・効かない場面・ヘルプ)

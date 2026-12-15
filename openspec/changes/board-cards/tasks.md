# タスク

設計のレビューと、利用者の確認の後に実装する。4 つの段 (1・2a・2b・3) に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、`go test -race ./internal/tui/...` (段 3 は `./internal/store/... ./internal/app/...` も) と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く (`internal/tui/text_*.go`)。

## 1. 列の幅を自動に (design.md 6 章)

- [x] 1.1 tui (`internal/tui/board.go`): `autoBoardColumn(w int) int` (= `max(24, w/4)`) を足し、`(m *Model) boardColumnWidth()` を `boardColumnWidth(w int)` に変える (段に無ければ自動)。`defaultBoardColumn` は消す。`renderBoardColumns` の `visible` の式で使う
- [x] 1.2 tui (`internal/tui/board.go` `stepBoardColumn`・`handleBoardKey` の `"{"`・`"}"`): 自動からは最も近い段 (同じ近さなら小さい方) から 1 段動かす。今の画面の幅は `m.boardWidth()` (`renderBody` がボードに渡す幅を返すよう `view.go` から分ける) で得る
- [x] 1.3 tui (`internal/tui/layout.go`): `savedBoardColumn` は段を選んでいなければ 0。`applyLayout` は今のまま (段に無い値は 0 = 自動)。`internal/tui/viewmode.go` `boardState.colW` の説明を「0 は自動」に
- [x] 1.4 テスト: design.md 10 章の「自動の幅」。`internal/tui/boardwidth_test.go`・`boardwidth_attack_test.go`・`model_test.go` (`TestBoardRightEdge`・`TestBoardLeftEdgeAndRows`) の既定 26 の前提を直す
- [x] 1.5 docs: docs/tui.md・docs/en/tui.md のボードの表の `{` / `}` の行 (「選ぶまでは画面に合わせて自動」)

## 2a. カードの描画と切り替え (既定は 1 行のまま。design.md 2〜5 章・8 章)

- [x] 2a.1 tui (新しい `internal/tui/boardcard.go`): `(m *Model) cardBox(t *readmodel.TaskSummary, iw, rows int, today string, selected bool) []string` と `(m *Model) cardHeight(t, cw, rows int) int`。行の組み立て (名前の折り返し `ansi.Wrap`、担当者と期日、タグ、フィールド)、すべての文字に `oneline.String`、削る順 (design.md 4 章)、罫線と色。フィールドの行は `(m *Model) cardFieldText(t) string` (この段では `fieldBadges` と同じもの)。GitHub の Item は `internal/tui/ghprojects.go` に `githubCardTitle` (番号と題だけ) と `githubCardAssignees` を足し、`githubCardName` は 1 行の表示に残す
- [x] 2a.2 tui (`internal/tui/board.go` `renderBoardColumns`): `cw` と `rows` で 1 行かカードかを決め (design.md 4 章)、カードなら要る分だけ高さを数えて `offset` を決め (3 章)、題名に `↑n`・`↓n`。`boardColumnRows`・`boardRows` を、カード表示では「全部描けるカードの数」を返すように分ける (`m.boardWidth()` を使う)
- [x] 2a.3 tui (`internal/tui/viewmode.go` `boardState`): `lines bool`。`internal/tui/layout.go`: `layoutState.BoardLines` (`board_lines,omitempty`)、`applyLayout`・`saveLayout`。**この段では読み込んだ値が無いときも 1 行の表示** (`applyLayout` の前と、`BoardLines` の無い JSON は `lines = true` として扱う一時の分岐を置き、2b で外す)。今のテストはそのまま通る
- [x] 2a.4 tui (`internal/tui/keymap.go` `actions`): `board_cards` (`'`、`ctxBoard`) と `(m *Model) toggleBoardCards() tea.Cmd` (状況の行と `saveLayout`)。`navHelp` の `ctxBoard` に `'`。`internal/tui/text_keymap.go` に `tActBoardCards`・`tNavBoardCards`・状況の行の文言。`internal/tui/docs_test.go` `TestSpaceMenuCheckCatches` の作り物のキー `'` を使わない文字に替える
- [x] 2a.5 docs: docs/tui.md・docs/en/tui.md のボードの表に `'` (space メニューの表の照合 `TestSpaceMenuInDocs` のため、2a.4 と同じコミット)
- [x] 2a.6 テスト: design.md 10 章の「カードの形」「選んでいるカード」「スクロール」「崩れ方」「切り替え」 (テストの中で `'` を押すか `m.board.lines = false` を置いてカードにする)

## 2b. カードを既定に (design.md 8 章・9 章・10 章)

- [x] 2b.1 tui (`internal/tui/layout.go`): 2a.3 の一時の分岐を外し、既定をカード表示に (2a では `BoardLines` を `*bool` にして false も書き、`model.go` の `New` で `board.lines = true` を置いた。`bool` (`omitempty`) に戻し、`New` の初期値・`applyLayout` の分岐・`boardState.linesChosen` (選んだときだけ書く印) を外す)
- [x] 2b.2 テスト: `go test ./internal/tui/` が落とすボードのテスト (design.md 10 章の「今のテストの前提」) を直す。カードと関係ないものは `m.board.lines = true` を置き、関係するものは期待をカードに。何も覚えていない起動でカードになるテストを足す
- [x] 2b.3 docs: docs/tui.md・docs/en/tui.md のボードの節 (カードの形・崩れ方・既定がカードで `'` で 1 行に戻せること)

## 3. カードに出すフィールドを選ぶ (design-fields.md)

- [ ] 3.1 store (`internal/store/sync_state.go`): `keyCardFields = "ui:card_fields:"`、`CardFields`・`SetCardFields`・`ClearCardFields`。`internal/store/write.go` `projectKeys` に `{keyCardFields, "{gid} GLOB '[0-9]*'"}`。`internal/store/field_ops.go` `ProjectCustomFields` に `Important` (`importantFields`) を埋める。app (`internal/app/usecases.go` `ViewStateStore`) に 3 つを足す
- [ ] 3.2 app (新しい `internal/app/cardfields_query.go`): `Query().CardFieldChoices(ctx, project)` と `readmodel.CardFieldChoice`・状態 (Asana・GitHub (`DueField` を除く)・手元・読めない・取ってきていない。design-fields.md 7.2)
- [ ] 3.3 tui (新しい `internal/tui/cardfields.go`): `parseCardFields` (8 KB・30 個・id の長さと形)・書く形、`Model` に今のプロジェクトの `cardFields` (`nil` = 選んでいない)・`cardFieldsGen` (切り替えたときと書き込みが終わったときに増やす)・書き込みを 1 本ずつ流す `cardFieldsSaving`・`cardFieldsQueued`。`internal/tui/model.go` のタスクの読み込み (`resolveGrouping` の隣) で読み、`tasksLoadedMsg.cardFields`・`cardFieldsGen` で渡し、`onTasksLoaded` で番号が違えば手元の値を残す
- [ ] 3.4 tui (`internal/tui/boardcard.go` `cardFieldText`): 選んだときは選んだフィールドを型を問わず (`[値]` / `名前:値`)、GitHub の Item は `t.GitHub.Fields` の `FieldID` で。`internal/tui/board.go` `cardLine` の `fieldBadges(t)` を `m.cardFieldText(t)` に、GitHub の Item は `githubCardName` の後ろに付ける
- [ ] 3.5 tui (`internal/tui/cardfields.go`): 一覧 `pickCardFields` (`internal/tui/board.go` の `pickerKind` に足す)。`openCardFields`、`cardFieldsMsg` (別のプロジェクトのは捨てる)、切り替え・「重要なフィールドに戻す」・「列の幅を自動に戻す」(`m.board.colW = 0` と `saveLayout`)。一覧を開いたまま描き直す (`refreshTagPicker` と同じ形)
- [ ] 3.6 tui (`internal/tui/keymap.go`): `card_fields` (`"`、`ctxBoard`)、`navHelp` の `ctxBoard` に `"`、`text_keymap.go` と一覧の文言
- [ ] 3.7 docs: docs/tui.md・docs/en/tui.md の「カードに出すフィールド」と `"` (3.6 と同じコミット)
- [ ] 3.8 テスト: design-fields.md 7.4

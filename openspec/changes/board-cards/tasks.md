# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、`go test -race ./internal/tui/...` (段 3 は `./internal/store/... ./internal/app/...` も) と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く (`internal/tui/text_*.go`)。

## 1. 列の幅を自動に (design.md 6 章)

- [ ] 1.1 tui (`internal/tui/board.go`): `autoBoardColumn(w int) int` (= `max(24, w/4)`) を足し、`(m *Model) boardColumnWidth()` を `boardColumnWidth(w int)` に変える (段に無ければ自動)。`defaultBoardColumn` は消す。`renderBoardColumns` の `visible` の式で使う
- [ ] 1.2 tui (`internal/tui/board.go` `stepBoardColumn`・`handleBoardKey` の `"{"`・`"}"`): 自動からは最も近い段 (同じ近さなら小さい方) から 1 段動かす。今の画面の幅は `m.boardWidth()` (`renderBody` がボードに渡す幅を返すよう `view.go` から分ける) で得る
- [ ] 1.3 tui (`internal/tui/layout.go`): `savedBoardColumn` は段を選んでいなければ 0。`applyLayout` は今のまま (段に無い値は 0 = 自動)。`internal/tui/viewmode.go` `boardState.colW` の説明を「0 は自動」に
- [ ] 1.4 テスト: design.md 10 章の「自動の幅」。`internal/tui/boardwidth_test.go`・`boardwidth_attack_test.go`・`model_test.go` (`TestBoardRightEdge`・`TestBoardLeftEdgeAndRows`) の既定 26 の前提を直す
- [ ] 1.5 docs: docs/tui.md・docs/en/tui.md のボードの表の `{` / `}` の行 (「選ぶまでは画面に合わせて自動」)

## 2. カード表示と切り替え (design.md 2〜5 章・8 章・9 章)

- [ ] 2.1 tui (新しい `internal/tui/boardcard.go`): `(m *Model) cardBox(t *readmodel.TaskSummary, iw, rows int, today string, selected bool) []string` と `(m *Model) cardHeight(t, cw, rows int) int`。行の組み立て (名前の折り返し `ansi.Wrap`、担当者と期日、タグ、フィールド)、削る順 (design.md 4 章)、罫線と色。フィールドの行はこの段では `fieldBadges` と同じもの (重要な単一・複数選択) を出す関数 `(m *Model) cardFieldText(t) string` にしておく。GitHub の Item は `internal/tui/ghprojects.go` に `githubCardTitle` (番号と題だけ) と `githubCardAssignees` を足し、`githubCardName` は 1 行の表示に残す
- [ ] 2.2 tui (`internal/tui/board.go` `renderBoardColumns`): `cw` と `rows` で 1 行かカードかを決め (design.md 4 章)、カードなら列ごとに高さを数えて `offset` を決め (3 章)、題名に `↑n`・`↓n`。`boardColumnRows`・`boardRows` を、カード表示では「全部描けるカードの数」を返すように分ける
- [ ] 2.3 tui (`internal/tui/viewmode.go` `boardState`): `lines bool`。`internal/tui/layout.go`: `layoutState.BoardLines` (`board_lines,omitempty`)、`applyLayout`・`saveLayout`
- [ ] 2.4 tui (`internal/tui/keymap.go` `actions`): `board_cards` (`'`、`ctxBoard`) と `(m *Model) toggleBoardCards() tea.Cmd` (状況の行と `saveLayout`)。`navHelp` の `ctxBoard` に `'`。`internal/tui/text_keymap.go` に `tActBoardCards`・`tNavBoardCards`・状況の行の文言
- [ ] 2.5 docs: docs/tui.md・docs/en/tui.md のボードの節 (カードの形・崩れ方・`'`)。`internal/tui/docs_test.go` `TestSpaceMenuInDocs` が見るので 2.4 と同じコミットにする
- [ ] 2.6 テスト: design.md 10 章の「カードの形」「選んでいるカード」「スクロール」「崩れ方」「切り替え」。今のボードのテストの 1 行の前提を直す (`boardHarness` で `m.board.lines` を置くか、期待をカードに)

## 3. カードに出すフィールドを選ぶ (design.md 7 章)

- [ ] 3.1 store (`internal/store/sync_state.go`): `keyCardFields = "ui:card_fields:"`、`CardFields`・`SetCardFields`・`ClearCardFields`。`internal/store/write.go` `projectKeys` に `{keyCardFields, "{gid} GLOB '[0-9]*'"}`。app (`internal/app/usecases.go` `ViewStateStore`) に同じ 3 つ
- [ ] 3.2 tui (新しい `internal/tui/cardfields.go`): 値の JSON を解く・書く (30 個まで、空・重なりを捨てる)、`Model` に今のプロジェクトの `cardFields` (`nil` = 選んでいない)。`internal/tui/model.go` のタスクの読み込み (`resolveGrouping` の隣) で読み、`tasksLoadedMsg.cardFields` で渡して `onTasksLoaded` で入れる
- [ ] 3.3 tui (`internal/tui/boardcard.go` `cardFieldText`): 選んだときは選んだフィールドを型を問わず (`[値]` / `名前:値`)、GitHub の Item は `t.GitHub.Fields` の `FieldID` で。`internal/tui/board.go` `cardLine` の `fieldBadges(t)` を `m.cardFieldText(t)` に
- [ ] 3.4 tui (`internal/tui/cardfields.go`): 一覧 `pickCardFields` (`internal/tui/board.go` の `pickerKind` に足す)。`openCardFields` (Asana: `Query().ProjectCustomFields`、GitHub: `Query().GitHubProject` の `GitHub.Fields` から期日のフィールドを除く、手元: 無し)、`cardFieldsMsg` (別のプロジェクトのは捨てる)、切り替え・「重要なフィールドに戻す」・「列の幅を自動に戻す」(`m.board.colW = 0` と `saveLayout`)。一覧を開いたまま描き直す (タグの一覧 `refreshTagPicker` と同じ形)
- [ ] 3.5 tui (`internal/tui/keymap.go`): `card_fields` (`"`、`ctxBoard`)、`navHelp` の `ctxBoard` に `"`、`text_keymap.go` と一覧の文言
- [ ] 3.6 docs: docs/tui.md・docs/en/tui.md の「カードに出すフィールド」と `"` (3.5 と同じコミット)
- [ ] 3.7 テスト: design.md 10 章の「フィールド」「1 行の表示の印」「store」「ヘルプ」

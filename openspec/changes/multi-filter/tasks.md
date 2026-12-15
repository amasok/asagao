# タスク

設計のレビューと、利用者の確認の後に実装する。#237 (`fix-237`) が main に入ってから始める。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 型と共通の層 (readmodel・store・app)

入り口は、この段では単数の入力を 1 つの値の並びに入れるだけ (使い勝手は変えない)。

- [x] 1.1 readmodel (`filter.go` `FilterSpec`): `Assignees`・`Tags`・`Fields`・`TagMatch` に替え、`Normalize()` を足す。`ErrAssigneeAnyMixed`・`ErrTooManyValues`・`ErrValueTooLong`・`MaxFilterValues = 20` (design.md 1・2・8 章)
- [x] 1.2 readmodel (`tasks.go` `TaskFilter`): `AssigneeGIDs`・`Tags`・`TagsAll`・`Fields []FieldMatch` に替える (design.md 8 章)
- [x] 1.3 store (`filter.go` `BuildFilter`): `Normalize` → 形の検査 → 名前の検査の順 (design.md 2 章)。#237 の `checkFilterTag`・`checkFilterField`・`ErrFieldNameEmpty` を 1 つずつ、担当者は 1 人ずつ `ResolveUser`、`any` の混在・20 個・`tag_match` (design.md 1・2 章)
- [x] 1.4 store (`read.go` `ListTasks`、`customfields.go` `fieldCondition`): 担当者の `IN`、タグの OR/AND、`FieldMatch` ごとの `EXISTS` と値の OR (design.md 8 章)
- [x] 1.5 store (`desk_tasks.go` `DeskTasks`): 担当者・タグがあれば何も出さない、項目ごとに `deskFieldCondition`・`deskFieldMatches` (design.md 7 章)
- [x] 1.6 app (`ghprojects_query.go` `githubItems`・`githubFilter`): `Tags`・`Fields`・`AssigneeGIDs` で `unapplied` (design.md 7 章)。`desk_read.go` `BuildFilterWhere`: 入口で `Normalize`、`AssigneeDefaulted` と既定の担当者を決める 3 か所を `len(Assignees) == 0` に。`desk_query.go`・`query.go` `SavedSearchFilter` は新しい欄を通す
- [x] 1.7 readmodel (`searches.go` `SavedSearch`): `Tags`・`Fields`・`Assignees`・`TagMatch` の鍵を足す。`Spec()` で単数と複数をまとめる、`Conditions()` を値ごとに (design.md 5 章)。app (`searches.go` `ValidateSearch`): 値ごとの制御文字、`any` の混在、20 個、`tag_match` (design.md 2 章)
- [x] 1.8 `AssigneeGID`・`Tag`・`Field`・`FieldValue` を使う所を新しい欄に直す (`tui/data.go` `queryRows`・`tui/calendar.go`・`tui/searches.go` `savedRows`・`cli/task.go` `listFlags.spec`・`cli/searches.go` `savedSearch`・`mcpserver/tasks.go` `filter`、`tui/deps.go`・`tui/taskops.go` の `AssigneeGID: me`、`mcpserver/register.go` の search_tasks の既定の説明、ほか `grep`)。入り口は単数の値を 1 つの並びに入れるだけ。`TaskFilter` の JSON を固定している `readmodel/views_test.go`・`store/viewjson_attack_test.go` も直す
- [x] 1.9 テスト (design.md 9 章の store・手元・GitHub・app・config)

## 2. CLI と MCP

- [x] 2.1 cli (`task.go` `listFlags.register`・`spec`): `--tag`・`--field`・`--assignee` を `StringArrayVar`、`--tag-match` を足す。`--assignee` の既定と `""` は今と同じ (design.md 3 章)
- [x] 2.2 cli (`searches.go` `savedSearch`): `Normalize` してから、値が 1 つなら単数の鍵、2 つ以上なら複数の鍵に入れる。`tag_match` はタグ 2 つ以上で `all` のときだけ (design.md 5 章)
- [x] 2.3 mcpserver (`io.go` `TaskFilterInput`、`tasks.go` `filter`): `tags`・`tag_match`・`fields`・`assignees` を足し、単数と合わせる。説明の文 (design.md 4 章)
- [x] 2.4 テスト (design.md 9 章の CLI・MCP)
- [x] 2.5 docs/cli.md・docs/mcp.md・docs/features.md と docs/en/ の版、`agent-guide` (design.md 10 章)。文書と実装の照合のテストを通す

## 3. TUI

- [x] 3.1 tui (`list.go` `listState`): `tagFilter` → `tagFilters []string` と `tagsAll bool`、`fieldFilter` → `fieldFilters []fieldFilter`、`assigneeFilters` を足す。`model.go` の読み込み (`loadTasks`)・`data.go` `queryRows`・`searches.go` `savedRows`・`calendar.go` に渡す (design.md 6.3)
- [x] 3.2 tui (`board.go` `showTagPicker`・`handlePickerKey` の `pickTag`、`fields.go` `showFieldFilterPicker`・`applyFieldFilter`): 複数選択にして開いたまま読み直す、「絞り込みを外す」、タグの一致の切り替え、付いているものを上に (design.md 6.1)
- [x] 3.3 tui: 担当者で絞るピッカー (新しい `pickAssigneeFilter`、`keymap.go` に `assignee_filter` の項目、中身は `ListUsers`)。マイタスクでは開かない (design.md 6.1)
- [x] 3.4 tui (`view.go` のヘッダーと空のときの説明、`sectiontags.go` のタグを消したとき (gid で比べる)、`board.go` `showTagPicker` の値を gid に、`searches.go` `applySavedSearch`・`savedRows` の置き換え): design.md 6.2・6.3
- [x] 3.5 テスト (design.md 9 章の TUI)
- [x] 3.6 docs/tui.md と docs/en/tui.md (design.md 10 章)

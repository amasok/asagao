# タスク

設計のレビューと利用者の確認の後に実装する。3 つの段に分け、1 段 = 1 ブランチ、段ごとに担当を替える。どの段も 1 段のグループ分けの今のテストがそのまま通り、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。TUI・CLI・MCP で同じ機能を持たせるため、**3 つの段は同じリリースに入れる** (段 1 だけでリリースしない)。

## 1. 2 段の型と、CLI・MCP

- [x] 1.1 `internal/app/grouping.go`: `Groupings` (`First`・`Nested`・`Stored`・`Label`)、`StoredGroupings` (design.md 6 章。使えない段を落とす・重なりを落とす。`storedAxis(raw, fields) (Grouping, bool)` を `StoredGrouping` から切り出す)、`ParseGroupings` (5.1 の 1〜4。読み取り専用に当たったら区切らない、区切りの位置ごとに試す、重なりは `Kind` と gid で比べる、402 の文言)、`Query.Groupings` (GitHub の Project で 2 段ならエラー、`ghprojects_grouping.go` の `ParseGitHubGroupBy` は変えない)
- [x] 1.2 `internal/app/grouping.go`: `NestedGroup`・`NestedGroups` (7 章。子は親のタスクだけで `GroupTasks`、タスクの無い子は落とす、子のキーは `<親>|<子>`)。`GroupedTasks` に `Groups` と `EachTasks`、親は `tasks` を出さない `MarshalJSON`。`GroupProjectTasks` を `Groupings` で受け、どちらかの段がセクションなら `ProjectSections` を読む
- [x] 1.3 `internal/cli/task.go`: `--group-by` を `Query().Groupings` に、`--redact` はどちらかの段が担当者ならエラー、伏せるのは `EachTasks` で子まで (今の 270 行あたりの `rd.Tasks(groups[i].Tasks)`)、`printGroupedTasks` に入れ子 (5.2 の字下げ)、フラグの説明
- [x] 1.4 `internal/mcpserver/tasks.go`・`redact.go`・`io.go`・`register.go`: `group_by` を `Groupings` で読む、`redact` の判定と子まで伏せる (`redact.go` の `Groups[i].Tasks` を `EachTasks` に)、`GroupBy` の jsonschema と `list_tasks` の説明に 2 段の書き方と形
- [x] 1.5 文書: `docs/cli.md`・`docs/mcp.md`・`docs/agents.md` (担当者と redact の 1 行)・`docs/github.md` (GitHub の Project は 1 段だけ) と英語版 `docs/en/cli.md`・`docs/en/mcp.md`・`docs/en/agents.md`・`docs/en/github.md`
- [x] 1.6 テスト: `internal/app` の `TestParseGroupings` (全体が 1 つの基準に読める `,` 入りのフィールド名、2 段目の名前に `,`、あいまいな区切り、全体が読み取り専用のフィールド、3 つ、名前と gid の重なり、空の部分、読めない部分)、`TestStoredGroupings` (今の 1 段の値、使えない段を落とす、重なり、3 つ)、`TestNestedGroups` (子は親のタスクだけ、空の子を落とす、空の親は残す、キー、2 段目がセクション)。`internal/cli` の `TestTaskListGroupByNestedJSON` (`assignee,section` を含む)・`TestTaskListGroupByNestedText`・1 段の出力が変わらないこと・2 段 + `--redact` で子のタスクが伏せられる (`--output` も)。`internal/mcpserver` の `TestListTasksGroupByNested`、GitHub の Project で 2 段がエラー、`section,assignee` + redact がエラー、2 段 + redact で子が伏せられる (`out` も)

## 2a. TUI: 選び方と入れ子の表示

- [x] 2a.1 `internal/tui/grouping.go`: `resolveGrouping` を `Groupings` を返す形に (`StoredGroupings`)。`openGroupByPicker`・`showGroupByPicker` を 1 段目 → 2 段目の 2 回に (design.md 2 章。2 段目の一覧は新しい `pickGroupBy2`、`picker` に 1 段目の値を持たせる)、`setGroupBy` は 2 段目で記憶する。`internal/tui/board.go` の `pickGroupBy` の分岐に `pickGroupBy2`
- [x] 2a.2 `internal/tui/list.go`: `list.grouping` を `Groupings` に。`.Kind` を見る所 (`grouping.go` の `sectionsNotGroups`・`moveLabel`・`moveHint`・`moveOrRegroup`、`board.go`、`ghprojects.go`、`ghwrite.go`、`bulkedit.go` の初めのカーソルと印 (design.md 3.3、1 段目に付ける)) を `First()` に。`view.go` の状況の行は `gs.Nested() || gs.First().Kind != groupSection` のとき `Label` を出す (3.4)、ボードでは「(ボードは 1 段目だけ)」を足す
- [x] 2a.3 `internal/tui/data.go`: プロジェクトの行を `app.NestedGroups` で作る (2 段なら親と子の見出しの行)。`internal/tui/model.go` の `row` に `level int` (0 = 親か 1 段の見出し、1 = 子の見出し)、`selectable` で 2 段の親の見出しを止まる行に。カーソルの代わりの位置 (`selectInListNear`・`nextTaskRow`) はタスクの行を先にとる (3.1)。`grouping.go` の `headerText` と、リストとタイムライン (`timeline.go`) の見出しとタスクの字下げ。`view.go` の `ensureListVisible` まわりで、親の見出しが画面の外なら一番上に固定して出す (3.1)
- [x] 2a.4 `internal/tui/collapse.go`: `visibleRows` (親がたたまれていれば子ごと隠す)、`groupAt` (近い見出し)・親の見出しを探す関数、`toggleGroup`、`setAllGroups` の `_` の 2 回 (開いた親の下の子だけを数える、design.md 3.2)
- [x] 2a.5 文書: `docs/tui.md` (`|`・入れ子・`-`/`_`/`+`・ボード・タイムライン) と `docs/en/tui.md`。`text_keymap.go` の `tActGroupBy` の説明
- [x] 2a.6 テスト: 2 段の選び方 (2 段目の一覧に 1 段目が無い、「分けない」で 1 段、`esc` で変わらない)、記憶の読み直し、入れ子の行と字下げ、開いた直後のカーソルがタスク、`-` の位置ごと・`_` の 2 回 (1 段のときにたたんだ親が残っている場合も)・`+`、たたみのキーの記憶、ボードの列が 1 段目、状況の行 (`section,assignee` でも出る)、1 段のときの見た目が変わらないこと

## 2b. TUI: 値を変える・印・セクションの操作

- [ ] 2b.1 `internal/tui/board.go`: `moveCard(t, axis grouping, g taskGroup)` で基準を引数で受ける (`m.list.grouping` を見ない)。`H` / `L` は `First()` を渡す
- [ ] 2b.2 `internal/tui/grouping.go`: `moveOrRegroup` が 2 段のとき「変える項目」の一覧 (新しい `pickGroupAxis`) を先に出し、選んだ段で今の選び方 (`openSectionPicker`・`openAssigneePicker`・`openGroupValuePicker(axis)`) を出す。`picker` に選んだ段を持たせ、`groupValueChosen` と `moveCard` に渡す。印がなく見出しの上なら状況の行で知らせる。`moveLabel`・`moveHint` の 2 段の文言
- [ ] 2b.3 `internal/tui/bulk.go`: `groupRows` (タスクなら子、親の見出しなら親の範囲)
- [ ] 2b.4 `internal/tui/collapse.go`: `sectionUnderCursor` は 1 段目がセクションのとき親の見出しを使う (3.4)
- [ ] 2b.5 文書: `docs/tui.md` の `m`・`ctrl+v`・セクションの操作と `docs/en/tui.md`
- [ ] 2b.6 テスト: `m` の 2 段 (印なし 1 件で 2 段目を変えると 2 段目の値だけが変わり、1 段目の担当者・セクションは変わらない。1 段目を変える。印があるとき)、見出しの上の `m`、`ctrl+v` の親・子、1 段目がセクションのときのセクションの名前変え

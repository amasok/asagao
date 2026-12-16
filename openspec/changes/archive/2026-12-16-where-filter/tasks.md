# タスク

設計のレビューと利用者の確認の後に実装する。2 つの段に分け、1 段 = 1 ブランチ (`where-filter-1`・`where-filter-2`)、段ごとに担当を替える。どの段も変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。TUI・CLI・MCP をそろえるため、**2 つの段は同じリリースに入れる**。

## 1. ビューの `where` (readmodel・app・CLI・MCP)

- [x] 1.1 `internal/readmodel/views.go`: `SavedView.Where` (`toml:"where,omitempty" json:"where,omitempty"`)、`ViewWheres`、`Compact` (`all` を空に)、`Same` (`Where` も比べる) (design.md 4.1)
- [x] 1.2 `internal/app/views.go`: `ValidateView` で `where` を検査 (空・`all`・`local`・`asana` だけ、`Field: "where"`)、`ResolveView` で `where` を小文字の名前にそろえる (`github` と知らない値はエラー)、`ViewWhere(v) Where`、`ViewSpec` が `Where` も返す、`parseViewWhere` は `ValidateView` の前に通し、エラーの値は 64 バイトで切る (design.md 4.5)
- [x] 1.2b `internal/tui/views.go`: `flowViews` で `Where` を写す、`overwriteView` で `where` を残す (段 1 だけが入っても TUI の上書きで `where` が消えないように。design.md 6 章)
- [x] 1.3 `internal/cli/views.go`: `views save --where`、`views list` の表は `SavedView.Conditions()` に `where=…` を足す。`internal/cli/task.go`: `viewList` はビューの置き場所で `BuildFilterWhere`、`checkViewFlags` は `--where` を付けたらエラー、`tViewWhere` の文、置き場所に Asana が無いビューでは `openProject` しない (design.md 4.3)
- [x] 1.4 `internal/mcpserver/views.go`・`tasks.go`・`io.go`: `SaveViewInput.Where` (説明付き)、`viewInput` は引数の `where` が空でなければエラーにし `app.Where` を返す、`listTasksAsIs` はビューがあればそれを使う (`ParseWhere` を通さない)、置き場所に Asana が無いビューでは取りに行かない。`io.go` の `View` の説明・`list_views`・`save_view` の説明・`tErrViewWhere` を直す (design.md 4.4)
- [x] 1.5 文書: `docs/features.md` (「プロジェクトの名前付きビュー」に `where` の鍵と例、前の版では読めないこと)、`docs/cli.md` (`views save --where`、`--view` と `--where` はエラー、ビューの `where` に従う)、`docs/mcp.md` (`save_view` の `where`、`list_tasks` の `view`) と `docs/en/` の同じもの
- [x] 1.6 テスト: `readmodel` (`Compact` が `all` を消す、`Same` が `local` と空を違うとみる・`all` と空を同じとみる)。`app` (`ValidateView` が `github`・`Local`・`both` を断る、`where` の無い古いファイルが読める、`ResolveView` が ` LOCAL ` を `local` に、`ViewWhere` の 3 つ)。`config` (`where = "local"` を書いて読める、`all` は書かれない)。`cli` (`views save --where local` → `task list --view` がローカルのタスクだけ、`where` の無いビューで Asana とローカルの両方、`--view` と `--where asana` でエラー、`--where github` でエラー)。`mcpserver` (`save_view` の `where`、`list_tasks` の `view` がビューの `where` に従う、`view` と `where` でエラー、`list_views` に `where`、`where` の無いビューで Asana とローカルの両方、ローカルのタスクの無いプロジェクトで `local` のビューが空の一覧)。`tui` (`where = "local"` のビューを開くと `m.list.where` が local で `*` が付かない、タグを変えて上書きしても `where = "local"` が残る)

## 2. TUI の切り替え

- [x] 2.1 `internal/tui/model.go`: `listWhere` (`whereAll`・`whereLocal`・`whereAsana`、`name()`・`label(l)`・`app(search bool) app.Where`)、`m.list.where`、`whereApplies()` (design.md 2 章)、`loadTasks` で `queryRows` に写す
- [x] 2.2 `internal/tui/pickers.go`・`board.go`: `openFilterPicker` を 2 組 (見出し・効かない画面で `disabled` とヒント)、`pickFilter` で `status:`・`where:` を読む (design.md 1 章)
- [x] 2.3 `internal/tui/data.go`: `queryRows` に `listWhere` を足し、検索とプロジェクトで置き場所を決める。`found` は置き場所に Asana が入るときだけ足す。`calendar.go`: プロジェクトのときは置き場所を渡す (「すべて」は `WhereWritable`。値は閉じた関数の前に写す)、マスと日の一覧のローカルのタスクに `⌂` とローカルの色。`remotesearch.go`: 効く画面で「ローカルだけ」のときは `g` で探さず知らせる (design.md 2 章)
- [x] 2.4 `internal/tui/view.go`: `renderHeader` の札、`emptyHints` の 1 行 (design.md 3 章)
- [x] 2.5 `internal/tui/views.go`: `currentView`・`applyView`・`viewSummary` に `where`。段 1 で `overwriteView` に入れた「`lv.saved.Where` を残す」処理は外し、`currentView` の値で書く (外し忘れると、切り替えた置き場所が上書きで保存されない) (design.md 4.2)
- [x] 2.6 文言: `text_view.go`・`text_keymap.go` (design.md 3.3)。`navHelp` の `f` の説明に「状態・表示するタスク」
- [x] 2.7 文書: `docs/tui.md` (`f` の一覧の 2 組、効く画面、見出しの札、名前付きビューに `where`) と `docs/en/tui.md`
- [x] 2.8 テスト: Asana のプロジェクトで「ローカルだけ」→ ⌂ のタスクだけ、「Asana だけ」→ ⌂ が出ない、「期限切れ」かつ「ローカルだけ」、ボード・タイムラインでも同じ、カレンダーの「すべて」でローカルのタスクが `⌂` 付きで出る・「ローカルだけ」「Asana だけ」、保存した検索の中で「ローカルだけ」でも `g` が断らない、検索の「Asana だけ」で GitHub の Item とローカルが出ない・「すべて」で全部、「ローカルだけ」で `g` が探さない・`found` が足されない、マイタスクでは選べず (disabled) 効かない・見出しに札が出ない、ローカルのプロジェクトで効かない、ビューに切り替えると `where` が流し込まれる、切り替えた後に `f` で変えると `*`・同じ数字で戻る、保存すると `where` が `views.toml` に入る (`all` は入らない)、`where` の無いビューで「すべて」、見出しの札と空の案内、`f` の一覧のカーソルが開いたとき今の状態の行にあり見出しに止まらない、`TestAttackMenuKeysUnique` が通る

# タスク

設計のレビューと利用者の確認の後、#240 (`multi-filter`) と #241 (`multi-grouping`) が main に入ってから実装する。3 つの段 (1a・1b・2) に分け、1 段 = 1 ブランチ、段ごとに担当を替える。どの段も変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。TUI・CLI・MCP をそろえるため、**3 つの段は同じリリースに入れる**。docs/tui.md・docs/mcp.md・docs/cli.md は #243・#244 (TUI)・#240・#241 も触るので、それらが main に入ってから、この変更の文書を書く (並行して同じ文書を書き換えない)。

## 1a. ファイルと型 (config・readmodel・app)

- [ ] 1.1 `internal/config/tomlfile.go` (新): `searches.go` の `linkTarget`・一時ファイルから置き換える部分 (`SaveSearches` の中身)、`searchlock.go` のロックを、ファイル名を受ける関数に移す。`SearchFile` はそれを使う (動きは変えない)
- [ ] 1.2 `internal/config/views.go` (新): `ViewFile` (`LoadViews`・`UpdateViews`・`SaveViews`)、`ViewsFilePath`、`viewsDoc{View []readmodel.ProjectView "view"}`、`DisallowUnknownFields`、`io.LimitReader` で 1MiB + 1 バイトまで読んで超えればエラー、書く前に Marshal した大きさが 1MiB を超えれば書かずに `ErrViewsTooLarge`、ロックは `.views.lock`
- [ ] 1.3 `internal/readmodel/views.go` (新): `ProjectView`・`Spec(today)` (design.md 4 章の `status` の読み方)・`Same`・`Conditions` (一覧の要約)
- [ ] 1.4 `internal/app/views.go` (新): `ViewFile`・`Views` (`List`・`Get`・`Save`・`Remove`、変える前に全体を `validateViews`)、`ValidateView` (design.md 1.1。名前は `ValidateSearch` と同じ決まり、16KB/ビュー)、`CheckStoredGroupBy`、`ViewError` と `ErrViewNotFound`・`ErrViewExists`・`ErrTooManyViews`・`ErrViewsTooLarge`、`Query.ResolveView` (`project` を Asana のプロジェクトの gid に、タグ・項目・担当者を #240 の名前の検査で gid に、`group_by` を `ParseGroupings(...).Stored()` に)
- [ ] 1.5 テスト (1a): `config` (書いて読める、知らない鍵・1MiB 超はエラー、1MiB を超える保存は書かれず前のファイルが残る、FIFO へのシンボリックリンクで止まらない、シンボリックリンクの先を置き換える、2 つの保存が同時でも両方残る、既定の値を書かない、`SearchFile` の今のテストが通る)。`app` (`ValidateView` の各決まり (前後の空白・制御文字・41 文字・16KB)、`CheckStoredGroupBy` (3 つ・重なり・名前は不可)、21 個目・501 個目、同じプロジェクトで同じ名前、違うプロジェクトなら可、1 つ壊れたビューで `List` がエラーで `Save` が書かない、`ResolveView` が名前を gid に・知らないタグで近い名前・手元と GitHub のプロジェクトはエラー)。`readmodel` (`Spec` の 5 つの `status` が TUI の `queryRows` と同じ条件、`Same` が並びの順を見ない)

## 1b. CLI・MCP

- [ ] 1.6 `internal/wire/wire.go`: `config.ViewFile{}` を CLI・MCP・TUI の `Deps` に渡す。`internal/cli/root.go` に `Views app.ViewFile`、`internal/mcpserver/server.go` に `Views`
- [ ] 1.7 `internal/cli/views.go` (新): `views list|save|rm` (design.md 4 章。`rm` は数字の gid ならキャッシュに無くても受ける、`list` はキャッシュに無いプロジェクトに `missing`)。`internal/cli/task.go`: `--view` (条件のフラグ・`--include-subtasks` と一緒ならエラー、`--project` 必須、`group_by` が空なら平らな一覧、`ProjectView.Spec` と `group_by` で今の一覧の道に流す)
- [ ] 1.8 `internal/mcpserver/views.go` (新): `list_views`・`save_view`・`delete_view` (注記 `DestructiveHint`、承認待ちにしない、`auditCall`・`auditDone` で監査に残す)。`internal/mcpserver/tasks.go`・`io.go`: `list_tasks` の `view` (`include_subtasks`・`where` が `asana` 以外はエラー)。`allow.go`: `writeTools` に `save_view`・`delete_view`、`readTools` に `list_views`。`desk.go`: `LocalOnlyHookRules` に `save_view`・`delete_view`。`server.go` の説明に 1 行
- [ ] 1.9 文書: `docs/cli.md`・`docs/mcp.md`・`docs/features.md` (`views.toml` の鍵と例、`searches.toml` との違い、保存で手書きのコメントが消えること、`--view` で `group_by` が空なら平らな一覧)・`docs/setup.md` (設定のフォルダのファイルの一覧に `views.toml`) と英語版 `docs/en/` の同じもの
- [ ] 1.10 テスト (1b): `cli` (`views save`→`list`→`--view`→`rm`、`--view` と `--tag`・`--include-subtasks` でエラー、`--force`、キャッシュに無いプロジェクトの `rm`・`list`)。`mcpserver` (`save_view` の上限と制御文字、読み取り専用のサーバーに `save_view` が無い、`approval = "required"` でも待たずに書く、監査に残る、`list_tasks` の `view`、`delete_view` の注記)

## 2. TUI

- [ ] 2.1 `internal/tui/deps.go`・`model.go`: `Deps.Views app.ViewFile`。`Model` に、開いているプロジェクトのビュー (`views []readmodel.ProjectView`・読み込みのエラー) と、プロジェクトごとに最後に選んだビューの名前 (`chosenView map[string]string`)。プロジェクトを開いたとき (`moveScope`・`selectProjectScopeOK` から呼ぶ `loadTasks` の横) にビューを読む `loadViews`
- [ ] 2.2 `internal/tui/views.go` (新): 今の状態から `ProjectView` を作る `currentView` (`m.mode`・`m.list.filter`・#240 の条件・`m.list.grouping.Stored()`)、今のビューを決める `activeView` (design.md 3.1 の順: 最後に選んだもの → 同じ中身の最初のもの)、比べるのは流し込んだ形どうし (`me` は自分の gid)、切り替え `applyView` (design.md 3.3 の 1〜5、名前を gid に、消えた gid を外して知らせ、外した値を覚える)、`1`〜`9` の `viewDigit` (押したときに読み直す)
- [ ] 2.3 `internal/tui/views.go`: 一覧 `openViewPicker` (新しい `pickView`、`board.go` の `pickerKind` と `handlePickerKey` の分岐)、開くたびに読み直す。新しく保存 (`write.go` の `promptViewName`、自分は `me` で書く)、上書き (外した値を足し戻して書く)、削除 (`pickDeleteViewTarget` で選び、`pickDeleteView` で確かめる。切り替えない)。保存・削除は `app.Views` を `tea.Cmd` の中で呼び、終われば `loadViews`
- [ ] 2.4 `internal/tui/keymap.go`: action `views` (`` ` ``、`groupView`、`ctxList | ctxBoard | ctxCalendar | ctxSidebar`、`needProject`、`ready` で Asana のプロジェクトだけ)。`model.go` の `handleKey`: リスト・ボード・タイムライン・カレンダーで `1`〜`9` を `viewDigit` に。`navHelp` に「1〜9 ビューを切り替える」。`deskActivityAction` では出さない
- [ ] 2.5 `internal/tui/view.go`: `renderHeader` の下にタブの行 `renderViewTabs` (design.md 3.1。光る・`*`・12 文字で切る・`‹` `›`・検索中と保存した検索では出さない)。高さの計算 (見出しの行数を数える所) に 1 行を足す
- [ ] 2.6 文言: `text_view.go` (タブの行・一覧の項目・状況の行のメッセージ)、`text_keymap.go` (`tActViews`、`navHelp` の 1 行)
- [ ] 2.7 文書: `docs/tui.md` (タブの行・`1`〜`9`・`` ` ``・一覧の操作・JIS 配列では shift+@) と `docs/en/tui.md`
- [ ] 2.8 テスト: 切り替えた直後に `*` が付かない (`me`・名前で書いたビューでも)、中身が同じビューが 2 つあっても今のビューは 1 つ、消えたタグを外したビューを上書きしても消えたタグがファイルに残る、ほかのビューを切り替えずに消せてグループ分けの記憶が変わらない、CLI で足したビューが `` ` `` を開くと出る、検索中に `2` で検索語が外れる、保存すると今の状態 (表示形式・状態・タグ・項目・担当者・2 段のグループ分け) が `views.toml` に gid で入る、`2` で切り替えると全部が流し込まれて `ViewState.GroupBy` も変わる、切り替えたあと `T` で変えると `*`・同じ数字で戻る、上書き・削除 (確かめの「いいえ」で消えない)、プロジェクトを移っても絞り込みが変わらない、消えたタグを外して知らせる、壊れた `views.toml` でタブが出ず保存もしない、ビューが無いときと N 番目が無いときの知らせ、タブの行の幅 (切る・`‹` `›`)、ビューの無いプロジェクトで見出しの高さが今と同じ、`TestAttackMenuKeysUnique` が通る

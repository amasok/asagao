# タスク

設計のレビューと、利用者の確認の後に実装する。4 つの段に分け、1 段 = 1 ブランチ (`list-columns-1`〜`list-columns-4`)、段ごとに担当を替える。どの段も変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。TUI・CLI・MCP をそろえるため、**4 つの段は同じリリースに入れる**。段は 1 → 2 → 3 → 4 の順 (2 は 1 の `Columns`、3・4 は 2 の `shownItems` を使う)。

## 1. ビューの `columns` (readmodel・app・CLI・MCP) (design-views.md 1・2・4 章)

- [x] 1.1 `internal/readmodel/views.go`: `SavedView.Columns`、`ViewColumnWords`、`Same` (順も比べる)、`Conditions` (`columns=`)。`Compact` は `Columns` の順と中身を変えず、長さ 0 を nil にする
- [x] 1.2 `internal/app/views.go`: `MaxViewColumns`、`ValidateView` の検査 (design-views.md 2.1 の表)、`parseViewColumns` (`ResolveView` で `ValidateView` の前、数の上限はキャッシュを読む前)、`ResolveView` で `field:<名前>` を `CardFieldChoices` の gid に (曖昧・見つからない・フィールドが取れない・gid にしたあとの重なり)、文言 (2.3)
- [x] 1.3 `internal/tui/views.go` `overwriteView`: `v.Columns = lv.saved.Columns` で上書きで残す (段 1 だけが入っても TUI の上書きで `columns` が消えないように)。段 1 では `flowViews` の `flow` に `Columns` を入れない (`currentView` がまだ nil なので `*` が付きっぱなしになる。入れるのは段 2)
- [x] 1.4 `internal/cli/views.go`: `views save --column` (繰り返し)、例と説明。`internal/mcpserver/views.go`: `SaveViewInput.Columns`、`save_view`・`list_views` の説明
- [x] 1.5 文書: `docs/features.md` (`columns` の鍵と例、前の版では読めないこと)、`docs/cli.md`、`docs/mcp.md` と `docs/en/` の同じもの
- [x] 1.6 テスト: design-views.md 5 章の `readmodel`・`app`・`config`・`cli`・`mcpserver`

## 2. 表示する項目と `"` の一覧 (キー) (design.md 2・3 章、design-picker.md 1・2・4 章、design-views.md 3 章)

- [x] 2.1 `internal/tui/cardfields.go`: `cardChoice{items}`、`parseCardFields` (`columns` と前の版の `fields`、`json.RawMessage`、捨てる検査)・`formatCardFields` (`fields` の写し)・`loadCardFields`、状態の型の置き換え、`writeCardFields`、`chosenCardFields`、`(m *Model) shownItems()` (ビュー → プロジェクト → 最初の表示)
- [x] 2.2 `internal/tui/cardfields.go` `refreshCardFields`・`pickCardField`・`cardFieldsShown`: ☑ を出す順・☐ を決まった順、3 つの項目、先頭の行 (最初の表示に戻す・プロジェクトの表示に従う・列の幅はボードだけ)、題、書き込み先 (design-views.md 3.3 の表: ビューの列を使っているときだけ `viewCols`、ほかはプロジェクトの設定)。`cardFieldsMove(p, from, to)`
- [x] 2.3 `internal/tui/board.go` `handlePickerKey`: `pickCardFields` のときの `J`・`K`・`shift+up`・`shift+down` (文字を打っている間・絞り込み中・☐ の行の扱い)
- [x] 2.4 `internal/tui/views.go`: `viewColumns` (`m.list.viewCols`)・`chosenView`、`flowViews` で `Columns` を写す (`missing.columns`、gid にしたあとの重なり、全部見つからなければ nil)、`applyView`・`currentView`・`overwriteView` (変えていなければ `lv.saved.Columns`、変えていれば見つからない列を戻し `none` と上限を整える)・`onViewSaved` の削除で `set = false`・`viewSummary` (「列 n」) (design-views.md 3 章)。`internal/tui/model.go`: `tasksLoadedMsg.cardFields` の型 (`loadList` の 1 か所)、`m.list.viewCols` を置く
- [x] 2.5 `internal/tui/boardcard.go` `cardRows`・`cardFieldText`: `shownItems` に従う (外した担当者・期日・タグを出さない、フィールドの行は項目の順)。`internal/tui/board.go` `cardLine`: `due` が無ければ期日を出さない。`internal/tui/ghprojects.go` `githubCardName`: `assignee` が無ければ `@login` を付けない
- [x] 2.6 `internal/tui/keymap.go`: `card_fields` の `ctx` を `ctxList | ctxBoard`、`contextNavHelp` のリストの組に `"`。`internal/tui/text_keymap.go`: design-picker.md 4 章の文言 (マウスの 1 つを除く)
- [x] 2.7 テスト: design.md 8 章の「覚え方」「決め方」「ボード」、design-picker.md 5 章の「一覧」「切り替え」「キー」、design-views.md 5 章の `tui`。今の `"` とカードのテストの期待を直す
- [x] 2.8 文書: `docs/tui.md`・`docs/en/tui.md` のキーの表の `"` (「ボードだけ」を外す) と「カードに出すフィールド」の節 (表示する項目、並べ替えのキー、ビューごと、前の版との行き来)

## 3. 一覧の列 (design.md 4・5・6 章)

- [ ] 3.1 `internal/tui/listcols.go` (新): `listCols`、`(m *Model) listColumns(w int) *listCols` (出す一覧かどうか、列と幅は `m.list.all` から、結果を取っておく、名前に 20 字残して後ろの列から省く)、`(m *Model) colCells(t, cols, faded, selected) string`
- [ ] 3.2 `internal/tui/view.go` `listLines`・`taskLine`: `listColumns` を 1 回作って `taskLine` に渡す (呼ぶのは `listLines` の 2 か所)。`cols != nil` のとき `fieldBadges` と `githubRowName` の担当者・ラベルを付けず (イテレーションは列に無いとき・`外` はいつも残す。`githubRowName` に引数を足すか部分を分けて返す)、`deskTaskRight` には列を引いた幅を渡し、右端の期日の代わりに列を描く。選んでいる行も同じ位置
- [ ] 3.3 テスト: design.md 8 章の「リストの列」
- [ ] 3.4 文書: `docs/tui.md`・`docs/en/tui.md` のリストの行の説明 (列・順・省き方・色、期日を残したいなら先頭に並べる)

## 4. マウスのドラッグ (design-picker.md 3 章)

- [ ] 4.1 `internal/tui/view.go` `View`: `"` の一覧のときだけ `MouseModeCellMotion`
- [ ] 4.2 `internal/tui/board.go` `renderPicker` と一覧を重ねる所: `p.area` を覚える
- [ ] 4.3 `internal/tui/model.go` `Update`: マウスの事件を `updateCardFieldsMouse` へ。`internal/tui/cardfields.go`: `updateCardFieldsMouse`・`p.drag` (押下・動き・離す・esc・閉じた・プロジェクトが変わった)、`note` の行の文言 (`tCardFieldsDragging`)
- [ ] 4.4 テスト: design-picker.md 5 章の「マウス」
- [ ] 4.5 文書: `docs/tui.md`・`docs/en/tui.md` の `"` の節にドラッグ (この一覧を開いているあいだだけマウスを受けること)
- [ ] 4.6 archive のとき: `openspec/specs/tui-layout/spec.md` の Purpose の「リストの行に出す中身そのものは扱わない」を直し、project-views の Purpose に列を足す

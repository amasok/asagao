# タスク

設計のレビューと、利用者の確認の後に実装する。小さい変更なので段は 1 つ。`go test -race ./internal/tui/...` と `go build ./... && go vet ./...` が通る単位でコミットする。新しい文言は `internal/i18n` の組で書く。

## 1. 案内の行と切り替えられる画面 (design.md 2〜4 章)

- [x] 1.1 tui (`internal/tui/write.go`): `asanaPlaceHere` を `localPlace() localTarget` (`localNone`・`localHere`・`localDefault`・`localUnder`) に置き換える。`case "a"` で検索中・カレンダーを外さない。ローカルのプロジェクトでは頭を `⌂ ローカルに追加 ▸ `、薄い例を `tCreateHintLocal` にする (`setLocalOnlyHead`)。`promptState.localTo`・`openScope`、`offerLocal(t)`、`setCreateHead` の placeholder から tab の案内を消す
- [x] 1.2 tui (`internal/tui/write.go` `createTask`): `enter` のときの scope が `openScope` と違えば作らず `tPlaceChanged` を出して打った文を残す。`localDefault` は `app.CreateHereInput{Local: true}` で作業メモに作り、`tDeskAddedDefault` (名前は cmd の中で読み直す) を出して選択を動かさない。`localHere` のカレンダー・検索中は `tDeskAddedHidden` で選択を動かさない
- [x] 1.3 tui (`internal/tui/subtasks.go` `startSubtask`): `m.desk.on` のときだけ `offerLocal(localUnder)`
- [x] 1.4 tui (`internal/tui/view.go` `renderFooter`): `canLocal` で `promptCreate`・`promptSubtask` のとき、入力欄の上に案内の行 (`ansi.Truncate`)
- [x] 1.5 tui (`internal/tui/model.go` `loadScopes`・`scopesLoadedMsg`、`internal/tui/desk.go` `deskState`): `DeskDefaultProjectName` を読んで `m.desk.defaultName` に覚える (失敗しても `msg.err` に入れず既定の名前)。文言に入れるときは `oneline.String` と `truncateRunes`
- [x] 1.6 文言 (`internal/tui/text_write.go`): design.md 2.3 の表
- [x] 1.7 docs: docs/tui.md・docs/local.md と docs/en/tui.md・docs/en/local.md (design.md 4 章)。`internal/tui/docs_test.go`・`internal/cli/docs_test.go` を通す
- [x] 1.8 テスト (design.md 6 章)

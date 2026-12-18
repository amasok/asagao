# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。

## 1. 移行・決まり・store・app・CLI・MCP (design.md 2〜5 章)

- [ ] 1.1 `internal/store/schema.go`: 移行 39 (`desk_tasks.resource_subtype`)。番号は取り込む順番でリーダーが決める
- [ ] 1.2 `internal/domain/desk/desk.go`: `NewTask.Subtype`・`TaskChanges.Subtype`・`CheckSubtype`、`Check` で開始日の決まり (`task.CheckMilestoneStart`)。`Kept` に `SentSubtype`・`Subtype`、`KeptNotes` の行
- [ ] 1.3 `internal/readmodel/desk.go`: `DeskTaskRow.ResourceSubtype`。`desk_send.go`: `DeskSentValues.ResourceSubtype`
- [ ] 1.4 `internal/store/desk_rows.go`・`desk_tasks.go` (`createTask`・`DeskUpdateTask`・`deskTaskSummary`・`DeskTasks` の絞り込み)・`desk_return.go` (`insertTask`・`returnTask`)・`desk_restore.go` (古い書き残しと値の直し)
- [ ] 1.5 `internal/store/desk_send.go`: `DeskSendTask` で行ごとの `Subtype`、送った記録に種類。開始日のあるマイルストーンの断りの文
- [ ] 1.6 `internal/store/desk_copy.go`: `cachedTree` で種類を読み、マイルストーンを保つ。`droppedOf` に `resource_subtype`
- [ ] 1.7 `internal/app/desk_route.go`: `createOnDesk`・`CreateHere`・`resolveDeskUpdate`・`updateOnDesk` で種類を受ける。`in.Allow` に `CreateKind{Subtype}`。`desk_query.go`: `listNoted` の絞り込み。`desk_send.go`: `DeskPreviewTask.ResourceSubtype`。`quickadd.go`: `ParseQuickAddDates` の `type:`
- [ ] 1.8 `internal/mcpserver/io.go`: `resource_subtype` の説明。`internal/cli/desk.go`: `printSendPreview` の `◆`
- [ ] 1.9 テスト: design.md 9 章の 1〜8・10

## 2. TUI と文書 (design.md 6〜8 章)

- [ ] 2.1 `internal/tui/view.go`: `renderDetailKind` でローカルにも「種類」。`deps.go`: `openSubtypePicker` をローカルではタスクとマイルストーンだけに、下の行の文
- [ ] 2.2 `internal/tui/quickadd.go`: `quickCreateOnDesk` で `Subtype` を渡す、知らせの文
- [ ] 2.3 上げる確認の説明の行 (マイルストーンのまま・サブタスクのうちの数)
- [ ] 2.4 文書: `docs/local.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と `docs/en/` の同じファイル
- [ ] 2.5 テスト: design.md 9 章の 9
- [ ] 2.6 archive (`OPENSPEC_TELEMETRY=0 openspec archive desk-milestone -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

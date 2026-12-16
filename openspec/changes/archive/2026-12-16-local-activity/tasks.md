# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える。どの段も、TUI の「⌂ ローカルの動き」の振る舞いが変わらず、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`。スキーマの移行は無い (`desk_meta` の鍵を 1 つ足すだけ)。

## 1. store・app・CLI (design.md 2・3・5 章)

- [x] 1.1 `internal/domain/desk/desk.go`: `ActivityTarget` (design.md 5.1 の表)。知らない `action` はタスクとして扱う
- [x] 1.2 `internal/store/desk.go`: `log` で、消す行の `id` の最大を `desk_meta` の `activity_dropped` に残す (今より大きいときだけ、同じトランザクション)。`DeskActivityAfter` (`BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` の 1 つのトランザクションで、行・`MAX(id)`・`activity_dropped` か送信の行を除いた `MIN(id) - 1`。`limit <= 0` は件数で切らない)。`readmodel/desk.go` に `DeskActivityPage`
- [x] 1.3 `internal/app/desk_read.go`: `Query.LocalActivity`・`LocalActivityInput`・`LocalActivityPage`・`LocalActivityItem` (JSON の名前は design.md 3.1)。`gap`・作り直し・`--since` の時刻での絞り・`next_after`・入力の確かめ (design.md 2.2〜2.4、5.3)。`by` をここで 64 文字に切る (7 章)。`DeskQuery` のポート (`desk_query.go`) に `DeskActivityAfter`
- [x] 1.4 `internal/cli/desk_thread.go` (か新しい `desk_activity.go`): `local activity` (`--after`・`--since`・`--limit`・`--json`)。表示は design.md 3.2、文言は `text_desk.go`。`after` は `Flags().Changed` で省いたのと 0 を分ける
- [x] 1.5 テスト: design.md 9 章の 1〜8 (store・app・CLI)。TUI の今のテスト (`internal/tui` の ローカルの動き) がそのまま通ること

## 2. MCP と文書 (design.md 4・6 章)

- [x] 2.1 `internal/mcpserver/desk_thread.go` (か新しい `desk_activity.go`): `list_local_activity` (入力は `After *int64`、`Query.LocalActivity` の結果をそのまま返す)。`allow.go` の `readTools`、`deskTools` と `desk.go` の `LocalOnlyHookRules` に `{Always: true}`、`hook_prefix_test.go` の `hookPrefixInputs`、`toolnames.go` の一覧、`server.go` の instructions に 1 行
- [x] 2.2 `internal/cli/agentguide.go`: ガイドのローカルの会話の行に 1 行
- [x] 2.3 文書: `docs/cli.md`・`docs/mcp.md`・`docs/local.md`・`docs/agents.md` と `docs/en/` の同じファイル (design.md 6 章)
- [x] 2.4 テスト: design.md 9 章の 6b (MCP の分)・9〜11
- [x] 2.5 archive (`OPENSPEC_TELEMETRY=0 openspec archive local-activity -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

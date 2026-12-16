# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`。スキーマの移行は無い。

## 1. 決まり・store・app・CLI・MCP (design.md 2・3・5 章)

- [x] 1.1 `internal/domain/desk/desk.go`: `CountsForReply`・`AwaitsReply` (design.md 2 章)
- [x] 1.2 `internal/readmodel/desk.go`: `AwaitingReply`。`DeskAnchorSummary` に `AwaitingReply`・`AwaitingAt`。`internal/readmodel/tasks.go`: `TaskSummary` に `AwaitingReply`・`AwaitingReplyAt`・`AwaitingReplyBy`、`TaskFilter` に `AwaitingReply` (`json:"-"`)
- [x] 1.3 `internal/store/desk_awaiting.go` (新しく): `DeskAwaitingReplies`・`DeskAwaitingReplyOf` (design.md 5.3 の SQL)。`desk_anchor_summary.go` の `deskAnchorSummaries` で付ける
- [x] 1.4 `internal/app/desk_query.go`: `DeskQuery` のポートに 2 つ足す。`ListTasksNoted` で 1 回読んで行に付ける、`AwaitingReply` のときの既定の `where`・両方の置き場所の担当者を外す・`GIDs` の積 (0 件は `[]string{}`)・Limit 0 で読んで並べてから切る・断り (design.md 5.2)。`get_task` の読み出し (`TaskDetail`) にも付ける
- [x] 1.5 `internal/cli/task.go`: `task list --awaiting-reply` (`--where` を渡したかは `Flags().Changed` で見る。`view`・`group-by`・`--include-subtasks`・`--modified-within` と一緒なら断る)。`internal/mcpserver/io.go`: `ListTasksInput.AwaitingReply`、`list_tasks` の処理
- [x] 1.6 テスト: design.md 8 章の 1〜6・8

## 2. TUI と文書 (design.md 4・6・7 章)

- [x] 2.1 `internal/tui/model.go`: `scopeDeskAwaiting` (`deskList()` に足す)。`desk.go`: 2 秒ごとの読み直しと、同期のあとの読み直し (`m.desk.anchors` と同じ時) で `DeskAwaitingReplies` を読み、`m.desk.awaiting` に持つ
- [x] 2.2 `internal/tui/view.go`: `sidebarLines` に「⌂ 返事待ち N」(ローカルの動きの下、いつも出す)。一覧の行の `?` (`deskTaskRight`・狭いとき・列のとき)
- [x] 2.3 `internal/tui/anchor.go`: `anchorMark` に `?` と最後の AI の発言の時刻。「⌂ 返事待ち」の一覧の行と `enter` (ローカルのタスクは詳細、スレッドは `;` の画面)、無いときの文言
- [x] 2.4 詳細の会話の見出しの「? 返事待ち — c で返事」(ローカルのタスク) と、スレッドの見出し
- [x] 2.5 `internal/cli/agentguide.go`・`internal/mcpserver/server.go` の instructions・`add_comment` の説明に 2.1 の案内を 1 行
- [x] 2.6 文書: `docs/local.md`・`docs/tui.md`・`docs/cli.md`・`docs/mcp.md`・`docs/agents.md` と `docs/en/` の同じファイル
- [x] 2.7 テスト: design.md 8 章の 7
- [ ] 2.8 archive (`OPENSPEC_TELEMETRY=0 openspec archive desk-awaiting-reply -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

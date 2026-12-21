# タスク

設計のレビューと、利用者の確認の後に実装する。1 段。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。store のテストは `storefile`。文書は日本語版と `docs/en/` を同じコミットで。

## 1. lane を行に載せる (design.md 3〜8 章)

- [x] 1.1 `internal/domain/desk/lane.go` (新): `WithLane(ctx, lane)`・`LaneFrom(ctx)` (context の鍵は非公開の型)
- [x] 1.2 `internal/store/schema.go`: 末尾に移行 45 `ALTER TABLE desk_activity ADD COLUMN lane TEXT NOT NULL DEFAULT ''` (説明の注釈に Issue #315 と本変更の design.md 3 章)。番号はリーダーに確かめる
- [x] 1.3 `internal/store/desk.go`: `deskWrite` に `lane`。`deskTx` で `by != desk.BySystem` かつ `approval.ValidLane(desk.LaneFrom(ctx))` のときだけ入れる。`logRow` の `INSERT` に `lane` (書く前に `ValidLane`、合わなければ `''`)。`deskActivityColumns` に `lane`、`scanDeskActivity` で読み、`ValidLane` に合わなければ `""`
- [x] 1.4 `internal/store/desk_return.go`: `systemWrite` は lane を持たないまま (変えない。注釈だけ)
- [x] 1.5 `internal/store/approvals_note.go`: `approvalNote` に `lane`、`approvalNoteTx` の `SELECT` で `approvals.lane` を読む (`approvals_view.go` の `readLane` を通す)、`logApprovalTx` で `w.lane = n.lane`
- [x] 1.6 `internal/readmodel/desk.go`: `DeskActivity.Lane` (`json:"lane,omitempty"`)
- [x] 1.7 `internal/app/desk_activity.go`: `LocalActivityItem.Lane` (`json:"lane,omitempty"`、`By` の次)、`localActivityItem` で写す
- [x] 1.8 `internal/app/desk_send.go`: `(*Desk).Settle` の始めで `ctx = desk.WithLane(ctx, "")`
- [x] 1.9 `internal/tui/model.go`: `New` の終わり、`approval.ValidLane(deps.Lane)` を見た後に `m.ctx = desk.WithLane(m.ctx, m.deps.Lane)`
- [x] 1.10 `internal/mcpserver/audit.go`: `auditCall` で `ctx = desk.WithLane(ctx, lane)` (`app.DecideApproval` の隣)。`internal/mcpserver/desk_activity.go`: `list_local_activity` の説明に lane の 1 文 (確かめていない目印)
- [x] 1.11 `internal/cli/audit.go`: `startAudit` で `ctx = desk.WithLane(ctx, a.lane)`。`internal/cli/watch.go`: `watchLine.Lane` (`json:"lane,omitempty"`、`By` の次)、`(*watcher).print` で写す (`gap`・Asana の行は付けない)
- [x] 1.12 `internal/wire/backup_notice_attack_test.go`: `undoNewestMigration` に `45: {"ALTER TABLE desk_activity DROP COLUMN lane"}`
- [x] 1.13 文書: `docs/local.md` (ローカルの動きを外から読む・watch で見張る の例と項目の説明に `lane`、証しではないこと)・`docs/agents.md` (見回りが lane で起こす先を選ぶ 1 段落、人の書き込みとして信じるのは `by: "tui"` の行だけ、承認の行の lane は頼んだ側の自称、送った結果は `task_gid` で結ぶ)・`docs/mcp.md` (`list_local_activity`) と `docs/en/` の同じ所
- [x] 1.13a lane の役目の説明を広げる (design.md 8.1): `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と `docs/en/`、`internal/cli/root.go` の `--lane` のヘルプ、`internal/cli/lane.go`・`internal/mcpserver/server.go` の注釈、`internal/mcpserver/schema.go` の `laneDesc`、`internal/mcpserver/approval.go` の instructions、`internal/cli/agentguide.go` (写しの突き合わせのテストを通す)
- [x] 1.14 テスト: design.md 10 章の 1〜9
- [x] 1.15 archive (`OPENSPEC_TELEMETRY=0 openspec archive activity-lane -y`)、`local-tasks`・`write-approval` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

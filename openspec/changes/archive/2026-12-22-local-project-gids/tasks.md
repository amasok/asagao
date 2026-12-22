# タスク

設計のレビューと、利用者の確認の後に実装する。1 段。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。store のテストは `storefile`。文書は日本語版と `docs/en/` を同じコミットで。

## 1. local_project_gids を記録して読む (design.md 3〜9 章)

- [x] 1.1 `internal/store/schema.go`: 末尾に移行 46 (`asana_changes`・`desk_activity` に `local_project_gids TEXT NOT NULL DEFAULT '[]'`)。番号はリーダーに確かめる。`internal/wire/backup_notice_attack_test.go` の `undoNewestMigration` に 46 (2 つの `DROP COLUMN`)
- [x] 1.2 `internal/store/desk_projects_of.go`: `linkedProjectsTx` (4 章)、`rowLocalProjects` (6 章)、参照が 1 つでもあるかを見る `anyLinksTx` (5.4)
- [x] 1.3 `internal/readmodel/asana_changes.go` の `AsanaChange` と `internal/readmodel/desk.go` の `DeskActivity` に `LocalProjectGIDs`。注釈の「my Asana tasks」も直す
- [x] 1.4 `internal/store/write.go`: `upsertTasks` で、記録するとき (`rec != nil`) だけトランザクションの始めに `anyLinksTx` を見て `upsertPulledTaskTx` に渡す
- [x] 1.5 `internal/store/asana_changes.go`: `upsertPulledTaskTx` (5.1 の手順と表、他人のタスクの跳ね返りの 2 分)、`noteRemoved`・`noteDropped` (5.2)、`noteAsanaChange` の `INSERT`、`AsanaChangesAfter` の `SELECT` と読み (読めなければ無し)
- [x] 1.6 `internal/store/desk.go`: `activityRow.localProjects`、`logWith` の引数、`logRow` の決め方と `INSERT`、`deskActivityColumns`・`scanDeskActivity`
- [x] 1.7 `internal/store/desk_delete.go`: `DeskDeleteTask` と、Asana のタスクに付けたものをまとめて消す所で、消す前に引いて `logWith` に渡す
- [x] 1.8 `internal/store/approvals_note.go`: `approvalNote.localProjects`、`approvalNoteTx` で集め、`logApprovalTx` で渡す
- [x] 1.9 `internal/app/asana_changes.go`・`desk_activity.go`・`activity_projects.go`: 項目を足し、写し、`inProjects` を両方に当てる (5 か所)
- [x] 1.10 `internal/cli/watch.go`: `watchLine.LocalProjectGIDs` と `(*watcher).print` の写し。`watch`・`internal/cli/task_changes.go` のヘルプ、`internal/cli/desk_activity.go` の `projectFlagUsage`・`projectFlagLong`、`internal/cli/agentguide.go`
- [x] 1.11 `internal/mcpserver/desk.go`: `deskTools` に `list_task_changes` (`LocalOnlyHookRules` には足さない)。`internal/mcpserver/desk_activity.go`・`task_changes.go`: 説明と `projects` を 8 章の文に。`TestToolListBudget` を上限のまま通す
- [x] 1.12 文書: 9 章の表の `docs/sync.md`・`local.md`・`mcp.md`・`cli.md`・`agents.md` と `docs/en/` の同じ所 (`docs/local.md` の「参照の下に開いた Asana のサブタスク」の行も)
- [x] 1.13 テスト: design.md 10 章の 1〜12
- [x] 1.14 archive (`OPENSPEC_TELEMETRY=0 openspec archive local-project-gids -y`)、`sync-pull`・`local-tasks`・`agent-support` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

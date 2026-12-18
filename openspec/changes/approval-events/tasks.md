# タスク

設計のレビューと、利用者の確認の後に実装する。1 つの段で行う (大きくなれば 5・6 章を段 2 に分ける)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`、Asana は `fakeasana`。

## 1. 記録 (design.md 3〜5 章)

- [ ] 1.1 `internal/store/schema.go`: 移行 (`desk_activity` に `project_gids`・`sent_to`・`approval_id`・`approval_kind`)。番号はリーダーに確かめる
- [ ] 1.2 `internal/domain/desk`: `approval_sent`・`approval_discarded`・`approval_failed`・`approval_held` の Action
- [ ] 1.3 `internal/store`: `taskProjectsTx` (ローカル・Asana・`local:`、8 段まで)、`desk.go` の `log`・`logWith`・`DeskActivityAfter`、消す行は消す前に決める
- [ ] 1.4 `internal/store/approvals_send.go`: `noteApprovalTx` を `DiscardApproval`・`stopApprovalTx` (変えたときだけ)・`SettleApprovals` (消す前) から。`task_gid`・`sent_to` の決め方 (3.2)
- [ ] 1.5 `internal/store/desk_return.go`・`desk_send.go`: `sent`・`send_project` の行に `sent_to`
- [ ] 1.6 `internal/store/asana_changes.go`: 所属の無いタスクは祖先をたどる、`noteDropped` に所属
- [ ] 1.7 `internal/readmodel`・`internal/app`: 項目を足す、移行前の行の読み方 (5.1)
- [ ] 1.8 テスト: design.md 12 章の 1〜5・7・8

## 2. 入り口と文書 (design.md 3.3・6・9 章)

- [ ] 2.1 `internal/app`: `LocalActivityInput`・`AsanaChangesInput` の `Projects` と絞り込み (`next_after` の進め方)
- [ ] 2.2 `internal/cli`: `watch`・`local activity`・`task changes` の `--project`、`watchLine` の項目、文字の行 (3.3)
- [ ] 2.3 `internal/mcpserver`: `list_local_activity`・`list_task_changes` の `projects`
- [ ] 2.4 `internal/ui/format/desk.go`: 4 つの言葉 (TUI・CLI)。`internal/cli/agentguide.go` に 1 行
- [ ] 2.5 文書: `docs/local.md`・`docs/agents.md`・`docs/cli.md`・`docs/mcp.md`・`docs/sync.md` と `docs/en/`
- [ ] 2.6 テスト: design.md 12 章の 6
- [ ] 2.7 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-events -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

# タスク

設計のレビューと利用者の確認の後に実装する。2 つの段に分け、1 段 = 1 ブランチ (`create-with-fields-1`・`create-with-fields-2`)、段ごとに担当を替える。どの段も変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 作成の入力と送り

- [x] 1.1 `internal/domain/task/task.go`: `NewTask` に `Subtype`・`CustomType`・`Fields` (design.md 2 章)
- [x] 1.2 `internal/store`: `ProjectKind`・`ResolveProjectCustomField` (`customtypes*.go`・`customfields.go`、`TaskKind`・`ResolveCustomField` と探す部分を共有)。`CreateTaskLocal`・`createTaskTx` で種類・フィールド (`setCustomFieldTx`)・カスタムタイプ (`updateTaskLocal`) を 1 つのトランザクションで (design.md 1.3・2 章)
- [x] 1.3 `internal/app/tasks.go`: `CreateTaskInput.Subtype`・`Fields`、`createInAsana` の検査 (種類・マイルストーンと開始日・フィールド・402 の記録) (design.md 1.3)
- [x] 1.4 `internal/app` のローカルだけの作成 (`desk*.go`) と store のローカルの作成: 種類は断る、フィールドは置いた先のローカルの値を同じトランザクションで (design.md 4.1)
- [x] 1.5 `internal/sync/push_tasks.go`・`push.go`・`approval_send.go`、`internal/store` (`desk_send_fields.go` から名指しの gid の一覧を返す関数を分ける、取りやめの記録): 作成のフィールドの 402 (全部)・名指しの 4xx (名指しだけ) で `fieldsWithdrawn`。`send_to_asana` の作成には使わない。`isApprovalStop` に足し、承認待ちの 402 は記録してから保留 (design.md 3 章・3.1)
- [x] 1.6 `internal/app/approvals_read.go`・`internal/store` の `ApprovalNames`・`internal/tui/approval.go`・`internal/webui/screens.go`: 作成の行の詳細に種類とフィールドの名前・値の表示 (design.md 4.4)
- [x] 1.7 `internal/mcpserver/io.go`・`tasks.go`・`allow.go`: `CreateTaskInput` の 2 つの引数、`FieldError` の欄名、カスタムタイプの `note`、`--allow-write` で `update_task` の同じ引数の許可に従う (design.md 1.1・1.4)
- [x] 1.8 `internal/cli/write.go`: `--type`・`--field` (`StringArray`、`=` で分ける) (design.md 1.2)
- [x] 1.9 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/local.md` と `docs/en/` の同じもの (design.md 4.3・5 章)
- [x] 1.10 テスト: design.md 7 章の段 1 の分

## 2. クイック追加の `type:`

- [x] 2.1 `internal/app/quickadd.go`: `type:<種類>` を読む、`QuickAddResult.Subtype`・`CustomType`、読めないときの理由 (design.md 6 章)
- [x] 2.2 `internal/app/tasks.go`: `CreateHereInput` の種類、`internal/tui/write.go`・`subtasks.go`: ステータス行に種類 (design.md 6 章)
- [x] 2.3 `internal/cli/write.go`: `--quick` の結果に種類
- [x] 2.4 文書: `docs/tui.md` (クイック追加)・`docs/cli.md` と `docs/en/` の同じもの
- [x] 2.5 テスト: design.md 7 章の段 2 の分
- [x] 2.6 `internal/cli/write.go`: `task due <gid> <日付|"">` (`--start` も)・`task type` の `--start` (#278 で約束した、期日だけを変えるコマンド)。文書は `docs/cli.md`・`docs/en/cli.md`

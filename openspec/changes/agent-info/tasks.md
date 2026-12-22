# タスク

設計のレビューと、利用者の確認の後に実装する。3 段で、段ごとに担当を替えてよい (互いに頼らない。順は 1 → 2 → 3。MCP の説明の文字数だけは前の段の残りを使う)。TUI の整理 (#326) と並行して進め、同じ版に入れる (承認の一覧の `describeApprovals` の問い合わせ回数は、そちらで直す)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。store のテストは `storefile`、偽 Asana は `fakeasana`。文書は日本語版と `docs/en/` を同じコミットで。マイグレーションは無い。

## 1. まとめの中の追記 (#337、design.md 2・7・8 章)

- [x] 1.1 `internal/app/fieldchange.go`: 区切りの引数を読む関数を `internal/mcpserver/fieldconfirm.go` の `appendSeparator` から移し (文の組も)、単独の `update_task` もこれを使う
- [x] 1.2 `internal/app/batch.go`: `batchUpdateArgs` に `append_custom_fields`・`append_separator`。`(*batchCheck).update` で `ResolveAppends`・`CheckFieldsOnce`・`PlanFields`、`$ref` は `tBatchRefFields` を両方の名前の文にして断る、`needOK`、変えるものがあるかの確かめ
- [x] 1.3 `batchCheck` にタスクと欄の gid ごとの仮の状態 (2.2 の表)。`batchStep` は確かめた欄の gid を持ち、`(*Batch).write` は gid で引き、違う欄に当たれば断る (`custom_fields` も)
- [x] 1.4 `(*Batch).Run`: 終わりの `ApprovalSeqs` が空なら `ApprovalID` を空、`ReasonKept` を `false` に
- [x] 1.5 `app.BatchCheck.Appends` と、`internal/mcpserver/batch.go` の `batchAllow` で `fieldValuesAllowed(c.Fields, c.Appends)`
- [x] 1.6 `write_batch` の説明 (7 章の段 1)、`internal/cli/batch.go` のヘルプ、`internal/cli/agentguide.go` のまとめの行
- [x] 1.7 文書: 8 章の `mcp.md`・`cli.md`・`agents.md` のまとめの所と `docs/en/`
- [x] 1.8 テスト: design.md 9 章の 1〜5

## 2. 承認の一覧と要約 (#338、design.md 3・4・7・8 章)

- [x] 2.1 `internal/domain/approval`: `SummaryOf` を欄が先の形に (4 章の長さの決まり)。欄の言葉を返す関数
- [x] 2.2 `internal/store/approvals.go`・`approvals_edit.go`: `finishQueueTx` と `summarizeApprovalTx` の要約の計算を 1 つの関数に。`changeWords` を欄の名前の一覧に
- [x] 2.3 `internal/readmodel/approval_read.go`: `ApprovalListItem`・`ApprovalChange`・`ApprovalChangeField`。`ApprovalList.Approvals` の型を替える (`ApprovalItem` には足さない)。`before` の「省く」と `null` を分ける (`any` の `omitempty` は `null` も消すので、`*any` など)。MCP の出力の型でも通ることを確かめる
- [x] 2.4 `internal/store/approvals_list.go` (新規): `ApprovalListOps` (outbox を 1 回、無いものの `result` を 1 回) と、カスタムフィールド・セクション・親の名前をそれぞれ 1 回で引く関数。`internal/app/approvals_decide.go` のポートに足す
- [x] 2.5 `internal/app/approvals_list.go` (新規): `changes`・`target_gids` を作る (3.2 の表。値は payload と `approvalBefore` から)。`approvals_read.go` の `ListView` から呼ぶ
- [x] 2.6 `internal/cli/approval_read.go`: `printApprovalList` の型。`list_approvals` の説明 (7 章の段 2)
- [x] 2.7 要約の並びを見ている今のテスト (tui・webui・cli・mcpserver・store) を直す
- [x] 2.8 文書: 8 章の `mcp.md`・`cli.md` の一覧の所と `docs/en/`
- [x] 2.9 テスト: design.md 9 章の 6〜9

## 3. 同期の新しさ (#339、design-sync.md、design.md 7・8 章)

- [x] 3.1 `internal/store/sync_state.go`: `keyProjectTasksSynced`・`keyLastSkipped`、時刻の読み書き、`SetLastSyncAt` を飛ばした一覧も受けて 1 つのトランザクションで書く形に、`FetchCompleted` の分を足す関数。`internal/sync/ports.go`
- [x] 3.2 `internal/store/write.go` の `projectKeys` と `desk_links_sync.go` の片付けにキーを足す
- [x] 3.3 `internal/sync/events.go`: `projectEvents` に、読み残しがある印
- [x] 3.4 `internal/sync/lazy.go`: `pullProject` で 5.2 の表のとおりに時刻と token を決めて `pull` に持ち、`finishPull` で Events の token を保存したあとに書く。覚えた値は、`Run`・`OpenProject` が push のロックを取った**あと**に読む (前に読むと、待つ間に別のプロセスが終えた同期の token と合わない)。`FetchCompleted` の飛ばした分。`sync.go` の `run` の終わり
- [x] 3.5 `internal/readmodel/projects.go`: `ProjectView.TasksSyncedAt`・`Stats.Skipped` (`omitzero`)。`internal/store/read.go` の `ListProjects` (5.3 の省く条件)・`store.go` の `Stats`
- [x] 3.6 `internal/cli/sync.go` の `sync status` の文字の出力。`internal/mcpserver/io.go` の `SyncStatusOutput`・`server.go` の `status`。`list_projects`・`sync_status` の説明 (7 章の段 3)
- [x] 3.6b 取りこぼしの修正 (design-sync.md 5.4): 名前の出たタスクに取れないものが残ったら、Events の新しい token を保存しない。取れた分は反映し、1 時間ごとの取り直しでも残れば全部取り直す
- [x] 3.7 文書: 8 章の `sync.md`・`mcp.md`・`cli.md` と `docs/en/`
- [x] 3.8 テスト: design.md 9 章の 10・11

## 4. 片付け

- [ ] 4.1 archive (`OPENSPEC_TELEMETRY=0 openspec archive agent-info -y`)、`write-approval`・`sync-pull` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

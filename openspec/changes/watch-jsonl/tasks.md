# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`、Asana は `fakeasana`。

## 1. 段 1: `asagao watch` (ローカルの分) (design.md)

- [x] 1.1 `internal/cli/desk_activity.go`: `printLocalActivity` から 1 行を書く部分を `writeActivityLine` として分ける (`local activity` の出力は変えない)
- [x] 1.2 `internal/cli/watch_state.go` (新): `--state` の読み書き (design.md 4 章: JSON・数字だけのファイル・知らない鍵を残す・一時ファイルと rename・`0600`・4 KiB・`<file>.lock` の flock)
- [x] 1.3 `internal/cli/watch.go` (新)・`text_watch.go`・`root.go`: `watch` (`--jsonl`・`--after`・`--state`・`--interval`・`--once`)。待つ繰り返し (design.md 5 章、`Query.DeskRev`・`Query.LocalActivity`)、`gap` の行、signal、書けないときは保存しない、続けての失敗で終わる。待ちと時計はテストで差し替えられるように
- [x] 1.4 `internal/cli/agentguide.go`: 1 行
- [x] 1.5 文書: `docs/cli.md`・`docs/local.md`・`docs/agents.md` と `docs/en/` (design.md 7 章)
- [x] 1.6 テスト: design.md 10 章の 1〜9

## 2. 段 2a: Asana の変更の記録 (design-asana.md 2・3 章)

- [ ] 2.1 `internal/store/schema.go`: 移行 (`asana_changes`、`tasks.local_sent_at`・`tasks.pulled_at`)
- [ ] 2.2 `internal/store/asana_changes.go` (新): 記録・古い行を消す・`AsanaChangesAfter` (`gap` は `MIN(id) - 1`)。`write.go` の `UpsertPulledTasks` (前後の比べ方・比べる項目・跳ね返りの抑え、design-asana.md 3 章)。`discard.go` の `recordDiscard` から `write_dropped` (外すもの)。`DeleteGoneTasks` から `task_removed`。`SetMeGID` で me が変わったら空に
- [ ] 2.3 `internal/store/outbox.go`・`outbox_send.go`: `CompleteOp`・`CompleteComment`・`CompleteCreate` と同じトランザクションで `local_sent_at`
- [ ] 2.4 `internal/sync`: `Puller.run` の中の取り込み (`lazy.go` の `upsert`・`events.go` の `applyEvents`) だけを `UpsertPulledTasks` に。`OpenProject`・`FetchCompleted` も `Puller.upsert` を通るので、記録するかを `pull` (`pl`) に持たせ、`run` の分だけ記録する。錠は変えない
- [ ] 2.5 `internal/app`: `Query.AsanaChanges` と型
- [ ] 2.6 テスト: design-asana.md 10 章の 1〜8

## 3. 段 2b: 入り口と文書 (design-asana.md 3.1・3.2・4・6 章)

- [ ] 3.1 `internal/cli/watch.go`: `--sync` (5 分〜24 時間)・`--source`・`--after-asana`、`--state` の `asana`、`asana_changes` の読み
- [ ] 3.2 `internal/cli`: `task changes`
- [ ] 3.3 `internal/mcpserver`: `list_task_changes` (`readTools`・`toolnames.go`・`hook_prefix_test.go`・instructions に 1 行。`LocalOnlyHookRules` には足さない)
- [ ] 3.4 文書: `docs/sync.md` (記録・漏れる場合・送信の遅れ)・`docs/cli.md`・`docs/mcp.md`・`docs/agents.md` と `docs/en/`
- [ ] 3.5 テスト: design-asana.md 10 章の 9・10
- [ ] 3.6 archive (`OPENSPEC_TELEMETRY=0 openspec archive watch-jsonl -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

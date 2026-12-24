# タスク

設計が承認されて main に入ってから始める。**1 段 = 1 PR** (ブランチは `outbox-core-1`、`outbox-core-2a` …)。順番と、並行してよい段は design.md 1 章。マイグレーションは無い。本物の store・Asana は使わない。

どの段も共通:

- 先に「今の動きを固定するテスト」を別のコミットで足し、今のコードで通してから直す。
- design に「変える」と書いたもの以外の期待値を変えない。変えたくなったら、止めてリーダーに知らせる。
- テストとレビューの両方を呼ぶ。レビューの観点に、二重送信と承認の安全を入れる。
- 文書 (`docs/`) は使い勝手が変わらないので触らない。`docs/design/` に関数の名前が出ていれば、その段で直す。
- 仕様の archive は、3 と 6b のうちあとに入る PR で 1 回だけ行う。CLAUDE.md は「同じ PR 内でアーカイブまで」だが、`openspec archive` は変更をまるごと移すので、段ごとにはできない。それまでは、変わった動きは `openspec/changes/outbox-core/specs/` にある。

## 1. 状態の型と、行を選ぶ条件 (design-state.md 1・3 章)

- [x] 1.1 テスト: `store/outbox_moves_test.go` (状態の総当たり)、`store/outbox_states_test.go` (条件の総当たり)、`app/approvals_midsend_attack_test.go`・`ghsync/push_midsend_attack_test.go` (送っている途中で承認が止まる場面)。再現しなかった項目があれば design-state.md 2.3 を直す
- [x] 1.2 `domain/outbox/state.go` (新規): `State`・`States`・`StateSet` と名前の付いた集合。`outbox.go` の定数を移し、`Op.State` の型を変える
- [x] 1.3 型に合わせる: `store/outbox.go`・`outbox_send.go` の別名、`readmodel/sendonly.go`、`app/outbox.go` の `StateError`、`app/sendonly.go`、`ui/format/format.go`、`tui/unsent.go` ほか
- [x] 1.4 `store/outbox_states.go` (新規): `stateSQL`。`approvals.go` の `stateIn` を集合を受ける形に。design-state.md 1.1 の表の場所を全部置き換える
- [x] 1.5 `archtest/outbox_state_test.go` (新規): 状態との比べを止める。別の表の例外と、使われていない例外を見つける検査

## 2a. 移り変わりの表と Asana の行 (design-state.md 2 章)

- [x] 2a.1 `domain/outbox/moves.go` (新規): `Event`・`Next` と、全部のマスのテスト
- [x] 2a.2 `store/outbox_move.go` (新規): `opCols`・`moveOpTx`
- [x] 2a.3 `store/outbox_send.go`: `BeginSend`・`ReleaseNotSent`・`ReleaseOp`・`MarkOpVerify`・`ClearVerify`・`recoverInterrupted`・`CompleteCreate`。`store/outbox.go`: `MarkOpConflict`・`MarkOpFailed`・`retryOpTx`・`keepLocalTx`。`store/approvals_send.go`: `finishSentTx`
- [x] 2a.4 `store/outbox.go` の `saveOp` が表を通る形に。`saveOpAs` を足し、`customtypes_write.go` `withdrawType`・`task_dates.go` `WithdrawStartOn`・`create_fields_withdraw.go` `WithdrawCreateFields`・`CompleteCreate`、`store/gh_send.go` `GitHubCreateMade` が使う (`GitHubCreateMade` も 2a で直す。残すと、Issue ができたことを記録できない)。競合を元の値に戻す編集 (`outbox.Fold`) が今と同じになることをテストで見る
- [x] 2a.5 `ClearVerify` が消せたかを返す (`sync/ports.go` の `PushStore`)。`sync/push.go` の `pushEntry` は、消せなければ送らない
- [x] 2a.6 `archtest`: `UPDATE outbox` の `state =` を止め、2b で直すファイルを許可リストに
- [x] 2a.7 design-state.md 2.4 の確かめ (仮のコミット) の結果を PR に書く

## 2b. GitHub の行と承認 (design-state.md 2 章)

- [x] 2b.1 `store/gh_push.go`: `BeginGitHubSend`・`ReleaseGitHubOp`・`MarkGitHubOpVerify`・`MarkGitHubOpConflict`・`MarkGitHubOpFailed`。`store/gh_send.go`: `BeginGitHubCreate`。`store/gh_outbox.go`: `queueGitHubFieldTx`
- [x] 2b.2 `domain/approval/moves.go`・`store/approvals_move.go` (新規): 承認の表と `moveApprovalTx`
- [x] 2b.3 `store/approvals_send.go`: `ApproveApproval`・`stopApprovalTx` (sending だった行の印)・`DiscardApproval`・`SettleApprovals`。`store/approvals_batch.go` `abandonApprovalTx`、`store/parent_moves.go` `withdrawDelete`
- [x] 2b.4 `ghsync/push.go` `sendBatch`: 断られたプロジェクトの行を先に全部失敗にし、そのあと残りを `BeginGitHubSend` する (design-state.md 2.3 の 13)
- [x] 2b.5 `archtest` の許可リストを空にし、`UPDATE approvals` の `state =` も止める。2a.7 と同じ確かめ
- [x] 2b.6 `sync/push.go` `handleError`: 5xx が上限 (`maxSendAttempts`) まで続いて failed にする作成・コメントに `verify` を付ける (design-state.md 2.3 の 14)。承認し直すと二重になることは、再現テスト (`app/approvals_giveup_attack_test.go`) で確かめた。付けるのは承認の行だけ

## 3. push の 1 件 (design-push.md)

- [x] 3.1 テスト: `sync/push_outcomes_test.go` (1 件の送信の総当たり)
- [x] 3.2 `sync/reconcile.go` か `push_entry.go` に `lookKind`・`lookResult`・`lookOf` とその表のテスト
- [x] 3.3 `sync/push_entry.go` (新規): `entryPass` と `entry`・`begin`・`look`・`send`。`push.go` の `pushOps`・`batch.go` の `pushBatch`・`push_only.go` の `onlyPass.send` を合わせる
- [x] 3.4 `withdrawal`: 5 つの型、`handleOutcome`、`approval_send.go` の `isApprovalStop`
- [x] 3.5 `begin` の読み直し (design-push.md 2.1 の 8)、`store` の `CancelSend` とテスト
- [x] 3.6 `sync/audit.go` `auditedPushStore`: `MarkOpFailed`・`MarkOpConflict` で行が動かなかったとき (もう `sent` など) は、記録に失敗・競合を書かない

## 4a. 承認の編集: 関係 (design-edit.md 2 章)

- [x] 4a.1 テスト: 直せる全部の種類で、編集して戻すと元どおり
- [x] 4a.2 `store/entry_editors.go` (新規): `entryEditor`・`registerEditor`・決まった形の `refresh`・当て直しの表 (`approvals_send.go` の `undoApprovalOpsTx` と `reapplyTaskTx` が使う)
- [x] 4a.3 `store/tags.go` から `applyTagTx` を取り出す。`tags.go`・`relations.go`・`dependencies.go` に 8 種類の登録。`approvals_edit_fields.go` の関係の枝を消す

## 4b. 承認の編集: タスクの欄・フィールド・移動・親・文

- [x] 4b.1 `customfields.go`・`order.go`・`taskops.go`・`outbox_local.go`・`comment_edits.go` に登録
- [x] 4b.2 `approvals_edit_fields.go` の `applyEntryTx`・`refreshEntryTx`・`checkEntryTx` の `switch` を消す

## 4c. 承認の編集: プロジェクトなどと GitHub、domain の一覧

- [x] 4c.1 `project_fields.go`・`project_brief.go`・`section_ops.go`・`sections.go`・`tag_ops.go`・`field_ops.go`・`my_sections.go`・`time_entries.go`・状況報告・`gh_*.go` に登録。`approvals_edit_objects.go` の `switch` を消し、登録の無い種類をエラーに
- [x] 4c.2 全部の種類の `DocFields`・`AddableFields`・`Removable`・`TypeOf` を固定するテスト → `domain/approval/fields.go` を `kindSpec` の 1 つの表に
- [x] 4c.3 `TargetIsTask` を `outbox.SubjectOf` から求め、TUI と web の足す一覧をテストで見る

## 5. 承認の編集の値の読み取り (design-edit.md 4 章)

- [x] 5.1 テスト: 全部の種類 × 直せる欄で、今の値の表
- [x] 5.2 `domain/approval/fields.go` に `HasField`。`app/approvals_edit_values.go` (新規): `valueReaders`。`app/approvals_edit.go` の `editField` を短くし、知らない欄をエラーに

## 6a. タスクの編集を 1 トランザクションに (design-task.md 2 章)

- [ ] 6a.1 テスト: 全部の引数を渡したときに積まれる行の表
- [ ] 6a.2 store の関数を分ける: `tags.go`・`names.go`・`relations.go`・`dependencies.go`・`customfields.go`・`field_ops.go`・`read.go` の `FirstSection`
- [ ] 6a.3 `readmodel` の `TaskEdit`、`store/task_edit.go` (新規) の `EditTaskLocal`、`app` のポート
- [ ] 6a.4 `app/task_edit.go` (新規) の `Tasks.Edit`。`app/update.go` の `updateInAsana`・`app/relations.go` の `Apply` を寄せる
- [ ] 6a.5 `mcpserver/tasks.go` の `updateTask`・`updateDeskTask`、`app/batch.go` の `Batch.write` の update を `Tasks.Edit` に
- [ ] 6a.6 テスト: 途中で断られたら何も残らない (MCP・まとめ書き・CLI)、接続 1 本の store、確認札が必須のとき

## 6b. まとめ書きの 1 件の型 (design-task.md 3 章)

- [ ] 6b.1 テスト: 5 種類の件を含む札の文字列を固定
- [ ] 6b.2 `app/batch_ops.go` (新規): `batchOp`・`refs`・5 つの型と登録。`app/batch.go` の `batchStep`・`write`・`batchCheck` の種類ごとの関数を移す

## 7. 3 と 6b のうち、あとに入る PR で

- [ ] 7.1 `OPENSPEC_TELEMETRY=0 openspec archive outbox-core -y`。`outbox-push` の `## Purpose` のファイルの一覧を直し、`npm run spec:index` の差分を含めて別のコミットに

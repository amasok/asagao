# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替え、1 つの PR に入る大きさにする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。信用できない入力 (理由・まとめの引数・エディタの値) を扱うので、どの段もレビューにセキュリティの観点を入れる。

## 1. 記録とまとめの中身 (store・app。design.md 2・4 章、design-batch.md 2.3〜5 章、design-edit.md 4 章)

- [ ] 1.1 `internal/store/schema.go`: 移行 (`approvals.rationale`・`edited_by`・`edited_at`・`edits`、`desk_activity.approval_edited`)。番号はリーダーに確かめる
- [ ] 1.2 `internal/domain/approval`: `CheckRationale` (2,000 文字・20 行・断る文字、何文字目かを言う断りの文)、`MaxBatch = 50`、`Summary` に「ほか N 件」(`approval.go`)。`ValidRef` (`^[a-z][a-z0-9_]{0,15}$`)
- [ ] 1.3 `internal/store/approvals.go`: `SetApprovalRationale` (Queue の ctx・封の前・自分の承認だけ)、`AbandonApproval` (同じ条件で、行を消してキャッシュを戻し承認の行も消す。`DiscardApproval` の行を消す部分を共通にする)。`finishQueueTx` の要約に対象の数
- [ ] 1.4 `internal/store/approvals_view.go`: `listApprovals` に `ops`・`has_rationale`・`edited`、`GetApproval` に `rationale`・`edited_by`・`edited_at`・`edits` (`termsafe.Unmarshal`)。`internal/readmodel/approval.go`・`approval_read.go` の項目
- [ ] 1.5 `internal/store/approvals_note.go`: `approvalNote` に `edited`、`logApprovalTx` で `desk_activity.approval_edited`。`internal/store/desk.go` の `DeskActivityAfter` と `readmodel` の行に `edited` (omitempty)
- [ ] 1.6 `internal/app/batch.go` (新): `Batch.Run(ctx, BatchInput)` — 前もっての確かめ (2.3 の表、`internal/dates`、キャッシュの対象、ワークスペース 1 つ、`desk:`・GitHub を断る)、`$ref` の置き換え、今のユースケース (`CreateTask`・`UpdateTask`・`Move`・`SetParent`・`AddComment`) を同じ ctx で順に、承認が要るときの `AbandonApproval`、要らないときの途中までの答え、`dry_run` の予定と `require_confirm` のまとめの `confirm`
- [ ] 1.7 `internal/app/approvals_read.go`: `Show`・`approvalOpView` に `rationale`・`edited`・欄ごとの `agent_after`・外した変更
- [ ] 1.8 テスト: design.md 7 章の 1〜5 の store・app の分 (全部か無し、`ref`、51 件、理由の断る文字、出来事に理由が出ない)

## 2. エージェントの入り口と見せ方 (MCP・CLI・TUI と web の表示・文書。design-batch.md 2・6・7 章)

- [ ] 2.1 `internal/mcpserver/batch.go` (新): `write_batch` (`WriteBatchInput`・`WriteBatchOutput`、`--read-only` で出さない)。`audit.go` の `remoteWriteTools`・`dryRunTools` に足す。`approval.go` の `markAwaiting` を答えに、`approvalInstructions` と道具の説明に一文。`approvals.go` の `get_approval` の説明
- [ ] 2.2 `internal/cli/batch.go` (新): `asagao batch run --file --reason --reason-file --dry-run --json` (1 MiB の `io.LimitReader`、`--file -` と `--reason-file -` の同時を断る)。`annWrite: remote`。`internal/cli/approval_read.go` の `printApproval` に理由の枠・`(AI: …)`・外した変更、`printApprovalList` に件数
- [ ] 2.3 `internal/tui/approval.go`: `approvalScreenLines` の先頭に理由の枠 (`visible`、各行に `│ `、折り返しにも)、件数、変更の番号 `[n]` (`approvalEntryLines`)。`approvalItemLines` の件数と理由の 1 行 (高さ 30 以上)。`internal/tui/approvalsplit.go`: 下の枠の理由を 3 行まで
- [ ] 2.4 `internal/tui/approval.go`: `failed`・`held` の「送った n/m」(一覧と全画面)
- [ ] 2.5 `internal/webui/screens.go`・`assets`: 理由の枠、件数、変更の番号 (エスケープと見える形の置き換え)
- [ ] 2.6 `internal/cli/agentguide.go`: `write_batch`・`batch run` と `get_approval` の `edited` の案内。文書: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と `docs/en/`
- [ ] 2.7 テスト: design.md 7 章の 1〜5・10 の入り口の分 (MCP と CLI の同じ入力で同じ承認、理由の枠、`--read-only`)

## 3. 書き換えと外す (store・app・TUI・web・文書。design-edit.md)

- [ ] 3.1 `internal/store/approvals_edit.go` (新): `EditApprovalEntry`・`ExcludeApprovalEntries` (人の入り口の ctx だけ、状態・封・指紋・送った行・積み重なりの確かめ、`edits` への写し、キャッシュの当て直しと戻し、`op_count`、要約と指紋)。`approvals_stack.go` の `fieldKeys` を使う確かめ。監査の `queued` の行
- [ ] 3.2 `internal/app/approvals_edit.go` (新): `Approvals.Edit`・`Exclude`・`ExcludeClosure` (外す行の広げ方)、`EditDoc` の確かめ (`richtext`、上限、`task.CheckMilestoneStart`、`internal/dates`)
- [ ] 3.3 `internal/tui/approval_edit.go` (新): `e`・`x` の番号の問い、エディタのファイル (`edit.go` の `taskDoc`・`parseTaskDoc`・`writeTemp` を使う、256 KiB)、確かめの 1 行。`approval.go` の `handleApprovalScreenKey`・`handleApprovalKey` にキー、`onApproved` と同じく変わったときの読み直し
- [ ] 3.4 `internal/tui/approval.go`・`approvaldiff.go`: `fieldChanges` に `✎` と AI の値、`v` で「AI の文 → 書き換えた文」の差分、指紋の行の「書き換えで変わりました」、一覧の `✎`
- [ ] 3.5 `internal/webui/screens.go`・`assets`: `✎` と AI の値、外した変更
- [ ] 3.6 文書: `docs/tui.md`・`docs/local.md` (`edited` の項目)・`docs/agents.md` と `docs/en/`
- [ ] 3.7 テスト: design.md 7 章の 6〜9
- [ ] 3.8 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-edit-batch -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

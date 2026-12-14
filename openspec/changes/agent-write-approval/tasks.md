# タスク

設計のレビューと、利用者の確認の後に実装する。5 つの段に分け、1 段 = 1 PR、段ごとに担当を替える。どの段も `approval = "off"` (既定) で今のテストがそのまま通り、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。段 1 だけでは承認待ちを捨てる手段が無いので、段 1〜2b は同じリリースに入れる。新しい文言は `internal/i18n` の組で書く。テストの偽 Asana は `fakeasana`、store は `storefile`。

## 1. 積む (送らない)

- [ ] 1.1 `internal/settings/settings.go`: `WriteConfig.Approval string` (`toml:"approval"`)、`WriteConfig.OthersCanWrite bool` (`toml:"-"`)。`internal/config/config.go`: `validate` で `off`・`required`・`""` 以外を誤りに、`Load` で他人が書けるファイルなら `Write.OthersCanWrite = true` (design.md 2 章)
- [ ] 1.2 `internal/wire/wire.go`: `reloadApproval() (bool, error)`、`app.Ports.ApprovalRequired`。`internal/app/usecases.go`: `(*UseCases).ApprovalRequired()`
- [ ] 1.3 `internal/domain/approval` (新): 状態の定数、`ApprovedBy`、`NewID(io.Reader)`・`ValidID` (`apv_…` と `apv_…#<seq>`)、`Decision` と `WithDecision`・`DecisionFrom`、`Fingerprint(account, []FPRow)` (design.md 6.1)、`Summary` (6.3)
- [ ] 1.4 `internal/store/schema.go`: 移行 36 (design.md 3.2 の SQL)。`internal/domain/outbox/outbox.go`: `StateAwaitingApproval`・`StateSent`、`Op` に `ApprovalID`・`ApprovalSeq`・`Approved`・`Signature`。`internal/store/outbox.go`: `opColumns`・`scanOp` に 4 列
- [ ] 1.5 `internal/store/approvals.go` (新): `createApprovalTx`・`finishQueueTx` (要約と指紋)・`SealApproval`・封の時間切れ。`saveOp`: `ErrApprovalUndecided` (design.md 3.1 の条件)、`Queue` なら `awaiting_approval` と `approval_id`・`approval_seq`、封の後・`awaiting_approval` でない承認への追加を断る。`upload_attachment` に元の場所・大きさ・SHA-256 (`internal/store` の `UploadAttachmentLocal`)
- [ ] 1.6 関所と探し方 (design.md 3.3): `guardRows(ctx, tx, rows)` を `saveOp`・`deleteOps` (`payload_match.go`)・`dropQueued`・`dropQueuedOp`・`dropQueuedWhere` (`audit.go`)・`discardLocalTask` (`outbox.go`) ほか、`grep -n "FROM outbox\|UPDATE outbox\|DELETE FROM outbox" internal/store` で洗った行を変える道すべてに。`foldScope(ctx)` を `findUpdateOp`・`findOp`・`findMoveOp`・`findUnsentCreate`・`cancelUnsentTag` (`tags.go`)・`relations.go`・`dependencies.go`・`unsentCreate` (`comment_edits.go`) ほかの探し方に。`Queue` の ctx で人の未送信の作成と手元のサブタスクを消す道 (`deleteLocalTask`・`taskops.go`) を断る
- [ ] 1.7 送らない・数えない (design.md 3.4): `OutboxCounts`・`AsanaOutboxCounts`・`ListOps` から承認の行を外し、`ApprovalCounts` を足す。`FitQueuedRichText`・`PendingNotificationMarks` が承認の行を飛ばす。`internal/ghsync/push.go` が `approval_id <> ''` の行を送らずに承認を held にする
- [ ] 1.8 入口: `internal/mcpserver/audit.go` の `auditCall` (呼び出しのたびに `Decision`、終わりに封)、`internal/mcpserver/server.go` に `RequireApproval`・`approvalRequired()`、`internal/cli/mcp.go` に `--require-approval`。`internal/cli/audit.go` の `startAudit` (同じく。required なら書き手によらず Queue)。required のとき `resolve_outbox` (`mcpserver/server.go` の `resolveOutbox`) と CLI の `outbox resolve|retry|discard` (`cli/write.go`) を断る
- [ ] 1.9 直に書く道 (design.md 3.5): `internal/app/remote.go` の `remotePort` の書き込みの関数に `approvalFree(ctx)`。`internal/cli/api.go` の `runAPI`
- [ ] 1.10 応答: `internal/mcpserver/io.go` の `WriteOutput` (`sent_to_asana` を返す道具の応答も) に `awaiting_approval`・`approval_id`・`fingerprint`、`server.go` の `pushReport` (design-read.md 1 章)。CLI の書き込みのコマンドの 1 行。MCP の instructions と道具の説明 (`register.go`、design-read.md 4 章)
- [ ] 1.11 テスト: 受け入れ条件 1・6 の `confirm` の分・8・9・10。決めていない書き込みの断り (Who が `mcp:*` で Decision なし)、spec の「人の未送信の行を打ち消さない」「人が作った未送信のものを消さない」「呼び出しの途中」、関係・依存の打ち消し、`resolve_outbox` と CLI の outbox の断り、直に書く道の断りと、同じ呼び出しの中の読み取りと push は通ること

## 2a. 承認して Asana に送る (画面なし)

- [ ] 2a.1 `internal/approvalkey` (新、yugao の `internal/approvalkey/approvalkey.go` を写す。リポジトリの中の確かめは要らない): `New(path)`・`Sign`・`Verify`・`Check`・`Revoke(id)`・`Revoked(id)`、`os.Link` で置く、取り消しの一覧の時刻と 90 日の整理 (design.md 6.4)。`internal/xdg` に置き場所
- [ ] 2a.2 `internal/domain/approval`: `SignedMessage(row)` (6.2)、写し `Approved` の型と JSON
- [ ] 2a.3 `internal/sync/approval_read.go` (新): `approvalReaders` (design-send.md 2 章の Asana の分)。足りない読み (`GET /stories/{gid}` ほか) は `internal/asana` に
- [ ] 2a.4 `internal/app/approvals.go` (新): `Approvals` の `Prepare`・`Approve`・`Discard` (design.md 4 章)。`internal/store/approvals.go`: `ApproveTx`・`DiscardApprovalTx` (残った行の当て直し)・`HoldApproval`・`FailApproval`・`CompleteApprovedOp`・`SettleApprovals`
- [ ] 2a.5 `internal/sync/push.go`: `pushEntry` に `checkApproved` (design-send.md 1.1)、失敗の扱い (1.4)、書き換えて送り直す道を held に (1.2)、`batchGroup`・`sendAlong` から外す、送れた後の読み直しと行の取り消し、パスの終わりの `settleApprovals` (1.3)
- [ ] 2a.6 `internal/archtest`: `Approvals.Approve`・`Discard` を呼ぶのは `internal/tui` だけ
- [ ] 2a.7 テスト (`Approvals` を `tui` の ctx で直に呼ぶ): 受け入れ条件 2・3・4・5。2 行の承認がどちらも送られて `done`、送り済みの行・済んだ承認を書き戻しても送らない、記録の無い `approval_id` → failed、鍵の置き場所 (リンク・0644・他人の持ち物・31 バイト)、行を足した・写しと違う → held、5xx は pending のまま・404 は failed、画面と中身が違えば承認しない、`tui` 以外の `Approve` を断る、`place='github'` を含む承認を断る、添付の差し替え → held

## 2b. TUI の承認の画面

- [ ] 2b.1 `internal/tui`: 状況の行の数 (`marks.go`)、outbox の画面 (`write.go` の `overlayOutbox`) の「承認待ち」の段と `tab`、中身の画面 (`approval.go` 新、欄・本文・汎用の 3 つの形)、`a`・`d`・`space`・`enter`、承認の後の push と結果、タスクの印 `⏳` (design-tui.md 1〜5 章)
- [ ] 2b.2 承認待ちの欄の編集を base から始める (design-tui.md 6 章、`internal/tui` の編集の入力欄と `app` の書き込み)
- [ ] 2b.3 テスト: 画面の文字が termsafe を通ること (制御文字・双方向の文字)、長い本文を切らないこと、`a` で 1 回だけ送られること、捨てると表示が戻り人の値が残ること

## 3. 読む道と文書

- [ ] 3.1 `internal/readmodel/approval.go` (新): `ApprovalItem`・`ApprovalDetail` (design-read.md 2・3 章、`web_path` は `omitempty`)。`internal/store/approvals.go`: `ListApprovals(ctx, all)`・`GetApproval(ctx, id)`。`internal/app/approvals.go`: `List`・`Show`
- [ ] 3.2 `internal/cli/approval.go` (新): `approval list [--all] [--json]`・`approval show <id> [--json]`。`annWrite` なし
- [ ] 3.3 `internal/mcpserver/approvals.go` (新): `list_approvals`・`get_approval` を `--read-only` でも登録 (`register.go`)。説明 (design-read.md 4 章)
- [ ] 3.4 `agent-guide` と docs (design-read.md 5 章、英語版も)。docs/agents.md に残るもの (design-send.md 4 章)
- [ ] 3.5 テスト: 受け入れ条件 6 (`tools/list` とエージェントの CLI に承認・却下が無い)・7 (`approval list --json` の形、`--read-only` の MCP で読める)。読む道が鍵のファイルを開かないこと

## 4. GitHub の行の承認

- [ ] 4.1 `internal/ghsync/push.go`: 1.7 の held をやめ、design-send.md 1.1 の確かめ (読み手は今の先読み)、競合を held に、送った後の読み直しと `settleApprovals`。`push_send.go` の作るもの (`github.create_*`) は before なし
- [ ] 4.2 `internal/app/approvals.go`: `Prepare` の GitHub の行の before、`Approve` の `place='github'` の断りを外す
- [ ] 4.3 テスト (`fakegithub`): `github.set_field` が承認で 1 回送られる。承認の後に値が変われば held

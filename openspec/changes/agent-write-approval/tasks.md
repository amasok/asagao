# タスク

設計のレビューと、利用者の確認の後に実装する。4 つの段に分け、1 段 = 1 PR、段ごとに担当を替える。どの段も `approval = "off"` (既定) で今のテストがそのまま通り、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。テストの偽 Asana は `fakeasana`、store は `storefile`。

## 1. 積む (送らない)

- [ ] 1.1 `internal/settings/settings.go`: `WriteConfig.Approval string` (`toml:"approval"`)、`WriteConfig.OthersCanWrite bool` (`toml:"-"`)。`internal/config/config.go`: `validate` で `off`・`required`・`""` 以外を誤りに、`Load` で他人が書けるファイルなら `Write.OthersCanWrite = true` (design.md 2 章)
- [ ] 1.2 `internal/wire/wire.go`: `reloadApproval() (bool, error)` (読めない・誤り・他人が書ける → true)、`app.Ports.ApprovalRequired`。`internal/app/usecases.go`: `(*UseCases).ApprovalRequired()`
- [ ] 1.3 `internal/domain/approval` (新): 状態の定数 (`awaiting_approval`・`sending`・`done`・`held`・`failed`・`discarded`)、`ApprovedBy` (`user:tui`・`user:web`)、`NewID(io.Reader)`・`ValidID`、`Decision` (`Off`・`Queue{ID, By, Tool}`) と `WithDecision`・`DecisionFrom`、`Fingerprint(account, []FPRow)` (design.md 6.1)、`Summary` (6.3)。`archtest` の domain の決まりを満たす
- [ ] 1.4 `internal/store/schema.go`: 移行 36 (design.md 3.2 の SQL)。`internal/domain/outbox/outbox.go`: `StateAwaitingApproval`、`Op` に `ApprovalID`・`ApprovalSeq`・`Approved`・`Signature`。`internal/store/outbox.go`: `opColumns`・`scanOp` に 4 列
- [ ] 1.5 `internal/store/outbox.go` の `saveOp`: 決めていない書き込みを `ErrApprovalUndecided` で断る (3.1)、`Queue` なら `awaiting_approval` と `approval_id`・`approval_seq`、`approvals` の行を作る (`internal/store/approvals.go` 新: `createApprovalTx`・`finishQueueTx` (要約と指紋))。`approval_id` の違う行の書き換えを `ErrApprovalFold` で断る
- [ ] 1.6 畳み込みを承認の中に閉じる: `foldScope(ctx)` を足し、`findUpdateOp`・`findOp`・`findUnsentCreate`・`findMoveOp` と `outbox*.go` の `state IN ('pending', 'conflict')` で探すほかの探し方すべてに使う (`grep -n "IN ('pending'" internal/store` で洗う)。人の書き込みの base を承認待ちの行の base から取る (`updateTaskLocal`・`currentFields`、design.md 3.2)
- [ ] 1.7 `internal/store/outbox.go`・`outbox_send.go`: `RetryOp`・`ResolveKeepLocal`・keep remote・`DiscardOp` が承認の行を `ErrApprovalRow` で断る。`OutboxCounts`・`AsanaOutboxCounts` から `awaiting_approval` を外し、`ApprovalCounts` を足す。`FitQueuedRichText` が承認の行を飛ばす
- [ ] 1.8 入口: `internal/mcpserver/audit.go` の `auditCall` (書き込みの道具に `Decision` を入れる)、`internal/mcpserver/server.go` に `RequireApproval`・`approvalRequired()`、`internal/cli/mcp.go` に `--require-approval`。`internal/cli/audit.go` の `startAudit` (`annWrite == "remote"` に `Decision`、required なら書き手によらず Queue)。TUI は入れない
- [ ] 1.9 直に書く道: `internal/app/remote.go` の `port()` が `Queue` の ctx を `ErrApprovalDirect` で断る。`internal/cli/api.go` の `runAPI` が required の書き込みを断る (design.md 3.4)
- [ ] 1.10 応答: `internal/mcpserver/io.go` の `WriteOutput` と `SendToAsanaOutput` ほかに `awaiting_approval`・`approval_id`・`fingerprint`、`server.go` の `pushReport` (design-read.md 1 章)。CLI の書き込みのコマンドの 1 行 (`internal/cli/write.go` の書いた後の知らせ)。MCP の instructions と道具の説明 (`internal/mcpserver/register.go`、design-read.md 4 章)
- [ ] 1.11 テスト: 受け入れ条件 1 (`update_task` の `custom_fields`・`completed`・`due_on`、`add_comment` が偽 Asana に何も送らず、`sync` でも送らない)・6 の `confirm` の分・8・9・10。決めていない書き込みが断られること、人の未送信の行と承認待ちの行が畳まれないこと、`resolve_outbox` が承認の行を断ること、直に書く道が断られること

## 2. TUI で承認して Asana に送る

- [ ] 2.1 `internal/approvalkey` (新、yugao の `internal/approvalkey/approvalkey.go` を写す。リポジトリの中の確かめは要らない): `New(path)`・`Sign`・`Verify`・`Check`・`Revoke`・`Revoked` (design.md 6.4)。`internal/xdg` に置き場所
- [ ] 2.2 `internal/domain/approval`: `SignedMessage(row)` (6.2)、写し `Approved` の型と JSON
- [ ] 2.3 `internal/sync/approval_read.go` (新): `approvalReaders` (5.4 の表の Asana の分)。`internal/asana` に足りない読み (`GET /stories/{gid}` ほか) があれば足す
- [ ] 2.4 `internal/app/approvals.go` (新): `Approvals` の `Prepare`・`Approve`・`Discard` (design.md 4 章)。`internal/store/approvals.go`: `ApproveTx` (指紋を作り直して比べ、base・写し・署名・状態を書く)、`DiscardApprovalTx`、`HoldApproval`・`FailApproval`・`FinishApproval`。`Who.By` の確かめ
- [ ] 2.5 `internal/sync/push.go` の `pushEntry`: 承認の行に `checkApproved` (5.1 の 1〜5)、競合を held に、4xx を承認の `failed` に。送れた後の読み直しと `result`・`mismatch`、すべて済んだら `done` と取り消しの一覧 (5.3)。`internal/sync/batch.go` の `batchGroup` は承認の行を batch に入れない (1 件ずつ確かめる)
- [ ] 2.6 `internal/tui`: 状況の行の数 (`marks.go`)、outbox の画面 (`write.go` の `overlayOutbox`) の「承認待ち」の段と `tab`、中身の画面 (`approval.go` 新)、`a`・`d`・`space`・`enter`、承認の後の push と結果 (design-tui.md)。タスクの印 `⏳`
- [ ] 2.7 `internal/archtest`: `Approvals.Approve`・`Discard` を呼ぶのは `internal/tui` だけ
- [ ] 2.8 テスト: 受け入れ条件 2 (1 回だけ送られ `done`、読み直した値)・3 (`mismatch`、再送しない)・4 (署名なし・違う鍵 → `held`)・5 (承認の後に偽 Asana の値を変える → `held`)。鍵の置き場所 (リンク・0644・他人の持ち物・31 バイト)、行を足した・写しと違う・取り消し済み → held、画面と中身が違えば承認しない、`tui` 以外の `Approve` を断る

## 3. 読む道と文書

- [ ] 3.1 `internal/readmodel/approval.go` (新): `ApprovalItem`・`ApprovalDetail` (design-read.md 2・3 章の形、`web_path` は `omitempty`)。`internal/store/approvals.go`: `ListApprovals(ctx, all)`・`GetApproval(ctx, id)`。`internal/app/approvals.go`: `List`・`Show`
- [ ] 3.2 `internal/cli/approval.go` (新): `approval list [--all] [--json]`・`approval show <id> [--json]`。`annWrite` なし (読むだけ)
- [ ] 3.3 `internal/mcpserver/approvals.go` (新): `list_approvals`・`get_approval` を `--read-only` でも登録 (`register.go`)。説明 (design-read.md 4 章)
- [ ] 3.4 `agent-guide` と docs (design-read.md 5 章、英語版も)。docs/agents.md に残るもの (design.md 7 章)
- [ ] 3.5 テスト: 受け入れ条件 6 (`tools/list` とエージェントの CLI に承認・却下が無い)・7 (`approval list --json` の形、`--read-only` の MCP で読める)。読む道が鍵のファイルを開かないこと

## 4. GitHub の行の承認

- [ ] 4.1 `internal/ghsync/push.go`: 承認の行に 5.1 の確かめ (読み手は今の先読み)、競合を held に、送った後の読み直し。`internal/ghsync/push_send.go` の作るもの (`github.create_*`) は before なし
- [ ] 4.2 `internal/app/approvals.go` の `Prepare`: GitHub の行の before (先読み)、`scope = 'github'`
- [ ] 4.3 テスト (`fakegithub`): `github.set_field` が承認待ちに積まれて送られず、承認で 1 回送られる。承認の後に値が変われば held

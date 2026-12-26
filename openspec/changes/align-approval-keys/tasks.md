# タスク

利用者の承認 (`APPROVED`) のあとに、段ごとに 1 人が実装する。1 段 = 1 PR。マイグレーションは無い。本物の store・Asana は使わない (一時の `XDG_*`)。ブランチは `align-approval-keys-1`・`align-approval-keys-2`。design.md は、段に書いた章だけを読む (9・10 章は design-checks.md)。

## 1. 送る `y`・捨てる `x`

- [x] 1.1 `internal/tui/screenkeys.go`: `screenKey` に `setting`、`screenOutbox`・`screenApprovals`・`screenApprovalEdit`・`screenProposals` の行 (design.md 2.1・2.2・2.4・2.5 節。`tCmdExclude` の行を消す)。`screenKeysOf`・`ScreenSettings`・`ScreenKeyNotices` を足し、`commandFor`・`movedScreenKey` (`:` で始まる `moved`) を直す。5・6 章
- [x] 1.2 `internal/tui/activityverbs.go` `screenKeyOf`、`help.go` `helpScreenLines`・`helpRowKeys`・`helpAllLines`、`keymap.go` `DefaultKeys` を `screenKeysOf`・`ScreenSettings` に合わせる
- [x] 1.3 `internal/cli/tui.go`: `runTUI` の名前の検査、`keysCmd` の知らせ。`internal/tui/model.go` の起動のときの知らせ (`KeyConflicts` の隣)。6 章
- [x] 1.4 `internal/tui/approval.go` `handleApprovalScreenKey` (`x`・`u`・`a`・`d`)、`approval_table.go` `handleTableKey` (案内)。5 章
- [x] 1.5 押したままの守り: `internal/tui/waiting.go` に `lastSend`・`sendHeld`、`resetWaiting` で写す。`model.go` `handleKey` で `tooSoon` の前に呼ぶ。`arrive.go` `arriveBefore`。上書きの確かめ: `waitAsk` の `not`、`handleWaitAsk`・`waitAskFooter`、`unsent.go` `askResolve`・`askPicked`。4 章
- [x] 1.6 画面の文: `unsent.go` `unsentKeys`・`unsentFooter`、`proposalverbs.go` `proposalsFooter`、`text_*.go`・`arrive.go`・`internal/app/approvals_edit.go`・`internal/domain/approval/{edit,fields}.go`。7 章の表
- [x] 1.7 文書 (日英): 9 章のうち、`y`・`x` と `[keys]` に当たる所、passkey を消すキー、サイトの `howto.md` (67・68・89 行)、ヘルプの画像
- [x] 1.8 テスト: 10 章の 1〜7・10・11。今のテストのキーを直す (期待する結果は変えない)
- [x] 1.9 確かめ: `gofmt -l ./cmd ./internal`、`go build ./... && go vet ./...`、`go test -race ./internal/tui/ -run 'Approv|Unsent|Outbox|Waiting|Propos|Arrive|Verb|Keys|Help|GH|Snapshot'`、`go test -race ./internal/cli/ -run 'Keys|Lang|Docs'`、`go test -race ./internal/app/ -run 'Edit'`、`go test -race ./internal/domain/approval/`
- [x] 1.10 テストとレビュー (名前を付けないサブエージェント 2 つ。レビューの観点: 3 章の守りが 1 つも緩んでいないこと、押したまま、入力欄の `y`)

## 2. 返事の `r`・会話の一覧の `A`

- [ ] 2.1 `internal/tui/screenkeys.go`: `screenReplies` の `cmdComment` を `{"r", "c"}`、`screenAsk` の `cmdChats` を `{"tab", "A"}`。`verbkeys.go` `verbHomes` の `agent_chats` に `direct: {"A"}`。2.3・2.6 節
- [ ] 2.2 `internal/tui/waiting.go`: `handleWaitingKey` の 4 つのタブに共通の所で `A` (`leaveWaiting` のあと `openChatList("", false)`。`space` の隣)、`waitingFooter` の返事待ちの `r`
- [ ] 2.3 文書 (日英): 9 章の残り (返事待ち・会話の画面・会話の一覧・見張り中のエージェントに頼む・ほかの操作・`docs/local.md`・`howto.md` の 87・90 行)
- [ ] 2.4 テスト: 10 章の 8・9
- [ ] 2.5 確かめ: `gofmt`・`go build`・`go vet`、`go test -race ./internal/tui/ -run 'Waiting|Repl|Chat|Ask|Verb|Keys|Space'`
- [ ] 2.6 レビュー (1 つだけ。カンプとの照合と英語版)
- [ ] 2.7 カンプ (リーダー。9 章の一覧)
- [ ] 2.8 archive (`OPENSPEC_TELEMETRY=0 openspec archive align-approval-keys -y`)。`tui-keys`・`write-approval` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

## MODIFIED Requirements

### Requirement: 入り口ごとの送り方
CLI と MCP (`--pull-only` を除く) は、書き込みのあとすぐに `Syncer.Push` を 20 秒の期限で呼ぶ (MUST)。TUI は書き込みのあと同期全体 (`Syncer.Run`) を頼み、同期中なら終わってからもう一度行う。push のロックが取れないときは 5 秒から倍にして 1 分まで待って試し直す。読み取り専用の MCP サーバー (`--read-only`) は書き込みのツールを出さず、送らない。TUI の `--offline` は送らない。
根拠: cli/write.go:80-89; mcpserver/server.go:720-793; tui/write.go:99-114, :178-190; tui/model.go:393-423, :608-614; TestWriteCommandsOnlineSend, TestWritesOnlineAreSent, TestReadOnlySyncDoesNotSendOutbox; Issue #272 (design.md 3 章)

#### Scenario: 別のプロセスが送信中
- **WHEN** MCP の書き込みのあと、push のロックを別のプロセスが持っている
- **THEN** 書き込みは成功し、`sent` は false、note で送信中だと知らせる (TestPushBusyIsNotOffline)

#### Scenario: 送らないサーバー
- **WHEN** `--pull-only` の MCP サーバーで、オンラインで `add_comment` を呼ぶ
- **THEN** コメントは outbox に積まれ、Asana には要求が届かず、`sent` は false になる

## ADDED Requirements

### Requirement: 取り込むだけの同期は GitHub にも送らない
取り込むだけの同期 (`SyncOptions.PullOnly`、`--read-only` の MCP サーバーの同期を含む) は、Asana の未送信に加えて GitHub の未送信 (`github.set_field`・`github.create_*`) も送ってはならない (MUST NOT)。GitHub の未送信の数は `providers[].push.remaining` に出す。`--read-only` のサーバーでは、Asana につながらないときも GitHub に送らない。GitHub からの取り込みは今と同じに行う。
根拠: 実装で書く (design.md 1.2)

#### Scenario: read-only の sync で GitHub の欄の変更を送らない
- **WHEN** TUI で GitHub の Item の欄を変えた未送信の変更があり、`--read-only` の MCP サーバーで `sync` を呼ぶ
- **THEN** GitHub に書き込みの要求は届かず、変更は outbox に残り、`providers[].push.remaining` が 1 になる

### Requirement: CLI の取り込むだけの同期
`asagao sync --pull-only` は取り込むだけの同期をしなければならない (MUST)。Asana と GitHub の未送信の変更は送らずに outbox に残し、残った数が 1 つ以上なら、送らずに残したことと数を 1 行で出す。`--json` では `push.remaining` に出す。`--full` と一緒に使える。
根拠: 実装で書く (design.md 2 章)

#### Scenario: 取り込むだけ
- **WHEN** 未送信の変更が 2 つある状態で `asagao sync --pull-only` を動かす
- **THEN** 変更は送られずに残り、送らずに残した 2 つのことを 1 行で出し、Asana の変更は取り込まれる

## MODIFIED Requirements

### Requirement: 同期は送ってから取り込む
`Syncer.Run` は、Asana のアカウントを確かめ、push の排他ロックを取り、未送信の操作を送ってから取り込む (MUST)。送るのに失敗したら、取り込まずに止める。取り込みのあと、その間にほかのプロセスが積んだ操作をもう一度送る (catch-up)。取り込むだけの同期 (`PullOnly`。読み取り専用の MCP サーバー、`--pull-only` の MCP サーバー、MCP の `sync` の `pull_only`、`asagao sync --pull-only`) では送らず、未送信の数だけを数える。
根拠: internal/sync/sync.go:110-182, :397-401; internal/mcpserver/server.go:793; TestRunSendsChangesQueuedDuringPull; Issue #272 (design.md 1・2 章)

#### Scenario: 送れなかった
- **WHEN** 同期の最初の push が失敗する
- **THEN** 「未送信の変更を送れませんでした」のエラーで止まり、何も取り込まない

#### Scenario: ほかのプロセスが同期している
- **WHEN** push のロックをほかのプロセスが持っている
- **THEN** `ErrPushBusy` を返し、何も取り込まない (TestRunSkipsWhileLocked)

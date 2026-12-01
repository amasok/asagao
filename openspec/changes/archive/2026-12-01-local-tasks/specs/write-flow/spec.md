## MODIFIED Requirements

### Requirement: プロジェクトの作成とアーカイブはオンラインだけ
Asana のプロジェクトの作成・アーカイブ・メンバーの変更は outbox に積まず、その場で Asana に送る (MUST)。手元だけのプロジェクト (`--local-only`・`local_only`・TUI で「手元に作る」) は Asana に送らないので、オフラインでも作れて、アーカイブもできる。
根拠: cli/project.go:130-230; tui/projects.go:270-280; internal/sync/projects.go; TestProjectCommandsOffline, TestCreateProjectDroppedConnectionPCClockAhead; 手元の部分は実装で書く

#### Scenario: オフラインでプロジェクトを作る
- **WHEN** オフラインで `project create` を実行する
- **THEN** エラーになる (TestProjectCommandsOffline)。outbox に積む経路はコードにない

#### Scenario: オフラインで手元のプロジェクトを作る
- **WHEN** オフラインで `project create メモ --local-only` を実行する
- **THEN** 手元のプロジェクトができ、outbox は変わらない

## ADDED Requirements

### Requirement: 書き込みは gid で手元と Asana に分ける
app の書き込みのユースケースは、対象の gid か作り先が `desk:` なら手元の処理に回し、キャッシュに反映して outbox に積む処理 (`*Local`) には渡さない (MUST)。Asana のタスクを手元のプロジェクトに入れる、手元のタスクを Asana のタスクの親・依存・プロジェクトにする操作はエラーにして、`send_to_asana` か `copy_to_local` を案内する。
根拠: 実装で書く

#### Scenario: 手元のタスクを Asana のプロジェクトへ動かす
- **WHEN** MCP の `move_task` に手元のタスクと Asana のプロジェクトを渡す
- **THEN** `send_to_asana` を案内するエラーになり、手元も outbox も変わらない

### Requirement: 手元の書き込みの知らせ方
手元への書き込みは、CLI の `--json` と MCP で `sent: false`・`local_only: true` を返し、テキストでは「(手元だけ。Asana には送りません)」と出す (MUST)。手元の書き込みのあとに push はしない。CLI の `--dry-run` は、手元の変更を `local_only: true` 付きの `planned` に出す。
根拠: 実装で書く

#### Scenario: CLI で手元に作る
- **WHEN** `asagao task create 手順 --local-only --json` を実行する
- **THEN** `{"task_gid": "desk:…", "sent": false, "local_only": true}` を出し、Asana に問い合わせない

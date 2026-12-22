## MODIFIED Requirements

### Requirement: 飛ばしたプロジェクトを知らせる
飛ばしたプロジェクトは同期の結果 (`skipped`: gid・名前・状態・理由) に入れ、CLI の `sync` (英語)・TUI の状態の行・MCP の `sync` の `note` で、件数と理由を知らせる (MUST)。最後まで終わった同期の `skipped` は `last_sync` と一緒に保存して置き換え、`sync status` と MCP の `sync_status` で同じ形で返す。無ければ `[]`、最後の同期のものか分からなければ項目を省く。後から完了済みを取ったとき (`FetchCompleted`) に飛ばした分は足す。
根拠: ui/format/skipped.go; cli/sync.go; tui/model.go (onSyncDone); mcpserver/server.go (sync); TestSkippedProjects; 保存は Issue #339 (agent-info の design-sync.md 6 章)

#### Scenario: CLI で同期する
- **WHEN** `asagao sync` で 1 つのプロジェクト Work が 403 で飛ばされる
- **THEN** 「Could not sync 1 project (the next sync tries again): Work (no access)」と出る

#### Scenario: 後から読む
- **WHEN** Work が 403 で飛ばされた同期のあとで `asagao sync status --json` を実行する
- **THEN** `skipped` に Work の gid・名前・`403`・`forbidden` がある
- **AND** 次の同期で Work が取れたら `[]` になる

#### Scenario: 途中で止まった同期
- **WHEN** Work を飛ばした同期のあと、次の同期が 401 で止まる
- **THEN** `last_sync` も `skipped` も前のまま

#### Scenario: 前の版が同じ store で同期した
- **WHEN** `skipped` を保存したあと、保存しない版の asagao が同期して `last_sync` だけが進む
- **THEN** `sync status --json` に `skipped` は出ない

## ADDED Requirements

### Requirement: プロジェクトのタスクを合わせた時刻を出す
同期するプロジェクトごとに、タスクを Asana と合わせ終えた取得の始まりの時刻 (Asana の時計) を覚え、`project list --json` と MCP の `list_projects` に `tasks_synced_at` として出さなければならない (MUST)。進めるのは、期間を付けずに全部取ったときと、前に合わせた所から続く差分を最後まで取り込めたとき (変更 0 件も) だけで、飛ばしたとき・差分を読み残したとき・`modified_since` で代えたときは進めない。サブタスクまで取り終えてから書く。タスクが未取得か完了済みをまだ取っていないプロジェクト、更新してから全部取り直していないプロジェクト、Asana のものでないプロジェクトでは項目を省く。
根拠: Issue #339 (agent-info の design-sync.md 5 章)

#### Scenario: 変更が無い同期
- **WHEN** 前の同期で `tasks_synced_at` が付いたプロジェクトに、変更が無いまま同期する
- **THEN** `tasks_synced_at` は `last_sync` と同じ値に進む

#### Scenario: 飛ばされたプロジェクト
- **WHEN** p1 と p2 を同期し、p2 だけが 503 で飛ばされる
- **THEN** p1 の `tasks_synced_at` は `last_sync` と同じで、p2 は前の値のまま

#### Scenario: 飛ばされたあと差分が読めない
- **WHEN** 前の同期で飛ばされた p2 を次に同期し、Events が 5xx で、最後の同期より後に変わったタスクだけを取り直す
- **THEN** p2 の `tasks_synced_at` は進まず、次に Events が読めた同期で進む

#### Scenario: 変わったタスクを取れないまま差分の続きだけが進む
- **WHEN** p1 が飛ばされ、次の同期で差分に出たタスクの取得が 502 になって `modified_since` で代え、その次の同期の差分が 0 件になる
- **THEN** p1 の `tasks_synced_at` はどちらの同期でも進まず、次の全件の同期で進む

#### Scenario: 差分が多すぎて読み切れない
- **WHEN** Events が 1 回の上限 (20 ページ) を超えて残る
- **THEN** `tasks_synced_at` は進まず、残りを読んだ同期で進む

#### Scenario: 完了済みの取得で飛ばされる
- **WHEN** 初めて取るプロジェクトの未完了は取れたが、完了済みの取得が 403 になる
- **THEN** `skipped` に入り、`tasks_synced_at` は出ない

#### Scenario: 更新したばかり
- **WHEN** 前の版で同期した store を、更新してから同期せずに `project list --json` で読む
- **THEN** どのプロジェクトにも `tasks_synced_at` は無い
- **AND** `asagao sync --full` のあとは、取れたプロジェクトに出る

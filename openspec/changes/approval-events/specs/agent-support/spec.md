## ADDED Requirements

### Requirement: Asana の変更の記録をプロジェクトで絞る
CLI `asagao task changes` と `asagao watch` の Asana の分は `--project <名前か gid>` (10 個まで繰り返せる)、MCP の `list_task_changes` は `projects` を受け、`project_gids` に渡したどれかがある行と `op: "gap"` の行だけを返す (MUST)。続きの番号の進め方は `local activity` の `--project` と同じ。
根拠: Issue #292 (design.md 6 章)

#### Scenario: 別のプロジェクトのタスクの変更
- **WHEN** `asagao task changes --after 19 --project 1201111111111 --json` で読み、20 の行は別のプロジェクトのタスクの `task_changed`
- **THEN** 20 の行は返らず、`next_after` は 20 以上になる

### Requirement: 承認の結果を watch で待てることを案内する
エージェント向けの案内 (`asagao agent-guide` など) は、承認待ちに積んだ書き込みの結果を `asagao watch --jsonl` の `approval_*` の行 (`approval_id` で結ぶ) で待てることを書く (MUST)。
根拠: Issue #292 (design.md 8 章)

#### Scenario: 案内を読む
- **WHEN** エージェントが案内を読む
- **THEN** `approval_sent`・`approval_discarded`・`approval_failed`・`approval_held` と `approval_id` で待つ方法が書いてある

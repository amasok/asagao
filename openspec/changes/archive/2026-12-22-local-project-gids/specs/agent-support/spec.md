## MODIFIED Requirements

### Requirement: watch で Asana の変更の記録を流す
`asagao watch` は `asana_changes` の行を `source: "asana"` の行 (`seq`・`at`・`op`・`task_gid`・`project_gids`・`local_project_gids` (あるときだけ)・`changed`・`modified_at`、`write_dropped` は `write_kind`・`discard_id`) として流す (MUST)。`--source local|asana` で片方に絞り、`--state` は出所ごとの続き (`{"local":…,"asana":…}`) を持ち、`--after` はローカルだけ、`--after-asana` は Asana だけの始めを決める。
根拠: Issue #279 (design-asana.md 3 章)、`local_project_gids` は Issue #319 (local-project-gids の design.md 7 章)

#### Scenario: 自分のタスクの変更でエージェントが起きる
- **WHEN** `asagao watch --jsonl --sync 5m --state s.json >> events.jsonl` が動いていて、ほかの人が自分のタスクを完了にする
- **THEN** 次の取り込みのあと、`events.jsonl` に `{"source":"asana","op":"task_changed","changed":["completed"],…}` の行が足される

### Requirement: Asana の変更の記録をプロジェクトで絞る
CLI `asagao task changes` と `asagao watch` の Asana の分は `--project <名前か gid>` (10 個まで繰り返せる)、MCP の `list_task_changes` は `projects` を受け、`project_gids` か `local_project_gids` に渡したどれかがある行と `op: "gap"` の行だけを返す (MUST)。ローカルのプロジェクト (`desk:` の gid か名前) も受ける。続きの番号の進め方は `local activity` の `--project` と同じ。
根拠: Issue #292 (design.md 6 章)、Issue #319 (local-project-gids の design.md 7 章)

#### Scenario: 別のプロジェクトのタスクの変更
- **WHEN** `asagao task changes --after 19 --project 1201111111111 --json` で読み、20 の行は別のプロジェクトのタスクの `task_changed`
- **THEN** 20 の行は返らず、`next_after` は 20 以上になる

#### Scenario: 窓口で絞る
- **WHEN** `list_task_changes` を `projects: ["desk:0b1c…"]` で呼び、`desk:0b1c…` に並べたタスクの変更がある
- **THEN** 断らずに、そのタスクの行だけを返す


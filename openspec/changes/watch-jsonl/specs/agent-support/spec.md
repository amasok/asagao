## ADDED Requirements

### Requirement: watch で Asana の変更の記録を流す
`asagao watch` は `asana_changes` の行を `source: "asana"` の行 (`seq`・`at`・`op`・`task_gid`・`project_gids`・`changed`・`modified_at`、`write_dropped` は `write_kind`・`discard_id`) として流す (MUST)。`--source local|asana` で片方に絞り、`--state` は出所ごとの続き (`{"local":…,"asana":…}`) を持ち、`--after` はローカルだけ、`--after-asana` は Asana だけの始めを決める。
根拠: Issue #279 (design-asana.md 3 章)

#### Scenario: 自分のタスクの変更でエージェントが起きる
- **WHEN** `asagao watch --jsonl --sync 5m --state s.json >> events.jsonl` が動いていて、ほかの人が自分のタスクを完了にする
- **THEN** 次の取り込みのあと、`events.jsonl` に `{"source":"asana","op":"task_changed","changed":["completed"],…}` の行が足される

### Requirement: watch の取り込むだけの同期
`watch --sync <dur>` (5 分〜24 時間) は、取り込むだけの同期を起動時と間ごとに回す (MUST)。失敗とほかが同期中は標準エラーに 1 行出して次の間に試し、標準出力には出さない。アカウントが変わっていたら終わる。
根拠: Issue #279 (design-asana.md 4 章)

#### Scenario: オフラインの同期
- **WHEN** `--sync` の同期がオフラインで失敗する
- **THEN** 標準エラーに 1 行が出て、標準出力には何も足されず、ローカルの行は流れ続ける

### Requirement: Asana の変更の記録を CLI と MCP で読む
CLI `asagao task changes [--after] [--limit] [--json]` と MCP `list_task_changes` (`after`・`limit`) は、`asana_changes` を `local activity` と同じ形 (`items`・`next_after`・`has_more`・`gap`) で返す (MUST)。`list_task_changes` は `--read-only` でも出し、`asagao hook allow-local-only` では許さない。
根拠: Issue #279 (design-asana.md 6 章)

#### Scenario: 続きを読む
- **WHEN** 前に受け取った `next_after` で `list_task_changes` を呼ぶ
- **THEN** それより後の記録だけが返り、どの行も 1 回ずつ

## ADDED Requirements

### Requirement: Asana のタスクの編集は全部か無しか
Asana のタスクの 1 回の編集 (欄・タグ・カスタムフィールド・依存・フォロワー・プロジェクト) は、全部を書くか、何も書かないかのどちらかでなければならない (MUST)。`write_batch` では 1 件ごとに当てはめる。
根拠: Issue #387 (design-task.md 2 章)

#### Scenario: 最後の変更だけ断られる
- **WHEN** MCP の `update_task` で名前とタグとプロジェクトを一緒に変え、プロジェクトの変更だけが断られる
- **THEN** エラーになり、名前もタグも変わらず、outbox にも承認待ちにも何も積まれない

## ADDED Requirements

### Requirement: ローカルの担当と前提の使い方を案内する
エージェント向けの案内 (`asagao agent-guide`・MCP の instructions と `create_task`・`update_task`・`list_tasks` の説明・docs/agents.md) は、ローカルのタスクはエージェントが作ると担当が `agent` になること、人の確認・判断が要るときだけ `assignee: "me"` のローカルのタスクを作って自分のタスクの `add_dependencies` に入れること、`me` のタスクの完了・削除・担当の変更・前提の解除は人だけができること、待っている前提が終わったことは `watch --jsonl` の `complete_task` の行か `list_tasks {"where": "local", "blocked": true}` で分かることを書かなければならない (MUST)。
根拠: Issue #296 (design.md 8 章)

#### Scenario: 案内を読む
- **WHEN** エージェントが `asagao agent-guide` を読む
- **THEN** `assignee: "me"` で人に頼むこと、`add_dependencies` で待つこと、人だけが完了できること、`watch --jsonl` で待てることが書いてある

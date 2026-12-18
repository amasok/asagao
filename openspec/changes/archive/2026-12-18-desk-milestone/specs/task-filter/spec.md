## ADDED Requirements

### Requirement: 種類で絞るとローカルのマイルストーンも入る
MCP の `list_tasks {resource_subtype: …}`・CLI の `task list --type`・ビューの種類の条件で `milestone` か `default_task` を選んだときは、ローカルのタスクも、その種類のものを返さなければならない (MUST)。`approval` とカスタムタイプで絞るときは、ローカルのタスクを読まない (ローカルはその種類を持たない)。
根拠: Issue #293 (design.md 4 章)

#### Scenario: マイルストーンで絞る
- **WHEN** Asana のマイルストーンとローカルのマイルストーンと、ローカルの普通のタスクがあるときに `list_tasks {resource_subtype: "milestone"}` を呼ぶ
- **THEN** 2 つのマイルストーンが返り、ローカルの普通のタスクは返らない

## MODIFIED Requirements

### Requirement: 参照の行での編集は元の Asana のタスクに効く
参照の行での、セクションを移す・外す以外の操作 (完了・期日・名前・説明・担当者・タグ・フィールド・コメントなど) は、元の Asana のタスクへの今の書き込みと同じ道 (outbox・承認・`--allow-write`・`--pull-only`) を通らなければならない (MUST)。MCP の `update_task` で `add_local_projects`・`remove_local_projects` をほかの項目と一緒に受けたときは、全部を確かめてどれかが誤っていれば何も変えず、ほかの項目は今の道を通し、それが断られなければ、参照は承認に積まずにその場で書く。
根拠: Issue #313 (design.md 3.2・5 章)

#### Scenario: 参照の行で完了にする
- **WHEN** ローカルのプロジェクトの参照の行で `x` を押す
- **THEN** 元の Asana のタスクの完了が outbox に積まれ、行に `↑` が付く

#### Scenario: 承認の要るエージェントが名前と参照を一緒に変える
- **WHEN** 承認が要る設定の MCP サーバーで `update_task {"gid": "1209876543210", "name": "新しい名前", "add_local_projects": ["API 窓口"]}` を呼ぶ
- **THEN** 参照はすぐ書かれ、名前の変更は承認待ちに積まれる

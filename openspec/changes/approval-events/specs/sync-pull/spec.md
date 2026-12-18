## ADDED Requirements

### Requirement: Asana の変更の記録のサブタスクにプロジェクトを載せる
Asana の変更の記録 (`asana_changes`) の `task_added`・`task_changed`・`task_removed` で、タスクに所属が無い (サブタスク) ときは、キャッシュの親を 8 段までたどり、最初に所属を持つ祖先の所属を `project_gids` に載せる (MUST)。`write_dropped` の行も、同じたどり方で対象のタスクの所属を載せる。
根拠: Issue #292 (design.md 5.2)

#### Scenario: 自分のサブタスクが変わる
- **WHEN** プロジェクト `1201111111111` のタスクの下の、自分が担当のサブタスクを、ほかの人が完了にする
- **THEN** 次の取り込みで記録される `task_changed` の行の `project_gids` は `["1201111111111"]`

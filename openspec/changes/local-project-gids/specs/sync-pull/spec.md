## ADDED Requirements

### Requirement: 参照で並べたタスクの変更も記録する
担当が自分でなくても、変わる前か後で、そのタスクか 8 段までの親のどれかがローカルのプロジェクトに参照で並べてあれば、同期の取り込みで変わったときに `task_changed` を、Asana が無い・見せないと答えて手元から消したときに `task_removed` を、自分のタスクと同じ決まりで `asana_changes` に残す (MUST)。手元に無かったものが入ったときの `task_added` は自分のタスクだけにする。
根拠: Issue #319 (local-project-gids の design.md 5 章)

#### Scenario: 並べた、担当がほかの人のタスクが完了になった
- **WHEN** ほかの人が担当のタスクをローカルのプロジェクト `desk:0b1c…` に並べてあり、Asana で完了になってから同期する
- **THEN** `op: "task_changed"`・`changed: ["completed"]`・`local_project_gids: ["desk:0b1c…"]` の行が 1 行でき、もう一度同期しても増えない

#### Scenario: 並べていない、担当がほかの人のタスク
- **WHEN** どこにも並べていない、ほかの人が担当のタスクが変わってから同期する
- **THEN** `asana_changes` に行はできない

#### Scenario: 並べた他人のタスクを取り直す
- **WHEN** 並べた、ほかの人が担当のタスクがキャッシュから片付けられ、次の同期が gid で取り直す
- **THEN** `asana_changes` に行はできない

### Requirement: Asana の変更の記録に並べた先のローカルのプロジェクトを載せる
`asana_changes` のどの種類の行にも、記録した時点で、対象のタスクと 8 段までの親が参照で並べてあるローカルのプロジェクトの gid を全部 `local_project_gids` に残す (MUST)。1 つも無ければ項目を出さない。担当が自分でないタスクの `task_changed`・`task_removed` には必ず付く。`task_removed` は消す前に決める。あとで並べた・外したことで行は変わらず、`project_gids` の中身も変えない。この項目を Asana に送ってはならない (MUST NOT)。
根拠: Issue #319 (local-project-gids の design.md 3・4・5 章)

#### Scenario: 2 つの窓口に並べたタスク
- **WHEN** 自分のタスクを `desk:0b1c…` と `desk:1c2d…` に並べてあり、期日が変わってから同期する
- **THEN** 行の `local_project_gids` は両方を持ち、`project_gids` は Asana のプロジェクトだけのまま

#### Scenario: 並べたタスクのサブタスク
- **WHEN** 並べたタスクの Asana のサブタスク (担当はほかの人) が完了になってから同期する
- **THEN** サブタスクの `task_changed` の行ができ、親の並べた先が `local_project_gids` に入る

#### Scenario: あとで外す
- **WHEN** 行ができたあとで、そのタスクの参照を外す
- **THEN** できている行の `local_project_gids` は変わらない

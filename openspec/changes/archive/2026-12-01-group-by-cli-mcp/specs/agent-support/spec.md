## ADDED Requirements

### Requirement: CLI と MCP でタスクを分けて返す
`task list --group-by` と MCP の `list_tasks` の `group_by` は、プロジェクトのタスクを TUI のグループ分けと同じ規則で分けて返す (MUST)。基準は `section`・`assignee`、またはプロジェクトの単一選択のカスタムフィールド (gid か名前)。値のないタスクは末尾の「未設定」(担当者なら「未割り当て」) に入る。
根拠: internal/app/grouping.go; TestGroupProjectTasks, TestTaskListGroupByJSON, TestListTasksGroupBy

#### Scenario: 作業ステータスごとの一覧を取る
- **WHEN** 単一選択のフィールド「作業ステータス」(未着手・進行中・完了) を持つプロジェクトで `task list --project 新居 --group-by 作業ステータス --json` を実行する
- **THEN** 未着手・進行中・完了・未設定の順に、名前・色・タスクを持つグループの配列を返す

### Requirement: 分けられないときと、分けないとき
プロジェクトを指定しないとき、基準がプロジェクトの単一選択のフィールドでないとき、読み取り専用のときは、選べる基準を添えたエラーにする (MUST)。基準を渡さないときの出力は変えず、TUI が覚えている分け方は使わない。
根拠: internal/app/grouping.go (ParseGroupBy); TestParseGroupBy, TestTaskListGroupByRefused, TestTaskListWithoutGroupByUnchanged, TestListTasksGroupByRefused, TestListTasksWithoutGroupByUnchanged

#### Scenario: 読み取り専用のフィールドで分けようとする
- **WHEN** MCP の `list_tasks` に `project` と、読み取り専用の単一選択のフィールドを `group_by` に渡す
- **THEN** エラーになり、`section`・`assignee` と選べるフィールドの名前を挙げる

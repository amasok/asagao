## MODIFIED Requirements

### Requirement: CLI と MCP でタスクを分けて返す
`task list --group-by` と MCP の `list_tasks` の `group_by` は、プロジェクトのタスクを TUI のグループ分けと同じ規則で分けて返す (MUST)。基準は `section`・`assignee`、またはプロジェクトの単一選択のカスタムフィールド (gid か名前)。値のないタスクは末尾の「未設定」(担当者なら「未割り当て」) に入る。2 つの基準を `,` でつなぐと 2 段で分け (全体が 1 つの基準として読めるときはそれを先にとる)、親のグループは `tasks` の代わりに、タスクのある子のグループの配列 `groups` と、子を合わせた `count` を持つ。1 段のときの出力は変えない。
根拠: internal/app/grouping.go; TestGroupProjectTasks, TestTaskListGroupByJSON, TestListTasksGroupBy, TestTaskListGroupByNestedJSON, TestListTasksGroupByNested

#### Scenario: 作業ステータスごとの一覧を取る
- **WHEN** 単一選択のフィールド「作業ステータス」(未着手・進行中・完了) を持つプロジェクトで `task list --project 新居 --group-by 作業ステータス --json` を実行する
- **THEN** 未着手・進行中・完了・未設定の順に、名前・色・タスクを持つグループの配列を返す

#### Scenario: 担当者ごとに作業ステータスで分けた一覧を取る
- **WHEN** 同じプロジェクトで MCP の `list_tasks` に `group_by: "assignee,作業ステータス"` を渡す
- **THEN** 担当者を名前順 (未割り当てが末尾) に並べ、それぞれが `groups` に、その担当者のタスクのある作業ステータスのグループを持つ

### Requirement: 分けられないときと、分けないとき
プロジェクトを指定しないとき、基準がプロジェクトの単一選択のフィールドでないとき、読み取り専用のときは、選べる基準を添えたエラーにする (MUST)。基準が 3 つ以上のとき、同じ基準が 2 回あるとき、空の部分があるとき、GitHub の Project に 2 段を指定したときもエラーにする。基準を渡さないときの出力は変えず、TUI が覚えている分け方は使わない。
根拠: internal/app/grouping.go (ParseGroupBy・ParseGroupings); TestParseGroupBy, TestParseGroupings, TestTaskListGroupByRefused, TestTaskListWithoutGroupByUnchanged, TestListTasksGroupByRefused, TestListTasksWithoutGroupByUnchanged

#### Scenario: 読み取り専用のフィールドで分けようとする
- **WHEN** MCP の `list_tasks` に `project` と、読み取り専用の単一選択のフィールドを `group_by` に渡す
- **THEN** エラーになり、`section`・`assignee` と選べるフィールドの名前を挙げる

#### Scenario: 3 段を指定する
- **WHEN** `task list --project 新居 --group-by section,assignee,作業ステータス` を実行する
- **THEN** 2 段まで、というエラーになる

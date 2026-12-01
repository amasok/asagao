# CLI と MCP でタスクを分けて返す (Issue #96)

振る舞いを足す変更。

## なぜ

TUI では `|` で、プロジェクトのタスクをセクション・単一選択のカスタムフィールド・担当者で分けて表示できる (#94)。CLI の `task list` と MCP の `list_tasks` には同じ基準で分けて返す方法がなく、AI やスクリプトは全件を取ってから自分で分ける必要がある。

## 何を変えるか

- app: 分け方の規則 (順番・色・無効な選択肢・末尾の「未設定」/「未割り当て」・選べないフィールド) を TUI から `app` に移し (`GroupTasks`・`StoredGrouping`)、TUI・CLI・MCP で共有する。CLI・MCP の引数を読む `ParseGroupBy` / `Query.GroupBy` と、TUI のリストと同じグループを返す `Query.GroupProjectTasks` を足す。
- store: プロジェクトのセクションを順に返す `ProjectSections` を足す (`ListProjects` もこれを使う)。
- CLI: `task list --group-by <section|assignee|フィールド>`。プロジェクトを指定したときだけ使える。テキストは見出しごとに、`--json` はグループの配列 (`name`・`color`・`value`・`count`・`tasks`) を返す。
- MCP: `list_tasks` に `group_by` を足す。渡したときは `groups` に分けて返し、`tasks` は null。
- 文書: docs/cli.md・docs/mcp.md。

## やらないこと

- TUI が覚えている分け方 (`ui:group_by:`) を CLI・MCP の既定に使うこと。引数で明示したときだけ分ける。
- `search` / `search_tasks` での分け方。

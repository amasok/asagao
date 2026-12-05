# タスク

## 1. 伏せる部品

- [x] 1.1 `internal/readmodel/redact.go`: 自分の gid を受け取り、`TaskSummary`・`TaskDetail`・`PullSummary` の人のフィールドを proposal の表のとおり書き換える関数。GitHub の Item の詳細 (`comments`) と `people` のカスタムフィールドも
- [x] 1.2 テスト: 表のフィールドに元の名前と gid が残らない (JSON に直して名前の文字列を探す)、本文は変わらない

## 2. CLI

- [x] 2.1 `task list`・`task search` (remote も)・`task show` に `--redact`。JSON でない出力と一緒なら断る
- [x] 2.2 テスト (fakeasana・storefile)

## 3. MCP

- [x] 3.1 `list_tasks`・`search_tasks`・`get_task` に `redact`。`comments[].author` と `pull_requests` も。`group_by: "assignee"` とは断る。`out` も同じ中身
- [x] 3.2 テスト。docs/cli.md・docs/mcp.md

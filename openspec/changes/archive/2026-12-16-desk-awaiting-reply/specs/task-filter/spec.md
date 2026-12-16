## ADDED Requirements

### Requirement: 返事待ちで絞る
`asagao task list --awaiting-reply` と MCP の `list_tasks {awaiting_reply: true}` は、返事待ち (local-tasks の「返事待ちの決まり」) のタスクだけを、最後の AI の発言の新しい順に返す (MUST)。`where` を渡さないときは Asana のタスクとローカルのタスクの両方を読み、担当者を渡さないときは担当者で絞らない。ほかの絞り込みとは AND で効く。`limit` は、両方の置き場所の行を合わせて並べたあとに切る。`where` が `github` だけのときと、`view`・`group_by`・`include_subtasks`・`modified_within_days` (`--modified-within`) と一緒のときは断る。絞り込みはビューに保存しない。CLI は、`--project` を渡さないとき `.asana.json` のプロジェクトで絞らない (返事待ちは、どこのものでも全部を出す)。
根拠: Issue #282 (design.md 5.2)

#### Scenario: 既定で両方を読む
- **WHEN** 返事待ちのローカルのタスクと、他人が担当の Asana のタスクのスレッドが返事待ちのとき、`list_tasks {awaiting_reply: true}` を呼ぶ
- **THEN** 両方が、最後の AI の発言の新しい順に返る

#### Scenario: .asana.json のあるフォルダ
- **WHEN** `.asana.json` がプロジェクト A を指すフォルダで、プロジェクト B のタスクのスレッドが返事待ちのとき、`asagao task list --awaiting-reply` を実行する
- **THEN** プロジェクト B のタスクも出る

#### Scenario: GitHub だけ
- **WHEN** `asagao task list --awaiting-reply --where github` を実行する
- **THEN** エラーで終わる

### Requirement: 行に返事待ちを付ける
`task list --json`・`list_tasks` の行と、`task show --json`・`get_task` は、返事待ちのタスクにだけ `awaiting_reply: true`・`awaiting_reply_at` (最後の AI の発言の時刻、RFC 3339)・`awaiting_reply_by` (その書き手) を付ける (MUST)。返事待ちでないタスクには、どれも出さない。一覧は返事待ちを 1 回の読み出しで求め、行ごとに読み直さない。
根拠: Issue #282 (design.md 5.1・5.3)

#### Scenario: 返事待ちでない行
- **WHEN** 会話の最後が人の発言のタスクを `task list --where local --json` で読む
- **THEN** その行に `awaiting_reply`・`awaiting_reply_at`・`awaiting_reply_by` のどれも無い

#### Scenario: limit より多い返事待ち
- **WHEN** 返事待ちが Asana のタスクに 3 件、ローカルのタスクに 3 件あり、`list_tasks {awaiting_reply: true, limit: 2}` を呼ぶ
- **THEN** 置き場所にかかわらず、最後の AI の発言の新しい 2 件が返る

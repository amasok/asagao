## MODIFIED Requirements

### Requirement: ローカルだけのタスクと GitHub の Item
ローカルだけのタスクは、担当者の条件をローカルの担当で見て (`me` は担当 `me`、`agent` は担当 `agent`、`none` は未設定、`any` は全部、人の gid か名前には当たらない)、タグの条件が 1 つでもあれば出さず、カスタムフィールドの条件はローカルの値で同じ決まり (項目ごとに AND、値は OR) で見なければならない (MUST)。担当の既定 (`list_tasks` の `me`) はローカルに当てない。GitHub の Item は、タグ・カスタムフィールドの条件があれば出さず、`unapplied` にその条件の名前を出す。担当者の条件に自分が入っていれば、ほかの人と一緒でも自分の Item を出し、自分が入っていなければ出さずに `unapplied` に `assignee` を出す (`agent`・`none` だけのときは、どの Item にも当たらないので出さず、`unapplied` にも出さない)。
根拠: 実装で書く (design.md 7 章)。ローカルの担当は Issue #296 (design.md 5.1)

#### Scenario: 自分と他人
- **WHEN** `where: "all"` で担当者に自分と田中さんを指定する
- **THEN** 自分の GitHub の Item と、担当 `me` のローカルのタスクが出る

#### Scenario: 他人だけ
- **WHEN** `where: "all"` で担当者に田中さんだけを指定する
- **THEN** GitHub の Item とローカルのタスクは出ず、`unapplied` に `assignee` が出る

## ADDED Requirements

### Requirement: ローカルだけの担当の値
`list_tasks`・`search_tasks` の `assignee`・`assignees` と CLI の `task list`・`search` の `--assignee` は、`agent` と `none` を受け、Asana のタスクと GitHub の Item には当てない (MUST)。`where` を渡さずにローカルだけの値 (`agent`・`none`・`blocking`・`blocking_agent`) を渡したら Asana とローカルの両方を読み、`where` が `asana` か `github` なら断る。`agent`・`none` だけのときは Asana のタスクを返さない。ローカルの `me` はログインしていなくても使える。`me`・`agent`・`none` は混ぜられ (どれかに当たるもの)、`any` は今と同じくほかと混ぜられない。
根拠: Issue #296 (design.md 5.1)

#### Scenario: エージェントの持っているもの
- **WHEN** `asagao task list --assignee agent` を実行する
- **THEN** 担当 `agent` のローカルのタスクだけが出る

#### Scenario: where を省いて list_tasks で agent
- **WHEN** 担当 `agent` のローカルのタスクと Asana のタスクがあるときに `list_tasks {"assignee": "agent"}` を呼ぶ
- **THEN** 担当 `agent` のローカルのタスクだけが返る

#### Scenario: Asana だけで agent
- **WHEN** `list_tasks {"where": "asana", "assignee": "agent"}` を呼ぶ
- **THEN** `agent` はローカルのタスクだけの値だというエラーになる

### Requirement: 前提で絞る
`list_tasks`・`search_tasks` の `blocked`・`blocking`・`blocking_agent` (CLI は `--blocked`・`--blocking`・`--blocking-agent`) は、終わっていない前提のあるタスク、未完了のタスクに待たれているタスク、担当 `agent` の未完了のタスクに待たれているタスクだけを返す (MUST)。`blocked` は Asana のタスク (キャッシュの未完了の依存) とローカルのタスクに効き、`blocking`・`blocking_agent` は Asana のタスクには当たらない。`blocking` と `blocking_agent` は一緒に渡せず、`view`・`group_by`・`include_subtasks`・`awaiting_reply` とも一緒に渡せない。
根拠: Issue #296 (design.md 5.2)

#### Scenario: AI を待たせている自分のタスク
- **WHEN** 担当 `me` の B を担当 `agent` の A が待ち、担当 `me` の C を担当 `me` の D が待つときに `asagao task list --where local --assignee me --blocking-agent` を実行する
- **THEN** B だけが出る

#### Scenario: where を省いて前提待ち
- **WHEN** 未完了の依存のある Asana のタスクと、前提待ちのローカルのタスクがあるときに `list_tasks {"assignee": "any", "blocked": true}` を呼ぶ
- **THEN** Asana のタスクだけが返る (`blocked` はローカルだけの値ではないので、`where` は既定の `asana` のまま)

#### Scenario: 前提待ち
- **WHEN** 同じ状態で `list_tasks {"where": "local", "blocked": true}` を呼ぶ
- **THEN** A と D が出る

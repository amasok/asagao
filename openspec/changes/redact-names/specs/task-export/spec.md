## ADDED Requirements

### Requirement: 人の名前を伏せた出力
CLI の `task list`・`search`・`task show` の `--redact` と、MCP の `list_tasks`・`search_tasks`・`get_task` の `redact` は、出力の人を表すフィールドの名前を役割の言葉に置き換え、人の gid を空にする (MUST)。対象は、担当者 (`assignee`)・フォロワー (`followers`)・活動とコメントの書き手 (`stories[].created_by`、MCP の `comments[].author`)・`people` のカスタムフィールド・GitHub の Item と PR の作成者・担当者・コメントの書き手・レビュアー。自分 (同期で分かった自分の gid の人) は「自分」、ほかの人は「担当者」「フォロワー」「書いた人」「作成者」「レビュアー」にする。コメントでない活動の文は空にする。説明とコメントの本文、タスクの名前は変えない。`out`・`--output` で書く中身も同じにする。
根拠: Issue #169

#### Scenario: 一覧の担当者
- **WHEN** 自分の担当のタスクと、ほかの人の担当のタスクがあり、`asagao task list --json --redact` を動かす
- **THEN** `assignee` はそれぞれ `{"gid": "", "name": "自分"}` と `{"gid": "", "name": "担当者"}` で、ほかの人の名前と gid は出力のどこにもない

#### Scenario: 詳細のコメント
- **WHEN** ほかの人のコメントが本文に自分の名前を含むタスクで、`get_task` に `redact: true` が渡る
- **THEN** コメントの `author` は「書いた人」で、本文の中の名前はそのまま残る

#### Scenario: 伏せないとき
- **WHEN** `--redact` も `redact` もない
- **THEN** 出力はこれまでと同じ

### Requirement: 伏せる出力の組み合わせ
CLI の `--redact` は JSON (`--json`、`task list` は `--output` も) のときだけ使え、JSON でない出力と一緒なら断る (MUST)。CLI の `task list --group-by assignee` と MCP の `list_tasks` の `group_by: "assignee"` は、伏せるときは断る (グループの名前が人の名前になるため)。
根拠: Issue #169

#### Scenario: 文字の出力
- **WHEN** `asagao task list --redact` を `--json` なしで動かす
- **THEN** `--json` か `--output` と使うことを伝えて断る

#### Scenario: 担当者で分ける
- **WHEN** `list_tasks` に `{"project": "試作", "group_by": "assignee", "redact": true}` が渡る
- **THEN** 一緒に使えないことを伝えて断る

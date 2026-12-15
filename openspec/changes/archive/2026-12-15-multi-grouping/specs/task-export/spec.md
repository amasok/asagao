## MODIFIED Requirements

### Requirement: 伏せる出力の組み合わせ
CLI の `--redact` は JSON (`--json`、`task list` は `--output` も) のときだけ使え、JSON でない出力と一緒なら断る (MUST)。CLI の `task list --group-by` と MCP の `list_tasks` の `group_by` は、どちらかの段が担当者 (`assignee`) なら、伏せるときは断る (グループの名前が人の名前になるため)。2 段で分けて伏せるときは、子のグループのタスクも伏せる (`--output`・`out` のファイルも同じ)。
根拠: Issue #169, Issue #241

#### Scenario: 文字の出力
- **WHEN** `asagao task list --redact` を `--json` なしで動かす
- **THEN** `--json` か `--output` と使うことを伝えて断る

#### Scenario: 担当者で分ける
- **WHEN** `list_tasks` に `{"project": "試作", "group_by": "assignee", "redact": true}` が渡る
- **THEN** 一緒に使えないことを伝えて断る

#### Scenario: 2 段目が担当者
- **WHEN** `list_tasks` に `{"project": "試作", "group_by": "section,assignee", "redact": true}` が渡る
- **THEN** 一緒に使えないことを伝えて断る

#### Scenario: 2 段で分けて伏せる
- **WHEN** `task list --project 試作 --group-by section,優先度 --redact --json` を動かす
- **THEN** 子のグループの中のタスクの担当者・フォロワー・作成者も役割の言葉になり、人の gid が出ない

## MODIFIED Requirements

### Requirement: 承認依頼にレーンを付ける
エージェントの書き込みを承認待ちに積むとき、レーン (英数字で始まり、英数字と `-`・`_`・`.` の 1〜64 文字。大文字と小文字は区別する。TUI の `asagao --lane` も同じ形にそろえる) を承認に付けられなければならない (MUST)。MCP は起動の `asagao mcp --lane` (無ければ環境変数 `ASAGAO_LANE`) を既定にし、承認待ちに積みうる道具と `write_batch` の引数 `lane` で 1 回ごとに上書きする。CLI は全体のフラグ `--lane` (無ければ `ASAGAO_LANE`) を使い、TUI と `asagao web` ではフラグを断り環境変数は読まない。積んだ答えには `lane` を付ける。
根拠: Issue #303 (design.md 2 章)、ローカルの動きの行の lane は Issue #315 (activity-lane の design.md 4 章)

#### Scenario: 起動のレーンで積む
- **WHEN** `asagao mcp --lane prj-a --require-approval` の MCP で `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、答えの `lane` と `list_approvals` の項目の `lane` が `prj-a`

#### Scenario: 引数で上書きする
- **WHEN** `asagao mcp --lane prj-a --require-approval` の MCP で `write_batch` を `lane: "prj-b"` で呼ぶ
- **THEN** 1 つの承認が積まれ、その `lane` は `prj-b`

#### Scenario: 形の違うレーン
- **WHEN** CLI で `ASAGAO_LANE=$'prj\x1b[31m' asagao task update <gid> --name 新しい名前 --require-approval` を動かす
- **THEN** 終了コード 1 で終わり、承認待ちも未送信の変更も増えない

#### Scenario: 承認が要らないとき
- **WHEN** 承認が要らない設定で、`lane: "prj-a"` を付けて `update_task` を呼ぶ
- **THEN** 今までどおり書き込まれ、承認は作られず、承認にも未送信の変更にもレーンは残らない (ローカルの動きに行を書く呼び出しなら、その行にだけ `lane: "prj-a"` が残る)

### Requirement: 承認のレーンの形と決まる時
形の違うレーンは、承認待ちに積みうる呼び出しでは承認が要るかどうかによらず断り、何も書いてはならない (MUST)。レーンは積むときに決まり、人の書き換えでも変わらない。承認が要らない呼び出しでは、承認にも未送信の変更にもレーンを残さない。ローカルの動き (`desk_activity`) の行には、承認が要るかどうかによらず、書いた入り口のレーンを残す (local-tasks の「ローカルの動きの行に書いた入り口の lane を載せる」)。
根拠: Issue #303 (design.md 2.4・3 章)、Issue #315 (activity-lane の design.md 4 章)

#### Scenario: 点だけのレーン
- **WHEN** `lane: ".."` を付けて `update_task` を呼ぶ
- **THEN** 道具はエラーになり、承認待ちも未送信の変更も増えない

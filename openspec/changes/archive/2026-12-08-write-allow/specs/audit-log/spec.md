## ADDED Requirements

### Requirement: 許可にない書き込みを断ったときの理由
MCP サーバーが `--allow-write` の許可にない書き込みを断ったとき、今の「断ったときを記録する」の決まりで `refused` の行を書く呼び出し (Asana・GitHub に書く道具で、`dry_run` でも手元だけでもないもの) は、`reason.code` を `not_allowed` にする (MUST)。道具の一覧に出していない道具を名前で呼んだときも同じに書く。
根拠: Issue #188 (design.md 10 章)

#### Scenario: 出していない道具を呼ぶ
- **WHEN** `[audit] file` を設定し、`--allow-write add_comment` で起動したサーバーで `delete_task` を Asana のタスクに呼ぶ
- **THEN** `refused`・`reason.code: "not_allowed"` の行が 1 行あり、`queued` の行はない

#### Scenario: dry_run を断る
- **WHEN** 同じサーバーで、許していない欄の `update_task` を `dry_run: true` で呼ぶ
- **THEN** 呼び出しは断られ、記録の行は書かれない

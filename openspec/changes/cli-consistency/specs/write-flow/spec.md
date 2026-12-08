## ADDED Requirements

### Requirement: 削除のコマンドは rm と delete の両方で動く
1 件を消す CLI のコマンド (`task rm`・`project rm`・`project brief rm`・`section rm`・`tag rm`・`searches rm`・`comment delete`・`time delete`) は、`rm` と `delete` のどちらの名前でも同じに動く (MUST)。今の名前とその別名は残す。`task detach` は `task rm` とぶつかるので別名を付けない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: comment rm
- **WHEN** `asagao comment rm <comment-gid> --yes` を実行する
- **THEN** `asagao comment delete <comment-gid> --yes` と同じにコメントを消す

#### Scenario: task delete
- **WHEN** `asagao task delete <gid>` を `--yes` なしで実行する
- **THEN** `task rm` と同じく、何も積まずに `--yes` が要るとエラーで出す

### Requirement: 確認のフラグは --yes と -y
CLI で確認を求めるコマンドは、どれも `--yes` と短い `-y` で進める (MUST)。`reset` も `--yes` (`-y`) で、送っていない変更があっても初期化する。前からの `reset --force` は `--yes` と同じ意味で動き続け、警告は出さない。
根拠: 実装で書く (design.md 3 章)

#### Scenario: reset --yes
- **WHEN** 送っていない変更があるときに `asagao reset --yes` を実行する
- **THEN** `reset --force` と同じく、変更を JSON に書き出してから初期化する

#### Scenario: -y
- **WHEN** `asagao tag rm 急ぎ -y` を実行する
- **THEN** `--yes` と同じにタグを消す

### Requirement: MCP の削除の道具の dry_run
MCP の `delete_tag`・`delete_section`・`delete_time_entry`・`delete_attachment` は `dry_run` を受ける (MUST)。`dry_run: true` なら何も書かずに、`dry_run: true` と消す対象 (タグは外れるタスクの数、セクション、記録、添付) を返す。本番の呼び出しが書く前に断る場合 (無い、空でないセクション、最後のセクション、プランで使えない、書けない手元のプロジェクト) は、本番と同じ確かめ方で同じエラーを返す。確認札は返さず、`[write] require_confirm` の対象にもしない。`dry_run` の呼び出しは、失敗しても監査の記録に「断られた書き込み」として残さない。
根拠: 実装で書く (design.md 5 章)

#### Scenario: タグの dry_run
- **WHEN** `delete_tag` を `{"tag": "急ぎ", "dry_run": true}` で呼ぶ
- **THEN** タグは残り、outbox に何も積まず、返事にタグと外れるタスクの数がある

#### Scenario: 空でないセクションの dry_run
- **WHEN** タスクのあるセクションを `delete_section` の `dry_run: true` で指す
- **THEN** `dry_run` なしの呼び出しと同じエラーを返す

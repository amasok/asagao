## ADDED Requirements

### Requirement: 人が足す行の知らない欄とタスクでない対象を断る
承認に人が足す行は、その種類に無い欄があれば断り、何も書いてはならない (MUST)。タスクへの変更を足す一覧は、対象がタスクの変更にだけ出す。
根拠: Issue #387 (design-edit.md 3・4 章)

#### Scenario: 種類に無い欄
- **WHEN** 承認に `add_tag` の行を、`tag` と `project` を付けて足す
- **THEN** `project` は使えないと断り、承認の中身は変わらない

#### Scenario: セクションの削除
- **WHEN** 承認待ちの `delete_section` の足せるものの一覧を開く
- **THEN** タグやフォロワーなど、タスクへの変更は出ない

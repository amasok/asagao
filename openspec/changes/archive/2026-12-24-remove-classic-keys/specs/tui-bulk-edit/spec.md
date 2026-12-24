## REMOVED Requirements

### Requirement: 実行のあとも印は残る
**Reason**: 印を全部残すのは前のキー (`classic`) だけの動きで、そのキーをなくす。
**Migration**: 「実行のあとは、できなかった件の印だけを残す」に置き換える。

## ADDED Requirements

### Requirement: 実行のあとは、できなかった件の印だけを残す
まとめて操作を実行したあと、できた件の印を外し、できなかった件の印だけを残す (MUST)。印があるあいだは、続けて別の項目を変えるたびに確かめる。
根拠: internal/tui/bulk.go (handleBulkKey); TestBulkChangeEnumField, TestBulkDuePickerAndPrompt; Issue #326 (板 4-3)

#### Scenario: できなかった件の印が残る
- **WHEN** 印の付いた 3 件の期日を変えて `enter` を押し、1 件が権限で断られる
- **THEN** できた 2 件の印は外れ、断られた 1 件の印だけが残る

#### Scenario: 続けて担当者も変える
- **WHEN** 1 件の印が残っているところで、`s a` で担当者を選ぶ
- **THEN** 印を付け直さずに、その 1 件の担当者を変える確かめの窓が出る

## MODIFIED Requirements

### Requirement: 印の付いたものをまとめて消す
TUI は、印の付いたものを `d` で消すとき、種類ごとの数と名前を出して「やめる」を先にした確かめを通し、Asana のタスク・ローカルのタスク・参照のそれぞれを、1 件のときと同じ手順で処理しなければならない (MUST)。参照は外すだけとし、確かめのあいだに外れていても元の Asana のタスクを消してはならない。親と子の両方に印があれば、親を実際に消すときは子を二重に消さない。GitHub の Item と上げている途中のものは飛ばして数を出す。
根拠: Issue #326 (板 4-1、design-2.md 5 章)

#### Scenario: 確かめの間に参照が外れる
- **WHEN** 参照 2 件に印を付けて `d` を押し、確かめの間に別のプロセスが 1 件を外してから実行する
- **THEN** 残りの 1 件が外れ、Asana への削除は 0 件

#### Scenario: 混ざった印
- **WHEN** Asana のタスク 2 件、ローカルのタスク 1 件、GitHub の Item 1 件に印を付けて消す
- **THEN** outbox に削除が 2 件積まれ、ローカルの 1 件は控えを書いてから消え、GitHub の 1 件は飛ばしたと出る

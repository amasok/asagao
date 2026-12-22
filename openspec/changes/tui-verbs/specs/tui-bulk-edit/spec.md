## ADDED Requirements

### Requirement: まとめての確かめは今の値とこれからの値を並べる
TUI は、印の付いたタスク (1 件でも) か見出しの中のタスクを変える前に、タスクごとの今の値とこれからの値、送る数、飛ばす数と理由を並べた窓を出さなければならない (MUST)。並べるのは 10 件までで、変わるものを先にし、残りは数を出す。`enter` か `y` で実行し、`esc` か `n` で値を選ぶ所へ戻る。
根拠: Issue #326 (板 4-3、design-2.md 3 章)

#### Scenario: 今の値とこれからの値を見て決める
- **WHEN** 期日が 12/22・12/25・12/25 の 3 件に印を付け、期日に 12/25 を選ぶ
- **THEN** 確かめの窓に 3 件の今の値が並び、2 件は「同じ (送らない)」、送る数は 1 件と出て、`enter` で 1 件だけが積まれる

#### Scenario: 戻る
- **WHEN** 確かめの窓で `esc` を押す
- **THEN** 何も積まれず、値を選ぶ窓に戻る

## MODIFIED Requirements

### Requirement: まとめての書き込みは 1 件ずつ、1 件のときと同じ操作で積む
印の付いたタスクへの変更は、確かめの窓を通してから、タスクごとに 1 件のときと同じユースケース (`Tasks.UpdateHere`・`Sections.MoveHere`・`Relations.SetFieldHere`・`Relations.SetTag`) で outbox に積む (MUST)。すでにその値のタスクは数えず (その行には「同じ (送らない)」と出す)、全部そうなら確かめずにそう知らせる。タグが付いているかはタグの gid で調べる。書けなかったタスクがあっても残りは積み、結果の行に件数と種類ごとの理由を出す。対象は、選んでいる間や確かめている間に一覧から見えなくなったら外し、全部見えなくなったら取り消す。
根拠: tui/bulk.go (ask・runBulk・reasonKind・pruneMarks); TestBulkStartDate, TestBulkTags, TestReasonKind, bulkedit_attack_test.go; Issue #326 (design-2.md 3 章)

#### Scenario: 開始日をまとめて付け、1 件が期日を持たない
- **WHEN** 期日のある 2 件と期日のない 1 件に印を付け、「フィールドを編集」で開始日を付けて `y` を押す
- **THEN** 2 件の開始日が積まれ、結果の行に「1 件は変更できませんでした」と理由が出る

#### Scenario: 開始日の入力で期日は変わらない
- **WHEN** 印の付いた 2 件に「フィールドを編集」の開始日から「日付を入力…」で日付を入れ、`y` を押す
- **THEN** 2 件の `start_on` だけが積まれ、`due_on` は変わらない

### Requirement: 実行のあとも印は残る
まとめて操作を実行したあと、キー集が `verbs` なら、できた件の印を外し、できなかった件の印だけを残す (MUST)。`classic` では、今までどおり印を全部残し、`esc` で外す。どちらでも、印があるあいだは、続けて別の項目を変えるたびに確かめる。
根拠: internal/tui/bulk.go (handleBulkKey); TestBulkChangeEnumField, TestBulkDuePickerAndPrompt; Issue #326 (板 4-3)

#### Scenario: 続けて担当者も変える
- **WHEN** `classic` で、印の付いた 3 件の作業ステータスを変えて `y` を押し、続けて `@` で担当者を選ぶ
- **THEN** 印を付け直さずに3 件の担当者を変える確かめの窓が出る

#### Scenario: verbs では外れる
- **WHEN** `verbs` で、印の付いた 3 件の期日を変えて `enter` を押し、1 件が権限で断られる
- **THEN** できた 2 件の印は外れ、断られた 1 件の印だけが残る

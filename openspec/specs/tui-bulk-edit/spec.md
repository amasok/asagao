# tui-bulk-edit (TUI のまとめて操作)

## Purpose

TUI のタスク一覧 (とタイムライン) で、印を付けた複数のタスクに同じ変更をまとめてかける操作の基準。Asana の Web の複数選択の「フィールドを編集」にあたる。印の付け方 (`V`・`*`・`shift+↓`、`classic` では `J`/`K`・`ctrl+v` も)、「項目を変える」窓 (`s`、`classic` では space `$`)、グループ分け中の `m`、今の値とこれからの値を並べる確かめ、まとめて消すこと、 1 件ずつ outbox に積む流れを書く。今の実装は `internal/tui` (bulk.go、bulkedit.go、grouping.go) と、書き込みの守り (`internal/store` の customfields.go、tags.go)。Issue #100 の変更 (openspec/changes/archive/2026-12-01-bulk-edit-fields) で足した。

## Requirements

### Requirement: まとめて「フィールドを編集」する
TUI の space メニューの「フィールドを編集」は、1 段目で項目 (組み込みの担当者・期日・開始日・セクション・完了 / 未完了・タグと、書き込めるカスタムフィールド) を見出しで分けて並べ、2 段目でその値を選ばせる (MUST)。印があれば印の付いたタスクすべてに効く。カスタムフィールドは対象のプロジェクト (開いているもの、または対象がみな入っている 1 つ) に付いているもの。読み取り専用・数式のフィールドと無効な選択肢は出さない。開始日はプランで使えなければ出さない。プロジェクトを決められないときのセクションとカスタムフィールドは、消さずに選べない行で理由を出す。
根拠: tui/bulkedit.go; store/field_ops.go (ProjectCustomFields); TestEditFieldsList, TestEditFieldsNotOneProject, TestBulkChangeEnumField

#### Scenario: 印の付いた 3 件の作業ステータスを変える
- **WHEN** 作業ステータスが未着手・進行中・完了のタスク 3 件に印を付け、`space $` で「作業ステータス」、続けて「進行中」を選ぶ
- **THEN** 下の行に「2 件の「作業ステータス」を「進行中」にします (y/n)」と出て、`y` で 2 件ぶんの `set_custom_field` が積まれる (すでに進行中の 1 件は数えない)

### Requirement: 印がないときの「フィールドを編集」
印がないときの「フィールドを編集」は、カーソルの 1 件に効き、カスタムフィールドはそのタスクの詳細に出るものを並べる (MUST)。2 段目は詳細画面と同じ選び方 (複数選択とタグは付け外しした時点で書く) をそのまま使い、確かめずに書く。
根拠: tui/bulkedit.go (editFieldChosen); TestEditFieldsOfSelectedTask, TestBulkEditAttackNoMarksNoConfirm

#### Scenario: 印がないとき
- **WHEN** 印がない状態で `space $` から「期日」を選び「明日」を選ぶ
- **THEN** 確かめずに、カーソルのタスクの期日だけを変える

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

### Requirement: 持てないカスタムフィールドは書かない
カスタムフィールドを書く前に、そのタスクがそのフィールドを持てるか (フィールドの値の行がある、または所属するプロジェクトにそのフィールドが付いている) を確かめ、持てなければ書かずに断る (MUST)。確かめは store の `SetCustomFieldLocal` の書き込みと同じトランザクションで行い、1 件・まとめて・グループ分け中の `m`・ボードの `H` / `L`・CLI・MCP のどこから書いてもここを通る。store は、タスクが今持っていない無効な選択肢を断る。
根拠: internal/store/customfields.go (SetCustomFieldLocal・taskCanHaveField・checkEnabled); TestSetCustomFieldRefusesTaskWithoutField, TestSetCustomFieldRefusesDisabledOption

#### Scenario: プロジェクトに入っていないサブタスク
- **WHEN** 一覧で開いたサブタスク (プロジェクトに入っておらず、そのフィールドもない) に印を付け、そのプロジェクトのカスタムフィールドを変える
- **THEN** そのサブタスクには何も積まず、「プロジェクトに入っていません」を理由に数える

### Requirement: 複数選択のフィールドは選んだ値に置き換える
まとめての「フィールドを編集」で複数選択のフィールドを変えるときは、選んだ選択肢に置き換え、ほかの値を外す (MUST)。確かめの文言は「…に置き換えます（ほかの値は外れます）」とする。何も選ばずに置き換えようとしたら書かずに知らせ、すべて外すのは「（未設定にする）」で行う。まとめてでは新しい選択肢や新しいタグを作らない。
根拠: internal/tui/bulkedit.go (showBulkFieldPicker・toggleBulkOption・askField); TestBulkReplaceMultiEnumField

#### Scenario: ラベルを B に置き換える
- **WHEN** ラベルが A のタスクと、ラベルのないタスクに印を付け、ラベルで B だけを選んで置き換える
- **THEN** 確かめに「2 件の「ラベル」を「B」に置き換えます（ほかの値は外れます）」と出て、`y` で 2 件ともラベルが B だけになる

### Requirement: グループ分け中の m は基準の値を変える
`|` で単一選択のカスタムフィールドで分けているとき、`m` とその space メニューの項目は、そのフィールドの値を変える操作になる (MUST)。選べる値は、ボードの `H` / `L` が移せる列 (有効な選択肢と「未設定」) と同じ。担当者で分けているときは担当者を変える。セクションで分けているときは今まで通りセクションを移す。2 段で分けているときは、先に「どちらの段を変えるか」(既定は 1 段目) を選び、その段の基準で同じように変える。印があれば印の付いたタスクに、確かめてから効く。
根拠: internal/app/grouping.go (GroupTasks); internal/tui/grouping.go (moveOrRegroup・openGroupValuePicker・groupValueChosen); TestMoveWhileGroupedByField, TestMoveWhileGroupedByAssigneeOrSection, TestMoveWhileGroupedNested

#### Scenario: 作業ステータスで分けて m を押す
- **WHEN** 作業ステータスで分けたリストで、印のないタスクにカーソルを置いて `m` を押し、「進行中」を選ぶ
- **THEN** そのタスクの作業ステータスが進行中になり (セクションは変わらない)、カーソルはそのタスクについていく

#### Scenario: 担当者 › 作業ステータスで分けて 2 段目を変える
- **WHEN** 担当者 › 作業ステータスで分けたリストで `m` を押し、「2 段目: 作業ステータス」、続けて「完了」を選ぶ
- **THEN** そのタスクの作業ステータスが完了になり、担当者は変わらない

### Requirement: 範囲とグループで印を付ける
リストとタイムラインで、`J` / `shift+↓` はカーソルのタスクと下に移った先のタスクに印を付け、`K` / `shift+↑` は上へ同じようにする (MUST)。すでに印のあるタスクは外さない。`ctrl+v` と space メニューの `&` は、カーソルのあるセクション (グループ) の見えているタスクすべてに印を付け、全部に付いていれば外す。2 段で分けているときは、カーソルがタスクなら子のグループ、親の見出しなら親のグループ全体に効く。折りたたんだ中のタスクには付けない。これらのキーは画面下の案内とヘルプに出す。
根拠: internal/tui/bulk.go (markStep・toggleMarkGroup・groupRows); internal/tui/keymap.go; TestMarkRange, TestMarkGroup, TestGroupRows, TestAttackMenuKeysUnique, TestMarkGroupNested

#### Scenario: J を押し続ける
- **WHEN** 3 件目のタスクにカーソルを置き、`J` を 2 回押してから `K` を 1 回押す
- **THEN** 3 件目と 4 件目と 5 件目に印が付き、カーソルは 4 件目にある

#### Scenario: セクションのタスクすべてに印を付ける
- **WHEN** 「手続き」セクションのタスクにカーソルを置いて `ctrl+v` を押す
- **THEN** 「手続き」の見えているタスクすべてに印が付き、もう一度押すとそれらの印が外れる

#### Scenario: 親のグループのタスクすべてに印を付ける
- **WHEN** 担当者 › 優先度で分けたリストで、「佐藤」の見出しにカーソルを置いて `ctrl+v` を押す
- **THEN** 佐藤の下の、たたまれていない優先度のグループのタスクすべてに印が付く

### Requirement: まとめての確かめは今の値とこれからの値を並べる
TUI は、印の付いたタスク (1 件でも) か見出しの中のタスクを変える前に、タスクごとの今の値とこれからの値、送る数、飛ばす数と理由を並べた窓を出さなければならない (MUST)。並べるのは 10 件までで、変わるものを先にし、残りは数を出す。`enter` か `y` で実行し、`esc` か `n` で値を選ぶ所へ戻る。
根拠: Issue #326 (板 4-3、design-2.md 3 章)

#### Scenario: 今の値とこれからの値を見て決める
- **WHEN** 期日が 12/22・12/25・12/25 の 3 件に印を付け、期日に 12/25 を選ぶ
- **THEN** 確かめの窓に 3 件の今の値が並び、2 件は「同じ (送らない)」、送る数は 1 件と出て、`enter` で 1 件だけが積まれる

#### Scenario: 戻る
- **WHEN** 確かめの窓で `esc` を押す
- **THEN** 何も積まれず、値を選ぶ窓に戻る

### Requirement: 印の付いたものをまとめて消す
`verbs` の TUI は、印の付いたものを `d` で消すとき、種類ごとの数と名前を出して「やめる」を先にした確かめを通し、Asana のタスク・ローカルのタスク・参照のそれぞれを、1 件のときと同じ手順で処理しなければならない (MUST)。参照は外すだけとし、確かめのあいだに外れていても元の Asana のタスクを消してはならない。親と子の両方に印があれば、親を実際に消すときは子を二重に消さない。GitHub の Item と上げている途中のものは飛ばして数を出す。
根拠: Issue #326 (板 4-1、design-2.md 5 章)

#### Scenario: 確かめの間に参照が外れる
- **WHEN** 参照 2 件に印を付けて `d` を押し、確かめの間に別のプロセスが 1 件を外してから実行する
- **THEN** 残りの 1 件が外れ、Asana への削除は 0 件

#### Scenario: 混ざった印
- **WHEN** Asana のタスク 2 件、ローカルのタスク 1 件、GitHub の Item 1 件に印を付けて消す
- **THEN** outbox に削除が 2 件積まれ、ローカルの 1 件は控えを書いてから消え、GitHub の 1 件は飛ばしたと出る

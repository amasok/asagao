## MODIFIED Requirements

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

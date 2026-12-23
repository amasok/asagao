## ADDED Requirements

### Requirement: 足す窓は打った文の読み方を見せ、続けて足せる
TUI の足す窓は、打っているあいだ、作るときと同じ読み方の結果 (置く場所・期日・担当・タグ) を下の欄に出し、`enter` で足したあとも窓を開いたまま欄を空にして、同じ置き場所に続けて足せなければならない (MUST)。`tab` で作る場所 (タスク・サブタスク・⌂ ローカル) を替え、`ctrl+e` で同じ中身をエディタで書ける。空の欄で `enter` を押しても何も作らない。
根拠: Issue #326 (板 2-2、design-1.md 4 章)

#### Scenario: 続けて足す
- **WHEN** 足す窓で名前を打って `enter`、別の名前を打って `enter`、`esc` を押す
- **THEN** 2 件が同じ置き場所にでき、窓が閉じる

#### Scenario: 担当が決まらない
- **WHEN** 「佐藤」が 2 人いるときに `@佐藤` と打つ
- **THEN** 担当の欄に 2 人いることが出て、作る前に分かる

### Requirement: コメントの送り先を書く窓で見せる
TUI のコメントの書く窓は、Asana に送るか ⌂ ローカルに置くかをタブで見せ、`tab` で替えられなければならない (MUST)。Asana のタスクからは Asana、詳細の「⌂ ローカル」のタブと返事待ちからは ⌂ を最初に選び、前の選択は覚えない。ローカルのタスクには ⌂ だけを出す。Asana のときは通知の届く人数を、⌂ のときはだれにも通知しないことを出す。
根拠: Issue #326 (板 2-5、design-1.md 5 章)

#### Scenario: 返事待ちから書く
- **WHEN** Asana のタスクに付いた返事待ちで `c` を押し、文を書いて `enter` を押す
- **THEN** ローカルの会話に発言が増え、outbox には何も積まれない

#### Scenario: 改行を貼る
- **WHEN** 改行を含む文を書く窓に貼る
- **THEN** 送られずに、改行ごと欄に入る

## MODIFIED Requirements

### Requirement: TUI のタスク作成の入力
TUI のタスク作成 (`a`) とサブタスクの作成 (`S`) は、1 行の入力を、要件「クイック追加の文法」のとおりに読む (MUST)。名前の途中に日付の `due:…` があれば、読まなかったことをステータス行に出す。期日がなく、カレンダーを開いているときは、選んでいる日を期日にする (サブタスクでは使わない)。担当を読んだら、作成先の既定 (My Tasks なら自分、プロジェクトなら担当なし) の代わりにする。タグは作成のあとに付ける。ステータス行に、読んだもの (担当・期日・タグ) を出す。
根拠: tui/quickadd.go; tui/write.go (createTask); tui/subtasks.go (createSubtask); TestCreateTaskQuickAdd, TestCreateTaskQuickAddAssigneeInMyTasks, TestCreateSubtaskQuickAdd, TestCreateTaskInProject, TestCreateSubtask; Issue #326 (板 2-2)

#### Scenario: TUI で担当・期日・タグ付きのタスクを作る
- **WHEN** TUI の作成で `牛乳を買う @hanako 明日 #買い物` と入力する (hanako と 買い物 はキャッシュにある)
- **THEN** 名前は「牛乳を買う」、担当は hanako、期日は明日、タグは 買い物 になり、ステータス行に「担当: … / 期日: … / タグ: #買い物」が出る

#### Scenario: TUI で期日付きのタスクを作る
- **WHEN** TUI の作成で `買い物 牛乳 due:tomorrow` と入力する
- **THEN** 名前は「買い物 牛乳」、期日は明日になる。`買い物 due:tomorrow 牛乳` のように途中にある `due:` は読まず、名前に残す

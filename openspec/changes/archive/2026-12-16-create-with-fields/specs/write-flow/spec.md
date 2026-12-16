## MODIFIED Requirements

### Requirement: タスク作成の入力
タスク作成の入力は、CLI では名前・親・プロジェクト・セクション・期日 (`--due`)・担当・説明・種類 (`--type`)・カスタムフィールド (`--field <名前>=<値>`、繰り返せる)、MCP では CLI と同じ欄 (`resource_subtype`・`custom_fields`) と `tags` (タグは作成のあとに別のトランザクションで付ける) (MUST)。名前が空なら store が「タスク名が空です」で断る。種類とカスタムフィールドは、作成と同じトランザクションで積み、1 回の呼び出しの書き込みとして 1 件の承認待ちに入る。
根拠: cli/write.go:166-199; mcpserver/server.go:227-236, :464-513; store/outbox.go:261-262; TestCreateTaskAssignee, TestCreateSubtaskAndAssignByName; Issue #280 (design.md 1・2 章)

#### Scenario: 名前が空
- **WHEN** CLI か MCP で、空白だけの名前でタスクを作る
- **THEN** 「タスク名が空です」のエラーになり、outbox に積まない

#### Scenario: マイルストーンをフィールド付きで作る
- **WHEN** MCP の `create_task` を `project`・`resource_subtype: "milestone"`・`custom_fields: {"優先度": "高"}` で呼ぶ
- **THEN** outbox は `create_task` の 1 行で、payload に `resource_subtype` と、優先度のフィールドの gid と「高」の選択肢の gid が入る

### Requirement: クイック追加の文法
クイック追加の文法は、入力の末尾から語を 1 つずつ読み、`@名前` を担当、`#名前` を既存のタグ、期日の形 (`dates.Parse` が読むもの、または `due:<期日>`) を期日、`type:<種類>` (タスクの種類か、作る先のプロジェクトのカスタムタイプの空白を含まない名前) を種類にする (MUST)。それ以外の語 (日付として読めない `due:…`、種類として読めない `type:…` も) にぶつかったら止め、そこまでを名前にする (語の間の空白はそのまま)。最初の語はいつも名前。`\@` `\#` は記号をそのまま名前に入れる。全角の `＠` `＃` は半角と同じに読む。
根拠: app/quickadd.go (ParseQuickAdd, matchType); TestParseQuickAdd, TestParseQuickAddType; Issue #280 (design.md 6 章)

#### Scenario: 名前の途中の語は読まない
- **WHEN** TUI の作成で `明日の準備 #12 の件` と入力する
- **THEN** 名前は「明日の準備 #12 の件」のままで、期日もタグも付かない

#### Scenario: 種類を読む
- **WHEN** TUI の作成で `β版リリース 明日 type:milestone` と入力する
- **THEN** 名前は「β版リリース」、期日は明日、種類はマイルストーンになり、ステータス行に「期日: … / 種類: マイルストーン」が出る

#### Scenario: 読めない種類
- **WHEN** TUI の作成で `β版 type:foo` と入力し、foo がタスクの種類でもカスタムタイプでもない
- **THEN** 名前は「β版 type:foo」のままで、ステータス行に読まなかったことが出る

## ADDED Requirements

### Requirement: 作成の種類とフィールドは書く前に確かめる
作成の種類とカスタムフィールドは、何かを書く前にすべて解決して確かめなければならない (MUST)。次のときは何も書かず、outbox にも積まずに断る: 種類が読めない、プロジェクトに作らないのにカスタムタイプを渡した、マイルストーンと開始日を一緒に渡した、プロジェクトに作らないのにカスタムフィールドを渡した、作る先のプロジェクトに無いフィールド、2 つの名前が同じフィールドに当たる、書けないフィールド、空の値 (`null`・空文字)、無い選択肢、作る先のワークスペースで Asana がカスタムフィールドを 402 で断ってから間もない。フィールドは作る先のプロジェクトのものから、`update_task` と同じ決まり (gid・名前の完全一致・一意な部分一致) で探す。
根拠: 実装で書く (design.md 1.3)

#### Scenario: マイルストーンと開始日
- **WHEN** `create_task` を `resource_subtype: "milestone"` と `start_on` で呼ぶ
- **THEN** `start_on` の誤りとして断り、タスクも outbox の行も作らない

#### Scenario: プロジェクト無しのフィールド
- **WHEN** `create_task` を `parent` と `custom_fields` で呼ぶ
- **THEN** カスタムフィールドはプロジェクトに作るときだけだと断り、何も書かない

### Requirement: 作成のカスタムタイプは作成のあとに付ける
作成にカスタムタイプを渡したときは、作成の行の payload に入れず、作成のあとに送る `update_task` の行として、同じトランザクションで積まなければならない (MUST)。承認が要るときは、2 つの行が同じ 1 件の承認待ちに入る。
根拠: 実装で書く (design.md 2 章)

#### Scenario: カスタムタイプで作る
- **WHEN** `--require-approval` のサーバーで、プロジェクトのカスタムタイプ「バグ」を `resource_subtype` に渡して `create_task` を呼ぶ
- **THEN** 承認待ちは 1 件で、その中に `create_task` と、カスタムタイプを付ける `update_task` の 2 行がある

### Requirement: ローカルだけのタスクの作成の種類とフィールド
ローカルだけのタスクを作るとき、種類は断らなければならない (MUST)。カスタムフィールドは、置いた先が Asana のプロジェクトか Asana のタスクの下なら、その先のフィールドのローカルの値として作成と同じトランザクションで書き、置いた先がローカルのプロジェクトなら断る。どちらも Asana には積まない。
根拠: 実装で書く (design.md 4.1)

#### Scenario: Asana のプロジェクトに置いたローカルのタスク
- **WHEN** `create_task` を `local_only: true`・Asana のプロジェクト・`custom_fields` で呼ぶ
- **THEN** タスクはローカルに作られ、フィールドはローカルの値になり、outbox には何も積まれない

#### Scenario: ローカルのタスクに種類
- **WHEN** `create_task` を `local_only: true` と `resource_subtype: "milestone"` で呼ぶ
- **THEN** ローカルだけのタスクは種類を持たないと断り、何も書かない

### Requirement: 承認の画面に作成の種類とフィールドを出す
承認待ちの作成の行の詳細は、種類と、カスタムフィールドの名前と値の表示 (gid ではなく選択肢・人の名前) を出さなければならない (MUST)。名前と値は端末の制御文字を取り除いて出す。
根拠: 実装で書く (design.md 4.4)

#### Scenario: 承認待ちのマイルストーン
- **WHEN** 承認待ちに、優先度「高」のマイルストーンの作成がある
- **THEN** 承認の画面の詳細に「種類: マイルストーン」と「優先度: 高」が出る

### Requirement: クイック追加の種類の読み方
クイック追加の `type:<種類>` は、タスクの種類 (`task`・`milestone`・`approval` と日本語の名前) をどこでも読み、カスタムタイプの名前は作る先の Asana のプロジェクトが決まっているときだけ、そのプロジェクトのものから読まなければならない (MUST)。サブタスクと My Tasks ではタスクの種類だけを読む。`type:` が 2 つあれば末尾に近いほうを使う。読んだ種類は、ステータス行 (CLI は出力と `--json` の `quick`) に出す。
根拠: app/quickadd.go (loadQuickAddCandidates); app/usecases.go (QuickAdd.In); tui/quickadd.go; cli/quickadd.go; TestQuickAddInProject, TestCreateTaskQuickAddCustomType, TestCreateQuickCustomType

#### Scenario: プロジェクトのカスタムタイプを読む
- **WHEN** カスタムタイプ「バグ」のあるプロジェクトを TUI で見ていて、`直す type:バグ` と入力する
- **THEN** 名前は「直す」で作られ、そのあとの `update_task` でカスタムタイプ「バグ」が付き、ステータス行に「種類: バグ」が出る

#### Scenario: サブタスクではカスタムタイプの名前を読まない
- **WHEN** `S` で `調べる type:バグ` と入力する
- **THEN** 名前は「調べる type:バグ」のままで、ステータス行に読まなかったことが出る

### Requirement: クイック追加の種類を読まないとき
ローカルだけのタスクの作成 (TUI のローカルの追加、CLI の `--quick` と `--local-only` か `desk:` の親・プロジェクト・セクション) では、期日だけを読み、`type:` (と `@`・`#`) を名前に残して、種類 (と担当・タグ) を持たないことを出さなければならない (MUST)。CLI の `--quick` で `type:` と `--type` を一緒に渡したら、何も書かずに断る。
根拠: app/quickadd.go (ParseQuickAddDates); tui/quickadd.go (quickCreateOnDesk); cli/quickadd.go (readQuickAddLocal); TestParseQuickAddDatesType, TestCreateTaskQuickAddTypeOnDesk, TestCreateQuickLocalKeepsMarks, TestCreateQuickTypeAndFlag

#### Scenario: ローカルのタスクの type:
- **WHEN** ローカルのプロジェクトで `メモ 明日 type:milestone` と入力する
- **THEN** 名前は「メモ type:milestone」、期日は明日になり、ステータス行に種類を持たないので名前に残したことが出る

#### Scenario: CLI の type: と --type
- **WHEN** `task create --quick "β版 type:milestone" --type approval` を実行する
- **THEN** 種類が 2 か所で指定されているというエラーになり、outbox に積まない

### Requirement: CLI で期日だけを変える
CLI の `task due <gid> <日付|"">` は、タスクの期日を変え、`""` なら外さなければならない (MUST)。`--start <日付|"">` で開始日も同じ 1 回の変更で変える。開始日があるタスクの期日だけを外す・開始日が期日より後になる・期日なしに開始日を付けるときは、`task start` と同じ use case の検査で断り、何も積まない。日付として読めない値は、位置引数ならその値を、`--start` なら `--start:` を付けて断る。
根拠: cli/write.go (taskDueCmd, datesErr, withStart); cli/text_task.go (tDueSet, tDueCleared, tWithStart, tWithStartCleared); TestTaskDueCommand, TestTaskDueRefused; Issue #280 (#278 で約束したもの)

#### Scenario: 期日を変える
- **WHEN** `task due t1 2026-12-10` を実行する
- **THEN** 「期日を 2026-12-10 にしました」と出て、`update_task` に `due_on` が積まれる

#### Scenario: 開始日のあるタスクの期日を外す
- **WHEN** 開始日のあるタスクに `task due <gid> ""` を実行する
- **THEN** 期日だけは消せないというエラーになり、何も積まない。`task due <gid> "" --start ""` なら両方を外す

### Requirement: CLI で種類と開始日を一緒に変える
CLI の `task type <gid> <種類>` は、`--start <日付|"">` を付けると、種類と開始日を同じ 1 回の変更で積まなければならない (MUST)。開始日のあるタスクは、`task type <gid> milestone --start ""` で 1 回でマイルストーンにできる。`--start` なしで開始日のあるタスクをマイルストーンにするのは、今どおり断る。
根拠: cli/write.go (taskTypeCmd); TestTaskTypeWithStart; Issue #280

#### Scenario: 開始日のあるタスクをマイルストーンにする
- **WHEN** 開始日のあるタスクに `task type <gid> milestone --start ""` を実行する
- **THEN** 種類はマイルストーン、開始日は空になり、「種類を「マイルストーン」にしました（開始日も外しました）」と出る

## MODIFIED Requirements

### Requirement: ローカルのタスクで使える項目
ローカルのタスクは名前・説明 (Markdown)・完了・期日・開始日・種類 (タスクかマイルストーン)・親・セクション・並び・コメントを持つ (MUST)。それ以外 (担当者・タグ・フォロワー・カスタムフィールド・依存・添付・作業時間・いいね・承認・カスタムタイプ・複製・テンプレート) をローカルに使おうとしたら、使える項目と `send_to_asana` を挙げたエラーにし、何も変えない。MCP の `assignee: "me"` だけは何もせずに受け付ける。
根拠: 実装で書く。種類は Issue #293 (design.md 2 章)

#### Scenario: タグを付けようとする
- **WHEN** MCP の `update_task` にローカルのタスクの gid と `add_tags` を渡す
- **THEN** 「local-only task」と使える項目を含むエラーになり、タスクは変わらない

#### Scenario: ローカルのタスクを複製しようとする
- **WHEN** MCP の `duplicate_task` にローカルのタスクの gid を渡す
- **THEN** 「works on Asana only」を含むエラーになり、Asana に問い合わせない

#### Scenario: ローカルに承認のタスクを作ろうとする
- **WHEN** MCP の `create_task` を `local_only: true`・`resource_subtype: "approval"` で呼ぶ
- **THEN** ローカルのタスクはタスクとマイルストーンだけだというエラーになり、何も作らない

## ADDED Requirements

### Requirement: ローカルのマイルストーン
ローカルのタスクは種類 `default_task` か `milestone` を持ち、MCP の `create_task` (`local_only` か `desk:` の置き先)・`update_task`、CLI の `task create --local-only --type`・`task type`、TUI のクイック追加の `type:<種類>` と詳細の「種類」で決められなければならない (MUST)。今あるローカルのタスクは `default_task` とする。`get_task`・`list_tasks`・`task show --json`・`task list --json` のローカルの行は、その種類を `resource_subtype` で返す。`--allow-write` で許可を絞ったサーバーでは、ローカルの作成の種類も `update_task` の `resource_subtype` の許可に従う。
根拠: Issue #293 (design.md 2・3・4 章)

#### Scenario: ローカルにマイルストーンを作る
- **WHEN** MCP の `create_task` を `local_only: true`・`resource_subtype: "milestone"`・`due_on: "2026-12-20"` で呼ぶ
- **THEN** ローカルにマイルストーンができ、`get_task` はその gid に `resource_subtype: "milestone"` を返し、Asana には何も積まない

### Requirement: ローカルのマイルストーンは開始日を持てない
ローカルのマイルストーンは、Asana と同じく開始日を持ってはならない (MUST NOT)。開始日付きのマイルストーンの作成、マイルストーンへの開始日の設定、開始日のあるタスクのマイルストーンへの変更 (同じ呼び出しで開始日を消すときを除く) は、何も変えずに断る。期日は要らない。
根拠: Issue #293 (design.md 2.2)

#### Scenario: 開始日付きで作ろうとする
- **WHEN** `asagao task create 設計の合意 --local-only --type milestone --start 12/18 --due 12/20` を実行する
- **THEN** マイルストーンは開始日を持てないというエラーで終わり、何も作らない

#### Scenario: 開始日のあるタスクをマイルストーンにする
- **WHEN** 開始日のあるローカルのタスクに `update_task {resource_subtype: "milestone"}` を呼び、次に `update_task {resource_subtype: "milestone", start_on: ""}` を呼ぶ
- **THEN** 1 回目は何も変えずに断り、2 回目は開始日が消えてマイルストーンになる

### Requirement: 上げるときに種類を保つ
`send_to_asana` (CLI の `task send`、TUI の `~`) は、上げるタスクとサブタスクのそれぞれを、ローカルの種類のまま Asana に作らなければならない (MUST)。マイルストーンは作成の 1 回の呼び出しで `resource_subtype: milestone` にし、作ったあとに変えない。`dry_run` (タスクとプロジェクトを上げるときの両方) は上げるタスクと残るサブタスクのそれぞれに `resource_subtype` を返す。上げたときの種類を送った記録に残し、上げられずにローカルに戻るときは、その間に変えた種類がタスクかマイルストーンなら書き戻し、それ以外なら上げたときの種類のまま残す。`copy_to_local` は Asana のマイルストーンをマイルストーンのまま写し、承認とカスタムタイプは普通のタスクとして写して `dropped` に `resource_subtype` を入れる。`send_to_github` は種類を運ばない。
根拠: Issue #293 (design.md 5 章)

#### Scenario: マイルストーンをサブタスクごと上げる
- **WHEN** サブタスク 2 件 (うち 1 件がマイルストーン) を持つローカルのマイルストーンを `send_to_asana {"gid": "desk:…", "project": "API 移行"}` で上げる
- **THEN** Asana への 3 件の作成のうち、根とそのサブタスクの 2 件が `resource_subtype: milestone` で作られ、もう 1 件には種類が付かない

#### Scenario: 下見に種類が出る
- **WHEN** ローカルのマイルストーンに `send_to_asana` を `dry_run: true` で呼ぶ
- **THEN** 何も積まずに、`dry_run.tasks` のそのタスクに `resource_subtype: "milestone"` が出る

#### Scenario: Asana のマイルストーンを写す
- **WHEN** Asana のマイルストーンに `copy_to_local` を呼ぶ
- **THEN** ローカルにマイルストーンとして写り、`dropped` に `resource_subtype` は入らない

### Requirement: TUI でローカルのマイルストーンを示す
TUI は、ローカルのマイルストーンを、一覧・ボード (複数行と 1 行のカード)・タイムラインで Asana のマイルストーンと同じく名前の頭の金色の `◆` で示し (Asana のタスクに混じるときは、カードでも `⌂` のあと)、詳細に「種類」を出さなければならない (MUST)。詳細の「種類」の選び窓は、ローカルのタスクではタスクとマイルストーンだけを並べる。上げる確認は、マイルストーンのまま上げることと、サブタスクのうちのマイルストーンの数を書く。
根拠: Issue #293 (design.md 6 章)

#### Scenario: ローカルのプロジェクトの一覧
- **WHEN** ローカルのマイルストーンと普通のタスクがあるローカルのプロジェクトを開く
- **THEN** マイルストーンの行だけ、名前の頭に `◆` が付く

#### Scenario: 種類を選ぶ
- **WHEN** ローカルのタスクの詳細で「種類」に `enter` を押す
- **THEN** 選び窓には「タスク」と「マイルストーン」だけが出る

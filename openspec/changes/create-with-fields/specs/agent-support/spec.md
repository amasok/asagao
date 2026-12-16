## ADDED Requirements

### Requirement: MCP の create_task で種類とフィールドを渡す
MCP の `create_task` は、引数 `resource_subtype` (`default_task`・`milestone`・`approval`、または作る先のプロジェクトのカスタムタイプの名前か gid) と `custom_fields` (作る先のプロジェクトのフィールドを名前か gid で。値の書き方は `update_task` と同じ) を持たなければならない (MUST)。1 回の呼び出しで作るので、承認が要るときも承認待ちは 1 件になる。カスタムタイプを渡したときは、作成のあとに付けることを返事の `note` で知らせる。作成のカスタムフィールドは、確認札の必須 (`[write] require_confirm`) の対象にしない。
根拠: 実装で書く (design.md 1.1・4.3)

#### Scenario: 承認待ち 1 件でマイルストーンを作る
- **WHEN** `--require-approval` のサーバーで、`create_task` を `resource_subtype: "milestone"` と `custom_fields` で呼ぶ
- **THEN** 承認待ちは 1 件で、承認すると、Asana に種類とフィールド付きのタスクが 1 回の作成で作られる

#### Scenario: 確認札が必須でも作成のフィールドは書ける
- **WHEN** `--require-confirm` のサーバーで、`create_task` を `custom_fields` 付きで `confirm` なしで呼ぶ
- **THEN** 断らずに作成を積む

### Requirement: CLI の task create で種類とフィールドを渡す
CLI の `task create` は、`--type <種類>` と、繰り返せる `--field <名前>=<値>` を持たなければならない (MUST)。`--field` は最初の `=` で名前と値に分け、値の `,` では分けない (multi_enum・人の値は `task field` と同じく値の中の `,` で区切る)。`=` が無いか値が空なら、何も書かずに断る。
根拠: 実装で書く (design.md 1.2)

#### Scenario: 複数の選択肢
- **WHEN** `asagao task create 名前 --project P --field タグ=A,B` を実行し、タグが multi_enum のフィールド
- **THEN** タグの値は A と B の 2 つになる

#### Scenario: 値の無い --field
- **WHEN** `asagao task create 名前 --project P --field 優先度` を実行する
- **THEN** 書き方の誤りとして断り、何も書かない

### Requirement: 許可を絞ったサーバーの作成の種類とフィールド
`asagao mcp --allow-write` で許可を絞ったサーバーでは、`create_task` の `custom_fields` と `resource_subtype` は、`update_task` の同じ引数の許可に従わなければならない (MUST)。許されていないフィールドや種類を渡した `create_task` は、何も書かずに断る。
根拠: 実装で書く (design.md 1.4)

#### Scenario: 許していないフィールド
- **WHEN** `--allow-write create_task,update_task:custom_fields=Status` のサーバーで、`create_task` を `custom_fields: {"予算承認": "済"}` で呼ぶ
- **THEN** 許されていないフィールドとして断り、タスクも outbox の行も作らない

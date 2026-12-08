## ADDED Requirements

### Requirement: MCP の書き込みを起動の引数で絞る
`asagao mcp --allow-write <指定>` (何回でも書ける) で起動した MCP サーバーは、指定で許した書き込みだけをする (MUST)。指定は `<道具>`、`update_task:<引数>`、`update_task:custom_fields=<欄>,...`・`update_task:append_custom_fields=<欄>,...` の形で、同じ道具の指定は足し合わせる。許していない書き込みの道具は一覧に出さず、名前で呼ばれたら何も書かずに、許されている書き込みを添えて断る。許可は起動の引数だけで決まり、道具からは変えられない。
根拠: Issue #188 (design.md 2・3.1 章)

#### Scenario: 許していない道具を呼ぶ
- **WHEN** `--allow-write update_task:custom_fields=Status` で起動し、`delete_task` を呼ぶ
- **THEN** `tools/list` に `delete_task` は無く、呼び出しは許されている書き込みを添えたエラーで終わり、outbox は増えない

### Requirement: update_task の引数と欄を許可で確かめる
`update_task` は、デコードした引数のうち許していないものが 1 つでもあれば何も書かずに断る (MUST)。`gid`・`dry_run`・`confirm` はいつも、`append_separator` は `append_custom_fields` を許せば、`add_missing_options` は指定したときだけ使える。欄は、解決した後の欄の gid と名前 (大文字小文字を区別しない) で比べ、Asana のタスク・手元のタスク・GitHub の Item のどれでも、`dry_run` の計画と書き込みの前に確かめる。GitHub の Item の欄は、`gh:` を付けて許した欄だけを許す。
根拠: Issue #188 (design.md 3.2・3.3)

#### Scenario: 許していない引数を混ぜる
- **WHEN** 同じサーバーで `update_task` に `custom_fields: {"Status": "Done"}` と `name: "x"` を渡す
- **THEN** 何も書かずに `name` が許されていないと断る

#### Scenario: 別の欄を gid で渡す
- **WHEN** 同じサーバーで `update_task` の `custom_fields` に「Priority」の欄の gid を渡す
- **THEN** 解決した欄が「Priority」なので、`dry_run` でも何も書かずに断る

#### Scenario: 許した欄を gid で渡す
- **WHEN** 同じサーバーで「Status」の欄の gid を `custom_fields` に渡す
- **THEN** 書く

#### Scenario: GitHub の Item の同じ名前の欄
- **WHEN** 同じサーバーで GitHub の Item (`gh:PVTI_…`) の「Status」を `custom_fields` で変えようとする
- **THEN** `gh:Status` を許していないので、何も積まずに断り、1 時間の上限の回数も減らない

### Requirement: 許可の指定の誤りで起動しない
`asagao mcp` は、`--allow-write` の指定に誤り (書き込みの道具でない名前、`update_task` に無い引数、`update_task` 以外の道具の引数、`custom_fields`・`append_custom_fields` 以外の `=`、空の値や空の欄の名前、いつも使える引数だけの指定) があるとき、また `--read-only` と一緒のときは、理由と正しい候補を出して起動しない (MUST)。欄の名前は起動のときに確かめない。
根拠: Issue #188 (design.md 2.4)

#### Scenario: 道具の名前を書き間違える
- **WHEN** `asagao mcp --allow-write update_tsk` を動かす
- **THEN** 書き込みの道具ではないことと、書ける道具の一覧を出して止まる

#### Scenario: read-only と一緒
- **WHEN** `asagao mcp --read-only --allow-write add_comment` を動かす
- **THEN** 一緒に使えないと出して止まる

### Requirement: 許されている書き込みをエージェントに知らせる
`--allow-write` のとき、MCP の instructions は、許されている書き込みと、それが起動のときに決まり道具からは変えられないことを 1 段落で書く (MUST)。`update_task` を引数か欄で絞ったときは、その説明にも書く。`--allow-write` が無いときは書かない。
根拠: Issue #188 (design.md 3.5)

#### Scenario: 絞ったサーバーの instructions
- **WHEN** `--allow-write update_task:append_custom_fields=PR` で起動して instructions を読む
- **THEN** `update_task` の `append_custom_fields` の「PR」だけが許されていると書いた段落がある

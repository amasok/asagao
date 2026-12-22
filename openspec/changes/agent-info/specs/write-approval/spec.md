## MODIFIED Requirements

### Requirement: 承認の記録を読む
`asagao approval list [--all] [--json]`・`asagao approval show <id> [--json]` と MCP の `list_approvals`・`get_approval` は、何も書かず、Asana と鍵を読まずに承認の記録を返す (MUST)。一覧の 1 件は `tool`・`scope`・`id`・`kind`・`summary`・`fingerprint`・`created_by`・`created_at`・`state`・`target_gids`・`changes` (と、`held`・`failed` の `reason`) を持ち、`web_path` は asagao web があるときだけ出す。`recorded.signature_checked` はいつも `false`。MCP の 2 つの道具は `--read-only` でも出す。
根拠: 実装で書く (design-read.md)、Issue #338

#### Scenario: 一覧の形
- **WHEN** 承認待ちが 1 件ある状態で `asagao approval list --json` を実行する
- **THEN** `schema_version: 1` と、上の鍵を持つ 1 件が返り、`web_path` は無い

#### Scenario: 読むだけの MCP
- **WHEN** `asagao mcp --read-only` で `list_approvals` を呼ぶ
- **THEN** 承認待ちの一覧が返る

#### Scenario: 署名を確かめたと言わない
- **WHEN** 承認済みの承認を `get_approval` で読む
- **THEN** `recorded.signature_checked` は `false`

### Requirement: write_batch は書き込みの許可に従う
MCP の `--allow-write` で起動したとき、`write_batch` は名前で許したときだけ出し、中の各件をその `op` の道具を呼んだときと同じ許可の確かめで前もって見て、許されない件があれば何件目かを答えて何も書いてはならない (MUST NOT)。`custom_fields` の欄と `append_custom_fields` の欄は別々に確かめ、書くときは確かめた欄の gid に書く。`--pull-only` では隠さない。
根拠: Issue #294 (design-batch.md 2.1)、追記は Issue #337 (agent-info の design.md 2.3)

#### Scenario: 許していない道具
- **WHEN** `--allow-write update_task` で起動した MCP の `tools/list` を見る
- **THEN** `write_batch` は無い

#### Scenario: 許していない欄
- **WHEN** `--allow-write write_batch,update_task` (カスタムフィールドは許していない) で、2 件目が `custom_fields` を持つまとめを渡す
- **THEN** 2 件目が許されていないと答え、承認も outbox の行も増えない

#### Scenario: 追記だけを許す
- **WHEN** `--allow-write write_batch --allow-write 'update_task:append_custom_fields=PR'` で、PR への追記の件と、別のタスクの PR を `custom_fields` で置き換える件を渡す
- **THEN** 2 件目が許されていないと答え、1 件目も書かない

## ADDED Requirements

### Requirement: まとめの中でテキストの欄に追記する
`write_batch` と `asagao batch run` の `update_task` の `args` は `append_custom_fields` と `append_separator` を受け、単独の `update_task` と同じ決まり (テキストの欄だけ、すでにあれば何もしない、長さと使えない文字、`custom_fields` と同じ欄は断る) で確かめ、送るときに Asana にある値の後ろへ足さなければならない (MUST)。同じまとめで作るタスク (`$ref`) への追記と、同じまとめの同じタスクの同じ欄への追記と置き換えの混在は、何も書かずに断る。同じ欄への 2 回の追記は 1 つの行にまとめる。
根拠: Issue #337 (agent-info の design.md 2 章)

#### Scenario: 追記と状態の変更を 1 つの承認にする
- **WHEN** `required` で、PR 欄への追記と作業ステータスの変更を、`reason` を付けて `write_batch` に渡す
- **THEN** 2 行の承認が 1 つ積まれ、理由が付く

#### Scenario: 待つ間にほかの人が URL を足す
- **WHEN** まとめで追記を積んだあと、承認の前に Asana の PR 欄に別の URL が足され、利用者が承認して送る
- **THEN** 別の URL は残り、その後ろに追記の URL が足される

#### Scenario: 作るタスクへの追記
- **WHEN** `ref: "t1"` の `create_task` のあとに、`$t1` への `append_custom_fields` を渡す
- **THEN** 2 件目を断り、`create_task` の `custom_fields` に書くよう伝え、何も書かない

#### Scenario: 追記と置き換えを混ぜる
- **WHEN** 1 件目で PR に追記し、2 件目で同じタスクの PR を gid で指して `custom_fields` で置き換える
- **THEN** 2 件目を断り、何も書かない

#### Scenario: 確認の札
- **WHEN** 札が必須で、追記のまとめを `dry_run` したあと、`append_separator` だけを変えて同じ札で渡す
- **THEN** 札が違うと断り、何も書かない

### Requirement: 承認の一覧に対象と変更の短い一覧を出す
承認の一覧の各件は、今送ることになっている行について、対象の gid を重なりを除いて全部 `target_gids` に、行ごとの操作の種類・対象・欄の名前・前と後の値を `changes` に載せなければならない (MUST)。文字列は 1 行にして 80 文字まで、`changes` は 1 つの承認につき 20 行までで切り、切った項目の名前を `cut` に、載せていない行の数を `changes_omitted` に出す。追記の行は、足す文字列を前と後とは別の `append` に 1 つ 200 文字まで載せる。人が書き換えた行は書き換えたあとの値を出し、外した行は出さない。種類ごとに決めた項目だけを出し、手元のファイルの場所は出さない。`null` は空だけに使い、前の値が分からなければ `before` を省く。このために足す問い合わせの数は、承認の数で増やさない。`changes` は指紋・署名・承認の可否に使わない。
根拠: Issue #338 (agent-info の design.md 3 章)

#### Scenario: URL が並ぶ欄への追記
- **WHEN** 80 文字を超える値を持つ PR 欄に URL を足す承認を `approval list --json` で読む
- **THEN** `before` と `after` は頭の 80 文字で、`cut` に両方の名前があり、`append` に足す URL が切れずに入る

#### Scenario: 21 行の承認
- **WHEN** 21 個のタスクを変える承認を `list_approvals` で読む
- **THEN** `target_gids` は 21 個、`changes` は 20 個、`changes_omitted` は 1

#### Scenario: セクションを移す
- **WHEN** 「進行中」にあるタスクを「完了」に移す承認を一覧で読む
- **THEN** `section` の `before` は「進行中」、`after` は「完了」

#### Scenario: 概要の題名だけを変える
- **WHEN** プロジェクトの概要の題名だけを変える承認を一覧で読む
- **THEN** `fields` は `title` だけで、`text` は無い

#### Scenario: 人が行を外す
- **WHEN** 2 行の承認の 1 行を利用者が外したあと、一覧を読む
- **THEN** 外した行は `changes` にも `target_gids` にも無く、`edited` は `true`

#### Scenario: 新しいタスクを送り終える
- **WHEN** `create_task` の承認を積んで一覧を読み、送り終えてから `--all` で読む
- **THEN** 前の `target_gids` は `local:` の gid、後は Asana の gid

#### Scenario: 捨てた承認
- **WHEN** 3 行の承認を捨てたあと `--all` で読む
- **THEN** `target_gids` と `changes` は空の配列で、`changes_omitted` は 3

### Requirement: 承認の要約は欄の名前を先に書く
承認の要約 (`summary`) は、変える欄の名前 (カスタムフィールドはその名前、欄の無い操作は操作の名前) を先に、対象の名前を後に書き、60 文字までにしなければならない (MUST)。欄の部分は 36 文字までにして対象の名前を残し、「ほか N 件」は切らない。前に積んだ承認の要約は作り直さない。要約は指紋に入れない。
根拠: Issue #338 (agent-info の design.md 4 章)

#### Scenario: 長い名前のタスクの欄を変える
- **WHEN** 名前が 80 文字のタスクの、カスタムフィールド「作業ステータス」と「PR」を変える承認を積む
- **THEN** 要約は「作業ステータス, PR: 」で始まり、60 文字以内で、後ろのタスク名が切れる

#### Scenario: 更新する前に積んだ承認
- **WHEN** 前の版で積んだ承認を、更新したあとに一覧で読む
- **THEN** `summary` は前の並びのままで、指紋も変わらない

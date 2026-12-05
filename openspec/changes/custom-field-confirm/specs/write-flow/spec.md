## ADDED Requirements

### Requirement: テキストのカスタムフィールドへの追記
TUI・CLI・MCP は、テキストのカスタムフィールドに、今の値を残して後ろに文字列を足す追記を持つ (MUST)。前が空なら後は足す文字列だけ、前があれば半角空白で区切ってつなぐ。前に足す文字列が区切りで区切られた形ですでにあれば (前と同じ、それと区切りで始まる、区切りとそれで終わる、区切りで囲んだそれを含む) 何もしない。足す文字列は前後の空白を取り、空・1 KiB (バイト) を超える・正しくない UTF-8・制御文字 (C0・DEL・C1。改行・タブを含む)・双方向の書式文字を含むなら断る。テキスト以外の項目への追記は断る。手元だけのタスクの手元の値にも追記できる。
根拠: 実装で書く (design.md 4 章)

#### Scenario: URL を足す
- **WHEN** 「PR」が `https://github.com/o/r/pull/1` のタスクに、MCP の `update_task` で `append_custom_fields: {"PR": "https://github.com/o/r/pull/2"}` を渡す
- **THEN** 「PR」は `https://github.com/o/r/pull/1 https://github.com/o/r/pull/2` になる

#### Scenario: 同じものを 2 度足す
- **WHEN** 同じ URL をもう一度追記する
- **THEN** 値は変わらず、outbox に何も積まない

#### Scenario: テキスト以外への追記
- **WHEN** CLI で `asagao task field <gid> 優先度 --append 高` を実行する
- **THEN** 「追記できるのはテキストの項目だけです」で断り、何も変えない

#### Scenario: 制御文字を含む追記
- **WHEN** MCP で、改行を含む文字列を `append_custom_fields` に渡す
- **THEN** 断り、キャッシュも outbox も変えない

### Requirement: カスタムフィールドの変更の前後を確かめる
MCP の `update_task` は `dry_run: true` のとき、`custom_fields`・`append_custom_fields` の変更ごとに項目・種類・op (`set`・`append`)・前・後 (表示の文字列) を返し、確認札 (`confirm`) を返す (MUST)。何も書かず、Asana に要求を出さない。後が前と同じ項目には `unchanged: true` を付け、全部が同じなら札を返さない。未送信の変更 (`pending`・`conflict`・`sending`) がある項目には `unsent: true` を付け、札を返さない。`dry_run` と `confirm` は、項目の変更のほかの引数と一緒に使えず、一緒に渡せば断る。GitHub の Item には使えない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: 前と後を見る
- **WHEN** 「優先度」が「中」のタスクに、`update_task` を `custom_fields: {"優先度": "高"}, dry_run: true` で呼ぶ
- **THEN** `changes` に `{"field": "優先度", "op": "set", "before": "中", "after": "高"}` と `confirm` が返り、キャッシュと outbox は変わらず、偽 Asana に要求が届かない

#### Scenario: 未送信の変更がある項目
- **WHEN** オフラインで「優先度」を変えたあと、同じ項目を `dry_run` する
- **THEN** その項目に `unsent: true` が付き、`confirm` は返らない

#### Scenario: ほかの引数と一緒
- **WHEN** `update_task` を `name` と `custom_fields` と `dry_run: true` で呼ぶ
- **THEN** 断り、何も変えない

### Requirement: CLI の項目の変更の前後と確認札
CLI の `task field --dry-run` は、今の写しの上の実行に加えて、前・後・確認札を出す (MUST)。`--json` では `changes` と `confirm` を MCP と同じ形で出す。札は、タスク・アカウント・項目ごとの op と前と後のハッシュで、期限を持たず、MCP と CLI で同じものになる。
根拠: 実装で書く (design.md 2.4・5 章)

#### Scenario: CLI で前後を見る
- **WHEN** `asagao task field <gid> PR --append https://github.com/o/r/pull/2 --dry-run` を実行する
- **THEN** 前・後・確認札を出し、ストアと outbox は変わらない

### Requirement: 確認札を付けた変更は前が変わっていれば書かない
MCP の `update_task` に `confirm`、CLI の `task field` に `--confirm` を付けたとき、asagao は、変更を組み立て直して札が同じときだけ書き、全部の項目について、手元の値が前と同じか、未送信の操作がないかを 1 つのトランザクションの中で確かめ、1 つでも違えば何も書かず (足す選択肢も積まず)「前か後が確かめたときと違います」で断る (MUST)。札の比べ方は長さと中身の両方を一定時間で比べる。渡したのに空の札は断る。札なしの書き込みは今のまま書ける。
根拠: 実装で書く (design.md 2.3)

#### Scenario: 札を付けて書く
- **WHEN** `dry_run` の札を付けて、同じ引数で `update_task` を呼ぶ (オンライン)
- **THEN** 書いて送り、`sent: true` を返す

#### Scenario: 間に手元の値が変わった
- **WHEN** `dry_run` のあと TUI で同じ項目を変え、前の札で `update_task` を呼ぶ
- **THEN** 断り、TUI で変えた値のまま、outbox に新しい変更を積まない

#### Scenario: 2 項目のうち 1 つだけ前が変わった
- **WHEN** 「優先度」と「PR」を `dry_run` したあと TUI で「PR」だけを変え、前の札で `update_task` を呼ぶ
- **THEN** 断り、「優先度」も変わらず、outbox に何も積まない

#### Scenario: 札が違う
- **WHEN** `dry_run` の札と違う札、または空の札で `update_task` を呼ぶ
- **THEN** 断り、何も変えない

### Requirement: TUI の追記と前後の知らせ
TUI の詳細で、テキストのカスタムフィールドの行で `+` を押すと、今の値と、打つたびに計算した後の値を見せて追記の入力欄を開く (MUST)。テキスト以外の項目なら「追記できるのはテキストの項目だけです」と知らせる。項目の設定と追記を保存したら、状態の行に「「項目」: 前 → 後」を出し、前と後はそれぞれ 40 文字を超えれば切って「…」を付ける。
根拠: 実装で書く (design.md 6 章)

#### Scenario: 詳細で追記する
- **WHEN** 詳細で「PR」の行に移り、`+` を押して `https://github.com/o/r/pull/2` を入れて enter を押す
- **THEN** 「PR」に追記され、状態の行に前と後が出る

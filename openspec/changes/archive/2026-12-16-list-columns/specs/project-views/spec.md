## ADDED Requirements

### Requirement: ビューの列
名前付きビューは、カードとリストの行に出す項目を `columns` (`assignee`・`due`・`tags`・`field:<gid>` を出す順に並べたもの、何も出さないときは `["none"]`) として持てる (MUST)。`columns` の無いビューはプロジェクトの設定に従う。TUI でビューを選ぶとその項目を使い、列を決めたビューを選んだまま `"` で変えるとタブに `*` が付き、上書きで保存する (プロジェクトの設定は変えない)。ビューを選んでいないとき・列を決めないビューを選んでいるときの `"` はプロジェクトの設定を変える。並びの違うビューは別のものとみる。見つからないフィールドの列は除いて出し、上書きで残す。
根拠: 実装で書く (design-views.md 1 章・3 章)

#### Scenario: 自分のタスクのビュー
- **WHEN** `columns = ["due", "tags"]` のビューを選ぶ
- **THEN** カードとリストの行に担当者が出ず、リストの列は期日・タグの順になる

#### Scenario: ビューの中で変える
- **WHEN** ビューを選んだまま `"` でタグを外す
- **THEN** タブに `*` が付き、プロジェクトの設定は変わらず、上書きするとビューの `columns` からタグが消える

#### Scenario: 見つからない列
- **WHEN** `columns = ["due", "field:999"]` のビューで、999 がもうプロジェクトに無いときに上書きする
- **THEN** 期日だけが出て、`*` は付かず、上書きしたあとも `field:999` が残る

#### Scenario: 列を決めないビュー
- **WHEN** `columns` の無いビューを選ぶ
- **THEN** プロジェクトの設定 (無ければ最初の表示) の項目が出る

### Requirement: ビューの列の検査
ビューの `columns` は、33 個まで (フィールドは 30 個まで)、1 つ 120 バイトまで、`assignee`・`due`・`tags`・`none`・`field:<名前か gid>` のどれか、制御文字なし、重なりなし、`none` は単独とし、合わないときは `columns` の欄を示すエラーにする (MUST)。CLI の `views save --column` (繰り返し) と MCP の `save_view` の `columns` は、決まった名前の大文字・小文字と前後の空白を許し、数の上限をキャッシュを読む前に見て、`field:` の名前をプロジェクトのフィールドの gid にして保存する。名前が曖昧・見つからない・フィールドが取れないプロジェクトはエラーにする。エラーに含める値は制御文字を除いて 64 バイトで切る。`views list` と `list_views` には `columns` を出す。
根拠: 実装で書く (design-views.md 2 章・4 章)

#### Scenario: CLI で保存
- **WHEN** `asagao views save today --project Home --column Due --column "field:見積もり"` を実行する
- **THEN** ビューは `columns = ["due", "field:<見積もりの gid>"]` で保存され、`views list` に `columns=due,field:<gid>` が出る

#### Scenario: 知らない名前
- **WHEN** MCP の `save_view` に `columns: ["owner"]` を渡す
- **THEN** `columns` の欄のエラーになり、何も保存されない

#### Scenario: 重なり
- **WHEN** `--column "field:見積もり" --column field:<見積もりの gid>` で保存する
- **THEN** 列を 2 回書いているエラーになる

#### Scenario: 多すぎる
- **WHEN** MCP の `save_view` に 34 個の `columns` を渡す
- **THEN** キャッシュを読む前に、列は 33 個までのエラーになる

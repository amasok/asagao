## MODIFIED Requirements

### Requirement: ローカルのプロジェクトのビュー
ビューの `project` は、Asana のプロジェクトの数字の gid か、ローカルのプロジェクトの `desk:` と 16 桁の小文字の 16 進数の gid でなければならない (MUST)。ローカルのプロジェクトのビューが持てるのは、名前・表示形式 (4 つ)・状態 (5 つ)・列 (`due` か `["none"]`)・`where` (`local` か `asana`) だけで、ほかの鍵を書いたビューは、その鍵のエラーにする (手で書いたファイルなら、ファイル全体を読み込みのエラーにして保存も削除もしない)。数の上限は Asana のプロジェクトと同じに数える。保存は、store にあって上げていないローカルのプロジェクトにだけできる。
根拠: Issue #284 (design.md 1・2 章)、参照は Issue #313 (local-link の design.md 8 章)

#### Scenario: ローカルのプロジェクトに保存する
- **WHEN** `asagao views save 今週 --project desk:8f3a1c0e5b7d2a94 --mode calendar --status due_week --column Due --where local` を動かす
- **THEN** `views.toml` に `project = "desk:8f3a1c0e5b7d2a94"`・`mode = "calendar"`・`status = "due_week"`・`columns = ["due"]`・`where = "local"` を持つ `[[view]]` が足される

#### Scenario: 無いローカルのプロジェクトに保存する
- **WHEN** MCP の `save_view` に、store に無い `desk:0000000000000000` が渡る
- **THEN** `project` の欄のエラーになり、ファイルは変わらない

#### Scenario: タグを付けて保存する
- **WHEN** MCP の `save_view` に、ローカルのプロジェクトと `tags: ["急ぎ"]` が渡る
- **THEN** `tags` の欄の、ローカルのプロジェクトのビューには書けないというエラーになり、ファイルは変わらない

#### Scenario: 形の合わない gid
- **WHEN** `views.toml` のビューに `project = "desk:XYZ"` が書いてある
- **THEN** `project` の欄のエラーで読み込めず、TUI はタブの行を出さず、保存も削除もしない

#### Scenario: ビューで一覧を取る
- **WHEN** 参照の無いローカルのプロジェクト「調査メモ」で `asagao task list --project 調査メモ --view 今週` を動かす
- **THEN** 「調査メモ」の、今週が期日の未完了のタスクを返す

## ADDED Requirements

### Requirement: ローカルのプロジェクトのビューの置き場所
ローカルのプロジェクトのビューは、`where` の無いときローカルのタスクと参照で並べた Asana のタスクの両方を、`local` のときローカルのタスクだけを、`asana` のとき参照だけを出さなければならない (MUST)。
根拠: Issue #313 (local-link の design.md 8 章)

#### Scenario: 参照だけのビュー
- **WHEN** `where = "asana"` のローカルのプロジェクトのビュー「Asana の分」で `asagao task list --project 調査メモ --view Asana の分` を動かす
- **THEN** 調査メモに参照で並べた Asana のタスクだけを返す

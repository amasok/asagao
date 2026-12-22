## MODIFIED Requirements

### Requirement: CLI と MCP のビュー
CLI の `views list|save|rename|rm` と MCP の `list_views`・`save_view`・`rename_view`・`delete_view` は、TUI と同じ `views.toml` を同じ決まりで読み書きする (MUST)。名前の変更は、ビューの中身と並びの番号を変えず、同じ名前がもうあればエラーにする。削除は数字の gid か `desk:` の gid なら、キャッシュに無いプロジェクトでも受ける。`save_view`・`rename_view`・`delete_view` は書き込みのツールで、読み取り専用のサーバーには出さない。
根拠: internal/cli/views.go; internal/mcpserver/views.go; internal/app/views.go (ResolveView); TestCLIViewsRoundTrip, TestMCPSaveViewLimits, TestReadOnlyServerHasNoSaveView; Issue #334

#### Scenario: 消したプロジェクトのビューを消す
- **WHEN** キャッシュに無くなったプロジェクトの gid を `--project` に渡して `asagao views rm 担当者別` を動かす
- **THEN** そのビューが消える

#### Scenario: 名前だけを変える
- **WHEN** 3 つのビューの 1 番目に `asagao views rename 担当者別 担当別 --project "Web サイト改修"` を動かす
- **THEN** 1 番目のまま名前だけが変わり、監査の記録に 1 行残る

#### Scenario: もうある名前に変える
- **WHEN** MCP の `rename_view` の `new_name` に、同じプロジェクトにある名前を渡す
- **THEN** エラーになり、ファイルは変わらない

#### Scenario: GitHub の Project に保存する
- **WHEN** `asagao views save 進行中 --project owner/3` を動かす
- **THEN** ビューは Asana のプロジェクトとローカルのプロジェクトに作れる、というエラーになり、ファイルは変わらない

#### Scenario: エージェントが長すぎる名前で保存する
- **WHEN** MCP の `save_view` に 41 文字の名前か、改行を含む名前が渡る
- **THEN** ファイルを開かずにエラーを返す

## ADDED Requirements

### Requirement: CLI と MCP のビューの保存の検査
CLI と MCP でビューを保存するとき、プロジェクト・タグ・項目・担当者の名前を gid に直し、知らない名前は近い名前を添えたエラーにし、GitHub の Project はエラーにする (MUST)。
根拠: internal/app/views.go (ResolveView); TestMCPSaveViewLimits (「CLI と MCP のビュー」から分けた。中身は同じ)

#### Scenario: 知らないタグの名前で保存する
- **WHEN** 条件に、無いタグの名前を書いてビューを保存する
- **THEN** 近い名前を添えたエラーになり、ファイルは変わらない

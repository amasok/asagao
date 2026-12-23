## MODIFIED Requirements

### Requirement: GitHub の Item は読み取りだけで Asana に混ざらない
GitHub の Project と Item の id は `gh:` で始まり、asagao はそれへの書き込み (完了・名前・担当・期日・移動・コメントの編集と削除・作成・まとめての編集・ボードのカードを動かす) を「GitHub のものは読み取りだけです」で断り、Asana の outbox にもローカルの表にも書かない (MUST)。例外は、github-write に書いたフィールドの変更と、Issue と PR へのコメントの追加だけで、これらは GitHub の outbox に積む。
根拠: TestWritesRefuseGitHub; Issue #327

#### Scenario: MCP で Item を完了にしようとする
- **WHEN** MCP の `update_task` に `gh:PVTI_…` と `completed: true` を渡す
- **THEN** 「GitHub のものは読み取りだけです」のエラーになり、outbox もローカルの表も変わらない

#### Scenario: TUI のボードでカードを動かす
- **WHEN** GitHub の Project のボードで、カードを隣の列に動かすキーを押す
- **THEN** 「GitHub のものは読み取りだけです」と出て、キャッシュも outbox も変わらない

#### Scenario: MCP で GitHub のコメントを消そうとする
- **WHEN** MCP の `delete_comment` に `gh:` の id を渡す
- **THEN** 「GitHub のものは読み取りだけです」のエラーになり、outbox は変わらない

#### Scenario: GitHub の Project にタスクを作ろうとする
- **WHEN** MCP の `create_task` の `project` に、GitHub にだけある Project の名前を渡す
- **THEN** エラーになり、Asana の outbox にもローカルの表にも何も書かない

#### Scenario: GitHub の Project の情報を見る
- **WHEN** MCP の `get_project` に GitHub の Project の `owner/番号` を渡す
- **THEN** GitHub の Project の情報が返り、Asana には問い合わせない

## ADDED Requirements

### Requirement: Asana の道で GitHub の Project を扱わない
書き込みの道と Asana の道 (タスクの作成・移動、プロジェクトの更新・アーカイブなど) のプロジェクトの解決は GitHub の Project を探さず、`gh:PVT_…` を直に渡されたら断る (MUST)。Asana のプロジェクトを取りに行く道 (`OpenProject`・ステータスの更新) に GitHub の Project の id を渡さない。`gh_projects`・`gh_project_items` は store の `gh*.go` だけが書き、Asana の初期化は消さず、GitHub のログアウトとアカウントの切り替えは消す。
根拠: TestWritesRefuseGitHub (「GitHub の Item は読み取りだけで Asana に混ざらない」から分けた。中身は同じ)

#### Scenario: GitHub の Project の id を移動先に渡す
- **WHEN** MCP の `move_task` の `project` に `gh:PVT_…` を渡す
- **THEN** エラーになり、Asana の outbox にもローカルの表にも何も書かない

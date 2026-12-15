## ADDED Requirements

### Requirement: MCP の道具名に接頭辞を付ける
`asagao mcp --tool-prefix <P>` を付けたときだけ、`tools/list` と `prompts/list` に出す名前を `<P><中の名前>` にし、その名前でだけ呼べる (MUST)。付けない名前の呼び出しは `unknown tool` (prompt は `unknown prompt`) で、来た名前を添えて断る。付けない (または空の) ときは、`tools/list`・`prompts/list`・instructions・呼び出しの結果が今とちょうど同じ。`--allow-write` に書く名前、書き込みの記録、承認待ちの記録の `tool`、サーバーの中の道具の表は中の名前のまま。設定ファイルでは指定できない。
根拠: Issue #258 (design.md 1・2 章)

#### Scenario: 付けない
- **WHEN** `--tool-prefix` なしで起動して `tools/list` を呼ぶ
- **THEN** 名前・説明・引数が今と同じ

#### Scenario: 付けて呼ぶ
- **WHEN** `--tool-prefix asagao_` で起動し、`asagao_list_tasks` を呼ぶ
- **THEN** `list_tasks` として動く

#### Scenario: 記録は中の名前
- **WHEN** `--tool-prefix asagao_ --allow-write create_task` で起動し、`asagao_add_comment` を呼ぶ
- **THEN** 許していない書き込みとして断り、書き込みの記録の `refused` の行の道具は `add_comment`

#### Scenario: 付けない名前で呼ぶ
- **WHEN** `--tool-prefix asagao_` で起動し、`add_comment` を呼ぶ
- **THEN** `unknown tool "add_comment"` で断り、何も書かない

#### Scenario: 書き込みを絞る
- **WHEN** `--tool-prefix asagao_ --allow-write add_comment` で起動して `tools/list` を呼ぶ
- **THEN** 書き込みの道具は `asagao_add_comment` だけが出る

### Requirement: 接頭辞の形を起動のときに確かめる
`--tool-prefix` の値は `[a-z0-9_]` だけの 1〜16 文字で、付けた名前がほかの道具・prompt の中の名前にならないもの (MUST。今の一覧では `un` が `unlink_pull_request` になるので断る)。違えば store を開く前に、値を添えたエラーで起動しない。`asagao hook allow-local-only --tool-prefix` も同じ決まりで確かめる。
根拠: Issue #258 (design.md 1 章)

#### Scenario: 大文字と記号
- **WHEN** `asagao mcp --tool-prefix 'Asagao-'` を実行する
- **THEN** 使える文字と長さを書いたエラーで終わる

#### Scenario: 長すぎる
- **WHEN** 17 文字の値を渡す
- **THEN** 起動しない

#### Scenario: 別の道具の名前になる
- **WHEN** `asagao mcp --tool-prefix un` を実行する
- **THEN** `unlink_pull_request` を挙げたエラーで起動しない

### Requirement: 案内の文の道具名を見える名前に合わせる
`--tool-prefix` を付けたとき、道具と引数の説明・instructions・prompt の説明と定型の本文・道具のエラー・返り値の案内の欄 (`note`・`local_note`・`warnings`・`reason`) の中で道具・prompt の中の名前を見える名前に替える (MUST)。`_` を含む名前は語として、含まない名前 (`sync`・`standup`) はバッククォートで囲んだ所だけを替える。`asagao <コマンド>`、引用符の中の値、パス、「」の中は替えない。定型の prompt は書式の文字列だけを替え、埋めた値 (パス・プロジェクト名・タスク名) は替えない。タスクの本文 (`notes`・`html_notes`) と `ask_task` の本文は替えない。テストで、すべてのモードと言語の見える文に接頭辞の付かない中の名前が残らないこと、名前の一覧が登録した道具・prompt と同じこと、利用者の値が変わらないことを確かめる。
根拠: Issue #258 (design.md 3 章)

#### Scenario: 説明の中の別の道具
- **WHEN** `--tool-prefix asagao_` で `tools/list` を呼ぶ
- **THEN** `get_context` の説明は `asagao_list_tasks` と `asagao_create_task` を名指しする

#### Scenario: エラーの中の道具
- **WHEN** `--tool-prefix asagao_` で、`sync_status` を案内するエラーが返る
- **THEN** 文は `asagao_sync_status` を案内する

#### Scenario: 利用者の値
- **WHEN** `--tool-prefix asagao_` で、添付を許すフォルダが `/Users/me/sync` のとき `tools/list` を呼ぶ
- **THEN** `upload_attachment` の説明のフォルダは `/Users/me/sync` のまま

#### Scenario: ふつうの語
- **WHEN** `--tool-prefix asagao_` で `prompts/list` を呼ぶ
- **THEN** `asagao_standup` の説明の "a daily standup" は替わらない

#### Scenario: 道具を足して一覧を忘れる
- **WHEN** 新しい道具を登録し、名前の一覧に足さない
- **THEN** テストが失敗する

### Requirement: 手元への書き込みを許すフックと接頭辞
`asagao hook allow-local-only --tool-prefix <P>` は、`mcp__<登録名>__<P>` を外した残りで規則を引き、P で始まらない名前は許さない (MUST)。`--tool-prefix` なしのフックは、接頭辞の付いた名前を何も許さない (いつもの確認になる)。値が誤りなら何も出力せず、標準エラーに 1 行出して終了コード 1 で終わる。docs/mcp.md に、接頭辞を付けたら Claude Code の permissions (特に deny) とフックの `--tool-prefix` を書き直すことを書く。
根拠: Issue #258 (design.md 4 章)

#### Scenario: フックに付けない
- **WHEN** `--tool-prefix` なしのフックに `mcp__asana__asagao_create_task` と `{"name": "手順", "local_only": true}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: フックに付ける
- **WHEN** `--tool-prefix asagao_` のフックに同じ入力が渡る
- **THEN** 許可を出力する

#### Scenario: 付けない名前
- **WHEN** `--tool-prefix asagao_` のフックに `mcp__asana__create_task` と `{"local_only": true}` が渡る
- **THEN** 何も出力しない

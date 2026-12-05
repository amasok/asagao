## ADDED Requirements

### Requirement: CLI のヘルプと最初の同期までの出力は英語
CLI のすべてのコマンドの `Short`・`Long`・`Example` とフラグの説明は英語で書く (MUST)。`auth login`・`auth status`・`auth logout`・`sync` の出力と、ログインしていないときのエラーも英語にする。言語を `LANG` などで切り替えることはしない。
根拠: Issue #171

#### Scenario: ヘルプを見る
- **WHEN** `asagao task list --help` を動かす
- **THEN** 説明とフラグの説明は英語で、日本語の文字を含まない

#### Scenario: 最初のログイン
- **WHEN** `asagao auth login --pat` を動かす
- **THEN** トークンを貼るよう英語で案内し、ログインできたら英語で知らせる

### Requirement: MCP のプロンプトと説明は英語
MCP の道具・引数の説明、サーバーの instructions、プロンプトの題名と本文は英語で書く (MUST)。`agent-guide` が出すブロックも英語にする。
根拠: Issue #171

#### Scenario: プロンプトの一覧
- **WHEN** MCP のクライアントがプロンプトの一覧を取る
- **THEN** `standup`・`triage_overdue`・`weekly_review`・`ask_task` の題名は英語

### Requirement: 文書の CLI のコマンドとフラグを実装とずらさない
README と docs (設計の文書を除く。英語版を含む) に書いた `asagao <コマンド>` と `--<フラグ>` は、実装のコマンドとフラグにある (MUST)。テストが文書を読んで確かめる。
根拠: Issue #171

#### Scenario: フラグの名前を変えて文書を忘れる
- **WHEN** あるコマンドのフラグの名前を変え、文書の例を直さない
- **THEN** テストが、文書のファイルとその行を示して失敗する

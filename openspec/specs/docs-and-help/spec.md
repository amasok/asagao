# docs-and-help Specification

## Purpose

How asagao's help and documents are written and kept true: the CLI help, the first-run output and the MCP server are in English, the Japanese pages are the originals with English versions of the main ones in docs/en/, and tests check the documents against the commands and tools.

## Requirements

### Requirement: CLI のヘルプと最初の同期までの出力は英語
CLI のすべてのコマンドの `--help` の出力 (`Use` の引数の名前・`Short`・`Long`・`Example`・フラグの説明) は英語で書く (MUST)。`auth login` (PAT と OAuth)・`auth status`・`auth logout`・`sync` が stdout と stderr に出す行 (同期の進み具合と失敗を含む) と、ログインしていないときやトークンが無効なときの案内も英語にする。言語を `LANG` などで切り替えることはしない。例外は `auth logout` の、このコンピューターに残るものと会話を消せなかったことの知らせで、表示の言語 (日本語・英語) で出す。
根拠: Issue #171

#### Scenario: ヘルプを見る
- **WHEN** 任意のコマンドで `--help` を動かす (例: `asagao task ask --help`)
- **THEN** 出力は英語で、日本語の文字を含まない

#### Scenario: 最初のログインと同期
- **WHEN** 新しい設定とデータの置き場所で `asagao auth login --pat` にトークンを渡し、続けて `asagao sync` を動かす
- **THEN** 案内・ログインできた知らせ・同期の進み具合と結果は英語で、stdout と stderr に日本語の文字を含まない (Asana から来たタスク名などのデータを除く)

### Requirement: MCP の説明とプロンプトは英語
MCP の道具・引数の説明、サーバーの instructions、プロンプトの題名と本文は英語で書く (MUST)。ただし、道具が実際に出す日本語の値や名前 (`redact` の役割名、ローカルのプロジェクト名「作業メモ」、TUI のメニュー名など) を引くところは日本語のまま引用し、英語の言い換えを添える。`agent-guide` が出すブロックも英語にする。
根拠: Issue #171

#### Scenario: プロンプトの一覧
- **WHEN** MCP のクライアントがプロンプトの一覧を取る
- **THEN** `standup`・`triage_overdue`・`weekly_review`・`ask_task` の題名は英語

#### Scenario: 出力の値を引く説明
- **WHEN** `list_tasks` の `redact` の説明を読む
- **THEN** 説明は英語で、出力に出る役割名は日本語のまま引用されている

### Requirement: 文書の CLI のコマンドとフラグを実装とずらさない
README と docs (設計の文書を除く。英語版を含む) に書いた `asagao <コマンド>` と `--<フラグ>` は、実装のコマンドとフラグにある (MUST)。行の途中の `asagao` (`claude mcp add asana -- asagao mcp` など) も対象にする。テストが文書を読んで確かめる。
根拠: Issue #171

#### Scenario: フラグの名前を変えて文書を忘れる
- **WHEN** あるコマンドのフラグの名前を変え、文書の例を直さない
- **THEN** テストが、文書のファイルとその行を示して失敗する

#### Scenario: サブコマンドの名前の誤り
- **WHEN** 文書に `asagao task lst` と書く
- **THEN** `task` に `lst` という子がないとして、テストが失敗する

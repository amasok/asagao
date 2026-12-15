# ui-language Specification

## Purpose

TUI・CLI・MCP の表示を日本語と英語で出す。言語は `ASAGAO_LANG`、設定の `[ui] language`、ロケールの順に決め、3 つの入り口で同じ言語を使う。

## Requirements

### Requirement: 表示の言語を環境と設定で決める
asagao は表示の言語を、環境変数 `ASAGAO_LANG`、設定の `[ui] language`、`LC_ALL`・`LC_MESSAGES`・`LANG` (空でない最初の 1 つ) の順に見て決める (MUST)。値の言語の部分 (`_`・`-`・`.`・`@` の前) が `ja` なら日本語、それ以外と、どれもないときは英語にする。設定の `language` は `auto`・`ja`・`en`・空だけを受け付け、ほかの値は設定のエラーにする。決めた言語は TUI・CLI・MCP で同じにする。
根拠: Issue #184

#### Scenario: 日本語のロケール
- **WHEN** `LANG=ja_JP.UTF-8` で、`ASAGAO_LANG` と `[ui] language` がない
- **THEN** TUI・CLI・MCP の表示は日本語

#### Scenario: ロケールがない
- **WHEN** `LC_ALL`・`LC_MESSAGES`・`LANG` がどれもなく、設定もない
- **THEN** 表示は英語

#### Scenario: 設定で日本語にする
- **WHEN** `LANG=en_US.UTF-8` で、設定に `[ui] language = "ja"` がある
- **THEN** 表示は日本語

#### Scenario: 環境変数が設定に勝つ
- **WHEN** 設定に `[ui] language = "ja"` があり、`ASAGAO_LANG=en` で動かす
- **THEN** 表示は英語

#### Scenario: 知らない値
- **WHEN** 設定に `[ui] language = "fr"` がある
- **THEN** asagao は `ui.language` の値が誤りであることを示して止まる

### Requirement: 人に見せる文を選んだ言語で出す
TUI の画面の文言 (キーの案内・メニュー・ヘルプ・状態の行・確かめの画面)、CLI の人向けの出力とエラー、MCP の結果のメモとエラーは、選んだ言語で出す (MUST)。app と domain のエラーは、表示するところで選んだ言語の文にする。Asana・GitHub から来たデータとローカルのデータ (タスク名・コメント・フィールドの値・desk のプロジェクト名) は訳さない。`--json`・`--output`・MCP の構造化した結果のキーと値は、言語で変えない。CLI のヘルプ、`auth`・`sync` の出力、MCP の道具の説明・instructions・プロンプトは、言語によらず英語のまま。
根拠: Issue #184

#### Scenario: 英語の TUI
- **WHEN** 英語で TUI を開き、ASCII の名前のタスクだけがある
- **THEN** 一覧・詳細・メニュー・ヘルプ・フッターに日本語の文字がない

#### Scenario: データは訳さない
- **WHEN** 英語で、名前が日本語のタスクを `asagao task show` で見る
- **THEN** タスクの名前は日本語のまま出て、見出しや項目の名前は英語

#### Scenario: エラーも同じ言語
- **WHEN** 英語で、変更できないカスタムフィールドを変えようとする
- **THEN** エラーの文は英語で、日本語の文字がない

#### Scenario: JSON の値は変わらない
- **WHEN** 日本語と英語で、同じデータに `asagao task list --json --redact` を動かす
- **THEN** 2 つの出力は同じ

### Requirement: 文言は両方の言語を持つ
画面やエラーの文言は、日本語と英語の組として書く (MUST)。テストは、すべての組に両方の言語があり、英語に日本語の文字がなく (データの名前の引用を除く)、2 つの言語で引数の数と種類が同じことを確かめる。移し終えたパッケージでは、組の外に日本語の文字列を書けないことをテストで確かめる。
根拠: Issue #184

#### Scenario: 英語を書き忘れる
- **WHEN** 英語の文を空にした組を足す
- **THEN** テストが、その組の日本語の文を示して失敗する

#### Scenario: 引数がずれる
- **WHEN** 日本語に `%d`、英語に `%s` を書いた組を足す
- **THEN** テストが失敗する

### Requirement: 英語でも画面の幅に収まる
英語の TUI の主な画面は、幅 80・高さ 24 で、どの行も端末の幅を超えず、キーの案内とメニューの名前が切れずに出る (MUST)。
根拠: Issue #184

#### Scenario: 幅 80 の端末
- **WHEN** 英語で、幅 80・高さ 24 の端末で一覧・詳細・メニュー・ヘルプを開く
- **THEN** どの行も幅 80 以下で、フッターの案内とメニューの名前の末尾が `…` で切れていない

## ADDED Requirements

### Requirement: 上げる確認で設定した語を知らせる
ローカルのタスク・プロジェクト・発言を Asana か GitHub に上げる確認と dry run で、asagao は、設定 `[local] send_warn_words` の語が実際に送る文にあれば、語とある場所を出さなければならない (MUST)。全角と半角、大文字と小文字は区別せず、部分一致で探す。知らせるだけで、送るのを止めず、選べるものを変えない。送らないものにだけある語は出さない。語の設定が空 (既定) なら、出力は今と同じにする。語は 50 個・1 つ 40 文字までで、空の語と制御文字は設定のエラーにする。
根拠: Issue #328 (design-328.md)

#### Scenario: 説明に語がある
- **WHEN** `send_warn_words = ["社内"]` で、説明に「社内向け」とあるタスクを TUI で上げようとする
- **THEN** 確認に「社内」が説明にあると出て、「やめる」が選ばれたまま、「上げる」も選べる

#### Scenario: 送らないコメントにだけある
- **WHEN** 語がローカルのコメントにだけあり、コメントを送らない指定で CLI の `--dry-run` を動かす
- **THEN** 語の知らせは出ない

#### Scenario: 設定していない
- **WHEN** `send_warn_words` を書かずに MCP の `send_to_asana` を `dry_run: true` で呼ぶ
- **THEN** 答えに `warn_words` のキーが無い

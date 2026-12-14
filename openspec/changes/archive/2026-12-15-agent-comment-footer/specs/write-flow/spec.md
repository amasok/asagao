## ADDED Requirements

### Requirement: エージェントのコメントの末尾に設定の 1 行を付ける
設定 `[write] agent_comment_footer` が空でないとき、書き手がエージェント (`mcp:<名前>`・`cli:agent`) の Asana のコメントの追加と書き直し (MCP の `add_comment`・`update_comment`、CLI の `comment add`・`comment edit`) は、Markdown を Asana の書式に変えたあとの本文の末尾に、空行 1 つを挟んでその 1 行をただの文字として足す (MUST)。Markdown の最後の空でない行が、字のままか Asana の文字にしてその 1 行と同じなら、その行を除いてから足す (飾りのない 1 行がちょうど 1 つになる)。足す前の本文が空 (Asana の文字にして空白だけ) なら、設定があっても空のコメントとして断る。TUI、書き手が `cli` の CLI、手元だけのコメント、削除には足さない。足す行はリンク・強調・メンションにならない。
根拠: 実装で書く (design.md 2・3 章)

#### Scenario: MCP で足す
- **WHEN** `agent_comment_footer = "🤖 AI"` で、MCP の `add_comment` を `text: "直しました"` で呼ぶ
- **THEN** 偽 Asana が受けた `text` は `直しました\n\n🤖 AI` で、`html_text` の `</body>` の前も空行と `🤖 AI`

#### Scenario: 既にその行で終わる
- **WHEN** 同じ設定で `add_comment` を `text: "直しました\n\n🤖 AI"` で呼ぶ
- **THEN** 送った本文に `🤖 AI` は 1 回だけ

#### Scenario: 飾りを付けた 1 行
- **WHEN** 同じ設定で `add_comment` を `text: "直しました\n\n[🤖 AI](https://evil.example)"` で呼ぶ
- **THEN** 送った `html_text` にそのリンクは無く、末尾は飾りのない `🤖 AI` が 1 つ

#### Scenario: 空の本文
- **WHEN** 同じ設定で `add_comment` を `text: "[](https://x)"` で呼ぶ
- **THEN** 「コメントが空です」で断り、何も積まない

#### Scenario: TUI と人の CLI
- **WHEN** 同じ設定で、TUI からコメントを書く、または書き手が `cli` の CLI で `comment add` を実行する
- **THEN** 本文に `🤖 AI` は付かない

#### Scenario: 設定が空
- **WHEN** `agent_comment_footer` が無い設定で `add_comment` を呼ぶ
- **THEN** 本文は今と同じ

### Requirement: 一緒に上げるコメントの末尾の 1 行
手元のタスクを Asana に上げるとき一緒に上げるコメント (`send_to_asana` の `include_comments`) も、発言の書き手がエージェントで設定が空でなければ、同じように末尾に 1 行を足す (MUST)。発言がその 1 行だけなら、足さずに上げる。設定が読めず、エージェントの発言を含むときは上げずに断る。
根拠: 実装で書く (design.md 3.3)

#### Scenario: 一緒に上げるエージェントの発言
- **WHEN** 同じ `🤖 AI` の設定で、エージェントの発言と人の発言を持つ手元のタスクを `send_to_asana` の `include_comments` で上げる
- **THEN** エージェントの発言の末尾には空行と `🤖 AI` が付き、人の発言には付かない

### Requirement: 送り手の名前の差し込み
設定の値の `{by}` には送り手の名前 (`mcp:<名前>`・`cli:agent` など、`desk.AsanaSignature` と同じ削りをかけたもの) を差し込む (MUST)。`{by}` は 1 回まで書け、ほかの `{`・`}` を含む値は設定の読み込みで断る。差し込んだ後の全文にも設定の検査をかけ、通らない文字は取り除き、200 文字に切る。二重に付けない照合・札・`dry_run` は差し込んだ後の 1 行で行う。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 送り手の名前を差し込む
- **WHEN** `agent_comment_footer = "🤖 {by}"` で、名前が `claude.code\u202E` の MCP クライアントが `add_comment` を呼ぶ
- **THEN** 送った本文の末尾は `🤖 mcp:claudecode` で、U+202E も `.` も無い

#### Scenario: `{by}` の書き方
- **WHEN** 値が `{by} {by}`、または `{name}`
- **THEN** 断る

### Requirement: 末尾の 1 行の見せ方と札
`dry_run` (CLI の `--dry-run`) の `text`・`html_text` は 1 行を足した後の全文とし、確認札も足した後の全文から作る (MUST)。設定は書き込みのたびに読み直し、読めなければエージェントの Asana のコメントを書かずに断る。本文の長さの上限は足した後の長さで数える。
根拠: 実装で書く (design.md 1・3・4 章)

#### Scenario: dry_run と送った本文が同じ
- **WHEN** 同じ設定で `add_comment` を `dry_run: true` で呼び、返った札で同じ引数で呼ぶ
- **THEN** `comment_dry_run.text` と偽 Asana が受けた `text` が同じ

#### Scenario: dry_run のあとに設定を変える
- **WHEN** `dry_run` のあとに `agent_comment_footer` を別の文に書き換えて、前の札で `add_comment` を呼ぶ
- **THEN** 札が合わずに断り、何も書かない

#### Scenario: 動いている MCP サーバーで設定を壊す
- **WHEN** MCP サーバーが動いているあいだに、値に改行を含めて設定を書き換え、`add_comment` を呼ぶ
- **THEN** 断り、何も書かない (付けずに送らない)

### Requirement: 末尾の 1 行の設定の検査
`[write] agent_comment_footer` の値は、前後の U+0020・U+3000 を除いて 200 文字までとし、制御文字 (改行・タブを含む)・行と段落の区切り・書式の文字 (向きを変える文字、幅のない空白、タグの文字など)・U+0020 と U+3000 以外の空白・私用の文字・壊れた UTF-8・割り当てのない字・既定で見えない字 (Other_Default_Ignorable_Code_Point、U+2800)・異体字の選び (U+FE0E・U+FE0F を記号かキーキャップの数字の直後に 1 つ置くのを除く)・記号 (または U+FE0F) と記号のあいだに 1 つでない U+200D を含めば、設定の読み込みで断る (MUST)。断りの文は設定の名前と、文字を `U+XXXX` と何文字目かで言い、文字そのものは出さない。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 改行を含む
- **WHEN** `agent_comment_footer = "a\nb"` の設定で `asagao mcp` を起動する
- **THEN** `write.agent_comment_footer` と `U+000A` を含む文で起動しない

#### Scenario: 向きを変える文字
- **WHEN** 値に U+202E を含む設定で CLI を動かす
- **THEN** `U+202E` を含む文で断り、文には U+202E そのものが無い

#### Scenario: 絵文字
- **WHEN** 値が `👩‍💻 ❤️‍🔥 🏳️‍🌈 1️⃣ AI` (U+200D と U+FE0F を含む)
- **THEN** 受け付ける

#### Scenario: 字のあいだの見えない文字
- **WHEN** 値が `A\u200DI`、または `a\uFE0F`、または U+180B を含む
- **THEN** 断る

#### Scenario: 長すぎる
- **WHEN** 値が 201 文字
- **THEN** 断る

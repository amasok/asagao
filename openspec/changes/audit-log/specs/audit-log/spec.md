## ADDED Requirements

### Requirement: 設定で書き込みの記録を有効にする
`config.toml` の `[audit] file` にパス (絶対パスか `~/` で始まるもの) があるとき、TUI・CLI・MCP のどのプロセスも、Asana と GitHub への書き込みを 1 行 1 件の JSON でそのファイルに追記する (MUST)。設定は書き込みのたびに読み直す (ファイルが変わったときだけ)。相対パス・`~user`・環境変数を含むパスは断って知らせる。環境変数では有効にも無効にもしない。
根拠: Issue #190 (design.md 1 章)

#### Scenario: MCP が積み、TUI が送る
- **WHEN** `[audit] file` が設定され、MCP の `update_task` がオフラインで期日を変え、あとで TUI の同期が送る
- **THEN** 記録のファイルに、`by: "mcp:<名前>"` の `queued` の行と、`by: "tui"`・`result: "sent"` の行があり、2 つの `op` と `queued_at` が同じ

#### Scenario: 起動中に設定を足す
- **WHEN** MCP サーバーの起動中に `[audit] file` を書き足し、その後に書き込みの道具を呼ぶ
- **THEN** その書き込みから記録される

### Requirement: 積んだとき・送ったとき・断ったときを記録する
outbox に積む書き込みは、確定した直後に `queued` を 1 呼び出し 1 行で書く (MUST)。行には欄ごとの書き込みの前と後を持つ。push が 1 件の行き先 (`sent`・`conflict`・`failed`・`discarded`) を決めたら `result` を 1 行書き、保留・オフラインで止まった分は書かない。相手が受けたら、store の完了より前に記録を書く (落ちたら次の push が `verified: true` でもう 1 行書く)。outbox を通らずに直接送る書き込みは、送った直後に `result` を書く。入り口の書き込みが何も積まずにエラーで終わったら、`reason.code` と `reason.message` 付きの `refused` を書く。push の中の書き換えは `queued` にしない。
根拠: Issue #190 (design.md 2 章)

#### Scenario: fold で重ねる
- **WHEN** 未送信の更新があるタスクに、別の欄の変更を書く
- **THEN** その呼び出しで変えた欄だけを持つ `queued` が 1 行増える

#### Scenario: 相手で消えていた
- **WHEN** 積んだ変更の対象が Asana で消えていて、push が捨てる
- **THEN** `result: "discarded"`・`reason.code: "gone"` の行が 1 行ある

#### Scenario: 何も積まずに断る
- **WHEN** `[local] agent_send = false` で、MCP の `send_comment_to_asana` を `auto` で呼ぶ
- **THEN** `refused`・`reason.code: "agent_send_off"` の行が 1 行あり、`queued` の行はない

#### Scenario: オフラインで止まる
- **WHEN** push がネットワークの誤りで止まる
- **THEN** その 1 件の `result` の行は書かれず、次に送れた push で 1 行書かれる

### Requirement: 長い文の扱いを選べる
`[audit] text` で、説明・コメント・本文・テキストの項目の値・`reason.message` を、`cut` (既定、先頭 200 文字と元の長さ)・`hide` (長さだけ、ハッシュも書かない)・`full` (1 つの値 64 KiB まで) で書く (MUST)。名前は 500 文字で切り、`hide` でも残す。1 行は 256 KiB を超えない。
根拠: Issue #190 (design.md 3・4 章)

#### Scenario: 伏せる
- **WHEN** `text = "hide"` で 1,840 文字の説明を書き換える
- **THEN** 行の `notes` は `{"hidden":true,"len":1840}` の形で、説明の中身は行のどこにもない

#### Scenario: 大きな書き込み
- **WHEN** `text = "full"` で、64 KiB に近い説明とコメントをいくつも含む書き込みがある
- **THEN** 行は 256 KiB 以下で、縮めた値は `cut` の形になる

### Requirement: 記録のファイルを守る
記録は追記だけで書き、ファイルがなければ 0600 で作る (MUST)。名前がシンボリックリンク、ふつうのファイルでない、持ち主が自分でない、ほかの人に権限がある、ハードリンクが 2 つ以上のときは書かずに知らせる。プロセスをまたいで行が混ざらないようロックを取り、1 行を 1 回で書く。文字列の中の制御文字・C1・向きを変える文字は `\uXXXX` で書き、行に改行を入れない。トークン・ヘッダー・URL のクエリ・`asagao api` の本文は書かず、エラーの文の中のトークンの形は `[redacted]` に置き換える。
根拠: Issue #190 (design-file.md 6 章)

#### Scenario: シンボリックリンク
- **WHEN** 記録のファイルの名前が、ほかのファイルへのシンボリックリンクになっている
- **THEN** 記録は書かれず、リンク先は変わらず、入り口に書けなかったことが出る

#### Scenario: ハードリンク
- **WHEN** 記録のファイルに、もう 1 つの名前 (ハードリンク) が付いている
- **THEN** 記録は書かれない

#### Scenario: 端末を動かす文字
- **WHEN** エージェントがエスケープ (ESC) と U+202E を含むコメントを書く
- **THEN** 行の中ではそれぞれ `\u001b` と `‮` になり、行は 1 行のまま

#### Scenario: 同時に書く
- **WHEN** 2 つのプロセスが同時に 500 行ずつ書く
- **THEN** ファイルには壊れていない JSON の行が 1,000 行ある

### Requirement: 記録が書けなくても書き込みは進める
記録が書けないとき、書き込みはそのまま進め、TUI は状態の行、CLI は標準エラー、MCP は返事の `note` で知らせる (MUST)。文言は日本語と英語の組で持つ。書けなかった行は溜めない。
根拠: Issue #190 (design.md 5 章)

#### Scenario: フォルダがない
- **WHEN** `[audit] file` のフォルダが消えていて、MCP の `update_task` を呼ぶ
- **THEN** 変更は積まれて送られ、返事の `note` に記録を書けなかったことが出る

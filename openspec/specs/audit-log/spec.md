# audit-log Specification

## Purpose

Records the writes that the TUI, the CLI and the MCP server make to Asana and GitHub as one JSON line each (queued, result, refused), when `[audit] file` is set, so that what an AI wrote can be checked later.

## Requirements

### Requirement: 設定で書き込みの記録を有効にする
`config.toml` の `[audit] file` にパス (絶対パスか `~/` で始まるもの) があるとき、TUI・CLI・MCP のどのプロセスも、Asana と GitHub への書き込みを 1 行 1 件の JSON でそのファイルに追記する (MUST)。設定は書き込みのたびに読み直す (ファイルが変わったときだけ)。相対パス・`~user`・環境変数を含むパスは断って知らせる。環境変数では有効にも無効にもしない。
根拠: Issue #190 (design.md 1 章)

#### Scenario: MCP が積み、TUI が送る
- **WHEN** `[audit] file` が設定され、MCP の `update_task` がオフラインで期日を変え、あとで TUI の同期が送る
- **THEN** 記録のファイルに、`by: "mcp:<名前>"` の `queued` の行と、`by: "tui"`・`result: "sent"` の行があり、2 つの `op` と `queued_at` が同じ

#### Scenario: 起動中に設定を足す
- **WHEN** MCP サーバーの起動中に `[audit] file` を書き足し、その後に書き込みの道具を呼ぶ
- **THEN** その書き込みから記録される

### Requirement: 積んだときを記録する
outbox に 1 件を入れる・重ねる書き込みは、確定した直後に 1 件ごとに `queued` を 1 行書き、その書き込みで変えた欄の前と後を持つ (MUST)。ローカルの書き込みが未送信の 1 件を消したら `result: "discarded"`・`reason.code: "superseded"` を書く。push の中の書き換えは `queued` にしない。
根拠: Issue #190 (design-record.md 2.1)

#### Scenario: fold で重ねる
- **WHEN** 未送信の更新があるタスクに、別の欄の変更を書く
- **THEN** その書き込みで変えた欄だけを持つ `queued` が 1 行増え、`op` は前の行と同じ

#### Scenario: 元に戻して消える
- **WHEN** 未送信の移動があるタスクを、元の節に戻す
- **THEN** 戻した書き込みの `queued` (`cancels: true`) と、その 1 件の `result: "discarded"`・`reason.code: "superseded"` がある

### Requirement: 送った結果を記録する
push が 1 件の行き先 (`sent`・`conflict`・`failed`・`discarded`) を決めたら `result` を 1 行書き、保留・オフラインで止まった分は書かない (MUST)。相手が受けたら、store の完了より前に記録を書く (落ちたら次の push が `verified: true` でもう 1 行書く)。outbox を通らずに直接送る書き込みは、成功でも失敗でも `result` を書く。
根拠: Issue #190 (design-record.md 2.2)

#### Scenario: 相手で消えていた
- **WHEN** 積んだ変更の対象が Asana で消えていて、push が捨てる
- **THEN** `result: "discarded"`・`reason.code: "gone"` の行が 1 行ある

#### Scenario: オフラインで止まる
- **WHEN** push がネットワークの誤りで止まる
- **THEN** その 1 件の `result` の行は書かれず、次に送れた push で 1 行書かれる

### Requirement: 断ったときを記録する
MCP と CLI の Asana・GitHub に書く道具が何も書かずにエラーで終わったら、`reason.code` と `reason.message` 付きの `refused` を 1 行書く (MUST)。TUI とローカルだけの道具は書かない。
根拠: Issue #190 (design-record.md 2.3)

#### Scenario: 何も積まずに断る
- **WHEN** `[local] agent_send = false` で、MCP の `send_comment_to_asana` を `auto` で呼ぶ
- **THEN** `refused`・`reason.code: "agent_send_off"` の行が 1 行あり、`queued` の行はない

### Requirement: 長い文の扱いを選べる
`[audit] text` で、説明・コメント・本文・テキストの項目の値・`reason.message` を、`cut` (既定、先頭 200 文字と元の長さ)・`hide` (長さだけ、ハッシュも書かない)・`full` (1 つの値 64 KiB まで) で書く (MUST)。名前は 500 文字で切り、`hide` でも残す。`reason.message` は `text` によらず 500 文字で切って残す。gid・パス・短い値など、ほかの文字列は 200 文字で切る。1 行は 256 KiB を超えない。
根拠: Issue #190 (design.md 3・4 章)

#### Scenario: 伏せる
- **WHEN** `text = "hide"` で 1,840 文字の説明を書き換える
- **THEN** 行の `notes` は `{"hidden":true,"len":1840}` の形で、説明の中身は行のどこにもない

#### Scenario: 巨大な gid で断る
- **WHEN** MCP の `update_task` に 1 MB の gid が渡り、断る
- **THEN** `refused` の行の `target.gid` は 200 文字の `cut` の形で、行は小さいまま

#### Scenario: 大きな書き込み
- **WHEN** `text = "full"` で、64 KiB に近い説明とコメントをいくつも含む書き込みがある
- **THEN** 行は 256 KiB 以下で、縮めた値は `cut` の形になる

### Requirement: 記録のファイルを守る
記録は追記だけで書き、ファイルがなければ 0600 で作る (MUST)。名前がシンボリックリンク、ふつうのファイルでない、持ち主が自分でない、ほかの人に権限がある、ハードリンクが 2 つ以上のときは書かずに知らせる。実行できるファイル (実行の権限がどれか 1 つでもある) にも書かずに知らせる (Issue #204)。プロセスをまたいで行が混ざらないようロックを取り、1 行を 1 回で書く。文字列の中の制御文字・C1・向きを変える文字 (U+061C も)・見えないタグ文字 (U+E0000〜U+E007F) は `\uXXXX` で書き (U+FFFF を超えるものは 2 つの組)、シェルが読んでもコマンド置換にならないよう `$` とバッククォートも `\uXXXX` で書き (Issue #204)、行に改行を入れない。トークン・ヘッダー・URL のクエリ・`asagao api` の本文は書かず、エラーの文の中のトークンの形は `[redacted]` に置き換える。
根拠: Issue #190 (design-file.md 6 章)

#### Scenario: シンボリックリンク
- **WHEN** 記録のファイルの名前が、ほかのファイルへのシンボリックリンクになっている
- **THEN** 記録は書かれず、リンク先は変わらず、入り口に書けなかったことが出る

#### Scenario: ハードリンク
- **WHEN** 記録のファイルに、もう 1 つの名前 (ハードリンク) が付いている
- **THEN** 記録は書かれない

#### Scenario: 端末を動かす文字
- **WHEN** エージェントがエスケープ (ESC) と U+202E を含むコメントを書く
- **THEN** 行の中ではそれぞれ `\u001b` と `\u202e` になり、行は 1 行のまま

#### Scenario: 同時に書く
- **WHEN** 2 つのプロセスが同時に 500 行ずつ書く
- **THEN** ファイルには壊れていない JSON の行が 1,000 行ある

#### Scenario: 見えない文字で隠した文
- **WHEN** エージェントが U+061C と U+E0041 を含むコメントを書く
- **THEN** 行の中ではそれぞれ `\u061c` と `\udb40\udc41` になり、JSON として読めば元の文字に戻る

### Requirement: 記録が書けなくても書き込みは進める
記録が書けないとき、書き込みはそのまま進め、TUI は状態の行、CLI は標準エラー、MCP は返事の `note` で知らせる (MUST)。文言は日本語と英語の組で持つ。書けなかった行は溜めない。
根拠: Issue #190 (design.md 5 章)

#### Scenario: フォルダがない
- **WHEN** `[audit] file` のフォルダが消えていて、MCP の `update_task` を呼ぶ
- **THEN** 変更は積まれて送られ、返事の `note` に記録を書けなかったことが出る

### Requirement: 許可にない書き込みを断ったときの理由
MCP サーバーが `--allow-write` の許可にない書き込みを断ったとき、今の「断ったときを記録する」の決まりで `refused` の行を書く呼び出し (Asana・GitHub に書く道具で、ローカルだけでないもの) は、`reason.code` を `not_allowed` にする (MUST)。許可にない書き込みは、`dry_run` を付けても記録する (Issue #204)。`dry_run` で行を書かないのは、`dry_run` を持つ道具の、許可にある dry run だけにする。道具の一覧に出していない道具を名前で呼んだときも同じに書く。
根拠: Issue #188 (design.md 10 章)

#### Scenario: 出していない道具を呼ぶ
- **WHEN** `[audit] file` を設定し、`--allow-write add_comment` で起動したサーバーで `delete_task` を Asana のタスクに呼ぶ
- **THEN** `refused`・`reason.code: "not_allowed"` の行が 1 行あり、`queued` の行はない

#### Scenario: dry_run を断る
- **WHEN** 同じサーバーで、許していない欄の `update_task` を `dry_run: true` で呼ぶ
- **THEN** 呼び出しは断られ、`refused`・`reason.code: "not_allowed"` の行が 1 行書かれる

#### Scenario: dry_run を持たない道具に dry_run を付ける
- **WHEN** 同じサーバーで、許していない `delete_section` を Asana のセクションに `dry_run: true` を付けて呼ぶ
- **THEN** `refused`・`reason.code: "not_allowed"` の行が 1 行書かれる

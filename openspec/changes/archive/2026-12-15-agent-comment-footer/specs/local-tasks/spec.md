## MODIFIED Requirements

### Requirement: agent だけで送るときの手すり
agent だけで送るときは、その書き手自身の発言だけを送れ、`dry_run` が返す確認札 (発言の gid・付け先・本文・`changed_at`・利用者の gid・足す 1 行から作る) が合うときだけ送る (MUST)。回数は全体で 1 時間に 10 回・1 つの付け先に 1 時間に 3 回までとし、`desk_activity` の `send_comment_auto` の行を、数える・行を足す・送る権利を取るのと同じ書き込みトランザクションで数える。Asana のコメントの末尾に送り手の 1 行 (「agent だけで送るときの末尾の 1 行」) を足し、TUI に知らせる。設定 `[local] agent_send = false` なら断り、設定は送るたびに読み直す。
根拠: 実装で書く (design.md 7 章、agent-comment-footer の design.md 3.2)

#### Scenario: agent が 11 回目を送る
- **WHEN** 1 時間のうちに agent だけで 10 回送ったあと、MCP のサーバーを起こし直して 11 回目を送る
- **THEN** 次に送れる時刻を挙げて断り、outbox に何も積まない

#### Scenario: 2 つのプロセスが同時に送る
- **WHEN** 1 時間に 9 回送ったあと、2 つの MCP のサーバーが同時に 1 回ずつ送る
- **THEN** 1 つだけが送れ、もう 1 つは断られる

#### Scenario: agent が利用者の発言を送る
- **WHEN** `send_comment_to_asana` に TUI で書いた発言の gid を渡す
- **THEN** 「ほかの書き手の発言は送れません」で断る

#### Scenario: dry_run のあとに本文が変わる
- **WHEN** `dry_run` で確認札を受け取ったあと、その発言を直してから確認札を付けて送る
- **THEN** 確認札が合わずに断る

## ADDED Requirements

### Requirement: agent だけで送るときの末尾の 1 行
agent だけで送るときの末尾の 1 行は、書き手がエージェントで設定 `[write] agent_comment_footer` が空でなければその値 (`{by}` には書き手の名前を差し込む。本文が既にその行で終わるなら足さない)、それ以外は `— asagao から <書き手> が送信` とする (MUST)。足す 1 行は `dry_run` の `signature` に出し、`dry_run` のあとに変われば確認札が合わずに断る。設定が読めなければ送らずに断る。
根拠: 実装で書く (agent-comment-footer の design.md 3.2)

#### Scenario: 設定の 1 行で送る
- **WHEN** `agent_comment_footer = "🤖 AI"` で、MCP の `send_comment_to_asana` で発言を送る
- **THEN** `dry_run` の `signature` は `🤖 AI` で、偽 Asana が受けた本文の末尾は空行と `🤖 AI`、`— asagao から` の行は無い

#### Scenario: 設定が空なら今の署名
- **WHEN** `agent_comment_footer` が無い設定で `send_comment_to_asana` で発言を送る
- **THEN** 本文の末尾は今どおり `— asagao から mcp:<名前> が送信` (英語なら `— sent by mcp:<名前> from asagao`)

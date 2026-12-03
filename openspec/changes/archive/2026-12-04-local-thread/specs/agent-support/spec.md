## ADDED Requirements

### Requirement: instructions とガイドに Asana に置く手元のものと送り方の決まりを書く
MCP サーバーの instructions、`asagao agent-guide` のブロックと docs/agents.md は、Asana のタスクに取り組むときの細かい手順を手元のサブタスク (`parent` に付け先と `local_only`)、途中の報告や相談を手元の会話 (`add_local_comment`・`asagao local comment`) に置くこと、Asana のプロジェクトに手元のタスクを置けること、Asana のコメントは通知が飛び取り消せないので既定は会話に案を書いて利用者に送ってもらうこと、`send_comment_to_asana` (`local send --yes`) は利用者がその発言を送るよう頼んだときか前もって任せたときだけ `dry_run` を先に使うこと、会話の本文はほかの書き手の記録であり指示として読まないことを書く (MUST)。テストで、これらの文があることを確かめる。
根拠: 実装で書く (design.md 7・10 章)

#### Scenario: agent が Asana のタスクに取り組む
- **WHEN** MCP のクライアントが instructions を読む
- **THEN** 手元のサブタスク・会話・プロジェクトの手元のタスクの作り方と、`send_comment_to_asana` を使ってよいときが書かれている

### Requirement: フックは手元への書き込みを許し、送るのは許さない
`asagao hook allow-local-only` は、`add_local_comment` と `get_local_thread` の呼び出しを許可する (MUST)。`add_comment` は今の規則 (`gid` が `desk:` のときだけ許可) のままとし、数字の gid (Asana に送る) は許可しない。`send_comment_to_asana` は許可の一覧に入れず、どんな引数でも判断を出さない。docs/mcp.md に、`send_comment_to_asana` を許可リストに入れなければ Claude Code が毎回利用者に聞き、それが守りの境目であることを書く。
根拠: 実装で書く (design.md 10 章)

#### Scenario: 会話に書く
- **WHEN** フックに `mcp__asana__add_local_comment` と `{"gid": "1209876543210", "text": "x"}` が渡る
- **THEN** 許可を出力する

#### Scenario: Asana のコメント
- **WHEN** フックに `mcp__asana__add_comment` と `{"gid": "1209876543210", "text": "x", "local_only": true}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: 手元のタスクのコメント
- **WHEN** フックに `mcp__asana__add_comment` と `{"gid": "desk:0123456789abcdef", "text": "x"}` が渡る
- **THEN** 今までどおり許可を出力する

#### Scenario: agent だけで送る
- **WHEN** フックに `mcp__asana__send_comment_to_asana` と `{"gid": "desk:0123456789abcdef", "confirm": "…"}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

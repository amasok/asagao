## MODIFIED Requirements

### Requirement: エージェント向けの使い方のブロック
`asagao agent-guide` は、CLAUDE.md や AGENTS.md に貼る Markdown のブロックを表示する (MUST)。`context --json`・`task list --json`・`--dry-run`・`comment add` の使い方と、書き込み前に `--dry-run` で確かめること、勝手に再送や outbox の操作をしないことを含む。作業メモには手元だけのタスク (`--local-only`) を使うこと、手元と Asana のどちらに置くかの目安、`ASAGAO_ACTOR=agent`、上げる (`task send`) のは利用者に頼まれたときだけにすることも含む。文書（docs/agents.md）には同じ文を載せる。
根拠: internal/cli/agentguide.go; docs/agents.md (AI エージェントから使う); TestAgentGuideInDocs; 手元の部分は実装で書く

#### Scenario: CLAUDE.md に足す
- **WHEN** `asagao agent-guide >> CLAUDE.md` を実行する
- **THEN** docs/agents.md の「CLAUDE.md に貼るブロック」と同じ文が足される

## ADDED Requirements

### Requirement: MCP の instructions に手元の使い方を書く
MCP サーバーの instructions は、`desk:` の gid (`local_only: true`) だけが手元で Asana に送られないこと、`local:` の gid は送信待ちの Asana のタスクで必ず Asana に届くこと、手元に作るときは必ず `local_only: true` を付けること、`where` の使い方、手元の書き込みの `sent: false` は送り直さないこと、`send_to_asana` は頼まれたときだけ `dry_run` を見せてから使うことを書く (MUST)。
根拠: 実装で書く

#### Scenario: エージェントが作業メモを作る
- **WHEN** MCP のクライアントが instructions を読む
- **THEN** `local_only` と `send_to_asana` の使い分けと、`local:` と `desk:` の違いが書かれている

### Requirement: 手元に関わるツールの説明
`delete_task` の説明には、自分が作業メモとして作った手元のタスクは聞かずに消してよいことを、`send_to_asana`・`delete_local_project` の説明には利用者に頼まれたときだけ使うことを書く (MUST)。
根拠: 実装で書く

#### Scenario: 作業メモを片付ける
- **WHEN** エージェントが `delete_task` の説明を読む
- **THEN** 自分が作った `desk:` のタスクは確認なしで消してよいと書かれている

### Requirement: 手元への書き込みだけを許すフック
`asagao hook allow-local-only [--server <登録名>]` は、Claude Code の PreToolUse フックの入力を標準入力から読み、名前の一覧にあるツール (`create_task`・`update_task`・`delete_task`・`move_task`・`set_parent`・`add_comment`・`update_comment`・`delete_comment`・セクションの 4 つ・`update_project`) が、決まった項目の前方一致で手元だけに効くときだけ許可を出力し、それ以外は何も出力しない (MUST)。一覧に無いツール (`send_to_asana` を含む) と登録名の違うツールには、どんな引数でも判断を出さない。テストは、登録したツールのうち一覧に無いものすべてに `desk:` の引数を渡して確かめる。docs/mcp.md に settings.json の例と、`send_to_asana` を許可リストに入れないことを書く。
根拠: 実装で書く

#### Scenario: 本文に手元の gid がある Asana のタスク
- **WHEN** フックに `mcp__asana__update_task` と `{"gid": "1209…", "notes": "desk:0123456789abcdef を参照"}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: 手元のタスクを上げる
- **WHEN** フックに `mcp__asana__send_to_asana` と `{"gid": "desk:0123456789abcdef", "project": "X"}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: 手元に作る
- **WHEN** フックに `mcp__asana__create_task` と `{"name": "手順", "local_only": true}` が渡る
- **THEN** 許可を出力する

### Requirement: エージェントガイドに書く手元の使い方
`asagao agent-guide` のブロックと docs/agents.md の「CLAUDE.md に貼るブロック」は、作業メモ・手順・下書きは `--local-only` で手元に作ること、手元か Asana かの目安 (ほかの人が見るもの・頼まれたものだけ Asana)、`task list --where local --json` での見つけ直し、エージェントの中で CLI を使うときの `ASAGAO_ACTOR=agent`、`task send` は利用者に頼まれたときだけ `--dry-run` を見せてから使うことを含む (MUST)。docs/agents.md には、目安の表と呼び出しの例を載せた「作業メモに手元のタスクを使う」の節を置く。
根拠: 実装で書く

#### Scenario: ガイドを貼ったエージェントが作業を始める
- **WHEN** `asagao agent-guide` の出力を読む
- **THEN** `--local-only`・`--where local`・`ASAGAO_ACTOR=agent`・`task send` の使い分けが書かれている

### Requirement: エージェントガイドの今の行を手元に合わせる
ガイドの「書く前に `--dry-run` で確かめる」は Asana への書き込みだけに効き、手元には要らないと直す (MUST)。「`sent` が false なら未送信」は、`local_only: true` のときは送るものが無いと直す。MCP の行に、`create_task` の `local_only: true` と `list_tasks` の `where: "local"` を足す。テストで、これらの文があることを確かめる。
根拠: 実装で書く

#### Scenario: 手元のメモを変える
- **WHEN** ガイドを読んだエージェントが手元のタスクを完了にする
- **THEN** `--dry-run` を挟まず、`sent: false` を見ても送り直さない

### Requirement: MCP の文書とサーバーをずらさない
docs/mcp.md は、MCP サーバーが登録するすべてのツール (ReadOnly とプランで隠れるものも含む) の名前と、instructions の全文を載せる (MUST)。テストで、登録したツールの名前がすべて docs/mcp.md に出ること、instructions の全文が docs/mcp.md にあることを確かめる。docs/mcp.md には、手元のタスクの節 (`desk:` と `local:` の違い、返り値、作り先、使えないツール) と、`asagao hook allow-local-only` を使う許可の設定を置く。
根拠: 実装で書く

#### Scenario: ツールを足して文書を忘れる
- **WHEN** 新しいツールを登録し、docs/mcp.md の表に足さない
- **THEN** テストが失敗する

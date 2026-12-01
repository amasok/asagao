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

### Requirement: 手元に関わるツールの説明と許可の例
`delete_task` の説明には、自分が作業メモとして作った手元のタスクは聞かずに消してよいことを、`send_to_asana`・`delete_local_project` の説明には利用者に頼まれたときだけ使うことを書く (MUST)。docs/mcp.md には、手元への書き込みだけを自動で許す PreToolUse フックの例と、`send_to_asana` を許可リストに入れないことを書く。
根拠: 実装で書く

#### Scenario: 許可を設定する
- **WHEN** 利用者が docs/mcp.md のフックの例を設定する
- **THEN** `create_task` に `local_only: true` を付けた呼び出しは確認なしで通り、`local_only` のない `create_task` と `send_to_asana` は確認を求められる

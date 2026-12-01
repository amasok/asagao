## MODIFIED Requirements

### Requirement: エージェント向けの使い方のブロック
`asagao agent-guide` は、CLAUDE.md や AGENTS.md に貼る Markdown のブロックを表示する (MUST)。`context --json`・`task list --json`・`--dry-run`・`comment add` の使い方と、書き込み前に `--dry-run` で確かめること、勝手に再送や outbox の操作をしないことを含む。作業メモには手元だけのタスク (`--local-only`) を使うこと、手元と Asana のどちらに置くかの目安、上げる (`task send`) のは利用者に頼まれたときだけにすることも含む。文書（docs/agents.md）には同じ文を載せる。
根拠: internal/cli/agentguide.go; docs/agents.md (AI エージェントから使う); TestAgentGuideInDocs; 手元の部分は実装で書く

#### Scenario: CLAUDE.md に足す
- **WHEN** `asagao agent-guide >> CLAUDE.md` を実行する
- **THEN** docs/agents.md の「CLAUDE.md に貼るブロック」と同じ文が足される

## ADDED Requirements

### Requirement: MCP の instructions に手元の使い方を書く
MCP サーバーの instructions は、手元だけのタスク (`desk:` の gid、`local_only`) が Asana に送られないこと、作業メモに使うこと (`create_task` の `local_only`、`list_tasks` の `where`)、ほかの人に見せるときや頼まれたときだけ `send_to_asana` を使うこと、手元の書き込みの `sent: false` は送り直さなくてよいことを書く (MUST)。`send_to_asana` と `copy_to_local` (`remove_from_asana` のとき)・`delete_project` のツールの説明には、利用者に頼まれたときだけ使うことを書く。
根拠: 実装で書く

#### Scenario: エージェントが作業メモを作る
- **WHEN** MCP のクライアントが instructions を読む
- **THEN** `local_only` と `send_to_asana` の使い分けが書かれている

## MODIFIED Requirements

### Requirement: MCP の道具を組に分けて既定では core だけを出す
MCP サーバーのすべての道具は、ちょうど 1 つの組 (core・project・local・template・time・tag・view・agent_chat・inbox・attachment・comment_edit・github・outbox・goal・watch) に入らなければならない (MUST)。組の表は `internal/mcpserver` の 1 か所に置き、登録した道具が表に無ければテストが失敗する。`asagao mcp` は、`--tools` (くり返しか `,` 区切り) か config.toml の `[mcp] tools` に書いた組と道具だけを一覧に出す (`--allow-write` に書いた書き込みの道具は組によらず足す)。`--tools` があれば設定は使わない。どちらも無ければ core の組だけを出す。`all` はすべての組。知らない名前・空の値・`--tool-prefix` の付いた名前・無くした道具の名前では起動しない (終了コード 1)。
根拠: 実装で書く (design.md 1・2 章)

#### Scenario: 何も書かずに起動する
- **WHEN** `--tools` も `[mcp] tools` も無く `asagao mcp` を起動し、クライアントが `tools/list` を呼ぶ
- **THEN** 一覧は core の 27 個だけで、save_view や list_time_entries は無い

#### Scenario: フラグが設定に勝つ
- **WHEN** config.toml に `[mcp] tools = ["all"]` があり、`asagao mcp --tools core,time` で起動する
- **THEN** 一覧は core と time の道具だけになる

#### Scenario: 組の名前を間違える
- **WHEN** `asagao mcp --tools core,tme` を動かす
- **THEN** 終了コード 1 で、知らない名前と組の一覧を出し、サーバーは起動しない

#### Scenario: 道具を足して組を決めない
- **WHEN** 新しい道具を登録し、組の表に書かない
- **THEN** テストが失敗する

#### Scenario: 見張りの道具は既定では出ない
- **WHEN** `--tools` も `[mcp] tools` も無く起動する
- **THEN** 一覧に `wait_for_activity` は無く、`--tools core,watch` で起動すると `wait_for_activity`・`take_agent_request`・`answer_agent_request` が加わる

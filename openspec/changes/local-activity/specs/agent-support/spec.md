## ADDED Requirements

### Requirement: list_local_activity は読むだけの道具として扱う
MCP の `list_local_activity` は `ReadOnlyHint` と `IdempotentHint` を付け、`--read-only` で起動したサーバーでも一覧に出し、`asagao hook allow-local-only` は引数にかかわらず許可を出力する (MUST)。`--allow-write` の指定には関わらない。
根拠: Issue #267 (design.md 4 章)

#### Scenario: 読むだけのサーバー
- **WHEN** `asagao mcp --read-only` で起動して `tools/list` を読む
- **THEN** `list_local_activity` があり、呼ぶと CLI の `local activity --json` と同じ形の結果が返る

#### Scenario: フック
- **WHEN** フックに `mcp__asana__list_local_activity` と `{"after": 10}` が渡る
- **THEN** 許可を出力する

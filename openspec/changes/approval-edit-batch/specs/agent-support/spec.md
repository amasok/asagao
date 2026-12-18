## ADDED Requirements

### Requirement: まとめと理由と人の書き換えを案内する
エージェント向けの案内 (`asagao agent-guide`・MCP の instructions と `write_batch` の説明) は、複数の書き込みを `write_batch` (CLI は `asagao batch run`) で渡すと承認が要るとき 1 つの承認になること、`reason` で理由を付けられること (理由は「この書き込みを承認してほしい理由」だけで、計画そのものの承認の役目は持たないこと)、一緒でないと意味がない件に同じ `group` を付けると人が外すときに組ごと外れること、人が承認の前に書き換え・外すことがあり、送られた中身は `get_approval` (`edited` と `agent_after`) で読めること、`--allow-write` で `write_batch` を許すと 5 種類の書き込みをそれぞれの許可の範囲で使えることを書かなければならない (MUST)。
根拠: Issue #294 (design-batch.md 2.1)

#### Scenario: 案内を読む
- **WHEN** エージェントが `asagao agent-guide` を読む
- **THEN** `write_batch`・`batch run`・`reason` と、`get_approval` の `edited` で人の書き換えを確かめる方法が書いてある

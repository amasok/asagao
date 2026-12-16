## ADDED Requirements

### Requirement: ローカルの動きを外から読む
`asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]` と MCP の `list_local_activity` (`after`・`since`・`limit`) は、TUI の「⌂ ローカルの動き」と同じ `desk_activity` の行を、同じ app の読み出し (`Query.LocalActivity`) で新しい順に返す (MUST)。1 行は `seq` (`desk_activity.id`)・`at`・`by`・`op` (記録した操作の名前のまま)・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの) だけで、本文とタスク・プロジェクト・セクションの名前は返さない。
根拠: Issue #267 (design.md 3・5 章)

#### Scenario: 人が会話に書いたことに気づく
- **WHEN** TUI で Asana のタスク `1209876543210` のローカルの会話に書いたあと、見張る側が前に受け取った `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"by": "tui", "op": "add_comment", "task_gid": "1209876543210"}` を含む行が返り、本文もタスクの名前も出ない

### Requirement: ローカルの動きの読み方の指定
`limit` は 1〜500 (既定 100) とする (MUST)。`after` と `since` を両方渡す、`after` が負、`since` が RFC3339 として読めない、`limit` が範囲の外、はエラーにして何も読まない。どちらも渡さなければ、新しい `limit` 行と、`next_after` に読んだ時点の最大の `seq` を、`has_more: false`・`gap: false` で返す。`after` を省いたのと `after: 0` は分けて扱う。
根拠: Issue #267 (design.md 3 章)

#### Scenario: 両方を渡す
- **WHEN** `asagao local activity --after 10 --since 2026-12-15T00:00:00Z` を実行する
- **THEN** エラーで終わり、何も読まない

### Requirement: ローカルの動きの続きを取りこぼさない
ローカルの動きの続きは時刻ではなく `seq` で区切る (MUST)。`after` を渡すと `seq > after` の行を `seq` の古いほうから `limit` 行まで返し、`next_after` は返した中の最大の `seq` (行が無ければ `after`)、まだ続きがあれば `has_more: true`。`next_after` を次の `after` に渡し続けると、書き手が同時に書いて `at` の順と書き終えた順が食い違っても、どの行もちょうど 1 回ずつ返る。`since` は最初の 1 回のためのもので、`at` を時刻として読んで比べ (文字列では比べない)、残る行を件数で切らずに全部見る。`at` が読めない行は含めない。続きがあれば返した中の最大の `seq`、無ければ読んだ時点の最大の `seq` を `next_after` に返す。
根拠: Issue #267 (design.md 2.1・2.2)

#### Scenario: 後に書き終えた行の時刻が古い
- **WHEN** MCP の書き込みが時刻 10:00:01 を取ってから錠を待つ間に、TUI が 10:00:02 の行を書き、見張る側がそれを読んで `next_after` を受け取り、そのあと MCP の書き込みが 10:00:01 の行として書き終える
- **THEN** 次に `next_after` を渡すと、10:00:01 の行が返る

#### Scenario: 同じ時刻の行を分けて読む
- **WHEN** 同じ `at` の行が 3 つあるとき `--limit 2` で読み、返った `next_after` で続けて読む
- **THEN** 1 回目は 2 行と `has_more: true`、2 回目は残りの 1 行と `has_more: false` で、重なりは無い

### Requirement: 読んでいない動きが消えたら知らせる
残す 500 行より古くなって消えた行のうち、`after` より後のものがあれば `gap: true` を返す (MUST)。消した行の `seq` の最大は、消すのと同じトランザクションで `desk_meta` に残す。`after` が今の最大の `seq` より大きければ (store を作り直した)、最初から読んで `gap: true` を返し、`next_after` はその結果で決める (行が無ければ 0)。
根拠: Issue #267 (design.md 2.3・2.4)

#### Scenario: 読まないうちに古い行が消えた
- **WHEN** 見張る側が `next_after` を受け取ったあと、ローカルへの変更が 501 回ある
- **THEN** 次の呼び出しは `gap: true` を返す

#### Scenario: store を作り直した
- **WHEN** 見張る側が `next_after` 1042 を持っているときに store が作り直され、ローカルの動きがまだ 2 行だけのときに `--after 1042` で呼ぶ
- **THEN** 2 行と `gap: true`、`next_after: 2` が返る

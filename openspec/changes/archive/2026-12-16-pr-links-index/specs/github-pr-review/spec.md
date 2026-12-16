## ADDED Requirements

### Requirement: 結び付けをまとめて読む
`asagao pr links [--json]` と MCP の `list_pull_request_links` は、キャッシュにある PR とタスクの組を 1 回で全部返す (MUST)。組は Asana のタスクと手元のタスク (`desk:…`) への組で、手で外した組も `removed: true` で含める。GitHub に送り終えた・消した手元のタスクへの組は返さない。GitHub を使っていない (ログアウトのあとも) ときは組を返さない。組ごとに PR の欄 (キャッシュに無い PR は `pending: true`)、`task`、`link` (`text` か `manual`。両方なら `manual`)、`actor` (`manual` の書き手)、`removed` を出す。Asana にも GitHub にも問い合わせない。MCP のツールは読み取りで、`--read-only` でも使える。
根拠: Issue #266 (design.md 2〜4 章)

#### Scenario: 依頼が外れた他人の PR も読める
- **WHEN** 他人の PR `o/r#42` を TUI でタスク `1209876543210` に結び、その PR のレビューの依頼が外れたあとで `asagao pr links --json` を実行する
- **THEN** `{"pull": {"repo": "o/r", "number": 42, …}, "task": "1209876543210", "link": "manual", "actor": "tui", "removed": false}` が出る

#### Scenario: 外した組
- **WHEN** 本文の参照で結ばれた PR をタスクから `pr unlink` で外す
- **THEN** `pr links --json` にその組が `removed: true` で出て、`task show --json` の `pull_requests` には出ない

#### Scenario: ネットワークに出ない
- **WHEN** GitHub と Asana につながらない状態で `pr links --json` と MCP の `list_pull_request_links` を呼ぶ
- **THEN** どちらもキャッシュにある組を同じ内容で返し、どこにも問い合わせない

#### Scenario: ログアウトのあと
- **WHEN** GitHub からログアウトし、`item_links` に組が残っている状態で `pr links --json` を実行する
- **THEN** `[]` が出る (`task show --json` に `pull_requests` が出ないのと同じ)

### Requirement: 結び付けの一覧をリポジトリで絞る
`pr links` の `--repo <owner/name>` (繰り返せる) と `list_pull_request_links` の `repos` は、大文字・小文字を区別せず、どれかに当たる PR の組だけを返す (MUST)。キャッシュに無い PR の組は返さない。`owner/name` の形でない値があるか 100 個を超えれば、組を返さずエラーにする。
根拠: Issue #266 (design.md 2 章)

#### Scenario: リポジトリで絞る
- **WHEN** `asagao pr links --repo O/R --json` を実行する
- **THEN** `o/r` の PR の組だけが出て、キャッシュに無い PR の組は出ない

#### Scenario: 形の違うリポジトリ
- **WHEN** `asagao pr links --repo asagao` を実行する
- **THEN** 「--repo は owner/name の形で指定してください」で終わり、組は出ない

### Requirement: MCP の結び付けの一覧の大きさ
`list_pull_request_links` は、`out` を付ければ全部の組をファイルに書き出し、会話には件数とパスだけを返す (MUST)。`out` が無く返りが 512KB を超えるときは、並びの頭から収まる組までを返して `truncated: true` を付ける。
根拠: Issue #266 (design.md 3 章)

#### Scenario: MCP の返りが大きい
- **WHEN** 返す組が 512KB を超える状態で、`out` を付けずに `list_pull_request_links` を呼ぶ
- **THEN** 並びの頭から収まる組までと、`truncated: true`・`total`・`out` か `repos` を勧める `note` が返り、`out` を付ければ全部の組がファイルに書かれる

### Requirement: 結び付けの読み出しをそろえる
`task show --json` の `pull_requests` (`get_task`・TUI と同じ読み出し)、`pr show --json` の `tasks` (`get_pull_request_reviews` と同じ読み出し)、`pr links` は、PR とタスクの組を store の 1 つの組み立て (組ごとに、出ている行・手で結んだ行・外した行をまとめる) から読む (MUST)。`pr links` の `removed: false` の組は、タスクごとに `task show` の `pull_requests` の PR・`link`・`actor` と、PR ごとに `pr show` の `tasks` と一致する (`task show` できるタスクと、`pr show` できる PR の範囲で)。
根拠: Issue #266 の受け入れ条件 2 (design.md 4 章)

#### Scenario: 3 つの入り口の組が一致する
- **WHEN** 本文から読んだ組・手で結んだ組・両方の組・外した組・手元のタスクへの組がキャッシュにある
- **THEN** すべてのタスクの `task show --json` の `pull_requests` と、すべての PR の `pr show --json` の `tasks` が、`pr links --json` の `removed: false` の組と同じ組になる

## MODIFIED Requirements

### Requirement: ローカルの動きを外から読む
`asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]` と MCP の `list_local_activity` (`after`・`since`・`limit`) は、TUI の「⌂ ローカルの動き」と同じ `desk_activity` の行を、同じ app の読み出し (`Query.LocalActivity`) で新しい順に返す (MUST)。1 行は `seq` (`desk_activity.id`)・`at`・`by`・`lane`・`local_project_gids` (あるときだけ)・`op` (記録した操作の名前のまま)・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの) だけで、本文とタスク・プロジェクト・セクションの名前は返さない。
根拠: Issue #267 (design.md 3・5 章)・#315 (activity-lane)・#319

#### Scenario: 人が会話に書いたことに気づく
- **WHEN** TUI で Asana のタスク `1209876543210` のローカルの会話に書いたあと、見張る側が前に受け取った `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"by": "tui", "op": "add_comment", "task_gid": "1209876543210"}` を含む行が返り、本文もタスクの名前も出ない

### Requirement: ローカルの動きを流し続ける
`asagao watch` は、ローカルの動き (`desk_activity`) を続きの `seq` から読み、新しい出来事を古い順に 1 行ずつ標準出力に出し、そのまま待ち続ける (MUST)。`--jsonl` の 1 行は `source: "local"`・`seq`・`at`・`op`・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの)・`by`・`lane`・`local_project_gids` (あるときだけ) だけで、本文と名前は出さない。待つ間は `desk_meta.rev` を `--interval` (既定 2 秒、1 秒〜1 分) ごとに読み、変わったときだけ中身を読む。Asana にはつながない。
根拠: Issue #279 (design.md 2・3・5 章)、`lane` は Issue #315 (activity-lane の design.md 5 章)、Issue #319

#### Scenario: 人が会話に書いた行が流れる
- **WHEN** `asagao watch --jsonl` が動いている間に、TUI でローカルのタスクの会話に書く
- **THEN** 数秒のうちに `{"source":"local","op":"add_comment","task_gid":"desk:…","by":"tui"}` を含む 1 行が出て、本文は出ない

#### Scenario: 版数が変わらない間は読まない
- **WHEN** ローカルへの変更が無いまま 10 秒待つ
- **THEN** 動きの行を読む問い合わせは行われず、何も出ない

### Requirement: 承認の結果をローカルの動きに残す
承認が送れた (`done`)・捨てられた (`discarded`)・失敗した (`failed`)・送る前の確かめで止まった (`held`) とき、状態を変えるのと同じトランザクションで、ローカルの動き (`desk_activity`) に `approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` の行を 1 つ足す (MUST)。行の項目は `seq`・`at`・`op`・`approval_id`・`kind`・`task_gid`・`sent_to` (あれば)・`project_gids`・`local_project_gids` (あれば)・`by`・`lane` (あれば) だけで、承認の要約・失敗の理由・名前・本文は出さない。状態が変わらない呼び出しでは足さない。`task_gid` に `local:` の仮の gid は出さない。
根拠: Issue #292 (design.md 3 章)、Issue #315・#319

#### Scenario: 承認待ちを捨てる
- **WHEN** エージェントが `--require-approval` で積んだ `update_task` を、TUI で捨てたあと、見張る側が前の `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"op":"approval_rejected","approval_id":"apv_…","kind":"update_task","task_gid":"<タスクの gid>","by":"tui",…}` の行が 1 つ返り、要約も名前も出ない

#### Scenario: 昇格の承認を捨てる
- **WHEN** ローカルのプロジェクト `desk:0b1c…` のタスク `desk:8f3a…` を `send_to_asana` で積んだ承認を、TUI で捨てる
- **THEN** `approval_rejected` の行の `task_gid` は `desk:8f3a…`、`project_gids` は `["desk:0b1c…"]`

#### Scenario: 同じ失敗を 2 回知らせない
- **WHEN** すでに `failed` の承認に、送信がもう一度失敗を伝える
- **THEN** `approval_failed` の行は増えない

#### Scenario: 取り消された状態の変更
- **WHEN** 承認を捨てるトランザクションが途中で失敗する
- **THEN** `approval_rejected` の行は残らない

### Requirement: ローカルの動きをプロジェクトで絞る
`asagao local activity` と `asagao watch` は `--project <名前か gid>` (10 個まで繰り返せる)、MCP の `list_local_activity` は `projects` を受け、`project_gids` か `local_project_gids` に渡したどれかがある行と `op: "gap"` の行だけを出す (MUST)。名前は起動のときに Asana とローカルのプロジェクトから gid にし、見つからない (`desk:` の gid もローカルのプロジェクトにあるかを確かめる) ならエラーにして何も読まない。値は 1 つ 256 バイトまで。`--after` では、絞って出さなかった行の分も `next_after` を進める。
根拠: Issue #292 (design.md 6 章)、Issue #319 (local-project-gids の design.md 7 章)

#### Scenario: 1 つのプロジェクトだけ見張る
- **WHEN** `asagao watch --jsonl --project desk:0b1c…` が動いている間に、そのプロジェクトのタスクのサブタスクと、ほかのプロジェクトのタスクに書く
- **THEN** サブタスクの行だけが出る

#### Scenario: 当たる行が無い読み
- **WHEN** `--after 1040 --limit 10 --project <gid>` で読み、1041〜1060 のどれもそのプロジェクトに当たらない
- **THEN** `items` は空、`next_after` は 1050、`has_more: true`

#### Scenario: 窓口に並べたタスクの会話
- **WHEN** `asagao watch --jsonl --project desk:0b1c…` が動いている間に、`desk:0b1c…` に並べた Asana のタスクのローカルの会話に書く
- **THEN** その `add_comment` の行が出る

## ADDED Requirements

### Requirement: ローカルの動きの行に並べた先のローカルのプロジェクトを載せる
ローカルの動きの行のうち、参照で並べた Asana のタスクについての行 (ローカルの会話・まとめて消した・承認の結果など) と、その下に付けたローカルのタスクの行 (孫も。自分を入れて 8 段まで) は、書いた時点の並べた先のローカルのプロジェクトの gid を全部 `local_project_gids` に持つ (MUST)。上げた行は、上げる前と後のどちらかの親が並べてあれば持ち、動かした行は動かしたあとの場所で決める。承認の結果は、全部の書き込みの対象の分を合わせる。消す行と消える承認の行は、消す前に決める。1 つも無い行、`link_task`・`unlink_task`・`move_link` の行、ローカルのプロジェクトの中のタスクの行、この変更より前の行には項目を出さない。`project_gids` は変えない。
根拠: Issue #319 (local-project-gids の design.md 4・6 章)

#### Scenario: 並べたタスクの下のローカルのサブタスク
- **WHEN** `desk:0b1c…` に並べた Asana のタスクの下に付けたローカルのタスクの、さらに下のタスクを完了にする
- **THEN** 行の `local_project_gids` は `["desk:0b1c…"]`、`project_gids` は Asana のタスクのプロジェクトのまま

#### Scenario: 並べたタスクへの書き込みの承認を捨てる
- **WHEN** 並べたタスクへの `update_task` の承認待ちを TUI で捨てる
- **THEN** `approval_rejected` の行の `local_project_gids` に並べた先が入る

#### Scenario: 並べる行
- **WHEN** Asana のタスクを `desk:0b1c…` に並べる
- **THEN** `link_task` の行の `project_gids` は `["desk:0b1c…"]` で、`local_project_gids` は無い

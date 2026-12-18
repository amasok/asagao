## ADDED Requirements

### Requirement: 承認の結果をローカルの動きに残す
承認が送れた (`done`)・捨てられた (`discarded`)・失敗した (`failed`)・送る前の確かめで止まった (`held`) とき、状態を変えるのと同じトランザクションで、ローカルの動き (`desk_activity`) に `approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` の行を 1 つ足す (MUST)。行の項目は `seq`・`at`・`op`・`approval_id`・`kind`・`task_gid`・`sent_to` (あれば)・`project_gids`・`by` だけで、承認の要約・失敗の理由・名前・本文は `local activity --json`・`watch --jsonl`・MCP の `list_local_activity` に出さない。状態が変わらない呼び出しでは足さない。`task_gid` に `local:` の仮の gid は出さない。
根拠: Issue #292 (design.md 3 章)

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

### Requirement: 消える承認と捨てる承認の行
初期化や GitHub のログアウトで承認待ち・保留の承認が消えるときは、`approval_rejected` (`by: "system"`) を同じトランザクションで足す (MUST)。その `task_gid`・`project_gids` は、キャッシュの表や outbox を消す前に集めたものにする。捨てる行の `task_gid`・`project_gids` は、取り消しを始める前に決める。最後の状態は `approval_sent` と `approval_rejected` で、`approval_failed`・`approval_held` のあとには承認し直しで `approval_sent` が来うる。
根拠: Issue #292 (design.md 2.2・3.2)

#### Scenario: 初期化で承認待ちが消える
- **WHEN** 承認待ちの承認がある store を `asagao reset` で初期化する
- **THEN** 消える承認ごとに `approval_rejected` (`by: "system"`) の行が 1 つ出る、`project_gids` は消える前のタスクのプロジェクト

### Requirement: 送ったときの前と後の gid を載せる
ローカルのタスクを Asana (または GitHub) に送ってできたとき、ローカルの動きの `sent` の行と、その送りの承認の `approval_sent` の行は、`task_gid` に送ったローカルのタスクの `desk:` の gid を、`sent_to` に作った先の gid を載せる (MUST)。いちばん上のタスクが送れていれば、承認がそのあと失敗・保留・捨てられても、その行は `sent_to` を載せる。ローカルのプロジェクトを上げた `send_project` の行は `sent_to` に作った Asana のプロジェクトの gid を載せる。
根拠: Issue #292 (design.md 3.2・4 章)

#### Scenario: 承認した昇格が送れる
- **WHEN** エージェントが `send_to_asana` で `desk:8f3a…` を承認待ちに積み、人が TUI で承認して送れる
- **THEN** `watch --jsonl` に `op: "sent"` と `op: "approval_sent"` の行がこの順に出て、どちらも `task_gid: "desk:8f3a…"` と、作った Asana の gid の `sent_to` を持つ

### Requirement: ローカルの動きの行にプロジェクトの gid を載せる
ローカルの動きのどの行にも `project_gids` (書いた時点で、その行の対象が属するローカルと Asana のプロジェクトの gid) を載せる (MUST)。プロジェクトを持たないローカルのタスク (Asana のタスクの下に付けたもの) と Asana のタスクの会話の行は、親をたどって着いた Asana のタスクの所属を載せる。消す行は消す前に決める。この変更より前の行は、`project_gid` があれば `[project_gid]` として返す。今の `project_gid` の項目は変えない。
根拠: Issue #292 (design.md 5.1)

#### Scenario: Asana のタスクの下のローカルのサブタスク
- **WHEN** Asana のプロジェクト `1201111111111` のタスクの下に付けたローカルのタスクの下のサブタスクを完了にする
- **THEN** その行の `project_gids` は `["1201111111111"]`

### Requirement: ローカルの動きをプロジェクトで絞る
`asagao local activity` と `asagao watch` は `--project <名前か gid>` (10 個まで繰り返せる)、MCP の `list_local_activity` は `projects` を受け、`project_gids` に渡したどれかがある行と `op: "gap"` の行だけを出す (MUST)。名前は起動のときに Asana とローカルのプロジェクトから gid にし、見つからない (`desk:` の gid もローカルのプロジェクトにあるかを確かめる) ならエラーにして何も読まない。値は 1 つ 256 バイトまで。`--after` では、絞って出さなかった行の分も `next_after` を進める。
根拠: Issue #292 (design.md 6 章)

#### Scenario: 1 つのプロジェクトだけ見張る
- **WHEN** `asagao watch --jsonl --project desk:0b1c…` が動いている間に、そのプロジェクトのタスクのサブタスクと、ほかのプロジェクトのタスクに書く
- **THEN** サブタスクの行だけが出る

#### Scenario: 当たる行が無い読み
- **WHEN** `--after 1040 --limit 10 --project <gid>` で読み、1041〜1060 のどれもそのプロジェクトに当たらない
- **THEN** `items` は空、`next_after` は 1050、`has_more: true`

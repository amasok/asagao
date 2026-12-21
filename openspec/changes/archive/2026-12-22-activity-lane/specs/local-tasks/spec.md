## MODIFIED Requirements

### Requirement: ローカルの動きを外から読む
`asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]` と MCP の `list_local_activity` (`after`・`since`・`limit`) は、TUI の「⌂ ローカルの動き」と同じ `desk_activity` の行を、同じ app の読み出し (`Query.LocalActivity`) で新しい順に返す (MUST)。1 行は `seq` (`desk_activity.id`)・`at`・`by`・`lane` (あるときだけ)・`op` (記録した操作の名前のまま)・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの) だけで、本文とタスク・プロジェクト・セクションの名前は返さない。
根拠: Issue #267 (design.md 3・5 章)、`lane` は Issue #315 (activity-lane の design.md 5 章)

#### Scenario: 人が会話に書いたことに気づく
- **WHEN** TUI で Asana のタスク `1209876543210` のローカルの会話に書いたあと、見張る側が前に受け取った `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"by": "tui", "op": "add_comment", "task_gid": "1209876543210"}` を含む行が返り、本文もタスクの名前も出ない

### Requirement: ローカルの動きを流し続ける
`asagao watch` は、ローカルの動き (`desk_activity`) を続きの `seq` から読み、新しい出来事を古い順に 1 行ずつ標準出力に出し、そのまま待ち続ける (MUST)。`--jsonl` の 1 行は `source: "local"`・`seq`・`at`・`op`・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの)・`by`・`lane` (あるときだけ) だけで、本文と名前は出さない。待つ間は `desk_meta.rev` を `--interval` (既定 2 秒、1 秒〜1 分) ごとに読み、変わったときだけ中身を読む。Asana にはつながない。
根拠: Issue #279 (design.md 2・3・5 章)、`lane` は Issue #315 (activity-lane の design.md 5 章)

#### Scenario: 人が会話に書いた行が流れる
- **WHEN** `asagao watch --jsonl` が動いている間に、TUI でローカルのタスクの会話に書く
- **THEN** 数秒のうちに `{"source":"local","op":"add_comment","task_gid":"desk:…","by":"tui"}` を含む 1 行が出て、本文は出ない

#### Scenario: 版数が変わらない間は読まない
- **WHEN** ローカルへの変更が無いまま 10 秒待つ
- **THEN** 動きの行を読む問い合わせは行われず、何も出ない

### Requirement: 承認の結果をローカルの動きに残す
承認が送れた (`done`)・捨てられた (`discarded`)・失敗した (`failed`)・送る前の確かめで止まった (`held`) とき、状態を変えるのと同じトランザクションで、ローカルの動き (`desk_activity`) に `approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` の行を 1 つ足す (MUST)。行の項目は `seq`・`at`・`op`・`approval_id`・`kind`・`task_gid`・`sent_to` (あれば)・`project_gids`・`by`・`lane` (あれば) だけで、承認の要約・失敗の理由・名前・本文は出さない。状態が変わらない呼び出しでは足さない。`task_gid` に `local:` の仮の gid は出さない。
根拠: Issue #292 (design.md 3 章)、Issue #315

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

## ADDED Requirements

### Requirement: ローカルの動きの行に書いた入り口の lane を載せる
ローカルの動き (`desk_activity`) の行は、次の要件が決める行を除き、書いた入り口の lane を持たなければならない (MUST)。TUI は `asagao --lane`、MCP はその呼び出しの lane (道具の引数 `lane`、無ければ起動の `--lane` か `ASAGAO_LANE`)、CLI は `--lane` か `ASAGAO_LANE`。`local activity --json`・`list_local_activity`・`watch --jsonl` の local の行は、lane があるときだけ `lane` を出し、無いときは欄を出さない。`approval.ValidLane` に合わない値は書くときも読むときも lane なしとし、前からある行も lane なし。lane は書き手の証しにしない。
根拠: Issue #315 (activity-lane の design.md 4・5・7 章)

#### Scenario: lane を付けた TUI が会話に書く
- **WHEN** `asagao --lane prj-a` の TUI でローカルの会話に書き、`asagao local activity --json` を読む
- **THEN** その行は `"by": "tui"`・`"lane": "prj-a"` を持ち、`watch --jsonl` の同じ行にも `"lane":"prj-a"` が出る

#### Scenario: lane の無い TUI が書く
- **WHEN** `--lane` なしの TUI でローカルのタスクを完了にする
- **THEN** その行に `lane` の欄は無い

#### Scenario: MCP の起動の lane でローカルの会話に書く
- **WHEN** `asagao mcp --lane prj-b` の MCP で `add_local_comment` を呼ぶ
- **THEN** その行は `"lane": "prj-b"` を持つ

#### Scenario: CLI の環境変数
- **WHEN** `ASAGAO_LANE=prj-d` でローカルの会話に CLI で書く
- **THEN** その行の `lane` は `prj-d`

### Requirement: 承認の行と asagao 自身の行の lane
承認の行 (`approval_sent`・`approval_rejected`・`approval_failed`・`approval_held`) の lane は、その承認待ちに付いていた lane (`approvals.lane`) でなければならない (MUST)。承認した・捨てた入り口 (TUI・web) の lane にはしない。`by: "system"` の行 (承認の行を除く) と、同期や送ったあとの後始末の行には lane を付けない。Asana 側の行 (`watch --source asana`、`asana_changes`) と `gap` の行にも付けない。
根拠: Issue #315 (activity-lane の design.md 6 章)

#### Scenario: 別の lane の TUI で承認する
- **WHEN** `asagao mcp --lane prj-b` のエージェントが積んだ承認待ちを、`asagao --lane prj-a` の TUI で承認して送る
- **THEN** `approval_sent` の行は `"by": "tui"`・`"lane": "prj-b"`

#### Scenario: web で承認する
- **WHEN** lane `prj-b` の承認待ちを asagao web で承認して送る
- **THEN** `approval_sent` の行は `"by": "web"`・`"lane": "prj-b"`

#### Scenario: 同期のあとの後始末
- **WHEN** `--lane prj-a` の TUI の同期のあと、送った先を見つけたローカルのタスクの後始末の行が書かれる
- **THEN** その行に `lane` の欄は無い

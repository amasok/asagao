## MODIFIED Requirements

### Requirement: 書き手と直す権利
ローカルのものの書き手は入り口が決め (TUI は `tui`、CLI は `cli` か `cli:agent`、MCP は `mcp:<clientInfo の名前>`)、引数では変えられない (MUST)。書き手の名前は改行・`│`・制御文字を除いて 1 行にする。画面で「あなた」と出るのは `tui` だけ。会話の発言とローカルのタスクのコメントを直せるのは書いた本人 (`created_by` と同じ書き手) だけで、消せるのは書いた本人と `tui`。dry run と確認札を付けた書き込みも、同じ理由で断る。画面と CLI のテキストの出力は、発言の本文の行の頭に `│` を付け、見出し (書き手・時刻) の行と分ける。
根拠: 実装で書く (design.md 6 章)、ローカルのタスクのコメントは Issue #324 (desk-comment-author の design.md 2 章)

#### Scenario: MCP のクライアントが tui と名乗る
- **WHEN** clientInfo の名前が `tui` の MCP クライアントが会話に書く
- **THEN** 書き手は `mcp:tui` になり、TUI では「AI tui」と出る

#### Scenario: ほかの agent の発言を直す
- **WHEN** `mcp:claude-code` が書いた発言を、`mcp:gemini` が `update_comment` で直す
- **THEN** `mcp:claude-code` が書いたものだと知らせて断り、本文は変わらない

#### Scenario: 利用者が AI の発言を片付ける
- **WHEN** TUI で AI の発言を消し、そのあと別の AI の発言を直そうとする
- **THEN** 消すのはでき (「ローカルの動き」から戻せる)、直すのは断る

#### Scenario: 本文で見出しを装う
- **WHEN** 本文が「あなた  12/03 15:05」の発言を agent が書き、`asagao task show` で付け先を見る
- **THEN** その行は `│` で始まる本文として出る

#### Scenario: ほかの書き手が承認のコメントを書き換える
- **WHEN** ローカルのタスクに TUI で書いた「承認します」を、`mcp:claude-code` が `update_comment` で直す (`dry_run` でも)
- **THEN** 書き手が違うと断り、本文も `local activity` の行も変わらず、確認札も返らない

### Requirement: ローカルの動きを外から読む
`asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]` と MCP の `list_local_activity` (`after`・`since`・`limit`) は、TUI の「⌂ ローカルの動き」と同じ `desk_activity` の行を、同じ読み出し (`Query.LocalActivity`) で新しい順に返す (MUST)。1 行は `seq` (`desk_activity.id`)・`at`・`by`・`lane`・`local_project_gids`・`comment_gid` (あるときだけ)・`op` (操作の名前のまま)・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの) だけで、本文とタスク・プロジェクト・セクションの名前は返さない。
根拠: Issue #267 (design.md 3・5 章)・#315 (activity-lane)・#319・#324

#### Scenario: 人が会話に書いたことに気づく
- **WHEN** TUI で Asana のタスク `1209876543210` のローカルの会話に書いたあと、見張る側が前に受け取った `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"by": "tui", "op": "add_comment", "task_gid": "1209876543210", "comment_gid": "desk:…"}` を含む行が返り、本文もタスクの名前も出ない

### Requirement: ローカルの動きを流し続ける
`asagao watch` は、ローカルの動き (`desk_activity`) を続きの `seq` から読み、新しい出来事を古い順に 1 行ずつ標準出力に出し、そのまま待ち続ける (MUST)。`--jsonl` の 1 行は `source: "local"`・`seq`・`at`・`op`・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの)・`by`・`lane`・`local_project_gids` (あるときだけ)・`comment_gid` (コメントの行だけ) だけで、本文と名前は出さない。待つ間は `desk_meta.rev` を `--interval` (既定 2 秒、1 秒〜1 分) ごとに読み、変わったときだけ中身を読む。Asana にはつながない。
根拠: Issue #279 (design.md 2・3・5 章)、`lane` は Issue #315 (activity-lane の design.md 5 章)、Issue #319・#324

#### Scenario: 人が会話に書いた行が流れる
- **WHEN** `asagao watch --jsonl` が動いている間に、TUI でローカルのタスクの会話に書く
- **THEN** 数秒のうちに `{"source":"local","op":"add_comment","task_gid":"desk:…","comment_gid":"desk:…","by":"tui"}` を含む 1 行が出て、本文は出ない

#### Scenario: 版数が変わらない間は読まない
- **WHEN** ローカルへの変更が無いまま 10 秒待つ
- **THEN** 動きの行を読む問い合わせは行われず、何も出ない

## ADDED Requirements

### Requirement: ローカルのタスクのコメントの書き手は変わらない
ローカルのタスクのコメントの `created_by` は、足したときに決まり、上げられずに戻る・「メモ」のタスクに移る・消して戻すのどれでも変わらない (MUST)。Asana から写したコメントは、写した入り口が書き手になる。書き手が空のコメントはだれも直せず、`tui` だけが消せる。タスク・プロジェクトごとの削除と、上げる・戻す・照合するなど asagao 自身の処理は、コメントの書き手を確かめない。
根拠: Issue #324 (desk-comment-author の design.md 5 章)

#### Scenario: AI のコメントを戻す
- **WHEN** `mcp:claude-code` のコメントを TUI で消し、「ローカルの動き」から戻したあと、`mcp:claude-code` が直す
- **THEN** 同じ gid で戻っていて、直せる

#### Scenario: ほかの書き手のコメントがあるタスクを消す
- **WHEN** `mcp:gemini` のコメントが付いたローカルのタスクを、`mcp:claude-code` が `delete_task` で消す
- **THEN** コメントごと消える

### Requirement: TUI は直せないコメントに書き直しを出さない
TUI のローカルのタスクの詳細は、ほかの書き手のコメントの案内を「（enter で削除）」にし、`enter` の選び窓には直せない理由と「削除する…」だけを出し、エディタを開かない (MUST)。自分 (`tui`) のコメントには、書き直しと削除の両方を出す。
根拠: Issue #324 (desk-comment-author の design.md 4 章)

#### Scenario: AI のコメントで enter を押す
- **WHEN** ローカルのタスクの詳細で `mcp:claude-code` のコメントを選んで `enter` を押す
- **THEN** 「ほかの書き手 (AI claude) のコメントは直せません。新しいコメントとして書いてください」と「削除する…」が出て、「書き直す（エディタ）」は出ない

### Requirement: MCP の mine は自分のコメントだけ
MCP の `get_task` は、ローカルのタスクのコメントの `mine` を、呼んだ書き手 (`mcp:<名前>`) が書いたものだけ `true` にする (MUST)。
根拠: Issue #324 (desk-comment-author の design.md 3.3)

#### Scenario: 利用者のコメントを読む
- **WHEN** TUI と `mcp:claude-code` が 1 件ずつコメントしたローカルのタスクを、`mcp:claude-code` が `get_task` で読む
- **THEN** 自分のコメントだけに `mine: true` があり、TUI のコメントには `mine` が無い

### Requirement: コメントの行にコメントの gid を載せる
ローカルの動きの `add_comment`・`edit_comment`・`delete_comment`・`send_comment`・`send_comment_auto` の行は、ローカルのタスクのコメントでも会話の発言でも、そのローカルのコメントの gid (`desk:…`) を `comment_gid` に持つ (MUST)。送った行も、Asana のコメントの gid ではなくローカルの gid にする。ほかの行と、この変更より前の行には項目を出さない。
根拠: Issue #324 (desk-comment-author の design.md 6 章)

#### Scenario: どのコメントが直されたかを見る
- **WHEN** コメントが 2 件あるローカルのタスクで、`mcp:claude-code` が自分の `desk:5c1e…` を直し、見張る側が `asagao local activity --after <前の next_after> --json` を呼ぶ
- **THEN** `edit_comment` の行の `comment_gid` は `desk:5c1e…` で、本文は出ない

#### Scenario: 更新する前の行
- **WHEN** この変更より前に書かれた `add_comment` の行を読む
- **THEN** `comment_gid` の項目が無く、ほかの項目は今までと同じ

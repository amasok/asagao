## MODIFIED Requirements

### Requirement: 書いた入り口と時刻を残す
ローカルへの書き込みは、同じトランザクションで `changed_at`・`changed_by` (`tui`・`cli`・`cli:agent`・`mcp:<クライアント名>`・Chrome の拡張は `chrome`)・活動の記録 (`desk_activity`、新しい 500 件)・変更の番号 (`desk_meta.rev`) を更新する (MUST)。作成では `created_at`・`created_by` も書く。CLI は `ASAGAO_ACTOR=agent` かエージェントの中で動いている印があれば `cli:agent` にする。付け替えとローカルに戻す処理でも記録と番号を更新する。
根拠: 実装で書く

#### Scenario: MCP から完了にする
- **WHEN** Claude Code から MCP の `update_task` でローカルのタスクを完了にする
- **THEN** タスクの `changed_by` が `mcp:claude-code` になり、活動の記録に「完了」が 1 件増え、`rev` が 1 増える

### Requirement: 書き手と直す権利
ローカルのものの書き手は入り口が決め (TUI は `tui`、CLI は `cli` か `cli:agent`、MCP は `mcp:<clientInfo の名前>`、Chrome の拡張は `chrome`)、引数では変えられない (MUST)。書き手の名前は改行・`│`・制御文字を除いて 1 行にする。画面で「あなた」と出るのは `tui` だけ。会話の発言とローカルのタスクのコメントを直せるのは書いた本人 (`created_by` と同じ書き手) だけで、消せるのは書いた本人と `tui`。dry run と確認札を付けた書き込みも、同じ理由で断る。画面と CLI のテキストの出力は、発言の本文の行の頭に `│` を付け、見出し (書き手・時刻) の行と分ける。
根拠: 実装で書く (design.md 6 章)、Issue #436 (chrome-inline design-write.md 5 章)、ローカルのタスクのコメントは Issue #324 (desk-comment-author の design.md 2 章)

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

#### Scenario: Chrome から書いた発言
- **WHEN** Chrome の拡張からタスクの会話に書き、TUI でその発言を選ぶ
- **THEN** 書き手は「Chrome」と出て、消せるが直せない。人の発言として数え、返事待ちは外れる

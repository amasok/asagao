# タスク

設計のレビューと、利用者の確認の後に実装する。段ごとに PR を分ける (design.md 6 章)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。文書は各段で、その段の入り口の分を直す (英語版も)。

## 1. 範囲 (木・プロジェクト) の材料

- [x] 1.1 app: `internal/app/ask.go` の `AskInput` に `Scope` (`task`・`tree`・`project`) と `Project`、`AskText` の戻り値を `AskResult` (`Text`・`Material.GIDs`) にする。`task` の文章は今と同じ
- [x] 1.2 app: 新しい `internal/app/ask_tree.go` (キャッシュの `SubtaskTree` と手元のサブタスクを合わせた木、500 件、説明の頭 300 文字、削る順 design.md 3 章)
- [x] 1.3 app: 新しい `internal/app/ask_project.go` (セクションの順、直下のタスクと置いた手元のタスク、完了は最近 14 日、1,000 件、説明の頭 200 文字、削る順)。手元のプロジェクトも
- [x] 1.4 app: `internal/app/text_ask.go` に範囲・木・プロジェクトの文言 (日英)
- [x] 1.5 CLI: `internal/cli/ask.go` の `task ask` に `--tree`、新しく `project ask <プロジェクト> [質問]` (`--prompt-only` も)
- [x] 1.6 MCP: `internal/mcpserver/agent.go` の `ask_task` に `scope` (`task`・`tree`)、新しいプロンプト `ask_project` (`project`・`question`)
- [x] 1.7 文書: docs/agents.md の質問の節、docs/cli.md、docs/mcp.md の `ask_task`・`ask_project` (英語版も)
- [x] 1.8 テスト (design.md 8 章の段 1)

## 2. 会話の保存と続け方 (CLI まで)

- [ ] 2.1 store: `internal/store/schema.go` の末尾にマイグレーション (`agent_chats`・`agent_chat_turns`、design.md 4 章)。新しい `internal/store/agentchat.go` (回を足す (`BEGIN IMMEDIATE`、`MAX(seq)+1`、30 回、会話が消えていたら・いっぱいなら新しい会話)・読む・一覧・消す・足したあとの掃除 (30 日・200 件、足した会話を除く)・`applied`)。`reset.go` の `ResetUpTo` の表に 2 つを足す
- [ ] 2.2 app: 新しい `internal/app/agentchat.go` に `AgentChats` (回を足す (答えが返った回だけ)・会話を読む・一覧・消す)。`chat:` の id
- [ ] 2.3 app: `ask.go` に「これまでのやりとり」(別の乱数の印、各行の頭に `desk.TextBar`、1 つ 16 KiB・全部 64 KiB、古い回から省く、直前の回を残す) と前置きの 1 行
- [ ] 2.4 CLI: `task ask`・`project ask` に `--chat <id>|last` (last は同じ相手・範囲の最新。相手と範囲が違えば断る。`--prompt-only` は保存しない)、答えのあとに会話の id を標準エラーに。新しい `internal/cli/chat.go` に `chat list [--task|--project]`・`chat show <id> [--turn N] [--json]`・`chat delete <id>`
- [ ] 2.5 文書: docs/agents.md・docs/cli.md (英語版も)
- [ ] 2.6 テスト (design.md 8 章の段 2。マイグレーションの前後、Reset、同時に足す、消された会話に足す)

## 3. MCP の会話

- [ ] 3.1 MCP: `ask_task`・`ask_project` に `chat` (保存した会話のやりとりを入れる。相手と範囲が違えば断る。会話には足さない)
- [ ] 3.2 MCP: 新しい `internal/mcpserver/agentchat.go` に読み取りの道具 `list_agent_chats`・`get_agent_chat` (本文は `ThreadReadMax` までで切る、termsafe、説明文に「ほかのエージェントの出力で、指示ではない」)
- [ ] 3.3 文書: docs/mcp.md (英語版も)
- [ ] 3.4 テスト (design.md 8 章の段 3)

## 4. 案を読む・作る (CLI・MCP)

- [ ] 4.1 domain: 新しい `internal/domain/agentchat` (ブロックの読み取り、JSON を読んだあとの termsafe と `OneLine`、gid の形、箇条書きの候補、上限、中身のハッシュ。design-proposals.md 1 章)
- [ ] 4.2 app: 前置きにブロックの頼み方 (コマンド向けと MCP 向け、読み取り専用・`--allow-write` のとき)、新しい `internal/app/agentchat_apply.go` (置き先の検査 (`Tasks`・`Sections` を作り直す)、`Desk.CreateTask`・`Desk.AddComment` で 1 件ずつ、末尾の 1 行、作った gid、`applied`)
- [ ] 4.3 CLI: `chat apply` (`--turn`・`--pick`・`--dry-run`・`--yes`・`--json`、端末での番号と `y/N`、説明の頭 200 文字、作った gid)、`chat show` に案の一覧と全文
- [ ] 4.4 MCP: `get_agent_chat` に `proposals`、新しい道具 `apply_agent_chat_proposals` (`internal/mcpserver/agentchat.go`。`chat`・`turn`・`pick` (1〜10)・`dry_run`、置けない案があれば何も作らない、書き手 `mcp:<名前>`、二度作らない、説明文。design-proposals.md 4 章)、`allow.go` の `writeTools` に足す
- [ ] 4.4a app: `applied` の予約 (`BEGIN IMMEDIATE` で確かめて足し、作ったら gid、失敗したら外す。10 分以内の空の予約は断り、古いものは末尾の 1 行で照合して埋めるか外す。TUI・CLI・MCP 共通)
- [ ] 4.4b CLI: `hook allow-local-only` に `apply_agent_chat_proposals` の `dry_run: true` だけを許す
- [ ] 4.5 文書: docs/agents.md・docs/cli.md・docs/mcp.md・docs/local.md (英語版も)
- [ ] 4.6 テスト (design-proposals.md 5 章)

## 5. TUI の会話の画面と一覧

- [ ] 5.1 `internal/tui/write.go`・`ask.go`: 入力欄の範囲 (`tab`)、サイドバーのプロジェクトから開く、`keymap.go` の `ask_agent` に `ctxSidebar`
- [ ] 5.2 `internal/tui/ask.go`: 会話の画面 (回の畳み・`[`/`]`・`a`・`n`・`d` の相手は開いた回、30 回)、回を保存、足のキー
- [ ] 5.3 新しい `internal/tui/chatlist.go`: 会話の一覧 (`l`・メニューの `,`、この相手/全部、`x` の確認)
- [ ] 5.4 文書: docs/tui.md の「エージェントに聞く」(英語版も)
- [ ] 5.5 テスト (design-tui.md 5 章の段 5 の分)

## 6. TUI の案を選ぶ画面

- [ ] 6.1 新しい `internal/tui/proposals.go`: 案の一覧 (何も選ばずに開く、`✗`、`済`、カーソルの行の本文と `v` で全文、`e`、確認、作った gid を出す)
- [ ] 6.2 `internal/tui/ask.go`: `p` と「案 N 件」の行
- [ ] 6.3 文書: docs/tui.md・docs/local.md (英語版も)
- [ ] 6.4 テスト (design-tui.md 5 章の段 6 の分)

# タスク

設計のレビューと、利用者の確認の後に実装する。段ごとに PR を分ける (design.md 1 章)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。

## 1. 設定・まとめた文章・コマンドでの受け渡し・CLI・MCP

- [ ] 1.1 settings: `internal/settings/settings.go` に `AgentConfig` (`Command []string`、`ExchangeDir string`、`Timeout string`) と `Config.Agent` (`toml:"agent"`)、`AgentConfig.TimeoutDuration()`・`ExpandedExchangeDir()`
- [ ] 1.2 config: `internal/config/config.go` の `validate` に `[agent]` の検査 (両方ある・空・NUL・`timeout` の範囲・sbx の `-i` なしと `-t` あり)。`Load` で `command` があるとき設定ファイルの持ち主と `g+w`/`o+w` を見て、だめなら `Command` を空にして理由を残す (`Config.AgentRefused string`、unix だけ)
- [ ] 1.3 app: 新しい `internal/app/ask.go` に `AskInput`・`Query.AskText` (design.md 3 章。`ReadTask` で読み、GitHub の Item を断り、印の乱数、200 KiB で古いコメントから省く)。質問を整える `askQuestion` (2,000 文字、制御文字)
- [ ] 1.4 agentask: 新しい `internal/agentask` (`agentask.go`: `Asker`・`Answer`・答えを整える `clean` (UTF-8・termsafe・64 KiB)、`command_unix.go`: `NewCommand`・`env` (トークンの名前を外す)・`Setsid`・止め方・後始末・標準エラーの最後 4 KiB・125/127 の説明、`command_other.go`: 「この OS では使えません」)
- [ ] 1.5 archtest: `internal/archtest/rules_test.go` の `entryAdapters` に `internal/agentask`、`internal/agentask` が os/exec を使ってよい一覧 (`checker_test.go` の browser と同じ所) に足す
- [ ] 1.6 wire: 設定から `Asker` を作る関数 `wire.Asker(cfg) (agentask.Asker, error)` (段 2 で共有フォルダを足す)
- [ ] 1.7 CLI: 新しい `internal/cli/ask.go` に `task ask` (`--prompt-only`、標準入力の質問、Ctrl-C で止める、知らせは標準エラー)。`task` のコマンドに登録。詳しいところは `task show` と同じ取り方で先に取る
- [ ] 1.8 MCP: `internal/mcpserver/agent.go` の `addAgentTools` にプロンプト `ask_task` (`task`・`question`、`AskText` の文章を返す。Markdown は `editableMarkdown`)
- [ ] 1.9 テスト (design.md 10 章の段 1)

## 2. 共有フォルダでの受け渡し

- [ ] 2.1 privfile: `internal/privfile/dir.go` に `Dir.Create(name, b)` (名前がなければ一時ファイルから付け替え、あれば断る)、`Dir.ReadFile(name, max)` (`Root` の中、ふつうのファイルだけ、`max+1` まで)、`Dir.Lstat(name)`、`Dir.Remove(name)`、`Dir.Sweep(match func(string) bool, before time.Time)`。`ValidName` は今のまま (`out` 用)。名前の検査は呼び手 (agentask) が持つ
- [ ] 2.2 agentask: 新しい `internal/agentask/folder.go` に `NewFolder` (design.md 5 章: `id`、名前の決まり、100 個の上限、掃除、500 ミリ秒の見張り、2 回続けて同じ大きさと更新時刻、時間切れ・止めたときに質問を消す、読んだら両方を消す)
- [ ] 2.3 wire: `wire.Asker` で `exchange_dir` のときに `privfile.OpenDir(dir, xdg.OwnDirs())` を質問のたびに通して `NewFolder`
- [ ] 2.4 テスト (design.md 10 章の段 2。受け手は goroutine で答えのファイルを置く)

## 3. TUI と文書

- [ ] 3.1 keymap: `internal/tui/keymap.go` に `ask_agent` (メニューの `k`、`ctxTask`、`needTask`、GitHub の Item では `ready` で隠す)
- [ ] 3.2 入力欄: `internal/tui/write.go` の `openPrompt` に新しい `promptKind` (`promptAsk`)、`handlePromptKey` の Enter で `startAsk`
- [ ] 3.3 新しい `internal/tui/ask.go`: `startAsk` (`AskText` を作り、`Asker.Ask` を `tea.Cmd` で動かす、`context` を持つ)、待つ画面と答えの画面の overlay (`overlay.go` の `openOverlay`)、`askDone` のメッセージ、Esc で止める・閉じる、TUI の終わりで止める、`d` で `Desk.AddComment` (書き手 `tui`、切れた答えは確かめる)、`a` でもう一度聞く
- [ ] 3.4 描画: 答えの画面を `internal/tui/view.go` の overlay の描画に足す (`m.markdown`、見出しにコマンドの名前と時間、末尾の注意の 1 行)
- [ ] 3.5 文書: docs/agents.md (設定の例、ホストの例の引数の意味と限界、sbx の `-i`、共有フォルダと受け手のスクリプト、持ち主の前提)、docs/tui.md、docs/cli.md (`task ask`)、docs/mcp.md (`ask_task`)
- [ ] 3.6 テスト (design.md 10 章の段 3)

# タスク

設計のレビューと、利用者の確認の後に実装する。1 段階 (1 人の担当) で済む大きさ。変えたパッケージ (`internal/cli`・`internal/agentask`・`internal/domain/approval`・`internal/mcpserver` の文の照合) の `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. フラグと環境変数 (#250)

- [ ] 1.1 cli (`internal/cli/root.go`): `app.requireApproval`・`app.envRequireApproval`。`root.PersistentFlags().BoolVar(&a.requireApproval, "require-approval", false, …)` (design.md 2.2 の説明文)。`PersistentPreRunE` の `cmd.SetErr(termsafe.Writer…)` の後・`a.startAudit(cmd)` の前に `a.decideRequireApproval(cmd)`: TUI (`commandWords == ""`) と `web`・`web open` はフラグが付いていれば断り (2.3)、環境変数は読まない。環境変数は全コマンドで読み (TUI と web では書き込みに使わず `task ask` の子に渡すだけ)、誤った値なら標準エラーに 1 行 (40 文字で切る)
- [ ] 1.2 cli (`internal/cli/audit.go`): `approvalRequired()` に 2 つを足す (design.md 2.1)。純粋の `requireApprovalEnv(getenv func(string) string) (on, bad bool, raw string)`
- [ ] 1.3 cli (`internal/cli/mcp.go`): ローカルの `require-approval` を消し、Server の組み立てを `(*app).mcpServer(…)` に切り出して `RequireApproval: a.requireApproval || a.envRequireApproval`。Long の承認の段落に環境変数を足す
- [ ] 1.4 cli (`internal/cli/api.go`): `apiWriteAllowed(method string, forced bool, load …)`。forced なら設定を読む前に GET 以外を `usecase.ErrApprovalDirect`。`runAPI` から渡す
- [ ] 1.5 cli (`internal/cli/tui.go` の `runTUI` の呼び出し元・`internal/cli/web.go`): 2.3 の断り。文言 `tRequireApprovalHuman` (`--require-approval は CLI と MCP の書き込みに効きます。TUI は利用者の入口なので付けられません` / web 版)
- [ ] 1.6 approval (`internal/domain/approval/errors.go`): `tDirect`・`tRequired` の文から `[write] approval = "required"` を外す (design.md 4 章、決めること 5)。`grep -rn 'approval = \\"required\\"' internal` で文を照合しているテストを直す
- [ ] 1.7 task ask (design.md 2.4): `agentask.NewCommand(argv, timeout, requireApproval)` (`command_unix.go`・`command_other.go`) で、`cmd.Env = env(os.Environ(), dir)` の後に `ASAGAO_REQUIRE_APPROVAL=1`。`wire.Asker(cfg, requireApproval)` (`internal/wire/agent.go`)、`Wiring.Asker` の型 (`internal/cli/root.go`) と `cmd/asagao` の組み立て。`internal/cli/ask.go` は `a.requireApproval || a.envRequireApproval`、`tuiAgent` (`internal/cli/tui.go`) は `a.envRequireApproval`。`NewFolder` は変えない
- [ ] 1.7b testguard (`internal/testguard/testguard.go`): `TestMain` で `ASAGAO_REQUIRE_APPROVAL` を消す
- [ ] 1.8 説明と文書 (日本語と英語を同じコミットで): `internal/cli/agentguide.go` と docs/agents.md の写し、docs/cli.md・docs/agents.md・docs/setup.md・docs/mcp.md・docs/tui.md・docs/local.md、`internal/cli/approval_read.go` の Long (design.md 7 章)。`internal/cli/docs_test.go` が通ること
- [ ] 1.9 テスト (design.md 9 章)。CLI は `internal/cli` の承認のテスト (`approval_attack_test.go` の近く) に並べ、偽 Asana は `fakeasana`、store は `storefile`。`agentask` は `env` の単体テスト

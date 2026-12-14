# タスク

設計のレビューと、利用者の確認の後に実装する。1 段階 (1 人の担当) で済む大きさ。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く (設定の誤りの文は今の `config.validate` と同じ英語だけ)。

## 1. 末尾の 1 行 (#248)

- [ ] 1.1 settings (`internal/settings/settings.go`): `WriteConfig.AgentCommentFooter` (`toml:"agent_comment_footer"`)、`WriteConfig.AgentFooter()` (前後の U+0020・U+3000 を除く)、`CheckAgentFooter(s string) error` (design.md 1 章の表・200 文字)。config (`internal/config/config.go` の `validate`): `CheckAgentFooter` を呼ぶ
- [ ] 1.2 wire (`internal/wire/wire.go`): `reloadAgentFooter() (string, error)` (`config.Load` → `c.Write.AgentFooter()`)。`app.Ports.AgentFooter` に渡す
- [ ] 1.3 app (`internal/app/usecases.go`): `Ports.AgentFooter`、`UseCases.Desk` が `Desk.AgentFooter` に、`UseCases.Comments` が `Comments.footer` に渡す (`desk.go` の `Desk` に `AgentFooter func() (string, error)`)
- [ ] 1.4 app: 新しいファイル `internal/app/comment_footer.go` に `appendFooter(html, plain, line string) (string, string, error)` と、読めないときの断り (`ErrFooterUnread`、`worded`、`refusal.go` の理由に足すかを確かめる)。`desk_thread_send.go` の `SendComment` の署名を足すところをこれに置き換える
- [ ] 1.5 app (`internal/app/comments.go`・`comments_confirm.go`): `Comments.footer`・`Comments.agentFooter`。`asanaComments.add`・`asanaComments.edit` と `Comments.Plan` (変換の直後、手元のものは除く) で付ける。`desk.CheckComment` を付けた長さで数える
- [ ] 1.6 app (`internal/app/desk_thread_send.go`): `commentPreview` の `Signature` の決め方 (design.md 3.2)、`commentConfirm` に `Signature` と版 `asagao-send-comment/2`、`SendComment` の `Check` も同じ部品で
- [ ] 1.7 説明: MCP の `add_comment`・`update_comment`・`send_comment_to_asana` の説明 (`internal/mcpserver/register*.go` か `text*.go` の該当の文)、`internal/cli/agentguide.go`、`internal/cli/desk_thread.go` の `local send` の help
- [ ] 1.8 文書 (日本語と英語を同じコミットで): docs/setup.md・docs/agents.md・docs/mcp.md・docs/cli.md・docs/local.md (design.md 7 章)。`internal/cli/docs_test.go` が通ること
- [ ] 1.9 テスト (design.md 8 章)。MCP は `internal/mcpserver` の `fakeasana` を使う既存のコメントのテスト、CLI は `internal/cli` のコメントの確認札のテスト、会話の発言は `internal/app` の `desk_thread_send` のテストに並べる

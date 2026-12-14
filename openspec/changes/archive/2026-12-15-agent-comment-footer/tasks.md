# タスク

設計のレビューと、利用者の確認の後に実装する。1 段階 (1 人の担当) で済む大きさ。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く (設定の誤りの文は今の `config.validate` と同じ英語だけ)。

## 1. 末尾の 1 行 (#248)

- [x] 1.1 settings (`internal/settings/settings.go`): `WriteConfig.AgentCommentFooter` (`toml:"agent_comment_footer"`)、`WriteConfig.AgentFooter()` (前後の U+0020・U+3000 を除く)、`CheckAgentFooter(s string) error` (design.md 1 章の表・200 文字・`{by}` は 1 回まで)、`CleanAgentFooter(s string) string` (差し込んだ後の全文から通らない文字を除き 200 文字に切る)。desk (`internal/domain/desk/desk.go`): `SignatureName(by)` を `AsanaSignature` から切り出す。config (`internal/config/config.go` の `validate`): `CheckAgentFooter` を呼ぶ
- [x] 1.2 wire (`internal/wire/wire.go`): `reloadAgentFooter() (string, error)` (`config.Load` → `c.Write.AgentFooter()`)。`app.Ports.AgentFooter` に渡す
- [x] 1.3 app (`internal/app/usecases.go`): `Ports.AgentFooter`、`UseCases.Desk` が `Desk.AgentFooter` に、`UseCases.Comments` が `Comments.footer` に渡す (`desk.go` の `Desk` に `AgentFooter func() (string, error)`)
- [x] 1.4 app: 新しいファイル `internal/app/comment_footer.go` に `footedComment(text RichText, md, line string) (html, plain string, err error)` (design.md 3 章の手順 1〜4: 飾りのある既存の 1 行を除く・変換・空を断る・付ける) と、読めないときの断り (`ErrFooterUnread`、`worded`、`refusal.go` の理由に足すかを確かめる)
- [x] 1.5 app (`internal/app/comments.go`・`comments_confirm.go`): `Comments.footer`・`Comments.agentFooter`。`asanaComments.add`・`asanaComments.edit` と `Comments.Plan` の `c.Text.Comment(op.MD)` を `footedComment` に置き換える (手元のものは今のまま)。`Plan` の空の検査を手順 3 に寄せる。`Plan` の `desk.CheckComment` は 1 行を付けるときだけ付けた長さで数える (札なしの道に長さの検査は足さない)
- [x] 1.6 app (`internal/app/desk_thread_send.go`): `commentPreview` の `Signature` の決め方 (design.md 3.2)、`SendComment` の送る本文 (設定の 1 行なら `footedComment`、それ以外は今の署名の足し方)、`commentConfirm` に `Signature` と版 `asagao-send-comment/2`、`SendComment` の `Check` も同じ部品で
- [x] 1.6b include_comments (design.md 3.3): `readmodel.DeskSend.Comment` を `func(md, by string) (html, plain string, err error)` にし、store (`internal/store/desk_send.go`) が発言の `created_by` を渡してエラーで戻す。app (`internal/app/desk_send.go` の 2 か所) でエージェントの発言に `footedComment`
- [x] 1.7 説明: MCP の `add_comment`・`update_comment` の説明 (`internal/mcpserver/register.go` の `commentNote` の近く)、`send_comment_to_asana` の説明 (`internal/mcpserver/desk_thread.go` の `addThreadWriteTools`) と返事の `tNoteCommentSent` (`internal/mcpserver/text_notes.go`)、`internal/cli/agentguide.go`、`internal/cli/desk_thread.go` の `local send` の help
- [x] 1.8 文書 (日本語と英語を同じコミットで): docs/setup.md・docs/agents.md・docs/mcp.md・docs/cli.md・docs/local.md (design.md 7 章)。`internal/cli/docs_test.go` が通ること
- [x] 1.9 テスト (design.md 8 章)。MCP は `internal/mcpserver` の `fakeasana` を使う既存のコメントのテスト、CLI は `internal/cli` のコメントの確認札のテスト、会話の発言は `internal/app` の `desk_thread_send` のテストに並べる

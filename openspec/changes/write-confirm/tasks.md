# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 追記の区切り (#187)

- [ ] 1.1 試験用のワークスペース (`~/asagao-test/asagao`) で、テキストのカスタムフィールドに `\n` を含む値を PUT して、読み直して残るかを確かめる。残らなければ止めて、リーダーに知らせる (design.md 3.4)
- [ ] 1.2 domain/outbox (`append.go`): 区切りを取る `AppendTextSep`・`AppendAllSeps`、空白と改行の両方を境目にする `HasAppended`。payload `SetCustomField.AppendSeps` (`omitempty`、無ければ空白)
- [ ] 1.3 store (`customfields.go`・`desk_fields.go`): `FieldWrite.Separator` を積む・畳み込む。sync (`push_fields.go`): 組ごとの区切りで足し直す
- [ ] 1.4 app (`fieldchange.go`): `FieldValue.Separator`、`ResolveAppends` が区切りを受ける、札の部品 (改行のときだけ足す)
- [ ] 1.5 MCP `update_task` の `append_separator` (検査・`fieldsOnly`・`dry_run` の `separator`)。CLI `task field --separator`。TUI 追記の欄の `tab`、`format.FieldValueShown` の ` ⏎ `
- [ ] 1.6 テスト (design.md 8 章の outbox・sync・各入り口)

## 2. コメントの dry_run と confirm (#191)

- [ ] 2.1 app (`fieldchange.go`): `confirmHash(version, parts...)` を分け、項目の札は値を変えない (今のテストで確かめる)
- [ ] 2.2 app (`comments.go`): `CommentOp`・`CommentPlan`・`Comments.Plan`・`Comments.Write`。リンクの一覧 (`html_text` の `<a href>`)、通知の一言
- [ ] 2.3 store (`comment_edits.go`): `EditCommentLocal`・`DeleteCommentLocal` に `Expect` (トランザクションの中で今の `html_text` と比べる)。手元の会話 (`deskComments`) にも同じ比べ方
- [ ] 2.4 MCP (`comments.go`・`io.go`・`register.go`): 3 つの道具の `dry_run`・`confirm`、`DeleteCommentInput`、`comment_dry_run` の返事、説明
- [ ] 2.5 CLI (`write.go`): `comment add/edit/delete` の `--dry-run` の中身と札 (文字・`--json`)、`--confirm`
- [ ] 2.6 テスト (design.md 8 章の app・MCP・CLI・攻撃)

## 3. 札を必須にする (#189)

- [ ] 3.1 settings: `[write] require_confirm`。app: `UseCases.RequireConfirm`、`ErrConfirmRequired` (`worded`)、`WriteFields`・`Comments.Write` で札なしを断る (手元だけと GitHub の Item は対象外)
- [ ] 3.2 MCP: `asagao mcp --require-confirm`、`update_task` で項目とほかの引数が一緒なら全部断る、instructions と説明の組み替え
- [ ] 3.3 CLI: 設定を読んで `task field`・`comment add/edit/delete` で断る (`cli`・`cli:agent` とも)。`agent-guide`
- [ ] 3.4 テスト (design.md 8 章の必須の部分)

## 4. 文書

- [ ] 4.1 docs/mcp.md・docs/cli.md・docs/tui.md・docs/agents.md・docs/setup.md と、それぞれの docs/en/ の版。必須の対象の一覧と「対象外」、札は承認の証ではないこと

# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える。どの段も `--tool-prefix` を付けなければ今のテストがそのまま通り、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。段 1〜3 は同じリリースに入れる (段 1 だけでは案内の文が中の名前のまま)。

## 1. フラグと名前の付け外し

- [ ] 1.1 `internal/mcpserver/toolnames.go` (新): `ToolPrefix`・`ParseToolPrefix` (design.md 1 章の形と「別の道具になる値」)・`Public`・`Internal`・`toolNameList`・`promptNameList`。誤りの文は `internal/mcpserver/text_errors.go` に組で足す (`tErrToolPrefixForm`・`tErrToolPrefixCollides`)
- [ ] 1.2 `internal/mcpserver/server.go`: `Server.ToolPrefix`。`internal/mcpserver/register.go` の `New`: `srv.AddReceivingMiddleware(s.publicNames, s.receive)`、instructions を組んだ後に 3 章の `Text` を通す場所を空けておく (段 2 で中身)
- [ ] 1.3 `internal/mcpserver/toolnames.go`: `(s *Server) publicNames(next mcp.MethodHandler) mcp.MethodHandler` (design.md 2 章の表。`tools/list`・`prompts/list` は浅いコピー、`tools/call`・`prompts/get` は名前を戻し、戻らなければ来た名前で `unknown tool`/`unknown prompt`)。`s.registered` を引けるよう、prompt の名前も `addAgentTools` (`internal/mcpserver/agent.go`) で覚える
- [ ] 1.4 `internal/cli/mcp.go` の `mcpCmd`: `--tool-prefix` (store を開く前に `ParseToolPrefix`、誤りは今の起動の誤りと同じ扱い)、付けたときの標準エラーの 1 行 (design.md 1 章)、`mcpOptions.toolPrefix` と `mcpServer` で `Server.ToolPrefix` に渡す。`--allow-write` に見える名前を書いたときの 1 文 (`internal/mcpserver/allow.go` の `ParseAllowWrite` の「書き込みの道具ではありません」の所。`ParseAllowWrite` に P を渡す)
- [ ] 1.5 テスト (`internal/mcpserver/toolnames_test.go`、`internal/cli/mcp_test.go`): 受け入れ条件 (P 無しで `tools/list`・呼び出しが今と同じ / `asagao_` で全部の道具と prompt が付いて出て、その名前で呼べ、付けない名前は `unknown tool` / `--allow-write add_comment` と一緒で `asagao_add_comment` だけが書き込みとして出る / 空白・大文字・17 文字・`-` を起動のときに断る)。design.md 3.4 の 1 (名前の一覧) と 6 (付けないとき)。`ParseToolPrefix` の「別の道具になる値」は、一覧を差し替えられる内側の関数で当たる場合を作って確かめる。`tools/list` を 2 回呼んでも名前が二重に付かない (登録を書き換えていない) こと

## 2. 案内の文の置き換え

- [ ] 2.1 `internal/mcpserver/toolnames.go`: `ToolPrefix.Text` (design.md 3.1。長い名前から、前後の文字、替えないもの)
- [ ] 2.2 `internal/mcpserver/toolnames.go` の `publicNames`: `tools/list` の `Description`・`InputSchema` の `description`、`prompts/list` の説明、`tools/call` の `IsError` の `TextContent`、JSON-RPC の誤りの `Message`
- [ ] 2.3 `internal/mcpserver/register.go` の `New`: instructions を `Text` に通す。`internal/mcpserver/agent.go` の `prompt`: `build` の返した文を通す。`askTaskPrompt`: 決まった文だけ (囲みの中は通さない)
- [ ] 2.4 `internal/mcpserver/schema.go` の `addTool`: `cleanNote` の隣で `publicGuide(s.ToolPrefix, &out)` (design.md 3.3 の欄だけを reflect で歩く)、`Out` の型を `s.outTypes` に覚える
- [ ] 2.5 `internal/i18n/i18n.go`: `Each(func(Text))` (登録した組を順に。`Text` の日本語・英語の文を読む口 (`In`) で足りる)
- [ ] 2.6 テスト (`internal/mcpserver/toolnames_text_test.go`): design.md 3.4 の 2〜5。`Text` の単体 (日本語の隣・`asagao sync`・`--allow-write "update_task:…"`・`sync` と `sync_status`・P = `get_` で二重に付かない・`async` に当たらない)

## 3. フックと文書

- [ ] 3.1 `internal/app/hook.go` の `AllowLocalOnlyCall` に `prefix` を足す (design.md 4.2)。`internal/mcpserver/desk.go` の `AllowLocalOnlyCall(server, prefix, toolName, input)`、`internal/mcpserver/audit.go` の `refused` は `""`
- [ ] 3.2 `internal/cli/hook.go`: `--tool-prefix` (`ParseToolPrefix`、誤りは標準エラーに 1 行と終了コード 1、何も出さない)、`Long` に 1 段落
- [ ] 3.3 `internal/cli/agentguide.go`: MCP の行に 1 文 (design.md 5 章)。ガイドを写している文書・テストがあれば合わせる
- [ ] 3.4 `docs/mcp.md`・`docs/en/mcp.md`: 節「道具名に接頭辞を付ける (`--tool-prefix`)」、冒頭の例に 1 行、フックの節に `--tool-prefix`。`docs/cli.md`・`docs/en/cli.md`: `asagao mcp`・`asagao hook allow-local-only` のフラグ
- [ ] 3.5 テスト: フック (`internal/app/hook_test.go`・`internal/cli/hook_test.go`): design.md 4.3 の表の上 3 行、`--tool-prefix asagao_` で `mcp__asana__asagao_create_task` + `local_only: true` を許す、`mcp__asana__create_task` は許さない、誤った値で何も出さず終了コード 1。`LocalOnlyHookRules` の全部の道具で、P 付きの名前でも P 無しと同じ判断になること
- [ ] 3.6 archive (asagao-coder の手順 6)

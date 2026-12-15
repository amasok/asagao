# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える。どの段も `--tool-prefix` を付けなければ今のテストがそのまま通り、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。段 1〜3 は同じリリースに入れる (段 1 だけでは案内の文が中の名前のまま)。

## 1. フラグと名前の付け外し

- [x] 1.1 `internal/mcpserver/toolnames.go` (新): `ToolPrefix`・`ParseToolPrefix` (design.md 1 章の形と「別の道具になる値」)・`Public`・`Internal`・`toolNameList`・`promptNameList`。誤りの文は `internal/mcpserver/text_errors.go` に組で足す (`tErrToolPrefixForm`・`tErrToolPrefixCollides`)
- [x] 1.2 `internal/mcpserver/server.go`: `Server.ToolPrefix`。`internal/mcpserver/register.go` の `New`: `srv.AddReceivingMiddleware(s.publicNames, s.receive)`、instructions を組んだ後に 3 章の `Text` を通す場所を空けておく (段 2 で中身)
- [x] 1.3 `internal/mcpserver/toolnames.go`: `(s *Server) publicNames(next mcp.MethodHandler) mcp.MethodHandler` (design.md 2 章の表。`tools/list`・`prompts/list` は浅いコピー、`tools/call`・`prompts/get` は名前を戻し、戻らなければ来た名前で `unknown tool`/`unknown prompt`)。`s.registered` を引けるよう、prompt の名前も `addAgentTools` (`internal/mcpserver/agent.go`) で覚える
- [x] 1.4 `internal/cli/mcp.go` の `mcpCmd`: `--tool-prefix` (store を開く前、`--read-only` と `--allow-write` の確かめより先に `ParseToolPrefix`。誤りは今の起動の誤りと同じ扱い)、付けたときの標準エラーの 1 行 (i18n の組、`internal/cli` の文言のファイル。design.md 1 章)、`mcpOptions.toolPrefix` と `mcpServer` で `Server.ToolPrefix` に渡す。`--allow-write` に見える名前を書いたときの 1 文は、`ParseAllowWrite` の誤りを受けた後に `mcp.go` で足す (`ParseAllowWrite` の引数は変えない)
- [x] 1.5 テスト (`internal/mcpserver/toolnames_test.go`、`internal/cli/mcp_test.go`): 受け入れ条件 (P 無しで `tools/list`・呼び出しが今と同じ / `asagao_` で全部の道具と prompt が付いて出て、その名前で呼べ、付けない名前は `unknown tool` / `--allow-write add_comment` と一緒で `asagao_add_comment` だけが書き込みとして出る / 空白・大文字・17 文字・`-` を起動のときに断る)。design.md 3.4 の 1 (名前の一覧) と 7 (付けないとき)。`ParseToolPrefix` の「別の道具になる値」は `un` で確かめる。書き込みの記録が中の名前のまま: `--tool-prefix asagao_ --allow-write create_task` で `asagao_add_comment` を呼ぶと断られ、`refused` の行の `tool` が `add_comment`。`tools/list` を 2 回呼んでも名前が二重に付かない (登録を書き換えていない) こと

## 2. 案内の文の置き換え

- [x] 2.1 `internal/mcpserver/toolnames.go`: `ToolPrefix.Text` (design.md 3.1。`_` を含む名前は語で、含まない名前はバッククォートの中だけ。長い名前から、替えないもの)。道具・prompt を名指しする `sync`・`standup` の決まった文をバッククォートで書き直す (`internal/mcpserver/text_notes.go`・`text_errors.go`・`register.go` の instructions と説明。起動の誤り `tErrAllowSync` は対象外)。instructions を変えたら docs/mcp.md・docs/en/mcp.md の写しも直す
- [x] 2.2 `internal/mcpserver/toolnames.go` の `publicNames`: `tools/list` の `Description`・`InputSchema` の `description` (道具ごとに最初の変換を覚える)、`prompts/list` の説明、`tools/call` の `IsError` の `TextContent`、JSON-RPC の誤りの `Message`、成功の結果の案内の欄 (design.md 3.3。`StructuredContent` の JSON をキーの順を保って書き直し、同じ JSON の `TextContent` を置き換える)。middleware が自分で返す `unknown tool`/`unknown prompt` は通さない
- [x] 2.3 `internal/mcpserver/register.go` の `New`: instructions を `Text` に通す。`internal/mcpserver/agent.go`: `promptCommon`・`writeRule` と `standupPrompt`・`triagePrompt`・`weeklyPrompt` の書式の文字列に通してから値を埋める (`build` に P を渡すか、`Server` のメソッドにする)。`askTaskPrompt` は通さない
- [x] 2.4 `internal/mcpserver/schema.go` の `addTool`: `withAuditNote` に渡す前の `note` を `Text` に通す。`Out` の型を `s.outTypes` に覚える (テスト 3.4-5 のため)
- [x] 2.5 `internal/i18n/i18n.go`: `Each(func(ja string, en ...string))` (登録した組の文を順に。`NewN` の英語は 2 つの形の両方)
- [x] 2.6 テスト (`internal/mcpserver/toolnames_text_test.go`): design.md 3.4 の 2〜7。`Text` の単体 (日本語の隣・`asagao sync`・`--allow-write "update_task:…"`・パスの中・「」の中・裸の `sync` と `standup` は替えずバッククォートの中は替える・`sync` と `sync_status`・P = `get_` で二重に付かない・`async` に当たらない)。`ask_task` の決まった文 (`internal/app/text_ask.go`) に道具名が無いこと

## 3. フックと文書

- [ ] 3.1 `internal/app/hook.go` の `AllowLocalOnlyCall` に `prefix` を足す (design.md 4.2)。`internal/mcpserver/desk.go` の `AllowLocalOnlyCall(server, prefix, toolName, input)`、`internal/mcpserver/audit.go` の `refused` は `""`
- [ ] 3.2 `internal/cli/hook.go`: `--tool-prefix` (`ParseToolPrefix`、誤りは標準エラーに 1 行と終了コード 1、何も出さない)、`Long` に 1 段落
- [ ] 3.3 `internal/cli/agentguide.go`: MCP の行に 1 文 (design.md 5 章)。写しの `docs/agents.md`・`docs/en/agents.md` も直す (`internal/cli/context_test.go` が照合する)
- [ ] 3.4 `docs/mcp.md`・`docs/en/mcp.md`: 節「道具名に接頭辞を付ける (`--tool-prefix`)」(design.md 5 章の中身)、冒頭の例に 1 行、フックの節に `--tool-prefix`。`docs/cli.md`・`docs/en/cli.md`: `asagao mcp`・`asagao hook allow-local-only` のフラグ
- [ ] 3.5 テスト: フック (`internal/app/hook_test.go`・`internal/cli/hook_test.go`): design.md 4.3 の表の上 3 行、`--tool-prefix asagao_` で `mcp__asana__asagao_create_task` + `local_only: true` を許す、`mcp__asana__create_task` は許さない、誤った値で何も出さず終了コード 1。`LocalOnlyHookRules` の全部の道具で、P 付きの名前でも P 無しと同じ判断になること
- [ ] 3.6 archive (asagao-coder の手順 6)

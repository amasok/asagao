# タスク

設計のレビューと利用者の確認の後に実装する。**#313 (local-link) を main に取り込んだ後に始める** (#313 は update_task・send_to_asana の引数と docs/mcp.md を変えるため。組の表は変わらない)。各段は、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。移行は無い。

## 1. 組・選び方・断り (段 1、ブランチ `mcp-tool-groups-1`)

- [x] 1.1 `internal/mcpserver/toolgroups.go` (新): `toolGroups` (design.md 1.1 の表)・`groupOrder`・`retiredTools` (`get_project_brief`)・`ToolSet` と `ParseToolSet(values []string)` (組・道具の名前・`all`、`,` で分ける、空・知らない名前・無くした名前の誤り)・`(*ToolSet).Lists(tool) bool`・`(*ToolSet).AddAllowed(*WriteAllow)` (`--allow-write` の道具を足す) (design.md 2.1・2.2・3.2)。`toolnames.go` の `toolNameList` を `toolGroups` のキーから作る
- [x] 1.2 `internal/mcpserver/server.go`: `Server.Tools *ToolSet` (nil は全部)。`register.go` の `New` の最後に、出していない道具の `srv.RemoveTools` (承認必須なら `approvalHidden` も)。`desk.go` の `receive` で `refusePullOnly` → `refuseApprovalHidden` → `refuseNotAllowed` → `refuseNotListed` の順 (design.md 3.1・3.2・4 章)。`toolnames.go` の `publicNames` で `retiredTools` の名前も内側の名前に変えて通す
- [x] 1.3 `internal/mcpserver/allow.go`: `approvalHidden` (4 個)、`ToolNotListedError` (`readmodel.ErrToolNotListed`、日英の文は design.md 3.1)。`refuseNotListed`・`refuseApprovalHidden` は `auditCall`・`auditDone` を通す (resolve_outbox は `server.go` の今の `s.refused` と同じ)。`readTools` から `get_project_brief` を外す。`internal/audit/record.go` に `ReasonToolNotListed`、`internal/app/refusal.go` の `RefusalCode` に `tool_not_listed`
- [x] 1.4 `internal/mcpserver/brief.go`・`projects.go`: `addBriefTools` (get_project_brief) を消す。get_project の `BriefOutput` に `State`・`Pending`、ブリーフが無いときも `{state: "none"}`。get_project・update_project_brief の説明 (design.md 3.4)
- [x] 1.5 承認の段落 (`approval.go` の `approvalInstructions`) の 1 文を design.md 4 章のとおりに
- [x] 1.6 `internal/settings/settings.go`: `MCPConfig.Tools []string` (`toml:"tools"`)。空の配列と「書いていない」を分ける (`*[]string` か、`toml` の meta で判定)
- [x] 1.7 `internal/cli/mcp.go`: `--tools` (`StringArrayVar`)。フラグがあればフラグ、無ければ `a.cfg.MCP.Tools`、無ければ `ParseToolSet(["core"])`。確かめの順は `ParseToolPrefix` → `CheckPullOnlyAllow` → `ParseAllowWrite` → `ParseToolSet` (design.md 3.2)。`--tool-prefix` 付きの名前の誤り (`allowWritePrefixed` に並べる)、`AddAllowed` と足したときの標準エラーの 1 行、core 無しの標準エラーの 1 行、`Long` の段落 (design.md 2.4)。`mcpServer` (`mcpOptions`) に渡す
- [x] 1.8 文書: `docs/mcp.md` (「## 道具の組 (`--tools`)」の節、`--allow-write`・`--pull-only`・承認待ちの節に 1 行ずつ、記録の reason.code に `tool_not_listed`、get_project_brief の行を消し get_project の行に `brief.state`・`brief.pending`)・`docs/features.md`・`docs/local.md`・`docs/github.md` (core 以外の道具に組の名前)・`docs/setup.md` (`[mcp] tools`、登録の例)・`docs/agents.md` (登録の例)、英語版 (design.md 5 章)
- [x] 1.9 テスト: design.md 6 章の表。`docs_test.go` に組の表の照合、`TestDocsListEveryTool` を `--tools all` で

## 2. 文を短くする・測る (段 2、ブランチ `mcp-tool-groups-2`)

- [ ] 2.1 `internal/mcpserver/server.go`: `instructions` を `baseInstructions` と `groupInstructions` に分け、`register.go` の `New` で出している組の段落を足す。design-text.md 3 章の表のとおりに縮める
- [ ] 2.2 `internal/mcpserver/register.go`: list_tasks・search_tasks の説明 (filterListsNote・GitHub Projects の文を list_tasks だけに)、search_tasks の `inputSchemaWith` の上書きで list_tasks と同じ引数の説明を短く。`tasks.go` の `ListInput`・`SearchInput`・`UpdateTaskInput`・`CreateTaskInput` の `jsonschema` タグ、`batch.go` の `writeBatchDesc` と `writes` の説明 (design-text.md 4 章)
- [ ] 2.3 `internal/mcpserver/toolsize_test.go` (新): `TestToolListBudget` (design-text.md 5 章)。`instructions_test.go` (新): 安全の鍵と組の段落 (design-text.md 6 章)
- [ ] 2.4 文書: `docs/mcp.md` の「## instructions」を既定の全文と組ごとの段落に、英語版。`TestDocsHaveInstructions` を直す
- [ ] 2.5 リリースノートの文案 (下) を、リーダーに報告で渡す

## リリースノートの文案 (v0.15.0、Changes の先頭)

- **The MCP server lists fewer tools by default (#314)**: only the 27 core tools (reading and writing tasks, comments, the local thread, approvals, pull request links) are listed. The others are in groups (project, local, template, time, tag, view, agent_chat, inbox, attachment, comment_edit, github, outbox, goal) that `asagao mcp --tools core,view` or `[mcp] tools = ["core", "view"]` in config.toml adds. `--tools all` lists every tool, as before. A tool not listed is refused when called, and the answer names its group.
  - A write tool named by `--allow-write` is listed whatever its group, so servers registered with `--allow-write` keep the tools they allow.
  - get_project_brief is merged into get_project (`brief`, with `state`).
  - When writes require approval, resolve_outbox, create_task_from_template, create_project_from_template and duplicate_project are not listed (they were always refused there).
  - The server instructions and the largest tool descriptions are shorter (by default about 4,500 characters of instructions instead of 7,100, and 47,000 characters of tool descriptions and schemas instead of 88,000).

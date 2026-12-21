# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える。3 つの段は同じ PR で出す (段 1 だけでは、参照したタスクが同期の片付けで消える。design.md 7 章)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。

## 1. 移行・store・app・CLI・MCP (design.md 2〜6 章)

- [x] 1.1 `internal/store/schema.go`: 移行 44 (`desk_links`)。取り込むときにリーダーが番号を確かめ直す
- [x] 1.2 `internal/domain/desk`: 上限 (`MaxProjectLinks` 1,000・`MaxLinks` 10,000・`MaxTaskLinks` 20)、活動の種類 (`link_task`・`unlink_task`・`move_link`)
- [x] 1.3 `internal/store/desk_links_asana.go` (新しいファイル。`desk_links.go` は PR の結び付きなので別の名前): `DeskLink` (並べる・セクションを移す。`anchorTask`、上限、断り)・`DeskUnlink`・`DeskLinksOf(project)`・`DeskLinkedProjectsOf(task)`。書き込みは `deskWrite` のトランザクションで、`log` で活動を残す
- [x] 1.4 `internal/readmodel`: `TaskSummary.Linked`・`Link` (`omitempty`)・`Missing`、`LocalProjectRef`
- [x] 1.5 `internal/app/desk_query.go` の `listNoted`: `TaskList.IncludeLinks` (CLI と MCP だけが立てる)、`desk:` のプロジェクト・セクションで `where` の表 (4 章)、参照を `GIDs` で読む、見つからない参照、担当者の既定を当てない
- [x] 1.6 `internal/app`: 並べる・外すのユースケース (名前の解決はローカルのプロジェクトだけ)。`get_task` の `local_projects`
- [x] 1.7 `internal/cli`: `task link`・`task unlink` (`--json`)。`task show` の行
- [x] 1.8 `internal/mcpserver/io.go`: `update_task` の `add_local_projects`・`remove_local_projects` と説明。全部を確かめてから書く順、参照だけなら送らない (design.md 3.2)。`allow.go` の `checkUpdateArgs` で数えない
- [x] 1.9 テスト: design-tests.md の 1〜8・13・18

## 2. ほかの機能との関係 (design.md 7・8 章)

- [x] 2.1 `internal/sync/lazy.go` の `toSync`: `desk_links.asana_projects` のプロジェクトを `TasksWanted` で足す (store のポート経由、50 まで、参照が無くなれば外す)。同期で見たときに `asana_projects` と `desk_anchors` の名前を直す。見つからない参照を 20 件ずつ取り直す。`asagao sync` の最後の行
- [x] 2.2 `internal/store/desk_delete.go`・`desk_restore.go`・`internal/app/desk_keep.go`: 消すときの `links`、戻す (上限を超える分は飛ばす)、セクションを消す断り、消す確認の件数
- [x] 2.3 `internal/app/desk_send.go` の `SendProject`: 確認・`dry_run` の件数。外すのは store の上げた印にする書き込み (`internal/store/desk_send.go`) の中、戻ったときは残す 。決めたこと 1 は (b): 確認で選ぶ「参照も入れる」(CLI `--include-links`・MCP `include_links`・TUI の確認の切り替え) で、参照のタスクを新しいプロジェクトの同じ名前のセクションに入れる (既定は入れない)
- [x] 2.4 `internal/app/views.go`・`internal/config/views.go`: ローカルのプロジェクトのビューの `where` (`local`・`asana`)
- [x] 2.5 `internal/app/ask_project.go`・`text_ask.go`: 材料に参照
- [x] 2.6 `internal/store/desk_restore.go` の `DeskExport`: `links`
- [x] 2.7 `internal/app/hook.go` の `LocalOnlyRule` に `OnlyKeys`、`internal/mcpserver/desk.go` の `LocalOnlyHookRules` に規則 (セキュリティの観点でレビュー)
- [x] 2.8 テスト: design-tests.md の 9〜12・14・15・17

## 3. TUI と文書 (design.md 9・10 章)

- [ ] 3.1 `internal/tui/data.go` の `scopeProject`・`calendar.go` で `IncludeLinks` を立てる。`app.NestedGroups` で参照を `Link.SectionGID` で組み分ける。`internal/tui/marks.go`: `markLink` (`⇢`)。`listitem.go`・`board.go`・`boardcard.go`: 参照の行とカード、見つからない行
- [ ] 3.2 `internal/tui/keymap.go` と `~` のメニュー: 並べる (印を付けたものも)・外す。プロジェクトとセクションの選び窓
- [ ] 3.3 ローカルのプロジェクトの画面の `m`・`H`/`L`・`space Z` を行の種類で振り分ける (参照・開いたサブタスク・混ざった印)。参照の行の `~` に「移す」を出さない
- [ ] 3.4 `internal/tui/view.go`: 詳細の「⌂ ローカル」の行。`f` の置き場所をローカルのプロジェクトでも効かせる
- [ ] 3.5 文書: `docs/local.md`・`docs/cli.md`・`docs/mcp.md`・`docs/tui.md`・`docs/features.md`・`docs/sync.md` と `docs/en/` の同じファイル
- [ ] 3.6 テスト: design-tests.md の 16
- [ ] 3.7 archive (`OPENSPEC_TELEMETRY=0 openspec archive local-link -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

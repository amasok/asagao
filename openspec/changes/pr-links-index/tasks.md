# タスク

設計のレビューと、利用者の確認の後に実装する。1 つの段 (design.md 6 章)。GitHub を使っていないときと今の出力が変わらず、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`。スキーマの移行は無い。

## 1. 結び付けをまとめて読む (design.md 2〜5 章)

- [ ] 1.1 `internal/store/links_pairs.go` (新しいファイル): `linkPairsSQL(where string)` (design.md 4 章の SQL)。`gh_view.go` の `TaskPulls` と `links.go` の `GitHubLinkedTasks` をこれを通す形に替える (結果と並びは変えない)
- [ ] 1.2 `internal/readmodel/github_view.go`: `PullLinkPair`・`PullLinkPull` (design.md 2.1 の JSON の形)。`internal/store/links_pairs.go`: `PullLinkIndex(ctx, repos)` (`pullColumns`・`finishPull` で PR の欄、`viewerLogin` を `Viewer` に、design.md 1 章の順、`repos` は `lower(p.repo) IN (…)`)
- [ ] 1.3 `internal/app/pulls_query.go`: `Query.PullLinkIndex(ctx, repos)` (GitHub を使っていなければ空、`repos` は 100 個まで・`pullreq.ValidRepo` (新しく足す) で形の検査、小文字・重ねを除く、i18n の組のエラー)。`PullLinkStore` などの読みのポートに `PullLinkIndex` を足す
- [ ] 1.4 `internal/cli/pr_links.go` (新しいファイル)・`pr.go` の `AddCommand`: `pr links [--repo]... [--json]` (design.md 2 章。表は 2.2、無いときの文、`--repo` の誤りは終了コード 1)
- [ ] 1.5 `internal/mcpserver/pull_links.go` (新しいファイル)・`register.go` (読み取りのツールの所、`ReadOnly` でも登録)・`server.go` の説明: `list_pull_request_links` (design.md 3 章。`repos`・`out` (`out.go` の `checkOut`・`writeOut`)、512KB で切って `truncated`・`total`・`note`、説明に `pullTextCaution`)
- [ ] 1.6 文書 (design.md 5 章): `docs/cli.md`・`docs/mcp.md`・`docs/github.md`・`docs/agents.md` と `docs/en/` の同じもの
- [ ] 1.7 テスト: design.md 7 章の 0〜6 (2 の一致は store のテストで、すべてのタスクとすべての PR について比べる)

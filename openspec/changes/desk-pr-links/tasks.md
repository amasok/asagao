# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える。段 1・2 は同じリリースに入れる。どの段も、GitHub を使っていないときと Asana のタスクの振る舞いが変わらず、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`、偽 GitHub は `fakegithub`。スキーマの移行は無い。

## 1. 手で結ぶ・外すと、上げたときの移し (design.md 2 章・5 章)

- [ ] 1.1 `internal/store/links.go`: `SetPullLink`・`PullLinked` の `dst_place` をタスクの gid から決める (`asana`・`desk`)。手元なら、トランザクションの中で手元のタスクがあり、上げている途中でも送り終えてもいないことを確かめ、違えば `readmodel.DeskSentError` (上げた先付き) か `readmodel.ErrNotFound`。上限の数え方も同じ置き場所で (design.md 2.1・2.3)
- [ ] 1.2 `internal/store/gh_view.go`: `TaskPulls`・`PullsRemovedByAI` を `dst_place IN ('asana','desk')` に。`links.go` の `GitHubLinkedTasks` は、手元の行を手元にあって送り終えていないものだけにする (design.md 2.3・5.3)
- [ ] 1.3 `internal/store/links_send.go`: `repointSendTx` で、`src` が手元のタスクで行き先が Asana なら、`ref` の行を上げた先へ移す。重なりは design.md 5.2 (text は Asana の側、manual は `tui` の側、ほかは新しいほう)。GitHub が行き先なら何もしない
- [ ] 1.4 `internal/app/pulllink_manual.go`: `ManualLinks.task` が手元のタスクを受ける (design.md 2.1 の表。上げた後・途中は手元の書き込みと同じ確かめを使う)。`text_github.go` の `tLinkTask` の文を変える (英語も)。`SetPullLink` の `DeskSentError` をそのまま返す
- [ ] 1.5 `internal/app/desk_github.go`: GitHub に送る下見に、結び付いた PR の件数 (`pull_requests_not_carried`、0 なら無し) と文 (design.md 5.3)。TUI の確認・CLI の `--dry-run`・MCP の `dry_run` に出す。件数は store の新しい関数 (`links.go`) で数える (出ているものだけ)
- [ ] 1.6 `internal/mcpserver/pulls.go`・`internal/cli/pr.go`: 説明の文・ヘルプに `desk:…`
- [ ] 1.7 テスト: design.md 8 章の 1〜8 (3 は store の偽で間に上げ終えを入れる)。Asana のタスクの今のテスト (`links_test.go`・`pulllink_manual_test.go`・`pr_test.go`・MCP の結ぶテスト) がそのまま通ること

## 2. 見る (design.md 4 章) と文書の手で結ぶ分

- [ ] 2.1 `internal/tui/model.go`: 手元のタスクの詳細でも `PullsOfTask` を読む。`pulls.go`・`detailnav.go`: 手元の詳細に「プルリクエスト」の節・「＋ PR を結び付ける」・「AI が外した結び付け」。上げている途中は「＋ PR を結び付ける」を出さない
- [ ] 2.2 `internal/tui/pulls.go`: `pullBadges` が手元の行の gid も集める (手元のプロジェクトの一覧・混ざった一覧)
- [ ] 2.3 `internal/cli/task.go`: `task show desk:…` に「プルリクエスト:」と `--json` の `pull_requests` (`pr_field_mismatch` は出さない)。`pr_show.go`: `taskGIDRe` に `desk:` の形
- [ ] 2.4 `internal/mcpserver/tasks.go`: `getDeskTask` で `pull_requests`。`pull_reviews.go`: `taskGIDRe` に `desk:` の形
- [ ] 2.5 文書 (design.md 6 章。`docs/github.md` の手で結ぶの表、`docs/local.md`、`docs/tui.md`、`docs/mcp.md`、`docs/cli.md`、それぞれ英語版も)
- [ ] 2.6 テスト: design.md 8 章の 11・12。CLI の `task show desk:… --json`、MCP の `get_task` (手元)・`get_pull_request_reviews` (`task` に手元)

## 3. 本文・ブランチ名から自動で結ぶ (design.md 3 章)

- [ ] 3.1 `internal/domain/commitref/commitref.go`・`pull.go`: `Ref.DeskID`、`ParseText` の `desk:<16 桁>`、`ParseBranch` の `desk` の次の 16 桁の部分。`refKey` に手元の形。`Parse` (コミット) は変えない
- [ ] 3.2 `internal/store/links.go` (か `gh_pulls.go`): `DeskRefTargets(ctx, ids)` (design.md 3.2 の表)。`replaceRefsTx` を `(dst_place, dst_id)` の組で比べ、トランザクションの中で手元の id を `sent` の行に通して読み直す (design.md 3.3)
- [ ] 3.3 `internal/app/pulllinks.go`: `Resolve` が手元の参照を `DeskRefTargets` で解決する。`PullLinkStore` に足す。上げた先がキャッシュに無いときだけ `unresolved`
- [ ] 3.4 `internal/readmodel/github.go`: refs の JSON に `DeskID` (古い行は無いまま読める)
- [ ] 3.5 文書: `docs/github.md` の書き方の表と「結ぶのは」の行 (英語版も)
- [ ] 3.6 テスト: design.md 8 章の 9・10。commitref の境目 (17 桁・前が英数字・大文字の 16 進数・`desk-` の前に何も無いブランチ)、外の人の PR でも結んで印が付く

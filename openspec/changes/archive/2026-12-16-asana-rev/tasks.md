# タスク

設計のレビューと利用者の確認の後に実装する。1 段 (ブランチ `asana-rev`)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。

## 1. Asana の版数

- [x] 1.1 `internal/store/desk_asana_rev.go` (desk のテーブルを名指しできるのは `desk*.go` だけ: archtest): プロセスのトークン、`bumpAsanaRev(ctx, tx)`、`Revs(ctx)` (`rev`・`asana_rev`・`asana_rev_by` を 1 文で) (design.md 3 章)
- [x] 1.2 `internal/store/outbox.go`・`reset.go`: `saveOp` (`audit.IsInternal` を除く)・`discardOpTx`・`ResolveKeepLocal`・`RetryOp`・`Reset`・`ResetUpTo` のトランザクションで上げる (design.md 2 章)
- [x] 1.3 `internal/sync/sync.go`・`push.go`・`lazy.go`・`projects.go`・`templates.go`: `Puller.run`・`Pusher.Push` の錠のあとの `defer` (`context.WithoutCancel`)、`FetchCompleted`・`OpenProject`・`Projects`・`Templates` の直に書く入口 (design.md 2 章)
- [x] 1.4 `internal/app/desk_read.go`・`desk_query.go`: `Query.Revs` (ローカルが無くても Asana の分を返す)、自分の分かどうかの判定 (design.md 3・4 章)
- [x] 1.5 `internal/tui/desk.go`・`model.go`: `readRevs`・`reloadAsana`、両方が変わったときにまとめる、起動の最初の読みで 1 回読み直す、`onSyncDone` で失敗した同期 (busy 以外) も手元を読み直す (design.md 3・4 章)
- [x] 1.6 文書: `docs/tui.md`・`docs/en/tui.md` (同じ store に TUI を 2 つ)、`docs/design/glossary.md` (Asana の版数)
- [x] 1.7 テスト (design.md 6 章)

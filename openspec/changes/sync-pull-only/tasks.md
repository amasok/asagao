# タスク

設計のレビューと利用者の確認の後に実装する。2 つの段に分け、1 段 = 1 ブランチ (`sync-pull-only-1`・`sync-pull-only-2`)、段ごとに担当を替える。どの段も変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. `sync` の `pull_only`・CLI の `--pull-only`・GitHub の穴

- [x] 1.1 `internal/app/remote.go`: `Sync` で `r.restricted()` なら Asana につなぐ前に `o.PullOnly = true`。`Pusher(ctx, gid.PlaceGitHub)` は `r.restricted()` なら `ErrPullOnly` (design.md 1.2・3.1)
- [x] 1.2 `internal/ghsync/ghsync.go`・`push.go`: `sync` で `o.PullOnly` なら `pushInSync` を前後とも呼ばず、`res.Push.Remaining` に未送信の GitHub の行の数。`internal/store` に Asana の `AsanaOutboxCounts` と同じ数え方 (`pending`・`sending`、承認待ちを除く) の GitHub の数の関数 (design.md 1.1・1.2)
- [x] 1.2b 「ほかの asagao が同期中」の文: `cli/sync.go`、`tNoteSyncBusy`・`tNotePushBusy` (design.md 1.2)
- [x] 1.3 `internal/mcpserver/io.go`・`server.go`・`register.go`: `SyncInput.PullOnly`、`s.sync` で渡す、`syncDesc` の文、残りの数の `note` (`tNoteSyncPullOnly`。`--read-only` でも) (design.md 1・1.1)
- [x] 1.4 `internal/cli/sync.go`: `--pull-only`、残りの 1 行 (design.md 2 章)
- [x] 1.5 `internal/mcpserver/text_errors.go`: `tErrAllowSync` の文 (design.md 4 章)
- [x] 1.6 文書: `docs/mcp.md`・`docs/cli.md`・`docs/github.md` と `docs/en/` の同じもの (design.md 4 章の段 1 の分)。`asagao sync` の help
- [x] 1.7 テスト: `sync` の `pull_only: true` で Asana の偽サーバーに書き込みが来ず、outbox が残り、`push.remaining` と `note` が出る。`pull_only` なしは今どおり送る。`--read-only` と `pull_only` で GitHub の偽サーバーに書き込み (mutation) が来ず、GitHub の outbox が残り `providers[].push.remaining` に出る。`RestrictToPull` した `app.Remote` の `Sync` を直に呼び (MCP の `sync` は Asana につながらないと手前で返るため)、Asana につながらないときも GitHub に送らない。`RestrictToPull` のあと `PushNow.PushGitHub` で偽の GitHub に mutation が 0 本。承認待ちの GitHub の行は `remaining` に入らない。CLI の `sync --pull-only` で送らず 1 行目が出る、`--json` に `remaining`。取り込み (Asana の変更・GitHub の Item) は `pull_only` でも入る

## 2. `asagao mcp --pull-only`

- [ ] 2.1 `internal/cli/mcp.go`: `--pull-only`、`--read-only` と一緒はエラー、`--allow-write` で隠す道具を名指ししたらエラー、`mcpOptions.pullOnly`、help の文 (design.md 3.1)
- [ ] 2.2 `internal/mcpserver/server.go`: `Server.PullOnly`、`remote()` で `RestrictToPull`、`pushReport` と GitHub の送りの分かれ道 (design.md 3.1・3.3)
- [ ] 2.3 `internal/mcpserver/allow.go`・`register.go`・`audit.go`: `pullOnlyHidden` (`create_task_from_template`・`create_project_from_template`・`duplicate_project`) を一覧から外し、名前で呼ばれたら断る。記録の `reason.code` は `pull_only` (design.md 3.2)
- [ ] 2.4 `internal/mcpserver`: instructions の段落と `local:…` gid の文・`sync` の説明 (design.md 3.4)
- [ ] 2.5 文書: `docs/mcp.md` (`--pull-only`、「`--read-only` との違い」の表、`--pull-only` の instructions の全文、記録の `pull_only`)・`docs/agents.md`・`docs/cli.md`・`README.md`・`README.ja.md`・`docs/design/write-flow.md` と `docs/en/` の同じもの (design.md 4 章)
- [ ] 2.6 テスト: `--pull-only` で一覧に出る書き込みの道具を正しい引数で 1 回ずつ呼び、道具ごとに outbox の行が増えた (かローカルだけ) か `ErrPullOnly` で断られたかを確かめ、偽の Asana・GitHub に書き込みが来ない (design.md 3.2)。`send_to_asana` でプロジェクトを送ると断る。`--pull-only --allow-write duplicate_project` が起動のエラー。断った記録の `reason.code` が `pull_only`。`create_task` が outbox に積まれ `sent: false` と `note`。`sync` が `pull_only` なしでも送らない。`pullOnlyHidden` の道具が一覧に無く、名前で呼ぶと断る。`--read-only --pull-only` が起動のエラー。`--pull-only --allow-write add_local_comment` で `add_local_comment` が書ける。instructions が送らない形

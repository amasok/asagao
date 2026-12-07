# タスク

設計のレビューと、利用者の確認の後に実装する。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。段 1・2 で 1 つの PR、段 3・4 で 1 つの PR にする。

## 1. 記録の部品と設定

- [ ] 1.1 `internal/settings`: `AuditConfig{File, Text}` (`[audit]`)。`internal/config`: `file` (絶対パスか `~/`)・`text` (`cut`・`hide`・`full`) の確かめ
- [ ] 1.2 新しい `internal/audit`: `Who` と ctx、行の型 (design.md 2.5)、本文の扱い (3 章)、1 行の大きさ (4 章)、制御文字 (design-file.md 6.2)、秘密の置き換え (6.3)、文言の組 (`text.go`)
- [ ] 1.3 `audit.Log`: 設定の読み直し (更新時刻)、追記 (6.1: `O_NOFOLLOW`・`fstat` の確かめ・`flock` 2 秒・1 回の `write`・`fsync`)、unix だけ
- [ ] 1.4 テスト (design.md 9 章の `internal/audit`・ファイル・設定)

## 2. 積んだとき (`queued`) と断ったとき (`refused`)

- [ ] 2.1 store: `Audit` を持たせ、outbox を書く関数が確定のあとで `queued` を書く。`saveOp` に「この書き込みの前と後」を渡す
- [ ] 2.2 入り口: MCP の `addTool` の包み、CLI の書き込みの命令の印 (`Annotations["asagao/write"]`) と `PersistentPreRunE`、TUI の書き込みの `tea.Cmd` で主を載せる。何も積まずにエラーなら `refused` (2.3 の `reason.code`)
- [ ] 2.3 `archtest`: 印のない CLI の命令・ReadOnlyHint のある MCP の道具から outbox に書かない
- [ ] 2.4 `internal/wire`: `audit.Log` を作って渡す。書けなかったことを入り口で知らせる (5 章)
- [ ] 2.5 テスト (9 章の store・入り口)

## 3. 送ったとき (`result`)

- [ ] 3.1 `internal/sync`: design.md 2.2 の表の各所で `result` (受けたら記録を書いてから store の完了)、`verified`。`Push`・`Run` は ctx から主を外す
- [ ] 3.2 `internal/ghsync`: 2.2 の表の各所で `result`
- [ ] 3.3 `internal/app`: `Outbox.Resolve`・`reset` の `discarded`・`queued`
- [ ] 3.4 テスト (9 章の sync・ghsync、二重を許すことの確かめ)

## 4. 直接送る書き込みと文書

- [ ] 4.1 `internal/app`: `online.go` (`NewProject`・`ArchiveProject`・`SetProjectMembers`・テンプレート)、`desk_send.go` (`createProject`・`EnsureSections`) で `result`
- [ ] 4.2 `internal/cli`: `asagao api` の `POST`・`PUT`・`DELETE` で `result` (方法とパスだけ)
- [ ] 4.3 文書 (日本語と英語): docs/setup.md (`[audit]`、行の項目、newsyslog・logrotate の例、`jq` の例と `-r` の注意)、docs/mcp.md・docs/cli.md (`note` と標準エラーの知らせ)、docs/agents.md (改ざんは防げないこと、置き場所)、docs/troubleshooting.md (書けないとき)
- [ ] 4.4 テスト (直接送る書き込み、`asagao api` でクエリと本文が出ない)

# タスク

設計のレビューと、利用者の確認の後に実装する。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。段 1・2 で 1 つの PR、段 3・4 で 1 つの PR にする。

## 1. 記録の部品と設定

- [ ] 1.1 `internal/settings`: `AuditConfig{File, Text}` (`[audit]`)。値の確かめは `config.validate` に入れず、`audit.Log` が読むときにする (design.md 1 章)
- [ ] 1.2 新しい `internal/audit`: `Who`・`Internal`・`call` と ctx、行の型 (design.md 2.5)、本文の扱い (3 章)、すべての文字列の上限と 1 行の大きさ (4 章)、制御文字 (design-file.md 6.2)、秘密の置き換え (6.3)、文言の組 (`text.go`)
- [ ] 1.3 `internal/privfile` の `AppendLine` (6.1: `O_NOFOLLOW`・`fstat` の確かめ・`flock` 2 秒・1 回の `write`・`fsync`、unix だけ)。`audit.Log`: プロセスの入り口、設定を毎回読む
- [ ] 1.4 テスト (design.md 9 章の `internal/audit`・ファイル・設定)

## 2. 積んだとき (`queued`) と断ったとき (`refused`)

- [ ] 2.1 store: `Audit` を持たせ、`saveOp` に `changes` を渡し、確定のあとで `queued` (design-record.md 2.1)。主も `Internal` もないときは入り口を `by`・`tool: "unknown"`、テストではエラー
- [ ] 2.2 store: outbox を消す所を `dropQueued` にまとめ `superseded`・`cancels`、`requeue` の `prev_op`。`DELETE FROM outbox` がほかにないことを確かめるテスト
- [ ] 2.3 入り口: MCP の `addTool` の包みと CLI の `PersistentPreRunE` で主と `call`、TUI の `New` の ctx に `Who{By: tui}`。MCP の `remoteWriteTools` と CLI の `Annotations["asagao/write"] = "remote"` で、何も書かずにエラーなら `refused` (2.3)
- [ ] 2.4 `internal/wire`: `audit.Log` を作って渡す。書けなかったことを入り口で知らせる (5 章)
- [ ] 2.5 テスト (9 章の store・入り口)

## 3. 送ったとき (`result`)

- [ ] 3.1 `internal/sync`: `PushStore` を包む `auditedPushStore` (design-record.md 2.2 の表、記録を書いてから元のメソッド)、`verified`・`attempts`。`Push`・`Run` は ctx に `audit.Internal`
- [ ] 3.2 `internal/ghsync`: store のポートを包む (2.2)、push の ctx に `audit.Internal`
- [ ] 3.3 `internal/app`: `Outbox.Resolve`・`reset` の `discarded`・`queued`
- [ ] 3.4 テスト (9 章の sync・ghsync、二重を許すことの確かめ)

## 4. 直接送る書き込みと文書

- [ ] 4.1 `internal/wire`: `OnlineWriter` の 6 つ (`CreateProject`・`SetProjectArchived`・`SetProjectMembers`・`InstantiateTask`・`InstantiateProject`・`DuplicateProject`) と `DeskProjectAPI` を包み、成功・失敗・オフラインで `result`
- [ ] 4.2 `internal/cli`: `asagao api` の `POST`・`PUT`・`DELETE` で `result` (方法とパスだけ)
- [ ] 4.3 文書 (日本語と英語): docs/setup.md (`[audit]`、置き場所 `~/.local/state/asagao/` とフォルダを作ること、行の項目、newsyslog (`owner:group`・`N`)・logrotate (`create 0600 <user> <group>`) の例、`jq` の例と `-r` の注意、`sent` のまとめ方)、docs/mcp.md・docs/cli.md (`note` と標準エラーの知らせ)、docs/agents.md (改ざんは防げないこと、置き場所)、docs/troubleshooting.md (書けないとき)
- [ ] 4.4 テスト (design.md 9 章の直接送る書き込み)

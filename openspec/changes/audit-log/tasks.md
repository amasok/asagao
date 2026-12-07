# タスク

設計のレビューと、利用者の確認の後に実装する。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。段 1・2 で 1 つの PR、段 3・4 で 1 つの PR にする。

## 1. 記録の部品と設定

- [x] 1.1 `internal/settings`: `AuditConfig{File, Text}` (`[audit]`)。値の確かめは `config.validate` に入れず、`audit.Log` が読むときにする (design.md 1 章)
- [x] 1.2 新しい `internal/audit`: `Who`・`Internal`・`call` と ctx、行の型 (design.md 2.5)、本文の扱い (3 章)、すべての文字列の上限と 1 行の大きさ (4 章)、制御文字 (design-file.md 6.2)、秘密の置き換え (6.3)、文言の組 (`text.go`)
- [x] 1.3 `internal/privfile` の `AppendLine` (6.1: `O_NOFOLLOW`・`fstat` の確かめ・`flock` 2 秒・1 回の `write`・`fsync`、unix だけ)。`audit.Log`: プロセスの入り口、設定を毎回読む
- [x] 1.4 テスト (design.md 9 章の `internal/audit`・ファイル・設定)

### 段 2 への申し送り

- `internal/audit` は archtest の「共有の型」の層。store (adapter)・sync / ghsync / app (app)・入り口から import できる。`config` は import できないので、`[audit]` を読む関数は wire が `audit.New(entry, load)` に渡す (`load` は `config.Load()` の `Audit`。`Load` がエラーでも値を返すが、壊れたときは `err` を返せば最後の値が使われる)。
- 主: `audit.WithWho(ctx, audit.Who{By, Tool})`・`WhoFrom`。印: `audit.Internal(ctx)`・`IsInternal`。1 回の呼び出し: `audit.WithCall(ctx)`・`CallID`・`CallLines` (`queued`・`result` の `Write` で数える。`refused` は数えない。`[audit]` が空でも数える)。
- `Log.Write(ctx, Record)` は `By`・`Tool` が空なら ctx の `Who`、無ければプロセスの入り口と `unknown` で埋め、`queued`・`refused` の `Call` を ctx から埋める。`nil` の `*Log` は何もしない。返すエラーは「入り口で知らせること」(書けない、`[audit]` が誤り、設定が読めず最後の値を使った)。起動のときは `Log.Check()`。MCP はクライアントが名乗ったら `SetEntry`。
- `changes` は `audit.Changed`・`Created`・`Removed` (`.AsLong()` で長い文)。`notes`・`html_notes`・`text`・`html_text`・`body` は印なしで長い文、`name`・`title` は名前 (500 文字)。値は何でもよい (`json.RawMessage` も可。中の文字列は 200 文字で切り、入れ子は 32 段まで)。長い文の欄に文字列でない値を渡すと、`hide` では値ごと隠し、`cut`・`full` では中の文字列を 200 文字で切る。
- 設定ファイルをほかの人が書けるときは、`config.Load` が `[audit] file` を空にして `Audit.OthersCanWrite` を立てる (`[agent] command` と同じ。好きなファイルに追記させないため)。`Log.Write`・`Check` はそれを知らせるエラーを返す。
- `reason` は `audit.ReasonOf(code, err)` (英語にする。置き換えと 500 文字は書くときに `Log` がする)。`result` の値と `event` は定数 (`audit.ResultSent` など)。`reason.code` の定数はまだない (段 2 で要る分を足す)。
- 「主も印もないとテストではエラー」(design-record.md 2.1) は store の側で `testing.Testing()` と `WhoFrom`・`IsInternal` を使って作る (`audit` には入れていない)。
- 書き込みは `privfile.AppendLine` (unix だけ、ほかの OS ではエラー)。`AppendLockWait` (2 秒) はテストで短くできる。

## 2. 積んだとき (`queued`) と断ったとき (`refused`)

- [x] 2.1 store: `Audit` を持たせ、`saveOp` に `changes` を渡し、確定のあとで `queued` (design-record.md 2.1)。主も `Internal` もないときは入り口を `by`・`tool: "unknown"`、テストではエラー
- [x] 2.2 store: outbox を消す所を `dropQueued` にまとめ `superseded`・`cancels`、`requeue` の `prev_op`。`DELETE FROM outbox` がほかにないことを確かめるテスト
- [x] 2.3 入り口: MCP の `addTool` の包みと CLI の `PersistentPreRunE` で主と `call`、TUI の `New` の ctx に `Who{By: tui}`。MCP の `remoteWriteTools` と CLI の `Annotations["asagao/write"] = "remote"` で、何も書かずにエラーなら `refused` (2.3)
- [x] 2.4 `internal/wire`: `audit.Log` を作って渡す。書けなかったことを入り口で知らせる (5 章)
- [x] 2.5 テスト (9 章の store・入り口)

### 段 3 への申し送り

- store の行は `internal/store/audit.go`。`s.tx` が `Audit` のある store のトランザクションごとに行を溜め、確定のあとで `Log.Write` する。`saveOp` の `changes` は引数で渡さず、`saveOp` が書く前の 1 件 (fold・`requeue` の古い 1 件) と書いた後の 1 件の `outbox.PayloadFields` を比べて作る (`opChanges`。前は前の値、なければ `base`。payload から外れた欄は `base` に戻った、として出す)。関係 (タグ・フォロワー・プロジェクト・依存) は `item`、`set_custom_field` は `custom_fields.<field>`、添付は手元のパスを出さず名前と大きさ。段 3 の `result` の `changes` (`base` と `payload` から) にも `opChanges` と `flatPayload` が使える。
- `dropQueued(ctx, tx, id)` の理由は ctx の `withDropWhy` (既定 `superseded`、`requeue` は `requeued`、`""` は書かない)。利用者が捨てる `DiscardOp` は `""` にしてある (段 3 で `user_discarded` を書く所)。`dropQueued` を通らずに消してよいのは、テスト `TestOnlyDropQueuedDeletesFromTheOutbox` の許す関数 (push の完了・`ResetUpTo`・`discardGitHubOpsTx`) と `discard.go` だけ。
- `audit.Internal` は `sync` の `Puller.Run`・`Pusher.Push`、`ghsync` の `Provider.Sync`・`Provider.Push`、wire の `SettleDeskSends` に付けた (段 3.1・3.2 の印は済み)。`Details` など、ほかの `sync` の入り口には付けていない。そこで outbox を書き換える所があれば、入り口の主で `queued` が出る。
- `audit.WithNotify(ctx, tell)` を足した。`Log.Write` は返すエラーを ctx の `tell` にも渡す。入り口は、CLI が標準エラーに 1 回 (`internal/cli/audit.go`)、MCP がその呼び出しの `note` (`internal/mcpserver/audit.go`)、TUI が次の更新で状態の行 (同じ文は 1 分に 1 回、`internal/tui/audit.go`)。push の `result` の行も、push を呼んだ ctx の `tell` に届く。
- プロセスの入り口: wire の `Audit()` (CLI の書き手で作る)。TUI は `runTUI` で `tui`、MCP は `New` で `mcp`、呼び出しのたびにクライアントの名前で `SetEntry`。`--dry-run` の写しの store は `SetAudit(nil)`。
- `flatPayload` は種類によらず `path`・`local_path`・`view_url` を外す (削除の `base` にも入っている)。`result` の `changes` を `base` から作るときもこれを通す。
- push の `CompleteDelete` → `removeTaskTree` が一緒に消すほかの未送信の 1 件は、Internal なので行がない。包みが書くのは自分の 1 件だけなので、段 3 で一緒に消える分の `discarded` をどうするか決める。
- CLI の TUI (引数なしの `asagao`) と `asagao mcp` は、`PersistentPreRunE` で主・`call`・知らせを載せない (TUI と MCP が自分で載せる)。`runTUI` が `tui.New` より前に `a.remote(ctx, …)` に渡す ctx には知らせがない (標準エラーに出して画面を崩さないため)。
- `refused` の理由の決め方は `app.RefusalCode`。MCP は引数の `dry_run: true` なら道具によらず書かない。MCP の `refuseDesk` (受け取りの middleware で、手元だけのデータを Asana の道具に渡したのを断る) は道具の包みに届かないので、`refused` を書かない。

## 3. 送ったとき (`result`)

- [x] 3.1 `internal/sync`: `PushStore` を包む `auditedPushStore` (design-record.md 2.2 の表、記録を書いてから元のメソッド)、`verified`・`attempts`。`Push`・`Run` は ctx に `audit.Internal`
- [x] 3.2 `internal/ghsync`: store のポートを包む (2.2)、push の ctx に `audit.Internal`
- [x] 3.3 `internal/app`: `Outbox.Resolve`・`reset` の `discarded`・`queued`
- [x] 3.4 テスト (9 章の sync・ghsync、二重を許すことの確かめ)

### 段 4 への申し送り

- 包みは `internal/sync/audit.go` の `auditedPushStore` (`Syncer.Pusher()` が包む。直に組んだ `&Pusher{}` は包まない) と `internal/ghsync/audit.go` の `auditedStore` (`New` が包む)。store が `AuditSource` (`AuditLog`・`ResultRecord`、ghsync は `GetOp` も) を持つときだけ包み、wire が `*store.Store` で満たすことを確かめている。記録先は store の `AuditLog()` なので、`--dry-run` の写し (`SetAudit(nil)`) は何も書かない。
- 行は `store.ResultRecord(ctx, op)` が作る (`entryRecord` と `opChanges(kind, nil, payload, base, false)`、`attempts`)。包みが `by` をプロセスの入り口 (`Log.Entry()`)、`tool` を `push` (`audit.ToolPush`) にする。push を呼んだ ctx に主があっても使わない。`verified` は、完了のときの 1 件の `verify` が立っていたとき (照合で `matched`)。GitHub の `SettleGitHubField` (読んだら GitHub がもう同じ値だった) も `verified`。
- **push の中で一緒に消える未送信の分 (段 2 の申し送り)**: 包みは store を呼ぶ ctx に `audit.WithPushDrop(PushDrop{Reason, By, Tool, Self})` を付ける。store は `Internal` でもこの印があれば、`dropQueued` (と `DiscardDeletedTask` の直の削除) で消す 1 件ごとに `discarded` の行を溜め、確定のあとで書く (`pushDropLine`。`Self` は包みが自分で書くので除く。`requeue` と `withDropWhy("")` は書かない)。前もって id を数える `TaskTreeOpIDs`・`NotificationMarkIDs` はやめた (取り消しで親に戻って残る 1 件に行が出ていた)。理由: `CompleteDelete` は `superseded` (its task was deleted by the change sent before it)、`DiscardDeletedTask` は `gone` (自分の 1 件はないので `Self` は 0)、`DiscardGoneOp`・`DiscardGitHubGoneOp` の取り消しで消える分は `gone`、`DiscardRejectedSend` は `rejected`、`DiscardChangedFieldOp` は `before_changed`、`DropNotificationMarks` は `inbox_read_only` (送っている 1 件 `also` は包みが先に書く)。`by` は送ったプロセスの入り口、`tool` は `push`。一緒に消える分の行は store の確定のあとなので、その間で落ちると残らない (自分の 1 件は前に書くので残る)。store が書く分には、包みの `note` (Withdraw で残った 1 件の次の行に付ける文) が付かず、`DiscardDeletedTask` で落ちる `set_parent` の文は親になる先が消えたことでも "the task was deleted in Asana" になる (`code` は `gone` で正しい)。
- 書く順の例外: 結果を store が決めるもの (`DiscardRejectedSend` の handled、`Withdraw*`、GitHub の `SettleGitHubField`) は、前に読んだ 1 件で、store の答えのあとに書く (その間で落ちると、その 1 行は残らない)。`MarkGitHubOpConflict` は store と同じ確かめ (`asksValue`) を先にして、前に書く。
- `Withdraw*`: 1 件が消えたら、`applied` (Asana が残りを受けた) なら `sent` に `note`、そうでなければ `discarded`・`withdrawn`。1 件が残ったら行は書かず、`note` (何を引っ込めたか) をその 1 件の次の行に付ける。`RecordStartOnIgnored` は、同じ push でそのタスクに書いた最後の `sent` の行の写しに `note` を付けてもう 1 行 (読み手は `op`+`queued_at` でまとめるので数は変わらない)。無ければ `op` なしの行。
- `MarkOpFailed` の `reason.code` は、ctx の `withFailCode` (照合の `ambiguous`・`rejected`)、無ければ原因が Asana の 4xx なら `rejected`、ほかは `other`。`discarded` の `message` は英語の決まった文 (store に渡す理由は表示の言語のため使わない)。**GitHub の `failed` は `message` を出さない** (store に渡す文が表示の言語の文字列のため)。英語で出すなら ghsync の `MarkGitHubOpFailed` に error を渡す形に変える (段 4 か別の Issue)。
- 利用者が捨てる (`DiscardOp`) は `withDropWhy(user_discarded)`: その 1 件と、取り消しで一緒に消える分が `discarded`・`user_discarded` (取り消す `queued` の行は書かない。それは `superseded` だけ)。`RetryOp`・`ResolveKeepLocal` は 1 件全体 (`base` → `payload`、keep_local は Asana の値が `before`) の `queued` を 1 行。`app.Outbox.Resolve` は、主に `tool` がない (TUI) とき `resolve_outbox` を付ける。`ResetUpTo` は消した未送信の 1 件ごとに `discarded`・`reset` (確定のあと)。GitHub のログアウトで消える分 (`discardGitHubOpsTx`) は、まだ行を書いていない。
- 段 4 の直接送る書き込みは wire で包む (`audit.ToolPush` でなくメソッドの名前)。`reason.code` の `offline` (`audit.ReasonOffline`) はある。

## 4. 直接送る書き込みと文書

- [x] 4.1 `internal/wire`: `OnlineWriter` の 6 つ (`CreateProject`・`SetProjectArchived`・`SetProjectMembers`・`InstantiateTask`・`InstantiateProject`・`DuplicateProject`) と `DeskProjectAPI` を包み、成功・失敗・オフラインで `result`
- [x] 4.2 `internal/cli`: `asagao api` の `POST`・`PUT`・`DELETE` で `result` (方法とパスだけ)
- [x] 4.3 文書 (日本語と英語): docs/setup.md (`[audit]`、置き場所 `~/.local/state/asagao/` とフォルダを作ること、行の項目、newsyslog (`owner:group`・`N`)・logrotate (`create 0600 <user> <group>`) の例、`jq` の例と `-r` の注意、`sent` のまとめ方)、docs/mcp.md・docs/cli.md (`note` と標準エラーの知らせ)、docs/agents.md (改ざんは防げないこと、置き場所)、docs/troubleshooting.md (書けないとき)
- [x] 4.4 テスト (design.md 9 章の直接送る書き込み)

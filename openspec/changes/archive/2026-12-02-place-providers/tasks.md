# タスク

設計のレビューと、利用者の確認の後に実装する。この変更で実装するのは #121 (design.md 4 章) と文書だけ。スキーマは変えない。どの段も `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。

## 1. 出力を固定するテスト (書き換えの前のコードに足す)
- [x] 1.1 CLI: 偽の Asana で `sync --json`・`task send --json`・`task show --json`・`goal list --json` の出力を固定する。`task send --dry-run`・`project create --dry-run`・`template … --dry-run` で書き込みのリクエストが届かない。ログインしていない `project create`・`project send`・`template`・`task move --remove-from-asana` の文。オフラインの `goal show` に注記が出ない。送信中の `reset` の文
- [x] 1.2 MCP: `sync`・`sync_status`・`send_to_asana`・`get_task`・`list_goals` の出力を固定する。読み取りだけのサーバー (cli/mcp.go の本物の配線) の `sync` が outbox を送らず、`create_project` が書かない。ログインしていない `sync` → ログイン → `sync` で送れる。ログインしていない `send_to_asana` (手元のプロジェクト) の文
- [x] 1.3 TUI: `DeferCompleted` の同期、`Progress`、アカウントが変わったときの案内、オフラインで前に落とした添付を開く
- [x] 1.4 オフラインの `task send`・`MoveFromAsana`・`SendProject`・PushNow の結果と文 (照合の印を変えず、`FindSentTask` を呼ばない)

## 2. readmodel と app に型を移す
- [x] 2.1 readmodel に `SyncResult`・`OpenResult`・`SearchResult`・`SyncOptions`・`PlaceError`・`ErrorIn` と、sync のエラー (`ErrOffline`・`ErrPullOnly`・`ErrNotSettled`・`ErrRemoteSearchUnavailable`・`ErrCustomIDUnavailable`・`AttachmentsError`・`TemplatePlanError`・受信箱の文言)。sync には同じものを指す別名
- [x] 2.2 `app.PickTemplate`

## 3. app.Remote
- [x] 3.1 `app.AsanaPort`・`AsanaReads`・`RemoteConfig` (`Connect(conn)`・`Offline`・`LoginHelp`)・`Remote` (`Connect`・`Online`・`Sync`・`Details`・`OpenProject`・`FetchCompleted`・`RestrictToPull`・`LoginHelp`・`Asana`・`Pusher`・`Writer`・`Checker`・`ProjectAPI`・`Fetcher`。口はすべて包み)・`NewRemote`
- [x] 3.2 `(*sync.Syncer).RunWith` (Syncer を写さず、`Puller()`・`Pusher()` で部品を作ってから指定を設定する。`PullOnly` は `Syncer.PullOnly || o.PullOnly`)
- [x] 3.3 wire: Remote を作る (`Connect`・`Offline`・`LoginHelp`)。`auth.TokenSource` を `(base, load, …)` に分け、トークンの元はプロセスの ctx で作る。`Connect` が typed nil を返したら接続の失敗として扱う
- [x] 3.4 テスト:
  - `Details` は `desk:`・`local:`・知らない形の id で偽の Asana に何も届かない
  - エラーは `PlaceError` で、文は同じ、`errors.Is`・`errors.As` が当たる。成功では untyped nil。busy でも結果が入る
  - 接続の失敗は覚えず、次の呼び出しでつなぐ。ログインの問題とアカウントの変化で持っていた口を捨てる (包みが返したエラーでも。古い口のエラーでは新しい口を捨てない)。同時の呼び出しで接続は 1 回 (`-race`)。接続が止まっている間も `Online` がすぐ返り、期限付きの呼び出しは期限どおりに `ctx.Err()` で返る。`Online` は口を捨てなかった最初の呼び出しの後に true (503 の後も)。最初の呼び出しの ctx を取り消しても、後から待つ期限の長い呼び出しはつながった口を得る。止めた `Connect` が上限を過ぎたら、次の呼び出しで新しい接続が始まる
  - 接続しない Remote で `AsanaReads` と各包みの全メソッド (reflect で回す) がパニックせずにエラー。`Pusher`・`Writer`・`Checker`・`ProjectAPI`・`Fetcher` は untyped nil と接続の失敗
  - Pusher の包みが `FindSentTask` を持ち、送ったあと「送れたか分からない」の手元のタスクが照合される
  - PushNow の 401 → ログイン → 同期を挟まずに次の PushNow で送れる
  - 期限付きの呼び出しで接続し、その ctx を取り消したあとも、トークンの更新と保存ができる
  - `RestrictToPull` の後は、呼ぶ側が `PullOnly: false` を渡しても `Sync` が取り込みだけ、`Pusher` は `ErrPullOnly`、`Writer`・`ProjectAPI` は nil と `ErrPullOnly`
  - `ErrorIn` は包まれていないエラーにも当たる (`PlaceUnknown`)
  - 2 回同期しても `/users/me` は 1 回

## 4. 入り口を Remote に
- [x] 4.1 TUI (`Deps.Remote`、`m.syncer` と `online()` → `r.Online(gid.PlaceAsana)`、添付、接続を待つ呼び出しは `tea.Cmd` の中、同期が成功したときだけ `Checker` で照合)
- [x] 4.2 CLI (`Local.Remote(cfg, connect)`、dry-run では `Connect` が `errDryRunSend`、「つながれば取る」は `r.Connect(ctx, gid.PlaceAsana) == nil`、`onlineSyncer`・`pushConnect` を置き換え、`Wiring.APIClient` を `Connect` の中に、`asagao api` の `Wiring.RawAPI`)
- [x] 4.3 MCP (`s.remote`、起動のときに `ReadOnly` なら `RestrictToPull`、`getSyncer`・`dropSyncerOn` を置き換え)
- [x] 4.4 エラーの判定を `readmodel.ErrorIn` に (約 15 か所)、`sync.PickTemplate` を app に
- [x] 4.5 入り口のテストは `app.NewRemote` で `&sync.Syncer{…}` を包む (各入り口の `testhelp_test.go` に 1 つ)
- [x] 4.6 archtest `TestEntryPointsLeaveSyncToApp`: 入り口のテストでないファイルが `internal/sync` を import しない、`RunWith`・`Push`・`FindSentTask` をセレクタで使わない、`ErrAccountChanged`・`ErrPushBusy` を `errors.Is` で直に見ない。自己テスト
- [x] 4.7 1 の出力を固定するテストと今ある入り口のテストが、書き換えずにすべて通る

## 5. 文書と引き継ぎ
- [x] 5.1 docs/design/adr/0011 (実装したものだけ: 入り口は `app.Remote` だけを持つ、`internal/sync` の名前を変えない理由、範囲を分けた理由)
- [x] 5.2 docs/design/context-map.md・glossary.md (置き場所・提供元・結び付け・仮の id)・architecture.md (入り口は sync を知らない)
- [x] 5.3 CLAUDE.md のパッケージの表 (`internal/sync` は Asana の提供元、入り口は `app.Remote`)
- [x] 5.4 `/issue` で「移行の前のバックアップ」の Issue を作る (design.md 6 章、#106 より前) → #123
- [x] 5.5 #104・#105・#106 に、design.md のどの章が案か (下の一覧) をコメントで引き継ぐ。#121 と #110 はこの変更で閉じる

## 後の Issue に渡すもの (この変更ではしない)
- #104: design.md 7 章、`Provider` と提供元を順に回す Remote の中身、提供元をまたぐもの (照合・参照の解決)、トークン (3 章)、`gh_*` と archtest の前置きの表 (2 章)、`item_links` の `ref` (1 章)
- #105: 5 章、置き場所ごとの初期化
- #106: outbox の `place`、置き場所ごとのロック、手元の送る記録の移し替え (1 章の判定の順と書き換えの表)、送るの組、`mirror`、`SentFinder`
- 新しい Issue (#106 より前): 6 章 (移行の前のバックアップ)

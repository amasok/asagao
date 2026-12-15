# place-providers Specification

## Purpose
TUI・CLI・MCP サーバーの 3 つの入り口が、置き場所のサービス (今は Asana) に `app.Remote` を通して届くときの基準。接続の持ち回り (つなぐ・持っておく・ログインの問題で捨てる・上限と後片付け)、エラーの置き場所、読み取りだけと dry-run の守りを書く。設計と、GitHub などの置き場所を足すときの方針は `openspec/changes/archive/2026-12-02-place-providers/design.md` と ADR 0011。

## Requirements

### Requirement: 入り口は同期の部品を持たない
TUI・CLI・MCP のテストでないファイルは `internal/sync` を import せず、同期・詳細の取り直し・Asana にしかない読み取り・app に渡す書き込みと照合の口を `*app.Remote` から使う (MUST)。同期のエラーの型と結果の型は readmodel に置き、`internal/sync` には同じものを指す別名を残す。archtest でこれを確かめる。
根拠: Issue #121; 実装で書く

#### Scenario: 入り口が sync を import する
- **WHEN** `internal/tui` のテストでないファイルに `internal/sync` の import を足す
- **THEN** archtest が失敗する

### Requirement: つながらないときの口
`Remote.Pusher`・`Writer`・`Checker`・`ProjectAPI`・`Fetcher` は、Asana につながらないとき、untyped nil の口と接続の失敗 (今と同じ文) を返す (MUST)。入り口は、今接続のエラーを先に返している所では今と同じくそれを返し、app はこれまでどおり nil でオフラインを決める。`Remote.Asana()` は nil を返さず、各メソッドは呼ばれたときに接続し、つながらなければ接続の失敗 (今と同じ文) を返す。前に落とした添付を読むことだけは、つながらなくても今と同じに動く。
根拠: 実装で書く

#### Scenario: オフラインで添付を開く
- **WHEN** オフラインで、前に落とした添付を TUI で開く
- **THEN** 今と同じくローカルのファイルが開く

#### Scenario: ログインしていないときにプロジェクトを作る
- **WHEN** ログインしていない状態で `project create` を実行する
- **THEN** 今と同じくログインの案内が出る

#### Scenario: オフラインでローカルのタスクを送る
- **WHEN** オフラインで `task send` を実行する
- **THEN** 今と同じ結果と文になり、Asana に問い合わせず、照合の印も変えない

### Requirement: 接続は失敗を覚えず、ログインの問題で捨て直す
Remote は接続に成功した口を持っておき、失敗は覚えずに次の呼び出しでつなぎ直す (MUST)。つなぐのと捨てるのは 1 つのロックの中で行う。Remote のメソッドか、Remote が返した口で、ログインの問題かアカウントの変化のエラーが出たら、そのエラーを出した口が今持っている口と同じときだけ捨てる。トークンの元はプロセスが続く間の ctx で作る。接続を待つ呼び出しは呼び出しの期限で抜けられ、`Online` は接続を待たずに返る。
根拠: 実装で書く

#### Scenario: 途中でログインする
- **WHEN** ログインしていない MCP サーバーで `sync` を呼び、別の端末でログインしてから、もう一度 `sync` を呼ぶ
- **THEN** 1 回目はログインの案内、2 回目は送って取り込む

#### Scenario: 書き込みの直後の送信でトークンが拒まれる
- **WHEN** MCP の書き込みの直後の送信が 401 になり、利用者がログインし直してから、もう一度書き込む
- **THEN** 同期を挟まずに、2 回目の書き込みの直後の送信で送れる

### Requirement: 送らないモードでは接続しない
CLI の `--dry-run` では、Remote は Asana に接続しない (MUST)。MCP の読み取りだけのサーバーでは、mcpserver が起動のときに Remote を取り込みだけに制限し、outbox を送らず、すぐ書く口も返さない。
根拠: internal/cli/write.go (pushConnect); internal/cli/project.go (onlineSyncer); internal/mcpserver/server.go (getSyncer); 実装で書く

#### Scenario: dry-run でローカルのタスクを上げる
- **WHEN** `task send --dry-run` を実行する
- **THEN** 偽の Asana に書き込みのリクエストが 1 つも届かない

#### Scenario: 読み取りだけのサーバーで同期する
- **WHEN** 読み取りだけで起動した MCP サーバーで `sync` を呼ぶ
- **THEN** 今と同じく取り込みだけを行い、outbox を送らない

### Requirement: 詳細の取り直しは id の置き場所で決める
`Remote.Details` は、id の置き場所 (`gid.PlaceOf`) が Asana で、Asana に問い合わせてよい形 (`gid.IsServer`) のときだけ Asana に聞く (MUST)。ローカルの `desk:`・送る前の `local:`・知らない形の id では、どこにもリクエストを送らず、エラーにもしない。
根拠: internal/sync/sync.go (FetchDetails); 実装で書く

#### Scenario: ローカルのタスクの詳細
- **WHEN** 入り口が `desk:` のタスクの詳細の取り直しを頼む
- **THEN** 偽の Asana にリクエストが届かず、エラーも返らない

#### Scenario: 送る前のタスクの詳細
- **WHEN** 入り口が `local:` のタスクの詳細の取り直しを頼む
- **THEN** 偽の Asana にリクエストが届かず、エラーも返らない

### Requirement: エラーは置き場所を持ち、文は変わらない
Remote が返すエラーは、置き場所 (今は Asana) を持つ `readmodel.PlaceError` で包む (MUST)。エラーが無ければ nil を返し、エラーのときも結果は返す。`Error()` の文は中のエラーの文のまま、`errors.Is` と `errors.As` は中のエラーに当たる。入り口は対処の案内を `readmodel.ErrorIn` で置き場所と一緒に調べ、案内の文は今と同じ。`ErrorIn` は包まれていないエラーにも当たり、そのときの置き場所は分からない (`PlaceUnknown`) とする。
根拠: 実装で書く

#### Scenario: アカウントが変わった
- **WHEN** 偽の Asana が別のユーザーを返し、TUI で同期する
- **THEN** 今と同じく、アカウントが変わったことと `I` で初期化することを案内する

#### Scenario: 送信中
- **WHEN** 別のプロセスが送っている間に MCP の `sync` を呼ぶ
- **THEN** 今と同じく取り込みの結果を返し、送信中であることを伝える

#### Scenario: 送信中に初期化する
- **WHEN** 別のプロセスが送っている間に `reset` を実行する
- **THEN** 今と同じ「送信中」の案内が出る

### Requirement: 書き換えの前後で出力が同じ
入り口を Remote に書き換える前に、CLI (`sync --json`・`task send --json`・`task show --json`・`goal list --json`) と MCP (`sync`・`sync_status`・`send_to_asana`・`get_task`・`list_goals`) の出力を偽の Asana で固定するテストを足し、書き換えの後も同じ出力であることを確かめる (MUST)。1 回の同期ごとの指定 (`ForceFull`・`DeferCompleted`・`Progress`) が今と同じに届き、アカウントの確認は今と同じく接続ごとに 1 回。
根拠: 実装で書く

#### Scenario: 2 回同期する
- **WHEN** 同じ接続で 2 回同期する
- **THEN** 偽の Asana の `/users/me` は 1 回だけ呼ばれる

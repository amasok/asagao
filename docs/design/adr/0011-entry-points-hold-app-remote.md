# ADR 0011: 入り口は同期の部品を持たず、app.Remote を通して Asana に届く

- 状態: 採用 (Issue #121、方針は #110)
- 日付: 2026-12-02
- ADR 0008 と 0010 の「送る手段は入り口が渡す」のうち、`*sync.Syncer` を入り口が作って持つ部分を置き換える。送り方 (すぐ送るか、何秒試すか) を入り口が決めることは変えない
- 設計: `openspec/changes/archive/2026-12-02-place-providers/design.md` (4 章)。GitHub 連携 (#104〜#106) の方針の案も同じ設計にある

## 背景

- TUI・CLI・MCP は、同期・詳細の取り直し・Asana にしかない読み取り・app に渡す書き込みと照合の口のために、`*sync.Syncer` と `sync.AsanaAPI` を直接持っていた (テストでないファイルで約 100 か所)。結果とエラーの型も `internal/sync` から読んでいた。
- 接続の持ち回り (失敗を覚えない、ログインの問題で捨てて作り直す) は、TUI の `syncDoneMsg` と MCP の `getSyncer`・`dropSyncerOn` に同じものが 2 つあった。MCP は書き込みのあとの送信のエラーでも捨てていたが、TUI は同期のエラーでしか捨てなかった。
- GitHub を置き場所として足すと (#104)、この配線が提供元の数だけ増え、`ErrAccountChanged` のようなエラーがどの置き場所のものか分からなくなる。

## 決めたこと

1. **入り口は `*app.Remote` を 1 つだけ持つ。** Remote は Asana の提供元 (`app.AsanaPort`、実体は `*sync.Syncer`) を包み、次を持つ。
   - 同期 (`Sync`、1 回ごとの指定は `readmodel.SyncOptions`)・詳細の取り直し (`Details`、id の置き場所が Asana で Asana が知る形のときだけ)・プロジェクトを開く・完了済みを取る。
   - Asana にしかない読み取り (`Asana()`、nil を返さない)。
   - app に渡す口 (`Port`・`Pusher`・`Writer`・`Checker`・`ProjectAPI`・`Fetcher`)。つながらなければ untyped nil と理由を返す。
2. **接続は Remote の中で持ち回る。** 初めて要るときに 1 回だけつなぎ (同時の呼び出しは同じ接続を待つ)、呼び出す側は自分の期限で待つのをやめられる。接続そのものは上限 (`DefaultConnectLimit`) まで続き、成功すれば持っておく。失敗は覚えない。`Connect` が期限を見なくても上限で失敗にし、取り消し済みの呼び出しは接続を始めない。`Close` は走っている接続を取り消す (CLI はストアを閉じるときに呼ぶので、1Password の `op` がコマンドより長く残らない)。ログインの問題かアカウントの変化のエラーが、Remote のどの口から出ても、その口が今の接続のときだけ捨てる。TUI のオンライン (`Online`・`Ready`) は、接続を待たずに答える。
3. **トークンの元はプロセスの context で作る** (`auth.TokenSourceFor(base, load, …)`)。接続のための context は呼び出しから切り離すので、トークンの更新と保存は呼び出しが終わったあとも動く。
4. **エラーは置き場所を持つ** (`readmodel.PlaceError`)。文は中のエラーのまま、`errors.Is`・`errors.As` は中に当たる。入り口は `ErrAccountChanged`・`ErrPushBusy` を `readmodel.ErrorIn` で調べる。
5. **同期の結果とエラーの型は readmodel に置く** (`SyncResult`・`OpenResult`・`AttachmentsError`・`TemplatePlanError`・受信箱の文言など)。`internal/sync` には同じものを指す別名を残す。`PickTemplate` は app に移す。
6. **archtest** (`TestEntryPointsLeaveSyncToApp`): 入り口のテストでないファイルは `internal/sync` を import せず、`RunWith`・`Push`・`FindSentTask` を呼ばず、`ErrAccountChanged`・`ErrPushBusy` を `errors.Is` で直に見ない。入り口のテストは、今までどおり偽の Asana の上に `*sync.Syncer` を作って Remote に渡してよい。

## 理由

- 接続の持ち回りを 1 か所にすると、入り口ごとのずれがなくなる。GitHub を足すときは Remote の中身を変え、入り口の配線は変えない。
- エラーに置き場所を持たせておくと、#104 で GitHub の「別のアカウント」が Asana の初期化の案内に当たらない。

## 範囲を分けた理由

- #110 は、状態の表・outbox・結び付け・トークン・表示を置き場所ごとに分ける方針を決めるもの。ここで実装したのは、入り口が Remote だけを持つこと (#121) だけ。表と列 (`item_links`・outbox の `place`)・提供元ごとのトークン・表示の共通の部分・移行の前のバックアップは、使い道ができる Issue (#104・#105・#106 と、バックアップの新しい Issue) で入れる。使い道のない型や表を先に作らず、元に戻せない移行を、それが要る変更まで延ばすため。

## `internal/sync` の名前を変えない理由

- 今の `internal/sync` は「Asana の提供元」だが、名前を変えると 100 を超えるテストのファイルと文書が動くだけで、振る舞いは何も変わらない。GitHub の提供元を足すときに (#104)、新しいパッケージとして並べるかどうかを決める。

## 結果

- 画面・CLI・MCP の出力は変わらない (書き換えの前に足した、出力を固定するテストがそのまま通る)。
- 振る舞いの小さな違い:
  - MCP は、同期とプロジェクトを開くとき以外 (読み取り、書き込みのあとの送信) のログインのエラーでも、接続を作り直す。TUI も同期以外の口のログインのエラーで作り直す。
  - TUI の Asana の検索がつないだ接続は、期限付きの context でなく、TUI の context で作られる。
  - CLI の `sync` は、ログインを確かめる前にキャッシュを開く (出力は同じ。キャッシュを開けないときは、ログインの文でなくキャッシュのエラーが出る)。
  - TUI と CLI の `sync` が接続 (トークンの読み込み、1Password の確認) を待つのは、上限 (`DefaultConnectLimit`、2 分) まで。前は上限がなかった。
  - TUI で詳細の取り直しなどの読み取りがログインのエラーになると、次の同期を待たずにオフラインに戻る。
- `--dry-run` で書かない守りは、今までどおり書き込みの口の手前 (CLI の `onlineAsana`・`pushConnect`) にある。読み取りのための接続 (`git scan` のカスタム ID など) は dry-run でもつなぐ。

## 選ばなかった案

- **入り口ごとに接続を持ち回る (今のまま)**: 提供元を足すたびに 3 か所を同じに直すことになる。
- **Remote を `internal/sync` に置く**: app のユースケースに渡す口 (`OnlineWriter` など) は app が定義している。sync が app を import すると、層の向きが逆になる。

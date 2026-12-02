# ADR 0012: GitHub の提供元は internal/ghsync に置き、Asana は Provider に包み直さない

- 状態: 採用 (Issue #104、方針は #110)
- 日付: 2026-12-02
- ADR 0011 の「GitHub を足すときに、新しいパッケージとして並べるかを決める」を決める
- 設計: `openspec/changes/archive/2026-12-02-github-pr-review/design.md` (6 章)

## 背景

- #104 で、Asana のタスクに結び付いた GitHub の PR のレビューの状態を見られるようにした。GitHub は Asana のほかの、2 つ目の置き場所のサービス (提供元) になる。
- ADR 0011 で、入り口は `*app.Remote` だけを持ち、接続の持ち回りは Remote の中に置いた。Asana の提供元は `internal/sync` (`*sync.Syncer`) で、`app.AsanaPort` として包まれている。
- 置き場所をまたぐ結び付けの表 (`item_links`) の案 (#110) には、#105・#106 で使う列 (`sent`・`mirror` など) も入っていた。

## 決めたこと

1. **GitHub の提供元は新しいパッケージ `internal/ghsync` に置く。** `ghsync.Provider` が `app.Provider` (`Place`・`Sync`・`Details`・`Pull`) を持ち、GitHub の GraphQL のクライアントは `internal/github` (型は `internal/github/model`) に置く。`internal/sync` の名前は変えない。
2. **Asana は `app.Provider` に包み直さない。** Asana は今の `app.AsanaPort` のままで、Remote は Asana の口と提供元の一覧 (今は GitHub だけ) を別に持つ。同期は Asana のあとに提供元を順に回し、提供元の失敗は Asana の結果とエラーを変えない (`SyncResult.Providers` に出す)。
3. **入り口は `internal/github`・`internal/ghsync` を import しない** (archtest)。表示に要る型は `internal/readmodel` と `internal/github/model`、状態の決め方 (印・気にする順) は `internal/domain/pullreq` に置く。
4. **`gh_*` と `item_links` の SQL は store の決まったファイルだけに書く** (`gh*.go`・`links*.go`・`schema.go`、archtest)。`internal/sync` は `gh_*`・`item_links` に触らず、`internal/ghsync` は Asana の表に触らない。Asana の初期化は `gh_*`・`item_links` を消さない。
5. **`item_links` は、使う種類の列だけを足していく。** #104 で入れたのは、PR からタスクへの参照 (`kind = 'ref'`、`origin` が `text`・`manual`、`state` が `active`・`removed`、`actor`) だけ。#105・#106 で要る列と索引は、それを使う変更で `ALTER TABLE … ADD COLUMN` で足す。
6. **ログインの世代 (`gh_state.generation`)** を、ログイン・ログアウト・アカウントの切り替えで進める。提供元は接続したときの世代を覚え、書くトランザクションの中で読み直して違えば何も書かない。古いトークンを持ち続けるプロセスが、消したキャッシュを書き戻さない。

## 理由

- 提供元をパッケージで分けると、GitHub の失敗や上限が Asana の同期の結果に混ざらず、archtest で表とパッケージの境を確かめられる。
- Asana を `Provider` に包み直すと、`internal/sync` の 100 を超えるテストのファイルと、入り口が使う Asana にしかない口 (`Asana()`・`Pusher` など) が動くだけで、振る舞いは変わらない。2 つ目の提供元が要るのは「同期」「詳細」「1 件を取る」だけなので、その口だけを `app.Provider` にした。
- 使い道のない列を先に作ると、設計とレビューが膨らみ (#110)、元に戻せない移行が増える。

## 結果

- 3 つ目の提供元を足すときは、`app.Provider` を持つパッケージを足し、Remote の提供元の一覧に並べる。入り口の配線は変えない。
- Asana も提供元の一覧に入れるか (`AsanaPort` を `Provider` に寄せるか) は、それで何かが簡単になる変更が来たときに決め直す。

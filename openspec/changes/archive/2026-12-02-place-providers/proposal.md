# 入り口を app.Remote に寄せ、置き場所を足す方針を決める (Issue #110、#121)

作りを変える変更 (リファクタ) と、GitHub 連携 (#104〜#106) の土台の方針。画面・CLI・MCP の出力と操作は変えない。**この変更ではスキーマの移行を足さない** (表の変更は、それを使う Issue で入れる。design.md 0 章)。

## なぜ

#107〜#109 で、id の区別 (`gid.Place`)・書き込みの振り分け (`app` の backend)・能力表 (`domain/capability`)・入り口の書き込みの配線は、置き場所ごとに分かれた。ただ、次のものはまだ Asana 1 つを前提にしている。GitHub 連携を足すと、ここが組み合わせの数だけ増えるか、Asana の操作に巻き込まれて GitHub の状態が消える。

- **同期と読み取り**: `internal/sync` の `Syncer` が Asana の取り方・送り方・照合を持ち、入り口 (TUI・CLI・MCP) は読み取り・エラーの型・結果の型のために `*sync.Syncer` と `sync.AsanaAPI` を直接持っている (#121。テストでないファイルで約 100 か所)。提供元を足すと、入り口の配線が提供元の数だけ増える。
- **状態と outbox**: `store/reset.go` は `sync_state` と `outbox` を丸ごと消す。outbox には置き場所の列がない。
- **結び付け**: 「手元から送る」は Asana 専用の列 (`desk_tasks.sent_to`・`maybe_in_asana_since` など) で表している。
- **トークン**: 保存先のキーが 1 つで、ログインを 1 件しか持てない。
- **表示**: readmodel の型は Asana の形に手元の欄を足したもので、別のサービスのものを並べる共通の部分がない。

## 何を変えるか

### この変更で入れるもの

- **入り口は同期の部品を持たない (#121)**: app に `Remote` を置き、入り口は `*app.Remote` を 1 つだけ持つ。Remote は Asana の提供元 1 つを包み、接続とその持ち回り・捨て直し、エラーを置き場所付きで包むこと、Asana にしかない読み取りの口と、app に渡す書き込み・照合の口 (つながらなければ nil) を持つ。同期のエラーの型と結果の型は readmodel に移す。入り口が `internal/sync` を import しないことを archtest で確かめる。
- **出力を固定するテスト**: 書き換えの前に、CLI (`sync --json`・`task send --json` など) と MCP (`sync`・`sync_status`・`send_to_asana`・`get_task`) の出力を偽のサーバーで固定し、書き換えの後も同じであることを確かめる。
- **文書**: ADR には実装するもの (入り口は Remote だけを持つ・`internal/sync` の名前を変えない・範囲を分けた理由) だけを書く。下の「方針だけ決めるもの」は案として design.md に残し、各 Issue の openspec で確かめ直す。#104〜#106 に、design.md のどの章が案かをコメントで引き継ぎ、バックアップの Issue を作る。#121 はこの変更で閉じる。#110 も、引き継ぎを済ませてこの変更で閉じる。

### 方針だけ決めて、使う Issue で入れるもの

| もの | 入れる Issue |
|---|---|
| 置き場所の二択の前提を外す (`route`・`LocalOnly`・backend の選び方・エラーの型)、提供元のポート `Provider` と、`Remote` が提供元を順に回す形、トークンを提供元ごとに保存、`gh_*` の表と archtest の前置きの表、結び付けの表 `item_links` (参照 `ref`) | #104 |
| 表示の共通の部分 (`ItemCore`・`Row`)、置き場所ごとの初期化 | #105 |
| outbox の置き場所の列、置き場所ごとの送信のロック、手元の送る記録を `item_links` に移す、「送る」を「どこからどこへ」に | #106 |
| 移行の前のバックアップ (`VACUUM INTO`) | 新しい Issue (#106 の移行より前) |

詳しくは design.md。

## やらないこと

- 画面・CLI・MCP の出力と操作を変えること。
- `internal/sync` の名前を変える・Asana の提供元を別のパッケージに移すこと (design.md 4 章)。
- 最初から N 個の提供元を想定した登録の仕組み (プラグイン・設定での追加)。
- 使い道のない型・表・列を先に作ること (`Provider` の一般形・`item_links`・outbox の `place`・`ItemCore`)。

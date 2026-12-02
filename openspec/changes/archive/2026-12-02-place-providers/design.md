# 設計: 入り口を app.Remote に寄せ、置き場所を足す方針を決める (Issue #110、#121)

## 言葉

| 言葉 | 意味 |
|---|---|
| 置き場所 (place) | もの (タスク・プロジェクト・コメント・PR など) がある場所。`gid.Place`: `asana`・`desk` (手元)・#104 から `github`。id の前置きで決まる (`PlaceOf`) |
| 提供元 (provider) | 置き場所のうち、外のサービスと同期するもの。`asana` と (#104 から) `github`。手元は提供元を持たない |
| 結び付け (link) | 「ある置き場所の何か」と「別の置き場所の何か」の関係。表 `item_links` の 1 行 (#104 から) |
| 送る (send) | ある置き場所のものを、別の置き場所に作ること。今は手元 → Asana (`send_to_asana`・`task send`・TUI の `u`) だけ。手元の仕様 (local-tasks) の「上げる」と同じ |
| 仮の id | 送り先にまだできていないものの id。Asana は `local:…`。GitHub は `gh:new:…` (#106) |
| バックアップ | 移行の前に取る store.db の複製 (6 章)。結び付けの種類の「写し」(`mirror`) とは別 |

コードの名前: 置き場所は今の `gid.Place`、入り口が持つ口は `app.Remote`、提供元の一般のポートは (#104 から) `app.Provider`。`internal/sync` は「Asana の提供元の実装」として名前を変えずに残す (4 章)。

## 0. 方針と、この変更の範囲

- **使い勝手は変えない。** 画面・CLI (`--json` を含む)・MCP の出力と操作は同じ。書き換えの前に今の出力を固定するテストを足し、書き換えの後も同じであることを確かめる (4 章の「使い勝手が変わらないことの確かめ方」)。
- **2 つ目の本物 (GitHub) を当てはめて形を決める。** 各章の「GitHub を当てはめる」に、#104〜#106 で何を足すかを書く。3 つ目は 9 章で確かめる。
- **使い道のないものを先に作らない。** Asana と手元しかない今、置き場所の列・結び付けの表・提供元の一般のポート・トークンのキー・表示の共通の型は、どれも値が 1 つで、書いても確かめられない。これらは方針 (この文書) だけを決め、使う Issue で入れる。**この変更で実装するのは #121 (4 章) と文書だけで、スキーマは変えない。**
- 方針の章 (1・2・3・5・6・7) は案で、ADR には書かない。入れる Issue の openspec でもう一度確かめ、仕様 (specs) はそのときに書く。この変更の specs には、この変更で確かめられるものだけを書く。

## 1. 結び付けの表 `item_links` (方針。#104 で表を作り、#106 で手元の送る記録を移す)

### 表

```sql
CREATE TABLE item_links (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	kind        TEXT NOT NULL,              -- 'sent' | 'ref' | 'mirror'
	src_place   TEXT NOT NULL,              -- 'desk' | 'asana' | 'github' (gid.Place の名前)
	src_id      TEXT NOT NULL,
	dst_place   TEXT NOT NULL,
	dst_id      TEXT NOT NULL DEFAULT '',   -- '' = 分からない (送れたか分からない・まだ先がない)
	state       TEXT NOT NULL,              -- 下の表
	origin      TEXT NOT NULL DEFAULT '',   -- ref: 'text' | 'manual'
	target      TEXT NOT NULL DEFAULT '',   -- sent/mirror: 送り先の中の行き先の JSON (組ごとの型)
	sent_values TEXT NOT NULL DEFAULT '',   -- sent/mirror: 送った値の JSON
	since       TEXT NOT NULL DEFAULT '',   -- 下の表
	checks      INTEGER NOT NULL DEFAULT 0, -- 照合で探した回数
	sent_at     TEXT NOT NULL DEFAULT '',
	returned_at TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL DEFAULT '',
	updated_at  TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX item_links_sent   ON item_links(src_place, src_id) WHERE kind = 'sent';                -- 1 つのものを送るのは 1 回
CREATE UNIQUE INDEX item_links_mirror ON item_links(src_place, src_id, dst_place) WHERE kind = 'mirror';   -- 置き場所ごとに写しは 1 つ
CREATE UNIQUE INDEX item_links_ref    ON item_links(src_place, src_id, dst_place, dst_id, origin) WHERE kind = 'ref';
CREATE INDEX item_links_dst ON item_links(dst_place, dst_id);
```

- 外部キーと CASCADE は付けない (手元の表と同じ理由)。
- 置き場所は `Place.String()` の名前で持ち、`gid.ParsePlace(name) (Place, bool)` で戻す。知らない名前の行は、どの置き場所の処理も触らない (読み飛ばす)。`Place` の JSON (`local_only` の bool) とは別のもの。
- 条件付きの書き込み (権利を取る) は、部分索引に合わせて `ON CONFLICT(src_place, src_id) WHERE kind = 'sent' DO UPDATE … WHERE state = 'returned'` の形で書く。
- `target`・`sent_values` は `termsafe.Unmarshal` で読む (今の `send_target` と同じ)。
- 書く (INSERT・UPDATE・DELETE) のは `store/links*.go` だけ。読む SQL の断片 (「done でない」など) は `links*.go` の定数にして、`desk*.go`・`results.go` が組み立てに使う (5 章の archtest は「書く」を見る)。

### 種類と状態

| kind | 向き | state と since | 持ち主 (書く・消す) | 入れる Issue |
|---|---|---|---|---|
| `sent` | 送った元 → 送った先 | `sending` (dst_id = 仮の id。手元のプロジェクトは dst_id 空のこともある。since = 送り始め)・`done` (dst_id = 本物。手元のプロジェクトは since = セクションを作る権利の期限)・`maybe` (送れたか分からない。dst_id 空、since = 分からなくなった時刻)・`returned` (戻った。target を残す) | 送るユースケースと、送り先の outbox の付け替え・捨てる処理 | #106 (手元 → Asana を移す) |
| `ref` | 参照した側 (PR) → 参照された側 (Asana のタスク) | `active`・`removed` (利用者が外した。origin `manual` で残し、本文から読んだ同じ組を出さない) | origin `text`: GitHub の提供元 (PR を取るたびに、その PR の `text` の行を入れ直す。GitHub の初期化で消す)。origin `manual`: 利用者 (手で結ぶ・外す。初期化では消さない) | #104 |
| `mirror` | 元 (Asana のタスク) → 写し (GitHub の Issue) | `sent` と同じ | 送るユースケース (#106) | #106 |

- 向きはどの種類も「作った側・書いた側 → 相手」にそろえる (`ref` は PR の本文が書いた参照なので PR が元)。読むときは `LinksOf(ref)` が両向きを返す。
- 送ったコメントは、今と同じく送れたら手元から消し、`sent` の行も同じトランザクションで消す (行を増やし続けない)。
- 照合で「無かった」と決まった `maybe` は `returned` にする。手元のプロジェクトの作成が確かに断られた (`unknown=false`) ときは `returned` にする。
- 手元のものを消すときは、その `sent` の行も同じトランザクションで消し、消したものの書き残し (`desk-deleted.jsonl`) に含める (戻すときに作り直す)。
- 持ち主のいなくなった行: `ref` の `text` は GitHub の初期化で消す。`manual` の相手がキャッシュに無いときは、詳細の画面で「見つからない結び付け」として出し、利用者が外せる (#104)。

### 今の手元の列から移すとき (#106 の移行)

判定は上から順に当て、最初に当たったものにする (同じ行に `returned_at` と `maybe_in_asana_since` が両方入ることがあり、`returned` を先に判定すると `maybe` が消えて二重に送るため)。

| 順 | 手元のタスク (コメントは `returned_at` の列が無いので 1・2・3 だけ) | → state |
|---|---|---|
| 1 | `sent_to LIKE 'local:%'` | `sending` (dst_id = その `local:`) |
| 2 | `sent_to <> ''` | `done` (dst_id = 本物。`returned_at` が残っていればそのまま移す) |
| 3 | `maybe_in_asana_since <> ''` | `maybe` (since = その時刻) |
| 4 | `returned_at <> ''` | `returned` |

| 手元のプロジェクト | → state |
|---|---|
| `sent_to <> ''` | `done` (since = `sending_since`: セクションを作る権利) |
| `sent_to = ''` で `sending_since <> ''` | `sending` (dst_id 空、checks = `send_checks`) |

今の SQL の条件の書き換え (`desk*.go` の 10 か所以上。戻ったものを外さないように):

| 今 | これから |
|---|---|
| `sent_to = ''` (送っていない・途中でない) | `sending`・`done` の `sent` の行が無い (`maybe`・`returned` は含む) |
| `sent_to LIKE 'local:%'` | `sending` |
| `sent_to` が本物 | `done` |
| `maybe_in_asana_since <> ''` | `maybe` |

移すときに一緒に直すもの: 消したものを戻す処理 (`desk_restore.go` の `restore`・`restorePlace`: JSONL の送る記録から `item_links` の行を作る。行があれば触らない。移行の前に書いた JSONL の行も同じ形で読む。JSON の名前 `sent_to` などは残し、結び付けの表から埋める)・書き出し (`DeskExport`)・写す (`desk_copy.go`)・件数 (`desk_tasks.go`)・既定のプロジェクトの判定 (`desk.go`)・戻すときの行き先の書き換え (`ReturnSendTx` に target を変える引数)。テスト: `returned`+`maybe`・`done`+`returned_at`・`done`+`sending_since` (プロジェクト) の移し替え、`maybe` のタスクと送ったプロジェクトを消して戻しても送れない、移行の前の JSONL の行を戻せる。

### store の口 (#104・#106)

```go
type Ref struct{ Place gid.Place; ID string }
ClaimSendTx(tx, kind string, src Ref, dst gid.Place, target, values string, now) (claimed bool, err error)
SetSendingTx(tx, kind string, src Ref, placeholder string) error
RepointTx(tx, place gid.Place, placeholder, real string) ([]Link, error)  // 付け替え: その置き場所の仮の id を、どの種類の行でも src・dst の両方で本物に
ReturnSendTx(tx, dst gid.Place, placeholder, maybeSince, target string, now) ([]Ref, error)
SettleMaybeTx(tx, src Ref, real string) error  // real が空なら returned
ReplaceRefsTx(tx, by Ref, origin string, to []Ref) error
LinksOf(ctx, r Ref) ([]readmodel.Link, error)
```

- **置き場所で絞る**: 付け替え・捨てたときに戻す・照合・初期化での後始末は、その置き場所 (`dst_place`) の行だけに触る。手元 → GitHub で送っている途中の行は、Asana の初期化・Asana の照合で変わらない (テストで確かめる)。
- 仮の id が空 (`dst_id` が空の `sending`・`maybe`) では付け替えで何も探さない。
- 付け替え (`RepointTx`) は置き場所を知るが、元が手元かどうかは知らない。返った行の元が手元なら、手元の後始末 (上げた印にする・コメントを消す・メモに移す) を `desk*.go` が行う。オフラインで作った Asana のタスク (`local:`) を元にした `ref`・`mirror` も、同じ呼び出しで本物に付け替わる。
- 仮の id の対応 (`local:` → 本物) は提供元ごとに持つ。Asana は今の `sync_state` の `gid:` など、GitHub は `gh_state` の `id:` (#106)。仮の id は前置きで置き場所が分かる形にし、ほかの置き場所の形を含めない (`gh:new:…`。`gh:local:…` にすると、`results.go` の `local:` の部分一致の検索に当たる)。

### 「送る」を「どこからどこへ」にする (#106)

```go
type SendInput struct {
	From   string    // 送る元の id
	To     gid.Place // 送り先の置き場所
	Target any       // 送り先の中の行き先。組ごとの型 (手元 → Asana は今の DeskSendTarget)
	Comments, Subtasks, DryRun bool
}
```

- 元の置き場所と送り先の組で送り方を選ぶ (app の中の map 1 つ)。登録のない組は `ErrSendUnsupported`。`returned` の行を別の置き場所に送り直すときは、`ClaimSendTx` が `dst_place` と `target` も書き換える。
- 入り口は今のまま (`send_to_asana`・`task send`・`u` は `To: asana`)。

## 2. 状態の表と outbox を置き場所ごとに分ける (方針。#104・#105・#106)

### 状態は置き場所ごとの表に置く (前置きで分ける)

| 置き場所 | 表 | 初期化で消えるか |
|---|---|---|
| Asana | 今のキャッシュの表 (前置きなし)・`sync_state` | Asana の初期化で消える (今と同じ) |
| 手元 | `desk_*` | 消えない (今と同じ) |
| 結び付け | `item_links` | 1 章の持ち主だけが消す |
| GitHub | `gh_*` (`gh_state` にカーソル・取った時刻・上限の残り・仮の id の対応、`gh_pulls` など) | GitHub の初期化 (#105) で消える。Asana の初期化では消えない |

- `sync_state` に置き場所の列を足す案は採らない (主キーが変わって表を作り直すことになり、中身は Asana のキーだけ)。`ui:*` (画面の状態) は今も初期化で消えている。動かさない。

### outbox に置き場所の列 (#106)

```sql
ALTER TABLE outbox ADD COLUMN place TEXT NOT NULL DEFAULT 'asana';
ALTER TABLE discarded_changes ADD COLUMN place TEXT NOT NULL DEFAULT 'asana';
CREATE INDEX outbox_place ON outbox(place, id);
```

- outbox を置き場所ごとの表に分けない (状態の移り変わり・照合・破棄の記録の仕組みは同じで、分けると二重に持つ)。
- 操作の種類 (`domain/outbox` の `Spec`) に置き場所を持たせ、store は種類と合わない `place` の行を積まない。GitHub の種類の名前には前置きを付ける (`github.add_comment` など。種類の名前は 1 つの名前空間のため)。
- Asana の gid だけを通す許可リスト (`CheckAsanaOnly`) は `place = 'asana'` の行に、GitHub の許可リストは `place = 'github'` の行に当てる。
- 置き場所で絞るもの (キュー全体を読む・数える・消す・戻すもの): `PendingOps`・outbox の件数・`UnsentState`・`UnsentCount`・`RecoverInterruptedOps` (送っている途中の行を pending に戻す。自分のロックの置き場所の行だけ)・`ResetUpTo`・`ResetWithBackup`・`sync_status` の件数。id や種類で置き場所が決まる操作は絞らなくてよい。
- 送る順番は置き場所の中で id の順。置き場所をまたいだ順番は持たず、「仮の id の付け替えを待つ」で表す。

### 初期化と送信のロックは置き場所ごと (#105・#106)

- `ResetUpTo(ctx, place, upTo, now)`。今の `reset` と TUI の `I` は `asana`。消すのは Asana の表と `place = 'asana'` の outbox・破棄の記録。`item_links` は 1 章の決まりで後始末する。
- 送信のロック: Asana は今と同じ `<db>.push.lock` (古いバイナリと同じファイルで排他する)、GitHub は `<db>.push.github.lock`。初期化はその置き場所のロックだけを取る。

### 表に触ってよい場所 (archtest の一般化。#104)

`archtest/desk_test.go` を前置きの表で回す形にする (`tables_test.go`)。

| 表 | 書いてよい場所 | 触ってはいけない場所 |
|---|---|---|
| `desk_*` | `store/desk*.go`・`schema.go` | `internal/sync`・ほかの提供元 |
| `item_links` | `store/links*.go`・`schema.go` (読む断片は 1 章) | `internal/sync`・ほかの提供元 |
| `gh_*` | `store/gh*.go`・`schema.go` | `internal/sync` |
| Asana の表 (schema.go の `CREATE TABLE` から前置きのないものを集める) | 今の場所 | `store/gh*.go`・`internal/ghsync` |

- 前置きの見つけ方は `\b(desk_|gh_)` と表の名前の一覧で判断する (`high_` のような文字列を拾わない)。今の「store と sync の中では前置きを含む文字列をすべて表の名前とみなす」は `desk_` だけに残す。
- 足す検査: `reset.go` の消す表の一覧に、ほかの置き場所の表が出ない。キュー全体を読む上の関数が `place` で絞る (関数の名前で対象を決める)。

## 3. トークンを提供元ごとに保存する (方針。#104)

| 保存先 | Asana (今と同じ) | GitHub |
|---|---|---|
| keychain | サービス `asagao`、ユーザー `default` | サービス `asagao`、ユーザー `github` |
| 1Password | 項目 `asagao` (設定の `item`) | 項目 `asagao-github` (設定の `item` に `-github`) |
| ファイル | `token.json` | `token-github.json` |

- `tokenstore.New(cfg, provider)`。Asana のキーとファイル名は変えないので、移し替えは要らない。旧名 (`asana-tui`) から読む仕組みは Asana だけ。
- `Credentials` の Go の名前を `AccountID` などに変える (保存の形は変えない)。
- `auth login/logout/status/migrate` に `--provider` (既定 `asana`) を足す。`migrate` は提供元ごとに移す。`auth.LoginHelp` は置き場所を取る。

### GitHub のトークンの取り方 (「決めること」の 2)

| 案 | 良いところ | 気になるところ |
|---|---|---|
| A. `gh auth token` を借りる | 設定なしで動く。asagao は保存しない。gh が更新する | gh の既定のトークンは権限が広い (`repo` の書き込みなど)。Projects (v2) には `read:project` (#106 は `project`) が要り、`gh auth refresh -s read:project` を頼む。gh の無い環境では使えない |
| B. asagao の tokenstore に PAT を置く (`auth login --provider github`) | 権限を絞れる (読み取りだけの PAT)。gh が要らない。Asana と同じ保存先・同じ守り | 利用者が PAT を作って貼る手間。期限が来たら作り直す |
| C. 環境変数 (`ASAGAO_GITHUB_TOKEN`) | CI やエージェントで使いやすい | A・B の上に重ねるだけ |

おすすめ: B を基本にし、設定 `github.token = "gh"` のときだけ A を使う。選ぶ順は C → B (または A)。asagao はオフラインのキャッシュと outbox を持ち、#106 で書き込みを足すので、利用者が意図しない広い権限で動かないようにする。

## 4. 同期の口と読み取りのポート (#121。この変更で実装する)

### 今の形

入り口 (TUI・CLI・MCP) は、テストでないファイルの 27 ファイル・約 100 か所で `internal/sync` を使っている。

- `*sync.Syncer` を持つ: TUI の `Deps.LocalSyncer`・`Deps.NewSyncer`、CLI の `Local.Syncer`・`a.syncer`・`onlineSyncer`・`pushConnect`、MCP の `getSyncer`。
- `sync.AsanaAPI` を持つ: CLI の `Wiring.APIClient`・`Local.Syncer`・`StoreOpener`、`asagao api` の `rawAPI`。
- `Syncer` のフィールドを書き換える: `DeferCompleted`・`Progress`・`PullOnly`・`CacheDir`。
- エラーと結果の型・関数: `ErrAccountChanged`・`ErrPushBusy` (中身は readmodel)・`ErrOffline`・`*AttachmentsError`・`*TemplatePlanError`・`InboxUnavailableMessage`・`InboxReadOnlyMessage`・`PickTemplate`・`Result`・`OpenResult`・`PushResult`・`SearchResult`・`Made`・`ProjectInput`。
- 書き込みのポートとして syncer を渡す: `app.Online(clock, syncer)`・`PushNow` の `Pusher`・`DeskChecker`・`DeskProjectAPI`・`DetailsFetcher`。

### これから: app.Remote

入り口は `*app.Remote` を 1 つだけ持つ。接続・接続の持ち回り・捨て直し・エラーの包み方は Remote の中に置く (今 MCP の `getSyncer`・`dropSyncerOn` と TUI の `syncDoneMsg` の 2 か所にある同じ処理をまとめ、#104 で提供元を足すときに入り口をもう一度書き換えないため)。

```go
// internal/app/remote.go

// AsanaPort は Asana の提供元 (今の *sync.Syncer) のうち app が使うもの。Remote の中だけで使い、
// 入り口には渡さない。メソッドの名前と型は今の Syncer のまま。
type AsanaPort interface {
	RunWith(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error)
	Push(ctx context.Context) (readmodel.PushResult, error)
	FetchDetails(ctx context.Context, taskGID string) error
	OpenProject(ctx context.Context, projectGID string, withCompleted bool) (readmodel.OpenResult, error)
	FetchCompleted(ctx context.Context) (readmodel.SyncResult, error)
	AsanaReads     // 読み取り: ゴール・ポートフォリオ・テンプレート・作業時間・ステータス更新・概要・添付・検索・候補・カスタム ID
	OnlineWriter   // すぐ書く: プロジェクトの作成・アーカイブ・メンバー・テンプレートから作る・複製
	DeskChecker    // FindSentTask
	DeskProjectAPI // CreateProjectUnchecked・FindProjectMadeSince・EnsureSections
}

type RemoteConfig struct {
	// Connect はつなぐ。conn は Remote が渡す接続用の ctx (呼び出し元から切り離し、接続の上限だけを付けたもの)。
	// トークンの元 (更新したトークンを保存先に書く) は、作る側 (wire・入り口) が閉じ込めたプロセスの ctx で作る。
	// nil なら接続しない Remote。
	Connect   func(conn context.Context) (AsanaPort, error)
	Offline   AsanaPort          // API の無い Syncer。前に落とした添付を読むためだけに使う (nil なら添付も接続の失敗)
	LoginHelp func(error) string // auth.LoginHelp (app は auth を import しないので渡す)
}

func NewRemote(c RemoteConfig) *Remote // Connect が typed nil を返したら接続の失敗として扱う

// 振る舞いを足すもの
func (r *Remote) Connect(ctx context.Context, p gid.Place) error // つながれば nil (「つながれば取る、だめなら黙って続ける」に使う)
func (r *Remote) Online(p gid.Place) bool                        // つながった口で 1 回でも呼び出しが終わったか (ログインの問題とアカウントの変化で捨てたときを除く)。初めは false。接続を待たない
func (r *Remote) Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error)
func (r *Remote) Details(ctx context.Context, id string) error    // PlaceOf(id) が Asana で、かつ IsServer のときだけ聞く
func (r *Remote) OpenProject(ctx context.Context, id string, withCompleted bool) (readmodel.OpenResult, error)
func (r *Remote) FetchCompleted(ctx context.Context) (readmodel.SyncResult, error)
func (r *Remote) RestrictToPull()                                 // MCP の読み取りだけ。戻せない
func (r *Remote) LoginHelp(err error) (gid.Place, string)         // ログインの案内 (今の auth.LoginHelp の文)

// 入り口と app に渡す口 (どれも Remote の包み。下の「包み」)
func (r *Remote) Asana() AsanaReads                                           // nil を返さない
func (r *Remote) Pusher(ctx context.Context, p gid.Place) (Pusher, error)       // PushNow の connect に
func (r *Remote) Writer(ctx context.Context) (OnlineWriter, error)              // app.Online に
func (r *Remote) Checker(ctx context.Context) (DeskChecker, error)              // Desk.Send・Settle に
func (r *Remote) ProjectAPI(ctx context.Context) (DeskProjectAPI, error)        // Desk.SendProject に
func (r *Remote) Fetcher(ctx context.Context) (DetailsFetcher, error)           // Desk.MoveFromAsana に
```

**接続**
- Remote は接続に成功したら、その口を持っておく。失敗は覚えず、次の呼び出しでまたつなぐ (今の TUI と MCP と同じ。利用者が途中でログインしても再起動は要らない)。
- 同時に呼ばれても接続は 1 回 (今の MCP の `getSyncer` と同じ。1Password の確認が何度も出ないように)。接続中の呼び出しは、その接続を待つ (singleflight)。待つのは `select` で `call` の期限と一緒に待ち、期限が来たら `(nil, ctx.Err())` で抜ける (`sync.Mutex` は取り消せないので使わない)。待つのをやめた後で接続が成功したら、その口は持っておく (正しくつながった口なので)。接続は 1 本だけ走らせ、その ctx は呼び出し元から切り離して接続の上限 (今の TUI の接続の期限と同じ値) だけを付けたもの (`context.WithoutCancel` + `WithTimeout`) にする。最初の呼び出しが期限で抜けても、ほかの呼び出しが待つ接続は取り消されない。上限で失敗したら失敗は覚えず、次の呼び出しで新しくつなぐ (1Password の確認に誰も答えなくても、止まり続けない)。`Connect` が ctx を見なくても、上限で失敗にする (遅れて返った口は捨てる)。取り消し済みの ctx の呼び出しは、接続を始めない。`Remote.Close` は走っている接続を取り消し、それ以降はつながない (CLI はストアを閉じるときに呼ぶ。`op` がコマンドより長く残らないように)。
- 持っている口と `Online` の状態は、接続とは別の短いロック (または `atomic.Pointer`) で読み書きする。`Online`・`LoginHelp` は接続を待たない。TUI は `Update` の中で `Online` を読む (今 `m.syncer == nil` をロックなしで読んでいるのと同じく、画面を止めない)。
- `Online` が true になるのは、つながった口で呼び出しが 1 回終わり、その口を捨てなかったとき (503 などのほかのエラーでも true。今の TUI と同じ。TUI では最初の同期が終わったとき。今 `syncDoneMsg` で `m.syncer` が入るのと同じ時機)。
- 捨てるのは、ログインの問題 (`LoginHelp` が空でない) かアカウントの変化 (`ErrAccountChanged`) のエラー (今の TUI と MCP の条件は同じ) で、エラーを出した口が今持っている口と同じときだけ (遅れて失敗した古い呼び出しが、つなぎ直したばかりの口を捨てないように)。Remote のメソッドで出たエラーだけでなく、下の包みが返したエラーも判定に通す (今の MCP は書き込みの直後の送信のエラーでも捨てている)。
- トークンの元はプロセスが続く間の ctx で作る (今の MCP がサーバーの ctx で接続しているのと同じ。トークンの更新は保存先 (1Password・keychain) を読み書きするので、最初の呼び出しの ctx が終わった後も動くように)。最初の読み込みは接続用の ctx の上限で待つ。今の `auth.TokenSource(ctx, …)` は読み込みと持ち続ける ctx が同じなので、`TokenSource(base, load, …)` に分ける。TUI の Asana の検索が今、期限付きの ctx でできた syncer を持ち続けている問題も、これで直る。
- 入り口の作る `Connect` に、今と同じ接続のしかたを入れる。**CLI の `--dry-run`**: dry-run の store は store.db の写しで、利用者の本物の outbox も入っている。今の `onlineSyncer`・`pushConnect` と同じく、dry-run では `Connect` が `errDryRunSend` を返す (cli が作る)。
- **MCP の読み取りだけ**: 今と同じく mcpserver 自身が守る。起動のときに `s.ReadOnly` なら `r.RestrictToPull()` を呼ぶ。それ以降、`Sync` は呼ぶ側の指定にかかわらず取り込みだけ (`RunWith` は `PullOnly` を `Syncer.PullOnly || o.PullOnly` で決める)、`Pusher` は `ErrPullOnly`、`Writer`・`ProjectAPI` は `(nil, ErrPullOnly)`。テストは cli/mcp.go の本物の配線を通して確かめる。
- TUI は、接続を待つ呼び出し (`Sync`・`Writer` など) を今の `NewSyncer` と同じく `tea.Cmd` の中で呼ぶ (`Update` で待たない)。

**口と nil**
- `Pusher`・`Writer`・`Checker`・`ProjectAPI`・`Fetcher` は `(口, error)` を返す。つながらなければ `(nil, 接続の失敗)` で、口は untyped nil。入り口は、今接続のエラーを先に返している所 (CLI の `project create`・`project send`・`template`・`task move --remove-from-asana`、MCP の手元のプロジェクトを送る、など) では今と同じくそのエラーを返し、今 nil を渡している所では nil を渡す。app はこれまでどおり nil でオフラインを決める (API の無い Syncer を渡すと、nil の判定をすり抜けてパニックするため、渡さない)。
- `Asana()` は nil を返さない。各メソッドは呼ばれたときに接続し、つながらなければ接続の失敗 (今と同じ文) を返す。`DownloadAttachment` だけは、つながらないとき `Offline` の口で前に落としたファイルを読む (今の TUI の `LocalSyncer` と同じ)。
- 「つながれば Asana から取り、だめならキャッシュで黙って続ける」使い方 (CLI の `goal`・`portfolio`・`project show`・`brief`・`task show`・クイック追加の候補など) は、今の `apiClient` の成否と同じく `r.Connect(ctx, gid.PlaceAsana) == nil` で分ける (`Online` は CLI では初め false なので使わない)。

書き込みの口 (`Writer`・`Checker`・`ProjectAPI`・`Fetcher`) に置き場所を足すかは、#104 で GitHub の書き込みを当てはめて決める (今は Asana だけ)。

**包み**
- Remote が返す口は、もとの口のメソッドをすべて持つ包みにする (Pusher の包みは `Push` と `FindSentTask` を持ち、PushNow の `pusher.(DeskChecker)` の確かめが今と同じに当たる)。包みは、エラーを捨て直しの判定に通してから `PlaceError` で包む。
- テスト: 接続しない Remote で `AsanaReads` と各包みの全メソッド (reflect で回す) がパニックせずにエラー。オンラインで書き込んで送ったあと、「送れたか分からない」の手元のタスクに `FindSentTask` が呼ばれる。PushNow の送信が 401 になったあと、ログインし直すと、同期を挟まずに次の PushNow で送れる。期限付きの呼び出しで接続し、その ctx を取り消したあとも、次の呼び出しでトークンの更新と保存ができる。接続が止まっている間 (偽の `Connect` をチャネルで止める) も `Online` がすぐ返り、期限付きの呼び出しは期限どおりに返る。同時の `Sync`・`Details`・`Asana()` と偽のログインのエラーで `-race`。

**エラー**
- Remote と包みが返すエラーは、置き場所を持つ `*readmodel.PlaceError{Place, Err}` で包む。err が nil なら untyped nil を返す。`Error()` は中の文のまま、`Unwrap` で中のエラーを返すので `errors.Is`・`errors.As` (`AttachmentsError` など) は今と同じに当たる。エラーのときも結果はそのまま返す (MCP の `sync` と CLI の `sync --json` は、busy のときも結果を出している)。
- 入り口の対処の案内 (アカウントが変わった・送信中) は、`readmodel.ErrorIn(err, target) (gid.Place, bool)` で置き場所と一緒に調べる。`PlaceError` で包まれていないエラー (初期化の busy など、Remote を通らないもの) にも当たり、そのときの置き場所は `PlaceUnknown`。archtest で、入り口が `ErrAccountChanged`・`ErrPushBusy` を `errors.Is` で直に見ないことを確かめる (#104 で GitHub の `ErrAccountChanged` が Asana の初期化の案内に当たらないようにするため。約 15 か所)。ログインの案内は `r.LoginHelp(err)` で置き場所と一緒に取る (入り口の `auth.LoginHelp`・`ErrNotLoggedIn`・`ErrLoginReplaced` の直の判定を置き場所付きにして archtest の対象に入れるのは、GitHub のログインを足す #104 で行う)。

**同期の指定**
- `readmodel.SyncOptions{ForceFull, DeferCompleted, PullOnly bool; Progress func(format string, args ...any)}`。今は呼ぶ前に `Syncer` のフィールドを書き換えている。
- `(*sync.Syncer).RunWith` は `Syncer` を写さない (`accountOK atomic.Bool` があり、写すと go vet の copylocks で止まり、アカウントの確認を接続ごとに 1 回にしている共有も切れる)。`Puller()`・`Pusher()` で部品を作ってから指定を設定して動かす。テスト: 2 回同期しても `/users/me` は 1 回。
- 送ったものの照合 (`Desk.Settle`) は、今の場所 (TUI の同期が成功した後と `PushNow`) のまま。TUI は今と同じく、同期が成功したときだけ `Checker` を取って照合する。Remote の中に移すと CLI・MCP の同期の後にも照合が増えて振る舞いが変わるので、#104 で提供元をまたぐものと一緒に移す。

**移すもの**: `PickTemplate` は app に、`AttachmentsError`・`TemplatePlanError`・`ErrOffline`・`ErrPullOnly`・`ErrNotSettled`・`ErrRemoteSearchUnavailable`・`ErrCustomIDUnavailable`・受信箱の文言・`Result`・`OpenResult`・`SearchResult` は readmodel に移す。`internal/sync` には同じものを指す別名を残す (sync の中とテストを書き換えないため)。

### 入り口の配線

| 今 | これから |
|---|---|
| TUI `Deps.LocalSyncer()`・`Deps.NewSyncer(ctx)`・`m.syncer` | `Deps.Remote` (起動のときに 1 つ)。`m.syncer == nil`・`online()` は `!r.Online(gid.PlaceAsana)`・`r.Online(…)` |
| CLI `Local.Syncer(api, cfg)`・`a.syncer`・`onlineSyncer`・`pushConnect` | `Local.Remote(cfg, connect)` (cli が dry-run と baseURL を入れた `connect` を作る) |
| CLI の `api, err := a.apiClient(ctx); if err == nil { … }` (つながれば取る) | `if r.Connect(ctx, gid.PlaceAsana) == nil { r.Asana()… }` |
| CLI `Wiring.APIClient` (`sync.AsanaAPI` を返す) | Remote の `Connect` の中に入れる。`asagao api` には `Wiring.RawAPI` (cli の `rawAPI` を返す) を分けて足す |
| MCP `getSyncer`・`dropSyncerOn`・`syncer.PullOnly = s.ReadOnly` | `s.remote` (起動のときに 1 つ、`RestrictToPull`)。捨て直しは Remote の中 |
| `syncer.Run(ctx, full)` と前のフィールドの書き換え | `remote.Sync(ctx, readmodel.SyncOptions{…})` |
| `syncer.FetchDetails`・`OpenProject`・`FetchCompleted` | `remote.Details`・`OpenProject`・`FetchCompleted` |
| `syncer.SearchTasks`・`FetchGoals` など | `remote.Asana().SearchTasks`・`FetchGoals` など |
| `app.Online(clock, syncer)`・PushNow の connect・`DeskChecker`・`DeskProjectAPI`・`DetailsFetcher` に syncer | `remote.Writer(ctx)`・`remote.Pusher(ctx, place)`・`remote.Checker(ctx)`・`remote.ProjectAPI(ctx)`・`remote.Fetcher(ctx)` (エラーの扱いは上の「口と nil」) |
| `errors.Is(err, sync.ErrAccountChanged)` など | `readmodel.ErrorIn(err, readmodel.ErrAccountChanged)` など |

- archtest `TestEntryPointsLeaveSyncToApp`: 入り口 (`tui`・`cli`・`mcpserver`) のテストでないファイルが `internal/sync` を import しない。入り口が `RunWith`・`Push`・`FindSentTask` をセレクタとして使わない (今の `TestEntryPointsWriteAsanaThroughApp` と同じく名前で見る。`Remote` のメソッドの `Push` は持たないので当たらない)。
- 入り口のテストは、今と同じく偽の `AsanaAPI` で `&sync.Syncer{…}` を組み、`app.NewRemote` で包む (テストのファイルは sync を import してよい。今の 103 か所はほぼそのまま)。包む関数を各入り口の `testhelp_test.go` に 1 つ置く。

### 実装で変えたこと (上の案との違い)

- **口を 1 つにまとめた `Port`**: CLI と MCP の多くの場所は、つないだ 1 つの syncer を読み取りにも書き込みにも使っていた。`Remote.Port(ctx) (AsanaOnline, error)` を足し (`AsanaReads`・`OnlineWriter`・`DeskChecker`・`DeskProjectAPI`・`DetailsFetcher`・`Pusher` をすべて持つ包み)、`Writer` などはその一部を返す形にした。`RestrictToPull` の後は、包みの書き込み (`Push`・`CreateProject` など) が `ErrPullOnly` を返す。
- **TUI の `Ready`**: TUI は `Update` の中で「今つながっているか」を見て、つながっていれば Asana に聞く。待たずに今の接続を返す `Remote.Ready(place)` を足した (`Online` は `Ready(place) != nil`)。
- **`NeverConnects`**: TUI が「接続の手段がない (`--offline`)」を見ていた `NewSyncer == nil` の代わり。
- **`RemoteConfig`**: `Connect(ctx)`・`ConnectLimit` (0 なら 2 分)・`Downloaded(cacheDir)` (前に落とした添付)・`LoginHelp`。添付の口は `Offline AsanaPort` でなく、置き場所 (`cacheDir`) を取る関数にした (TUI は自分の `CacheDir` を渡す)。
- **dry-run の守り**: `Connect` が `errDryRunSend` を返すのではなく、今までどおり書き込みの口の手前 (`onlineAsana`・`pushConnect`) に置いた。`git scan --dry-run` はカスタム ID と取り直しのために Asana を読むので、接続を断ると出力が変わるため。
- **`Hold`**: 入り口のテストが、偽の Asana の上の `*sync.Syncer` を「同期の済んだ接続」として渡すためのもの。
- **CLI**: `Wiring.APIClient` は `(base, load, cfg, baseURL)` で `app.AsanaClient` を返し、`Local.Port` (wire.Port) が Asana の提供元を作る。CLI の詳細の取り直しは、今までどおり先に接続を確かめてから `Details` を呼ぶ (ログインしていないときの注記を変えないため)。

### 使い勝手が変わらないことの確かめ方

書き換えの前 (main と同じコード) に、出力を固定するテストを足してから書き換える。

- CLI: httptest の偽の Asana で `sync --json`・`task send --json`・`task show --json`・`goal list --json` の出力を固定する。`task send --dry-run`・`project create --dry-run`・`template … --dry-run` で、偽の Asana に書き込みのリクエストが届かない。 ログインしていないときの `project create`・`project send`・`template`・`task move --remove-from-asana` の文。オフラインの `goal show` に「取れなかった」の注記が出ない。別のプロセスが送っている間の `reset` の文。
- MCP: `sync`・`sync_status`・`send_to_asana`・`get_task`・`list_goals` の出力を固定する。読み取りだけのサーバー (cli/mcp.go の本物の配線) の `sync` が outbox を送らず、`create_project` が書かない。ログインしていない状態の `sync` → ログイン → `sync` で送れる。 ログインしていないときの `send_to_asana` (手元のプロジェクト) の文。
- TUI: 偽の Asana に `DeferCompleted` の同期が届くこと、`Progress` が呼ばれること、アカウントが変わったときに今の案内 (`I` で初期化) が出ること、オフラインで前に落とした添付を開けること。
- 書き換えの後、これらと今ある入り口のテストがすべてそのまま通る。

### Asana の提供元と `internal/sync` の名前

- `*sync.Syncer` が `AsanaPort` を満たす (`RunWith` を足すだけ。ほかは今のメソッド)。`Syncer` の中の部品と部品ごとのポート (`ports.go`) は変えない。
- `internal/sync` の名前は変えない。中身は Asana の提供元そのもので、名前を変えると 29 ファイル・テスト 100 本以上の import と archtest の表が変わり、得るのは名前の正確さだけ。GitHub の提供元は `internal/ghsync` として新しく作る (#104)。

### GitHub を当てはめる (#104 で入れる)

2 つ目ができたら、Remote の中を「提供元を順に回す」形にする。入り口が使う Remote のメソッド (`Sync`・`Details`・`OpenProject`・`Online(place)`・`Asana()`・`Writer` など)・接続の持ち回り・エラーの包みと `ErrorIn` は、この変更で入れた形のまま使えるので、入り口の同期と読み取りの配線は書き換えない。

```go
// internal/app/provider.go (#104)
type Provider interface {
	Place() gid.Place
	Sync(ctx context.Context, o readmodel.SyncOptions) (readmodel.SyncResult, error) // 送る → 照合 → 取る。自分のロックを取る
	Push(ctx context.Context) (readmodel.PushResult, error)
	Details(ctx context.Context, id string) error
}
type Searcher   interface{ Search(ctx context.Context, q readmodel.SearchQuery) (readmodel.SearchResult, error) } // #105
type SentFinder interface{ FindSent(ctx context.Context, l readmodel.SendLink) (string, bool, error) }             // #106

type Remote struct {
	connect []func(ctx context.Context) (Provider, error) // 提供元ごとに遅れて・別々に接続する
	…
}
```

- 今の `RemoteConfig.Connect` を提供元ごとに持つ。提供元ごとに遅れて・別々に接続する。GitHub にログインしていない・`gh auth token` が失敗しても、Asana だけのコマンドは止まらない。`Online(place)` と失敗の理由は提供元ごとに持つ。
- **エラーは置き場所ごと**: `Sync` は提供元ごとの結果 (`[]PlaceSyncResult{Place, Result, Err}`) を返し、まとめたエラーは各提供元のエラーを `PlaceError` で包んで `errors.Join` する。入り口は、対処の案内 (アカウントが変わった → 初期化、ログイン、busy の再試行) を、この変更で入れた `ErrorIn` で置き場所と一緒に選ぶ。接続を捨てるのは Remote の中で、提供元ごと。GitHub の `ErrAccountChanged` で Asana の初期化を勧めない。GitHub だけが busy でも Asana の結果は使う。偽の提供元 2 つでテストする。
- **提供元をまたぐもの**は Remote が順に回したあとに app が行う: (1) 送ったものの照合は、`SentFinder` を持つ提供元ごとに `Sends.Settle(place, finder)` (今の TUI の同期の後 (`tui/desk.go`) と `PushNow` の中の照合を Remote に移す。この 2 か所だけ書き換える)。(2) PR の本文の参照は、GitHub の提供元が `gh_*` に生の参照 (`asana#ENG-123` など) を残し、すべての提供元のあとで app が Asana のキャッシュ (とカスタム ID) で解決して `ReplaceRefsTx` する。Asana がオフラインなら次の同期で解決する。(3) `PushNow` は `WriteResult.Place` で送る提供元と仮の id の対応を選ぶ。
- `sync --json`・MCP の `sync`・`sync_status` の形: Asana は今の形のまま上の段に置き、`providers: [{place, …}]` を足す (#104 の openspec でモックを示す)。

| 持つもの | Asana (今) | GitHub |
|---|---|---|
| 取ってくる | Events API・`modified_since`・全件 | PR は GraphQL の `orderBy: UPDATED_AT` で新しい順に取り、前回より古いものが出たら止める。Projects (v2) の Item は更新順に並べられないため全件を取り直し、消えたものを片付ける (#105 の openspec で確かめる) |
| カーソル | `sync_state` の `events:<project>` など | `gh_state` の `pulls:<repo>` など |
| 上限 | `asana.Client.Limiter`・429 の Retry-After | GraphQL の 1 時間あたりの点数 (`rateLimit.remaining`) を `gh_state` に残し、少なければ次の同期に回す。secondary rate limit は書き込みの間を空ける (#106) |
| 送信待ち | outbox の `place = 'asana'` | outbox の `place = 'github'` (#106) |
| 照合 | `reconcile.go`・`FindSentTask` | `FindSent` (#106) |
| アカウントの確認 | `me_gid` | `gh_state` の `viewer_id` |
| 排他 | `<db>.push.lock` | `<db>.push.github.lock` |

## 5. 表示の共通の部分 (方針。#105)

```go
// internal/readmodel/item.go (#105)
type ItemCore struct {
	ID         string
	Place      gid.Place
	Name       string
	Completed  bool         // Asana: 完了。GitHub: Closed・Merged・Status が完了の列
	DueOn      string
	Assignee   *UserRef
	ParentID   string
	Container  ContainerRef // Asana: プロジェクト (とセクション)。GitHub: Project (と Status)
	ModifiedAt time.Time
}
type Row interface{ Core() ItemCore }
func (t TaskSummary) Core() ItemCore // 今の欄から作る
```

- 今の `TaskSummary` の欄の並びと JSON の名前は変えない (`ItemCore` を埋め込むと JSON のキーの順が変わるので、埋め込まずに `Core()` で写す)。
- 一覧を並べる・絞り込む・グループ分けする関数は `Row` を受け取る形にする。詳細の画面だけ置き場所ごとに描き分ける。
- `mirror` で結んだ Asana のタスクと GitHub の Issue が、まとめた一覧に 2 回出ないよう、`LinksOf` で重ねて出す (#105 で決める)。
- `Place` の JSON は今の `local_only` (bool) のまま。GitHub のものは `"place": "github"` を足して表す。
- Asana のカスタムフィールド・GitHub の Iteration など、提供元に固有のものはそれぞれの型 (`TaskSummary`・`GHItemSummary`) に持たせる。
- #104 では一覧に GitHub のものは混ざらない (Asana のタスクの行に PR の印を出すだけ。`LinksOf` と `gh_pulls` から作る `PRBadge` で足りる)。

## 6. 移行の前のバックアップ (方針。新しい Issue で、#106 の移行より前に入れる)

#106 の移行 (手元の列を消す) は元に戻せない。その前に、移行を当てる前の store.db を残す仕組みを入れる。

- `store.Open` は、既にある store.db (版が 1 以上で最新より古い) に移行を当てる前に、DB のフォルダの `backups/` に写す。
- **同時に開くとき**: 版を読んで古いと分かったときだけ、`<db>.migrate.lock` (開くための、待つ形の flock。push のロックとは別のファイル) を取り、その中で「版を読み直す → まだ古ければ写す → 移行」を行う。最新ならロックを取らない。2 つのプロセスが同時に開いても、写すのも移行も 1 回だけ。大きな DB の `VACUUM INTO` は時間がかかるので、待ちきれなかったら (上限 60 秒) 版を読み直し、ほかのプロセスが移行を済ませていればそのまま開き、済んでいなければエラーにする。
- **書き方**: 写し先は `O_CREATE|O_EXCL`・0600 で空のファイルを先に作り、`VACUUM INTO ?` (パスはバインドする) で書く。失敗したら途中のファイルを消す。フォルダは 0700 にし、既にあるフォルダも chmod する。
- **名前**: `store-v027-20261202T150405.000000000Z.db` (版は 3 桁の 0 埋め、時刻は `:` を使わない UTC。Windows でも使える)。古いものを消すのは `store-v*.db` だけで、新しい 3 つを残す (`desk-deleted.jsonl` などには触らない)。
- **取れないとき** (「決めること」の 3、ユーザーが決めた): 同期し直せば戻るデータ (Asana のキャッシュ) だけなら、注意を出して移行を続ける。手元だけのデータ (`desk_*` に行がある) や未送信の outbox (送っていない行がある) があるときは、同期では戻らないので移行を当てずにエラーで止める。止めたときのメッセージは stderr に出し、MCP サーバーではログにも書く。空きを作るか、`ASAGAO_SKIP_MIGRATION_BACKUP=1` で飛ばせることを書く。
- **元に戻す**: 利用者が古いバイナリに戻し、写しを `store.db` に置き換える (写してからの変更は失う)。手順は docs/setup.md に書く。
- **古いプロセス**: 移行の前から動いているプロセス (長く動く MCP サーバー) は、移行の後も古い列を読み書きする。列を残すと、古いプロセスが送っている途中のタスクをもう一度送るおそれがあるため、#106 では列を消す。消すと、古いプロセスの手元の読み書きと、すべてのタスク作成・コメントの付け替え (`replaceLocalTaskGID` が手元の後始末を呼ぶため) が SQL のエラーになり、作成は「送れたか分からない」(照合待ち) になる。照合で二重にはならないが、そのプロセスの同期は再起動まで同じところで失敗する。docs/sync.md に「更新したら MCP サーバーを再起動する」を書き、移行の後に古い SQL で付け替えに失敗した作成を新しいプロセスが照合して二重にしないことをテストで確かめる。#106 より前のバイナリは、GitHub の outbox の行 (知らない種類) を送らずに残し、送っている途中の行を照合待ちに戻すだけなので、二重にはならない。

## 7. 置き場所の二択の前提を外す (方針。#104)

今の app は「手元か、それ以外は Asana」の二択で書かれている。GitHub (読み取りだけ、`OpSend` なし) を能力表に足す前に直す。

| 今 | #104 で |
|---|---|
| `app.route` (desk か Asana か) | `gid.PlaceOf` をそのまま使う。書き込みの backend を持たない置き場所 (GitHub の読み取りの段階) への書き込みは `ErrReadOnlyPlace` で断る。知らない形の id (`PlaceUnknown`) のエラーは、今の許可リストのエラー (`ErrNotAsanaInOutbox`) から知らない id 用のエラーに変わる (#107 のテストを意図して直す) |
| `LocalOnly(g) = !Can(OpSend)` | `PlaceOf(g) == PlaceDesk` (手元だけかどうかは送れるかどうかではなく、置き場所で決める)。`WriteResult.LocalOnly` も同じ |
| 3 つの `backend()` の if/else、`Online` の `isDesk` | `map[gid.Place]…` で選び、無ければ `ErrReadOnlyPlace` |
| `refuseFields` が `DeskUnsupportedError` を返す | `UnsupportedFieldsError{Place, What, GID, Fields}`。手元のときの文は今と同じ |
| `Place` の JSON は `local_only` の bool | そのまま。GitHub は 5 章の `place` で表す |

テスト: 「`OpSend` を持たない、手元でない置き場所の id は `LocalOnly` でない」「GitHub の id への書き込みは `ErrReadOnlyPlace` で、Asana の outbox にも手元にも書かない」。

## 8. 段階分け

| 段 | 内容 | Issue |
|---|---|---|
| 1 | 出力を固定するテスト (4 章の確かめ方) を、書き換えの前のコードに足す | この変更 |
| 2 | readmodel に結果とエラーの型を移す (sync に別名)・`app.PickTemplate` | この変更 |
| 3 | `app.AsanaPort`・`app.Remote` (接続の持ち回り・nil を返す口・`RestrictToPull`)・`readmodel.SyncOptions`・`PlaceError`・`ErrorIn`、`(*sync.Syncer).RunWith`、wire の組み立て | この変更 |
| 4 | TUI・CLI・MCP を Remote に書き換え (dry-run の `Connect`、MCP の `RestrictToPull`)、`Wiring.RawAPI`、archtest `TestEntryPointsLeaveSyncToApp` | この変更 (#121 を閉じる) |
| 5 | ADR 0011 (実装したものだけ: 入り口は Remote だけを持つ・`internal/sync` の名前を変えない・範囲を分けた理由)・context-map・glossary・architecture・CLAUDE.md のパッケージの表。#104〜#106 に案の章をコメントで引き継ぎ、バックアップの Issue を作る | この変更 (#110 を閉じる) |
| — | 7 章・`Provider` と順に回す Remote・トークン・`gh_*` と archtest の前置きの表・`item_links` (`ref`) | #104 |
| — | 5 章・置き場所ごとの初期化 | #105 |
| — | outbox の `place`・置き場所ごとのロック・手元の送る記録の移し替え・送るの組・`mirror`・`SentFinder` | #106 |
| — | 6 章 (移行の前のバックアップ) | 新しい Issue (#106 より前) |

各段は `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。1 を先に入れて、2〜4 の間ずっと同じ出力であることを確かめる。

## 9. 3 つ目の提供元を足すとき (例: Linear)

GitHub を足し終えた形 (#104〜#106 の後) で、3 つ目に足すもの:

1. `gid`: 前置き (`lin:`) と `Place` の値、`PlaceOf`・`ParsePlace` の 1 行。仮の id の形 (`lin:new:…`)。
2. `capability`: 表を 1 つ。
3. app: 書き込むなら backend の map に 1 つ (7 章)。送れるなら送る組の表に 1 行と送り方 (1 章)。
4. store: `lin_*` の表・`store/lin*.go`・初期化の表の一覧、archtest の前置きの表に 1 行。仮の id の対応はその提供元の `lin_state`。
5. 提供元: `internal/linsync` が `Provider` (と、持つなら `Searcher`・`SentFinder`) を満たし、wire で Remote の `connect` に 1 つ足す。
6. トークン: `tokenstore.New(cfg, "linear")` と `auth … --provider linear`。`LoginHelp` の文。
7. outbox: 書き込むなら種類の `Spec` (前置き `linear.`)・許可リスト・`ui/format` の操作の説明。
8. readmodel: 一覧に混ぜるなら `Core()` を持つ型と詳細の画面 (`Row` の形は #105 で確かめ直す)。

入り口に足すもの: 置き場所ごとの初期化の指定 (`asagao reset` の置き場所・TUI の初期化のキー)、左の一覧の提供元の欄、`auth` の `--provider`。

変えなくてよいもの: Remote の回し方とエラーの扱い、`item_links` (置き場所は名前)、outbox の状態の移り変わり、初期化の仕組み (置き場所を受け取る)、同期・詳細・読み取りの配線 (Remote を持つだけ)、一覧の並べ方 (`Row`)。

## 10. 決めること

1. **この変更で実装する範囲** (決定: おすすめのとおり): おすすめは「#121 (4 章) と文書だけ。ほかは方針として決め、使う Issue で入れる」(使い道のない列・表を先に作らず、元に戻せない移行を GitHub の送るが要る #106 まで延ばせる)。ほかの案は「Issue #110 の本文どおり、結び付けの表・outbox の置き場所の列・トークン・バックアップもこの変更で入れる」(土台が先にそろうが、値が 1 つの列や確かめられない口を作り、移行で手元の送る記録を移す危うい作業を今行う)。
2. **GitHub のトークンの取り方** (#104。決定: おすすめのとおり): おすすめは「tokenstore の PAT を基本、設定で `gh auth token` を借りることもできる」。ほかは「`gh auth token` を既定にする」(手軽だが権限が広い)。
3. **移行の前のバックアップを取れないとき** (決定): Asana のキャッシュだけなら注意を出して続ける。手元だけのデータや未送信の outbox があるときは止める (環境変数で飛ばせる)。

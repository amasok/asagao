# 設計: Asana の版数 (Issue #283)

## 1. 決めたこと

| 問い | 決めたこと | 理由 |
|---|---|---|
| 置き場所 | `desk_meta` の行 `asana_rev` (数) と `asana_rev_by` (`<トークン>:<始まりの版数>`)。移行なし | `sync_state` は初期化 (`store.Reset`) で消える。`desk_meta` は消えず、`desk_meta.rev` と 1 回で読める |
| 上げる場面 | 2 章の表。同期 1 回・送信 1 回・書き込みのトランザクション 1 つにつき、少なくとも 1 回 (回数に意味は無い) | 行ごとには上げない (全件の取り直しで数千回にしない) |
| 二重の読み直し | 上げたプロセスのトークンを残し、TUI は「前に見たあと、自分だけが上げた」なら読み直さない (3 章) | 自分の同期・書き込みは、その操作のあとに今も読み直している |
| 読み直す範囲 | サイドバー・一覧・開いている詳細・未送信の数 (4 章) | 同期が終わったとき (`onSyncDone`) の読み直しと同じ。Asana にはつながない |
| #279 | 使わない (5 章) | 記録の表の `MAX(id)` のほうが細かい |

## 2. 上げる場面

| 入口 | いつ上げるか |
|---|---|
| `Puller.run` (同期。取り込むだけを含む) | 送信の錠を取れたら、終わりに 1 回 (`defer`。失敗・途中で止めたときも。途中まで書いているため)。錠を取れない (`ErrPushBusy`) ときは上げない |
| `Pusher.Push` (CLI・MCP の書き込みのすぐあとの送信、TUI の送信) | 錠を取れたら、終わりに 1 回 (`defer`。エラーでも。途中まで送った分・`MarkOpVerify` にした分があるため) |
| `Puller.FetchCompleted`・`Puller.OpenProject` | キャッシュに書いたとき 1 回 |
| Asana に直に送ってからキャッシュに書く入口: `sync.Projects` (`CreateProject`・`SetProjectArchived`・`SetProjectMembers`)、`sync.Templates` (`InstantiateTask`・`InstantiateProject`・`DuplicateProject`) | キャッシュに書いたあと 1 回 |
| outbox を変える store の関数 (`saveOp` を通る積む・まとめる書き込み、`discardOpTx` (`DiscardOp`・`DiscardApproval` の両方が通る)・`ResolveKeepLocal`・`RetryOp`) | そのトランザクションの中で。`audit.IsInternal(ctx)` (同期・送信の中の書き直し) では上げない (送信・同期の 1 回にまとめる)。`place` (Asana・GitHub) は問わない (outbox の数の表示も変わるため) |
| `store.Reset`・`ResetUpTo` | そのトランザクションの中で 1 回 |

- `defer` で上げるときは `context.WithoutCancel(ctx)` を使う (Ctrl-C で止めた同期でも上げる)。上げるのに失敗しても、同期・送信の結果は変えない (次に上げたときに読み直される)。
- 上げないもの: 詳細を開いたときの 1 件の取得 (`FetchDetails`)・リモート検索で入ったもの・GitHub の同期 (`ghsync` の取り込み)・TUI の画面の配置 (`ui:*`)。`FetchDetails` は詳細を動かすたびに走るので、上げると読み直しが増える。次の同期で上がる。
- 同期の中の送信は `pushLocked` で、`Push` を通らないので、同期 1 回で 1 回だけ上がる。
- 1 つのトランザクションで `saveOp` を何回も呼ぶ所 (`field_ops.go` など) や、TUI の一括の変更 (印を付けた 10 件) では何回も上がる。害は無く、3 章で自分の分として扱う。

## 3. 二重に読み直さない

- プロセスごとのトークン: store を開いたときに 1 つ決める (`crypto/rand` の 8 バイトの 16 進)。同じプロセスで開き直しても同じ値 (パッケージの変数)。
- 上げ方 (同じトランザクションの中、1 文ずつ):
  1. `asana_rev` を 1 増やす (`INSERT … ON CONFLICT DO UPDATE … RETURNING value`。返るのは増やしたあとの値 `new`、行が無ければ 1)。`old = new − 1`。
  2. `asana_rev_by` を読む。トークンが自分なら、そのまま (始まりを保つ)。違う・無い・形が壊れているなら `<自分>:<old>` にする。
- コミットと一緒に書くので、取り消されたトランザクションは何も残さない (ほかのプロセスの分を自分の分と見誤らない)。
- TUI の判定: 前に覚えた版数 `known`、新しく読んだ `rev`・`by=<t>:<start>` について、`rev != known` のとき
  - `t` が自分で `start <= known` なら、`known` のあとは自分だけが上げた → 覚え直すだけで読み直さない。
  - それ以外は読み直す (ほかのプロセスが上げた分を含む)。`asana_rev_by` が無い・形が壊れているときも、ほかの分として読み直す。
- 起動のとき (`known` が無い) の最初の読みでは、1 回だけ `reloadAsana` をする (`Init` の読み込みと最初の読みのあいだに、ほかのプロセスが上げた分を落とさないため。手元の読みだけなので軽い)。版数が減った (store を替えた・`desk_meta` の行を消した) ときは読み直す。
- 自分の操作のあとの読み直しは今のまま (同期は `onSyncDone`、書き込みはその操作のあと)。ただし `onSyncDone` は今、成功したときだけ読み直すので、**錠を取れたのに失敗した同期 (`ErrPushBusy` 以外のエラー) でも** `loadScopes`・`loadTasks`・`loadDetail` をするよう変える (途中まで書いたキャッシュを、同期した TUI 自身にも出す)。自分の送信がキャッシュを書き直した分 (gid の付け替え) を今も読み直さない操作は、今と同じで変えない。

## 4. TUI の読み方

- `deskTickMsg` で、今の `readDeskRev` を `readRevs` に替える。1 回の `SELECT key, value FROM desk_meta WHERE key IN ('rev','asana_rev','asana_rev_by')` で両方を読む (`Query.Revs`。ローカルが無い (`q.Desk == nil`) ときも Asana の分は読む)。
- ローカルの版数の扱い (`reloadDesk`) は今のまま。
- Asana の版数がほかのプロセスで変わったら `reloadAsana`: `loadScopes`・`loadTasks`・`loadOutbox`、詳細を開いていれば `loadDetail(gid)`。`debounceDetail`・`prefetchTemplates` (Asana につなぐもの) は呼ばない。
- 両方が変わったら、`reloadAsana` に `reloadDesk` の残り (`overlayAnchor` の読み直し) を足し、`loadScopes`・`loadTasks` を 2 回呼ばない。
- 重さ: 読み直しは手元の SQLite だけで、`onSyncDone` と同じ量。ほかのプロセスの同期 1 回 (5 分ごと) と、CLI・MCP の書き込み 1 回につき 1 回。2 秒に 1 回より多くはならない。
- 文字入力 (プロンプト・エディタ) の途中でも、今の同期の終わりと同じく読み直す (入力の欄は一覧の読み直しで消えない)。フッターの知らせは出さない (5 分ごとに出るとうるさい)。

## 5. #279 (`watch --jsonl`) との関係

- 段 1 はローカルだけで、`desk_meta.rev` を読む。変えない。
- 段 2 は `asana_changes` の `MAX(id)` を読む。`asana_rev` は「自分の担当のタスクの変化」より広く上がる (書き込み・同期のたび) ので、関門にすると空の読みが増えるだけ。使わない。
- 読むなら同じ `desk_meta` の 1 文に足せる (行を足すだけ)。決めた形を変えずに後から使える。

## 6. テスト

- store: 上げ方の 2 段 (自分が続けて上げると始まりを保つ、ほかが挟まると始まりが変わる、`asana_rev_by` が壊れていても書ける)、取り消したトランザクションで何も変わらない、`audit.Internal` の `saveOp` で上がらない、`Reset`・`DiscardApproval` で上がる。
- sync: 錠を取れた同期で 1 回だけ上がる (中の送信・outbox の書き直しで増えない)、`ErrPushBusy` で上がらない、途中で失敗しても・context を止めても上がる、送信の途中でエラーになった `Push` でも上がる、`CreateProject`・`InstantiateTask` で上がる。
- TUI: 起動の最初の読みで 1 回読み直す、失敗した自分の同期のあとに読み直す、ほかのトークンで上がったら一覧と詳細を読み直す、自分のトークンだけなら読み直さない、自分のあとにほかが挟まったら読み直す、両方の版数が変わっても `loadTasks` は 1 回。

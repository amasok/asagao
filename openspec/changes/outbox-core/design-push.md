# 設計: push の 1 件 (段 3)

対象は `internal/sync/push.go` の `pushEntry`・`handleOutcome`・`withdraw*` と、`approval_send.go` の `isApprovalStop`。`batch.go` の `pushBatch` と `push_only.go` は、呼び方だけ合わせる。`ghsync` は触らない。

## 1. 今の形

`pushEntry` は 1 つのループの中で、読み直し → 送れるかの確かめ → `BeginSend` → 照合 (9 とおりの `switch`) → `CountAttempt` → 送信 → 承認の止め方 → 結果 → 承認の後始末 を行う。読みにくさの元は 2 つ。

- `reconcile` が `(outcome, match, error)` を返し、組み合わせの意味が、呼ぶ側の `switch` の順番だけで決まる。
- 「Asana が受けないので一部を取り下げて送り直す」が 5 つの型 (`customTypeWithdrawn`・`milestoneWithdrawn`・`startOnWithdrawn`・`fieldsWithdrawn`・`fieldBeforeChanged`) にあり、`handleOutcome` と `isApprovalStop` の 2 か所で並べている。片方に足し忘れると、**承認した中身を書き換えて送る**。

## 2. 直したあとの形

### 2.1 段

置く場所は `internal/sync/push_entry.go` (新規)。引数の `verified`・`res`・`drops` を 1 つにまとめる。

```go
type entryPass struct {
	s        *Pusher
	res      *PushResult
	drops    *dropState
	verified map[int64]bool
}

func (p *entryPass) entry(ctx context.Context, snapshot outbox.Op, first int) error          // ループ。段数の上限はここ
func (p *entryPass) begin(ctx context.Context, id int64) (*outbox.Op, next, error)           // 読み直しから BeginSend まで
func (p *entryPass) look(ctx context.Context, op outbox.Op, follow bool) (next, error)       // verify の行だけ
func (p *entryPass) send(ctx context.Context, op outbox.Op, follow bool) (next, error)       // CountAttempt から承認の後始末まで

type next int // nextDone (この行は終わり)・nextAgain (もう 1 回)・nextSend (先へ進む)
```

`begin` の中の順番は変えない。順番に意味がある。

1. 読み直す。
2. pending でない、または今回もう照合した行はやめる。
3. この版で読めない行は置く (`holdUnreadable`)。
4. Asana に出してはいけない gid は失敗にする (`CheckAsanaOnly`)。読めない行の gid は信用できないので、3 のあと。
5. 作成を待つ (`waitsForCreate`)。
6. 承認を確かめる (`checkApproved`)。
7. `BeginSend`。
8. **足す**: もう一度読む。行が無いか、もう sending でなければ `nextDone` (送っている間に捨てられた・承認が止まった)。payload・base・種類・対象が 1〜6 で確かめたものと違えば、送らずに戻して `nextAgain`。

8 は動きを**変える**。今は 1 と 7 の間に利用者の編集がその行に畳み込まれると、変わる前の中身を送り、成功すると行を消すので、あとの編集が失われる (コードを読んだだけで、再現はまだ。`pushBatch` は同じ理由で、もう読み直している)。承認が止まって `nextDone` になった行には `sent_at` が残り、人はその行を直せない (送ったかもしれない行と同じ扱い。安全な側なので、そのまま)。戻すときは、`BeginSend` が入れた `sent_at` も前の値に戻す (store に `CancelSend(ctx, id, sentAt)` を足す。Event は `Release`)。残すと「届いたかもしれない行」と見なされ、承認が止まったときに直すことも外すこともできなくなる。承認の行でも同じで、確かめていない中身は送らない。段数の上限 (4 回) の中で数えるので、編集が続いても止まる。

### 2.2 照合の結果の型

```go
type lookKind int
const (
	lookAmbiguous lookKind = iota // 候補が複数: 失敗にして利用者に。ゼロ値は送らない側
	lookMissing                   // 無い: ClearVerify して送る
	lookFound                     // 届いていた
	lookFoundPart                 // 届いていたが開始日が無い (*startOnIgnored)
	lookTooEarly                  // まだ見えないだけかもしれない: verify のまま
	lookGone                      // 404: dropGone
	lookLoggedOut                 // 401: verify のまま、push を止める
	lookRefused                   // ほかの 4xx: 失敗
	lookUnknown                   // 5xx・通信断・429: verify のまま。通信断と 429 は push を止める
)
type lookResult struct { kind lookKind; out outcome; err error }

func lookOf(out outcome, m match, err error) lookResult // 純粋。今の switch の順番を 1 回だけ書く
```

`lookMissing` で `ClearVerify` が消せなかったら、照合の間に承認が止まっているので送らず `nextDone` にする (design-state.md 2.3 の 9。`PushStore` の `ClearVerify` は `(bool, error)` を返す形に、段 2a で変え、送らない判定もそこで今の `pushEntry` に足す)。

`reconcile` と `find` は変えず、`look` が `lookOf(s.reconcile(…))` で受ける。`lookMissing` になるのは「エラーが無く `notFound`」のときだけで、知らない `match` は `lookAmbiguous` にする (今は知らない値が「送る」になる。今ある値では動きは同じ)。

### 2.3 取り下げのインターフェース

```go
// withdrawal は、送る中身の一部を取り下げて送り直す結果。承認の行では取り下げず、承認を止める。
type withdrawal interface {
	error
	approvalReason() string
	withdraw(ctx context.Context, p *entryPass, op outbox.Op) (again bool, err error)
}
```

- 5 つの型が実装する。`handleOutcome` の 5 つの `case` と、`isApprovalStop` の 5 つの型の並びが、それぞれ 1 つになる。
- `withdraw` を呼ぶのは 1 か所だけにし、その関数が `op.ApprovalID` を見て、承認の行なら `withdraw` を呼ばずに「`ReleaseNotSent` で戻し、承認を held にし、push は続ける」(今の `isApprovalStop` のあとと同じ) に進む。止めるか取り下げるかの分かれ道が 1 か所だけになる。
- 実装しないもの: `startOnIgnored` (もう届いている)、`fieldWaits` (送っていないので待つ)、`approvalHeld` (承認の側の止め方)。型のコメントに理由を書く。
- `startOnWithdrawn` は元のエラーを `Unwrap` する。今と同じく、通信断・429・401・404・読めない・待つ の判定を先にし、取り下げはそのあとに見る。
- 理由の文は今と同じ (`fieldsWithdrawn` は `tApvCreateFields`、ほかは `tApvPartly`)。
- `fieldBeforeChanged` は、返す前に store が行を片付けている。`withdraw` は結果に足すだけ、とコメントに書く。

### 2.4 変えないこと

- 判定の順番、`context.WithoutCancel` を使う所、`PushResult` の数え方、監査の理由の符号。
- 送らなかったとき (照合で終わったとき) も承認の後始末 (`afterApprovedSend`) を呼ぶこと。行が `sent` でなければ何もしない。
- まとめて既読にする `sendAlong` を、承認の行では使わないこと。

## 3. テスト

1. design.md 3 章の 3 の総当たりを、今のコードに先に足す。
2. `lookOf` の表 (エラーと `match` の組の全部)。
3. `withdrawal`: `internal/sync` の `Withdrawn` で終わる型と `fieldBeforeChanged` が、全部 `withdrawal` を実装していること。承認の行で 5 つのそれぞれが起きる答えを偽 Asana が返し、2 回目の書き込みが無いこと。`fieldBeforeChanged` のほかは、承認が held で payload が 1 バイトも変わらない。`fieldBeforeChanged` は store が行を先に片付けるので、今の結果をそのまま固定する。
4. 2.1 の 8: `BeginSend` の直前に同じ行へ編集を入れる (`PushStore` を包んだ偽物で差し込む)。送られるのは編集のあとの中身で、1 回だけ。承認の行なら、payload を書き換えると送られず held。

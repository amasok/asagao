# 設計: 状態の型・選ぶ条件・移り変わりの表 (段 1・2a・2b)

## 1. 行を選ぶ条件 (段 1)

### 1.1 今の形

`outbox.Op.State` は `string`。store の SQL に状態の文字列が直接書かれている。

| 名前 (新) | 入る状態 | 今の書き方 | 今の場所 (`internal/store`) |
|---|---|---|---|
| `Reapplied` 取り込んだ値の上に当て直す | pending・sending・conflict・awaiting_approval | `NOT IN ('failed','sent')` | outbox_local.go (777)、customfields.go (1139)、relations.go (130)、tags.go (223)、dependencies.go (114)、taskops.go (431)、order.go (238・265)、sections.go (75)、my_sections.go (167)、comment_edits.go (363・411)、read.go (520)、notifications.go (177・203・368)、project_brief.go (160)、project_fields.go (132)、time_entries.go (372)、tag_ops.go (237)、field_ops.go (530)、approvals_edit_objects.go (433)、approvals_stack.go (95) |
| `Undelivered` まだ届いていない | sent 以外 | `<> 'sent'`、`<> ?` | taskops.go (52・83・115)、field_ops.go (139・558・682)、time_entries.go (226)、project_fields.go (350・351)、desk_placed.go (90・124)、dependencies.go (234)、parent_moves.go (41・248・418)、outbox.go (72)、gh_outbox.go (216)、approvals_stack.go (57・125)、approvals_edit.go (452・464)、approvals_edit_rows.go (42)、approvals_edit_fields.go (176・409)、approvals_send.go (370) |
| `Waiting` 送信を待つ・送信中と数える | pending・sending | `IN ('pending','sending')` | outbox.go (138・147)、gh_outbox.go (224) |
| `Marked` 一覧で未送信の印を付ける | pending・sending・conflict・failed | `NOT IN ('awaiting_approval','sent')` | read.go (64) |
| `Overlaid` 欄の今の値として重ねる | pending・sending・conflict | `IN ('pending','conflict','sending')` | customfields.go (841・857)、gh_outbox.go (329) |
| `Foldable` あとの変更を合わせてよい | pending・conflict | `stateIn(ctx, "'pending', 'conflict'")` | outbox.go (450) ほか `stateIn` の呼び出し |
| `NotSending` 送信中でない | sending 以外 | `<> 'sending'` | notifications.go (80)、comment_edits.go (496) |

1 か所か 2 か所でだけ使う組 (pending だけ、pending と failed: comment_edits.go (117・199)、time_entries.go (142)、field_ops.go (484)) は、名前を付けず `StateSet{…}` をその場で書いて渡す。section_ops.go (366) の「失敗した作成も当て直す」は、作成だけの例外としてその関数に理由を書いて残す。

### 1.2 直したあとの形

`internal/domain/outbox/state.go` (新規):

```go
type State string // StatePending … StateSent の 6 つ。値の文字列は変えない

var States = []State{…} // 全部 (テストが漏れを見る)

type StateSet []State // 上の表の 7 つを、この型の変数で置く
var Reapplied = StateSet{StatePending, StateSending, StateConflict, StateAwaitingApproval}

func (s StateSet) Has(st State) bool
```

- 集合は入る状態を**並べて**書く (「〜以外」で書かない)。状態を足したら、`States` × 集合の表のテストが落ち、どれに入れるかを決めることになる。
- `Op.State` を `State` にする。DB と JSON の文字列は同じ。`app.StateError`・`format.OpStateLabel` も `State` を受ける。

`internal/store/outbox_states.go` (新規) だけが SQL の断片を作る:

```go
func stateSQL(col string, s outbox.StateSet) string // "o.state IN ('pending', …)"。値は定数だけなので埋め込んでよい
```

`stateIn(ctx, …)` は集合を受け、承認待ちに積むときは awaiting_approval だけを見る今の動きを保つ。Go の側の `op.State == …` は、集合に当たるところだけ `Has` にする。TUI の表示の `switch` は型が変わるだけ。

### 1.3 archtest

`internal/archtest/outbox_state_test.go` (新規)。`internal/store` の、テストと `outbox_states.go`・`outbox_move.go` 以外のファイルで、文字列リテラルが次のどちらかなら落とす。

- 状態との比べ: `state` のあとの `=`・`<>`・`IN`・`NOT IN` と、6 つの名前のどれか。`?` に渡す形は、型が `State` なので見つけやすく、対象にしない。
- 状態の書き換え (段 2a から): `UPDATE outbox` を含むリテラルの中の、`SET` のあとの `state =`。

`approvals`・`item_links`・`agent_requests`・`gh_project_items`・`gh_pulls` の `state` 列は別の表なので、ファイル名・関数名・理由の組で許可する。使われていない許可は落とす。文字列をつないで組み立てた SQL は見つけられない (この検査の限り)。わざと書いた違反を見つけることも、同じファイルのテストで確かめる。

### 1.4 変えないもの

- `NotSending` は `sent` と `awaiting_approval` を含む。承認の行を消しうるが、消えると承認は「行が足りない」で失敗になり、送られはしない。段 1 では**変えない**。総当たりで今の動きを固定し、直すなら別の Issue にする。
- `Marked` と `Overlaid` は `Reapplied` と似ているが、違いに意味がある (失敗にも印を付ける、承認待ちは欄の今の値にしない)。まとめない。

## 2. 移り変わりの表 (段 2a・2b)

### 2.1 直したあとの形

`internal/domain/outbox/moves.go` (新規、純粋):

```go
type Event int // 2.2 の表の行

// Next は行に ev が起きたときの行き先。ok が false なら、その状態では起きない。
func Next(ev Event, from State) (to State, ok bool)
```

`internal/store/outbox_move.go` (新規。outbox の `state` 列を書き換えるただ 1 つの場所):

```go
type opCols struct { … } // state と一緒に変える列 (verify・attempts・sent_at・last_sent_at・last_error・conflict)。nil は触らない

// moveOpTx は行を読み、表にある移り変わりのときだけ書く。moved が false なら行はそのまま。
// 行が無いときも moved = false で、エラーにしない (送っている間に捨てられた行。今の UPDATE と同じ)。
func moveOpTx(ctx context.Context, tx *sql.Tx, id int64, ev outbox.Event, c opCols) (moved bool, err error)
```

- 書き込みは `UPDATE … WHERE id = ? AND state = ?` (読んだ状態)。store の書き込みのトランザクションは最初から書き込みのロックを持つので、読んでから書くまでに変わらないが、条件も付けておく。
- 今 `s.db.ExecContext` の 1 文で書いている関数は `s.tx` にする。`s.tx` は、承認待ちに積む ctx のとき、封をする前の承認の要約と指紋を作り直す。書き込みのすぐあとに送る入り口の ctx で `Mark*` を呼んでも、承認の要約と指紋が変わらないことをテストで見る。
- 公開関数の名前と引数は変えない。中身が `moveOpTx` の呼び出しになり、Asana と GitHub で同じ形の関数は中で共通にする。
- 行を作る (`INSERT`) ときの状態は、`pending` か `awaiting_approval` だけ。
- `saveOp` は、もうある行の状態を自分では書かない。DB の状態と `op.State` が違うときだけ、中で `moveOpTx` を `Requeue` で呼び、動かなければエラーにして全部を戻す。比べるのは、承認待ちに積む ctx で awaiting_approval に直したあと (comment_edits.go (214)・time_entries.go (154) は pending を入れてから呼ぶ)。これで、`outbox.Fold` が競合を解いて pending にする所 (outbox_local.go (155)、project_fields.go (96)) も含め、呼ぶ側を直さずに表を通る。
- 別の Event で移る 5 か所だけ、`saveOpAs(ctx, tx, op, ev)` を呼ぶ: `Shrink` は customtypes_write.go (272)・task_dates.go (149)・create_fields_withdraw.go (169)、`Follow` は outbox_send.go (232)・gh_send.go (472)。

### 2.2 outbox の行の表

考え方は 2 つ。

- **これから送る・送らずに戻す側は、元の状態を厳しく見る。** 違えば何もしない。
- **もう起きたことを記録する側 (届いた・分からない) は、元の状態が思ったものと違っても必ず残す。** 送っている間に、承認が止まって awaiting_approval になったり、承認し直されて pending になったりする。そこで記録を捨てると、次に二重に送る。

`—` は起きない (行をそのまま残す)。`=` は状態を変えず、一緒に書く列だけを書く。

| Event | pending | sending | conflict | failed | awaiting_approval | sent | だれが (Asana / GitHub) |
|---|---|---|---|---|---|---|---|
| `Begin` 送り始める | sending | — | — | — | — | — | `BeginSend` / `BeginGitHubSend`・`BeginGitHubCreate` |
| `Release` 送らずに戻す | — | pending | — | — | — | — | `ReleaseOp`・`ReleaseNotSent` / `ReleaseGitHubOp` |
| `Recover` 中断のあと戻す (再送が安全でなければ `verify`) | — | pending | — | — | — | — | `recoverInterrupted` |
| `Unsure` 届いたか分からない (いつも `verify`) | = | pending | = | = | = | — | `MarkOpVerify` / `MarkGitHubOpVerify` |
| `Arrive` 承認の行が届いた (`verify` を消す) | sent | sent | sent | sent | sent | = | `finishSentTx` |
| `Follow` 作成が届き、同じ行が 2 つ目の手順になる (承認の外の行だけ) | pending | pending | pending | pending | — | — | `CompleteCreate` / `GitHubCreateMade` |
| `Differ` 相手の値が違う | conflict | conflict | conflict | — | conflict | — | `MarkOpConflict` (送信中に気づく) / `MarkGitHubOpConflict` (送る前に気づく) |
| `Refuse` 断られた・送れない | failed | failed | failed | failed | failed | — | `MarkOpFailed` / `MarkGitHubOpFailed` |
| `Shrink` 一部を取り下げて残りを送る | — | pending | — | — | — | — | `WithdrawStartOn`・`withdrawType`・`WithdrawCreateFields` / なし |
| `Requeue` 利用者がやり直す・直す・合わせる | pending | — | pending | pending | — | — | `retryOpTx`・`keepLocalTx`・`replaceOpTx`・`FitQueuedRichText`・畳み込み |
| `Approve` 承認した | pending | pending (下) | pending | pending | pending | — | `ApproveApproval` |
| `Stop` 承認が止まった | awaiting_approval | awaiting_approval (下) | awaiting_approval | awaiting_approval | = | — | `stopApprovalTx` |

- `Stop` と `Approve` で sending だった行は、送っている途中かもしれない。`Recover` と同じく、再送が安全でなければ `verify` を付ける (`Approve` の sending は、`Stop` が残さないので起きないはず。念のため)。
- 表に無いときは `moved = false` を返すだけ。payload も一緒に書き換える `Requeue` (`saveOp`)・`Shrink`・`Follow` は、呼ぶ側がエラーにして全部を戻す。
- 行が消えるのは表に入れない (今のまま)。承認の外の行が届いたときの `finishSentTx` の削除は、`Arrive` と同じ理由で**どの状態でも消す**。利用者が捨てる `DiscardOp` は sending を断る。
- `CountAttempt` は状態を見ない (要求は出るので必ず数える)。`HoldOp` は今までどおり pending のときだけ。`ClearVerify` は sending のときだけにする。消せたかを返し、**消せなければ送らない** (2.3 の 9)。

### 2.3 今のコードと表の違い

コードを読んで見つけたもの。段 1 のテストで全部を今のコードで確かめた (場面は 3 章のテスト、1・7・8・10・11・12 のマスは `store/testdata/outbox_moves.txt`)。期待値には今の動きを書いてあり、「変える」のものは直す段で書き換える。

| # | 今のコード | 決め方と理由 |
|---|---|---|
| 1 | `MarkOpVerify`・`MarkOpFailed`・`MarkOpConflict` と GitHub の 2 つは、元の状態を見ない。`sent` の行も戻しうる (届いた記録は書けたのにエラーが返ったとき) | **変える**。`sent` から動かさない。戻すと、届いたものを送り直す側になる |
| 2 | 送っている途中に承認が止まることがある。GitHub は最大 10 行を 1 回で送り、同じ承認の 1 行が断られると兄弟の行も awaiting_approval に戻る。Asana も、送っている間に利用者がサブタスクを元の親に戻すと、その親の削除を含む承認が止まる (`withdrawDelete`)。どちらもそのあと「届いた」で sent になる | **変えない** (`Arrive` はどこからでも)。もう届いているので、断ると承認し直したときに二重に送る |
| 3 | 2 の場面で要求の全体に返事が無いと、awaiting_approval → pending + `verify`。承認は止まっているのに pending の行が残る (`approval.Check` が止めるので送られはしない) | **変える**。awaiting_approval のまま `verify` を付ける。承認し直しても `ApproveApproval` は `verify` を消さないので、照合は必ず通る |
| 4 | 2 の場面で、返事が来る前にプロセスが終わると、行は awaiting_approval で `verify` が無い。`recoverInterrupted` は sending の行しか見ない。承認し直すと照合せずに送る (コメントなどは二重になる) | **変える**。`Stop` が sending の行に印を付ける。更新など再送が安全なものには付けない (印があると `checkApproved` が Asana の今の値との比べを省くため)。止まったあとに 429・401 (処理していない) が返っても、印は残る (照合が 1 回増えるだけ。ただし、プロジェクト・親・担当のどれも無い `create_task` のように照合で決められない行は失敗のままになり、捨てて作り直す。二重に作るよりよい) |
| 5 | 2 の場面で承認し直されて pending になった行に「分からない」が来ると、pending + `verify` になる | **変えない**。元の状態を sending だけに絞ると印が付かず、二重に送る |
| 6 | 競合に気づくのは、Asana は送信中、GitHub は送る前 | **変えない**。作りの違いで、行き先は同じ |
| 7 | `Refuse`・`Differ` は止まった承認の行も failed・conflict にする | **変えない**。理由が行に残り、承認し直しも捨てるのも、その行を扱える |
| 8 | `retryOpTx`・`keepLocalTx` は、store では pending・conflict・failed のどれからでも動く。`app` の `resolve` が、retry は failed、keep_local は conflict に絞る | **変えない**。store は表まで、細かい絞りは app |
| 9 | 照合の通信の間に承認が止まっても、`ClearVerify` は状態を見ずに `verify` を消し、そのまま送る。中身は承認したものだが、止まった承認の行を送ってしまう | **変える**。`ClearVerify` は sending のときだけ消し、消せたかを返す。消せなければ送らずに終わる |
| 10 | `MarkOpVerify` は conflict・failed も pending にし、`MarkOpConflict` は failed も conflict にする | **変える** (表のとおり、状態を変えない)。送っている間にこの状態になる道は無く、来たとしても、利用者に見せている状態を隠さない |
| 11 | `retryOpTx`・`keepLocalTx`・`CompleteCreate`・`GitHubCreateMade` は、awaiting_approval・sent からでも pending にする | **変える** (断る)。承認の行は `ensureResolvable` や「承認の外の行だけ」の条件で先に外れるので、届かないマス。表に無いものを書かない |
| 12 | `WithdrawStartOn` などは、sending でない行も pending にして書き換える | **変える** (エラーにして何も書かない)。承認の行は先に止めるので、承認の外の行だけが来て、いつも sending。届かないマス |
| 13 | `sendBatch` は、行ごとに「断られたプロジェクトなら失敗にする」と「送り始める」を続けて行う。同じ承認の行が先に送り始められ、あとの行の失敗で承認が止まっても、先の行はそのまま送られる | **変える**。先に断られたプロジェクトの行を全部失敗にし、そのあと残りを送り始める。止まった承認の行は pending でないので、送られない |
| 14 | 5xx が上限 (5 回) まで続いた行は、`handleError` が failed にするだけで `verify` を付けない (その前の照合で `ClearVerify` が消している)。最後の要求が届いていると、承認し直したときに照合せずに送り、作成やコメントが二重になる (2a のレビューで見つけ、2b の再現テストで、承認し直したコメントが 2 つになることを確かめた) | **変える** (2b)。**承認の行で、再送が安全でないとき**は、failed にするときに `verify` も付ける (`MarkOpFailedVerify`)。`ApproveApproval` は `verify` を消さないので、承認し直しても照合する。承認の外の行には付けない: 利用者のやり直し (`retryOpTx`) は今までどおり照合せずに送るので二重送信は防げず、付けると直す操作 (`ReplaceOp`) が「確認中」で断られるだけになる |

### 2.4 表の漏れを出荷しないために

表に無い移り変わりは黙って何もしないので、漏れは「状態が変わらない」不具合になる。2a・2b のそれぞれで次を行う。

1. 総当たりのテスト (design.md 3 章の 1) の期待値で変わってよいのは、2.3 の「変える」のマスだけ。ほかが変わったら表が間違っている。
2. `moveOpTx` が `moved = false` のとき panic する**仮のコミット**を作業ブランチで作り、`internal/store`・`sync`・`ghsync`・`app` のテストを回す。出た組を全部、表か 2.3 に照らして説明し、PR に書く。仮のコミットは消す (製品のコードにテスト用の口は残さない)。
3. `Next` のテストは、Event × 6 つの状態の全部のマスを、書いた表と比べる。

### 2.5 承認の表 (段 2b)

`internal/domain/approval/moves.go` (新規) に同じ形で置き、`store/approvals_move.go` (新規) の `moveApprovalTx` だけが `approvals.state` を書く。

| Event | 元 | 行き先 | だれが | 一緒に動く行 |
|---|---|---|---|---|
| `Approve` | awaiting_approval・held・failed (封をした、組み立て中でないもの) | sending | `ApproveApproval` (TUI、passkey を確かめた web) | `Approve` |
| `Hold` | awaiting_approval・sending | held | `HoldApproval` (送る前の確かめ) | `Stop` |
| `HoldForParent` | awaiting_approval・sending・held・failed | held | `withdrawDelete` | `Stop` |
| `Fail` | sending | failed | `FailApproval`、`SettleApprovals` (行が足りない、失敗の行がある) | `Stop` |
| `Finish` | sending | done | `SettleApprovals` (全部 sent) | 行を消す |
| `Discard` | awaiting_approval・held・failed。sending は push のロックを持つときだけ | discarded | `DiscardApproval` | 戻して消す (`undoApprovalOpsTx`) |
| `Abandon` | awaiting_approval (組み立て中) | abandoned | `abandonApprovalTx` | 戻して消す |

done・discarded・abandoned からはどこへも行かない。今 `from ...string` で渡している元の状態が表に移るだけで、**変わる動きは無い**。封・組み立て中・ロックの条件は状態ではないので、今の関数に残す。

## 3. 場面のテスト (段 1 で足す)

`internal/app/approvals_midsend_attack_test.go` と `internal/ghsync/push_midsend_attack_test.go` (新規)。偽サーバーが要求を受け取ったところで止め、その間に別の操作をしてから答える。

1. 承認の `add_comment` を送っている間に、同じ承認の `delete_task` が `withdrawDelete` で止まる → 200 が返る。`sent` になり、承認し直してもコメントは 1 つ。
2. 1 と同じで 5xx が返る (サーバーは作っている)。承認し直すと照合で見つかり、コメントは 1 つ。
3. 2 と同じで、答える前に承認し直す。コメントは 1 つ。
4. 1 と同じで、答えの前に送る側をやめる (プロセスが終わった形)。承認し直すとコメントは 1 つ。**今のコードでは 2 つになる見込み** (2.3 の 4)。直す段 (2b) まで `t.Skip` にせず、今の数を期待値に書いて、2b で直す。
5. GitHub: 同じ承認の 2 行を 1 回で送り、1 行目が FORBIDDEN、2 行目が成功。2 行目は `sent` になり、承認し直しても送られない。
6. GitHub: 前の 10 行でプロジェクト P が断られたあと、次の 10 行に、同じ承認の別のプロジェクトの行と P の行がこの順で入る。P の行は失敗になって承認が止まり、別のプロジェクトの行は送られない (2.3 の 13。今のコードでは送られる)。
   また、`SetFields` の要求の途中で、偽 GitHub の応答の中から同じ承認を `withdrawDelete` で止め、返事を返さない。送っていた行は承認待ちのまま `verify`、承認し直すと GitHub の今の値を読んでから決める (返事はあるがその行だけ書かれていないときは、今と同じく失敗)。
7. 照合の要求の間に承認が止まる。答えが「無い」でも、コメントは送られない (2.3 の 9。今のコードでは送られる見込み)。

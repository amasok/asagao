# 設計: TUI の中の判定

## 1. 閉じると消えるもの

### 1.1 今の `composing()` で足りないもの

`composing()` (`internal/tui/arrive.go`) の問いは「移ると失うか」。「閉じると失うか」とは答えが違うものがある。コードで確かめた結果:

| もの | 場所 | 移ると | 閉じると | `composing()` |
|---|---|---|---|---|
| `e` で直した案の名前・本文 (画面を離れたあと) | `Model.rewritten` (`rewrittenOf`) | 残る | **消える** | 数えない (Issue の指摘は本当) |
| 案の画面で選んだ印・直した名前 (`classic`) | `proposals.picked`・`names` | 消える | **消える** | `y/N` のときだけ数える |
| 答えが先に来て、出せなかった質問 | `askView.draft` | 画面を閉じると消える | **消える** | 質問の画面が出ていれば数える |
| 続けて見る承認の列 (印を付けて `a`) | `apv.queue` | 消える | **消える** | 数えない |
| 保存していない下書きのファイルの場所 | `approvalView.leftAt` | 消える (ファイルは残る) | 場所が分からなくなる | 数えない |
| 外から届いた開く先 (`↪`) | `arrive.held` | 残る | **消える** | 数えない |
| 残っていない問答 (保存に失敗した答え・聞けなかった質問) | `askView.turns[]` の `notKept`・`err` | 消える | **消える** | 質問の画面が出ていれば数える |
| 下の行にしか無い文と、残した一時ファイルの場所 (保存に失敗したとき) | `Model.status` | 残る | **消える** | 数えない |

逆に、`composing()` は数えるが、閉じても失わないもの:

| もの | なぜ失わない |
|---|---|
| 読んでいるだけの会話 (`overlayAsk`、答え済み) | 問答は store にある |
| 見張りの答え待ち (頼みごとを作り終えた) | 頼みごとは store にあり、TUI を閉じても続く (`docs/tui.md`) |
| 質問の画面・案の画面から開いたヘルプ | 戻る先の状態を別に見る |
| キーが変わった知らせ (`keysWin`) | 閉じなければ次の起動でまた出る |

絞り込み・検索した語 (打ち終えたもの)・カーソル・並び・開いた詳細・送りもしない表示の選択は、消えても書いたものではないので数えない。`q` で終わるときと同じ。設定の画面 (`space k`) はヘルプの 1 つで、打ち込むものは無い。passkey の画面 (`wk`) は登録の途中を含むので数える。

### 1.2 1 つの表にする

`composing()` の `switch` をやめ、`internal/tui/holds.go` に表を 1 つ置く。

```go
// hold is something the user would lose, or have cut short: moving to another place
// (asagao open) loses it (move), ending asagao loses it (end).
type hold struct {
	what      string // for the tests; never shown nor sent
	move, end bool
	on        func(*Model) bool
}
var holds = []hold{ … }

func (m *Model) composing() bool { … any hold with move … }
func (m *Model) unsaved() bool   { … any hold with end … }
```

| `what` | move | end |
|---|---|---|
| 下の行の入力・検索の入力中・選ぶ窓・まとめての確認・`s` `m` `o` `f` `v` の窓・セクションとタスクの移動中・直してから送る・`@` の窓・移るかの問い・エディタ・passkey | ○ | ○ |
| `space` の窓で名前を打っている・会話の一覧の検索と削除の確認・⌂ の `space` | ○ | ○ |
| タスク・通知に付けた印、承認を捨てる確認 (読んでいる間も) | ○ | ○ |
| 未送信の書き換え・確認 | ○ (画面が出ているとき) | ○ (いつも) |
| 未送信の印 | ○ (画面が出ているとき) | ○ (画面か、そこから開いたヘルプ (`waiting.helpBack`) が出ているとき) |
| 承認の印 (画面を離れても残り、開き直すとまた使える) | ○ (いつも) | ○ (いつも) |
| 承認の画面の番号・下書き・外す確認 | ○ | ○ |
| 承認の画面の送信中・書き込み中 (`approving`・`busy`) | ○ | − (`busy` で見る) |
| 質問の画面 (`overlayAsk`)、そこから開いたヘルプ、キーの知らせ | ○ | − |
| 案の画面: 動詞のキー、または `y/N` | ○ | − |
| 案の画面: `y/N`、選んだ印、外した印、直した名前 | − | ○ |
| 直した案で、まだその文で作っていないもの (`rewritten`) | − | ○ |
| 出せなかった質問、残っていない・聞けなかった問答、答えを置くかの問い (`draft`・`notKept`・`err`・`confirmCut`) | − | ○ |
| 続けて見る承認の列、`leftAt` (承認の画面か、そこから開いたヘルプが出ているとき) | − | ○ |
| 下の行で知らせた、残した文・ファイル (`leftSaid`) | − | ○ |
| 外から届いた開く先 (10 分で消える) | − | ○ |

**`open` の `held` の判定は変えない** (`move` の列は今の `composing()` と同じ)。理由: 直した案は移っても残るので、数えると、もう画面を離れた人の `open` がいつまでも届くだけになる。`classic` の案の印の穴は、`classic` が v0.22.0 で無くなるので直さない。

**直した案がいつまでも残らないように。** 今は、直した案で作り終えても `rewritten` が残る。そのままでは、一度 `e` を使った TUI は `q` で閉じるまでずっと `writing` になる。`rewritten` に「作ったときの名前と本文」を番号ごとに持ち、`proposalsAppliedMsg` の `Made` で覚える (画面を閉じたあとに届いたものも)。今の文と同じなら数えない。元の文に戻したもの (空・答えの文と同じ) も数えない。`d` で外した案 (`dropProposals`) は、`rewritten` に「外した」と覚えて数えず、開き直してもう一度直したら数える。会話が無くなった分 (この TUI・CLI・別の TUI のどれで消しても) は、`rewritten` が空でないときだけ、2 秒ごとの確認 (`deskTick`) でその会話がまだあるかを読み、無ければ捨てる (会話の削除は手元の版 `rev` を上げないので、`onRevs` では気づけない)。画面での見え方は変えない。作った番号と文は、`proposalsAppliedMsg` に `applyProposals` の `in` (会話・回・名前・本文) を入れて分かるようにする (今は `seq` だけで、画面を閉じたあとに届くとどの直しか分からない)。

**見えない印で残さない。** 未送信の印は、画面を離れると見えず、次に開くと消える (`resetWaiting`)。だから `end` では画面が出ている間だけ数える。承認の印は開き直しても残るので、いつも数える。

**下の行にしか無いもの。** 書き込みに失敗すると、打った文や一時ファイルの場所が `status` だけに出るところがある。`status` に書くと同時に `Model.leftSaid` を立てる関数 `sayLeft` を 1 つ作り、そこを通す。コマンドの中 (別の goroutine) からは呼ばない: 結果のメッセージに「残した」の印を持たせ、`Update` で受けた側が呼ぶ (`leftIn`・`deskKeepTyped`・GitHub のコメント・概要・進捗など)。この経路は AST では見つからないので、失敗させるテストを 1 つずつ書く。通す所: `keepTyped` (窓が閉じていたとき)、`applyEdit`・`applyComment`・`leftIn`、`deskKeepTyped`、`onProposalEditor`、`unsent.go`・`ghcomment.go`・`project_brief.go`・`project_overview.go`・`projects.go`・`approval_edit.go` の残したファイルの知らせ。`leftSaid` は、次のキーで下の行を消すとき (`handleKey` の `m.status = ""`) に消す。同期の知らせなどで下の行が上書きされても消さない (利用者がまだ見ていないかもしれない)。

### 1.3 漏れたらテストで気づく形

`TestHoldsSortEveryField` (reflect): `Model` と、`Model` が直に持つこのパッケージの構造体 (埋め込みとポインターの先を含む) の**全部の項目**を、テストの中の一覧と照らす。項目ごとに 1 つを書く。

- `holds:<what>`: この行が見ている
- `whole:<what>`: 開いているかだけで決まる (`picker`・`act`・`prompt` など。中は見ない)
- `busy`: 2 章で見る
- `view`: 見え方・読んだもの・数。消えてよい。`status` もここで、「残した文は `leftSaid` が見る」と理由を書く。残したファイルの文言 (`tEditKept` など) を `sayLeft` の外で `status` に入れていないことも、テスト (AST) で見る

一覧に無い項目があれば落ち、「閉じると消えるなら holds に足す」と言う。無くなった項目が一覧に残っていても落ちる。`holds:` と `whole:` の行には、その項目だけを立てる関数を必ず付け、`composing()` と `unsaved()` が表の列のとおりになることを確かめる。`holds` の全行がどれかの項目から使われていることも見る。今の `overlayEnd`・`promptEnd` の表 (`TestArriveComposingTable`) は残し、`unsaved()` の列を足す。

## 2. 処理中 (`busy`)

### 2.1 1 つずつ

| もの | 途中で閉じると | `busy` |
|---|---|---|
| 手元への書き込み (作る・直す・印・並べ替え・ビュー・配置の保存) | SQLite のトランザクションなので壊れないが、その変更は**失う**。失敗して打った文を戻す (`keepTyped`) ことも**できない** | する |
| Asana・GitHub に直に送るもの (プロジェクトを作る・添付・時間・テンプレート) | 届いたか分からなくなる。outbox に無いものは照合もされない | する |
| outbox の送信 (同期の中の push・GitHub だけの送信・1 件だけの送信) | 壊れない (次の同期が Asana を見て照合する) が、作るものは照合待ちになる | する (送っている間だけ) |
| 承認を送る・捨てる・書き換える | 上と同じ | する |
| ローカルから Asana に上げたあとの手元の片付け (`settleDesk`) | 次の同期が続きをする | する (短い) |
| 裏の同期の、取ってくる部分 | 失わない。次の同期が取り直す | **しない** |
| 詳細・PR・ゴール・概要・テンプレート・プロジェクトを開くときの取得、画像、Asana の検索 | 失わない | しない |
| 定期の読み直しと待ち (2 秒ごとの手元の確認・同期の間隔・遅らせた読み) | 失わない | しない |
| `[agent]` のエージェントに聞いている途中、聞く前に詳細の取得を待っている間 (`waitFetch`) | 質問と答えを**失い**、エージェントも止まる | する |
| 見張りへの頼みごとを作っている途中 | 頼めたか分からない | する (短い) |
| 見張りの答え待ち | 失わない (頼みごとは残り、答えは次の TUI のヘッダーに出る) | **しない** |
| 送るのを待つ変更 (outbox の残り) | 失わない。次の同期が送る | しない |

### 2.2 数え方: 印の無いものは全部数える

`tea.Cmd` を作るところは 200 か所を超える。「書くもの」に印を付ける形では、付け忘れが**失う**側に倒れる。逆に、**全部を数え、失わないと分かっているものだけ `background` の印で外す**。付け忘れは「しばらく `busy`」に倒れる。

`internal/tui/closing.go` に、`*Model` を包む外側のモデルを置く。

```go
// Closing is the TUI's program: m, counting the commands under way, and ending on request.
type Closing struct { m *Model; work *work; leaving bool }
func NewClosing(m *Model) *Closing
func (c *Closing) Activity() string // any goroutine: "" before the first Update
```

- `Update` は、中の `Model.Update` が返したコマンドを数え始めてから、受けた結果の分を引く (この順なので、続きのコマンドがある間は 0 にならない)。数えるのは、コマンドを返したときから、**結果が `Update` で扱われるまで**。書き込みの失敗で文を戻す間もあるため。`Init` のコマンドも同じ。
- 包んだコマンドは、結果をこのパッケージの `doneMsg` に入れて返す。`tea.BatchMsg` は中の 1 つずつを数え直してから外側を引く。`nil` と Bubble Tea 自身の型 (画面を消す・子プロセスを動かす・`tea.Quit` など。型のパッケージで見分ける) は、そのまま返して、その場で引く。`tea.Sequence` は使っていない。中を数えられないので、使えば落ちるテストを置く。
- `m.background(cmd)` は、動いている間だけ数から 1 を引いて戻す。結果が `tea.BatchMsg` なら、中の 1 つずつにも同じ印を付けて返す (概要・ゴール・テンプレートの取得が `tea.Batch` を返す)。`Model` に `work` が無ければ (今のテスト) そのまま返す。**今のテストは `*Model` を直に使うので変わらない。**
- `background` を付けてよいのは「読むだけ、または取ってきたものをキャッシュに書くだけ」のもの。付けた関数の名前をテストの一覧と照らし (AST)、足すたびに一覧へ理由を書かせる。
- 手元の読み直し (`loadTasks` など) には付けない。数ミリ秒で終わり、CLI が 1 秒まで頼み直す (design.md 4 章)。例外は 2 秒ごとの `readRevs`・`loadApprovals`・`readAgents` で、いつもの波になるので付ける。

付けるもの: `deskTick` とその 3 つの読み、`scheduleSync`・`retrySyncAfter`、`startSync`、`fetchCompleted`、プロジェクトを開く取得、`fetchDetails`、PR・概要・ゴール・テンプレートの取得、GitHub の Item の詳細・進捗・時間の取得、`remoteSearch`、画像の読み込み、`tea.Tick` で待つだけのもの。

### 2.3 裏の同期の、送っている間だけ (門)

`startSync` は `background` だが、送っている間は `busy` にする。知らせるだけでは足りない。同期が接続している間 (`idle`) に終わると決め、その直後に同期の goroutine が送り始めることがあるため。`readmodel.SyncOptions` に門を足し (nil なら素通り)、送る所の前で通る。

```go
// BeginSend is asked before anything is sent; ok false: asagao is ending, send nothing.
// end is called when that sending is over.
BeginSend func() (end func(), ok bool)
```

- 門は `work` の 1 つの mutex で決める。通れば数に 1 を足し、`end` で引く。**終わると決めるときは、同じ mutex を持ったまま、数が 0 かを見て、`Claim` し、門を閉める** (3 章の `decide`)。だから「送り始めた」と「終わると決めた」のどちらかだけが成り立つ。
- 閉まっていれば、送る所は何も送らず (`sending` の印も付けず) `readmodel.ErrEnding` で同期をやめる。変更は outbox に残り、次の同期が送る。

- Asana: `internal/sync/sync.go` の `run` の `pushLocked` と `catchUp`
- GitHub: `internal/ghsync` の `pushInSync`
- 送るものが無ければ、すぐ終わる (数ミリ秒)。オフラインなら、つながらずに終わる。
- エラーでも必ず `end` を呼ぶ (`defer`)。`startSync` の中の `settleDesk` も同じ門を通る。

だから、5 分ごとの同期で取ってきている間 (大きいと 1 分以上) も `idle` のまま。**同期の途中で閉じても壊れないのは今の `q` と同じ**。

### 2.4 状態で見るもの

数だけでは足りないものは状態でも見る: `askView.phase == askWaiting` で頼みごとがまだ無いとき (`req.ID == ""`。`waitFetch` で詳細の取得を待つ間は、質問がまだどこにも出ていない)、`asks.running > 0` (止めた質問が戻るまで)、`apv.screen.approving`・`busy`、`proposals.applying`、`outboxView.send.running` と `nextIDs`、`fieldSaving`・`fieldQueued`・`cardFieldsSaving`・`cardFieldsQueued`、`unsentEdit.busy`、`wk.busy`。

## 3. 確かめと終了を 1 回で

```go
func (c *Closing) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if c.leaving { return c, nil }              // nothing counts any more: keys, results
	if q, ok := msg.(quitAskedMsg); ok {
		why, claimed := c.decide(q.ask)         // whyNot, Claim and shutting the gate, under work's mutex
		if why != "" { q.ask.Answer(why) }
		if !claimed { return c, nil }           // m has not seen it: nothing changes
		c.leaving = true
		return c, tea.Quit                      // as q
	}
	…
}
```

- `Update` は 1 つずつ動くので、確かめ (`unsaved` → `busy` → 最後のキーから 2 秒) と決めることの間に、キーも書き込みの結果も入らない。
- **残すときは `Model` に何も渡さない。** 画面・下の行・印・`last_input_at`・開く先は変わらない。
- **決めたあとに届いたものは全部捨てる** (キー・クリック・貼り付け・読んだ結果)。`tea.Quit` は次の周で効くので、その間に入った `a` が何かを作り始めることは無い。捨てるときに処理中のものは無い (`busy` が 0 だったから)。残るのは `background` だけで、それも門 (2.3) が閉まっているので送り始めない。
- `q` と同じ: `q` も `ctrl+c` も `tea.Quit` を返すだけで、そのあとの片付け (`runTUI` の `StopAgent`、ソケット・store・ロックの `defer`) は同じ道を通る。配置は変えたときに保存済みで、終わるときの保存は無い。
- 最後のキーは、`arrive.lastInput` (キーとクリック。tab を前に出しただけは数えない) と `arriveTyping` (2 秒) を `open` と共有する。`last_input_at` は前に出した時刻も含むので、少し違う。
- **エディタと画像の全画面から戻った時刻も、最後のキーとして見る** (`quit` だけ。`arrive.backAt`)。その中で押したキーは TUI に届かないので、数えないと、書き終えて戻った瞬間に閉じる。`editorDoneMsg` と、画像の `ViewImages` の終わりに返すメッセージ (今は `nil`) で今の時刻にする。`open` の決まりは変えない。
- 残る隙間: 端末から読んだばかりで、まだ `Update` に着いていないキーは TUI には見えない。その 1 文字は捨てられる。2 秒打っていなかった人の最初の 1 打だけで、`q` を外から押す限り無くせない。終わったあとに打ったキーはシェルに入る (`q` と同じ)。
- `Activity()` は、`Update` の終わりに公開した「書きかけか・状態で見る処理中か」(atomic) と、いま動いている数を合わせる。ソケットの goroutine から読んでも競わず、エディタで止まっていても読める。最初の `Update` の前は `""` で、`status` は `activity` を出さない。

`Closing` は `View`・`Init` を `Model` に渡すだけ。`runTUI` は `tea.NewProgram(tui.NewClosing(m), …)` にし、`Closing.EndedFromOutside()` で終わりの 1 行を出す。

### 3.1 実装で足したもの

- 画像を表示している間 (`arrive.imagesOpen`) も `recent_input` で断る。頼みは、画像を閉じてループが動き出すまで待っていることがあるため。
- 答えを置いている間 (`askView.placing`) と、GitHub への送信中 (`githubPush.running`) も、状態で見る `busy` に入れる (2.4)。
- `loadApprovals` に `background` を付けるのは、2 秒ごとの確認から呼ぶ所だけ。ほかの所からの読み直しは数える (2.2)。
- `asagao open` で移ったとき、もう戻れない答え済みの会話を空にする。残すと、見えない問答でずっと `writing` になるため (1.2)。

## 4. テスト (TUI)

1. 1.3 の 3 つ (項目の一覧・表の列・overlay と prompt)。`composing()` は今のテストがそのまま通る。
2. 直した案: `e` で直して画面を離れると `unsaved`。その文で作ると消え、作ったあとにもう一度直すとまた立つ。会話を消すと消える (別のプロセスが消しても)。`d` で外すと消え、また直すと立つ。印を付けた「未送信」を `esc` で離れると `writing` でなくなり、承認の印を付けて離れても `writing` のまま。書き込みに失敗して下の行に文かファイルの場所が出たら `writing`、次のキーで消える。
3. 処理中: 書き込みを止めた偽の store で `busy`、結果が `Update` に着くまで `busy`、失敗して文が戻れば `writing`。`Batch` の中の 1 つでも残れば `busy`。`background` は付けた一覧と一致。
4. 起動して落ち着いたあとの `idle`: 同期の取得を止めたまま、2 秒ごとの確認を 10 回回しても `idle`。送っている所で止めると `busy`、エラーで抜けると `idle`。
5. 見張りの答え待ちは `idle`、`[agent]` に聞いている間と、詳細の取得を待っている間 (`waitFetch`) は、見張り宛ても含めて `busy`。
6. `quitAskedMsg`: 残すとき `View()` と `Model` の値が前後で同じ。1.9 秒前のキーで `recent_input`、2 秒で終わる。終わると決めたあとの `a`・`enter`・貼り付けで outbox も desk も変わらない。`Claim` が false なら終わらない。エディタと画像から戻って 1.9 秒は `recent_input`。
7. 本物の `tea.Program` (入出力は偽物) で `q` と `quit` を比べ、どちらも `Run` がエラーなしで返る。
8. 門: 接続の途中で止めた同期を持つ `idle` の TUI で終わると決めたあと、同期を進めても、偽の Asana・GitHub に 1 件も書き込みが届かず、outbox の行は待ちのまま。門と決定を同時に 1,000 回競わせ (`-race`)、両方が通ることが無い。

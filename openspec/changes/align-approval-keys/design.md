# 設計: 承認と質問のキーを yugao とそろえる (Issue #455)

場所は、`internal/tui` のファイル名と関数名で書く (行は 2026-12-26 の main)。

## 1. 決めたこと (2026-12-26)

ユーザーは、どちらも A (おすすめ) を選んだ。以下は、選んだときの選択肢。

### 決めること 1: 「未送信」のタブで送るキー

| 選択肢 | 押し方 | よい点・悪い点 |
|---|---|---|
| **A (おすすめ)** | `y` で送る。競合だけ、上書きすることを出してから `enter` | 「外に送るのは必ず `y`」がそのまま守れる。押す回数は今と同じ。競合の確かめは `y` でなく `enter` で答える (`y` を押したままで上書きまで進まないため) |
| B | どれも `a` のあと、確かめの窓で `y` | 今の競合と同じ形にそろい、送る前に必ず 1 回止まる。失敗・送る前の 1 件は、押す回数が 1 回増える。`a` の意味が残るので、承認待ち (`y` だけ) とは違う |

どちらでも、全部を送る `r` は同期として残す (2.2 節)。

**おすすめは A。** 承認待ちと同じ `y` で済み、`a` を押しても何も起きないので、2 つのタブで `a` の意味が分かれない。B にすると、変わるのは 2.2 節の `y` の行と、`handleUnsentKey` の `cmdGoOn` だけ。

### 決めること 2: `A` (会話の一覧) が効く所

Issue の表には `A` とあり、直す場所に `verbHomes` (どの画面でも効く操作の表) が挙がっている。一方で「変えるのは、待っているもの・案を選ぶ画面・会話の画面だけ」とも書いてある。

| 選択肢 | 効く所 | よい点・悪い点 |
|---|---|---|
| **A (おすすめ)** | どの画面でも (ふつうの一覧・詳細・サイドバーも)、待っているものと会話の画面でも | `space g c` の 1 回版になる。ふつうの一覧で `A` は今どの操作にも使っていないので、何も奪わない。`[keys]` の `agent_chats` で変えられる |
| B | 待っているものと会話の画面だけ | Issue の文のとおり。ただし一覧から開くには `space g c` のまま |

**おすすめは A。** 会話の一覧は、ふだん一覧から開くため。B にすると、2.6 節の `verbHomes` の変更をやめるだけ。

## 2. 今のキーと新しいキー

`screenKeys` (`screenkeys.go`) の全部の行を画面ごとに見た。**太字**が変わる所。「案内」は、押すと何も実行せず、下の行に `a は y に変わりました` の形で出すこと。

### 2.1 承認待ち (`screenApprovals`。一覧と、1 件の全画面)

| すること | 今 | 新しい | 前のキーを押すと |
|---|---|---|---|
| 承認して送る (`cmdApprove`) | `a` | **`y`** | `a` は案内 |
| 捨てる (`cmdDiscard`。`y` で確かめる) | `d` | **`x`** | `d` は案内 |
| 書き換える | `e` | `e` | |
| 印・全部に印 | `V`・`*` | 同じ | |
| レーンで絞る | `f` | 同じ | |
| 次 / 前のタブ・閉じる | `tab`・`shift+tab`・`!` | 同じ | |
| 会話の一覧 | なし | **`A`** (一覧のときだけ) | |

`x` は v0.20.0 より前の「この変更を外す」で、今は「`x` は `e d` に変わりました」と出している。**この案内の行 (`tCmdExclude`) を消さないと、`movedScreenKey` が先に当たって `x` が効かない。** 全画面の `handleApprovalScreenKey` にも `case "x", "u"` が直に書いてあるので、`x` を外す。前の `x` のつもりで押しても、確かめの窓に件の名前が出て止まる。

### 2.2 未送信 (`screenOutbox`)

| すること | 今 | 新しい | 前のキーを押すと |
|---|---|---|---|
| 送る前の 1 件・印の件を送る (`cmdGoOn`) | `a` | **`y`** | `a` は案内 |
| 失敗を送り直す | `a` | **`y`** | 同上 |
| 競合をこちらの値で送る | `a` → `y` | **`y` → (確かめ) → `enter`** | 同上 |
| 取り消す・競合で Asana の値を残す (`cmdDiscard`) | `d` → `y` | **`x` → `y`** | `d` は案内 |
| 全部送る (`cmdSendAll`) | `r` | 同じ | |
| 直す・印・タブ・閉じる | `e`・`V`・`*`・`tab`・`shift+tab`・`!` | 同じ | |
| 会話の一覧 | なし | **`A`** | |

- 印の件は今と同じ: 上書きがなければ確かめずに送り、競合や送れないものが混ざれば並べて確かめる (`askPicked`。この確かめも `enter` で答える)。
- `r` は変えない。どの画面でも「同期」で、同期は溜まった変更をいつも送る。ここだけ外すと、かえって例外になる。返事のつもりで押しても、次の同期で送るものが早く送られるだけで、競合は上書きしない。
- v0.20.0 より前のキーの行き先も直す: `l`・`R` → `y`、`s` → `x`。

### 2.3 返事待ち (`screenReplies`) と AI が待っている (`screenAgents`)

| 画面 | すること | 今 | 新しい |
|---|---|---|---|
| 返事待ち | 返事を書く (`cmdComment`) | `c` | **`r`**・`c` |
| 返事待ち | 返事は不要 (`cmdWaive`) | `x` | 同じ |
| 返事待ち | 頼む・外で開く・タブ・閉じる | `@`・`o`・`tab`・`!` | 同じ |
| AI が待っている | 済みにする・消す | `x`・`d` | 同じ |
| AI が待っている | 直す・コメント・変える・移す・頼む・外で開く・タブ・閉じる | `e`・`c`・`s`・`m`・`@`・`o`・`tab`・`!` | 同じ |
| どちらも | 会話の一覧 | なし | **`A`** |

- 返事待ちの `x` は残す。もう一度押せば戻り、何も消えず、「これは片付いた」という意味は捨てるに近い。
- 「AI が待っている」は変えない。並ぶのは AI の案ではなく自分のタスクなので、ふつうの一覧と同じ `x` 済みにする・`d` 消す (確かめる) が正しい。`r` も足さない (書くのは返事ではなくコメント)。
- 返事待ちでは今 `r` を使っていない。下の案内は `r 返事` にする。

### 2.4 書き換えの表 (`screenApprovalEdit`)

| すること | 今 | 新しい | 前のキーを押すと |
|---|---|---|---|
| 送る中身を見せる・そのまま承認する (`cmdApprove`) | `a` | **`y`** | `a` は案内 |
| この欄は送らない・この変更を外す・もう一度で戻す (`cmdDiscard`) | `d` | **`x`** | `d` は案内 |
| 値を直す・エディタ・戻る | `enter`・`e`・`esc` | 同じ | |

`d` も `x` にする。表の 1 つ上の全画面で `x` が「承認を捨てる」なのに、表だけ `d` だと、同じ承認の中でキーが割れるため。逆に、表のつもりで全画面の `x` を押しても、確かめで止まる。
`handleTableKey` は今 `movedScreenKey` を呼んでいないので、呼ぶ所を足す (値を打っている間 = `typingApproval` は除く)。

### 2.5 案を選ぶ画面 (`screenProposals`)

| すること | 今 | 新しい | 前のキーを押すと |
|---|---|---|---|
| 受け入れる (`y` で確かめてローカルに作る) | `a` | 同じ | |
| この画面から消す (`cmdDiscard`) | `d` | **`x`** | `d` は案内 |
| 直す・印・全部・全文 | `e`・`V`・`*`・`enter` | 同じ | |

- `a` は残す。作るのはローカルだけで、外に送らない。確かめの `y` も「作る」で、送らない。
- `A` は、この画面では会話の一覧を開かず、今の案内 (`A` は `*`) のままにする。開くと、付けた印が消えるため。`esc` で会話に戻れば `A` が効く。

### 2.6 会話 (`screenAsk`)・待つ画面 (`screenAskWait`)・会話の一覧 (`screenChatList`)

| 画面 | すること | 今 | 新しい |
|---|---|---|---|
| 会話 | 会話の一覧 (`cmdChats`) | `tab` | `tab`・**`A`** |
| 会話 | 案・続けて聞く・前後の回・写す・ローカルに置く・ほか | `enter`・`@`・`[`・`]`・`o`・`m`・`space` | 同じ |
| 待つ画面 | 頼みを取り消す・別の頼み | `d`・`@` | 同じ |
| 会話の一覧 | 探す・消す・タブ | `/`・`d`・`tab` | 同じ |
| どの画面でも (`verbHomes` の `agent_chats`) | 会話の一覧 | `space g c` | `space g c`・**`A`** |

- 会話の画面に `r` は足さない。続けて聞くのは Issue の表の「頼む・聞く」= `@` で、変わらない。
- 会話の一覧と待つ画面の `d` は残す。Issue の `x` は「案・承認待ちを捨てる」で、こちらは自分の会話・頼みを消すもの。会話は消すと戻せないので、確かめのあるふつうの `d` に合わせる。
- `verbHomes` は `keySet{direct: {"A"}, group: groupGo, menu: "c"}` にする。`[keys]` で `A` をほかの操作に当てていれば、今の `yieldDefaults` のとおり利用者が勝ち、起動のときに知らせる。
- `[keys]` の `agent_chats` で変わるのは、一覧・詳細・サイドバーのキーだけ。待っているものと会話の画面では `A` に固定する (利用者のキーが `y`・`x` などとぶつかるのを調べずに済む。`complete = "A"` の人も、この 2 つの画面では `A` で会話の一覧)。
- 「答えが来ました (space g c)」の文は `chatsKeys` (`actionKey`) から作るので、`(A)` に変わる。

### 2.7 変わらない画面と、`r`・`y`・`x`・`A` のぶつかり

残りの `screenKeys` (`screenAnchor`・`screenActivity`・`screenBoard`・`screenTimeline`・`screenCalendar`) は変えない。

| キー | 今の使い道 | ぶつかるか |
|---|---|---|
| `y` | 確かめの「はい」、届いた先へ移る問い (`arrive.go` `arriveBefore`)。ふつうの画面では前のキーの案内 (`o u`) | 承認待ち・未送信・表で、今 `y` は使っていない。移る問いは 4 章 |
| `x` | ふつうの画面の `complete`・`inbox_read`、返事待ちの不要、AI が待っているの済み、ローカルの動きの見た | 承認待ちだけ前のキーの案内がある (2.1 節)。未送信・表・案では使っていない |
| `r` | ふつうの画面の `sync`、未送信の全部送る、表の読み直し (読めなかったとき) | 返事待ちでは使っていない |
| `A` | 案を選ぶ画面の前のキーの案内だけ。`attach` の `A` は前の `space` メニューの字で、直接のキーではない | どの画面でも空いている |

passkey の画面 (`webkeys.go`。`a` 登録・`x` 消す) は、送る・捨てるではないので変えない。文書 (`docs/tui.md`・`docs/web.md`) は消すキーを `d` と書いているが、コードは `x`。段 1 で文書を直す。

## 3. 今の守りと、`y` への移し方

守りはどれも、キーの字ではなく命令 (`cmdApprove`・`cmdGoOn`・`cmdDiscard`) で見ている。**`screenKeys` の `keys` を替えれば、そのまま `y` に移る。守りの条件は 1 つも変えない。**

| 守り | 場所 | `y` で要ること |
|---|---|---|
| 承認してよいかの答え。一覧に無い・選べない・組み立て失敗・済み・読んでいない・処理中・5 分より古い・キーで選んで描いていない・切った行に変更がある、を断る | `approvalmay.go` `mayApprove` | なし |
| キーで選び (`chosen`)、中身を描いた (`armed`) 件だけ。読み直しでカーソルが動いたら消す | `approvalsplit.go` `chooseApproval`・`renderApprovalPreview`、`approval.go` の一覧の読み直し | なし |
| 見せた中身の指紋で承認する。変わっていたら承認せず読み直す | `approvalmay.go` `approveShown` → `app.ShownOf`、`approval.go` `onApproved` の `Changed` | なし |
| 答えを待つ間の 2 回目は何もしない | `phase == apvApproving` (`mayApprove` の `approveUnderWay`) | なし |
| 書き換えたあと・下で見ていないときは、読み直した全画面を出す | `approval_table.go` `tableApprovesNow`・`tableApprove` | なし |
| 外から開いた承認は、選び直すまで承認しない。開いて 1 秒は決めるキーを捨てる | `handleApprovalKey` の `m.apv.want`・`approvalSettleKeys` | なし (`y`・`x` は入っている) |
| 自分で次の件へ進んだあと 0.4 秒は捨てる | `waiting.go` `waitSettling`、`unsent.go` `handleUnsentKey` | なし |
| 確かめの窓は、開いて 0.4 秒は答えない | `window.go` `tooSoon` | 4 章 |

## 4. `y` を続けて押したとき・押したままのとき

今の守りは 0.4 秒だけなので、押したままにすると足りない。0.4 秒を過ぎた最初のくり返しが、次の件を承認できる。守りは 2 つ足す。

**(1) 上書きの確かめは、開いたのと同じキーでは答えない。** 競合は、前は `a` → `y` とキーが違った。`y` → `y` にすると、押したままで Asana の新しい値を上書きしうる。`waitAsk` に `not string` (開いたキー) を足し、`askResolve` (`KeepLocal`) と `askPicked` (送る側) で入れる。`handleWaitAsk` は、`not` が `y` なら `enter` だけを受け、`waitAskFooter` も `enter` を出す。`waiting_send = "a"` の人は今までどおり `y` で答えられる。

**(2) 同じ送るキーは、前に押してから 1 秒たつまで受けない。捨てた分も「押した」に数える。** 押している間はくり返しが来つづけるので、離して 1 秒あけるまで次は通らない。1 秒は、yugao が遅れて開いた確認の画面で `y` を待たせる長さと同じ。

- 置き場所: `waitingScreen` に `lastSend struct{ key string; at time.Time }`。`waiting.go` に `sendHeld(key string) bool` を足し、`model.go` の `handleKey` で **`tooSoon` より前**に呼ぶ (`tooSoon` が捨てた分も数えるため)。
- 見るとき: 一番上の層が `layerWaiting` か、待っているものの上の `layerWaitAsk` のとき。値を打っている間 (`typingApproval`・`waiting.edit`) と passkey の画面 (`wk`) は見ない (入力の `y` を捨てない)。案・会話の画面の確かめも見ない (`a` → `y` のまま)。
- 見るキー: 今の画面の送るキー (`waiting_send` で替えたものも) と、確かめが出ているときの `y`・`Y`。間にほかのキーを押したら `lastSend` を消す (離したと分かる)。だから `x` → `y` や `y` → `j` → `y` は、今までの守りだけになる。
- 届いた先へ移る問いの `y` も、`lastSend` から 1 秒は答えにしない (`arriveBefore`)。続けて承認するつもりの `y` で画面が移り、残りの件が消えるため。今の `a` では起きなかった。
- `resetWaiting` で消さない (`m.waiting` を作り直すときに写す)。閉じて開き直しても 1 秒は数える。
- 前に押してから 0.4〜1 秒のものを捨てたときは、下の行に `続けて押した y は受けません。1 秒あけて押してください` を出す (ほかの文が出ていれば、その後ろに足す)。黙って捨てると、効かないと思って押し続け、いつまでも 1 秒が始まらないため。0.4 秒までのものは、ほとんどが OS のくり返しなので黙って捨てる。
- 守れない場合: OS のくり返しが始まるまでの長さを 1 秒より長くしていると、押したままの最初のくり返しだけは、離して押し直したのと見分けられない (その次からは捨てる)。起きるのは中身を描いた次の 1 件の承認までで、競合の上書きは (1) で必ず止まる。端末にくり返しを報告させる (`ReportEventTypes`) 方法は、使えない端末が多いのと、ほかのキーの届き方も変わるので使わない。

印を付けた件を 1 件ずつ全画面で見せるとき (`m.apv.queue`) と、表から全画面に移るときは、今 0.4 秒の守りも無い。この決まりはそこにも効く。

## 5. 前のキーの案内

- `screenKey` の `before`・`moved` をそのまま使う。`cmdApprove`・`cmdGoOn` の行に `before: {"a"}`、`cmdDiscard` の行に `before: {"d"}` を足す。`before` の注釈の「v0.20.0 より前」は「前の版」に直す。
- `moved` に字を書くと、`[keys]` で戻した人に違うキーを出す。**`:` で始まる `moved` は命令とみなし、その画面の今のキーに直して出す** (`movedScreenKey` の中)。`l`・`s`・`R` の行き先もこれにする。`u` (全画面) の行き先は `e` と表の捨てるキーから作る。
- `movedScreenKey` を呼ぶ所を足す: `handleTableKey`、`handleApprovalScreenKey` (`a`・`d` だけ。全画面で効かない `n` → `f` などを出さないため)。ほかの画面は今も呼んでいる。
- 案内を出すのは、その画面でそのキーが空いているときだけ。今の `movedScreenKey` は同じ行の `keys` しか見ないので、画面の全部の行を見るように直す。何も実行せず、選んだ件・印・送るキーの 1 秒も変えない。
- 起動のときの「キーが変わりました」の窓は、もう一度は出さない。前のキーは何も実行せず、押せばその場で分かるため。

## 6. `[keys]` で前のキーに戻す

今の `[keys]` は、`actionTable` の操作 (`ActionIDs`) だけを扱う。`screenKeys` は見ておらず、知らない名前は起動を断る (`internal/cli/tui.go` の `runTUI`)。だから足すものが要る。いちばん小さい形にする。

```toml
[keys]
waiting_send = "a"       # 承認して送る・未送信を送る (既定は y)
waiting_discard = "d"    # 承認待ち・未送信・案を捨てる、この欄は送らない (既定は x)
```

- 使える値は、`waiting_send` が `y`・`a`、`waiting_discard` が `x`・`d` だけ (`["y", "a"]` のように両方も書ける)。この 4 つの字は、効く画面のほかのキーとぶつからないので、ぶつかりを調べる仕組みが要らない。ほかの字は使わずに既定のままにし、起動のときの下の行と `asagao keys` で使える字を出す (起動は断らない)。
- 効く画面: `waiting_send` は承認待ち・未送信・書き換えの表。`waiting_discard` はそれと案を選ぶ画面。確かめの窓の答えは `y` のまま (上書きの確かめだけは 4 章 (1))。
- `r` と `A` は足すだけで、前のキー (`c`・`space g c`) が残るので、戻す設定は要らない。`A` は `agent_chats` で変えられる。
- 作り: `screenKey` に `setting string` を足し、`func (m *Model) screenKeysOf(k screenKey) []string` が `m.deps.KeyBindings[k.setting]` のうち使える字を、無ければ `k.keys` を返す。`commandFor`・`screenKeyOf`・`movedScreenKey`・`helpScreenLines`・`helpRowKeys`・`helpAllLines` が `k.keys` の代わりにこれを使う。
- 名前の一覧は `ScreenSettings()` (名前・既定・使える字) に持ち、`runTUI` の検査、`DefaultKeys` (`asagao keys` の表)、使えない字の知らせ (`ScreenKeyNotices`。`KeyConflicts` と並べて呼ぶ) が使う。`ActionIDs` には入れない (`space` の窓の検索に出る操作ではないため)。
- 前の版の asagao は、この 2 つの名前を知らないので起動を断る。版を戻すときは行を消す、と文書に書く。

## 7. 画面の文

キーを字で書いている所を、`screenKeyOf` から作る形に直す (`[keys]` で戻した人にも合わせるため)。

```
 y 承認して送る   e 書き換える   x 捨てる   V 印   tab 次のタブ   ? ヘルプ       (承認待ち)
 y 送る   e 直す   x 捨てる   V 印   r 全部送る   tab 次のタブ   ? ヘルプ        (未送信)
 tab 次のタブ   r 返事を書く   enter 会話   x 返事は不要   @ 頼む   ? ヘルプ      (返事待ち)
 y 中身を見て承認   enter 値を直す   e エディタで全部   x この欄は送らない   esc 戻る   ? ヘルプ  (表)
 a 受け入れる   e 直す   x 捨てる   V 印   * 全部に印   ? ヘルプ                 (案)
```

| 場所 | 直すもの |
|---|---|
| 下の案内 | `approvalFooter` (表から作るので自動)、`unsentFooter`・`proposalsFooter`・`waitingFooter` は字を直に書いている。未送信の `進める` は `送る` にする |
| 未送信の件の中の札 | `unsent.go` `unsentKeys` の `add("a", …)`・`add("d", …)` |
| ヘルプ | 「すべてのキー」(`helpAllLines`) は `screenKeys` から出る。`before` のうち、今のキーに入っている字は出さない。「この画面」で画面のキーが出るのは会話・案・会話の一覧だけ (`helpScreens`)。待っているものの上の `?` は後ろの一覧のヘルプで、`y` / `e` / `x` の 3 行 (`helpRowKeys`) が出る。これは今と同じ形のままにし、`r`・`A` は下の案内 (`r`) と「すべてのキー」で見せる。`tVerbGoAhead` は「承認して送る」にする |
| 文の中のキー (`%s` にする) | `arrive.go`: `tArriveApproval`・`tArriveApprovalBy`・`tArriveApprovalLook`。`text_approval_batch.go`: `tApvBuildHelp`。`text_approval_edit.go`: `tApvEditSaved`・`tApvExcluded`・`tApvEditedBanner`・`tApvRestored`・`tApvRowAdded`。`text_apvtable.go`: `tApvAgain`・`tApvTakenOut`・`tApvTableNote`・`tApvTableDone`。`text_unsent.go`: `tUnsentAsks`・`tUnsentWaitCheck`・`tUnsentNoFix`。`tUnsentAsks` は、競合の確かめを `enter` と書く。`tUnsentAskGoAll` は「送りますか」にする |
| `app`・`domain` の文 | `internal/app/approvals_edit.go` `tEditNeedValue` の `d`、`internal/domain/approval` の `tNotEditable` (`edit.go`)・`tNothingLeft` (`fields.go`) の `(x)`。この層はキーを知らないので、字を外す |

## 8. Web 版と Chrome 拡張

どちらにも同じキーは無いので、変えない。

- Web 版 (`internal/webui`) は、承認・外す・捨てるがどれもボタンで、キーの処理 (`keydown`) が無い。TUI のキーを書いた文も無い。
- Chrome 拡張 (`internal/chromesetup/extension`) のキーは、入力欄の `Escape` と `Cmd/Ctrl+Enter` (`compose.js`) だけ。承認はできない。

## 9・10. 直す文書・テスト・カンプ

[design-checks.md](design-checks.md) にある。

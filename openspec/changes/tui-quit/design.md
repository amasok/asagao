# 設計: コマンドとソケット

TUI の中の判定 (何を失うか・何が処理中か・1 回で決める形) は `design-state.md`。

## 1. `asagao open --list` (#369)

```
$ asagao open --list
  レーン        pid    起動したフォルダ  最後の操作  版      状態
  prj-security  48213  ~/prj/security    10:40       0.21.0  書きかけ
▸ -             52230  ~/src/madoguchi   09:20       0.22.0  なし
  prj-old       31877  ~/prj/old         12/20 18:02  -       -
```

```json
{"pid": 48213, "ppid": 48190, "lane": "prj-security", "started_at": "…", "folder": "…",
 "last_input_at": "…", "version": "0.21.0", "activity": "writing"}
```

- `version` は `asagao --version` の番号と同じ文字列 (`v` は付かない。番号の分からないビルドは `dev`)。呼ぶ側は `asagao --version` の 3 語目とそのまま比べられる。
- `activity`: `idle` (いま閉じても失うものが無い)・`writing` (閉じると消えるものがある)・`busy` (途中で切りたくない処理がある)。両方なら `writing`。英語の表は `idle`・`writing`・`busy`、日本語は `なし`・`書きかけ`・`処理中`。
- 前の版の TUI・答えが間に合わなかった TUI・形の違う答えでは、2 つの欄を**出さない** (表は `-`)。呼ぶ側は「分からない」とみなして閉じない。
- 読むだけで、画面・`open` の回数・`last_input_at` を変えない。`remote_open = false` の TUI でも出す (`info` と同じ)。
- `activity` は最後のキーの時刻を見ない。`idle` でも `quit` は `recent_input` で残すことがある。また一瞬の値なので、閉じてよいかを決めるのは `quit` だけ。
- `open --json` と MCP の `open_in_tui` の答えの `tui` には足さない (`Running.JSON()` は今のまま。`--list` だけが 2 つの欄を持つ型で書く)。

## 2. `asagao quit` (#368)

```
asagao quit [--lane <レーン> | --to <pid>] [--json]
```

| 結果 | `--json` (標準出力) | 標準エラー (`--json` なし) | 終了コード |
|---|---|---|---|
| 終わった | `{"v":1,"state":"closed","pid":48213,"lane":"prj-a"}` | `asagao (prj-a, pid 48213) が終わりました` | 0 |
| 残した | `{"v":1,"state":"kept","reason":"writing","pid":48213,"lane":"prj-a"}` | `asagao (prj-a, pid 48213) を残しました: 書きかけがあります` | 2 |
| 終わると答えたが、10 秒のうちに終わらない | `{"v":1,"state":"closing","pid":48213,"lane":"prj-a"}` | `… は終わると答えましたが、まだ動いています` | 2 |
| 動いていない | `{"v":1,"state":"not_running","lane":"prj-a"}` | `レーン prj-a の asagao の TUI は動いていません` | 3 |
| 引数の誤り (`--lane` と `--to` の両方・形の誤り) | なし (エラーは標準エラー) | エラー | 1 |

終了コードの意味は `asagao open` とそろう (1 引数、2 TUI が断った・答えない、3 相手がいない。4 は起動の `--lane` だけ)。`lane` は、レーンの無い TUI と相手を決めなかったときは `""`。

終了コード 2 には `kept` と `closing` がある。**2 のときは `state` を見る**よう、文書の表のそばに書く (`closing` は「残った」ではない)。

`kept` の `reason`:

| `reason` | いつ |
|---|---|
| `writing` | 閉じると消えるものがある (エディタを開いている間も) |
| `busy` | 途中で切りたくない処理がある |
| `recent_input` | 最後のキー・クリックから 2 秒たっていない |
| `off` | `[ui] remote_open = false` |
| `not_answering` | 1.5 秒のうちに答えない (画像の全画面・止めたプロセス)、つながらないがレーンは使われている |
| `unsupported` | 前の版の TUI で、`quit` を知らない |
| `ambiguous` | `--lane` も `--to` も無く、レーンの無い TUI が 2 つ以上ある。または、そのレーンで 2 つが答えた。どれにも頼まない (`pid` は出さない) |

Issue の 5 つに `unsupported`・`ambiguous` を足す。`not_answering` にまとめないのは、`unsupported` は何度頼んでも同じで、人が一度 `q` で閉じるしかない (次からは要らない) のに対し、`not_answering` は後で頼み直せるため。

当てはまるものが複数なら `off` → `writing` → `busy` → `recent_input` の順で最初のもの。

### 2.1 相手の決め方

- `--lane`: そのレーンのソケットだけに頼む (`open --lane` と同じ。無ければ 3 で、ほかの TUI には触らない)。答えのレーンやデータが違えば `not_running`。
- `--to <pid>`: TUI の pid か、親 (ペインのシェル) の pid。`open --to` と同じ `Choose` を使う。`remote_open = false` は `off`。親で当たるものが 2 つ以上なら `not_running` (今の `open` と同じ)。その pid の TUI が答えず、動いているのに答えない TUI (レーン付きはロックで分かる) があれば、親で 1 つ当たっていても選ばず `not_answering`。
- どちらも無い: **レーンの無い TUI がちょうど 1 つのときだけ**それ。0 なら `not_running`、2 つ以上なら `kept`・`ambiguous` (文は「`--lane` か `--to` で決めてください」)。`open` のようにフォルダや最後の操作では選ばない。開く先を間違えても見て分かるが、閉じる相手の間違いは戻せないため。切ってある TUI と、答えないが pid のプロセスが生きている `<pid>.sock` も数に入れる (残り 1 つを勝手に選ばない)。答えないもの 1 つだけなら `not_answering`。レーンを付けた TUI は選ばない (`open` と同じ)。
- `ASAGAO_LANE` は読まない (承認待ちの目印で、TUI を選ぶ値ではない)。

### 2.2 守りの決まり

- **回数**: `open` の 1 分 10 回には数えない。`quit` は残すときに画面も印も変えないので、押しつけにならない。頼み続ける呼ぶ側が `open` の分を使い切るのも防ぐ。負荷は同時 4 接続と、TUI に渡すのは同時に 1 件 (3.3) で抑える。
- **記録**: `[audit]` には書かない。Asana・GitHub への書き込みではない。
- **エージェントの中から** (`CLAUDECODE` など) 呼んでも同じに扱う。`asagao open` と同じで、同じ OS のユーザーのプロセスは自分を何とでも名乗れるため、見分けは守りにならない。失うものがあれば残るので、最悪でも「何も書いていない TUI が閉じる」だけで、それは SIGTERM で今でもできる。`approval = "required"` も関わらない (書き込みではない)。
- **終わったあとの端末**: シェルに戻ったあと標準エラーに `外からの頼み (asagao quit) で終わりました` の 1 行を出す。落ちたように見せないため。`q` と違うのはこの行だけで、終了コードは 0。

## 3. ソケット

### 3.1 要求と答え

`info` と `open` の要求・答えの形は 1 文字も変えない。要求 `op` を 2 つ足す。

```
→ {"v":1,"op":"status"}
← {"version":"0.22.0","activity":"idle"}

→ {"v":1,"op":"quit","until":1766530000123}
← {"state":"closing"}                       (このあと接続を開いたまま終わる。3.4)
← {"state":"kept","reason":"writing"}
← {"error":"bad request"}                   (形の誤り。前の版の TUI の答えも同じ)
```

- `until` (Unix ミリ秒) は、呼ぶ側が答えを待つ期限。TUI はこれを過ぎたら決して終わらない (3.3)。`quit` には必ず要り、`now + 5 秒` を超える値は `bad request`。ほかの `op` に付いていれば断る。
- `status`・`quit` の答えは、新しい型で読む。**知らない欄は読み飛ばす** (大きさは今と同じ 4 KiB まで)。次に欄を足すときに同じ問題を起こさないため。`info`・`open` の答えの読み方 (`DisallowUnknownFields`) は変えない。
- 読んだ値の検査: `version` は 1〜64 文字の `[0-9A-Za-z][0-9A-Za-z.+_-]*`、`activity` は 3 つのどれか。外れたらその TUI の 2 つの欄を両方出さない。`state`・`reason` も知っている値だけを受け、ほかは `not_answering`。
- 答えに入るのは決まった語と版だけ。何を・どこで書いているかは、ソケットにもログにもエラーにも出さない。

### 3.2 版の混ざり

今の CLI は答えの知らない欄を、今の TUI は要求の知らない欄と `op` を断る (`roundTrip`・`answer` の `DisallowUnknownFields`、`op` の検査)。

| CLI | TUI | `open --list` | `open` | `quit` |
|---|---|---|---|---|
| 新 | 新 | 2 つの欄が出る | 今と同じ | 使える |
| 新 | 古 | 並ぶ。2 つの欄は出ない (`status` は `bad request`) | 今と同じ | `kept`・`unsupported`、2 |
| 古 | 新 | 今と同じに並ぶ (`info` の形が同じ) | 今と同じ | コマンドが無い (知らないコマンド、1) |
| 古 | 古 | 今と同じ | 今と同じ | 同上 |

- `--list` は、まず今の `List` (`info`) で並べ、答えた TUI にだけ 2 つ目の接続で `status` を聞く (同時 8、1 つ 300 ms、全体で 1 秒)。`info` に「新しい欄もほしい」と書く案は、古い TUI がその要求ごと断り、聞き直しが要るので採らない。`List` を使う `open`・`open_in_tui` には接続を足さない。
- `quit` が `unsupported` になるのは、`info` には答えた TUI が `quit` に `bad request` と答えたとき。新しい CLI は正しい形しか送らないので、ほかの意味にならない。
- 起動の `asagao --lane` の「もう動いている」(`holderOf`) も `info` を使うので、どの組でも変わらない。

### 3.3 TUI に渡すところ (`tuictl`)

`answer` が `quit` を受けたら、`Accepts` が false なら `off`。そうでなければ頼みを 1 つ作って TUI に渡す。

```go
// QuitAsk is a request to end; the TUI calls Claim once it decided to end, and ends only
// when it is true. Answer is called at most once.
type QuitAsk struct { … }
func (q *QuitAsk) Claim() bool   // waiting → taken; false once given up, or past until
func (q *QuitAsk) Answer(reason string) // kept, with why
```

- 頼みの状態は `waiting` → `taken` か `givenUp` の 1 回だけ (compare-and-swap)。受けた側は 1.5 秒 (`QueueWait`) か `until` の早いほうで `givenUp` にして答える。**あとから TUI がその頼みを受けても `Claim` が false で、何もしない**。エディタを閉じたあとに終わることは無い。`Claim` は時刻が `until` を過ぎていても false。プロセスが SIGSTOP やスリープで止まり、呼ぶ側が去ったあとに動き出しても終わらない。
- 受けた側の時間切れと `Claim` が同時なら、先に CAS に勝ったほうが答えになる (`taken` なら `closing` と答える)。
- 時間切れの理由は、TUI が最後に公開した状態が `writing` なら `writing`、ほかは `not_answering`。エディタの間は Bubble Tea のループが止まるが、開く直前の `Update` で `writing` を公開してある。
- `open` の「待つのは 1 件、後のものが置き換える」箱 (`enqueue`) は使わない。混ぜると、`open` が `quit` を、`quit` が `open` を消す。`quit` は別の goroutine 1 つで渡し、前の `quit` がまだ TUI のループに入れていなければ、渡さずにすぐ上の「時間切れの理由」で答える (goroutine が溜まらない)。
- `p.Send` は、プログラムが終われば返る。まだ始まっていなければ (`program()` 待ち) 時間切れになる。
- 待つ間に TUI が自分で終わり始めた (`l.quit`。利用者の `q`) ときは、答えが来ていればそれを、無ければ `closing` と答えて同じ終わりの確かめに乗せる。今の `select` は両方が用意できているとどちらを選ぶか決まらないので、`l.quit` の側で答えを先に見る。

### 3.4 終わりの確かめ

**`closing` と答えた接続を、TUI のプロセスは閉じずに持ったまま終わる。** 呼ぶ側は同じ接続を読み、EOF (か `ECONNRESET`) を見たら「終わった」とする。

- ファイルは、プロセスが終わるとき (正常でも落ちても) に OS が閉じる。だから EOF は、頼んだそのプロセスが終わったことを示す。pid を見ないので、**pid の使い回しが起きない**。`kill(pid, 0)` は、使い回しと、親が回収していない zombie を「動いている」と読むので使わない。シグナルも送らない。
- レーンのロック (`flock`) は、`runTUI` の `defer lock.Release()` でプロセスが終わる前に外れ、落ちたときも OS が外す。だから EOF のあとはレーンが空いている。CLI はロックを見直さない (見直すと、別の人がもう起動した新しい TUI を「まだ動いている」と読む)。すぐ起こした `asagao --lane` の `TryLockName` は 50 ms おきに 3 回試すので、OS が順にファイルを閉じる間も越える。
- 接続はパッケージの変数で持つ。Go は参照の無い接続を GC のときに閉じるので、局所の変数では早い EOF になりうる。`answer` の `defer c.Close()` と 2 秒の期限は、この接続では外す。子プロセスには渡らない (close-on-exec)。
- `Listener.Close` は答えている接続を待つ (`wg`) ので、`closing` を書き終える前にプロセスが終わることは無い。
- **上限は 10 秒** (`closing` を受けてから)。ふだんは 1 秒かからない (端末を戻す・ソケットを消す・store を閉じる・ロックを外す)。過ぎたら `state: "closing"`・終了コード 2。TUI は終わる途中なので「残した」とは言わない。呼ぶ側は少し待って `quit` を頼み直せる (終わっていれば 3)。
- `closing` の前に接続が切れた (落ちた・ちょうど閉じた) ときは、`info` をもう一度聞く。答えなければ、`--lane` はロックが空いていれば、`--to` と指定なしはソケットのファイルが消えているか `kill(pid, 0)` が `ESRCH` なら `not_running`、ほかは `kept`・`not_answering`。`closed` とは言わない (頼みで終わったとは限らない)。
- CLI が答えを待つのは `until` (1.5 秒) + 0.5 秒。`Claim` の直後に TUI が止まると、CLI は `not_answering` と言い、TUI は動き出してから終わる。ここだけは避けられない (どちらかが先に決める)。`not_answering` は「確かめられなかった」で、「残った」の保証ではないと文書に書く。

### 3.5 だれが頼めるか

今の受け口のまま: 0700 のフォルダ、0600 のソケット、相手の uid が同じ接続だけ、CLI の側も相手の uid と (取れる OS では) pid を `info` の pid と照らす。別のデータ (`XDG_DATA_HOME`) の TUI には頼まない。Windows と相手を確かめられない OS では `not_running`・3 (`open` と同じ)。

同じユーザーのプロセスは誰でも頼める。それは今の `open` と同じで、できるのは「失うものが無い TUI を閉じる」ことだけ。

## 4. `busy` のときの頼み直し

TUI は手元の読み直しなど数ミリ秒の処理も `busy` と数える (design-state.md 2 章)。CLI は `busy` と答えられたら、100 ms おきに**最初の頼みから 1 秒まで**頼み直し、最後の答えを出す。頼みごとに TUI が全部を確かめ直すので、「あとで終わる」ことにはならない (CLI が返ったあとに終わることは無い)。`busy` のほかは頼み直さない。`--list` は頼み直さない。

## 5. 文書

| 場所 | 中身 |
|---|---|
| `docs/cli.md` のコマンドの表 | `quit` の行 |
| `docs/cli.md` の `asagao open` | `--list` の例に 2 列、`version`・`activity` の意味、前の版では出ないこと |
| `docs/cli.md` に `### asagao quit` | 2 章の表、`reason`、相手の決め方、起こし直す例、`not_answering` の意味、2 のときは `state` を見ること、終わる途中の TUI に渡した `open` は `queued` と答えても失われること |
| `docs/cli.md` の `--json` のエラーの表 | `quit` の 2 と 3 |
| `docs/tui.md` の「動いている TUI に開く先を渡す」のあと | 「外から終わらせる」: 残すもの (直した案・外から届いた開く先を含む)、終わったあとの 1 行。「受ける口と守り」と設定の `remote_open` に `quit` |
| `docs/en/cli.md`・`docs/en/tui.md` | 同じコミットで |

起こし直す例:

```sh
new=$(asagao --version | awk '{print $3}')
asagao open --list --json | jq -r --arg v "$new" '.tuis[] | select(.version != $v and .lane != "") | .lane' |
while read -r lane; do
  asagao quit --lane "$lane" && start_tab "$lane"   # 0 のときだけ。start_tab は、新しい tab で asagao --lane を動かすもの
done
```

## 6. テスト (ソケットと CLI)

1. 前の版との組: `info`・`open` の要求と答えのバイト列を固定で比べる。前の版の読み方 (欄と `op` を写した小さな偽物) の TUI に `--list` と `quit`、前の版の読み方の CLI で新しい TUI に `info`。
2. `Claim`: 時間切れのあと・`until` のあとは false。時間切れと同時に 1,000 回競わせ (`-race`)、「`kept` と答えたのに `taken`」「`closing` と答えたのに `givenUp`」が無い。
3. `open` と `quit` を同時に送っても、どちらも自分の答えを受ける。止まったループに `quit` を 20 回送っても goroutine が増えない。
4. 終わりの確かめ: 子プロセスで本物の `Listener` を動かし、`closing` のあと 300 ms たって終わらせる。CLI は、終わる前に返らず、返ったすぐ後に同じレーンのロックが取れる。`runtime.GC()` を挟んでも早く返らない。`SIGKILL` でも `closed`。終わらない子では、上限で `closing`・2。
5. CLI: 2 章の表の全行 (終了コードと JSON)。0・1・2 つの TUI、切ってある TUI を数に入れること、`busy` の頼み直しが 1 秒で終わること。止めた (SIGSTOP) TUI と動く TUI が 1 つずつなら `ambiguous`。
6. 外れた `version` (制御文字・65 文字)・知らない `activity` は 2 つとも出ない。答えに知らない欄があっても読める。別の uid は答えられない。
7. 全体: 一時の `XDG_*` と疑似端末で TUI を動かし、`quit` → 0 → すぐ `asagao --lane` が 4 にならない。書きかけなら画面のバイトが変わらない。

どのテストも、一時の `XDG_STATE_HOME`・`XDG_DATA_HOME` だけを使う (`testguard`)。

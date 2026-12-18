# 設計 (ソケット): TUI が受ける口・やりとり・選び方・値の検査 (Issue #297)

design.md の 1・2 章が使う下の作り。`asagao web` のソケット (`internal/webctl`、#247) の部品を使い回す。

## 0. 今の作り (design.md から移した)

- 起動の引数 `--project`・`--view`・`--task` (#281): `internal/cli/tui.go` の `startArgs` が形を確かめ (空・256 バイト・`termsafe.Safe` と改行・タブ・`--task` の形・`local:`・`--view` だけ)、`tui.StartAt` で渡す。TUI の `start.go` の `startRun` が、サイドバーの並びから探し (`findStartScope`)、タスクを読み (`startReadTask`)、開いて (`startTry`)、下の行で知らせる (`startStatus`)。見つからなければ同期のあとにもう一度。待つ間にキー・クリックが来たらやめる (`startStop`)。
- `asagao web open [<approval_id>]` (#247): `internal/webctl` が本人だけのフォルダ (`Dir`) にソケット `web.sock` を置き、`--print-url` の URL を一度きりのトークンで返す。動いていなければ裏で起動する。終了コードは条件が欠ければ 2。
- TUI の承認待ち (`!`、`approval.go`): `!` で outbox の重ね画面の「承認待ち」の段を開き、最初の読み込みでカーソルの件を「選んだ」(`apv.chosen`) にし、中身の下見が描けたら `armed`。一覧の `a` は armed の 1 件だけを承認する (読み直しでカーソルが乗っただけの件は承認しない)。
- TUI は `tea.NewProgram(m).Run()` (`runTUI`) で動き、外から `Model` に知らせる口は無い。

## 1. 置き場所と権限

### 1.1 フォルダとファイル

- フォルダ: いつも `$XDG_STATE_HOME/asagao/tui/` (`~/.local/state/asagao/tui/`)。無ければ 0700 で作る。`webctl.Dir()` のように `$XDG_RUNTIME_DIR` を先に使うと、TUI とランチャーで `XDG_RUNTIME_DIR` の有無が違うときに別のフォルダを見て「TUI が無い」(3) になり、ランチャーが TUI を二重に起動するため。
- 使うたびに (TUI の待ち受け・`open` の読み) `privateDir` と同じ確かめをする: シンボリックリンク・フォルダでない・自分の持ち物でない・ほかの人も使える (0077 のどれか) なら使わない。0700 に直すこともしない (ほかの誰かがそうしたため)。
- ソケット: 名前の無い TUI は `tui/<pid>.sock` (TUI のプロセスの pid)、名前のある TUI は `tui/n-<鍵>.sock` と `tui/n-<鍵>.lock` (design-name.md 2 章)。TUI ごとに 1 つ。パスが 104 バイト (`webctl.MaxSockPath`) を超えるなら待ち受けない。
- ファイル名の決まり: `^[1-9][0-9]{0,9}\.sock$` と `^n-[0-9a-f]{32}\.(sock|lock)$`。ほかの名前のファイルは読まず、消さない。

### 1.2 TUI の待ち受け

1. 設定 `[ui] remote_open` が偽 → 待ち受けるが、`open` には `{"error": "off"}` を答える (`info` は答え、`accepts: false` を入れる。`asagao open` が 3 と分けて 2 にできるように)。Windows、ソケットの相手の uid を確かめられない OS (`peerCheckable` が偽) → 待ち受けない。黙って (下の行にも出さない) 普通に動く。
2. `tui/<pid>.sock` がもうある (前に同じ pid の TUI が落ちた) → `Lstat` で、ソケットで自分の持ち物なら消す。そうでなければ待ち受けない。名前のある TUI は、先に名前のロックを取る (取れなければ起動を断る、design-name.md 1.1)。
   - Windows などで待ち受けられないのに `--name` を付けたときは、起動を断る (終了コード 1。名前で届かない TUI を作らない)。
3. `net.ListenUnix` のあとすぐ `chmod 0600`。`umask` は変えない (TUI は動いている間にほかの goroutine がファイルやフォルダを作るので、プロセス全体の umask を変えると、その間に作られたフォルダが 0600 になりうる)。bind から chmod までの間も、親の `tui/` が 0700 なのでほかのユーザーは届かない。
4. 待ち受けに失敗したら、名前の無い TUI は普通に動き、下の行に 1 回だけ「外から開く口を作れません: <理由>」を出す (`asagao open` は 3 で終わる)。名前のある TUI は起動を断る (design-name.md 2.2)。
5. TUI が終わるとき (`Run` が返ったあと) に閉じて消す。

### 1.3 古いソケットの掃除

TUI が落ちると `tui/<pid>.sock` (か `tui/n-<鍵>.sock`) が残る。`asagao open` (と `--list`・MCP) が読むときに片付ける。名前のソケット (`n-<鍵>.sock`) は `open`・`--list`・MCP では消さない。消すのは、その名前のロックを持った TUI だけ (design-name.md 2・2.2 章)。

- `Lstat` で、ソケットでない・自分の持ち物でない → 触らない (読まない)。
- つなぐ (待つのは 1 つ 300 ミリ秒) → `ECONNREFUSED` か `ENOENT` で、しかも **その pid のプロセスが無い** (`kill(pid, 0)` が `ESRCH`) ときだけ消す。プロセスがあるとき (待ち受けを作っている途中・別のプログラムが同じ pid) は消さず、飛ばす。
- 名前の合うものを 128 個まで読み、生きている (答えた) TUI を 32 個まで使う。消せない古いソケット (pid が別のプログラムに使い回された) が並んでも、その後ろの TUI が見えなくならないように。つなぐのは 8 本ずつ並べて行い、全部で 1 秒まで。

## 2. やりとり

### 2.1 形

1 つの接続で 1 回だけ、JSON を 1 つ送り、1 つ受ける。`webctl` と同じく:

- 相手の uid が自分と違えば、答えずに閉じる (TUI の側)。つないだ側も相手の uid を確かめる (`peerUID`)。
- 相手の pid が取れる OS (Linux の `SO_PEERCRED`、macOS の `LOCAL_PEERPID`。`LOCAL_PEERPID` は darwin だけなので build タグを `peer_bsd.go` と分ける) では、つないだ側は相手の pid がファイル名の pid と同じかも確かめ、違えば飛ばす。FreeBSD などでは pid を確かめずに通す (uid は確かめる)。
- 接続の全体は 2 秒まで (`ConnTimeout`)。読むのは `io.LimitReader` で **4 KiB** まで (`tuictl.MaxRequest`。3 つの 256 バイトの値と、エスケープされた文字があっても入る大きさ)。`DisallowUnknownFields`、`v` は 1。

```json
{"v": 1, "op": "info"}
{"v": 1, "op": "open", "from": "cli", "task": "1203455468597469", "project": "", "view": "", "approval": ""}
```

答え:

```json
{"info": {"pid": 48213, "ppid": 48190, "name": "prj-security", "store": "9f2c41d07ab35e68", "started_at": "…", "folder": "/Users/me/prj/security", "last_input_at": "…"}}
{"state": "opened"}           // または "held"・"queued"
{"error": "bad request"}      // または "bad target"・"too many"・"off"
```

- `error` は決まった短い印だけ (`bad request`・`bad target`・`too many`)。`too many` は 1 分に 10 回を超えた `open` (`info` は数えない)。受けた値を答えに入れない。
- `queued`: TUI の `Update` が 1.5 秒のうちに答えなかった (重い処理の最中)。開く先は届いていて、TUI はあとで 2.1 の決まりで移るか届けるだけにする。CLI は「届けました」と同じに出し、`--json` の `state` は `queued`。

### 2.2 TUI の中へ

- `runTUI` は `tea.NewProgram` の `p` を作ってから待ち受け、受けた `open` を `tui.Arrived(req, at, reply)` (`openArrivedMsg`、`at` は受けた時刻) にして別の goroutine から `p.Send` する。`reply` は大きさ 1 の chan。待ち受けの側は 1.5 秒だけ待ち、過ぎたら `queued` を答える。`Update` は `at` から 1.5 秒を過ぎて届いた `openArrivedMsg` を、いつも届けるだけにする (design.md 2.1 の 2。エディタ・画像の画面の間は Bubble Tea のループが止まり、`p.Send` も止まるため)。
- 同時に答える接続は 4 本まで。それを超えた接続は答えずに閉じる (エディタの間に `p.Send` を待つ goroutine がたまらないように)。`open` の `p.Send` を待っているものは 1 つだけにし、2 つ目からは `p.Send` せずに前のものを置き換える (最後に頼まれた開く先だけが届く)。
- TUI の外 (`internal/tuictl`) は `tui` を import せず、`tui` も `tuictl` を import しない (`cli` がつなぐ)。最後にキーを押した時刻は `Deps.LastInput` (`*atomic.Int64`、Unix 秒) で受け渡す。
- 続けて届いたとき: 移ってから 1 秒以内に届いた `open` は、移らずに届けるだけにする (呼ぶ側が繰り返しても画面がちらつかない)。`info` はいつでも答える。

### 2.3 `info` の中身

| 項目 | 中身 |
|---|---|
| `pid` | TUI の pid |
| `ppid` | TUI の親の pid (ペインのシェル。`--to` が親の pid でも当たるように) |
| `name` | 起動の `--name` (無ければ `""`) |
| `accepts` | `open` を受けるか (`remote_open = false` なら偽) |
| `store` | store.db の実際のパスの SHA-256 の先頭 8 バイトの 16 進 (別のデータの asagao に渡さないため、design-name.md 2.1) |
| `started_at` | TUI を起動した時刻 (RFC 3339) |
| `folder` | 起動したときのフォルダの鍵 (3.1) の実際のパス |
| `last_input_at` | 最後にキーを押した・クリックした時刻 (無ければ `started_at`) |

- tty・端末の環境変数は入れない (yugao#217 の 4-A と同じ。前に出すのは呼ぶ側が名前か pid で行う)。

### 2.4 受ける値の検査

TUI は、CLI が確かめた値でもう一度確かめる (ソケットにはほかのプロセスも書けるため)。同じ関数 `tui.CheckStart(StartAt)` を CLI の `startArgs` からも使う (今 `startArgs` にある形の検査をここへ移す)。ただし「`--task ""` のように空を明示した」の確かめ (`cmd.Flags().Changed`) は CLI に残す (#281 の「`--task` が空です」の文を変えない)。

| 値 | 決まり |
|---|---|
| `task`・`project`・`view` | #281 の 1.3 と同じ: 空でなければ、256 バイトまで、`termsafe.Safe`、改行・タブ無し。`task` は gid・`desk:…`・`gh:PVTI_…` (URL は CLI が gid に直してから送る。TUI は URL を受けない)、`local:`・`gh:new:` は断る。`view` だけは断る |
| `approval` | `approval.ValidID` で `#` を含まない (`webctl.ValidPath` と同じ) |
| 組み合わせ | `approval` と、ほかの 3 つのどれかの両方は断る。全部空も断る |
| `from` | `cli`・`mcp:<名前>` (名前は `desk` の書き手の名前の決まり) のどちらか。ほかは断る。CLI は環境変数によらず `cli` を送る (design.md 2.1 の 3) |

- `from` は呼ぶ側の自己申告で、守りの境ではない (同じユーザーのプロセスは何とでも名乗れる)。表示と「届けるだけ」の判断にだけ使う。承認の安全は「外から開いた承認は選んだにしない」(design.md 2.3) と「操作の最中は移らない」(design.md 2.1 の 5) で守る。
- 断ったら `{"error": "bad target"}`。TUI の画面には何も出さない (ほかのプロセスが壊れた値を送り続けても、利用者の下の行を埋めない)。
- 下の行に出すとき (design.md 3 章) は、値を `termsafe.String` に通し、表示の幅 24 桁で切る (gid と承認の ID は ASCII なので切らずに出せる長さ)。書き手の名前は 16 桁。

### 2.5 `open` が受けた答えの検査

`info` の答えは、ほかのプロセスが作ったソケットかもしれないものとして確かめる。

- 4 KiB まで、`DisallowUnknownFields`。名前の無いソケットは `pid` がファイル名と同じ。名前のソケットは `name` が名指しした名前と完全一致で、`n-<鍵>` が `name` から作った鍵と同じ。`store` が自分の store の印と同じ (違えば飛ばす)。
- `name` は 1 章の形 (英数字と `-`・`_`・`.` の 1〜64 文字) か空。`ppid` は正の数。
- `started_at`・`last_input_at` が今より 1 分以上先なら飛ばす (偽のソケットが「最後に操作した」でいつも選ばれないように)。
- `folder` は絶対パスで 1024 バイトまで、`termsafe.Safe` で改行・タブ無し。時刻は RFC 3339。
- どれかが外れたら、その TUI は無いものとして飛ばす (出力しない)。端末に出すときも `termsafe.String` を通す。

## 3. 選び方

### 3.1 フォルダの鍵

フォルダ F の鍵は、`repoctx.Find(F)` が見つけた `.asana.json` のフォルダ、無ければ F の git のルート (`repoctx` の `repoRoot` を `RepoRoot` として出す。`.git` がファイルの worktree もルートになる)、無ければ F。どれも実際のパス (`filepath.EvalSymlinks`)。

合うかどうかは「呼んだ側のフォルダ (鍵ではなくそのもの) が、TUI の鍵のフォルダの中 (同じか下)」で見る。いくつも合えば、鍵がいちばん深い TUI を選ぶ (`~/src/a` と `~/src/a/.worktrees/x` の TUI があり、`~/src/a/.worktrees/x/sub` から呼べば後者)。`.asana.json` を置いたサブフォルダから呼んだときも合う。

- TUI は起動したときのフォルダで 1 回だけ決める (あとで `cd` することは無い)。`.asana.json` が読めない・誤りでもエラーにせず、git のルートか F を使う。
- `asagao open` は、`--folder <F>` があればそれ、無ければ自分のフォルダで決める。ランチャーが自分のフォルダで動くときのために `--folder` を置く。MCP は MCP のサーバーのフォルダ (`get_context` と同じ)。

### 3.2 順番

1. `--to <pid>`: その pid の TUI。無ければ終了コード 3 (ほかには渡さない)。`chosen_by: "to"`。
2. 動いている TUI が 1 つだけ → それ。`only`。
3. フォルダが合う TUI がある (3.1) → 鍵のいちばん深いもの、その中で `last_input_at` が新しいもの。`folder`。
4. ほか → 全部の中で `last_input_at` が新しいもの。`recent`。
5. 同じ時刻なら `started_at` が新しいもの、それも同じなら pid の大きいもの。

- `accepts` が偽 (`remote_open = false`) の TUI は、名前なしの選び方から外す。外したために渡す先が無く、外した TUI があれば、3 ではなく 2 (`off`) で終わる (動いているが切ってあることを、呼ぶ側が分けられるように)。

- あいまいでもエラーにしない (yugao#217 の「無ければ最後に操作したもの」)。`candidates` に読めた TUI の数を返すので、呼ぶ側は 2 以上のとき `--list` で確かめられる。
- フォルダの鍵がどれとも合わないとき、`--strict-folder` のような「合わなければ渡さない」は足さない (要るなら `--to` を使う)。

## 4. コードの置き場所

| パッケージ | 足すもの |
|---|---|
| `internal/webctl` | 今の `privateDir`・`ownedByMe`・`peerUID` と古いソケットの確かめを、名前を出して共通にする: `PrivateSubdir(dir, name)`・`RemoveStaleSocket(path)`・`PeerUID`・`PeerPID` (新、`peer_linux.go`・`peer_darwin.go`、ほかは取れない)。`web.sock` の `Listen` (umask を使う) と振る舞いは変えない |
| `internal/repoctx` | `repoRoot` を `RepoRoot` として出す |
| `internal/tuictl` (新) | やりとりの型 (`Request`・`Answer`・`Info`)、`Listen(dir, info, open)`、`List(dir) []Running` (掃除を含む)、`Choose(list, key, to)`、`Send(r Running, req)`、`FolderKey(dir)`、答えの検査。unix だけで、ほかは断る (`tuictl_other.go`) |
| `internal/tui` | `CheckStart`、`Arrived`・`openArrivedMsg`、`m.composing()`、`m.arrived` と `ctrl+o`・閉じたときの y/N、外から開いた承認 (`apv.want`)、移った直後のキーを捨てる、`Deps.LastInput` |
| `internal/cli` | `open` のコマンド (`open.go`)、`runTUI` で待ち受けてつなぐ、`startArgs` を `CheckStart` に寄せる、`asanaURLArgs` の対象に `open` |
| `internal/settings` | `[ui] remote_open` (`*bool`、空は有効) |
| `internal/mcpserver` | `open_in_tui` (段 2) |

- `archtest`: `tui` は `tuictl`・`webctl` を import しない、を足す。

## 5. 選ばなかった形 (design.md から移した)

- **`asagao --task` を、動いている TUI があればそこへ渡す形にする**: 起動のつもりで書いたものが別の tab に飛ぶ。起動と渡すは別のコマンドにする (Issue の仮の名前どおり)。
- **`asagao tui open` (yugao と同じ名前)**: asagao には `tui` のサブコマンドが無く、ルートのコマンドが TUI。`asagao open` にする。yugao には名前ではなく、引数・終了コード・`--json` の形をそろえる。
- **ソケットを 1 つにして、TUI どうしで取り合う**: 複数の TUI を選べない。TUI ごとに 1 つにして、呼ぶ側が選ぶ (design-socket.md 1 章)。
- **書きかけがあるときも移り、書きかけを下書きに残す**: 入力欄・選ぶ画面・y/n・エディタの全部に「残して戻す」を作ることになる。移らずに印を出すほうが壊れない。
- **書きかけを閉じたら自分で移る**: 閉じてすぐ次の操作をすると、そのキーが新しい画面に効く。`ctrl+o` で移る。

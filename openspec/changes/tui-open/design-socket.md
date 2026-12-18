# 設計 (ソケット): TUI が受ける口・やりとり・選び方・値の検査 (Issue #297)

design.md の 1・2 章が使う下の作り。`asagao web` のソケット (`internal/webctl`、#247) の部品を使い回す。

## 1. 置き場所と権限

### 1.1 フォルダとファイル

- フォルダ: `webctl.Dir()` (`$XDG_RUNTIME_DIR/asagao`、使えなければ `$XDG_STATE_HOME/asagao` = `~/.local/state/asagao`) の下の `tui/`。無ければ 0700 で作る。
- 使うたびに (TUI の待ち受け・`open` の読み) `privateDir` と同じ確かめをする: シンボリックリンク・フォルダでない・自分の持ち物でない・ほかの人も使える (0077 のどれか) なら使わない。0700 に直すこともしない (ほかの誰かがそうしたため)。
- ソケット: `tui/<pid>.sock` (TUI のプロセスの pid)。TUI ごとに 1 つ。パスが 104 バイト (`webctl.MaxSockPath`) を超えるなら待ち受けない。
- 名前の決まり: `^[1-9][0-9]{0,9}\.sock$`。ほかの名前のファイルは読まず、消さない。

### 1.2 TUI の待ち受け

1. 設定 `[ui] remote_open` が偽、Windows、ソケットの相手の uid を確かめられない OS (`peerCheckable` が偽) → 待ち受けない。黙って (下の行にも出さない) 普通に動く。
2. `tui/<pid>.sock` がもうある (前に同じ pid の TUI が落ちた) → `Lstat` で、ソケットで自分の持ち物なら消す。そうでなければ待ち受けない。
3. `umask 0177` の下で `net.ListenUnix`、そのあと `chmod 0600` (`webctl.Listen` と同じ手順。`umaskMu` も共通)。
4. 待ち受けに失敗したら、TUI は普通に動き、下の行に 1 回だけ「外から開く口を作れません: <理由>」を出す (`asagao open` は 3 で終わる)。
5. TUI が終わるとき (`Run` が返ったあと) に閉じて消す。

### 1.3 古いソケットの掃除

TUI が落ちると `tui/<pid>.sock` が残る。`asagao open` (と `--list`・MCP) が読むときに片付ける。

- `Lstat` で、ソケットでない・自分の持ち物でない → 触らない (読まない)。
- つなぐ (待つのは 1 つ 300 ミリ秒) → `ECONNREFUSED` か `ENOENT` で、しかも **その pid のプロセスが無い** (`kill(pid, 0)` が `ESRCH`) ときだけ消す。プロセスがあるとき (待ち受けを作っている途中・別のプログラムが同じ pid) は消さず、飛ばす。
- 一度に見るのは 32 個まで (名前の順)。つなぐのは並べて行い、全部で 1 秒まで。

## 2. やりとり

### 2.1 形

1 つの接続で 1 回だけ、JSON を 1 つ送り、1 つ受ける。`webctl` と同じく:

- 相手の uid が自分と違えば、答えずに閉じる (TUI の側)。つないだ側も相手の uid を確かめる (`peerUID`)。
- 相手の pid が取れる OS (Linux の `SO_PEERCRED`、macOS の `LOCAL_PEERPID`) では、つないだ側は相手の pid がファイル名の pid と同じかも確かめ、違えば飛ばす。
- 接続の全体は 2 秒まで (`ConnTimeout`)。読むのは `io.LimitReader` で **4 KiB** まで (`tuictl.MaxRequest`。3 つの 256 バイトの値と、エスケープされた文字があっても入る大きさ)。`DisallowUnknownFields`、`v` は 1。

```json
{"v": 1, "op": "info"}
{"v": 1, "op": "open", "from": "cli", "task": "1203455468597469", "project": "", "view": "", "approval": ""}
```

答え:

```json
{"info": {"pid": 48213, "started_at": "…", "folder": "/Users/me/src/madoguchi", "tty": "/dev/ttys004", "pane": {"TMUX_PANE": "%3"}, "last_input_at": "…"}}
{"state": "moved"}            // または "held"・"queued"
{"error": "bad request"}      // または "bad target"
```

- `error` は決まった短い印だけ (`bad request`・`bad target`)。受けた値を答えに入れない。
- `queued`: TUI の `Update` が 1.5 秒のうちに答えなかった (重い処理の最中)。開く先は届いていて、TUI はあとで 2.1 の決まりで移るか届けるだけにする。CLI は「届けました」と同じに出し、`--json` の `state` は `queued`。

### 2.2 TUI の中へ

- `runTUI` は `tea.NewProgram` の `p` を作ってから待ち受け、受けた `open` を `tui.Arrived(req, reply)` (`openArrivedMsg`) にして別の goroutine から `p.Send` する。`reply` は大きさ 1 の chan。待ち受けの側は 1.5 秒だけ待つ。
- TUI の外 (`internal/tuictl`) は `tui` を import せず、`tui` も `tuictl` を import しない (`cli` がつなぐ)。最後にキーを押した時刻は `Deps.LastInput` (`*atomic.Int64`、Unix 秒) で受け渡す。
- 続けて届いたとき: 移ってから 1 秒以内に届いた `open` は、移らずに届けるだけにする (呼ぶ側が繰り返しても画面がちらつかない)。`info` はいつでも答える。

### 2.3 `info` の中身

| 項目 | 中身 |
|---|---|
| `pid` | TUI の pid |
| `started_at` | TUI を起動した時刻 (RFC 3339) |
| `folder` | 起動したときのフォルダの鍵 (3.1) の実際のパス |
| `tty` | TUI の端末 (`/dev/ttys004`・`/dev/pts/3`)。起動のときに 1 回、標準入力の端末の `Rdev` と同じ文字デバイスを `/dev/ttys*`・`/dev/pts/*` から探す。分からなければ空 |
| `pane` | 端末の多重化ツール・端末の環境変数のうち決めた名前のものだけ: `TMUX_PANE`・`WEZTERM_PANE`・`KITTY_WINDOW_ID`・`ZELLIJ_SESSION_NAME`・`ZELLIJ_PANE_ID`・`ITERM_SESSION_ID`・`TERM_SESSION_ID`・`WT_SESSION` (herdr の印が分かれば足す)。値は表示できる ASCII で 128 バイトまでのものだけ |
| `last_input_at` | 最後にキーを押した・クリックした時刻 (無ければ `started_at`) |

- 環境変数のほか (トークン・ほかの変数) は入れない。

### 2.4 受ける値の検査

TUI は、CLI が確かめた値でもう一度確かめる (ソケットにはほかのプロセスも書けるため)。同じ関数 `tui.CheckStart(StartAt)` を CLI の `startArgs` からも使う (今 `startArgs` にある形の検査をここへ移す)。

| 値 | 決まり |
|---|---|
| `task`・`project`・`view` | #281 の 1.3 と同じ: 空でなければ、256 バイトまで、`termsafe.Safe`、改行・タブ無し。`task` は gid・`desk:…`・`gh:PVTI_…` (URL は CLI が gid に直してから送る。TUI は URL を受けない)、`local:`・`gh:new:` は断る。`view` だけは断る |
| `approval` | `approval.ValidID` で `#` を含まない (`webctl.ValidPath` と同じ) |
| 組み合わせ | `approval` と、ほかの 3 つのどれかの両方は断る。全部空も断る |
| `from` | `cli`・`cli:agent`・`mcp:<名前>` (名前は `desk` の書き手の名前の決まり) のどれか。ほかは断る |

- 断ったら `{"error": "bad target"}`。TUI の画面には何も出さない (ほかのプロセスが壊れた値を送り続けても、利用者の下の行を埋めない)。
- 下の行に出すとき (design.md 3 章) は、値を `termsafe.String` に通し、表示の幅 24 桁で切る (gid と承認の ID は ASCII なので切らずに出せる長さ)。書き手の名前は 16 桁。

### 2.5 `open` が受けた答えの検査

`info` の答えは、ほかのプロセスが作ったソケットかもしれないものとして確かめる。

- 4 KiB まで、`DisallowUnknownFields`。`pid` はファイル名と同じ。
- `folder` は絶対パスで 1024 バイトまで、`termsafe.Safe` で改行・タブ無し。`tty` は `/dev/` で始まる表示できる ASCII で 64 バイトまで。`pane` の名前は 2.3 の表のものだけ、値は表示できる ASCII で 128 バイトまで。時刻は RFC 3339。
- どれかが外れたら、その TUI は無いものとして飛ばす (出力しない)。端末に出すときも `termsafe.String` を通す。

## 3. 選び方

### 3.1 フォルダの鍵

フォルダ F の鍵は、`repoctx.Find(F)` が見つけた `.asana.json` のフォルダ、無ければ F の git のルート (`repoctx` の `repoRoot` と同じ見つけ方)、無ければ F。どれも実際のパス (`filepath.EvalSymlinks`)。

- TUI は起動したときのフォルダで 1 回だけ決める (あとで `cd` することは無い)。`.asana.json` が読めない・誤りでもエラーにせず、git のルートか F を使う。
- `asagao open` は、`--folder <F>` があればそれ、無ければ自分のフォルダで決める。ランチャーが自分のフォルダで動くときのために `--folder` を置く。MCP は MCP のサーバーのフォルダ (`get_context` と同じ)。

### 3.2 順番

1. `--to <pid>`: その pid の TUI。無ければ終了コード 3 (ほかには渡さない)。`chosen_by: "to"`。
2. 動いている TUI が 1 つだけ → それ。`only`。
3. フォルダの鍵が同じ TUI がある → その中で `last_input_at` が新しいもの。`folder`。
4. ほか → 全部の中で `last_input_at` が新しいもの。`recent`。
5. 同じ時刻なら `started_at` が新しいもの、それも同じなら pid の大きいもの。

- あいまいでもエラーにしない (yugao#217 の「無ければ最後に操作したもの」)。`candidates` に読めた TUI の数を返すので、呼ぶ側は 2 以上のとき `--list` で確かめられる。
- フォルダの鍵がどれとも合わないとき、`--strict-folder` のような「合わなければ渡さない」は足さない (要るなら `--to` を使う)。

## 4. コードの置き場所

| パッケージ | 足すもの |
|---|---|
| `internal/webctl` | 今の `privateDir`・`ownedByMe`・`peerUID`・`Listen` の待ち受けの手順を、名前を出して共通にする: `PrivateSubdir(dir, name)`・`ListenPrivate(path)` (古いソケットの確かめ・umask・chmod)・`PeerUID`・`PeerPID` (新、`peer_linux.go`・`peer_bsd.go`)。`web.sock` の振る舞いは変えない |
| `internal/tuictl` (新) | やりとりの型 (`Request`・`Answer`・`Info`)、`Listen(dir, info, open)`、`List(dir) []Running` (掃除を含む)、`Choose(list, key, to)`、`Send(r Running, req)`、`FolderKey(dir)`、答えの検査。unix だけで、ほかは断る (`tuictl_other.go`) |
| `internal/tui` | `CheckStart`、`Arrived`・`openArrivedMsg`、`m.composing()`、`m.arrived` と `@`、外から開いた承認 (`apv.want`)、移った直後のキーを捨てる、`Deps.LastInput` |
| `internal/cli` | `open` のコマンド (`open.go`)、`runTUI` で待ち受けてつなぐ、`startArgs` を `CheckStart` に寄せる、`asanaURLArgs` の対象に `open` |
| `internal/settings` | `[ui] remote_open` (`*bool`、空は有効) |
| `internal/mcpserver` | `open_in_tui` (段 2) |

- `archtest`: `tui` は `tuictl`・`webctl` を import しない、を足す。

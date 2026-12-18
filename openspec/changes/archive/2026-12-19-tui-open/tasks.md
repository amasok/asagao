# タスク

設計のレビューと利用者の確認の後に実装する。#294 (approval-edit-batch) と #296 (desk-assignee) を main に取り込んだあとに始める (TUI の状態と docs/tui.md がぶつかるため)。各段は、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。移行は無い。

## 1. 共通の部品と TUI のソケット (段 1、ブランチ `tui-open-1`)

- [x] 1.1 `internal/webctl/webctl_unix.go`: `privateDir`・`ownedByMe`・`peerUID` と古いソケットの確かめを `PrivateSubdir`・`RemoveStaleSocket`・`PeerUID` として出す。`Listen` (web.sock) の振る舞いは変えない。`peer_linux.go`・`peer_darwin.go` (新、`peer_bsd.go` から分ける) に `PeerPID`。`internal/repoctx`: `RepoRoot` を出す (design-socket.md 1.1・1.2・3.1・4 章)
- [x] 1.2 `internal/tuictl/` (新): `Request`・`Answer`・`Info`、`Listen(dir, info, open)` (`$XDG_STATE_HOME/asagao/tui/`、umask を変えずに chmod 0600、uid の確かめ・4 KiB・2 秒・1 接続 1 回・`DisallowUnknownFields`・同時 4 本)、`List(dir)` (名前の決まり・128 個読んで生きている 32 個・8 本ずつ・1 秒、古いソケットはプロセスが無いときだけ消す)、`Choose` (`to` → 1 つ → 呼んだフォルダを含む鍵のいちばん深いもの → 最後の操作 → 起動の時刻 → pid)、`Send`、`FolderKey`、答えの検査 (`folder`・`name`・`store`・時刻 (先の時刻は飛ばす)・pid)。`tuictl_other.go` は断る (design-socket.md 1〜3 章)
- [x] 1.3 `internal/settings`: `[ui] remote_open` (`*bool`、空は有効)。`docs` の設定の表 (design.md 5 章)
- [x] 1.5 `internal/tuictl`: 名前 (design-name.md): `ValidName`、`NameKey` (SHA-256 の先頭 16 バイトの 16 進)、`n-<鍵>.lock` の `TryLockName` (取れなければ持ち主の pid を `info` で聞く)、`n-<鍵>.sock` の待ち受け、待ち受けたソケットの `dev`・`ino` を 30 秒ごとと受けるたびに比べる (置き換えられたらやめて知らせる)、`SendNamed` (そのソケットだけにつなぐ・`name`・`pid`・`store` を比べる・合わなければ 3・ほかを読まない)、`info` に `ppid`・`name`・`store`、`open` は 1 分に 10 回まで (`too many`)、`List` は名前のある TUI を名前なしの選び方から外す
- [x] 1.4 `internal/archtest`: `internal/tui` は `internal/tuictl`・`internal/webctl` を import しない (design-socket.md 4 章)

## 2. TUI が受ける (段 1)

- [x] 2.1 `internal/tui/start.go`: `CheckStart(StartAt) error` (今の `cli.startArgs` の形の検査を移す)、`newStartArrived(want)` (`--task` は `startReadTask` で読む、最初のサイドバーの読み込みが済んでいれば `scopesOK` を立てて `startTry`、済んでいなければ `startOnScopes` に任せる、決まっていない起動の引数の start は置き換える)、文の頭「外から開きました: 」と書き手 (design.md 2.3、design-socket.md 2.4)
- [x] 2.2 `internal/tui/arrive.go` (新): `Arrived(req, reply)`・`openArrivedMsg`、`from` (`cli`・`mcp:<名前>`) と値の検査、`remote_open = false` は `off` で断る、移るか届けるだけか (期限の 1.5 秒を過ぎて届いた・エージェント・書きかけ・最後のキーから 2 秒以内・承認待ちを見ている最中の `--approval`・移ってから 1 秒以内)、`m.arrived` (1 つ、10 分で捨てる)、`ctrl+o` (`open_arrived`) で移る、移った直後 0.4 秒のキーとクリックを `startStop` より前で捨てる、`Deps.LastInput` に時刻を書く (キー・クリック・`tea.FocusMsg`) (design.md 2.1・2.3・2.4、design-socket.md 2.2)
- [x] 2.3 `internal/tui/arrive.go`: `m.composing()` に、下の行の入力・検索・選ぶ画面・y/n の問い (`bulkAsk`・`apv.ask`・提案と会話の一覧の `confirm`・anchor の確かめ)・エディタ (新しい `m.editorOpen` を、用意の Cmd を返したときに立て、done の msg (エラーの道も) で下ろす: `edit.go`・`anchor.go`・`project_brief.go`・`project_overview.go`・`projects.go`)・承認を送っている最中・passkey の画面・質問の重ね画面 (入力・待ち・答え)・印を付けたタスクと選んだ承認、#294 の書き換えの下書き、#296 の入力を集める。`overlayKind`・`promptKind` の全部を分けた表のテスト (design.md 2.2)
- [x] 2.4 `internal/tui/approval.go`: `apv.want` (外から開いた承認)。最初の一覧の読み込みでカーソルを置き、画面が替わって 1 秒は確定のキー (`a`・`enter`・`d`・`x`・`e`・`y`・`space`) を受けない、`chosen`・`armed` は空のまま。その件で `a` を押したら、分割の画面でも狭い画面でも案内だけ。キーで選んだら `apv.want` を消す。一覧に無ければ知らせる (design.md 2.3・3.3)
- [x] 2.5 `internal/tui/view.go`・`arrive.go`: 下の行の右の `↪ (ctrl+o)` の印 (幅が足りなければ `↪`)、書きかけ (だけ) で届けたものを、書きかけが閉じたときに「移りますか (y/N)」で聞く (聞き始めて 0.4 秒はキーを捨てる、`y` 以外は移らない、印は残る) (design.md 2.1・3.2)
- [x] 2.6 `internal/tui/keymap.go`・`help.go`: `ctrl+o` (`open_arrived`) をキーの表とヘルプに

## 3. CLI (段 1)

- [x] 3.1 `internal/cli/open.go` (新): `asagao open` (`--task`・`--project`・`--view`・`--approval`・`--name`・`--to` (TUI か親の pid)・`--folder`・`--list`・`--json`)。検査は `CheckStart` と `approval.ValidID` と `ValidName`、`--name` と `--to`・`--folder` は一緒に使えない。出力の文・`--json` の形 (`v`・`name`・`opened`)・終了コード 0/1/2/3 (`exitError`)。`--task` などの空の明示 (`Changed`) の確かめは CLI に残す (design.md 1 章)
- [x] 3.2 `internal/cli/asanaurl.go`: `open` の `--task`・`--project` の URL を gid に直す
- [x] 3.3 `internal/cli/root.go`・`tui.go`: ルートに `--name` (形の検査、同じ名前が動いていれば終了コード 4 と案内、`--json` の答え、待ち受けられない OS では断る) (design-name.md 1 章)。`startArgs` を `CheckStart` に寄せる。`runTUI` で `p := tea.NewProgram(…)` のあと `tuictl.Listen` (`[ui] remote_open`)、受けた `open` を `p.Send(tui.Arrived(…))`、1.5 秒待って `queued`。`Deps.LastInput`。終わるときに閉じる (design-socket.md 1.2・2.2)
- [x] 3.4 文書: `docs/tui.md` (「動いている TUI に開く先を渡す」の節・キーの表の `ctrl+o`)・`docs/cli.md` (`asagao open`、「`--json` のときのエラー」の表に終了コード 3 の行)・`docs/web.md` (1 行)、英語版 (design.md 6 章)。中身: - `docs/tui.md`: 「始める場所を決める」の後ろに「動いている TUI に開く先を渡す」の節 (例・`--name`・選び方・書きかけのとき・y/N と `ctrl+o`・承認待ちを開いたときの `a`・herdr の例)。キーの表に `ctrl+o`。 - `docs/cli.md`: `asagao open` (引数・出力・終了コード・`--json`)。`docs/mcp.md`: `open_in_tui`。`docs/web.md` の「asagao web open」に、TUI には `asagao open` と 1 行。 - 英語版 (`docs/en/` の同じ 4 つ)。`asagao open --help`。

## 4. テスト (段 1)

- [x] 4.1 `tuictl`: ソケットとフォルダの権限 (0600・0700)、フォルダがシンボリックリンク・ほかの人も使える・他人の持ち物なら使わない、別の uid の接続を断る (`peerOK` を差し替える)、4 KiB を超える・知らない項目・`v` 違いを断る、古いソケットはプロセスが無いときだけ消す (プロセスがあれば消さない)、ソケットでないファイル・名前の合わないファイルに触らない、答えの検査 (制御文字の `folder`・形の違う `name`・先の時刻・pid の違い) で飛ばす、`Choose` の順番 (`to`・1 つ・フォルダ・最後の操作・同じ時刻)
- [x] 4.2 TUI: 書きかけの各状態 (2.3 の全部) で届けるだけになり、書きかけが壊れない (質問の答えが捨てられない、印が落ちない)。書きかけが無ければ移る。エージェントからは届けるだけ。最後のキーから 2 秒以内・承認待ちを見ている最中の `--approval`・期限を過ぎて届いたもの (エディタを閉じた直後) は届けるだけ。起動の直後 (サイドバーを読む前) に届いた `--task` が、読んだあとに開く。`ctrl+o` で移る、新しく届いたら置き換わる、10 分で消える。移った直後のキーが効かない (`c` で完了にならない)。移ってから 1 秒以内の 2 回目は届けるだけ。`--approval` でカーソルが乗り、`a` で承認されない、`j`/`k` で選んで下見のあとは承認できる。一覧に無い承認の知らせ。見つからない開く先が同期のあとに開く (#281 と同じ)。値の形の誤り・`from` の誤りは断り、画面に何も出ない。下の行に制御文字が出ない
- [x] 4.5 名前: 名前の形 (65 文字・空白・`/`・制御文字を断る)、同じ名前で起動すると 4 (ロックはプロセスが終われば外れる)、`--name` で名指しした TUI だけに届き、無ければ 3 でほかの TUI に届かない、答えの `name` が違う・`pid` が相手と違う・`store` が違うソケットには渡さない、大文字と小文字の違う名前は別、名前なしの `open` は名前のある TUI に届かない、ソケットを置き換えられた TUI は作り直して知らせる、`open` は名前のソケットを消さない、ロックが持たれていて答えないときは 2 (`not_answering`)・持たれていなければ 3、名前のある TUI が起動のときに待ち受けられなければ 1 でロックを外す、動いている間に消されたソケットを作り直す・作り直せなければ名前を手放す、ロックを調べる共有のロックの一瞬に起動した TUI が断られない、エディタの間に届いたものはエディタを閉じたときに y/N で聞く、1 分に 11 回目は 2、`remote_open = false` の TUI は 2 (`off`、名前なしでも名前ありでも)、`CLAUDECODE=1` の中から呼んだ `asagao open` でも人として移る、名前で 2 つが答えたら 2 (`ambiguous_name`。偽のソケットで作る)、`--to` が親の pid でも当たる (親で当たる TUI が 2 つなら 3)
- [x] 4.3 CLI: 動いていないときに 3 (`--json` は `not_running`)、`--to` が無い pid で 3、`--approval` と `--task` で 1、何も無しで 1、URL が gid になって届く、`--list --json` の形、`--folder` で選ばれる TUI が変わる、Windows で 3 (ビルドの札で分けたテスト)
- [x] 4.4 `webctl`: 共通にしたあとも `web open` のテストがそのまま通る

## 5. MCP (段 2、ブランチ `tui-open-2`)

- [x] 5.1 `internal/mcpserver/open_in_tui.go` (新。`open_unix.go` はファイルを開く別のもの): `open_in_tui` (`task`・`project`・`view`・`approval`・`name`・`to_pid`)、検査は `CheckStart` と `approval.ValidID`、書き手 `mcp:<名前>`、フォルダの鍵はサーバーのフォルダ、答えは `open --json` と同じ形、届かないときもエラーにせず `not_running`・`refused`・`not_answering` を分ける (design.md 4 章)
- [x] 5.2 文書: `docs/mcp.md`・`docs/en/mcp.md`
- [x] 5.3 テスト: 届けるだけになる (TUI が書きかけでなくても)、`not_running`、値の誤り

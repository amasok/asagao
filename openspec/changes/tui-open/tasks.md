# タスク

設計のレビューと利用者の確認の後に実装する。#294 (approval-edit-batch) と #296 (desk-assignee) を main に取り込んだあとに始める (TUI の状態と docs/tui.md がぶつかるため)。各段は、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。移行は無い。

## 1. 共通の部品と TUI のソケット (段 1、ブランチ `tui-open-1`)

- [ ] 1.1 `internal/webctl/webctl_unix.go`: `privateDir`・`ownedByMe`・`peerUID` と古いソケットの確かめを `PrivateSubdir`・`RemoveStaleSocket`・`PeerUID` として出す。`Listen` (web.sock) の振る舞いは変えない。`peer_linux.go`・`peer_darwin.go` (新、`peer_bsd.go` から分ける) に `PeerPID`。`internal/repoctx`: `RepoRoot` を出す (design-socket.md 1.1・1.2・3.1・4 章)
- [ ] 1.2 `internal/tuictl/` (新): `Request`・`Answer`・`Info`、`Listen(dir, info, open)` (`$XDG_STATE_HOME/asagao/tui/`、umask を変えずに chmod 0600、uid の確かめ・4 KiB・2 秒・1 接続 1 回・`DisallowUnknownFields`・同時 4 本)、`List(dir)` (名前の決まり・128 個読んで生きている 32 個・8 本ずつ・1 秒、古いソケットはプロセスが無いときだけ消す)、`Choose` (`to` → 1 つ → 呼んだフォルダを含む鍵のいちばん深いもの → 最後の操作 → 起動の時刻 → pid)、`Send`、`FolderKey`、答えの検査 (`folder`・`tty`・`pane` の名前と `HERDR_`・時刻 (先の時刻は飛ばす)・pid)。`tuictl_other.go` は断る (design-socket.md 1〜3 章)
- [ ] 1.3 `internal/settings`: `[ui] remote_open` (`*bool`、空は有効)。`docs` の設定の表 (design.md 5 章)
- [ ] 1.4 `internal/archtest`: `internal/tui` は `internal/tuictl`・`internal/webctl` を import しない (design-socket.md 4 章)

## 2. TUI が受ける (段 1)

- [ ] 2.1 `internal/tui/start.go`: `CheckStart(StartAt) error` (今の `cli.startArgs` の形の検査を移す)、`newStartArrived(want)` (`--task` は `startReadTask` で読む、最初のサイドバーの読み込みが済んでいれば `scopesOK` を立てて `startTry`、済んでいなければ `startOnScopes` に任せる、決まっていない起動の引数の start は置き換える)、文の頭「外から開きました: 」と書き手 (design.md 2.3、design-socket.md 2.4)
- [ ] 2.2 `internal/tui/arrive.go` (新): `Arrived(req, reply)`・`openArrivedMsg`、`from` と値の検査、移るか届けるだけか (期限の 1.5 秒を過ぎて届いた・エージェント・書きかけ・最後のキーから 2 秒以内・承認待ちを見ている最中の `--approval`・移ってから 1 秒以内)、`m.arrived` (1 つ、10 分で捨てる)、`ctrl+o` (`open_arrived`) で移る、移った直後 0.4 秒のキーとクリックを `startStop` より前で捨てる、`Deps.LastInput` に時刻を書く (キー・クリック・`tea.FocusMsg`) (design.md 2.1・2.3・2.4、design-socket.md 2.2)
- [ ] 2.3 `internal/tui/arrive.go`: `m.composing()` に、下の行の入力・検索・選ぶ画面・y/n の問い (`bulkAsk`・`apv.ask`・提案と会話の一覧の `confirm`・anchor の確かめ)・エディタ (新しい `m.editorOpen` を、用意の Cmd を返したときに立て、done の msg (エラーの道も) で下ろす: `edit.go`・`anchor.go`・`project_brief.go`・`project_overview.go`・`projects.go`)・承認を送っている最中・passkey の画面・質問の重ね画面 (入力・待ち・答え)・印を付けたタスクと選んだ承認、#294 の書き換えの下書き、#296 の入力を集める。`overlayKind`・`promptKind` の全部を分けた表のテスト (design.md 2.2)
- [ ] 2.4 `internal/tui/approval.go`: `apv.want` (外から開いた承認)。最初の一覧の読み込みでカーソルを置き、`chosen`・`armed` は空のまま。その件で `a` を押したら、分割の画面でも狭い画面でも案内だけ。キーで選んだら `apv.want` を消す。一覧に無ければ知らせる (design.md 2.3・3.3)
- [ ] 2.5 `internal/tui/view.go`: 下の行の右の `↪ (ctrl+o)` の印 (幅が足りなければ `↪`)、書きかけを閉じたときの 1 回の知らせ (design.md 3.2)
- [ ] 2.6 `internal/tui/keymap.go`・`help.go`: `ctrl+o` (`open_arrived`) をキーの表とヘルプに

## 3. CLI (段 1)

- [ ] 3.1 `internal/cli/open.go` (新): `asagao open` (`--task`・`--project`・`--view`・`--approval`・`--to`・`--folder`・`--list`・`--json`)。検査は `CheckStart` と `approval.ValidID`。出力の文・`--json` の形・終了コード 0/1/3 (`exitError{code: 3}`)。`--task` などの空の明示 (`Changed`) の確かめは CLI に残す (design.md 1 章)
- [ ] 3.2 `internal/cli/asanaurl.go`: `open` の `--task`・`--project` の URL を gid に直す
- [ ] 3.3 `internal/cli/tui.go`: `startArgs` を `CheckStart` に寄せる。`runTUI` で `p := tea.NewProgram(…)` のあと `tuictl.Listen` (`[ui] remote_open`)、受けた `open` を `p.Send(tui.Arrived(…))`、1.5 秒待って `queued`。`Deps.LastInput`。終わるときに閉じる (design-socket.md 1.2・2.2)
- [ ] 3.4 文書: `docs/tui.md` (「動いている TUI に開く先を渡す」の節・キーの表の `ctrl+o`)・`docs/cli.md` (`asagao open`、「`--json` のときのエラー」の表に終了コード 3 の行)・`docs/web.md` (1 行)、英語版 (design.md 6 章)

## 4. テスト (段 1)

- [ ] 4.1 `tuictl`: ソケットとフォルダの権限 (0600・0700)、フォルダがシンボリックリンク・ほかの人も使える・他人の持ち物なら使わない、別の uid の接続を断る (`peerOK` を差し替える)、4 KiB を超える・知らない項目・`v` 違いを断る、古いソケットはプロセスが無いときだけ消す (プロセスがあれば消さない)、ソケットでないファイル・名前の合わないファイルに触らない、答えの検査 (制御文字の `folder`・長い `pane`・知らない `pane` の名前・pid の違い) で飛ばす、`Choose` の順番 (`to`・1 つ・フォルダ・最後の操作・同じ時刻)
- [ ] 4.2 TUI: 書きかけの各状態 (2.3 の全部) で届けるだけになり、書きかけが壊れない (質問の答えが捨てられない、印が落ちない)。書きかけが無ければ移る。エージェントからは届けるだけ。最後のキーから 2 秒以内・承認待ちを見ている最中の `--approval`・期限を過ぎて届いたもの (エディタを閉じた直後) は届けるだけ。起動の直後 (サイドバーを読む前) に届いた `--task` が、読んだあとに開く。`ctrl+o` で移る、新しく届いたら置き換わる、10 分で消える。移った直後のキーが効かない (`c` で完了にならない)。移ってから 1 秒以内の 2 回目は届けるだけ。`--approval` でカーソルが乗り、`a` で承認されない、`j`/`k` で選んで下見のあとは承認できる。一覧に無い承認の知らせ。見つからない開く先が同期のあとに開く (#281 と同じ)。値の形の誤り・`from` の誤りは断り、画面に何も出ない。下の行に制御文字が出ない
- [ ] 4.3 CLI: 動いていないときに 3 (`--json` は `no_tui`)、`--to` が無い pid で 3、`--approval` と `--task` で 1、何も無しで 1、URL が gid になって届く、`--list --json` の形、`--folder` で選ばれる TUI が変わる、Windows で 3 (ビルドの札で分けたテスト)
- [ ] 4.4 `webctl`: 共通にしたあとも `web open` のテストがそのまま通る

## 5. MCP (段 2、ブランチ `tui-open-2`)

- [ ] 5.1 `internal/mcpserver/open.go` (新): `open_in_tui` (`task`・`project`・`view`・`approval`・`to_pid`)、検査は `CheckStart` と `approval.ValidID`、書き手 `mcp:<名前>`、フォルダの鍵はサーバーのフォルダ、答えは `open --json` と同じ形、届かないときもエラーにしない (design.md 4 章)
- [ ] 5.2 文書: `docs/mcp.md`・`docs/en/mcp.md`
- [ ] 5.3 テスト: 届けるだけになる (TUI が書きかけでなくても)、`no_tui`、値の誤り

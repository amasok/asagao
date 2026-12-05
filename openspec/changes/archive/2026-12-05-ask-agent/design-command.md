# 設計 (段 1): コマンドでの受け渡し (Issue #173)

design.md の 4 章。言葉と方針は design.md を見る。

## 4. コマンドでの受け渡し (段 1)

新しいアダプター `internal/agentask` が、コマンドを動かす (unix だけ。ほかの OS では「この OS では使えません」)。入り口は `os/exec` を使わず、これを呼ぶ (archtest の `entryAdapters` に足す)。

```go
type Asker interface {
    Ask(ctx context.Context, text string) (Answer, error)
}
type Answer struct {
    Text      string // termsafe を通した UTF-8
    Truncated bool   // 上限で切った
    Took      time.Duration
}
func NewCommand(argv []string, timeout time.Duration) Asker
func NewFolder(dir *privfile.Dir, timeout time.Duration) Asker // 5 章
```

### 起動

- `exec.Command(argv[0], argv[1:]...)`。シェルを通さない。まとめた文章は標準入力にだけ渡し、引数・環境変数には入れない (タスクの文章で引数を足したり、シェルの記号を効かせたりできない)。
- `argv[0]` は `exec.LookPath` で探す (Go は今のフォルダの名前を拾わない)。見つからなければ「`claude` が見つかりません」。
- 作業フォルダは、質問ごとに作る空の一時フォルダ (0700、終わったら消す)。ホストの `claude -p` が、asagao を起動したフォルダの `.claude/settings.json` (道具の許可) や `.mcp.json` を読まないようにする。
- `SysProcAttr{Setsid: true}`: 新しいセッションとプロセスグループにする。子は TUI の端末を持たない (`/dev/tty` を開けない) ので、画面を壊したりキーを読んだりしない。標準入力・標準出力・標準エラーは管 (pipe)。

### 環境変数

asagao の環境を写し、次を外す:

- 名前が `ASANA_`・`ASAGAO_`・`OP_` で始まるもの (Asana のトークンを置きがちな名前、asagao 自身の設定、1Password CLI のセッションとサービスアカウントのトークン)。
- `GH_TOKEN`・`GITHUB_TOKEN`・`GH_ENTERPRISE_TOKEN`・`GITHUB_ENTERPRISE_TOKEN` (asagao が GitHub に使うトークン)。

`PATH`・`HOME`・`LANG` などはそのまま (`sbx` や `claude` が自分のログイン情報を探すのに要る)。asagao は Asana のトークンを環境変数に置かない (keychain・1Password・ファイル) ので、asagao が持つトークンが子に渡るのは上の名前だけ。

**限界** (docs/agents.md に書く): ホストで動くエージェントは利用者と同じ権限なので、道具を持てば keychain やトークンのファイルを読め、asagao を動かせる。asagao は渡さないだけで、取りにいくのを止められない。そこで設定の例 (2 章) は `--tools ""` (道具なし) と `--strict-mcp-config` (利用者の設定にある asagao の MCP サーバーを読ませない) を付ける。sandbox の中ならトークンはない。

### 時間と大きさ

- 時間の上限は `timeout`。超えたら止めて「N 分で答えが返りませんでした」。
- 標準出力は `StdoutPipe` でなく、`cmd.Stdout` に上限付きの writer を渡して受ける (`WaitDelay` が管を閉じられるように)。64 KiB を超えたら、その writer が止める合図を出し (グループを止める)、読んだところまでを、文字の途中で切らずに答えにして `Truncated` にする (画面に「答えが大きいので 64 KiB で切りました」)。このとき、止めたことによる終わりの状態は失敗として扱わない。標準エラーも同じく writer で受ける。
- 標準エラーは最後の 4 KiB だけを持つ。失敗のとき、termsafe を通して最後の 20 行までを出す。
- 終わりの状態が 0 でなければ失敗 (答えは出さない)。sbx の 125 (sandbox がない、など) と 127 (コマンドがない) は、その意味を添える (`sbx exec --help` に書いてある値)。0 で空なら「答えが空でした」。
- 答えは、不正な UTF-8 を置き換えてから `termsafe.String` を通す。改行とタブは残す。

### 止め方と後始末

- 止めるのは 4 つ: 時間の上限、答えの大きさの上限、利用者が止めた (TUI の Esc、CLI の Ctrl-C・SIGTERM)、asagao の終わり (TUI を閉じる)。どれも `context` で伝える。
- `Ask` は、グループを止めて `Wait` が戻るまで (共有フォルダなら質問のファイルを消すまで) 戻らない。入り口は `Ask` が戻ってから終わる (TUI は最大 5 秒待つ、CLI は待つ)。子は `Setsid` で別のセッションなので、asagao の終わりや端末を閉じたことは子に届かない。asagao が落ちた (SIGKILL など) ときは子が残りうる。docs/agents.md に限界として書く。
- 止めるとき、プロセスグループ全体 (`kill(-pgid)`) に SIGTERM、3 秒待って SIGKILL。`cmd.WaitDelay` を 3 秒にして、孫が管を持ったままでも `Wait` が戻るようにする。
- 正しく終わったときも、裏に残った孫を片付けるため、グループに SIGKILL を送る。リーダーを回収する前に送れれば番号の取り違えは起きないので、unix で回収せずに終わりを待てる呼び方 (`waitid` の `WNOWAIT`) が使えるところでは、待つ → グループに SIGKILL → `Wait` の順にする。使えないところでは `Wait` のあとに送り (ESRCH は無視)、グループが空になった直後に同じ番号が別のグループに使われる、まれな取り違えを受け入れる (実装の段で、どちらにしたかをコメントに書く)。
- 標準入力への書き込みは別の goroutine で行い、相手が読まずに終わったとき (EPIPE) は無視する。
- 1 つの asagao の中で、同時に動かす質問は 1 つまで (TUI は待つ画面を出すので重ならない。CLI は 1 回で終わる)。
- sbx の場合、止まるのはホストの `sbx exec` で、sandbox の中の `claude` が続くかどうかは sbx 次第 (ヘルプに書かれていない)。続いても、トークンのない中で答えを捨てるだけなので害はない。docs に書く。

### sbx で分かったこと (手元の `sbx --help`・`sbx exec --help` を読んだだけ。動かしていない)

- `sbx exec [flags] SANDBOX COMMAND [ARG...]` で、外から sandbox の中のコマンドを動かせる。止まっている sandbox は先に起こす。
- 標準入力を中に渡すには `-i` (`--interactive`: 「Keep STDIN open even if not attached」) が要る。`-t` は使わない。
- 終わりの状態は中のコマンドのもの。sbx が動かせなかったら 125、コマンドがなければ 127。
- 中の環境変数は `-e`・`--env-file` で渡したものだけが足される。asagao は何も足さない (トークンを外す前に、そもそも渡らない)。
- 書き方の例: `["sbx", "--no-input", "exec", "-i", "<名前>", "claude", "-p"]` (`--no-input`: 「Never prompt」。sbx が尋ねるときに、標準入力の文章を答えとして読ませない)。`-w` で中の作業フォルダを決められる。

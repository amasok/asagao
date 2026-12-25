# ADR 0013: Chrome 拡張の受け口は internal/chromehost に置き、読むだけの口 (Reader) だけを渡す

- 状態: 採用 (Issue #367)
- 日付: 2026-12-24
- 設計: `openspec/changes/archive/2026-12-24-chrome-extension-view/design.md` (0・1・3・7 章)、`design-read.md`

## 背景

- Chrome 拡張は、Native Messaging で起動された asagao と、標準入出力の JSON でやりとりする。ブラウザから始まる入り口なので、ローカルのデータを書き換えたり、利用者のトークンを使ったりできないことを、使い方の約束ではなく形で守りたい。
- 今の開き方 (`wire.OpenStore`) は、フォルダと store を作り、移行し、送信の片付けを書く。ブラウザを開いただけで store が移行されると、古い asagao で開けなくなる。

## 決めたこと

1. **受け口は新しい入り口 `internal/chromehost` に置く。** 1 通の読み書き、命令の表、入力の検査、返す形を持つ。起動は `internal/cli` の `asagao chrome host` (一覧に出さない) で、`cli` だけが import する。
2. **受け取るのは、読む関数だけの小さな interface `Reader`。** import してよいパッケージと、使ってよい `internal/app` の名前を並べて決め、ほかは使えない (`archtest` の `chromehost_test.go`)。`app.UseCases`・`app.Remote`・`app.Desk`・`app.Tasks` などの書ける名前、`net`・`os`・`os/exec`、adapter は入れない。`Reader` は `cli` がユースケースの上に作る。
3. **store は `store.OpenReadOnly` で開く。** `mode=ro` と `query_only` で、作らず、移行せず、版が違えば開かない。版のエラーは `readmodel` (`ErrOlderSchema`・`ErrNewerSchema`) に置き、入り口が `store` を import せずに見分ける。
4. **エラーは種類 (`code`) だけを返す。** 中身 (パス・SQL) は、答えにも標準エラーにも出さない。

## 理由

- 書く関数が無ければ、命令を足したときに誤って書く道ができない。store の側でも SQLite が断るので、守りが 2 重になる。
- `mcpserver` や `cli` に混ぜると、書けるユースケースが同じ場所にあり、archtest で境を引けない。

## 結果

- 拡張に返すものを増やすときは、`Reader` に読む関数を足し、`chromehost` に返す型を別に作る (見張りの id のような出さないものを、型で落とす)。
- 書く命令を足すときは、`Reader` を広げず、`cli` が渡す関数 1 つにし、命令の表の「書けるか」に出す。書く命令は `pull_task` と `add_comment` の 2 つ。どちらも `cli` が渡す関数 1 つで、プロセスの最初の 1 通としてだけ受け、答えたら終わる。`pull_task` は、利用者がボタンを押したときに Asana から 1 件取る (`Options.PullTask`、組み立ては `internal/cli/chrome_pull.go`、`design-pull.md`)。`add_comment` は、開いている Asana のタスクのローカルの会話に、書き手 `chrome` の発言を 1 つ足す (`Options.AddComment`、組み立ては `internal/cli/chrome_comment.go`、#436)。Asana には何も送らず、outbox にも積まない。文字数と回数の上限、エージェントが起動した Chrome を断ること、同じ文の送り直しを 1 つにすることは、受け口の側で守る。拡張の側の守り (本物の操作か、見えているか、書きかけの置き場所) は [0015](0015-chrome-inline-frame.md)。

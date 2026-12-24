# 設計: 実機で確かめたこと

`design.md` の 9 章。

## 9. 実機での確かめ (段 2)

2026-12-24 に、macOS 27.2 と Chrome for Testing 159 で確かめた。`HOME`・`CFFIXED_USER_HOME`・`XDG_*` を一時フォルダに向け、作り物の store (`scripts/demodata`)・一時のプロフィール・使い捨ての鍵束を使い、通信は手元の偽のサーバーに向けた (本物の Asana にはつないでいない)。画面から起動したのと同じ環境にするため、`env -i /usr/bin/open -n -a` で起動した (`open` だけだと、シェルの環境変数がそのまま渡る)。

`install` を試すときは、これからも `HOME` を一時フォルダに向け、`--browser chrome-for-testing` を付ける。設定ファイルの場所は `XDG_*` で動かないので、忘れるとふだんの Chrome の設定を書き換える。

### 確かめたこと

| 確かめたこと | 結果 |
|---|---|
| `key` から計算した ID と、Chrome の出す ID | 同じ |
| CSP の `default-src 'none'`、`externally_connectable` の `{"ids": []}` | 受け付ける。`externally_connectable` には「どこからもつながらない」という注意が `chrome://extensions` に付くが、そのまま動く (段 7 で見た) |
| macOS で受け口に渡る引数と環境 | 引数は origin の 1 つだけ。`PATH` は `/usr/bin:/bin:/usr/sbin:/sbin` で、`/opt/homebrew/bin` は無い |
| ポートを切ったとき・`sendNativeMessage` の答えのあと | 標準入力がすぐ閉じ、signal は来ない。閉じても動き続けていると、2 秒ほどで強制終了 (SIGKILL) される。今の受け口は、閉じたらすぐ終わる |
| 設定ファイルをどこから読むか (macOS) | プロフィールのフォルダの下の `NativeMessagingHosts/`。`--user-data-dir` を付けると、そのフォルダの下だけを読む。**Chrome for Testing は `Google/Chrome for Testing/` で、公式の文書の `Google/ChromeForTesting/` からは読まない** (片方ずつ置いて確かめた)。`install` を読むほうに合わせた |
| `chrome.runtime.reload()` で書き直したファイルが読まれるか | service worker もページも新しくなる。ただし、開いているパネルとページは閉じる。**「デベロッパー モード」が切だと、読み込み直したところで拡張が止まる**ので、`install` の文に「入れたままにする」と書いた |
| パネルの `tabs.query({active, currentWindow})` | パネルのある窓のタブを返す (ほかの窓が前にあっても)。`https://app.asana.com/` の URL は読め、ほかのサイトの URL は出ない |
| `tabs.onActivated`・`onUpdated`・`windows.onFocusChanged` | `host_permissions` だけで届く。ページの中の移動 (`history.pushState`) でも `onUpdated` に `url` が来る。ほかの窓のタブの分も届くので、`tabs.query` で読み直す |
| パネルの `visibilityState` | 窓をしまうと `hidden`、戻すと `visible`。**ほかの窓にすっかり覆われても `hidden`** になり、見えるとまた `visible` |
| `storage.onChanged` | `local` も `session` も、止まっている service worker を起こす |
| アイコンを押す | パネルが開く |
| 画面から起動した Chrome の下で、`/usr/bin/security` が鍵を読めるか | 鍵束が開いていれば、窓を出さずに読める (18 ミリ秒)。**閉じていれば macOS のパスワードの窓が出る。待っている `security` は、受け口が終わっても残り、`security` を止めても窓は 1 分以上残った** (そのあと消えていた。なぜ消えたかは見ていない) |
| 会社の決まりで止められたときの文 (`chrome://policy/test` で試した) | `NativeMessagingBlocklist` は "Access to the native messaging host was disabled by the system administrator."。`NativeMessagingUserLevelHosts` が切だと "Specified native messaging host not found." で、`install` していないときと見分けられない。「呼べません」の画面に、いつも `chrome://policy` を添える |

**`poll` の重さ** (作り物の store、700 KB): パネルのつなぎっぱなしでは、初めの 1 回が 38 ミリ秒、あとは 1 ミリ秒未満。service worker の `sendNativeMessage` は 1 回 24 ミリ秒 (20 回の真ん中)。1 回だけのプロセスの CPU は 27 ミリ秒 (30 回の真ん中、いちばん長くて 50 ミリ秒) で、100 ミリ秒より小さいので、間隔は 1 分のままにする。

大きな作り物の store (690 MB: タスク 5 万、コメント 10 万、ローカルのコメント 1 万、返事待ち約 1,700、終わった頼みごと 2,000) でも、1 回だけのプロセスの CPU は 73 ミリ秒 (30 回の真ん中、いちばん長くて 75 ミリ秒) で、100 ミリ秒より小さい。パネルを閉じたまま CLI でコメントを書くと、1 分以内にアイコンの数が変わった。

### 通しの確認 (段 7)

同じやり方 (一時の `HOME`、作り物の store、`install --browser chrome-for-testing` が書いたスクリプトをそのまま使う) で、入れる → 見る → 1 件取る → 答えを読む → 隠す → 起動し直す → `install` し直して読み込み直す → 外す、を通した。1 件取るところは、`pull_task` にだけ決まった答えを返す代わりの受け口を使った。

- 答えを読むと一覧・見出し・アイコンの数が 1 減り、store の「見た」時刻は付かない。
- 「開く」: Asana のタブならそのタブが移り、もうそのタスクなら読み込み直さず、ほかのサイトなら新しいタブで開いて前のページは残る。
- 隠すと受け口のプロセスが終わり、数とアラームが消え、Chrome を起動し直しても隠れたまま。
- 拡張のファイルが古いと、中身の上に案内が出て、`install` と「読み込み直す」で消える。
- `uninstall` のあと、Chrome に残った拡張のパネルは `ERR_FILE_NOT_FOUND` になる。`chrome://extensions` で外すよう、コマンドと文書に書いてある。

### まだ確かめていないこと

| 確かめること | 今の扱い |
|---|---|
| ⌃⇧A を実際に押してパネルが開くか (キーを送るには、画面の操作の許可が要る)。Chrome に割り当てられていることと、同じ動きのアイコンで開くことは確かめた | 開かなければ `chrome.commands` で `sidePanel.open()` を呼ぶ。段 6 で人が押して確かめる |
| ブラウザの再起動のあと、アイコンの数が残るか。コマンドの引数で読み込んだ拡張では消えたが、画面から読み込んだ拡張では確かめていない | `onStartup` で消してから数え直す (どちらでも動く) |
| 今の Asana の URL の形 (受信トレイ・検索・マイタスクから開いたタスク)、`/0/0/<gid>/f` で開けるか (本物の Asana が要る) | `commitref/url.go` に形を足すかを決める。足すまでは「決まらない」の画面 |
| Linux で、第 1 引数のほかに何が来るか、終わるときに signal が来るか | 余分は無視する作り。読むだけなので途中で止められてもよい |
| Linux で `XDG_CONFIG_HOME` を設定しているとき、設定ファイルをどこから読むか | 文書の `~/.config` に書き、変数があれば注意を出す |
| ふだんの Google Chrome と Chromium の設定ファイルの場所 | 公式の文書のとおり (プロフィールのフォルダの下で、上の結果とも合う)。ふだんの Chrome には触らないため、試していない |

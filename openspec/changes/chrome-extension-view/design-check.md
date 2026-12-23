# 設計: 未確認のことと、実機での確かめ方

`design.md` の 9 章。

## 9. 未確認 (段 2 で実機で確かめる)

`XDG_*` を一時フォルダに向けた store と、Chrome for Testing (146 以上。それより前は Chrome と同じ場所を使う) で確かめる。`install` には必ず `--browser chrome-for-testing` を付け、終わったら `uninstall` する。ホストの設定ファイルの場所は `XDG_*` で動かず、別のプロフィールでも同じなので、付け忘れるとふだんの Chrome の設定を書き換える。本物の `store.db` は使わない。鍵の確かめは、受け口の代わりの使い捨てのスクリプトと、`security create-keychain` で作った使い捨ての鍵束・偽の値で行い、ふだんの鍵束・1Password・トークンには触らない。違ったときの逃げ道を右に書く。

| 確かめること | 違ったら |
|---|---|
| `key` から計算した ID と、Chrome の出す ID が同じ | 鍵の形式 (DER の SubjectPublicKeyInfo の想定) を直す |
| macOS・Linux で第 1 引数のほかに何が来るか、終わるときに signal が来るか | 余分は無視する作り。読むだけなので途中で止められてもよい |
| `--user-data-dir` を付けたとき、設定ファイルをどこから読むか | 確かめ方だけの問題 |
| Linux で `XDG_CONFIG_HOME` を設定しているとき、設定ファイルをどこから読むか | 従うなら `install` の場所も合わせる。確かめるまでは文書の `~/.config` に書き、変数があれば注意を出す |
| `chrome.runtime.reload()` で、書き直したファイルが読まれるか | 「読み込み直す」を、`chrome://extensions` の更新ボタンの案内に替える |
| CSP の `default-src 'none'` を受け付けるか | `connect-src 'none'` などを 1 つずつ書く |
| パネルの `tabs.query` が、パネルのある窓のタブを返すか。`tabs.onActivated`・`onUpdated` が `host_permissions` だけで届くか | 届かなければ 2 秒ごとに `tabs.query` で見る |
| `_execute_action` のショートカットでパネルが開くか | `chrome.commands` で `sidePanel.open()` を呼ぶ |
| 窓を隠したとき、パネルの `visibilityState` が変わるか | 変わらなければ、見えていない間も `poll` を続ける |
| ブラウザの再起動のあと、アイコンの数が残るか | `onStartup` で消してから数え直す (どちらでも動く) |
| 画面から起動した Chrome の下で `/usr/bin/security` が鍵を読めるか。鍵束が閉じているとき窓が出るか、受け口が終わったあと窓が残るか。`PATH` に何があるか | 読めなければ `login_unreadable` の文とコマンドの案内だけになる。窓の文 (10.1) を実際に合わせる |
| ポートを切ったとき、受け口の標準入力が閉じるか、すぐ止められるか | すぐ止められても、書き込みはトランザクションごとなので壊れない |
| `storage.onChanged` (`local`・`session`) が、止まっている service worker を起こすか | 起きなければ、書いたパネルが `runtime.sendMessage` で知らせる |
| 会社の決まり (`NativeMessagingUserLevelHosts` など) で止められたときのエラーの文 | 「呼べません」の画面に、いつも `chrome://policy` を添える |
| 今の Asana の URL の形 (受信トレイ・検索・マイタスクから開いたタスク)、`/0/0/<gid>/f` で開けるか | `commitref/url.go` に形を足すかを決める。足すまでは「決まらない」の画面 |

# 設計: 受け口・つなぎ方・やりとり・安全

画面と更新のしかたは `design-panel.md`、store の開き方と読み出し (4・5 章) は `design-read.md`。Chrome の仕様は 2026-12-24 に公式の文書で確かめた。文書に無いことは「未確認」と書き、9 章に集めて段 2 で実機で確かめる。

## 0. 全体

```
Asana のタブ ──URL だけ──▶ 拡張 (サイドパネル・service worker)
                              │ Native Messaging (標準入出力、JSON)
                              ▼
              <データ>/chrome/host  … install が書く小さなシェルスクリプト
                              │ exec
                              ▼
              asagao chrome host chrome-extension://<ID>/
                              │ 読むだけ (mode=ro)
                              ▼
                          store.db
```

`<データ>` は `xdg.DataDir()` (既定は `~/.local/share/asagao`)。

| 置き場所 | 層 | 役割 |
|---|---|---|
| `internal/chromehost` (新規) | entry | 1 通の読み書き、命令の表、入力の検査、返す形と切り詰め |
| `internal/chromesetup` (新規) | adapter | ホストの設定ファイル・スクリプト・拡張のファイルを書く、消す、調べる |
| `internal/chromesetup/extension/` (新規) | — | 拡張のファイル (`go:embed`) |
| `internal/cli/chrome.go` (新規) | entry | `asagao chrome` の 4 つのコマンド |

`archtest` の `layers`・`entryAdapters` (`chromesetup`)・`entryToEntry` (`cli` → `chromehost`) に足す。

## 1. 受け口の形

**決め: Chrome には、`install` が書くシェルスクリプトを起動させ、それが `asagao chrome host` を `exec` する。**

Chrome のホストの設定ファイルに書けるのは実行ファイルの `path` (macOS・Linux は絶対パス) だけで、引数を書く項目は文書に無い。起動時の第 1 引数は呼び出し元 (`chrome-extension://<ID>/`)。

| 案 | 良い点 | 困る点 |
|---|---|---|
| **スクリプトを挟む (採用)** | 引数を付けられる。`XDG_*` を引き継げる | ファイルが 1 つ増える |
| `path` に `asagao` を直に書き、第 1 引数で見分ける | ファイルが要らない | 画面から起動した Chrome には、シェルで設定した `XDG_DATA_HOME` が渡らず、別の store を見に行く。根のコマンドに特別な分岐が入る |
| 専用のバイナリを配る | 分岐が無い | 配布物が増え、版がずれる |

```sh
#!/bin/sh
# Written by "asagao chrome install". Do not edit: it is written again.
export XDG_DATA_HOME='/…'      # install のときに設定されていた絶対パスの XDG_* だけ
exec '/opt/homebrew/bin/asagao' chrome host "$@"
```

- 値は単引用符で囲み、`'` は `'\''` にする。改行か NUL を含むパスは断る。
- `chrome host` は一覧に出さない (Hidden) コマンド。`DisableFlagParsing` で、Chrome が足すかもしれない引数で落ちないようにする。`Args` は `cobra.ArbitraryArgs` (書かないと `guardCommand` が引数を断る)。
- 第 1 引数の確かめは `root.go` の `PersistentPreRunE` のいちばん初めに置く。決まった origin とちょうど同じでなければ、設定も store も読まずに終了コード 2。続けて、この命令だけ `MigrateLegacyDirs` (フォルダを移す) と `startAudit` を通さない (`web.go` の `isWebCmd` と同じ形の見分け)。設定は読む (GitHub を使うか・`[web_approval]`)。設定が誤っていても落とさず、どの命令にも `bad_config` を返す。
- 標準出力にはメッセージだけを書く (ほかのものが混ざると Chrome がつながりを切る)。`cmd.OutOrStdout()` は termsafe が長さの 4 バイトを壊すので使わず、包む前の `a.jsonOut` に書く。標準エラーには、命令の名前とエラーの種類だけを書く。タスクの名前・文・パスは書かない (Chrome がどこに残すか、文書に無いため)。`runApp` がエラーの文を出すので、種類だけを持つ専用のエラーを返す。
- 標準入力が閉じたら終わる。1 通の処理は 10 秒で打ち切る。

## 2. つなぐ・外す・届ける

### 2.1 拡張 ID と、拡張の届け方

- **manifest の `key` に公開鍵を書いて ID を固定する。** ID は公開鍵の SHA-256 の先頭 16 バイトを 16 進にし、各桁を a〜p に写したもの (Chromium の `id_util.cc`)。鍵の組は段 2 で 1 度だけ作り、**秘密鍵は残さない** (直接入れる形では使わない)。Go のテストが `key` から ID を計算し、`chromehost.ExtensionID` と同じことを確かめる。ストアに出すとき (別の Issue) は ID が変わりうるので、そのとき許す ID を足す。
- **拡張のファイルは `internal/chromesetup/extension/` に置き、バイナリに同梱する。** `install` が `<データ>/chrome/extension/` に書き出し、利用者は `chrome://extensions` の「パッケージ化されていない拡張機能を読み込む」でそのフォルダを選ぶ。zip を別に配る案は、バイナリと版がずれるので採らない。
- **JS のビルドは要らない。** 素の JavaScript (ES modules) と CSS。npm の依存は足さない。
- **テスト**: `node --test` (Node に入っている道具。CI は Node 22) で `internal/chromesetup/exttest/*.test.mjs` を回す。同梱されないよう、拡張のフォルダの外に置く。`document` と `chrome` は小さな偽物を渡す。`package.json` に `ext:test`、`ci.yml` に job `extension` と `paths` (`internal/chromesetup/**`) を足す。manifest の権限・CSP・使ってはいけない書き方 (7.3) は Go のテストが見る。

### 2.2 `asagao chrome install`

```
$ asagao chrome install
Google Chrome から asagao を呼べるようにしました。呼べるのは、この拡張だけです。
  拡張: /Users/you/.local/share/asagao/chrome/extension

初めてのとき:
  1. Chrome で chrome://extensions を開き、「デベロッパー モード」を入れる
  2. 「パッケージ化されていない拡張機能を読み込む」で上のフォルダを選ぶ
     (macOS の選ぶ画面では ⌘⇧G を押して、パスを貼る)
2 回目から: パネルの「読み込み直す」を押す
```

| 書くもの | 場所 | 権限 |
|---|---|---|
| 拡張のファイル | `<データ>/chrome/extension/` | 0700 / 0600 |
| スクリプト | `<データ>/chrome/host` | 0700 |
| ホストの設定 `io.github.amasok.asagao.json` | 下の表 | 0600 |

| `--browser` | macOS (`~/Library/Application Support/` の下) | Linux (`~/.config/` の下) |
|---|---|---|
| `chrome` (既定) | `Google/Chrome/NativeMessagingHosts/` | `google-chrome/NativeMessagingHosts/` |
| `chromium` | `Chromium/NativeMessagingHosts/` | `chromium/NativeMessagingHosts/` |
| `chrome-for-testing` | `Google/ChromeForTesting/NativeMessagingHosts/` | `google-chrome-for-testing/NativeMessagingHosts/` |

- 対応は macOS と Linux で、公式の文書に場所が書いてある上の 3 つだけ。`chrome-for-testing` は、ふだんの Chrome を触らずに確かめるため。Windows は asagao を配布していないので、断る文を出す。Beta・Canary・Edge・Brave は場所を確かめていないので扱わない。
- 書く順は 拡張 → スクリプト → 設定。設定が最後なので、初めてのときに途中で失敗しても Chrome は呼べない。どれも隣に書いてから名前を替える。何度動かしても同じ結果になる。
- `<データ>/chrome` は `webctl.PrivateSubdir` で作り、確かめる (他人が書けるフォルダ・他人のリンクを断る)。`cli` が確かめたフォルダを `chromesetup` に渡す。スクリプトをほかの利用者に差し替えられると、Chrome から何でも動かされるため。設定ファイルは、そこがリンクなら断る。
- `allowed_origins` は `chrome-extension://<ID>/` の 1 つだけ (ワイルドカードは書けない)。

### 2.3 brew で更新したあとも動くパス

スクリプトに書くのは、次の順で決めた絶対パス。

1. `PATH` で見つかる `asagao` をリンクをたどらずに取り、たどった先が今動いているファイルと同じなら、それ (`/opt/homebrew/bin/asagao`。更新しても変わらない)。
2. 違えば `os.Executable()`。ただし、たどった先が `Caskroom`・`Cellar` の中か、一時フォルダ (`go run`) なら断り、`PATH` の通った `asagao` で動かすよう言う。版の付いたフォルダは更新で消えるため。ほかの道具 (mise など) の版ごとのフォルダは見分けず、指す先が消えたら `status` が `install` のし直しを案内する。

更新すると、受け口はすぐ新しくなり、書き出した拡張は古いままになる。`install` は同梱の拡張のハッシュを `extension/build.js` に書き、受け口は `hello` で自分の同梱分のハッシュを返す。違えばパネルに「拡張を新しくする」を出す (design-panel.md 5 章)。やりとりの版 (3.1) が同じ間は、古い拡張でも動く。

### 2.4 `uninstall` と `status`

- `uninstall [--browser …]`: その設定ファイルを消す。ほかのブラウザの設定が残っていなければ、`<データ>/chrome/` の中の asagao が書いたものも消す。無くても失敗にしない。拡張そのものは Chrome で外すよう 1 行出す。
- `status` (`chrome host` と同じく `MigrateLegacyDirs`・`startAudit` を通さない): 設定・スクリプト・指す先の `asagao`・拡張のハッシュ・store を読むだけで開けるかを 1 行ずつ出す。直し方が分かるものは、そのコマンドを添える。会社の決まりで止められているかは分からないので、`chrome://policy` を見るよう書く。

## 3. やりとり

### 3.1 形と版

1 通は「32 ビットの長さ (その PC のバイト順) + UTF-8 の JSON」(Chrome の決まり)。

```json
{"v":1,"id":7,"lang":"ja","cmd":"page","args":{"url":"https://app.asana.com/1/…/task/1209…"}}
{"v":1,"id":7,"ok":true,"data":{…}}
{"v":1,"id":7,"ok":false,"error":{"code":"old_store"}}
```

- `v` はやりとりの版。答えに項目を足すだけなら上げず、拡張は知らない項目を無視する。意味を変える・消す・命令や引数を足すときに上げる。
- 受け口の知らない `v` には `{"code":"protocol","supported":1}`。`v` は、ほかの項目を検査する前に見る。拡張は、自分の版が大きければ「asagao を新しくする」、小さければ「拡張を新しくする」を出す。
- 受け口は 1 通ずつ順に答える。拡張は `id` で対応を取り、画面が変わったあとに届いた答えは捨てる。
- `lang` は `ja` か `en`。受け口の作る短い言葉 (だれが・何をした) だけに使う。画面の文は拡張の `_locales`。

### 3.2 命令 (読むだけ、これで全部)

| `cmd` | `args` | 返すもの |
|---|---|---|
| `hello` | — | asagao の版、同梱する拡張のハッシュ、承認の案内 (`web` か `tui`)、最後の同期 |
| `poll` | — | `rev` (変わったかを見るだけの文字列) と、あなたの番の件数 |
| `page` | `url` | `kind` が `task`・`project`・`none` と、その中身 |
| `local` | — | ローカルのプロジェクトと未完了の数、最近の動き 10 件 |
| `project` | `gid` (`desk:`) | そのプロジェクトの未完了のタスク |
| `task` | `gid` (`desk:`) | ローカルのタスク 1 件 (説明・サブタスク・会話・PR) |
| `queue` | — | あなたの番 (古い順) と件数 |
| `answer` | `id` (`req:`) | 頼みごと 1 件の質問と答え (戻された・期限切れなら、その理由) |

命令の表は `chromehost` の 1 か所に置き、表に無い名前は `unknown_command`。

### 3.3 入力の検査

- 1 通は 8 KiB まで。長さがこれを超えたら、本文を読まずに `too_large` を返して終わる (続きの境目を信用しないため)。長さの途中・本文の途中で閉じたら、何も返さずに終わる。`id` を読めなかった答えの `id` は 0 で、拡張は待っているもの全部の失敗として扱う。
- JSON は、知らない項目・余りの文字を断る (`bad_request`)。`id` は 0〜2^53-1 の整数、`lang` は 2 つだけ。
- `url` は `commitref.TaskGIDFromURL` → `ProjectGIDFromURL` の順に読む (2,048 バイトまで、`https://app.asana.com/` の決まった形だけ、gid は数字だけ)。どちらでもなければ `kind: "none"`。拡張は `?` と `#` から後ろを落として渡す。
- `gid` は `desk:` の形、`id` は `agentwatch.ParseRequestID` を通ったものだけ。

### 3.4 上限と切り詰め

ホストから Chrome へは 1 通 1 MB (1024×1024 バイト) まで。超えると Chrome がつながりを切る。先に数と長さで切り、`…_total` か `cut: true` を付ける。

| もの | 上限 |
|---|---|
| 名前・PR の題名 | 300 字 |
| 会話 | 新しい 10 件、1 件 4,000 字 |
| 説明 | 4,000 字 |
| 一覧の抜粋 (質問・承認の要約) | 300 字 |
| 答え / 質問 / 戻された理由 | 60,000 字 / 2,000 字 / 500 字 |
| サブタスク / PR | 100 件 / 20 件 |
| プロジェクトに置いたローカルのタスク / ローカルのものが付いたタスク | 200 件 / 100 件 |
| ローカルのプロジェクト / その中のタスク | 100 件 / 100 件 |
| あなたの番 | 古い 100 件 (件数は全部を数える) |

JSON は HTML 用の `\u003c` を使わずに書く (`SetEscapeHTML(false)`)。1 字が 6 バイトになる最悪の場合でも 1 MB に収まる見込みで、最悪の場合のテストを置いて確かめる。それでも 1,000,000 バイトを超えたら送らず `too_large`。

### 3.5 エラー

`code` だけを返し、文は拡張が決める。`internal` の中身 (パス・SQL) は返さない。

`protocol`・`bad_request`・`unknown_command`・`too_large`・`not_found`・`bad_config`・`no_store` (store が無い)・`old_store` (store がこの asagao より古い。`asagao` を 1 度動かすと移行される)・`new_store` (この asagao のほうが古い)・`busy`・`internal`

## 4・5. store を読むだけで開く、使う読み出し

`design-read.md` に書く (章の番号は通し)。

## 6. カンプの動きのうち、決めたこと

**「このタスクを取る」は、案内だけにする。** 手元の store に書き、Asana に問い合わせるので、「拡張から呼べる命令は読むだけ」という決めごとから外れる。画面から起動した Chrome の下でトークン (keychain・1Password) を読むと、確かめの窓が出ることもありうる。代わりに、既にある `asagao task show <gid>` (Asana から取って手元に入れる) を、写せる形で出す。

**「開くと Asana のページも移る」は、押したときだけ動かす。** `https://app.asana.com/0/0/<gid>/f` を、見ているタブが Asana ならそのタブで、違えば新しいタブで開く。URL は拡張が数字だけの gid から組み立て、受け口からの URL は使わない。ローカルだけのタスク (`desk:`) は行き先が無いので、パネルの中で開き、ページは動かさない。書きかけのコメントがあるときに Asana が止めるかは未確認。

## 7. 安全

### 7.1 だれが呼べるか

| 呼び手 | どうなるか |
|---|---|
| Web のページ・Asana のプログラム | 呼べない。Native Messaging は拡張だけのもので、この拡張は content script も `web_accessible_resources` も持たない |
| ほかの拡張 | 受け口は `allowed_origins` で断られる。この拡張へのメッセージは、`externally_connectable` に `{"ids": []}` を書いて断る (書かないと、どの拡張からもつなげる) |
| 同じ PC のほかのプログラム | `asagao chrome host chrome-extension://<ID>/` を直接動かせば、読める |

最後の行は防がない。第 1 引数は名乗りで、証ではない。`key` は公開なので、同じ ID の拡張を手元で作ることもできる。ただし、その利用者として動くプログラムは、もともと `store.db` を直接読め、`asagao local`・`asagao approval list` も動かせるので、**新しくできることは増えない**。受け口は書かず、外に送らず、トークンに触らない。文書にもこう書く。

### 7.2 受け口を読むだけに保つ

1. store は `mode=ro` + `query_only` (4 章)。
2. `Reader` に書く関数を入れない。
3. `archtest`: `internal/chromehost` は `app.UseCases`・`app.Remote`・`app.Desk`・`app.Tasks`・`net`・`net/http`・`os/exec` を使えない。
4. 命令の表の 8 つを、並びごとテストで固定する。
5. テスト: 全部の命令を動かした前後で、store の全部の表が同じ。

### 7.3 拡張

- 権限は `nativeMessaging`・`sidePanel`・`alarms`・`storage` と `host_permissions: ["https://app.asana.com/*"]` だけ。`tabs` は「閲覧履歴の読み取り」の警告が出るので使わない。`host_permissions` があれば、一致するタブの URL が読める。ほかのサイトの URL は拡張に見えない。
- `"incognito": "not_allowed"`、`minimum_chrome_version` は 120 (アラームの下限が 30 秒になった版。サイドパネルは 114)。
- CSP: `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'`。`connect-src` を許さないので、拡張のページから通信しない (`default-src 'none'` を受け付けるかは未確認)。
- 名前・会話・答えは信用しない。`textContent` だけで出す。`innerHTML`・`outerHTML`・`insertAdjacentHTML`・`document.write`・`eval`・`new Function`・`fetch`・`XMLHttpRequest`・`WebSocket` は、Go のテストが拡張のファイルを読んで断る。Markdown は解かず、改行を残した文字のまま出す。会話の中の URL はリンクにしない。
- PR のリンクは、`new URL` で読んで `https:` かつ host が `github.com` のときだけ付ける。
- 写すコマンドに入れるのは、形を確かめた値 (数字の gid、`apv_` と小文字の base32 20 字) だけ。合わなければ、ボタンを出さない。
- 中身を `chrome.storage` に残さない。残すのは「隠す」と「アイコンに数を出す」の 2 つ。

### 7.4 端末の文字

store から読む文字は `safeConnector` が termsafe に通す。JSON の列は今の読み出しが `termsafe.Unmarshal` を通す。store を通らない文字は、版とハッシュのほかは返さない。

## 8. 文書

日本語が元で、`docs/en/` も同じコミットで直す。`docs/chrome.md` (新規: 入れ方・見えるもの・隠す・更新・外す・安全・つながらないとき)、`docs/README.md`・`README.ja.md`・`README.md`・`docs/cli.md`・`docs/setup.md` (置き場所)・`docs/web.md`・`docs/local.md` (見る場所)・`docs/troubleshooting.md`。`CLAUDE.md` のパッケージの表、`docs/design/architecture.md`、ADR 0013 (拡張の受け口を、Native Messaging の読むだけの入口にする)。

## 9. 未確認 (段 2 で実機で確かめる)

`XDG_*` を一時フォルダに向けた store と、Chrome for Testing (146 以上。それより前は Chrome と同じ場所を使う) で確かめる。`install` には必ず `--browser chrome-for-testing` を付け、終わったら `uninstall` する。ホストの設定ファイルの場所は `XDG_*` で動かず、別のプロフィールでも同じなので、付け忘れるとふだんの Chrome の設定を書き換える。本物の `store.db` は使わない。違ったときの逃げ道を右に書く。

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
| 会社の決まり (`NativeMessagingUserLevelHosts` など) で止められたときのエラーの文 | 「呼べません」の画面に、いつも `chrome://policy` を添える |
| 今の Asana の URL の形 (受信トレイ・検索・マイタスクから開いたタスク)、`/0/0/<gid>/f` で開けるか | `commitref/url.go` に形を足すかを決める。足すまでは「決まらない」の画面 |

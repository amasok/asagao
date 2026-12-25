# 設計: しくみ・信用の境目・安全

段 1・2・4 の画面は `design-view.md`、段 3 の書き込みは `design-write.md`。画面はカンプ (in-light・in-dark・in-write・in-empty・in-project・in-side・in-fail・in-marks・in-guard) に合わせ、違えた所は design-view.md 5 章に理由を書いた。

## 1. 全体

```
Asana のタブ (app.asana.com)
├ ページのプログラム ……… 枠の中を読めない。枠があること・場所・高さは見える
├ inline.js (content script) … 場所を探す・空の枠を置く・明暗・高さ。中身は受け取らない
└ <iframe inline.html#task> … 拡張のページ (別のプロセス)。中身はここだけ
       │ runtime.sendMessage ("何を" は言わず "この枠の分を" とだけ頼む)
       ▼
   sw.js (service worker) … sender.tab.url から URL を決める。隠す・設定・回数を見る
       │ Native Messaging (1 通ごとに 1 プロセス)
       ▼
   asagao chrome host … URL からタスク・プロジェクトを読み取る (commitref)。store を読む
```

| ファイル (`internal/chromesetup/extension/`) | 段 | 役割 |
|---|---|---|
| `inline.js` (新規) | 1 | content script。ほかのファイルを import できない (classic script) ので、1 つで完結させる |
| `inline.html`・`inline-page.js`・`inline.css` (新規) | 1 | 枠のページ。`#task`・`#project`・`#side` のどれか。ほかの値なら何も出さない |
| `inline-worker.js` (新規) | 1 | service worker の側の受け答え。`sw.js` が起動時に聞き手を付ける |
| `sw.js`・`panel.js`・`views.js`・`hidden.js`・`lib.js`・`options.html`・`pages.js`・`_locales` | 1〜4 | 各章 |

枠のページは拡張のページなので、`chrome.tabs`・`connectNative` にも触れる。それでも、**何を読むかは service worker だけが決める**。枠はページが何枚でも作れ、住所の `#` も書き換えられるため、判断を 1 か所に置く。

## 2. 置く場所

### 2.1 目印の表

`inline.js` の先頭に、この表をそのまま定数で置く (`PLACES`)。クラス名はここだけに書く。**どれか 1 つでも欠ければ、その場所には何も置かない。** 近い場所や似た名前で代わりを探すことはしない (コメント欄の中などの、まぎらわしい所に出るほうが害が大きい)。

| 場所 | 目印 (全部そろうこと) | 置く所 |
|---|---|---|
| `task` | ① 見えている `.TaskPane[role=dialog]` がちょうど 1 つ ② その中に `.TaskPaneBody` がちょうど 1 つ ③ その**直下**に `.TaskPane-feed` がちょうど 1 つ ④ 同じ `.TaskPane` の中、②の外に `.TaskPane-footerContainer` | ③ の直前 |
| `project` | ① 見えている `.FullWidthPageStructureWithDetailsOverlay-mainContent` がちょうど 1 つ ② その中に `.PageToolbarStructure` がちょうど 1 つ | ② の直後 |
| `side` | `nav.SidebarCollapsibleSection` のうち、`a[href*="/project/"]` を 1 つ以上含むものがちょうど 1 つ | その直後 |

- 段 4 の印は、枠ではないので `PLACES` とは別の定数 (`ROW`) に置く: 一覧の行 `.SpreadsheetRow` の中に、名前の入力欄 `textarea.SpreadsheetTaskName-input` がちょうど 1 つあり、その `id` が `<文字>.<数字>_<数字>_<タスクの gid>` の形。印は、入力欄を入れている要素の直後に足す。当たらない行には何も足さない (リスト表示だけで確かめた。design-check.md)。
- ④ は、詳細の作りが変わってコメント欄 (Asana に送られる入力欄) との位置関係が分からなくなったときに、置かないためのもの。
- `side` の nav の組は複数ありうる (お気に入りなど)。2 つ以上が当たれば置かない。実機で段 2 に確かめる (design-check.md)。
- 「見えている」は `getClientRects().length > 0`。
- 明暗は、クラス名ではなく、置く所の親の `getComputedStyle(…).color` の明るさで決める (文字が明るければ暗い画面)。`body` のクラス `DesignTokenThemeSelectors-theme--…` は、変わったことに気づくために見張るだけ。名前が変わっても、次に枠を置くときに合う。

### 2.2 置く・置き直す・諦める

1. 起動したら service worker に `inline` を送り、出してよい場所の一覧 (`show`) をもらう。答えが無ければ何も置かない。
2. `MutationObserver` (`document.body` の `childList`・`subtree` と、`body` の `class`) で見張る。知らせはまとめ、200 ミリ秒に 1 回だけ調べる。初めに「枠がまだ正しい所にあるか」を見て、あれば終わる (ふだんの重さは、つながっているかを見る 1 回だけ)。
3. 枠が無ければ 2.1 で探して置く。目印が欠けたら、置いてある枠も外す。
4. **置き直しのけんかを避ける。** 同じ `location.href` のまま、10 秒に 5 回か、合わせて 20 回置き直したら、`href` が変わるまで諦める。
5. 置けている場所の一覧が変わるたびに `placed` を送る。パネルの案内 (design-view.md 4 章) に使う。
6. 自分が置いたもの (枠と、段 4 の印) のほかは、足さず、動かさず、書き換えない。
7. 拡張を読み込み直すと、開いているページの古い `inline.js` は `chrome.runtime` を呼べなくなる。気づいたら (`chrome.runtime?.id` が無い、送信が例外になる)、枠と印を外して見張りを止める。新しい `inline.js` は、そのページを読み込み直すまで入らない (入れるには `scripting` の権限が要るので、足さない)。パネルが案内する。

枠の属性: `title` は「asagao のローカルの欄 (自分だけに見えます)」、`style` は CSSOM で付ける (幅 100%、`border: 0`、高さ 0 から始める)。`color-scheme` を枠の中と同じ値にする (違うと、Chrome が枠の背景を白か黒で塗る)。明暗が変わったら、枠を作り直す (`inline.html#task,dark`)。

### 2.3 受信トレイの URL

調べた結果: `pages.js` は設定と初めの画面で、URL は読んでいない。URL は `lib.js` の `pageURL` が `?` と `#` を落として受け口に渡し、`internal/domain/commitref/url.go` の `TaskGIDFromURL` が読む。**`/1/<ws>/inbox/<i>/item/<t>/story/<s>` は今は読めず、「決まらないページ」になる。** ほかの 2 つの形 (`/project/<p>/task/<t>`、`/list`・`/board`) は読める。発言の URL (`…/task/<t>/comment/<c>`) も読めない。

- `url.go` の「全体がタスクの URL か」の式 (`taskURLFullRE`) にだけ、`1/<数字>/inbox/<数字>/item/<数字>(/story/<数字>)?` と、タスクの後ろの `/comment/<数字>` を足す。コミットや PR の文から拾う式 (`taskURLRE`、`pull.go`) には足さない (受信トレイの URL は書いた人にしか開けず、拾う意味が無い)。
- **`lib.js` の `showsTask` にも同じ形を足す。** 食い違うと、受信トレイで開いているタスクを「あなたの番」の「開く」で押したとき、同じタスクなのにページを読み込み直し、Asana に書きかけの文を失わせる。
- `TaskGIDFromURL` は CLI・MCP の引数にも使うので、そこでも同じ URL を渡せるようになる。
- `item` がタスクでない知らせ (プロジェクトの更新など) もありうる。そのときは、この PC に無い番号になるだけで、詳細の目印も無いので枠は出ない。パネルには「まだ同期していません」が出て、押しても「見つからない」で終わる。害が無いので分けない。

## 3. 信用の境目

### 3.1 渡すもの

| から → へ | 種類 | 中身 | 受け取る条件 |
|---|---|---|---|
| inline.js → sw | `inline` | なし | content script (3.2) |
| sw → inline.js | (答え)・`inline` | `show`: 場所の名前の一覧だけ | `sender.id` が自分 |
| inline.js → sw → inline.js | `ready` | 場所の名前。答えは `put` (出すものがあるか、はい・いいえ) だけ | content script。枠はこれが「はい」の場所にだけ置く |
| inline.js → sw | `placed` | 置けた場所の名前の一覧 | content script。3 つの名前のほかは捨てる |
| 枠 → sw | `read` | 場所の名前 | 枠 (3.2) |
| sw → 枠 | (答え) | 受け口の答え、窓とタブの番号、種類だけのエラー | — |
| 枠 → sw → inline.js | `size` | 場所の名前と高さ (0〜640 の整数) | 枠。範囲の外は捨てる |
| 枠 → sw | `add` (段 3) | 見ているタスクの gid・文・前の状態 | 枠。design-write.md |
| inline.js → sw → inline.js | `marks` (段 4、設定が入のときだけ) | 送るものは無い。答えは gid と件数の組 (100 まで) | content script。design-view.md 3 章 |

**content script に渡さないもの**: 名前・文・書き手・時刻・件数・エラーの種類・「隠している」かどうか (隠すと `show` が空になるだけ。読めないときも `put` は「いいえ」)。段 4 の印だけが例外で、件数が渡る。

- タブへの知らせは `tabs.sendMessage(…, {frameId: 0})` で送る (付けないと、枠にも届く)。
- `window.postMessage` は使わない。高さも service worker を通す。`postMessage` だと、ページのプログラムにも届き、`event.origin` から拡張の ID が出るおそれがあるため。
- 明暗と場所は枠の `src` の `#` で渡す。ページが書き換えても、色と、どの欄の形かが変わるだけで、出るのはそのタブの URL の中身。

### 3.2 送り手の確かめ

service worker は、`inline-worker.js` の 1 つの関数で送り手を分け、どちらでもなければ答えない。どれも `sender.id === chrome.runtime.id` が前提。

- **content script**: `sender.frameId === 0` かつ `sender.origin === "https://app.asana.com"`。
- **枠**: `sender.url` の origin が拡張自身で、パスが `/inline.html`。`sender.tab` があり、`sender.frameId !== 0`。`pageURL(sender.tab.url)` が null でない。枠を新しいタブで直に開いたもの (`frameId` が 0) と、Asana でないタブには答えない。
- 今ある `hide` の知らせ (`hidden.js`) は、拡張のページからのものだけ受け取るように直す。content script が乗っ取られても、隠す・出すを動かせない。`build` はそのままでよい (版だけ)。

content script の知らせは信用しない。偽っても起きるのは、パネルの案内の 1 行が変わることと、自分の置いた枠の高さが変わることだけ。

### 3.3 何を出すかの決め方

1. 枠が `read {at}` を送る。gid も URL も言わない。
2. service worker は `hidden` と、その場所の設定を読む。どちらかで出さないなら `{off: true}`。
3. `sender.tab.url` を `pageURL` に通し、受け口に `page` (段 2 から `of` 付き、7 章) で聞く。URL から gid を読むのは受け口だけ。JS には読み取りを書かない。
4. 答えが来たら、`hidden` と `chrome.tabs.get(tab.id).url` を読み直す。隠れたか、URL が変わっていれば、中身を渡さず `{moved: true}`。
5. 枠は `checkPage` を通し、自分の場所と `kind` が合うときだけ出す。

同じタブ・場所・URL の `read` が重なったら、1 つの答えを分け合う (書いたあとの読み直しは分け合わない。書く前の答えを受け取らないため)。読むのは 1 つのタブ・場所につき同時に 1 つで、待っている間に URL が何度変わっても、次に読むのは最後のものだけ。ページが枠をたくさん作って asagao を何度も起動させないよう、**場所ごとに 1 分 60 回**までとし、超えたら `busy` を返す。枠は 5 秒後に 1 回だけ読み直す。これらは service worker の変数に持つ (止まって消えても、守りが初めからになるだけ)。

### 3.4 ページから見えるもの・できること

| もの | ページから | それでよいか |
|---|---|---|
| 中身 (名前・文・書き手) | 読めない (実機で確かめた) | — |
| 枠があること・場所 | 見える | 拡張を入れていることは分かる。隠さない |
| **枠の高さ** | 見える | **よい。** ローカルのものがあるか・おおよその量が分かる。文は 6 行、件数はサブタスク 5・発言 3、高さは 640 までで切るので、それより細かいことは分からない。いやなら場所ごとに切れる (6 章) |
| 押したこと | おおよそ分かる (フォーカスが枠に移る) | よい |
| 拡張の ID | `use_dynamic_url` で `src` に出ない (Chrome 130 から。前の版は無視するので、下限を 130 にする) | ID は公開しているもので、秘密として頼らない |
| URL を次々に変えて、タスクごとの高さを調べる | できる | 分かるのは、ローカルのものの有無と量だけ。1 分 60 回の上限で遅くなる |
| 枠を作る・動かす・透明にして重ねる | できる | 見るだけの枠では、パネルが開くだけ。書くほうの守りは design-write.md 3 章 |

守る相手は、Asana のページに入り込んだプログラム (Asana の不具合、ほかの拡張がページに入れたもの)。`<all_urls>` などの強い権限を持つほかの拡張や、同じ PC で動くプログラムからは守れない (docs/chrome.md「守れないこと」に足す)。

### 3.5 枠のページの守り

- manifest の CSP に `frame-ancestors https://app.asana.com` を足す。`web_accessible_resources` の `matches` とで 2 重。CSP は拡張のページ全部に効くが、パネル・設定は枠に入らないので変わらない (段 1 で確かめる。効かない・受け付けないなら `matches` と 3.2 だけにする)。
- 枠のページも、起動時に `window.top !== window` と `location.ancestorOrigins` が `https://app.asana.com` の 1 つだけであることを見て、違えば何も読まない。
- 名前と文は `textContent` だけ (`views.js` の `said`)。今ある Go のテスト (`forbidden`) は新しいファイルにもそのまま効く。加えて、`inline.js` に `chrome.storage`・`connectNative`・`sendNativeMessage`・`chrome.tabs`・`postMessage` が無いことをテストで見る。
- **`storage.local` を content script から読み書きできないようにする。** 既定では読めるので、`sw.js` の先頭で `chrome.storage.local.setAccessLevel({accessLevel: "TRUSTED_CONTEXTS"})` を呼ぶ。`session` は既定で読めない。`local` にあるのは隠す・設定・読んだ印だけだが、書ければ「隠す」を解けてしまう。段 1 で 130 と今の版で確かめ、130 で効かなければ下限を上げる。

## 4. 更新のしかた

枠は、次のときに `read` を送る。タブが見えていない (`document.visibilityState`) 間は送らない。

| きっかけ | 気づき方 |
|---|---|
| 枠ができた・タブが見えた | 読み込み・`visibilitychange` |
| ページを移った | 枠が `chrome.tabs.onUpdated` で自分のタブの `url` を見る。`pageURL` を通した値が前と同じ (`?`・`#` だけの変化) なら何もしない。違えば下の表 |
| ローカルのものが変わった | パネルが開いていれば、パネルが 2 秒ごとの `poll` の `rev` を `storage.session` に書き、枠は `onChanged` で知る。`rev` は値の比べにしか使わない番号で、中身は無い |
| 何も知らせが無い | 60 秒ごと |
| 自分が書いた (段 3) | 書き終わったとき |

| 場所 | URL が変わったら |
|---|---|
| `task` | **すぐ中身を消して**高さ 0 にし、読む |
| `project` | 中身だけを見えなくし (`visibility`)、高さは保って読む。同じプロジェクトなら戻し、違えば入れ替える。右のペインでタスクを次々に開いても、下の一覧が動かない |
| `side` | 何もしない (URL と関係が無い) |

- タスクを替えると Asana は詳細を作り直すので枠も新しくなるが、URL が変わるのと作り直されるのの、どちらが先かは決まっていない。URL の変化で消して読み直すので、**前のタスクの中身が新しいタスクの詳細に残らない**。
- service worker は `sendNativeMessage` を 1 回するだけで、起こし続けない。1 回の CPU は 30〜75 ミリ秒 (前の設計の実測)。
- 失敗したとき: 同じページの中身があれば残す。無ければ高さ 0。**つながらない理由の案内はページに出さない** (パネルの役目)。
- 枠が出すのは `page`・`local` の答えだけなので、「読んだ印」(頼みごとの答え) とは関わらない。返事待ちの印はパネルと同じ値を使う。枠で見ただけでは、返事待ちも件数も減らない (パネルと同じ)。

## 5. 隠す

「隠す」はパネルのボタンのまま。枠には置かない。ページの枠は 2 つの道で消し、片方が失敗しても中身が残らないようにする。

1. **枠が自分で消す**: 枠も `hidden.js` の `onHidden` を聞き、中身の DOM を外し、待っている答えを捨て、高さを 0 にする。`read` は 3.3 で断られる。書きかけの文 (design-write.md 4 章) も消す。
2. **枠ごと外す**: service worker が、開いている Asana のタブ (`tabs.query({url: "https://app.asana.com/*"})`) の content script に、空の `show` を送る。印も外れる。`storage` に書けなかったときの `hide` の知らせでも同じ。

「もう一度出す」で `show` を送り直す。新しく開いたページは、`inline` の答えが空なので、初めから置かない。`hidden` を読めないときは隠している扱い (今と同じ)。

## 6. 設定 (options)

「見せ方」のカードの下に「Asana のページの中」を足す。`storage.local` の 1 つずつの鍵で、`onChanged` で開いているページにもすぐ効く。

| 設定 | 鍵 | 初め | 段 |
|---|---|---|---|
| タスクの詳細に出す | `inlineTask` | 入 | 1 |
| 　ローカルのものが無いときも 1 行出す | `inlineEmpty` | 入 (段 3 から。10 章の決めること 2) | 3 |
| プロジェクトのページに出す | `inlineProject` | 入 | 2 |
| サイドバーに出す | `inlineSide` | 入 | 2 |
| 一覧に件数の印を出す | `inlineMarks` | **切** | 4 |

印の説明には「件数は Asana のページに直接書くので、Asana の側から見えます。名前と文は出しません」と書く。プロジェクトとサイドバーは、何も無ければいつも出さない。

## 7. 受け口とやりとりの版

- 段 1: 足す命令は無い (`page` を使う)。
- 段 2: `page` に省ける引数 `of` (`"project"`) を足す。タスクの URL (`/project/<p>/task/<t>`) でも、後ろに見えている一覧の `<p>` を答えさせるため。`commitref` に、タスクの URL から**プロジェクト**を読む関数 `ProjectOfURL` を足す。受信トレイや `/0/0/<t>` のように書かれていなければ `none`。サイドバーは今ある `local` を使う。
- 段 3: `add_comment` (design-write.md)。段 4: 足す命令は無い (`page {of: "project"}` の `anchored` を使う)。

**版 (`v`)**: 決まりでは、命令か引数を足すと上がる。今の受け口は自分の版しか受けないので、上げると、asagao だけを新しくした人のパネルが「拡張が古い」で止まる。そこで段 2 で、**受け口は、足しただけの前の版も受け、聞かれた版で答える**ように直す (`oldestProtocol = 1`)。

| | 前の拡張 (v1) | 新しい拡張 (v2) |
|---|---|---|
| 前の asagao | 今のまま | `protocol` →「asagao が古い」 |
| 新しい asagao | **今までどおり動き、「拡張を新しくできます」を 1 行** | 動く |

段 3 で 3 に上げる。1 つのリリースにまとめて出すなら、版は 1 回だけ上げればよい。

## 8. manifest と権限の確認

```json
"minimum_chrome_version": "130",
"content_scripts": [{ "matches": ["https://app.asana.com/*"], "js": ["inline.js"], "run_at": "document_idle" }],
"web_accessible_resources": [{ "resources": ["inline.html"], "matches": ["https://app.asana.com/*"], "use_dynamic_url": true }],
"content_security_policy": { "extension_pages": "…今のまま…; frame-ancestors https://app.asana.com" }
```

`all_frames` は既定の false。`inline.html` が読む JS と CSS は同じ拡張のページからなので、公開する一覧に入れない。

**入れている人に新しい権限の確認は出ない見込み。** Chrome が確認を出して止めるのは、更新で警告の要る権限が増えたとき。`content_scripts` の `matches` は、すでに許した `host_permissions` と同じ `https://app.asana.com/*` で、警告の文は同じ (`app.asana.com` のデータの読み取りと変更)。`web_accessible_resources` と CSP は権限ではない。そのうえ、この拡張は手で読み込む形で、更新は `asagao chrome install` と「読み込み直す」。段 1 で、前の版を入れた Chrome で読み込み直して確かめる。

権限の文は変わらなくても、**することは変わる** (ページに枠を置く)。`docs/chrome.md` とリリースの説明に書き、切り方 (6 章) を添える。

`extension_test.go` の `manifestKeys` と値の表に 2 つの項目を足し、上の値とちょうど同じことを見る。`matches` や `resources` が広がればテストが落ちる。

## 9. まだ確かめていないことと、だめだったときの形

`design-check.md` に書く。

## 10. 決めること

1. **枠から書くとき、Touch ID を求めるか** → おすすめ: 求めない (design-write.md 3 章)。求めないと、Chrome を外から操作するエージェントも、あなたの返事として書ける。
2. **ローカルのものが無いタスクに、1 行の欄を出すか** → おすすめ: 段 3 (書けるようになる) から出す。段 1・2 では、出しても押すものが無いので出さない。設定で切れる。
3. **パネルの「このページ」にも、同じ入力欄を置くか** → おすすめ: 置く。枠を置けないとき・枠に何か重なって送れないときの代わりになる。守りは枠より強い (ページが重なれない)。
4. **枠があると、Claude in Chrome などのブラウザ操作がそのタブで止まると分かったら、どうするか** (段 1 で確かめる。報告はあるが未確認) → おすすめ: 続けて、出すものがある所にだけ枠を置き、サイドバーと 1 行の欄は初めを切にする (design-check.md)。ほかに、全部を初めは切にする、止まるのを受け入れて今の形のまま、がある。

## 11. 仕様・ADR・文書

- **仕様**: 「ローカルの中身はサイドパネルにだけ出す」(Asana のページに何も書かず、content script を持たない) を、「ローカルの中身は拡張のページの中にだけ出す」に書き換える。ページに書いてよいのは、空の枠と、利用者が入にしたときの件数だけ。`local-tasks` (書き手)・`agent-watch` (待ちを起こす書き手) も変わる。
- **ADR 0015** (新規、段 1)「Asana のページの中には、拡張の枠だけを置く」: 決めたこと = 中身は拡張のページの枠の中だけ、content script に中身を渡さない、出すものは service worker がタブの URL から決める、目印が欠けたら置かない、枠から書けるのはローカルのコメントを足すことだけ。却下した案 = ページに直接書く (中身が Asana の側に見える)、閉じた shadow root (同じページの中なので、書き換えられた DOM の関数で読まれる)、押すと小さい窓が開くだけ (溶け込まない)。
- **ADR 0013** の「結果」に、段 3 で「書く命令は `pull_task` と `add_comment` の 2 つ。どちらも `cli` が渡す関数 1 つ」を足し、0015 を指す。`Reader` には書く関数を足さない。
- **`docs/chrome.md`** (と `docs/en/`): 「Asana のページの中」(出る場所・絵・パネルとの違い・置けないとき・読み込み直し)、書き方 (段 3)、設定、「安全」の「Asana のページに何も書き込まず」を直し、3.4 の表の要点と「守れないこと」、Chrome の下限 (130)。初めの「書き込みはできません」も段 3 で直す。`docs/local.md` (見る場所、書き手の表)・`docs/agents.md` (起きる書き手)・`docs/cli.md`・`docs/mcp.md` (受信トレイの URL)・`docs/design/architecture.md`・`CLAUDE.md` のパッケージの表。

## 12. テスト

`design-test.md` に書く。

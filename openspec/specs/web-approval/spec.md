# web-approval Specification

## Purpose

承認待ちの書き込みを、TUI の外からブラウザで passkey (WebAuthn) を使って承認するための基準。`asagao web` は localhost だけで待ち受け、TUI で登録した鍵での確かめを通った承認だけを `user:web` として記録する。web の入り口からは、承認と、passkey で確かめた承認の書き換え (欄を変える・外す・足す。保存のあとは承認し直す、Issue #294) のほかは書かせない (Issue #247)。ローカルのタスクを上げる承認では、Asana に送らない担当と前提も見せる (Issue #296)。一覧は `/l/<レーン>` で承認のレーンに絞って開けるが、絞りは見せ方だけで、承認の確かめには効かない (Issue #303)。

## Requirements

### Requirement: asagao web を起動する条件
`asagao web` と `asagao web open` は、`[web_approval] enabled = true` で、`web-credentials.json` が確かめを通って鍵が 1 つ以上あり、`approval.key` が確かめを通り、unix のときだけ動く (MUST)。どれかが欠ければ、HTTP もソケットも待ち受けずに終了コード 2 で終わる。設定ファイルが読めない・誤り・他人が書けるときは無効として扱う。待ち受けは `127.0.0.1` と `::1` だけで、ポートは毎回 OS が選び、15 分なにもなければ止まる。
根拠: Issue #247 (design.md 1 章)

#### Scenario: 無効
- **WHEN** `[web_approval]` が無い設定で `asagao web` を実行する
- **THEN** 終了コード 2 で終わり、ソケットのファイルも待ち受けのポートも作らない

#### Scenario: 鍵が無い
- **WHEN** `enabled = true` で `web-credentials.json` が無い状態で `asagao web` を実行する
- **THEN** 終了コード 2 で終わり、TUI で登録するよう案内する

#### Scenario: 他人が書ける設定
- **WHEN** `enabled = true` の設定ファイルにグループの書き込みの権限がある状態で `asagao web` を実行する
- **THEN** 終了コード 2 で終わる

### Requirement: localhost の Web サーバーの守り
`asagao web` と TUI の登録のサーバーは、`Host` がちょうど `localhost:<port>` で、一度きりのトークンから替えた Cookie のセッションを持つ要求だけに応える (MUST)。トークンは 60 秒で切れ、一度で使えなくなる。`/api/` の要求は GET も含めて CSRF のトークンと (あれば) `Sec-Fetch-Site: same-origin` を求め、状態を変える要求は `POST` だけで、さらに `Origin` の完全一致・`Content-Type: application/json` を求める。待ち受けは同じポートで `127.0.0.1` と `::1` の両方を取れたときだけ始める (その種類の住所が無いときを除く)。CORS のヘッダーを出さず、画面は同梱のものだけを CSP で許す。
根拠: Issue #247 (design-web.md 3 章)

#### Scenario: 守りに合わない要求
- **WHEN** Cookie なし・CSRF のトークン違い・`Origin` 違い・`Host` 違い (`127.0.0.1:<port>` を含む) の `POST /api/approve/begin` を送る
- **THEN** どれも断り、チャレンジを作らない

#### Scenario: トークンの 2 回目
- **WHEN** 一度使ったトークンか、発行から 60 秒を過ぎたトークンで `POST /api/session` を送る
- **THEN** 403 で断り、Cookie を渡さない

#### Scenario: 同じ site のほかのポートのページ
- **WHEN** `Sec-Fetch-Site: same-site` と正しい Cookie で `GET /api/approvals` か `POST /api/screens` を送る
- **THEN** 断る

#### Scenario: ::1 を先に取られている
- **WHEN** 別のプロセスが `[::1]:P` を待ち受けている状態で、OS が `127.0.0.1:P` を選ぶ
- **THEN** `P` では動かず、別のポートで両方を取り直すか、起動しない

### Requirement: passkey の本人確認つきで承認する
web の承認は、選んだ承認の指紋をすべて混ぜた一度きりのチャレンジに対する、このサーバーの origin・RP ID `localhost`・UV つきの assertion が、登録した鍵で確かめられたときだけ行う (MUST)。チャレンジはセッションに結び、2 分で切れ、成否によらず 1 度で使えなくなる。承認の前に、サーバーが持つ before で指紋を作り直し、チャレンジの指紋と違う承認は外し、ほかは承認する。記録の書き手は `user:web` で、署名・送る前の確かめは TUI の承認と同じ。ブラウザから受け取るのは画面の id と assertion だけで、中身を開いていない承認は選べない。一覧から中身を開いただけでは選ばず、初めから選ぶのは 1 件の URL (`/a/<approval_id>`) を直接開いたときのその 1 件だけにする。passkey の前の確かめの画面には、承認ごとに要約と、変更の中身の頭 (本文・欄の新しい値) を 1 行ずつ、5 件まで出す。
根拠: Issue #247 (design.md 2・3 章)

#### Scenario: 2 件をまとめて承認する
- **WHEN** 2 件の承認待ちの中身を開いて選び、1 回の assertion で承認する
- **THEN** 2 件とも `approved_by = 'user:web'` で記録されて署名が合い、偽 Asana に送られる

#### Scenario: 一覧から中身を開いて戻る
- **WHEN** 一覧から 1 件の中身を開き、何も選ばずに一覧へ戻る
- **THEN** その承認は選ばれておらず、承認のボタンは押せない

#### Scenario: 1 件の URL を直接開く
- **WHEN** `/a/<approval_id>` の URL を開く
- **THEN** その 1 件が選ばれていて、そのまま承認へ進める

#### Scenario: 要約が同じ 2 件
- **WHEN** 同じタスクへの違うコメントの承認を 2 件選び、確かめの画面を開く
- **THEN** それぞれの本文の頭が 1 行で出て、見分けられる

#### Scenario: 選んだ後に 1 件が変わる
- **WHEN** begin の後に 1 件の承認の行の中身を書き換えてから finish を送る
- **THEN** その 1 件だけ外れ、もう 1 件は承認されて送られる

#### Scenario: UV の無い assertion
- **WHEN** authenticatorData の UV の旗が立っていない assertion を送る
- **THEN** 何も承認しない

#### Scenario: 別の origin・rpId の assertion
- **WHEN** clientDataJSON の origin が `http://localhost:3000` の assertion か、rpIdHash が `localhost` でない assertion を送る
- **THEN** 何も承認しない

#### Scenario: 使い終わったチャレンジ
- **WHEN** 一度 finish に使った assertion をもう一度送る
- **THEN** 何も承認しない

#### Scenario: 中身を開いていない承認
- **WHEN** そのセッションで中身を作っていない承認の画面 id を begin に入れる
- **THEN** 断る

### Requirement: web の入口は承認だけを書く
web の入口の書き手 (`web`) は、本人確認の証を受け取る承認の口と、passkey で確かめた書き換え・外す・足すの口 (`approval.WebVerified` の印のある ctx) からだけ書け、ほかの書き込み (捨てる・outbox の解決・タスクの書き込み) は store が断る (MUST)。印を付けられるのは web の確かめの口だけで、store は印を確かめてから承認の書き換えに切り替える。TUI の承認の口は web から、web の承認の口は TUI から呼べない。
根拠: Issue #247 (design.md 2.1)、Issue #294 (design-web-edit.md 2 章)

#### Scenario: web の ctx で書く
- **WHEN** 書き手が `web` の ctx でタスクの書き込みか承認を捨てる道を呼ぶ
- **THEN** 断り、outbox もキャッシュも変わらない

#### Scenario: 印の無い web の ctx で書き換える
- **WHEN** passkey の確かめの印の無い `web` の ctx で、store の承認の書き換え・外す・足すの口を呼ぶ
- **THEN** 断り、承認も outbox もキャッシュも変わらない

### Requirement: passkey の登録は TUI だけ
本人確認の鍵の登録と削除は TUI からだけ行い、MCP と CLI のエージェントの入口には、承認・却下・鍵の登録と削除の道を置かない (MUST)。1 回の登録で受け付けるのは 1 つで、トークンの 2 回目・Cookie の無い要求・守りに合わない要求・2 つ目の登録のどれかが来れば、その登録を取り消す。保存は、利用者が TUI で OS の Touch ID の画面が出たことを確かめてから行う。
根拠: Issue #247 (design.md 3.1)

#### Scenario: 割り込み
- **WHEN** 登録の途中で、同じトークンをもう一度使う
- **THEN** その登録を取り消し、`web-credentials.json` に書かない

#### Scenario: エージェントの入口
- **WHEN** MCP の `tools/list` とエージェントの CLI のコマンドの一覧を見る
- **THEN** 承認・却下・鍵の登録と削除の道が無い

### Requirement: 直リンクを開く
`asagao web open [<approval_id>]` は、動いている `asagao web` があれば新しく起動せず、同じ利用者だけが開ける UNIX ソケットで新しい一度きりのトークンを頼み、`/a/<approval_id>?t=<トークン>` をブラウザで開く (MUST)。動いていなければ裏で起動してから開く。`--print-url` はブラウザを開かず URL を 1 行だけ出す。トークンはファイルに書かない。ソケットは 0600、その親のフォルダは 0700 で自分の持ち物であり、相手の uid が違う接続を断る。`approval list --json` と `list_approvals` の承認できる項目は `web_path` に `/a/<approval_id>` を持つ。
根拠: Issue #247 (design-web.md 4 章)

#### Scenario: 動いているとき
- **WHEN** `asagao web` が動いている状態で、ブラウザを開く処理を差し替えて `asagao web open apv_…` を実行する
- **THEN** 新しく起動せず、開く URL のポートとパスが動いている web のもので、一度きりのトークンが付き、そのトークンは一度で使えなくなり、フォルダにトークンを含むファイルが無い

#### Scenario: print-url
- **WHEN** `asagao web` が止まっている状態で `asagao web open --print-url apv_…` を実行する
- **THEN** 裏で起動してから URL を標準出力に 1 行だけ出し、ブラウザを開かない。その URL は一度で使えなくなり、60 秒を過ぎると使えない

#### Scenario: ソケットの権限
- **WHEN** `asagao web` が動いている
- **THEN** `web.sock` は 0600、親のフォルダは 0700 で、ほかの利用者からは開けない

### Requirement: web の承認の画面に理由と書き換えを見せる
`asagao web` の承認の画面は、承認の理由のコメントを書き手の名前の付いた枠に文字として (エスケープし、見えない文字・双方向の書式文字を見える形にして) 出し、変更に番号を付け、人が書き換えた欄に印と AI の値を、外した変更の一覧を出さなければならない (MUST)。
根拠: Issue #294 (design-edit.md 6 章、design-batch.md 6 章)

#### Scenario: 理由のある承認を開く
- **WHEN** `<script>` と U+202E を含む理由の承認を web で開く
- **THEN** 理由は文字として枠に出て、スクリプトは動かず、U+202E は見える形で出る

#### Scenario: TUI で書き換えた後の web の承認
- **WHEN** web で中身を開いた承認を、TUI で書き換えてから、web で承認する
- **THEN** その承認は外れて承認されず、中身が変わったと出る

### Requirement: web で書き換え・外す
`asagao web` の承認の画面は、承認の行の書き換えと「この変更を外す」を受け、保存は、画面の指紋・下書きの SHA-256・セッションを混ぜた書き換え用のチャレンジ (2 分・1 度きり、承認のチャレンジと使い回せない) に対する UV つきの assertion を、登録した鍵で確かめたときだけ行わなければならない (MUST)。要求は今の `/api/` の守りと本文 256 KiB の上限を通し、値はサーバーが確かめる。書き手は `user:web` として残し、保存したら承認はせず、新しい画面で差分を出し直して、もう一度 passkey で承認させる。保存の前の確かめの画面は、長い値では違う所をその前後と一緒に出し、出しきれない違いがあるときはそう書く。
根拠: Issue #294 (design-web-edit.md)

#### Scenario: 期日を書き換えて承認する
- **WHEN** web で期日を書き換え、preview を見て passkey で保存し、新しい画面で passkey で承認する
- **THEN** `edited_by` は `user:web`、書き換えの履歴に web の 1 回が残り、書き換えた期日が送られる

#### Scenario: 長い文の終わりだけを書き換える
- **WHEN** 数百文字の説明の終わりだけを書き換えて「変更を確かめる」を押す
- **THEN** 前と後に、書き換えた所がその前後の文と一緒に出て、違いが見える

#### Scenario: チャレンジの使い回し
- **WHEN** 書き換えのチャレンジへの assertion を `/api/approve/finish` に送るか、承認のチャレンジへの assertion を `/api/edit/finish` に送る
- **THEN** どちらも何もしない

#### Scenario: 守りに合わない要求
- **WHEN** CSRF のトークン違い・`Origin` 違い・256 KiB を超える本文の `POST /api/edit/preview` か、UV の無い assertion の `POST /api/edit/finish` を送る
- **THEN** どれも断り、承認もキャッシュも変わらない

#### Scenario: その間に TUI が書き換えた
- **WHEN** web で preview を作ったあとに TUI が同じ承認を書き換え、web で finish を送る
- **THEN** 何も変えず、中身が変わったと出る

### Requirement: ローカルのタスクを上げる承認に担当と前提を見せる
`asagao web` の承認の画面は、ローカルのタスクを Asana に上げる承認の作る行に、そのタスクの担当 (`@自分` / `@AI` / `@自分←AI`、Asana には送らないこと) と、この承認で Asana の依存にする前提 (作る行の番号と名前) と、上げずに残す前提の数を出さなければならない (MUST)。担当が未設定で前提もなければ何も足さない。前提の名前は制御文字を除いて 1 行にし、見えない文字・双方向の書式文字を見える形にして 80 字で切る。これらは書き換えの対象にしない。TUI の承認待ちの画面と `asagao approval show` も同じものを出す。
根拠: Issue #296 (design-tui.md 7.6)

#### Scenario: AI の頼んだ自分のタスクを上げる承認を開く
- **WHEN** AI が担当を自分にしたローカルのタスクを、ほかのローカルのタスクを前提にしたまま上げる承認を web で開く
- **THEN** 作る行に `担当: @自分←AI (Asana には送りません)` と、上げずに残す前提の数が出る

#### Scenario: 同じ承認で前提も上げる
- **WHEN** 待つタスクと前提のタスクを 1 つの承認でいっしょに上げる
- **THEN** 待つタスクの作る行に、前提を作る行の番号と名前 (`前提: → [2] テストを足す`) が出る

#### Scenario: 前提の名前に制御文字や双方向の書式文字がある
- **WHEN** 前提の名前に ESC と U+202E を含むタスクを上げる承認を web で開く
- **THEN** 前提の名前は 1 行で ESC を含まず、U+202E は見える形で出る

### Requirement: web の一覧をレーンで絞る
asagao web の一覧は、`/` (全部) のほかに `/l/<レーン>` (レーンは英数字で始まり、英数字と `-`・`_`・`.` の 1〜64 文字) で開け、そのレーンの承認だけを出さなければならない (MUST)。レーンの付いた承認が 1 件でもあれば、`/` にもレーンの選びを出し、そこから絞り始められる。絞っているときは、絞っているレーン・見えている数・隠れた件の数・「全部を見る」を一覧の上に出す。絞りを変えると選んだものを外す。`/api/approvals` の項目は `lane` を持ち、レーンはページに文字として (HTML としてでなく) 入れる。承認の画面 (`/a/<id>`) の見出しにもレーンを出し、戻る先は来た一覧。`asagao web open --lane <レーン>` は `/l/<レーン>` を開く一度きりの URL を作り、承認の ID と一緒には使えない (終了コード 1)。レーンは絞りの目印だけで、passkey の承認の確かめは変わらない。
根拠: Issue #303 (design.md 6.3・7 章)

#### Scenario: レーンで絞った一覧を開く
- **WHEN** `prj-a` の承認 2 件とほかに 3 件がある状態で `asagao web open --lane prj-a` を動かす
- **THEN** ブラウザに `/l/prj-a` の一覧が開き、2 件だけが並び、「ほかに 3 件」と「全部を見る」が出る

#### Scenario: 形の違うレーンのパス
- **WHEN** `asagao web open --lane '<script>'` を動かす
- **THEN** 終了コード 1 で終わり、URL は作られない

#### Scenario: 絞りを変えると選んだものが外れる
- **WHEN** `/` の一覧で 2 件を選び、レーンの選びで `prj-a` に変える
- **THEN** 選んだものは無くなる

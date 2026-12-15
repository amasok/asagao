# web-approval Specification

## Purpose

承認待ちの書き込みを、TUI の外からブラウザで passkey (WebAuthn) を使って承認するための基準。`asagao web` は localhost だけで待ち受け、TUI で登録した鍵での確かめを通った承認だけを `user:web` として記録する。web の入り口からは承認のほかの書き込みをさせない (Issue #247)。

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
web の承認は、選んだ承認の指紋をすべて混ぜた一度きりのチャレンジに対する、このサーバーの origin・RP ID `localhost`・UV つきの assertion が、登録した鍵で確かめられたときだけ行う (MUST)。チャレンジはセッションに結び、2 分で切れ、成否によらず 1 度で使えなくなる。承認の前に、サーバーが持つ before で指紋を作り直し、チャレンジの指紋と違う承認は外し、ほかは承認する。記録の書き手は `user:web` で、署名・送る前の確かめは TUI の承認と同じ。ブラウザから受け取るのは画面の id と assertion だけで、中身を開いていない承認は選べない。
根拠: Issue #247 (design.md 2・3 章)

#### Scenario: 2 件をまとめて承認する
- **WHEN** 2 件の承認待ちの中身を開いて選び、1 回の assertion で承認する
- **THEN** 2 件とも `approved_by = 'user:web'` で記録されて署名が合い、偽 Asana に送られる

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
web の入口の書き手 (`web`) は、本人確認の証を受け取る承認の口からだけ承認でき、ほかの書き込み (捨てる・outbox の解決・タスクの書き込み) は store が断る (MUST)。TUI の承認の口は web から、web の承認の口は TUI から呼べない。
根拠: Issue #247 (design.md 2.1)

#### Scenario: web の ctx で書く
- **WHEN** 書き手が `web` の ctx でタスクの書き込みか承認を捨てる道を呼ぶ
- **THEN** 断り、outbox もキャッシュも変わらない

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

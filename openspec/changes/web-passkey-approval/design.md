# 設計: ブラウザで passkey (Touch ID) を使って承認する `asagao web` (Issue #247)

#246 (`openspec/changes/agent-write-approval/`、以下「#246」) の承認の作りの上に、2 つ目の人の入口 `user:web` を足す。作りは yugao の ADR 0112 と `openspec/changes/archive/2026-12-07-web-approval/` を写す。画面・API・サーバーの守り・直リンクとソケットは design-web.md。

## 1. 起動

```
$ asagao web
asagao web: ブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)
$ asagao web open apv_k3m9x2b7q4h8d1w6c5ra --print-url
http://localhost:53122/a/apv_k3m9x2b7q4h8d1w6c5ra?t=Zk3…
```

- `asagao web [--print-url]`: 前で動き、承認の一覧 (`/`) を開く。`--print-url` はブラウザを開かず URL (60 秒・一度きり) を 1 行出し、そのまま動き続ける。
- `asagao web open [<approval_id>] [--print-url]`: design-web.md 4 章。動いていなければ裏で起動してから開き、すぐ終わる。
- 起動の条件 (どれかが欠ければ、何も待ち受けず (HTTP もソケットも) 文を出して**終了コード 2**):
  1. `[web_approval] enabled = true`。設定ファイルが読めない・誤り・他人が書ける (#246 の `config.Load` が立てる `OthersCanWrite`) なら無効。
  2. `web-credentials.json` が確かめ (3.2) を通り、鍵が 1 つ以上ある。無ければ「TUI の `!` → `P` で passkey を登録してください」。
  3. `approval.key` が #246 の確かめ (6.4: リンク・持ち主・0600・32 バイト) を通る。web は鍵を作らない (登録のとき TUI が作る、3.1)。
  4. unix である (Windows は断る。proposal の「やらないこと」)。
- 動かせる `asagao web` は利用者に 1 つ (`web.lock`、design-web.md 4.1)。動いているときの `asagao web` は新しく待ち受けず、`web open` と同じく動いている方の `/` を開いて終了コード 0。TUI とは同時に動いてよい (送りは #246 の push の flock で 1 つずつ)。
- 止まるとき: `ctrl+c`、15 分のあいだ `POST`・ページの `GET`・ソケットのトークンの発行が無いとき (一覧の 5 秒ごとの取り直しは数えない)、store のスキーマの版が変わったとき。止まると、メモリの画面・チャレンジ・トークン・Cookie のセッションをすべて捨て、ソケットを消す。
- エージェントも `asagao web` を起動できる。それでも本人確認 (3 章) が無ければ何も承認できないので、起動は守りにしない (yugao と同じ)。

置き場所: コマンドは `internal/cli/web.go` (`tui` コマンドと同じく、`startAudit` の書き手・方針の決めを通さない)。サーバーは新しい入口 `internal/webui`。ソケット・ロック・裏での起動は新しいアダプター `internal/webctl` (design-web.md 4 章)。

## 2. #246 の承認を web に広げる

### 2.1 書き手と、呼べる口

| 項目 | #246 (TUI) | #247 で足すもの (web) |
|---|---|---|
| ctx の書き手 `audit.Who.By` | `tui` | `web` (`internal/webui` だけが付ける) |
| 承認の記録 `approvals.approved_by` | `user:tui` | `user:web` (`approval.ApprovedBy` に足す。列に CHECK は無いので移行は無い) |
| 中身を作る `Approvals.Prepare` | tui | tui と webui |
| 承認する口 | `Approvals.Approve(ctx, []Shown)` (`Who.By == tui`) | `Approvals.ApproveVerified(ctx, []Shown, *WebProof)` (`Who.By == web`) |
| 捨てる `Approvals.Discard` | tui | 足さない (web から捨てない) |
| 読む `List`・`Show` | 全部の入口 | 全部の入口 (webui も) |

- `Approve` は今のまま `Who.By == tui` だけ (web の ctx で呼べば `ErrApprovalNotHuman`)。`ApproveVerified` は `Who.By == web` でなければ `ErrWebOnly`。2 つは同じ内側 (`Approvals.approveOne` → store の `ApproveApproval`: 封・状態・Shown の before で指紋を作り直して比べる・写し・署名) を使い、違うのは入口の確かめと `approved_by` だけ。指紋 (#246 6.1) と署名の文 (6.2) には入口の違いを持ち込まない (署名の文の `approved_by` に `user:web` が入るだけ)。
- **archtest**: `Approvals.Approve`・`Discard` は `internal/tui` だけ (#246 のまま)。`ApproveVerified`・`NewWebProof`・`NewChallenge` は `internal/webui` だけ。`Prepare` は tui と webui。`webauthn.VerifyAssertion`・`VerifyRegistration` は webui だけ。`audit.Who{By: "web"}` を作ってよいのは webui だけ (`"web"` の文字列の定数 `audit.ByWeb` を参照できるパッケージを固定する)。`internal/mcpserver`・`internal/cli` (web.go を含む) は `webui` の承認の口を参照しない。
- **web の書き手の守りは 3 重**:
  1. store: #246 3.3 の `guardRows` と 3.1 の「決めていない書き込み」(`saveOp` の `ErrApprovalUndecided` の場所) に 1 つ足す: `Who.By == web` の ctx が、`approval.Managing` の印 (store の承認の道 `ApproveApproval`・`DiscardApproval`・送りの決着と、封の時間切れ `SealStaleApprovals` だけが付ける) なしに outbox・キャッシュ・手元のデータを変えようとしたら `ErrWebWrite` で断る (store の書き込みのトランザクション `s.tx` と、直に書く `SetSyncState` などの入口でも見る)。`ApproveApproval` は web の ctx なら `user:web`、ほかなら `user:tui` だけを受ける。通すのは、`approvals` の表だけを変える封の時間切れ (#246 3.3 の `ListApprovals` の 10 分) と、`Prepare` の読み (キャッシュを書かない。書くなら `Managing` の印の中)。
  2. app: #246 3.5 の直に書く道の関所 `approvalFree(ctx)` が、`Queue` の ctx に加えて `Who.By == web` の ctx も `ErrWebWrite` で断る。
  3. archtest: `internal/webui` が参照してよい app の口を `Approvals.List`・`Show`・`Prepare`・`ApproveVerified`・`NewWebProof`・`NewChallenge`・`WebCredentials`・承認の後の push の口・`WebRegistrar` に絞る。ctx に `approval.Managing` を付けてよいのは store の `approvals.go`・`approvals_send.go`・`outbox_send.go` だけ (#246 の実際の置き場所)。
- web から push は動かす (2.3)。push は今どおり `audit.IsInternal` の ctx で、web の書き手を持たない。

### 2.2 承認の画面を作り、結ぶ

- web は承認の中身を #246 の `Approvals.Prepare(ctx, id)` で作る (Asana から before を読み直し、指紋を作る)。作った `readmodel.ApprovalScreen` と、その before (`Shown` の材料) はサーバーのメモリに置き、乱数の画面 id (16 バイト) を付ける。画面 id に結ぶのは (1) 承認の ID (2) 指紋 (3) 見せた中身の正規の形の SHA-256 (4) 承認の状態。ブラウザに渡すのは画面 id と中身と指紋の先頭 12 桁だけ。
  - (3) の正規の形 `webScreenDigest(screen)`: 承認の ID・指紋・行ごとの種類と対象 (名前と gid)・欄ごとの表示の before と after・本文・リンク・添付の場所と大きさと SHA-256・書き手を、決まった順の JSON にしたもの。**読んだ時刻と、どこから読んだかの印 (`Asana を読めませんでした` など) は入れない** (begin で読み直すたびに変わるため)。#246 の `readmodel.ApprovalScreen` からこの形を作る関数を `internal/webui/screens.go` に置き、テストで欄を固定する。
- 画面は Cookie のセッションに属する (ほかのセッションの画面 id は使えない)。1 セッション 20 画面まで、古いものから捨てる。
- **中身を開いた画面だけ承認できる**: 承認の begin で受け取るのは画面 id の集合だけ。中身の `POST /api/screens` で作っていない承認は選べない (一覧の行から直に承認させない。見ていない中身に署名させないため)。

### 2.3 選んでまとめて承認する

```
ブラウザ                          asagao web                                  認証器
 画面 id を送る (begin) ────────▶ 1. 画面ごとに Prepare をやり直し、画面 id に結んだ
                                    (2)(3)(4) と比べる。違えば外す (「中身が変わりました」)
                                 2. 残りからチャレンジを作る (セッションに 1 つ)
 ◀──── チャレンジと、承認するものの一覧 (ID・要約・指紋 12 桁) と外したもの
 一覧を <dialog> に出し「Touch ID で承認」
 navigator.credentials.get ────────────────────────────────────────────▶ 指で確かめる
 assertion を送る (finish) ─────▶ 3. 3.3 の確かめ (チャレンジはここで消す)
                                 4. NewWebProof → ApproveVerified (承認ごとに 1 トランザクション)
                                 5. push を動かす (サーバーの ctx)
 ◀──── 承認ごとの結果 (GET /api/results/<begin id> で取り直せる)
```

- **チャレンジの元** `ChallengeInput`: JSON の配列 `["asagao-web-approval/v1", <乱数 32 バイトの base64url>, <origin>, [[<承認の ID>, <指紋 64 桁>], …]]` (承認の ID の順)。チャレンジはその SHA-256。origin を入れて、ほかの起動のチャレンジと混ざらないようにする。account は入れない (指紋が承認ごとの account を既に含む、#246 6.1)。
- 1 回で選べるのは 20 件まで。同じ承認は 1 回だけ。GitHub の行を含む承認は、#246 の段 4 までは `ErrApprovalGitHubLater` (TUI と同じ) として外す。
- **ApproveVerified の確かめ** (どれかが合わなければ、その承認を承認しない):
  1. `proof` の `ChallengeInput` の SHA-256 が、確かめた assertion のチャレンジと同じ。
  2. 承認の ID が items にあり、まだこの proof で使っていない。
  3. トランザクションの中で、今の行と Shown の before (サーバーのメモリの画面のもの。ブラウザからは受け取らない) から作り直した指紋が、items の指紋と同じ。違えば `changed` (「承認のあとに変わりました」)。
  4. 承認が封をしていて `awaiting_approval`・`held`・`failed` (#246 4 章と同じ)。TUI が先に承認していれば `sending` なので外れる。
- 承認ごとに別のトランザクション。1 件が外れても、ほかは承認する (受け入れ条件「その 1 件だけ外れる」)。
- 承認と push はサーバーの ctx で動かす (ブラウザを閉じても途中で止めない)。オフラインなら承認済みのまま積み、次の push で送る (TUI と同じ)。
- **記録**: 承認・署名は #246 のまま (`approved_by = 'user:web'`)。WebAuthn の結果は、書き込みの記録 (audit) に 1 行 (`by: web`、`tool: approve`、承認の ID、鍵の id の先頭 8 桁、チャレンジの SHA-256) を足すだけ。送る前の確かめには使わない (同じ OS ユーザーなら `approval.key` も読めるので、守りが増えない)。

### 2.4 送る前後

#246 の design-send.md のまま。`checkApproved` は `approved_by` が `approval.ApprovedBy` のどちらかであることだけを見る (署名の文に入っているので、書き換えれば署名が合わない)。承認から送るまでに Asana の値が変われば `held`。web で `held`・`failed` の承認を承認し直すこともできる (Prepare で before を読み直す)。

## 3. 本人確認 (WebAuthn)

### 3.1 鍵の登録は TUI から

TUI の outbox の画面 (`!`) の「承認待ち」の段で `P` を押すと passkey の画面 (design-web.md 5 章) が開く。`[web_approval]` が無効なら「設定で有効にしてください」とだけ出す。

1. `a` で、TUI が登録専用の手元の Web サーバー (守りは `asagao web` と同じ、登録の API だけ) を立て、ブラウザで登録のページを開く。`approval.key` が無ければここで作る (#246 の `approvalkey.New`)。
2. ページは `navigator.webdriver` が真なら呼ばずに断る。`navigator.credentials.create` を `userVerification: "required"`・`attestation: "none"`・`pubKeyCredParams` ES256 (-7)・RS256 (-257)・`excludeCredentials` は登録済みの鍵で呼ぶ。
3. サーバーは clientDataJSON の `type`・チャレンジ・origin、authenticatorData の rpIdHash・UP と UV、公開鍵 (`getPublicKey()` の SPKI。P-256 か 2048 ビット以上の RSA) を確かめ、**続けて新しい鍵で `get` (UV つき) をもう 1 回求め**、その署名が SPKI の公開鍵で合うことを確かめる。
4. 1 回の登録の画面で受け付けるのは 1 つだけ。次のどれかが来たら、その登録を取り消す (保存しない): 2 つ目の登録、トークンの 2 回目、Cookie の無い要求、CSRF・Origin・Host の合わない要求。
5. TUI は鍵の id の先頭 8 桁・時刻・AAGUID から引いた名前 (「(申告)」付き) と、「**OS の Touch ID (指紋) の画面が出て、指を置きましたか。出なかった・置いていないなら n**」を出し、`y` のときだけ保存する。

- 消す: passkey の画面で `x` (確かめの `y/n`)。CLI・MCP には登録・消す口を作らない。
- RP ID は `localhost`、origin は `http://localhost:<port>`。

### 3.2 `web-credentials.json` (`internal/approvalkey/webcreds.go`、yugao の同名のファイルを写す)

- `$XDG_CONFIG_HOME/asagao/web-credentials.json`。#246 6.4 の `approval.key` と同じ置き場所の確かめ (リンク・持ち主・0600)。鍵ごとに `id`・`public_key` (SPKI)・`alg`・`sign_count`・`aaguid`・`created_at`。秘密は入らない。
- ファイル全体に `approval.key` で HMAC を付ける。文の前に用途の印 `asagao-web-credentials/v1` を付け、送りの署名と分ける。合わなければ web は起動せず、動いていれば承認を断る。
- 読み書きは `web-credentials.lock` の中で、読み直してから行う。`RaiseSignCount` はある id の count を大きい方に上げるだけ (TUI で消した鍵を書き戻さない)。
- app のポート `app.WebCredentials` (`Load`・`Add`・`Remove`・`RaiseSignCount`) を `approvalkey` が満たし、wire でつなぐ。

### 3.3 承認のときの確かめ (`internal/webauthn`、yugao を写す。標準ライブラリだけ)

`navigator.credentials.get` (`userVerification: "required"`・`allowCredentials` は登録した鍵・`timeout` 60 秒) の結果を順に確かめる。どれかが合わなければ何も承認しない。

1. チャレンジが、このセッションの begin で作った一度きりの値で、2 分以内で、未使用。確かめの前に消す (成否によらない)。
2. clientDataJSON の `type` が `webauthn.get`、`origin` がこのサーバーの origin とちょうど同じ、`crossOrigin` が真でない。
3. authenticatorData の rpIdHash が `SHA-256("localhost")`、UP と UV が立つ。
4. 鍵の id が、**確かめのときにファイルから読み直した**鍵のどれかで、その公開鍵で署名が合う。
5. sign count: 保存した値より大きいか、両方 0。それ以外は断り「鍵が写された疑い」を出す。大きければ保存し直す。
6. `NewWebProof` は同じチャレンジから 2 度作れない (メモリの使用済みの集合。サーバーが止まればチャレンジも消える)。`NewWebProof` も `WebCredentials.Load` を読み直し、`Result` の鍵の id があることを確かめる (webui の確かめに頼り切らない)。

## 4. 守りの考え方 (詳しくは design-web.md 3 章)

- **根は UV**: HTTP の守り (トークン・Cookie・CSRF・Origin・Host) は、ブラウザのほかのページから届かないためのもの。同じ OS ユーザーのプロセスは `web open --print-url` でトークンを取り、ヘッダーを偽って API を呼べる。それでも承認には、このサーバーの origin で作られた UV つきの assertion が要る。
- **ほかのページからの偽装**: ダッシュボード (エージェントが書ける) は `rpId: "localhost"` で `credentials.get` を呼べる (RP ID は port を見ない)。利用者が指を置いても、clientDataJSON の origin がダッシュボードのもの (`http://localhost:3000` など) なので 3.3 の 2 で断る。チャレンジも begin のセッションに結ぶ。
- **リプレイ**: チャレンジは一度きり・2 分・セッションに 1 つ。`NewWebProof` は同じチャレンジから 1 度だけ。sign count。
- **迂回**: web の ctx は `ApproveVerified` からしか承認できず、`WebProof` は確かめた `webauthn.Result` からしか作れない (欄を外に出さない)。store は `web` の ctx の承認の外の書き込みを断る (2.1)。

## 5. TUI・CLI・MCP・web の揃え

| できること | TUI | web | CLI | MCP |
|---|---|---|---|---|
| 承認待ちの一覧 | `!` の承認待ちの段 | `/` | `approval list` | `list_approvals` |
| 中身 | 中身の画面 | `/a/<id>` | `approval show` | `get_approval` |
| 承認 | ○ | ○ (本人確認) | × | × |
| 捨てる | ○ | × | × | × |
| passkey の登録・消す | ○ (`P`) | × | × | × |
| web の URL | – | – | `web open [--print-url]`・一覧の `web_path` | 一覧の `web_path` |

- `approval list --json`・`list_approvals`・`approval show`・`get_approval` の項目に `web_path` (`/a/<id>`) を出す。出すのは `awaiting_approval`・`held`・`failed` だけ (web で承認できる状態)。設定によらず出す (同じホストのダッシュボードが `web open --print-url` に渡す)。`recorded.approved_by` は今の欄のまま `user:web` が入る。
- `web open` は書き込みではない (`annWrite` なし)。エージェントの CLI からも呼べる (ダッシュボードが使う)。承認・登録の口ではない。

## 6. 段階

tasks.md のとおり 4 段: (1) 土台 (設定・`webauthn`・`webcreds`・`ApproveVerified`・store の関所・archtest)、(2) TUI の passkey の登録、(3) `asagao web` のサーバーと承認、(4) `web open`・ソケット・`web_path`・文書。#246 の段 2a・2b・3 が main に入ってから始める。段 1〜3 は同じリリースに入れる (段 2 だけでは何もできない)。

## 7. 決めること

| # | 決めること | おすすめ | ほかの案 |
|---|---|---|---|
| 1 | TUI の登録のキー | **`!` の承認待ちの段の `P`** (passkey。主な画面の英字は空いていない。#246 の段の `a`・`d`・`space`・`enter`・`tab` とぶつからない) | 設定の画面に置く。承認待ちから遠い |
| 2 | `web open` で動いていないとき | **裏で起動して (新しいセッション・端末から切り離す)、開いたらすぐ終わる** (ダッシュボードが `--print-url` の終わりを待てる) | 前で起動して動き続ける。`--print-url` が終わらず、ダッシュボードが待てない |
| 3 | WebAuthn の結果の記録 | **書き込みの記録 (audit) に 1 行** (表を足さない。送る前の確かめには使わないので) | yugao と同じく表 `web_approvals` を足す。移行が要る |
| 4 | 中身を開いていない承認の選択 | **サーバーで断る** (中身の画面を作った承認だけ begin に入れられる) | yugao と同じくページの振る舞いだけ。一覧から見ずに承認できる |
| 5 | WebAuthn の確かめ | **yugao の `internal/webauthn` を写す** (標準ライブラリだけ、CBOR を読まない) | `go-webauthn/webauthn`。依存が増える |

## 8. 残るもの

- **同じ OS ユーザーのサンドボックスの外のプロセス**は、`config.toml`・`web-credentials.json`・`approval.key`・ストアを書けるので、自分の鍵を登録したことにできる (#246 design-send.md 4 章の 1 と同じ)。Docker Sandboxes のエージェントは `$XDG_CONFIG_HOME` を書けず、ホストのループバックにもソケットにも届かない前提。
- **ブラウザを自動で操作できるエージェント**は、登録のときに仮想の認証器を差し込める。OS の Touch ID の画面が出ないことを TUI の問いで利用者に確かめ、docs で「登録の間は自動操作の拡張と remote debugging を止める」と書く。登録の後の承認は、登録した鍵の秘密鍵が要るので通らない。
- エージェントは `web open` で承認の画面を利用者のブラウザに開ける。中身は asagao が作った本物で、指を置かなければ通らない。docs に「自分で始めていない Touch ID の画面に触れない」と書く。
- `open <URL>` の引数のトークンは、`ps` で見える (macOS と hidepid の無い Linux では、ほかの OS ユーザーにも)。先に使われると中身を読まれ、利用者には 403 が出る (一度きり・60 秒・パスに結ぶ)。承認には UV が要るので、トークンは守りの根ではない。
- **ダッシュボードのサーバーが `web open` を呼ぶ形**は、そのサーバーがホストの同じ OS ユーザーで動くので、1 つ目の項目と同じく守りの外。エージェントが書き換えられるダッシュボードは `web_path` を表示に使うだけにし、利用者が `asagao web open <id>` で開く (design-web.md 4.4。docs に書く)。
- Safari の `http://localhost` での WebAuthn は実装のときに確かめ、docs に書く。

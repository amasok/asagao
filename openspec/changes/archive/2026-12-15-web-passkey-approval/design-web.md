# 設計 (web): 画面・API・サーバーの守り・直リンクとソケット・TUI の passkey の画面

design.md の続き。

## 1. 一覧 (`GET /`)

```
 asagao — 承認待ち                                         開発チーム (Asana)
 ──────────────────────────────────────────────────────────────────────────
 [ ] apv_k3m9…  承認待ち  mcp:claude  12/14 10:02  ログインの不具合: 期日 12/20 → 12/24、完了   [中身]
 [ ] apv_p2q7…  承認待ち  mcp:claude  12/14 10:05  ログインの不具合: コメント「直しました…」     [中身]
 [-] apv_z8w1…  保留      cli         12/14 10:11  ログインの不具合: PR に追記                   [中身]
                保留のわけ: Asana の値が承認の後に変わりました (PR)
 ──────────────────────────────────────────────────────────────────────────
 中身を開いた承認だけ選べます。                       [選んだ 0 件を Touch ID で承認]
```

- 中身は `Approvals.List` (#246 design-read.md 2 章の既定の状態、Asana を読まない)。並びは古い順。`sending` は出すが選べない。`done`・`discarded` は出さない。
- チェックボックスは、そのセッションで中身 (2 章、`POST /api/screens`) を開いた承認だけ有効になる (`[-]` は未だ)。サーバーも begin で同じことを確かめる (design.md 2.2)。
- 一覧は 5 秒ごとに取り直す (`GET /api/approvals`)。TUI が承認・捨てたものは消える。

## 2. 中身 (`GET /a/<approval_id>`)

```
 ← 一覧   承認 apv_k3m9…                                   書き手 mcp:claude
 積んだ時刻 2026-12-14 10:02   呼び出し update_task   ワークスペース 開発チーム
 ──────────────────────────────────────────────────────────────────────────
 タスク  ログインの不具合 (1209876543210)
   欄      前 (Asana 12/14 10:30 に読んだ値)      後
   期日    2026-12-20                             2026-12-24
   完了    いいえ                                  はい
 ──────────────────────────────────────────────────────────────────────────
 指紋 3f9a1c0e7b2d…
 [x] この承認を選ぶ                                    [Touch ID で承認]
```

- 中身は #246 design-tui.md 3 章と同じ (欄・本文・汎用の 3 つの形、全文、前の列の見出しで読んだ場所、`⚠ 積んだ後に Asana の値が変わりました`、消すものは赤、通知が飛ぶもの、添付の場所・大きさ・SHA-256)。サーバーが `Approvals.Prepare` で作った `readmodel.ApprovalScreen` を JSON で渡し、ページは `textContent` だけで描く。
- 見えない文字・双方向の書式文字は、TUI と同じ関数で `⟨U+202E⟩` の形に替えてから JSON に入れる (#246 の段 2b で TUI に置いた関数を `internal/ui/format` に移して共有する)。リンクは文字と行き先を並べ、`http`・`https`・`mailto` 以外に `⚠`。リンクは押せない文字として出す。
- 直リンク `/a/<id>` で開いたときは、その承認を選んだ状態で開く。`[Touch ID で承認]` はこの 1 件 + 一覧で選んだものを承認する。
- 無い ID・承認できない状態は「この承認は承認待ちではありません (状態: 送りました)」と出し、選べない。

### 2.1 承認の確かめの `<dialog>`

```
 ┌ Touch ID で 2 件を承認します ─────────────────────────────────┐
 │ apv_k3m9…  ログインの不具合: 期日 12/20 → 12/24、完了  3f9a1c… │
 │ apv_p2q7…  ログインの不具合: コメント「直しました…」   9b0d4e… │
 │ 外したもの: apv_z8w1… 中身が変わりました。見直してください     │
 │                                  [やめる]  [Touch ID で承認]  │
 └──────────────────────────────────────────────────────────────┘
```

- 一覧は begin の応答 (サーバーが残したもの) から描く。ページの選びからは描かない。
- 結果: 承認ごとに `送りました` / `承認しました (オフラインなので、つながったら送ります)` / `保留: <わけ>` / `外しました: <わけ>`。

## 3. サーバーの守り

`asagao web` と、TUI の登録のサーバーの両方に同じもの (`internal/webui/guard.go` の `gate`、yugao の同名のファイルを写す) を入れる。

| 脅威 | 守り |
|---|---|
| ほかのマシン・コンテナから届く | `127.0.0.1` と `::1` だけで待つ (port は 0 で OS に選ばせる)。待つ先を変える設定は作らない |
| 同じポートの片方の住所を別のプロセスに取られる (`http://localhost:P` が偽のページにつながり、同じ origin で assertion を取られる) | `listenLoopback` は **同じポートで `127.0.0.1` と `::1` の両方を取れたときだけ**動く。`::1` が `EADDRINUSE` なら両方を閉じて新しいポートでやり直す (5 回まで、だめなら起動しない)。片方だけで動くのは、その種類の住所が無いとき (`EADDRNOTAVAIL`・`EAFNOSUPPORT`) だけ。登録のサーバーも同じ |
| DNS rebinding | `Host` がちょうど `localhost:<port>` でなければ 421 (`127.0.0.1:<port>` も断る。RP ID が `localhost` のため入口を 1 つにする) |
| ほかのプロセス・ユーザーが中身を読む | 一度きりのトークン (32 バイト、60 秒、発行したパスにだけ効く) で Cookie `asagao_<port>` (`HttpOnly`・`SameSite=Strict`・`Path=/`、32 バイトの乱数のセッション) を得る (次の行)。比べは `subtle.ConstantTimeCompare`。使ったトークン・期限切れ・知らないトークン・別のパスのトークンは 403。Cookie の無い要求は 403。Cookie はポートで分かれないので、localhost のほかのポートのサーバー (ダッシュボードを含む) にも送られる。セッションを取られても承認には UV が要る (design.md 4 章) |
| トークンの使い方 (ほかのタブを壊さない・ほかの site から移ってきても Cookie が付く) | `GET <path>?t=` はトークンを使わず、同梱のつなぎのページ (200) だけを返す。ページの JS がトークンを同じ origin の `POST /api/session` (`Origin`・`Content-Type`・`Sec-Fetch-Site` は下の CSRF の行と同じ。CSRF のトークンと Cookie は求めない) で使う。この要求は同じ origin から始まるので、`SameSite=Strict` の今の Cookie が付く。**有効なセッションがあればそれに結び (Cookie を替えない)、無いときだけ新しいセッションを作る**。そのあと `location.replace(<path>)` で移る (履歴・Referer にトークンを残さない)。移る先は `/` か `/a/<ID の形>` だけ。セッションは 16 まで、最後に使った時刻の古いものから捨てる |
| ほかのサイトのページから呼ぶ (CSRF) | `localhost` のほかのポートのページ (ダッシュボード) は same-site なので、`SameSite=Strict` の Cookie が `<img>`・`fetch` にも付く。そこで `/api/` の要求は **GET も含めて** (1) Cookie のセッション (2) ページに埋めた CSRF のトークン (セッションごと) を `X-Asagao-CSRF` で (3) `Sec-Fetch-Site` があれば `same-origin` を求め、状態を変える要求 (画面を作るのも含む) は `POST` だけで、さらに (4) `Origin` がちょうど `http://localhost:<port>` (5) `Content-Type: application/json` を求める。CORS のヘッダーは出さない。ページ (`/`・`/a/<id>`) の `GET` は状態を変えない |
| 中身に入れた文字でページを乗っ取る (XSS) | JSON で受け取り `textContent` だけで描く (`innerHTML` を使わない、Markdown を描かない)。`Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`。`X-Content-Type-Options: nosniff`・`Referrer-Policy: no-referrer`・`Cache-Control: no-store`・`Cross-Origin-Opener-Policy: same-origin`・`X-Frame-Options: DENY` |
| 外の資源 | HTML・JS・CSS は `go:embed` で同梱。外の URL を読まない。`eval`・`Function` を使わない |
| 別の port の手元のアプリが passkey を使わせる | clientDataJSON の origin をちょうど比べる。チャレンジはこのサーバーが begin のセッションに作ったものだけ (design.md 4 章) |
| 承認を取り違えさせる | begin は画面 id だけを受け取り、指紋・中身・before・書き手を受け取る欄を持たない。未知の JSON のキーは 400 |
| 要求を大きくして止める | 本文は 64 KiB まで。同時の承認 (begin〜finish) はサーバーに 1 つ。画面を作る `POST /api/screens` (Asana を読む) は 1 秒に 2 回まで。begin の中の読み直しはこの上限の外で、1 件ずつ順に読み、begin 全体で 30 秒まで (超えた分は「時間内に読めませんでした」で外す)。トークンは未使用 16 まで (古いものから捨てる) |
| 放っておいたサーバー | 15 分なにもなければ止まり、すべて捨てる。一覧の 5 秒ごとの取り直しは「なにか」に数えない |
| 登録のサーバーへの割り込み | トークンの 2 回目・Cookie の無い要求・CSRF や Origin や Host の合わない要求・2 つ目の登録のどれかで、その登録を取り消す (design.md 3.1 の 4) |

出す文字列はすべて termsafe を通した `readmodel` の値。

## 4. 直リンクとソケット (`internal/webctl`)

### 4.1 置き場所とロック

- フォルダ: `$XDG_RUNTIME_DIR/asagao/` (`XDG_RUNTIME_DIR` があり、絶対パスで、自分の持ち物の 0700 のとき)、無ければ `$XDG_STATE_HOME/asagao/` (既定 `~/.local/state/asagao/`)。`internal/xdg` に `RuntimeDir()`・`StateDir()` を足す。
- フォルダは 0700 で作り、毎回 `Lstat` で確かめる: シンボリックリンクでない (途中のフォルダも実の場所で)・自分の持ち物・0700 (広ければ 0700 に直さず断る)。
- `web.lock` (flock): `asagao web` が動いている間ずっと持つ。取れなければ「動いている」。
- `web.sock`: 0600。作るときは `umask` を 0177 にしてから `Listen` し、`Chmod` 0600 で念を押す。古いソケット (ロックが取れたのに残っている) は、ソケットで自分の持ち物のときだけ消す。パスが 104 バイトを超えるときは断る (macOS の上限)。
- 受けた接続は、相手の uid が自分と同じことを確かめる (`golang.org/x/sys/unix` の `LOCAL_PEERCRED` / `SO_PEERCRED`、既に依存にある)。

### 4.2 やりとり

- 1 接続 1 要求、1 KiB まで、2 秒で切る。要求 `{"v":1,"op":"url","path":"/a/apv_…"}`、応答 `{"url":"http://localhost:53122/a/apv_…?t=…"}` か `{"error":"…"}`。
- `path` は `/` か `/a/<approval.ValidID の形>` だけ (ほかは断る)。承認があるかは見ない (ページで出す)。
- サーバーは新しい一度きりのトークン (60 秒、そのパスにだけ効く) を作って URL を返す。トークンはメモリだけに置き、ファイル・記録に書かない。

### 4.3 `asagao web open [<approval_id>] [--print-url]`

1. 起動の条件 (design.md 1 章の 1〜4) を確かめる。欠ければ終了コード 2。
2. `web.lock` を試す。取れない (動いている) → ソケットに URL を頼む。
3. 動いていない → 自分自身 (`os.Executable()`) を `asagao web --serve` (隠しフラグ: ブラウザを開かず、端末を持たない) として、新しいセッション (`Setsid`)・標準入出力は `/dev/null` で裏で起動し、ソケットが応えるまで 5 秒待ってから URL を頼む。`web open` が同時に 2 つ走って子がロックを取れずに終わったときも、ソケットが応えれば成功とする (子の終了コードでは決めない)。5 秒たっても応えなければ失敗を 1 行で出す。子は呼んだ側の環境 (`XDG_CONFIG_HOME` など) を受け継ぐ。
4. `--print-url` なら URL を標準出力に 1 行だけ出して終わる。無ければ `browser.OpenLoopback(url)` (`http://localhost:<port>/` で始まる URL だけ開く。今の `browser.Open` は変えない) で開く。開けなければ「`asagao web open --print-url` で URL を出して開いてください」。
- 裏での起動は `internal/webctl` の `Spawn` だけが `os/exec` を使う (archtest の許しに足す)。
- ブラウザを開く処理と自分自身の起動は差し替えられる変数にし、テストで URL を受け取る (受け入れ条件)。

### 4.4 ダッシュボードから

ダッシュボードの置き場所で 2 つに分ける (docs/web.md に書く)。

- **エージェントが書き換えられるダッシュボード** (サンドボックスの中のコード): `web_path` を表示に使うだけ。利用者が端末で `asagao web open <id>` を動かす。ダッシュボードのサーバーに `web open` を呼ばせない (呼べるなら、それはサンドボックスの外の同じ OS ユーザーのプロセスで、design.md 8 章の守りの外になる)。
- **エージェントが書けないダッシュボード** (ホストで動き、コードを利用者が持つ): ボタンが押されたらサーバー側で `asagao web open --print-url <id>` を呼び、出た URL へ同じタブのまま移る。

どちらでも、ダッシュボードは assertion にも中身にも触れない。ダッシュボードのページが同じタブで移った先は asagao の同梱のページで、ダッシュボードの JS は届かない (別の origin)。

## 5. TUI の passkey の画面 (`!` → 承認待ちか未送信の段 → `P`)

```
 passkey (asagao web の承認に使う鍵)                       [web_approval] 有効
 ──────────────────────────────────────────────────────────────────────
 > 3a9f02c1  iCloud キーチェーン (申告)   2026-12-14 09:12 に登録
 ──────────────────────────────────────────────────────────────────────
 a 登録する   x 消す   esc 戻る
```

登録の途中:

```
 ブラウザで登録のページを開きました。Touch ID で登録してください。
 (登録の間は、ブラウザの自動操作の拡張と remote debugging を止めてください)
                                                        esc 取り消す

 鍵 5c71e0aa (iCloud キーチェーン (申告)) を受け付けました。12/14 10:41
 OS の Touch ID (指紋) の画面が出て、指を置きましたか。
 出なかった・置いていないなら n を押してください。          y 保存  n 捨てる
```

- `P` は `!` の承認待ちの段でも未送信の段でも効く (どちらも passkey の画面を outbox の重ね表示の上に開く)。
- 取り消し (割り込み) のときは「ほかの要求が来たので登録を取り消しました。自動操作を止めて、もう一度登録してください」。
- 鍵を受け付けたあと y/n を 5 分 (`app.WebRegistrationHold`) 待っても押されなければ、登録のサーバーが止まり、登録を取り消す (時間切れとして知らせる)。
- 登録のサーバーは `app.WebRegistrar` (webui が満たし、wire が作り、`internal/cli/tui.go` が `tui.Deps` に渡す) で立てる。TUI は webui を import しない。

## 6. API

| 道 | 中身 |
|---|---|
| `GET /`・`GET /a/<id>` (`?t=` ならつなぎのページ) | ページ (同梱)。トークンは 3 章 |
| `POST /api/session` `{"token":"…"}` | トークンを使ってセッションに結ぶ (3 章) |
| `GET /api/approvals` | 一覧 (1 章) |
| `POST /api/screens` `{"approval":"apv_…"}` | 中身を作る (`Prepare`)。画面 id と中身と指紋 12 桁 |
| `POST /api/approve/begin` `{"screens":["…"]}` | design.md 2.3 の 1〜2。チャレンジ・`allowCredentials`・承認するもの・外したもの・begin の id |
| `POST /api/approve/finish` `{"begin":"…","id":"…","clientDataJSON":"…","authenticatorData":"…","signature":"…"}` (base64url) | 3〜5。受け付けたら 202、結果は次で |
| `POST /api/approve/cancel` `{"begin":"…"}` | チャレンジを捨てる |
| `GET /api/results/<begin id>` | 承認ごとの結果 (begin したセッションからだけ) |
| 登録のサーバー: `POST /api/register/begin`・`/create`・`/proof` | design.md 3.1 |

## 7. 設定

```toml
[web_approval]
enabled = true   # 既定 false
```

`settings.WebApprovalConfig{Enabled bool}`。ほかの項目 (待ち受けの先・RP ID・時間) は作らない。

## 8. 文書

docs/web.md (新、英語版 docs/en/web.md も): 有効にする・登録する・`asagao web`・`web open`・ダッシュボードからの使い方・残るもの (design.md 8 章)・Safari のこと。docs/setup.md (`[web_approval]`)・docs/cli.md (`web`)・docs/tui.md (`P`)・docs/agents.md (web は人の入口。エージェントは承認できない)・docs/mcp.md (`web_path`)。それぞれ docs/en/ も。

## 9. テスト (主なもの)

- `internal/webui` (httptest): Cookie なし・CSRF 違い・`Origin` 違い・`Host` 違い (`127.0.0.1:<port>` を含む)・`Content-Type` 違い・`Sec-Fetch-Site: same-site` を断る (`GET /api/approvals` も)。トークンの 2 回目・60 秒後・別のパスのトークンを断る。有効なセッションでトークンを使うと Cookie が替わらず、前のタブの CSRF のトークンが使える。CORS のヘッダーを出さない。CSP。`[::1]:P` を先に取られていたら `P` で動かない (別のポートか、起動しない)。
- `internal/webauthn`: UV の無い・別の origin・別の rpId・使い終わったチャレンジ・別のセッションのチャレンジ・sign count が下がる、を断る (テスト用の ES256 の認証器を作る)。
- 承認: 2 件を 1 回の assertion で承認すると 2 件とも `approved_by = 'user:web'`・署名が合い、偽 Asana に送られる。begin の後に 1 件の行を書き換えると、その 1 件だけ外れる。開いていない承認を begin に入れると断る。TUI が先に承認したものは外れる。`Approve` を web の ctx で・`ApproveVerified` を tui の ctx で呼ぶと断る。web の ctx で書き込みの道を呼ぶと `ErrWebWrite`。
- `webctl`: ソケット 0600・フォルダ 0700・リンクのフォルダを断る・別の uid を断る。`web open` は動いていれば起動しない (起動の関数を差し替えて呼ばれないこと)、開く URL のポートとパスが動いている web のもので、トークンが一度で使えない。トークンがフォルダのファイルに残らない。`--print-url` は 1 行だけ出し、ブラウザを開かず、止まっていれば起動してから出す。
- 起動: 無効・鍵なし・他人が書ける設定・Windows で終了コード 2、何も待ち受けない (ソケットのファイルも無い)。
- エージェントの入口: MCP の `tools/list` とエージェントの CLI に、承認・登録・鍵を消す道が無い。

# タスク

設計のレビューと、利用者の確認の後に実装する。#246 (agent-write-approval) の段 2a・2b・3 が main に入ってから始める。4 つの段に分け、段ごとに担当を替える。段 1〜3 は同じリリースに入れる。どの段も `[web_approval]` が無効 (既定) で今のテストがそのまま通り、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。偽 Asana は `fakeasana`、store は `storefile`。新しいパッケージには `testguard` の `TestMain` を置き、archtest の層の表に足す。

写すもの (amasok/yugao の main): `internal/webauthn/webauthn.go`・`names.go`、`internal/approvalkey/webcreds.go`、`internal/webui/guard.go`・`server.go`・`register.go`・`approve.go`・`assets/`、`internal/app/webapprove.go` の `ChallengeInput`・`WebProof`。asagao に合わせて名前 (`yugao` → `asagao`、用途の印) と承認の単位 (変更 → 承認の ID) を替える。

## 1. 土台 (画面なし)

- [x] 1.1 `internal/settings/settings.go`: `WebApprovalConfig{Enabled bool}` (`toml:"enabled"`)、`Config.WebApproval` (`toml:"web_approval"`)。`internal/config/config.go`: 読めない・誤り・`OthersCanWrite` なら無効として読む関数 `WebApprovalEnabled(cfg) bool` (design.md 1 章の 1)
- [x] 1.2 `internal/webauthn` (新、yugao を写す): `Config`・`Credential`・`AssertionInput`・`RegistrationInput`・`Result` (欄は外に出さない)・`VerifyAssertion`・`VerifyRegistration`。層は共通 (標準ライブラリだけ)
- [x] 1.3 `internal/approvalkey/webcreds.go` (新、yugao を写す): `NewWebCredentials(dir, key)` (dir は `xdg.ConfigDir()`)・`Load`・`Add`・`Remove`・`RaiseSignCount`、`web-credentials.lock`、HMAC の印 `asagao-web-credentials/v1` (design.md 3.2)。`internal/app/ports.go` (か近い所) に `WebCredentials` のポート、`internal/wire/wire.go` でつなぐ
- [x] 1.4 `internal/domain/approval`: `ApprovedBy` の `ByWeb = "user:web"` (#246 で入っている)。`internal/audit/context.go`: `ByWeb = "web"`
- [x] 1.5 `internal/app/webapprove.go` (新): `ChallengeInput` (`NewChallenge(origin, items)`・`JSON`・`Challenge`、20 件まで、ID の順)・`WebProof`・`NewWebProof(result, input)` (同じチャレンジから 1 度だけ、`WebCredentials.Load` に鍵の id があること、`RaiseSignCount`)。`internal/app/webapprove.go`: `ApproveVerified(ctx, []Shown, *WebProof)` (design.md 2.3 の 1〜4、`Who.By == web`)、`Approve` と同じ内側を使うように分ける (`approvals_decide.go` の `approveOne` に `approvedBy` を渡す)。`Prepare` は web の ctx でも通す
- [x] 1.6 `internal/store/outbox.go` の `saveOp` (#246 の `ErrApprovalUndecided` の隣)・`guardRows`: `Who.By == web` で `approval.Managing` の無い ctx の書き込みを `ErrWebWrite` で断る (封の時間切れは通す、design.md 2.1)。`internal/store/approvals_send.go` の `ApproveApproval` が `approved_by` に `user:web` を受ける (web の ctx だけ)。`internal/app/remote.go` の `approvalFree(ctx)` が `Who.By == web` も断る
- [x] 1.7 `internal/archtest`: design.md 2.1 の archtest の決まり (`Approve`・`Discard` は tui、`ApproveVerified`・`NewWebProof`・`NewChallenge` は webui、`Prepare` は tui と webui、`webauthn.Verify*` は webui、`audit.ByWeb` は webui と audit と store と app、webui が参照してよい app の口の絞り込み (design.md 2.1 の 3)、`approval.Managing` を付けるのは store の `approvals.go`・`approvals_send.go`・`outbox_send.go` だけ)。webui が無い間は、表に名前だけ入れて今の呼び出しが無いことを確かめる
- [x] 1.8 テスト: `webauthn` (design-web.md 9 章の 2 つ目)、`webcreds` (リンク・0644・他人の持ち物・HMAC 違い・消した鍵を `RaiseSignCount` で書き戻さない)、`ApproveVerified` (2 件を承認すると `user:web` で記録・署名が合い送られる、1 件の行を書き換えるとその 1 件だけ外れる、チャレンジ違い・使った proof・items に無い ID を断る、tui の ctx を断る、ファイルから消した鍵の `Result` を断る)、`Approve` を web の ctx で断る、web の ctx の書き込み (タスクの書き込み・`Discard`・直に書く道) の断り、web の ctx の `Prepare`・`List` (封の時間切れを含む) は断られない

## 2. TUI の passkey の登録

- [x] 2.1 `internal/app`: `WebRegistrar` のポート (`Start(ctx, registered) (WebRegistration, error)`、`WebRegistration` は URL・受け付けた鍵・取り消しの合図・`Close`)
- [x] 2.2 `internal/webui/guard.go` (新、yugao を写す): `gate` (`Host`・`/api/` の GET も含む CSRF と `Sec-Fetch-Site`・`POST` の `Origin`・`Content-Type`・CSP とヘッダー)。トークンとセッションの持ち主もここ (`issueToken(path)`・つなぎのページと `POST /api/session`: 有効なセッションがあれば結ぶ・無ければ作る、トークン 60 秒・パスに結ぶ・未使用 16、セッション 16 を最後に使った順で捨てる、design-web.md 3 章)。`listenLoopback` (同じポートで `127.0.0.1` と `::1` の両方を取れたときだけ。`EADDRINUSE` は 5 回までやり直す)
- [x] 2.3 `internal/webui/register.go` (新、yugao を写す): `Registrar` (`app.WebRegistrar` を満たす)・`postBegin`・`postCreate`・`postProof`・割り込みの取り消し。`assets/register.html`・`register.js` (`navigator.webdriver`)
- [x] 2.4 `internal/browser`: `OpenLoopback(url)` (`http://localhost:<port>/` で始まる URL だけ)
- [x] 2.5 `internal/tui`: outbox の画面 (`write.go` の `overlayOutbox`) の承認待ちの段の `P`、passkey の画面 (`webkeys.go` 新: 一覧・`a`・`x`・登録の途中と `y`/`n`、design-web.md 5 章)。`tui.Deps` に `WebRegistrar`・`WebCredentials`。`internal/cli/tui.go` で `wire` から渡す。登録の前に `approvalkey.New` で `approval.key` を用意する
- [x] 2.6 テスト: `gate` (design-web.md 9 章の 1 つ目、`[::1]:P` を先に取られた場合を含む)、登録 (偽の認証器で create → get、保存は `y` のときだけ)、割り込み (トークンの 2 回目・Cookie なし・2 つ目の登録) で取り消し、`n` で捨てる、無効のときの文

## 3. `asagao web` と承認

- [ ] 3.1 `internal/webui/server.go` (新): `Options` (`Approvals`・`WebCredentials`・`Push`・`Lang`・時計・乱数)・`Start`・`IssueURL(path)` (2.2 の `issueToken` を使う)・15 分で止まる (`touch`。一覧の取り直しは数えない)・スキーマの版を見て止まる
- [ ] 3.2 `internal/webui/screens.go` (新): `GET /api/approvals`・`POST /api/screens` (`Prepare`・画面 id に結ぶ 4 つ・`webScreenDigest`、1 秒に 2 回まで、design.md 2.2)、見えない文字の形 (#246 段 2b で TUI の中身の画面 (`internal/tui/approval.go`) に置いた `⟨U+…⟩` の形にする関数を `internal/ui/format` に移して使う)
- [ ] 3.3 `internal/webui/approve.go` (新): `postBegin`・`postFinish`・`postCancel`・`getResults` (design.md 2.3、design-web.md 6 章)。begin の読み直しは 1 件ずつ・30 秒まで。結果は begin したセッションだけ。承認の後の push はサーバーの ctx で、#246 段 2b の TUI が承認の後に呼ぶのと同じ app の push の口を使う。audit に 1 行 (design.md 2.3 の記録。書き込みの記録の今の書き方 (`internal/audit` の `Record`) に `tool: approve` の行を足す)
- [ ] 3.4 `internal/webui/assets/` (新): `index.html`・`app.js`・`app.css` (一覧・中身・`<dialog>`、`textContent` だけ)
- [ ] 3.5 `internal/cli/web.go` (新): `web [--print-url]` と隠しの `--serve`。起動の条件 (design.md 1 章の 1〜4、終了コード 2)、`startAudit` を通さない。`internal/wire`: `OpenWeb` (webui の `Options` を組む)
- [ ] 3.6 テスト: 受け入れ条件 1・2・3・4 (design-web.md 9 章の 1〜3 つ目)。開いていない承認の begin を断る、TUI が先に承認したものが外れる、本文 64 KiB 超を断る、15 分で止まる (時計を差し替える)

## 4. `web open`・ソケット・`web_path`・文書

- [ ] 4.1 `internal/xdg/xdg.go`: `RuntimeDir()`・`StateDir()` (design-web.md 4.1)
- [ ] 4.2 `internal/webctl` (新、アダプター): `Dir()` (フォルダの確かめ)・`Lock()` (`web.lock`)・`Listen(handler)` (`web.sock`、0600、相手の uid)・`RequestURL(path)`・`Spawn()` (`os.Executable` を `web --serve` で裏に、`Setsid`)。archtest の `os/exec` の許しに `webctl` を足す
- [ ] 4.3 `internal/webui/server.go`: `webctl.Listen` で `IssueURL` を返す。`internal/cli/web.go`: `web open [<approval_id>] [--print-url]` (design-web.md 4.3)、動いているときの `asagao web` は `web open` と同じ。開く関数・起動の関数は差し替えられる変数
- [ ] 4.4 `internal/readmodel/approval.go`: `ApprovalItem`・`ApprovalDetail` の `WebPath` (`web_path`、承認できる状態だけ)。`internal/store/approvals.go` の `ListApprovals`・`GetApproval` か `app` の `List`・`Show` で埋める
- [ ] 4.5 文書 (design-web.md 8 章、英語版も)
- [ ] 4.6 テスト: 受け入れ条件 5・6・7・8 (design-web.md 9 章の 4〜6 つ目)。`approval list --json` と `list_approvals` の `web_path`

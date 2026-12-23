# タスク

利用者の確認 (APPROVED) の後に実装する。6 段で、1 段 = 1 人の担当 = 1 つの PR。順は 1 → 2 → 3 → 4 → 5 → 6。ブランチは `chrome-extension-view-<段>`。

全部の段に共通:

- 読むのは、段に書いた章だけ。
- テストは変えたパッケージの関係するものだけを `go test -race`。store のテストは `storefile`。`gofmt`、`go build ./... && go vet ./...`。拡張を変えたら `npm run -s ext:test`。
- 実機で確かめるときは、`XDG_DATA_HOME`・`XDG_CONFIG_HOME` を一時フォルダに向け、作り物の store を使う。`install` には必ず `--browser chrome-for-testing` を付け、終わったら `uninstall` する (ふだんの Chrome の設定を書き換えないため)。本物の `store.db` をブランチのビルドで開かない。Asana には書かない。
- 文書は段 6 にまとめる。文書と実装を照合するテストが落ちる表だけは、その段で直す (英語版も)。
- 段ごとにテストとレビューの両方を呼び、レビューにはセキュリティの観点を入れる。
- **段 6 が終わるまでリリースしない** (拡張だけ、受け口だけでは使えないため)。

## 1. 受け口の土台 (design.md 0・1・3・7.2 章、design-read.md 4・5 章)

- [ ] 1.1 `internal/store/open_readonly.go` (新規): `OpenReadOnly`、`ErrOlderSchema`。テスト: 無いファイルを作らない、古い・新しい版で移行しない、書き込みが全部断られる、別の接続が書いている間も読める、termsafe を通る
- [ ] 1.2 `internal/wire/wire.go`: `OpenStoreReadOnly`。`internal/cli/root.go` の `Wiring`・`openReadOnly`、`cmd/asagao/main.go` の `wiring`
- [ ] 1.3 `internal/chromehost/` (新規): `frame.go` (`readMessage`・`writeMessage`、8 KiB と 1,000,000 バイト)、`host.go` (`Serve`、命令の表、`v`・`id`・`lang` の検査、10 秒の打ち切り)、`errors.go` (エラーの種類)、`reader.go` (`Reader`)、`poll.go` (`hello`・`poll`、あなたの番の数え方)
- [ ] 1.4 `internal/domain/agentwatch`: `Unseen` を `internal/tui/askwatch.go` の `unseenEnd` から移す
- [ ] 1.5 `internal/cli/chrome.go` (新規): `chromeCmd` と、Hidden の `chrome host` (origin の確かめ、`DisableFlagParsing`)。`root.go` の `newRoot` と `PersistentPreRunE`。`audit.go` の `longRunning`
- [ ] 1.6 `internal/archtest`: `rules_test.go` の表、`chromehost` が使えないもの (design.md 7.2)。ADR 0013、`docs/design/architecture.md`、`CLAUDE.md` のパッケージの表
- [ ] 1.7 テスト: 壊れた長さ・途中で切れた入力・大きすぎる入力・余りの文字・知らない命令と版、標準出力にメッセージのほかが混ざらない、origin 違いで何も読まない、動いている間の移行、承認を積む → `poll` → 閉じる → `poll` で `rev` と件数が変わる、返事待ちと頼みごとの数が TUI と同じ

## 2. つなぐ・外すと、拡張の骨組み (design.md 2・7.3・9 章、design-panel.md 1 章)

- [ ] 2.1 鍵の組を作り、公開鍵を `extension/manifest.json` の `key` に、ID を `chromehost.ExtensionID` に書く。秘密鍵は残さない。Go のテストで照合
- [ ] 2.2 `internal/chromesetup/` (新規): `paths.go` (ブラウザごとの場所)、`target.go` (更新しても動くパス)、`install.go` (`Install`・`Uninstall`・`Status`、スクリプトの引用)、`embed.go` (同梱とハッシュ)
- [ ] 2.3 `internal/cli/chrome.go`: `install`・`uninstall`・`status` と `--browser`。文は `text_chrome.go`
- [ ] 2.4 `extension/` の骨組み: `manifest.json`、`sw.js`、`host.js`、`panel.html`・`panel.js` (つながったかだけを出す)、`setup.html`、`_locales`、`build.js`
- [ ] 2.5 `exttest/`、`package.json` の `ext:test`、`.github/workflows/ci.yml` の job `extension` と `paths`。manifest の権限・CSP・使ってはいけない書き方の Go のテスト
- [ ] 2.6 **実機の確認**: design.md 9 章の表を全部、macOS で (Linux は CI で `install` の場所だけ)。1 回の `poll` の時間と CPU も測る。結果で design.md と 9 章を直し、「未確認」を消す。使う人の動きが変わる違いは、リーダーに知らせる
- [ ] 2.7 テスト: `'` や空白のあるパス、リンク・他人の書けるフォルダ、2 度の `install`、途中の失敗、`Caskroom`・`go run` の断り、`uninstall` がほかのファイルに触らない

## 3. 中身を読む命令 (design.md 3.2〜3.5 章、design-read.md 5 章)

- [ ] 3.1 `internal/chromehost/page.go`: `page` (`commitref` で読む、タスク・プロジェクト・`none`)
- [ ] 3.2 `internal/chromehost/local.go`: `local`・`project`・`task`
- [ ] 3.3 `internal/chromehost/queue.go`: `queue`・`answer`。件数は `poll` と同じ関数で数える。`internal/app/agentchat.go` の `AgentChats.Get` が `ErrNotFound` を包むように直す
- [ ] 3.4 `internal/chromehost/views.go`: 返す型と切り詰め (3.4 の表)
- [ ] 3.5 `internal/chromehost/testdata/`: 命令ごとの答えの見本。Go のテストが作り、段 4・5 の Node のテストが読む (形のずれに気づくため)
- [ ] 3.6 テスト: 上限の最悪の場合が 1,000,000 バイトに収まる、見張りの id・パス・トークンがどこにも出ない、全部の命令の前後で store が変わらない、手元に無いタスクにローカルのものが付いている、GitHub を使わない設定、`desk:` でない gid

## 4. パネル: このページと、隠す (design-panel.md 2.1・2.2・4・5・6 章)

- [ ] 4.1 `extension/lib.js`・`views.js`・`style.css`: タスク・プロジェクトの画面、相対の時刻、写すコマンド、明・暗
- [ ] 4.2 `extension/panel.js`: 今のページを見る、`connectNative` と 2 秒の `poll`、古い答えを捨てる、つなぎ直し (5 章)
- [ ] 4.3 状態の表 (5 章) の全部の画面
- [ ] 4.4 隠す・もう一度出す (6 章)。`panel.js`・`sw.js`
- [ ] 4.5 テスト: design-panel.md 7 章のうち、ここまでの画面。作り物の store でカンプの Main・project・states と照合

## 5. パネル: ローカル・あなたの番・件数・設定 (design-panel.md 2.3〜2.5・3・4 章)

- [ ] 5.1 `extension/views.js`・`panel.js`: ローカル、ローカルのタスク、あなたの番、答え。Asana のタブを移す
- [ ] 5.2 `extension/sw.js`: アラーム、件数、失敗のときの間隔、「隠す」との順
- [ ] 5.3 `extension/options.html`・`setup.html`・`pages.js`、ショートカット
- [ ] 5.4 テスト: design-panel.md 7 章の残り。カンプの local・queue・setup・options と照合

## 6. 文書と仕上げ (design.md 8 章)

- [ ] 6.1 `docs/chrome.md` (新規) と design.md 8 章の文書、`docs/en/`、`README.ja.md`・`README.md`。画面の絵は作り物のデータで撮る
- [ ] 6.2 通しの確認: 入れる → 見る → 隠す → `install` し直して読み込み直す → 外す
- [ ] 6.3 archive (`OPENSPEC_TELEMETRY=0 openspec archive chrome-extension-view -y`)、`chrome-extension`・`store-lifecycle` の `## Purpose`、`npm run spec:index` を、実装とは別のコミットにする

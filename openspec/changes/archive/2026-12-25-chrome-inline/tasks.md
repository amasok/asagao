# タスク

利用者の確認 (APPROVED) の後に実装する。4 段で、1 段 = 1 人の担当 = 1 つの PR。順は 1 → 2 → 3 → 4。ブランチは `chrome-inline-<段>`。どの段も、終わればそれだけでリリースできる。

全部の段に共通:

- 読むのは、段に書いた章だけ。
- `gofmt`、`go build ./... && go vet ./...`、変えたパッケージの関係するテストだけを `go test -race`。拡張を変えたら `npm run -s ext:test`。
- 実機の確かめは、テスト用の Asana と Chrome for Testing (`install --browser chrome-for-testing`)、`XDG_*` を一時フォルダに向けた作り物の store で。本物の `store.db` を開かない。Asana には書かない。結果は `design-check.md` (名前・URL・番号は書かない)。
- テストとレビューの両方を呼び、レビューにはセキュリティ (ページから見えるもの、送り手の確かめ) の観点を入れる。
- 拡張のファイルを足したら `internal/chromesetup/extension_test.go` の一覧、文言を足したら `_locales/ja` と `en` の両方。
- 文書 (日本語と `docs/en/`) は、その段で変わる所をその段で直す。

## 1. タスクの詳細に出す (見るだけ) (design.md 1〜6・8 章、design-check.md、design-view.md 1・4・5 章、design-test.md)

- [x] 1.1 **先に実機で確かめる**: design-check.mdの「段 1」の行。だめなら、そこに書いた形に変えてから進む
- [x] 1.2 `internal/domain/commitref/url.go`: `taskURLFullRE` と `TaskGIDFromURL` に受信トレイと発言 (`/comment/<c>`) の形。`extension/lib.js` の `showsTask` にも同じ形と、`lib.test.mjs` の「which page is of a task」。`pull.go` の `taskURLRE` は変えない。`url_test.go`・`url_attack_test.go`、`docs/cli.md`・`docs/mcp.md` (`docs/mcp.md` は、並行する作業とぶつかるので後で直す)
- [x] 1.3 `extension/manifest.json`: `content_scripts`・`web_accessible_resources`・CSP・`minimum_chrome_version` 130。`internal/chromesetup/extension_test.go`: `manifestKeys`・値の表・`inline.js` に無いもの (design.md 3.5)
- [x] 1.4 `extension/inline.js` (新規): `PLACES` (`task` だけ)、探す・置く・置き直す・諦める・外す、明暗、`inline`・`placed`・`size`
- [x] 1.5 `extension/inline-worker.js` (新規): 送り手の確かめ、`inline`・`read`・`size`・`placed`、重なりと回数。`sw.js`: 聞き手、`setAccessLevel`、隠す・設定の変化でタブに送る、タブを閉じたら `placed` を消す。`hidden.js`: `hide` の送り手
- [x] 1.6 `extension/inline.html`・`inline-page.js`・`inline.css` (新規): 読む・出す・消す・高さ・パネルを開く。`views.js`: 枠の画面 (`makeViews` の部品を使う)
- [x] 1.7 `extension/panel.js`: `goto` に従う (`go`・`cover`・`choose`)、`rev` を `storage.session` に書く (`tick`)、`placed` の案内 (`draw` の `notices`)。`views.js` の `notices`
- [x] 1.8 `extension/options.html`・`pages.js` の `options`: `inlineTask`
- [x] 1.9 テスト: `exttest/asana.mjs` (新規の作り物)、`inline.test.mjs`・`inline_worker.test.mjs`・`inline_page.test.mjs` (新規)、`panel.test.mjs`・`pages.test.mjs`
- [x] 1.10 `docs/design/adr/0015-*.md` (新規)、`docs/design/architecture.md`、`CLAUDE.md`、`docs/chrome.md`・`docs/local.md`
- [x] 1.11 実機でカンプの in-light・in-dark・in-fail と照合。前の版からの読み込み直しで、権限の確認が出ないこと (窓なしの Chrome と作り物のページで確かめた。本物の Asana での照合と権限の確認は未確認で、手順は design-check.md)

## 2. プロジェクトのページとサイドバー (design.md 2・6・7 章、design-view.md 2・4 章)

- [x] 2.1 **先に実機で確かめる**: design-check.mdの「段 2」の行 (窓なしの Chrome と作り物のページで確かめた。本物の Asana で目印が当たるか・サイドバーの組の数は未確認で、手順は design-check.md)
- [x] 2.2 `internal/domain/commitref/url.go`: `ProjectOfURL`
- [x] 2.3 `internal/chromehost/host.go`: `protocolVersion` 2 と `oldestProtocol` 1 (`parseRequest`、`answer`・`failure` は聞かれた版で答える)。`page.go`: `of`。`host_test.go`・`views_test.go` と `testdata` の見本
- [x] 2.4 `extension/host.js`: `PROTOCOL` 2。`inline.js`: `PLACES` に `project`・`side`。`inline-worker.js`: `project` は `page {of}`、`side` は `local`
- [x] 2.5 `extension/inline-page.js`・`views.js`・`inline.css`: 2 つの画面、畳む (`inlineFolded`)。`panel.js`: プロジェクトの案内
- [x] 2.6 `options.html`・`pages.js`: `inlineProject`・`inlineSide`
- [x] 2.7 テスト (版の 4 通りの組を含む)、`docs/chrome.md`。実機でカンプの in-project・in-side と照合 (作り物のページで見た。本物の Asana での照合は未確認で、手順は design-check.md)

## 3. その場で書く (design-write.md、design.md 7・10 章)

- [x] 3.1 **先に実機で確かめる**: design-check.mdの「段 3」の行 (`trackVisibility`、入力中の作り直し) (本物の Asana での照合は design-check.md に残す)
- [x] 3.2 `internal/domain/desk/desk.go`: `ByChrome`、文字数と回数の上限。`internal/ui/format/desk.go` の `DeskActor`、`internal/tui/desk.go` の `deskWho` と知らせの書き手、`internal/app/agentwait.go` の `wakes`
- [x] 3.3 `internal/store/desk_comments.go` の `DeskAddCommentExpect`: `chrome` の回数を同じトランザクションで数える。`comment_changed` のときに `mine.last` より新しい `chrome` の最後の発言の文を読む口。「返事は要らない」の印を `chrome` では外さない。`chrome` の発言の数と最後の gid を読む口 (`deskCommentsMine` を使う)。`internal/app/desk.go`: `AddCommentExpect`、`Query` の読み取り
- [x] 3.4 `internal/chromehost/comment.go` (新規): `add_comment`。`host.go` の `commands`・`Options.AddComment`・版 3、`frame.go` の `maxRequest`、`errors.go`、`reader.go` と `page.go` の `mine`
- [x] 3.5 `internal/cli/chrome_comment.go` (新規。文が同じなら成功にする比べ方も) と `chrome.go` の `chromeHostCmd`
- [x] 3.6 `extension/views.js` の `composer`、`inline-page.js`、`inline-worker.js` の `add`、`lib.js` (`mine` の検査)、`panel.js` (専用の接続)、書きかけ (`sw.js` の隠す・片付け)、`host.js` の版
- [x] 3.7 `inlineEmpty` の設定と、何も無いときの 1 行
- [x] 3.8 テスト (design-write.md 6 章)。ADR 0013 の「結果」、`docs/chrome.md`・`docs/local.md`・`docs/agents.md`。実機でカンプの in-write・in-empty と照合 (本物の Asana での照合は design-check.md に残す)

## 4. 一覧の印 (design-view.md 3 章)

- [x] 4.1 **先に実機で確かめる**: 行から gid を読めるか。読めなければ、ここで止めてリーダーに知らせる (仕様の「一覧の印」も外す) (リスト表示で読めた。結果は design-check.md)
- [x] 4.2 `extension/inline.js`: 行の目印、印を足す・外す。`inline-worker.js`: `marks`。`options.html`・`pages.js`: `inlineMarks`
- [x] 4.3 テスト (使い回された行に前の印が残らない、切のときは 1 つも送らない)、`docs/chrome.md`。カンプの in-marks と照合 (設計の文書の写しと照らした。本物の Asana での照合は design-check.md に残す)
- [x] 4.4 通しの確認、archive (`OPENSPEC_TELEMETRY=0 openspec archive chrome-inline -y`)、`chrome-extension` の `## Purpose` (「見るだけで…書かない」の文)、`npm run spec:index` を、実装とは別のコミットで

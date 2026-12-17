# タスク

設計のレビューと利用者の確認の後に実装する。3 段階 (ブランチ `tui-charm-1`・`tui-charm-2`・`tui-charm-3`)。段階ごとに担当が替わるので、各段階は design.md と、その段階の design-<段階>.md (段階 1 は design-diff.md も) だけを読めば進められるようにしてある。変えたパッケージの `go test -race` と `go build ./... && go vet ./...`、`gofmt -l ./cmd ./internal` が空になる単位でコミットする。新しい文言は `internal/i18n` の組 (日本語と英語) で書く。Asana から来た文字列は今と同じく `visible`・termsafe を通す。

## 1. 差分の部品と、承認待ちの画面を上下に分ける (design.md 1 章・1.1・1.2、design-1.md、design-diff.md)

- [x] 1.1 `internal/textdiff/` (新): `Chars`・`Lines`・`Count`・`Op`・`Span`・`Line` (design-diff.md 4.1)。`myers.go` (頭とお尻を除く・D で打ち切る Myers)、`cleanup.go` (近い編集をまとめる・消すを先に)、上限の定数と歩数の予算 `Budget` (design-diff.md 4.3)。書記素は `clipperhouse/uax29/v2/graphemes`
- [x] 1.2 `go.mod`: `github.com/clipperhouse/uax29/v2` を直接の依存に上げる (新しいモジュールは増えない。コミットメッセージに理由)。`internal/archtest/rules_test.go` の `layers` (layerAdapter)・`entryAdapters`・`external["github.com/clipperhouse/uax29/v2"]` に `internal/textdiff` を足す。docs/design/architecture.md の表と CLAUDE.md のパッケージの表に 1 行
- [x] 1.3 `internal/tui/styles.go` `newStyles`: `itemBg`・`itemSelBg`・`itemBlurBg`・`itemBar`・`diffDelLine`・`diffDelWord`・`diffAddLine`・`diffAddWord` (design.md 1.1)
- [x] 1.4 `internal/tui/item.go` (新): `itemState`・`renderItem(lines, w, st)` (先に `Truncate`)・`refillBackground` (背景を消す SGR の後ろに付け直す)・`chip(text, kind)` (design.md 1 章・1.2)、`m.noColor` のときの `│`/`┃` と太字 (design.md 2 章)
- [x] 1.5 `internal/tui/approvaldiff.go` (新): `changeLines` (短い欄の「前 → 後」・長い欄の行の差分・欄の名前の列 8/6 マス・`（なし）`・折り返しは先に割って後で色・続きの行にも `-`/`+`・色の無い端末の `[-…-]{+…+}` と、対のどちらかに印が含まれるときの扱い・`→` を含む短い欄は 2 行)。差分は `Prepare` と同じ Cmd で作って `approvalView` に覚え、描くたびに計算しない (design-diff.md 4.3・4.4)
- [x] 1.6 `internal/tui/approval.go`:
  - `approvalUI` に `previews map[string]*approvalView` (読んだときの一覧の指紋と状態と時刻も)・`previewSeq`・読み込み中の印・`armed`・`listTop`。`approvalPreparedMsg` に `preview bool` (design-1.md 3.2)
  - 中身の行の関数 (`approvalScreenLines`・`approvalEntryLines`・`fieldChanges`・`fieldLines`・`bodyLines`・`genericLines`・`person`・`personValue`・`payloadValue`) に `*approvalView` を渡し、`m.apv.screen` を見ない。下の中身の `Prepare` の Cmd も `asanaNames`・`Names` を読む (design-1.md 3.2)
  - 読むきっかけ (開いたとき・`tab`・読み直し・承認と破棄の後・中身が変わったとき・高さが 20 以上になったとき) と 150 ミリ秒の間引き、同時に 1 件 (design-1.md 3.2)
  - カーソルを ID で追う、`armed`、5 分より古い中身は読み直す (design-1.md 3.3)
  - `handleApprovalKey`: `J`/`K`・ページ送りを下の中身に、`enter` は覚えた中身を全画面に、`a` (design-1.md 3.1・3.3)。全画面 (`handleApprovalScreenKey`) の `J`/`K`
  - `approvalListLines` を A5 の件 (2 行・1 行の形、`●`、状態の札、保留・失敗のわけ) に、`showApprovalCursor` を件の高さで (design-1.md 1 章・2 章)
  - `onApprovalsLoaded` で、一覧の指紋か状態が覚えた値と変わった件の中身を忘れる。`onApproved` を下の中身からの承認に対応させる
  - `renderApprovalScreen`・`approvalScreenLines` が `changeLines` を使う。`fieldLines`・`bodyLines` (前のあるもの) を置き換える
- [x] 1.7 `internal/tui/write.go`: `renderOutbox` を `approvalSplit(termH, overlayH, items)` (純粋な関数) で上下に分ける。`outboxLines` の承認待ちの段の頭の案内 (`tApvListKeys`) をやめる (design-1.md 2 章)
- [x] 1.8 `internal/tui/keymap.go` `footerHints`: 承認待ちの段の案内 (`P passkey` を含む)。`internal/tui/view.go` `renderFooter`・`fitFooter`: 全部の画面の案内を ` • ` 区切りに (design-1.md 3.1、design-2.md 5 章)
- [x] 1.9 `internal/tui/text_approval.go`: 新しい文言 (design-1.md 5 章)
- [x] 1.10 テスト:
  - `internal/textdiff`: 名前の例 (「ボタン」→「ログイン画面」が細切れにならない)、結合文字・絵文字の ZWJ・国旗・全角を割らない、空・同じ・全部違う、6 割の境目、上限ちょうど・1 つ超え (`Chars` 2,000 書記素・D 256、`Lines` 5,000 行・256 KiB・D 512)、10 万字の 1 行と 5,000 行の全部違う文で歩数が予算を超えない (時間では確かめない)、性質のテスト (Equal+Delete が a、Equal+Insert が b)
  - `approvalSplit`: 高さ 18・20・24・29・30・32・39・40・60、件が 0・1・2・10、下が 8 行に満たないときの段の落とし方
  - TUI: 高さ 32 と 24 と 18 の画面 (上の件の行数・下の中身の有無)、下の中身に書き手・タスク名と gid・警告・指紋の行が全画面と同じく出る、ほかの承認が名前を変えようとしているタスクで下の中身に Asana の名前が出る、読むきっかけごとに読み込みが止まらない、読み直しで件がずれたときに 1 回の `a` で承認されない (`armed`)、5 分より古い中身、色の無い端末で足した行の続きの行に `+` が付く、`j` を続けて押したときに `Prepare` が最後の件の 1 回だけ (偽の `Approvals` で数える)、読み終える前に動いたとき、`J`/`K` とページ送り、`enter` が読み直さない、`a` (選んだ件なし・読み込み中・エラー・中身が変わった・2 回押し)、`space` で選んだ件があるときの `a` は今の流れ、色の無い端末の差分の印と印をまねた値、`U+202E`・ESC を含む値、5,001 行の説明で止まらない

## 2. 一覧の件の見た目 (design.md 1.2・2 章・3 章、design-2.md)

- [x] 2.1 `internal/ui/format/format.go`: `TaskBadgeParts(l, t) []string` (角括弧なし)。`TaskBadges` は CLI のために今のまま (design-2.md 7 章)
- [x] 2.2 `internal/tui/item.go`: `taskChips(t)` (`chip` は段階 1 で作った) (要承認・承認待ち・PR 要修正・返事待ちの順。色の無い端末は角括弧) (design.md 1.2)
- [x] 2.3 `internal/tui/view.go`: `taskItemLines` (1 行目と 2 行目、design-2.md 2 章)、`taskLineCols` (1 行の表示) と名前の後の印の組み立てを共通に、`listLines` (2 行の件・見出しの前の空行・「↓ あと N 件」・入りきらない件を描かない)、`rowLines`・`listRowsFit`・`listBodyHeight`・`ensureListVisible` (`listHeight` は変えない)、`deskTaskRight` と注記を 2 行目に、タイムラインと高さ 12 行未満は 1 行の表示、タスクの件で `highlight` を使わない (design-2.md 3 章)
- [x] 2.4 `internal/tui/listcols.go`: 2 行目の並びに使う値の列、`listColsCache` の鍵に表示の形
- [x] 2.5 `internal/tui/marks.go`: 一覧の `⏳` をやめる (ほかで使っていれば残す)
- [x] 2.6 `internal/tui/model.go`: ページ送りを `listRowsFit` に
- [x] 2.7 `internal/tui/layout.go`・`keymap.go`: `layoutState.ListLines`、`list_lines` の操作 (`'`、ctxList)、space メニューの「表示」と docs/tui.md・docs/en/tui.md の space メニューの表 (`TestSpaceMenuInDocs`)、一覧の `footerHints` に `' 1 行にする`/`' 2 行にする` (design-2.md 4 章)
- [x] 2.8 文言 (`text_view.go` ほか): 「↓ あと N 件」・「1 行にする」「2 行にする」と知らせ・札の言葉
- [x] 2.9 テスト: マイタスク・プロジェクト (列のある・無い)・検索・GitHub の Project の Item・ローカルのタスクの 2 行、選んだ件とフォーカスの無いときの縦棒と背景 (明るい端末と暗い端末)、札の順と 2 つ目以降、期日の色 (今日・期限切れ・明日)、選んだ件の上の色、スクロール (件の途中で切れない・見出しの固定・ページ送り・件と見出しの間の空行が 1 つ)、期日を外したプロジェクトのリストで 2 行目に期日が出ない、`'` の切り替えと `layout.json`、ボードの `'` と別、タイムラインは 1 行、高さ 11 と 12、色の無い端末 (`│`/`┃`・太字・`[要承認]`)、幅 60 と 100、今の一覧の見た目のテスト (`boardcolors_list_test.go` など) を新しい形に直す

## 3. ほかの画面と文書 (design-3.md)

- [ ] 3.1 `internal/ui/format/format.go`: `ConflictValue`・`ConflictValues`、`ConflictLines` をそれで作る (出力は今と同じ) (design-3.md 1.2)
- [ ] 3.2 `internal/tui/write.go`: `outboxLines` の未送信の段を A5 の件に (札・2 行目・競合と失敗の 3 行目・頭の件数の行・捨てた変更は背景なし)、`outboxCursorLine`・`showOpCursor` を件の高さで (design-3.md 1.1)
- [ ] 3.3 `internal/tui/approvaldiff.go`: 競合の値の色分け `conflictLine` (design-3.md 1.1)
- [ ] 3.4 `internal/tui/inbox.go` `notificationLine`・`awaiting.go` `awaitingLine`・`desk.go` `deskActivityLine`・`anchor.go` `anchorLine`・`chatlist.go` `renderChatList`、`view.go` `rowLines` (design-3.md 2 章)
- [ ] 3.5 `internal/tui/keymap.go`: 未送信の段の `footerHints`
- [ ] 3.6 文書: `docs/tui.md`・`docs/en/tui.md` (design-3.md 3 章)。同じコミットで両方
- [ ] 3.7 テスト: 未送信・送っている途中・競合 (Asana と GitHub)・失敗・照合中の件、競合の値の色分けと色の無い端末、捨てた変更、カーソルの行とスクロール、受信トレイ・返事待ち・ローカルの動き・進み具合・会話の一覧の選んだ行、`ConflictLines` の出力が変わらないこと、文書と実装の照合のテスト
- [ ] 3.8 archive (asagao-coder の進め方 6.): `openspec archive tui-charm -y`、触った領域 (`tui-layout`・`write-approval`) の Purpose の見直し、`npm run spec:index`

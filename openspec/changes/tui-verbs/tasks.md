# タスク

利用者の確認 (APPROVED) の後に実装する。5 段で、1 段 = 1 人の担当 = 1 つの PR。順は 1 → 2 → 3 → 4 → 5 (どの段も `keymap.go`・`view.go` と文言のファイルに触るので、並行させない)。

全部の段に共通:

- **読むもの**: `design.md`、担当の `design-<n>.md`、`design-keys.md` と `design-screens.md` の要る表だけ。ほかの段のファイルは読まなくてよい。
- **カンプ**: 利用者が承認したデザインカンプの、書いてある番号の板。場所はリーダーが渡す。リポジトリには書かない。
- **main が使える**: 段階 5 までは既定が `classic`。取り込むたびに、今までのキーで全部の操作ができる。
- **テスト**: 変えたパッケージの関係するテストだけを `go test -race`。`go build ./... && go vet ./...`、`gofmt`。全体は CI。直接の書き込みは偽の Asana で数える。
- **照合**: 段の最後に、書いてある板と描いた画面を 1 枚ずつ並べ、「板の行 / 描いた行 / 違い / 理由 (design.md 9 章の番号か、直した)」の差分表を作り、PR に載せる。幅は 160 桁と 90 桁、`verbs`、日本語。英語は文字が切れないことを見る。理由の無い違いは直す。レビューの人にも、同じ板の番号を渡して照合を頼む。
- 文書 (`docs/`) は段 5 にまとめる。段 1〜4 では書かない (既定のキーが変わらないため)。ただし、文書とコードを照合するテスト (`TestSpaceMenuInDocs`・`marks_test.go`) が見ている表は、その段で直す。画面 (詳細と `!` のタブなど) は段 1〜4 でも `classic` で変わるので、**段 5 が終わるまでリリースしない**。

## 1. 土台と書く窓 (design-1.md。約 3,000 行)

板: 0-2・0-3・2-2・2-5・9-2・9-3・9-4・9-5 (9-flow・2-flow の、この板の間の矢印も)

- [x] 1.1 `internal/settings/settings.go`: `UIConfig.Keymap` と `KeymapName()`。`internal/config/config.go` の `validate` に値の検査。既定は `classic`
- [x] 1.2 `internal/tui/keymap.go`: `keySet`、`action.classic`・`action.verbs`、`actionsFor(keymap)`。`withBindings`・`lateDefaultKeys`・`boundElsewhere`・`KeyConflicts`・`keysShared`・`available`・`runShortcut`・`runMenuKey` をキー集ごとに (design.md 2・3 章)。今の操作名は全部残す
- [x] 1.3 `internal/tui/screenkeys.go` (新規): 画面 → 命令 → キーの表と `commandFor(screen, key)`。`handleOutboxKey`・`handleApprovalsKey`・`handleApprovalEditKey`・`handleAnchorKey`・`handleAskKey`・`handleBoardKey`・タイムラインとカレンダーのキーの頭で命令に直す。この段では `verbs` の列を空にし、動きを変えない
- [x] 1.4 `internal/tui/window.go` (新規): `window` と `renderWindow` (重ねる・幅・低い端末・送る・検索)、確かめを開いてから 0.4 秒の守り (`deps.Now`)。`model.go` の `handleKey`、`view.go` の `render` につなぐ。書きかけの判定 (`start.go`) に窓を入れる
- [x] 1.5 `space` の窓: `keymap.go` の `menuPages`・`menuLayout` を `verbs` では 4 組と「名前で探す」に
- [x] 1.6 ヘルプの 3 つのタブ (`view.go` の `renderHelp`) と、キーの設定 (`space k`)
- [x] 1.7 足す窓: `write.go` の `writeKey`・`handlePromptKey`・`createTask`、`quickadd.go`、`subtasks.go` の `createSubtask`。下見は同じ読み方の関数から
- [x] 1.8 コメントの書く窓: `write.go` (送り先・改行・候補)、`anchor.go` の `addAnchorComment` へ
- [x] 1.9 狭い端末の頭の行と `esc` (`view.go` の `renderHeader`・`fitFooter`、`model.go` の `back`)。案内を 6 個と 4 個までにする仕組み (`footerHints`)
- [x] 1.10 `internal/cli/tui.go`: `keysCmd` にキー集の列、キーを失った操作の知らせ
- [x] 1.11 テスト: `TestVerbKeysUnique`・`TestEveryOldKeyHasAHome` (まだ無い行き先は「段 n」と表に書いて飛ばし、段が進むたびに消す)、`[keys]` の 7 例 (design.md 3.1) と、今までに起動できた設定が両方のキー集で起動すること、窓の幅 160・90・50 と高さ 40・20・12、`enter` の連打、足す窓で 2 件続けて足す、⌂ で打った文が Asana に行かない、書く窓で貼った改行で送らない、`shift+enter` と `ctrl+j`
- [x] 1.12 板 0-2・0-3・2-2・2-5・9-2・9-3・9-4・9-5 と描いた画面の照合と差分表

終わり: `classic` で今あるテストが全部通り (描き方の変わったヘルプ・書く窓を除く)、`verbs` で足す・コメント・`space`・ヘルプが板のとおりに動く。

## 2. カーソルの下のものに効く動詞 (design-2.md。約 3,000 行)

**段 1 からの申し送り**

- 窓は `window.go`: 大きさは `windowSize`、枠は `box`、重ねるのは `layWindow`、タブは `tabLine`、送るのは `scrolled`、行は `windowRow` と `windowRowLine`。書く窓は `writewindow.go`
- 操作に `verbs` のキーを付けるのは `verbkeys.go` の `verbHomes` (キー・`space` の組・`moved`)。足すと `space` とヘルプの「そのほか（今までのキーのまま）」から消える。同時に `verbs_test.go` の `waitsFor` から外す (外さないと `TestEveryOldKeyHasAHome` が落ちる)
- 画面の中だけのキーは `screenkeys.go` の `screenKeys` の `verbs` の列。「この画面」のヘルプは `help.go` の `helpVerbs`、下の案内は `verbhints.go` の `verbHints`
- 確かめは、`picker` に「やめる」の行 (`tPickCancel`) か本文があれば、開いて 0.4 秒の `enter` `y` を捨てる (`confirming`)。ほかの形の確かめを作るなら `confirming` に足す
- `[keys]` は `verbs` でいつも勝つ。`classic` は今までの `lateDefaultKeys` のまま
- 照合: `ASAGAO_DUMP_SCREENS=<dir> go test ./internal/tui -run DumpBoard`。データは `boardStore`、画面は `TestDumpBoardScreens` の表に足す

板: 1-1 (案内と右上の数だけ)・2-1 (案内と題だけ。詳細のタブは段 4)・2-4・4-1・4-2・4-3・5-1・5-2・8-2 (2-flow・4-flow・5-flow も)

- [x] 2.1 `s` の窓: `internal/tui/setwindow.go` (新規)。中身は `bulkedit.go` の `editFields`・`editFieldChosen`・`bulkEditFields`、`customfields.go`・`taskops.go` の選ぶ関数。テキストの追記の `tab`、`u` 状態、フォロワーのまとめて
- [x] 2.2 `m` の窓: `movewindow.go` (新規)。`grouping.go` の `moveOrRegroup`、`desksend.go` の `startDeskSend` (行き先を Asana / GitHub に絞る引数)・`startDeskCopy`・`startProjectSend`、ローカルのタスクを動かす `Desk.MoveTask`
- [x] 2.3 見出しの操作: `collapse.go` の `jumpGroup` と `selectable`、`sectiontags.go` のセクションの操作 (動かすのは `enter` で 1 回だけ積む)、右の欄
- [x] 2.4 印: `bulk.go` の `toggleMark`・`toggleMarkGroup`・`runBulk`。右の欄、できた件の印を外す (`verbs` だけ)
- [x] 2.5 確かめの窓: `bulk.go` の `ask`・`handleBulkKey` を今とこれからの表に
- [x] 2.6 `d`: 1 件は `taskops.go` の `confirmDeleteTask` と `locallink.go` の `deleteInLocalProject`、まとめては design-2.md 5 章の表のとおり。サイドバー・見出し・参照・添付・サブタスクの振り分け (design-screens.md 1・3 章)
- [x] 2.7 上げる確認の「見える人」と「直してから上げる」: `desksend.go` の `showSendConfirm`
- [x] 2.8 `o` の窓: `copy.go` の `copyItems`、`webkeys.go` の `openInBrowser`、画像・添付。印のまとめてコピー
- [x] 2.9 カレンダーで日を移す (`calendar.go`)
- [x] 2.10 テスト: 表の 1 列ずつ (タスク・見出し・サイドバー・印・ローカル・参照・GitHub・上げている途中)。`d` + 0.1 秒後の `enter` で消えない、まとめての 21 件の削除で GitHub と上げている途中を飛ばす、確かめの間に消えたタスク、**確かめの間に参照が外れても Asana の削除が 0 件**、親と子の両方の印、ローカルの控えが書けないときは消えない、見出しにいる間の読み直しと見出しが消えたときの `x`、GitHub の Item の `s` `m` `o`・見えなくなった参照の `m`・上げている途中の `o` が開く、見出しを 5 つ動かして Asana への書き込みが 1 回、「直してから上げる」だけでは上がらない、窓を開いたあとの同期で対象が変わらない、`s` `s` の中の `esc` 2 回
- [x] 2.11 板 1-1・2-1・2-4・4-1・4-2・4-3・5-1・5-2・8-2 と描いた画面の照合と差分表

終わり: `verbs` で `s` `m` `d` `x` `V` `*` `o` と見出しの操作が板のとおりに動き、`classic` の書き込みのテストが変わらず通る。

## 3. 見る側: 絞る・見せ方・概要 (design-3.md。約 2,500 行)

**段 2 からの申し送り**

- 動詞の窓は `actwindow.go` の `actWindow`。対象は開いたときに決まり、開いている間は `actionTask`・`markedTasks` がそれを返す。値を読んでから選ぶ窓を出す行は `stays` を付ける (閉じたあとに届いたものは `actStepMsg` が捨てる)
- 選ぶ窓と確かめは `renderPickerOver` が重ねて描く。`verbs` の確かめは、書いてあることが全部読めない大きさでは開かない (`askFits`)。省いてよい名前の行だけ `picker.names` に数える
- 右の欄は `headings.go` の `sidePane`、一覧の題と右の数は `scopeTitle`・`listRight` (`verbs` だけ)。3.5 の頭の `[未完了]` はまだ括弧つき
- 見出しで止まるのは `[` `]` だけで、`j` `k` は飛ばす。画面で使えない動詞の理由は `verbElsewhere`
- `ask_agent` の `@` は段 2 で割り当てた。印の欄に `@` の行を出すのは 5.1
- テストは `verbStore`・`verbsOver`・`wantQueued` (積んだ書き込みを全部比べる)。ファイル名の終わりを `_windows.go`・`_windows_test.go` にしない (Go が Windows 専用と見なして、ビルドから外す)

板: 3-1・3-2・3-3・3-4・3-5・3-6・8-1・8-3・8-4 (3-flow・8-flow も)

- [x] 3.1 `f` の窓: `filterwindow.go` (新規)。`narrow.go`・`deskfilter.go`・`searches.go` の選ぶ関数。`f f`、件数
- [x] 3.2 `/` の入力中の `tab` で Asana でも探す (`model.go` の検索と、今の `search_asana`)
- [x] 3.3 `v` の窓: `viewwindow.go` (新規)。`board.go` の `viewKey`、`grouping.go`、`layout.go` の `layoutKey`・`toggleListZoom`
- [x] 3.4 表示する項目とビューの枠: `cardfields.go`・`views.go`。`internal/app` の `Views` に `Rename`、上書きの確かめ
- [x] 3.5 頭の行の `[未完了]` を板のとおり括弧なしの `未完了` に。`[ ]` `{ }` と案内、カレンダーの題 (`timeline.go`・`calendar.go`・`board.go`・`view.go`)
- [x] 3.6 右の概要: `project_overview.go` の `loadOverview` を止まってから 1 回、`renderOverview`。`e` の窓、`space p o` `l`
- [x] 3.7 ゴールとポートフォリオのタブと `o` (`goals.go`)、GitHub の案内 (`ghprojects.go`)
- [x] 3.8 テスト: 絞り込みの結果が今のピッカーと同じ (全部の種類の組)、`f f` の後、隠れているタグを `/` で探す、名前の変更で重なり・41 文字・読めない `views.toml`、上書きの `y`、サイドバーを押し続けて Asana に 1 回、オフラインの概要、GitHub で `3` `4` が使えない、ゴールの URL の形
- [x] 3.9 板 3-1・3-2・3-3・3-4・3-5・3-6・8-1・8-3・8-4 と描いた画面の照合と差分表

終わり: `verbs` で `f` `v` と概要が板のとおりに動き、絞り込み・ビュー・覚える表示のデータの形が変わっていない。

## 4. 詳細のタブと、待っているもの (design-4.md。約 3,500 行。大きければ 4.1〜4.3 と 4.4〜4.9 で担当を替える)

**段 3 からの申し送り**

- `f` と `v` の窓は `filterwindow.go`・`viewwindow.go`。条件もビューも自分では持たず、今の選ぶ関数を呼ぶ。`actWindow` の `turn` は `h` `l` で値を替える行、`open` は選んでも閉じない行
- 頭の行は `seeinghead.go` の `headName`・`headWords`、画面ごとの案内は同じファイルの `formHints`。`verbs` ではビューのタブの行を出さず、ビューの名前を頭に出す
- 右の概要は `overviewpane.go`。`followOverview` が `Update` のたびに見て、カーソルが 150 ミリ秒止まったら 1 回だけ聞く。サイドバーの行を隠すとき (4.5) は、行き先がプロジェクトかどうかだけを見ている
- 絞り方を変えて先頭へ戻すときは `m.list.toTop()` (見出しでなくタスクに乗る)
- 一覧の行とカードの担当・タグ・項目の値は `itemwords.go` (板の形にした)。要承認・返事待ちなどの札の言葉はまだ今のまま
- ボード・タイムライン・カレンダーは `verbs` ではサイドバーを出さず、`esc` でサイドバーへ移ると出る (`view.go` の `sidebarAway`。覚える `hideSidebar` は変えない)
- `verbs` のタイムラインの日付・帯・名前は `timelinedays.go`。行の並べ方は `timeline.go` のまま
- テストの作り物は `seeing_test.go` の `seeStore`・`seeOn`

板: 1-1・1-2・1-3・2-1 (詳細のタブ)・2-3・6-1・6-2・6-3・7-4 (1-flow・6-flow も)

- [x] 4.1 狭い端末 (100 桁未満) の詳細の頭の行は、板 9-4 の 3 枚目のとおりタスクの名前に (段 1 ではプロジェクトの名前のまま)。詳細のタブ: `view.go` の `renderDetail*`、`detailnav.go`。3 ペインと全画面、ローカル・GitHub・参照
- [x] 4.2 ⌂ のタブ: `anchor.go` の `handleAnchorKey`・`renderAnchor` を詳細のタブへ。`overlayAnchor` をなくす。元のタスクがキャッシュに無いとき。コメントを送ったあと、書いた発言を選ぶ (design-1.md 5 章。タブができるまで段 1 では入れていない)
- [x] 4.3 発言・添付・PR の行の `e` `d` `a` `m` (design-screens.md 3 章)
- [x] 4.3b 一覧とカードの行の札を板の言葉と色に (`verbs` だけ): `要承認`・`PR 要修正` (狭いと `PR`)・`返事待ち`・`レビュー中`・`CI 成功`。`item.go` の `verbChips`

**前半 (4.1〜4.3b) から後半への申し送り**

- 詳細のタブは `detailtabs.go` (タブ・案内 `tabHints`・行ごとの動詞 `tabVerb`)、`verbs` の中身は `detailverbs.go`。足す行は、板に無ければ「ほか」へ。`TestNoDetailRowIsLost` が、`classic` の行が `verbs` のどれかのタブにあることを見る
- ⌂ のタブは `anchor.go`。タブの中の操作は `localVerb` だけを通す (Asana に積まないため)。操作を足すときは `localVerbs` にも足す
- (後半で済み) 「返事は不要」(`x`) は 4.4 の移行が要るので入れていない。AI の発言の上の `x` は今は「済みにできるのはサブタスクだけです」と言うだけで、⌂ のタブの案内にも出していない。4.4 のあとに `localVerb` の `complete` と `tabHints`、`openspec` の板 7-4 の案内を足す
- (後半で済み) 返事待ちの行の `会話 5` (板 5-1) は、`awaitingQuery` を変える 4.4 で件数も読むと出せる (`listitem.go` の `deskNotes`)
- 返事待ち・進み具合から `enter` で開くと ⌂ のタブ (`openAnchor`)。戻る先は `anchorView.back`。`!` のタブから開くときも同じ関数でよい
- 見ているタスクが一覧から外れても、⌂ のタブはそのタスクに留まる (`holdDetail`・`letGoDetail`。ほかの場所へ移すときは `dropLocal`)。ほかのタブも同じ (4.9b)
- 行の 2 行目に語を足すときは `taskItemLines` の `rank` を決める (狭いときに省く順。0 は省かない)
- テストの作り物は `detail_board_test.go` の `detailStore` (要承認・PR・返事待ち・⌂ のサブタスクと発言・添付・GitHub の Item) と `detailBoards` (照合の画面)

- [x] 4.4 移行 1 つ: `internal/store/schema.go` の末尾に `desk_comments.reply_waived_at` (番号はリーダーに確かめる)。`desk_awaiting.go` の `awaitingQuery`、`Desk.WaiveReply`、消して戻す・書き出し、本文を直したら印を空に。前の版へ戻すテスト (`undoNewestMigration`) も
- [x] 4.5 `!` の 4 つのタブ: `overlay.go`、`write.go` の `renderOutbox`・`handleOutboxKey`、`awaiting.go`・`desk.go`。頭の行の数。サイドバーの行 (`verbs` だけ隠す)。`start.go` の `--approval`・`--approvals`
- [x] 4.6 承認待ちのキー: `approval.go`・`approvalsplit.go`・`approvallane.go`。続けての `a` `d` の 0.4 秒
- [x] 4.7 書き換えの表: `approval_edit.go`・`approval_edit_pick.go`。値ごとに保存、`d` の付け外し、書き換えのあとの `a` は見直しへ
- [x] 4.8 未送信: `internal/app/outbox.go` と `internal/store` に `Replace` (行の状態と中身の指紋を見て、同じトランザクションで)。`a` `d` の確かめ
- [x] 4.9 受信トレイ: `inbox.go` の `notificationLines`、通知の gid で持つ印 (`markedTasks()` に入れない)、まとめての既読・未読
- [x] 4.9b 詳細の留め: 見ているタスクが同期などで一覧から外れても、項目・会話・PR のタブがそのタスクに留まる (`anchor.go` の `holdDetail`・`pinDetail`、`onScopesLoaded`、消えたときの `detail.gone`)。全画面と 3 ペイン、両方のキー集。`asagao open`・`ctrl+o`・自分でカーソルを動かしたとき・作ったタスクへ移るときは今どおり
- [x] 4.10 テスト (前半の分は済み: 詳細の全部の行がどれかのタブに出る・⌂ で書いても Asana に積まない・札・狭い詳細・制御文字): **印のある受信トレイで、両方のキー集の全部のキーを押しても元のタスクへの書き込みが 0 件**、`Replace` の base (競合・失敗・送る前)、確認中の `d`、高さ 18 で書き換えの表の `a` を押しても承認しない、「返事は不要」の発言を AI が直す、今の詳細の全部の行がどれかのタブに出る (種類ごと)、書き換えた直後の `a` で送らない、`a` `a` で 1 件だけ、5 分より古い・読み込み中・中身が変わった承認 (今のテストを両方のキー集で)、`Replace` の直前に行が送信中になる・Asana がまた変わる、「返事は不要」のあとに AI が書く・印を付ける直前に AI が書く・消して戻す・CLI と MCP の返事待ちから消える、GitHub の変更の `e`、通知の印と未読が混ざる `x`、外から開いた承認を `a` で承認しない
- [x] 4.11 板 1-1・1-2・1-3・2-1・2-3・6-1・6-2・6-3・7-4 と描いた画面の照合と差分表 (前半の分は済み: 2-1・2-3・7-4・9-4 の 3 枚目・3-3 の札・5-1 と 8-4 の詳細)

終わり: `verbs` で 4 つのタブと詳細が板のとおりに動き、承認と送る前の照合のテストが、両方のキー集で通る。セキュリティの観点のレビュー (承認・制御文字・返事待ちの印) を受ける。

## 5. 相談・ローカルの動き・既定の切り替え・文書 (design-5.md。Go 約 2,000 行と文書)

板: 0-1・7-1・7-2・7-3・7-5・9-1 と、最後に全部の板 (0-1〜9-5)

**段 4 から段 5 への申し送り**

- 待っているもの: タブと行は `waiting.go`、承認の動詞は `approvalverbs.go`・書き換えの表は `approval_table.go`、未送信は `unsent.go` (`Outbox.Replace` → `store/outbox_replace.go`)。`y` の確かめは `waitAsk` の 1 つの形。操作を足すときは `TestWaitingNeverActsBehind` を通す
- 受信トレイは `inboxverbs.go`。印は `inboxMarks` (通知の gid) で、`markedTasks()` に入れない。段 5.1 の「印を付けて頼む」も、受信トレイの印を材料にしない
- 文書に書くこと: `!` の 4 つのタブと `a` `e` `d`、書き換えの表、「返事は不要」、受信トレイの印と 2 行の形 (docs/tui.md の受信トレイ)、サイドバーの件数の意味 (未完了のキャッシュ済み。未読は受信トレイだけ) と右寄せ、詳細の留め、差分の要約の区切りが `・` になったこと (docs/tui.md の `行けずる ·`)。`TestSpaceMenuInDocs` と `marks_test.go` が見る表は段 4 で直し済み
- 照合の画面は `waiting_board_test.go` の `waitingBoards`・`waitingStore`

**段 5 の前半 (5.1〜5.3) から後半 (5.4〜5.9) への申し送り**

- 5.6 のうち、印の範囲・`@` の窓・案・ローカルの動きのテストは済み (`askverbs_test.go`・`activityverbs_test.go`、`internal/app`・`internal/store` の marked のテスト)。残りは最初の窓と `classic` の設定。5.8 のうち 7-1・7-2・7-3・7-5・9-1 は済み。残りは 0-1 と、全部の板の最後の照合
- 頼む窓は `askverbs.go`、会話は `talkverbs.go`、案は `proposalverbs.go`、一覧は `chatlistverbs.go`、ローカルの動きは `activityverbs.go`。画面だけのキーは `screenkeys.go` の表。照合の画面は `talk_board_test.go`・`activityverbs_test.go` (`ASAGAO_DUMP_ONLY=7-` で絞れる)
- 文書に書くこと: `@` の窓と範囲「印の N 件」(20 件まで、GitHub の Item は入れられない)、会話・案・一覧の画面のキー、案の `e` はエディタで名前と本文を直すこと、`d` は画面から消すだけで会話には残ること。ローカルの動きの `x`・`e`・`c`・`f`・`v l` と、`verbs` では開いただけでは見たことにならないこと、「新しい」は AI の変更だけに付くこと
- 印の範囲の会話は `chat list`・`list_agent_chats` に「印の N 件」・`marked` と `marked_gids` で出るが、`--scope`・`scope` では受けない。docs/mcp.md の `list_agent_chats` の行 (範囲 `task`・`tree`・`project`)、docs/cli.md の `chat list` の行と、その英語版を直す
- docs/tui.md の `(なし)` は、画面では `（なし）` (段 4 の後半で、似た値の違いを見せるために変えた)

- [x] 5.1 頼む窓: `ask.go`。`internal/app/ask.go` に `AskScopeMarked` (20 件まで)、`agentchat.go`・`agentchat_apply.go` の置き先、`chat list`・`list_agent_chats` の表示。CLI・MCP の `scope` では断る。移行 1 つ (`agent_chats.marked_gids`) と、材料の作り直し (`Proposals.makeMaterial`・`ToContinue`)
- [x] 5.2 会話・案・一覧: `ask.go`・`proposals.go`・`chatlist.go` (「この相手 2 / 全部 18」は会話の画面にも)、`internal/app/agentchat_apply.go` の `ApplyInput.Bodies`
- [x] 5.3 ローカルの動き: `desk.go` の `markDeskSeen` を `x` へ (`verbs` だけ)、右の欄、`f`、日で分ける
- [x] 5.4 既定を `verbs` に。`layoutState.KeysNotice` と最初の 1 回の窓、使わなくなったキーの案内、`classic` の知らせ
- [x] 5.5 段 1.11 の表に「段 n」の行が残っていないこと、`space` の「そのほか」に行き先の無い操作が無いこと、全部の画面の案内が 6 個 (狭いとき 4 個) まで
- [x] 5.6 テスト: 印の範囲の材料と 21 件、渡していないタスクへの案、`@` のあとの `n` `m` `r` `s` だけでは動かない、印の会話を続ける・案を作る (消えたタスクあり)、印の会話で JSON の無い箇条書きの答えから案を作る (置けない案になり、何も作られない)、直した本文の上限と制御文字、開いただけで見たことにしない、最初の窓が、表示を変えたことの無い前からの利用者に出て、新しい利用者には 2 回目の起動でも出ない・2 回出ない・`asagao open` と重なる、`classic` と書いた設定
- [x] 5.7 文書: design-5.md 7 章の一覧 (日本語と `docs/en/` を同じコミットで)。画面の写真は `scripts/demodata` のデータで撮り直す
- [x] 5.8 板 0-1・7-1・7-2・7-3・7-5・9-1 と描いた画面の照合と差分表。続けて、全部の板 (0-1〜0-3・1-1〜1-3・2-1〜2-5・3-1〜3-6・4-1〜4-3・5-1〜5-2・6-1〜6-3・7-1〜7-5・8-1〜8-4・9-1〜9-5 と遷移図) を最後にもう一度照合する
- [ ] 5.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive tui-verbs -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index`。実装とは別のコミットに

終わり: 何も設定していない利用者が `verbs` で全部の操作をでき、`keymap = "classic"` で前のキーに戻せ、文書と画面が合っている。

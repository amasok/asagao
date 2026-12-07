# タスク

段ごとに PR を分ける。下の層から移す (design.md 9 章)。どの段も `go build ./... && go vet ./...` と、変えたパッケージの `go test -race ./internal/<pkg>/...` が通り、日本語の表示は今と同じ (今のテストを直さずに通る)。段 1〜13 は `auto` を日本語として扱う (design.md 2 章)。

各段の共通の手順:
- 「残り」は `rg -g '!*_test.go' --pcre2 -n '"[^"\n]*[\p{Hiragana}\p{Katakana}\p{Han}・ー]' <パッケージ>` で拾う (コメントは対象外)。
- 表示の文で分岐・入力を読む所 (`== "`・`TrimSuffix`・`HasPrefix`・`strings.Contains` と日本語の組み合わせ) も拾い、design.md 3.1 のとおり値で比べる形に直す。
- エラーの日本語の前置き `fmt.Errorf("…: %w")` は `i18n.Errorf` に (design.md 4 章)。エラーを表示する所は `i18n.Message(<言語>, err)`。
- 段を終えたら、`archtest/texts_test.go` の「日本語のリテラルを書けないパッケージ」の表にそのパッケージを足す。入力として読む語は、パッケージごとの `inputWords` に足す (その語だけのリテラルを許す)。
- 前の段で仮に置いた言語も拾う: `rg -n 'i18n\.Ja\b' <パッケージ> -g '!*_test.go'` で見つけ、言語を持つ入り口なら `m.lang`・`a.lang`・`s.Lang` に、下の層なら `l` を取る形にする。

## 1. 仕組み (design.md 2・3・4 章)

触るファイル: `internal/i18n/i18n.go`・`detect.go`・`errors.go`・`i18n_test.go` (新)、`internal/settings/settings.go` (`UIConfig.Language`)、`internal/config/config.go` (`Default`・`validate`)、`internal/cli/root.go` (`Wiring.Getenv`、`a.decideLang`、`PersistentPreRunE`)、`internal/cli/hook.go` (`a.decideLang` を呼ぶ)、`internal/cli/tui.go` (`tui.Deps.Lang`)、`internal/cli/mcp.go` (`Server.Lang`)、`internal/tui/model.go` (`Deps.Lang`・`Model.lang`)、`internal/mcpserver/server.go` (`Server.Lang`)、`internal/mcpserver/schema.go` (`addTool` でエラーを `i18n.Message` に)、`internal/testguard/testguard.go` (`ASAGAO_LANG=ja`)、`internal/archtest/rules_test.go` (`layers`)、`internal/archtest/calls_test.go` (`SetDefault` は cli/root.go だけ)、`internal/archtest/texts_test.go` (新)、`docs/design/architecture.md`、`CLAUDE.md`・`AGENTS.md` (`ui/format` の説明と `internal/i18n` の行)

- [x] 1.1 `i18n`: `Lang`・`Text`・`New`・`NewN`・`In`・`F`・`N`・`Weekday`・`HasJapanese` (design.md 3.1 の範囲)・`SetDefault`・`Default` (atomic)・登録表と `Problems` (本体は `problems(list)`)。テスト: `%[2]s`・`%w` を含む引数の比べ方、`NewN` の 1 と 2、`problems` がそれぞれの誤りを見つける、`HasJapanese` が `…`・`→`・`✓` を拾わない
- [x] 1.2 `Detect`: design.md 2 章の順番。段 1〜13 は `auto` を `Ja` にする (切り替えは段 14 の 1 行)。テスト: `ASAGAO_LANG`・設定・`LC_ALL`・`LC_MESSAGES`・`LANG` の組み合わせ、`ja-JP`・`ja_JP.UTF-8`・`C`・空・知らない値 (段 14 の振る舞いはロケールに従う関数を別に置いて確かめる)
- [x] 1.3 `Error`・`Errorf`・`Message`: `%w` の位置で相手を決める (先頭・途中・2 つ)、`Unwrap`、`Message` は外が `Localize` を持たなければ `Error()`。`errors.Is`・`As` が効く
- [x] 1.4 `[ui] language` (`auto`・`ja`・`en`・空) と `validate` のエラー。テスト
- [x] 1.5 `a.decideLang` で決めて `a.lang`・`SetDefault`、TUI と MCP に渡す。`hook` も呼ぶ。`testguard` が `ASAGAO_LANG=ja` を置く。MCP の `addTool` の包み。テスト: `ASAGAO_LANG=en` で root を動かすと `a.lang` が英語、設定の `language = "ja"` と `ASAGAO_LANG=en` では英語
- [x] 1.6 archtest: `layers`、`SetDefault` の呼び出し場所、`texts_test.go` (登録表の検査、`i18n.New` を呼ぶパッケージの import の漏れ、`New`・`NewN` はパッケージの変数の宣言の中だけ、`.F`・`.N`・`i18n.Errorf` の引数の数、日本語のリテラルを書けないパッケージの表 (空) と例外の表)
- [x] 1.7 architecture.md・CLAUDE.md・AGENTS.md の表

## 2. domain

触るファイル: `internal/domain/desk/desk.go` (`DroppedReasonText`・エラー)、`internal/domain/pullreq/pullreq.go` (状態の名前・`Segment` の文・`Ago`)、`internal/domain/task/fields.go`・`kind.go` (種類の名前)、`internal/domain/outbox/append.go`・`payload.go`・`asanaonly.go`・`github.go`、`internal/domain/project/project.go`、`internal/domain/timetrack/timetrack.go`、`internal/domain/tag`・`gid`、`internal/dates`、各パッケージの `text.go` (新)、呼ぶ側 (表示の文を返す関数に `l` を足した分)

- [x] 2.1 エラーを `i18n.Errorf` に。表示の文を返す関数は `l i18n.Lang` を取る (呼ぶ側は今は `i18n.Ja` か、言語を持つ入り口なら `m.lang` など)
- [x] 2.2 `desk.DefaultProjectName` は design.md 10 章 2 の決めたとおり
- [x] 2.3 テスト: 英語で代表のエラーと表示の文に日本語の文字がない。`errors.Is`・`As`

## 3. readmodel と store

触るファイル: `internal/readmodel/errors.go` (`ErrOffline`・`ErrPushBusy`・`ErrUnsentChanges` ほか)・`redact.go` (役割名は変えない)、`internal/store` のテスト以外 (`projects.go`・`outbox_local.go`・`relations.go` (複製の名前、10 章 3)・`gh_send.go` ほか)、`text.go` (新)

- [x] 3.1 エラーを組に。保存する文 (`last_error`) は書く時点の `Default()` で作る (design.md 5 章)
- [x] 3.2 テスト: 英語で代表のエラーに日本語の文字がない
- 段 3 からの申し送り: `readmodel` の表示の文 (`NotificationLabel`・`PlanUnavailableMessage`・`GitHubHeldMessage`・`InboxUnavailableMessage`・`InboxReadOnlyMessage`・`DiscardReasonBeforeChanged`) は `l` を取る。まだ移していない呼ぶ側は仮の言語: `sync` (`push.go`・`push_customtypes.go`・`brief.go` の `PlanUnavailableMessage`、`inbox.go` の包み) と `ghsync/push.go` の `HeldMessage` は `i18n.Default()`、`sync/push_fields.go` の `DiscardReasonBeforeChanged`・`app/ghfields.go`・`cli/inbox.go` は `i18n.Ja` (段 4・5・11 で拾う)。`scripts/realcheck/startmark.go` の写しは日本語の理由のまま。複製の既定の名前は書く時点の言語 (`Copy of <name>`) になったので、`cli/write.go` (タスクの複製のヘルプ) の「`"<name> のコピー"`」も段 12 で `mcpserver/io.go` と同じく直す。store が表示用の値に入れる文 (`desk_fields.go` の「Asana に無いフィールド」・`OptionNotUsable`) は読む時点の `Default()` で、段 6 以降で入り口が `l` で作る形にしてもよい

## 4. ほかの adapter

触るファイル: `internal/sync` (`push.go` の `ambiguousMessage` ほか)、`internal/ghsync` (`projects.go` の `Warnings` ほか)、`internal/agentask`、`internal/config` (`migrate.go` ほか)、`internal/privfile`、`internal/auth`・`auth/tokenstore`、`internal/richtext`、`internal/repoctx`、`internal/wire` (`agent.go` の `ErrNoAgent`)、`internal/imageview`・`gitrepo`・`browser`・`asana`・`github`、各 `text.go` (新)

- [x] 4.1 エラーと `Warnings` を組に (`Warnings` は組と引数を持つ値にし、入り口が `l` で作る)
- [x] 4.2 テスト: 英語で代表のエラーと警告に日本語の文字がない
- 段 4 からの申し送り: `readmodel.Warning` (組と引数を持つ警告。入り口は `In(l)`・`WarningsIn(l, ws)`、JSON はその時点の `Default()`) を足した。保存する文 (outbox の last_error・捨てた理由・ファイルの見出し・GitHub の休みの理由) は書く時点の `Default()` で書く (`sync`・`ghsync` の `kept`)。言語を持たずに変換・保存される文 (`richtext` の編集しない画像の `[画像: …]`、`github` の `…(続きは GitHub で)`) も `Default()` で、段 6 以降で入り口が `l` を渡す形にしてよい。編集できる画像の `![画像](asana:GID)` は TUI のヘルプ・MCP と共有の書式なので訳さない (`inputWords`)。`imageview.Run` は `l` を取る。`config.AgentRefused` は印のままで、`wire` が `l` の文を出す。`app/text_remote.go` (`Remote` のリンクの警告) は段 5 を先取りした。`scripts/realcheck` は `ASAGAO_LANG=ja` で asagao を動かす

## 5. app

触るファイル: `internal/app` のテスト以外 (多いのは `desk_route.go`・`quickadd.go` (`UnreadReason`・要約)・`ask.go` (`AskText`)・`desk_send.go`・`desk.go` (`wordedError`・`DeskReturned.Reason`)・`ghprojects_query.go`・`ghfields.go`・`grouping.go`・`pulllink_manual.go`・`fields.go`、sentinel の `briefs.go`・`remote.go`・`taskops.go`・`kind.go`)、`internal/app/text_*.go` (新)

- [x] 5.1 エラーを `i18n.Errorf` に。エラーの型 (`FieldError`・`DeskUnsupportedError`・`DeskNotSavedError`・`StateError`・`ReadOnlyPlaceError`・`SearchError`) に `Localize`。`wordedError` の 2 つの言い方を組に
- [x] 5.2 表示の文を返す関数 (`UnreadReason`・要約・`DeskReturned.Reason`・`AskText`・`Query.PullBadges` (`pullreq.BadgeOf` の言語)) は `l` を取る (呼ぶ入り口が渡す)
- [x] 5.3 テスト: 英語で代表のエラーと表示の文に日本語の文字がなく、`errors.Is`・`As` が今のまま効く
- 段 5 からの申し送り: `wordedError`・`DeskUnsupportedError`・`deskNameError` の CLI と TUI の言い方は `i18n.Errorf` の値になり、`CLIText(l)`・`TUIText(l)` で作る (MCP の言い方 (`Error()`) は道具の名前を含む英語のまま)。言語をまだ持たない入り口の関数は仮の言語: `cli/root.go` の `cliMessage` は `i18n.Default()` (root が決めた後なので `a.lang` と同じ)、`tui/desk.go` の `errText` は `TUIText(i18n.Default())` (段 10 で `m.lang`)、`tui/desksend.go` の `deskCountLocal` は件数だけなので `i18n.Ja`。`StateError` の状態の名前は `format.OpStateLabel` (段 6 で `l` を取る)、`ErrBriefForbidden` は `format.BriefForbiddenMessage` のまま (段 6)。言語を持たずに値に入る文は書く・読む時点の `Default()`: `PlaceSyncResult.Error` (`connectMessage`)・`Remote.LoginHelp` の GitHub の案内・GitHub の Item の「(タイトルなし)」・コミットのコメント (`GitComment`、Asana に書くデータ)。グループの名前 (`GroupTasks`・`GroupProjectTasks`・`Grouping.Label`)・`LookupWorkContext`・`GitHubPushNote`・`DeskPlaced.Said`・`DeskStatus` は `l` を取る

## 6. 表示名 (`internal/ui/format`)

触るファイル: `internal/ui/format/*.go` (表示名を返す関数に `l i18n.Lang`、`text.go` (新))、呼ぶ側 (tui 15・cli 11・mcpserver 1 ファイル。`rg -l 'format\.' internal/tui internal/cli internal/mcpserver`)

- [x] 6.1 `StatusTypes` は値と組に。`StatusLabel`・`OpStateLabel`・`OpLabel`・`FieldLabel`・`KindLabel`・`GoalStatusLabel`・`DescribeOp`・`DescribeChange`・`TaskBadges`・`desk.go`・`fieldchange.go`・`github.go`・`pullreviews.go`・`thread.go` の関数、`VerifyNote`・`BriefForbiddenMessage` は組に
- [x] 6.2 呼ぶ側は `m.lang`・`a.lang`・`s.Lang` を渡す
- [x] 6.3 テスト: 英語で、どの関数も日本語の文字を返さない (Asana の値はそのまま)
- 段 6 からの申し送り: `ui/format` の表示の文を返す関数は、すべて最初の引数に `l` を取る (`DiscardNotice`・`DiscardReturnedNotice`・`DiscardChangedNotice`・`DiscardHeadings`・`OutsiderMark`・`VerifyNote`・`BriefForbiddenMessage` も定数から関数に)。`format` は `archtest` の `noJapanesePackages` に入れた。見出しの組み分けは文字列で比べず `format.DiscardGroup` (見出しの番号) で比べる。`app.ErrBriefForbidden` は `format.ErrBriefForbidden` (`i18n.Errorf` の値) と同じ値、sync の 403 は `i18n.Errorf` で包む。store に渡す `DescribeChange` は `format.DescribeChangeNow` (書く時点の `Default()`。保存した文は訳し直さない)。仮の言語: cli のメソッドでない関数 (`printThread`・`printCommentPreview`・`printAnchored`・`printFieldPlan`・`goalLine`・`printGoal`・`portfolioLine`・`freshnessLine`・`printTaskPulls`・`printProjectOverview`・`projectGroup`・`printDiscard`・`printAnnounced`・`accountChanged`・`taskRows`・`printTaskDetail`・`cliMessage`) と `dryRunStore` のメソッドは `i18n.Default()` (root が決めた後なので `a.lang` と同じ。CLI の段で `l` を引数に)。`cli/reset.go` の `accountChanged` は `fmt.Errorf("%s: %w")` で文が `Default()` に固まる (CLI の段で組に)。tui は全部 `m.lang` (メソッドでない `deskNotice`・`deskActivityVerb`・`fieldChangeStatus`・`metricBar`・`fieldTypeName` は引数 `l` を足した)。mcpserver の `AccountChangedHelp` は `s.Lang` (囲む英語の文の中の「ローカルデータを初期化」は MCP の段で)

## 7. TUI の枠 (キーの案内・メニュー・ヘルプ・フッター)

触るファイル: `internal/tui/keymap.go` (`actions`・`menuPages`・`navHelp`・`footerHints`・`anchorFooter`・`githubFooterHints`・`archiveLabel`)、`internal/tui/view.go` (`renderFooter`・`renderHelp`、状態の行、`weekdays` → `i18n.Weekday`、件数の文)、`internal/tui/model.go`、`internal/tui/overlay.go`、`internal/tui/text_keymap.go`・`text_view.go` (新)、`internal/tui/menu_test.go`、`internal/tui/width_test.go` (新)

- [x] 7.1 上のファイルの文言を組に
- [x] 7.2 カレンダーの曜日の列の幅を言語で決める
- [x] 7.3 テスト: `menu_test.go` の大きさの表を日本語と英語で回す。`width_test.go`: 英語で一覧・詳細・ボード・カレンダー・ヘルプ・メニューを 80x24 に描き、行の幅が 80 以下・`…` で切れない・日本語の文字がない
- 段 7 からの申し送り: メニューのグループは値 (`groupTask` = `"task"` など) で持ち、名前は `groupTitle(l, g)`。`filterMode.String` は `Label(l)` に。`shortDue`・`longDue`・`commentTime`・`helpMenuKey`・`attachmentsHint`・`KeyConflicts` は最初の引数に `l` を取る (`weekdays` は消して `i18n.Weekday`)。カレンダーとボードの枠 (`calendar.go`・`board.go` の見出し) も移した。フッターは幅に収まらないとき、最後の 2 つ (メニュー・ヘルプ) を残して手前の案内を丸ごと外す (`fitFooter`。`…` で切らない)。メニューはページに分かれるときラベルを切らない (`packMenuPages`。80x24 では日本語も 1 列 4 ページになる)。`tui` を `archtest/texts_test.go` の import に足した。仮の言語: メソッドでない `modifiedDay` (data.go)・`dueItems` (pickers.go)・`anchorRows` (anchor.go) は `i18n.Ja` (段 9・10 で `l` を引数に)。`model.go` の「このタスクは" + deskGone + …」は desk の語といっしょに段 10。ヘルプのタイムラインの印「前 / 後」「待」は `timeline.go` の印といっしょに段 10。ほかのファイル (`bulk.go`・`bulkedit.go`・`pickers.go`・`startdate.go`) の周りの文は日本語のまま `longDue(m.lang, …)` を呼んでいる (段 8 で組に)。`archtest` の `noJapanesePackages` には、TUI の最後の段で `tui` を足す。サイドバーの固定の名前「最近の更新」(`inbox.go`)・「手元」「手元の動き」(`desk.go`) は段 10 で移す。`width_attack_test.go` はこの 3 語を伏せて確かめているので、移したら伏せる処理を外す

## 8. TUI のタスクの書き込みと編集

触るファイル: `internal/tui/write.go`・`edit.go` (入力の語「完了」「未完了」は両方の言語で受け付ける)・`bulk.go`・`bulkedit.go`・`fields.go`・`deps.go`・`sectiontags.go`・`grouping.go`・`subtasks.go`・`templates.go`・`extras.go`・`ask.go`、`internal/tui/text_write.go`・`text_bulk.go` (新)、`internal/tui/width_test.go`

- [x] 8.1 文言を組に。`TrimSuffix(label, "（自分）")` は値で比べる形に
- [x] 8.2 テスト: 英語で、一括編集・フィールドの選択・依存の選択・セクションのタグ・質問の画面を描き、幅と日本語の文字を確かめる。英語の画面でも「完了」「未完了」を入力できる
- 段 8 からの申し送り: 一括の確かめ (`bulkPlan`) は `question`・`done`・`already` を件数を取る関数にした (`counted(t, l, args...)`。件数を最初の引数にした組を `N` で言う)。`recount` は消した。印の付いたタスクの選択肢は `p.setBulk(tasks, title, l, args...)` で作り、一覧から外れたときは `retitle` で言い直す (「N 件」の文字の置き換えはやめた)。`pickerItem.name` は表示の印を付けない名前 (担当者の「（自分）」・グループ分けの「フィールド: 」を外したもの)。`groupBySetMsg.none` で「分けない」を値で見る。`deskSkipped` (desksend.go) は `tBulkDeskSkipped` に移した。`ghwrite.go` の一括の確かめは件数を自分で前に足している (段 9 で組に)。`githubNoGroupingLabel` (ghprojects.go) は段 9。`reasonKind` の gid の消し方は組 `tBulkReasonGID` から作る (日本語のリテラルを書かない)。エディタのファイルの説明 (`taskDoc.Text(l)`) とコメントの頭 (`commentTemplate(l)`) は表示の言語で書き、コメントの頭はどちらの言語でも外す。`edit.go` の `![画像](...)` は入力の形として日本語のまま (TUI の最後の段で `inputWords` の `internal/tui` に「画像」を足す)。`errText` (desk.go、段 10) を通す所は、その先が段 10 まで `err.Error()` のまま。`comment_edit.go` (コメント・添付の操作の選択肢) は段 8 の表に無く、日本語のまま残した (段 10 で)。期日の選択肢 `dueItems` と選択画面の操作の行 (`renderPicker`)、`openDuePicker` の題も組にした (`pickers.go` の `setDue` など残りは段 10)。入力行の幅は前置き (`Prompt`) の幅を引いて決める (`renderFooter`。英語の長い前置きで 80 桁を超えていた)。`askDuration`・`dueItems`・`summarize`・`dateOrNone`・`fieldDisplay`・`fieldPlaceholder`・`mixedNote`・`bulkResult`・`madeProject`・`bulkTagPicker`・`bulkTagActionPicker` は最初の引数に `l` を取る

## 9. TUI のプロジェクト・ゴール・GitHub

触るファイル: `internal/tui/projects.go`・`project_overview.go`・`goals.go`・`ghprojects.go`・`ghwrite.go`・`pulls.go`・`anchor.go`、`internal/tui/text_project.go`・`text_github.go` (新)、`internal/tui/width_test.go`

- [x] 9.1 文言を組に
- [x] 9.2 テスト: 英語で、プロジェクトの概要・ゴール・GitHub Projects・PR の一覧・アンカーを描いて確かめる
- 段 9 からの申し送り: `ghwrite.go` の一括の確かめは `counted(tGitHubAskSet / tGitHubAskClear, l, …)` に送る件数と秒数 (`tGitHubAskSend`) を足す形にした。一括の選択肢 (フィールド・値) は `p.setBulk` で作る。定数だった `githubReadOnly`・`githubListAndBoardOnly`・`githubFiltersRefused`・`githubNoGroupingLabel`・`githubLoginAgain`・`anchorProgressName`・`anchorMissingName`・`anchorMissingMark`・`anchorTemplate`・`statusHelp`・`projectHelp` は組 (`t…`) にした (`projectDoc.String` は `Text(l)`)。エディタの会話の頭 (`tAnchorTemplate`) はどちらの言語でも外す (`dropAnchorTemplate`)。最初の引数に `l` を取るようにしたもの: `anchorRows`・`anchorBar`・`progressBar`・`supportKind`・`fieldMessage`・`githubMissingShort`・`githubMissingGuide`・`githubRef`・`githubRowName`・`githubCardName`・`githubKind`・`githubFieldValue`・`githubDays`・`githubPullBadge(s)`・`githubBulkRefusal`・`githubFieldsSaid`、それに desk.go の `shortAgo`・`deskWho` (アンカーの行に出るため段 9 で移した。文言は `text_project.go` の `tAgo…`)。`pullreq.Ago`・`StateLabel`・`CILabel`・`BadgeOf` の `i18n.Ja` は `m.lang` に。段 10 へ: desk.go の `deskNotSent` は `text_project.go` の `tDeskNotSent` と同じ語なので、そちらに寄せる。アンカーの消した後の文 (`tAnchorDeleted`・`tAnchorDeletedAll`) と消す確かめの本文の `deskDeleteKept` は、`deskActivityName` (「手元の動き」) を日本語のまま渡している (anchor.go の TODO)。`project_brief.go` (ブリーフのエディタ) は段 9 の表に無く日本語のまま。`errText` を通す所 (アンカー・PR の取り直しの失敗) はその先が段 10 まで日本語

## 10. TUI の desk と残り

触るファイル: `internal/tui/desk.go` (`who == "同期"` は値で比べる)・`desksend.go`・`desksend_github.go`、`internal/tui` の残りのファイル、`internal/tui/text_desk.go` (新)、`internal/tui/width_test.go`

- [x] 10.1 文言を組に。手元のプロジェクトの名前を出す所 (`desksend.go` の `desk.DefaultProjectName(i18n.Default())`) は、作られた後はデータなので、store にある実際の名前 (`desk_meta` の既定のプロジェクト) を出す
- [x] 10.2 テスト: 英語で、desk の一覧・送る画面・outbox を描いて確かめる。archtest の表に `internal/tui`

- 段 10 からの申し送り: desk の文言は `text_desk.go`、残りの TUI の文言は `text_rest.go` に置いた。`errText(l, err)` は `i18n.Message(l, err)` で終わる (`deskDeleteError` も `Localize(l)` を持つ)。同期の書き手は値 `deskWhoSync` (`"sync"`) で比べる。手元のプロジェクトの名前は `Query().DeskDefaultProjectName(ctx, l)` (store の `DeskDefaultProjectName`: `desk_meta` の既定のプロジェクトの名前。まだ無ければ `desk.DefaultProjectName(l)`) で出し、写したあとはもう一度読む。My Tasks の期日のグループと完了のグループは、畳んだ状態の鍵に日本語の名前 (`t.In(i18n.Ja)`) を使う (保存済みの畳み方を保つため)。`edit.go` の画像の代替文字 `imageAlt` (「画像」) は入力の形として `inputWords` の `internal/tui` に足した。手元のデータの名前 (最初のセクション「無題のセクション」など) は作った時点の `i18n.Default()` で保存されるデータで、表示の言語では変えない。`deskCountLocal` は件数だけなので `i18n.Default()`。`width_attack_test.go` の 3 語を伏せる処理は段 9 で外してあった。`archtest` の `noJapanesePackages` に `internal/tui` を足した

## 11. CLI のタスクと desk

触るファイル: `internal/cli/write.go`・`task.go` (`weekdays` → `i18n.Weekday`)・`desk.go`・`desk_thread.go`・`desk_github.go`・`pr_show.go`・`fieldconfirm.go`、`internal/cli/text_task.go`・`text_desk.go` (新)、`internal/cli/lang_test.go` (新、`withLang`)

- [x] 11.1 人向けの出力の文言を組に (`--json` の値は変えない)
- [x] 11.2 テスト: `withLang(t, i18n.En)` で `task list`・`task show`・`task create`・`desk` の主なコマンドを動かし、stdout・stderr に日本語の文字がない (データは ASCII)。`--json` の出力は日本語のときと同じ

- 段 11 からの申し送り: タスクの文言は `text_task.go`、desk の文言は `text_desk.go` に置いた。書いたあとの出力の通り道 (`report.go` の `pushText`・`tLocalOnlyDone` (前の `localOnlyDone`)・捨てた変更の案内)、`context.go` の `noteContext` (組 `tCtx*` を受け取る)、`lazy.go` (プロジェクトのタスクの取得)、`project.go` の `onlineAsana` のエラーも、主なコマンドを英語にするためにこの段で移した。表示の関数は言語を引数に取る (`printTaskTable`・`printTaskDetail`・`printTaskPulls`・`printAnchored`・`printThread`・`printFieldPlan`・`formatDue`・`taskRows`・`githubRows`・`noteUnapplied`・`threadNote` など)。`confirmDelete` は消すものを組 (`tWhatComment` など、`timetracking.go` も) で受け取る。`reworded` は `say func(i18n.Lang) string` と `Localize` を持てる。英語のテストは `lang_test.go` (`withLang`・ASCII の `langCLIEnv`)。段 12 で残るもの: ヘルプの「`"作業メモ" (work notes)`」などの日本語 (12.1)、`dryrun.go` (`--dry-run` の見出し・`errDryRunSend`・`resolveLabels`。`--dry-run` を英語のテストに入れていないのはこのため)、`project.go`・`ghprojects.go` (`githubItemStatus` ほか)・`inbox.go` の `i18n.Ja` 3 か所・`printAnnounced` の `i18n.Default()` (言語を引数に取る形に)、そのほか `rg` が拾う残り (`ghprojects.go` の `printGitHubFetched` の「（GitHub %sの情報）」は、英語の `task list` に GitHub の Item が入ると出る)。`--dry-run --json` の `description` (`task send` の下見) は、`DescribeOp` と同じく言語に従う。`dryrun.go` を移すときに、design.md 5 章に「JSON の中の人向けの文 (`description`・`placed`・`note`) は MCP の `Note` と同じ例外として訳す」と足す。`pr_show.go` の `pullLine`・`freshnessLine` を英語で確かめるテストはまだない。archtest の表への `internal/cli` は段 12

## 12. CLI の残りと MCP

触るファイル: `internal/cli/ghprojects.go`・`project.go`・`goals.go`・`git.go`・`template.go` (`what == "タスク"` は値で比べる、複製の名前のヘルプ)・`api.go`・`ghfield.go`・`report.go` と残り (ヘルプ・`auth`・`sync` の英語は触らない)、`internal/mcpserver/ghprojects.go`・`pull_reviews.go`・`pulls.go`・`desk_github.go`・`projects.go`・`templates.go`・`desk.go`・`tasks.go`・`io.go` (複製の名前の説明)、`internal/cli/text_*.go`・`internal/mcpserver/text.go` (新)

- [x] 12.1 文言を組に。道具の説明とヘルプの「`"作業メモ" (work notes)`」(`mcpserver/io.go`・`desk.go`・`register.go`、`cli/write.go`・`desk.go`) を、agent-guide と同じ「`"作業メモ" or "Work notes"`」にする (文書の写しも)。MCP の `Note` は `s.Lang` で作る。構造化した結果の値と `redact` の役割名は変えない
- [x] 12.2 テスト: 英語で、残りのコマンドと MCP の道具 (`pull_reviews` の省略のメモ、引数の誤り、GitHub の上限) に日本語の文字がない。archtest の表に `internal/cli`・`internal/mcpserver`

- 段 12 からの申し送り: CLI の文言は `text_github.go`・`text_project.go`・`text_goal.go`・`text_git.go`・`text_dryrun.go`・`text_template.go`・`text_api.go`・`text_misc.go`・`text_help.go`、MCP は `internal/mcpserver/text.go` に置いた。表示の関数は言語を引数に取る (`printGitHubItem`・`printProjectOverview`・`printGoalList`・`printGitScan`・`hookScript`・`printNotifications`・`printSearches`・`printWorkContext`・`printTimeEntries`・`printCommentPlan`・`printAnnounced`・`capItem` など)、`takeDiscards` は `app` のメソッド。git のフックは言語に従い、`isOurHook` は日本語と英語のどちらの台本も自分のものと見る。ヘルプは英語のまま、日本語の名前は `quoteBoth` で「`"<英語>" or "<日本語>"`」と両方を挙げる (agent-guide も。docs/agents.md・docs/en/agents.md を合わせた)。MCP の道具の説明 (英語だけ) が挙げる値の日本語 (`![画像]`・`redact` の役割名・期日の項目名) は archtest の `quotedWords` で許す。英語のテストは `cli/lang_rest_test.go`・`mcpserver/lang_en_test.go`。残るもの: `root.go` の `cliMessage` と `write.go` の `reworded.Error` の `i18n.Default()` (言語の決まる前のエラー用にそのまま)、docs/en の TUI の説明の「(work notes)」などは日本語の画面の写しなのでそのまま。同期のあとのコマンドと TUI は 13.1 で確かめる

## 13. 全体の英語のテスト

触るファイル: `internal/cli/lang_e2e_test.go` (新)、`internal/archtest/texts_test.go`、取りこぼしの見つかったファイル

- [x] 13.1 `ASAGAO_LANG=en` で `fakeasana` (ASCII のデータ) を相手に、同期のあとの主なコマンドと TUI の主な画面に日本語の文字がない。見つかった取りこぼしを直す
- [x] 13.2 archtest の「日本語のリテラルを書けないパッケージ」の表が、`scripts/` を除くすべてのパッケージを覆う
- [x] 13.3 英語だけの直書きの検査 (`internal/archtest/texts_test.go`): 入り口 (`tui`・`cli`・`mcpserver`) で、利用者に見せる場所 (`errors.New`・`fmt.Errorf`・`fmt.Fprint*` の書く先が利用者の出力のもの・画面に描く関数) の引数に、文字が入った文字列リテラルを直に渡していない。例外 (キーの名前・JSON の項目名・コマンド名・`%s` だけの書式など) は表で許す。今ある直書きは組に移す
- 段 13 からの申し送り: 同期のあとの英語の確かめは `cli/lang_e2e_test.go` (ASCII の偽の Asana で、主なコマンド・`git scan`・TUI の主な画面。取りこぼしは見つからなかった)。archtest の `noJapanesePackages` は `scripts/` を除く全パッケージを覆い、覆っていないパッケージを `TestNoJapaneseTableCoversAll` が見つける (`i18n` の `weekdaysJa` は `frozenVars`)。英語の直書きの検査は `TestEntriesWriteNoEnglishOutsidePairs` (`isSentence`: fmt の動詞を除いて英単語が 2 つ以上)。見るのは `errors.New`・`fmt.Errorf` の書式、`fmt.Fprint*` の引数、`WriteString`・`Render` の引数、MCP の `Note` (と `note` 変数) に入れる値の中のリテラル全部、名前が `…Note`・`…note` の定数・変数の値 (組を除く) と関数の `return` の値。ツールの説明に足す英語の文の定数は `…Caution`・`…Desc` と名付ける。例外は `englishOnlyFiles` (`cli` の `auth.go`・`auth_github.go`・`sync.go`・`root.go`) と `englishAllowed` (`config [keys]` の設定のエラー、コマンド名 `asagao reset`)。MCP の `Note` とエラーは `mcpserver/text_notes.go`・`text_errors.go` の組にして `s.Lang` で言う (`dryRunOutput`・`commentDryRunOutput` は `l` を取り、`madeOutput`・`localOnlyOutput`・`localProjectOutput` は `Server` のメソッドに)。`safeError` (send_to_github) は `Localize(l)` を持つ。app の `DeskPlaced.Note(l)`・`Query.ThreadNote(ctx, l, g)`・`ReadThread` のエラーも組に (`app.NoteLocalOnly` は消した)。CLI の `--json` の `note` (手元だけの書き込み・送ったあと) と `task show --json` の `local_note` は `cli/text_desk.go` の組に。mcpserver のテストで英語の文を確かめるものは `connectEn`・`connectAsEn` (`Lang: i18n.En`) と `enMsg(err)` を使う。検査で拾えないもの: 1 語だけのリテラル、名前に note の付かない関数・定数で作る文 (`cli/hook.go` の `PermissionDecisionReason` は英語のまま)、`fmt.Sprintf` の結果を `Note` 以外の項目に入れるもの、テストを動かす OS 向けでないファイル (archtest は `GoFiles` だけを読む)。MCP のエラーの手順の名前 (`projects.go` の `members`・`archive`・`fields (queued)`) は英語のまま組に入る。agent から来た gid・パスを `%s` で入れるエラー (`tErrUploadNotAllowed`・`tErrCopyLocalAlready`・`tErrCopyGitHub`) は前から termsafe を通していない (`brief.go` の `"markdown: "` の前置きは引数の名前なのでそのまま)。`GOOS=windows go build ./...` は `imageview` で前から通らない (この段とは別)

## 14. 文書と `auto` の切り替え (design.md 8 章)

触るファイル: `internal/i18n/detect.go` (`auto` をロケールに従わせる)、`docs/en/*.md` (多いのは `tui.md`・`local.md`・`github.md`・`cli.md`)、`docs/setup.md`・`docs/en/setup.md`、`README.md`・`README.ja.md`、`internal/tui/docs_test.go` (新)、`internal/tui/marks_test.go`、`internal/cli/docs_test.go`

- [x] 14.1 `auto` を `LC_ALL`・`LC_MESSAGES`・`LANG` に従わせる。テストを直す
- [x] 14.2 docs/en の日本語の表示の引用を英語の表示に直す。日本語の文書を変えたら同じコミットで英語版も
- [x] 14.3 言語の決め方と設定を docs/setup.md・docs/en/setup.md に (今まで日本語だった人への案内を含む)。README の「TUI は日本語だけ」の行を直す
- [x] 14.4 テスト: docs/tui.md・docs/en/tui.md の space メニューの表と `actions()` の名前 (日本語・英語)、印の表を docs/en/tui.md にも、docs/en/*.md に例外の表のほか日本語の文字がない
- 段 14 の覚え書き: `auto` は言語の部分 (`_`・`-`・`.`・`@` の前) が `ja` なら日本語 (`jam_JM` は英語)。space メニューの照合 (`tui/docs_test.go`) は、文書の表の説明が `actions()` の `label` と一致しないので、グループの見出し (`groupTitle`) とその下のキー (`helpMenuKey`) で比べる。英語の文書に残してよい日本語は `cli/docs_test.go` の `englishDocsJapanese` (作業メモは引用符付きだけ、redact の役割名、`画像`、期日の項目名、日付の入力の語、agent-guide の `quoteBoth`、README の日本語版へのリンク)。画面写真の台本 (`scripts/demodata/env.sh`) は `ASAGAO_LANG=ja` で日本語に固定した。英語の画面写真はまだない

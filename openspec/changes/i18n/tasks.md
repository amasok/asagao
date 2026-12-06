# タスク

段ごとに PR を分ける。どの段も `go build ./... && go vet ./...` と、変えたパッケージの `go test -race ./internal/<pkg>/...` が通り、日本語の表示は今と同じ (今のテストを直さずに通る)。段 3〜6 は `keymap.go`・`view.go` を共有するので順に進める。各段の「残り」は `rg -n '"[^"]*[\p{Hiragana}\p{Katakana}\p{Han}]' <ファイル>` で拾う (コメントは対象外)。

## 1. 仕組み (design.md 2・3・4 章)

触るファイル: `internal/i18n/i18n.go`・`detect.go`・`errors.go`・`i18n_test.go` (新)、`internal/settings/settings.go` (`UIConfig.Language`)、`internal/config/config.go` (`Default`・`validate`)、`internal/cli/root.go` (`Wiring.Getenv`、`PersistentPreRunE` で `Detect`・`SetDefault`、`a.lang`)、`internal/cli/tui.go` (`tui.Deps.Lang`)、`internal/cli/mcp.go` (`Server.Lang`)、`internal/tui/model.go` (`Deps.Lang`・`Model.lang`)、`internal/mcpserver/server.go` (`Server.Lang`)、`internal/testguard/testguard.go` (`ASAGAO_LANG=ja`)、`internal/archtest/rules_test.go` (`layers` に `internal/i18n`)、`internal/archtest/calls_test.go` (`SetDefault` は cli/root.go だけ)、`internal/archtest/texts_test.go` (新)

- [ ] 1.1 `i18n`: `Lang`・`Text`・`New`・`NewN`・`In`・`F`・`N`・`Weekday`・`HasJapanese`・`SetDefault`・`Default`・登録表と `Problems` (3.3 の 1〜3)。テスト: `%[2]s` を含む引数の比べ方、`NewN` の 1 と 2、`Problems` がそれぞれの誤りを見つける
- [ ] 1.2 `Detect`: 2 章の順番。テスト: `ASAGAO_LANG`・設定・`LC_ALL`・`LC_MESSAGES`・`LANG` の組み合わせ、`ja-JP`・`ja_JP.UTF-8`・`C`・空・知らない値
- [ ] 1.3 `Error`・`Errorf`・`Message`: `%w` の相手を `Unwrap` でき、`Message` が包みの中まで同じ言語で作る。`errors.Is`・`As` が効く
- [ ] 1.4 `[ui] language` (`auto`・`ja`・`en`・空) と `validate` のエラー。テスト
- [ ] 1.5 root で決めて `a.lang`・`SetDefault`、TUI と MCP に渡す。`testguard` が `ASAGAO_LANG=ja` を置く。テスト: `ASAGAO_LANG=en` で root を動かすと `a.lang` が英語、設定の `language = "ja"` が `LANG=en_US.UTF-8` に勝つ
- [ ] 1.6 archtest: `layers`、`SetDefault` の呼び出し場所、`texts_test.go` (登録表の検査と、`i18n.New` を呼ぶパッケージの import の漏れ。日本語のリテラルの検査は、対象のパッケージの表を空で用意する)

## 2. 表示名 (`internal/ui/format`)

触るファイル: `internal/ui/format/*.go` (表示名を返す関数に `l i18n.Lang`、`text.go` (新) に組)、呼ぶ側 (tui 15・cli 11・mcpserver 1 ファイル。`rg -l 'format\.' internal/tui internal/cli internal/mcpserver`)、`internal/archtest/texts_test.go` (import と、日本語のリテラルの検査に `internal/ui/format`)

- [ ] 2.1 `StatusTypes` は値と組に、`StatusLabel`・`OpStateLabel`・`OpLabel`・`FieldLabel`・`KindLabel`・`GoalStatusLabel`・`DescribeOp`・`DescribeChange`・`TaskBadges`・`desk.go`・`fieldchange.go`・`github.go`・`pullreviews.go`・`thread.go` の関数と定数 (`VerifyNote`・`BriefForbiddenMessage` は組の変数に)
- [ ] 2.2 呼ぶ側は `m.lang`・`a.lang`・`s.Lang` を渡す
- [ ] 2.3 テスト: 今の format のテストは日本語で通る。英語で、どの関数も日本語の文字を返さない (Asana の値はそのまま)

## 3. TUI の枠 (キーの案内・メニュー・ヘルプ・フッター)

触るファイル: `internal/tui/keymap.go` (`actions`・`menuPages`・`navHelp`・`footerHints`・`anchorFooter`・`githubFooterHints`・`archiveLabel`)、`internal/tui/view.go` (`renderFooter`・`renderHelp`、状態の行、`weekdays` → `i18n.Weekday`、印・画像・古いコメントの件数)、`internal/tui/model.go`、`internal/tui/overlay.go`、`internal/tui/text_keymap.go`・`text_view.go` (新)、`internal/tui/menu_test.go`、`internal/tui/width_test.go` (新)

- [ ] 3.1 上のファイルの文言を組に。エラーを出すところ (`m.status = err.Error()` など) は `i18n.Message(m.lang, err)` に (このファイルのもの。ほかは各段で)
- [ ] 3.2 カレンダーの曜日の列の幅を言語で決める
- [ ] 3.3 テスト: `menu_test.go` の大きさの表を日本語と英語で回す。`width_test.go`: 英語で一覧・詳細・ボード・カレンダー・ヘルプ・メニューを 80x24 に描き、行の幅が 80 以下・`…` で切れない・日本語の文字がない

## 4. TUI のタスクの書き込みと編集

触るファイル: `internal/tui/write.go`・`edit.go`・`bulk.go`・`bulkedit.go`・`fields.go`・`deps.go`・`sectiontags.go`・`grouping.go`・`ask.go`、`internal/tui/text_write.go`・`text_bulk.go` (新)、`internal/tui/width_test.go`

- [ ] 4.1 文言を組に、エラーは `i18n.Message`
- [ ] 4.2 テスト: 英語で、一括編集・フィールドの選択・依存の選択・セクションのタグ・質問の画面を描き、幅と日本語の文字を確かめる

## 5. TUI のプロジェクト・ゴール・GitHub

触るファイル: `internal/tui/projects.go`・`project_overview.go`・`goals.go`・`ghprojects.go`・`ghwrite.go`・`pulls.go`・`anchor.go`、`internal/tui/text_project.go`・`text_github.go` (新)、`internal/tui/width_test.go`

- [ ] 5.1 文言を組に、エラーは `i18n.Message`
- [ ] 5.2 テスト: 英語で、プロジェクトの概要・ゴール・GitHub Projects・PR の一覧・アンカーを描いて確かめる

## 6. TUI の desk と残り

触るファイル: `internal/tui/desk.go`・`desksend.go`・`desksend_github.go`、`internal/tui` の残りのファイル (`rg` で拾う)、`internal/tui/text_desk.go` (新)、`internal/tui/width_test.go`、`internal/archtest/texts_test.go` (日本語のリテラルの検査に `internal/tui`)

- [ ] 6.1 文言を組に、エラーは `i18n.Message`
- [ ] 6.2 テスト: 英語で、desk の一覧・送る画面・outbox を描いて確かめる。archtest で `internal/tui` に `i18n.New` の外の日本語のリテラルがない

## 7. CLI のタスクと desk

触るファイル: `internal/cli/write.go`・`task.go` (`weekdays` → `i18n.Weekday`)・`desk.go`・`desk_thread.go`・`desk_github.go`・`pr_show.go`・`fieldconfirm.go`、`internal/cli/text_task.go`・`text_desk.go` (新)、`internal/cli/lang_test.go` (新、`withLang`)

- [ ] 7.1 人向けの出力の文言を組に (`--json` の値は変えない)。エラーを出すところは `i18n.Message(a.lang, err)`
- [ ] 7.2 テスト: `withLang(t, i18n.En)` で `task list`・`task show`・`task create`・`desk` の主なコマンドを動かし、stdout・stderr に日本語の文字がない (データは ASCII)。`--json` の出力は日本語のときと同じ

## 8. CLI の残りと MCP

触るファイル: `internal/cli/ghprojects.go`・`project.go`・`goals.go`・`git.go`・`template.go`・`api.go`・`ghfield.go`・`report.go` と残り (`rg` で拾う。ヘルプ・`auth`・`sync` の英語は触らない)、`internal/mcpserver/ghprojects.go`・`pull_reviews.go`・`pulls.go`・`desk_github.go`・`projects.go`・`templates.go`・`desk.go`・`tasks.go` (結果のメモとエラー)、`internal/cli/text_*.go`・`internal/mcpserver/text.go` (新)、`internal/archtest/texts_test.go` (日本語のリテラルの検査に `internal/cli`・`internal/mcpserver`)

- [ ] 8.1 文言を組に。MCP のエラーと `Note` は `i18n.Message(s.Lang, err)`。構造化した結果の値と `redact` の役割名は変えない
- [ ] 8.2 テスト: 英語で、残りのコマンドと MCP の道具 (`pull_reviews` の省略のメモ、引数の誤り、GitHub の上限) に日本語の文字がない。archtest の検査

## 9. app のエラー

触るファイル: `internal/app` のテスト以外 (多いのは `desk_route.go`・`quickadd.go`・`ask.go`・`desk_send.go`・`desk.go`・`ghprojects_query.go`・`ghfields.go`・`grouping.go`・`pulllink_manual.go`・`fields.go`、`briefs.go`・`remote.go`・`taskops.go`・`kind.go` の sentinel)、`internal/app/text_*.go` (新)、`internal/archtest/texts_test.go`

- [ ] 9.1 日本語の `fmt.Errorf`・`errors.New` を `i18n.Errorf` に。エラーの型 (`FieldError`・`DeskUnsupportedError`・`DeskNotSavedError`・`StateError`・`ReadOnlyPlaceError`・`SearchError`) に `Localize`。`wordedError` の 2 つの言い方を組に
- [ ] 9.2 `AskText` の見出しは言語を引数で受け取る (呼ぶ入り口が渡す)
- [ ] 9.3 テスト: 代表のエラーで `i18n.Message(i18n.En, err)` に日本語の文字がなく、`errors.Is`・`As` が今のまま効く。archtest の検査に `internal/app`

## 10. domain のエラーと全体の英語のテスト

触るファイル: `internal/domain/desk/desk.go`・`pullreq/pullreq.go`・`task/fields.go`・`task/kind.go`・`outbox/append.go`・`project/project.go`・`timetrack/timetrack.go` ほか (`rg` で拾う)、各パッケージの `text.go` (新)、`internal/archtest/texts_test.go`、`internal/cli/lang_e2e_test.go` (新)

- [ ] 10.1 domain のエラーと表示の文を組に (`desk.DefaultProjectName` は design.md 10 章 2 の決めたとおり)
- [ ] 10.2 テスト: `ASAGAO_LANG=en` で `fakeasana` (ASCII のデータ) を相手に、同期のあとの主なコマンドと TUI の主な画面に日本語の文字がない。archtest の検査に `internal/domain/...`

## 11. 文書 (design.md 8 章)

触るファイル: `docs/en/*.md` (多いのは `tui.md`・`local.md`・`github.md`・`cli.md`)、`docs/setup.md`・`docs/en/setup.md` (`[ui] language`・`ASAGAO_LANG`)、`README.md`・`README.ja.md`、`internal/tui/docs_test.go` (新)、`internal/tui/marks_test.go`、`internal/cli/docs_test.go`

- [ ] 11.1 docs/en の日本語の表示の引用を英語の表示に直す。日本語の文書を変えたら同じコミットで英語版も
- [ ] 11.2 言語の決め方と設定を docs/setup.md・docs/en/setup.md に。README の「TUI は日本語だけ」の行を直す
- [ ] 11.3 テスト: docs/tui.md・docs/en/tui.md の space メニューの表と `actions()` の名前 (日本語・英語)、印の表を docs/en/tui.md にも、docs/en/*.md に例外の表のほか日本語の文字がない

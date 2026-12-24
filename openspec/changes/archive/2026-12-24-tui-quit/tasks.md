# タスク

設計のレビューと利用者の確認のあとに実装する。2 段で、段ごとに担当を替えてよい (2 は 1 の `tui.Closing` を使う)。2 つの段を同じ PR に入れる。マイグレーションは無い。本物の TUI・store・Asana は使わない (一時の `XDG_*`)。

## 1. TUI の中の判定と終了 (design-state.md)

- [x] 1.1 `internal/tui/holds.go` (新規): `hold`・`holds`・`(*Model).composing`・`(*Model).unsaved`。`internal/tui/arrive.go` の `composing` を移す (`move` の答えは変えない)
- [x] 1.2 `internal/tui/proposals.go`: `rewritten` に作ったときの文、`updateProposals` の `proposalsAppliedMsg` で覚える (`applyProposals` の `in` をメッセージに入れる)、数えるかの関数。`proposalverbs.go` の `dropProposals` で外した分を数えない。`desk.go` の `deskTick` の読みで、無くなった会話の分を捨てる (`rewritten` が空でないときだけ)。`chatlist.go`・`chatlistverbs.go` の会話の削除で、その分を捨てる
- [x] 1.2b `Model.leftSaid` と `sayLeft` (`write.go`)、`model.go` の `handleKey` で消す。通す所: `writewindow.go` の `keepTyped` と残したファイルの知らせ (692・720・746 行のあたり)、`anchor.go` (1103 行)・`desk.go` (516 行) の同じ知らせ、`edit.go` の `applyEdit`・`applyComment`・`leftIn`、`desksend.go` の `deskKeepTyped`、`proposalverbs.go` の `onProposalEditor`、`unsent.go`・`ghcomment.go`・`project_brief.go`・`project_overview.go`・`projects.go`・`approval_edit.go` の残したファイルの知らせ。コマンドの中で文を作る所は、結果のメッセージに印を持たせる
- [x] 1.2c `arrive.backAt`: `model.go` の `Update` の `editorDoneMsg`、`internal/cli/tui.go` の `viewImages` が終わりに返すメッセージ
- [x] 1.3 `internal/tui/closing.go` (新規): `work` (数え方)・`doneMsg`・`(*Model).background`・`Closing` (`Init`・`Update`・`View`・`Activity`・`EndedFromOutside`)・`QuitAsked` (頼みのメッセージ。`Claim`・`Answer` の interface を受ける)・`whyNot`・`decide`・門 (`work` の mutex)・`(*Model).busyNow` (2.4)
- [x] 1.4 `background` を付ける: `model.go` (`startSyncAsked`・`scheduleSync`・`retrySyncAfter`・`fetchDetails`・`loadDetailSoon`・`debounceDetail`)、`desk.go` (`deskTick`・`readRevs`)、`approval.go` の `loadApprovals`、`askwatch.go` の `readAgents`、`ask.go` の `askTick`、`lazy.go`、`pulls.go`、`overviewpane.go`・`project_overview.go`、`goals.go`、`templates.go` の取得、`remotesearch.go`、`markdown.go` の画像、`ghprojects.go`・`projects.go`・`timetracking.go` の取得、`approvalsplit.go`・`ghwrite.go` の `tea.Tick`
- [x] 1.5 `internal/readmodel/sync.go` の `SyncOptions.BeginSend`・`ErrEnding`、`internal/sync/syncer.go` の `RunWith`・`sync.go` の `run` (`pushLocked`・`catchUp`)・`parts.go` の `Puller`、`internal/ghsync/push.go` の `pushInSync`。`startSyncAsked` から渡し、`settleDesk` も囲む
- [x] 1.6 `internal/cli/tui.go` の `runTUI`: `tui.NewClosing(m)` でプログラムを作る (ふるまいは変わらない)
- [x] 1.7 テスト: design-state.md 4 章 (1〜8)

## 2. ソケットと CLI、文書 (design.md)

- [x] 2.1 `internal/tuictl/tuictl.go`: `OpStatus`・`OpQuit`・`Request.Until` (`omitempty`)、`Status`・`QuitAnswer` の型と検査、`QuitAsk` (`Claim`・`Answer`)、理由の名前、相手の決め方 `ChooseQuit` (`--to` は `Choose` を使う)。`status`・`quit` の型と決め方は `internal/tuictl/quit.go` に分けた
- [x] 2.2 `internal/tuictl/tuictl_unix.go`: `Options` に `Version`・`Activity`・`Quit`。`answer` の `status`・`quit`、`quit` を渡す 1 つの goroutine、`closing` の接続を持ち続ける変数。呼ぶ側の `ListStatus`・`Quit`・`QuitNamed` (`probeNamed`・`pickNamed`・`lockHeld` を使う) と終わりの確かめ。`tuictl_other.go` に同じ名前。`status`・`quit` の分は `internal/tuictl/quit_unix.go` に分け、`List` の中身を `survey` にして、答えない TUI も返す `ListQuit` を足した
- [x] 2.3 `internal/tuictl/result.go`: `--list` 用の型 (`TUIJSON` を埋め込み、`version`・`activity` は `omitempty`)、`QuitResult`。`TUIJSON` と `Running.JSON` は変えない
- [x] 2.4 `internal/cli/tuisock.go` の `listenTUI`・`setProgram` (版・`Activity`・`Quit` をつなぐ)、`tui.go` の `runTUI` (終わったあとの 1 行)
- [x] 2.5 `internal/cli/open.go` の `openList`・`writeOpenList`・`openCmd` の説明。`internal/cli/quit.go` (新規): `quitCmd`・`runQuit`・頼み直し・結果の文と終了コード。`root.go` に足す
- [x] 2.6 文書: design.md 5 章の表 (`docs/cli.md`・`docs/tui.md` と `docs/en/` を同じコミットで)
- [x] 2.7 テスト: design.md 6 章 (1〜7)
- [x] 2.8 セキュリティの観点を入れたレビュー (ソケットの入力・同時実行・書いた中身が出ないこと)
- [x] 2.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive tui-quit -y`)。`tui-navigation` の `## Purpose` に外から終わらせることを足し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

# 設計: TUI の画面を広げる (ボードの列幅・詳細ペインを隠す) (Issue #243)

## 1. 今の作り

- ボード: `board.go` `renderBoardColumns` が `visible := clamp(w/minBoardColumn, 1, len(cols))` で並べる列の数を決め、`w / visible` を各列の幅にする (残りは最後の列)。`minBoardColumn = 26` は定数。ボードは一覧と詳細の場所を使い、詳細ペインは出さない (`view.go` `renderBody`)。
- リスト: `view.go` `paneWidths` がサイドバー (`sidebarWidth = 28`、`b` で 0)・一覧・詳細 (`detailRatio` %、一覧は `minListWidth = 30` を残す) の幅を返す。`z` / `enter` (`detailnav.go` `openDetail`) は全画面の詳細 (`m.zoom`)。`l` / `→` (`subtasks.go` `expandOrOpen`) はサブタスクが無ければ横の詳細ペインへ移る (`m.focus = paneDetail`)。
- 記憶: `layout.go` の `layoutState` (`detail_ratio`・`hide_sidebar`・`desk_seen`) を JSON で store の `ViewState().SetLayoutState` に書き、起動時に `loadLayout` / `applyLayout` で戻す。どのプロジェクトでも 1 つ。
- タイムラインの `{` / `}` (`timeline.go` `handleTimelineKey`) は 1 日の幅を 1〜4 で変える。覚えない。

## 2. ボードの列幅

### 2.1 キーと段

| キー | 動き |
|---|---|
| `{` | 列を狭く (1 段下げる。並ぶ列が増える) |
| `}` | 列を広く (1 段上げる。並ぶ列が減る) |

- 段: `boardColumnWidths = []int{16, 20, 26, 34, 44, 60}`。既定は 26 (今と同じ)。端の段で押しても何も変わらない (タイムラインの `{` / `}` と同じく知らせは出さない)。
- 段の値は「1 列の最小幅」。並べる列の数は今と同じ式で `w / 段の値` (1 以上・列の数以下)、各列の幅は `w / 並ぶ数`。列が少なく全部並んでいるときは、段を変えても見た目が変わらないことがある (幅いっぱいに広げるため)。
- `board.go`: 定数 `minBoardColumn` を `boardColumnWidths` と `defaultBoardColumn = 26` に置き換え、`m.boardColumnWidth()` (覚えた値が段に無ければ既定) を `renderBoardColumns` が使う。`handleBoardKey` の `switch` に `"{"`・`"}"` を足し、`m.board.colW` を変えて `m.saveLayout()` を返す。選んでいる列 (`m.board.col`) は変えない。左右の送り (`colOffset`) は今の描画の後処理が合わせる。
- GitHub の Project のボード (同じ `renderBoardColumns`) でも同じように効く。
- 段が 16 のとき、カードの中身は 12 文字。`cardLine` は今も幅で切る (`…`) ので、新しい処理は要らない。

### 2.2 画面 (幅 120、サイドバーあり → ボードは 92)

既定 (26): 3 列

```
┌ プロジェクト ─────────┐┌ ● 未着手 (4) ──────────┐┌ ● 進行中 (3) ──────────┐┌ ● レビュー (2) › ──────┐
│ My Tasks             ││ ☐ 見積もりを出す  12/18 ││ ☐ 画面の設計      12/16 ││ ☐ API の確認           │
│ ▸ 開発               ││ ☐ 資料をまとめる        ││ ☐ テストを足す          ││ ☐ 文書の見直し  12/20  │
```

`{` を 2 回 (16): 5 列

```
┌ プロジェクト ─────────┐┌ ● 未着手 ─┐┌ ● 進行中 ─┐┌ ● レビュー┐┌ ● 待ち ───┐┌ ● 完了 › ─┐
│ My Tasks             ││ ☐ 見積もり…││ ☐ 画面の設…││ ☐ API の確…││ ☐ 返事を待…││ ☑ 初回の打…│
```

`}` を 2 回 (44): 2 列

```
┌ プロジェクト ─────────┐┌ ● 未着手 (4) ────────────────────────┐┌ ● 進行中 (3) › ──────────────────────┐
│ My Tasks             ││ ☐ 見積もりを出す（取引先 A の分） 12/18 ││ ☐ 画面の設計（一覧とボード）    12/16 │
```

(列の題名の `(数)` は幅が足りなければ今と同じく `…` で切れる。)

## 3. 詳細ペインを隠す

### 3.1 キー

| キー | 動き |
|---|---|
| `\` | リストの詳細ペインを隠す / 出す (一覧が全幅になる) |

- `keymap.go` `actions` の「表示」に足す: `{id: "hide_detail", key: "\\", shortcut: []string{"\\", "¥"}, group: groupView, label: tActHideDetail, ctx: ctxSidebar | ctxList | ctxDetail, ready: (*Model).detailPaneToggleable, run: func(m) { return m.layoutKey("\\") }}`。space メニューでも `\`。`[keys]` で変えられる (`hide_detail`)。
- **日本語キーボード**: Mac の JIS 配列では ¥ キーが `¥` (U+00A5) を送り、`\` は option+¥ になる。そのため直接のキーに `¥` も足し、`runMenuKey` は `¥` を `\` として探す (space のあとの `¥` でも動く)。ヘルプ・文書の表記は `\` だけにし、文書に「JIS 配列では ¥ でも」と 1 行書く。
- `ready` (`detailPaneToggleable`): リスト表示で横に詳細ペインが出る画面のときだけ。`!m.zoom && !m.narrow() && !m.boardActive() && !m.timelineActive() && !m.calendarActive()`。ボード・タイムライン・カレンダー・全画面の詳細・狭い端末では出さない (押しても何も起きない)。
- 手元の動き・進み具合・見つからない の一覧にも横の詳細ペインがあるので、`deskActivityAction` (keymap.go) の通す操作 (`sidebar`・`wider`・`narrower`) に `hide_detail` を足す。
- `layout.go` `layoutKey` に `"\\"` を足す: `m.hideDetail = !m.hideDetail`、`m.fixDetailFocus()` (3.2)。`saveLayout` を返す。

### 3.2 隠しているあいだ

- **判定は 1 つの関数**: `layout.go` に `(m *Model) detailHidden() bool { return m.hideDetail && m.detailPaneToggleable() }`。`paneWidths`・ヘッダー・`tab`・`expandOrOpen`・`<` / `>` はどれもこれで決める。狭い端末・全画面・ボードなどでは偽なので、そこでの動きは今のまま。
- `paneWidths`: `m.detailHidden()` なら `(side, m.width-side, 0)`。
- `tab` / `shift+tab` (`model.go` `handleKey`): `m.detailHidden()` なら、タイムラインと同じく、サイドバーと一覧だけを行き来する。サイドバーも隠していれば一覧のまま。狭い端末では今のまま詳細へも行く。
- `l` / `→` (`subtasks.go` `expandOrOpen`): `m.detailHidden()` で、サブタスクが無い (または開いている) とき、横の詳細ペインへ移る代わりに `openDetail` (全画面) を開く。タイムラインの `l` (timeline.go `handleTimelineKey`) とそろえる。
- `enter`・`z` は今も全画面なので変わらない。全画面から `esc` で戻ると一覧 (今の `back` のまま)。
- **見えない詳細にフォーカスを残さない**: `(m *Model) fixDetailFocus()` は、`m.detailHidden() && m.focus == paneDetail` なら `m.focus = paneList` にする。呼ぶのは `layoutKey` (隠したとき)・`applyLayout` (起動時、覚えた値が届く前に詳細へ移っていた場合)・`tea.WindowSizeMsg` (model.go。狭い端末で詳細へ移ってから広げた場合)。
- 詳細の読み込み (カーソルを動かしたときの `loadDetailSoon`) は今のまま続ける。全画面を開いたときにすぐ出るため。`layoutDetail` (view.go) は、詳細の幅が 0 のときは今の `syncDetailWidth` と同じく幅を変えない (1 文字幅での無駄な描き直しをしない)。
- `<` / `>` (`layoutKey`): `m.detailHidden()` のときに押すと、幅 (`detailRatio`) は変えずに詳細ペインを出す (`m.hideDetail = false`)。ボード・タイムライン・カレンダー・全画面・狭い端末で押したときは今のまま幅だけを変え、隠す設定は変えない。
- ヘッダーの左 (`view.go` の `[ボード]` の隣) に `[詳細なし]` (`tHeadNoDetail`、英語 `[No detail]`) を出す。詳細が見えないことに気付けるように。出すのは `m.detailHidden()` のときだけ。
- 詳細ペインへ移るほかの道 (`calendar.go` の日のタスク・`board.go` の `z`) は、どれも `m.zoom = true` を一緒に立てるので変えない。

### 3.3 画面 (幅 120)

今 (詳細 40%)

```
 開発  [未完了]                                                     ● 同期済み 15:04
┌ プロジェクト ─────────┐┌ 開発 (12) ──────────────────────┐┌ 詳細 ──────────────────────┐
│ My Tasks             ││ ▾ 未着手                       ││ 見積もりを出す             │
│ ▸ 開発               ││   ☐ 見積もりを出す       12/18 ││ 担当: 自分   期日: 12/18   │
│   運用               ││   ☐ 資料をまとめる             ││                            │
```

`\` のあと

```
 開発  [未完了]  [詳細なし]                                         ● 同期済み 15:04
┌ プロジェクト ─────────┐┌ 開発 (12) ─────────────────────────────────────────────────────────────┐
│ My Tasks             ││ ▾ 未着手                                                              │
│ ▸ 開発               ││   ☐ 見積もりを出す（取引先 A の分）  自分  #見積  12/18                │
│   運用               ││   ☐ 資料をまとめる                                                    │
```

`b` も押すと一覧だけが端末の幅いっぱいになる。`enter` で全画面の詳細、`esc` で戻る。

## 4. 記憶

- `layoutState` に 2 つ足す: `BoardColumn int \`json:"board_column,omitempty"\``・`HideDetail bool \`json:"hide_detail,omitempty"\``。
- `applyLayout`: `BoardColumn` が `boardColumnWidths` に無ければ (0 を含む) 既定のまま。`HideDetail` はそのまま入れる。
- `saveLayout`: 今の 3 つに 2 つを足して書く。`omitempty` なので、既定のままなら今と同じ JSON。
- プロジェクトごとには分けない (今の `detail_ratio`・`hide_sidebar` と同じく 1 つ)。列の多いプロジェクトだけ狭くしたい場合は、開くたびに `{` / `}` を押す。
- 古い版で開くと、知らない項目は読み捨てられ、古い版が書くと消える (既定に戻るだけ)。スキーマの移行は無い (値は今の 1 つの文字列の中)。

## 5. キーのぶつかり

- `{` / `}` はタイムラインだけで使っている (`handleTimelineKey`、`ctxList` のタイムライン)。ボード (`ctxBoard`) では空いている。同じ「幅を変える」意味でそろえる。
- `\`・`¥` はどの画面の直接のキーにも、space メニューにも無い。利用者が前から `[keys]` で別の操作を `\` / `¥` に当てていると、`available()` の順で先に並ぶ方が動く。今の `KeyConflicts` の注意が出るので、それに任せる。
- キーはぶつからないが、#244 も `board.go` の `handleBoardKey` の `switch`・`renderBoardColumns` (`boardRows()` に分ける)・`model.go` `handleKey`・`navHelp` の `ctxBoard`・docs/tui.md のボードの表を変える。取り込みでぶつかるので、後から入れる方が両方を残す。
- 並行する #244 (`openspec/changes/vim-navigation/`) が使うキーは `ctrl+f` / `ctrl+b`・`ctrl+d` / `ctrl+u` (ボード・サイドバー・ピッカーにも)・ボードの `0` / `$`・リストの `(` / `)`。どれとも重ならない。#244 は `{` / `}` を使わない (同 design.md 1 章で「タイムラインの `{` `}`」として今あるキーに数えている)。
- `[keys]` で `{`・`}` を別の操作に当てたときは、今のタイムラインと同じく `runShortcut` が先に動き、その操作が勝つ (`{` / `}` は移動・表示のキーとして `[keys]` の対象にしない)。`hide_detail` を `[keys]` で変えたときのぶつかりは、今の `KeyConflicts` の確かめに入る。
- 押したときの文字列: Bubble Tea v2 の `msg.String()` は `{`・`}`・`\` をそのまま返す (`config.toml` では `hide_detail = "\\"`)。

## 6. ヘルプと文書

- `?` の「移動（この画面）」(`keymap.go` `navHelp` の `ctxBoard`) に `{"{ / }", tNavColumnWidth}` (「列を狭く / 広く」、"Narrower / wider columns")。#244 も同じ行に `0 / $` などを足すので、取り込みのときに両方を残す。
- space メニュー・ヘルプの「表示」に `\` (`tActHideDetail`「詳細ペインを隠す / 出す」、"Hide / show the detail pane")。登録で自動的に出る。
- 文書 (docs/tui.md・docs/en/tui.md):
  - 「画面の構成」の詳細の行: 「`<` / `>` で幅を変える、`\` で隠す、`z` / `enter` で全画面」。
  - 「表示」の表: `b` / `<` / `>` の行の下に `\` の行 (表のセルは `` `\` `` と書く。`\\` にしない)。JIS 配列では `¥` でも、と書き添える。
  - 「ボード」の表: `{` / `}` 列を狭く / 広く (幅は 16〜60、覚える)。
  - 「ヘッダー」の表: `[ボード]` の例に `[詳細なし]` を足す。
  - docs/tui.md のボードの表は #244 も書き換える。並行して同じ文書を変えないよう、文書は段 2 でまとめて書き、取り込みの順番はリーダーが決める。

## 7. 入れないもの

- 選んだ 1 列だけを大きくする表示。カードは `enter` / `z` で全画面で読め、`}` で全部の列を広げられるため。
- 一覧のペインを全画面にするキー。`b` と `\` で同じになる。
- CLI・MCP。TUI の画面の幅の話で、CLI・MCP には並べて見せる画面が無い。`asagao keys` の一覧には `hide_detail` が登録から自動で出る。
- プロジェクトごとの記憶、タイムラインの 1 日の幅の記憶。
- ボードの画面の下の行 (`footerHints`) への `{/}`。幅が足りないため、ヘルプ (`?`) と文書に載せるだけにする。
- ボード・カレンダーで `tab` を押すと見えない詳細へ移ってしまう今の動き (model.go `handleKey`)。今からある問題で、この変更の範囲の外 (別の Issue にする)。

## 8. テスト

`internal/tui` に並べる (今の `layout`・`board` のテストの近く)。

- ボード: 幅 92 で既定は 3 列、`{` 2 回で 5 列、`}` 2 回で 2 列 (`renderBoardColumns` の列の題名の数)。端の段で押しても変わらない。`saveLayout` が `board_column` を書く。
- 記憶: `applyLayout` に `board_column: 34`・`hide_detail: true` を渡すと戻る。段に無い値 (0・25・999) は既定 26。
- 詳細を隠す: `\` で `paneWidths` の詳細が 0、一覧が `width - side`。もう一度で戻る。詳細にフォーカスがあるときに隠すと一覧へ。
- 隠しているあいだ: `tab` が詳細へ行かない。`l` (サブタスクなし) で `m.zoom`。`<` / `>` で出る (`detailRatio` は変わらない)。ヘッダーに `[詳細なし]`。`¥` でも、space のあとの `¥` でも切り替わる。
- フォーカス: 狭い端末で `l` で詳細へ移ってから広げる (`WindowSizeMsg`) と一覧にいる。詳細にいるときに `hide_detail: true` の `layoutLoadedMsg` が届くと一覧にいる。
- 効かない場面: ボード・タイムライン・カレンダー・狭い端末・全画面では `\` が `available()` に無い。狭い端末では隠す設定があっても今の 1 ペインで、`[詳細なし]` も出ず、`tab`・`l` で詳細へ行ける。ボードで `>` を押しても隠したまま。
- 手元の動きの一覧でも `\` が使える。
- ヘルプ: `navHelp` (ボード) に `{ / }`。space メニューの表と `actions()` の照合 (`internal/tui/docs_test.go` `TestSpaceMenuInDocs`) が通る。

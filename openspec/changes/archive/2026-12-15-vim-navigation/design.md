# 設計: TUI の Vim ライクな移動 (Issue #244)

## 1. 今のキーと、空いているキー

実際のキー処理 (`model.go` の `handleKey` と各 `handle*Key`) を確かめた結果。

- キーの流れ: 文字を入れる欄・オーバーレイ・ピッカー・space メニュー・ヘルプ → どこでも同じキー (`space` `?` `/` `esc` `q` `tab`) → `runShortcut` (`keymap.go` の `actions` の `shortcut`、`[keys]` で変えられる) → 画面ごとの移動 (`ctxDetail`・`ctxSidebar`・`ctxBoard`・`ctxCalendar`・`ctxList`)。
- `ctrl+d` / `ctrl+u` (と `pgdown` / `pgup`) が動くのは、リスト・詳細・オーバーレイ (`anchor.go`・`approval.go` 2 か所・`ask.go`・`goals.go`・`project_overview.go`・`projects.go`・`pulls.go`・`write.go`) と、space メニュー・ヘルプのページ送り (`keymap.go` の `menuNext` / `menuPrev`)。ボード・サイドバー・ピッカーでは動かない。
- `ctrl+f` / `ctrl+b` はどこにも無い (`shortcut` にも無い)。`f` (絞り込み)・`b` (サイドバー) とは別のキーとして届く (`msg.String()` が `"ctrl+f"`)。
- 使われている記号: タイムラインの `[` `]` `{` `}` `.`、カレンダーの `[` `]` `n` `p` `.`、ボードの `H` `L`、`shortcut` の `+` `=` `-` `_` `|` `&` `*` `!` `~` `;` `@` `>` `<`。space メニューの中の `$` `^` は space の後だけなので、直接の `$` とはぶつからない。
- 空いているもの: `0` `$` `^` `(` `)` (どの画面の直接のキーにも無い)。

## 2. ページ移動

### 2.1 キー

| キー | 動き |
|---|---|
| `ctrl+f` | 1 ページ先へ |
| `ctrl+b` | 1 ページ前へ |
| `ctrl+d` / `pgdown` | 半ページ先へ (今と同じ) |
| `ctrl+u` / `pgup` | 半ページ前へ (今と同じ) |

「1 ページ」(`page`) は、その場で見えている行の数 (最小 1)。「半ページ」(`half`) は、今 `ctrl+d` が動く画面では今の量のまま、新しく足す画面では `max(1, page/2)`。先頭・末尾で止まり、回り込まない。

- リストとボードの `ctrl+f` は、カーソルを `page` 行動かし、表示がそれを追う (今の `ctrl+d` と同じ作り、`ensureListVisible`)。そのため先頭から 1 回目に押すと、表示は少ししか動かず、カーソルが画面の一番下に出る。2 回目からは表示が 1 ページずつ送られる。Vim (表示を送ってカーソルを上端へ) とは違うが、今の `ctrl+d` の動きにそろえる。

### 2.2 共通の小さな関数

新しいファイル `internal/tui/pagekeys.go` に、キーから動く量を出す関数を 1 つ置き、各画面はこれを使う。

```go
// pageDelta is how far a paging key moves: ctrl+f / ctrl+b a page, ctrl+d / pgdown and
// ctrl+u / pgup half a page (both at least 1). ok is false for any other key.
func pageDelta(key string, half, page int) (delta int, ok bool)
```

- `half` は、その画面で今 `ctrl+d` が動く量をそのまま渡す。`ctrl+d` / `ctrl+u` / `pgdown` / `pgup` の動きは変わらない。
- `page` は、その画面で見えている行の数を、描画と同じ計算から渡す (2.4)。今 `ctrl+d` が 10 行固定のオーバーレイ (`ask.go`・`project_overview.go`・`projects.go`・`pulls.go`) でも、`ctrl+f` は 20 行ではなく見えている行の数だけ送る (見ていない行を飛ばさない)。
- `space` で 1 ページ送る画面 (`ask.go`・`pulls.go`・`approval.go` の承認の画面) は、`space` を今のまま残す (量も今のまま)。

### 2.3 画面ごと

| 画面 | 関数 | page / half | 動くもの |
|---|---|---|---|
| リスト (タイムラインを含む) | `model.go` `handleKey` の `ctxList` | `listHeight()` / `max(1, listHeight()/2)` (half は今と同じ) | `moveList(delta)` (カーソル) |
| 詳細 | `detailnav.go` `handleDetailKey` | viewport の高さ (`pageDelta` は使わない) | `ctrl+f` / `ctrl+b` は `m.detail.view.PageDown()` / `PageUp()`。`ctrl+d` / `ctrl+u` は今の `HalfPageDown` / `HalfPageUp` のまま (カーソルは動かさない、今と同じ) |
| ボード | `board.go` `handleBoardKey` | `boardRows()` (2.4) / その半分 | 今の列の中の `m.board.row` |
| サイドバー | `model.go` `handleKey` の `ctxSidebar` | `sidebarRows()` (2.4) / その半分 | `moveScope(delta)` |
| ピッカー | `board.go` `handlePickerKey` | `pickerRows()` (2.4) / その半分 | `p.cursor`。選べない行 (見出し・使えない行) は `nextChoosable` で飛ばす |
| オーバーレイ | 1 章の 9 か所 | 描画の見える行の数 / 今の `ctrl+d` の量 | 今と同じもの (行の位置またはカーソル) |
| space メニュー・ヘルプ (#232) | `keymap.go` の `menuNext` / `menuPrev` | — | `ctrl+f` を `menuNext`、`ctrl+b` を `menuPrev` に足す。どちらも 1 ページ分の表示を送る (半ページは無い。`ctrl+d` / `ctrl+u` と同じ動き) |

- 詳細で `ctrl+f` の後に `j` / `k` を押すと、今の `ctrl+d` と同じく、表示がカーソルの位置へ戻る (`moveDetailCursor` → `scrollToCursor`)。今の動きのまま。
- サイドバーの `moveScope` は、動くたびに一覧を読み直す。ページ移動でも 1 回の移動として 1 度だけ読む (今の `g` / `G` と同じ)。サイドバーには見出しの行 (`sidebarLines`) が混じるので、1 ページはおおよそでよい (見出しの分だけ少なく見える)。
- space メニューで今 `ctrl+f` / `ctrl+b` を押すと、メニューが閉じてそのキーを `runMenuKey` に渡している (何もしない)。変更後はページ送りになり、メニューは閉じない。
- カレンダーは対象外 (1 ページの考えが無い。月は `n` / `p`)。カレンダーで `ctrl+f` などは何もしない。
- パスキーの一覧 (`webkeys.go` `handleWebKeysKey`) と、まとめて操作の確認 (`bulk.go` `handleBulkKey`) は対象外 (短い一覧で、スクロールしない)。

### 2.4 見える行の数を描画と合わせる

キーの処理は描画の高さ `h` を受け取らないので、`m.height` から描画と同じ値を出す関数を足し、描画とキーの両方で使う。描画と別に数えると、端末の大きさや画面の下の行が変わったときにずれる。

- `bodyHeight()` (`view.go`): `render()` の `bodyH` (`max(3, m.height-1-lipgloss.Height(footer))`) を出す。`render()` もこれを使う。
- `boardRows()` (`board.go`): `renderBoardColumns` の `rows := h - 3` と同じ値。`h` は `renderBoard` に渡る高さ (`deskPaneTitle` があって 4 行より高いときは 1 行少ない)。`renderBoardColumns` もこれを使う。
- `pickerRows()` (`board.go`): `renderPicker` の「説明 (`p.body` の折り返しを含む) と案内の後に項目が何行入るか」(`h - 4 - head`)。`renderPicker` もこれを使う。
- `sidebarRows()` (`view.go`): サイドバーのペインの中の行の数 (サイドバーの描画の高さ − 枠と題名)。
- オーバーレイ: `outboxHeight()` (`write.go`) のように、描画が使う見える行の数を返す関数を各オーバーレイに 1 つずつ (無ければ足す)。`ask.go`・`project_overview.go`・`projects.go`・`pulls.go`・`goals.go`・`anchor.go`・`approval.go` の承認の画面。

## 3. ボードの最初・最後の列

| キー | 動き |
|---|---|
| `0` | 最初の列へ |
| `$` | 最後の列へ |

- `board.go` `handleBoardKey` の `switch` に足す。`m.board.col` を `0` / `len(cols)-1` にする。行 (`m.board.row`) は今の `h` / `l` と同じ扱い (移った先の列に合わせて縮める、今の後処理のまま)。表示の左右送り (`colOffset`) は描画が合わせる。
- `^` は足さない。ヘルプで Ctrl と読まれる (`helpMenuKey` が space メニューの `^` に注を付けている) ため。
- `0` / `$` は `H` / `L` (カードを移す) とは別。カードは動かさない。
- 列の中の 1 ページ・半ページは 2 章 (`ctrl+f` / `ctrl+b`・`ctrl+d` / `ctrl+u`)。

## 4. リストの次・前のグループ

### 4.1 キー

| キー | 動き |
|---|---|
| `)` | 次のグループの先頭へ |
| `(` | 今のグループの先頭へ。もう先頭にいれば、前のグループの先頭へ |

- Vim の文 (sentence) の移動 `(` / `)` に当てる。`[` / `]`・`{` / `}` は、タイムライン (リストの見せ方の 1 つ) とカレンダーで別の意味を持つので使わない。タイムラインでもリストと同じに `(` / `)` が動く (`handleTimelineKey` が扱わないキーは `ctxList` に落ちる)。
- ボード・詳細・サイドバー・カレンダーでは何もしない。

### 4.2 動き

`row` の見出し (`isHeader()` で `note` でないもの) をグループの始まりとする。

- 見出しごとに「グループの先頭」を出す: 見出しが `selectable()` (閉じたグループ `collapsed`・空のセクション `empty`) なら見出しの行そのもの、そうでなければ `nextTaskRow(見出し, +1)`。これを行の順に並べ、同じ行を除く (見出しが続くと、いくつかの見出しが同じ先頭になる)。
- `)`: 先頭のうち、カーソルより下にある最初のものへ。無ければ動かない。
- `(`: 先頭のうち、カーソルより上にある最後のものへ。無ければ動かない。カーソルがグループの途中なら今のグループの先頭へ、先頭にいれば前のグループの先頭へ、という動きになる。
- 見出しが入れ子・連続の形 (並行して設計中の 2 段のグループ分け #241 で、親の見出しのすぐ下に子の見出しが来る) でも、先頭の行の並びで決めるので止まらない。
- 見出しの無いリスト (グループ分けなし) では何もしない。受信トレイは日付の見出しがある (`inbox.go`) ので、`(` / `)` で日付ごとに動く。手元の動きなど、見出しを持つほかの一覧も同じ。
- 動いた先は `moveList(target - m.list.cursor)` で選ぶ (詳細の読み込み・見える位置の調整は今の `moveList` のまま)。
- 関数は `collapse.go` に `jumpGroup(dir int) tea.Cmd` として置く (グループの開け閉めと同じファイル)。

### 4.3 例

```
 ▾ 未着手 (3)
   ☐ 見積もりを出す        ← (  で戻る先
   ☐ 打ち合わせの準備
 > ☐ 資料を集める           ← カーソル
 ▸ 進行中 (5)              ← )  で移る先 (閉じたグループは見出し)
 ▾ 完了 (2)
   ☑ 契約を結ぶ
```

`(` をもう一度押すと、前のグループの先頭へ移る (上の例では先頭のグループなので動かない)。

## 5. ヘルプと文書

### 5.1 ヘルプ (`?`) の「移動（この画面）」

`keymap.go` の `navHelp` に行を足す。文言は `text_keymap.go` に日本語と英語の組で足す。

リスト:

```
移動（この画面）
j / k            タスクを移動
l / →            サブタスクを開く
h / ←            閉じる
enter            詳細を開く
g / G            先頭 / 末尾
ctrl+f / ctrl+b  1 ページ送る / 戻す
ctrl+d / ctrl+u  半ページ送る / 戻す
( / )            前 / 次のグループ
tab              ペイン切り替え
```

(`ctrl+f / b` と縮めると、`b` 単独 (サイドバーの切り替え) と読み違えるので、`ctrl+` を両方に書く。今の詳細の `ctrl+d / u` も `ctrl+d / ctrl+u` に直す。)

ボード:

```
移動（この画面）
h / l            列を移動
0 / $            最初 / 最後の列
j / k            カードを移動
ctrl+f / ctrl+b  1 ページ送る / 戻す
ctrl+d / ctrl+u  半ページ送る / 戻す
H / L            カードを左右の列へ移す
enter            詳細を開く
```

- 詳細: 今の `ctrl+d / u スクロール` を `ctrl+d / ctrl+u` と書き直し、その上に `ctrl+f / ctrl+b  1 ページ送る / 戻す` を足す。
- サイドバー: `ctrl+f / ctrl+b`・`ctrl+d / ctrl+u` の 2 行を足す。
- タイムライン: リストと同じ 2 行と `( / )` を足す。
- カレンダー: 変えない。
- 画面の下の行 (`footerHints`) は変えない (幅が足りないため)。
- ピッカーの案内 (`tPickerKeys` 「j/k 移動 enter 決定 esc 取り消し」) は変えない。

### 5.2 文書

docs/tui.md (と同じコミットで docs/en/tui.md) を直す。

- 「キー操作」の前置き: ヘルプのページを切り替えるキーに `ctrl+f` / `ctrl+b` を足す。
- 「移動」の表: `ctrl+f` / `ctrl+b` (1 ページ)、`ctrl+d` / `ctrl+u` (半ページ) を「リスト・詳細・ボード・サイドバー・選ぶ画面・スクロールする画面で同じ (カレンダーを除く)」と書く。`(` / `)` (リストのグループ) を足す。
- 「受信トレイ」: `(` / `)` で日付の見出しごとに動く、と 1 行。
- 「ボード」の表: `0` / `$`、列の中のページ移動を足す。
- 「タスク一覧」「タイムライン」: `(` / `)` を 1 行。
- 注意書き: tmux の既定のプレフィックスが `ctrl+b` なので、tmux の中では `pgup` を使うか、tmux の設定を変える、と 1 行。
- スクロールする画面の表 (「未送信の変更・競合」「手元の画面」「エージェントに聞く」) の `ctrl+d` / `ctrl+u` の行に `ctrl+f` / `ctrl+b` を足す。

## 6. 入れないもの

- ペイン間の移動 (`ctrl+w h` / `ctrl+w l` など) は、今回は入れない。
- 画面の中の上端・中央・下端への移動 (Vim の `H` / `M` / `L`) は、今回は入れない。

## 7. ぶつかりと決めごと

- `[keys]` で利用者が `0`・`$`・`(`・`)`・`ctrl+f`・`ctrl+b` を操作に当てたときは、今と同じく `runShortcut` が先に動き、その操作が勝つ (移動のキーは `[keys]` の対象外で、`KeyConflicts` の確かめにも入れない)。既定のキーにはぶつかりは無い。
- 文字を入れる欄 (検索・プロンプト) は、モーダルとして先に処理されるので、`ctrl+f` / `ctrl+b` (カーソルの左右) の動きは変わらない。
- `pgdown` / `pgup` は半ページのまま (今と同じ)。Vim と違い 1 ページにはしない。

## 8. テスト

`internal/tui` のテスト (今の `*_test.go` の作り方に合わせ、`Model` にキーを送って状態を見る)。

- `pageDelta`: 4 つのキーの量と、ほかのキーで `ok == false`、`half`・`page` が 0 のときも 1 以上動く。
- リスト: 30 行・`listHeight()` が奇数と偶数の高さで、`ctrl+f` がカーソルを `listHeight()` 行下へ、`ctrl+b` で戻る。末尾・先頭で止まる。`ctrl+d` の量が今と同じ。
- 詳細: 長い詳細で `ctrl+f` が `YOffset` を viewport の高さだけ進める。
- ボード: 列の中で `ctrl+d` / `ctrl+f` が `board.row` を進め、末尾で止まる。`0` / `$` で `board.col` が端へ。`0` / `$` はカードを移さない (outbox に何も積まれない)。
- 描画との一致: 高さを変えて描画したとき、ボードの列のカードの行数が `boardRows()` と等しい (`deskPaneTitle` のある手元のプロジェクトと、無いプロジェクトの両方)。ピッカーで `p.body` が折り返す形のとき、`ctrl+f` の後に選んでいる項目が描画に出ている。
- サイドバー: `ctrl+d` が `scopeCursor` を進め、末尾で止まる。
- ピッカー: 見出し入りの項目で `ctrl+f` が選べる行に止まる。
- オーバーレイ: 1 章の 9 か所を表にしたテスト。それぞれで、`ctrl+d` / `pgdown` が今と同じ量、`ctrl+f` が見える行の数だけ動く。`ask`・`pulls`・承認の画面で `space` が今までどおり送る。offset を動かす画面 (`ask`・`overview`・`statuses`・`pulls`・`outbox`) で、末尾を越えて `ctrl+f` を押し、`View()` を挟んだあと `ctrl+b` 1 回で末尾より前へ戻る。
- ヘルプ: `ctrl+f` / `ctrl+b` でページが変わり、閉じない。space メニュー: `ctrl+f` でページが変わり、メニューが閉じない (今は閉じる)。
- グループ: 4.3 の形で `)` が次の見出し (閉じたグループ) へ、`(` が今のグループの先頭へ、もう一度で前のグループへ。空のセクションの見出しに止まる。見出しが 2 つ続く形 (中身のない親の見出しのすぐ下に子の見出し) で `(` / `)` が止まらずに動く。グループの無いリストで動かない。タイムラインでも動く。
- `navHelp` に新しいキーが出る (日本語・英語)。

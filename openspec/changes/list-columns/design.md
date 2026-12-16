# 設計: 一覧の行に出す項目を `"` で選ぶ (Issue #271)

文書は 3 つに分ける。この design.md は全体の形・覚え方・リストの列・色・テスト。
- [design-views.md](design-views.md): 名前付きビューの `columns` と、CLI・MCP の入力の検査。
- [design-picker.md](design-picker.md): `"` の一覧 (3 つの項目・並べ替えのキー・マウスのドラッグ)。

## 1. 今の作り

- ボードの `"` (#259、`internal/tui/cardfields.go`) は「カードの表示」の一覧を開き、プロジェクトのカスタムフィールド (GitHub の Project ではそのフィールド) だけを切り替えで選ぶ。担当者・期日・タグは選べず、カードにいつも出る (`boardcard.go` `cardRows`)。並べ替えはできない (選んだフィールドはプロジェクトの順)。
- 選んだものは store の表示の記憶 `ui:card_fields:<project>` に `{"fields":[…]}` で覚える。鍵が無い = 選んでいない (重要な単一・複数選択のフィールドを出す)。書き込みは 1 つずつ・世代 (`cardFieldsGen`) で古い読み込みに戻されない作り。
- リストの行 (`view.go` `taskLine`) は `☐ 名前 印… [右の列] 期日` で、期日は右端の 7 字 (#268 で色付き)。重要なフィールドの値は `fieldBadges` が名前の後ろに `[値]` で付ける。担当者・タグは出ない (GitHub の Item は `githubRowName` が担当者とラベルを名前の後ろに付ける)。
- 名前付きビュー (#242、#270 で `where` が入った) は `views.toml` の `readmodel.SavedView`。列の設定は持たない。

## 2. 全体の形: 「表示する項目」

表示する項目は、並んだ項目の名前の列 (順番に意味がある) で表す。

| 項目の名前 | 中身 |
|---|---|
| `assignee` | 担当者 (GitHub の Item は担当者の login) |
| `due` | 期日 |
| `tags` | タグ (GitHub の Item はラベル) |
| `field:<id>` | カスタムフィールド (Asana は gid の数字、GitHub の Project はフィールドの id `[A-Za-z0-9_-]`) |

開いているプロジェクトで使う表示する項目は、次の順で決める (`(m *Model) shownItems() []string`)。

1. 名前付きビューを選んでいて (`m.vw.chosen` が今あるビューを指す。中身の一致だけでは選んだことにしない)、そのビューが `columns` を持つ (または `"` で変えた) とき: そのビューの項目 (design-views.md 3.2)。
2. そうでなく、プロジェクトの設定 (`ui:card_fields:<project>`) があるとき: その項目。
3. どちらも無いとき (最初の表示): `assignee`・`due`・`tags`、続けてプロジェクトの重要な単一・複数選択のフィールド (`app.CardFieldDefault` に当たるもの、プロジェクトの順。GitHub の Project では無し)。

- ボードのカード・ボードの 1 行の表示・リストの列は、同じ表示する項目を使う。
- **リストの列**は項目の順に並べる (4 章)。
- **ボードのカード**は今の行の形 (名前 → 担当者と期日 → タグ → フィールド) を変えない。出す・出さないは項目に従い、フィールドの行の中の順は項目の順にする。
- **ボードの 1 行の表示** (`cardLine`) は、`due` が無ければ期日を出さない。印のフィールドは項目のフィールド (今と同じ)。GitHub の Item の `@login` (`githubCardName`) は、`assignee` が無ければ付けない。
- 項目のうち、プロジェクトにもう無いフィールドは飛ばす (覚えた値はそのまま)。

## 3. プロジェクトの設定の覚え方

```json
{"columns":["due","assignee","field:1201","tags"],"fields":["1201"]}
```

- `columns` は表示する項目 (2 章の名前) を出す順に並べたもの。`[]` は何も出さない。
- `fields` は前の版のための写し (`columns` の `field:` の id を同じ順で)。新しい版は `columns` があれば `fields` を読まない。
- 前の版の値 `{"fields":["1201","1202"]}` (`columns` が無い) は、`["assignee","due","tags","field:1201","field:1202"]` と読む (前の版のカードは 3 つをいつも出していた)。
- 鍵が無い = 最初の表示。「最初の表示に戻す」は鍵ごと消す (`ClearCardFields`、今と同じ)。
- 読む検査 (`parseCardFields`): 値は `maxCardFieldsRaw` (8 KiB) まで。`columns` の中の知らない名前・形の合わない id (`cardFieldIDValid`)・重なりは捨て (残りは使う)、`maxCardColumns` (33 = 3 + `maxCardFields`) 個まで。要素があったのに全部捨てたとき (のちの版の知らない項目だけなど) は、`columns` を無かったものとして `fields` を読む (`fields` も無ければ最初の表示)。`[]` (要素なし) だけが「何も出さない」。`columns` が配列でない (型違い) ときは `columns` を無かったものとして `fields` を読む。`json.RawMessage` で受けて別々に解く。
- 前の版との行き来: 前の版は `columns` を知らずに `fields` を読むので、選んだフィールドは前の版のカードにも出る (順と、外した 3 つの項目は前の版では効かない)。前の版で `"` を使うと `columns` の無い値を書くので、新しい版では 3 つの項目が先頭に戻る。スキーマは変えない。

TUI の中の持ち方 (`cardfields.go`):

```go
// cardChoice is a project's stored choice of what its cards and list rows show (#271).
type cardChoice struct {
	items []string // the items in order; nil: not chosen (the default), empty: none
}
```

- `cardFieldsState.cardFields`・`cardFieldsLocal.fields`・`cardFieldsWrite.fields`・`cardFieldsMsg.stored`・`tasksLoadedMsg.cardFields` を `cardChoice` にする。読み書きの順番と世代の作り (`takeCardFields`・`pendingCardFields`・`setCardFields`・`onCardFieldsSaved`) は変えない。
- `parseCardFields(project, raw) cardChoice`、`formatCardFields(cardChoice) string` (`columns` と `fields` の写しを書く)。`writeCardFields` は `items == nil` なら `ClearCardFields`。
- `chosenCardFields()` は `(cardChoice, bool)` (`ok` は「開いているプロジェクトの選択が読めている」)。`shownItems` (2 章) が、ビュー → この値 → 最初の表示の順に決める。`cardFieldText`・`cardRows`・`cardLine`・リストの列は `shownItems` だけを見る。

## 4. リストの列

### 4.1 どの一覧で出すか

プロジェクト (Asana・GitHub の Project・ローカルのプロジェクト) のリストで、保存した検索を開いておらず (`m.list.saved == nil`)、検索の語を打っておらず (`m.search.query == ""`。検索は全部のプロジェクト・ローカル・GitHub を探すので、開いているプロジェクトの項目を当てない)、タイムラインでない (`!m.timelineActive()`) とき。マイタスク・最近・受信箱・ローカルの活動の行は今のまま。

### 4.2 列と並び

名前の後ろに、表示する項目の順に列を並べる (フィールドは 1 つにつき 1 列)。最初の表示では 担当者・期日・タグ・重要なフィールド。

```
☐ API の設計を見直す [待ち1] ▸2   @佐藤      12/18   ▌急ぎ▐ ▌外部▐ +1   [高]   見積もり:3
☐ ◆ 初回リリース                  @鈴木       今日                    [中]
☑ ログイン画面                    @佐藤      12/01   ▌UI▐                     見積もり:1
☐ ⌂ メモを整理  山田 · 2時間前                 12/20
  └─────── 名前 ────────────┘  └担当者┘  └期日┘  └── タグ ──┘   └ フィールド 1 つずつ ┘
```

(`▌急ぎ▐` はタグの色の札。端末では ` 急ぎ ` の背景に色が付く。)

| 列 | 中身 | 幅 |
|---|---|---|
| 担当者 | Asana は `@名前`、GitHub の Item は `@login` を空白で並べる (`cardWho`)。ローカルのタスクは空 | 一覧の中の最も長いもの、14 字まで (`…` で切る) |
| 期日 | `shortDue` (今と同じ)。右に寄せる | 一覧の中の最も長いもの、7 字から 10 字 (英語の `Yesterday`・年をまたぐ `27/12/25` を切らない) |
| タグ | 札を左から 1 行に並べ、入らない分は `+n` (`cardTags(t, w, 1)`)。GitHub はラベル (灰色の札) | 一覧の中の最も長いもの (札の並び全部)、24 字まで |
| フィールド | 1 つにつき 1 列。中身は `cardFieldText` の `part` と同じ関数で作る (`oneline.String`、単一・複数選択は `[値]`、ほかは `名前:値`) | その列の一覧の中の最も長いもの、16 字まで |

- 字は表示の幅 (`ansi.StringWidth`) で数える。
- 列の幅は、リストのタスクの行全部 (`m.list.all` の `task != nil`。畳んだセクションの行も含む) で決める (送っても畳んでも列がずれない)。数え直しは `m.list.all`・表示する項目・幅が変わったときだけにし、結果を取っておく。どの行にも値の無い列は出さない。
- 列の間は空白 2 つ。列の中の値は左寄せ (期日だけ右寄せ)、値の無い行は空白で埋める。
- ローカルのタスクの右の列 (`deskTaskRight`: 書き手と時刻) は今と同じ名前のすぐ後ろ、列の前に置く。「狭いときは出さない」の判断 (`deskWhoMinWidth`) は、列の幅を引いたあとの幅で行う。
- 列を出す行では、名前の後ろの `fieldBadges` (重要なフィールドの `[値]`) と、`githubRowName` の後ろの部分のうち担当者とラベルを付けない (列と重なるため。外した項目も付けない)。イテレーションは、そのフィールドを列に出していないときは今どおり名前の後ろに付ける。外の人の Item の印 `外` (`tGitHubOutsider`) はいつも名前の後ろに残す。ほかの印 (`[承認待ち]`・`[待ち1]`・PR の印・`↑`・`⏳`・サブタスクの数・`⌂`・送り先) は今のまま。
- 列を出さない一覧では、行は今と同じ (期日は右端の 7 字、`fieldBadges` も付く)。

### 4.3 狭い画面

名前の欄 (印を含む) に少なくとも 20 字を残す。入らないときは、並べた順の後ろの列から省く (リーダーの決定。期日を後ろに置いた人は、狭いと期日が消える)。省いた列は、その画面の幅ではどの行にも出さない。

```
幅 60:  ☐ API の設計を見直す [待ち1] ▸2   @佐藤      12/18
幅 40:  ☐ API の設計を見直す [待ち1…  @佐藤
```

リストの中の幅は、既定のレイアウト (サイドバー 28・詳細 40%) で端末が 100 桁なら約 40 字、140 桁なら約 64 字。期日を残したい人は `"` で期日を先頭に並べる (docs に書く)。

### 4.4 選んでいる行

今と同じく反転表示 (`m.highlight`) で、色を付けない。列の位置は同じ。タグは ` 名前 ` の文字 (色の無い端末では `#名前`) を札と同じ幅で置く。

## 5. 色 (#268 に合わせる)

| 列 | 色 |
|---|---|
| 担当者 | `m.st.who` (青緑) |
| 期日 | `m.dueStyle` (先は緑・今日は橙・期限切れは赤) |
| タグ | `m.tagChip` の札 (タグの色。色の無いタグ・GitHub のラベルは灰) |
| フィールド | `m.st.dim` (灰) |

- 完了したタスクと送っている途中のローカルのタスクは、どの列も薄く (札は灰)。
- 色を出せない端末 (`m.noColor`) では、タグは `#名前` を空白で並べる。

## 6. 型と置き場所 (リストの列)

| 置き場所 | 中身 |
|---|---|
| `internal/tui/listcols.go` (新) | `listCols`、`(m *Model) listColumns(w int) *listCols`、`(m *Model) colCells(t, cols, faded, selected) string` |
| `internal/tui/view.go` | `listLines` で `listColumns` を 1 回作り、`taskLine` に渡す。`taskLine` は `cols != nil` のとき名前の幅から列の幅を引き、期日の代わりに列を描く |

```go
// listCols are the columns of a project's list rows (#271 design 4 章); nil: today's row.
type listCols struct {
	items []string // the items shown, in order ("assignee", "due", "tags", "field:<id>")
	widths []int
	width  int // all the columns with their gaps
}
```

## 7. #270 を取り込んだあとの形

list-columns は origin/where-filter (#266〜#270 入り) を取り込み済み。この変更が乗る所:

| ファイル | #270 が入れたもの | この変更 |
|---|---|---|
| `readmodel/views.go` | `SavedView.Where`・`ViewWheres`・`Compact`・`Same`・`Conditions` に where | 同じ形で `Columns` を足す (design-views.md 1 章) |
| `app/views.go` | `ValidateView`・`ResolveView` (`parseViewWhere` を前に通す)・`ViewWhere` | `columns` の検査と名前の解決 (design-views.md 2 章) |
| `cli/views.go`・`mcpserver/views.go` | `--where`・`SaveViewInput.Where`・説明文 | `--column`・`SaveViewInput.Columns`・説明文 |
| `tui/views.go` | `flowViews` で `Where` を写す、`currentView`・`applyView`・`viewSummary` に where | 同じ所に columns (design-views.md 3 章) |
| `tui/model.go` `loadList` | `queryRows` に置き場所 | `msg.cardFields` の型だけ |
| `tui/view.go` | `renderHeader` の札・`emptyHints` | `listLines`・`taskLine` (別の関数) |
| `tui/pickers.go`・`board.go` | `f` の一覧 (`openFilterPicker`・`pickFilter`) | `board.go` の `handlePickerKey` に並べ替えのキー、`renderPicker` に位置の記録 (design-picker.md) |

並行する作業が無ければ、ぶつかる所は無い。ほかのブランチが `views.go`・`board.go` の `handlePickerKey`・`docs/tui.md`・`docs/features.md` を変えるなら、順番に取り込む。

## 8. テスト (全体・リスト)

- **覚え方** (`cardfields_test.go`): `{"columns":[…]}` を順のまま読む、`[]` で何も出さない、前の版の `{"fields":[…]}` が 3 つの項目 + フィールドになる、知らない名前・形の合わない id・重なりを捨てる、`"columns":"x"` でも `fields` を読む、`formatCardFields` が `fields` の写しを書く、`items == nil` で鍵を消す。
- **決め方** (`shownItems`): ビューの `columns` → プロジェクトの設定 → 最初の表示の順、プロジェクトに無いフィールドを飛ばす。
- **ボード**: 担当者を外すとカードに担当者が出ない (期日は出る)、タグを外すとタグの行が出ない、期日を外すと 1 行の表示にも出ない、フィールドの行が項目の順、GitHub の 1 行の表示で担当者を外すと `@login` が出ない。
- **リストの列**: 最初の表示で 担当者・期日・タグ・重要なフィールドの列、並べた順の列、値の無い列は出ない、`fieldBadges` と GitHub の担当者・ラベルが付かずイテレーション (列に無いとき) と `外` は残る、列の位置が行ごとにそろう (畳んだセクションを開いても動かない)、幅 40 で後ろの列から省かれ名前の 20 字が残る、選んだ行は反転で列の位置が同じ、色 (担当者は `who`・期日は `dueStyle`・札・フィールドは灰・完了は薄い)、`NO_COLOR` で `#名前`、マイタスク・保存した検索・検索の語・タイムラインでは今の行。
- ビューと `"` の一覧のテストは design-views.md 5 章・design-picker.md 5 章。

## 9. 入れないもの

- 列の見出しの行、列の幅を手で変えること。
- ボードのカードの行の並べ替え (カードは今の行の形のまま)。
- リストだけ・ボードだけの別の選択。
- プロジェクトでない一覧の列。マウスで `"` の一覧のほかを操作すること。
- CLI・MCP のタスクの一覧の出力に列を当てること (`task list --view` の出力は変わらない)。

## 10. 決めたこと

- 3 つの項目を外すと、ボードのカードからも消える (ボードと一覧で 1 つの設定)。
- 何も選んでいないとき、一覧の行はカードと同じ列 (担当者・期日・タグ・重要なフィールド)。
- 並び順は利用者が `"` の一覧でキーとマウスのドラッグで決める。狭いときは並べた順の後ろから省く。
- 列の設定は名前付きビューごとにも持て、CLI・MCP でも指定できる。ビューを選んでいないときはプロジェクトごとの設定。

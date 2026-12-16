# 設計: 一覧の行に出す項目を `"` で選ぶ (Issue #271)

## 1. 今の作り

- ボードの `"` (#259、`internal/tui/cardfields.go`) は「カードの表示」の一覧を開き、プロジェクトのカスタムフィールド (GitHub の Project ではそのフィールド) だけを切り替えで選ぶ。担当者・期日・タグは選べず、カードにいつも出る (`boardcard.go` `cardRows`)。
- 選んだものは store の表示の記憶 `ui:card_fields:<project>` に `{"fields":[…]}` で覚える。鍵が無い = 選んでいない (重要な単一・複数選択のフィールドを出す)。書き込みは 1 つずつ・世代 (`cardFieldsGen`) で古い読み込みに戻されない作り。
- リストの行 (`view.go` `taskLine`) は `☐ 名前 印… [右の列] 期日` で、期日は右端の 7 字 (#268 で色付き)。重要なフィールドの値は `fieldBadges` が名前の後ろに `[値]` で付ける。担当者・タグは出ない (GitHub の Item は `githubRowName` が担当者とラベルを名前の後ろに付ける)。

## 2. 選べる項目と `"` の一覧

`"` をボードとリストの両方で使えるようにする (`keymap.go` の `card_fields` の `ctx` を `ctxList | ctxBoard`)。`needProject` は今のまま: プロジェクトを開いていないとき (マイタスクなど) は `"` を押しても何も起きず、space メニューにも出ない (`available()`)。タイムラインの表示・保存した検索・検索の語を打っているときも開けてよい (プロジェクトの設定を変えるだけで、そこでの見た目は変わらない。ボードとほかのリストに効く)。

```
╭ 表示する項目 · 開発 (最初の表示) ────────────────╮
│ 列の幅を自動に戻す (今: 34)          ← ボードだけ │
│ ☑ 担当者                                          │
│ ☑ 期日                                            │
│ ☑ タグ                                            │
│ ☑ 優先度                    単一選択 · 重要       │
│ ☐ 見積もり                  数値                  │
│ ☐ 担当チーム                テキスト              │
╰───────────────────────────────────────────────────╯
```

- 一覧の題は「表示する項目 · <プロジェクト> (<今>)」。<今> は、何も変えていなければ (`!chosen()`)「最初の表示」、変えたら「選んだ項目 n」(n は一覧で ☑ の付いている行の数: 3 つの項目のうち出しているもの + 出しているフィールドのうちプロジェクトにあるもの。フィールドを選んでいなければ重要なフィールドを数える)。
- 先頭に「最初の表示に戻す」(何か変えたときだけ) と「列の幅を自動に戻す」(ボードで、列の幅を変えたときだけ。リストでは出さない)。
- 次に 3 つの項目「担当者」「期日」「タグ」(GitHub の Project では「ラベル」)。ローカルのプロジェクトや、フィールドの取れないプロジェクト (無料プラン・未取得) でも出す。
- その後ろに今と同じくカスタムフィールド (取れないときは今の理由の行)。
- 項目を選ぶと、出す・出さないが切り替わり、一覧は開いたまま、ボード・リストはすぐ描き直す (今と同じ)。
- 外した項目はボードのカード (`cardRows`)、ボードの 1 行の表示の期日 (`cardLine`)、リストの列 (4 章) のどれにも出さない。GitHub の Item のボードの 1 行の表示とカードの名前に付く `@login` (`githubCardName`) は、担当者を外したら付けない。
- ローカルのプロジェクトでも 3 つの項目は出す (ローカルのタスクには担当者・タグが無いので、そこでは効かない。ヒントに「ローカルのタスクには効かない」は出さない。Asana のプロジェクトに混じるローカルのタスクと同じ扱い)。

文言 (`text_keymap.go`、日本語 / 英語):

| 鍵 | 日本語 | 英語 |
|---|---|---|
| `tActCardFields` | カード・一覧に出す項目を選ぶ（プロジェクトごとに覚える） | Choose what the cards and the list show (remembered per project) |
| `tCardFieldsTitle` | 表示する項目 · %s (%s) | Shown · %s (%s) |
| `tCardFieldsDefault` | 最初の表示 | the default |
| `tCardFieldsChosen` | 選んだ項目 %d | %d chosen |
| `tCardFieldsReset` | 最初の表示に戻す | Back to the default |
| `tCardFieldsAssignee` (新) | 担当者 | Assignee |
| `tCardFieldsDue` (新) | 期日 | Due date |
| `tCardFieldsTags` (新) | タグ | Tags |
| `tCardFieldsLabels` (新) | ラベル | Labels |
| `tNavCardFields` | 表示する項目 | What is shown |

ヘルプの「移動（この画面）」はボードとリスト (`contextNavHelp` の最後の組) の両方に `"` を載せる。

## 3. 覚え方

### 3.1 値の形

```json
{"fields":["1201","1202"],"hide":["assignee","tags"]}
```

- `hide` は外した 3 つの項目 (`assignee`・`due`・`tags`)。鍵が無い・空 = どれも出す。知らない名前・重なり・文字列でない要素は捨てる (上限 3 つ)。`hide` は `json.RawMessage` で受けて別に解き、型が違っても (`"hide":"due"` など) `fields` は捨てない (`hide` だけを無かったものとする)。
- `fields` は今と同じ。`fields` の鍵が無い = フィールドは選んでいない (重要なフィールドを出す)。`hide` だけを変えたときは `fields` を書かない: `{"hide":["due"]}`。
- 「最初の表示に戻す」は鍵ごと消す (`ClearCardFields`。今と同じ)。`hide` が空で `fields` も選んでいない状態になったときも鍵を消す。
- 値の大きさ (`maxCardFieldsRaw`)・id の形・`fields` の上限 (`maxCardFields`) の検査は今のまま。`hide` も同じ値の中なので、大きすぎる値は丸ごと読まない。
- 前の版との行き来: 前の版は `hide` を知らずに捨てる (`json.Unmarshal` は知らない鍵を無視) ので、`{"hide":[…]}` だけの値は「選んでいない」と読み、カードは今と同じ。前の版で `"` を使うと `hide` の無い値を書くので、外した項目は戻る。スキーマは変えない。

### 3.2 TUI の中の持ち方

今の `[]string` (フィールド) を、次の型に置き換える (`cardfields.go`)。

```go
// cardChoice is what a project's cards and list rows show (#271).
type cardChoice struct {
	fields []string // nil: not chosen (the important ones)
	hide   cardHide // the built-in items left out
}

type cardHide uint8 // bits: hideAssignee, hideDue, hideTags

func (c cardChoice) chosen() bool // fields != nil || hide != 0
```

- `cardFieldsState.cardFields`・`cardFieldsLocal.fields`・`cardFieldsWrite.fields`・`cardFieldsMsg.stored`・`tasksLoadedMsg.cardFields` を `cardChoice` にする。読み書きの順番と世代の作り (`takeCardFields`・`pendingCardFields`・`setCardFields`・`onCardFieldsSaved`) は変えない。
- `parseCardFields(project, raw) cardChoice`、`formatCardFields(cardChoice) string` (`fields` が nil なら鍵を書かない)。`writeCardFields` は `!c.chosen()` なら `ClearCardFields`。
- `chosenCardFields()` は `(cardChoice, bool)` を返す (`ok` は「開いているプロジェクトの選択が読めている」)。呼ぶ側ごとの見分け:
  - 出すフィールドを決める側 (`cardFieldText`・`cardFieldsShown`・リストのフィールドの列): `ok && c.fields != nil` なら選んだフィールド、そうでなければ重要なフィールド (`hide` だけの値でも重要なフィールドを出す)。
  - 題の <今> と「最初の表示に戻す」を出すか: `ok && c.chosen()`。
  - `pickCardField`: 3 つの項目を切り替えたら `hide` だけを変え、`fields` はそのまま (nil なら nil)。フィールドを切り替えたら `fields` だけを変え (今と同じく、出しているフィールド ± それ、プロジェクトの順)、`hide` はそのまま。
- 「出しているか」は `(m *Model) cardShows(item cardHide) bool` (開いているプロジェクトの選択でその項目を外していなければ true。選択が読めていないときも true)。

## 4. リストの列

### 4.1 どの一覧で出すか

プロジェクト (Asana・GitHub の Project・ローカルのプロジェクト) のリストで、保存した検索を開いていないとき (`m.currentProject() != "" && m.list.saved == nil`)。検索の語を打っていないとき (`m.search.query == ""`。検索は全部のプロジェクト・ローカル・GitHub を探すので、開いているプロジェクトの設定を当てない)。タイムラインの表示 (`m.timelineActive()`)、マイタスク・検索・最近・受信箱・ローカルの活動の行は今のまま。

### 4.2 列と並び

名前の後ろに、次の順に列を並べる。何も選んでいなければ 担当者・期日・タグ・重要なフィールド (カードと同じ)。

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
| 期日 | `shortDue` (今と同じ)。右に寄せる | 7 字 |
| タグ | 札を左から 1 行に並べ、入らない分は `+n` (`cardTags(t, w, 1)`)。GitHub はラベル (灰色の札) | 一覧の中の最も長いもの (札の並び全部)、24 字まで |
| フィールド | 1 つにつき 1 列。選んだときは覚えた値の順 (選んだときのプロジェクトの順)。選んでいないときは、一覧のタスクの `CustomFields` で `app.CardFieldDefault` に当たるものを、最初に出てきた順。中身は `cardFieldText` の `part` と同じ関数で作る (`oneline.String`、単一・複数選択は `[値]`、ほかは `名前:値`) | その列の一覧の中の最も長いもの、16 字まで |

- 字は表示の幅 (`ansi.StringWidth`) で数える。
- 列の幅は、表示する行だけでなくリストのタスクの行全部 (`m.list.all` の `task != nil`。畳んだセクションの行も含む) で決める (送っても畳んでも列がずれない)。数え直しは `m.list.all` が変わったときと幅が変わったときだけにし、結果を取っておく。どの行にも値の無い列は出さない (期日もそう)。
- 列の間は空白 2 つ。列の中の値は左寄せ (期日だけ右寄せ)、値の無い行は空白で埋める。
- ローカルのタスクの右の列 (`deskTaskRight`: 書き手と時刻) は今と同じ名前のすぐ後ろ、列の前に置く。「狭いときは出さない」の判断 (`deskWhoMinWidth`) は、列の幅を引いたあとの幅で行う。
- 列を出す行では、名前の後ろの `fieldBadges` (重要なフィールドの `[値]`) と、GitHub の Item の `githubRowName` の後ろの部分のうち担当者とラベルを付けない (列と重なるため)。イテレーションは、そのフィールドを列に出していないときは今どおり名前の後ろに付ける。外の人の Item の印 `外` (`tGitHubOutsider`、github-projects の「外の人」) はいつも名前の後ろに残す。ほかの印 (`[承認待ち]`・`[待ち1]`・PR の印・`↑`・`⏳`・サブタスクの数・`⌂`・送り先) は今のまま名前の後ろ。
- 列を出さない一覧では、行は今と同じ (期日は右端の 7 字、`fieldBadges` も付く)。

### 4.3 狭い画面

名前の欄 (印を含む) に少なくとも 20 字を残す。入らないときは、後ろの列 (フィールドの最後の列 → … → タグ) から省き、その次に担当者を省く。**期日は最後まで残す** (今どの一覧でも期日は出ているため。10 章の 3)。並びは変えない。

```
幅 60:  ☐ API の設計を見直す [待ち1] ▸2   @佐藤      12/18
幅 40:  ☐ API の設計を見直す [待ち1…    12/18
```

省いた列は、その画面の幅ではどの行にも出さない (行ごとに列の数を変えない)。

### 4.4 選んでいる行

今と同じく反転表示 (`m.highlight`) で、色を付けない。列の位置は同じ。タグは ` 名前 ` の文字 (色の無い端末では `#名前`、5 章) を札と同じ幅で置く。

## 5. 色 (#268 に合わせる)

| 列 | 色 |
|---|---|
| 担当者 | `m.st.who` (青緑) |
| 期日 | `m.dueStyle` (先は緑・今日は橙・期限切れは赤) |
| タグ | `m.tagChip` の札 (タグの色。色の無いタグ・GitHub のラベルは灰) |
| フィールド | `m.st.dim` (灰) |

- 完了したタスクと送っている途中のローカルのタスクは、どの列も薄く (`faded`。札は灰)。今のカードと同じ。
- 色を出せない端末 (`m.noColor`) では、タグは `#名前` を空白で並べる (カードと同じ)。

## 6. 型と置き場所

| 置き場所 | 中身 |
|---|---|
| `internal/tui/cardfields.go` | `cardChoice`・`cardHide`・`parseCardFields`・`formatCardFields`・状態の型の置き換え・一覧の 3 つの項目 (`refreshCardFields`・`pickCardField`)・`cardShows` |
| `internal/tui/boardcard.go` | `cardRows`: 外した担当者・期日・タグを出さない。`cardFieldText` は `cardChoice.fields` を見る |
| `internal/tui/board.go` | `cardLine`: 期日を外したら出さない |
| `internal/tui/model.go` | `tasksLoadedMsg.cardFields` の型 (`loadList` の 1 か所) |
| `internal/tui/keymap.go`・`text_keymap.go` | `card_fields` の `ctx`、文言 (2 章)、`contextNavHelp` |
| `internal/tui/listcols.go` (新) | `listCols` (出す列と幅)、`(m *Model) listColumns(w int) *listCols`、`(m *Model) colCells(t, cols, faded, selected) string` |
| `internal/tui/view.go` | `listLines` で `listColumns` を 1 回作り、`taskLine` に渡す。`taskLine` は `cols != nil` のとき名前の幅から列の幅を引き、期日の代わりに列を描く |

```go
// listCols are the columns of a project's list rows (#271 design 4 章); nil: today's row.
type listCols struct {
	assigneeW int      // 0: not shown
	dueW      int      // 0 or 7
	tagsW     int
	fields    []string // the field ids shown, in order
	fieldW    []int
	width     int      // all the columns with their gaps
}
```

## 7. #270 (where-filter) とぶつかる所

#270 の TUI (段 2) は `model.go`・`pickers.go`・`board.go`・`data.go`・`view.go`・`views.go` を変える。この変更は **#270 の段 2 を取り込んだブランチ (または main) から始める**。ぶつかりそうな所:

| ファイル | #270 | この変更 | 見込み |
|---|---|---|---|
| `model.go` `loadList` | `queryRows` に置き場所を足す (同じ関数の中) | `msg.cardFields` の型 | 近い行。取り込みの後なら起きない |
| `view.go` | `renderHeader`・`emptyHints` | `listLines`・`taskLine` | 別の関数。起きにくい |
| `board.go` | `openFilterPicker` (`f` の一覧) | `cardLine` の期日 | 別の関数 |
| `text_keymap.go`・`keymap.go` | `f` の文言・`navHelp` の `f` の説明 | `"` の文言・`contextNavHelp` | 同じファイルの別の行。`contextNavHelp` は #270 が触るなら近い |
| `docs/tui.md`・`docs/en/tui.md` | `f` の一覧・見出しの札 | `"` の節・リストの行 | 同じ文書。並行で書かない (#270 の後) |

`pickers.go`・`data.go`・`views.go` は触らない。

## 8. テスト

- **覚え方** (`cardfields_test.go`): `{"fields":[…],"hide":["due"]}` を読める、`{"hide":["due"]}` は fields が nil、知らない名前・重なり・4 つ以上を捨てる、`hide` の無い古い値はどれも出す、`formatCardFields` が `fields` nil のとき鍵を書かない、どれも外さず fields も nil なら鍵を消す (`ClearCardFields`)。
- **一覧** (`"`): リストで開ける、マイタスクでは開かずメニューにも出ない、3 つの項目が先頭に並ぶ、GitHub で「ラベル」、ローカルのプロジェクトで 3 つの項目と「選べるフィールドがありません」、リストでは「列の幅を自動に戻す」が出ない、「最初の表示に戻す」で鍵が消える、題の数。
- **ボード**: 担当者を外すとカードに担当者が出ない (期日は出る)、タグを外すとタグの行が出ない、期日を外すと 1 行の表示にも期日が出ない。
- **リストの列**: 最初の表示で 担当者・期日・タグ・重要なフィールドの列、選んだフィールドが覚えた順で 1 列ずつ、値の無い列は出ない、`fieldBadges` と GitHub の担当者・ラベルが付かずイテレーション (列に無いとき) と `外` は残る、列の位置が行ごとにそろう (畳んだセクションを開いても動かない)、幅 40 でフィールド → タグ → 担当者の順に省かれ期日と名前の 20 字が残る、選んだ行は反転で列の位置が同じ、色 (担当者は `who`・期日は `dueStyle`・札・フィールドは灰・完了は薄い)、`NO_COLOR` で `#名前`、マイタスク・保存した検索・検索の語・タイムラインでは今の行。
- 今のテストのうち、`"` がボードだけであること・カードに担当者がいつも出ることを前提にしたものの期待を直す。

## 9. 入れないもの

- 列の見出しの行、列の幅を手で変えること、列の並べ替え。
- リストだけ・ボードだけの別の選択。
- プロジェクトでない一覧の列。

## 10. 決めること (利用者)

1. **3 つの項目 (担当者・期日・タグ) を外したとき、ボードのカードからも消すか。** おすすめ: 消す (ボードと一覧で 1 つの設定)。ほか: 一覧だけから消す (カードはいつも出す)。
2. **何も選んでいないときの一覧の行。** おすすめ: カードと同じ 担当者・期日・タグ・重要なフィールドの列を出す。ほか: 今の行のまま (期日と重要なフィールドの印) で、`"` で選んだときだけ列にする。
3. **列の順と、狭いときに省く順。** リストの中の幅は、既定のレイアウト (サイドバー 28・詳細 40%) で端末が 100 桁なら約 40 字、140 桁なら約 64 字。おすすめ: 並びはカードの順 (担当者・期日・タグ・フィールド)、省くのはフィールド → タグ → 担当者 → 期日の順 (期日は最後まで残り、100 桁では名前と期日だけ)。ほか: (b) 並びも省く順も後ろから (担当者・期日・タグ・フィールド。約 110 桁より狭いと期日が消える)。(c) 期日は今どおり右端に置き、ほかの列は名前と期日のあいだ (省くのは期日の手前の列の後ろから)。

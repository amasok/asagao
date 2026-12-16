# 設計: 一覧の行に出す項目を `"` で選ぶ (Issue #271)

## 1. 今の作り

- ボードの `"` (#259、`internal/tui/cardfields.go`) は「カードの表示」の一覧を開き、プロジェクトのカスタムフィールド (GitHub の Project ではそのフィールド) だけを切り替えで選ぶ。担当者・期日・タグは選べず、カードにいつも出る (`boardcard.go` `cardRows`)。
- 選んだものは store の表示の記憶 `ui:card_fields:<project>` に `{"fields":[…]}` で覚える。鍵が無い = 選んでいない (重要な単一・複数選択のフィールドを出す)。書き込みは 1 つずつ・世代 (`cardFieldsGen`) で古い読み込みに戻されない作り。
- リストの行 (`view.go` `taskLine`) は `☐ 名前 印… [右の列] 期日` で、期日は右端の 7 字 (#268 で色付き)。重要なフィールドの値は `fieldBadges` が名前の後ろに `[値]` で付ける。担当者・タグは出ない (GitHub の Item は `githubRowName` が担当者とラベルを名前の後ろに付ける)。

## 2. 選べる項目と `"` の一覧

`"` をボードとリストの両方で使えるようにする (`keymap.go` の `card_fields` の `ctx` を `ctxList | ctxBoard`)。プロジェクトを開いていないとき (マイタスク・検索など) は今と同じく「プロジェクトを開いて選んでください」と出す。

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

- 一覧の題は「表示する項目 · <プロジェクト> (<今>)」。<今> は、何も変えていなければ「最初の表示」、変えたら「選んだ項目 n」(n は出している項目の数: 3 つの項目のうち出しているもの + 選んだフィールドのうちプロジェクトにあるもの)。
- 先頭に「最初の表示に戻す」(何か変えたときだけ) と「列の幅を自動に戻す」(ボードで、列の幅を変えたときだけ。リストでは出さない)。
- 次に 3 つの項目「担当者」「期日」「タグ」(GitHub の Project では「ラベル」)。ローカルのプロジェクトや、フィールドの取れないプロジェクト (無料プラン・未取得) でも出す。
- その後ろに今と同じくカスタムフィールド (取れないときは今の理由の行)。
- 項目を選ぶと、出す・出さないが切り替わり、一覧は開いたまま、ボード・リストはすぐ描き直す (今と同じ)。
- 外した項目はボードのカード (`cardRows`)、ボードの 1 行の表示の期日 (`cardLine`)、リストの列 (4 章) のどれにも出さない。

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

`tCardFieldsOpenProject` は「表示する項目は、プロジェクトを開いて選んでください」/「Open a project to choose what is shown」にする。ヘルプの「移動（この画面）」はボードとリスト (`contextNavHelp` の最後の組) の両方に `"` を載せる。

## 3. 覚え方

### 3.1 値の形

```json
{"fields":["1201","1202"],"hide":["assignee","tags"]}
```

- `hide` は外した 3 つの項目 (`assignee`・`due`・`tags`)。鍵が無い・空 = どれも出す。知らない名前・重なりは捨てる (上限 3 つ)。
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
- `chosenCardFields()` は `(cardChoice, bool)` を返す (`ok` は「開いているプロジェクトのもの」。`chosen()` は呼ぶ側が見る)。
- 「出しているか」は `(m *Model) cardShows(item cardHide) bool` (開いているプロジェクトの選択でその項目を外していなければ true。選択が読めていないときも true)。

## 4. リストの列

### 4.1 どの一覧で出すか

プロジェクト (Asana・GitHub の Project・ローカルのプロジェクト) のリストで、保存した検索を開いていないとき (`m.currentProject() != "" && m.list.saved == nil`)。検索の語を打っているときも同じプロジェクトのタスクなので出す。タイムラインの表示、マイタスク・検索・最近・受信箱・ローカルの活動の行は今のまま。

### 4.2 列と並び

名前の後ろに、次の順に列を並べる。何も選んでいなければ 担当者・期日・タグ・重要なフィールド (カードと同じ)。

```
☐ API の設計を見直す [待ち1] ▸2   @佐藤      12/18   ▌急ぎ▐ ▌外部▐ +1   [高]   見積もり:3
☐ ◆ 初回リリース                  @鈴木       今日                    [中]
☑ ログイン画面                    @佐藤      12/01   ▌UI▐                     見積もり:1
☐ ⌂ メモを整理                     山田 · 2時間前  12/20
  └─────── 名前 ────────────┘  └担当者┘  └期日┘  └── タグ ──┘   └ フィールド 1 つずつ ┘
```

(`▌急ぎ▐` はタグの色の札。端末では ` 急ぎ ` の背景に色が付く。)

| 列 | 中身 | 幅 |
|---|---|---|
| 担当者 | Asana は `@名前`、GitHub の Item は `@login` を空白で並べる (`cardWho`)。ローカルのタスクは空 | 一覧の中の最も長いもの、14 字まで (`…` で切る) |
| 期日 | `shortDue` (今と同じ)。右に寄せる | 7 字 |
| タグ | 札を左から 1 行に並べ、入らない分は `+n` (`cardTags(t, w, 1)`)。GitHub はラベル (灰色の札) | 一覧の中の最も長いもの (札の並び全部)、24 字まで |
| フィールド | 選んだフィールド 1 つにつき 1 列、プロジェクトのフィールドの順 (カードと同じ。カードと同じ形: 単一・複数選択は `[値]`、ほかは `名前:値`) | その列の一覧の中の最も長いもの、16 字まで |

- 列の幅は、表示する行だけでなくリストのタスクの行 (`m.list.rows` の `task != nil`) 全部で決める (送っても列がずれない)。どの行にも値の無い列は出さない (期日もそう)。
- 列の間は空白 2 つ。列の中の値は左寄せ (期日だけ右寄せ)、値の無い行は空白で埋める。
- ローカルのタスクの右の列 (`deskTaskRight`: 書き手と時刻) は今と同じ名前のすぐ後ろ、列の前に置く。
- 列を出す行では、名前の後ろの `fieldBadges` (重要なフィールドの `[値]`) と、GitHub の Item の `githubRowName` の後ろの部分 (担当者・ラベル・イテレーション) を付けない (列と重なるため)。ほかの印 (`[承認待ち]`・`[待ち1]`・PR の印・`↑`・`⏳`・サブタスクの数・`⌂`・送り先) は今のまま名前の後ろ。
- 列を出さない一覧では、行は今と同じ (期日は右端の 7 字、`fieldBadges` も付く)。

### 4.3 狭い画面

名前の欄 (印を含む) に少なくとも 20 字を残す。前の列から順に、次の列を足しても名前の欄が 20 字以上残るあいだ足し、入らない列から後ろは出さない (後ろの列から省く)。

```
幅 60:  ☐ API の設計を見直す [待ち1] ▸2   @佐藤      12/18
幅 40:  ☐ API の設計を見直す…  @佐藤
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
- **一覧** (`"`): リストで開ける、3 つの項目が先頭に並ぶ、GitHub で「ラベル」、ローカルのプロジェクトで 3 つの項目と「選べるフィールドがありません」、リストでは「列の幅を自動に戻す」が出ない、「最初の表示に戻す」で鍵が消える、題の数。
- **ボード**: 担当者を外すとカードに担当者が出ない (期日は出る)、タグを外すとタグの行が出ない、期日を外すと 1 行の表示にも期日が出ない。
- **リストの列**: 最初の表示で 担当者・期日・タグ・重要なフィールドの列、選んだフィールドがプロジェクトのフィールドの順で 1 列ずつ、値の無い列は出ない、`fieldBadges` と GitHub の後ろの部分が付かない、列の位置が行ごとにそろう、幅 40 で後ろの列から省かれ名前に 20 字残る、選んだ行は反転で列の位置が同じ、色 (担当者は `who`・期日は `dueStyle`・札・フィールドは灰・完了は薄い)、`NO_COLOR` で `#名前`、マイタスクと保存した検索では今の行。
- 今のテストのうち、`"` がボードだけであること・カードに担当者がいつも出ることを前提にしたものの期待を直す。

## 9. 入れないもの

- 列の見出しの行、列の幅を手で変えること、列の並べ替え。
- リストだけ・ボードだけの別の選択。
- プロジェクトでない一覧の列。

## 10. 決めること (利用者)

1. **3 つの項目 (担当者・期日・タグ) を外したとき、ボードのカードからも消すか。** おすすめ: 消す (ボードと一覧で 1 つの設定)。ほか: 一覧だけから消す (カードはいつも出す)。
2. **何も選んでいないときの一覧の行。** おすすめ: カードと同じ 担当者・期日・タグ・重要なフィールドの列を出す。ほか: 今の行のまま (期日と重要なフィールドの印) で、`"` で選んだときだけ列にする。
3. **列の順と期日の位置。** おすすめ: カードの順 (担当者・期日・タグ・フィールド)。狭い画面では期日より先にタグ・フィールドが、最後に期日が省かれ、担当者が残る。ほか: 期日は今どおり右端に置き、ほかの列は名前と期日のあいだに並べる (狭い画面で最後まで期日が残る)。

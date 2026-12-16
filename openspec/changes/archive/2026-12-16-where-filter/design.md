# 設計: 一覧・ボードを、ローカルだけ / Asana だけに切り替える (Issue #270)

決めること (Issue の会話で決まったもの) は 7 章にまとめる。

## 1. TUI の `f` の一覧

状態の絞り込みの一覧 (`openFilterPicker`) を、見出し付きの 2 つの組にする。上が今の状態、下が新しい「表示するタスク」。どちらも選ぶと一覧を閉じて読み直す (今と同じ。1 回で 1 つだけ変える)。今の値には「今」の印を付け、カーソルは今の状態に置く。

```
┌ 絞り込み ───────────────────────┐
│ 状態                             │
│ > 未完了                    今   │
│   7日以内                        │
│   期限切れ                       │
│   完了                           │
│   すべて                         │
│ 表示するタスク                   │
│   すべて                    今   │
│   ⌂ ローカルだけ                 │
│   Asana だけ                     │
└──────────────────────────────────┘
```

- 見出しの行 (`pickerItem.header`) にはカーソルが止まらない (今の決まりのまま)。
- 混ざる画面 (2 章) でないときは、下の組の 3 つを `disabled` にして、ヒントに「プロジェクトと検索だけ」を出す (選べないが、在ることは分かる)。
- 一覧の中の文字の絞り込み (pickersearch) は今のまま効く。見出しは下に出る項目があるときだけ出る (今の決まり)。
- 項目の値は `status:<n>`・`where:<all|local|asana>` (今の値は状態の番号だけ)。
- カーソルは今の状態の行 (見出しの 1 行の分だけ足した位置) に置く。
- 選べないときのヒントは「プロジェクトと検索だけ」を出し、「今」の印は出さない (`hint` は 1 つなので、選べない理由を優先する)。
- 下の組の「すべて」は、上の組の「すべて」と見分けるため「Asana とローカル」と書く (検索では GitHub の Item も入るが、ラベルは同じにする)。

### 1.1 状態の持ち方

- `Model.list` に `where listWhere` を足す (`whereAll`・`whereLocal`・`whereAsana`。既定 `whereAll`)。状態の絞り込み (`m.list.filter`) と同じく、画面全体で 1 つ。プロジェクトを移っても変わらない。TUI を閉じれば忘れる (起動したら「すべて」)。
- 混ざらない画面では値を持ったまま効かせない。混ざる画面に戻れば、また効く。
- 保存した検索を開く (`searches.go`) と状態を `filterOpen` に戻す今の動きに合わせて、`where` は変えない (保存した検索は混ざらない画面なので効かない)。

## 2. 効く画面と、読む置き場所

| 画面 | すべて | ⌂ ローカルだけ | Asana だけ |
|---|---|---|---|
| Asana のプロジェクトの一覧・ボード・タイムライン (`queryRows` の `scopeProject`) | Asana とローカル (`WhereWritable`、今と同じ) | ローカル (`WhereLocal`) | Asana (`WhereAsana`) |
| Asana のプロジェクトのカレンダー (`loadCalendar`) | Asana とローカル (`WhereWritable`。**今は Asana だけ**) | ローカル | Asana |
| 検索 (`queryRows` の `query != ""`、どの画面から始めても) | Asana・ローカル・GitHub (`SearchWhere`、今と同じ) | ローカル | Asana (GitHub の Item は出ない) |
| マイタスク・受信トレイ・最近の変更・保存した検索・手元の動き・進み具合 | 効かない (今のまま) | | |
| ローカルのプロジェクト・GitHub の Project | 効かない (今のまま。そのプロジェクトの置き場所だけ) | | |

- 「混ざる画面」の判定は 1 か所 (`m.whereApplies()`) にまとめる: 検索中 (`m.search.query != ""` で保存した検索でない)、または `scopeProject` で `!sc.local && sc.gh == nil` かつ `!app.LocalOnly(sc.project) && !app.OnGitHub(sc.project)` (`viewsProject` と同じ条件)。カレンダーはプロジェクトのときだけ (マイタスクのカレンダーは効かない)。
- 置き場所への直し方は `listWhere.app(search bool) app.Where` に置く (上の表)。`queryRows` は今 `filterMode` を受けるので、同じく `listWhere` を受ける引数を 1 つ足す (`loadList` の取り込み口 `model.go:504` で一緒に写す)。
- **カレンダー**: 今はプロジェクトのカレンダーだけ Asana のタスクしか出さない (`TaskList{Filter: f}` で `Where` が空 = `ListWhere`)。一覧・ボードとそろえて、「すべて」は `WhereWritable` にする。マイタスクのカレンダーは今のまま (`Where` 空)。
- **カレンダーの印**: 今のカレンダーはマスの名前 (`calendar.go` の描画) と日の一覧 (`openDayPicker`) に `⌂` を付けない (今まで Asana のプロジェクトのカレンダーにローカルのタスクが出なかったため)。混ざるようになるので、ローカルのタスク (`app.LocalOnly(t.GID)`) には一覧と同じく `⌂` とローカルの色を付ける。
- `loadCalendar` は `m.list.where` と効く画面かどうかを、`return func()` の前に写す (今の `filter` と同じ)。
- **Asana にも探す (`g`、`searchAsana`)**: 効く画面で「ローカルだけ」のときは探さずに、状況の行に「ローカルだけを表示中です (f で切り替え)」と出す。Asana が見つけたもの (`found`) を足すのは、置き場所に Asana が入るときだけ (`app.WithFound` を呼ぶ前に見る)。
- タイムライン・ボードは一覧と同じ行 (`queryRows`) を使うので、そのまま効く。
- 数 (`タスク (12 ⌂3)`) は今のまま、出ている行を数える。

## 3. 見せ方

### 3.1 見出し

「すべて」以外で、混ざる画面にいるときだけ、状態の札の横に札を 1 つ足す。ローカルはローカルの色 (`st.localHead`)、Asana は状態の札と同じ色 (`st.headerFilter`)。

```
 asagao  新居  [期限切れ]  [⌂ ローカルだけ]  [ボード]
 1 担当者別*  2 期限切れボード
```

```
 asagao  検索: 見積  [未完了]  [Asana だけ]
```

- マイタスクなど効かない画面では出さない (効いていないものを出すと、隠れていると読まれるため)。
- 幅が足りないときの切り方は、今の札と同じ (見出しの行の末尾から切れる)。

### 3.2 空の一覧の案内

`emptyHints` (`view.go`) に、「すべて」以外で混ざる画面のとき 1 行足す。

```
  ⌂ ローカルだけを表示しています (f で「すべて」に戻す)
```

このときは「a でタスクを追加」の案内 (`narrowed` でないときの 1 行) を出さない (絞って空になっているため。状態の絞り込みと同じ扱い)。

### 3.3 文言

| 鍵 | 日本語 | 英語 |
|---|---|---|
| 組の見出し | 状態 / 表示するタスク | Status / Show tasks |
| 項目 | Asana とローカル / ⌂ ローカルだけ / Asana だけ | Asana and local / ⌂ Local only / Asana only |
| 効かない画面のヒント | プロジェクトと検索だけ | Projects and search only |
| 見出しの札 | ⌂ ローカルだけ / Asana だけ | ⌂ Local only / Asana only |
| 空の案内 | %s を表示しています (%s で切り替え) | Showing %s (%s to change) |
| `g` を断る | ローカルだけを表示中です (%s で切り替え) | Showing local tasks only (%s to change) |

キーは今の `emptyHints` の `say("filter", …)` と同じく、割り当てたキーを差し込む (`f` を書き込まない)。

## 4. 名前付きビュー

### 4.1 `views.toml` の鍵

`readmodel.SavedView` に `Where string \`toml:"where,omitempty" json:"where,omitempty"\`` を足す。

| 値 | 意味 |
|---|---|
| 無い・`""`・`all` | Asana とローカル (TUI の「すべて」、`WhereWritable`) |
| `local` | ローカルだけ |
| `asana` | Asana だけ |

```toml
[[view]]
project = "1209876543210"
name = "手元のメモ"
mode = "board"
where = "local"
```

- 値の名前は CLI・MCP の `--where`・`where` とそろえる。`github` は受けない (ビューは Asana のプロジェクトだけなので、GitHub の Item が出ることはない)。
- `Compact` は `all` を空にする (既定の値は書かない。今の `mode`・`status` と同じ)。`Same` は `Where` も比べる (空と `all` は同じ)。
- `ValidateView` は `Where` が空・`all`・`local`・`asana` のどれかでなければ、`Field: "where"` の `ViewError` にする (`status` と同じく、ちょうどその文字の並びだけ。大文字は受けない)。手で書いた知らない値 (`"github"`・`"Local"`・`"both"`) は、今の決まりどおりファイル全体の読み込みのエラーになり、保存も削除もしない。
- **古いファイル** (`where` の無いもの): そのまま読め、`all` の意味になる。移すことも書き直すことも要らない。
- **古い asagao** (この変更の前の版): `DisallowUnknownFields` で、`where` を持つビューのあるファイルを「知らない鍵」として読み込みのエラーにする。書き換えないので、ファイルは失われない。`all` は書かないので、`where` を選んだビューが無いかぎり前の版でも読める。docs/features.md に 1 行書く (古い版の MCP サーバーが動いたままだと `list_views` などが「知らない鍵」のエラーになり、起動し直せば直ることも)。
- 1 つのビューの大きさ (16KB) の計算 (`viewSize`) には、鍵が増えるだけで変わりはない。

### 4.2 TUI

- `currentView` が `Where: m.list.where.name()` を入れる (Compact で `all` は空になる)。
- `flowViews` (`views.go:178`、ビューを項目ごとに組み直して `lv.flow` を作る所) に `Where: v.Where` を足す。これが無いと、切り替えで `where` が入らず、`*` の判定と上書きで `where` が黙って消える。
- `applyView` が `lv.flow.Where` から `m.list.where` を流し込む (空は `whereAll`)。ビューは Asana のプロジェクトだけなので、流し込んだ後は必ず効く画面にいる。
- `activeView` の `*` は `SavedView.Same` が `Where` を比べるので、切り替えた後に `f` で「ローカルだけ」に変えれば `*` が付き、同じ数字で戻せば消える。
- `viewSummary` (一覧の要約) に、`all` 以外なら札の文言を足す (`ボード  期限切れ  ⌂ ローカルだけ`)。
- 上書き (`overwriteView`) と新しい保存 (`viewToWrite`) は `currentView` を使うので、足すことは無い。

```
┌ ビュー ──────────────────────────────────────┐
│ > 1 担当者別*      リスト  担当者            │
│   2 手元のメモ     ボード  ⌂ ローカルだけ    │
│   今の表示を新しいビューとして保存           │
│   「担当者別」を今の表示で上書き             │
│   ビューを削除…                              │
└──────────────────────────────────────────────┘
```

### 4.3 CLI

- `views save` に `--where` (`all`・`local`・`asana`。既定は空 = `all`)。値は `app.ParseWhere` と同じく前後の空白と大文字を許して読み、決まった小文字の名前で書く。`github` はエラー (`--where: views are for Asana projects: all, local or asana`)。
- `views list` (表と `--json`) に `where` を出す (`--json` は `SavedView` の鍵がそのまま出る。表は `SavedView.Conditions()` に `where=local` の形で足す。`all` は出さない)。
- `task list --view`: ビューの `where` で読む (`viewList` の `BuildFilterWhere` に `WhereAsana` でなく、ビューの置き場所を渡す)。`--where` を明示して `--view` と一緒に使うとエラー (今の「`asana` 以外の `--where`」から「`--where` を付けたら」に変える。`cmd.Flags().Changed("where")`)。エラーの文は「ビューの `where` を変えるには、ほかの条件もすべて付けて `views save --where … --force`」と案内する。
- 置き場所に Asana が無いビュー (`local`) では、`openProject` で Asana に取りに行かない。
- `task list --view` は今「`.asana.json` のプロジェクトを使わない」(`viewName == ""` のときだけ使う) ので、そこは変えない。

### 4.4 MCP

- `save_view` に `where` (`"all"`・`"local"`・`"asana"`、既定 `"all"`)。説明に 1 行。読み方は CLI と同じ (`app.ResolveView` で直す)。
- `list_views` は `SavedView` の `where` をそのまま出す (`all` は出ない)。
- `list_tasks` の `view`: ビューの `where` で読む。`where` を引数で渡したらエラー (今は `asana` 以外ならエラー。空でなければエラーに変える)。`viewInput` は `app.Where` を返し、`listTasksAsIs` はビューがあるとき `ParseWhere` を通さずにそれを使う (文字列で持ち回ると、`WhereWritable.String()` が `""` なので `ListWhere` = Asana だけに化ける)。置き場所に Asana が無いビューでは Asana に取りに行かない。
- 説明とエラーの文を直す: `io.go` の `View` の説明 ("a where other than asana")、`list_views`・`save_view` の説明 (鍵の並びに `where`)、`tErrViewWhere`。CLI の `tViewWhere` も。

### 4.5 置き場所への直し方 (app)

`app` に `ViewWhere(v readmodel.SavedView) Where` を置く: 空・`all` → `WhereWritable`、`local` → `WhereLocal`、`asana` → `WhereAsana`。CLI・MCP・(TUI のテスト) が同じものを使う。

- `ViewSpec` は `(FilterSpec, Where, groupBy)` を返す (今は置き場所を返さないので、CLI・MCP がビューの `where` を受け取れない)。
- `ResolveView` は、最初の `ValidateView` の**前に**、受けた `where` を `parseViewWhere` (`ParseWhere` と同じ読み方で、`github` を断る) で小文字の名前にそろえる (後だと ` LOCAL ` が弾かれる)。
- `parseViewWhere` のエラーに入れる受けた値は 64 バイトで切って `%q` で書く (MCP・CLI からの大きな値を、そのままエラーに載せない)。ファイルから読んだ値のエラーは、`status` と同じく `termsafe.String` を通す。

## 5. 型と置き場所

| 置き場所 | 変えるもの |
|---|---|
| `internal/readmodel/views.go` | `SavedView.Where`、`ViewWheres = []string{"all", "local", "asana"}`、`Compact`・`Same` |
| `internal/app/views.go` | `ValidateView` の `where`、`ResolveView` で直す、`ViewWhere`、`ViewSpec` が `Where` を返す |
| `internal/cli/views.go`・`task.go` | `views save --where`、`views list` の表、`viewList`・`checkViewFlags` |
| `internal/mcpserver/views.go`・`io.go` | `SaveViewInput.Where`、`viewInput` |
| `internal/tui/model.go` | `listWhere` 型と `m.list.where`、`loadTasks` で写す |
| `internal/tui/pickers.go`・`board.go` | `openFilterPicker` の 2 組、`pickFilter` の値の読み方 |
| `internal/tui/data.go`・`calendar.go`・`remotesearch.go` | 置き場所を `listWhere` から決める、`found` を足すか、`g` を断る、カレンダーの `⌂` |
| `internal/tui/view.go` | 見出しの札、空の案内 |
| `internal/tui/views.go` | `flowViews`・`currentView`・`applyView`・`viewSummary` |
| `internal/tui/text_*.go`・`internal/cli`・`internal/mcpserver` の文言 | 3.3 の文言、CLI・MCP のエラー |

## 6. 段階

1. **ビューの `where` (readmodel・app・CLI・MCP)**: 4.1・4.3・4.4・4.5。文書 docs/features.md・docs/cli.md・docs/mcp.md と英語版。TUI の取りこぼしを防ぐため、`flowViews` の `Where` の 1 行と、`overwriteView` で `lv.saved.Where` を残すことはこの段に入れる (段 1 だけが入った状態で、CLI で `local` にしたビューを TUI で上書きしても `where` が消えない)。
2. **TUI の切り替え**: 1 章〜3 章と 4.2。文書 docs/tui.md と英語版。

2 つの段は同じリリースに入れる (TUI・CLI・MCP をそろえる)。

## 7. 決めたこと

| 問い | 決めたこと | 理由 |
|---|---|---|
| 新しいキーか | `f` の一覧に別の組で足す | Issue の会話で決定 |
| 状態とは | 別に掛かる (AND)。既定は「すべて」 | Issue の会話で決定 |
| 効く画面 | Asana のプロジェクトの一覧・ボード・タイムライン・カレンダーと検索 | 混ざる画面だけ (会話で決定) |
| 検索の「Asana だけ」に GitHub の Item を入れるか | 入れない | CLI・MCP の `--where asana` と同じ意味にそろえる。GitHub の Item は「すべて」で出る |
| 効かない画面での一覧の組 | 出すが選べない (ヒント付き) | 在ることが分かり、なぜ選べないかも分かる |
| 見出しに出すか | 「すべて」以外で、効く画面のときだけ出す | 隠れているタスクがあることを見落とさない。効かない画面で出すと誤解する |
| `*` の判定 | 入れる | ビューに保存する値なので、違えば「変更あり」 |
| 値の名前 | `all`・`local`・`asana` (`github` は不可) | CLI の `--where` とそろえる。ビューは Asana のプロジェクトだけ |
| `--view` と `--where` / `where` | 一緒ならエラー | ほかの条件と同じ。どちらが勝つか迷わせない |
| `where` の無いビューの CLI・MCP | `all` (Asana とローカル) | TUI でそのビューを開いたときと同じ中身にする |
| プロジェクトのカレンダーの既定 | Asana とローカル | 一覧・ボードとそろえる (今は Asana だけで食い違っている) |
| 覚えておくか | 覚えない (起動したら「すべて」) | 状態の絞り込みと同じ |

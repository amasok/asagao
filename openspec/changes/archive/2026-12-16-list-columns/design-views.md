# 設計: 名前付きビューの列の設定 (Issue #271)

design.md 2 章の「表示する項目」を、名前付きビュー (#242) ごとに持てるようにする。形は #270 の `where` と同じ流れ (`readmodel.SavedView` → `app.ValidateView`・`ResolveView` → CLI・MCP → TUI の `flowViews`・`currentView`・`applyView`) に乗せる。ビューは Asana のプロジェクトだけのもの (今と同じ) なので、フィールドの id は Asana の gid。

## 1. `views.toml` の鍵

```toml
[[views]]
project = "1201234567890"
name = "自分の今日"
status = "due_week"
assignees = ["me"]
columns = ["tags", "field:1209876543210"]   # 担当者と期日は出さない
```

- `readmodel.SavedView.Columns []string` (`toml:"columns,omitempty" json:"columns,omitempty"`)。
- 中身は design.md 2 章の項目の名前 (`assignee`・`due`・`tags`・`field:<gid>`) を出す順に並べたもの。手で書いたファイルと CLI・MCP の入力では `field:<名前>` も書ける (使うときに gid にする。3 章)。
- 鍵が無い (nil) = ビューは列を決めない (プロジェクトの設定、無ければ最初の表示を使う)。
- 何も出さないときは `columns = ["none"]` (TOML の `omitempty` は空の配列を書かないため)。`none` は 1 つだけで書く。
- `ViewColumnWords = []string{"assignee", "due", "tags", "none"}`、`MaxViewColumns = 33` (3 + フィールド 30)。`field:` は 30 個まで (`maxCardFields` と同じ。TUI の ☑ を外す操作が上限で断られないため)。
- `Compact` は `Columns` の順と中身を変えない (重なりは検査で断る)。長さ 0 (手で書いた `columns = []`) だけは nil にする (書き戻すと `omitempty` で消えるので、読んだときから「列を決めない」と同じにする)。
- `Same` は `Columns` を順も含めて比べる (`slices.Equal`。nil と nil は同じ、nil と `["due"]` は違う)。
- `Conditions` に `columns=tags,field:1209876543210` を足す (`views list` の表と `list_views`)。

## 2. 検査

CLI・MCP から来る列の名前と、手で書いた `views.toml` は信用できない入力として扱う。

### 2.1 `ValidateView` (ファイルを読むとき・書く前、キャッシュなし)

`Field: "columns"` の `ViewError` にする。どれか 1 つでも合わなければ、今と同じくファイル全体を読めない扱い (ほかの鍵と同じ厳しさ)。

| 検査 | エラー |
|---|---|
| `len(Columns) > MaxViewColumns`、または `field:` が 30 個を超える | 「列は %d 個まで (フィールドは %d 個まで) です」 |
| 項目の文字列が 120 バイトを超える | 「列の名前は %d バイトまでです」 |
| 制御文字・タブ・改行・壊れた UTF-8 (今の `unsafe`) | `tViewControl` |
| `ViewColumnWords` でも `field:` で始まるものでもない | 「列は assignee・due・tags・none・field:<名前か gid> のどれかにしてください (%q)」 |
| `field:` の後ろが空、または前後に空白 | 同じ |
| `none` がほかと一緒 | 「none はほかの列と一緒に書けません」 |
| 同じ項目が 2 回 (完全一致) | 「列 %q を 2 回書いています」 |

エラーに入れる値は `termsafe.String` を通し、64 バイトで切る (`cutBytes`、#270 の `maxViewWhereEcho` と同じ)。

### 2.2 `ResolveView` (CLI・MCP の入力)

1. 数の上限を先に見る (`len(in.Columns) > MaxViewColumns` なら、キャッシュを読む前にエラー)。
2. 決まった名前は前後の空白を除き、ASCII の大文字・小文字を区別しない (`Due` → `due`、`FIELD:見積もり` → `field:見積もり`)。`parseViewColumns` で `ValidateView` の前に通す (`parseViewWhere` と同じ位置)。
3. `ValidateView` で形を見る (2.1)。
4. プロジェクトを決めたあと、`field:` の後ろを `q.CardFieldChoices(ctx, pg)` のフィールドで gid にする: gid と一致するもの、無ければ名前 (ASCII の大文字・小文字を区別しない) が一致するもの。名前が 2 つ以上なら `tViewAmbiguous` (gid を並べる)、無ければ `%q: 見つかりません` (`readmodel.ErrNotFound`)。フィールドが取れない (`CardFieldsPlan`・`NotFetched`・`None`) のに `field:` があればエラー「このプロジェクトのフィールドはまだ取れていないので、列にフィールドを指定できません」。
5. gid にしたあとの重なり (名前と gid で同じフィールドを 2 回) もエラー (2.1 の重なりと同じ文)。
6. 保存するのは `field:<gid>`。入力が空 (CLI で `--column` 無し、MCP で `columns` 無しか `[]`) は nil (ビューは列を決めない)。

### 2.3 文言 (`app/views.go`、日本語 / 英語)

| 鍵 | 日本語 | 英語 |
|---|---|---|
| `tViewColumnsMany` | 列は %d 個まで (フィールドは %d 個まで) です | at most %d columns (%d fields) |
| `tViewColumnLong` | 列の名前は %d バイトまでです | a column is at most %d bytes |
| `tViewColumnForm` | 列は assignee・due・tags・none・field:<名前か gid> のどれかにしてください (%q) | a column is assignee, due, tags, none or field:<name or gid> (got %q) |
| `tViewColumnNone` | none はほかの列と一緒に書けません | none cannot be given with other columns |
| `tViewColumnTwice` | 列 %q を 2 回書いています | the column %q is given twice |
| `tViewColumnNoFields` | このプロジェクトのフィールドはまだ取れていないので、列にフィールドを指定できません | this project's fields are not fetched, so a column cannot name a field |

## 3. TUI

### 3.1 読み込み (`flowViews`)

- `flow.Columns` に、`field:<名前>` をプロジェクトのフィールド (`CardFieldChoices`) の gid にしたものを入れる。見つからないものは `missing.columns` に入れて除く (`missingValues.count` に足し、`missingSummary` で「列 n」として知らせる)。gid にしたあとの重なり (手で書いた名前と gid の両方) は後ろを除く。`none` は `["none"]` のまま。
- 列が全部見つからなかったとき (`none` でない列があったのに 1 つも残らない) は `flow.Columns = nil` にする (ビューはプロジェクトの表示に従って見え、`*` は付かない。覚えた値は 3.4 で残す)。
- `#270` の `Where` と同じく、読み込みで `Columns` を写す (`readmodel.SavedView{…, Where: v.Where, Columns: …}`)。

### 3.2 状態

```go
// viewColumns are the items the chosen view shows (design-views.md 3.2), not stored until
// the view is overwritten.
type viewColumns struct {
	project, view string // the project and the view chosen when they were set
	items         []string // empty: none
	set           bool
}
```

- 「ビューを選んでいる」は、`m.vw.chosen[project]` が今あるビューを指していること (`chosenView() (loadedView, bool)`)。`activeView` の自動の一致 (選んでいないのに中身が同じビュー) は使わない。
- `shownItems` (design.md 2 章) が `viewCols.items` を使うのは、`set` で、`viewCols.project`・`viewCols.view` が開いているプロジェクトと `chosenView` の名前に合うときだけ。合わなければ使わない (プロジェクトを移った・別のビューを選んだ・選んだビューが消えた)。
- `applyView`: `lv.flow.Columns != nil` なら `set = true`・`items` (`["none"]` は空)、nil なら `set = false`。
- 選んだビューを消したとき (`onViewSaved` の削除で `chosen` が消える) は `set = false`。

### 3.3 `"` で変えたとき

| 状態 | `"` で変えるもの | 一覧の先頭の行 |
|---|---|---|
| ビューを選んでいない | プロジェクトの設定 (今と同じ) | 「最初の表示に戻す」(変えているとき) |
| ビューを選んでいて `set = false` (列を決めないビュー) | プロジェクトの設定 (ビューはプロジェクトに従うので、画面と保存先が合う) | 「このビューだけの表示にする」(`set = true`、`items` は今の `shownItems`) |
| ビューを選んでいて `set = true` | `m.list.viewCols` (store には書かない) | 「プロジェクトの表示に従う」(`set = false`) |

- `viewCols` を変えると、ビューのタブに `*` が付き (`Same` が `Columns` で違う)、今の「上書き」で保存する。
- 一覧の題は、`set = true` のとき「表示する項目 · ビュー「<名前>」」、ほかは「表示する項目 · <プロジェクト>」(ビューを選んでいれば後ろに「· ビュー「<名前>」はプロジェクトに従う」)。名前は `termsafe.String` を通す。

### 3.4 保存 (`currentView`・`viewToWrite`・`overwriteView`・`saveNewView`・`viewSummary`)

- `currentView`: 3.2 の条件で `viewCols` を使うときは `Columns = items` (空なら `["none"]`)、そうでなければ nil。
- `overwriteView` (`GroupBy` と同じ形): `slices.Equal(v.Columns, lv.flow.Columns)` (`"` で変えていない) なら `v.Columns = lv.saved.Columns` (見つからない列も名前もそのまま)。変えていて `v.Columns` が nil でなければ、見つからなかった列 (`missing.columns`) を後ろに足す (`appendMissing`)。足したあと `none` がほかと一緒なら `none` を除き、上限 (2.1 の数・フィールド 30) を超える分は足さない。`v.Columns` が nil (プロジェクトに従う) なら足さない。
- `saveNewView` は `currentView` のまま (ビューの列を使っていなければ `columns` の無いビュー = プロジェクトに従う)。
- `viewSummary`: ビューが列を決めているとき「列 n」(n は項目の数、`none` は 0) を足す。

## 4. CLI・MCP

### 4.1 CLI

```
asagao views save today --project Home --status due_week --assignee me --column tags --column "field:見積もり"
asagao views save bare --project Home --column none
```

- `views save --column <列>` (`StringArrayVar`、繰り返して並べる順)。説明: `Column to show, in order: assignee, due, tags, field:<name or gid>; none for no column. None given: the project's choice`。
- `views list` の表は `Conditions` に `columns=…` が出る。
- `task list --view` の出力は変えない (列は TUI の見せ方)。

### 4.2 MCP

- `SaveViewInput.Columns []string` (`json:"columns,omitempty"`、jsonschema: `the columns the TUI's cards and list rows show, in order: "assignee", "due", "tags", "field:<name or gid>"; ["none"] for none; absent: the project's choice. Saved by the field's gid`)。
- `save_view`・`list_views` の説明に `columns` を足す。`list_views` は `ViewListing` (`SavedView` を含む) なので `columns` がそのまま出る。

### 4.3 文書

`docs/features.md` (「プロジェクトの名前付きビュー」に `columns` の鍵と例、前の版では読めないこと)、`docs/cli.md` (`views save --column`)、`docs/mcp.md` (`save_view` の `columns`) と `docs/en/` の同じもの。

## 5. テスト

- `readmodel`: `Same` が順の違う `Columns` を違うとみる・nil 同士を同じとみる、`Compact` が `Columns` を変えない、`Conditions` に `columns=`。
- `app`: `ValidateView` が 34 個・121 バイト・制御文字・知らない名前・`field:`・`none` とほか・重なりを断る、エラーの値が 64 バイトで切られ制御文字が除かれる。`ResolveView` が ` Due ` を `due` に、`field:見積もり` を gid に、同じ名前の 2 つのフィールドで gid を並べたエラー、名前と gid の重なりでエラー、フィールドの取れないプロジェクトで `field:` がエラー、数の上限をキャッシュを読む前に断る。
- `config`: `columns = ["none"]` を書いて読める、`columns` の無い古いファイルが読める。
- `cli`: `views save --column due --column tags` → `views list` に `columns=due,tags`、`--column foo` でエラー。
- `mcpserver`: `save_view` の `columns`、`list_views` に `columns`、知らない名前でエラー、`[]` で鍵が書かれない。
- `tui`: 全部見つからないビューを選んでも `*` が付かず上書きで `field:999` が残る、`["due","field:999"]` で期日を外して上書きすると `["field:999"]` (none が残らない)、自動の一致しかないときの `"` はプロジェクトの設定に書く、列を決めないビューを選んでいるときの `"` はプロジェクトの設定に書く、「このビューだけの表示にする」で `*`、選んだビューを消すと `viewCols` を使わない、手で書いた名前と gid の重なりが 1 列になる、列を決めたビューを選ぶとカードとリストがその項目になる、列を決めないビューではプロジェクトの設定、ビューを選んで `"` で変えると `*` が付き store に書かれない、上書きで `columns` が入る、見つからない列が上書きで残る、ビューを選んでいないときの `"` はプロジェクトの設定に書く。

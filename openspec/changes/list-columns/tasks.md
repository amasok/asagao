# タスク

設計のレビューと、利用者の確認の後に実装する。**#270 (where-filter) の TUI の段を取り込んでから始める** (design.md 7 章)。2 つの段に分け、1 段 = 1 ブランチ (`list-columns-1`・`list-columns-2`)、段ごとに担当を替える。**2 つの段は同じリリースに入れる** (段 1 だけではリストで `"` を押しても見た目が変わらない)。どの段も `go test -race ./internal/tui/...` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 3 つの項目を選べるようにし、リストでも `"` を使う (design.md 2・3 章)

- [ ] 1.1 `internal/tui/cardfields.go`: `cardChoice`・`cardHide` (`hideAssignee`・`hideDue`・`hideTags`)・`chosen()`。`parseCardFields` (`hide` を `json.RawMessage` で別に解く、知らない名前・重なり・型違いを捨てても `fields` は残す)・`formatCardFields` (`fields` が nil なら鍵を書かない)・`loadCardFields` を `cardChoice` に。`cardFieldsState`・`cardFieldsLocal`・`cardFieldsWrite`・`cardFieldsMsg.stored` を `cardChoice` に。`writeCardFields` は `!chosen()` で `ClearCardFields`。`chosenCardFields` を `(cardChoice, bool)` に、`cardShows(item)` を足す。呼ぶ側ごとの `fields == nil` と `chosen()` の見分けは design.md 3.2 のとおり
- [ ] 1.2 `internal/tui/cardfields.go` `refreshCardFields`・`pickCardField`・`cardFieldsShown`: 3 つの項目の行 (値は `\x00assignee` などの決まった値)、GitHub では「ラベル」、フィールドが取れないときも 3 つは出す、「列の幅を自動に戻す」はボードのときだけ、題の数 (design.md 2 章)
- [ ] 1.3 `internal/tui/model.go`: `tasksLoadedMsg.cardFields` を `cardChoice` に (`loadList` の 1 か所)
- [ ] 1.4 `internal/tui/boardcard.go` `cardRows`・`cardFieldText`: 外した担当者・期日・タグを出さない、`cardChoice.fields` を見る。`internal/tui/board.go` `cardLine`: 期日を外したら出さない。`internal/tui/ghprojects.go` `githubCardName`: 担当者を外したら `@login` を付けない
- [ ] 1.5 `internal/tui/keymap.go`: `card_fields` の `ctx` を `ctxList | ctxBoard`、`contextNavHelp` のリストの組に `"`。`internal/tui/text_keymap.go`: design.md 2 章の文言
- [ ] 1.6 テスト: design.md 8 章の「覚え方」「一覧」「ボード」 (`{"hide":["due"]}` で重要なフィールドが出る、fields nil で担当者を切り替えると `{"hide":["assignee"]}`、hide があるときフィールドを切り替えても hide が残る、`"hide":"due"` でも fields が残る)。今の `"` とカードのテストの期待を直す
- [ ] 1.7 文書: `docs/tui.md`・`docs/en/tui.md` のキーの表の `"` (「ボードだけ」を外す) と「カードに出すフィールド」の節 (3 つの項目、題、最初の表示に戻す、前の版では外した項目が戻ること)

## 2. リストの列 (design.md 4・5 章)

- [ ] 2.1 `internal/tui/listcols.go` (新): `listCols`、`(m *Model) listColumns(w int) *listCols` (出す一覧かどうか: プロジェクト・保存した検索でない・検索の語が無い・タイムラインでない。列と幅は `m.list.all` から、結果は `m.list.all` と幅が変わるまで取っておく。名前に 20 字残してフィールド → タグ → 担当者 → 期日の順に省く)、`(m *Model) colCells(t, cols, faded, selected) string` (色・札・`#名前`・空白で埋める) (design.md 4・5・6 章)
- [ ] 2.2 `internal/tui/view.go` `listLines`・`taskLine`: `listColumns` を 1 回作って `taskLine` に渡す (引数を 1 つ足す。呼ぶのは `listLines` の 2 か所)。`cols != nil` のとき `fieldBadges` と `githubRowName` の担当者・ラベルを付けず (イテレーションは列に無いとき・`外` はいつも残す。`githubRowName` に引数を足すか、部分を分けて返す)、`deskTaskRight` には列を引いた幅を渡し、右端の期日の代わりに列を描く。選んでいる行も同じ位置
- [ ] 2.3 テスト: design.md 8 章の「リストの列」
- [ ] 2.4 文書: `docs/tui.md`・`docs/en/tui.md` のリストの行の説明 (列・順・省き方・色) と `"` の節に「リストの列にも効く」
- [ ] 2.5 archive のとき: `openspec/specs/tui-layout/spec.md` の Purpose の「リストの行に出す中身そのものは扱わない」を直す

# タスク

設計のレビューと利用者の確認の後に実装する。小さな変更なので 1 段 (ブランチ `list-zoom-1`) にまとめる。`internal/tui` の `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。移行・設定の追加は無い。

## 1. 一覧の全画面 (段 1)

- [ ] 1.1 `internal/tui/model.go`: `Model` に `listZoom bool` (覚えない)。`layout.go`: `listZoomed()`、`detailHidden()` を `(m.hideDetail || m.listZoomed()) && m.detailPaneToggleable()` に、`layoutKey` の頭で全画面の一覧なら終えるだけ (`saveLayout` を呼ばない) にし、`toggleListZoom()` (狭い端末の案内を含む) と `fixListZoomFocus()` を足す。`layoutState` は変えない (design.md 2・4.3・4.4・7 章)
- [ ] 1.2 `internal/tui/view.go`: `paneWidths` に全画面の一覧の分岐 (詳細の全画面・狭い端末の後)。ヘッダーに `[一覧だけ · Z で戻る]`、そのとき `[詳細なし]` は出さない (design.md 3・6 章)
- [ ] 1.3 `internal/tui/keymap.go`: action `list_zoom` (`key: ""`・`shortcut: ["Z"]`・`groupView`・文脈は design.md 4.1・`ready` で詳細の全画面を外す)。`deskActivityAction` の許す id に `list_zoom`。`withBindings` で、`[keys]` がほかの action に `Z` を割り当てていて `list_zoom` を割り当て直していなければ既定の `Z` を外す (`copy_link` の `y` と同じ。design.md 1.1)。`text_keymap.go` に `tActListZoom`、`text_view.go` に `tHeadListZoom`、`text_*.go` に狭い端末の案内と「一覧の全画面を終えました」
- [ ] 1.4 `internal/tui/model.go`: `back` に全画面の一覧を終える case (検索の後・詳細ペインの前)。`tab` で隠れたペインへ移らない。`Update` の終わり (`arriveBefore` で早く返る道も) で `fixListZoomFocus()`。`subtasks.go`: `collapseOrUp` は全画面のあいだ `hideSidebar` を下ろさない (design.md 4.2〜4.4)
- [ ] 1.5 文書: `docs/tui.md` と `docs/en/tui.md` の「画面の構成」の表と段落、ヘッダーの札の表、キーの表、覚えることの注記 (design.md 8 章)
- [ ] 1.6 テスト (`internal/tui/listzoom_test.go`、新)。どれも今のコードでは落ちるもの:
  - 押す→戻る: 幅 120 のリストで `Z` → `paneWidths` が `(0, 120, 0)`、ヘッダーに `[一覧だけ`、`[詳細なし]` は無い。もう一度 `Z` → 押す前と同じ幅 (サイドバー・詳細の幅、`<` / `>` で変えた割合も)。`esc`・`backspace`・`q` でも戻り、`q` で終了しない
  - 記憶が変わらない: `\` で隠してから `Z` → `>` で `hideDetail` が真のまま (`layoutKey` の頭で終える順番の確かめ)。`b` で隠してから `Z` → `h` で `hideSidebar` が真のままで、ストアの `LayoutState` が書かれない。`Z` で入って出たあと、`hideSidebar`・`hideDetail`・`detailRatio` が押す前と同じで、ストアの `LayoutState` が押す前と同じ (`saveLayout` が書かない)。全画面のあいだに `b`・`\`・`<`・`>` を押すと全画面が終わるだけで、覚えている値は変わらない。もとから `b`・`\` で隠していたときは、戻ると隠れたまま
  - esc の順番: 印があるときは `esc` で印が外れ、全画面は続く。検索があるときは `esc`・`backspace` で検索が消え、もう一度で全画面が終わる。検索があっても `q` は全画面を終え、終了しない
  - 詳細の全画面から戻る: 全画面のあいだに `enter` (と `l`・`z`、ボードの `enter`) で詳細の全画面を開き、`esc` で全画面の一覧 (`paneWidths` が `(0, 幅, 0)`) に戻る
  - 幅の狭い端末: 幅 80 で `Z` → `listZoom` は立たず、案内が出る。幅 120 で `Z` のあと幅 80 にすると 1 ペインの表示で印は出ず、幅 120 に戻すと全画面の一覧に戻る。幅 80 のあいだに `Z` で全画面が終わる
  - ほかの表示: ボード・カレンダー・タイムラインで `Z` → サイドバーの幅が 0 で全幅。`v` で切り替えても続く
  - フォーカス: サイドバー・横の詳細ペインにいるときに `Z` で一覧へ。全画面のあいだ `tab` でフォーカスが動かない。リストで `h` (開いていない親の段) とボードの `h` (いちばん左の列) でフォーカスが一覧のままで、`hideSidebar` が変わらない
  - 詳細の全画面で `b`: 全画面の一覧から開いた詳細の全画面で `b` を押すと、今のとおり `hideSidebar` が変わり、`listZoom` は続く
  - 手元の一覧: ローカルの動きの一覧で `Z` → 全画面
  - `[keys]`: `{"delete_task":["Z"]}` のとき `KeyConflicts` が空、`Z` は削除の確認、全画面 (別の道で入れたとき) のヘッダーに `esc で戻る`。`{"list_zoom":["ctrl+w"]}` のときヘッダーに `ctrl+w で戻る`
  - 起動し直し: 全画面のまま保存されたレイアウトを読み直しても (`applyLayout`)、3 ペインから始まる
  - 直接のキーが重ならないことを、一覧・ボード・カレンダー・サイドバー・詳細の文脈ごとに確かめる (今の `TestAttackMenuKeysUnique` はリストの文脈だけ)

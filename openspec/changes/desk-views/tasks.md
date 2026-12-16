# タスク

設計のレビューと、利用者の確認の後に実装する。2 つの段に分け、段ごとに担当を替える。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。スキーマの移行は無い。TUI・CLI・MCP をそろえるため、2 つの段は同じリリースに入れる。

## 1. 決まりと CLI・MCP (app・cli・mcpserver)

- [x] 1.1 `internal/app/views.go`: `isDeskViewGID` (`desk:` + `[0-9a-f]{16}`)、`validateView` の `project` (数字かそれ)、`desk:` のビューで `tags`・`tag_match`・`assignees`・`fields`・`group_by`・`where` (`""`・`local` 以外)・`columns` (`due`・`none` 以外) を断る (design.md 1.2・1.3・2 章)。`tViewProject`・`tViewNotAsana` の文を変え、`tViewDeskOnly`・`tViewDeskWhere` を足す
- [x] 1.2 `internal/app/views.go`: `ViewProject` (`desk:` の形はそのまま、名前で `PlaceDesk` も受ける、GitHub だけ断る)、`ErrViewNotAsana` → `ErrViewOnGitHub`、`tViewWhere` の文、`ResolveView` (`desk:` の形と、store にあって上げていないことを確かめる (`tViewDeskGone`)。`PlaceDesk` なら引数の `groupBy` が空でなければ断り、 2 章の決まりで先に断り、`where` を空に、`columns` を `parseViewColumns` のあとで検査、タグ・フィールド・担当者の解決を通らない)
- [x] 1.3 `internal/app/views.go`: `ListViews` でローカルのプロジェクトの名前 (store の `DeskProject`)、`ViewListing.Local`・`Sent`。上げ済みは `Missing`・`Sent`、無い・`q.Desk == nil`・読めないときは `Missing` (一覧全体は失敗にしない)
- [x] 1.4 `internal/cli/views.go`: `--project`・`--where`・`--column` の説明、`printViews` の「(ローカル)」。`internal/mcpserver/views.go`: `save_view`・`list_views`・`delete_view` の引数の説明
- [x] 1.5 テスト (1): design.md 9 章の 1〜5・3b と 7
- [x] 1.6 文書: `docs/features.md` (ビューの節: ローカルのプロジェクト、使えるもの、名前が Asana と重なるときは `desk:…`、前の版で読めないこと)・`docs/local.md` (消す・上げるとビュー)・`docs/cli.md`・`docs/mcp.md` と `docs/en/` の同じもの

## 2. TUI

- [x] 2.1 `internal/tui/views.go`: `viewsProject` がローカルのプロジェクトの gid を返す。`flowViews` (`desk:` のビューは `Where` を空に)、`currentView` (`desk:` のとき条件・`where`・グループ分けを空に、列は `due`・`none` だけ)、`applyView` (`m.list.where` を変えない) (design.md 3.2)
- [x] 2.2 `internal/tui/cardfields.go`: `shownItems`・`refreshCardFields` でローカルのプロジェクトは期日だけ (3.3)
- [x] 2.3 テスト (2): design.md 9 章の 6。ローカルのプロジェクトでビューが無いとき見出しの高さが今と同じ。Asana のプロジェクトのビューの今のテストが通る
- [x] 2.4 文書: `docs/tui.md` (ローカルのプロジェクトでもタブ、`"` が期日だけ) と `docs/en/tui.md`

## 3. ほかの変更との取り込み

- [x] 3.1 #281 (tui-start-args) と後に入るほうが、「ローカルのプロジェクトなので名前付きビューを当てられません」の文と、その docs・テストを外す。#281 の設計・docs の `desk:` の gid の例を 16 桁の 16 進数 (21 文字) に直す (design.md 6 章)
- [ ] 3.2 アーカイブのとき、`openspec/specs/project-views/spec.md` の Purpose の「ビューは Asana のプロジェクトだけのもの」を直す

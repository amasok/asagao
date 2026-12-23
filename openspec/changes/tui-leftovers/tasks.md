# タスク

利用者の確認 (APPROVED) の後に実装する。1 段 = 1 つの Issue = 1 人の担当 = 1 つの PR。読むものは `design.md` と担当の `design-<Issue>.md` だけ。触るファイルは各 design の最後にある。

## 始められる順

別の作業: **V5** = `tui-verbs` 段 5、**AI** = agent-info (#337〜#339)。

| 段 | 始められるとき | ぶつかるファイル |
|---|---|---|
| 1 (#334) | すぐ | 無し |
| 2 (#328) | すぐ | 無し (`desksend.go` は段 6 と順に) |
| 3 (#330) | すぐ | `verbhints.go`・`model.go` を V5 と。後から入る方が合わせる |
| 4 (#327) | AI のあと | `domain/approval`・`store/approvals_edit*`・`mcpserver` を AI と |
| 5 (#331) | 段 4 と、V5 の 5.1 のあと | `ghsync/push*.go`・`cli/write.go` を段 4 と、`app/outbox.go` を V5 と |
| 6 (#329) | V5 の 5.3 と段 2 のあと | `tui/desk.go`・`store/schema.go` を V5 と、`desksend.go` を段 2 と |
| 7 (文書) | V5 の archive と段 1〜6 のあと | `docs/` |

並行できる組: 段 1 → 2 → 3 の列と、段 4 → 5 の列。段 6 は、待つものが済めばどちらとも並行できる。

共通: 変えたパッケージの関係するテストだけを `go test -race`。`go build ./... && go vet ./...`、`gofmt`。全体は CI。画面を変えた段は、板と描いた画面の差分表を PR に載せる (幅 160 と 90)。

## 1. ビューの名前 (#334)

- [x] 1.1 `RenameChange` と監査
- [x] 1.2 CLI `views rename`、MCP `rename_view` (組 `view`)
- [x] 1.3 テスト (design-334.md)

## 2. 気になる語 (#328)

- [x] 2.1 `[local] send_warn_words` と検査
- [x] 2.2 `warnwords.go` と 3 つのプレビュー
- [x] 2.3 TUI の 4 つの確認 (タスク・プロジェクト・GitHub・発言)、CLI、MCP の dry run
- [x] 2.4 テスト (design-328.md 5 章) と板 5-2 の照合

## 3. 上下に動かす (#330)

- [x] 3.1 `taskorder.go`: 途中の状態・見た目・`enter` で `MoveAt` を 1 回・読み直しでやめる
- [x] 3.2 `m` の窓の行と理由、下の案内、右上の「手の並び順」
- [x] 3.3 テスト (design-330.md 5 章) と板 5-1 の照合

## 4. GitHub のコメント (#327)

- [x] 4.1 種類 `github.add_comment` と payload・検査・承認の欄
- [x] 4.2 `AddComment`・`FindComments` と、送る・照合する
- [x] 4.3 `Comments` の GitHub の道。範囲・署名・札・回数
- [x] 4.4 TUI の書く窓・未送信のコメント・案内、CLI、MCP、承認の画面 (TUI と Web)
- [x] 4.5 テスト (design-327.md 6 章) と板 8-4 の照合。レビューにセキュリティの観点を入れる

## 5. 1 件だけ送る (#331)

- [ ] 5.1 `outbox.Needs` と表のテスト
- [ ] 5.2 `PushOnly` (Asana と GitHub)
- [ ] 5.3 「未送信」の `a` と下の欄、CLI `outbox send`
- [ ] 5.4 テスト (design-331.md 6 章) と板 6-3 の照合

## 6. 変更を戻す (#329)

- [ ] 6.1 移行 50 (番号はリーダーに確かめる)、`before` を書く・大きさの上限
- [ ] 6.2 `desk_undo.go`: 比べて書く
- [ ] 6.3 右の欄と `e` の確かめ
- [ ] 6.4 テスト (design-329.md 6 章) と板 9-1 の照合

## 7. 文書と archive

- [ ] 7.1 `docs/` と `docs/en/`: tui・cli・mcp・github・local・sync・setup (設定の語)
- [ ] 7.2 `openspec archive tui-leftovers` (`tui-verbs` の archive のあと)、触った領域の `## Purpose`、`npm run spec:index`

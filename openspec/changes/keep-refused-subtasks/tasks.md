# タスク

1 つの PR に、段階ごとのコミットで入れる。

## 1. 戻す (store)

- [ ] 1.1 `internal/store/desk_return_tree.go` (新規): 木を集める・下に足したタスクとコメントをローカルに作る・置けないものを記録する
- [ ] 1.2 `internal/store/desk_return.go` の `DiscardRejectedSend` から呼ぶ。一緒に上げたサブタスクも `return_rejected` で戻し、記録する
- [ ] 1.3 中身の無くなった承認を片付ける (`approvals.go`・`approvals_note.go` の今の関数を使う)
- [ ] 1.4 `internal/readmodel/discard.go`・`text.go`: 新しい理由の文と `Withdrawn`
- [ ] 1.5 テスト `internal/store/desk_return_tree_test.go`: design 2.3 の表の全行、2.2 の移動、承認待ち・承認済み、4 章 (途中の失敗・2 度目・同時の書き込み・届いていたかもしれない親)、`failed` で残る親の下が変わらないこと

## 2. 知らせ (入り口) と文書

- [ ] 2.1 `internal/app/pushnow.go` (`Returned`)、`internal/cli/report.go`・`text_task.go`
- [ ] 2.2 `internal/mcpserver/server.go`・`text_notes.go` の note
- [ ] 2.3 テスト: 入り口ごとの文、`sent: false`、`&#27;` を含む本文の最後の表示 (`internal/ui/format`・`cli`・`mcpserver`・`tui`)
- [ ] 2.4 `docs/local.md`・`docs/sync.md`・`docs/cli.md` と `docs/en/` の同じ所
- [ ] 2.5 archive と目次 (`npm run spec:index`)

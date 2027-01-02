# タスク

1 つの PR に、段階ごとのコミットで入れる。

## 1. 戻す (store)

- [ ] 1.1 `internal/store/desk_return_tree.go` (新規): 木を集める・下に足したタスクとコメントをローカルに作る・置けないものを記録する
- [ ] 1.2 `internal/store/desk_return.go` の `DiscardRejectedSend` から呼ぶ。一緒に上げたサブタスクも `return_rejected` で戻し、記録する
- [ ] 1.3 中身の無くなった承認を片付ける (この処理で行が減り、封をしたものだけ。`approvals_note.go` の `approvalNoteTx`・`logApprovalTx` を使う)
- [ ] 1.4 `internal/readmodel/discard.go`・`text.go`: 新しい理由の文 2 つ、`NotKept` と `Withdrawn`。`internal/ui/format/format.go`・`text.go`: 見出し
- [ ] 1.5 テスト `internal/store/desk_return_tree_test.go`: design 2.3 の表の全行、2.2 の表の全行 (複製も)、AI が作った担当なし・ほかの人の担当、組み立て中の承認が残ること、承認待ち・承認済み、4 章 (途中の失敗・2 度目・同時の書き込み・届いていたかもしれない親)、`failed` で残る親の下が変わらないこと
- [ ] 1.6 テスト `internal/app`: 偽の Asana で push を最後まで流し、外へ移したサブタスクと複製が消えず、2 つにもならないこと

## 2. 知らせ (入り口) と文書

- [ ] 2.1 `internal/app/pushnow.go` (`Returned`)、`internal/tui/write.go` (`discardStatus`)・`text_write.go`、`internal/cli/report.go`・`text_task.go`
- [ ] 2.2 `internal/mcpserver/server.go`・`text_notes.go` の note
- [ ] 2.3 テスト: 入り口ごとの文 (人とカスタムタイプの名前が最後の表示に出ること)、`sent: false`、`&#27;` を含む本文の最後の表示 (`internal/ui/format`・`cli`・`mcpserver`・`tui`)
- [ ] 2.4 `docs/local.md` (`approval_rejected` の説明も)・`docs/sync.md`・`docs/cli.md` と `docs/en/` の同じ所
- [ ] 2.5 archive と目次 (`npm run spec:index`)

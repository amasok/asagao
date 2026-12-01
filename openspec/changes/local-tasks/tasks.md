# タスク

設計のレビューと、利用者の確認の後に実装する。どの段も `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。

## 1. store: 手元の表と守り
- [ ] 1.1 `internal/domain/gid` に `DeskPrefix`・`IsDesk`・`NewDesk` を足す
- [ ] 1.2 `schema.go` の末尾 (27 番) に `desk_*` の 6 つの表を足す
- [ ] 1.3 `desk*.go` に手元の読み書き (`TaskSummary`・`TaskDetail`・`ProjectView` を返す読み取り、活動の記録・`rev`)
- [ ] 1.4 `saveOp`・`savePayload` と push の前で `desk:` を断る (`ErrDeskInOutbox`)
- [ ] 1.5 テスト: 全件の同期・Events の 404・`ResetUpTo`・`ReplaceSections`・アカウントの切り替えで手元が残る
- [ ] 1.6 archtest: `desk_` の表を消す・書き換える SQL の置き場所、`internal/sync` から手元を呼ばない

## 2. app: 手元のユースケース
- [ ] 2.1 `Desk` (作る・変える・消す・動かす・親・コメント・プロジェクト・セクション)、使えない項目のエラー
- [ ] 2.2 既存の `Tasks`・`TaskOps`・`Comments`・`Projects`・`Sections` が `desk:` を `Desk` に回す。Asana と手元をまたぐ操作のエラー
- [ ] 2.3 `Query`: `where`、手元とキャッシュを合わせた一覧・検索・詳細、上げた後の gid の案内
- [ ] 2.4 消す前の `backups/desk-deleted.jsonl`、`local export`

## 3. app + store: 上げる・写す
- [ ] 3.1 上げる (1 つのトランザクションで `local:` のタスクとコメントを積み、`sent_to` を書く。Markdown を Asana の形に)
- [ ] 3.2 `replaceLocalTaskGID` で手元の `sent_to` を付け替え、中身を消す。送った記録を残す条件に `sent_to` を足す
- [ ] 3.3 `SettleDeskSends` (push の後・起動・読むとき。取り消し・捨てたら手元に戻す)
- [ ] 3.4 手元のプロジェクトを上げる (`sending_since` と照合)
- [ ] 3.5 写す・移す
- [ ] 3.6 テスト: オフラインで上げて取り消す、502 で照合、親だけ送れて子が断られる、古い版が送った後の付け替え

## 4. MCP
- [ ] 4.1 既存のツールに `local_only`・`where`・出力の `local_only` を足す
- [ ] 4.2 `send_to_asana`・`copy_to_local`・`delete_project`
- [ ] 4.3 instructions とツールの説明、`changed_by` に clientInfo の名前

## 5. CLI
- [ ] 5.1 `--local-only`・`--where`、既存のコマンドが `desk:` を受け付ける
- [ ] 5.2 `task send`・`task copy-local`・`project send`・`project rm`・`local export`、`--dry-run`
- [ ] 5.3 `agent-guide` と docs/agents.md

## 6. TUI
- [ ] 6.1 サイドバーの「⌂ 手元」の節、`⌂` と `local` の色、ペインの題名、行の「AI 2分前」
- [ ] 6.2 「最近の手元」、ヘッダーの `⌂ AI`、`rev` を 2 秒ごとに読む
- [ ] 6.3 `u` / `^` で上げる・写す・移す、確認の picker、使えない操作の案内、space `N` で手元に作る、初期化の確認の文言

## 7. 文書
- [ ] 7.1 docs/mcp.md・docs/cli.md・docs/tui.md・docs/sync.md (手元が消えない場合と消える場合、store.db を消す前の書き出し)

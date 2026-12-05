# タスク

設計のレビューと、利用者の確認の後に実装する。1 つの PR にする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。

## 1. outbox と送り方

- [ ] 1.1 domain/outbox: `SetCustomField` に `Append []string`・`Confirmed` (`omitempty`)。追記の決まり (区切り、すでにあるか、1 KiB・UTF-8・制御文字・双方向の書式文字、Asana の上限) を純粋な関数で
- [ ] 1.2 store: `SetCustomFieldsLocal(ctx, task, []FieldWrite, now)` — 全部の項目の `expect` と未送信の操作 (`pending`・`conflict`・`sending`) を 1 つのトランザクションで確かめてから、足す選択肢を積み、値を書く。畳み込み (design.md 3.3)。未送信の変更があるかの読み取り。理由付きで捨ててキャッシュを Asana の値にする関数 (`recordDiscard` を使う)
- [ ] 1.3 store (手元): `Desk.SetFields` の通り道にも `expect` の比べ方
- [ ] 1.4 sync: `pushCustomField` で design.md 3.2 の表 (確認済みで前が違えば捨てて記録、追記は足し直す、Partial で確認済みか追記なら待つ、済みならキャッシュを Asana の値に)。`batchCustomField` は追記・確認済みを 1 件ずつに回す。`PushResult`・`PushReport` に「確かめた前が変わったので捨てた」の種類
- [ ] 1.5 テスト (design.md 8 章の store・sync・畳み込み)

## 2. ユースケース

- [ ] 2.1 app: 変更の組み立て (`FieldChange`: 項目・op・前・後・unchanged・unsent・new_option)、確認札 (design.md 2.4)、`ErrFieldConfirm`。手元だけのタスクの手元の値にも
- [ ] 2.2 テスト (札の変わり方、unchanged、unsent)

## 3. 入り口

- [ ] 3.1 MCP `update_task`: `append_custom_fields`・`dry_run`・`confirm` (`*string`)、断る組み合わせ (design.md 2.1)、返事 (2.2・2.3、捨てた理由ごとの note と `sent`)。ツールの説明と instructions (札は人の承認の証ではないこと)
- [ ] 3.2 CLI `task field`: `--append`・`--confirm` (`Flags().Changed`)、`--dry-run` の前・後・札 (文字と `--json`)、捨てた理由と終了コード
- [ ] 3.3 TUI: 詳細の `+` で追記 (「今」と「後」の見本)、保存後の「前 → 後」、ヘルプとキーの一覧
- [ ] 3.4 テスト (design.md 8 章の MCP・CLI・TUI・攻撃)

## 4. 文書

- [ ] 4.1 docs/mcp.md・docs/cli.md・docs/tui.md・docs/agents.md

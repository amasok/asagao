# タスク

設計のレビューと、利用者の確認の後に実装する。1 つの PR にする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。

## 1. outbox と送り方

- [ ] 1.1 domain/outbox: `SetCustomField` に `Append`・`Confirmed` (`omitempty`)。追記の決まり (区切り、同じものがあるか、1 KiB・制御文字) を純粋な関数で
- [ ] 1.2 store: `SetCustomFieldLocal` に、前 (`expect`)・追記・確認済みを渡せる形を足し、トランザクションの中で前を比べる。畳み込み (design.md 3.3)。未送信の変更があるかを返す読み取り
- [ ] 1.3 sync: `pushCustomField` で design.md 3.2 の表 (確認済みで前が違えば捨てて記録、追記は足し直す、Partial で確認済みなら待つ)。`batchCustomField` は追記・確認済みを 1 件ずつに回す
- [ ] 1.4 テスト (design.md 8 章の store・sync・畳み込み)

## 2. ユースケース

- [ ] 2.1 app: 変更の組み立て (`FieldChange`: 項目・op・前・後・unchanged・unsent・new_option)、確認札 (design.md 2.4)、`ErrFieldConfirm`。手元だけのタスクの手元の値にも
- [ ] 2.2 テスト (札の変わり方、unchanged、unsent)

## 3. 入り口

- [ ] 3.1 MCP `update_task`: `append_custom_fields`・`dry_run`・`confirm`、断る組み合わせ (design.md 2.1)、返事 (2.2・2.3)。ツールの説明と instructions
- [ ] 3.2 CLI `task field`: `--append`・`--confirm`、`--dry-run` の前・後・札 (文字と `--json`)
- [ ] 3.3 TUI: 詳細の `+` で追記、保存後の「前 → 後」、ヘルプとキーの一覧
- [ ] 3.4 テスト (design.md 8 章の MCP・CLI・TUI・攻撃)

## 4. 文書

- [ ] 4.1 docs/mcp.md・docs/cli.md・docs/tui.md・docs/agents.md

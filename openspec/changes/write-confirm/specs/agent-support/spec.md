## ADDED Requirements

### Requirement: 確認札が必須なことをエージェントに知らせる
確認札が必須のとき (design-require-confirm.md)、MCP の instructions は、項目とコメントの書き込みには札が要り、いつも `dry_run` から始めて結果を利用者に見せることを 1 段落で書き、`update_task`・`add_comment`・`update_comment`・`delete_comment` の説明にも書く (MUST)。必須でないときは書かない。`agent-guide` は、設定 `[write] require_confirm` が有効なら CLI でも `--dry-run` から始めることを書く。どちらも、札は承認の証ではないことを今の文のまま書く。
根拠: 実装で書く (design-require-confirm.md 4.4)

#### Scenario: 必須のサーバーの instructions
- **WHEN** `asagao mcp --require-confirm` を起動して instructions を読む
- **THEN** 札が要ることと `dry_run` から始めることを書いた段落がある

#### Scenario: 必須でないサーバー
- **WHEN** 設定も引数もなしで `asagao mcp` を起動する
- **THEN** instructions にその段落はない

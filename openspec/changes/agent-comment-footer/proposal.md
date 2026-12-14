# エージェントが書く Asana のコメントの末尾に、設定で決めた 1 行を付ける (Issue #248)

振る舞いを足す変更。スキーマの移行はない (outbox に積む本文が、付けた後の本文になるだけ)。

## なぜ

- エージェントは利用者のアカウントで Asana にコメントを書く。読む人に「人が書いたものではない」と分かるよう、末尾に決まった印を付ける運用をしている。
- 今、印が付くのは手元の会話の発言をエージェントだけで送るとき (`send_comment_to_asana`・`local send --yes`) の固定の 1 行 (`— sent by mcp:… from asagao`) だけ。`add_comment`・`update_comment` (CLI の `comment add`・`comment edit`) には付かず、文言も選べない。エージェントが入れ忘れると、そのまま送られる。

## 何を変えるか

- **設定**: `[write] agent_comment_footer = "<1 行>"` を足す。既定は空 (付けない)。1 行・200 文字まで。改行・制御文字・向きを変える文字・見えない文字を含む値は、設定の読み込みで断る (起動しない)。CLI と MCP は書き込みのたびに読み直す (`require_confirm` と同じ)。
- **付ける先**: 書き手がエージェント (`mcp:<名前>`・`cli:agent`、`desk.IsAI`) のときの、Asana のコメントの追加と書き直し (MCP の `add_comment`・`update_comment`、CLI の `comment add`・`comment edit`)。手元の会話の発言をエージェントだけで送るときは、今の固定の 1 行の代わりにこの 1 行を付ける (空なら今の 1 行のまま)。
- **付けない先**: TUI、書き手が `cli` の CLI (人が端末で打ったもの。`local send --yes` の `— sent by cli from asagao` も今のまま)、手元だけ (`desk:`) のコメント、削除。
- **付け方**: Markdown を Asana の書式に変えたあと、本文の末尾に空行 1 つを挟んで、ただの文字として足す (リンク・強調・メンションにならない)。Asana に送る文字 (`text`) の最後の行が既にこの 1 行なら、もう一度は付けない。
- **見せ方と札**: `dry_run` (CLI の `--dry-run`) の本文は付けた後の全文。確認札も付けた後の全文から作るので、`dry_run` のあとに設定を変えると札が合わずに断る。送る本文と `dry_run` の本文は同じになる。
- **文書と説明**: docs/setup.md・docs/agents.md・docs/local.md・docs/mcp.md・docs/cli.md (英語版も)、MCP の `add_comment`・`update_comment`・`send_comment_to_asana` の説明、`agent-guide`、`local send` の help。

詳しくは design.md。

## 変えないこと

- 印は「人が書いたものではない」の目安で、守りではない。エージェントは環境変数を外して `cli` として書ける (`desk.CLIActor` の説明のとおり)。docs にもそう書く。
- 確認札の必須 (`[write] require_confirm`)・許可 (`[write]` の allow)・書き込みの記録 (#190) の決まりは変えない。

## やらないこと

- 手元のタスクを Asana に上げるときに一緒に上げるコメント (`send_to_asana` の `include_comments`・`--with-comments`)、`git scan` が書くコメント、GitHub に送る下書き・Issue (GitHub は今の署名のまま)。design.md 6 章。
- 承認待ち (#246) の中身。#246 が入るときは、指紋 (札) を「付けた後の全文」で作ることだけを、この変更が決める (design.md 4 章)。

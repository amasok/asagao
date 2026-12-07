# 書く前の確認札をコメントに広げ、必須にでき、追記の区切りを選べるようにする (Issue #191・#189・#187)

振る舞いを足す変更。スキーマの移行はない (outbox の `set_custom_field` の payload に項目を 1 つ足すだけ)。

## なぜ

- **#191**: コメントは相手に通知が飛ぶので、送る前に人が文面を確かめたい。今 `dry_run`・`confirm` があるのは `send_comment_to_asana` (手元の会話から送る形) と `update_task` の項目の変更だけで、`add_comment`・`update_comment`・`delete_comment` は直接書けてしまう。
- **#189**: `update_task` の確認札は任意なので、エージェントは利用者に見せずに書ける。利用者が見て確かめた操作だけを書かせたい人が、札を必ず要るようにできない。
- **#187**: PR の URL を 1 行 1 件で並べるテキストの項目がある。今の追記は半角空白で区切るので、その形にならない。

## 何を変えるか

- **コメントの前の確認 (#191)**: MCP の `add_comment`・`update_comment`・`delete_comment` に `dry_run` と `confirm` を足す。`dry_run` は何も書かずに、対象のタスク名、送る本文 (Asana の書式に変えたあとの `html_text` と、その中のリンクの一覧)、書き直し・削除なら今の本文、確認札を返す。同じ引数と札で呼ぶと、そのときのままなら書く。CLI の `comment add`・`comment edit`・`comment delete` にも、`--dry-run` で同じものを出し、`--confirm <札>` で書く形を足す。札は今の項目の札と同じ作り (ハッシュ、期限なし、ストアに持たない) にする。
- **札を必ず要るようにする (#189)**: 設定 `[write] require_confirm = true` (CLI と MCP の両方に効く) と、`asagao mcp --require-confirm` (その MCP サーバーだけ) を足す。有効なとき、Asana のタスクの `custom_fields`・`append_custom_fields` の変更と、Asana のコメントの追加・書き直し・削除で、札のない呼び出しと札の違う呼び出しを、`dry_run` から始めるよう断る。
- **追記の区切り (#187)**: MCP の `update_task` に `append_separator` (`space`・`newline`、既定は今のまま `space`)、CLI の `task field --append` に `--separator`、TUI の追記の入力欄に区切りの切り替えを足す。すでにあるかの判断は、区切りの選び方によらず、空白と改行の両方を境目として見る。
- **文書**: docs/mcp.md・docs/cli.md・docs/tui.md・docs/agents.md・docs/setup.md (英語版も)、MCP の instructions とツールの説明、`agent-guide`。

詳しくは design.md (必須の部分は design-require-confirm.md)。design.md の 9 章に、利用者に決めてもらう点がある。

## 変えないこと

- 確認札は「人が確かめた・承認した」証ではない。札はハッシュで、エージェントは利用者に見せずに `dry_run` してから書ける。今の説明 (承認は呼び出し側の仕事) をそのまま使い、必須にしても同じことを書く。
- TUI は人の入り口なので、札は使わない。コメントの書き込み・項目の変更は今のまま (必須の設定も TUI には効かない)。
- 札なしの書き込みは、必須にしていなければ今のまま書ける。

## やらないこと

- 許可リスト (#188) と、書き込みの記録 (#190)。この変更は札の確かめ方だけを足し、どちらともぶつからない。
- 必須の対象を、ほかの書き込み (名前・説明・完了・`send_to_asana` の `include_comments`・`git scan` が書くコメント・GitHub の Item の項目) に広げること (design-require-confirm.md 4.5)。
- Claude Code のフック (`hook allow-local-only`) が `dry_run` の呼び出しを許すこと (9 章の 4)。

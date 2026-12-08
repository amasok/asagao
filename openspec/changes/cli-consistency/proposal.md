# 削除のコマンドの名前・確認のフラグ・--json のエラー・MCP の削除の dry_run をそろえる (Issue #216)

使い勝手をそろえる変更。データ・スキーマ・outbox は変わらない。

## なぜ

- 削除の動詞がそろっていない。`tag rm`・`section rm`・`project rm`・`searches rm` には別名の `delete` があるが、`task rm`・`project brief rm` には無い。`comment delete`・`time delete` は `rm` では動かない。
- 確認のフラグは 10 か所が `--yes` で、`reset` だけが `--force`。`-y` が付くのも 3 か所だけ。
- `--json` を付けても、エラーは標準エラーに素のテキスト (`error: ...`) で出る。AI やスクリプトが、成功の JSON と同じように読めない。
- MCP の `delete_task`・`delete_local_project` には `dry_run` があるが、`delete_tag`・`delete_section`・`delete_time_entry`・`delete_attachment` には無い。CLI の `tag rm` などには `--dry-run` がある。

## 何を変えるか

- **別名 (CLI)**: 削除のコマンドが `rm` と `delete` の両方で動くようにする。今の名前は残し、足すのは別名だけ (design.md 2 章の表)。
- **確認のフラグ (CLI)**: `--yes` のあるコマンドすべてに `-y` を付ける。`reset` に `--yes` (`-y`) を足し、`--force` は同じ意味の別名として残す (design.md 3 章)。
- **--json のエラー (CLI)**: `--json` のとき、エラーを `{"error": "...", "hint": "..."}` の 1 行の JSON で、標準エラーの最後の行に出す。出す先・終了コード・成功の出力との関係は design.md 4 章。
- **MCP の dry_run**: `delete_tag`・`delete_section`・`delete_time_entry`・`delete_attachment` に `dry_run` を足す。何も消さずに、消す対象 (タグなら外れるタスクの数) を返す。形は `delete_task` に合わせる (design.md 5 章)。
- **文書**: docs/cli.md・docs/mcp.md・docs/agents.md (英語版も)、`agent-guide`、ツールの説明。

## 変えないこと

- 今のコマンドの名前・フラグ・出力は、そのまま動く (`--force` も `error: ...` のテキストも)。例外は `reset` のエラーの文で、案内するフラグが `--force` から `--yes` に変わる。
- `--json` の成功時の出力。
- TUI。削除は今も「やめる」を先頭にした確認で、消す対象を見せている (design.md 6 章)。
- `[write] require_confirm` の対象 (項目とコメント)。削除の `dry_run` は札を返さない (design.md 5.3)。

## やらないこと

- 確認なしで消せるコマンド (`project brief rm`・`searches rm`) に `--yes` を要るようにすること。
- エラーの種類ごとの終了コードや、エラーの `code` の欄。
- フック `hook allow-local-only` が新しい `dry_run` を許すこと。
- TUI に添付の削除を足すこと。

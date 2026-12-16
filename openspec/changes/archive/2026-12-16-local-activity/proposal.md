# ローカルの動きを、ツールの外から読む (Issue #267)

振る舞いを足す変更。スキーマの移行は無い (`desk_meta` に鍵を 1 つ足すだけ。表と列は今のまま)。

## なぜ

- ほかのツールやエージェントが「人がローカルの会話に書いた」ことに気づく道が無い。今は、タスクごとに `get_local_thread` (CLI では `local thread <gid> --json`) を読むしかなく、見張る側は、どのタスクに書かれたかを知らないので、全部のタスクを読み直すことになる。
- TUI の「⌂ ローカルの動き」は、ローカルへの変更を 1 行ずつ `desk_activity` に持っている。これを外から読めれば、見張る側は動きのあったタスクだけを読めばよい。

## 何を変えるか

- **CLI** `asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]` (design.md 3 章): 「⌂ ローカルの動き」と同じ行を、新しい順に返す。1 行は、通し番号 (`seq`)・時刻・書き手・操作 (`op`)・対象 (タスク・セクション・プロジェクトの gid) だけ。
- **MCP** `list_local_activity` (引数 `after`・`since`・`limit`) (design.md 4 章): CLI の `--json` と同じ形。読むだけの道具として、`--read-only` でも出し、`asagao hook allow-local-only` でもいつも許す。
- **続きの読み方** (design.md 2 章): 返す `next_after` を次の呼び出しの `after` に渡すと、取りこぼしも重なりも無い。時刻ではなく `desk_activity.id` (書き込みの順に増える番号) で区切る。残す 500 行より多く変わって、読んでいない行が消えていたら `gap: true` で知らせる。
- **文書** (design.md 6 章): `docs/cli.md`・`docs/mcp.md`・`docs/local.md`・`docs/agents.md` と英語版。

## 変えないこと

- `desk_activity` の表と、残す行の数 (500 行。エージェントが 1 時間以内に送った行は数えるために残す)。
- TUI の「⌂ ローカルの動き」の見た目と読み方。
- 本文 (`text_md`)・タスクやプロジェクトの名前は返さない。読むときは `local thread`・`task show` (MCP は `get_local_thread`・`get_task`) で読む。

## やらないこと

- 動きが来るまで待つ (長いポーリング・通知)。見張る側が間を空けて呼ぶ。
- 書き手や操作で絞る引数。返す行の `by`・`op` で見張る側が選ぶ。
- 会話の発言の gid を行に持たせること (今の行には無い。決めること 4)。
- 動きの行の名前を返すこと。

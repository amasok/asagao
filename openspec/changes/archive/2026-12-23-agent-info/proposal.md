# エージェントと外の道具に渡す情報を足す (Issue #337・#338・#339)

振る舞いを足す変更。3 つとも依頼者と形を決めてある。マイグレーションは無い。

## なぜ

- **#337**: 「PR 欄に URL を足す」と「作業ステータスを変える」を 1 つの承認で頼めない。まとめ (`write_batch`・`batch run`) の `update_task` は置き換え (`custom_fields`) しか受けず、単独の追記には理由 (`reason`) を付けられない。
- **#338**: 承認の一覧だけでは、どのタスクの何を変えるのかが分からず、1 件ずつ `approval show` を呼ぶ必要がある。要約 (`summary`) は、カスタムフィールドの変更に欄の名前が無く、タスク名が長いと何を変えるかが切れる。
- **#339**: 同期で飛ばしたプロジェクトは、その `sync` の出力にしか出ない。後から読む道具は、`last_sync` が新しいのを見て、飛ばされたプロジェクトの古い行も新しいと誤る。

## 何を変えるか

- **まとめの中の追記**: `update_task` の `args` に `append_custom_fields` と `append_separator`。決まりは単独の `update_task` と同じ。同じまとめで作るタスク (`$ref`) への追記は断る (design.md 2 章)。
- **承認の一覧**: `approval list --json` と `list_approvals` の各件に `target_gids`・`changes`・`changes_omitted`。追記には足す文字列 `append` も入れる (3 章)。
- **要約**: 欄の名前を先、タスク名を後に (4 章)。
- **同期の新しさ**: `project list --json`・`list_projects` に `tasks_synced_at` (design-sync.md 5 章)、`sync status --json`・`sync_status` に最後の同期で飛ばした `skipped` (6 章)。
- **文書**: `docs/mcp.md`・`cli.md`・`agents.md`・`sync.md` と `docs/en/`、CLI のヘルプ、MCP の道具の説明。

## 変えないこと

- 承認の指紋・署名・送る中身・承認できるかどうかの判断。`approval show`・`get_approval` の形。
- 単独の追記の決まりと、追記を送るときのふるまい (送るときに Asana にある値の後ろへ足す)。
- `last_sync` の意味と進め方、飛ばす・止めるの判断、`sync` の結果の形。
- `--allow-write` の書き方。`batch run` に `--allow-write` は無い (今と同じ)。
- MCP の説明の大きさの上限 (全体 47,000 文字、`write_batch` 3,000 文字)。

## やらないこと

- 前に積んだ承認の要約を作り直すこと。
- `changes` の中の gid (担当者など) を名前にすること。`approval show` の `names` にある。
- 要約や `changes` を承認の判断に使えるようにすること。判断は今までどおり `approval show` と TUI・web の画面の全文でする。
- まとめの `dry_run` で前と後の値を返すこと (今と同じく、変える項目の名前だけ)。
- TUI と web の画面に `tasks_synced_at`・`skipped` を出すこと。

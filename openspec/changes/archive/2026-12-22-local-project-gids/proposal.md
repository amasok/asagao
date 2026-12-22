# 並べたタスクの変更の行に、並べた先のローカルのプロジェクトを載せる (Issue #319)

振る舞いを足す変更。`asana_changes` と `desk_activity` に列を 1 つずつ足す移行 (46) を 1 つ含む。

## なぜ

- ローカルのプロジェクトを「窓口」にして、ほかのチームの Asana のボードにある依頼を参照で並べて追っている。見回りは `watch --jsonl` の行の `project_gids` で、どの窓口のエージェントを起こすかを決める。
- 並べたタスクの変更の行には、Asana のプロジェクトの gid しか入らない。どの窓口に並べたものかが分からず、振り分けられない。
- そもそも Asana の変更の記録は担当が自分のタスクだけなので、担当がほかの人の依頼は、並べても行が出ない。

## 何を変えるか

- **項目**: Asana の変更の行と手元の動きの行に `local_project_gids` (並べた先のローカルのプロジェクトの gid。無ければ省く) を足す。行を記録した時点のものを保存する (design.md 3・4・6 章)。
- **記録する範囲**: 担当が自分でない Asana のタスクも、並べてあれば (親が並べてあるサブタスクも) `task_changed`・`task_removed` を記録する (design.md 5 章)。
- **絞り込み**: `--project` と MCP の `projects` を `local_project_gids` にも当てる。MCP の `list_task_changes` が `desk:` の gid を受けるようにする (design.md 7 章)。
- **文書**: `docs/sync.md`・`local.md`・`mcp.md`・`cli.md`・`agents.md` と `docs/en/`、CLI のヘルプ、MCP の 2 つの道具の説明。

## 変えないこと

- `project_gids` の意味と中身。`link_task`・`unlink_task`・`move_link` の行の形。
- `task_added` は今までどおり、担当が自分のタスクだけ。
- 記録する行の数の上限 (Asana 1000 行、手元 500 行)、番号、`gap` の決まり、アカウントが変わったら Asana の記録を空にすること。
- 同期で取る範囲と、Asana に送るもの。`local_project_gids` は Asana に送らない。
- MCP の説明の大きさの上限 (47,000 文字)。
- 文字の行 (`--jsonl`・`--json` なし) と TUI の画面。

## やらないこと

- 前からある行に、あとから付けること。
- 同期するプロジェクトに入らない参照先 (51 個目からのプロジェクトなど) を、別の道で見張ること (design.md 5.3)。
- 並べたタスクへのコメントを、定期の取り直し (1 時間ごと) より早く知ること (design.md 5.3)。

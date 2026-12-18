# ローカルのタスクに担当 (自分 / エージェント) と前提を持たせ、「AI が待っている自分のタスク」を見られるようにする (Issue #296)

振る舞いを足す変更。スキーマの移行が 1 つある (`desk_tasks` に担当の 3 列、前提の表 `desk_task_deps`)。番号は #294 (approval-edit-batch) の 41 のあとの 42 を仮に使い、取り込むときにリーダーが確かめ直す。

## なぜ

- 依頼を受けたらまずローカル (`desk:`) にタスクを作って進め、Asana に上げるのは人に見せるときだけ、という使い方が増えた。
- 今のローカルのタスクは担当も依存も持てない (docs/local.md、`update_task` の `assignee: "me"` は何もしない)。手がかりは `changed_by` と TUI の「AI·2分」だけで、これは「誰が最後に触ったか」であって「誰が持っているか」ではない。
- そのため、ローカルのタスクが増えると「自分がやること」「エージェントが持っていること」「エージェントが自分のどのタスクを待っているか」が分からない。

## 何を変えるか

- **担当** (design.md 2 章): ローカルのタスクに `me` (自分) か `agent` (エージェント) か未設定。作った書き手から初期値を決める (MCP と `cli:agent` は `agent`、TUI と人の CLI は `me`)。誰がいつ担当を決めたか (`assignee_by`・`assignee_at`) も持つ。
- **前提** (design.md 3 章): ローカルのタスクどうしに「このタスクはあのタスクが終わるまで進めない」を付ける。Asana の依存と同じ向きと名前 (`add_dependencies`・`dependencies`・`dependents`・`open_dependencies`)。輪 (循環) と 30 件の上限を断る。
- **人のタスクを守る** (design.md 4 章): エージェント (MCP・`cli:agent`) は `me` のタスクを完了・削除できず、担当も変えられず、`me` のタスクへの未完了の前提も外せない。エージェントが自分の確認待ちを黙って片付けて、人が見ないまま進むのを防ぐ。
- **絞る・読む** (design.md 5 章): `list_tasks`・`search_tasks`・`task list`・`search` の `assignee` に `agent`・`none` を足し、`me` がローカルの `me` にも当たるようにする。`blocked` (前提が終わっていない)・`blocking` (未完了のタスクに待たれている)・`blocking_agent` (エージェントのタスクに待たれている) で絞る。行と `get_task` に担当・前提を出す。
- **上げる** (design.md 6 章): 担当は Asana に上げない。前提は、両側が同じ `send_to_asana` で上がるときだけ Asana の依存にし、そうでなければローカルに残す。`dry_run` にどちらも出す。
- **TUI** (design.md 7 章): 一覧の右に担当 (`@自分`・`@AI`)、前提待ちの `待ち 1`、AI に待たれている `⧗AI 2`。サイドバーに「⌂ AI が待っている N」。`@` でローカルの担当を選ぶ。詳細に担当・前提の節と、前提の付け外し。`f` に担当と前提の絞り込み。
- **文書と案内** (design.md 8 章): `docs/local.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/agents.md` と英語版、`asagao agent-guide` と MCP の instructions。

## 変えないこと

- Asana のタスクの担当・依存の扱い。
- ローカルのタスクと Asana のタスクのあいだの依存を断ること (write-flow「書き込みは gid でローカルと Asana に分ける」)。
- 既存のローカルのタスクの担当: 未設定のまま (推測しない)。
- web (`asagao web`): 今は承認の画面だけで、タスクの一覧が無い。この変更では何も足さない (design.md 7.6)。

## やらないこと

- エージェントの名前 (`agent:claude-code`) を担当に持つこと。誰が担当を決めたかは `assignee_by` で分かる (design.md 2.1)。
- 担当を Asana の担当者として上げること (design.md 6.1)。
- #294 の承認のまとめとの結び付け。つなぐのは表示だけにする方針で、両方が入ってから別の Issue にする (design.md 9 章)。
- ビュー (#242) に担当 `agent`・`none` と前提の条件を保存すること、`group_by assignee` にローカルの担当を入れること。

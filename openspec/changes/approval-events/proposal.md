# 承認の結果を出来事に載せ、出来事をプロジェクトで絞る (Issue #292)

振る舞いを足す変更。`desk_activity` に列を足す移行を 1 つ含む。

## なぜ

- `--require-approval` で積んだ書き込み (`send_to_asana` の昇格など) を人が TUI・web で承認したら、エージェントがそのタスクの作業を始める、という流れを作りたい。今は承認の結果 (送った・捨てた・失敗) が `watch --jsonl` にも `local activity` にも出ない (design.md 2.1)。外のプロセスは `approval list --all --json` を数分おきに読んで差を取っている。
- `send_to_asana` で `desk:` のタスクが Asana のタスクになったときの「送った」の行 (`op: "sent"`) には、前の `desk:` の gid しか無く、移った先の Asana の gid が無い。
- 出来事をプロジェクトごとに振り分けるのに、外のプロセスがタスクを 1 件ずつ引き直している。ローカルの行の `project_gid` は 1 つだけで、Asana のタスクに付けたローカルのサブタスク・Asana のタスクの会話の行では空。Asana の変更の記録は、サブタスクと `write_dropped` で `project_gids` が空。
- `watch`・`local activity`・`task changes` に、プロジェクトで絞る口が無い。

## 何を変えるか

- **承認の結果の行** (design.md 3 章): 承認が `done`・`discarded`・`failed`・`held` に変わったとき、同じトランザクションで `desk_activity` に 1 行足す (`approval_sent`・`approval_discarded`・`approval_failed`・`approval_held`)。`local activity --after N --json` と `watch --jsonl` (`source: "local"`) の両方で、続きから読める。中身は時刻・種類・承認の id・承認の種類 (`kind`)・対象のタスクの gid・プロジェクトの gid・`by` だけ。
- **前と後の gid** (design.md 4 章): `send_to_asana` の承認の行と、ローカルの `sent` の行に、前の `desk:` の gid (`task_gid`) と移った先の gid (`sent_to`) を載せる。
- **プロジェクトの gid** (design.md 5 章): ローカルの動きのどの行にも `project_gids` (ローカルのプロジェクトと Asana のプロジェクト) を足す。Asana のタスクの下のローカルのサブタスク・Asana のタスクの会話の行は、その Asana のタスク (サブタスクなら親をたどる) のプロジェクトを載せる。Asana の変更の記録では、サブタスクは親をたどったプロジェクトを、`write_dropped` は対象のタスクのプロジェクトを載せる。
- **`--project`** (design.md 6 章): `watch`・`local activity`・`task changes` に `--project <名前か gid>` (繰り返せる)、MCP の `list_local_activity`・`list_task_changes` に `projects` を足す。どれかのプロジェクトが `project_gids` にある行と、`gap` の行だけを出す。
- **文書**: `docs/local.md`・`docs/cli.md`・`docs/agents.md`・`docs/mcp.md`・`docs/sync.md` (Asana の変更の記録) と英語版。

## 変えないこと

- 今の行の項目 (`project_gid` を含む) と `op` の名前。足すだけにする。
- 承認の流れ (積む・承認する・送る・捨てる) と、承認の表 (`approvals`) の中身。
- 本文・名前・コメントの文・失敗の理由の文を出さないこと。
- `desk_activity` に残す行の数 (500)。

## やらないこと

- 承認した時点 (送る前、`sending`) の行 (決めること 1)。
- TUI の「⌂ ローカルの動き」をプロジェクトで絞ること。
- エージェントとの会話 (`agent_chats`) を、送った先の gid に付け替えること (design.md 7 章。別の Issue にする)。
- `--project` に渡したローカルのプロジェクトが、見張っている間に Asana に上がって gid が変わったときに、新しい gid を追うこと (起動し直す)。

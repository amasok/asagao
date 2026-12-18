# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替え、1 つの PR に入る大きさにする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。エージェントからの入力 (担当の値・前提の gid・書き残し) を扱うので、どの段もレビューにセキュリティの観点 (書き手の詐称・大きさ・制御文字・輪) を入れる。#294 (approval-edit-batch) と同じファイルは `schema.go` の末尾と `readmodel/desk.go` (別の型) だけにする。`store/desk.go`・`app/desk_activity.go` には触らない。

## 1. 担当 (移行・決まり・store・app・CLI・MCP。design.md 2・4・5.1・5.3・6.1 章)

- [ ] 1.1 `internal/store/schema.go`: 移行 42 (`desk_tasks.assignee`・`assignee_by`・`assignee_at` と `desk_task_deps` の表・索引。前提の表も同じ移行で作る)。#294 の 41 のあと。取り込むときにリーダーが確かめ直す
- [ ] 1.2 `internal/domain/desk/desk.go`: `AssigneeMe`・`AssigneeAgent`・`ParseAssignee`・`DefaultAssignee`・`ErrAssignee`、`NewTask.Assignee`・`TaskChanges.Assignee` (`Empty` も)、`TaskFields` に `assignee`。`CheckAgentWrite(by, cur, change)` (design.md 4 章の表: 担当の変更・完了・削除。前提は段 2)、`MaxAgentAssignedMe = 200`
- [ ] 1.3 `internal/readmodel/desk.go`: `DeskTaskRow.Assignee`・`AssigneeBy`・`AssigneeAt` (書き残しに入る。古い書き残しは `""`)。`internal/readmodel/tasks.go`: `TaskSummary.LocalAssignee`・`LocalAssigneeBy`・`LocalAssigneeAt` (omitempty)
- [ ] 1.4 `internal/store/desk_rows.go`・`desk_tasks.go` (`createTask` で初期値と `assignee_by`、`DeskUpdateTask` で担当と `CheckAgentWrite`・200 件の数え、完了の道でも `CheckAgentWrite`、`deskTaskSummary`、`DeskTasks` の担当の絞り込み `me`・`agent`・`none`)、`desk_delete.go` (`DeskDeleteTask` で `me` のタスクを含む消し方を AI に断る)、`desk_restore.go` (担当の列を戻す)、`desk_copy.go` (`cachedTree` で操作した書き手から初期値)
- [ ] 1.5 `internal/app/desk_route.go`: `createOnDesk`・`createHereOnDesk`・`createHereLocal` で `assignee` を `ParseAssignee` で受ける (人は断る)、`resolveDeskUpdate`・`updateOnDesk` で担当を渡す。`note` の「担当を自分にしました」。`app/text_desk.go` の `tHereLocalAssignee` と使える項目の並び
- [ ] 1.6 `internal/app/desk_query.go`: `TaskList`・`listNoted` で 5.1 の表 (`agent`・`none` はローカルだけ、`where` 無しならローカルだけを読む、`asana`・`github` と一緒なら断る、`assignees` の混ぜ方)。`internal/readmodel` の `TaskFilter` に担当の値を持たせる場所は scout で確かめる
- [ ] 1.7 `internal/mcpserver/io.go`: `TaskFilterInput.Assignee`・`Assignees`、`CreateTaskInput.Assignee`・`LocalOnly`、`UpdateTaskInput.Assignee` の説明。出力の `local_assignee*`
- [ ] 1.8 `internal/cli/task.go`: `--assignee` の説明に `agent`・`none`。`internal/cli/write.go`: `task create --assignee` の説明、`task assign` でローカルの `me|agent|none`。テキストの一覧の `@自分`・`@AI` (`internal/ui/format`)
- [ ] 1.9 テスト: design.md 10 章の 1〜4・7 (担当の分)・11 (担当の分)

## 2. 前提 (store・app・CLI・MCP・上げる。design.md 3・4・5.2・5.3・6.2・6.3 章)

- [ ] 2.1 `internal/store/desk_deps.go` (新): `DeskSetDependencies(ctx, by, gid, add, remove, addDependents, removeDependents)` (1 つのトランザクション、gid の形、上げていないローカルだけ、自分自身、30 件 (`MaxDependencies`)、輪の再帰 CTE と 10,000 の打ち切り、`CheckAgentWrite` の前提の行、活動は今の `update_task` の行)。`deskDepCounts` (`open_dependencies`・`open_dependents`・`waiting_agents` を 1 回の読み出しで。上げた前提はキャッシュの完了)。`DeskDependencies(ctx, gid)` (`DependencyView` の前提と待つ側)
- [ ] 2.2 `internal/store/desk_tasks.go`: `DeskTasks` に `blocked`・`blocking`・`blocking_agent` の絞り込みと数の項目。`internal/store/desk_delete.go`・`desk_backup.go`・`desk_restore.go`: 消すときに辺を書き残しの `deps` に、戻すときに相手があれば戻す (60 件・形の確かめ)、戻せない数を `note` に
- [ ] 2.3 `internal/domain/desk/desk.go`: `CheckAgentWrite` に前提を外す行 (未完了の `me` のタスクを外すのを断る)
- [ ] 2.4 `internal/app`: `Tasks.Update` で `desk:` の依存の引数を `Desk.SetDependencies` に回す (`relations.go` の `SetDependency` の断りは Asana と `local:` のまま)。`desk_query.go` の `listNoted` で `blocked` (Asana の行は `open_dependencies`)・`blocking`・`blocking_agent` と断りの組み合わせ (5.2)。`get_task` のローカルの `dependencies`・`dependents`
- [ ] 2.5 `internal/store/desk_send.go`: `DeskSendTask` で組の中の辺に `add_dependency` を積む (payload の前提は `local:`)。送る側が payload の `local:` を引き直すか確かめ、無ければ `internal/sync` の依存の op で `RealGID` を通す。作成が断られて戻るときに依存の行も捨てる (`desk_return.go`)。`internal/app/desk_send.go`: `DeskSendPreview` に `Assignee`・`DependenciesSent`・`DependenciesKept` (omitempty)、`internal/cli/desk.go` の `printSendPreview`、`internal/mcpserver/desk.go` の dry_run
- [ ] 2.6 `internal/mcpserver/io.go`: `ListTasksInput`・`SearchInput` に `blocked`・`blocking`・`blocking_agent`、`UpdateTaskInput` の依存の説明 (ローカルどうしも)。`internal/cli/task.go`: `--blocked`・`--blocking`・`--blocking-agent`、`write.go` の `task depend` の説明。テキストの一覧の `[待ち1]`・`[AI待ち2]`
- [ ] 2.7 `internal/cli/agentguide.go` と MCP の instructions: 人に確認を頼む流れ (design.md 8 章)
- [ ] 2.8 テスト: design.md 10 章の 4 (前提の分)・5〜9・11 (前提の分)

## 3. TUI と文書 (design.md 7・8 章)

- [ ] 3.1 `internal/tui/desk.go` (`deskWho` の近く): 一覧の右の `@自分`・`@AI`・`@自分←AI`・`⧗AI N` と狭い幅の削り方。`internal/ui/format` の `TaskBadgeParts` はローカルの行の `OpenDependencies` で `待ち N` を出す。`internal/tui/boardcard.go`: カードの札
- [ ] 3.2 サイドバー「⌂ AI が待っている N」: `scopeDeskAwaiting` (`internal/tui/data.go`・`awaiting.go`) と同じ作りで `scopeDeskWaitingAgents` と `waitingAgentRows`、サイドバーの行と数 (場所は scout で確かめる)
- [ ] 3.3 `@` (`keymap.go` の `openAssigneePicker`): ローカルだけの印なら自分 / AI / 未設定の一覧、混ざれば今のまま Asana だけと飛ばした件数の文。`cardfields.go`・`edit.go` の今の断りを外す
- [ ] 3.4 詳細の担当と前提の節 (`deps.go` の `dependencyLine`・`openDependencyTargets` にローカルの候補、`setDependency` をローカルに回す)
- [ ] 3.5 `f` の「担当 (ローカル)」「前提」の組と見出しの札 (「表示するタスク」の組の作りに合わせる)
- [ ] 3.6 上げる確認の説明の行 (担当を上げない・前提を依存にする数・残す前提)
- [ ] 3.7 文書: `docs/local.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/agents.md` と `docs/en/` の同じファイル
- [ ] 3.8 テスト: design.md 10 章の 10
- [ ] 3.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive desk-assignee -y`)、触った領域 (local-tasks・task-filter・agent-support) の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

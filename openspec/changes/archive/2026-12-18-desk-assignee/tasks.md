# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替え、1 つの PR に入る大きさにする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。エージェントからの入力 (担当の値・前提の gid・書き残し) を扱うので、どの段もレビューにセキュリティの観点 (書き手の詐称・大きさ・制御文字・輪) を入れる。#294 (approval-edit-batch) との重なりは design.md 9 章のとおり: 段 1・2 は `schema.go` の末尾と `readmodel/desk.go` (別の型) だけで、段 3 は approval-edit-batch を main に取り込んでから始める。`store/desk.go`・`app/desk_activity.go`・`store/dependencies.go`・`tui/deps.go` の `openDependencyTargets` には触らない。

## 1. 担当と守るタスク (移行・決まり・store・app・CLI・MCP。design.md 2・4・5.1・5.3・5.4 章)

- [x] 1.1 `internal/store/schema.go`: 移行 42 (`desk_tasks.assignee`・`assignee_by`・`assignee_at` と `desk_task_deps` の表・索引。前提の表も同じ移行で作る)。#294 の 41 のあと。取り込むときにリーダーが確かめ直す
- [x] 1.2 `internal/domain/desk/desk.go`: `AssigneeMe`・`AssigneeAgent`・`ParseAssignee`・`DefaultAssignee`・`ErrAssignee`、`NewTask.Assignee`・`TaskChanges.Assignee` (`Empty` も)、`TaskFields` に `assignee`・`dependencies`。`Protected(task, openDependents)` (4.1 で決まった範囲) と `CheckAgentWrite(by, cur, change)` (4.2 の担当の変更・完了・削除・上げる。前提の外しは段 2)、断りの文 (利用者に頼む・`--blocking-agent`)、`MaxAgentAssignedMe = 200`
- [x] 1.3 `internal/readmodel/desk.go`: `DeskTaskRow.Assignee`・`AssigneeBy`・`AssigneeAt`。`internal/readmodel/tasks.go`: `TaskSummary.LocalAssignee`・`LocalAssigneeBy`・`LocalAssigneeAt` (omitempty)、`TaskFilter.LocalAssignees`
- [x] 1.4 `internal/store/desk_rows.go`・`desk_tasks.go` (`createTask` で初期値と `assignee_by`、`DeskUpdateTask` で担当と `CheckAgentWrite` と 200 件の数え、`deskTaskSummary`、`DeskTasks` の `LocalAssignees` の絞り込み)。`desk_delete.go`: 消す行を集めたあと `deleteRows` の前の共通の所で `CheckAgentWrite` (`DeskDeleteTask`・`DeskDeleteProject`・`DeskDeleteAnchored` の全部が通る)。`desk_send.go`: `DeskSendTask` とプロジェクトを上げる道で、組を決めたあとに `CheckAgentWrite` (dry_run も)。`desk_restore.go`: 担当の列を `ParseAssignee` に通して戻し、`assignee_by` を切る (2.7)。`desk_copy.go`: `cachedTree` で操作した書き手から初期値
- [x] 1.5 `internal/app/desk_route.go`: `createOnDesk`・`createHereOnDesk`・`createHereLocal` で `assignee` を `ParseAssignee` で受ける (人は断る)、`resolveDeskUpdate`・`updateOnDesk` で担当を渡す。答えの `note` の「担当を自分 (利用者) にしました」。`app/text_desk.go` の `tHereLocalAssignee` と使える項目の並び
- [x] 1.6 担当の値の解き方 (5.3): `internal/app/desk_read.go` の `BuildFilterWhere` と store の `BuildFilter` で `ResolveUsers` の前に `me`・`agent`・`none` を取り分けて `TaskFilter.LocalAssignees` に、取り分けたあと `AssigneeGIDs` が空なら Asana の分を 0 件、`where: local` では自分の gid を引かない。`internal/app/desk_query.go` の `TaskList`・`listNoted`: ローカルだけの値があって `where` が無ければ `WhereWritable`、`asana`・`github` と一緒なら断る。`internal/store/desk_tasks.go` の `DeskTasks` で `LocalAssignees`
- [x] 1.7 `internal/mcpserver/io.go`: `TaskFilterInput.Assignee`・`Assignees`、`CreateTaskInput.Assignee`・`LocalOnly`、`UpdateTaskInput.Assignee` の説明 (「人に頼むときだけ `me`」)。MCP の instructions (`internal/mcpserver` の instructions の文。#294 の `approvalInstructions` とは別の段落に足す) に同じ一文。出力の `local_assignee*`
- [x] 1.8 `internal/cli/task.go`: `--assignee` の説明に `agent`・`none`。`internal/cli/write.go`: `task create --assignee` の説明、`task assign` でローカルの `me|agent|none`。テキストの一覧の `@自分`・`@AI` (`internal/ui/format`、`assignee_by` は termsafe と 40 文字)
- [x] 1.9 テスト: design.md 10 章の 1〜4 (前提と上げるの分を除く)・7 (担当の分)・11 (担当の分)

## 2. 前提 (store・app・CLI・MCP・上げる。design.md 3・4・5.2・5.4 章、design-send.md)

- [x] 2.0 段 1 からの申し送り: `desk.TaskFields` の `dependencies` は段 1 では足していない (書く道が無いまま足すと、`add_dependencies` を黙って受けて捨てる)。前提を書く道と一緒にここで足す。守るタスクの待たれている数は段 1 の `openDependentsSQL` (`internal/store/desk_assignee.go`) が数えているので、`deskDepCounts` と数え方をそろえるか置き換える
- [x] 2.1 `internal/domain/desk/desk.go`: `TaskChanges` に `AddDeps`・`RemoveDeps`・`AddDependents`・`RemoveDependents`、`CheckAgentWrite` に前提の外し (守るタスクを未完了のまま外すのを断る)
- [x] 2.2 `internal/store/desk_deps.go` (新): `DeskUpdateTask` から呼ぶ `applyDeps` (同じトランザクション、gid の形、上げていないローカルだけ、自分自身、30 件 (`MaxDependencies`)、輪の再帰 CTE と 10,000 の打ち切り、待つ側の `changed_at`・`changed_by`・`rev`)。`deskDepCounts` (`open_dependencies`・`open_dependents`・`waiting_agents` を `desk_tasks` と JOIN して 1 回の読み出しで。上げた前提はキャッシュの完了)。`DeskDependencies(ctx, gid)` (`DependencyView` の前提と待つ側、キャッシュに無い上げた前提の印)
- [x] 2.3 `internal/readmodel/desk.go`: `DeskRows.Deps []DeskDepRow`。`internal/store/desk_delete.go`: 消す行を集めるときに辺を入れ、`deleteRows` で消す。`desk_restore.go`: `DeskExport` で書き出し、`DeskRestore` で形・30 件を確かめて相手があれば戻し、捨てた数を `note` に
- [x] 2.4 `internal/store/desk_tasks.go`: `DeskTasks` に `blocked`・`blocking`・`blocking_agent` の絞り込みと数の項目。`internal/app`: `resolveDeskUpdate` で依存の引数を `TaskChanges` に写す (`relations.go` の `SetDependency` は Asana と `local:` のまま)。`desk_query.go` の `listNoted` で `blocked` (Asana の行は `open_dependencies`)・`blocking`・`blocking_agent` と断りの組み合わせ、`where` の広げ方 (1.6 と同じ)。`get_task` のローカルの `dependencies`・`dependents`
- [x] 2.5 `internal/store/desk_send.go`: `DeskSendTask` で組の中の辺に `add_dependency` を積む (payload の前提は `local:`、作成と同じキューと承認、送る側は `RealGID` で引き直すので変えない)。プロジェクトを上げる道 (`internal/app/desk_send.go` の `Desk.SendProject` と store の口) で、ループのあとにこの回で両側が上がった辺の分を積む。`desk_return.go`: 作成が断られて戻るときに依存の行も捨てる。`internal/app/desk_send.go`: `DeskSendPreview` に `Assignee`・`DependenciesSent`・`DependenciesKept` (omitempty)、`internal/cli/desk.go` の `printSendPreview`・`projectSendPreview`、`internal/mcpserver/desk.go` の dry_run
- [x] 2.6 `internal/mcpserver/io.go`: `ListTasksInput`・`SearchInput` に `blocked`・`blocking`・`blocking_agent`、`UpdateTaskInput` の依存の説明 (ローカルどうしも)。`internal/cli/task.go`: `--blocked`・`--blocking`・`--blocking-agent`、`write.go` の `task depend` の説明。テキストの一覧の `[待ち1]`・`[AI待ち2]`、`task show` の「Asana で待ち」の行
- [x] 2.7 テスト: design.md 10 章の 4 (前提の外しと上げるの分)・5〜9・11 (前提の分)

## 3. TUI と文書 (design-tui.md、design.md 8 章)

approval-edit-batch を main に取り込んでから、その上で始める。

- [x] 3.1 `internal/tui/desk.go` (`deskWho` の近く): 一覧の右の `@自分`・`@AI`・`@自分←AI`・`⧗AI N` と狭い幅の削り方。`internal/ui/format` の `TaskBadgeParts` はローカルの行の `OpenDependencies` で `待ち N` を出す。`internal/tui/boardcard.go`: カードの札
- [x] 3.2 サイドバー「⌂ AI が待っている N」: `scopeDeskAwaiting` (`internal/tui/data.go`・`awaiting.go`) と同じ作りで `scopeDeskWaitingAgents` と `waitingAgentRows`、サイドバーの行と数 (場所は scout で確かめる)
- [x] 3.3 `@` (`keymap.go` の `openAssigneePicker`): ローカルだけの印なら自分 / AI / 未設定の一覧、混ざれば今のまま Asana だけと飛ばした件数の文。`cardfields.go`・`edit.go` の今の断りを外す
- [x] 3.4 詳細の担当と前提の節 (`internal/tui/deps.go` に `openDeskDependencyTargets` を新しく足し、今の `openDependencyTargets` は変えない。`dependencyLine` の形、`setDependency` をローカルに回す、「Asana で待ち」の行)
- [x] 3.5 `f` の「担当 (ローカル)」「前提」(前提待ち・待たれている・AI が待っている) の組と見出しの札 (「表示するタスク」の組の作りに合わせる)
- [x] 3.6 上げる確認の説明の行 (担当を上げない・前提を依存にする数・残す前提)
- [x] 3.6b 承認の画面 (web の `internal/webui`・TUI の承認待ち・`approval show`) で、ローカルのタスクを上げる承認に担当と前提を出す (design-tui.md 7.6)。仕様は specs/web-approval に ADDED で足す (#294 の変更を取り込んだあとの形に合わせる)
- [x] 3.7 `internal/cli/agentguide.go` と文書: `docs/local.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/agents.md` と `docs/en/` の同じファイル (design.md 8 章)
  - 段 1 からの申し送り: 1.7 の MCP の instructions の一文 (「人に頼むときだけ `me`」、守るタスクの断り) は、ここで `internal/mcpserver/server.go` の instructions と `docs/mcp.md`・`docs/en/mcp.md` の「## instructions」を同じコミットで足す (一字一句そろえるテスト `TestDocsHaveInstructions` があるため、段 1 では入れていない)
  - 段 2 からの申し送り: MCP の instructions と `docs/mcp.md`・`docs/en/mcp.md`・`docs/cli.md` などに、`list_tasks`・`search_tasks` の `blocked`・`blocking`・`blocking_agent`、CLI の `--blocked`・`--blocking`・`--blocking-agent`、`update_task` の依存の引数がローカルどうしにも使えること (30 件、輪、上げていないローカルだけ、守るタスクは利用者だけが外せる)、`task depend` がローカルのタスクでも使えること、上げる dry_run の `assignee: "not_sent"`・`dependencies_sent`・`dependencies_kept` を書く (段 2 では文書を変えていない。文書と引数の照合のテストが落ちたら、ここで直す)
  - 段 2 からの申し送り (M1 の決定): agent は、利用者のタスク (担当 me) が未完了の前提として残っている間、その待つ側のタスクを完了・削除・上げることもできない (`desk.ErrWaitsOnProtected`、どの前提が理由かを言う)。人は今までどおりできる。docs/local.md・docs/agents.md と英語版の守るタスクの節に書く
  - 段 2 からの申し送り: TUI の依存の付け外し (`app.Relations.SetDependency`) はローカルのタスクをまだ `errDeskDepsHere` (`tDeskDepsHereTUI`) で断る。3.4 でローカルは `UpdateTaskInput.TaskDeps` (`Tasks.UpdateHere`) に回す
  - 段 2 からの申し送り: 戻したときの捨てた前提の数 (`readmodel.DeskRestored.DepsDropped`) は TUI の戻す道 (`internal/tui/desksend.go` の `RestoreActivity`) でまだ見せていない。3.4 か 3.6 で知らせの文に足す
  - 段 1 からの申し送り: TUI は段 1 で、ローカルのタスクに Asana の担当者の選択を出さないようにだけした (`internal/tui/desksend.go` の `notDesk`・`withField`)。3.3 で自分 / AI / 未設定の一覧に置き換える
- [x] 3.8 テスト: design.md 10 章の 10
- [x] 3.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive desk-assignee -y`)、触った領域 (local-tasks・task-filter・agent-support) の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

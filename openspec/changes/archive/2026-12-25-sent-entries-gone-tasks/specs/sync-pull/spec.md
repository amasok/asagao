## MODIFIED Requirements

### Requirement: 消えたタスクの片付け
全件の同期で、ワークスペースが 1 つ以上あるときだけ、今回取れなかったタスクを消す (MUST)。まだ届いていない操作 (未送信・送信中・競合・失敗・承認待ち。`outbox.Undelivered`) が outbox にあるタスクと、取れたタスクのサブタスクは消さない。送り済み (`sent`) の行は、残すわけに数えない。差分の同期では消さない。
根拠: sync.go (`PruneTasks` の呼び出し); store/write.go (`PruneTasks`); Issue #393; TestGoneTaskKeptOnlyForUndelivered, TestPruneKeepsLocalTasks, TestRunFullThenIncrementalThenPrune, TestFullSyncEmptyWorkspaceListKeepsTasks, TestOpenDependenciesAfterPrune

#### Scenario: ワークスペースの一覧が空
- **WHEN** 全件の同期で Asana がワークスペースを 1 つも返さない
- **THEN** タスク・プロジェクト・ワークスペースを消さず、`last_full_sync` を進めない

#### Scenario: ローカルで作ったタスク
- **WHEN** まだ送っていない作成 (ローカル gid) がある
- **THEN** 全件の同期でも消さない

#### Scenario: 送り済みの行だけが残るタスク
- **WHEN** 承認の送り済みの行だけがあるタスクが Asana で消えて、全件の同期をする
- **THEN** そのタスクはキャッシュから消え、送り済みの行は承認が片付くまで残る

### Requirement: Asana が見せないタスクは消す
batch の取得で 404 か 403 になったタスクは、どの同期でもサブタスクごと消す (MUST)。まだ届いていない操作が outbox にあるタスクは消さない。送り済みの行だけのタスクは、名前を `task_refs` に写してから消す。
根拠: internal/asana/events.go:136-137; internal/sync/events.go:139; store/write.go:347-374; TestEventsRemovedAndDeletedTasks, TestEventsKeepUnsentEdits

#### Scenario: 未送信の変更があるタスクが 404
- **WHEN** 未送信の更新があるタスクが batch で 404 になる
- **THEN** そのタスクは消えない

#### Scenario: 送り済みの行だけがあるタスクが 404
- **WHEN** 承認の送り済みの行だけがあるタスクが batch で 404 になる
- **THEN** そのタスクは消え、承認の送り済みの行は残る

## ADDED Requirements

### Requirement: 消すタスクの名前は、まだ指すものがあれば残す
依存でつながったタスクと、承認の送り済みの行があるタスクは、キャッシュから消す前に `task_refs` に名前と状態を写す (MUST)。承認の表示は、キャッシュに無いタスクの名前をここから補う。
根拠: Issue #393; store/write.go (`stillNamed`), outbox.go (`queryOps`), approvals.go (`targetName`); TestApprovalNamesATaskThatWent, TestApprovalShowsTheSentEntryOfAGoneTask, TestOpenDependenciesAfterPrune

#### Scenario: 消えたタスクの送り済みの行を見る
- **WHEN** 一部が送り済みで残りが断られた承認を、送り済みの行のタスクが消えたあとに開く
- **THEN** 送り済みの行はタスクの名前と一緒に出て、承認し直すことも捨てることもできる

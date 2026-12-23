## MODIFIED Requirements

### Requirement: 飛ばしたプロジェクトを知らせる
飛ばしたプロジェクトは同期の結果 (`skipped`: gid・名前・状態・理由) に入れ、CLI の `sync` (英語)・TUI の状態の行・MCP の `sync` の `note` で、件数と理由を知らせる (MUST)。最後まで終わった同期の `skipped` は `last_sync` と一緒に保存して置き換え、`sync status` と MCP の `sync_status` で同じ形で返す。無ければ `[]`、最後の同期のものか分からなければ項目を省く。後から完了済みを取ったとき (`FetchCompleted`) に飛ばした分は足す。
根拠: ui/format/skipped.go; cli/sync.go; tui/model.go (onSyncDone); mcpserver/server.go (sync); TestSkippedProjects; TestLastSkipped; Issue #339 (agent-info の design-sync.md 6 章)

#### Scenario: CLI で同期する
- **WHEN** `asagao sync` で 1 つのプロジェクト Work が 403 で飛ばされる
- **THEN** 「Could not sync 1 project (the next sync tries again): Work (no access)」と出る

#### Scenario: 後から読む
- **WHEN** Work が 403 で飛ばされた同期のあとで `asagao sync status --json` を実行する
- **THEN** `skipped` に Work の gid・名前・`403`・`forbidden` がある
- **AND** 次の同期で Work が取れたら `[]` になる

#### Scenario: 途中で止まった同期
- **WHEN** Work を飛ばした同期のあと、次の同期が 401 で止まる
- **THEN** `last_sync` も `skipped` も前のまま

#### Scenario: 前の版が同じ store で同期した
- **WHEN** `skipped` を保存したあと、保存しない版の asagao が同期して `last_sync` だけが進む
- **THEN** `sync status --json` に `skipped` は出ない

### Requirement: batch で取れないときも modified_since で取る
Events に出たタスクを batch で取るのが Asana のエラー (再試行のあとの 5xx・429 や、いつもエラーになるタスク) で失敗したら、取れた分を反映し、そのプロジェクトを `modified_since` で取って同期を続ける (MUST)。それでも取れないタスクが残れば、新しい Events の token を保存せず、次の同期が同じ差分を読み直す。1 時間ごとの取り直しでも残れば、期間を付けずに全部取り、token を保存する (残ったものがキャッシュでこのプロジェクトに直接入っていれば保存しない)。404・403 のタスクは失敗とせず、token を進める。接続のエラーと 401 は同期を止める。
根拠: lazy.go (pullProject); TestEventsBatchFailureFallsBack, tasks_synced_test.go; Issue #339

#### Scenario: batch が 5xx
- **WHEN** Events に出たタスクの取得が 500 になる
- **THEN** そのプロジェクトを `modified_since` で取り直し、同期は成功する
- **AND** そのタスクが取り直しで入れば新しい token を保存し、入らなければ保存しない。`last_sync` とほかのプロジェクトは進む

#### Scenario: いつも失敗するタスク
- **WHEN** サブタスク A の取得がいつも 500 になり、同じ差分にタスク B の変更もある
- **THEN** B の変更はその同期で入り、token と `tasks_synced_at` は進まない
- **AND** 次の 1 時間ごとの取り直しで、プロジェクトを全部取って token が進み、そのあとは A を試さない

#### Scenario: 削除されたタスクを確かめられない
- **WHEN** t1 が Asana で削除され、1 時間ごとの取り直しの間ずっと batch が 500 になり、次の同期で成功する
- **THEN** 1 回目は token も `tasks_synced_at` も進まず、2 回目で t1 が消えて進む

#### Scenario: 一度に多くのタスクが変わる
- **WHEN** 200 件のサブタスクが変わり、batch が途中から 429 になる
- **THEN** 取れた分は入り、429 のあとの batch は送らない
- **AND** 遅くとも次の 1 時間ごとの取り直しで token が進む

#### Scenario: 飛ばされていた間の変更
- **WHEN** p1 が飛ばされている間にタスクが変わり、次の同期で差分に出たそのタスクの取得が 502 になり、その次の同期は成功する
- **THEN** 3 回目の同期で、飛ばされていた間の変更がキャッシュに入る

## ADDED Requirements

### Requirement: プロジェクトのタスクを合わせた時刻を出す
同期するプロジェクトごとに、タスクを Asana と合わせ終えた取得の始まりの時刻 (Asana の時計) を覚え、`project list --json` と MCP の `list_projects` に `tasks_synced_at` として出さなければならない (MUST)。進めるのは、期間を付けずに全部取ったときと、前に合わせた所から続く差分を最後まで取り込めたとき (変更 0 件も) だけで、飛ばしたとき・差分を読み残したとき・`modified_since` で代えたときは進めない。サブタスクまで取り終えてから書く。タスクが未取得か完了済みをまだ取っていないプロジェクト、更新してから全部取り直していないプロジェクト、Asana のものでないプロジェクトでは項目を省く。
根拠: lazy.go (noteSynced); tasks_synced_test.go; Issue #339 (agent-info の design-sync.md 5 章)

#### Scenario: 変更が無い同期
- **WHEN** 前の同期で `tasks_synced_at` が付いたプロジェクトに、変更が無いまま同期する
- **THEN** `tasks_synced_at` は `last_sync` と同じ値に進む

#### Scenario: 飛ばされたプロジェクト
- **WHEN** p1 と p2 を同期し、p2 だけが 503 で飛ばされる
- **THEN** p1 の `tasks_synced_at` は `last_sync` と同じで、p2 は前の値のまま

#### Scenario: 飛ばされたあと差分が読めない
- **WHEN** 前の同期で飛ばされた p2 を次に同期し、Events が 5xx で、最後の同期より後に変わったタスクだけを取り直す
- **THEN** p2 の `tasks_synced_at` は進まず、次に Events が読めた同期で進む

#### Scenario: 変わったタスクを取れない
- **WHEN** p1 が飛ばされ、次の同期で差分に出たタスクの取得が 502 になって `modified_since` で代え、その次の同期で同じ差分とタスクが取れる
- **THEN** p1 の `tasks_synced_at` は 2 回目まで進まず、3 回目の同期で進む

#### Scenario: 差分が多すぎて読み切れない
- **WHEN** Events が 1 回の上限 (20 ページ) を超えて残る
- **THEN** `tasks_synced_at` は進まず、残りを読んだ同期で進む

#### Scenario: 完了済みの取得で飛ばされる
- **WHEN** 初めて取るプロジェクトの未完了は取れたが、完了済みの取得が 403 になる
- **THEN** `skipped` に入り、`tasks_synced_at` は出ない

#### Scenario: 更新したばかり
- **WHEN** 前の版で同期した store を、更新してから同期せずに `project list --json` で読む
- **THEN** どのプロジェクトにも `tasks_synced_at` は無い
- **AND** `asagao sync --full` のあとは、取れたプロジェクトに出る

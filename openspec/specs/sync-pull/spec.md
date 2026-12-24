# sync-pull (同期: 取り込み)

## Purpose

Asana の変更をキャッシュに取り込む振る舞い (pull) の基準。全件・poll (modified_since)・Events API の差分の 3 つの取り方の選び方、記録 (sync_state) を進める時機、失敗したときにキャッシュを壊さないこと、未送信のローカルの変更を上書きしないこと、消えたタスクの片付け (prune。まだ届いていない変更のあるタスクは残し、送り済みの行だけなら消す、Issue #393)、未送信の変更を送らずに取り込むだけの同期 (`pull_only`・`--pull-only`、Issue #272)、キャッシュを変えたことをほかのプロセスの TUI に知らせる Asana の版数 (`desk_meta.asana_rev`、Issue #283)、取り込みで分かった自分のタスクの変更と取りやめた書き込みの記録 (`asana_changes`、Issue #279。ローカルのプロジェクトに参照で並べたタスクとその子孫は担当がほかの人でも記録し、並べた先の gid を載せる、Issue #319。所属の無いサブタスクは祖先の所属を載せる、Issue #292。読む入り口は agent-support) と、ローカルのプロジェクトに並べた Asana のタスクのプロジェクトも取り込む先に足すこと (50 件まで、Issue #313) を書く。プロジェクトごとにタスクを合わせ終えた時刻 (`tasks_synced_at`) と、最後の同期で飛ばしたプロジェクト (`skipped`) を残すこと、差分に出た変更を取れなかったときに取りこぼさず、同じ取り直しを続けないこともここで決める (Issue #339)。応答の来ない Asana との通信を打ち切ることは、送信の分もここで決める。GitHub の取り込みは扱わない。コンテキストは「同期」(docs/design/context-map.md)。今の実装は `internal/sync` (sync.go の `Syncer.Run`、events.go、inbox.go) と、`internal/store` の upsert と prune。

## Requirements

### Requirement: 同期は送ってから取り込む
`Syncer.Run` は、Asana のアカウントを確かめ、push の排他ロックを取り、未送信の操作を送ってから取り込む (MUST)。送るのに失敗したら、取り込まずに止める。取り込みのあと、その間にほかのプロセスが積んだ操作をもう一度送る (catch-up)。取り込むだけの同期 (`PullOnly`。読み取り専用の MCP サーバー、`--pull-only` の MCP サーバー、MCP の `sync` の `pull_only`、`asagao sync --pull-only`) では送らず、未送信の数だけを数える。
根拠: internal/sync/sync.go:110-182, :397-401; internal/mcpserver/server.go:793; TestRunSendsChangesQueuedDuringPull; Issue #272 (design.md 1・2 章)

#### Scenario: 送れなかった
- **WHEN** 同期の最初の push が失敗する
- **THEN** 「未送信の変更を送れませんでした」のエラーで止まり、何も取り込まない

#### Scenario: ほかのプロセスが同期している
- **WHEN** push のロックをほかのプロセスが持っている
- **THEN** `ErrPushBusy` を返し、何も取り込まない (TestRunSkipsWhileLocked)

### Requirement: アカウントが変わったら何もしない
Asana が答えたユーザーの gid が、キャッシュに記録した `me_gid` と違うときは、ロックを取る前に `ErrAccountChanged` を返し、送りも取り込みもしない (MUST)。
根拠: sync.go:118-128; TestRunStopsWhenAccountChanged

#### Scenario: 別のアカウントでログインし直した
- **WHEN** 記録した `me_gid` と `Me` の答えが違う
- **THEN** 同期は `ErrAccountChanged` で止まり、キャッシュは変わらない

### Requirement: 取り方の選び方
次のどれかなら全件の同期にする (MUST): 指定された、`last_sync` か `last_full_sync` が空、`last_full_sync` から 24 時間以上たった、記録した時刻が Asana の時計より 2 分を超えて未来。全件か、`last_poll` から 1 時間以上たったときは poll にする。それ以外は、プロジェクトごとに Events API の差分を読む。
根拠: sync.go:140-167; TestRunFullThenIncrementalThenPrune, TestRunStampsInFutureForceFullSync, TestEventsMissedChangeCaughtByPoll

#### Scenario: 初めての同期
- **WHEN** `last_sync` が空
- **THEN** 全件の同期になる

#### Scenario: 記録した時刻が 3 時間未来
- **WHEN** `last_sync` が Asana の時計より 3 時間未来
- **THEN** 全件の同期になる (30 秒未来ならならない)

### Requirement: 時刻は Asana の時計で記録する
`modified_since` と、記録する時刻は、Asana の時計 (`Me` の応答の Date ヘッダーから測ったずれを足した時刻) で決める (MUST)。ずれが 5 秒未満なら 0 とみなす。`modified_since` は、前回 (poll なら前回の poll) の時刻から 2 分さかのぼる。
根拠: sync.go:129-131, :161-167; internal/asana/client.go:44-74; TestRunModifiedSinceUsesAsanaClock, TestClockOffsetFromDateHeader

#### Scenario: PC の時計が 1 時間進んでいる
- **WHEN** PC の時計が Asana より 1 時間進んでいる
- **THEN** `modified_since` は Asana の時計で計算される

### Requirement: Events の token は全部しまってから進める
プロジェクトごとの Events の token (`sync_state` の `events:<project gid>`) は、すべてのプロジェクト・受信箱・サブタスクをキャッシュにしまったあとで保存する (MUST)。途中で失敗したら、次の同期は同じ出来事を読み直す。1 回の同期で読むのは、1 プロジェクトあたり 100 件 × 20 ページまで。
根拠: sync.go:375-381; events.go:46-80; TestEventsSubtaskFailureIsRetriedNextSync, TestEventsBatchOfflineKeepsToken, TestEventsMorePagesThanOneSyncReads

#### Scenario: サブタスクの取得に失敗する
- **WHEN** 出来事を読んだあと、サブタスクの取得が失敗する
- **THEN** token は前のまま残り、次の同期で同じ出来事をもう一度読む

### Requirement: Events が使えないときはそのプロジェクトを取り直す
Events が 412 を返したら新しい token を保存し、そのプロジェクトを全件で取る (MUST、初めての token でも期限切れでも。#225)。412 以外の失敗 (4xx・429・5xx・接続の切断) では、読めたページまでの token を残し (1 ページも読めなければ前の token)、`modified_since` で取る。失敗したプロジェクトだけがこの扱いになる。
根拠: events.go:46-80; lazy.go:374-384; TestEventsFirst412ThenPagedEvents, TestEventsExpiredTokenFallsBack, TestEvents412OnSecondPage, TestExpiredTokenOfSkippedProjectRefetchesItInFull, TestEventsFailuresFallBack, TestEventsFailureOnSecondPage, TestEventsFailureFallsBackOnlyThatProject

#### Scenario: 飛ばしていたプロジェクトの token が期限切れになる
- **WHEN** 取得の失敗で何回かの同期で飛ばしたプロジェクトが、また取れるようになったとき、その Events が 412 (期限切れ) を返す
- **THEN** 全件の同期を待たずに、次の同期でそのプロジェクトだけを全件で取り直し、新しい token を保存する。ローカルの未送信の変更は上書きしない
- **AND** 前の同期からの `modified_since` では、飛ばしていた間の変更を取りこぼすので使わない

#### Scenario: 1 つのプロジェクトの Events が 5xx
- **WHEN** プロジェクト A の Events が 5xx を返し、B は正常
- **THEN** A は `modified_since` で取り、B の token は進む

#### Scenario: 2 ページ目で失敗する
- **WHEN** Events の 1 ページ目は読め、2 ページ目が失敗する
- **THEN** 1 ページ目の出来事は使い、token は 1 ページ目のものを保存し、そのプロジェクトを `modified_since` で取る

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

### Requirement: 1 つのプロジェクトだけの失敗では止めない
同期するプロジェクトのタスク・セクション・完了済みの取得が 403・404・5xx・429 (再試行を使い切ったあと) で失敗したら、そのプロジェクトだけを飛ばし、ほかのプロジェクトの同期を続ける (MUST)。飛ばしたプロジェクトの Events の token とタスクの状態は進めず、次の同期でやり直す。全件の同期でも、飛ばしたプロジェクトのキャッシュのタスク (サブタスクを含む) は片付けない。401 と接続のエラーは、どのプロジェクトでも同じに失敗するので、これまでどおり同期を止める。開いた 1 つのプロジェクトを取る (`OpenProject`) ときは飛ばさない。
根拠: sync/lazy.go (skipProject); sync/sync.go (run); skip_project_test.go

#### Scenario: 真ん中のプロジェクトの権限が外された
- **WHEN** p1・p2・p3 を同期し、p2 のタスクの取得が 403 になる
- **THEN** p1 と p3 は同期されて token と状態が保存され、p2 は `skipped` に「権限がありません」として入る
- **AND** 次の同期では p2 だけを取り直す

#### Scenario: トークンが無効になった
- **WHEN** p2 のタスクの取得が 401 になる
- **THEN** 同期はエラーで止まり、どのプロジェクトの token も進めない

### Requirement: Asana 全体が答えないときは止める
5xx・429 (再試行のあと) で飛ばすプロジェクトが 2 件続いたら、Asana 全体の不調 (回数制限はトークンごと) とみなし、残りのプロジェクトを試さずに同期をエラーで止める (MUST)。同期するプロジェクトが 1 件も同期できず、5xx・429 で飛ばしたものがあるときも、同期の失敗とする。どちらも token を進めない。
根拠: sync/lazy.go (skipOrStop); sync/sync.go (run); TestSyncStopsWhenAsanaDoesNotAnswerInARow, TestSyncFailsWhenTheOnlyProjectIsNotAnswered

#### Scenario: Asana が 503 を返し続ける
- **WHEN** p1・p2・p3 のどれもが再試行のあとも 503 になる
- **THEN** p2 のあとで同期はエラーで止まり、p3 には問い合わせない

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

### Requirement: 途中で失敗してもキャッシュを壊さない
タスクは 1 件ずつ丸ごと書くか書かないかで、約 500ms ごとのトランザクションに分けて書き、間を空けてほかの書き手を通す (MUST)。全件の同期が書き込みの途中で失敗したら、タスクの片付け (`PruneTasks`) をせず、`last_sync`・`last_full_sync`・`last_poll`・Events の token を変えない。ワークスペースとプロジェクトの片付け (`PruneWorkspaces`・`PruneProjects`) は、タスクを書く前に済んでいる。
根拠: internal/store/write.go:96-145; sync.go:213-217, :253-257, :383-403; pull_partial_test.go TestFullSyncFailingWhileWritingTasksKeepsTheCache; chunk_attack_test.go TestChunkAttackNoPruneBeforeAllWritten

#### Scenario: 全件の同期の途中でディスクのエラー
- **WHEN** 全件の同期でタスクを書いている途中に失敗する
- **THEN** 書けたタスクは新しい値、残りは古い値のままで、Asana から消えたタスクも消さない
- **AND** 次の同期ですべてそろう

### Requirement: 未送信の変更は取り込みで上書きしない
タスクを取り込むときは、Asana の値で書いたあと、同じトランザクションで、状態が `failed` でない未送信の操作 (タスクの更新・移動・タグ・フォロワー・プロジェクト・カスタムフィールド・依存) を当て直す (MUST)。ローカルで変えていない欄は Asana の値になる。
根拠: store/write.go:149-166; store/outbox.go:829; TestPullDoesNotOverwritePendingChange, TestFailedUpdateIsNotReappliedAfterPull, TestEventsUnsentEditWinsOnFallbackAndPoll

#### Scenario: 名前を変えて未送信のまま取り込む
- **WHEN** タスク名をローカルで変えて未送信のまま、Asana では期日が変わっている
- **THEN** 取り込んだあと、名前はローカルの値、期日は Asana の値になる

#### Scenario: 失敗した操作
- **WHEN** 状態が `failed` の更新がある
- **THEN** 取り込みでは当て直さない

### Requirement: 未送信のコメントの編集と削除は取り直しで戻さない
タスクのコメントと添付を Asana から取り直すときは、同じトランザクションで、状態が `failed` でない `update_story` の本文を当て直し、`delete_story`・`delete_attachment` の対象を消し直す (MUST, #34)。作成が送れてローカル gid が本物に替わったものにも当てる。コメントのリアクション (`reaction_summary`) もいっしょに取り込み、端末の制御文字を取り除いて表示する。
根拠: store/write.go, attachments.go, comment_edits.go; TestReplaceStoriesKeepsQueuedEdits, TestReplaceStoriesSkipsFailedEdits, TestStoryReactions

#### Scenario: 書き直したコメントを未送信のまま取り直す
- **WHEN** 自分のコメントを書き直して未送信のまま、タスクのコメントを取り直す
- **THEN** コメントは書き直した本文のままで、消したコメントや添付は戻らない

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

### Requirement: 受信箱の取り込み
ワークスペースごとに通知を 100 件まで取り、そのワークスペースの行を置き換える (MUST)。401 と接続のエラーは同期を止める。4xx の拒否でも同期を続ける。どれか 1 つのワークスペースが取れたら状態を OK にし、どれも取れず拒否があったときだけ、最初の拒否の状態 (forbidden・payment など) を記録する。5xx と 429 はキャッシュを残す。通知の対象のタスクは、保存した受信箱の状態が使える (`InboxState().Available()`) ときだけ、1 回に 50 件まで新しい順に取り、上限を超えた分も片付けから守る。
根拠: internal/sync/inbox.go:23-65 (状態は :56-63), :120-158; sync.go:345-355; TestInboxPerWorkspace, TestInboxUnauthorizedStopsSync, TestInboxRefusedKeepsSyncGoing, TestFullSyncKeepsNotificationTargetsBeyondFetchLimit

#### Scenario: 受信箱が 402
- **WHEN** ワークスペースが 1 つで、受信箱の取得が 402 を返す
- **THEN** 状態に payment を記録し、同期は続く

#### Scenario: 1 つのワークスペースだけ受信箱が拒否される
- **WHEN** ワークスペース A の受信箱は 403 で、B の受信箱は取れる
- **THEN** 状態は OK になり、A の拒否は記録しない (inbox.go:56-63)

### Requirement: 再試行
Asana クライアントは、429 をどのメソッドでも、5xx を POST 以外 (ただし POST /batch は含む) で、5 回まで再試行する (MUST)。待ち時間は `Retry-After` (0〜24 時間のとき) か、2 の累乗の秒。401・403・404 は再試行しない。
根拠: internal/asana/client.go:76-78, :174, :206-238; TestRetriesOn429, TestPostIsNotRetriedOn5xx, TestRetryAfterOutOfRange

#### Scenario: タスクの作成が 503
- **WHEN** POST /tasks が 503 を返す
- **THEN** クライアントは再試行しない (二重に作らないため)

### Requirement: マイタスクのセクションの取得
定期の取り直し (poll) のとき、ワークスペースごとに自分のマイタスクのリスト (`GET /users/me/user_task_list`) と、そのセクションを順番どおりに取り、キャッシュに入れる (MUST)。タスクは `assignee_section` を一緒に取り、自分のタスクのマイタスクのセクションを覚える。応答に項目がなければ今の値を保ち、null なら外す。
根拠: sync/my_sections.go; store/my_sections.go; asana/model (OptionalRef); TestSyncAndMoveMySections

#### Scenario: 同期でマイタスクのセクションを取る
- **WHEN** マイタスクに 今日やる・あとで があり、自分のタスクが あとで にある状態で同期する
- **THEN** キャッシュに 今日やる・あとで がこの順で入り、タスクのマイタスクのセクションは あとで になる

### Requirement: マイタスクのセクションが取れないとき
マイタスクのリストやセクションが取れないとき (402 以外) は同期を失敗にせず、今のキャッシュとタスクから分かったセクションを使い、次の取り直しでまた試す (MUST)。402 なら、そのワークスペースについて `plan_unavailable:my_section:<ワークスペースの gid>` を記録し、24 時間はそのワークスペースのマイタスクのセクションを取らず、出さない。そのあと試し直し、取れたら記録を消す。ほかのワークスペースは隠さない。
根拠: sync/my_sections.go; TestMySectionsPaymentRequired, TestMySectionsPlanPerWorkspace, TestMySectionsOldGlobalRecordIgnored, TestPushMoveMySection402PerWorkspace

#### Scenario: リストが取れない
- **WHEN** マイタスクのリストの取得に 404 が返る
- **THEN** 同期は成功し、機能は隠さない

### Requirement: チームとお気に入りの取り込み
同期は、ワークスペースごとに、参加しているチーム (組織のときだけ) と自分のお気に入りのプロジェクトを、ポーリングのときと、まだ取っていないとき (`teams:` + ワークスペースの gid が空) に取って置き換える (MUST)。402・403 は「無い」として空にする。ほかの失敗はキャッシュを残し、次の同期で取り直す。同期は止めない。プロジェクトの一覧はお気に入り (自分の並び順) → チーム名 → チームなしの順。
根拠: internal/sync/sync.go (syncTeamsAndFavorites); internal/store/project_fields.go; TestSyncTeamsAndFavorites, TestListProjectsFavoritesThenTeams

#### Scenario: お気に入りが取れなかった
- **WHEN** お気に入りの取得が 500 で失敗する
- **THEN** 前のお気に入りが残り、次の同期でもう一度取る

### Requirement: プロジェクトの概要は開いたときに取る
プロジェクトの概要 (TUI `O`・CLI `project show`・MCP `get_project`) は、オンラインなら開いたときにプロジェクト・タスクの数・ブリーフを取ってキャッシュし、表示はキャッシュから行う (MUST)。ブリーフが 402・403 なら出さない。取れなかったものはキャッシュの値を出す。
根拠: internal/sync/projects.go (FetchProjectOverview); TestFetchProjectOverview, TestProjectShowOffline, TestProjectFieldsOnline

#### Scenario: ブリーフがプランで使えない
- **WHEN** `GET /project_briefs/{gid}` が 402 を返す
- **THEN** 概要にブリーフを出さず、エラーにもしない

### Requirement: 作業時間の記録は開いたときに取る
タスクの作業時間の記録は同期では取らず、利用者が記録を見るとき (TUI の一覧、CLI の `time list`、MCP の `list_time_entries`) に `GET /tasks/{gid}/time_tracking_entries` で取ってキャッシュを置き換える (MUST)。送っていない記録 (ローカル gid)、取り始めより後に Asana が作った記録は残し、送っていない変更と削除はやり直す。取れなければキャッシュを出す。
根拠: sync/timetracking.go (FetchTimeEntries); store/time_entries.go (ReplaceTimeEntries); TestReplaceTimeEntries, TestUpdateTimeEntryLocal, TestTimeEntryChangedWhileSending, TestTimeAddAndList

#### Scenario: 送っていない変更のあとに取り直す
- **WHEN** 30 分の記録を 70 分に直し、送る前に Asana の一覧 (30 分のまま) を取る
- **THEN** キャッシュの記録は 70 分のまま

### Requirement: ワークスペースのカスタムフィールドの取得
定期の取り直し (poll) のとき、またはまだ取っていないとき、ワークスペースごとにカスタムフィールド (`GET /workspaces/{gid}/custom_fields`、選択肢つき) を取り、キャッシュに入れる (MUST)。プロジェクトに付けられるフィールドの一覧に使う。402 なら一覧を空にして `plan_unavailable:custom_fields:<workspace>` を記録し、403 なら一覧を空にする。ほかの失敗では同期を失敗にせず、今のキャッシュを保って次の同期でまた試す。
根拠: sync/push_fields.go (syncWorkspaceCustomFields); store/field_ops.go (ReplaceWorkspaceCustomFields); TestSyncWorkspaceCustomFields

#### Scenario: プランにない
- **WHEN** ワークスペースのカスタムフィールドの取得に 402 が返る
- **THEN** 同期は成功し、付けられるフィールドの一覧は空になり、フィールドの付け外しと選択肢の追加は出さない

### Requirement: ゴールとポートフォリオは表示するときに取る
ゴール・期間・ポートフォリオは同期では取らず、表示するとき (TUI で開いたとき、CLI `goal`・`portfolio`、MCP `list_goals`・`get_goal`・`list_portfolios`・`get_portfolio`) にオンラインなら取り直してキャッシュし、表示はキャッシュから行う (MUST)。402 以外の失敗はキャッシュを残してエラーを返す。期間だけが取れなかったときもゴールは置き換える。一覧から消えたゴールはキャッシュからも消し、1 件を取って 404 ならそのゴール (ポートフォリオ) を消す。
根拠: internal/sync/goals.go; TestFetchGoalsAndGoal, TestGoalsFailuresKeepTheCache, TestFetchGoneGoal, TestFetchPortfolios

#### Scenario: 期間だけが取れない
- **WHEN** `GET /goals` は答え、`GET /time_periods` が 500 を返す
- **THEN** ゴールはキャッシュに入り、期間は前のものが残り、エラーが返る

### Requirement: プランにない機能は 1 日隠して、また試す
`GET /goals` などが 402 を返したら、`plan_unavailable:<機能>:<ワークスペースの gid>` (store の `planKey`) に時刻を記録し、そのワークスペースでその機能を 1 日 (`plan.RecheckAfter`) 隠して問い合わせない (MUST)。1 日たったら再び出して試し、答えが返れば記録を消す。402 はエラーにせず、読む側が「プランで使えない」と伝える。
根拠: internal/sync/plan.go; internal/domain/plan/plan.go; internal/store/sync_state.go (planKey); TestGoals402HidesThemForADay, TestGoals402IsPerWorkspace, TestPlanOffFor

#### Scenario: お試しを始めたワークスペース
- **WHEN** ゴールが 402 で隠れてから 1 日たち、Asana がゴールを返すようになっている
- **THEN** TUI のメニューにゴールが戻り、開くとゴールが取れて、402 の記録が消える

#### Scenario: 無料のワークスペースの 402
- **WHEN** 別のワークスペース (無料) でゴールが 402 を返した記録がある
- **THEN** 既定のワークスペース (有料の組織) ではゴールを隠さない。ワークスペースが消えれば、その記録も消える

#### Scenario: 読めない記録
- **WHEN** 記録が時刻として読めない、または未来の時刻である
- **THEN** 隠さずに試す

### Requirement: カスタムタイプの取得
プロジェクトのカスタムフィールドを取るとき (全件の同期、変更のイベント、まだ取っていないとき) に、そのプロジェクトで使える種類とステータス (`GET /custom_types?project=`) を取ってキャッシュに入れる (MUST)。403 なら一覧を空にする。ほかの失敗では同期を失敗にせず、次の同期でまた試す。
根拠: sync/sync.go (syncCustomTypes); store/customtypes.go (ReplaceProjectCustomTypes); TestSyncCustomTypesOfProject

#### Scenario: 全件の同期で取り直す
- **WHEN** 種類を取ったプロジェクトを、全件でない同期のあとに全件で同期する
- **THEN** 全件でない同期では問い合わせず、全件の同期で取り直す

### Requirement: カスタムタイプの取得の 402
種類の取得に 402 が返ったら、一覧を空にし、ワークスペースについて `plan_unavailable:custom_types:<workspace>` を記録して、24 時間はそのワークスペースのどのプロジェクトでも問い合わせない (MUST)。そのあと試し直し、答えが来たら印を消す。ほかのワークスペースは隠さない。
根拠: sync/sync.go (syncCustomTypes); sync/plan.go; TestSyncCustomTypesPaymentRequired

#### Scenario: プランにない
- **WHEN** 種類の取得に 402 が返る
- **THEN** 同期は成功し、そのワークスペースでは種類の選択肢を出さず、24 時間は問い合わせない

### Requirement: タスクの種類を読む
タスクの `custom_type`・`custom_type_status_option` は省ける欄として読む (MUST)。断られたら、まずこの 2 つだけを外して読み直し、それでも断られたら省ける欄を全部外す。種類を読まなかったタスクでは、キャッシュの種類を保ち、競合の比べにも使わない。
根拠: asana/customfields.go (readTasks, fieldTier); store/write.go; asana/model/fieldvalues.go; TestCustomTypeFieldsRefusedAlone, TestCustomTypeNotFetchedIsKept, TestCustomTypePartialAndCleared

#### Scenario: 種類の欄だけを断るプラン
- **WHEN** タスクの読み取りが、opt_fields に `custom_type` があるときだけ 402 になる
- **THEN** カスタムフィールドと依存関係は読まれ、キャッシュの種類は消えない

### Requirement: 種類の gid を名指しして読む
タスクの種類とステータスは、gid と名前を名指しして (`custom_type.gid`・`custom_type.name`・`custom_type_status_option.gid`・`custom_type_status_option.name`) 読む (MUST)。Asana は `.name` だけを頼むと gid を返さない。種類かステータスが gid 無しで来たタスクでは、キャッシュの種類を保つ。
根拠: asana/resources.go (TaskFields); store/customtypes.go (upsertTaskCustomType); TestTaskFieldsHaveCustomType, TestCustomTypeReadWithGid, TestCustomTypeWithoutGidIsKept

#### Scenario: gid を名指しして読む
- **WHEN** 種類「バグ」・ステータス「対応中」のタスクを読む (Asana は名指しした欄だけを返す)
- **THEN** キャッシュのタスクに種類とステータスの gid と名前が入り、そのステータスを変えられる

### Requirement: 種類を読めていなかったキャッシュ
種類を `custom_type.name` だけで読んでいた版のキャッシュに、種類の無いカスタムタイプのタスクがあれば、マイグレーション (23 番) で最後の全件の同期の記録を消し、次の同期を全件にして種類を読み直す (MUST)。そのタスクが無いキャッシュは、全件の同期の記録を保つ。
根拠: store/schema.go (migrations); TestMigrateStoreWithCustomTasksWithoutType

#### Scenario: 種類の無いカスタムタイプのタスク
- **WHEN** 種類の無いカスタムタイプのタスクがあるキャッシュを、新しい版で開く
- **THEN** 次の同期は全件になる

### Requirement: タスクを取るのは同期するプロジェクトだけ
同期はワークスペースのプロジェクトの一覧を全部取り込むが、セクション・ステータス・タスク・Events を取るのは同期するプロジェクトだけにする (MUST)。同期するプロジェクトは、一度開いたもの、お気に入り、前の版で取っていたもの (Events のトークンがある)、`all_projects = true` なら全部、`lazy_projects = false` なら参加しているもの。マイタスク (自分の担当) は、どのプロジェクトのタスクでもいつも取る。
根拠: sync/lazy.go (toSync, pullMyTasks); sync/sync.go (run); TestLazySyncFetchesProjectListOnly, TestLazyStoreSyncedBefore, TestLazyOff

#### Scenario: 最初の同期
- **WHEN** `lazy_projects` が既定のまま、参加しているプロジェクト p1 (お気に入りでない) と、お気に入りの p2 がある状態で初めて同期する
- **THEN** p2 のタスクとマイタスクを取り、p1 には 1 回もリクエストしない (Events も読まない)。p1 は一覧に「未取得」として出る

#### Scenario: 前の版で同期していたストア
- **WHEN** 前の版で同期した (Events のトークンがある) プロジェクトがあるストアで同期する
- **THEN** そのプロジェクトは Events の差分で今までどおり取り込み、初めからは取り直さない

### Requirement: 初めて取るものは未完了を先に取る
`lazy_projects` のとき、初めて取るプロジェクトとマイタスクは、まず未完了のタスクだけを取る (`completed_since` = 同期を始めた時刻) (MUST)。全部の未完了とそのサブタスクを取り込んでから、完了済み (`completed_since` と `modified_since` = `completed_days` 日前) を取る。完了済みで新しく取るサブタスクは、完了したタスクのものだけ。
根拠: sync/lazy.go (pullProject, pullMyTasks, pullCompleted); TestLazyFetchesIncompleteFirst

#### Scenario: お気に入りを初めて取る
- **WHEN** 初めての同期でお気に入りの p2 を取る
- **THEN** マイタスクと p2 の未完了を取る問い合わせが全部済んでから、完了済みを取る問い合わせが 2 回 (マイタスクと p2) 出る

### Requirement: どこまで取れたかを覚える
取れたところまでを `project_tasks:<gid>` / `my_tasks:<workspace gid>` に `open` (未完了まで) / `all` として覚える (MUST)。`open` のものは、次の同期か `FetchCompleted` で完了済みを取る。`DeferCompleted` の同期 (TUI) は完了済みを取らずに `completed_pending` を返す。`completed_days` が 0 (負は 0) なら完了済みは取らず、すぐ `all` にする。
根拠: sync/lazy.go (finishPull, completedPending, FetchCompleted); TestLazyDeferCompleted, TestLazyCompletedDaysZero, TestTUIFetchesCompletedAfterSync

#### Scenario: TUI の最初の同期
- **WHEN** `DeferCompleted` で初めて同期する
- **THEN** 未完了だけを取って `completed_pending` を返し、続く `FetchCompleted` で完了済みを取る

### Requirement: 開いたときに取る
プロジェクトを開いたとき (TUI でカーソルがとどまる、CLI・MCP でタスクの一覧や検索にプロジェクトを指定する)、それを同期するプロジェクトとして記録し、タスクが未取得ならその場で取る (MUST)。取り込むだけで、未送信の変更は送らず、上書きもしない。TUI でカーソルが通り過ぎただけのプロジェクトは取らない。
根拠: sync/lazy.go (OpenProject); TestOpenProjectFetchesAndTracks, TestOpenProjectWithCompleted, TestTaskListFetchesUnfetchedProject, TestListTasksFetchesUnfetchedProject, TestTUIOpenProjectFetchesIncompleteThenCompleted, TestTUIPassingByFetchesNothing

#### Scenario: CLI で未取得のプロジェクトを一覧する
- **WHEN** オンラインで `asagao task list --project 仕事` を実行し、仕事のタスクがまだキャッシュにない
- **THEN** 仕事のタスクを Asana から取ってから一覧を出す。もう一度実行しても Asana には聞かない

### Requirement: 開いても取れないとき
開いたプロジェクトを取れないとき (オフライン、Asana に届かない、`--offline`、ほかの同期の最中で ErrPushBusy) は、記録だけを残して次の同期で取る (MUST)。CLI は標準エラー、MCP は `note`、TUI は一覧の注記で「まだ取得していません」と伝える。
根拠: sync/lazy.go (OpenProject); TestOpenProjectWhileBusy, TestTaskListUnfetchedProjectOffline, TestListTasksUnfetchedProjectOffline, TestTUIUnfetchedProjectOffline

#### Scenario: オフラインで開く
- **WHEN** `asagao task list --project 仕事 --offline` を実行する
- **THEN** Asana には聞かず、標準エラーに「まだ取得していません…次の同期で取得します」と出し、次の同期で仕事のタスクを取る

### Requirement: 未取得のプロジェクトを見せる
タスクが未取得のプロジェクトは、TUI のサイドバーで `◌`、`project list` で `[タスク未取得]`、MCP の `list_projects` で `unfetched: true` と示す (MUST)。キャッシュだけの検索 (プロジェクトの指定なし) は、参加している未取得のプロジェクトの数を添える (CLI は標準エラー、MCP は `note`)。`sync` は Asana へのリクエスト数を出す。
根拠: store/project_tasks.go (fetchedSQL, CountUnfetchedProjects); cli/lazy.go (noteUnfetched); cli/sync.go; TestProjectTaskStates, TestTaskListUnfetchedProjectOffline, TestListTasksUnfetchedProjectOffline, TestLazySyncFetchesProjectListOnly

#### Scenario: 検索
- **WHEN** 未取得のプロジェクトが 2 件ある状態で `asagao search 何か` を実行する
- **THEN** 標準エラーに「タスクをまだ取得していないプロジェクトが 2 件あり、そこは探していません」と出る

### Requirement: タスクの並びを取り込む
取り込みは、セクションの中のタスクの並びとサブタスクの並びを Asana の順で保存する (MUST)。プロジェクトを全部取ったときは返った順を、一部だけ取ったとき (Events、modified_since、完了済みの取得) は、取ったタスクのセクションを `GET /sections/{gid}/tasks` で取り直した順を、サブタスクは `GET /tasks/{gid}/subtasks` の順を使う。Events がサブタスクを挙げたら、その親のサブタスクを取り直す。
根拠: sync/lazy.go (pullProject, refreshSections, refreshParents, storeSubtasks, pullCompleted); store/order.go; TestPullKeepsAsanaOrder, TestPullCompletedTakeTheirPlace, TestOrderFromListings

#### Scenario: Events で並べ替えが届く
- **WHEN** 同じセクションの中でタスクが並べ替えられ、Events がそのタスクを挙げる
- **THEN** そのセクションの並びを取り直し、`list_tasks` と TUI がその順で並べる

### Requirement: 並びを取れないとき
セクションや親の並びが 404・403 なら、今の並びのまま同期を進める (MUST)。オフラインと 401 は、ほかの取得と同じく同期の失敗とし、Events の token を進めない。それ以外の失敗 (再試行しても続く 5xx・429、400 など) は同期を止めず、そのセクションや親を覚えておき、次の同期で取り直す。
根拠: sync/lazy.go (refreshSections, refreshParents, orderFailed); TestPullOrderGone, TestPullOrderFailsLater

#### Scenario: セクションが消えていた
- **WHEN** 並びを取り直すセクションが 404 を返す
- **THEN** 同期は成功し、そのセクションの並びは前のまま

#### Scenario: Asana が一時的に答えない
- **WHEN** 並びを取り直すセクションが 500 を返し続ける
- **THEN** 同期は成功して token が進み、次の同期でそのセクションを取り直す

### Requirement: 並びの分からないタスク
並びの分からないタスクは、分かるタスクのあとに、今までの順 (一覧は完了・期日・名前、サブタスクは作った順) で並べる (MUST)。一覧は、セクションで絞ったときは位置の順。プロジェクトで絞ったときは、位置の分かるタスクが 1 つでもあればセクションの順にまとめ、その中は位置の順。
根拠: store/read.go (ListTasks, GetTask); TestOrderUnknownKeepsOldOrder, TestOrderFromListings

#### Scenario: 並びが分からない
- **WHEN** #51 より前に取り込んだタスクを、全件の同期の前に一覧する
- **THEN** 今までの順 (完了・期日・名前) で並ぶ

### Requirement: 取り込みはローカルのデータに触らない
差分・全件の同期、Events、batch の 404/403、プロジェクトとワークスペースの片付け、セクションとコメントの入れ直しは、ローカルのデータ (`desk_*` の表) を消さず、書き換えない (MUST)。アカウントが変わって同期が止まったときも、ローカルはそのまま読み書きできる。
根拠: 実装で書く

#### Scenario: 全件の同期
- **WHEN** ローカルのプロジェクトとタスクがある store で、全件の同期をする
- **THEN** ローカルのプロジェクトとタスクは 1 件も減らず、中身も変わらない

#### Scenario: 別のアカウントでログインし直した
- **WHEN** 同期が `ErrAccountChanged` で止まる
- **THEN** ローカルのタスクは一覧に出て、作る・変えることができる

### Requirement: ローカルの gid で Asana に問い合わせない
sync の入口 (`FetchDetails`・`OpenProject`・`WantProject` など) は、`gid.IsServer` でない gid (`local:`・`desk:`) を問い合わせずに飛ばし、キャッシュの状態も書かない (MUST)。Asana のクライアントは、パスに `desk:` を含むリクエストを送らずにエラーにする。
根拠: 実装で書く

#### Scenario: TUI でローカルのプロジェクトを開く
- **WHEN** オンラインの TUI でローカルのプロジェクトとタスクを開く
- **THEN** 偽の Asana サーバーへのリクエストのどの URL にも `desk:` が出ず、`sync_state` に `desk:` のキーが増えない

### Requirement: 取り込むだけの同期は GitHub にも送らない
取り込むだけの同期 (`SyncOptions.PullOnly`、`--read-only` の MCP サーバーの同期を含む) は、Asana の未送信に加えて GitHub の未送信 (`github.set_field`・`github.create_*`) も送ってはならない (MUST NOT)。GitHub の未送信の数は `providers[].push.remaining` に出す。`--read-only` のサーバーでは、Asana につながらないときも GitHub に送らない。GitHub からの取り込みは今と同じに行う。
根拠: 実装で書く (design.md 1.2)

#### Scenario: read-only の sync で GitHub の欄の変更を送らない
- **WHEN** TUI で GitHub の Item の欄を変えた未送信の変更があり、`--read-only` の MCP サーバーで `sync` を呼ぶ
- **THEN** GitHub に書き込みの要求は届かず、変更は outbox に残り、`providers[].push.remaining` が 1 になる

### Requirement: CLI の取り込むだけの同期
`asagao sync --pull-only` は取り込むだけの同期をしなければならない (MUST)。Asana と GitHub の未送信の変更は送らずに outbox に残し、残った数が 1 つ以上なら、送らずに残したことと数を 1 行で出す。`--json` では `push.remaining` に出す。`--full` と一緒に使える。
根拠: 実装で書く (design.md 2 章)

#### Scenario: 取り込むだけ
- **WHEN** 未送信の変更が 2 つある状態で `asagao sync --pull-only` を動かす
- **THEN** 変更は送られずに残り、送らずに残した 2 つのことを 1 行で出し、Asana の変更は取り込まれる

### Requirement: TUI はほかのプロセスの Asana の変更に気づく
同期・送信・積む書き込み・Asana に直に作る操作・初期化が Asana のキャッシュを変えたら、store の Asana の版数 (`desk_meta.asana_rev`) を処理ごとに上げ (錠を取れた同期と送信は、失敗しても終わりに上げる)、上げたプロセスを同じトランザクションで残さなければならない (MUST)。TUI は 2 秒ごとにローカルの版数と一緒に 1 回で読み、前に見たあとにほかのプロセスが上げていたら、Asana につながずにサイドバー・一覧・開いている詳細・未送信の数を読み直す。自分のプロセスだけが上げた分では読み直さない (起動の最初の読みでは 1 回読み直す)。詳細を開いたときの 1 件の取得・リモート検索・GitHub の同期では上げない。
根拠: Issue #283 (design.md 2〜4 章)

#### Scenario: もう片方の TUI の同期
- **WHEN** 同じ store を開いた TUI A が同期し、Asana で期日が変わったタスクを取り込む
- **THEN** 同期していない TUI B の一覧に、2 秒ほどで新しい期日が出る

#### Scenario: 自分の同期では二重に読まない
- **WHEN** TUI A が自分で同期し、そのあいだにほかのプロセスが版数を上げない
- **THEN** TUI A は同期の終わりの読み直しだけをし、2 秒後の読みでは読み直さない

#### Scenario: MCP がオフラインで積んだ
- **WHEN** オフラインで、MCP の `update_task` がタスクを完了にして outbox に積む
- **THEN** TUI の一覧に 2 秒ほどで完了の印が出る

#### Scenario: ほかの同期が錠で飛ばされた
- **WHEN** 同期がほかのプロセスの錠のため何もせずに終わる
- **THEN** 版数は上がらない

### Requirement: 取り込みで変わった自分のタスクを記録する
同期の取り込み (`Puller.run`) で、担当が変わる前か後で自分のタスクの手元の行・所属・タグ・カスタムフィールドが変わったとき、または新しく入ったとき、取り込みと同じトランザクションで `asana_changes` に 1 行 (`task_changed`・`task_added`、変わった項目の名前) を残す (MUST)。担当が自分のタスクを Asana が無い・見せないと答えて手元から消したときは `task_removed` を残す。未送信の手元の変更があるだけ、送信のあとの読み直し、検索・1 件の取得・プロジェクトを開いた時の取得・完了済みの取り込み、全件の取り直しの片付けでは残さない。初めての同期では残さず、`task_added` は Asana の `modified_at` が前の同期より後のものだけ残す。名前・本文など Asana から来た文字列は持たない。残すのは新しい 1000 行で、番号は使い回さない。
根拠: Issue #279 (design-asana.md 2・3 章)

#### Scenario: ほかの人が自分のタスクの期日を変えた
- **WHEN** Asana で自分のタスクの期日が変わり、取り込むだけの同期をする
- **THEN** `asana_changes` に `op: "task_changed"`・`changed: ["due"]` の行が 1 行でき、もう一度同期しても増えない

#### Scenario: 自分の送信の跳ね返り
- **WHEN** 手元で期日を変えて送り、送信がその答えで手元を読み直してから取り込む
- **THEN** `asana_changes` に行はできない

### Requirement: 取りやめになった書き込みを記録する
Asana への書き込みが取りやめになって破棄の記録 (`discarded_changes`) に入るとき、同じトランザクションで `asana_changes` に `op: "write_dropped"` (`task_gid`・`write_kind`・`discard_id`) を残す (MUST)。初期化で消したもの・GitHub の分・アカウントの変更で一度に捨てたものは残さない。理由の文は持たない。
根拠: Issue #279 (design-asana.md 3 章)

#### Scenario: マイルストーンへの付け替えを取りやめた
- **WHEN** 開始日のあるタスクをマイルストーンにする変更を送り、Asana 側に開始日があるため種類の変更が取りやめになる
- **THEN** `write_dropped` の行ができ、その `discard_id` は `asagao outbox discarded --json` の `id` と同じ

### Requirement: 自分の送信を Asana の変更として記録しない
送信が手元の記録を終えるときと同じトランザクションで、そのタスクに手元の時刻 (`local_sent_at`) を残す (MUST)。取り込みで変わったのが Asana の `modified_at` だけで、前の取り込みのあとに自分が送っていたタスクは、`asana_changes` に記録しない。ただし、担当が (変わる前も後も) 自分でない並べたタスクは、`modified_at` が `local_sent_at` より 2 分を超えて新しければ `other` として記録する。
根拠: Issue #279 (design-asana.md 2・3 章)、Issue #319 (local-project-gids の design.md 5.1)

#### Scenario: 自分のコメントの跳ね返り
- **WHEN** MCP の `add_comment` で自分のタスクにコメントを送り、そのあと同期で取り込む
- **THEN** `asana_changes` に行はできない

#### Scenario: 窓口でコメントしたあとの相手の返事
- **WHEN** 並べた、ほかの人が担当のタスクに自分がコメントを送り、15 分後に相手が返事を書いてから、次の取り直しで取り込む
- **THEN** `changed: ["other"]` の行が 1 行できる

### Requirement: アカウントが変わったら変更の記録を消す
同期で前と違うアカウントを記録するとき、`asana_changes` の行を全部消す (MUST)。番号は続け、前の番号で読むと `gap` になる。
根拠: Issue #279 (design-asana.md 2 章)

#### Scenario: 別のアカウントでログインし直す
- **WHEN** 別のアカウントでログインし直して同期し、前の `next_after` で `asagao task changes` を呼ぶ
- **THEN** 前のアカウントのタスクの gid は返らず、`gap: true` が返る

### Requirement: Asana の変更の記録のサブタスクにプロジェクトを載せる
Asana の変更の記録 (`asana_changes`) の `task_added`・`task_changed`・`task_removed` で、タスクに所属が無い (サブタスク) ときは、キャッシュの親を 8 段までたどり、最初に所属を持つ祖先の所属を `project_gids` に載せる (MUST)。`write_dropped` の行も、同じたどり方で対象のタスクの所属を載せる。
根拠: Issue #292 (design.md 5.2)

#### Scenario: 自分のサブタスクが変わる
- **WHEN** プロジェクト `1201111111111` のタスクの下の、自分が担当のサブタスクを、ほかの人が完了にする
- **THEN** 次の取り込みで記録される `task_changed` の行の `project_gids` は `["1201111111111"]`

### Requirement: 参照したタスクのプロジェクトも同期する
同期するプロジェクトには、ローカルのプロジェクトに参照で並べた Asana のタスクの、最後に見た所属のプロジェクト (`desk_links.asana_projects`) を 50 まで入れなければならない (MUST)。キャッシュから消えても (初期化のあとも) 所属は残っているので取り直せる。参照が無くなり、開いた・お気に入りでないプロジェクトは外す。同期は `desk_links` を直に読まず、store のポートを通す。見つからない参照は同期のたびに 20 件まで gid で取り直す。
根拠: Issue #313 (design.md 7 章)

#### Scenario: 未取得のプロジェクトのタスクを並べる
- **WHEN** 未取得のプロジェクト p1 のタスクをローカルのプロジェクトに並べてから同期する
- **THEN** p1 のタスクを取り、次からは差分で取り込み、全件の同期の片付けでそのタスクを消さない

#### Scenario: 初期化のあと
- **WHEN** 参照のある store でキャッシュを初期化してから同期する
- **THEN** 参照したタスクのプロジェクトを取り、参照は「見つからない」から元の行に戻る

### Requirement: 参照で並べたタスクの変更も記録する
担当が自分でなくても、変わる前か後で、そのタスクか親のどれか (自分を入れて 8 段まで) がローカルのプロジェクトに参照で並べてあれば、同期の取り込みで変わったときに `task_changed` を、Asana が無い・見せないと答えて手元から消したときに `task_removed` を、自分のタスクと同じ決まりで `asana_changes` に残す (MUST)。手元に無かったものが入ったときの `task_added` は自分のタスクだけにする。
根拠: Issue #319 (local-project-gids の design.md 5 章)

#### Scenario: 並べた、担当がほかの人のタスクが完了になった
- **WHEN** ほかの人が担当のタスクをローカルのプロジェクト `desk:0b1c…` に並べてあり、Asana で完了になってから同期する
- **THEN** `op: "task_changed"`・`changed: ["completed"]`・`local_project_gids: ["desk:0b1c…"]` の行が 1 行でき、もう一度同期しても増えない

#### Scenario: 並べていない、担当がほかの人のタスク
- **WHEN** どこにも並べていない、ほかの人が担当のタスクが変わってから同期する
- **THEN** `asana_changes` に行はできない

#### Scenario: 並べた他人のタスクを取り直す
- **WHEN** 並べた、ほかの人が担当のタスクがキャッシュから片付けられ、次の同期が gid で取り直す
- **THEN** `asana_changes` に行はできない

### Requirement: Asana の変更の記録に並べた先のローカルのプロジェクトを載せる
`asana_changes` のどの種類の行にも、記録した時点で、対象のタスクと親 (自分を入れて 8 段まで) が参照で並べてあるローカルのプロジェクトの gid を全部 `local_project_gids` に残す (MUST)。1 つも無ければ項目を出さない。担当が自分でないタスクの `task_changed`・`task_removed` には必ず付く。`task_removed` は消す前に決める。`task_changed` は、変わる前と後の両方の並べた先を合わせる。あとで並べた・外したことで行は変わらず、`project_gids` の中身も変えない。この項目を Asana に送ってはならない (MUST NOT)。
根拠: Issue #319 (local-project-gids の design.md 3・4・5 章)

#### Scenario: 2 つの窓口に並べたタスク
- **WHEN** 自分のタスクを `desk:0b1c…` と `desk:1c2d…` に並べてあり、期日が変わってから同期する
- **THEN** 行の `local_project_gids` は両方を持ち、`project_gids` は Asana のプロジェクトだけのまま

#### Scenario: 並べたタスクのサブタスク
- **WHEN** 並べたタスクの Asana のサブタスク (担当はほかの人) が完了になってから同期する
- **THEN** サブタスクの `task_changed` の行ができ、親の並べた先が `local_project_gids` に入る

#### Scenario: あとで外す
- **WHEN** 行ができたあとで、そのタスクの参照を外す
- **THEN** できている行の `local_project_gids` は変わらない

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

### Requirement: 進みの止まった通信は打ち切る
Asana への要求とトークンの取得・更新は、進みが 60 秒止まったら打ち切り、接続のエラーとして扱う (MUST)。進みとは、要求の本文の次の部分を送り出すこと、送り終えたあとに応答が始まること、応答の本文の次の部分が届くこと。送り出した本文のうち回線に残りうる分 (4 MiB まで) には、毎秒 32 KiB で運べるだけの時間を足す。要求全体の時間には上限を付けない (MUST NOT)。打ち切ったあとは送信のロックを放し、次の同期を始められる。打ち切った要求は、クライアントの中では送り直さない。
根拠: internal/netlimit/netlimit.go; TestNoAnswer, TestAnswerStops, TestSlowUpload, TestUploadStops, TestSilentAsanaIsGivenUpOn

#### Scenario: 応答が来ない
- **WHEN** Asana が接続を保ったまま、60 秒のあいだ何も返さない
- **THEN** 同期は接続のエラーで終わり、次の同期を始められる

#### Scenario: 遅い回線で大きな添付を送る
- **WHEN** 添付の送信に 60 秒より長くかかるが、送り続けている
- **THEN** 打ち切らずに送り終える

### Requirement: 消すタスクの名前は、まだ指すものがあれば残す
依存でつながったタスクと、承認の送り済みの行があるタスクは、キャッシュから消す前に `task_refs` に名前と状態を写す (MUST)。承認の表示は、キャッシュに無いタスクの名前をここから補う。
根拠: Issue #393; store/write.go (`stillNamed`), outbox.go (`queryOps`), approvals.go (`targetName`); TestApprovalNamesATaskThatWent, TestApprovalShowsTheSentEntryOfAGoneTask, TestOpenDependenciesAfterPrune

#### Scenario: 消えたタスクの送り済みの行を見る
- **WHEN** 一部が送り済みで残りが断られた承認を、送り済みの行のタスクが消えたあとに開く
- **THEN** 送り済みの行はタスクの名前と一緒に出て、承認し直すことも捨てることもできる

## 未確認

- カスタムフィールドの記録 `custom_fields:<gid>` の時刻は、Asana の時計ではなく PC の時計 (sync.go:438)。意図したものか。

## テストで確かめていない振る舞い (コードから読める)

- catch-up の push が失敗したとき、Events の token・`last_full_sync`・`last_poll` は保存済みで、`last_sync` だけ保存されない (sync.go:375-403)。
- 412 のあと全件で取り直しても、飛ばしていた間に消されたタスクやプロジェクトから外されたタスクは、次の全件の同期 (`PruneTasks`) までキャッシュに残る (#225 の範囲外)。
- token のないプロジェクトの Events が 412 以外で失敗したとき、全件ではなく `modified_since` で取る (events.go:61-68 で `fresh` にならない; sync.go:270-277)。
- `TestRunUnauthorizedDuringPull` は、`Me` のあとのどこかの取得で 401 になると、`Run` が 401 のエラーを返すことだけを確かめている。キャッシュが変わらないことは見ていない。

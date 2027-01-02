# outbox-push (送信待ちの操作・送信・照合)

## Purpose

ローカルの変更を outbox (送信待ちの操作) に積み、Asana に送り (push)、送れたか分からないときに Asana を見て照合する振る舞いの基準。操作の種類、ローカル gid、畳み込みの規則、送る順番、結果ごとの扱い、再送してよいかの判断、照合、状態の移り変わり (Issue #387)、利用者による解決、選んだ変更と先に要るものだけを送ること (Issue #331)、捨てた・取りやめた・ローカルに戻した変更の知らせ分けを書く。ローカルに何を戻すかは local-tasks が扱う。GitHub に固有の送り方は github-write が扱う。コンテキストは「送信待ち」と「同期」(docs/design/context-map.md)。今の実装は `internal/domain/outbox` (state.go・moves.go: 状態と移り変わりの表)、`internal/store` (outbox.go、outbox_states.go、outbox_move.go、outbox_send.go、task_edit.go、tags.go、relations.go、customfields.go、dependencies.go、sections.go、projects.go、notifications.go、results.go、discard*.go) と `internal/sync` (push.go、push_entry.go、withdrawal.go、batch.go、reconcile.go)、`internal/app/outbox.go` (利用者による解決)、`internal/domain/outbox/needs.go`・`internal/app/sendonly.go` (選んだものだけ送る)。

## Requirements

### Requirement: 操作の種類
outbox の操作の種類は 37 個で、そのうちタスク (とコメント・添付・時間記録) への操作は次の 23 個 (MUST): `update_task`、`create_task`、`add_comment`、`update_story`、`delete_story`、`move_task`、`delete_task`、`set_parent`、`add_follower`、`remove_follower`、`add_project`、`remove_project`、`duplicate_task`、`upload_attachment`、`delete_attachment`、`set_custom_field`、`add_tag`、`remove_tag`、`add_dependency`、`remove_dependency`、`add_time_entry`、`update_time_entry`、`delete_time_entry`。
根拠: internal/domain/outbox/outbox.go (種類の定数。store の Op* はその別名)

#### Scenario: タスクにタグを付ける
- **WHEN** 既にあるタグをタスクに付ける
- **THEN** `add_tag` の操作が積まれ、payload に `tag`・`tag_name`・`workspace` が入る

### Requirement: タスク以外への操作の種類
タスク以外 (マイタスクのセクション・セクション・タグ・状況報告・通知・プロジェクト・カスタムフィールド) への操作の種類は次の 14 個 (MUST): `move_my_section`、`rename_section`、`create_section`、`delete_section`、`insert_section`、`update_tag`、`delete_tag`、`create_status`、`mark_notification`、`update_project`、`update_project_brief`、`create_enum_option`、`add_custom_field_setting`、`remove_custom_field_setting`。
根拠: internal/domain/outbox/outbox.go (種類の定数。store の Op* はその別名)

#### Scenario: 選択肢を足す
- **WHEN** 選択式のフィールドに無い選択肢「低」を足す
- **THEN** `create_enum_option` の操作が積まれ、`task_gid` は選択肢のローカル gid、payload に `field`・`field_name`・`name` が入る

### Requirement: 操作の状態
操作の状態は `pending`・`sending`・`conflict`・`failed`・`awaiting_approval`・`sent` の 6 つ (MUST)。`awaiting_approval` は承認を待つ行、`sent` は届いた承認の行だけが持ち、承認が終わるまで残る。ほかに「自動確認中」の印 `verify` と、`sent_at`・`last_sent_at`・`attempts` を持つ。`sending` は未送信の数に入れ、承認の行は入れない。
根拠: internal/domain/outbox (状態の定数と移り変わりの表)、Issue #387 (design-state.md)

#### Scenario: タスク名を変える
- **WHEN** 送っていないタスクの名前を変える
- **THEN** `update_task` の操作が `pending` で積まれ、payload に `name`、base に元の名前が入る

### Requirement: ローカル gid
オフラインで作ったもの (タスク・コメント・複製・添付・status update・新しいタグ) には、`local:` と 16 桁の 16 進数 (crypto/rand の 8 バイト) のローカル gid を付ける (MUST)。判定は `store.IsLocalGID` で行う。作成が送れたら、タスクのローカル gid をキャッシュの表と outbox の `task_gid` で本物の gid に書き換え、`sync_state` に `gid:<local>` → 本物 を記録する。payload の中のローカル gid は書き換えず、送るときに記録から引く。
根拠: outbox.go:40-44, :602-682, :1004-1008; internal/sync/push.go:742, :838, :867, :896-901; TestPushSubtaskOfOfflineParent, TestReplaceLocalTaskGIDMovesCustomFields

#### Scenario: オフラインで親と子を作る
- **WHEN** オフラインで親タスクと、そのサブタスクを作ってから同期する
- **THEN** 親が先に作られ、子の `parent` は記録した本物の gid で送られる

### Requirement: 未送信の作成への畳み込み
一度も送っていない (`verify` なし、`sent_at` 空、`attempts` 0、`pending`) 作成があるタスクへの変更は、作成の payload に畳み込み、別の操作を積まない (MUST)。作成が送信中・送信済みで確認中・失敗のときは、別の `update_task` を積む。
根拠: outbox.go:102-114, :888-922; TestOfflineCreateCommentAndComplete, TestEditLocalTaskWhileItsCreateIsSendingOrFailed

#### Scenario: オフラインで作って完了にする
- **WHEN** オフラインでタスクを作り、そのまま完了にする
- **THEN** outbox は `create_task` の 1 件だけで、payload に `completed` が入る

### Requirement: 更新の畳み込みと取り消し
タスクの更新は、`pending` か `conflict` の一番新しい `update_task` に合わせる (MUST)。`sending` の操作には触らず、新しい操作を積む。base は欄ごとに最初の 1 回だけ取る。新しい値が base と同じなら、その欄を外す。欄がなくなった操作は消し、競合する欄がなくなった `conflict` は `pending` に戻す。
根拠: outbox.go:139-162, :925-936; TestLocalUpdateMergesAndReverts, TestEditWhileSendingQueuesNewEntry, TestEditRevertingConflictedFieldClearsConflict

#### Scenario: 名前を変えて元に戻す
- **WHEN** タスク名を変え、送る前に元の名前に戻す
- **THEN** outbox からその操作が消える

#### Scenario: 送信中に編集する
- **WHEN** `update_task` が `sending` の間に同じタスクを編集する
- **THEN** 新しい `update_task` が積まれ、その base は今のローカルの値になる

### Requirement: ほかの操作の畳み込みと打ち消し
移動・セクション名・カスタムフィールド・通知の既読も、元の値に戻したら操作を消す (MUST)。逆向きの未送信の操作 (タグ・フォロワー・プロジェクト・依存の追加と削除) は、積まずに打ち消し合う。ローカル gid のタスクの複製・依存・プロジェクトの変更は断る。
根拠: outbox.go:169-225; sections.go:19-57; customfields.go:673-749; notifications.go:350-361; tags.go:79-104; relations.go:54-66, :182; dependencies.go:147, :184-191; TestMoveTask, TestRenameSection, TestSetCustomFieldQueuesMergesAndReverts

#### Scenario: 元のセクションに戻す
- **WHEN** タスクを別のセクションに移し、送る前に元のセクションに戻す
- **THEN** `move_task` の操作が消える

### Requirement: 更新の検証
`UpdateTaskLocal` は、欄の名前が許可した一覧 (`completed`・`name`・`notes`・`html_notes`・`due_on`・`assignee`・`liked`・`resource_subtype`・`approval_status`・`custom_type`・`custom_type_status_option`) にあり、型と値が正しいときだけ積む (MUST)。名前は空にできない。`approval_status` は、種類が `approval` のタスクにだけ設定でき、断ったときは何も積まない。
根拠: outbox.go:93-101, :705-743; TestApprovalStatusAndType, TestApprovalOnlyForApprovalTasks

#### Scenario: 普通のタスクに承認の状態を付ける
- **WHEN** `default_task` のタスクに `approval_status` を設定する
- **THEN** エラーになり、outbox もキャッシュも変わらない

### Requirement: カスタムの種類の検証
`custom_type` と `custom_type_status_option` (#59) は `resource_subtype` が `custom` のタスクにだけ設定でき、`custom` には種類が要る (MUST)。ステータスはそのタスクの (同じ変更で変える種類があればその) 種類のものだけ。断ったときは何も積まない。
根拠: domain/task/fields.go (CheckCustomType); store/customtypes.go (customTypeChanges); TestCheckCustomType, TestCustomTypeNeedsCustomSubtype

#### Scenario: ほかの種類のステータス
- **WHEN** 種類「バグ」のタスクに、種類「依頼」のステータスを設定する
- **THEN** エラーになり、outbox もキャッシュも変わらない

### Requirement: 送る順番と排他
push は `<db>.push.lock` を取り、アカウントが記録と同じことを確かめてから、中断された操作を戻し、操作を積んだ順 (id の順) に送る (MUST)。送る前に操作を読み直す。作成がまだのローカル gid に向けた操作は飛ばして `pending` のまま残す。送り終えたら、その間に積まれた操作をもう 1 回だけ送る。続く操作は、要件「まとめて送る」のとおり `POST /batch` にまとめることがある。通知の既読は別に、50 件まで 1 回で送る。
根拠: internal/sync/push.go:89-210, :327-349; store/outbox.go:363-383; sync/inbox.go:170-225; TestPushSkipsWhileAnotherProcessPushes, TestPushDoesNotDropWhenAccountChanged, TestPushChildWaitsForFailedParentCreate, TestPushSendsChangesQueuedMeanwhile

#### Scenario: 親の作成が失敗している
- **WHEN** 親タスクの作成が `failed` で、子の作成が積まれている
- **THEN** 子は送らず `pending` のまま残る

### Requirement: まとめて送る
Asana にもうあるタスクだけを変える操作 (更新・カスタムフィールド・セクションへの移動・タグ・フォロワー・プロジェクト・依存の追加と外し) が列で続くときは、10 件まで 1 回の `POST /batch` にまとめて送る (MUST)。1 つのまとまりに同じタスクへの操作を 2 つ入れない。作成・コメント・添付・状況報告・先に照合する操作・ローカル gid に向けた操作は、まとめずに 1 件ずつ送る。各リクエストの答えは、その操作を 1 件で送ったときと同じに扱う。batch 全体が失敗したら、各操作がそれぞれその失敗にあったものとして扱い、Asana が batch を断ったか答えが読めなければ 1 件ずつ送り直す。
根拠: sync/batch.go; sync/push.go (pushBatch); TestPushBatchesUpdatesOfManyTasks, TestPushBatchKeepsOrder, TestPushBatchPerRequestResults, TestPushBatchFails

#### Scenario: 多くのタスクを完了にする
- **WHEN** Asana にある 12 個のタスクを続けて完了にして push する
- **THEN** 書き込みは 10 件と 2 件の `POST /batch` で送られ (送る前の照合の読み取りも batch でまとめる)、12 件とも送れたことになる

### Requirement: 1 回の push の上限
1 回の push で、1 つの操作に使う手順は 4 回まで、自動確認中の操作の照合は 1 回までにする (MUST)。残りは次の push で行う。
根拠: push.go:185-225, :327-328

#### Scenario: 照合のあと再送して、また 5xx
- **WHEN** 照合で見つからずに再送し、その再送も 5xx になる
- **THEN** 同じ push ではもう照合せず、自動確認中のまま次の push に残す

### Requirement: 作成が成功したときの記録
作成 (タスク・複製・コメント・添付・status update・タグ) が成功したら、送った記録・ローカル gid の書き換え・キャッシュの反映・操作の削除を、`Complete*` の 1 つのトランザクションで行う (MUST)。セクション付きのタスクの作成は、同じ行を `pending` の `move_task` に変えて、すぐに送る。送れなければ、そのまま積んでおく。
根拠: store/outbox_send.go:13-18, :165-210; push.go:756-769; TestPushCreateRetriesFailedSectionMove, TestPushFoundCreateMovesToSectionAtOnce

#### Scenario: セクション付きで作る
- **WHEN** セクションを指定したタスクの作成を送り、セクションへの移動が失敗する
- **THEN** タスクは作られ、同じ操作が `move_task` として残る

### Requirement: 作成以外が成功したときの記録
更新・カスタムフィールド・移動・セクション名などが成功したら、先に `CompleteOp` で操作を消す (MUST)。キャッシュへの反映は、そのあとに別に行い、失敗してもエラーにしない (次の同期で直る)。`CompleteOp` が失敗したときは、送ったが記録できなかったものとして照合に回す。
根拠: push.go:56-68, :656-659, :699-702, :804-809, :826-829

#### Scenario: 名前の変更が送れた
- **WHEN** `update_task` が成功する
- **THEN** 操作が消え、そのあと Asana の応答でキャッシュのタスクを書き直す

### Requirement: 競合の判断
`update_task` を送る前に Asana のタスクを取り、payload の欄ごとに、Asana の値が base ともローカルの値とも違えば競合にする (MUST)。`html_notes` は比べない (`notes` で比べる)。取れなかった欄 (Partial) は比べない。比べるときは、両方を termsafe に通す。競合なら送らず `conflict` にする。
根拠: push.go:627-651, :976-978; TestPushConflictThenKeepLocal, TestPushServerAlreadyHasLocalValue, TestPushWithControlCharactersOnServer

#### Scenario: Asana がすでにローカルの値
- **WHEN** Asana のタスク名が、ローカルで変えた名前と同じになっている
- **THEN** 競合にせず送る

### Requirement: 404 の扱い
404 なら、まずアカウントをもう一度確かめ、確かめられないか違えば何も捨てない (MUST)。同じなら対象を確かめ、タスクが消えていれば、そのタスクとサブタスクと、それらの操作を捨てて記録する (1 回の push で 5 件まで)。タスクが残っていれば、その操作だけを捨てる。消えたタスクの下へほかのタスクを移す操作も、元の親に戻して捨て、記録する。
根拠: push.go:451-533; TestPushDropsChangesToDeletedTask, TestPushDropsOnlyChangeWhoseTargetIsGone, TestPushDoesNotDropWhenAccountChanged, TestPushLimitsDroppedTasksPerPush

#### Scenario: 対象のタスクが消えていた
- **WHEN** 更新を送って 404 になり、確かめるとタスクが Asana から消えている
- **THEN** そのタスクとサブタスクと、それらの操作を消し、捨てた変更として記録する

#### Scenario: 依存の相手だけが見えない
- **WHEN** `add_dependency` が 404 になり、タスク自体は Asana にある
- **THEN** その操作だけを捨てる

### Requirement: 404 以外の応答の扱い
通知の既読の 403 は、既読と未読の変更をすべて捨て、書き込みが禁じられている印を立てる (MUST)。ほかの 4xx は `failed` にして続ける。5xx は自動確認中にし、合わせて 5 回で `failed` にする。429 と 401 は `pending` に戻して止める。
根拠: push.go:291-434; sync/inbox.go:193-202; TestMarkReadForbiddenDropsWithoutFailures, TestPushRejectionsAreNotDropped, TestPushGivesUpAfterMaxSendAttempts, TestPushRateLimitedKeepsQueue, TestPushUnauthorizedKeepsEverything

#### Scenario: 429 が返る
- **WHEN** 送った操作に Asana が 429 を返す
- **THEN** 操作は `pending` に戻り、push はそこで止まる

### Requirement: 接続のエラーの扱い
接続のエラーでは、届いていないと分かれば (接続できない、DNS、ログインしていない、トークンの更新の失敗) `pending` に戻して試した回数を戻す (MUST)。それ以外は、再送してよい操作なら `pending`、再送してはいけない操作なら自動確認中にする。どちらも push はそこで止める。ただし、答えが途中で切れた操作が次の push でもまた切れたら、その操作とそれを待つ操作 (依存・追い越せない順番・同じ承認) だけを残し、残りを送る (MUST)。
根拠: push.go:392-405, :419-425, :605-625; push_cut.go; TestPushOfflineKeepsQueue, TestPushConnectionDroppedDuringCreate, TestPushOfflineDoesNotCountAttempts, TestPushStalledWriteIsVerified

#### Scenario: オフラインで送る
- **WHEN** 接続できない状態で push する
- **THEN** 操作は `pending` のまま残り、`attempts` は増えない (TestPushOfflineDoesNotCountAttempts)

#### Scenario: 答えの本文の途中で接続が切れた
- **WHEN** 項目の変更か、その前の先読みの答えが、本文の途中で切れる
- **THEN** つながらなかったときと同じに扱い、変更は失敗にならずに残り、次の push で送り直す (作成とコメントは照合してから)

#### Scenario: 同じ操作の答えが毎回途中で切れる
- **WHEN** ある変更の答えが続けて 2 回の push で途中で切れ、後ろに別のタスクの変更が積まれている
- **THEN** 2 回目の push は、その変更とそれを待つ操作を残し、別のタスクの変更を送る (TestAnswerAlwaysCutLeavesTheOthers)

#### Scenario: 作成のあとに接続が切れた
- **WHEN** `create_task` を送ったあと、応答の前に接続が切れる
- **THEN** 再送せず自動確認中にする

#### Scenario: 作成の応答が来ないので打ち切った
- **WHEN** `create_task` を送ったあと、応答が来ないまま時間切れになる
- **THEN** 自動確認中にし、次の push で Asana を見て、届いていれば送り直さない (TestPushStalledWriteIsVerified)

### Requirement: 自分のコメントだけを変える
コメントの編集と削除は、自分 (`created_by` がログイン中の利用者) のコメントだけを受け付ける (MUST, #34)。ほかの人のコメント、活動の記録、同期の前 (自分が分からない) は断り、何も積まない。編集は `update_story` (payload に `story`・`text`・`html_text`、base に元の本文)、削除は `delete_story`、添付の削除は `delete_attachment` を積む。削除の base には消した行の全体を入れ、`task_gid` にはタスクを入れる。同じコメントの未送信の編集は 1 つにまとめ、Asana の本文に戻したら操作を消す。破棄すると、編集は元の本文に、削除は消したものを元に戻す。
根拠: store/comment_edits.go; TestEditCommentLocal, TestEditCommentNeedsMe, TestReplaceStoriesKeepsQueuedEdits, TestDeleteAttachmentLocal

#### Scenario: ほかの人のコメントを直す
- **WHEN** ほかの人が書いたコメントを編集しようとする
- **THEN** 「自分のコメントだけを編集・削除できます」のエラーになり、outbox に何も積まない

### Requirement: 送る前のコメントと添付への変更
一度も送っていないコメント (`add_comment`) の編集は、その payload の書き換えにし、削除は `add_comment` ごと捨てる (MUST, #34)。未送信の添付の削除も `upload_attachment` を捨てる。作成が送信中・確認中・失敗のときは、ローカル gid のまま操作を積み、作成が送れるまで送らずに待つ。送れたら `story:` / `att:` の記録から本物の gid を引く。作成を捨てたら、待っていた操作も捨てる。
根拠: store/comment_edits.go; sync/push.go (waitsForCreate); TestEditUnsentComment, TestEditCommentBeingSent, TestDiscardCommentDropsItsEdits, TestDeleteAttachmentBeingUploaded, TestPushEditWaitsForComment

#### Scenario: 送る前のコメントを直す
- **WHEN** オフラインで書いたコメントを、送る前に書き直す
- **THEN** outbox は `add_comment` の 1 件のままで、payload の本文が新しい本文になる

### Requirement: 消した添付のファイルは残さない
添付を削除したら、ダウンロード済みのファイルと、まだ送っていない添付のコピーを、送る前でもすぐに消す (MUST, #34)。利用者が選んだ元のファイルには触らない。送信中・確認中の添付のコピーだけは、送り直しに要るので残し、削除を送れたあとに消す。削除を破棄して添付を元に戻したときは、ファイルなしで戻し、開くときにもう一度ダウンロードする。
根拠: store/comment_edits.go (DeleteAttachmentLocal); sync/push_comments.go (pushDeleteItem); TestDeleteAttachmentLocal, TestDeleteAttachmentBeingUploaded, TestPushDeleteRemovesUploadCopy

#### Scenario: ダウンロードした添付を消す
- **WHEN** 開いたことのある (ダウンロード済みの) 添付を、オフラインで削除する
- **THEN** そのファイルはすぐに消え、outbox に `delete_attachment` が積まれる

### Requirement: コメントと添付の変更の送り方
編集 (PUT /stories) と削除 (DELETE) は何度送っても同じなので、届いたか分からなければ照合せずに再送する (MUST, #34)。削除の 404 は「もう消えている」ので、済んだものとして消し、捨てた変更としては記録しない。編集の 404 は、ほかの操作と同じく捨てて記録する。
根拠: sync/push_comments.go (pushUpdateStory, pushDeleteItem); TestPushEditAndDeleteComment, TestPushDeleteGoneIsDone, TestStoryEditsSafeToResend

#### Scenario: もう消えているコメントを削除する
- **WHEN** `delete_story` を送って 404 が返る
- **THEN** 操作は済んだものとして消え、失敗にも捨てた変更にもならない

### Requirement: 再送してよいかの判断
作成 (`create_task`・`duplicate_task`・`add_comment`・`upload_attachment`・`create_status`) は、届いたか分からないまま再送しない (MUST)。`add_tag` は、タグがローカルでまだ記録がないときだけ再送しない。それ以外は再送してよい。途中で止まった (`sending` のまま残った) 操作は `pending` に戻し、再送してはいけないものは自動確認中にする。
根拠: store/outbox_send.go:97-162; TestPushRecoversInterruptedCreate, TestPushRecoversInterruptedComment, TestPushNewTag5xx

#### Scenario: 作成の途中でプロセスが落ちた
- **WHEN** `create_task` が `sending` のままプロセスが終わり、次の push が始まる
- **THEN** その操作は自動確認中になり、送る前に Asana を見て照合する

### Requirement: 照合は Asana を見て自動で決める
自動確認中の作成は、Asana の時計で「最初に送った時刻 − 2 分」からあとのものを探す (MUST)。見つかったものが 1 件なら記録して再送しない。0 件なら、最後に送ってから 1 分 (複製は 5 分) たつまで待ち、そのあと再送する。2 件以上か、探す場所がないときは `failed` にして利用者に知らせる。何を同じとみなすかは、次の要件のとおり操作の種類ごとに違う。
根拠: internal/sync/reconcile.go:57-311; push.go:224-276; TestPushCreate5xxButCreatedIsNotResent, TestPushCreate5xxNotCreatedWaitsThenResendsOnce, TestPushSameNameCreatesAreNotMerged, TestPushCreateAmbiguousAsksUser, TestPushCreate5xxWithPCClockFarAhead

#### Scenario: 5xx だったが作られていた
- **WHEN** `create_task` が 5xx を返したが、Asana には作られている
- **THEN** 見つけたタスクを記録し、もう一度は作らない

#### Scenario: まだ反映されていないかもしれない
- **WHEN** 照合で見つからず、最後に送ってから 1 分たっていない
- **THEN** 「Asana への反映を待っています」として次の同期で確かめ直す

#### Scenario: 照合の途中でオフラインになった
- **WHEN** 照合の問い合わせが接続のエラーになる
- **THEN** 自動確認中のまま残し、次の push で確かめ直す (TestPushCreateVerifyOfflineRetriesOnNextPush)

### Requirement: 照合で同じとみなす条件
`create_task` は、親・プロジェクト・担当者の順に探す場所を決め、名前・作った人 (分からなければ問わない)・期日・担当・説明が同じで、ほかの操作がまだ使っていないものを同じとみなす (MUST)。`duplicate_task` は、元のタスクのある場所で、同じ名前で元のタスクでなく、作った人が自分 (分からなければ問わない) のもの。コメントは、自分のコメントで、文字と数字が同じもの (絵文字だけなら完全に同じもの)。`add_tag` は、ワークスペースに同じ名前のタグがあれば、誰が作ったかを問わずそれを使う。
根拠: reconcile.go:91-264; TestPushSameNameCreatesAreNotMerged, TestPushCreateIgnoresSameNameWithOtherFields, TestPushRichComment5xxButCreated, TestPushEmojiCommentMatchesExactly, TestPushNewTag5xx, TestLostDuplicateIsNotAColleagues

#### Scenario: 同じ名前で期日の違うタスク
- **WHEN** 照合で、同じ名前だが期日の違うタスクが見つかる
- **THEN** 同じとみなさない

#### Scenario: 同じ名前のファイルを、ほかの人が付けている
- **WHEN** `upload_attachment` の照合で、送ったあとに付いた同じ名前のファイルがあるが、大きさが手元のものと違う (Asana は、だれが付けたかを答えない)
- **THEN** 同じとみなさず、見つからなければ送り直す。大きさも同じか、Asana が大きさを答えないものは、同じとみなす (TestLostUploadIsNotAFileOfAnotherSize)

#### Scenario: 複製と同じ名前のタスクを、ほかの人だけが作っている
- **WHEN** `duplicate_task` の照合で、自分の作ったものがなく、ほかの人が作った同じ名前のタスクがある (複製を Asana がだれの作成とするかは確かめられていない)
- **THEN** 反映を待つ 5 分のあいだは自動確認中のまま残し、過ぎても同じなら、そのタスクに決めず、送り直さず、`failed` にして利用者に任せる (TestLostDuplicateIsNotAColleagues)

### Requirement: 利用者による解決
TUI・CLI・MCP の解決は `app.Outbox.Resolve` を通す (MUST)。`keep_local` と `keep_remote` は `conflict` だけ、`retry` は `failed` だけ、`discard` はどの状態でもできる。`sending` の操作は断る。`retry` は試した回数を 0 に戻し、Asana を確かめずに `pending` にする。捨てた操作はローカルで元に戻し (作成ならサブタスクごと消す。ローカルから上げた作成は木ごと戻す: local-tasks)、取り直す対象のタスクを返す。
根拠: internal/app/outbox.go ((*Outbox).Resolve); store/outbox.go:435-595; TestResolveStateRules, TestResolveRefusesSending, TestRetryResetsAttempts, TestDiscardOpByKind

#### Scenario: 送信中の操作を捨てようとする
- **WHEN** `sending` の操作に `discard` を指示する
- **THEN** `ErrOpSending` で断り、何も変えない

### Requirement: 自動で捨てた変更を残す
自動で捨てた変更は、要約・理由・payload ごと `discarded_changes` に記録し、利用者に 1 回だけ知らせる (MUST)。一覧では、知らせたかどうかを問わず新しい順に出す。
根拠: store/discard.go (recordDiscard); store/discard_list.go; TestDroppedChangeKeepsPayload, TestRecentDiscards

#### Scenario: 消えたタスクへの変更を捨てた
- **WHEN** push が、Asana で消えたタスクへの変更を捨てる
- **THEN** 次に入り口が結果を出すとき、捨てたことを 1 回だけ知らせる

### Requirement: 取りやめた変更は削除と分けて理由付きで知らせる
取りやめたもの (マイルストーンへの変更・開始日・カスタムタイプ、削除、作成を断られた親への移動) は、「Asana で削除されたもの」とは別の見出しで知らせ、行に理由を出す (MUST, #285)。`outbox discarded` の文の出力と MCP の note でも、削除と分ける。見分けは、payload が開始日だけ、または種類とカスタムタイプだけの `update_task`・`update_project` か、`delete_task` で、理由がコードでも削除の文でもないこと。`set_parent` は、移した先の親か、動かしたタスク自身を作れなかった理由のものだけ。
根拠: readmodel/discard.go (Withdrawn、DeletedInAsana); ui/format/format.go (DiscardGroup、DiscardLine); mcpserver/server.go; TestDiscardWithdrawnHeadingAndReason, TestDiscardWithdrawnExcludes

#### Scenario: マイルストーンへの変更を取りやめた
- **WHEN** Asana でタスクに開始日が付いていたので、push がマイルストーンへの変更を送らずに取りやめる
- **THEN** sync のあとの知らせは取りやめの見出しの下に出し、行のかっこに理由を出す。「Asana で削除されたもの」の見出しには出さない

#### Scenario: 移した先のタスクを Asana が受け付けない
- **WHEN** 送信待ちのローカルのタスクの下へ Asana のタスクを移し、そのあと親の作成が 400 で断られる
- **THEN** 移したタスクは元の場所に戻り、その `set_parent` も捨てた変更に記録して、取りやめの見出しの下に理由付きで出す (TestRejectedSendTellsTheMovesUnderIt)

### Requirement: 捨てた理由と要約には表示の文言を保存しない
捨てた理由は、初期化で消したものはコード `reset` (`readmodel.DiscardReasonReset`)、ローカルに戻した作成は `rejected` (断られた)・`cancelled` (取り消した)、それ以外は Asana の応答を述べる文で保存する (MUST)。表示の文言は保存せず、#82 より前の日本語の文はマイグレーションで `reset` にする。CLI と MCP は `reason` を保存したまま返す。要約は `Store.SetDescribeChange` で渡された説明で記録し、なければ空にして、表示のときに種類と payload から作る。
根拠: store/schema.go (最後のマイグレーション); readmodel/discard.go (DiscardReasonReset、IsReset); TestMigrateResetReasonToCode, TestResetDiscardReasonAndSummary, TestOpenStoreDescribesDroppedChanges

#### Scenario: 初期化で変更を捨てた
- **WHEN** outbox を初期化して、送っていない変更を捨てる
- **THEN** `outbox discarded --json`・書き込みの `--json` の `discarded`・MCP の `discarded` で、`reason` は `reset` になる

### Requirement: 送った記録は使われている間残す
ローカル gid と本物の gid の対応 (`gid:`・`story:`・`att:`・`status:`・`tag:`) は、outbox のどこか (状態を問わず、payload と base の文字列の中も) か、キャッシュの行がそのローカル gid を使っている間は残す (MUST)。その接頭辞を使う種類の作成が outbox にある間も残す。要らないと最初に分かったときに印を付け、そこから 30 日たったら消す。消すかどうかは読み取りのトランザクションで決め、変えるものがあるときだけ書き込みのロックを取る。
根拠: store/results.go:19-298; TestPruneResultsKeepsReferenced, TestPruneResultsKeepsWhileSameKindQueued, TestPruneResultsAfterGrace, TestPruneResultsWithNothingToChangeTakesNoWriteLock

#### Scenario: payload の中にだけローカル gid がある
- **WHEN** ある操作の payload の `parent` にだけローカル gid が残っている
- **THEN** その gid の対応は消さない

### Requirement: 送り先の制限は変換のときにかける
送り先ごとのタグの制限は、Markdown から変換するとき (rich-text の仕様) にかける。push は `html_notes` を積んだとおりに送り、コメントと status update の `html_text` も、送り先が受け付けないタグがなければ積んだとおりに送る (MUST)。カスタムフィールドは、編集できる型 (`text`・`number`・`enum`・`multi_enum`・`date`・`people`) で読み取り専用でないものだけを積み、Asana が 400 を返したら `failed` にする。
根拠: push.go:680-695, :787-789, :957-971; sync/projects.go:151-158; store/customfields.go:44-188, :685-797; TestPushHeadingsRulesImagesOnlyInTaskNotes, TestPushNastyLayoutInputsNeverRejected, TestPushCustomFieldErrors

#### Scenario: コメントを送る
- **WHEN** `Comment` で変換したコメントを送る
- **THEN** 偽の Asana (レイアウトのタグで 400 を返す) が受け付ける

### Requirement: 古い形のコメントと status update は送る前に直す
コメントと status update の `html_text` に、送り先が受け付けないタグ (見出し・区切り線・画像・表) があれば、push は送る前に今の変換の決まりで直して積み直す (MUST。#63 より前に積まれたもの、#71)。エディタ用の Markdown に戻してから送り先の変換をかけ、`text` も合わせる。直したものが `failed` なら、利用者に聞かずに `pending` に戻し、試した回数と照合の印を消す (何で失敗したものでも、そのタグがある限り Asana は作らないので、送り直しても二重にならない)。送信中のものは触らない。直したあとはタグが残らないので、ほかの理由で失敗したものは 1 回しか戻らない。
根拠: sync/push.go (pushPass), store/outbox_richtext.go, richtext/target.go (`Fit`); TestPushFitsRichTextQueuedBefore63, TestFitQueuedRichText, TestFitLayoutTags

#### Scenario: #63 より前に積まれたコメントが失敗のまま残っている
- **WHEN** 見出しや `<hr/>` を含む `html_text` のコメントが、400 で `failed` になっている
- **THEN** 次の push で、見出しは太字、区切り線は書いた行の文字に直して送り、偽の Asana (レイアウトのタグで 400 を返す) が受け付ける

### Requirement: タスクの削除
タスクの削除は、一度も送っていないタスクならその場で作成ごと (サブタスクと積んだ変更も) 消し、送ったことのあるタスクなら `delete_task` を積む (MUST)。送るまでは、そのタスクとサブタスクを一覧とサブタスクの一覧から隠し、取り消せば元に戻す。同じタスクの削除を 2 回積まない。
根拠: store/taskops.go (DeleteTaskLocal, deletedTasks); store/read.go (ListTasks, GetTask); TestDeleteTaskLocalHidesUntilSent, TestDeleteLocalTaskIsImmediate

#### Scenario: 削除を積んで取り消す
- **WHEN** 送ったことのあるタスクを削除し、送る前に outbox の `delete_task` を取り消す
- **THEN** 削除を積んでいるあいだはタスクとサブタスクが一覧に出ず、取り消すと、サブタスクに積んであった変更ごと元に戻る

### Requirement: タスクの削除の送信
`delete_task` が送れたら、タスク・サブタスク・それらに積んであった変更をキャッシュから消す (MUST)。`DELETE /tasks/{gid}` が 404 なら、もう消えているとして済んだ扱いにし、捨てた変更として記録しない。
根拠: store/taskops.go (CompleteDelete); sync/push_tasks.go (pushDelete); TestCompleteDeleteRemovesTheTree, TestPushDeleteTask, TestPushDeleteTaskAfterA5xx

#### Scenario: 消えていたタスクの削除
- **WHEN** `delete_task` を送ったら Asana が 404 を返す
- **THEN** 操作は済んだ扱いで消え、タスクはキャッシュから消え、捨てた変更の記録は増えない

### Requirement: 外へ移したサブタスクを待つ削除
`delete_task` は、消すタスクの木の中にあったタスクを木の外 (親なしを含む) へ移す `set_parent` が Asana に届いていないあいだ、送らずに待つ (MUST)。届いていないとは、未送信・失敗・承認待ち・承認の保留・新しい親の作成待ちのすべて。木の中どうしの移動は待たない。待つ理由を `last_error` に書き、ほかの操作の送信は止めない。`set_parent` が送れたら、削除は自動で送る。
根拠: store/parent_moves.go (UnsentMovesOut, setParentSent); sync/push_tasks.go (waitsForMovesOut); TestUnsentMovesOut, TestPushDeleteWaitsForTheMoveOut

#### Scenario: サブタスクを外へ移す変更が断られる
- **WHEN** サブタスクを親の外へ移してから元の親を削除し、`setParent` に Asana が 400 を返す
- **THEN** `DELETE` は送られず、`delete_task` は理由付きで `pending` のまま残り、`set_parent` を再送して届くと削除も送られる

### Requirement: サブタスクが戻る削除の取りやめ
`set_parent` を取り消した・新しい親が無くなったなどで、外へ出したタスクが消すタスクの木の中に戻るときは、`delete_task` を取りやめて理由付きで捨てた変更に記録する (MUST)。承認の `delete_task` は消さずに、承認を理由付きで保留にする。移したタスク自体が Asana に無くて `set_parent` を捨てたときは、削除をそのまま送る。
根拠: store/parent_moves.go (dropSetParent, withdrawDelete); TestDiscardedMoveOutWithdrawsTheDelete, TestNewParentGoneWithdrawsTheDelete, TestDiscardedMoveOutAndApprovals

#### Scenario: 断られた移動を取り消す
- **WHEN** 外へ移す `set_parent` が失敗し、元の親の `delete_task` が待っているときに、`set_parent` を取り消す
- **THEN** サブタスクは元の親の下に戻り、`delete_task` は理由付きで取りやめになり、`DELETE` は送られない

### Requirement: 食い違う付け替えと削除の待ち
同じタスクや途中の親に、届いていない `set_parent` がいくつかあるときは、どれかの元の親かキャッシュの親が消すタスクの木の中で、どれかの移動先かキャッシュの親が木の外なら、`delete_task` は待つ (MUST)。承認の中の `set_parent` の移動先を、消す予定の木の中に直すことは断る。取りやめた `delete_task` は、送信の結果で「送れた」と数えない。
根拠: store/parent_moves.go (parentMoves); TestPushDeleteWaitsWhenAnOldMoveStartedElsewhere, TestApprovedMoveNotEditedIntoADeletedTree

#### Scenario: 新しい親の、木の中への移動が失敗している
- **WHEN** t3 を t1 の下へ移す `set_parent` が失敗し、取り込みで t3 が最上位に戻ったあと、t1 の子の t2 を t3 の下へ移して t1 を削除し、t2 の `setParent` にも 400 が返る
- **THEN** t1 の `DELETE` は送られない

### Requirement: 途中の親がキャッシュに無いときの確かめ
届いていない `set_parent` で移したタスクの元の場所からたどる途中の親がキャッシュに無く、消すタスクの木の中だったか分からないときは、`delete_task` を送る前に、Asana で消すタスクの下を読んで確かめる (MUST)。木の中なら待ち、外なら待たずに送る。確かめているあいだに積まれた移動も、送る前に見る。全部送るときも、1 件だけ送るときも同じ。
根拠: store/parent_moves.go (UnsentMovesOut); sync/subtree.go; TestPushDeleteWaitsWhenAParentBetweenIsNotCached, TestPushDeleteDoesNotWaitForAnotherTree

#### Scenario: 4 段の木の途中の親がキャッシュに無い
- **WHEN** Asana に t1 > a > b > c があり、キャッシュに a が無いときに、c を外へ移す `set_parent` が失敗し、t1 を削除する
- **THEN** Asana で t1 の下を読んで c があると分かり、`DELETE` は送られない

#### Scenario: 関係のない木からの移動が失敗している
- **WHEN** t1 と関係のない、キャッシュに無い親の下からの `set_parent` が失敗しているときに、t1 を削除する
- **THEN** Asana で確かめて、t1 の `DELETE` は同じ送信で送られる

### Requirement: 確かめられないときの削除
途中の親を Asana で確かめる問い合わせは、1 件の削除につき、消すタスクから下へ 50 回まで、それで読み切れない大きな木のときだけ、移したタスクから上へ 50 回までとする (MUST)。それでも分からないときと、Asana がエラーを返したときは、理由を `last_error` に書いて `pending` のまま待たせ、次の送信でもう一度確かめる。オフライン・429・401 は、ほかの送信と同じく送信を止める。
根拠: sync/subtree.go (subtree); TestPushDeleteWaitsWhenAsanaCannotBeAsked, TestPushDeleteAsksABoundedNumberOfTimes

#### Scenario: Asana が 500 を返す
- **WHEN** 途中の親を読む問い合わせに Asana が 500 を返す
- **THEN** `DELETE` は送られず、`delete_task` は理由付きで `pending` のまま残り、次の送信で確かめられれば送られる

### Requirement: 途中の親が分からない移動の取り消し
木の中だったか分からない `set_parent` を取り消した・捨てた・手で元の親に戻したときと、木の中か分からない場所への `set_parent` が届いたときは、次の送信で Asana に確かめ、移したタスクが消すタスクの木の中なら `delete_task` を取りやめる (MUST)。承認の `delete_task` は理由付きで保留にする。木の外なら、削除をそのまま送る。
根拠: store/parent_moves.go (checkBeforeDelete, checkQueuedDeletes, WithdrawDelete); TestPushTakesBackTheDeleteOfADeepSubtask, TestPushTakesBackTheDeleteWhenPutBackByHand, TestWithdrawDeleteOfAnApproval

#### Scenario: 途中の親がキャッシュに無いまま移動を取り消す
- **WHEN** c を外へ移す `set_parent` を取り消し、t1 の `delete_task` が残っていて、Asana で c が t1 の下にある
- **THEN** `DELETE` は送られず、`delete_task` は理由付きで取りやめになる

### Requirement: 親タスクの付け替え
親タスクの付け替えは `set_parent` を積む (MUST)。payload に `parent` (空なら親から外す)・`parent_name`、任意で `insert_before` / `insert_after` (新しい親のほかのサブタスク) を、base に元の親を持つ。同じタスクの続けての付け替えは 1 つにまとめ、元の親に位置なしで戻したら操作を消す。自分自身と自分のサブタスクの下には移さない。送るまでは、取り込みで親が上書きされても積んだ親に戻す。取り消すと元の親に戻す。
根拠: store/taskops.go (SetParentLocal, reapplySetParent); store/outbox.go (discardOpTx); sync/push_tasks.go (pushSetParent); TestSetParentLocal, TestSetParentLocalRefuses, TestPushSetParent

#### Scenario: 親を変えて取り込む
- **WHEN** サブタスクを別の親に移し、送る前に古い親のままの内容を取り込む
- **THEN** キャッシュでは新しい親の下のままで、送ると `setParent` に新しい親が入る

### Requirement: オフラインで作った親への付け替え
新しい親がオフラインで作ったタスクなら、`set_parent` はその作成が送れるまで待つ (MUST)。作成が失敗しても待ち続け、捨てない。その作成を取り消したとき、または Asana で消えていたとして捨てたときは、そのタスクを親にする `set_parent` も取り消し、子を元の親に戻す。
根拠: sync/push.go (waitsForCreate); store/taskops.go (undoSetParentsTo); store/outbox.go (discardLocalTask); store/discard.go (DiscardDeletedTask); TestPushSetParentWaitsForTheParentsCreate, TestParentCreatedOfflineGoesAway

#### Scenario: 親の作成が失敗する
- **WHEN** オフラインで作った親の下へ既存のタスクを移し、親の作成が 400 で失敗する
- **THEN** `set_parent` は送られず `pending` のまま残り、捨てた変更の記録も増えない

### Requirement: セクションの中の位置
`move_task` は任意で `insert_before` / `insert_after` (移す先のセクションにあるほかのタスク) を持ち、`addTask` にそのまま渡す (MUST)。位置があれば、今と同じセクションへの移動でも積む。位置付きの移動は、それまでの同じタスクの移動をまとめたうえで列の末尾に積み直し、batch に入れず 1 件ずつ送る。ローカルの gid の目印は送るときに本物の gid に引き、引けなければ位置を付けずに送る。
根拠: store/outbox.go (MoveTaskAtLocal); store/taskops.go (requeue); sync/push_tasks.go (pushMove, position); sync/batch.go; TestMoveTaskAtLocal, TestMoveToAPlaceGoesToTheEndOfTheQueue, TestPushMoveToAPlace

#### Scenario: 同じセクションで並べ替える
- **WHEN** タスクを、同じセクションのタスクの後ろに置く
- **THEN** `move_task` が積まれ、送ると `addTask` に `insert_after` が入る

### Requirement: 削除予定のタスクとセクションの削除
セクションの削除で「タスクが残っている」と数えるとき、削除を積んだタスクは数えない (MUST)。そのセクションの `delete_section` は、中のタスクの `delete_task` がすべて outbox から消えるまで送らずに待つ (Asana は空のセクションしか消さないため)。削除を積んだタスクは、マイタスクのセクションへも移さない。
根拠: store/section_ops.go (DeleteSectionLocal); store/taskops.go (TaskDeletesQueuedIn); store/my_sections.go (MoveMySectionLocal); sync/push.go (waitsForCreate); TestDeleteSectionAfterItsTasksDeletes, TestMoveMySectionRefusesATaskBeingDeleted

#### Scenario: タスクを消してからセクションを消す
- **WHEN** セクションの唯一のタスクの削除を積み、続けてそのセクションを削除する
- **THEN** 両方積め、送るときはタスクの削除が先に送られ、それが失敗しているあいだはセクションの削除を送らない

### Requirement: オフラインで作ったセクション
セクションの作成 (`create_section`) はローカル gid を付けて積み、タスクをすぐにそこへ移せる (MUST)。ローカル gid のセクションを名指しする操作 (`move_task`、`insert_section`、`rename_section`、`delete_section`、作成の位置) は、その作成が outbox にある間は送らずに待つ。作成が送れたら、キャッシュのセクションとタスクの所属、outbox の `task_gid` と payload・base の中のローカル gid を本物の gid に書き換え、`sync_state` に `section:<local>` → 本物 を記録する。
根拠: store/section_ops.go; sync/push_sections.go; TestPushCreateSectionThenMoveIntoIt, TestLocalSectionInTaskCreate

#### Scenario: オフラインで作ったセクションへタスクを移す
- **WHEN** オフラインでセクション「レビュー」を作り、タスクをそこへ移してから同期する
- **THEN** 先にセクションが作られ、移動は本物の gid で送られる。キャッシュのタスクも本物の gid のセクションに入る

### Requirement: 作ったセクションの取り消し
送っていないセクションの作成を取り消す (または消す) と、そこへの移動・並べ替えは元に戻し、そこへ作ったタスク (`create_task`・`add_project`) はセクションを外して残す (MUST)。一度も送っていなければ、削除は何も積まない。
根拠: store/section_ops.go (forgetLocalSection); TestDiscardCreateSectionUndoesMoves, TestLocalSectionInTaskCreate

#### Scenario: 作成を取り消す
- **WHEN** オフラインで作ったセクションへタスクを移し、作成を取り消す
- **THEN** タスクは元のセクションに戻り、outbox は空になる

### Requirement: セクションの作成の照合
セクションの作成は二度送らない (MUST)。送る前に、プロジェクトの中で同じ名前のセクションの gid を payload の `existing` に記録する。答えが届かなかったら、同じ名前で `existing` になく、ほかの作成の結果でもないセクションを Asana で探し、1 つなら作成済みとする。
根拠: sync/push_sections.go (pushCreateSection, findCreatedSection); TestPushCreateSectionAnswerLost

#### Scenario: 作成の答えが届かない
- **WHEN** 既に「Done」があるプロジェクトに「Done」を作り、Asana は作ったが 502 を返す
- **THEN** 次の確認で新しい「Done」を作成の結果として記録し、もう一度は作らない

### Requirement: セクションとタグの変更の再適用
送っていないセクションとタグの変更は、同期で Asana の値を入れても保つ (MUST)。作ったセクションは残し、消したセクションは消えたまま、並べ替えは積んだ順にやり直す。タグの新しい名前・色は保ち、消したタグはタスクにも戻さない。
根拠: store/section_ops.go (reapplySectionOps); store/tag_ops.go (reapplyTagEdits); TestPushDeleteAndReorderSections, TestPushUpdateAndDeleteTag

#### Scenario: 並べ替えのあとに同期する
- **WHEN** セクションを並べ替え、送る前に同期で Asana の並びを入れる
- **THEN** キャッシュの並びは並べ替えたあとのまま

### Requirement: 消えたものの削除
Asana で既に消えているセクションやタグの削除は、失敗にせず完了とする (MUST)。空でないセクションの削除を Asana が拒んだら失敗にし、セクションは次の同期で戻る。
根拠: sync/push_sections.go (pushDeleteSection); sync/push_tags.go (pushDeleteTag); TestPushDeleteAndReorderSections

#### Scenario: Asana で先に消されたセクション
- **WHEN** 削除を積んだセクションが、送る前に Asana で消される
- **THEN** 削除は完了として outbox から消える

### Requirement: プランにない機能
操作を送って Asana が 402 を返したら、その機能 (セクションの作成・削除・並べ替え、タグの変更・削除) を、操作のワークスペース (セクションはプロジェクトの、タグは付いているタスクの、分からなければ既定のもの) について `plan_unavailable:<機能>:<ワークスペースの gid>` に時刻で記録する (MUST)。24 時間は、そのワークスペースでの操作をプランで使えない旨のエラーにする。すべてのワークスペースに記録があるあいだは、TUI のメニューと MCP のツールにも出さない。
根拠: sync/push.go (send); app/plan.go; TestPushSectionsAndTags402PerWorkspace, TestSectionsOldGlobalPlanRecordIgnored, TestTUIHidesUnavailableFeatures

#### Scenario: 並べ替えに 402 が返る
- **WHEN** セクションの並べ替えを送ると Asana が 402 を返す
- **THEN** その操作は失敗になり、そのワークスペースでは 24 時間セクションの作成・削除・並べ替えを受け付けない。タグの変更は出したまま

#### Scenario: 24 時間たったら試し直す
- **WHEN** 402 の記録から 24 時間たって、同じワークスペースでタグを変え、Asana が受け付ける
- **THEN** 変更は積まれて送られ、記録は消える

#### Scenario: #50 より前の記録
- **WHEN** ワークスペースのない古い記録 `plan_unavailable:sections` だけがある
- **THEN** 読まずに、セクションの作成・削除・並べ替えを出す

#### Scenario: 無料のワークスペースで 402 が返る
- **WHEN** 無料のワークスペースでセクションの並べ替えに 402 が返り、有料の組織のプロジェクトでセクションを作る
- **THEN** 有料の組織では作れる。メニューにも出したまま

### Requirement: マイタスクのセクションへの移動
自分が担当のタスクは、マイタスクのセクションの間を `move_my_section` で移せる (MUST)。payload は `section`・`section_name`・`workspace`、base は元のセクション。続けて移すと 1 つにまとめ、元に戻すと消す。送るときは `POST /sections/{gid}/addTask` を使う (繰り返しても害がない)。同期で Asana の `assignee_section` を入れても、未送信の移動を保つ。取り消すと元のセクションに戻す。ほかの人が担当のタスクは移せない。
根拠: store/my_sections.go; sync/my_sections.go; TestMoveMySectionLocal, TestSyncAndMoveMySections

#### Scenario: 今日やるへ移す
- **WHEN** あとでにある自分のタスクを今日やるへ移し、送る前に同期する
- **THEN** キャッシュでは今日やるのままで、次の送信で今日やるのセクションへ addTask が送られる

### Requirement: プロジェクトの編集は update_project に積む
プロジェクトの説明 (`notes`・`html_notes`)・オーナー (`owner`、`""` で外す)・開始日 (`start_on`)・期日 (`due_on`)・色 (`color`) の変更は、ローカルに当てて `update_project` に積む (MUST)。`task_gid` はプロジェクトの gid、`base` は変える前の値。同じプロジェクトの編集は 1 つにまとめ、全部を元に戻したら消す。捨てたら `base` に戻す。
根拠: internal/store/project_fields.go; TestUpdateProjectLocal, TestDiscardProjectEdit

#### Scenario: 元に戻す
- **WHEN** 色を変えたあと、元の色に戻す
- **THEN** `update_project` は残らない

### Requirement: プロジェクトの編集の検査
色は Asana の色の名前か `none`、日付は `YYYY-MM-DD` でなければ拒む (MUST)。開始日には期日が要り、期日より後にできない。拒んだときは何も当てず、何も積まない。
根拠: internal/domain/project; TestUpdateProjectLocalRejects, TestValidateFields, TestCheckDates

#### Scenario: 期日のないプロジェクトに開始日
- **WHEN** 期日のないプロジェクトに開始日だけを付ける
- **THEN** 「開始日を付けるには期日も必要です」で拒み、outbox は変わらない

### Requirement: 取り込みで未送信のプロジェクトの編集を残す
プロジェクトを取り込むときは、Asana の値で書いたあと、同じトランザクションで、`failed` でない `update_project` を当て直す (MUST)。
根拠: internal/store/write.go (UpsertProjects); TestUnsentProjectEditSurvivesSync, TestFetchProjectOverviewKeepsUnsentEdit

#### Scenario: 期日を変えて未送信のまま取り込む
- **WHEN** プロジェクトの期日をローカルで変えて未送信のまま、同期でプロジェクトを取り込む
- **THEN** 期日はローカルの値のまま、ほかの欄は Asana の値になる

### Requirement: update_project の送り方
`update_project` は、Asana のプロジェクトを取り、変えた欄 (`html_notes` を除く) のどれかが `base` ともこちらの値とも違えば競合にする (MUST)。そうでなければ `PUT /projects/{gid}` を送る。`html_notes` があれば `notes` は送らない。`""` のオーナーと日付は `null` で送る。開始日を送るときに期日を送らないなら、Asana の今の期日を添える。プロジェクトが消えていれば (404)、変更を捨てて記録する。
根拠: internal/sync/projects.go (pushUpdateProject); TestPushUpdateProject, TestPushUpdateProjectConflict, TestPushUpdateProjectGone

#### Scenario: 両方で期日を変えた
- **WHEN** ローカルで期日を変えたあと、Asana でも別の期日に変わっている
- **THEN** 送らずに競合にし、`conflict` に Asana の期日が入る

### Requirement: 作業時間の記録の送信
作業時間の記録の作成 (`add_time_entry`) は `POST /tasks/{gid}/time_tracking_entries` に時間 (`duration_minutes`) と日 (`entered_on`) だけを送る (MUST)。直す (`update_time_entry`) は `PUT /time_tracking_entries/{gid}`、消す (`delete_time_entry`) は `DELETE` で送り、消すときの 404 は完了とする。作成が送れたら、ローカルの記録を Asana の gid に置き換え、`sync_state` に `time:<local>` → 本物 を記録する。
根拠: sync/timetracking.go; store/time_entries.go; TestPushTimeEntries, TestPushTimeEntryDeleteGone

#### Scenario: 記録を作って直す
- **WHEN** 90 分の記録を作り、Asana から読んだ別の記録を 20 分に直して同期する
- **THEN** POST は `{"duration_minutes":90,"entered_on":...}` で 1 回、PUT はその別の記録の gid に送られ、outbox は空になる

### Requirement: 作業時間の記録の作成の照合
記録の作成は二度送らない (MUST)。答えが届かなかったら、タスクの記録の一覧から、同じ時間と日で自分が作り、ほかの作成の結果でないものを選び、1 件ずつ読んで送ったあとに作られたものを探す。1 件なら作成済みとし、2 件以上なら利用者に任せる (失敗にする)。
根拠: sync/timetracking.go (findTimeEntry); domain/outbox/resend.go; TestPushTimeEntryLostAnswerIsFound, TestPushTimeEntryLostAnswerAmbiguous

#### Scenario: 作成の答えが届かない
- **WHEN** 同じ時間と日の記録が 1 時間前に自分のもの、いま他人のものとしてあり、作成は Asana に届いたが 500 が返る
- **THEN** 次の確認でいま作られた自分の記録を結果として記録し、POST は 1 回だけ

### Requirement: 作られていない記録の変更
ローカル gid の記録を直す・消すとき、作成を一度も送っていなければ作成を書き換える・取り消す (MUST)。送っている途中や確認中なら、変更はローカル gid のまま積み、作成が済んでから本物の gid に送る。
根拠: store/time_entries.go; sync/timetracking.go (localRef の登録); sync/push.go (waitsForCreate); TestTimeEntryNotSentYet, TestTimeEntryChangedWhileSending, TestPushTimeEntryEditsWaitForAdd

#### Scenario: 送る前に直して消す
- **WHEN** 記録を作り、送る前に時間を直し、そのあと消す
- **THEN** 作成の payload が新しい時間に変わり、消すと outbox は空になる

### Requirement: タイムトラッキングがプランにないとき
記録の送信や一覧の取得に Asana が 402 を返したら、タスクのワークスペースごとに `plan_unavailable:time_tracking:<ワークスペース>` に時刻を記録する (MUST)。24 時間はそのワークスペースの一覧を問い合わせず、書き込みはエラーにする。全ワークスペースに記録があれば TUI のメニューと MCP のツールに出さない。24 時間たてば試し直し、読めたら記録を消す。
根拠: sync/plan.go; domain/plan/plan.go; app/timetracking.go; TestTimeTrackingPlanPerWorkspaceAndRechecked, TestTimeTrackingPlanUnavailable, TestTimeEntriesPaymentRequiredInTUI

#### Scenario: 記録の作成に 402 が返る
- **WHEN** 記録を作って送ると Asana が 402 を返す
- **THEN** その操作は失敗になり、24 時間はそのワークスペースの一覧も Asana に問い合わせず、プランで使えないと出す

#### Scenario: 無料と有料のワークスペース
- **WHEN** 無料のワークスペースのタスクで 402 が返ったあと、有料のワークスペースのタスクの記録を開く
- **THEN** 有料のほうは Asana から読み、メニューにも出したまま

### Requirement: オフラインで足した選択肢
選択肢の作成 (`create_enum_option`) はローカル gid を付けて積み、タスクの値にすぐ使える (MUST)。ローカル gid の選択肢を使う値の変更 (`set_custom_field`、値付きの `create_task`) は、その作成が outbox にある間は (失敗していても) 送らずに待ち、`POST /batch` にもまとめない。
根拠: store/field_ops.go (AddEnumOptionLocal); sync/push_fields.go (waitsForField); sync/batch.go; TestPushNewOptionForbidden

#### Scenario: 作成を断られた選択肢を使う値
- **WHEN** 足した選択肢を値にしたタスクと、既存の選択肢を値にしたタスクがあり、選択肢の作成が断られる
- **THEN** 既存の選択肢の値だけが送られ、ローカル gid は Asana に送られない

### Requirement: 足した選択肢の gid の置き換え
選択肢の作成が送れたら、フィールドの選択肢、タスクの値、outbox の payload・base・conflict の中のローカル gid を本物に書き換え (multi_enum は並べ直す)、`sync_state` に `enum_option:<local>` → 本物 を記録する (MUST)。同期でフィールドの選択肢を入れ直しても、作成が outbox にある選択肢は残す。
根拠: store/field_ops.go (replaceLocalOption, localOptions); TestPushNewOptionThenValue, TestPushNewOptionMultiEnum, TestCompleteCreateEnumOption, TestPullKeepsLocalOption

#### Scenario: 足した選択肢を値にして同期する
- **WHEN** オフラインで「優先度」に「低」を足してタスクの値にし、同期する
- **THEN** 先に選択肢が作られ、値は本物の gid で送られる。キャッシュの値と選択肢も本物の gid になる

### Requirement: 選択肢の照合
選択肢は二度作らない (MUST)。送る前と、答えが届かなかったときの確認で、Asana のフィールドを読み、同じ名前の有効な選択肢 (ほかの作成の結果として記録されていないもの) があれば、それを作成の結果として記録して作らない。
根拠: sync/push_fields.go (pushCreateEnumOption, findEnumOption); TestPushNewOptionTakesExisting, TestPushNewOptionLostAnswer

#### Scenario: 作成の答えが届かない
- **WHEN** 選択肢の作成に Asana が 500 を返したが、選択肢は作られていた
- **THEN** 次の送信でその選択肢を結果として記録し、もう一度は作らない

### Requirement: 足した選択肢の取り消し
送っていない選択肢の作成を取り消すと、フィールドの選択肢から消す (MUST)。その選択肢だけを設定した変更は元の値に戻して消し、multi_enum のほかの選択肢はそのまま送る。オフラインで作ったタスクは、その値なしで作る。
根拠: store/field_ops.go (undoCreateEnumOption); TestDiscardCreateEnumOption, TestPushNewOptionForbidden

#### Scenario: 作成を取り消す
- **WHEN** 足した選択肢をタスクに設定し、作成を取り消す
- **THEN** タスクの値は元に戻り、outbox は空になる

### Requirement: フィールドの付け外し
既存のフィールドをプロジェクトに付ける (`add_custom_field_setting`) と、すぐにプロジェクトのタスクで編集でき、その値の変更は付ける操作が outbox にある間は待つ (MUST)。送れていない逆の操作があるときは、積まずにそれを消す。外す (`remove_custom_field_setting`) のを取り消すと、元の位置と「重要」に戻す。同期でプロジェクトのフィールドを入れ直しても、送っていない付け外しは保つ。
根拠: store/field_ops.go (SetProjectFieldLocal, reapplyFieldSettingOps, undoFieldSettingOp); TestSetProjectFieldLocal, TestValueWaitsForFailedFieldSetting, TestPushRemoveFieldSetting

#### Scenario: 付けたフィールドに値を入れて同期する
- **WHEN** オフラインでフィールド「メモ」をプロジェクトに付け、タスクの「メモ」を設定して同期する
- **THEN** 先にフィールドが付けられ、そのあとで値が送られる

### Requirement: フィールドの付け外しの送信
フィールドの付け外しや選択肢の作成に Asana が 4xx (401・402・403・404・429 を除く。例: "Custom field already exists in parent object."、"An enum option already exists with the name") を返しても、Asana を読んで既にその状態 (選択肢は同じ名前の有効なもの) なら完了とする (MUST)。送れたらプロジェクトのフィールドを取り直す。
根拠: sync/push_fields.go (pushFieldSetting, pushCreateEnumOption, isRefusedAsIs); TestPushAddFieldSettingThenValue, TestPushAddFieldSettingAlreadyThere, TestPushNewOptionDuplicateMeanwhile

#### Scenario: ほかの人が先に付けていた
- **WHEN** 付けようとしたフィールドを、送る前にほかの人がプロジェクトに付けていた
- **THEN** 400 が返っても完了になり、失敗にしない

### Requirement: カスタムフィールドの変更をプランで断られたとき
選択肢の作成やフィールドの付け外しに Asana が 402 を返したら、そのワークスペースについて `plan_unavailable:custom_fields:<workspace>` に時刻を記録し、24 時間はどちらの機能もそのワークスペースで TUI・CLI・MCP に出さない (MUST)。24 時間たてば試し直し、書き込みが通れば印を消す。ほかのワークスペースでは隠さない。操作は理由付きで失敗にする。
根拠: sync/plan.go (recordPlanRefusal, clearPlanRefusal); sync/push.go (send); store/sync_state.go (planKey); domain/plan/plan.go (OffFor); app/plan.go (planOffered); TestPushNewOptionPaymentRequired, TestNewOptionNotOfferedWhenRefused

#### Scenario: 無料のワークスペースで 402
- **WHEN** あるワークスペースで選択肢の作成に Asana が 402 を返す
- **THEN** そのワークスペースでは 24 時間「選択肢を足して設定する」を出さず、ほかのワークスペースでは出す

### Requirement: カスタムフィールドの変更を権限で断られたとき
選択肢の作成に Asana が 403 を返したら、そのフィールドについて `field_options_locked:<field>` を記録し、そのフィールドでは選択肢の追加を出さない (MUST)。フィールドの付け外しの 403 なら、そのプロジェクトについて `project_fields_locked:<project>` を記録し、そこでは出さない。操作は理由付きで失敗にする。
根拠: sync/push_fields.go (enumOptionForbidden, fieldSettingForbidden); app/fields.go; TestPushNewOptionForbidden, TestValueWaitsForFailedFieldSetting, TestProjectFieldsLocked

#### Scenario: 選択肢の追加を 403 で断られる
- **WHEN** 選択肢の作成に Asana が 403 を返す
- **THEN** 操作は失敗になり、そのフィールドでは「選択肢を足して設定する」を出さない。ほかのフィールドでは出す

### Requirement: カスタムフィールドの値の書き込み形式
`set_custom_field` の値は、Asana が受け付ける形で送る (MUST): date は `{"date": "YYYY-MM-DD"}` (文字列は "date_value: DayAndDateTime is not a JSON object" で断られる)、people と multi_enum は gid の配列で、空にするときは `[]` (null は "people_value: Not an array"・"multi_enum_values: Not an array" で断られる)、number は数値、そのほかを空にするときは null。本物の Asana で確かめた (Issue #1)。
根拠: asana/model/fieldvalues.go (CustomFieldAPIValue); TestMovedValuesMatchOldStore, TestPushClearMultiEnumSendsEmptyList

#### Scenario: 担当者のフィールドを空にする
- **WHEN** people のフィールドを空にして同期する
- **THEN** `{"custom_fields": {"<field>": []}}` が送られる

### Requirement: カスタムタイプの変更
種類 (`custom_type`) だけを変えたときは、その種類の最初の選べるステータス (完了でないものを先に) も積む (MUST)。種類はタスクのプロジェクトが出すものだけ、ステータスは選べるものだけ (今のステータスと Asana 側のステータスは通す) を受け付ける。
根拠: store/customtypes_write.go (customTypeChanges, defaultCustomStatus, offersCustomType); TestUpdateCustomTypeLocal, TestAttackDisabledStatusIsRefused, TestAttackUnknownTypeIsRefused

#### Scenario: 種類だけを変える
- **WHEN** 普通のタスクを種類「バグ」(ステータス: 完了・対応中) にする
- **THEN** payload に `resource_subtype: custom`・`custom_type`・`custom_type_status_option` (対応中) が入る

### Requirement: ステータスと完了
完了のステータス (`completion_state` が Complete) にするとローカルでも完了にし、未完了のステータスなら未完了にする (MUST)。
根拠: store/outbox.go (applyFields); TestUpdateCustomTypeLocal

#### Scenario: 完了のステータス
- **WHEN** 種類「バグ」のタスクのステータスを「完了」にする
- **THEN** タスクはローカルで完了になる

### Requirement: カスタムタイプをやめる
ほかの種類 (`resource_subtype`) にすると、ローカルの種類とステータスを外し、payload から `custom_type`・`custom_type_status_option` を除く (MUST)。base には種類・カスタムタイプ・ステータス・完了を残し、取り消すと元に戻る。
根拠: store/outbox.go (applyFields); domain/outbox/fold.go; TestDiscardRestoresCustomType, TestFoldCustomType

#### Scenario: マイルストーンにして取り消す
- **WHEN** 種類「バグ」のタスクをマイルストーンにし、その変更を取り消す
- **THEN** 種類「バグ」と元のステータス・完了に戻る

### Requirement: オフラインで作ったタスクの種類
オフラインで作ったタスクの種類は作成に混ぜず、その後のタスクの変更もまとめて `update_task` として作成のあとに送る (MUST)。
根拠: store/outbox.go (updateTaskLocal); TestCustomTypeOfOfflineTaskIsAnUpdate

#### Scenario: 作ってから種類を付ける
- **WHEN** オフラインで作ったタスクに種類を付け、名前を変える
- **THEN** `create_task` には種類が無く、種類と名前は後の `update_task` に入る

### Requirement: カスタムタイプを送る
`custom_type` か `custom_type_status_option` のある `update_task` は、`resource_subtype: custom` と (ステータスだけなら base の) `custom_type` も付けて `PUT /tasks/{gid}` で送り、`POST /batch` にはまとめない (MUST)。Asana のステータスが base と違えば競合にする。
根拠: sync/push_customtypes.go (taskUpdateFields); sync/batch.go (batchEntryFor); TestPushCustomType, TestPushCustomTypeConflict

#### Scenario: ステータスだけを変える
- **WHEN** 種類「バグ」のタスクのステータスを変えて送る
- **THEN** 本文に `resource_subtype: custom`・`custom_type`・`custom_type_status_option` が入る

### Requirement: Asana が受け付けないカスタムタイプ
Asana が断ったとき (402・400・403・422)、または 200 でも答えに送った種類・ステータスが無いときは、種類の部分だけを操作から外し、理由付きで捨てた変更に残して、タスクの種類・ステータス・完了をローカルで base に戻す (MUST)。残りは、断られたときは送り直し、200 のときは完了にする。答えの種類かステータスに gid が無いときは比べられないので、断られたとはみなさない。
根拠: sync/push_customtypes.go (customTypeRefused, customTypeApplied); store/customtypes_write.go (WithdrawCustomType); TestPushCustomTypeNotSupported, TestCustomTypeAppliedWithoutGid

#### Scenario: Asana が種類を受け付けない
- **WHEN** 種類と名前を変えた変更に、Asana が 400 を返す (または種類を変えずに 200 を返す)
- **THEN** 種類は理由付きで捨てた変更になってタスクの種類が元に戻り、名前は Asana に届く

### Requirement: カスタムタイプの 402
種類を送って 402 が返ったら、そのタスクのワークスペースについて `plan_unavailable:custom_types:<workspace>` を記録する (MUST)。同じ操作に開始日があっても、開始日の印は付けず、種類を外した残りと一緒に送り直す。
根拠: sync/push_customtypes.go (customTypeRefused); sync/push.go (send); TestPushCustomTypePaymentRequired, TestPushCustomTypeAndStartOnPaymentRequired

#### Scenario: 開始日と種類に 402
- **WHEN** 開始日と種類を変えた変更に、種類があるときだけ 402 が返る
- **THEN** 種類だけが捨てた変更になり、開始日は送られ、開始日の印は付かない

### Requirement: 並べ替えはキャッシュにもすぐ出す
`move_task` と `set_parent` を積んだら、Asana が置く場所にキャッシュでも置く (MUST)。`insert_before` / `insert_after` があればその隣、位置なしで別のセクションへ移したらその先頭、位置なしで親を変えたら末尾。送るまでは、並びの取り直しやタスクの取り込みのあとも、積んだ場所に戻す。
根拠: store/outbox.go (MoveTaskAtLocal, reapplyUpdates); store/taskops.go (SetParentLocal, reapplySetParent); store/order.go (placeInSection, placeSubtask, reapplyMoves, reapplyParentMoves); TestOrderOfUnsentMove, TestOrderOfMoveToOtherSection, TestAttackReparentRoundTrip, TestSetParentLocal

#### Scenario: 前に置いて同期する
- **WHEN** `task move C --before A` を積み、送る前に Asana の古い並びを取り込む
- **THEN** キャッシュの一覧では C が A の前のまま

### Requirement: 並べ替えをやめたら元の場所に戻す
元の場所に位置なしで戻したときと、操作を取り消したときは、そのとき前にあったタスクのあとに戻す (MUST)。そのタスクがもうなければ、元の番号に戻す。
根拠: store/order.go (recordPlace, restorePlace); store/outbox.go (discardOpTx); TestOrderDiscardAfterRenumbering, TestOrderOfMoveToOtherSection

#### Scenario: 並べ替えを取り消す
- **WHEN** C を A の後ろに移して、送る前に outbox から取り消す
- **THEN** C は元の場所 (前にあったタスクのあと) に戻る

### Requirement: ローカルのタスクが指すローカル gid の対応は残す
ローカルのタスクの `sent_to` がローカル gid を指している間は、そのローカル gid と本物の gid の対応 (`gid:`) を消さない (MUST)。今の「送った記録は使われている間残す」の条件 (`resultTables`) に `desk_tasks.sent_to` を足す。
根拠: 実装で書く

#### Scenario: ローカルだけが上げた先を指している
- **WHEN** outbox にもキャッシュにも無いローカル gid を、ローカルのタスクの `sent_to` だけが指している
- **THEN** その gid の対応は消さない

### Requirement: ローカルのものは outbox に積まない
outbox に積む共通の入口 (`saveOp`・`savePayload`) は、操作の `task_gid` と、操作の種類ごとの gid の項目 (`parent`・`project(s)`・`section`・`insert_before`/`insert_after`・`dependencies`/`dependents`・`tags`・`followers` など、`domain/outbox` の一覧) に `desk:` があれば `ErrDeskInOutbox` で断り、何も積まない (MUST)。名前・説明・コメントの本文は見ない。push も送る前に同じ検査をし、含んでいたら Asana に送らずに失敗にする。
根拠: 実装で書く

#### Scenario: コードの誤りでローカルの gid が payload に入る
- **WHEN** `create_task` の payload の `parent` に `desk:` の gid を入れて積もうとする
- **THEN** `ErrDeskInOutbox` になり、outbox は変わらない

#### Scenario: 本文にローカルの gid が書いてある
- **WHEN** 説明に `desk:0123456789abcdef` を含む Asana のタスクを作る
- **THEN** ふつうに積まれて送られる

### Requirement: 上げたものの付け替えでローカルも書き換える
`replaceLocalTaskGID` は、ローカル gid を本物に書き換えるのと同じトランザクションで、そのローカル gid を `sent_to` に持つローカルのタスクの `sent_to` を本物の gid にし、説明を消して上げた印にする (MUST)。コメントの付け替え (`ReplaceLocalStory`) は、同じトランザクションで、そのローカルのコメントの gid を `sent_to` に持つローカルのコメントを消す。
根拠: 実装で書く

#### Scenario: 上げたタスクが送れた
- **WHEN** ローカルから上げた `local:` のタスクの作成が送れる
- **THEN** ローカルの `sent_to` が本物の gid になり、ローカルのプロジェクトの一覧に出なくなる

### Requirement: 上げる作成を捨てるときはローカルに戻す
`create_task`・`add_comment` を outbox から捨てる処理 (`DiscardOp`・`discardLocalTask`・`DiscardDeletedTask`・`ResetUpTo`) は、同じトランザクションで、そのローカル gid を `sent_to` に持つローカルの行をローカルに戻す (MUST)。ローカルから上げた作成が 404 以外の 4xx で断られ、一度も届いていないときは、push は理由 `rejected` で記録して捨て、ローカルに戻す。ローカルから上げたものでない作成の扱いは変えない。
根拠: 実装で書く

#### Scenario: ローカルから上げた作成が 400
- **WHEN** ローカルから上げたタスクの作成が 400 で断られる
- **THEN** 作成は破棄の記録 (理由 `rejected`) に入り、ローカルのタスクが戻る

#### Scenario: ふつうの作成が 400
- **WHEN** ローカルと関係のない作成が 400 で断られる
- **THEN** 今までどおり失敗として outbox に残る

### Requirement: 確認札を付けた項目の変更は Asana の前が変わっていれば送らない
確認札を付けて積んだ `set_custom_field` (`confirmed`) を送る直前に、asagao は Asana のタスクを読み、項目の値が base (確かめた前) とも後とも違えば、送らずにその操作を捨て、理由 (項目の名前と Asana の今の値) を捨てた変更に記録し、キャッシュをその値に戻す (MUST)。利用者に選ばせない。MCP と CLI は、このとき送れなかったこと (`sent: false`) と、前が変わったという理由を知らせる。Asana の値が後と同じなら送らずに済みにする。Asana が項目を返さなかった (Partial) ときは送らずに待ち、次の同期で読み直す。確認札を付けて積んだ操作は、まとめて送る (batch) に入れない。
根拠: 実装で書く (design.md 3.2)

#### Scenario: 確かめたあとで Asana が変わった
- **WHEN** 「優先度」が「中」のときに `dry_run` し、その札で「高」に変える前に、偽 Asana の「優先度」を「低」にしてから送る
- **THEN** 偽 Asana に PUT が届かず、捨てた変更に「優先度」の理由が残り、キャッシュの「優先度」は「低」になる

#### Scenario: Asana がすでに後の値
- **WHEN** 札を付けた「高」への変更を送る前に、偽 Asana の「優先度」が「高」になっている
- **THEN** PUT を送らずに済みにする

### Requirement: 追記は送る直前の Asana の値に足す
追記で積んだ `set_custom_field` (確認札なし) を送る直前に、asagao は Asana のタスクを読み、項目の値が base と違えば、その値に足す文字列を足し直して送る (MUST)。足す文字列のうち Asana の値にすでにあるものは足さず、全部あれば送らずに済みにしてキャッシュを Asana の値にする。Asana が項目を返さなかった (Partial) ときは送らずに待ち、次の同期で読み直す (丸ごと書いてほかの人が足したものを消さない)。足し直すので、まとめて送る (batch) に入れない。
根拠: 実装で書く (design.md 3.2)

#### Scenario: 読んでから送るまでに Asana が変わった
- **WHEN** キャッシュの「PR」が `A` のときに `B` を追記し、送る前に偽 Asana の「PR」が `A C` になっている
- **THEN** 偽 Asana に `A C B` が PUT され、競合にならない

#### Scenario: Asana が項目を返さない
- **WHEN** 追記を送る前に読んだタスクが、カスタムフィールドを返さない (Partial)
- **THEN** PUT を送らず、操作は残り、次の同期で読み直す

### Requirement: 項目の変更の畳み込み
同じタスクの同じ項目に未送信の `set_custom_field` があるとき、新しい変更は今の決まり (base は最初の 1 回) で畳み込み、そのうえで、確認札なしの変更が畳み込まれたら `confirmed` を外し、追記が未送信の追記に畳み込まれたら足す文字列を足す順の列に加え (足し直すときは 1 つずつ足す)、追記と設定が畳み込まれたら設定にする (MUST)。
根拠: 実装で書く (design.md 3.3)

#### Scenario: オフラインで 2 回追記する
- **WHEN** オフラインで「PR」に `B`、続けて `C` を追記し、送る前に偽 Asana の値が base と違っている
- **THEN** 送るときに Asana の値に `B`、`C` の順に足して送る (Asana の値にすでにあるものは足さない)

#### Scenario: 確認済みの変更のあとに札なしで変える
- **WHEN** オフラインで札を付けて「優先度」を「高」にし、続けて札なしで「最優先」にする
- **THEN** 1 つの操作になり、`confirmed` が外れ、送るときは今の競合の決まりで判断する

### Requirement: 追記の区切りを送るときも守る
追記の `set_custom_field` は、足す文字列ごとの区切り (`append_seps`: 空白か改行) を持ち、送る直前に Asana の値に足し直すときも、畳み込むときも、その区切りを使う (MUST)。区切りを持たない payload (今までに積んだもの) は空白として送る。
根拠: 実装で書く (design.md 3.3)

#### Scenario: 改行区切りの追記を足し直す
- **WHEN** キャッシュの「PR」が `A` のときに改行区切りで `B` を追記し、送る前に偽 Asana の「PR」が `A\nC` になっている
- **THEN** 偽 Asana に `A\nC\nB` が PUT される

#### Scenario: 区切りを持たない payload
- **WHEN** `append_seps` の無い追記の操作を送る
- **THEN** 今までどおり空白で区切って足す

#### Scenario: 区切りの違う 2 つの追記を畳み込む
- **WHEN** オフラインで「PR」に空白区切りで `B`、続けて改行区切りで `C` を追記する
- **THEN** 1 つの操作になり、送るときに Asana の値に `B` を空白で、`C` を改行で、この順に足す

### Requirement: 作成のカスタムフィールドを断られたらフィールドだけを取りやめる
カスタムフィールドを持つ作成を Asana が 402 で断ったときは全部のフィールドを、400・403・422 でフィールドか選択肢の gid を名指しして断ったときは名指しされたフィールドだけを、理由付きで取りやめ、残りの作成をすぐに送り直さなければならない (MUST)。取りやめたフィールドは取りやめた変更として 1 件ずつ記録し、送った結果に出し、キャッシュの値からも外す。402 のときは、そのワークスペースにカスタムフィールドの断りを記録する。名指しの無い 4xx は今どおり失敗として残す。開始日もある作成の 402 は、フィールドを先に取りやめる。ローカルだけのタスクを送る作成 (`send_to_asana`) には使わず、今どおり手元に戻す。承認待ちの行では書き換えずに承認を保留にし、402 なら断りを記録する。
根拠: 実装で書く (design.md 3 章・3.1)

#### Scenario: プランにカスタムフィールドが無い
- **WHEN** フィールド付きの作成を送り、Asana が 402 で答える
- **THEN** フィールドを外した作成を送り直してタスクが作られ、フィールドは理由付きで取りやめた変更として出て、ワークスペースに断りが記録される

#### Scenario: 名指しの無い 400
- **WHEN** フィールド付きの作成を送り、Asana がフィールドを名指ししない 400 で答える
- **THEN** フィールドを外さず、作成は失敗として残る

#### Scenario: 承認待ちの作成の 402
- **WHEN** 承認したフィールド付きの作成を送り、Asana が 402 で答える
- **THEN** 行の中身は変えずに承認を保留にし、ワークスペースに断りを記録する

#### Scenario: ローカルのタスクの送り
- **WHEN** `send_to_asana` で手元の値付きのタスクを送り、Asana が名指しの 400 で答える
- **THEN** フィールドだけを外して作ることはせず、今どおり手元に戻す

### Requirement: 選んだ変更と前提だけを送る
asagao は、TUI の「未送信」のタブの `y` と CLI の `outbox send <id>` で、選んだ送る前の変更と、その前提だけを、outbox の順に送れなければならない (MUST)。残りは未送信のまま残り、次の同期で送る。前提は、送るロックを取ったあとの outbox から決める。送れたと知らせるのは、選んだ変更が相手に届いて済んだときだけにし、残ったときと、届かずに捨てたときは理由を出す。MCP には出さない。
根拠: Issue #331 (design-331.md)、Issue #455

#### Scenario: 作ったばかりのタスクのコメントだけを送る
- **WHEN** オフラインで作ったタスク A とそのコメント、別のタスク B の期日の変更が未送信で、A のコメントを選んで `y` を押す
- **THEN** A の作成とコメントがこの順に届き、B の期日は届かず未送信に残る

#### Scenario: 送っている間に積まれた変更
- **WHEN** 1 件だけ Asana に送っている間に、ほかのプロセスが新しい変更を積んでロックを取れない
- **THEN** その変更と前提も続けて送り、初めからあった関係の無い変更は残る

#### Scenario: 途中で切れる
- **WHEN** 前提を送ったあとで接続が切れ、選んだ変更が残る
- **THEN** 選んだ変更は送れなかったと理由付きで出て、CLI の終了コードは 0 以外になる

### Requirement: 1 件だけ送るときの前提
順を入れ替えても安全だと決めた種類 (項目の変更・コメント・添付・フォロワー・作業時間・タスクの作成) の前提は、同じ相手への前の変更と、名指しするものを作る・付ける変更と、前の複製とし、ほかの種類と知らない種類の前提は、それより前の Asana の変更の全部とする (MUST)。前提の前提と、同じ承認の変更も入れる。前提に、競合・失敗・承認待ちのタスクの作成か、入れ替えると危ない種類の変更があれば、何も送らずに、先に片付けるものを出す。そのような前提が送っている最中に届かなかったら、残りを送らない。
根拠: Issue #331 (design-331.md 2・3 章)

#### Scenario: 前提が送っている最中に断られる
- **WHEN** 子 C を親 P の外へ出す変更と P の削除が未送信で、P の削除だけを選んで送り、偽の Asana が C の変更を 403 か 404 で断る
- **THEN** P の削除は届かない

#### Scenario: 複製のあとの変更だけを送る
- **WHEN** タスク T の複製と、そのあとの T の期日の変更が未送信で、期日の変更だけを選んで送る
- **THEN** 複製が先に届いてから、期日の変更が届く

#### Scenario: 子を外へ出してから親を消した
- **WHEN** 子 C を親 P の外へ出す変更と、P の削除が未送信で、P の削除だけを選んで送る
- **THEN** C の親の変更が先に届いてから P が消え、C は Asana に残る

#### Scenario: 子を外へ出す変更が失敗している
- **WHEN** 子 C を親 P の外へ出す変更が失敗していて、P の削除だけを選んで送る
- **THEN** 何も届かず、先に片付ける変更の名前が出る

#### Scenario: 前提の作成が失敗している
- **WHEN** 作成が失敗しているタスクの期日の変更を選んで送る
- **THEN** 何も届かず、先に片付ける変更の名前が出る

### Requirement: 届いたかもしれない操作の記録を失わない
操作が届いたと分かったら、送っている間に状態が変わっていても、届いたと記録しなければならない (MUST)。届いたと記録した承認の行は、ほかの状態に戻さない。届いたか分からず、もう一度送ると二重になりうる操作には、送っている間に承認が止まっていても `verify` を付け、次に送る前に照合する。5xx が続いて `failed` にする承認の行も同じ (承認の外の行は、利用者がやり直すとそのまま送る)。照合している間に承認が止まったら、送らない。
根拠: Issue #387 (design-state.md 2.2〜2.3)

#### Scenario: 送っている間に承認が止まり、承認し直す
- **WHEN** 承認の `add_comment` を送っている間にその承認が止まり、Asana はコメントを作ったが答えは 5xx で、利用者が承認し直す
- **THEN** 送る前に Asana を照合して見つけ、コメントは 1 つだけになる

### Requirement: 送る直前に変わった操作は確かめ直す
送れるかを確かめてから送り始めるまでの間に操作の中身が変わったら、送らずに戻し、変わった中身で確かめ直してから送らなければならない (MUST)。
根拠: Issue #387 (design-push.md 2.1)

#### Scenario: 送り始める直前の編集
- **WHEN** 期日の変更を送り始める直前に、同じタスクの名前を変えて同じ操作に合わさる
- **THEN** 期日と名前の両方が Asana に届き、名前の変更は失われない

### Requirement: 断られてローカルに戻したものの答え
上げる作成が断られてローカルに戻したタスクは、一緒に上げたサブタスクも下に足したサブタスクも、作成 1 件につき 1 つ、理由 `rejected` で捨てた変更に記録する (MUST)。CLI の書き込みのあとの文と MCP の `note` は、これを「Asana で削除された」と言わず、ローカルに戻したと答え、`sent` は `false` にする。
根拠: Issue #472; app/pushnow.go (Returned); cli/report.go (pushText); mcpserver/server.go (pushReport); TestPushNowReturnedIsNotDeleted, TestWriteUnderARefusedTask, TestCreateUnderARefusedTask

#### Scenario: サブタスクを作ったら親が断られた
- **WHEN** MCP の `create_task` で上げている途中のタスクの下にサブタスクを作り、その push で親の作成が 400 で断られる
- **THEN** 答えは `sent: false` で、`discarded` に親とサブタスクの作成が `reason: "rejected"` で入り、`note` はローカルに戻したと述べる

### Requirement: 付け直しの要るものを分けて知らせる
作成を断られたタスクに付けていてローカルに置けないものは、削除とも取りやめとも別の見出しで、付いていないので付け直すよう知らせる (MUST)。TUI の 1 行の知らせは、ほかの件数のうち付け直しの要る件数も出す。MCP の `note` も件数を分ける。
根拠: Issue #472; readmodel/discard.go (NotKept); ui/format/format.go (DiscardGroup); tui/write.go (discardStatus); readmodel/sendonly.go (DiscardOf); TestDiscardNotKeptLine, TestDiscardStatusCountsWhatIsNotKept, TestSendOnlyRejectedSaysWhatCameBack

#### Scenario: 作れなかったタスクの添付
- **WHEN** ローカルのタスクを上げる作成が 400 で断られ、その下のサブタスクに付けた添付を取りやめる
- **THEN** 付け直しの見出しの下に理由付きで出し、全文の欄にファイルの場所を出す。「消えたものはありません」とは言わない

### Requirement: 作れなかったタスクの移動は取りやめとして知らせる
作成を断られたタスクの下に作ったタスクの未送信の移動は、取り消して捨てた変更に記録し、取りやめの見出しの下に理由付きで出す (MUST)。
根拠: Issue #472; readmodel/discard.go (DiscardReasonMovedNotMade); TestRefusedTreeUndoesTheMoves

#### Scenario: 下のサブタスクを並べ替えていた
- **WHEN** 上げている途中のタスクの下に作った 2 つのサブタスクの片方を、もう片方の下へ移し、親の作成が 400 で断られる
- **THEN** 2 つとも作った場所でローカルに戻り、移動は取りやめの見出しの下に出る

## 未確認

- `safeToResend` を直接確かめる単体テストはない (push のテストを通して確かめている)。
- #54 (DB のエラーを ErrNotFound にしない) を確かめるテストの関数名。
- 本物の Asana での照合 (検索の反映の遅れが 1 分・5 分で足りるか)。
- 1 回の push で 1 つの操作に 4 手順まで、照合は 1 回まで、を直接確かめるテスト (コードは push.go:185-225, :327-328)。

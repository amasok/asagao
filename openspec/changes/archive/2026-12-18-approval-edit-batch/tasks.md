# タスク

設計のレビューと、利用者の確認の後に実装する。6 つの段 (1・2・3・4a・4b・5) に分け、段ごとに担当を替え、1 つの PR に入る大きさにする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。信用できない入力 (理由・まとめの引数・エディタと web の値) を扱うので、どの段もレビューにセキュリティの観点を入れる。

## 1. 記録とまとめの中身 (store・app。design.md 2・4 章、design-batch.md 2.3〜5 章、design-edit.md 4 章)

- [x] 1.1 `internal/store/schema.go`: 移行 (`approvals.rationale`・`edited_by`・`edited_at`・`edits`・`building`、`desk_activity.approval_edited`)。番号はリーダーに確かめる
- [x] 1.2 `internal/domain/approval`: `Decision` に `Building`・`Rationale`。`CheckRationale` (500 文字・20 行 (U+2028・U+2029 も区切り)・断る文字、何文字目かを言う断りの文)、`MaxBatch = 50`、`Summary` に「ほか N 件」(`approval.go`)。`ValidRef` (`^[a-z][a-z0-9_]{0,15}$`)
- [x] 1.3 `internal/store/approvals.go`: `createApprovalTx` で `building`・`rationale` を一緒に書き、同じ id の行があれば断る。`FinishBatch(ctx, id, seqs)` (Queue の ctx・自分の承認だけ、まだ組み立て中のときだけ `building = 0`、欠けた行は `input_n` に載せない、取り下げられていればエラー)。`entryClosureTx` (承認の行が作るタスクを指す outbox のすべての行と手元のサブタスクを推移的に集め、承認の外のものを名前付きで返す。段 3 の外すでも使う)。`AbandonApproval` (Queue の ctx・組み立て中の自分の承認だけ。外が関わらなければ行を消してキャッシュを戻し `state = 'abandoned'` で残して id を取り消しの一覧に、関われば `building = 2`。`DiscardApproval` の行を消す部分を共通にする)。`SealStaleApprovals` で古い `building = 1` を同じ道で (#292 の行は出さない)。`approvals_send.go`・`approvals_view.go` の承認できる条件に `building = 0`、`approval list --all` の `abandoned`・`build_failed`。`finishQueueTx` の要約に対象の数
- [x] 1.4 `internal/store/approvals_view.go`: `listApprovals` に `ops`・`has_rationale`・`edited`、`GetApproval` に `rationale`・`edited_by`・`edited_at`・`edits` (`termsafe.Unmarshal`)。`internal/readmodel/approval.go`・`approval_read.go` の項目
- [x] 1.5 `internal/store/approvals_note.go`: `approvalNote` に `edited`、`logApprovalTx` で `desk_activity.approval_edited`。`internal/store/desk.go` の `DeskActivityAfter` と `readmodel` の行に `edited` (omitempty)
- [x] 1.6 `internal/app/batch.go` (新): `Batch.Run(ctx, BatchInput)` — 前もっての確かめ (全体 1 MiB、2.3 の表、`internal/dates`、キャッシュの対象、ワークスペース 1 つ、`desk:`・GitHub を断る、`BatchInput.Allow` の呼び出し、`ref` ごとの仮の状態と前の件の仮の当て方)、`$ref` の置き換え、今のユースケース (`CreateTask`・`UpdateTask`・`Move`・`SetParent`・`AddComment`) を同じ ctx で順に、件ごとの `seqs`・`folded_into`、`FinishBatch`、承認が要るときの `AbandonApproval(context.WithoutCancel(ctx), …)`、要らないときの途中までの答え (`ref` と gid の対応)、`dry_run` の予定と `require_confirm` のまとめの `confirm`。書き込みの記録 (#190) の `refused`・`batch_abandoned` の行 (`internal/audit`)
- [x] 1.7 `internal/app/approvals_read.go`: `Show`・`approvalOpView` に `rationale`・`input_n`・`edited`・欄ごとの `agent_after`・外した行 (store の列は段 1、値が入るのは段 3)
- [x] 1.8 テスト: design.md 7 章の 1〜5 (2a〜2e を含む。取り下げで承認の外のものが消えないこと、取り下げた id で作り直せないこと、`FinishBatch` が取り下げられたことを見つけること) の store・app の分 (全部か無し、取り下げの失敗と落ちたときに承認できないこと、`ref` の仮の状態、`seqs`・`input_n`、51 件、理由の断る文字、出来事に理由が出ない)

## 2. エージェントの入り口と見せ方 (MCP・CLI・TUI と web の表示・文書。design-batch.md 2・6・7 章)

- [x] 2.1 `internal/mcpserver/batch.go` (新): `write_batch` (`WriteBatchInput`・`WriteBatchOutput`)。`register.go` の `!ReadOnly` の下で足す (`--pull-only` では隠さない、`pullOnlyHidden` に入れない)。`allow.go`: `writeTools` に足し、`--allow-write` で名前で許したときだけ出す。`BatchInput.Allow` を `AllowsTool(op)`・`checkUpdateArgs`・`createAllowed`・`fieldValuesAllowed` で作る。`audit.go` の `remoteWriteTools`・`dryRunTools` に足す。`approval.go` の `markAwaiting` を答えに、`approvalInstructions` と道具の説明に一文。`approvals.go` の `get_approval` の説明
- [x] 2.2 `internal/cli/batch.go` (新): `asagao batch run --file --reason --reason-file --dry-run --json` (`--file` 1 MiB・`--reason-file` 8 KiB の `io.LimitReader`、`-` 以外は普通のファイルだけ、`--file -` と `--reason-file -` の同時を断る)。`annWrite: remote`。`internal/cli/approval_read.go` の `printApproval` に理由の枠、`printApprovalList` に件数
- [x] 2.3 `internal/tui/approval.go`: `approvalScreenLines` の先頭に理由の枠 (`visible`、各行に `│ `、折り返しと U+2028・U+2029 にも)。`internal/tui` の `visible` (と web の同じ置き換え) でタグ文字と異体字セレクタ (絵文字の直後の U+FE0F を除く) を見える形に、件数、変更の番号 `[n]` (`approvalEntryLines`)。`approvalItemLines` の件数と理由の 1 行 (高さ 30 以上)。`internal/tui/approvalsplit.go`: 下の枠の理由を 3 行まで
- [x] 2.4 `internal/tui/approval.go`: `failed`・`held` の「送った n/m」と、送る途中で止まった行の「送ったかもしれない」(一覧と全画面)。「組み立てに失敗したまとめ」の行 (承認できない) と、`d` の前に消えるもの (承認の外のもの) を名前で並べる確かめ (`internal/app` の `Approvals.DiscardPreview`、`entryClosureTx` を使う)
- [x] 2.5 `internal/webui/screens.go`・`assets`: 理由の枠、件数、変更の番号 (エスケープと見える形の置き換え)
- [x] 2.6 `internal/cli/agentguide.go`: `write_batch`・`batch run` と `get_approval` の `edited` の案内、「人が足した行は `input_n` を持たず `writes[].seqs` と対応しない。そのとき `edited: true` が立つ」、「`write_batch` を許すと 5 種類の書き込みをそれぞれの許可の範囲で使える」。文書: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と `docs/en/`
- [x] 2.8 組 (`group`): `approval.ValidGroup`、`BatchWrite.Group` を前もっての確かめで断る、`FinishBatch` で `edits.groups` (行の番号 → 組) に保存、答えの `group`・読む道の `groups`、TUI・web・`approval show` に組の名前。理由の上限を 500 文字に (`MaxRationaleRunes`、`4*500` のバイトの確かめ)
- [x] 2.7 テスト: design.md 7 章の 1〜5 (2a を含む)・10 の入り口の分 (MCP と CLI の同じ入力で同じ承認、理由の枠、`--read-only`・`--pull-only`・`--allow-write`、`--reason-file` の FIFO と大きさ)

## 3. 書き換え (基本の欄) と外す (store・app・TUI・文書。design-edit.md)

- [ ] 3.1 `internal/store/approvals_edit.go` (新): `EditApprovalEntry`・`ExcludeApprovalEntries` (人の入り口の ctx だけ (web の ctx は段 5 の `WebVerified` の印があるときだけ)、`edited_by` と `edits.history`、状態・封・組み立て中・指紋の確かめ、届いたかもしれない行 (`sent`・`verify`・`sent_at`・`attempts`) を断る、積み重なりの確かめを後の送っていない行すべて (利用者の行を含む) に、外す範囲を 1.3 の `entryClosureTx` で集めて承認の外が関われば断る、`edits` への欄ごとの写し、キャッシュの当て直しと戻しと `reapply*`、`op_count`、要約と指紋)。`approvals_stack.go` の `fieldKeys` を使う。監査の `queued` の行
- [ ] 3.1a 外す・戻すときの組の広げ方: `ExcludeApprovalEntries` (と `u` で戻す道) で、外す行の `edits.groups` の同じ組の行を範囲に足し、`entryClosureTx` の推移的な広げ方と合わせた範囲をくり返して集める。確かめの文で組で広がった行と頼っている行を分けて言う (design-edit.md 3.2)
- [ ] 3.2 `internal/app/approvals_edit.go` (新): `Approvals.Edit`・`Exclude`・`ExcludeClosure` (外す行と承認の外のものを名前で返す)、`EditDoc` の確かめ (`richtext`、上限、`task.CheckMilestoneStart`、`internal/dates`)、出した文と欄ごとに比べて変わった欄だけを差し替える
- [ ] 3.3 `internal/tui/approval_edit.go` (新): `e`・`x` の番号の問い、行の欄の一覧 (書き換えの下書き、`s` で保存、`u` で欄を戻す。段 3 は基本の欄だけ)、エディタのファイル (`edit.go` の `taskDoc`・`parseTaskDoc`・`writeTemp` を使う、256 KiB)、確かめの 1 行。`approval.go` の `handleApprovalScreenKey`・`handleApprovalKey` にキー、`onApproved` と同じく変わったときの読み直し
- [ ] 3.4 `internal/tui/approval.go`・`approvaldiff.go`・`approvalsplit.go`: `fieldChanges` に `✎` と AI の値 (全画面と下の枠)、`v` で「AI の文 → 書き換えた文」の差分、指紋の行の「書き換えで変わりました」、一覧の `✎`。`internal/cli/approval_read.go` の `printApproval` に `(AI: …)` と外した行
- [ ] 3.5 `internal/webui/screens.go`・`assets`: `✎` と AI の値、外した変更
- [ ] 3.6 文書: `docs/tui.md`・`docs/local.md` (`edited` の項目)・`docs/agents.md` と `docs/en/`
- [ ] 3.7 テスト: design.md 7 章の 6〜9 (6a・8a・8b を含む。期日だけを変えたら `html_notes` が 1 バイトも変わらない、`attempts > 0` の行を断る、承認の外の手元のサブタスクがあれば外すのを断って何も消えない、後の利用者の行の値がキャッシュに残る)

## 4a. 書き換え (タスクの行) と足す (app・store・TUI。design-fields.md 2〜4・6 章)

対象の行: `create_task`・`update_task`・`set_custom_field`・`add_tag`・`remove_tag`・`add_follower`・`remove_follower`・`add_project`・`remove_project`・`set_parent`・`add_dependency`・`remove_dependency`・`move_task`。

- [x] 4a.1 `internal/app/approvals_edit.go`: この行の種類の欄の表 (2 章) と足せる欄・行の表 (6.1)、型ごとの確かめ (3 章: 人・プロジェクト・セクション・タスク・タグ・フィールド・決まった値)。欄どうしの組み合わせ (3.1) は行の全部の欄を `create_fields.go` の `createKind`・`resolveNewFields` と `Relations.ResolveFields` にもう一度通し、依存する欄を「選び直してください」にする。親と依存の輪 (キャッシュと送っていない `set_parent`・`create_task` を当ててたどる)、承認の外の仮の gid を断る、同じ承認の前の行を当てた日付の確かめ。表示用の鍵 (`*_name`・`display`) を引き直す
- [x] 4a.2 `internal/store/approvals_edit.go`: 前の値の戻しは `outbox.go` の `discardOpTx` と同じく `undo.go` の `undoers[op.Kind]`、新しい値の当て方は種類ごとの関数 (`outbox_local.go` の `applyFields`、`customfields.go` の `applyCustomFieldOp`、`relations.go` の `applyRelation`、`dependencies.go` の `applyDependency`、移動と親は積むときの関数)、後の行の当て直しは `reapplyUpdates`・`reapplyCustomFieldOps`・`reapplyTagOps`・`reapplyRelationOps`・`reapplyDependencyOps`・`reapplySetParent`・`reapplyParentMoves`・`reapplyMove`。base に無い鍵をキャッシュから足す、前と後の両方の `fieldKeys` での積み重なり、同じ承認の後の行の base の作り直し、`entryClosureTx` の作り直し
- [x] 4a.3 `internal/store/approvals_edit.go`: 欄と行を足す (`AddApprovalRows`、続きの番号、100 行、`edits.entries[].added`・`added_rows`・`history.added`、足した行を外す)、欄を消す (`removed`、キャッシュを base に)、`u` で AI の値に戻す (`entries` から外し、payload とキャッシュを戻し、指紋を作り直す)
- [x] 4a.4 `internal/tui/approval_edit.go`: 欄の一覧にタスクの行の欄、1 行の入力 (日付・数・短い文)、今の選ぶ画面を承認の行の値を返す形で使う: 担当 (`bulkAssignee`・`showBulkAssignee` の選び方)、タグ (`openTagPicker`)、セクション (`openSectionPicker`)、種類 (`openSubtypePicker`)、承認の状態 (`openApprovalPicker`)、カスタムタイプの状態 (`openCustomStatusPicker`)、依存の相手 (`openDependencyTargets`)、フォロワー (`openFollowersFor`)、フィールドの値 (`editFieldsPicker`・`showBulkFieldPicker`・`askField`)、並びの位置 (`openAnchorMove`・`handleAnchorPicker`)、日付 (`openDayPicker`)。候補に「この承認で作る」タスク。`E` で文の欄をまとめてエディタ。`+` で足せる欄と行 (6.4)、`＋` の印、「選び直してください」の印と保存の断り、`u` で戻す、「送らないことにした」の差分
- [x] 4a.5 `internal/app/approvals_read.go`・`internal/cli/approval_read.go`: `added_by_human`・`removed_by_human`・`added_by`
- [x] 4a.6 文書: `docs/tui.md` と `docs/en/`
- [x] 4a.7 テスト: design.md 7 章の 11・12・12a・12b・12d (足した欄の base・記録・差分、足した行の番号と送る順、承認の外の対象と 100 行を断る、無効な選択肢・ほかのワークスペースの人・自分を親・輪になる親・承認の外の仮の gid を断る、タグを T から T2 にしたときのキャッシュと積み重なり、`$ref` への付け替えと外すの範囲、プロジェクトを変えたときの選び直し、消すと戻す)

## 4b. 書き換え (残りの行) (app・store・TUI。design-fields.md 2〜3 章)

対象の行: `create_status`・`update_project`・`update_project_brief`・`create_section`・`rename_section`・`insert_section`・`update_tag`・`create_enum_option`・`move_my_section`・`add_time_entry`・`update_time_entry`・`add_comment`・`update_story` (段 3 の本文のほか無し)・`github.set_field`・`github.create_draft`・`github.create_issue`。

- [ ] 4b.1 `internal/app/approvals_edit.go`: この行の種類の欄と型ごとの確かめ。GitHub の作成は `outbox.StripGitHubMarkers` をかけて印を除いた題と本文を出し、保存のあとに行の `marker` から印を付け直す、`outbox.MaxGitHubTitle`・`MaxGitHubBody`、`repo` はキャッシュにあり `gh_state.generation` が同じものだけ。GitHub のフィールドはキャッシュの Projects の定義の型と選択肢・イテレーション
- [ ] 4b.2 `internal/store/approvals_edit.go`: 前の値の戻しは `undoers[op.Kind]` (GitHub の行は `gh_outbox.go` の戻し方)、新しい値の当て方は `project_fields.go` の `applyProjectFields`・`section_ops.go` の `applySectionOp`・タグ・時間・状況・GitHub の積むときの関数、後の行の当て直しは `reapplyProjectUpdates`・`reapplyBriefEdits`・`reapplySectionOps`・`reapplySectionRenames`・`reapplyTagEdits`・`reapplyTimeEntryOps`・`reapplyStoryOps`・`reapplyGitHubFieldOps`
- [ ] 4b.3 `internal/tui/approval_edit.go`: 残りの行の欄 (文はエディタ、日付と数は 1 行の入力、色・状態の種類・GitHub の単一選択とイテレーションは一覧から選ぶ。GitHub のフィールドの選び方は今の GitHub の Projects の欄の画面を使い回す。場所は scout で確かめる)
- [ ] 4b.4 テスト: design.md 7 章の 12c と、行の種類ごとに書き換え → キャッシュ → 送る値の 1 本ずつ

## 5. web の書き換え (webui・app・store・文書。design-web-edit.md)

- [x] 5.1 `internal/domain/approval`: `WebVerified` の印 (`WithWebVerified`)。`internal/archtest`: `WithWebVerified` を呼ぶのが `internal/app/webapprove.go` の `EditVerified` だけであることを確かめる。`internal/app/webapprove.go`: `EditVerified` (チャレンジの確かめ、画面の指紋、下書きの確かめ、`Edit`・`Exclude` を 1 つのトランザクションで)。`internal/store/approvals.go` の `webWrite` で印のある書き換え・外す・足すの口だけを通し、印を確かめてから `Managing` に切り替える。finish のトランザクションで design-fields.md 3 章・3.1 の確かめ・指紋・届いたかもしれない行・積み重なり・外す範囲をもう一度通す
- [x] 5.2 `internal/webui/server.go`・`guard.go`: `GET /api/edit/options` (その承認のワークスペースだけ、GET にも CSRF のヘッダーと `Sec-Fetch-Site`、`q` は 200 文字まで)・`POST /api/edit/preview`・`/api/edit/begin`・`/api/edit/finish` (今の `/api/` の守り、本文 256 KiB、チャレンジの種類の印・2 分・1 度きり、下書きをセッションに)。`approve.go`・`screens.go`: 保存のあとに画面を作り直し、前の画面を使えなくする
- [x] 5.3 `internal/webui/assets` (`app.js`・`index.html`・`app.css`): 書き換えの欄 (入力・`textarea`・日付・チェックボックス・`select`・候補を引く入力)、「＋ 欄・変更を足す」、「この変更を外す」、preview の確かめ、passkey での保存、`✎` と AI の値。`textContent` だけで入れる
- [x] 5.4 文書: `docs/web.md` と `docs/en/`
- [x] 5.5 テスト: design.md 7 章の 13〜15 (CSRF・Origin・大きさ・UV・チャレンジの使い回し、`WebVerified` の無い web の ctx、TUI と web が同時に、preview と finish のあいだにキャッシュが変わったとき、options がほかのワークスペースのものを返さない)
- [x] 5.6 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-edit-batch -y`)、触った領域の `## Purpose` を見直し (web-approval の「承認のほかの書き込みをさせない」を「承認と、passkey で確かめた承認の書き換えのほかは書かせない」に、write-approval に書き換え・まとめ・理由を)、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

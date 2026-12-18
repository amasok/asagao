# タスク

設計のレビューと、利用者の確認の後に実装する。5 つの段に分け、段ごとに担当を替え、1 つの PR に入る大きさにする。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`、Asana は `fakeasana`。信用できない入力 (理由・まとめの引数・エディタと web の値) を扱うので、どの段もレビューにセキュリティの観点を入れる。

## 1. 記録とまとめの中身 (store・app。design.md 2・4 章、design-batch.md 2.3〜5 章、design-edit.md 4 章)

- [ ] 1.1 `internal/store/schema.go`: 移行 (`approvals.rationale`・`edited_by`・`edited_at`・`edits`・`building`、`desk_activity.approval_edited`)。番号はリーダーに確かめる
- [ ] 1.2 `internal/domain/approval`: `Decision` に `Building`・`Rationale`。`CheckRationale` (2,000 文字・20 行 (U+2028・U+2029 も区切り)・断る文字、何文字目かを言う断りの文)、`MaxBatch = 50`、`Summary` に「ほか N 件」(`approval.go`)。`ValidRef` (`^[a-z][a-z0-9_]{0,15}$`)
- [ ] 1.3 `internal/store/approvals.go`: `createApprovalTx` で `building`・`rationale` を一緒に書き、同じ id の行があれば断る。`FinishBatch(ctx, id, seqs)` (Queue の ctx・自分の承認だけ、`seqs` の行が全部残っているときだけ `building = 0`、欠けていれば取り下げてエラー)。`entryClosureTx` (承認の行が作るタスクを指す outbox のすべての行と手元のサブタスクを推移的に集め、承認の外のものを名前付きで返す。段 3 の外すでも使う)。`AbandonApproval` (Queue の ctx・組み立て中の自分の承認だけ。外が関わらなければ行を消してキャッシュを戻し `state = 'abandoned'` で残して id を取り消しの一覧に、関われば `building = 2`。`DiscardApproval` の行を消す部分を共通にする)。`SealStaleApprovals` で古い `building = 1` を同じ道で (#292 の行は出さない)。`approvals_send.go`・`approvals_view.go` の承認できる条件に `building = 0`、`approval list --all` の `abandoned`・`build_failed`。`finishQueueTx` の要約に対象の数
- [ ] 1.4 `internal/store/approvals_view.go`: `listApprovals` に `ops`・`has_rationale`・`edited`、`GetApproval` に `rationale`・`edited_by`・`edited_at`・`edits` (`termsafe.Unmarshal`)。`internal/readmodel/approval.go`・`approval_read.go` の項目
- [ ] 1.5 `internal/store/approvals_note.go`: `approvalNote` に `edited`、`logApprovalTx` で `desk_activity.approval_edited`。`internal/store/desk.go` の `DeskActivityAfter` と `readmodel` の行に `edited` (omitempty)
- [ ] 1.6 `internal/app/batch.go` (新): `Batch.Run(ctx, BatchInput)` — 前もっての確かめ (全体 1 MiB、2.3 の表、`internal/dates`、キャッシュの対象、ワークスペース 1 つ、`desk:`・GitHub を断る、`BatchInput.Allow` の呼び出し、`ref` ごとの仮の状態と前の件の仮の当て方)、`$ref` の置き換え、今のユースケース (`CreateTask`・`UpdateTask`・`Move`・`SetParent`・`AddComment`) を同じ ctx で順に、件ごとの `seqs`・`folded_into`、`FinishBatch`、承認が要るときの `AbandonApproval(context.WithoutCancel(ctx), …)`、要らないときの途中までの答え (`ref` と gid の対応)、`dry_run` の予定と `require_confirm` のまとめの `confirm`。書き込みの記録 (#190) の `refused`・`batch_abandoned` の行 (`internal/audit`)
- [ ] 1.7 `internal/app/approvals_read.go`: `Show`・`approvalOpView` に `rationale`・`input_n`・`edited`・欄ごとの `agent_after`・外した行 (store の列は段 1、値が入るのは段 3)
- [ ] 1.8 テスト: design.md 7 章の 1〜5 (2a〜2e を含む。取り下げで承認の外のものが消えないこと、取り下げた id で作り直せないこと、`FinishBatch` が欠けた行を見つけること) の store・app の分 (全部か無し、取り下げの失敗と落ちたときに承認できないこと、`ref` の仮の状態、`seqs`・`input_n`、51 件、理由の断る文字、出来事に理由が出ない)

## 2. エージェントの入り口と見せ方 (MCP・CLI・TUI と web の表示・文書。design-batch.md 2・6・7 章)

- [ ] 2.1 `internal/mcpserver/batch.go` (新): `write_batch` (`WriteBatchInput`・`WriteBatchOutput`)。`register.go` の `!ReadOnly` の下で足す (`--pull-only` では隠さない、`pullOnlyHidden` に入れない)。`allow.go`: `writeTools` に足し、`--allow-write` で名前で許したときだけ出す。`BatchInput.Allow` を `AllowsTool(op)`・`checkUpdateArgs`・`createAllowed`・`fieldValuesAllowed` で作る。`audit.go` の `remoteWriteTools`・`dryRunTools` に足す。`approval.go` の `markAwaiting` を答えに、`approvalInstructions` と道具の説明に一文。`approvals.go` の `get_approval` の説明
- [ ] 2.2 `internal/cli/batch.go` (新): `asagao batch run --file --reason --reason-file --dry-run --json` (`--file` 1 MiB・`--reason-file` 8 KiB の `io.LimitReader`、`-` 以外は普通のファイルだけ、`--file -` と `--reason-file -` の同時を断る)。`annWrite: remote`。`internal/cli/approval_read.go` の `printApproval` に理由の枠、`printApprovalList` に件数
- [ ] 2.3 `internal/tui/approval.go`: `approvalScreenLines` の先頭に理由の枠 (`visible`、各行に `│ `、折り返しと U+2028・U+2029 にも)。`internal/tui` の `visible` (と web の同じ置き換え) でタグ文字と異体字セレクタ (絵文字の直後の U+FE0F を除く) を見える形に、件数、変更の番号 `[n]` (`approvalEntryLines`)。`approvalItemLines` の件数と理由の 1 行 (高さ 30 以上)。`internal/tui/approvalsplit.go`: 下の枠の理由を 3 行まで
- [ ] 2.4 `internal/tui/approval.go`: `failed`・`held` の「送った n/m」と、送る途中で止まった行の「送ったかもしれない」(一覧と全画面)。「組み立てに失敗したまとめ」の行 (承認できない) と、`d` の前に消えるもの (承認の外のもの) を名前で並べる確かめ (`internal/app` の `Approvals.DiscardPreview`、`entryClosureTx` を使う)
- [ ] 2.5 `internal/webui/screens.go`・`assets`: 理由の枠、件数、変更の番号 (エスケープと見える形の置き換え)
- [ ] 2.6 `internal/cli/agentguide.go`: `write_batch`・`batch run` と `get_approval` の `edited` の案内、「`write_batch` を許すと 5 種類の書き込みをそれぞれの許可の範囲で使える」。文書: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と `docs/en/`
- [ ] 2.7 テスト: design.md 7 章の 1〜5 (2a を含む)・10 の入り口の分 (MCP と CLI の同じ入力で同じ承認、理由の枠、`--read-only`・`--pull-only`・`--allow-write`、`--reason-file` の FIFO と大きさ)

## 3. 書き換え (基本の欄) と外す (store・app・TUI・文書。design-edit.md)

- [ ] 3.1 `internal/store/approvals_edit.go` (新): `EditApprovalEntry`・`ExcludeApprovalEntries` (人の入り口の ctx だけ (web の ctx は段 5 の `WebVerified` の印があるときだけ)、`edited_by` と `edits.history`、状態・封・組み立て中・指紋の確かめ、届いたかもしれない行 (`sent`・`verify`・`sent_at`・`attempts`) を断る、積み重なりの確かめを後の送っていない行すべて (利用者の行を含む) に、外す範囲を 1.3 の `entryClosureTx` で集めて承認の外が関われば断る、`edits` への欄ごとの写し、キャッシュの当て直しと戻しと `reapply*`、`op_count`、要約と指紋)。`approvals_stack.go` の `fieldKeys` を使う。監査の `queued` の行
- [ ] 3.2 `internal/app/approvals_edit.go` (新): `Approvals.Edit`・`Exclude`・`ExcludeClosure` (外す行と承認の外のものを名前で返す)、`EditDoc` の確かめ (`richtext`、上限、`task.CheckMilestoneStart`、`internal/dates`)、出した文と欄ごとに比べて変わった欄だけを差し替える
- [ ] 3.3 `internal/tui/approval_edit.go` (新): `e`・`x` の番号の問い、行の欄の一覧 (書き換えの下書き、`s` で保存、`u` で欄を戻す。段 3 は基本の欄だけ)、エディタのファイル (`edit.go` の `taskDoc`・`parseTaskDoc`・`writeTemp` を使う、256 KiB)、確かめの 1 行。`approval.go` の `handleApprovalScreenKey`・`handleApprovalKey` にキー、`onApproved` と同じく変わったときの読み直し
- [ ] 3.4 `internal/tui/approval.go`・`approvaldiff.go`・`approvalsplit.go`: `fieldChanges` に `✎` と AI の値 (全画面と下の枠)、`v` で「AI の文 → 書き換えた文」の差分、指紋の行の「書き換えで変わりました」、一覧の `✎`。`internal/cli/approval_read.go` の `printApproval` に `(AI: …)` と外した行
- [ ] 3.5 `internal/webui/screens.go`・`assets`: `✎` と AI の値、外した変更
- [ ] 3.6 文書: `docs/tui.md`・`docs/local.md` (`edited` の項目)・`docs/agents.md` と `docs/en/`
- [ ] 3.7 テスト: design.md 7 章の 6〜9 (6a・8a・8b を含む。期日だけを変えたら `html_notes` が 1 バイトも変わらない、`attempts > 0` の行を断る、承認の外の手元のサブタスクがあれば外すのを断って何も消えない、後の利用者の行の値がキャッシュに残る)

## 4. 書き換え (残りの欄) (app・store・TUI。design-fields.md)

- [ ] 4.1 `internal/app/approvals_edit.go`: 行の種類ごとの欄の表 (design-fields.md 2 章) と足せる欄・行の表 (6.1) と型ごとの確かめ (3 章: 人・プロジェクト・セクション・タスク・タグ・フィールド・GitHub のフィールド・決まった値)。親と依存の輪 (キャッシュと送っていない `set_parent`・`create_task` を当ててたどる)、承認の外の仮の gid を断る、同じ承認の前の行を当てた日付の確かめ。表示用の鍵 (`*_name`・`display`) を引き直す
- [ ] 4.2 `internal/store/approvals_edit.go`: 欄と行を足す (`AddApprovalRows`、続きの番号、100 行、`edits.entries[].added`・`added_rows`・`history.added`、足した行を外す)。種類ごとのキャッシュの戻しと当て直し (タグ・フォロワー・所属・移動・親・依存・フィールド・プロジェクト・セクション・タグ・時間・GitHub のフィールド)、base に無い鍵をキャッシュから足す、前と後の両方の `fieldKeys` での積み重なり、同じ承認の後の行の base の作り直し、`entryClosureTx` の作り直し
- [ ] 4.3 `internal/tui/approval_edit.go`: 欄の一覧に残りの欄、1 行の入力 (日付・数・短い文)、今の選ぶ画面 (`openTagPicker`・`openSectionPicker`・`openSubtypePicker`・`openCustomStatusPicker`・`openDependencyTargets`、担当・フォロワー・プロジェクト・フィールドの値の選ぶ画面) を承認の行の値を返す形で使う。候補に「この承認で作る」タスク。`E` で文の欄をまとめてエディタ。`+` で足せる欄と行を選ぶ (design-fields.md 6.4)、`＋` の印
- [ ] 4.4 文書: `docs/tui.md` と `docs/en/`
- [ ] 4.5 テスト: design.md 7 章の 11・12・12a (足した欄の base・記録・差分、足した行の番号と送る順、承認の外の対象と 100 行を断る、無効な選択肢・ほかのワークスペースの人・自分を親・輪になる親・承認の外の仮の gid を断る、タグを T から T2 にしたときのキャッシュと積み重なり、`$ref` への付け替えと外すの範囲)

## 5. web の書き換え (webui・app・store・文書。design-web-edit.md)

- [ ] 5.1 `internal/domain/approval`: `WebVerified` の印。`internal/app/webapprove.go`: `EditVerified` (チャレンジの確かめ、画面の指紋、下書きの確かめ、`Edit`・`Exclude` を 1 つのトランザクションで)。`internal/store/approvals.go` の `webWrite` で印のある書き換え・外すの口だけを通す
- [ ] 5.2 `internal/webui/server.go`・`guard.go`: `GET /api/edit/options`・`POST /api/edit/preview`・`/api/edit/begin`・`/api/edit/finish` (今の `/api/` の守り、本文 256 KiB、チャレンジの種類の印・2 分・1 度きり、下書きをセッションに)。`approve.go`・`screens.go`: 保存のあとに画面を作り直し、前の画面を使えなくする
- [ ] 5.3 `internal/webui/assets` (`app.js`・`index.html`・`app.css`): 書き換えの欄 (入力・`textarea`・日付・チェックボックス・`select`・候補を引く入力)、「＋ 欄・変更を足す」、「この変更を外す」、preview の確かめ、passkey での保存、`✎` と AI の値。`textContent` だけで入れる
- [ ] 5.4 文書: `docs/web.md` と `docs/en/`
- [ ] 5.5 テスト: design.md 7 章の 13〜15 (CSRF・Origin・大きさ・UV・チャレンジの使い回し、`WebVerified` の無い web の ctx、TUI と web が同時に)
- [ ] 5.6 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-edit-batch -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

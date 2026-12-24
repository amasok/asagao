# 設計: 全体の進め方と安全の守り方

段ごとの中身は分けて書く。担当は、この文書と自分の段の文書だけを読めばよい。

| 文書 | #387 の項目 |
|---|---|
| design-state.md | 1 (行を選ぶ条件)、2 (移り変わりの表) |
| design-push.md | 3 (`pushEntry`) |
| design-edit.md | 4 (承認の編集の登録表)、5 (`editField`) |
| design-task.md | 6 (タスクの編集、まとめ書き) |

前提: #383 (ブランチ `fix-store-bugs`) が main に入っている。送り済みの行の除外、初期化する表の一覧、長さの上限、まとめ送りが止まったときの承認の決着は、もう直っているものとして書く。行番号はそのブランチのもの。

## 1. 段と順番

1 段で 1 PR。スキーマは変えないので、どの段のあとでもリリースでき、前の版に戻しても同じ DB が読める。

| 段 | 中身 | 前に要る段 | 並行できる段 |
|---|---|---|---|
| 1 | 今の動きを固定するテスト、`outbox.State`、行を選ぶ条件 | #383 | なし (store の約 30 ファイルに触る) |
| 2a | 移り変わりの表と、Asana の行の書き換え | 1 | 5 |
| 2b | GitHub の行と承認の書き換え | 2a | 4a・4b、5 |
| 3 | `pushEntry` | 2b | 4a〜4c、5、6a、6b |
| 4a | 承認の編集: 関係 | 2a | 2b、3、5 |
| 4b | 承認の編集: タスクの欄・カスタムフィールド・移動・親・文 | 4a | 2b、3、5 |
| 4c | 承認の編集: プロジェクトなどと GitHub、domain の一覧 | 2b、4b、5 | 3 |
| 5 | `editField` | 1 | 2a、2b、3、4a、4b |
| 6a | タスクの編集を 1 トランザクションに | 4c | 3 |
| 6b | まとめ書きの 1 件の型 | 6a | 3 |

- 2 と 3 は並行しない (#387)。3 は「書き換えの関数は表にあるものだけ書く」ことを前提に組む。
- 4a〜4c と 6a は、同じ store のファイル (`tags.go`・`relations.go`・`customfields.go`・`field_ops.go`) を分けるので並行しない。
- 2b と 4a は、どちらも `store/approvals_send.go` に触る。関数は別 (2b は `ApproveApproval`・`stopApprovalTx` など、4a は `undoApprovalOpsTx` の当て直しの並び)。あとに入れるほうが合わせる。
- 同時に動かすのは 2 本まで。勧める流れは「1 → 2a → 2b → 3」と、その横で「5 → 4a → 4b → 4c → 6a → 6b」。
- 途中でやめてもよい。1 と 2 だけでも、書き忘れと危ない書き換えは防げる。

## 2. 二重送信と、承認していない中身の送信を防ぐもの

今これを守っているのは次の 5 つで、この変更では 1 つも外さない。

| 守り | 場所 |
|---|---|
| 送る権利は `pending → sending` の書き換えに成功した 1 つだけが持つ | `store.BeginSend`・`BeginGitHubSend`・`BeginGitHubCreate` |
| push は place ごとのロックの中だけ | `sync/push.go` の `locked`、`ghsync` のロック |
| 届いたか分からない行は `verify` を付け、送る前に照合する | `reconcile`、GitHub の印と今の値 |
| 承認の行は、送る直前に署名・指紋・写し・期限・承認の状態を確かめる | `approval.Check`、両方の `checkApproved` |
| 送った行は `sent` で残し、鍵の側でも使用済みにする | `finishSentTx`、`Key.Revoke` |

段ごとに、これを守るテスト。どれも今あるもので、消したり弱めたりしない。期待値を変えてよいのは、design に「変える」と書いたものだけ。

| 段 | 二重送信 | 承認していない中身 |
|---|---|---|
| 1・2a | `TestAttackOnlyLostAnswerMakesOnce`、`TestAttackBatchConcurrentPush`、`TestAttackTwoPushesAtOnce` | `TestAttackPendingRowsOfAStoppedApproval`、`TestApprovalAttackNothingAwaitingIsPending`、`TestAttackSentEntryWrittenBackWhileApprovalSends` |
| 2b (`ghsync`) | `TestAttackLostAnswerAfterApplied`、`TestApprovalCreateIssueLostAnswerMadeOnce`、`TestCommentAttackTwoPushes`、`TestAttackConcurrentPushes` | `TestApprovalFieldSentOnlyOnceApproved`、`TestApprovalFieldRevokedEntryIsNotSentAgain`、`TestApprovalFieldStoreTamperIsHeld` |
| 3 | `TestAttackCommentAnswerLostIsNotDuplicated`、`TestAttackBatchKeeps500GivesUp`、`TestAttackBatchVerifyEntryNotBatched` | `TestAttackPartlySentThenRefusedThenApprovedAgain`、`TestApprovalAsanaChangedIsHeld`、`TestAttackForgedRowsAreNotSent` |
| 4・5 | (送信に触らない) | `TestAttackStaleFingerprintWritesNothing`、`TestAttackRefusedInputWritesNothing`、`TestAttackAgentsRefused`、`TestAttackFieldEditsRefuseEveryoneButTUI` |
| 6 | (送信は入り口のまま) | `TestApprovalAttackOneCallManyTransactions`、`TestApprovalAttackUndecidedWritesLeaveNothing` |

足りないのは「送っている途中で承認が止まる・承認し直される」場面。design-state.md 3 章のテストを段 1 で足す。

## 3. 先に足す「今の動きを固定するテスト」

コードを動かす前に、別のコミットで足す。今のコードで通ることを確かめてから直す。

1. **状態の総当たり** (段 1、`store/outbox_moves_test.go`): 状態を書き換える公開関数のそれぞれを、6 つの状態 × 承認の行か × `verify` の有無の行に 1 回ずつ呼び、呼んだあとの `state`・`verify`・`attempts`・`sent_at`・`last_error`、または行が無くなったことを (もう行が無い id も)、1 つの表 (Go の値) と比べる。段 2 で変わったマスが、そのまま「動きの変更」の一覧になる。
2. **選ぶ条件の総当たり** (段 1、`store/outbox_states_test.go`): 当て直す・数える・印を付けるなどの公開の結果を、6 つの状態の行で見る表。
3. **1 件の送信の総当たり** (段 3、`sync/push_outcomes_test.go`): 照合の答え (届いていた・開始日なしで届いていた・無い・早すぎる・候補が複数・404・401・403・5xx・429・通信断) × 承認の行か × 作成のあとの移動か、について、送った数、残った状態、`PushResult` の数、push が止まったか。Asana は偽サーバー、時計は引数。
4. **編集して戻すと元どおり** (段 4a): 今の `TestAttackEditThenRevertRestoresAll`・`TestAttackRowsOfEveryKindLeaveNoTraceWhenTakenOut` に、直せる欄 (`approval.DocFields`) のある全部の種類を通す表を足し、キャッシュの全部の表を比べる。
5. **タスクの編集の行** (段 6a): MCP の `update_task` と `write_batch` の update で、全部の引数を 1 回で渡したときに積まれる行の種類・順番・payload・base。

固定時間は待たない (ADR 0014)。並行のテストは、偽サーバーが要求を受け取ったことを合図に進める。

## 4. 移行の途中の危なさ

- **古い版と新しい版が同時に動く。** 開いたままの TUI は古い版の書き換えを続ける。スキーマも状態の名前も変えないので、どちらが書いた行も両方が読める。新しい版だけが断る書き換えを古い版が行っても、今と同じ結果になるだけ。`approval.Check` と照合は両方の版で働く。
- **途中の段では、表を通る書き換えと通らない書き換えが混ざる。** archtest に「まだ通っていないファイル」の許可リストを置き、2a で足し、2b で空にする。混ざっている間、通っていないものは今までどおり動く。
- **表に漏れがあると、正しい書き換えが黙って捨てられる。** この変更でいちばん怖い。防ぎ方は design-state.md 2.4。
- 段 3 は 1 つの PR の中で「型を足す → 段に分ける → 古い分岐を消す」をコミットに分け、コミットごとに 3 章の 3 を通す。

## 5. 決めたこと (捨てた案)

| 決めたこと | 捨てた案と理由 |
|---|---|
| 表は domain の純粋な Go の値、書き換えは store の 1 つの関数 | SQLite の trigger や CHECK で守る: スキーマが変わり、開いたままの古い版の書き込みが急に失敗する |
| 送り始める・戻す側は元の状態を厳しく見て、届いた・分からないと記録する側は必ず記録を残す | 全部を厳しく見る: 送っている間に承認が止まると、届いた記録が消えて二重に送る |
| 表に無い移り変わりは「何もせず、行をそのまま残す」 | エラーで push を止める: 1 行のために全部の送信が止まり続ける |
| 表は Asana と GitHub で 1 つ、送信器は 2 つのまま | place ごとに表を分ける: 違いは 1 か所 (競合に気づく時) だけで、2 つ書くとずれる。送信器を 1 つにする: まとめ方・上限・照合が違い、危険のわりに得るものが少ない |
| 承認の編集は `undoers` と同じ「種類ごとの登録」 | 種類ごとに型を作る: 多くの種類が同じ関数を使うので、型が増えるだけ |
| タスクの編集は store の 1 つの関数がトランザクションを持つ | ctx にトランザクションを隠して今の関数を入れ子で呼ぶ: どこまでが 1 つか読んで分からず、`s.db` を直接読む関数が混ざると古い値を読む |
| まとめ書き (`write_batch`) は 1 件ごとのトランザクションのまま | 全体を 1 つにする: 承認の要らないときの「何件目まで書けた」の知らせ方が変わる |

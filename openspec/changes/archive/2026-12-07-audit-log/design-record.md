# 設計 (分冊): どこで、何を記録するか

design.md の 2 章の 2.1〜2.4 と 2.6。章の番号は design.md と同じ。行の例と項目の一覧は design.md 2.5。

### 2.1 `queued`

- **`saveOp` 1 回につき 1 行。** 入れた・既存の 1 件に重ねた (fold) トランザクションが確定した直後に書く。`DeskSendTask` のように 1 回の呼び出しで何件も積むものは、何行にもなる。1 回の入り口の呼び出しから出た行には同じ `call` (でたらめな 16 文字) を付け、まとめて読めるようにする。
- `saveOp` に「この書き込みの前と後」(`changes`) を渡す引数を足す。fold で重ねても、行に出るのはその書き込みの分だけ (2.4)。トランザクションの中では行を溜め、確定のあとで書く。失敗したら捨てる。
- **outbox の 1 件を消す・作り直すのも記録する。** 手元の書き込みが未送信の 1 件を消すことがある (元の場所に戻した移動、元の値に戻した項目、取り消したタグや関係、時間の記録を戻した、未送信のタスクを消した、など。store の `DELETE FROM outbox` は約 25 か所)。これを 1 つの関数 `dropQueued(tx, id, why)` にまとめ、確定のあとで `result: "discarded"`・`reason.code: "superseded"` を書く (`by` はその書き込みの主)。消すきっかけになった書き込みそのものも、`changes` 付きの `queued` を書く (`op` は消した 1 件の番号、`"cancels": true`)。`requeue` (列の後ろへ入れ直す) は、古い番号の `discarded`・`requeued` と、新しい番号の `queued` (`prev_op` に古い番号) の 2 行にする。`archtest` ではなく、store のテストで、`DELETE FROM outbox` を書く関数が `dropQueued` のほかにないこと (push の完了・`reset`・`discard.go` を除く) を、ソースを読んで確かめる。
- **主 (`audit.Who{By, Tool}`) は ctx に載せる。** 載っていない書き込みは、書き漏れにせず、プロセスの入り口 (`Log` が持つ。2.6) を `by` に、`tool: "unknown"` で記録する。store に記録を持たせたテスト (`testing.Testing()`) では、主も次の印もないとエラーにし、入り口のテストで載せ忘れが見つかるようにする。
- **push の中の書き換えは、印で外す。** `Pusher.Push`・`Syncer.Run`・ghsync の push は、ctx に `audit.Internal` を付ける。この印があれば `queued` を書かない (作ったタスクの移動、照合のやり直し、`ReplaceLocalTaskGID` など)。`dropQueued` も、印があれば書かない (push の行き先は 2.2 の包みが書く)。
- 主の載せ方: MCP は `addTool` の包み、CLI は `PersistentPreRunE` (命令の語を `tool` に)、TUI は `tui.New` に渡す ctx に `Who{By: tui}` を載せる。TUI の `tool` は outbox の種類 (`update_task` など)。

### 2.2 `result`

送った結果は、呼び出し側でなく **store のポートを包んで** 書く。`CompleteOp` などは各送り方の中で呼ばれ (internal/sync の 26 か所)、`handleOutcome` に戻ったときには outbox から消えているため。包みは、元のメソッドを呼ぶ **前に** `GetOp(id)` で 1 件を読み、行を書いてから元のメソッドを呼ぶ (2.2 の「書く順」)。

Asana (`internal/sync/ports.go` の `PushStore` を包む `auditedPushStore`):

| メソッド | result | reason.code |
|---|---|---|
| `CompleteOp`・`CompleteCreate`・`CompleteComment`・`CompleteUpload`・`CompleteStatus`・`CompleteTimeEntry`・`CompleteCreateSection`・`CompleteCreateEnumOption`・`CompleteBriefOp`・`CompleteDelete` | `sent` | — |
| `RecordStartOnIgnored` | `sent` (`note`) | — |
| `MarkOpConflict` (batch で一緒に送った分を含む) | `conflict` | — |
| `MarkOpFailed` (`handleError`・`dropGone` の中・照合の `isRejected`・`ambiguous`・`CheckAsanaOnly` の失敗) | `failed` | `rejected`・`ambiguous`・`other` |
| `DiscardGoneOp`・`DiscardDeletedTask` | `discarded` | `gone` |
| `DiscardRejectedSend` (handled のとき) | `discarded` | `rejected` |
| `DiscardChangedFieldOp` | `discarded` | `before_changed` |
| `WithdrawMilestone`・カスタムタイプと開始日を引っ込める分 | `discarded` または `sent` (`note`) | `withdrawn` |
| `DropNotificationMarks` | `discarded` | `inbox_read_only` |

GitHub (`internal/ghsync` の store のポートを包む): `CompleteGitHubField`・`GitHubCreateMade` → `sent`、`MarkGitHubOpConflict` → `conflict`、`MarkGitHubOpFailed` → `failed`、`DiscardGitHubGoneOp` → `discarded`・`gone`。

- 照合で「すでに届いていた」(`matched`) と分かって完了したときは `"verified": true`。
- **書かないもの**: 保留 (`ReleaseNotSent`・`ReleaseOp`・`HoldOp`・`MarkOpVerify`・`MarkGitHubOpVerify`) と、オフライン・429・ログイン切れで止まった分。次の push で行き先が決まったとき 1 行書く。
- **利用者が捨てた・やり直した**: `app.Outbox.Resolve` (CLI の `outbox resolve`・MCP の `resolve_outbox`・TUI の outbox の画面) で捨てたら `discarded`・`user_discarded`、その操作の主を `by` に。`retry`・`keep_local` は積み直しなので `queued` を 1 行 (`tool` は `resolve_outbox` など)。`reset` で消えた未送信は 1 件 1 行の `discarded`・`reset`。
- **書く順**: 包みは、記録を書いてから元のメソッド (store の完了) を呼ぶ。間でプロセスが落ちると、次の push が照合して同じ 1 件にもう一度 `sent` (`verified: true`) を書く (二重)。逆の順だと、落ちたときに行が無くなる (書き漏れ)。書き漏れは見つけられないので、二重の側に倒す。行には outbox の `attempts` を入れる。読み手は `sent` だけを `op`+`queued_at` でまとめる (`failed` は、retry のあとの本当の 2 回目もあるので、`attempts` で分ける)。
- `by` は **送ったプロセスの入り口** (2.6)、`tool` は `push` (同期の中でも、書き込みの直後の push でも同じ)。だれが書いたかは同じ `op` の `queued` の行を見る。

**直接送る書き込み** (outbox を通らない) は、wire で次を包み、成功でも失敗でも `result` を 1 行書く (`op` はなし、`tool` はメソッドに当たる名前)。

- `app.OnlineWriter` (`internal/app/online.go`) の 6 つ: `CreateProject`・`SetProjectArchived`・`SetProjectMembers` (app の `ChangeMembers`)・`InstantiateTask`・`InstantiateProject`・`DuplicateProject`。
- 手元のプロジェクトの送信で使う `DeskProjectAPI` (`createProject` → `CreateProjectUnchecked`、`EnsureSections` の節の作成と名前の変更)。
- `asagao api` の `POST`・`PUT`・`DELETE` (方法とパスだけ。design-file.md 6.3)。

失敗は `failed`、送る前に止まったもの (API のクライアントがない・つながらない・名前が引けない・トークンがない) は `failed`・`offline`。送ったあとで切れたもの (届いたかもしれない) は `other`。作ったあとで続きが失敗したもの (作ったものとエラーの両方が返る) は `sent` に `note: made_with_error`。接続の前に止まるもの (`Remote` がつながらない、`Online` の `errOffline`) は包みまで届かないので、MCP と CLI では `refused`・`offline` になる。

### 2.3 `refused`

今ある断り方の範囲で、**Asana・GitHub に書く道具** の呼び出しが、何も書かずにエラーで終わったら 1 行。手元だけの道具 (`desk:` の作成・編集など) は対象にしない。

- 対象の印: MCP は道具の一覧 (`mcpserver` の `remoteWriteTools`)、CLI は命令の `Annotations["asagao/write"] = "remote"`。手元のデータから送る道具 (`send_to_asana`・`send_comment_to_asana`・`send_to_github` など) は対象に入る。
- 2.1 の包みが、呼び出しの間にその `call` で書いた `queued`・`result` の行を数え、0 行でエラーなら `refused`。1 行以上なら書かない (二重にしない)。
- `reason.code` はエラーの型から決める: `invalid_argument`・`too_large`・`not_found`・`agent_send_off` (`app.ErrAgentSendOff`)・`confirm_mismatch` (#165 の項目の札、手元から送るときの札)・`plan`・`offline`・`other`。
- `target` は、引数の対象を指す値 (MCP の `task`・`gid`・`project`・`comment` など、CLI の位置引数の先頭) を、解決せずに文字列のまま入れる (design.md 4 章の上限で切る)。`kind` は道具から決まる。分からなければ `target` を出さない。
- MCP の SDK が引数の形で断ったもの、cobra のフラグの誤りは、道具の関数に届かないので書かない。
- **TUI は `refused` を書かない。** TUI は人が操作し、断りは画面に出ている。TUI の書き込みは多くのファイルに散らばり、数える共通の所がない。`queued` と `result` は TUI も同じに出る。

### 2.4 欄ごとの前と後 (`changes`)

- `queued`: 欄の名前ごとに `{"before": …, "after": …}`。`before` は書き込みの前のキャッシュの値 (今 `UpdateTaskLocal` が outbox の `base` に入れるのと同じ値)、`after` は新しい値。作る書き込みは `before` を、消す書き込みは `after` を出さない。
- `result`: outbox の 1 件の `base` と `payload` (fold で重なったあとの、実際に送ったもの) から作る。
- 欄の名前は outbox の payload の名前 (`name`・`due_on`・`notes`・`custom_fields.<gid>`・`text` など)。
- 関係の書き込み (タグ・フォロワー・プロジェクト・依存) は `changes` でなく `item: {"gid","name"}`。
- 添付のアップロードは、ファイル名 (パスの最後だけ) と大きさだけ。手元のパスは書かない。

### 2.6 プロセスの入り口

`audit.Log` は作るときに、そのプロセスの入り口 (`tui`・`cli`・`cli:agent`・`mcp:<名前>`。MCP はクライアントが名乗ったあと) を持つ。`result` の `by` と、主のない `queued` の `by` はこれを使う。

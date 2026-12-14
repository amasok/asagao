# 設計: エージェントの書き込みを承認待ちに積み、人が承認したものだけを送る (Issue #246)

送る前後の確かめとすり抜けの検討は design-send.md、TUI の画面は design-tui.md、MCP の応答・`approval list|show` の形は design-read.md。作りは yugao の ADR 0100 (承認・指紋・署名・送る前の確かめ) と ADR 0112 (2 つ目の人の入口 `user:web`) を写す。

## 1. 今の形と、足すもの

- 書き込みは入口 (TUI・CLI・MCP) → `app` のユースケース → store の `*Local` で outbox に積み、`sync.Pusher` (Asana)・`ghsync` の push (GitHub) が `state = 'pending'` の行を送る。入口は呼び出しごとに `audit.WithWho(ctx, {By, Tool})` を付ける (`mcpserver/audit.go` の `auditCall`、`cli/audit.go` の `startAudit`)。
- outbox の行を足す・書き換えるのは `saveOp`、消すのは `deleteOps`・`dropQueued`・`dropQueuedWhere`・`discardLocalTask` ほか (`grep -n "FROM outbox\|UPDATE outbox\|DELETE FROM outbox" internal/store` で 44 か所)。
- outbox を通らずに直に書く道がある: `asagao api` の書き込み、`app/online.go` のプロジェクトの作成・アーカイブ・メンバー・テンプレートからの作成・複製、手元のプロジェクトを送る `ProjectAPI` (`CreateProjectUnchecked`・`EnsureSections`)。
- 足すもの: 承認の方針 (2 章)、承認待ちに積む (3 章)、TUI の承認 (4 章)、送る前後の確かめ (design-send.md)、読む道 (design-read.md)。

## 2. 設定と、方針の決め方

```toml
[write]
approval = "required"   # "off" (既定・今のまま) | "required"
```

- `settings.WriteConfig.Approval string` (`toml:"approval"`)。`off`・`required` 以外は設定の誤り (`config.validate`)。
- `wire.reloadApproval() (bool, error)`: 書き込みのたびに読み直す (`reloadRequireConfirm` と同じ)。次のときは required: 値が `required`、設定ファイルが読めない・誤り (エラーも返す)、他人が書ける (`config.Load` が `Write.OthersCanWrite = true` を立てる)。ファイルが無いときは `off`。
- `asagao mcp --require-approval` (`mcpserver.Server.RequireApproval`): 設定によらず required。設定で切れない。`--read-only` と一緒でもよい。
- 方針は入口が呼び出しごとに決め、ctx に入れる (3.1)。TUI は決めない (人の入口)。

## 3. 積む

### 3.1 入口が呼び出しごとに決める

- 新しい純粋のパッケージ `internal/domain/approval`: 状態・ID・指紋・署名の文 (6 章)・ctx の印。
  - `Decision`: `Off` か `Queue{ID, By, Tool}`。`WithDecision(ctx, d)`・`DecisionFrom(ctx)`。
  - `NewID(rand io.Reader) string`: `apv_` と 20 文字の小文字の base32。
- MCP: `auditCall` が、道具の一覧によらず **呼び出しのたびに** 方針を読み、required なら `Queue{新しい ID, s.actor(ctx), tool}`、でなければ `Off` を入れる。読めないときは required。
- CLI: `startAudit` が、コマンドによらず呼び出しのたびに同じことをする。required のときは書き手 (`cli`・`cli:agent`) によらず Queue (#204: 名乗りは自己申告)。
- **決めていない書き込みは断る**: store は、`Who.By` が `mcp:*`・`cli`・`cli:agent` なのに `DecisionFrom` が無い ctx で outbox を変えようとしたら `ErrApprovalUndecided` で断る。Who の無い ctx (store のテスト)・`tui`・push の内部 (`audit.IsInternal`) は今のまま。入口が新しい道で決め忘れても、黙って送られない。
- 呼び出しの終わり (`auditCall`・`startAudit` の後始末) で、その承認に封 (`sealed_at`) をする (3.3)。

### 3.2 store に積む

- 移行 36 (`schema.go` の末尾):

```sql
CREATE TABLE approvals (
	id          TEXT PRIMARY KEY,               -- apv_…
	scope       TEXT NOT NULL DEFAULT '',       -- Asana のワークスペースの gid、GitHub は 'github'
	kind        TEXT NOT NULL DEFAULT '',       -- 呼び出し: MCP の道具の名前か CLI のコマンドの語 (Who.Tool)
	summary     TEXT NOT NULL DEFAULT '',       -- 1 行、60 文字まで (6.3)
	created_by  TEXT NOT NULL DEFAULT '',       -- mcp:<名前> | cli:agent | cli
	created_at  TEXT NOT NULL,
	sealed_at   TEXT NOT NULL DEFAULT '',       -- 呼び出しが終わった (3.3)
	op_count    INTEGER NOT NULL DEFAULT 0,     -- 封のときの行の数
	state       TEXT NOT NULL DEFAULT 'awaiting_approval',
	account     TEXT NOT NULL DEFAULT '',       -- Asana の自分の gid (GitHub は login)
	fingerprint TEXT NOT NULL DEFAULT '',       -- 今の指紋 (積んだとき、承認で作り直す)
	approved_by TEXT NOT NULL DEFAULT '',       -- user:tui (#247 で user:web)
	approved_at TEXT NOT NULL DEFAULT '',
	reason      TEXT NOT NULL DEFAULT '',       -- held・failed のわけ
	result      TEXT NOT NULL DEFAULT '{}',     -- 送った後に読み直した値
	mismatch    INTEGER NOT NULL DEFAULT 0,
	finished_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX approvals_state ON approvals(state, created_at);
ALTER TABLE outbox ADD COLUMN approval_id  TEXT NOT NULL DEFAULT '';
ALTER TABLE outbox ADD COLUMN approval_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE outbox ADD COLUMN approved     TEXT NOT NULL DEFAULT '';  -- 承認の写し (6.2)
ALTER TABLE outbox ADD COLUMN signature    TEXT NOT NULL DEFAULT '';
CREATE INDEX outbox_approval ON outbox(approval_id) WHERE approval_id <> '';
```

- outbox の行の状態に `awaiting_approval` と `sent` (承認の行が送れた。承認が終わるまで残す、design-send.md 1.3) を足す。
- `approved_by` に CHECK は付けない (#247 で `user:web` を足すとき表を作り直さずに済む)。値は `approval.ApprovedBy` (`user:tui`・`user:web`) で store の `ApproveTx` が確かめる。
- `Queue` の ctx で新しい行を積むとき: 行の `state = 'awaiting_approval'`、`approval_id`・`approval_seq`。最初の行で `approvals` の行を作り、同じトランザクションの最後に `summary` と `fingerprint` (before はキャッシュの base) を書き直す。
- 添付 (`upload_attachment`) は、積むときに元のファイルの場所・大きさ・SHA-256 を payload に入れる (指紋に入り、送る直前にキャッシュの写しの SHA-256 を確かめる)。

### 3.3 行を変える道を承認の中に閉じる

- **関所 `guardRows(ctx, tx, rows)`**: outbox の行を書き換える・消す低い層 (`saveOp`・`deleteOps`・`dropQueued`・`dropQueuedOp`・`dropQueuedWhere`・`discardLocalTask` と、1 章の 44 か所のうち行を変えるものすべて) が、変える前に通る。効くのは次の 2 つの ctx だけ。
  - `Queue` の ctx: 行の `approval_id` が自分の承認 ID と違えば (人の行・ほかの承認の行) `ErrApprovalFold`。
  - 人の ctx (`Who.By` が `tui`、`off` の `cli`): 承認の行 (`approval_id <> ''`) を変えようとすれば `ErrApprovalFold`。人が自分の未送信の作成 (タスク・コメントほか) を捨てるとき、それを参照する承認の行があれば巻き込まずに断り、「承認待ち apv_… がこれを使っています。先に承認待ちを捨ててください」と出す。
  - 通すもの: push の内部 (`audit.IsInternal`: local gid の置き換え・`dropGone`・照合) と、`Approvals` の道 (`Approve`・`Discard`・`SettleApprovals`、ctx に `approval.Managing` の印)。Who の無い ctx (store のテスト) も今のまま。
- **畳み込み・打ち消しの探し方**も承認の中だけを見る (`foldScope(ctx)`: `AND approval_id = ?`)。`findUpdateOp`・`findOp`・`findMoveOp`・`findUnsentCreate`・`cancelUnsentTag` (tags.go)・関係 (relations.go)・依存 (dependencies.go)・`unsentCreate` (comment_edits.go) ほか。見つからなければ新しい行を積む (打ち消さない)。
- **人が作った未送信のものを消す道は断る**: `Queue` の ctx で、ほかの承認や人の未送信の作成 (タスク・コメント・タグ・セクション・時間) を消す・手元のサブタスクのあるタスクを消す (`deleteLocalTask`・`delete_task` の `locals`) は `ErrApprovalFold`。
- **封**: `saveOp` は、封をした承認・`awaiting_approval` でない承認への追加を断る。`Prepare`・`Approve` は封をした承認だけを扱う。呼び出しが途中で落ちたものは、10 分たてば `ListApprovals` が封をする。
- **人の書き込みと重なる欄** (design-tui.md 6 章): 承認待ちの行が変えた欄を TUI で書くときは、キャッシュ (承認待ちの値) でなく、その行の base (Asana の値) から編集を始め、「承認待ちの変更があります」と出す。人の行の base もその値にする。承認を捨てた後は、残った行をキャッシュに当て直す (`reapplyUpdates`・`reapplyTagOps` ほか)。

### 3.4 送らない・数えない

- `PendingOps`・`PendingGitHubOps` は `state = 'pending'` だけを取るので、承認待ちの行は送られない。`PendingNotificationMarks` (`sendAlong`)・`batchGroup` は承認の行を除く (1 件ずつ確かめるため)。
- 段 1 から、`ghsync` の push は `approval_id <> ''` の行を送らずに承認を `held` にする (段 4 で確かめを入れるまで)。
- `OutboxCounts`・`AsanaOutboxCounts`・`ListOps` (outbox の画面の「未送信」) は承認の行を外す。`ApprovalCounts(ctx)` を足す。
- `FitQueuedRichText` は承認の行を飛ばす (整えると署名が合わない。承認の行は積むときに整えた後の本文)。
- **outbox の道具**: required のとき、エージェントの入口 (MCP の `resolve_outbox`、CLI の `outbox resolve|retry|discard`) は、承認の行にも人の行にも効かない (`ErrApprovalRequired`)。人の行の `keep_local`・`retry`・`discard` は、人の判断なので TUI で行う。

### 3.5 直に書く道は断る

- `remotePort` の書き込みの関数 (`CreateProject`・`CreateProjectUnchecked`・`EnsureSections`・`SetProjectArchived`・`SetProjectMembers`・`InstantiateTask`/`Project`・`DuplicateProject`) に、`writable()` と同じ形の関所 `approvalFree(ctx)` を置き、`Queue` の ctx を `ErrApprovalDirect` で断る。`Push` と読み取りは通す。
- `asagao api` は、required のとき `-X POST|PUT|PATCH|DELETE` を断る (`runAPI`、`require_confirm` の今の断りと同じ場所)。`GET` と `--dry-run` は使える。
- 断りの文: 「承認待ちに積めない書き込みです（[write] approval = "required"）。TUI で行ってください」。

### 3.6 応答

- MCP の `WriteOutput` に `awaiting_approval`・`approval_id`・`fingerprint` (先頭 12 桁)、`sent: false` (design-read.md 1 章)。`pushReport` は、呼び出しの承認の行が残っていれば送らずにこの形を返す。
- CLI は 1 行: `承認待ちに積みました: apv_… (指紋 3f9a1c0e7b2d)。TUI の ! で承認してください`。
- required の MCP の instructions と書き込みの道具の説明に 1 段落 (design-read.md 4 章)。

## 4. 承認する (TUI)

- `app.Approvals` (新、`internal/app/approvals.go`):
  - `List(ctx, all)`・`Show(ctx, id)`: 読むだけ (design-read.md)。
  - `Prepare(ctx, id) (readmodel.ApprovalScreen, error)`: 承認の画面の中身。行ごとの before を Asana から読み直す (design-send.md 2 章の読み手。読み手の無い種類はキャッシュの base で「手元の値」の印)。オフラインなら全部キャッシュの base で「Asana を読めませんでした」の印 (送る直前に比べるので承認はできる)。指紋をこの before で作って返す。
  - `Approve(ctx, []Shown) (ApproveResult, error)`: `Shown{ID, Fingerprint, Before}` は画面に出したもの。`Who.By` が `tui` でなければ `ErrApprovalNotHuman` (#247 で `user:web` の口を足す)。トランザクションの中で、行を読み直して Shown の before で指紋を作り直し、画面の指紋と違えば外す (`changed`)。同じなら、各行の `base` を承認した before に替え、写し `approved` と `signature` (6.2) を書き、行を `pending`、承認を `sending` にする。鍵は `approvalkey.Sign` (無ければ作る)。`awaiting_approval`・`held`・`failed` の承認を扱う (held・failed は承認し直し)。段 4 までは `place='github'` を含む承認を `ErrApprovalGitHubLater` で断る。
  - `Discard(ctx, ids)`: `tui` だけ。`awaiting_approval`・`held`・`failed` と、push が動いていない (push の flock を取れる) ときの `sending` の承認の行を捨て (キャッシュを戻して、残った行を当て直す)、承認を `discarded` に、ID を取り消しの一覧に書く。
- archtest: `Approvals.Approve`・`Discard` を呼んでよいのは `internal/tui` だけ (#247 で `internal/webui` を足す)。`internal/mcpserver`・`internal/cli` は `List`・`Show` だけ。
- TUI は承認のあと、その場で push を動かし、結果を出す (yugao ADR 0100 の 6)。承認済みでオフラインの行は次の push で送る。

## 5. (design-send.md)

送る直前の確かめ・送った後の読み直し・承認を終える・失敗の扱い・すり抜けの検討。

## 6. 指紋・署名・鍵

### 6.1 指紋

`approval.Fingerprint(account string, rows []FPRow) string`: 次の JSON の SHA-256 (16 進 64 桁)。`json.Marshal` は map のキーを並べるので、同じ中身なら同じ文になる。

```json
["asagao-approval-fp-v1", "<account>",
 [{"seq": 1, "kind": "set_custom_field", "place": "asana", "target": "1201…",
   "before": {"value": "A"}, "after": {"field": "…", "value": "A\nB", "display": "…"}}]]
```

- `after` は payload そのもの (コメントは #248 の 1 行を付けた後の `html_text`・`text`、添付は元の場所・大きさ・SHA-256)。送る本文は積むときに決まり、送るときに手を加えない。
- `account` は Asana の自分の gid (GitHub は login)。push は今どおり違うアカウントでは送らない。

### 6.2 署名

- 行ごとに HMAC-SHA256 (16 進)。文は `approval.SignedMessage(row)`:
  `["asagao-approval-v1", approval_id, approval_seq, outbox_id, kind, place, approved (写しの JSON), fingerprint, approved_by, approved_at (UnixNano)]`。
- 写し `approved` は承認したときの `{task_gid, payload, base}`。行の state・試した回数・`verify`・結果は入れない。

### 6.3 一覧の要約

`summary`: タスク名と変える中身を 1 行に (例 `ログインの不具合: 期日 12/20 → 12/24、完了`)。termsafe を通し、改行・タブを空白に替えてから 60 文字で切る。表示だけに使い、指紋には入れない。

### 6.4 鍵と取り消しの一覧 (`internal/approvalkey`、yugao の同名のパッケージを写す)

- `$XDG_CONFIG_HOME/asagao/approval.key`: 32 バイト。最初の承認で作る (一時ファイルに 0600 で書き、`os.Link` で置く。既にある鍵は置き換えない)。使うたびに読み直す。シンボリックリンク (途中のフォルダも実の場所で見る)・自分の持ち物でない・0600 より広い・32 バイトでないなら使わない。`Sign`・`Verify`・`Check`。鍵が無いときの `Verify` は合わない (作らない)。
- 取り消しの一覧 `$XDG_CONFIG_HOME/asagao/revoked-approvals`: 1 行に `<ID>\t<UnixNano>`。ID は承認 (`apv_…`、`done`・`discarded` のとき) か行 (`apv_…#<seq>`、送れた直後)。同じ置き場所の決まり、4 MiB まで。書くとき 90 日より古い行を落とす。90 日より前に承認した (`approved_at`) 承認は送らない (held「古い承認です。承認し直してください」) ので、落とした ID が送り直されることはない。
- 鍵と一覧は store (`$XDG_DATA_HOME`) と別の場所にあり、サンドボックスのエージェントは書けない前提 (design-send.md 4 章)。

## 7. 段階

tasks.md のとおり: (1) 積む、(2a) 承認して送る (鍵・確かめ・読み手)、(2b) TUI の画面、(3) 読む道と文書、(4) GitHub の行の承認。各段は `approval = "off"` で今のテストがそのまま通る。段 1 だけでは承認待ちを捨てる手段が無いので、段 1〜2b は同じリリースに入れる。

## 8. 利用者に決めてもらう点

1. **直に書く道 (3.5)**: (A, 推し) required のとき断る。 (B) outbox の新しい種類にして承認待ちに積む (before が読めず、指紋も粗い)。
2. **TUI の書き込みの署名 (design-send.md 4 章の 2)**: (A, 推し) 残るものとして docs に書く (yugao と同じ境界)。 (B) required のとき TUI の書き込みにも署名し、署名の無い行を送らない (push の内部の行も含めて全種類に要り、大きい)。
3. **読み手の範囲 (design-send.md 2 章)**: (A, 推し) タスクとコメントと GitHub の欄だけ。ほかの種類は今の競合の確かめに任せる。 (B) すべての種類に読み手を作る。
4. **エージェントの outbox の道具 (3.4)**: (A, 推し) required のとき、MCP の `resolve_outbox` と CLI の `outbox resolve|retry|discard` を断る (人の行も)。 (B) 承認の行だけを断る (エージェントが人の変更を捨てる・上書きさせることができる)。

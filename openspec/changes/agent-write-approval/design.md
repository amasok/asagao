# 設計: エージェントの書き込みを承認待ちに積み、人が承認したものだけを送る (Issue #246)

TUI の画面は design-tui.md、MCP の応答・`approval list|show` の形は design-read.md。作りは yugao の ADR 0100 (承認・指紋・署名・送る前の確かめ) と ADR 0112 (2 つ目の人の入口 `user:web`) を写す。

## 1. 今の形と、足すもの

- 書き込みは入口 (TUI・CLI・MCP) → `app` のユースケース → store の `*Local` → `saveOp` で outbox に積み、`sync.Pusher` (Asana)・`ghsync` の push (GitHub) が `state = 'pending'` の行を送る。入口は呼び出しごとに `audit.WithWho(ctx, {By, Tool})` を付ける (`mcpserver/audit.go` の `auditCall`、`cli/audit.go` の `startAudit`)。
- outbox を通らずに直に書く道がある: `asagao api` の書き込み (`cli/api.go`)、`app/online.go` のプロジェクトの作成・アーカイブ・メンバー・テンプレートからの作成・複製。
- 足すもの: 承認の方針 (2 章)、承認待ちに積む (3 章)、TUI の承認 (4 章)、送る前後の確かめ (5 章)、読む道 (design-read.md)。

## 2. 設定と、方針の決め方

```toml
[write]
approval = "required"   # "off" (既定・今のまま) | "required"
```

- `settings.WriteConfig.Approval string` (`toml:"approval"`)。`off`・`required` 以外は設定の誤り (`config.validate`) にする。
- `wire.reloadApproval() (bool, error)`: 書き込みのたびに読み直す (`reloadRequireConfirm` と同じ)。次のときは `true` (required) を返す: 値が `required`、設定ファイルが読めない・誤り (エラーも返す)、設定ファイルが他人に書ける (`config.writableByOthers`。`config.Load` が `Write.OthersCanWrite = true` を立てる)。ファイルが無いときは `off`。
- `asagao mcp --require-approval` (`mcpserver.Server.RequireApproval`): 立てると設定によらず required。設定で切れない。`--read-only` と一緒でもよい (書き込みの道具が無いので効き目は無い)。
- 方針は入口が呼び出しごとに決め、ctx に入れる (3.1)。TUI は決めない (人の入口)。

## 3. 積む

### 3.1 入口が呼び出しごとに決める

- 新しい純粋のパッケージ `internal/domain/approval`: 状態・ID・指紋・署名の文 (6 章)・ctx の印。
  - `approval.Decision`: `Off` か `Queue{ID, By, Tool}`。`approval.WithDecision(ctx, d)`・`approval.DecisionFrom(ctx) (Decision, bool)`。
  - `approval.NewID(rand io.Reader) string`: `apv_` と 20 文字の小文字の base32 (`crypto/rand` は呼び出し元が渡す)。
- MCP: `auditCall` の後で、書き込みの道具 (`remoteWriteTools`) なら `s.approvalRequired()` を読み、required なら `Queue{ID: 新しい ID, By: s.actor(ctx), Tool: tool}`、でなければ `Off` を ctx に入れる。読めないときは required。
- CLI: `startAudit` で、`annWrite == "remote"` のコマンドに同じことをする。required のときは書き手 (`cli`・`cli:agent`) によらず Queue にする (#204: 名乗りは自己申告)。
- **決めていない書き込みは断る (閉じる側に倒す)**: store の `saveOp` は、新しい Asana・GitHub の行を積むときに、ctx の `Who.By` が `tui` でも push の内部 (`audit.IsInternal`) でもなく、`DecisionFrom` が無ければ `ErrApprovalUndecided` で断る。入口が新しい道を足して決め忘れても、黙って送られない。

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
	state       TEXT NOT NULL DEFAULT 'awaiting_approval',
	account     TEXT NOT NULL DEFAULT '',       -- 積んだときの Asana の自分の gid (GitHub は login)
	fingerprint TEXT NOT NULL DEFAULT '',       -- 今の指紋 (積んだとき、承認で作り直す)
	approved_by TEXT NOT NULL DEFAULT '',       -- user:tui (#247 で user:web)
	approved_at TEXT NOT NULL DEFAULT '',
	reason      TEXT NOT NULL DEFAULT '',       -- held・failed のわけ
	result      TEXT NOT NULL DEFAULT '{}',     -- 送った後に読み直した値 (5.3)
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

- `approved_by` に CHECK は付けない (#247 で `user:web` を足すとき表を作り直さずに済む)。入れてよい値は `approval.ApprovedBy` (`user:tui`・`user:web`) で、store の `ApproveTx` が確かめる。
- `saveOp` が `Queue` の ctx で新しい行を積むとき: 行の `state = 'awaiting_approval'`、`approval_id`・`approval_seq` (その承認の中の順番) を入れる。最初の行で `approvals` の行を作る (`scope`・`kind`・`created_by`・`account`)。同じトランザクションの最後に、その承認の `summary` と `fingerprint` (6.1、before はキャッシュの base) を書く。
- **畳み込みを承認の中に閉じる**: 今の畳み込みの探し方 (`findUpdateOp`・`findOp`・`findMoveOp`・`findUnsentCreate` ほか、`state IN ('pending','conflict')` で探すもの) に、`approval_id = ?` (ctx の承認、無ければ `''`) を足す (`foldScope(ctx)` にまとめる)。人の未送信の行にエージェントの書き込みが混ざらず、承認待ちの行に人やほかの呼び出しの書き込みが混ざらない。最後の守りとして、`saveOp` は `approval_id` の違う行の書き換えを `ErrApprovalFold` で断る。
- **人の書き込みの base**: 承認待ちの行と同じタスクの同じ欄を人 (TUI) が書くとき、新しい行の base はキャッシュの値でなく、その承認待ちの行の base (Asana にある値) にする。人の行を先に送っても競合にならない。
- キャッシュには今と同じく書いた値を入れる (書いた後の見え方)。捨てたら今の `discardOpTx` で元に戻す。
- 数え方: `OutboxCounts`・`AsanaOutboxCounts` は `awaiting_approval` を pending に数えない。`ApprovalCounts(ctx) (awaiting, held, failed int, err error)` を足す。

### 3.3 送らない

- `PendingOps`・`PendingGitHubOps` は `state = 'pending'` だけを取るので、`awaiting_approval` の行は push・sync・MCP の書いた直後の送りのどれでも送られない。
- outbox の行を変える道 (`RetryOp`・`ResolveKeepLocal`・keep remote・`DiscardOp`) は、`approval_id <> ''` の行を `ErrApprovalRow` で断る。MCP の `resolve_outbox`、CLI の `outbox resolve|retry|discard`、TUI の outbox の画面の `l`・`s`・`R`・`d` が通る道。承認の行を変えられるのは `app.Approvals` (4 章) だけ。
- `FitQueuedRichText` (古い payload を送る前に整える) は `approval_id <> ''` の行を飛ばす (整えると署名が合わなくなる。承認の行は積むときに整えた後の本文)。

### 3.4 直に書く道は断る

- required の ctx (`Queue`) では、`app.Remote` の Asana の書き込み口 (`remote.go` の `port()`) が `ErrApprovalDirect` で断る。`online.go` の `CreateProject` (Asana 側)・`SetProjectArchived`・`ChangeMembers`・`TaskFromTemplate`・`ProjectFromTemplate`・`CopyProject` がここを通る。
- `asagao api` は、required のとき `-X POST|PUT|PATCH|DELETE` を断る (`require_confirm` の今の断り方と同じ場所、`api.go` の `runAPI`)。`GET` と `--dry-run` は使える。
- 断りの文: 「承認待ちに積めない書き込みです（[write] approval = "required"）。TUI で行ってください」。

### 3.5 応答

- MCP の `WriteOutput` に `awaiting_approval`・`approval_id`・`fingerprint` (先頭 12 桁) を足し、`sent: false` (design-read.md 1 章)。`pushReport` は、呼び出しの承認の行が残っていれば送らずにこの形を返す。
- CLI は 1 行: `承認待ちに積みました: apv_… (指紋 3f9a1c0e7b2d)。TUI の ! で承認してください`。
- `required` の MCP の instructions と書き込みの道具の説明に 1 段落 (design-read.md 4 章)。

## 4. 承認する (TUI)

- `app.Approvals` (新、`internal/app/approvals.go`):
  - `List(ctx, all bool) ([]readmodel.ApprovalItem, error)`・`Show(ctx, id) (readmodel.ApprovalDetail, error)`: 読むだけ (design-read.md)。
  - `Prepare(ctx, id) (readmodel.ApprovalScreen, error)`: 承認の画面の中身。行ごとの before を Asana から読み直す (5.1 の読み手、読めない種類はキャッシュの base で「手元の値」の印)。オフラインなら全部キャッシュの base で「Asana を読めませんでした」の印 (送る直前にもう一度比べるので、承認はできる)。指紋 (6.1) をこの before で作って返す。
  - `Approve(ctx, []Shown) (ApproveResult, error)`: `Shown{ID, Fingerprint, Before}` は画面に出したもの。`Who.By` が `tui` でなければ `ErrApprovalNotHuman` (#247 で `user:web` の口を足す)。トランザクションの中で、行を読み直して Shown の before で指紋を作り直し、画面の指紋と違えば外す (`changed`)。同じなら、各行の `base` を承認した before に替え、`approved` (写し)・`signature` (6.2) を書き、行を `pending`、承認を `sending` にする。鍵は `approvalkey.Sign` (無ければ作る)。
  - `Discard(ctx, ids)`: `tui` だけ。`awaiting_approval`・`held`・`failed` の承認の行を今の `discardOpTx` で捨て (キャッシュを戻す)、承認を `discarded` に、ID を取り消しの一覧 (6.4) に書く。
- archtest: `Approvals.Approve`・`Discard` を呼んでよいのは `internal/tui` だけ (#247 で `internal/webui` を足す)。`internal/mcpserver`・`internal/cli` は `List`・`Show` だけ。
- TUI は承認のあと、その場で push を動かし、結果 (送れた・held・失敗・オフラインで残った) を出す (yugao ADR 0100 の 6)。承認済みでオフラインの行は次の push で送る。

## 5. 送る前と後 (Asana は `sync.Pusher`、GitHub は `ghsync` の push)

### 5.1 送る直前の確かめ (`checkApproved`)

`pushEntry` は、`approval_id <> ''` の行を送る前に、次をこの順に確かめる。1 つでも合わなければ送らずに、その承認のすべての行を `awaiting_approval` に戻し、承認を `held` (`reason` つき) にする。

1. 承認が `sending` で、ID が取り消しの一覧 (6.4) に無い。
2. 行の `signature` が、鍵で `approval.SignedMessage(row)` (6.2) と合う。鍵が無い・置き場所が正しくない (6.4) も合わない。
3. 今の行が写し `approved` と同じ (push 自身が手元の gid を Asana の gid に置き換えたところだけは、`sync_state` の `gid:`・`story:` ほかの対応で戻して比べる)。
4. その承認のすべての行の写しから指紋を作り直し (6.1)、承認の `fingerprint` と同じ (行が足された・抜かれたら合わない)。
5. Asana の今の値が、承認した before と同じ。読み手 (`approvalReaders[kind]`、5.4) のある種類はここで読む。読み手の無い種類は、今の競合の確かめ (base と Asana を比べる) が承認した before で働き、競合 (`conflicted`) になれば conflict でなく held にする。

held の承認は、TUI で承認し直す (before を読み直し、新しい指紋と署名) か捨てる。

### 5.2 送る

今の送り方 (`send`・batch・照合・`verify`) のまま。`Verify` (送れたか分からない) の行の照合も今のまま。送れなかった (4xx) 行は今の `MarkOpFailed` に加えて、承認を `failed` (`reason`) にする。TUI で承認し直すか捨てる。

### 5.3 送った後の読み直し

- 承認の行が送れたら (`CompleteOp` の前)、読み手で読み直し、after (payload の値) と比べる。結果を `approvals.result` に行ごとに `{seq, after, readback, mismatch}` で書く。違えば `mismatch = 1`。再送はしない。
- コメント (`add_comment`・`update_story`) は、Asana の応答のストーリーの `text` を after の `text` と比べる (`html_text` は Asana が整えるので比べない)。
- 承認のすべての行が終われば承認を `done` (`finished_at`) にし、ID を取り消しの一覧に書く。
- 読み直しに失敗したら `readback: null`・`mismatch` なしで `done` にする (送れたことは確か)。

### 5.4 読み手 (before と読み直しに使う)

`approvalReaders` (`internal/sync/approval_read.go`): 種類ごとに「Asana の今の値を、payload と同じ形で返す」関数。

| 種類 | 読むもの |
|---|---|
| `update_task`・`set_custom_field`・`move_task`・`set_parent`・`add_tag`/`remove_tag`・`add_follower`/`remove_follower`・`add_project`/`remove_project`・`add_dependency`/`remove_dependency`・`delete_task` | `GET /tasks/{gid}` (欄に要る `opt_fields` だけ) |
| `update_story`・`delete_story` | `GET /stories/{gid}` |
| `github.set_field` | ghsync の今の先読み (Item のフィールドの値) |
| ほか (作るもの・セクション・タグ・プロジェクト・ブリーフ・時間・通知など) | 読み手なし: before はキャッシュの base、送る前は今の競合の確かめだけ、読み直しなし |

作るもの (`create_task`・`add_comment` ほか) は before が無い (空)。二重に送らないことは、今の照合と取り消しの一覧で守る。

## 6. 指紋・署名・鍵

### 6.1 指紋

`approval.Fingerprint(account string, rows []FPRow) string`: 次の JSON の SHA-256 (16 進 64 桁)。`json.Marshal` は map のキーを並べるので、同じ中身なら同じ文になる。

```json
["asagao-approval-fp-v1", "<account>",
 [{"seq": 1, "kind": "set_custom_field", "place": "asana", "target": "1201…",
   "before": {"value": "A"}, "after": {"field": "…", "value": "A\nB", "display": "…"}}]]
```

- `after` は payload そのもの (コメントの本文は #248 の 1 行を付けた後の `html_text`・`text`)。送る本文はすべて積むときに決まり、送るときに手を加えない (3.3 の `FitQueuedRichText` を飛ばす)。
- `account` は Asana の自分の gid (GitHub は login)。push は今どおり違うアカウントでは送らない。

### 6.2 署名

- 行ごとに HMAC-SHA256 (16 進)。文は `approval.SignedMessage(row)`:
  `["asagao-approval-v1", approval_id, approval_seq, outbox_id, kind, place, approved (写しの JSON), fingerprint, approved_by, approved_at (UnixNano)]`。
- 写し `approved` は承認したときの `{task_gid, payload, base}` の JSON。行の state・試した回数・`verify`・結果は入れない (送るうちに変わる)。

### 6.3 一覧の要約

`summary`: タスク名と変える中身を 1 行に (例 `ログインの不具合: 期日 12/20 → 12/24、完了`、`ログインの不具合: コメント「直しました…」`)。termsafe を通し、60 文字で切る。表示だけに使い、指紋には入れない。

### 6.4 鍵と取り消しの一覧 (`internal/approvalkey`、yugao の同名のパッケージを写す)

- `$XDG_CONFIG_HOME/asagao/approval.key`: 32 バイト。最初の承認で作る (一時ファイルに書いて `O_EXCL`、0600、rename)。使うたびに読み直す。シンボリックリンク (途中のフォルダを含めて実の場所で見る)・自分の持ち物でない・0600 より広い・32 バイトでないなら使わない (承認はできず、送る前の確かめは合わない)。`Sign`・`Verify`・`Check`。鍵が無いときの `Verify` は合わない (作らない)。
- 取り消しの一覧 `$XDG_CONFIG_HOME/asagao/revoked-approvals`: `done`・`discarded` になった承認の ID を 1 行ずつ足す (同じ置き場所の決まり、4 MiB まで)。ストアの状態を書き戻しても、取り消した承認は送らない。
- 鍵と一覧は store (`$XDG_DATA_HOME`) と別の場所にあり、サンドボックスのエージェントは書けない前提 (7 章)。

## 7. すり抜けの検討

| 道 | 守り |
|---|---|
| MCP・CLI で承認・却下する | 道具とコマンドを作らない。`Approve`・`Discard` は `tui` だけ (実行時と archtest)。 |
| `confirm` を付ける・`dry_run` の札 | 札は積むまでの確かめで、積んだ行は承認待ち。札で承認は飛ばせない。 |
| `resolve_outbox`・`outbox retry` で承認の行を送らせる | store が承認の行を断る (3.3)。 |
| 人の未送信の行に畳み込ませる | 畳み込みを承認の中に閉じる (3.2)。 |
| 決め忘れた入口・新しい道 | `saveOp` が「決めていない」を断る (3.1)。直に書く道は `port()` で断る (3.4)。 |
| 設定を切る | 引数では切れない。読めない・他人が書けるなら required。サンドボックスのエージェントは `$XDG_CONFIG_HOME` を書けない前提。 |
| ストアに承認の行を足す・書き換える | 署名が無い・違う鍵 → held。写し・指紋・取り消しの一覧で、行の足し引き・中身の書き換え・済んだ承認の送り直しを止める (5.1)。 |
| 承認と送りの間に Asana の値が変わる | before と比べて held (5.1 の 5)。 |
| 画面で中身を偽る (制御文字・双方向の文字・長い本文) | 全文を termsafe を通して出し、切らずにスクロールで見せる。リンクは行き先 (`href`) も出す (design-tui.md)。 |

残るもの (yugao ADR 0100 の「結果」と同じ境界):

1. サンドボックスの外の、同じ OS ユーザーのプロセスは、ストア・設定・鍵を書けるので境界ではない。
2. TUI の書き込みは署名しない。ストアを書ける者は、`approval_id` の無い `pending` の行を足せば送らせられる。Docker Sandboxes ではストアはワークスペースの外にあり、エージェントは書けない前提。
3. 保留・失敗の承認は、ストアの状態を `sending` に戻せば送り直させられる (署名は合う)。送られるのは人が承認した中身だけで、before の比べと照合で二重を防ぐ。

## 8. 段階

tasks.md のとおり 4 段: (1) 積む、(2) TUI で承認して Asana に送る、(3) 読む道と文書、(4) GitHub の行の承認。各段は `approval = "off"` で今のテストがそのまま通る。

## 9. 利用者に決めてもらう点

1. **直に書く道 (3.4)**: (A, 推し) required のとき断る。 (B) outbox の新しい種類にして承認待ちに積む (プロジェクトの作成・テンプレート・複製・`asagao api` の生の要求。before が読めず、指紋も粗い)。
2. **TUI の書き込みの署名 (7 章の 2)**: (A, 推し) 残るものとして docs に書く (yugao と同じ境界)。 (B) required のとき TUI の書き込みにも署名し、署名の無い行を送らない (push の内部の行も含めて全種類に要り、大きい)。
3. **読み手の範囲 (5.4)**: (A, 推し) タスクとコメントと GitHub の欄だけ。ほかの種類は今の競合の確かめに任せる。 (B) すべての種類に読み手を作る。

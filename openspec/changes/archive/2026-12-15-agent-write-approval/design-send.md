# 設計 (送る): 送る直前の確かめ・読み直し・すり抜けの検討

design.md の続き。Asana は `sync.Pusher`、GitHub は `ghsync` の push (段 4)。

## 1. 送る

### 1.1 送る直前の確かめ (`checkApproved`)

`pushEntry` は、`approval_id <> ''` の行を送る前に確かめる。

承認の最初の行を送る前に 1 回だけ (承認の行に `sent` が 1 つも無いとき):

1. `approvals` に行がある (無い `approval_id` の行は `failed`「承認の記録がありません」)。承認が `sending` で、ID が取り消しの一覧に無く、`approved_at` が 90 日以内。
2. その承認のすべての行 (`sent` を含む) の写しから指紋を作り直し、承認の `fingerprint` と同じ (行が足された・抜かれたら合わない)。

行ごとに毎回:

3. 行の ID (`apv_…#seq`) が取り消しの一覧に無い (送り済みの行を書き戻しても送らない)。
4. `signature` が、鍵で `approval.SignedMessage(row)` と合う。鍵が無い・置き場所が正しくないも合わない。
5. 今の行が写し `approved` と同じ (push 自身が手元の gid を Asana の gid に置き換えたところだけは、`sync_state` の `gid:`・`story:` ほかの対応で戻して比べる)。添付は、キャッシュの写しの SHA-256 が payload のものと同じ。
6. Asana の今の値が承認した before と同じ。読み手 (2 章) のある種類はここで読む。読み手の無い種類は、今の競合の確かめ (base と Asana) が承認した before で働き、競合になれば conflict でなく held にする。

1〜6 のどれかが合わなければ (読み取りの失敗は 1.4)、送らずに、その承認の送っていない行を `awaiting_approval` に戻し、承認を `held` (`reason`) にする。held の承認は TUI で承認し直す (before を読み直し、新しい指紋と署名。`sent` の行はそのまま) か捨てる。

### 1.2 送る

今の送り方 (`send`・照合・`verify`) のまま。ただし push が payload を書き換えて送り直す道 (`withdrawCustomType`・`withdrawStartOn`・`WithdrawMilestone`) は、承認の行では書き換えずに承認を `held` (「Asana が一部を受け付けません: <わけ>」) にする。承認の行は batch (`batchGroup`) と `sendAlong` に入れない。

GitHub (段 4): `github.set_field` は先読みの値が承認した before (`GitHubBaseHas`) でなければ conflict でなく held。作るもの (`github.create_*`) は before なしで 1〜5 だけを確かめる。Issue を作った後の Project への追加は、承認の行を書き換えず (写しと署名が合わなくなる)、承認の行を `sent` にして、承認の無い `github.add_to_project` の行を push が足して送る。`github.set_field` は 1 つの要求に 10 まで束ねてよい (書き換えて送り直す道が無い)。

### 1.3 送った後と、承認を終える (`settleApprovals`)

- 承認の行が送れたら (照合で送れていたと分かったときも)、行の ID を取り消しの一覧に書き、行を消さずに `state = 'sent'` にする (`CompleteOp` の代わりに `CompleteApprovedOp`。作るものの local gid の置き換えなどは今の `Complete*` と同じ)。
- 読み手で読み直し、after と比べて `approvals.result` に `{seq, after, readback, mismatch}` を書く。比べるときは今の `outbox.SameValue`。コメント・説明は richtext で平らな文にしてから比べる (Asana が HTML を整えるため)。読み直しに失敗したら `readback: null`。再送はしない。
- push の各パスの終わりに `settleApprovals` を呼び、`sending` の承認ごとに決める:
  - 残っている行の数が `op_count` より少ない → 下の「行が消えた」。
  - すべての行 (`op_count` 行) が `sent` → `done` (`mismatch` は行のどれかが違えば 1)。承認の ID を取り消しの一覧に書き、`sent` の行を消す。
  - `failed` の行がある (1.4) → `failed` (`reason`)。`sent` の行はそのまま、送っていない行は `awaiting_approval` に戻す。
  - 行が消えた (push の内部が 404 で落とした、など。人の巻き込みは design.md 3.3 で断るので起きない) → `failed` (「対象が手元から消えました」)。送っていない残りの行は `awaiting_approval` に戻す。
- `sending` のまま止まった承認 (落ちた push) は、次の push の `RecoverInterruptedOps` の後の `settleApprovals` で上のどれかになる。TUI の `Discard` は、push の flock を取れれば `sending` も捨てられる。

### 1.4 読み取りと送りの失敗

| 起きたこと | 扱い |
|---|---|
| つながらない・429・5xx (確かめの読み取りでも送りでも) | 行は `pending` のまま、今の `holdBack` と同じ。次の push で確かめからやり直す |
| 401 | push を止める (今のまま) |
| 404 (対象が Asana に無い) | 今の `dropGone` と同じく行を落とし、承認を `failed` (「Asana に対象がありません」) |
| 403・そのほかの 4xx | 行を `failed`、承認を `failed` (わけつき) |
| `DiscardRejectedSend` (手元のものを送るのを Asana が断った) | 承認を `failed` |
| 中身が違う (1.1 の 2〜6) | `held` |

failed の承認は、TUI で承認し直すか捨てる。

## 2. 読み手 (before と読み直しに使う)

`approvalReaders` (`internal/sync/approval_read.go`): 種類ごとに「Asana の今の値を、payload と同じ形で返す」関数。

| 種類 | 読むもの |
|---|---|
| `update_task`・`set_custom_field`・`move_task`・`set_parent`・`add_tag`/`remove_tag`・`add_follower`/`remove_follower`・`add_project`/`remove_project`・`add_dependency`/`remove_dependency`・`delete_task` | `GET /tasks/{gid}` (欄に要る `opt_fields` だけ) |
| `update_story`・`delete_story` | `GET /stories/{gid}` |
| `github.set_field` (段 4) | ghsync の今の先読み (Item のフィールドの値) |
| ほか (作るもの・セクション・タグ・プロジェクト・ブリーフ・時間・通知・添付) | 読み手なし: before はキャッシュの base、送る前は今の競合の確かめだけ、読み直しなし |

作るもの (`create_task`・`add_comment` ほか) は before が無い (空)。二重に送らないことは、今の照合と行ごとの取り消し (1.1 の 3) で守る。

## 3. 見せ方の種類 (design-tui.md 3 章)

- 欄の前と後: `update_task`・`set_custom_field`・`update_project` ほか、payload が欄の値のもの。
- 本文: `add_comment`・`update_story`・`create_status`・`update_project_brief` (全文とリンクの一覧)。
- 汎用: それ以外。種類の表示名 (`internal/ui/format`)・対象の名前と gid・payload の全項目 (キーと値、termsafe を通す)。
- `delete_*`・`remove_*` は見出しを赤くして「消します」を出す。`add_follower`・コメント・メンションは「通知が飛びます」を出す。添付は元の場所・大きさ・SHA-256 の先頭を出す。

## 4. すり抜けの検討

| 道 | 守り |
|---|---|
| MCP・CLI で承認・却下する | 道具とコマンドを作らない。`Approve`・`Discard` は `tui` だけ (実行時と archtest)。 |
| `confirm` を付ける・`dry_run` の札 | 札は積むまでの確かめで、積んだ行は承認待ち。 |
| `resolve_outbox`・`outbox retry|discard` | required のとき、エージェントの入口の outbox の道具はすべて断る (design.md 3.4)。 |
| 人の行に畳み込む・打ち消す・消す | 関所 `guardRows` と、承認の中だけを見る探し方、人の未送信の作成を消す道の断り (design.md 3.3)。 |
| 呼び出しの途中で承認させる | 封をした承認だけを承認でき、封の後は足せない (design.md 3.3)。 |
| 決め忘れた入口・新しい道 | store が「決めていない」を断る (design.md 3.1)。直に書く道は `remotePort` の書き込みの関数で断る (3.5)。 |
| 設定を切る | 引数では切れない。読めない・他人が書けるなら required。 |
| ストアに承認の行を足す・書き換える | 署名なし・違う鍵 → held。写し・指紋・行と承認の取り消しで、行の足し引き・書き換え・送り済みの送り直しを止める。記録の無い承認 → failed。 |
| 承認と送りの間に Asana の値が変わる | before と比べて held。 |
| 添付のファイルを差し替える | SHA-256 を指紋に入れ、送る直前に比べる。 |
| 画面で中身を偽る (制御文字・双方向の文字・長い本文) | 全文を termsafe を通して出し、切らずにスクロールで見せる。リンクは行き先も出す。 |

残るもの (yugao ADR 0100 の「結果」と同じ境界。docs/agents.md に書く):

1. サンドボックスの外の、同じ OS ユーザーのプロセスは境界ではない: ストア・設定・鍵を書ける。`XDG_CONFIG_HOME` を変えて動かせば設定と鍵の場所も変わる。MCP の起動の設定 (プロジェクトの `.mcp.json` など) を書ければ `--require-approval` を外せる。unix 以外では「他人が書ける設定」を見分けない。
2. TUI の書き込みは署名しない。ストアを書ける者は、`approval_id` の無い `pending` の行を足せば送らせられる。Docker Sandboxes ではストアはワークスペースの外にあり、エージェントは書けない前提。
3. held・failed の承認は、ストアの状態を `sending` に戻せば送り直させられる (署名は合う)。送られるのは人が承認した中身だけで、before の比べ・照合・行の取り消しで二重を防ぐ。

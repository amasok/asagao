# 設計: 承認の結果を出来事に載せ、出来事をプロジェクトで絞る (Issue #292)

## 1. 決めたこと

| 問い | 決めたこと | 理由 |
|---|---|---|
| どこに記録するか | **`desk_activity` に 1 行** (`source: "local"`)。承認の状態を変える store のトランザクションの中で足す | 受け入れ条件が `local activity --after N` と `watch --jsonl` の両方。`desk_activity` なら `seq`・`gap`・`--state` の仕組みがそのまま使える。承認の行は GitHub への書き込みにもあり、Asana の変更の記録 (`asana_changes`) は合わない |
| どの変わり目で出すか | `done` → `approval_sent`、`discarded` (人が捨てた) → `approval_rejected`、`failed` → `approval_failed`、`held` → `approval_held` | `held` (送る前の確かめで止まった。人がもう一度承認するか捨てるまで待つ) を出さないと、待つ側は結果の来ない承認を待ち続ける。`failed` とは原因が違うので分ける。名前は yugao の `events --jsonl` (`approval_sent`・`approval_rejected`・`approval_failed`) に合わせる |
| 承認した時点 (`sending`) | **出さない** (要望者の確認済み) | 待つ側が知りたいのは結果と、送れた先の gid。それが分かるのは `approval_sent`。TUI はオンラインなら承認のすぐあとに送るので、遅れは数秒。承認しただけの行を足すと、同じ承認で行が 2 つになり、待つ側はどちらで起きるかを選ぶ必要が出る |
| 1 つの承認に複数のタスク | `task_gid` は 1 番目の書き込みのタスク。`project_gids` は全部の書き込みのタスクのプロジェクトを合わせたもの | `send_to_asana` ではいちばん上のタスクが 1 番目。絞り込みは全部のタスクで効く |
| 前と後の gid の名前 | `task_gid` = エージェントが渡した gid (`desk:…`)、`sent_to` = 移った先の Asana の gid | ローカルの `sent` の行の `task_gid` は今も `desk:` の gid。同じ形にそろえる |
| プロジェクトの項目 | 今の `project_gid` (1 つ) は残し、どの行にも `project_gids` (配列) を足す | 今の形を壊さない。Asana の行の `project_gids` と同じ名前 |
| `--project` | `--project <名前か gid>` を**繰り返せる** (どれかに当たれば出す) | 要望者のプロジェクトは「ローカルのプロジェクト 1 つ + Asana のプロジェクト」。2 つ渡せば 1 回で済む |
| Asana のサブタスク | Asana の変更の記録でも、プロジェクトの無いサブタスクは親をたどったプロジェクトを載せる | 「そのプロジェクトのタスク (とそのサブタスク)」の受け入れ条件を、Asana の行でも満たすため |

## 2. 調べたこと

### 2.1 承認の結果は今どこに残るか

- 承認の状態は表 `approvals` の `state`・`finished_at`・`reason` (`internal/store/schema.go` の移行 36) に**今の値だけ**がある。`approval list --all --json` と MCP の `list_approvals` で読めるが、変わった順の出来事の行は無い。
- `desk_activity` (ローカルの動き) にも `asana_changes` (Asana の変更の記録) にも、承認の行は書かない。承認を捨てたとき、書き込みは `dropQueued` (`internal/store/audit.go`) で消え、書き込みの記録 (#190 の監査のファイル) に `discarded` の行が出るだけで、`write_dropped` (`recordDiscard` → `noteDropped`) は通らない。
- 書き込みの記録のファイルは、書き込みごとの `queued`・`result`・`discarded` と、web で承認したときの `approved` だけで、承認の結果の行ではない。見張りの口 (`watch`) は読まない。

→ Issue の「承認の結果がこの出来事に流れない」は正しい。

### 2.2 承認の状態が変わる場所

入り口は多いが、終わりの状態を書くのは store の 3 つの関数だけ (`internal/store/approvals_send.go`)。

| 変わり目 | store | 呼ぶ所 |
|---|---|---|
| `awaiting`/`held`/`failed` → `sending` (承認) | `ApproveApproval` | TUI (`tui/approval.go`・`approvalsplit.go` → `app.Approvals.Approve`)、web (`webui/approve.go` → `ApproveVerified`) |
| → `discarded` | `DiscardApproval` | TUI だけ (`app.Approvals.Discard`。web は捨てられない) |
| `awaiting`/`sending` → `held`、`sending` → `failed` | `stopApprovalTx` (`HoldApproval`・`FailApproval`、`SettleApprovals` の中) | Asana の送信 (`sync/approval_send.go`)、GitHub の送信 (`store/gh_approvals.go` の包み) |
| `sending` → `done` | `SettleApprovals` | 送信の 1 巡の終わり (Asana・GitHub) |

CLI・MCP は読むだけ (`approval list`・`show`、`list_approvals`)。承認も捨てることもできない。どの入り口も、どのプロセス (TUI・`asagao sync`・MCP の `sync`) の送信も、この 3 つを通るので、**記録はこの 3 つのトランザクションの中で行う** (3 章)。エージェントの呼び出しが中身を残さなかった承認を消す `SealApproval` は結果ではないので出さない。初期化 (`reset.go`) と GitHub のログアウト (`gh_outbox.go`) で `awaiting`・`held` の承認を消す `dropEmptyApprovalsTx` は、待つ側には結果なので、消える承認ごとに `approval_rejected` (`by: "system"`) を同じトランザクションで足す。どちらもキャッシュの表と outbox を先に消すので、**トランザクションの最初 (表や outbox を消す前) に、消える承認とその `task_gid`・`project_gids` を集めておき**、`dropEmptyApprovalsTx` に渡して書く (`sending` の承認は次の `SettleApprovals` が `failed` にする)。

### 2.3 行に今あるプロジェクト

- ローカルの動き: `desk_activity.project_gid` は 1 つ。`deskWrite.log` (`internal/store/desk.go`) に呼び手が渡す。ローカルのタスクの `project_gid` は、ローカルのプロジェクトか、置いた Asana のプロジェクト (#151) の gid。
  - ローカルのタスクの下のサブタスクは、親の `project_gid` を持っている (`createTask` の `project = p.ProjectGID`、移したときは `moveDescendants`)。
  - **空になるのは** Asana のタスクの下に付けたローカルのタスクとその下 (`createTask` の `desk.IsAnchor(parent)`: `project = ""`)、Asana のタスクの会話の行 (`desk_thread_send.go` は `""` を渡す)、`delete_anchored`・`restore` の一部。
- Asana の変更の記録: `asana_changes.project_gids` は `task_memberships` から (`readTaskSnap`・`noteRemoved`)。サブタスクは所属が無いので `[]`。`write_dropped` (`noteDropped`) は入れていない。

### 2.4 似た絞り込み

`watch` は `--source local|asana` だけ。`local activity` は `--after`・`--since`・`--limit`、`task changes` は `--after`・`--limit`、MCP の `list_local_activity`・`list_task_changes` も同じ。プロジェクトで絞る口は無い。

## 3. 承認の結果の行

### 3.1 `--jsonl` (`watch`)

```jsonl
{"source":"local","seq":1050,"at":"2026-12-18T03:04:05.1Z","op":"sent","task_gid":"desk:8f3a1c0e5b7d2a94","sent_to":"1209876543210","project_gid":"desk:0b1c2d3e4f5a6b7c","project_gids":["desk:0b1c2d3e4f5a6b7c","1201111111111"],"by":"system"}
{"source":"local","seq":1051,"at":"2026-12-18T03:04:05.2Z","op":"approval_sent","approval_id":"apv_abcdefghijklmnopqrst","kind":"send_to_asana","task_gid":"desk:8f3a1c0e5b7d2a94","sent_to":"1209876543210","project_gids":["desk:0b1c2d3e4f5a6b7c","1201111111111"],"by":"tui"}
{"source":"local","seq":1052,"at":"2026-12-18T03:10:00Z","op":"approval_rejected","approval_id":"apv_…","kind":"update_task","task_gid":"1209876543211","project_gids":["1201111111111"],"by":"tui"}
{"source":"local","seq":1053,"at":"2026-12-18T03:12:00Z","op":"approval_failed","approval_id":"apv_…","kind":"add_comment","task_gid":"1209876543212","project_gids":["1201111111111"],"by":"system"}
{"source":"local","seq":1054,"at":"2026-12-18T03:13:00Z","op":"approval_held","approval_id":"apv_…","kind":"update_task","task_gid":"1209876543213","project_gids":[],"by":"system"}
```

- 項目: `approval_id`・`kind` (`approvals.kind`。`approval list --json` の `kind` と同じ。呼んだ道具・コマンドの名前)・`task_gid`・`sent_to` (あれば)・`project_gids`・`by`。`local activity --json` の `items` の 1 行も同じ (`source` が無いだけ)。
- **出さないもの**: 承認の要約 (`summary`)・失敗の理由 (`reason`。Asana のエラーの文を含む)・タスクの名前・書き込みの中身。理由は `approval show <id>` で読む。
- `by`: `approval_sent` は承認した人 (`approved_by` の `user:tui` → `tui`、`user:web` → `web`)。`approval_rejected` は `tui` (初期化・ログアウトで消えたときは `system`)。`approval_failed`・`approval_held` は `system`。`web` は `internal/domain/desk` に書き手 `ByWeb` として足す。
- **最後の状態は `approval_sent` と `approval_rejected` だけ。** `approval_failed`・`approval_held` は途中の状態で、人が承認し直せばあとで `approval_sent` が来る。`approval_held` は人が何もしないうちに (送る前の確かめで) 出ることもある。
- 承認の行は `project_gid` (1 つのほう) を持たない (`project_gids` だけ)。
- 1 つの承認が `failed` → 承認し直し → `done` と進めば、`approval_failed` と `approval_sent` の 2 行が出る。待つ側は `approval_id` で結ぶ。
- 送れたとき、`sent` (ローカルのタスクが Asana のタスクの印になった、`deskTaskSent`) の行が先、`approval_sent` (`SettleApprovals`) の行が後になる。

### 3.2 `task_gid` と `sent_to` の決め方

承認の 1 番目 (`approval_seq` の最小) の書き込みの `task_gid` から決める。`task_gid` に `local:` (まだ Asana に無い仮の gid) は出さない。

| 場合 | `task_gid` | `sent_to` |
|---|---|---|
| ふつうの書き込み (Asana のタスクの更新など) | その gid (`local:` なら `resolveLocal` で Asana の gid。分からなければ空) | 無い |
| `send_to_asana` で、1 番目の書き込み (いちばん上のタスクを作る) が送れた | 送ったローカルのタスク (`desk:…`。`item_links` の `sent` の行から引く、`deskTasksSentAs`) | 作った Asana の gid。**承認の結果に関係なく載せる** (上だけ送れてサブタスクやコメントで失敗・捨てた場合も、Asana にタスクはもうある) |
| `send_to_asana` で 1 番目が送れていないまま捨てた・失敗・止まった | `desk:…` | 無い |
| GitHub の書き込み | その gid (`gh:…`) | GitHub に送ったときは作った Item の gid (`resolveLocal` と同じ引き方) |
| 1 番目の対象がプロジェクト (`update_project`) | 無い (`project_gids` にその gid) | 無い |

`approval_sent` の行を書くのは、`SettleApprovals` が書き込みを消す (`DELETE FROM outbox … state = sent`) **前**。

**捨てるときは、取り消しの前に決める。** `DiscardApproval` の取り消し (`discardOpTx` → `discardLocalTask` → `deskReturnSend`) は送りの結び付きと `local:` のタスクを消すので、そのあとでは `desk:` の gid もプロジェクトも引けない。`ops` を読んだ直後 (取り消しの前) に `task_gid`・`sent_to`・`project_gids` を決めておき、状態を書き換えるときにその値で `log` する。初期化・ログアウトでは、2.2 のとおり呼び手 (`reset.go`・`gh_outbox.go`) がトランザクションの最初に集めて渡す。

### 3.3 `--jsonl` なし (画面のモック)

```
$ asagao watch
12-18 12:04  #1050  システム        送った             desk:8f3a1c0e5b7d2a94 → 1209876543210
12-18 12:04  #1051  あなた          承認して送った      desk:8f3a1c0e5b7d2a94 → 1209876543210  apv_abcdefghijklmnopqrst
12-18 12:10  #1052  あなた          承認待ちを捨てた    1209876543211  apv_…
12-18 12:12  #1053  システム        承認の送信に失敗    1209876543212  apv_…
12-18 12:13  #1054  システム        承認の送信を止めた  1209876543213  apv_…
```

- `local activity` (`--json` なし) と TUI の「⌂ ローカルの動き」も同じ言葉 (`internal/ui/format/desk.go` の対応表に 4 つ足す)。TUI の行の名前は、承認の要約 (`approvals.summary`。asagao が作った 1 行) を `desk_activity.name` に入れたもの。`--json` には出さない。
- 列の最後の gid は `task_gid`、`sent_to` があれば ` → ` で続け、承認の行は承認の id を足す。

## 4. 送ったときの前と後の gid

- ローカルの `sent` の行 (`markSentIn`、`desk_return.go`) に `sent_to` (作った Asana の gid、GitHub に送ったときは Item の gid) を足す。`send_project` の行 (`DeskProjectSent`) にも、作った Asana のプロジェクトの gid を `sent_to` に足す。
- 承認の行は 3.2 のとおり。

## 5. プロジェクトの gid

### 5.1 ローカルの動き

`deskWrite.log` で、行の `project_gids` を決めて書く (書いた時点のもの。あとで移しても変えない)。

1. 呼び手の `project` が空でなければ、それを入れる。
2. 対象がタスク (`desk.ActivityTarget` が task) で、`project` が空なら:
   - ローカルのタスク: 親をたどり、最初に `project_gid` を持つものか、付けた先の Asana のタスク (`anchorOf`) に着いたら、その Asana のタスクのプロジェクト。
   - Asana のタスク (会話の行): その所属 (`task_memberships`)。無ければ親をたどる (5.2)。
3. `sent` の行は、送った先のタスクのプロジェクトも足す (ローカルのプロジェクトから Asana のプロジェクトに上げたとき、両方に出る)。

消す行 (`delete_task`・`delete_anchored`) は、消したあとではたどれないので、消す前に決めて `log` に渡す (`logWith(action, target, project, name, projects)`)。

プロジェクトの行は `[その gid]`、セクションの行は `[そのプロジェクト]`。移行より前の行は `project_gids` が `[]` なので、読むときに `project_gid` があれば `[project_gid]` とみなす。

### 5.2 Asana の変更の記録

- `task_added`・`task_changed`・`task_removed`: 所属が無い (サブタスク) ときは、キャッシュの `parent_gid` を 8 段までたどり、最初に所属を持つ祖先の所属を載せる。
- `write_dropped`: 対象のタスクの所属 (同じたどり方) を載せる。
- 列は今のまま (`asana_changes.project_gids`)。移行は要らない。

### 5.3 承認の行

所属が分からない (タスクがキャッシュに無い、親が無い) ときは `[]` にする。エラーを返すのは SQL の実行の失敗だけ (`SettleApprovals` は全部の承認をまとめて決めるので、1 つの引けないタスクで全体が `sending` のまま止まらないように)。

承認の書き込み全部のタスクについて 5.1・5.2 と同じに決めたものを合わせる。`send_to_asana` は送ったローカルのタスクのプロジェクトと、送った先 (`target` の Asana のプロジェクト、または作ったタスクの所属) の両方。

## 6. `--project`

```
asagao watch --jsonl --project "作業メモ" --project 1201111111111 --state s.json
asagao local activity --after 1040 --project desk:0b1c2d3e4f5a6b7c --json
asagao task changes --after 19 --project 1201111111111 --json
```

- `--project <名前か gid>` を `watch`・`local activity`・`task changes` に足す。繰り返せる (最大 10)。起動のときに `Query.ResolveProjectWhere` (Asana とローカルのプロジェクト。GitHub の Projects は除く) で gid にし、見つからなければエラーで終わる。`desk:` の gid も、ローカルのプロジェクトにあるか (`Desk.ResolveProject`) を確かめる (今の `ResolveProjectWhere` は `desk:` を確かめずに返すため)。Asana に上げ済みのローカルのプロジェクトの gid も受ける (上げる前の行に当たる。`Desk.ResolveProject` の一覧に上げ済みのものが入るかは実装で確かめ、入らなければ `desk_projects` を直に引く)。同じ名前が Asana とローカルの両方にあるときは、今の解決のとおり Asana のほうを選ぶ (gid で渡せば区別できる、と文書に書く)。1 つの値は 256 バイトまで。
- MCP の `list_local_activity`・`list_task_changes` に `projects` (名前か gid の配列) を足す (TUI・CLI・MCP をそろえる)。
- 出すのは、`project_gids` (5.1 の読み方) に渡した gid のどれかがある行と、`op: "gap"` の行。`project_gids` が空の行は出さない。
- 読み方 (app の `Query.LocalActivity`・`Query.AsanaChanges`): 入力に `Projects []string` を足し、読んだ行を絞る。`--after` では、絞って残らなかった行も読んだものとして `next_after` を進める。1 回に返す行が `limit` より少なくても `has_more: true` がありうる (文書に書く)。`--since` と指定なしは、残る行を全部読んで絞ってから `limit` で切る。
- `watch` の `--state` の中身は変えない (絞りは続きの番号に関係しない)。ただし、行を 1 つも出さなくても `NextAfter` が進んだら保存する (今は行か gap を出したときだけ書くので、絞って捨て続けると保存が進まず、起動し直したときに誤った gap が出る)。

## 7. 送ったとき、結んだ PR と会話は引き継がれるか (Issue の質問の答え)

| もの | 引き継ぎ | 根拠 |
|---|---|---|
| 手で結んだ PR (と本文から読んだ結び付き) | **引き継ぐ**。Asana にタスクができた時点 (送信のあと) で、`desk:` から作った Asana の gid に移る。同じ PR が両方にあれば、TUI のもの、次に新しいほうを残す。承認待ちの間は `desk:` のまま。GitHub に送ったときは移さない (手元に残し、表示しない) | `store/desk_return.go` の `markSentIn` → `store/links.go` の `moveDeskLinksTx` (#263) |
| ローカルの会話 (タスクのコメント) | `include_comments` (CLI `--with-comments`) を付けたときだけ、Asana のコメントとして送る。**既定では送らず**、Asana にできた時点で「「<名前>」のメモ」というローカルのタスクに移す (`desk:` の新しい gid)。Asana の gid には付かない | `store/desk_send.go` の `DeskSendTask` (`IncludeComments`)、`markSentIn` (`memoFor`)、MCP `send_to_asana` の `include_comments` の既定 false (`mcpserver/desk.go`) |
| Asana のタスクに付けたローカルの会話 (#151) | もとから Asana の gid に付いている。送った発言は送った印として残る | `deskCommentSent` |
| エージェントとの会話 (`ask`・#262) | **引き継がない**。会話の相手の gid は始めたときに決まり、`desk:` のまま | `store/agentchat.go` (`target_gid` を書き換える所が無い)、`app/agentchat.go` の `Of` |

## 8. 層ごとの変え方

- **移行 39** (`internal/store/schema.go`): `desk_activity` に `project_gids TEXT NOT NULL DEFAULT '[]'`・`sent_to TEXT NOT NULL DEFAULT ''`・`approval_id TEXT NOT NULL DEFAULT ''`・`approval_kind TEXT NOT NULL DEFAULT ''` を足す。番号はリーダーが取り込む順で決める。
- `internal/domain/desk`: `ActionApprovalSent`・`ActionApprovalRejected`・`ActionApprovalFailed`・`ActionApprovalHeld`。`ActivityTarget` は task。
- `internal/store`:
  - `desk.go`: `log` が `project_gids` を決めて書く (5.1)。`logWith` を足す。`DeskActivityAfter` が新しい列を読む。
  - `approvals_send.go`: `noteApprovalTx(ctx, tx, id, action, by, now)` を足し、`DiscardApproval`・`stopApprovalTx` (状態を本当に変えたときだけ)・`SettleApprovals` (`done` で書き込みを消す前) から呼ぶ。`systemWrite` と同じ形の `deskWrite` で `log` を通す (500 行を残す決まり、`desk_meta.rev` を 1 つ上げる)。
  - `desk_return.go`・`desk_send.go`: `sent`・`send_project` の行に `sent_to`。
  - `asana_changes.go`: 所属の無いタスクは祖先をたどる。`noteDropped` に所属。
  - 共通の `taskProjectsTx(ctx, q, gid)` (ローカル・Asana・`local:` を受ける、8 段まで)。desk の表を名指しする SQL は `desk*.go` に置く (archtest)。
  - `approvals.go` の `dropEmptyApprovalsTx`: 消す前に `approval_rejected` (`by: "system"`)。
  - `project_gids` の列を読むときは `termsafe.Unmarshal` を通す。
- `internal/readmodel`: `DeskActivity` に `ProjectGIDs`・`SentTo`・`ApprovalID`・`ApprovalKind`。
- `internal/app`: `LocalActivityItem` に `ProjectGIDs []string \`json:"project_gids,omitzero"\``・`SentTo`・`ApprovalID`・`Kind`。`LocalActivityInput`・`AsanaChangesInput` に `Projects`。`Check` で 10 個まで。
- `internal/cli`: `watch.go` (`watchLine` に同じ項目、`--project`)・`desk_activity.go`・`task_changes.go`・`text_*.go` (3.3 の言葉)。
- `internal/mcpserver`: `desk_activity.go`・`task_changes.go` に `projects`、説明に 1 行。
- `internal/ui/format/desk.go`: 4 つの言葉。
- `internal/cli/agentguide.go`: 承認の結果を `watch` で待てることを 1 行。

## 9. 文書

- `docs/local.md`: ローカルの動きの項目 (`project_gids`・`sent_to`・承認の行)、`--project`、7 章の引き継ぎ。
- `docs/agents.md`: 承認の結果を `watch --jsonl` で待つ例 (`jq 'select(.approval_id == "apv_…")'`)。
- `docs/cli.md`・`docs/mcp.md`: 引数。`docs/sync.md`: Asana の変更の記録の `project_gids`。
- 英語版 (`docs/en/`) も同じコミットで。

## 10. 安全

- 行に入るのは gid・決まった言葉・承認の id・`kind` (asagao が決めた道具の名前) だけ。承認の要約・理由は JSON に出さない。`name` 列 (TUI だけ) に入れる要約は、今の承認の一覧と同じく termsafe の driver を通る。
- `--project`・`projects` は名前の解決にだけ使い、SQL には gid を引数で渡す。数は 10 まで、1 つ 256 バイトまで。
- 記録は承認の状態を変えるのと同じトランザクションなので、取り消された変更の行は残らない。行を足せないと状態も変わらない (送信は次の巡で決め直す)。
- 同時に動く複数のプロセス (TUI と `asagao sync`、MCP の `sync`) が同じ承認を決めても、行は 1 回だけ: store の書き込みは `_txlock=immediate` で 1 つずつ進み、行を足すのは、トランザクションの中で今の状態を読み直して本当に変えたときだけ (`DiscardApproval` は done・discarded を断る、`stopApprovalTx` は `from` に無ければ何もしない、`SettleApprovals` は `sending` のものだけ)。

## 11. 段階

1 つの段で実装する (移行・store・app・入り口・文書)。大きくなるなら、5・6 章 (プロジェクトと `--project`) を段 2 に分ける。

## 12. 受け入れ条件 (テスト)

1. 承認を TUI で捨てると、`approval_rejected` の行 (`approval_id`・`kind`・`task_gid`・`by: "tui"`) が 1 行、`local activity --after` で読める。`send_to_asana` の承認を捨てると、`task_gid` は `desk:…`、`project_gids` はそのローカルのプロジェクト。初期化・GitHub のログアウトで承認待ちが消えると、`approval_rejected` (`by: "system"`) が、消える前のタスクとプロジェクトを持って出て、`--project` で絞っていても届く。
1a. `send_to_asana` で上のタスクだけ送れてサブタスクで失敗すると、`approval_failed` に `task_gid` (`desk:…`) と `sent_to` (作った Asana の gid) が載る。
2. 承認して送れると、`approval_sent` が 1 行。`send_to_asana` では `task_gid` が `desk:…`、`sent_to` が作った Asana の gid。その前に `sent` の行にも同じ 2 つが載る。
3. Asana が断ると `approval_failed`、送る前の確かめで止まると `approval_held` が 1 行。状態が変わらない呼び出し (すでに `failed` のものへの `FailApproval`) では足さない。
4. 承認の状態を変えるトランザクションが失敗すると、行も残らない。
5. Asana のタスクの下のローカルのサブタスクの行に、その Asana のタスク (サブタスクなら祖先) のプロジェクトが載る。ローカルのプロジェクトのサブタスクには、そのプロジェクトが載る。
6. `--project` で、そのプロジェクトのタスクとサブタスクの行と `gap` だけが出る。2 つ渡すとどちらかに当たる行が出る。`next_after` は絞って捨てた行の分も進み、`watch --state` も進む。無い `desk:` の gid・無い名前はエラー。
7. JSON に名前・本文・承認の要約・理由が出ない。
8. 移行より前の行は `project_gids` が `[project_gid]` で出る。


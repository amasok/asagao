# 設計: ローカルの動きの行に、書いた入り口の lane を載せる (Issue #315)

## 1. 決めたこと

2026-12-21 に利用者が決めたこと (Issue #315 のコメント、おすすめどおり):

1. lane を付ける書き手は TUI・MCP・CLI の 3 つ。TUI は `--lane` (`tui.Deps.Lane`)、MCP は `asagao mcp --lane` か `ASAGAO_LANE` (`mcpserver.Server.Lane`)、CLI は `--lane` か `ASAGAO_LANE` (`cli/lane.go` の `decideLane`)。
2. 承認待ちを承認して反映した書き込みの行は、承認待ちに付いていた lane (`approvals.lane`) にする。承認した TUI の lane にはしない。
3. lane で絞る引数 (`watch --lane` など) は足さない。
4. Asana 側の行 (`watch --source asana`、`asana_changes`) には付けない。

この設計で決めたこと (6 章で理由。12 章の「決めること」は利用者に確かめる):

- lane は context で store まで運ぶ (`desk.WithLane`)。`by` のように引数で運ばない。
- `by: "system"` の行と、後始末 (`Desk.Settle`) の行には付けない。
- 承認の行 (`approval_sent`・`approval_rejected`・`approval_failed`・`approval_held`) は、どれも承認待ちの lane にする (`by` が何でも)。
- MCP は、その呼び出しの lane (道具の引数 `lane` があればそれ、無ければ起動の lane) にする。承認待ちに付く lane と同じ値。

## 2. 今の道 (調べたこと)

- 書き手 `by` は、入り口が `UseCases.WithDesk(by, …)` で決め、`app.Desk.By` から store の各関数の引数 `by` に渡る (app で約 70 か所、store の `deskTx(ctx, by, now, …)` が 38 か所)。`deskTx` が `deskWrite{by}` を作り、`logRow` が `desk_activity` に 1 行書く。
- asagao が自分でする書き込みは `systemWrite` (`desk_return.go`) が `by: "system"` の `deskWrite` を作る (戻し・見失った送り・GitHub の後始末・承認の行)。
- 承認の行は `logApprovalTx` (`approvals_note.go`) が `systemWrite` で書き、`by` だけを差し替える (承認した人: `tui`・`web`、ほかは `system`)。
- lane は 3 つの入り口にある。どれも `approval.ValidLane` を通ったものか `""`。
  - TUI: `tui.Deps.Lane` (`model.New` で形が違えば `""`)。
  - MCP: `Server.Lane`。`remoteWriteTools` の道具は引数 `lane` で 1 回ごとに上書きでき (`schema.go` の `callLane`)、`auditCall(ctx, tool, lane, …)` が承認の決め (`approval.Decision.Lane`) に入れる。
  - CLI: `a.lane` (`decideLane`、TUI と web では `""`)。`startAudit` が承認の決めに入れる。
- 入り口は 1 回の呼び出しごとに context に `audit.Who` と承認の決めを入れている (TUI は `model.New` の `m.ctx`、CLI は `startAudit`、MCP は `auditCall`)。

## 3. 記録

移行 45 (`internal/store/schema.go` の末尾):

```sql
ALTER TABLE desk_activity ADD COLUMN lane TEXT NOT NULL DEFAULT '';
```

- `''` は lane なし。前からある行は `''` のまま。索引は付けない (絞る引数が無い)。
- 書くときも読むときも `approval.ValidLane` に合わない値は `''` にする (4・5 章)。列に入るのは `''` か正しい lane だけ。

## 4. 書く道

### 4.1 context で運ぶ

`internal/domain/desk` に新しい `lane.go`:

```go
// WithLane returns ctx carrying the lane of the writes made under it ("" for none).
func WithLane(ctx context.Context, lane string) context.Context
// LaneFrom is the lane ctx carries ("" when none).
func LaneFrom(ctx context.Context) string
```

引数で運ばない理由: `by` と同じ道にすると、app の約 70 か所と store の 38 の関数の形が変わる。lane は呼び出しごとの目印で、入り口が context に入れる `audit.Who`・承認の決めと同じ性質なので、同じ所で context に入れる。入れる所は 3 つ:

| 入り口 | 入れる所 | 値 |
|---|---|---|
| TUI | `tui.New` の終わり、`ValidLane(deps.Lane)` を見た後 (`m.ctx = desk.WithLane(m.ctx, m.deps.Lane)`) | `--lane` (形が違えば `""`) |
| MCP | `mcpserver.(*Server).auditCall` (`app.DecideApproval` の隣) | 呼び出しの lane (`callLane`、無ければ `Server.Lane`) |
| CLI | `cli.(*app).startAudit` (`usecase.DecideApproval` の隣) | `a.lane` |

`context.WithoutCancel` は値を残すので、TUI の裏の処理 (`ask.go` など) も lane を持つ。

### 4.2 store

- `deskWrite` に `lane string` を足す。
- `deskTx`: `by != desk.BySystem` で `approval.ValidLane(desk.LaneFrom(ctx))` なら `w.lane` にする。ほかは `""`。
- `systemWrite`: `lane` は `""` (context を見ない)。
- `logRow`: `INSERT` に `lane` を足し、`w.lane` を書く (書く前にもう一度 `ValidLane`、合わなければ `""`)。
- 承認の行: `approvalNote` に `lane` を足し、`approvalNoteTx` が `approvals.lane` を読む (`approvals_view.go` の `readLane` を通す。合わなければ `""`)。`logApprovalTx` は `w.lane = n.lane` にしてから `logRow`。`by` が `tui`・`web`・`system` のどれでも、承認待ちの lane になる。

### 4.3 app

- `app.Desk.Settle` の始めで `ctx = desk.WithLane(ctx, "")`。後始末は、その入り口の書き込みではなく、誰かが前に送ったものの片付けなので付けない (6 章の 2)。
- `UseCases.Desk` (`usecases.go:139`) と `WithDesk` は変えない。

## 5. 読む道

- `readmodel.DeskActivity` に `Lane string \`json:"lane,omitempty"\``。`deskActivityColumns` に `lane`、`scanDeskActivity` で読み、`ValidLane` に合わなければ `""`。
- `app.LocalActivityItem` に `Lane string \`json:"lane,omitempty"\`` (`By` の次)。`localActivityItem` で写す。`local activity --json` と MCP の `list_local_activity` はこの型をそのまま返すので、両方に出る。
- `cli/watch.go` の `watchLine` に `Lane string \`json:"lane,omitempty"\`` (`By` の次)。`(*watcher).print` で写す。`gap` の行と Asana の行 (`watchAsanaLine`) には付けない。
- 文字の行 (`local activity`・`watch` の `--jsonl` なし) と TUI の「⌂ ローカルの動き」には出さない。
- `list_local_activity` の説明に「lane: the lane of the TUI, MCP server or CLI that wrote it (absent for none); an unchecked label」を 1 文足す。

### 5.1 `local activity --json` の 1 件 (前と後)

前:

```json
{"seq": 1042, "at": "2026-12-22T00:50:00.123Z", "by": "tui", "op": "add_comment", "task_gid": "1209876543210",
 "project_gids": ["1201111111111"]}
```

後 (`asagao --lane prj-a` の TUI で書いた):

```json
{"seq": 1042, "at": "2026-12-22T00:50:00.123Z", "by": "tui", "lane": "prj-a", "op": "add_comment", "task_gid": "1209876543210",
 "project_gids": ["1201111111111"]}
```

lane の無い TUI・前からある行は、前と同じ (`lane` の欄が無い)。

### 5.2 `watch --jsonl` の行 (前と後)

前:

```jsonl
{"source":"local","seq":1043,"at":"2026-12-22T09:00:00.123Z","op":"add_comment","task_gid":"desk:8f3a1c0e5b7d2a94","project_gid":"desk:0b1c2d3e4f5a6b7c","project_gids":["desk:0b1c2d3e4f5a6b7c"],"by":"tui"}
{"source":"local","seq":1044,"at":"2026-12-22T09:01:00Z","op":"approval_sent","approval_id":"apv_abcdefghijklmnopqrst","kind":"update_task","task_gid":"1209876543211","project_gids":["1201111111111"],"by":"tui"}
```

後 (1 行目は `--lane prj-a` の TUI が書いた。2 行目は `asagao mcp --lane prj-b` のエージェントが頼み、`prj-a` の TUI で承認した):

```jsonl
{"source":"local","seq":1043,"at":"2026-12-22T09:00:00.123Z","op":"add_comment","task_gid":"desk:8f3a1c0e5b7d2a94","project_gid":"desk:0b1c2d3e4f5a6b7c","project_gids":["desk:0b1c2d3e4f5a6b7c"],"by":"tui","lane":"prj-a"}
{"source":"local","seq":1044,"at":"2026-12-22T09:01:00Z","op":"approval_sent","approval_id":"apv_abcdefghijklmnopqrst","kind":"update_task","task_gid":"1209876543211","project_gids":["1201111111111"],"by":"tui","lane":"prj-b"}
```

`source: "asana"` の行と `op: "gap"` の行は変わらない。

## 6. lane が落ちうる道と決め

| 道 | 行の `by` | 行の lane | 理由 |
|---|---|---|---|
| 1. TUI のキーでの書き込み (会話・タスク・移動・コピー・参照・戻し・既定のプロジェクトを作る) | `tui` | TUI の lane | `m.ctx` を通る |
| 2. 同期・送ったあとの後始末 (`Desk.Settle` → `DeskSettleMaybe` など) | `tui`・`cli` など | なし | 他の入り口が前に送ったものも片付けるので、今の入り口の lane は合わない。`Settle` で外す |
| 3. asagao 自身の書き込み (`systemWrite`、`PushNow` の `Desk` の `by: "system"`) | `system` | なし | 入り口の書き込みではない。承認が要らないときにエージェントが上げたタスクの `sent`・戻しの行もここ (lane なし)。送った結果は `task_gid` で結ぶと文書に書く |
| 4. 承認して送った (`approval_sent`) | 承認した `tui`・`web`、ほかは `system` | 承認待ちの lane | 決めたことの 2 |
| 5. 承認待ちを捨てた・保留・失敗、消えた (`approval_rejected`・`approval_held`・`approval_failed`) | `tui`・`system` | 承認待ちの lane | 4 とそろえる。頼んだ作業場が結果を知るため |
| 6. web の承認画面で承認 | `web` | 承認待ちの lane | web の context に lane は無いが、4 の道で決まる。web が desk に書くのは `Desk.Settle` だけ (`wire.go` の `in.App.Desk`)。それも 2 で外す |
| 7. MCP の書き込み (承認を待たない・待つの両方) | `mcp:<名前>` | 呼び出しの lane | `auditCall` で入れる。承認待ちに積んだ呼び出しの行 (`send` など) は、その承認待ちと同じ lane になる。引数 `lane` を取らない道具 (`remoteWriteTools` に無い `add_local_comment`・`copy_to_local` など) は、いつも起動の lane |
| 8. CLI の書き込み (`local …`・`task …` など) | `cli`・`cli:agent` | `a.lane` | `startAudit` で入れる。TUI として動く `asagao` と `mcp` は `startAudit` を飛ばすが、それぞれ 1・7 で入れる |
| 9. TUI のエージェントへの質問の提案を反映 (`Proposals`) | `tui` | TUI の lane | TUI の操作なので 1 と同じ |
| 10. `--dry-run` | — | — | 捨てる写しに書くだけ |

`DeskCheckAgentSend` などが `deskWrite` を直に作る所 (`desk_assignee.go`) は、確かめだけで行を書かないので変えない。

## 7. 守り (書き手の詐称・信用できない入力)

- **lane は証しではない。** CLI の `ASAGAO_LANE`・MCP の `--lane` と引数 `lane` は、エージェントが自分で決められる。今の承認待ちの lane と同じく「確かめていない目印」で、`mcp:<名前>` の `by` と同じ扱い。文書と `list_local_activity` の説明に書く。見回りは「起こす先を選ぶ」ことにだけ使い、書けるかどうかの判断に使わない。
- **人の書き込みかどうかは `by` で見る。** `tui` は TUI だけが書け (MCP は `mcp:` が前に付く、CLI は `cli`・`cli:agent`)、lane では変わらない。エージェントが他の作業場の lane を名乗って書いても、行の `by` は `mcp:…`・`cli…` のまま。ただし、別の作業場のエージェントでも `by` が同じこと (どれも `mcp:claude-code` など) が多いので、`by` だけでは「自分の書き込み」も「ほかの lane を名乗った書き込み」も見分けられない。
- **承認の行の lane は、頼んだ側が名乗ったもの。** `approval_sent` が `by: "tui"` でも、lane はその lane の TUI が書いたしるしではない。`approval_failed`・`approval_held` は人の操作なしに `by: "system"` で、エージェントが選んだ lane が付く。
- 文書 (`docs/agents.md` の見回りの段落・`docs/local.md`) に書くこと: lane で起こす先を選ぶとき、人の書き込みとして信じるのは `by: "tui"` の行だけにし、`mcp:`・`cli`・`cli:agent` の行と承認の行の lane は自称として扱う。
- **形**: どの道でも `approval.ValidLane` (英数字と `-`・`_`・`.`、64 文字まで) を通ったものしか列に書かない。読むときももう一度確かめる。端末の制御文字・改行・大きすぎる値は入らない。
- 承認の行の lane は `approvals.lane` (積むときに確かめ、あとから変わらない) から読むので、承認する側の入り口は変えられない。

## 8. 層ごとの変え方

| 層 | ファイル | 変えること |
|---|---|---|
| domain | `internal/domain/desk/lane.go` (新) | `WithLane`・`LaneFrom` |
| store | `schema.go` | 移行 45 |
| store | `desk.go` | `deskWrite.lane`、`deskTx`、`logRow`、`deskActivityColumns`、`scanDeskActivity` |
| store | `approvals_note.go` | `approvalNote.lane`、`approvalNoteTx`、`logApprovalTx` |
| readmodel | `desk.go` | `DeskActivity.Lane` |
| app | `desk_activity.go` | `LocalActivityItem.Lane`、`localActivityItem` |
| app | `desk_send.go` | `Desk.Settle` で lane を外す |
| tui | `model.go` | `New` で `desk.WithLane` |
| mcpserver | `audit.go`・`desk_activity.go` | `auditCall` で `desk.WithLane`、道具の説明 |
| cli | `audit.go`・`watch.go` | `startAudit` で `desk.WithLane`、`watchLine.Lane` |
| wire (テスト) | `backup_notice_attack_test.go` | `undoNewestMigration` に 45 |
| 文書 | `docs/local.md`・`docs/agents.md`・`docs/mcp.md` と `docs/en/` | 行の例と `lane` の説明、証しではないこと (7 章) |
| 文書・ヘルプ (8.1) | `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と `docs/en/`、`cli/root.go`・`cli/lane.go`・`cli/agentguide.go`・`mcpserver/schema.go`・`mcpserver/approval.go`・`mcpserver/server.go` | 「lane は承認待ちだけの目印」「承認が要らないときはどこにも残さない」を直す |

### 8.1 lane の役目の説明を広げる

Issue #303 のときの文書と説明は、lane を「承認待ちだけの目印」とし、「承認が要らないときは使わず、どこにも残さない」と書いている。この変更で、ローカルの動きの行には承認が要るかどうかによらず残るので、次を直す (仕様は write-approval の delta)。

- `docs/agents.md` (lane の節と見回りの段落、`agent-guide` の写し)・`docs/mcp.md` (`lane` の引数と instructions の写し)・`docs/cli.md` (全体の `--lane`、TUI の `--lane`)・`docs/tui.md` (TUI の `--lane`) と `docs/en/` の同じ所
- `internal/cli/root.go` の `--lane` のヘルプ、`internal/cli/lane.go` と `internal/mcpserver/server.go` の注釈
- `internal/mcpserver/schema.go` の `laneDesc`、`internal/mcpserver/approval.go` の instructions (`docs/mcp.md` の写しと `TestDocsHaveInstructions` で突き合わせる)、`internal/cli/agentguide.go` (`docs/agents.md` の写し)

直す向き: 「承認待ちと、ローカルの動きの行に付く目印。承認が要らないときは承認には残らないが、ローカルの動きの行には残る。確かめていない目印」。

## 9. 段階

1 段。移行・書く道・読む道・文書を 1 つのブランチで。

## 10. 受け入れ条件 (テスト)

1. `--lane prj-a` の TUI (`tui.New` に `Deps.Lane`) でローカルの会話に書くと、`local activity --json` と `watch --jsonl --once` の行に `"lane":"prj-a"`。lane の無い TUI では欄が出ない。
2. `asagao mcp --lane prj-b` の `add_comment` の行は `prj-b`。引数 `lane: "prj-c"` を渡せる道具 (`send_to_asana` など) の行は `prj-c`。
3. `ASAGAO_LANE=prj-d asagao local …` (書き込み) の行は `prj-d`。`--lane prj-e` が勝つ。
4. MCP の `--lane prj-b` で積んだ承認待ちを、`--lane prj-a` の TUI で承認して送ると、`approval_sent` の行は `by: "tui"`・`lane: "prj-b"`。web で承認しても `prj-b`。捨てる (`approval_rejected`)・初期化で消える (`by: "system"`) も `prj-b`。保留 (`approval_held`)・失敗 (`approval_failed`) も `prj-b`。
5. 同期のあとの後始末の行 (`DeskSettleMaybe` の行など) と `by: "system"` の行には、TUI に lane があっても欄が無い。 `send_to_asana` の途中の `Settle` (`desk_send.go`) の行に lane が無く、その後の送りの行には呼び出しの lane が付く。
6. 移行の前からある行は lane なしで読める。列に手で `"bad lane\x1b"` を入れた行は、読むと欄が無い。
7. `watch --source asana` の行と `gap` の行には `lane` が無い。
8. 形の違う lane を context に入れて (`desk.WithLane(ctx, "../x")`) store に書かせても、列は `''`。
9. `wire` の `undoNewestMigration` に 45 があり、古い store から開ける。

## 11. 先の案 (#315 には入れない)

- `watch --lane`・`local activity --lane`・`list_local_activity` の `lane` で絞る。
- TUI の「⌂ ローカルの動き」に lane を出す。

## 12. 決めること (利用者に確かめる)

1. **MCP の行の lane に、道具の引数 `lane` を使うか。** おすすめ: **使う (その呼び出しの lane = 承認待ちに付くのと同じ値)**。同じ呼び出しで、承認待ちと行の lane が食い違わない。起動の `--lane` だけにすると、引数で lane を変えた `send_to_asana` の「送る」の行と、その承認の行の lane が別になる。詐称のしやすさは変わらない (どちらもエージェントが決める)。
2. **承認を送った行 (`approval_sent`) 以外の承認の行にも、承認待ちの lane を付けるか。** おすすめ: **付ける** (捨てた・保留・失敗・消えた)。頼んだ作業場のエージェントが結果に気づけるため。

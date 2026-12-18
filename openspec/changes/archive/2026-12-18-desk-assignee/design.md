# 設計: ローカルのタスクの担当と前提 (Issue #296)

## 1. 今どうなっているか

| 場所 | 今の振る舞い |
|---|---|
| `internal/store/schema.go` の `desk_tasks` | 担当の列も前提の表も無い |
| `internal/app/desk_route.go` の `createOnDesk`・`resolveDeskUpdate` | `assignee` は `me` と `""` だけ何もせず受け、ほかは断る |
| `internal/app/desk_query.go` の `TaskList`・`listNoted` | 担当の既定 (`me`) はローカルに当てず、頼まれた担当の条件があればローカルを全部外す (task-filter「ローカルだけのタスクと GitHub の Item」) |
| `internal/app/relations.go` の `SetDependency` | `desk:` を `refuseFields(… FieldDependencies)` で断る |
| `internal/store/dependencies.go` | Asana の依存 (`task_dependencies`)。`MaxDependencies = 30` (依存と被依存の合計)、`checkNewDependency` の再帰 CTE で輪を断る。`local:` の gid を断る (`tLocalDependency`) |
| `internal/ui/format` の `TaskBadges`・`TaskBadgeParts` | `OpenDependencies > 0` で `[待ち1]`・`待ち 1` を出す (Asana のタスク) |
| `internal/tui/desk.go` の `deskWho` | ローカルの行の右に「最後に変えた人」(`AI·2分`) |
| `internal/tui/deps.go` | Asana のタスクの依存の付け外し (`openDependencyTargets` ほか) |
| `internal/webui` | 承認の画面だけ。タスクの一覧は無い |

## 2. 担当

### 2.1 値 (決めること 1: 案 1 を採る)

| 値 | 意味 | 画面 |
|---|---|---|
| `me` | 利用者 (この PC の人) がやる | `@自分` |
| `agent` | エージェントがやる | `@AI` |
| `""` (未設定) | 決めていない。移行前のタスクはこれ | 出さない |

- Asana のユーザーとは結び付けない (ローカルは人の名簿に依存しない)。
- どのエージェントかは持たない。代わりに **誰が担当を決めたか** (`assignee_by`: 書き手、`assignee_at`: 時刻) を持つ。`me` を AI が決めたら、画面は「あなた (AI の依頼)」と出せる (4 章の守りにも使う)。案 2 の名前は `changed_by` と重なり、書き手の名乗り (`mcp:<clientInfo>`) は詐称できるので、担当の判断には使わない。

### 2.2 初期値 (決めること 2: 案 1 を採る)

作るときに `assignee` を渡さなければ、書き手から決める (`desk.DefaultAssignee(by)`):

| 書き手 | 初期値 |
|---|---|
| `tui`・`cli` | `me` |
| `mcp`・`mcp:<名前>`・`cli:agent` (`desk.IsAI`) | `agent` |
| `system` (asagao が自分で作るタスク。上げたときに残したコメントを移す「<名前> のメモ」など) | 未設定 |

- 写す・移す (`copy_to_local`・TUI の `u`) で作るタスクも、その操作をした書き手で決める (写した Asana の担当は写さない。今の `dropped` に `assignee` が出るのはそのまま)。
- サブタスクも同じ決まり。親の担当は引き継がない。

### 2.3 過去のタスク (決めること 6: おすすめのまま)

移行では全部 `""` にする。`changed_by` からは推測しない (最後に触った人と持っている人は違う)。TUI の `f` の「担当: 未設定」で見つけて付けられる。

### 2.4 置き場所

```go
// internal/domain/desk/desk.go
const AssigneeMe, AssigneeAgent = "me", "agent"
func ParseAssignee(s string) (string, error)   // me・agent・none (と "") だけ。ほかは ErrAssignee (値は 40 文字まで返す)
func DefaultAssignee(by string) string
type NewTask struct { …; Assignee string }      // "" なら DefaultAssignee(by)
type TaskChanges struct { …; Assignee *string }  // Empty() にも入れる
```

### 2.5 入り口

| 入り口 | 作る | 変える |
|---|---|---|
| MCP | `create_task {local_only: true, assignee: "me" \| "agent" \| "none"}` | `update_task {gid, assignee: "me" \| "agent" \| ""}` |
| CLI | `task create --local-only --assignee me\|agent\|none` | `task assign <gid> me\|agent\|none` |
| TUI | 作った人で決まる (`me`)。クイック追加の `@…` は今までどおり名前に残す | `@` (7.3) |

- 今の「`assignee: "me"` は何もせず受ける」は無くなり、`me` を本当に付ける。エージェントが習慣で `me` を渡すと人のタスクになるので、段 1 で、答えの `note` に「担当を自分 (利用者) にしました」と書き、MCP の instructions と `create_task`・`update_task` の説明に「人に頼むときだけ `me`」と書く (`agent-guide` と文書は段 3)。
- 人の名前・gid は今までどおり断る (使える値を挙げる)。

### 2.6 項目の表

`desk.TaskFields` に `assignee` と `dependencies` を足す (`capability.Of(PlaceDesk)` が読む。足さないと `RefuseUnsupported` が先に断る)。

### 2.7 戻すときの値

書き残しから戻すとき (`DeskRestore`)、`assignee` は `ParseAssignee` に通し、読めなければ未設定にする。`assignee_by` は `desk.OneLine` をかけて 64 文字で切る。4 章の 200 件の上限は戻す道では数えない (前にあったものを戻すだけで、増やす道ではないため)。

## 3. 前提 (決めること 3: 案 1 を採る)

### 3.1 意味

「A の前提は B」= A は B が終わるまで進められない (A が B を待つ)。Asana の依存と同じ向き。

- 前提も待つ側も、まだ上げていないローカルのタスク (`desk:`、`sent_to` が空) だけ。Asana のタスク・`local:`・GitHub の Item は今までどおり断る。
- 自分自身・輪 (B がすでに A を直接か間接に待つ) を断る。
- 1 つのタスクの前提と待つ側を合わせて 30 件まで (Asana と同じ `MaxDependencies`。上げるときに Asana が断らないように)。1 回の呼び出しで渡せる gid も 30 件まで。
- 親子とは別のもの。親子の向きは見ない。

### 3.2 スキーマの移行 (42)

```sql
ALTER TABLE desk_tasks ADD COLUMN assignee    TEXT NOT NULL DEFAULT '';
ALTER TABLE desk_tasks ADD COLUMN assignee_by TEXT NOT NULL DEFAULT '';
ALTER TABLE desk_tasks ADD COLUMN assignee_at TEXT NOT NULL DEFAULT '';
CREATE TABLE desk_task_deps (
	task_gid       TEXT NOT NULL,          -- 待つ側
	dependency_gid TEXT NOT NULL,          -- 前提
	created_at     TEXT NOT NULL DEFAULT '',
	created_by     TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (task_gid, dependency_gid)
);
CREATE INDEX desk_task_deps_dependency ON desk_task_deps(dependency_gid);
```

外部キーの動作 (CASCADE) は付けない (local-tasks「ローカルのデータの置き場所と ID」)。#294 が 41 を使うので 42。取り込む順で番号が変われば、リーダーが付け直す。

### 3.3 終わっているか

前提 B が「終わっている」のは次のどれか:

- B が完了 (`completed = 1`)。
- B を上げた (`sent_to` が本物の gid) あと、キャッシュの Asana のタスクが完了。キャッシュに無ければ終わっていない扱い。
- B を消した: 消すときに辺も消すので、残らない (3.5)。

`open_dependencies` = 終わっていない前提の数。`open_dependents` = B を待つ、未完了で上げていないタスクの数。`waiting_agents` = そのうち担当が `agent` のものの数。一覧では 1 回の読み出しで求める (`desk_awaiting.go` と同じく行ごとに読み直さない)。

### 3.4 付ける・外す

Asana と同じ引数と名前にそろえる:

| 入り口 | 付ける | 外す |
|---|---|---|
| MCP `update_task` | `add_dependencies` / `add_dependents` | `remove_dependencies` / `remove_dependents` |
| CLI | `task depend <gid> --add … --add-dependent …` | `--remove …` / `--remove-dependent …` |
| TUI | 詳細の「前提」の節で `+` (7.4) | 行で `x` |

- **項目と同じ 1 つの変更にする**: `desk.TaskChanges` に `AddDeps`・`RemoveDeps`・`AddDependents`・`RemoveDependents` (gid の並び) を持たせ、`DeskUpdateTask` の 1 つのトランザクションで、名前・完了・担当などと一緒に当てる。`update_task` に項目と前提を一緒に渡しても、途中まで書かれることは無い。1 つでも断れば何も変えない。`app` では `resolveDeskUpdate` が依存の引数を `TaskChanges` に写す (`relations.go` の `SetDependency` は Asana と `local:` のまま)。CLI の `task depend` も同じ `UpdateTaskInput` を使う (`write.go` の今の道)。
- すでにある辺を足す・無い辺を外すのは何もしない。
- 輪の確かめは `checkNewDependency` と同じ形の再帰 CTE を `desk_task_deps` に当てる (`dependencies.go` は変えず、desk の側に書く)。たどる数を 10,000 で打ち切り、超えたら断る (壊れた表で止まらないように)。
- 付け外しは、待つ側の `changed_at`・`changed_by` と `desk_meta.rev` を進める (TUI が 2 秒ごとの読み直しで気づき、同時の編集の確かめにも入る)。前提の側は変えない。
- 活動の記録は今の `update_task` の行 (対象は待つ側)。新しい活動の種類は作らない (`store/desk.go` の `logRow` に触らない。#294 が触る)。
- エージェントが人のタスク (担当 `me`) に前提を足して「待ち」にするのは許す。人に「この AI の作業が終わるまで待って」と知らせる使い方 (人のデプロイが AI のテストを待つ、など) で、表示だけの印なので害が無く、人はいつでも外せる。

### 3.5 消す・戻す・写す

- 前提は `readmodel.DeskRows.Deps []DeskDepRow` (`task_gid`・`dependency_gid`・`created_at`・`created_by`) に入れる。消す行を集めるときに、消すタスクに関わる辺 (どちら側でも) を入れ、`deleteRows` で消す。書き残し (`desk-deleted.jsonl`) と書き出し (`DeskExport`) にも同じ形で入る。
- 戻す (`DeskRestore`): 辺ごとに両側の gid の形 (`desk:` と 16 桁) を確かめ、両側があって上げていなければ戻す。1 つのタスクに戻す辺は 30 件まで、1 行の辺は戻すタスクの数 × 30 件までで、超えた分と戻せない辺は捨てて、その数を戻した結果の `note` に出す。
- 数 (`open_dependents` など) は `desk_task_deps` を `desk_tasks` と JOIN して数え、残った辺 (相手の無いもの) は数えない。
- 写す・移すで、Asana の依存は写さない (今と同じ。`dropped` に `dependencies`)。

## 4. 人のタスクを守る (書き手の詐称)

書き手は入り口が決める (`tui`・`cli`・`cli:agent`・`mcp:<名前>`)。引数では変えられない。エージェントの書き手 (`desk.IsAI`) には、**守るタスク**について次を断る。

### 4.1 守るタスク (新しい決めること: 範囲)

| 案 | 守るタスク |
|---|---|
| A (今の広さ) | 担当が `me` のタスク全部 |
| **B (推し)** | 担当が `me` で、未完了のタスクに待たれている (`open_dependents > 0`) か、AI が `me` にした (`assignee_by` が AI) もの |

B を推す理由: 今は、人が TUI で作ったローカルのタスクをエージェントが完了にする使い方ができる (「この手順を進めて、終わったら完了にして」)。移行のあと人の作ったタスクは初期値が `me` になるので、A だとこれが全部断られる。守りたいのは「AI が人に頼んだ確認」と「AI が待っている人のタスク」で、B はその両方を含む。人が作って誰にも待たれていないタスクは、今と同じく AI が片付けられる。

### 4.2 断ること (守るタスクについて)

| 断ること | 理由 |
|---|---|
| 担当を変える (`me` → `agent`・未設定) | 人の仕事・人への頼みを AI が取り下げない |
| 完了する | 確認待ちを AI が自分で片付けて、人が見ないまま進むのを防ぐ |
| 消す (サブタスク・親・プロジェクト・Asana のタスクに付けたものをまとめて消すことも) | 同上 |
| 未完了のまま前提から外す (`remove_dependencies`・`remove_dependents` のどちら側からも) | 同上 |
| Asana に上げる (`send_to_asana`・`task send`・`local send <project>` で、上げる組に入っている) | 上げたあとの Asana の gid に `update_task {completed: true}` を送れば、人の確認なしに前提が終わる |

- 確かめは `desk.CheckAgentWrite(by, task, change)` の 1 か所。store では、消す道は消す行を集めたあと `deleteRows` の前 (`DeskDeleteTask`・`DeskDeleteProject`・`DeskDeleteAnchored` が通る共通の所) で、上げる道は `DeskSendTask` とプロジェクトを上げる道が組を決めたあとで、変える道は `DeskUpdateTask` で、変更をまとめて (担当・完了・前提の外しを一度に) 確かめる。
- 許すこと: `me` のタスクを作る・前提に足す (人に確認を頼む本来の使い方)、名前・説明・期日を変える、コメントを書く、`agent` → `me` にする。
- 断りの文は次にすることを書く: 「このタスクは利用者 (me) の確認待ちです。完了・削除・担当の変更・前提の解除・上げるのは利用者だけができます。利用者に頼んでください (利用者は `asagao task list --where local --assignee me --blocking-agent` で見られます)」。何も変えない。
- エージェントが人に割り当てた未完了のタスク (`assignee = 'me'` で `assignee_by` が AI) は全部で 200 件まで。超えたら作成・担当の変更を断る (人の一覧を埋め尽くさないように)。
- 限り: CLI はエージェントの印 (`ASAGAO_ACTOR=agent`・`CLAUDECODE`・`GEMINI_CLI`) が無ければ `cli` (人) になる。印を消したエージェントは人として書ける。これは今の書き手の決まりと同じ限りで、この変更では広げない (docs/local.md に書く)。

### 4.3 大きさと文字

- `assignee` は決まった値だけ。断りの文に返す値は `desk.OneLine` をかけて 40 文字まで。
- 前提の gid は `desk:` と 16 桁の 16 進数のときだけ受け、違えば値を返さずに断る。
- 前提の相手の名前 (エージェントが書いた文字列) を画面・CLI のテキスト・断りの文に出すときは `desk.OneLine` と `termsafe` を通し、60 文字で切る (今のローカルの名前と同じ道)。
- `assignee_by` (書き手の名前) を画面・CLI のテキストに出すときも `termsafe` を通し、`desk.SignatureName` の名前を 40 文字で切る。

## 5. 絞る・読む (決めること 4: 案 1 を採る)

### 5.1 `assignee` の値

| 値 | Asana のタスク | ローカルのタスク |
|---|---|---|
| `me` | 自分が担当 (今と同じ) | 担当が `me` |
| `agent` (新) | 当たらない | 担当が `agent` |
| `none` (新) | 当たらない | 担当が未設定 |
| 人の gid か名前 | その人 (今と同じ) | 当たらない |
| `any` | 全員 (今と同じ) | 全部 |

- 担当の既定 (`list_tasks` の `me`) は今までどおりローカルに当てない。
- `agent`・`none` は ローカルだけの値。ローカルだけの値 (`agent`・`none`・5.2 の `blocking`・`blocking_agent`) があって `where` を渡さなければ、Asana とローカルの両方 (`WhereWritable`) を読む (`list_tasks` の既定の `asana` から広げる。Asana の分は 5.3 で 0 件になるか、`blocked`・`me` なら当たる)。`where: "asana"`・`"github"` と一緒なら断る。`where: "all"` では GitHub の分は当たらない (`unapplied` には出さない。値の意味どおり 0 件)。
- `assignees` (#240) に混ぜられる (`["me", "agent"]` = 自分かエージェント)。`any` は今と同じくほかと混ぜられない。
- これで task-filter「ローカルだけのタスクと GitHub の Item」の「担当者の条件があればローカルを出さない」を変える (spec の MODIFIED)。

### 5.2 前提で絞る

| MCP | CLI | 意味 | 置き場所 |
|---|---|---|---|
| `blocked: true` | `--blocked` | 終わっていない前提がある | Asana (キャッシュの `open_dependencies`) とローカル |
| `blocking: true` | `--blocking` | 未完了のタスクに待たれている | ローカルだけ |
| `blocking_agent: true` | `--blocking-agent` | 担当 `agent` の未完了のタスクに待たれている | ローカルだけ |

- 「自分のタスクのうち AI を待たせているもの」は `{"where": "local", "assignee": "me", "blocking_agent": true}` / `asagao task list --where local --assignee me --blocking-agent`。
- `blocking`・`blocking_agent` は Asana のタスクには当たらない。`where` の扱いは 5.1 と同じ (無ければ `WhereWritable`、`asana`・`github` なら断る)。`blocking` と `blocking_agent` は一緒に渡せない。
- `view`・`group_by`・`include_subtasks`・`awaiting_reply` とは一緒に渡せない (断る)。並びは今の一覧と同じ。

### 5.3 担当の値の解き方

- `BuildFilterWhere` (`app/desk_read.go`) と store の `BuildFilter` で、人の名前を引く `ResolveUsers` の前に、ローカルの値 (`me`・`agent`・`none`) を取り分けて `readmodel.TaskFilter.LocalAssignees` に入れる。`me` は両方に入る (Asana の分は今どおり自分の gid)。
- 取り分けたあと Asana の担当 (`AssigneeGIDs`) が空になったら (`agent`・`none` だけ)、Asana の分は 0 件にする (担当で絞らない、にしない)。
- ローカルの `me` はログインしていなくても解ける。Asana を読まないとき (`where: local`) は、自分の gid を引かない。
- `DeskTasks` は `LocalAssignees` で絞る (空なら担当で絞らない。人の gid だけのときは今どおり全部外す)。

### 5.4 出す項目

`task list --json`・`list_tasks`・`search_tasks` のローカルの行と、`task show --json`・`get_task`:

```json
{"gid": "desk:…", "local_only": true,
 "local_assignee": "me", "local_assignee_by": "mcp:claude-code", "local_assignee_at": "2026-12-18T10:02:00+09:00",
 "open_dependencies": 1, "open_dependents": 2, "waiting_agents": 2}
```

- 名前は `local_assignee`・`local_assignee_by`・`local_assignee_at` (文字列、未設定は出さない)。Asana の行の `assignee` は人の型 (`{gid, name}`) なので、同じ名前で型を変えると読む側が迷う。引数の `assignee` は同じ名前のまま (`me`・`agent`・`none`) にする。
- 数は 0 のとき出さない (`omitempty`)。`get_task` と `task show` には `dependencies`・`dependents` (Asana と同じ `DependencyView`: `gid`・`name`・`completed`) も出す。
- CLI のテキストの一覧は、名前のあとに `@自分`・`@AI`、`[待ち1]`、`[AI待ち2]`。

## 6. 上げる (決めること 5: おすすめのまま)

design-send.md に分けた (6.1 担当・6.2 前提・6.3 dry_run)。担当は上げず、前提は上げる 1 回の中で両側が上がるときだけ Asana の依存にする。

## 7. TUI

design-tui.md に分けた (7.1 一覧・7.2 サイドバー・7.3 `@`・7.4 詳細・7.5 `f`・7.6 web)。

## 8. 文書と案内

- 段 1: 答えの `note` と、MCP の instructions・`create_task`・`update_task`・`list_tasks` の説明 (「人に頼むときだけ `me`」、`agent`・`none`、守るタスクの断り)。
- 段 3 (approval-edit-batch を取り込んでから書く): `docs/local.md` (「持てる項目」、「画面での見分け方」の `@自分`・`@AI`・`⧗AI N`・「⌂ AI が待っている」、新しい節「担当と前提」(人に確認を頼む流れ、4 章の守りと限り)、上げるときの扱い)、`docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/agents.md`、`asagao agent-guide` (`internal/cli/agentguide.go`): 「人の確認・判断が要るときは、`assignee: "me"` のローカルのタスクを作り、自分のタスクの `add_dependencies` に入れる。完了は人がする。`watch --jsonl` の `complete_task` で起きる」。どれも英語版も。

## 9. #294 との関係と移行の番号

この変更は #294 (approval-edit-batch) に依存しない。重なりは次のとおりで、それぞれの扱いを決める。

| 重なるもの | 扱い |
|---|---|
| `internal/store/schema.go` | 末尾に移行 42 を足すだけ (#294 は 41) |
| `internal/readmodel/desk.go` | 別の型 (こちらは `DeskTaskRow`・`DeskRows`、#294 は `DeskActivity`) |
| 文書 (`agentguide.go`、`docs/agents.md`・`mcp.md`・`cli.md`・`tui.md` と `docs/en/`) | #294 の段 2〜4 も書く。この変更の段 3 は、approval-edit-batch を main に取り込んでから、その上で書く (同じ文書を並行して書き換えない) |
| `internal/tui/deps.go` の `openDependencyTargets` | 今の形で残し、ローカル用の `openDeskDependencyTargets` を別に足す |
| `internal/store/dependencies.go` | 変えない。上げる道の `add_dependency` は `desk_send.go` の中で積む (design-send.md 6.2) |
| `store/desk.go`・`app/desk_activity.go`・承認の画面 | 触らない |

表示のつなぎ (承認のまとめの中のタスクが `me` の前提に見える、承認されたら前提が終わる) は、両方が入ってから別の Issue にする。

## 10. テスト

1. 移行 42: 既存のタスクの担当が `""`、表ができる (`storefile`)。
2. 初期値: MCP・`cli:agent` は `agent`、TUI・CLI は `me`、写すは操作した書き手、メモのタスクは未設定。
3. 担当の値: `me`・`agent`・`none` を受け、ほか (人の名前、1 KiB の文字列、制御文字) を断り何も変えない。戻すときの読めない値は未設定。
4. 4 章: 守るタスクで、AI が担当を変える・完了・消す (タスク・親ごと・`DeskDeleteProject`・`DeskDeleteAnchored`)・前提を外す・上げる (`send_to_asana` と dry_run、`local send <project>`) → 断る。守らないタスク (4.1 の案 B で、人が作って待たれていない `me`) は AI が完了できる。`agent` → `me`・名前の変更・前提を足すは通る。TUI は全部通る。200 件目の次を断る。
5. 前提: 自分自身・輪 (3 段)・31 件目・Asana の gid・`local:`・上げたタスク・形の悪い gid を断る。`update_task` に名前と前提を一緒に渡し、前提が断られたら名前も変わらない。付け外しで待つ側の `changed_at` と `rev` が進む。
6. 終わっているか: 完了・上げた先のキャッシュの完了・キャッシュに無い。`open_dependencies`・`open_dependents`・`waiting_agents` を 1 回の読み出しで (N+1 にならない)。相手の無い辺を数えない。
7. 絞り込み: 5.1 の表の全部の組、`where` 無しで `agent`・`blocking_agent` を渡すと両方を読む、`where: asana` の断り、`agent` だけで Asana が 0 件、ログインなしでローカルの `me`、`blocked` が Asana の行にも効く。
8. 消す・戻す: 辺が `DeskRows.Deps` に入り、書き出しに出て、相手があれば戻り、無ければ数が出る。31 件目と形の悪い gid を捨てる。
9. 上げる: 1 回の中で両側 → `add_dependency` が積まれ、送るときに本物の gid になる (`fakeasana`)。プロジェクトを上げる 1 回でも同じ。片側 → 残る。担当は送らない。dry_run の 3 項目 (プロジェクトも)。承認待ちの回では同じ承認に入る。作成が断られて戻ると依存の行も消える。
10. TUI: 7.1 の札・狭い幅、サイドバーの数、`@` の一覧と混ざった印、詳細の節と `+`・`x`、「Asana で待ち」の行、`f` の組。
11. MCP と CLI の同じ入力で同じ結果 (担当・前提・絞り込み)。

## 11. 決めること (この設計で出たもの)

| | 選択肢 | 推し |
|---|---|---|
| a | 守るタスクの範囲: A 担当 `me` 全部 / B 待たれているか AI が `me` にしたもの | B (4.1) |
| b | AI が `me` にした未完了の上限: 200 件 / 無し | 200 件 |
| c | 行の担当の名前: `local_assignee` / `assignee` | `local_assignee` (5.4) |
| d | `assignee: "me"` を本当に付ける (note と案内で知らせる) / ローカルでは受けない | 付ける |
| e | web: 足さない (タスクの一覧が無い) / 承認の画面に出す | 依頼者の返事: 一覧は足さず、承認の画面に担当と前提を出す (design-tui.md 7.6、段 3) |

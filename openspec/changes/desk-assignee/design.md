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
| `system` (写す・移すの中で asagao が作るもの以外) | `""` |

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

- 今の「`assignee: "me"` は何もせず受ける」は無くなり、`me` を本当に付ける。エージェントが習慣で `me` を渡すと人のタスクになるので、答えの `note` に「担当を自分 (利用者) にしました」と書き、instructions とガイドに「人に頼むときだけ `me`」と書く。
- 人の名前・gid は今までどおり断る (使える値を挙げる)。

### 2.6 項目の表

`desk.TaskFields` に `assignee` を足す (`capability.Of(PlaceDesk)` が読む。足さないと `RefuseUnsupported` が先に断る)。`dependencies` は 3.4 の道で受ける。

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

- `app` では `Tasks.Update` が `desk:` の gid のときに `Desk.SetDependencies(ctx, by, gid, add, remove, addDependents, removeDependents)` に回す (`relations.go` の `SetDependency` は Asana のまま)。CLI の `task depend` も同じ `UpdateTaskInput` を使う (`write.go` の今の道)。
- 1 回の呼び出しは 1 つのトランザクション。1 つでも断れば何も変えない。すでにある辺を足す・無い辺を外すのは何もしない。
- 輪の確かめは `checkNewDependency` と同じ再帰 CTE を `desk_task_deps` に当てる。たどる数を 10,000 で打ち切り、超えたら断る (壊れた表で止まらないように)。
- 活動の記録は今の `update_task` の行 (対象は待つ側)。新しい活動の種類は作らない (`store/desk.go` の `logRow` に触らない。#294 が触る)。

### 3.5 消す・戻す・写す

- タスクを消すと、そのタスクとサブタスクに関わる辺を消し、書き残し (`desk-deleted.jsonl` の行) に `deps` として入れる。戻すとき、相手がまだあって上げていなければ辺を戻す。戻せない辺は戻した結果の `note` に数を出す。
- 書き残しの `deps` は 1 行 60 件まで読む (多ければ捨てて数を出す)。gid の形 (`desk:` と 16 桁) でないものは捨てる。
- 写す・移すで、Asana の依存は写さない (今と同じ。`dropped` に `dependencies`)。

## 4. 人のタスクを守る (書き手の詐称)

書き手は入り口が決める (`tui`・`cli`・`cli:agent`・`mcp:<名前>`)。引数では変えられない。エージェントの書き手 (`desk.IsAI`) には次を断る (`desk.CheckAgentWrite(by, task, change)`、store も同じ関数で確かめ直す):

| 断ること | 理由 |
|---|---|
| 担当が `me` のタスクの担当を変える (`me` → `agent`・未設定) | 人の仕事を AI が取り上げない |
| 担当が `me` のタスクを完了する・消す (サブタスクとして一緒に消す・親を消すことも) | 確認待ちを AI が自分で片付けて、人が見ないまま進むのを防ぐ |
| 未完了の `me` のタスクを前提から外す (`remove_dependencies`・`remove_dependents` のどちら側からも) | 同上 |

- 許すこと: `me` のタスクを作る・前提に足す (人に確認を頼む本来の使い方)、`me` のタスクの名前・説明・期日を変える、コメントを書く、`agent` → `me` にする。
- 断りの文は「担当が自分 (me) のタスクは、人だけが完了・削除・担当の変更・前提の解除をできます」。何も変えない。
- エージェントが人に割り当てた未完了のタスク (`assignee = 'me'` で `assignee_by` が AI) は全部で 200 件まで。超えたら作成・担当の変更を断る (人の一覧を埋め尽くさないように)。
- 限り: CLI はエージェントの印 (`ASAGAO_ACTOR=agent`・`CLAUDECODE`・`GEMINI_CLI`) が無ければ `cli` (人) になる。印を消したエージェントは人として書ける。これは今の書き手の決まりと同じ限りで、この変更では広げない (docs/local.md に書く)。

### 4.1 大きさと文字

- `assignee` は決まった値だけ。断りの文に返す値は `desk.OneLine` をかけて 40 文字まで。
- 前提の gid は `desk:` と 16 桁の 16 進数のときだけ受け、違えば値を返さずに断る。
- 前提の相手の名前 (エージェントが書いた文字列) を画面・CLI のテキスト・断りの文に出すときは `desk.OneLine` と `termsafe` を通し、60 文字で切る (今のローカルの名前と同じ道)。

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
- `agent`・`none` は ローカルだけの値。`where` を渡さず `agent`・`none` だけを渡したら、ローカルだけを読む (`awaiting_reply` と同じく、聞いた人が欲しいものを返す)。`where: "asana"`・`"github"` と一緒なら断る。`where: "all"` では Asana と GitHub の分は当たらない (`unapplied` には出さない。値の意味どおり 0 件)。
- `assignees` (#240) に混ぜられる (`["me", "agent"]` = 自分かエージェント)。`any` は今と同じくほかと混ぜられない。
- これで task-filter「ローカルだけのタスクと GitHub の Item」の「担当者の条件があればローカルを出さない」を変える (spec の MODIFIED)。

### 5.2 前提で絞る

| MCP | CLI | 意味 | 置き場所 |
|---|---|---|---|
| `blocked: true` | `--blocked` | 終わっていない前提がある | Asana (キャッシュの `open_dependencies`) とローカル |
| `blocking: true` | `--blocking` | 未完了のタスクに待たれている | ローカルだけ |
| `blocking_agent: true` | `--blocking-agent` | 担当 `agent` の未完了のタスクに待たれている | ローカルだけ |

- 「自分のタスクのうち AI を待たせているもの」は `{"where": "local", "assignee": "me", "blocking_agent": true}` / `asagao task list --where local --assignee me --blocking-agent`。
- `blocking`・`blocking_agent` は `where` が無ければローカルだけを読み、`where: "asana"`・`"github"` なら断る。`blocking` と `blocking_agent` は一緒に渡せない。
- `view`・`group_by`・`include_subtasks`・`awaiting_reply` とは一緒に渡せない (断る)。並びは今の一覧と同じ。

### 5.3 出す項目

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

### 6.1 担当

上げない。Asana の担当は今と同じ決め方 (行き先がマイタスクなら自分、ほかは空)。ローカルの `me`・`agent` は Asana の担当とは別のもの。送った記録 (`sent_values`) に担当は入れない。

### 6.2 前提

`DeskSendTask` が上げるタスクの組 (本人と、上げるサブタスク) の中で:

- 両側が組の中にある辺: 作成のあと、待つ側の `local:` の gid に `add_dependency` を outbox に積む (`payload.dependency` は前提の `local:` の gid)。
  - 今の `SetDependencyLocal` は `local:` を断る (`tLocalDependency`)。上げる道では断りを通らずに積み、送るときに `RealGID` で前提の本物の gid に引き直す。送る側 (`internal/sync` の依存の op) が payload の `local:` を引き直さないなら段 2 で足す。前提の作成が断られて戻ったら、この行も一緒に捨てる (今の「上げられなかったらローカルに戻す」の道に入れる)。
- 片側だけが組の中にある辺: ローカルに残す。上げたほうは「上げた印」になり、3.3 のとおりキャッシュの完了で終わったかを決める。
- 辺は消さない (戻ったときにそのまま元に戻る)。

### 6.3 dry_run

```json
{"tasks": [{"gid": "desk:a…", "name": "API を直す", "resource_subtype": "default_task"}],
 "assignee": "not_sent",
 "dependencies_sent": [{"task": "desk:a…", "dependency": "desk:b…"}],
 "dependencies_kept": [{"task": "desk:a…", "dependency": "desk:c…", "name": "仕様を確かめる"}]}
```

- `assignee: "not_sent"` は、上げるタスクのどれかに担当があるときだけ出す。
- CLI の `printSendPreview` と TUI の上げる確認にも同じことを 1 行ずつ: 「担当 (自分 / AI) は Asana に上げません」「前提 1 件は Asana の依存にします」「前提 1 件はローカルに残します: 仕様を確かめる」。

## 7. TUI

### 7.1 一覧

```
 ⌂ 作業メモ — Asana には送りません (5)
 ☐ 仕様を確かめる                    @自分 ⧗AI 2   AI·3分
 ☐ 本番の設定を見せる                @自分 ⧗AI 1   AI·5分
 ☐ API を直す                         @AI 待ち 2   AI·1分
 ☐ テストを足す                       @AI 待ち 1   AI·1分
 ☐ 自分のメモ                         @自分
```

- `@自分`・`@AI` は担当 (未設定は出さない)。`待ち N` は今の Asana の `待ち N` と同じ文言と場所 (`TaskBadgeParts` が `OpenDependencies` を読むので、ローカルの行にも値を入れれば出る)。
- `⧗AI N` (`local` の色) は、担当が `me` で `waiting_agents > 0` のとき。担当が `me` でないときは出さない (人がやることだけを目立たせる)。
- 狭いとき (内側 40 桁未満) は `⧗AI N` → `待ち N` → `@…` の順で残し、`AI·3分` を先に削る。
- 担当が `me` で `assignee_by` が AI のタスクは `@自分` を `@自分←AI` にする (AI が頼んだ)。
- ボードのカードは名前の下の行に同じ札。

### 7.2 サイドバー

```
 ⌂ ローカル
   ⌂ ローカルの動き 3
   ⌂ 返事待ち 1
   ⌂ AI が待っている 2
   ⌂ 作業メモ
```

- 「⌂ AI が待っている N」は「返事待ち」の下にいつも出す (N は 0 のとき出さない)。選ぶと、担当 `me` で `waiting_agents > 0` の未完了のタスクを、待っている AI のタスクの数の多い順に並べ、各行の下に待っている AI のタスクの名前を 2 件まで薄い字で出す。
- 案 2 (「自分のやること」の別画面) は作らない。サイドバーの行は「返事待ち」(#282) と同じ作りの絞った一覧で、画面を増やさずに一目で見られる。Issue のおすすめ (一覧の印と絞り込み) に、この 1 行を足す。

### 7.3 担当を変える (`@`)

ローカルのタスクで `@` (今は「ローカルのタスクには使えません」で断る) を押すと:

```
 担当 (ローカル。Asana には送りません)
 > 自分
   AI (エージェント)
   未設定
```

- 印を付けたタスクがローカルだけならこの一覧で全部に当てる。Asana と混ざったら、今と同じく Asana の人の一覧を出して Asana にだけ当て、「ローカルの 2 件は飛ばしました (ローカルだけに印を付けて @ で変えられます)」と出す。

### 7.4 詳細

```
 ⌂ ローカルだけ — Asana には送りません
 担当   自分 (AI claude-code が 12/18 10:02 に依頼)
 前提   待ち 1 / 2
   ☐ 仕様を確かめる  @自分
   ☑ ログを集める    @AI
 待っているタスク 2
   ☐ API を直す      @AI
   ☐ テストを足す    @AI
```

- 前提・待っているタスクの節は Asana の依存の節 (`dependencyLine`) と同じ形。`enter` で開く、`+` で足す (候補はローカルの上げていないタスクだけ。`openDependencyTargets` に置き場所の口を足す)、`x` で外す。
- 4 章の断りは TUI では起きない (TUI は人)。

### 7.5 絞り込み (`f`)

ローカルのプロジェクトと、ローカルの行が混ざる一覧 (Asana のプロジェクト・検索) の `f` に組を足す:

```
 担当 (ローカル)      すべて / 自分 / AI / 未設定
 前提                 すべて / 前提待ち / AI が待っている
```

マイタスク・受信トレイなど、ローカルの行が出ない画面では選べない (理由を添える。今の「表示するタスク」と同じ)。見出しに `[@AI]`・`[AI が待っている]`。

### 7.6 web

`asagao web` は承認の画面だけで、タスクの一覧を持たない。この変更では足さない。承認の画面にローカルの担当・前提を出すのは #294 とつなぐ別の Issue で決める (9 章)。

## 8. 文書と案内

- `docs/local.md`: 「持てる項目」に担当と前提、「画面での見分け方」の表に `@自分`・`@AI`・`⧗AI N`・「⌂ AI が待っている」、新しい節「担当と前提」(人に確認を頼む流れ、4 章の守りと限り)、上げるときの扱い。英語版も。
- `docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と英語版: 5 章の引数・フラグ・キー。
- `asagao agent-guide`・MCP の instructions・docs/agents.md: 「人の確認・判断が要るときは、`assignee: "me"` のローカルのタスクを作り、自分のタスクの `add_dependencies` に入れる。完了は人がする。`watch --jsonl` の `complete_task` で起きる」。

## 9. #294 との関係と移行の番号

- この変更は #294 に依存しない。触るファイルが重なるのは `internal/store/schema.go` (末尾に足すだけ) と `internal/readmodel/desk.go` (別の型: こちらは `DeskTaskRow`、#294 は `DeskActivity`)。`store/desk.go`・`app/desk_activity.go`・承認の画面には触らない。
- 表示のつなぎ (承認のまとめの中のタスクが `me` の前提に見える、承認されたら前提が終わる) は、両方が入ってから別の Issue にする。

## 10. テスト

1. 移行 42: 既存のタスクの担当が `""`、表ができる (`storefile`)。
2. 初期値: MCP・`cli:agent` は `agent`、TUI・CLI は `me`、写すは操作した書き手。
3. 担当の値: `me`・`agent`・`none` を受け、ほか (人の名前、1 KiB の文字列、制御文字) を断り何も変えない。
4. 4 章: AI が `me` のタスクの担当を変える・完了・消す・親ごと消す・前提を外す → 断る。`agent` → `me`・名前の変更・前提を足すは通る。TUI は全部通る。200 件目の次を断る。
5. 前提: 自分自身・輪 (3 段)・31 件目・Asana の gid・`local:`・上げたタスク・形の悪い gid を断る。1 つ断れば同じ呼び出しのほかも入らない。
6. 終わっているか: 完了・上げた先のキャッシュの完了・キャッシュに無い。`open_dependencies`・`open_dependents`・`waiting_agents` を 1 回の読み出しで (N+1 にならない)。
7. 絞り込み: 5.1 の表の全部の組と `where` の断り、`blocked` が Asana の行にも効く、`blocking_agent`。
8. 消す・戻す: 辺が書き残しに入り、相手があれば戻り、無ければ数が出る。書き残しの 61 件目と形の悪い gid を捨てる。
9. 上げる: 両側が組の中 → `add_dependency` が積まれ、送るときに本物の gid になる (`fakeasana`)。片側 → 残る。担当は送らない。dry_run の 3 項目。作成が断られて戻ると依存の行も消える。
10. TUI: 7.1 の札・狭い幅、サイドバーの数、`@` の一覧と混ざった印、詳細の節と `+`・`x`、`f` の組。
11. MCP と CLI の同じ入力で同じ結果 (担当・前提・絞り込み)。

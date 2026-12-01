# 設計: 手元だけのプロジェクトとタスク (Issue #99)

## 言葉

| 言葉 | 意味 |
|---|---|
| 手元 (desk) | この PC の store.db にだけあり、Asana には送らないデータ。画面では「手元」、MCP・CLI の引数と出力では `local_only`、コードと表の名前では `desk` と呼ぶ |
| キャッシュ | Asana のデータを写したもの (今の `tasks`・`projects` など)。outbox で送る |
| 上げる | 手元のタスクやプロジェクトを Asana に作り、手元から外す |
| 写す / 移す | Asana のタスクを手元に作る。「移す」は写したあと Asana のタスクを消す |

コードの名前を `local` にしないのは、すでに 2 つの意味で使われているため。`local:` の gid は「オフラインで作り、まだ送っていない Asana のもの」を指し、store の `*Local` メソッドは「キャッシュに反映して outbox に積む」書き込みで、入り口から呼ぶのを archtest が禁じている。app の `*Here` も「その場で送る」の意味で使われている。手元を同じ言葉にすると、push・`FetchDetails`・`--dry-run`・archtest の判定とぶつかる。

## 1. データの置き場所と ID

### 別の表に置く (キャッシュの表に混ぜない)

手元のデータは、同じ store.db の新しい表に置く。

| 表 | 主な列 |
|---|---|
| `desk_projects` | gid (PK), name, notes_md, color, archived, position, created_at, created_by, changed_at, changed_by, sent_to, sending_since |
| `desk_sections` | gid (PK), project_gid (FK → desk_projects, CASCADE), name, position |
| `desk_tasks` | gid (PK), project_gid (FK → desk_projects, CASCADE), section_gid, parent_gid, name, notes_md, completed, completed_at, due_on, start_on, position, created_at, created_by, changed_at, changed_by, sent_to, sent_at |
| `desk_comments` | gid (PK), task_gid, text_md, created_at, created_by, changed_at |
| `desk_activity` | id (INTEGER PK), at, by, action, target_gid, name (新しい 500 件だけ残す) |
| `desk_meta` | key (PK), value (`rev`: 手元を変えるたびに 1 増やす) |

- `parent_gid` と `desk_comments.task_gid` には `tasks` への外部キーを付けない。2 段目で Asana のタスクを親にできるようにするため (「今後」)。1 段目では、どちらも `desk:` の gid だけを入れる (store が検査する)。
- 説明とコメントは Markdown のまま持つ。Asana の `html_text` にするのは上げるときだけで、変換は app が `richtext` で行う (入り口では変換しない決まりのまま)。
- `created_by` / `changed_by` は書いた入り口: `tui`・`cli`・`mcp:<クライアント名>` (MCP の initialize の clientInfo.name。取れなければ `mcp`)。エージェントの動きを TUI で見せるのに使う。
- 手元のデータはワークスペースにもアカウントにも結び付けない (`workspace_gid` の列を持たない)。上げるときに、そのとき開いているアカウントの行き先を選ぶ。

**キャッシュの表に `desk:` の行を混ぜない理由**: 今のキャッシュには行を消す経路が多い。全件同期の `PruneTasks`・`PruneProjects`・`PruneWorkspaces`、Events の `DeleteGoneTasks`、`ReplaceSections`、`upsertTask` の所属の入れ直し、push の作り物の 404 からの `dropGone`、初期化の `ResetUpTo` (28 の表を全部消す)。混ぜると、これらすべてと、これから足す消す処理すべてに除外の条件を入れ続けなければならない。別の表なら、消す処理に手元の表の名前が出てこないことを検査するだけで守れる (5 章)。

**別のファイル (desk.db) にしない理由**: 上げるときに「手元の行に印を付ける」と「outbox に積む」を 1 つのトランザクションでしたい。WAL の SQLite で ATTACH した 2 つのファイルにまたがるトランザクションは、ファイルごとにしか原子的にならない。

### ID の形

- `desk:` と 16 桁の 16 進数 (crypto/rand の 8 バイト)。プロジェクト・セクション・タスク・コメントで共通。Asana の gid (数字だけ) とも `local:` とも重ならない。
- 判定は `internal/domain/gid` に `DeskPrefix`・`IsDesk` を足して行う。`IsLocal` は `desk:` に対して false のまま。
- 上げたあと、元の `desk:` の gid は「上げた印」(tombstone) として残す (`desk_tasks.sent_to` に行き先の gid)。エージェントが覚えている古い gid で読むと、Asana のタスクに案内する (3 章)。

### 読み取りの合わせ方

- store に手元を読む関数を足し、`readmodel.TaskSummary`・`TaskDetail`・`ProjectView` を同じ形で返す。`local_only: true` (`LocalOnly`) を足す。
- `app.Query` が gid の接頭辞と絞り込みで、キャッシュと手元のどちらを読むか、両方を合わせるかを決める。入り口は今と同じ `Query` の関数を呼ぶだけ。
- 担当者・タグ・カスタムフィールドで絞ると、手元のタスクは出ない (それらを持たないため)。

## 2. 書き込みの経路

- app に `Desk` のユースケースを足す (`CreateTask`・`UpdateTask`・`DeleteTask`・`MoveTask`・`SetParent`・`AddComment`・`UpdateComment`・`DeleteComment`・`CreateProject`・`UpdateProject`・`DeleteProject`・`CreateSection` など)。
- 既存の `Tasks.Create`・`Tasks.Update`・`TaskOps.Delete`・`Comments.Add` などは、gid か作り先が `desk:` なら `Desk` に回す。入り口は分岐を書かない。
- store の手元の書き込みは、名前を `*Local` で終えない (archtest の規則に掛からないよう、`DeskCreateTask` のように前に付ける)。入り口から store を直接呼べないのは今と同じ。
- 書くたびに、同じトランザクションで `changed_at`・`changed_by`・`desk_activity`・`desk_meta.rev` を更新する。
- オフラインでも、ログインしていなくても、手元は読み書きできる。

### outbox に積まない保証 (二重)

1. app が `desk:` の gid を、キャッシュの書き込み (`*Local`) に渡さない。Asana のタスクを手元のプロジェクトに入れる (`move_task`・`add_projects`)、手元のタスクを Asana のタスクの親や依存にする、などは app がエラーにする。
2. store の `saveOp` / `savePayload` (outbox に積む共通の入口) が、`task_gid`・payload・base のどこかに `desk:` を含む操作を `ErrDeskInOutbox` で断る。push も、送る前に同じ検査をして、含んでいたら送らずに失敗にする (コードの誤りの最後の守り)。

## 3. MCP (エージェントから見た形)

### 方針

- **新しいツールはなるべく作らない。** エージェントが覚える言葉を増やさないため、作る・変える・消す・一覧する・コメントは既存のツールがそのまま `desk:` の gid を扱う。gid を見れば手元かどうかが決まるので、引数で毎回「手元か」を言わなくてよい。
- **新しく作るのは、意味が大きく違う 3 つだけ**: `send_to_asana` (ほかの人に見えるようになる)、`copy_to_local` (Asana から持ってくる。消すこともある)、`delete_project` (手元のプロジェクトだけ)。`send_to_asana` を `move_task` に混ぜないのは、「人に見せる」操作をはっきりした名前にして、instructions で「頼まれたときだけ」と言えるようにするため。
- **手元だと言わない限り、今までどおり Asana に作る。** 既定を変えると、今の使い方 (Asana に作る) が黙って手元に入ってしまう。

### 既存のツールの変更

| ツール | 変更 |
|---|---|
| `create_task` | `local_only` (bool) を足す。作り先の決め方は下の表 |
| `update_task` | `desk:` の gid なら `name`・`notes`・`completed`・`due_on`・`start_on` を変える。ほかの引数を渡すとエラー |
| `delete_task` | `desk:` の gid ならサブタスクとコメントごとすぐ消す (outbox に積まない)。`dry_run` も使える |
| `move_task` | `desk:` のタスクを、手元のプロジェクト・セクションの間で動かす。`insert_before`/`insert_after` も使える。Asana のプロジェクトへは動かさない (エラーで `send_to_asana` を案内) |
| `set_parent` | 手元のタスクどうしだけ |
| `add_comment`・`update_comment`・`delete_comment` | `desk:` のタスク・コメントに使える |
| `get_task` | `desk:` なら手元の詳細 (`local_only: true`、`created_by`・`changed_by`・`changed_at`)。上げた後の gid なら、上げた先の Asana のタスクを返し、`note` に「`desk:…` は `<gid>` として Asana に上げました」 |
| `list_tasks` | `where` (`"local"`・`"asana"`。省くと両方) を足す。各タスクに `local_only` (手元のときだけ `true`) |
| `search_tasks` | 手元も探す (`remote` は Asana だけに効く) |
| `list_projects` | 手元のプロジェクトも返す (`local_only: true`、`open_tasks`)。並びは手元が先 |
| `create_project` | `local_only` を足す。手元ならオフラインでも作れる |
| `update_project` | 手元なら `name` (手元だけ)・`notes`・`color`・`archived` を変える |
| `sync_status` | `local_only` (`{projects, tasks, open_tasks, sending}`) を足す。`sending` は上げている途中のタスク |

`create_task` の作り先:

| 渡したもの | 作り先 |
|---|---|
| `parent` が `desk:` | 手元 (親と同じプロジェクト) |
| `project` が手元のプロジェクト (gid か名前) | 手元 |
| `local_only: true` だけ | 手元のプロジェクト「作業メモ」(無ければ作る)。セクションは先頭 |
| `local_only: true` と、Asana のプロジェクトか親 | エラー |
| どれでもない | 今までどおり Asana (outbox) |

- `project` の名前が手元と Asana の両方に当たるときは、今の `ErrAmbiguous` と同じく候補を挙げてエラーにする。候補には `(local only)` を付ける。間違えて Asana に作らないため。
- 手元のタスクに使えない引数 (`assignee`・`tags`) を渡すとエラーにする。`assignee: "me"` だけは何もせずに受け付ける (エージェントの癖で付けても止めない)。

### 書き込みの返り値

既存の `WriteOutput` に `local_only` (bool、手元のときだけ付く) を足す。手元の書き込みは次の形にする。

```json
{"task_gid": "desk:8f3a1c0e5b7d2a94", "sent": false, "local_only": true,
 "note": "kept on this computer only; never sent to Asana"}
```

`sent: false` は「Asana に送っていない」の意味のまま変えない (送らなかったのは事実なので)。エージェントは `local_only: true` を見て、送り直しを試みない。docs と instructions にもそう書く。

### 新しいツール

**`send_to_asana`** (書き込み。ReadOnly では出さない)

| 引数 | 型 | 意味 |
|---|---|---|
| `gid` * | string | 手元のタスクかプロジェクト (`desk:`) |
| `project` | string | 行き先の Asana のプロジェクト (gid か名前) |
| `section` | string | 行き先のセクション (`project` と一緒に) |
| `parent` | string | 行き先の親タスク (Asana のタスク) |
| `my_tasks` | bool | プロジェクトに入れず、自分のマイタスクに |
| `team` | string | 手元のプロジェクトを上げるときのチーム |
| `include_subtasks` | bool | 既定 true |
| `include_comments` | bool | 既定 true |
| `dry_run` | bool | 何を作るかだけ返す |

- タスクを上げるときは `project`・`parent`・`my_tasks` のどれか 1 つを必ず指定する。勝手な行き先 (`.asana.json` など) は使わない。人に見える場所を、エージェントが明示して選ぶため。
- 返り値: `{"task_gid": "<上げた先の gid>", "sent": true, "note": "...", "moved": [{"from": "desk:…", "to": "123…"}], "pending": 0}`。オフラインのときは `task_gid` が `local:…`、`sent: false` で、次の同期で送る (今の作成と同じ)。`moved` で、手元の gid が何に変わったかをまとめて返す (サブタスクも)。
- 手元のプロジェクトを上げるのはオンラインのときだけ (Asana のプロジェクトの作成がオンラインだけのため)。返り値は `{"project_gid": "...", "moved": [...]}`。

**`copy_to_local`** (書き込み)

| 引数 | 型 | 意味 |
|---|---|---|
| `gid` * | string | Asana のタスク |
| `project` | string | 写し先の手元のプロジェクト。省くと「作業メモ」 |
| `section` | string | 写し先のセクション |
| `remove_from_asana` | bool | 既定 false。true なら写したあと Asana のタスクの削除を outbox に積む (=移す) |
| `include_subtasks` / `include_comments` | bool | 既定 true (キャッシュにあるものだけ) |

- 返り値: `{"task_gid": "desk:…", "local_only": true, "sent": <削除を送れたか。消さないときは false>, "note": "..."}`。
- `remove_from_asana` には、ツールの説明で「利用者に頼まれたときだけ」と書き、破壊的な操作の印を付ける (`delete_task` と同じ扱い)。

**`delete_project`** (書き込み、破壊的な操作の印)

- 引数: `project` * (手元のプロジェクトの gid か名前)。Asana のプロジェクトを渡すとエラー: `project "X" is an Asana project; asagao deletes only local-only projects`。
- 中のタスクとコメントごと消す。消したものは JSON に残す (5 章)。

### エラー文 (案)

- `task desk:8f3a…: assignee, tags cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on); send_to_asana it first`
- `local_only cannot be combined with Asana project "新居"; omit project to use the local project "作業メモ", or pass a local-only project (list_projects shows local_only: true)`
- `task desk:8f3a… was sent to Asana as 1209…; it is no longer local-only. Use 1209… to change it in Asana` (上げた後の gid への書き込み。黙って Asana に書かない: 手元のメモのつもりのコメントが Asana に出るのを防ぐ)
- `task desk:8f3a… is being sent to Asana (local:5c…); wait for sync, or use local:5c…`
- `move_task cannot move a local-only task into Asana project "新居"; use send_to_asana`
- `send_to_asana needs project, parent or my_tasks (get_context shows the repository's project)`
- `sending a local-only project needs Asana: <理由>` (オフライン・未ログイン)

### instructions に足す文 (案)

```
- Local-only tasks stay on this computer and are never sent to Asana (gid "desk:…",
  local_only: true). Use them for your own working notes: step lists, TODOs while you work,
  drafts the user has not approved. create_task with local_only=true puts the task in the
  local project "作業メモ" (or pass a local-only project). update_task, delete_task,
  move_task, add_comment, get_task and list_tasks (where="local") work on them as usual.
- Put a task in Asana only when other people should see it, or the user asks. send_to_asana
  moves a local-only task (with subtasks and comments) to an Asana project; do not send
  your drafts on your own. copy_to_local copies an Asana task into a local project.
- Writes to a local-only task return local_only: true and sent: false; that is final, do not
  retry or sync for it.
```

### 手元か Asana かの目安 (instructions と docs/agents.md に書く)

| 手元に置く | Asana に置く |
|---|---|
| 今の作業の手順・チェックリスト・調べたことのメモ | 利用者が「Asana に」「チケットに」と頼んだもの |
| 利用者に見せる前の下書き (確認してから上げる) | ほかの人が見る・担当する・期日を追うもの |
| この PC だけで意味を持つこと (ファイルの場所、試したコマンド) | 作業が終わったあとも残す記録 (完了の報告はコメントで) |
| 作っては消す、細かいもの | 既に Asana にあるタスクへの変更 |

迷ったら手元に置き、上げるかを利用者に聞く (上げるのは後からできるが、Asana の通知は取り消せない)。

### 呼び出しの例 (エージェントの 1 回の作業)

1. `create_task {"name": "#123 を直す手順", "local_only": true}` → `desk:a1…` (「作業メモ」が無ければ同時に作る。1 回)
2. `create_task {"name": "再現テストを書く", "parent": "desk:a1…"}` ×3 (`parent` が手元なので `local_only` は要らない)
3. `update_task {"gid": "desk:b2…", "completed": true}` (進むたびに)
4. 終わったら `delete_task {"gid": "desk:a1…"}` (サブタスクごと 1 回で消える)、または利用者に頼まれて `send_to_asana {"gid": "desk:a1…", "project": "新居"}`

## 4. TUI (利用者から見た形)

### サイドバー

```
 asagao  ⌂ 作業メモ  [手元だけ]                  ⌂ AI 2分前  ↑ 未送信 1 (!)  ● 同期済み 15:04
╭──────────────────────────╮╭───────────────────────────────────────────────────────────╮
│プロジェクト              ││⌂ 作業メモ — Asana には送りません (4)                       │
│★ My Tasks                ││▾ 未分類                                                    │
│✉ 受信トレイ (3)          ││☐ #123 を直す手順 ▾3                        AI 2分前   今日 │
│⌂ 手元          (青の見出し)││  └ ☑ 再現テストを書く                      AI 5分前        │
│⌂ 最近の手元  ●            ││  └ ☐ 直す                                  AI 2分前        │
│⌂ 作業メモ  4  ←選択      ││  └ ☐ PR を出す                                             │
│⌂ ブログ下書き  2          ││☐ 来週の発表の下書き                        あなた 昨日     │
│★ お気に入り              ││⇡ API の移行案 → API 移行 (上げています)                     │
│  Webサイト改修           ││                                                            │
│開発チーム                ││                                                            │
│  API 移行                ││                                                            │
╰──────────────────────────╯╰───────────────────────────────────────────────────────────╯
 j/k 移動  a 追加  x 完了  e 編集  u Asana に上げる  space メニュー  ? ヘルプ
```

- **置き場所**: マイタスク・受信トレイの下、Asana のプロジェクトの上に「⌂ 手元」の節を置く。エージェントの作業を見に行く場所なので上に置く。手元のプロジェクトが無くても「⌂ 最近の手元」の 1 行は出す (ここからプロジェクトを作れる)。ログインしていなくても出る。
- **印と色**: 手元のものは `⌂` (家。今は使われていない印) と、新しい色 `local` (青: 明るい背景 #1565c0 / 暗い背景 #64b5f6。今のテーマに青はなく、ピンク・赤・橙・緑と区別できる) で出す。サイドバーの手元の行、手元のプロジェクトのペインの題名、検索や「最近の手元」のような混ざる一覧の行頭に付ける。手元のプロジェクトの一覧の中の行には毎行は付けない (全部手元なので、題名の「Asana には送りません」で足りる)。
- **未送信の `↑` と区別する**: `↑` は「いずれ送る」、`⌂` は「送らない」。手元のものに `↑` は付かない。上げている途中のものは手元のプロジェクトに `⇡ 名前 → 行き先 (上げています)` と薄い字で残し、送れたら消える。
- **だれが変えたか**: 一覧の右に、最後に変えた人と時刻 (`AI 2分前` / `あなた 昨日`) を薄い字で出す。`mcp:*` は「AI」、`cli` は「CLI」、`tui` は「あなた」。10 分以内の AI の変更は `local` の色で目立たせる。

### 最近の手元

```
╭───────────────────────────────────────────────────────────╮
│⌂ 最近の手元 (24 時間)                                     │
│15:02 AI   完了  再現テストを書く            ⌂ 作業メモ    │
│15:01 AI   追加  PR を出す                    ⌂ 作業メモ    │
│14:58 AI   追加  #123 を直す手順              ⌂ 作業メモ    │
│14:40 AI   削除  調査メモ (消したもの)        ⌂ 作業メモ    │
│14:10 あなた 上げる API の移行案 → API 移行                 │
╰───────────────────────────────────────────────────────────╯
```

- `desk_activity` を新しい順に出す。enter でそのタスクへ (消したものは開けない)。
- エージェントが作っては消すメモも、ここで流れを追える。

### ヘッダーとフッター

- ヘッダーの右に `⌂ AI 2分前` (最後の AI の手元の変更)。10 分以内なら `local` の色、それより前は薄い字、24 時間なければ出さない。
- ほかのプロセス (MCP・CLI) が手元を変えたら、TUI は 2 秒ごとに `desk_meta.rev` を読んで気づき、開いている手元の一覧と「最近の手元」を読み直し、フッターに一時メッセージ「AI が手元のタスクを 3 件変えました」を出す。1 行を読むだけなので軽い。キャッシュ (Asana) の再読み込みの仕方は変えない。

### 操作とキー

| 操作 | キー | 確認 |
|---|---|---|
| 手元のプロジェクトを作る | space `N` (今の「新しいプロジェクト」) で「Asana に作る / 手元に作る」を選ぶ。オフラインなら手元だけ | なし |
| 手元のタスクを作る | `a` / `S` (手元のプロジェクトを開いているとき、そのまま手元に作る) | なし |
| 手元のタスクを Asana に上げる | `u` (space メニューは `^`) | 行き先を選ぶ picker → 確認の picker |
| Asana のタスクを手元に写す・移す | 同じ `u` / `^` | 確認の picker |
| 手元のプロジェクトを上げる | サイドバーで `u` | チームを選ぶ → 確認 |
| 手元のタスク・プロジェクトを消す | space `Z` (今の削除) / サイドバーで space `Z` | 確認の picker |

- `u` は今どの画面でも空いている (担当者は space `u` と `@`)。space メニューの英字は埋まっているので記号の `^` (上向き) にする。`config.toml` の `[keys]` で割り当て直せるのは今と同じ。
- 上げる確認 (行き先を選んだ後):

```
「#123 を直す手順」を Asana の「API 移行 / 未着手」に上げますか？
サブタスク 3 件・コメント 2 件も上げます。上げると Asana のメンバーに見え、手元からは外れます。
  > やめる
    上げる
```

- 写す・移すの確認:

```
「請求書を送る」を手元の「作業メモ」に写しますか？
  > やめる
    手元に写す (Asana にも残す)
    手元に移す (Asana からは削除。送るまでは ! で取り消せます)
```

- 手元を消す確認: 「「作業メモ」とタスク 12 件を消しますか？ 手元だけのデータなので Asana には残っていません (消したものは backups/desk-deleted.jsonl に残します)」。既定は「やめる」。
- 詳細ペインの先頭に `⌂ 手元だけ — Asana には送りません` と、作った人・最後に変えた人を出す。手元のタスクで、手元では使えない操作 (担当者・タグなど) を選ぶと「手元のタスクには使えません。u で Asana に上げてから設定してください」と出す。
- 初期化 (I) の確認に「手元だけのタスク N 件は消えません」を足す。

## 5. データの安全性

### 消えないこと (と消える場合)

| 出来事 | 手元のデータ |
|---|---|
| 差分・全件の同期、Events、404/403、プロジェクトやワークスペースの片付け | 触らない (消す処理は手元の表を知らない) |
| アカウントの切り替え (`ErrAccountChanged`)・ログアウト | 触らない。手元はアカウントに結び付かない |
| 「ローカルデータを初期化」(I・`ResetUpTo`) | 触らない。`ResetUpTo` が消す表の一覧に手元の表を入れない |
| 手元のタスク・プロジェクトの削除 | 消える。消す前に `<データ>/asagao/backups/desk-deleted.jsonl` (0600、追記) に中身を書き、書けなければ消さない |
| 上げたあと、Asana で作れたと確かめた | 中身を消し、gid・名前・行き先だけを印として残す |
| store.db ごと消す | 消える。docs に「store.db には手元のデータもある。消す前に `asagao local export`」と書く |

- 検査のテスト: 全件の同期・Events の 404・`ResetUpTo`・`ReplaceSections`・アカウントの切り替えの後に、手元の行が残ること。
- 守りのテスト (archtest に足す): `internal/store` で `desk_` の表に DELETE・UPDATE を書くのは `desk*.go` と、付け替えの 1 か所 (`replaceLocalTaskGID`) だけ。`internal/sync` は手元の store の関数を呼ばない。

### 上げる流れと、途中で止まったとき

1. **積む** (1 つのトランザクション): 手元のタスクと、その下のサブタスクごとに、キャッシュに `local:` のタスクを作って `create_task` を outbox に積む (今の `CreateTaskLocal` の中身を、トランザクションを受け取る形で使う)。サブタスクの `parent` は親の `local:` の gid。完了しているものは `completed` を付けて作る。コメントは `add_comment` で積む。説明とコメントは app が Markdown から Asana の HTML に変える。手元の行には `sent_to = local:…` と `sent_at` を書く。どこかで失敗したら全部やめる (何も積まず、手元も変えない)。
2. **送る**: オンラインなら、そのまま今の push で送る (`PushNow`)。オフラインなら次の同期で送る。
3. **付け替え**: 作成が送れると、今の `replaceLocalTaskGID` が `local:` を本物の gid に書き換える。同じトランザクションで `desk_tasks.sent_to` も本物の gid に書き換え、そのタスクの手元の中身 (説明・コメント) を消して印だけにする。
4. **片付け** (`SettleDeskSends`): push の後・起動のとき・手元を読むときに、`sent_to` が `local:` のままの手元のタスクを調べる。
   - キャッシュにその `local:` のタスクがあり、outbox に作成がある → 送っている途中。何もしない。
   - `sync_state` に本物の gid の対応がある (古い版の asagao が送った、など) → 3 と同じに付け替える。
   - どちらも無い (作成を「!」で取り消した、Asana が断って捨てた) → 手元に戻す (`sent_to` を空に)。`desk_activity` に「上げられなかったので手元に戻しました」を書き、TUI はフッターに、MCP は `sync_status` の `local_only.returned` に出す。利用者には聞かない。
   - サブタスクだけが戻ったときは、親がもう Asana にあるので、手元のプロジェクトの先頭に親なしで戻し、名前の後ろに「(親は Asana: <名前>)」を活動の記録に書く。
5. **送ったか分からない作成** (5xx・接続切れ): 今の outbox の照合 (「照合は Asana を見て自動で決める」) がそのまま効く。手元は `local:` を指したまま 4 の「途中」に留まるので、照合の結果に従って 3 か 4 に進む。新しい判断は足さない。
6. **ローカル gid と本物の gid の対応を残す期間**: 今の「送った記録は使われている間残す」に、「`desk_tasks.sent_to` がその `local:` を指している間」を足す (4 の 2 つ目の場合に使うため)。

### 手元のプロジェクトを上げる流れ

1. `desk_projects.sending_since` に今の時刻を書く。
2. Asana にプロジェクトを作る (今の `CreateProject`。オンラインだけ)。5xx・接続切れのときは、今のテンプレートの照合と同じく、同じ名前で `sending_since` より後に作られたプロジェクトを探し、あれば使う。無ければ作り直さず、手元のままにして「次の同期のあとにもう一度試してください」と返す (`sending_since` は残すので、次に上げるときも先に探す)。
3. 作れたら `desk_projects.sent_to` に gid を書き、セクションを名前で作り (オンラインの今の経路)、タスクを上の流れで 1 つずつ積む。
4. タスクが全部 Asana に付け替わったら、手元のプロジェクトを印だけにしてサイドバーから外す。途中で手元に戻ったタスクがあれば、プロジェクトは手元に残す。

### 写す・移す

- 1 つのトランザクションで、キャッシュにある Asana のタスク (説明は `html_notes` を Markdown に、サブタスク、コメント) を手元に作る。コメントは書いた人の名前と時刻を本文の先頭に入れる。
- 移すときは、同じトランザクションで今の `DeleteTaskLocal` の経路で削除を outbox に積む。削除を「!」で取り消しても、手元の写しは残る (両方にある状態。何も失わない)。
- 手元のデータは消さない向きなので、写し・移しで手元が壊れる経路は無い。

### マイグレーション

- 要る。`internal/store/schema.go` の `migrations` の末尾 (今は 26 個) の次、27 番に手元の 6 つの表を作る文を足す。既存の表は変えない (列も足さない)。並行するブランチとの番号の順はリーダーが決める。
- 移行の前の版の asagao が 27 番の当たった store.db を開いても、手元の表を知らないだけで、キャッシュは今までどおり動く (手元の表を消すコードは古い版にも無い)。古い版が上げている途中の作成を送った場合は、片付け (4 の 2 つ目) が直す。

### 書き出し

- `asagao local export [--output <file>]`: 手元のプロジェクト・セクション・タスク・コメントを JSON で書き出す (既定は標準出力。ファイルは 0600)。
- 読み込み (`local import`) は今回は作らない。JSON の形は docs に書き、後で作れるようにする。

## 6. CLI

| コマンド | 内容 |
|---|---|
| `task create <名前> --local-only [--project <手元>] [--section] [--parent desk:…] [--due] [--notes]` | 手元に作る。作り先の決め方は MCP と同じ。`.asana.json` の project は手元には使わない |
| `task list --where local\|asana` | 手元・Asana で絞る。省くと両方。テキストでは手元の行頭に `⌂`、`--json` は `local_only` |
| `task show`・`complete`・`reopen`・`move`・`parent`・`rm`・`comment add/edit/delete` | `desk:` の gid をそのまま受け付ける。`rm` の `--yes` も今と同じ |
| `task send <desk:…> (--project <p> [--section <s>] \| --parent <gid> \| --my-tasks) [--no-subtasks] [--no-comments]` | 上げる。`--dry-run` で作るものを出す |
| `task copy-local <gid> [--project <手元>] [--remove-from-asana --yes]` | 写す / 移す |
| `project create <名前> --local-only` | 手元のプロジェクト (オフラインでも可) |
| `project list` | 手元も出す (`⌂`、`--json` は `local_only`) |
| `project send <手元> [--team]` / `project rm <手元> --yes` | 上げる / 消す (手元だけ) |
| `local export [--output <file>]` | 書き出し |

- 書き込みの `--json` には `local_only` を足す。テキストは「(手元だけ。Asana には送りません)」を付ける。
- `--dry-run` は今と同じく写しの上で動かし、手元の変更は `planned` に `{"kind": "desk_create_task", "local_only": true, ...}` のように出す (outbox の差では見えないため、手元の活動の差を使う)。
- `agent-guide` と docs/agents.md に 3 章の目安と、`--local-only` の使い方を足す。

## 7. 今後 (2 段目: Asana のタスクの下に手元のメモ)

1 段目の形は 2 段目を邪魔しない。

- `desk_tasks.parent_gid` と `desk_comments.task_gid` には外部キーを付けていないので、Asana のタスクの gid を入れられる。2 段目は「親が Asana」の手元のサブタスクと、Asana のタスクに付く手元のメモ (コメント) を、同じ表に置く。
- 2 段目で考えること: 親の Asana のタスクが取り込みで消えたとき (手元は消さず「親が消えた」に出す)、親が `local:` から本物に付け替わったとき (`replaceLocalTaskGID` で手元の `parent_gid` も書き換える)、詳細ペインで Asana のサブタスクと手元のサブタスクを並べる見せ方。
- 1 段目の手元のプロジェクト・印・色・MCP の `local_only` と `desk:` の gid はそのまま使える。

## 8. 決めること (推奨付き)

1. **手元を別の表に置くか、キャッシュの表に印を付けて混ぜるか** — 推奨: 別の表 (1 章)。混ぜると読み取りのコードは減るが、今ある 8 つ以上の消す経路と、これから足す経路のすべてに除外を入れ続ける必要がある。
2. **gid の接頭辞** — 推奨: `desk:`。`local:` は「未送信」の意味で使われている。ほかの案は `mine:`・`pc:`。
3. **手元のタスクをマイタスクに出すか** — 推奨: 1 段目では出さない (マイタスクは Asana の担当のまま)。期日のある手元のタスクを出したい声があれば、設定 `desk_in_my_tasks` で足す。
4. **`create_task` の既定の手元のプロジェクト** — 推奨: 「作業メモ」1 つ。リポジトリごとに分ける (`.asana.json` に `local_project` を足す) のは、古い版の asagao が知らないキーでエラーにするので 1 段目ではしない。
5. **上げた後の手元の gid での書き込み** — 推奨: エラーにして新しい gid を案内する (読み取りは案内付きで返す)。手元のメモのつもりの書き込みが Asana に出るのを防ぐ。
6. **消した手元のデータの戻し方** — 推奨: 1 段目は `backups/desk-deleted.jsonl` に残すだけ (戻す画面は作らない)。
7. **MCP の上げる操作の名前** — 推奨: `send_to_asana` (`upload_attachment` と紛れる `upload_task`、意味がぼやける `publish_task` を避ける)。
8. **CLI のフラグの名前** — 推奨: `--local-only` (MCP の `local_only` とそろえる。Issue の案の `--local` は、`local:` の gid や「ローカルに保存」の文と紛れる)。
9. **手元のコメントを上げるときの書き手と時刻** — 推奨: Asana では自分のコメントとして今の時刻で作る (API で書き手や時刻は変えられない)。本文はそのまま (前置きを付けない)。

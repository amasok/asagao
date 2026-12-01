# 設計: 手元だけのプロジェクトとタスク (Issue #99)

## 言葉

| 言葉 | 意味 |
|---|---|
| 手元 (desk) | この PC の store.db にだけあり、Asana には送らないデータ。画面では「手元」、MCP・CLI の引数と出力では `local_only`、コードと表の名前では `desk` と呼ぶ |
| キャッシュ | Asana のデータを写したもの (今の `tasks`・`projects` など)。outbox で送る |
| 上げる | 手元のタスクやプロジェクトを Asana に作り、手元から外す |
| 写す / 移す | Asana のタスクを手元に作る。「移す」は写したあと Asana のタスクを消す (TUI と CLI だけ) |
| 上げた印 | 上げ終えた手元の行。gid・名前・行き先 (`sent_to`) だけを持ち、一覧には出ない |

コードの名前を `local` にしないのは、すでに 2 つの意味で使われているため。`local:` の gid は「オフラインで作り、まだ送っていない Asana のもの」(必ず Asana に届く) を指し、store の `*Local` メソッドは「キャッシュに反映して outbox に積む」書き込みで、入り口から呼ぶのを archtest が禁じている。app の `*Here` も「その場で送る」の意味で使われている。手元を同じ言葉にすると、push・`FetchDetails`・`--dry-run`・archtest の判定とぶつかる。

## 1. データの置き場所と ID

### 別の表に置く (キャッシュの表に混ぜない)

手元のデータは、同じ store.db の新しい表に置く。

| 表 | 主な列 |
|---|---|
| `desk_projects` | gid (PK), name, notes_md, color, archived, position, created_at, created_by, changed_at, changed_by, sent_to, sending_since, send_checks |
| `desk_sections` | gid (PK), project_gid, name, position |
| `desk_tasks` | gid (PK), project_gid, section_gid, parent_gid, name, notes_md, completed, completed_at, due_on, start_on, position, created_at, created_by, changed_at, changed_by, sent_to, sent_at, send_target (行き先の JSON), sent_values (送った名前・html_notes・完了・期日の JSON), maybe_in_asana_since, returned_at, memo_for |
| `desk_comments` | gid (PK), task_gid, text_md, created_at, created_by, changed_at, sent_to, maybe_in_asana_since |
| `desk_activity` | id (INTEGER PK), at, by, action, target_gid, project_gid, name (新しい 500 件だけ残す) |
| `desk_meta` | key (PK), value (`rev`: 手元を変えるたびに 1 増やす。`default_project`: 「作業メモ」の gid) |

- **外部キーの動作 (CASCADE) を付けない。** 接続は `foreign_keys(1)` で開くので、CASCADE を付けると `INSERT OR REPLACE`・将来の移行での `DROP TABLE`・プロジェクトの削除で、子の行が書き残しを通らずに消える。子孫とコメントは `desk*.go` が、書き残してから明示的に消す (5 章)。
- `parent_gid` と `desk_comments.task_gid` は `tasks` も参照しない。2 段目で Asana のタスクを親にできるようにするため (7 章)。1 段目では `desk:` の gid だけを入れる (store が検査する)。
- 説明とコメントは Markdown のまま持つ。Asana の `html_text` にするのは上げるときだけで、変換は app が `richtext` で行う (入り口では変換しない決まりのまま)。
- `created_by` / `changed_by` は書いた入り口: `tui`・`cli`・`cli:agent`・`mcp:<クライアント名>`。`mcp:` のクライアント名は initialize の clientInfo.name (取れなければ `mcp`)。CLI は環境変数 `ASAGAO_ACTOR=agent` か、エージェントの中で動いている印 (`CLAUDECODE=1` など、docs/agents.md に一覧) があれば `cli:agent` にする。画面では `mcp:*` と `cli:agent` を「AI」と出す。
- 手元のデータはワークスペースにもアカウントにも結び付けない (`workspace_gid` の列を持たない)。上げるときに、そのとき開いているアカウントの行き先を選ぶ。

**キャッシュの表に `desk:` の行を混ぜない理由**: 今のキャッシュには行を消す経路が多い。全件同期の `PruneTasks`・`PruneProjects`・`PruneWorkspaces`、Events の `DeleteGoneTasks`、`ReplaceSections`、`upsertTask` の所属の入れ直し、push の作り物の 404 からの `dropGone`、初期化の `ResetUpTo` (28 の表を全部消す)。混ぜると、これらすべてと、これから足す消す処理すべてに除外の条件を入れ続けなければならない。別の表なら、手元の表の名前が決まった場所の外に出てこないことを検査するだけで守れる (5 章)。

**別のファイル (desk.db) にしない理由**: 上げるときに「手元の行に印を付ける」と「outbox に積む」を 1 つのトランザクションでしたい。WAL の SQLite で ATTACH した 2 つのファイルにまたがるトランザクションは、ファイルごとにしか原子的にならない。

### ID の形

- `desk:` と 16 桁の 16 進数 (crypto/rand の 8 バイト)。プロジェクト・セクション・タスク・コメントで共通。Asana の gid (数字だけ) とも `local:` とも重ならない。
- `internal/domain/gid` に `DeskPrefix`・`IsDesk`・`IsServer` (数字だけ = Asana に問い合わせてよい gid) を足す。`IsLocal` は `desk:` に対して false のまま。
- 上げたあと、元の `desk:` の gid は上げた印として残す。エージェントが覚えている古い gid で読むと、Asana のタスクに案内する (3 章)。

### 読み取りの合わせ方

- store に手元を読む関数を足し、`readmodel.TaskSummary`・`TaskDetail`・`ProjectView` を同じ形で返す。`LocalOnly` (`local_only`)・`CreatedBy`・`ChangedBy`・`ChangedAt` を足す。
- `app.Query` が gid の接頭辞と `where` で、キャッシュと手元のどちらを読むか、両方を合わせるかを決める。入り口は今と同じ `Query` の関数を呼ぶだけ。
- 担当者・タグ・カスタムフィールドで絞ると、手元のタスクは出ない (それらを持たないため)。

## 2. 書き込みの経路

- app に `Desk` のユースケースを足す (タスク・コメント・プロジェクト・セクションの作成・変更・削除・移動・並べ替え・親、上げる、写す、戻す)。
- 既存のユースケースは、gid か作り先が `desk:` なら `Desk` に回す。入り口は分岐を書かない。回すものの一覧 (入り口が使っているもの全部):
  - タスク: `Tasks.Create`・`CreateHere`・`Update`・`UpdateHere`、`TaskOps.Delete`・`SetParent`・`Move`・`MoveAt` (ボードの `H`/`L` と並べ替えも)
  - コメント: `Comments.Add`・`Edit`・`Delete`
  - セクション: `Sections.Create`・`CreateHere`・`Rename`・`RenameHere`・`Move`・`MoveHere`・`Reorder`・`ReorderHere`・`Delete`・`DeleteHere`
  - プロジェクト: `Projects.Update`・`UpdateHere` (名前・説明・色・アーカイブ)
  - それ以外 (タグ・フォロワー・いいね・依存・カスタムフィールド・種類・承認・添付・作業時間・複製・テンプレート・ステータス更新・概要・メンバー・プロジェクトのフィールド) は、`desk:` を受け取ったら共通のエラー `ErrDeskUnsupported` にする。
- store の手元の書き込みは、名前を `*Local` で終えない (`DeskCreateTask` のように前に付ける)。入り口から store を直接呼べないのは今と同じ。
- 書くたびに、同じトランザクションで `changed_at`・`changed_by`・`desk_activity`・`desk_meta.rev` を更新する。上げた後の付け替えと手元に戻す処理でも同じ。
- **同時の編集**: `Desk.UpdateTask` は、任意で「読んだときの `changed_at`」を受け取る。TUI のエディタ (`e`) はこれを渡す。保存のときに違っていたら (ほかのプロセスが先に変えていたら)、利用者の内容で保存したうえで、上書きされた側の内容を `backups/desk-overwritten.jsonl` に書き、フッターで「AI の変更を上書きしました (backups に残しました)」と知らせる。利用者に選ばせない。
- **保存できないとき**: エディタ (`e`・`C`) で書いている間に、そのタスクが消された・上げ始められた (書き込みが断られる) ときは、書いた本文を `backups/desk-overwritten.jsonl` に書き、一時ファイルも消さずに残して、フッターに「保存できませんでした (理由)。内容は <path> に残しました」と出す。消されていたなら「手元の動き」から戻して貼り直せる。
- オフラインでも、ログインしていなくても、手元は読み書きできる。

### outbox と Asana に出さない保証 (三重)

1. **app**: `desk:` の gid を、キャッシュの書き込み (`*Local`) に渡さない。Asana のタスクを手元のプロジェクトに入れる、手元のタスクを Asana のタスクの親・依存・プロジェクトにする、などはエラーにして `send_to_asana` / `copy_to_local` を案内する。
2. **store の outbox の入口**: `saveOp` / `savePayload` が、操作の `task_gid` と、操作の種類ごとの gid の項目 (`parent`・`project(s)`・`section`・`insert_before`/`insert_after`・`dependencies`/`dependents`・`tags`・`followers` など。`domain/outbox` に一覧を置く) に `desk:` があれば `ErrDeskInOutbox` で断る。名前・説明・コメントの本文は見ない (エージェントが本文に手元の gid を書いても止めない)。push も送る前に同じ検査をし、含んでいたら送らずに失敗にする。
3. **sync と Asana クライアント**: sync の入口 (`FetchDetails`・`OpenProject`・`WantProject`・push の読み直しなど) は、`gid.IsServer` でない gid を `local:` と同じく問い合わせずに飛ばす。`internal/asana` のクライアントは、パスに `desk:` を含むリクエストを送らずにエラーにする (最後の守り)。テストは httptest の偽サーバーで、どのリクエストの URL にも gid の項目にも `desk:` が出ないことを確かめる。

## 3. MCP (エージェントから見た形)

### 方針

- **新しいツールはなるべく作らない。** エージェントが覚える言葉を増やさないため、作る・変える・消す・一覧する・コメント・セクションは既存のツールがそのまま `desk:` の gid を扱う。gid を見れば手元かどうかが決まる。
- **新しく作るのは、意味が大きく違う 3 つだけ**: `send_to_asana` (ほかの人に見えるようになる)、`copy_to_local` (Asana から写す)、`delete_local_project`。`send_to_asana` を `move_task` に混ぜないのは、「人に見せる」操作をはっきりした名前にして、許可の設定と instructions で区別できるようにするため。
- **手元だと言わない限り、今までどおり Asana に作る。** 既定を変えると、今の使い方が黙って手元に入ってしまう。そのかわり instructions で「手元に作るときは必ず `local_only: true`」と言う。

### ツールごとの扱い (全部)

| ツール | `desk:` のとき |
|---|---|
| `create_task` | `local_only` (bool) を足す。作り先は下の表 |
| `update_task` | `name`・`notes`・`completed`・`due_on`・`start_on` を変える。ほかの引数はエラー (`assignee: "me"` だけは何もせず受け付ける) |
| `delete_task` | サブタスクとコメントごとすぐ消す (outbox に積まない。消したものは backups に残し、TUI から戻せる)。`dry_run` も使える |
| `move_task` | 手元の中で動かす。`section` (手元のセクションの gid) があればそこへ。`project` だけなら、その手元のプロジェクトの先頭のセクションへ。`insert_before`/`insert_after` も使える。Asana のプロジェクト・セクションへはエラーで `send_to_asana` を案内 |
| `set_parent` | 手元のタスクどうしだけ |
| `add_comment`・`update_comment`・`delete_comment` | 手元のタスク・コメントに使える |
| `create_section`・`rename_section`・`move_section`・`delete_section` | 手元のプロジェクトに使える (`delete_section` は今と同じく空のときだけ) |
| `get_task` | 手元の詳細 (`local_only: true`、`created_by`・`changed_by`・`changed_at`)。オンラインでも Asana に問い合わせない。上げた印の gid なら、上げた先を返して `note` で案内 (下の「上げた後の古い gid」) |
| `list_tasks` | `where` を足す: `"asana"` (既定。今と同じ)・`"local"`・`"all"`。`local`/`all` では手元に担当者の既定 (`me`) を当てない。手元の行には `local_only`・`changed_by`・`changed_at` を付ける。手元のプロジェクトを渡したときは Asana を開きに行かない |
| `search_tasks` | `where` を足す (`list_tasks` と同じ。既定は `"all"`: 名前で探すときは手元も見つけたい)。`remote` は Asana だけに効く |
| `list_projects` | 手元のプロジェクトも返す (`local_only: true`、`open_tasks`)。並びは今の並びの後ろ |
| `create_project` | `local_only` を足す。手元ならオフラインでも作れる |
| `update_project` | 手元なら `name` (手元だけ)・`notes`・`color`・`archived` |
| `sync_status` | `local_only: {projects, tasks, open_tasks, sending, returned}` を足す。`sending` は上げている途中、`returned` は最近手元に戻ったもの (理由付き) |
| 上の表にないツール (`duplicate_task`・`upload_attachment`・`get_attachment`・`*_time_entry`・`create_task_from_template`・`create_status_update`・`duplicate_project`・`get_project`・`get/update_project_brief`・`update_project_custom_fields`・`create_project_from_template`・`list_task_templates` など) | 共通のエラー: `<tool> works on Asana only; desk:… is local-only (send_to_asana it first)`。`get_project` だけは手元のプロジェクトの名前・セクション・件数を返す |

`create_task` の作り先:

| 渡したもの | 作り先 |
|---|---|
| `parent` が `desk:` | 手元 (親と同じプロジェクト) |
| `local_only: true` と `project` | `project` を**手元のプロジェクトの中だけ**から解決する。Asana にしか当たらなければエラー |
| `local_only: true` だけ | 「作業メモ」(`desk_meta.default_project` の gid。無ければ同じトランザクションで作る)。セクションは先頭 |
| `local_only: true` と、Asana の親 | エラー |
| `project` が手元のプロジェクトの gid (`desk:`) | 手元 |
| どれでもない | 今までどおり Asana (名前は Asana のプロジェクトの中だけから解決する。手元に当たっても Asana の候補が無ければ「`local_only: true` を付けてください」のエラー) |

- 名前の解決を `local_only` で分けるのは、部分一致で反対側に作ってしまうのを防ぐため (手元のつもりが Asana に作られる、を特に避ける)。
- 「作業メモ」は名前でなく gid で覚えるので、利用者が名前を変えても増えない。最初の作成が同時に起きても、同じトランザクションの中で探して 1 つにする。

### 書き込みの返り値

既存の `WriteOutput` に `local_only` (bool、手元のときだけ付く) を足す。

```json
{"task_gid": "desk:8f3a1c0e5b7d2a94", "sent": false, "local_only": true,
 "note": "local-only: kept on this computer, nothing to send to Asana"}
```

`sent: false` は「Asana に送っていない」の意味のまま変えない。`local_only: true` のときは送るものが無いので、送り直しも同期も要らない、と instructions とツールの説明に書く。オフラインで作った Asana のタスクの `note` は「saved locally; will be sent to Asana on the next sync」(必ず Asana に届く) と、手元と取り違えない書き方にそろえる。

### 新しいツール

**`send_to_asana`** (書き込み。ReadOnly では出さない)

| 引数 | 型 | 意味 |
|---|---|---|
| `gid` * | string | 手元のタスクかプロジェクト (`desk:`) |
| `project` / `section` | string | 行き先の Asana のプロジェクトとセクション |
| `parent` | string | 行き先の親タスク (Asana のタスク) |
| `my_tasks` | bool | プロジェクトに入れず、自分のマイタスクに (ワークスペースは既定のもの。ログインしていなければエラー) |
| `team` | string | 手元のプロジェクトを上げるときのチーム |
| `include_subtasks` | bool | 既定 true |
| `include_comments` | bool | **既定 false** (手元のコメントには調査のメモやパスが入りやすく、利用者が見ていないものを公開しないため) |
| `dry_run` | bool | 作るものを返すだけ。上げるタスク・サブタスクの名前と、コメントの数と各コメントの先頭 60 文字 |

- タスクを上げるときは `project`・`parent`・`my_tasks` のどれか 1 つを必ず指定する。`.asana.json` などから推測しない。
- ツールの説明に「利用者に頼まれたときだけ使う。先に `dry_run` で、上げるものを利用者に見せる」と書く。
- 返り値: `{"task_gid": "<上げた先の gid>", "sent": true, "note": "...", "moved": [{"from": "desk:…", "to": "123…"}], "kept_local": [...]}`。オフラインのときは `task_gid` が `local:…`・`sent: false` で、次の同期で送る。`moved` は手元の gid ごとの行き先 (サブタスクも)。`kept_local` は上げずに手元に残したもの (`include_subtasks: false` のサブタスク、`include_comments: false` のコメント)。残したコメントは、上げ終えたときにメモのタスク (5 章「上げなかったコメント」) に移る。
- **2 回呼んでも 1 回だけ上げる**: 上げる権利は、書き込みのトランザクションの中の条件付き更新 (`sent_to` が空の行だけ) で取る。取れなかった (もう上げている・上げた) ときは、エラーにせず 1 回目と同じ `task_gid`・`moved` を `note: "already sent"` 付きで返す。
- 手元のプロジェクトを上げるのはオンラインのときだけ (Asana のプロジェクトの作成がオンラインだけのため)。返り値は `{"project_gid": "...", "moved": [...], "progress": "12/12"}`。

**`copy_to_local`** (書き込み。破壊的ではない)

| 引数 | 型 | 意味 |
|---|---|---|
| `gid` * | string | Asana のタスク |
| `project` / `section` | string | 写し先の手元のプロジェクト・セクション。省くと「作業メモ」 |
| `include_subtasks` / `include_comments` | bool | 既定 true |

- 返り値: `{"task_gid": "desk:…", "local_only": true, "sent": false, "dropped": ["attachments: 2", "assignee", "tags", "custom_fields"]}`。`dropped` は写せなかったもの。
- MCP には「移す」(Asana から消す) を置かない。消したいときは、この後に今の `delete_task` (確認の流れのまま) を呼ぶ。こうすると `copy_to_local` は破壊的でなく、許可を出しやすい。

**`delete_local_project`** (書き込み、破壊的な操作の印)

- 引数: `project` * (手元のプロジェクトの gid か名前。手元の中だけから解決する)。Asana のプロジェクトはそもそも当たらない。
- 中のタスクとコメントごと消す。消したものは backups に残す (5 章)。上げている途中のタスクを含むときは断る。
- 名前に `local` を入れるのは、エージェントが「delete_project は安全」と覚えて、将来 Asana のプロジェクトを消す道具ができたときに取り違えないため。

### 上げた後の古い gid

- **読み取り** (`get_task`): 上げた先を返し、`note` に「desk:… was sent to Asana as 1209…」。上げた先がキャッシュに無い (マイタスクの片付けなどで外れた) ときは、オンラインなら Asana から取り、オフラインなら `{"moved_to": "1209…", "note": ...}` だけを返す。上げずに残したコメントがあれば、それを移したメモのタスクの gid を `memo_task` で返す。
- **書き込み**: 行わず、上げた先の gid を挙げたエラーにする。手元のメモのつもりの書き込みが Asana に出るのを防ぐ。上げている途中 (`sent_to` が `local:`) も同じ。

### エラー文 (案)

- `task desk:8f3a…: assignee, tags cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on); send_to_asana it first`
- `local_only: no local-only project matches "新居" (Asana project "新居" exists; local_only tasks never go to Asana). list_projects shows local-only projects with local_only: true`
- `project "作業メモ" is local-only; pass local_only: true to create a local-only task there`
- `task desk:8f3a… was sent to Asana as 1209…; it is no longer local-only. Use 1209… to change it in Asana`
- `task desk:8f3a… is being sent to Asana (local:5c…); wait for sync, or use local:5c…`
- `move_task cannot move a local-only task into Asana project "新居"; use send_to_asana`
- `send_to_asana needs project, parent or my_tasks (get_context shows the repository's project)`
- `duplicate_task works on Asana only; desk:8f3a… is local-only (send_to_asana it first)`
- `sending a local-only project needs Asana: <理由>` (オフライン・未ログイン)

### instructions に足す文 (案)

```
- Local-only tasks stay on this computer and are never sent to Asana. Only gids starting
  with "desk:" (local_only: true) are local-only. A "local:…" gid is different: it is an
  Asana task waiting to be sent, and it WILL reach Asana on the next sync.
- Use local-only tasks for your own working notes: step lists, TODOs while you work, drafts
  the user has not approved. Always pass local_only: true when creating one; without
  project it goes to the local project "作業メモ". update_task, delete_task, move_task,
  add_comment, get_task, list_tasks / search_tasks (where: "local") work on them as usual.
  You may delete local-only tasks you created as notes without asking.
- Writes to local-only tasks return local_only: true and sent: false; there is nothing to
  send, so do not retry or sync for them.
- Put a task in Asana only when other people should see it, or the user asks. send_to_asana
  moves a local-only task to Asana; show the user its dry_run first, and never send drafts
  on your own. Comments stay local unless include_comments is true.
- copy_to_local copies an Asana task into a local project (it does not change Asana).
```

既存の Writes の行は「Writes to Asana tasks (create_task, …) are applied to the cache immediately and sent …」に直し、手元の例外は上の行に任せる。

### `delete_task` の説明

今の説明 (「頼まれたときだけ消す。先に dry_run で確かめる」) に、「例外: 自分が作業メモとして作った local-only (`desk:`) のタスクは、聞かずに消してよい (Asana には影響しない。消したものは利用者が TUI から戻せる)」を足す。

### 許可の設定 (Claude Code)

Claude Code の許可はツール名ごとなので、「手元への書き込みだけ確認なしで許す」はツール名だけでは書けない。利用者が写して使うフックの例は穴になりやすいので、判定は asagao の中に置き、テストする。
- `asagao hook allow-local-only`: Claude Code の PreToolUse フックの入力 (JSON) を標準入力から読み、手元だけに効く呼び出しのときだけ「許可」を出力する。それ以外は何も出力せず、ふつうの確認に任せる (拒否もしない)。
- 許可してよいツールを**名前の一覧**で持ち、一覧に無いツールには、どんな引数でも判断を出さない (これから足すツールも、一覧に足すまでは確認になる。危ない側に倒れない)。一覧と、それぞれの判定 (決まった項目だけを前方一致で調べる。入力のどこかに `desk:` があるか、のような調べ方はしない):
  - `create_task`: `local_only` が true、または `parent` が `desk:` で始まる。
  - `update_task`・`delete_task`・`add_comment`・`update_comment`・`delete_comment`: `gid` が `desk:` で始まる。
  - `move_task`: `gid` が `desk:` で始まり、`project`・`section` が無いか `desk:` で始まる。
  - `set_parent`: `gid` が `desk:` で始まり、`parent` が `desk:` で始まるか空 (親なしに戻す)。
  - `create_section`・`rename_section`・`move_section`・`delete_section`・`update_project`: `project` が `desk:` で始まる (名前では許可しない)。
  - 一覧に無いもの (`send_to_asana`・`copy_to_local`・`delete_local_project` を含む) は判断を出さない。
  - テストで、MCP サーバーが登録したツールのうち一覧に無いものすべてに `gid`・`project`・`parent` を `desk:…` にした入力を渡し、どれも許可されないことを確かめる (ツールを足すと自動で検査の対象に入る)。
- ツール名は `mcp__<登録名>__<ツール>` の形で、`<登録名>` は `claude mcp add` で付けた名前。コマンドは `--server <登録名>` で受け取り (既定 `asana`。docs の手順の名前)、違う名前のツールには判断を出さない。docs/mcp.md には settings.json の `hooks.PreToolUse` に書く例 (matcher は `mcp__asana__.*`) と、この注記を載せる。
- `send_to_asana` は許可リストに入れない (毎回利用者が確かめる)、と docs に書く。
- テスト: Asana の gid の `update_task`、本文 (`notes`) に `desk:` を含む Asana のタスクの `update_task`、`local_only` の無い `create_task`、`send_to_asana {"gid": "desk:…", "project": "X"}`、手元のタスクを Asana のプロジェクトへ動かす `move_task`、別の登録名のツールが、どれも許可されないこと。手元への書き込みは許可されること。

サーバーの起動の選択肢 (`asagao mcp --desk-only`: Asana への書き込みを隠し、手元だけを書ける) は「決めること」の 13。

### 手元か Asana かの目安 (instructions と docs/agents.md に書く)

| 手元に置く | Asana に置く |
|---|---|
| 今の作業の手順・チェックリスト・調べたことのメモ | 利用者が「Asana に」「チケットに」と頼んだもの |
| 利用者に見せる前の下書き (確認してから上げる) | ほかの人が見る・担当する・期日を追うもの |
| この PC だけで意味を持つこと (ファイルの場所、試したコマンド) | 作業が終わったあとも残す記録 (完了の報告はコメントで) |
| 作っては消す、細かいもの | 既に Asana にあるタスクへの変更 |

迷ったら手元に置き、上げるかを利用者に聞く (上げるのは後からできるが、Asana の通知は取り消せない)。

### 呼び出しの例 (エージェントの 1 回の作業)

1. `create_task {"name": "#123 を直す手順", "local_only": true}` → `desk:a1…` (「作業メモ」が無ければ同時に作る)
2. `create_task {"name": "再現テストを書く", "parent": "desk:a1…"}` ×3 (`parent` が手元なので `local_only` は要らない)
3. `update_task {"gid": "desk:b2…", "completed": true}` (進むたびに)
4. compact の後で見つけ直す: `list_tasks {"where": "local", "completion": "incomplete"}` (1 回。`changed_by` で自分のものが分かる)
5. 終わったら `delete_task {"gid": "desk:a1…"}` (サブタスクごと 1 回で消える)。利用者に頼まれたら `send_to_asana {"gid": "desk:a1…", "project": "新居", "dry_run": true}` → 利用者に見せる → `dry_run` なしで呼ぶ

## 4. TUI (利用者から見た形)

### サイドバーと一覧

```
 asagao  ⌂ 作業メモ  [未完了]                     ⌂ AI 2分  ↑ 未送信 1 (!)  ● 同期済み 15:04
╭──────────────────────────╮╭───────────────────────────────────────────────────────────╮
│プロジェクト              ││⌂ 作業メモ — Asana には送りません (4)                       │
│★ My Tasks                ││▾ 未分類                                                    │
│✉ 受信トレイ (3)          ││☐ #123 を直す手順 ▾3                           AI·2分  今日 │
│⌂ 手元       (青の見出し) ││  └ ☑ 再現テストを書く                         AI·5分       │
│⌂ 手元の動き  3           ││  └ ☐ 直す                                     AI·2分       │
│⌂ 作業メモ             4  ││  └ ☐ PR を出す                                             │
│⌂ ブログ下書き         2  ││☐ 来週の発表の下書き                                   金曜 │
│Asana        (薄い見出し) ││⇡ API の移行案 → API 移行 (上げています)                     │
│★ お気に入り              ││                                                            │
│  Webサイト改修           ││                                                            │
│開発チーム                ││                                                            │
│  API 移行                ││                                                            │
╰──────────────────────────╯╰───────────────────────────────────────────────────────────╯
 j/k 移動  a 追加  x 完了  e 編集  u Asana に上げる  space メニュー  ? ヘルプ
```

- **置き場所**: マイタスク・受信トレイの下、Asana のプロジェクトの上に「⌂ 手元」の節を置く。エージェントの作業を見に行く場所なので上に置く。手元のプロジェクトが無くても「⌂ 手元の動き」の 1 行は出す。ログインしていなくても出る。
- **境目**: 手元の節があるときは、Asana 側の最初に必ず見出しを出す (チームが 1 つでも。見出しの文字は「Asana」、チームが 2 つ以上なら今の「★ お気に入り」・チーム名の見出しが続く)。
- **印と色**: 手元のものには必ず `⌂` (家。今は使われていない印) を付け、新しい色 `local` (青: 明るい背景 #1565c0 / 暗い背景 #64b5f6) を添える。色だけに頼らない (設定の `accent` を青にした人や、Asana の青の色の点と紛れないため)。付ける場所: サイドバーの手元の行、手元のペインの題名 (一覧・ボード・タイムライン・カレンダー・狭い幅の 1 ペインのときも)、検索や「手元の動き」のような混ざる一覧の行頭。手元のプロジェクトの一覧の中の行には毎行は付けない (題名の「Asana には送りません」で足りる)。
- **件数**: サイドバーの件数は右に寄せ、名前のほうを先に切る。
- **未送信の `↑` と区別する**: `↑` は「いずれ送る」、`⌂` は「送らない」。手元のものに `↑` は付かない。上げている途中のものは、手元のプロジェクトに `⇡ 名前 → 行き先 (上げています)` と薄い字で残す (選べる。enter で上げた先の Asana のタスクへ移る。`x`・`e` などの変更は「Asana に上げている途中です」と断る)。送れたら消える。
- **Asana にあるか確かめているもの** (5 章の「Asana にあるかもしれない」印): 行の右に薄い字で `Asana にあるか確かめ中` を出し、詳細ペインの先頭に「前に上げたときの結果が分からないので、次の同期で Asana にできているかを確かめています。確かめるまでは上げられません。見つかったら、この画面で書き足した内容は「<名前> のメモ」に移ります」と出す。`u` を押したときの断りも同じ文にする。
- **だれが変えたか**: 一覧の右に、最後に AI か CLI が変えたときだけ短く出す (`AI·2分`・`CLI·昨日`)。利用者自身 (`tui`) の変更は出さない。10 分以内の AI の変更は `local` の色。一覧の内側の幅が 40 桁未満なら列を出さず、詳細ペインに出す。

### 手元の動き

```
╭───────────────────────────────────────────────────────────╮
│⌂ 手元の動き (24 時間)                                     │
│15:02 AI claude  完了  再現テストを書く         作業メモ   │
│15:01 AI claude  追加  PR を出す                 作業メモ   │
│14:40 AI claude  削除  調査メモ    (enter で戻す) 作業メモ  │
│14:10 あなた     上げる API の移行案 → API 移行             │
│昨日 18:02 システム 戻す 見積もり (Asana が断った)          │
╰───────────────────────────────────────────────────────────╯
```

- `desk_activity` を新しい順に出す新しい種類の行。だれ (AI はクライアント名を短くして添える)・何を・どれを・どのプロジェクトか。今日でない行は日付を付ける。狭い幅ではプロジェクトの列を落とす。
- enter: タスクの行はそのタスクへ。**削除の行は、`desk-deleted.jsonl` から戻す確認** (「「調査メモ」とサブタスク 2 件を戻しますか？」[やめる, 戻す])。戻すと元のプロジェクト (無ければ「作業メモ」) に、同じ gid で戻る。
- この一覧では `x`・`a`・`u` などのタスクの操作は出さない (メニューにも出ない)。
- サイドバーの「⌂ 手元の動き 3」の数は、まだ見ていない AI の変更の件数 (`●` は今、印・Asana の色・未読・同期済みの 4 つに使われているので、新しい意味を足さない)。「手元の動き」を開くと消える。

### ヘッダーとフッター

- ヘッダーの右に `⌂ AI 2分` (最後の AI の手元の変更)。10 分以内なら `local` の色、24 時間以内なら薄い字、それより前は出さない。
- 狭い幅で削る順番: ① 手元のプロジェクトでの左の補足 (ペインの題名と重なるもの)、② `⌂ AI`、③ 未送信などの数。同期の状態 (`○ オフライン` など) は最後まで残す。絞り込みの表示 (`[未完了]` など) は今と同じく残す。
- **ほかのプロセスの変更に気づく**: TUI は 2 秒ごとに `desk_meta.rev` を読み (1 行だけ)、変わっていたら、サイドバー (`loadScopes`)・開いている手元の一覧・「手元の動き」・詳細ペインが手元のタスクならその詳細を読み直す。前に見た `desk_activity.id` より新しく、`by` が `tui` でない行を、書いた入り口ごとに数え、フッターの一時メッセージが空のときだけ「AI が手元のタスクを 3 件変えました」と 5 秒出す。TUI 自身の変更は数えない。

### 操作とキー

| 操作 | キー | 確認 |
|---|---|---|
| 手元のプロジェクトを作る | space `N`: 先に「手元に作る / Asana に作る」を選び、名前を入れる。オフラインや未ログインなら「Asana に作る」は出さない (表示名から「(オンライン)」を外す) | なし |
| 手元のタスクを作る | `a` / `S` (手元のプロジェクトを開いているとき) | なし |
| 手元のタスクを Asana に上げる | `u` (space メニューは `^`)。表示名は「Asana に上げる」 | 行き先 → 確認 |
| Asana のタスクを手元に写す・移す | `u` / `^`。表示名は「手元に写す」 | 確認 |
| 手元のプロジェクトを上げる | サイドバーで `u` | チーム → 確認 |
| 手元のタスク・プロジェクトを消す | space `Z` / サイドバーで space `Z` | 確認 |
| 消した手元を戻す | 「手元の動き」の削除の行で enter | 確認 |

- `u` は既定のキーではどの画面でも空いている (担当者は space `u` と `@`)。space メニューの英字は埋まっているので記号の `^` にし、ヘルプには「^ (上向き)」と書く (Ctrl の表記と読み違えないため)。
- action の id は 2 つ (`send_to_asana`・`copy_to_local`) に分け、`ready` で互いに重ならないようにする (選んでいる行が手元なら前者、Asana なら後者だけが出る)。`[keys]` で割り当て直せるのは今と同じ。設定を読むときに、ほかの操作とキーが重なっていたら注意を出す。
- **手元では使えない操作は出さない**: 今の「見えるものは使える」の作りに合わせ、手元のタスク・プロジェクトを選んでいるときは、使えない操作を `ready` で隠す (メニュー・ヘルプ・フッター)。直接押すキー (`@`・`m` で Asana のセクションへ、など) だけは、隠れていても「手元のタスクには使えません。u で Asana に上げてから設定してください」と出す。詳細ペインは、担当・タグ・フォロワー・カスタムフィールド・添付・依存の項目を描かない。
  - 手元のタスクで出す操作: `a`・`S`・`x`・`e`・期日 (`d`)・`m` (手元のセクション)・`c`・`C`・`p` (手元の親)・`Z`・`u`・`f`・`v`・`z`・`|` (セクションだけ)・折りたたみ・`V`・`*`・`E`・`n`・`K`/`J`・`H`。
  - 手元のプロジェクトで出さない操作: `U`・`W`・`M`・`#`・`G`・`S` (複製)・`B`・`O`・`X` (アーカイブは手元のアーカイブとして出す)・`L`・`w`・`P`・`h`・`A`・`t`・`@`・`i`・`o`・`D`。
- **印を付けたタスクに手元と Asana が混ざったとき**: 使えるものだけに当て、フッターの確認とあとの知らせに「手元の 2 件は飛ばしました」と出す (全部をやめない)。`x` (完了) と `Z` は両方に効く。
- **クイック追加の書き方** (`a` の `@hanako`・`#タグ`): 手元では日付だけを読み、`@`・`#` は名前の一部として残し、フッターに「手元のタスクには担当とタグを付けられないので、名前に残しました」と出す。
- **手元のサブタスクだけを上げる**: 親なしで行き先に上げる (`parent` を指定すればその下に)。手元の親はそのまま残る。

### 確認の出し方

今の picker は題名 1 行で、内側の幅で切れる。確認に `body []string` (折り返して描く説明の行) を足し、題名は短い問いだけにする。

上げる (行き先を選んだ後):

```
Asana に上げますか？
  「#123 を直す手順」→ API 移行 / 未着手
  サブタスク 3 件も上げます。コメント 2 件は手元に残ります。
  上げると Asana のメンバーに見え、手元からは外れます。
  > やめる
    上げる
    コメント 2 件も上げる
```

写す・移す:

```
手元に写しますか？
  「請求書を送る」→ ⌂ 作業メモ
  写らないもの: 添付 2 件・担当者・タグ・カスタムフィールド
  移すと Asana から削除します (ほかのプロジェクト「経理」からも消えます)。
  送る前なら ! で取り消せます。
  > やめる
    手元に写す (Asana にも残す)
    手元に移す (Asana からは削除)
```

- 「移す」は、オンラインでそのタスクの詳細 (サブタスク・コメント・添付) を取り直してから出す。取り直せない (オフライン・未ログイン) ときは「写す」だけを出す。キャッシュにないサブタスクを Asana ごと消さないため。
- 手元を消す: 題名「消しますか？」、説明に「「作業メモ」とタスク 12 件」「Asana には残っていません。消したものは「⌂ 手元の動き」から戻せます」。上げている途中のタスクを含むときは消せない (理由を出す)。既定は「やめる」。
- 初期化 (I) の確認に「手元だけのタスク N 件は消えません」を足す。
- 詳細ペインの先頭に `⌂ 手元だけ — Asana には送りません` と、作った人・最後に変えた人を出す。

## 5. データの安全性

### 消えないこと (と消える場合)

| 出来事 | 手元のデータ |
|---|---|
| 差分・全件の同期、Events、404/403、プロジェクトやワークスペースの片付け、セクション・コメントの入れ直し | 触らない |
| アカウントの切り替え (`ErrAccountChanged`)・ログアウト | 触らない。手元はアカウントに結び付かない |
| 「ローカルデータを初期化」(I・`ResetUpTo`) | 手元の表は消さない。上げている途中の作成が捨てられるときは、同じトランザクションで手元に戻す (下の「戻す」) |
| 手元のタスク・プロジェクトの削除 | 消える。消す前に `<データ>/asagao/backups/desk-deleted.jsonl` (0600、追記、fsync) に中身を書き、書けなければ消さない。「手元の動き」から戻せる |
| 上げ終えた | 説明を消し、gid・名前・行き先だけを印として残す。コメントは、それぞれが Asana に付け替わったときに消す。上げなかったコメントはメモのタスクに移す (消さない) |
| store.db ごと消す | 消える。docs に「store.db には手元のデータもある。消す前に `asagao local export`」と書く |

- テスト: 全件の同期・Events の 404・`ResetUpTo`・`ReplaceSections`・アカウントの切り替え・`INSERT OR REPLACE INTO desk_projects` の後に、手元の行がすべて残ること。
- archtest:
  - `desk_` を含む文字列 (SQL) を書いてよいのは、`internal/store/desk*.go`・`schema.go` (移行)・付け替えと戻すときの呼び出し口だけ。`ResetUpTo` のように表の名前を組み立てる SQL も見落とさないよう、文字列の検査に加えて、動かして確かめるテスト (上) と組み合わせる。
  - `desk_` を含む `REPLACE`・`DROP` は移行の外で禁じる。
  - `internal/sync` は手元の store の関数を呼ばない (付け替え・戻す処理は store の中で呼ばれる)。

### 上げる流れ

1. **権利を取る**: 書き込みのトランザクション (BEGIN IMMEDIATE) の中で、上げるタスクとサブタスクの `sent_to` が空であることを確かめる (条件付きの更新)。空でなければ、何も積まずに前の結果を返す (2 回目の呼び出し)。
2. **積む** (同じトランザクション): 手元のタスクとサブタスクごとに、キャッシュに `local:` のタスクを作り `create_task` を outbox に積む (今の `CreateTaskLocal` の中身を、トランザクションを受け取る形で使う)。サブタスクの `parent` は親の `local:` の gid。完了しているものは `completed` を付けて作る。上げるコメントは `add_comment` で積み、`desk_comments.sent_to` にその `local:` のコメントの gid を書く。説明とコメントは app が Markdown から Asana の形に変える。手元の行には `sent_to = local:…` と `sent_at` を書く。`include_subtasks: false` のサブタスクは、同じトランザクションで親なしにして手元に残す。どこかで失敗したら全部やめる。
3. **送る**: オンラインなら、そのまま今の push で送る (`PushNow`)。オフラインなら次の同期で送る。
4. **付け替え**: タスクの作成が送れると、今の `replaceLocalTaskGID` が `local:` を本物の gid に書き換える。同じトランザクションで `desk_tasks.sent_to` も本物にし、説明を消して上げた印にする。コメントは `ReplaceLocalStory` (コメントの付け替え) と同じトランザクションで `desk_comments` の行を消す。
5. **上げなかったコメント**: 4 の付け替えのとき、上げなかったコメントがあれば、同じトランザクションで手元にメモのタスク「「<名前>」のメモ」を作り (元のタスクと同じ手元のプロジェクト。プロジェクトごと上げたときは「作業メモ」)、説明に「Asana に上げたタスク: <本物の gid>」と書き、`memo_for` に元の gid を入れて、コメントをそこへ付け替える。ふつうの手元のタスクなので、一覧・書き出し・編集・消すが今の経路のまま使える。古い gid の `get_task` はこのメモのタスクを案内する。
6. **送ったか分からない作成** (5xx・接続切れ): 今の outbox の照合 (「照合は Asana を見て自動で決める」) がそのまま効く。手元は `sent_to` が `local:` のまま「途中」に留まり、照合の結果で 4 か「戻す」に進む。新しい判断は足さない。

### 戻す (推測しない)

「途中」かどうかは、outbox にその `local:` の作成があるか (`CreateQueued`) で決める。作成が outbox から消えるのは、送れたとき (4) か捨てられたときだけで、捨てる処理の中で戻す。

- **捨てる処理から呼ぶ**: `DiscardOp`・`discardLocalTask`・`DiscardDeletedTask`・`ResetUpTo` が `create_task`・`add_comment` を捨てるとき、同じトランザクションで store の `deskReturn` を呼ぶ。`sent_to` がその `local:` を指す手元の行を戻す (`sent_to` を空にし、`returned_at` を書く。`send_target` は残す)。上げている間にキャッシュ側で変えた分を失わないよう、キャッシュの `local:` のタスクの値を、上げるときに持っておいた `sent_values` と比べ、**違う項目だけ**を手元に書き戻す (説明が変わっていたら store の中で `richtext` を使って Markdown に戻す)。何も変えずに取り消しただけなら、手元の `notes_md` (見出し・リンク・リスト) はそのまま残る。`desk_activity` に「戻す (理由)」を書き、`rev` を増やす。
- **Asana にあるかもしれないとき**: 捨てた作成が一度でも送られていた (`SentAt`・`Verify`・試した回数がある) なら、戻すと同時に `maybe_in_asana_since` に送った時刻を書く。次のオンラインの同期の後 (app の `PushNow` の後と TUI の同期の後) に、`send_target` の行き先 (プロジェクト・親・マイタスク) で、同じ名前のタスクを探す。探す条件は今の作成の照合の部品をそのまま使う (Asana の時計とのずれ `ClockOffset`・`clockSkew`、自分が作ったものだけを見る `byMe`)。
  - 見つかった: 上げた印に付け替える (二重に作らない)。戻した後に変えた行 (`changed_at` が `returned_at` より後) は、説明とコメントを消さずに、上の「上げなかったコメント」と同じメモのタスクに移してから印にする。
  - 同じ名前で自分が送った時刻より後に作ったものが複数あった: どれかは自分の上げたものなので、いちばん早く作られたものを上げた先として付け替え (二重に作らない)、活動の記録に「同じ名前が複数あったので、いちばん早いものを上げた先にしました」と書く。
  - 見つからなかった: 印を消す。
  - 行き先が Asana から消えていた (プロジェクト・親・ワークスペースの一覧の取得が 404): その中に作られたタスクも一緒に消えているので、見つからなかったのと同じく印を消す (403 は見えないだけかもしれないので、確かめられないとして残す)。
  - 確かめられない (オフライン・エラー): 印を残して次の同期で確かめ直す。印がある間は上げるのを断り、「Asana にできているかを確かめてから上げます。次の同期のあとにもう一度試してください」と返す (二重に作らない)。
- **送ったか分からないコメント**: 一度でも送った `add_comment` (5xx・接続切れの後) を捨てたときは、戻すコメントの `maybe_in_asana_since` に送った時刻を書く。印のあるコメントは手元に残すだけで、タスクを上げ直しても (`include_comments` でも) 上げない (`kept_local` に入れる)。どのタスクのコメントに付いたかを Asana で探すのは重いので、二重に付けるより手元に残す。
- **Asana が確かに断ったとき**: 上げる作成が 404 以外の 4xx で断られ、一度も届いていない (作られていないのが確か) なら、push は記録を残して捨て (理由は `rejected`)、上の流れで手元に戻す。手元のタスクが「上げている途中」のまま止まらない。5xx の上限超えや照合待ちは今のまま outbox に残す。
- **初期化の知らせ**: 初期化で捨てた「上げる作成」は、破棄の記録 (reason `reset`) に「手元に戻しました」と添え、「破棄しました」とだけは出さない。
- **サブタスクだけが戻ったとき**: 親がもう Asana にあるので、手元のプロジェクトの先頭に親なしで戻し、活動の記録に「親は Asana: <名前>」と書く。
- **片付けの見回り** (`SettleDeskSends`): 古い版の常駐プロセス (移行の前から動いている MCP・TUI) が作成を送った場合に備え、`sent_to` が `local:` のままで、`sync_state` に本物の対応がある行を付け替える。対応が無く outbox にも作成が無い行 (本来起きない) は、`maybe_in_asana_since` を付けて戻し、上の照合に任せる。`pruneResults` と同じく、読み取りのトランザクションで調べ、変えるものがあるときだけ書き込みのロックを取る (MCP の ReadOnly や busy とぶつからない)。呼ぶ場所: app の `PushNow` の後、wire の起動のとき、TUI の同期の後。
- **送った記録 (`gid:` の対応) を残す期間**: 今の「送った記録は使われている間残す」の条件に「`desk_tasks.sent_to` がその `local:` を指している間」を足す (`resultTables` に `desk_tasks.sent_to` を足す)。
- **途中の行は消させない**: `sent_to` が `local:` の行を含む手元のタスク・プロジェクトの削除は断る。

### 手元のプロジェクトを上げる流れ

1. **権利を取る**: 書き込みのトランザクションで、`sending_since` が空のときだけ今の時刻を書く (条件付きの更新)。空でなければ「上げている途中」を返す (同時に TUI と MCP が上げても 1 つだけ)。
2. Asana にプロジェクトを作る (今の `CreateProject`。オンラインだけ)。5xx・接続切れのときは、同じ名前で `sending_since` より後に作られたプロジェクトを探し、あれば使う。無ければ作り直さず `send_checks` を 1 増やして手元のままにし、「次の同期のあとにもう一度試してください」と返す。
3. 次に上げるときも先に探す。2 回探して無く、`sending_since` から 10 分以上たっていれば、作られていないとみなして `sending_since` を書き直して作る (「決めること」の 12)。
4. 作れたら `desk_projects.sent_to` に gid を書き、セクションを名前で探して無いものだけ作り (やり直しても増えない)、タスクを上の流れで 1 つずつ上げる。進み具合 (3/12) をサイドバーと返り値に出す。
5. タスクが全部 Asana に付け替わったら、手元のプロジェクトを上げた印にしてサイドバーから外す。手元に戻ったタスクがあれば、プロジェクトは手元に残る。

### 写す・移す

- 1 つのトランザクションで、キャッシュにある Asana のタスク (説明は `html_notes` を Markdown に、サブタスク、コメント) を手元に作る。コメントは書いた人の名前と時刻を本文の先頭に入れる。写せないもの (添付・担当者・タグ・カスタムフィールド・フォロワー・依存) を返り値の `dropped` に入れる。
- 移す (TUI と CLI だけ) は、オンラインで詳細を取り直したあと、同じトランザクションで写しを作り、今の `DeleteTaskLocal` の経路で削除を outbox に積む。取り直せないときは移さない。削除を「!」で取り消しても、手元の写しは残る (両方にある状態。何も失わない)。

### マイグレーション

- 要る。`internal/store/schema.go` の `migrations` の末尾 (今は 26 個) の次、27 番に手元の 6 つの表を作る文を足す。既存の表は変えない (列も足さない)。並行するブランチとの番号の順はリーダーが決める。
- 古い版の asagao は、27 番の当たった store.db を `ErrNewerSchema` で開かない (`checkSchemaVersion`)。起こりうるのは、移行の前から開いていた古い版の常駐プロセスが動き続ける場合だけで、そのプロセスは手元の表を知らないまま outbox を送る。上げている途中の作成を古いプロセスが送ったときは、付け替えの連動が走らないので、片付けの見回り (`SettleDeskSends`) が `sync_state` の対応から直す。テストもこの形で書く。

### 書き出し

- `asagao local export [--output <file>]`: 手元のプロジェクト・セクション・タスク・コメントを JSON で書き出す (既定は標準出力。ファイルは 0600)。上げた印だけの行は書き出さない。
- 読み込み (`local import`) は今回は作らない。JSON の形は docs に書き、後で作れるようにする。

## 6. CLI

| コマンド | 内容 |
|---|---|
| `task create <名前> --local-only [--project <手元>] [--section] [--parent desk:…] [--due] [--notes]` | 手元に作る。作り先の決め方は MCP と同じ。`.asana.json` の project は手元には使わない |
| `task list --where local\|asana\|all` | 既定は `asana` (今と同じ)。テキストでは手元の行頭に `⌂`、`--json` は `local_only` |
| `search --where ...` | 同じ (既定 `all`) |
| `task show`・`complete`・`reopen`・`move`・`parent`・`rm`・`comment add/edit/delete`・`section ...` | `desk:` の gid と手元のプロジェクトをそのまま受け付ける。`rm` の `--yes` も今と同じ |
| `task send <desk:…> (--project <p> [--section <s>] \| --parent <gid> \| --my-tasks) [--no-subtasks] [--with-comments]` | 上げる。`--dry-run` で作るものを出す |
| `task copy-local <gid> [--project <手元>] [--remove-from-asana --yes]` | 写す / 移す (移すはオンラインで詳細を取り直せたときだけ) |
| `project create <名前> --local-only` | 手元のプロジェクト (オフラインでも可) |
| `project list` | 手元も出す (`⌂`、`--json` は `local_only`)。今の並びの後ろ |
| `project send <手元> [--team]` / `project rm <手元> --yes` | 上げる / 消す (手元だけ) |
| `local export [--output <file>]` | 書き出し |

- 書き込みの `--json` には `local_only` を足す。テキストは「(手元だけ。Asana には送りません)」を付ける。
- `--dry-run` は今と同じく写しの上で動かし、手元の変更は `planned` に `{"kind": "desk_create_task", "local_only": true, ...}` のように出す (outbox の差では見えないため、`desk_activity` の差を使う)。
- `agent-guide` と docs/agents.md に 3 章の目安と、`--local-only` の使い方、`ASAGAO_ACTOR=agent` を足す。

## 7. 今後 (2 段目: Asana のタスクの下に手元のメモ)

1 段目の形は 2 段目を邪魔しない。

- `desk_tasks.parent_gid` と `desk_comments.task_gid` は `tasks` を参照しないので、Asana のタスクの gid を入れられる。2 段目は「親が Asana」の手元のサブタスクと、Asana のタスクに付く手元のメモを、同じ表に置く。1 段目で上げずに残したコメント (`kept_local`) は、上げた先の Asana のタスクに付く手元のメモとして、そのまま 2 段目で見せられる。
- 2 段目で考えること: 親の Asana のタスクが取り込みで消えたとき (手元は消さず「親が消えた」に出す)、親が `local:` から本物に付け替わったとき (`replaceLocalTaskGID` で手元の `parent_gid` も書き換える)、詳細ペインで Asana のサブタスクと手元のサブタスクを並べる見せ方、`IsServer` でない親を持つ手元の行を sync が読まないこと。
- 1 段目の手元のプロジェクト・印・色・MCP の `local_only` と `desk:` の gid はそのまま使える。

## 8. ドキュメント

画面とエージェントの使い方が大きく変わるので、実装と同じ PR で文書を整える。利用者向けの入口は新しいページ docs/local.md にまとめ、ほかのページはそこへ案内する。

### 図 (docs/local.md と docs/sync.md に載せる)

手元とキャッシュと Asana の関係:

```mermaid
flowchart LR
    subgraph PC["この PC (store.db)"]
        D["手元 (desk_*)<br/>desk:… の gid<br/>Asana に送らない"]
        C["キャッシュ (tasks など)<br/>Asana の写し"]
        O["outbox<br/>未送信の変更 (local:… を含む)"]
    end
    A[("Asana")]
    D -- "上げる (send_to_asana / u)" --> O
    O -- "push" --> A
    A -- "pull (同期)" --> C
    C -- "写す (copy_to_local / u)" --> D
    O -. "捨てられたら手元に戻す" .-> D
    A -. "同期・初期化・アカウントの切り替えでも触らない" .- D
```

上げる流れ (戻る場合を含む):

```mermaid
stateDiagram-v2
    [*] --> 手元: 作る
    手元 --> 上げている途中: 上げる (local: で outbox に積む)
    上げている途中 --> 上げた印: 作成が送れた (本物の gid に付け替え)
    上げている途中 --> 手元: 取り消し・初期化・Asana が断った (送っていない)
    上げている途中 --> 照合待ち: 送ったか分からないまま捨てられた
    照合待ち --> 上げた印: 次の同期で Asana に見つかった
    照合待ち --> 手元: 見つからなかった
    上げた印 --> [*]
    note right of 上げた印: 上げなかったコメントは「<名前> のメモ」に移る
```

写す・移す:

```mermaid
flowchart LR
    T["Asana のタスク"] -- "写す" --> W["手元の写し"]
    T -- "移す (TUI・CLI。詳細を取り直してから)" --> W
    T -. "移すときだけ: 削除を outbox に積む (! で取り消せる)" .-> X["Asana から削除"]
```

### 更新するページと中身

| ページ | 中身 |
|---|---|
| docs/local.md (新規) | 手元だけのタスクとは (Asana に送らない、この PC だけ)。使いどころ (エージェントの作業メモ・下書き)。上の 3 つの図。画面での見分け方 (`⌂`・青・「Asana には送りません」・`⇡`・`AI·2分`・`↑` との違い)。作る・上げる・写す・移す・消す・戻すの手順を TUI・CLI・MCP の 3 列で。「Asana にあるか確かめ中」の意味。データの安全 (5 章の「消えないこと」の表、`desk-deleted.jsonl`・`desk-overwritten.jsonl`、`local export`、store.db を消す前の書き出し)。よくある問い (「上げたのに手元に戻った」「上げられない (確かめ中)」「書き足した内容がメモに移った」「上げたコメントはどこ」「`local:` と `desk:` の違い」) |
| docs/tui.md | 画面の構成 (サイドバーの「⌂ 手元」の節と「Asana」の見出し、手元のペインの題名)。**印と色の一覧** の節を新しく作る。印は実装 (`view.go`・`lazy.go`・`bulk.go`・`inbox.go`・`grouping.go`・`model.go`) から起こし、「どこに出るか」(サイドバー・一覧の左・一覧の右・ヘッダー・ペインの題名・詳細) ごとの表にする (同じ `●` でも場所で意味が違うため)。今の docs/tui.md:27 の `▲ 競合`・`× 失敗` は実装 (`⚠ 競合`・`✗ 失敗`) と違うので、あわせて直す。新しい印は `⌂`・`⇡`・`AI·2分`・`Asana にあるか確かめ中`・`⌂ 手元の動き N`。キー操作の表に `u` と space `^`、space `N` の作り先の選択。画面ごとの動きに「手元のプロジェクト」「手元の動き (消したものを戻す)」「上げる・写す・移すの確認」。手元で使えない操作が出ないこと。初期化 (I) で手元が消えないこと。`[keys]` で `u` を割り当て直す例。スクリーンショットの撮り直し (下) |
| docs/mcp.md | ツールの表に `local_only`・`where` と新しい 3 つのツール。「手元のタスク」の節 (`desk:` と `local:` の違い、返り値の `local_only`・`sent: false`、作り先の表、上げた後の古い gid、使えないツールのエラー)。instructions の全文。許可の設定 (`asagao hook allow-local-only` を PreToolUse に書く settings.json の例、判定の一覧、登録名の注記、`send_to_asana` を許可リストに入れない)。手元か Asana かの目安 |
| docs/agents.md | 「作業メモに手元のタスクを使う」の節 (目安の表、呼び出しの例、compact の後の見つけ直し、`ASAGAO_ACTOR=agent`)。「CLAUDE.md に貼るブロック」に手元の使い方を足し、今ある 2 行を直す: 「書く前に `--dry-run`」は Asana への書き込みだけ (手元には要らない)、「`sent` が false なら未送信」は `local_only: true` のときは送るものが無い、とする。MCP の行に `create_task` の `local_only: true` と `list_tasks` の `where: "local"` を足す (`agent-guide` と同じ文。テストで一致と、これらの文があることを確かめる) |
| docs/cli.md | タスクを見る・変えるの表に `--local-only`・`--where`・`task send`・`task copy-local`、プロジェクトの表に `--local-only`・`project send`・`project rm`、そのほかに `local export` |
| docs/sync.md | 「手元だけのデータ」の節: 同期しない・送らない・消えない (同期・初期化・アカウントの切り替え)、上げる流れと照合 (図)、バックアップと書き出し |
| docs/setup.md | データの置き場所に `backups/desk-deleted.jsonl`・`desk-overwritten.jsonl`。環境変数に `ASAGAO_ACTOR` |
| README.md | 主な特徴に「手元だけのタスク」(エージェントの作業メモや下書きを、Asana を汚さずに置ける) の 1 行。ドキュメントの表に docs/local.md。上の図の 1 つ目へのリンク |
| docs/design/context-map.md・glossary.md | 手元 (desk) のコンテキストと、キャッシュ・outbox との関係。言葉 (手元・上げる・写す・移す・上げた印) |

### スクリーンショット

- サイドバーが変わるので、`docs/images` の今の 9 枚をすべて撮り直す。
- 新しく撮る: `tui-local.png` (手元のプロジェクトを開き、AI が作ったサブタスクと `AI·2分`、`⇡` の行が見える)、`tui-local-activity.png` (手元の動き)、`tui-send.png` (上げる確認)。README の 2 枚のうち 1 枚を `tui-local.png` に替えるかは、撮ってから決める。
- `scripts/demodata` に手元のデータを足す: 「作業メモ」(AI が作ったタスクとサブタスク、`changed_by` を `mcp:claude-code`、完了・未完了を混ぜる)、「ブログ下書き」(利用者が作ったもの)、上げている途中のタスク 1 件、活動の記録 (追加・完了・削除・上げる・戻す)。削除の行を戻せる画面にするため、一時ディレクトリの `backups/desk-deleted.jsonl` も作る。時刻は撮る時刻からの相対にする。今までどおり一時ディレクトリの store だけを使う。
- `screenshot.tape`: サイドバーに「⌂ 手元」の節と「Asana」の見出しが入ると、今の固定の移動 (`h j j l`) は手元の行に当たる。既存の場面の移動を新しい並びに合わせて直し、上の 3 枚の場面を足す。撮ったあと全部を目で確かめる。
- 上げている途中のタスクを足すと、ヘッダーの `↑ 未送信` の数と `tui-outbox.png` の中身が変わる。README と docs/tui.md の画像の説明文 (alt) を、撮った画面に合わせて直す。

### 文書のずれを防ぐテスト

- 今の `TestAgentGuideInDocs` (agent-guide と docs/agents.md の一致) を、手元の文を足した形で通す。
- MCP サーバーが登録するツールの名前が、すべて docs/mcp.md の表に出ることを確かめるテストを足す (ReadOnly とプランで隠れるものも含む)。
- instructions の全文が docs/mcp.md に載っていることを確かめるテストを足す。
- TUI の印の文字 (定数にまとめる) が、すべて docs/tui.md の「印と色の一覧」に出ることを確かめるテストを足す。

## 9. 決めること (推奨付き)

1. **手元を別の表に置くか、キャッシュの表に印を付けて混ぜるか** — 推奨: 別の表 (1 章)。混ぜると、今ある 8 つ以上の消す経路と、これから足す経路のすべてに除外を入れ続ける必要がある。
2. **gid の接頭辞** — 推奨: `desk:`。`local:` は「未送信」の意味で使われている。ほかの案は `mine:`・`pc:`。
3. **手元のタスクをマイタスクに出すか** — 推奨: 1 段目では出さない (マイタスクは Asana の担当のまま)。期日のある手元のタスクを出したい声があれば、設定 `desk_in_my_tasks` で足す。
4. **`create_task` の既定の手元のプロジェクト** — 推奨: 「作業メモ」1 つ (gid で覚える)。リポジトリごとに分ける (`.asana.json` に `local_project` を足す) のは、古い版の asagao が知らないキーでエラーにするので 1 段目ではしない。
5. **上げた後の手元の gid での書き込み** — 推奨: エラーにして新しい gid を案内する (読み取りは案内付きで返す)。
6. **消した手元のデータの戻し方** — 推奨: `backups/desk-deleted.jsonl` に残し、「手元の動き」の削除の行から戻せるようにする (エージェントが消したものを利用者が戻せるように)。
7. **MCP の上げる操作の名前** — 推奨: `send_to_asana` (`upload_attachment` と紛れる `upload_task`、意味がぼやける `publish_task` を避ける)。
8. **CLI のフラグの名前** — 推奨: `--local-only` (MCP の `local_only` とそろえる。Issue の案の `--local` は、`local:` の gid や「ローカルに保存」の文と紛れる)。
9. **手元のコメントを上げるときの書き手と時刻** — 推奨: Asana では自分のコメントとして今の時刻で作る (API で変えられない)。本文はそのまま。
10. **上げるときにコメントも上げる既定** — 推奨: MCP と CLI は上げない (`include_comments`・`--with-comments` で上げる)。TUI は確認で「上げる / コメントも上げる」を選ばせる。
11. **Asana が確かに断った上げる作成を、自動で手元に戻すか** — 推奨: 戻す (5 章)。outbox に失敗として残すと、手元のタスクが「上げている途中」で止まり続ける。
12. **手元のプロジェクトを上げ直すまでの待ち** — 推奨: 2 回探して無く、最初の試みから 10 分以上たったら作り直す。
13. **手元だけを書ける MCP の起動 (`asagao mcp --desk-only`)** — 推奨: 1 段目は `asagao hook allow-local-only` (3 章) だけにし、要望があれば足す。フックで足りるうえ、起動の選択肢を増やすとツールの一覧が起動ごとに変わって説明が難しくなる。
14. **MCP に「移す」(Asana から消す) を置くか** — 推奨: 置かない (`copy_to_local` の後に `delete_task`)。
15. **`list_tasks` の `where` の既定** — 推奨: `asana` (今の出力を変えない)。`search_tasks` は `all`。
16. **利用者向けの説明を新しいページにまとめるか** — 推奨: docs/local.md を作る。tui・mcp・agents・sync の各ページに分けると、手元の安全の説明が散らばる。各ページは要点と docs/local.md への案内にする。
17. **許可のフックの判定を docs の例 (シェルと jq) にするか、asagao のコマンドにするか** — 推奨: コマンド (`asagao hook allow-local-only`)。例を写すと雑な判定 (本文の `desk:` で許可する、など) や登録名の違いで穴になりやすく、コマンドならテストで守れる。

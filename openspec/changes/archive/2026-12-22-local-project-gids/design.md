# 設計: 並べたタスクの変更の行に、並べた先のローカルのプロジェクトを載せる (Issue #319)

## 1. 決めたこと

依頼者が決めたこと (Issue #319、4 つともおすすめどおり):

1. 行を記録した時点の並べた先を保存する。前からある行・並べる前の行には付かない。無ければ項目を省く。`project_gids` の意味は変えない。
2. 担当が自分でない Asana のタスクも、並べてあれば `task_changed`・`task_removed` を記録する。その行には必ず `local_project_gids` が付く。
3. `--project` / MCP の `projects` を `local_project_gids` にも当てる。
4. 手元の動きでは、並べたタスクの子・孫の行と、並べたタスクそのものの行 (会話、承認の結果など) に付ける。`link_task`・`unlink_task`・`move_link` は今までどおり `project_gids` に入る。
5. 複数に並べていれば全部入る。

この設計で決めたこと:

- 並べたタスクの **Asana のサブタスク (自分を入れて 8 段まで) も、並べたものとして扱う** (記録もするし、付けもする)。`project_gids` が親をたどるのと、4 の「子・孫」にそろえる (4 章)。Issue では聞いていないので、承認のときに確かめる。
- 親をたどるとき、`project_gids` は最初に見つけた祖先で止まるが、`local_project_gids` は**途中の全部を集める** (サブタスク自身を窓口 A に、親を窓口 B に並べていれば両方)。
- 担当が自分でないタスクの `task_added` は出さない (2 のとおり)。
- `link_task`・`unlink_task`・`move_link` の行には `local_project_gids` を付けない (6 章)。

## 2. 前と後の行

`desk:0b1c2d3e4f5a6b7c` が窓口。`1209876543210` (担当は自分) と `1209876543400` (担当はほかの人) を並べてある。

`asagao watch --jsonl`:

```jsonl
前 {"source":"asana","seq":17,"at":"…","op":"task_changed","task_gid":"1209876543210","project_gids":["1208000000000001"],"changed":["due"],"modified_at":"…"}
後 {"source":"asana","seq":17,"at":"…","op":"task_changed","task_gid":"1209876543210","project_gids":["1208000000000001"],"local_project_gids":["desk:0b1c2d3e4f5a6b7c"],"changed":["due"],"modified_at":"…"}

前 (行なし。担当がほかの人)
後 {"source":"asana","seq":18,"at":"…","op":"task_changed","task_gid":"1209876543400","project_gids":["1208000000000009"],"local_project_gids":["desk:0b1c2d3e4f5a6b7c"],"changed":["completed"],"modified_at":"…"}

前 {"source":"local","seq":1050,"at":"…","op":"complete_task","task_gid":"desk:8f3a1c0e5b7d2a94","project_gids":["1208000000000009"],"by":"tui"}
後 {"source":"local","seq":1050,"at":"…","op":"complete_task","task_gid":"desk:8f3a1c0e5b7d2a94","project_gids":["1208000000000009"],"local_project_gids":["desk:0b1c2d3e4f5a6b7c"],"by":"tui"}
```

`asagao task changes --json` (`list_task_changes` も同じ):

```json
前 {"items": [], "next_after": 17, "has_more": false, "gap": false}
後 {"items": [{"seq": 18, "at": "…", "op": "task_changed", "task_gid": "1209876543400", "project_gids": ["1208000000000009"],
     "local_project_gids": ["desk:0b1c2d3e4f5a6b7c"], "changed": ["completed"], "modified_at": "…"}],
    "next_after": 18, "has_more": false, "gap": false}
```

`asagao local activity --json` (`list_local_activity` も同じ)。並べたタスクのローカルの会話:

```json
前 {"seq": 1051, "at": "…", "by": "tui", "op": "add_comment", "task_gid": "1209876543400", "project_gids": ["1208000000000009"]}
後 {"seq": 1051, "at": "…", "by": "tui", "op": "add_comment", "task_gid": "1209876543400", "project_gids": ["1208000000000009"],
    "local_project_gids": ["desk:0b1c2d3e4f5a6b7c"]}
```

並べていないタスクの行と `gap` の行は、1 文字も変わらない。

## 3. 記録

移行 46 (`internal/store/schema.go` の末尾。番号は取り込むときにリーダーが確かめる):

```sql
ALTER TABLE asana_changes ADD COLUMN local_project_gids TEXT NOT NULL DEFAULT '[]';
ALTER TABLE desk_activity ADD COLUMN local_project_gids TEXT NOT NULL DEFAULT '[]';
```

- 中身は `desk:` の gid の JSON の配列 (gid の順、重なりなし)。前からある行は `[]` で、読むと項目なし。索引は付けない (絞り込みは今と同じく読んでから当てる)。
- 読めない値は「なし」として読む (目印のために読み出し全体を失敗させない)。
- 列に入るのは asagao が作った gid だけ。名前は持たない。

## 4. 並べた先の決め方

`internal/store/desk_projects_of.go` に 1 つ足し、Asana の記録と手元の動きの両方で使う:

```go
// linkedProjectsTx returns the local projects that task g, or one of its parents, is listed
// in by reference (desk_links), sorted, each once; nil for none.
func linkedProjectsTx(ctx context.Context, q dbQuerier, g string) ([]string, error)
```

1. g がローカルのタスクなら `desk_tasks.parent_gid` をたどる。`project_gid` のあるタスク (ローカルのプロジェクトの中) に着いたら無し。Asana のタスクに着いたら 2 へ。
2. `resolveLocal` を通してから、Asana の親を 1 文でたどる。段数は `taskProjectsTx` と同じ `maxProjectHops` (自分を入れて 8。1 で使った分を引く)。

```sql
WITH RECURSIVE up(gid, hop) AS (
  VALUES(?1, 1)
  UNION SELECT t.parent_gid, hop + 1 FROM up CROSS JOIN tasks t ON t.gid = up.gid WHERE t.parent_gid <> '' AND hop < ?2)
SELECT DISTINCT l.project_gid FROM up CROSS JOIN desk_links l ON l.task_gid = up.gid ORDER BY l.project_gid
```

`CROSS JOIN` は結合の順を決めるため (`JOIN` では SQLite が `desk_links` を全部読む)。

- 並べたタスクがキャッシュに無くても、`desk_links` だけで決まる (会話の行に付く)。親だけがキャッシュに無いときも、子の `parent_gid` から分かる。
- 作業メモのタスク (`memo_for`) は子ではないので、たどらない。
- `desk_links` の行はプロジェクトを消す・上げ終えるときに一緒に消えるので、そのまま信じてよい。上げている途中のプロジェクトは、まだ並んでいるので入る。

## 5. Asana の変更の記録

### 5.1 取り込み (`upsertPulledTaskTx`)

今は、手元か取った内容の担当が自分のときだけ、前後を読んで比べる。これを「担当が自分、**または並べてある**」に広げる。

1. 最初の `SELECT` で `assignee_gid` と一緒に `parent_gid` を読む。
2. 並べた先 `before` を `linkedProjectsTx(t.GID)` で引く。自分のでも `before` でもなく、取った親が手元の親と違うときだけ、`linkedProjectsTx(<取った親>)` も見る (並べたタスクの下に移ってきたサブタスク)。どちらも無ければ、今までどおり比べずに書く。
3. 前後を比べる。並べた先は `project_gids` (移ったあとだけ) と違い、`before` と書いたあとの `after` を**合わせる** (窓口 A のタスクの下から窓口 B のタスクの下へ移ったら、両方に知らせる)。
4. 記録の直前に、担当が前か後で自分か、合わせた並べた先が空でないことを確かめる。どちらでもなければ記録せず、`markPulled` だけする。未送信の `set_parent` があると、取った親は並べてあっても `reapplySetParent` が手元の親に戻すので、2 を通っても空のことがある。
5. 記録する決まり:

| | 担当が自分 (前か後) | 自分でないが、並べてある (前か後) |
|---|---|---|
| 手元に無かった | `task_added` (今と同じ条件) | 記録しない |
| 項目が変わった | `task_changed` | `task_changed` |
| `modified_at` だけ・自分が送ったあと | 記録しない (跳ね返り) | 送信から 2 分以内なら記録しない。超えれば `task_changed` (`other`) |
| Asana が無い・見せないと答えた | `task_removed` | `task_removed` |

4 の確かめがあるので、自分でないタスクの行には `local_project_gids` が必ず付く。

- **自分の送信の跳ね返り**: `local_sent_at` は担当に関係なく付き、`pulled_at` は比べない道でも `markPulled` が進める。担当が自分のタスクの判定は変えない。**自分でないタスクは、取った `modified_at` が `local_sent_at` より 2 分を超えて新しければ、跳ね返りとみなさず `other` を記録する。** 自分のタスクは同期のたびに取るが、自分でないタスクは次の取り直しまで最長 1 時間 `pulled_at` が進まず、窓口でコメントしたあとの相手の返事が消えてしまうため。2 分は手元と Asana の時計のずれの余裕 (同期の `modifiedSinceMargin` と同じ)。`modified_at` が読めなければ今の判定にする。自分の最後の送信より前か、2 分以内の返事は、今と同じく出ない。
- **初めての同期・初期化のあと**: `pullRecord` が無いので何も記録しない。参照は初期化で消えないが、次の同期は「初めて」なので行は出ない。
- **並べた直後の最初の取り込み**: 手元の内容が古ければ、差を 1 行記録する (並べる前に Asana で変わった分も入る)。並べた人が見たのは手元の古い内容なので、変わったと知らせるほうを選ぶ。1 つのタスクに 1 行まで。手元が新しければ出ない。並べたことで初めて同期するプロジェクトの、ほかのタスクは出ない。
- **全件の取り直しの片付け (`PruneTasks`)** は今までどおり記録しない。片付けられた参照を次の同期が gid で取り直しても、手元に無かったので行は出ない (毎日同じ行が出ることもない)。

### 5.2 消えたとき・取りやめ

- `noteRemoved` (`DeleteGoneTasks`): 担当が自分でなくても、消す前に引いた並べた先があれば `task_removed` を記録する。参照は残るが、手元に無くなったあとは行ができないので、同じタスクで繰り返さない。親が消えて一緒に消えるサブタスクは、それぞれ 1 行。
- `noteDropped`: `write_dropped` の対象がタスクなら並べた先を付ける (`outbox.SubjectOf`)。記録する範囲は変わらない。

### 5.3 どの道で記録されるか

| 参照先 | 道 | 担当が自分でないタスクの変更 |
|---|---|---|
| 同期するプロジェクト (参照のために足した 50 までを含む) | Events の差分、1 時間ごとと全件の取り直し | 出る (下の例外を除く)。**コメントだけ (`other`) は 1 時間ごとの取り直しで出る** (Events のコメントの出来事ではタスクを取らないため)。サブタスクのコメントは、親も取り直されたときだけ出る |
| 同期しないプロジェクト (51 個目から、アーカイブ済み、見えないもの)・プロジェクトの無いタスク | `refetchLinks` (手元に無いものだけを 20 件ずつ) | **出ない**。手元にある間は取り直さず、無くなって取り直したときは比べる前の内容が無い |

2 行目は、窓口で追う使い方 (ほかのチームのボードを並べる) では 1 行目に入るので、この変更では広げない。文書の「記録に出ない変更」に書く。51 個目からがあることは、`asagao sync` が今も知らせている。

1 行目の例外 (自分のタスクにもあるもの):

- 24 時間ほど同期せず Events の印が切れると、全件の取り直しになる。その間に消えた・同期しないプロジェクトへ移ったタスクは `PruneTasks` が行なしで片付ける。
- 並べて初めて同期するプロジェクトで、最初の取り込みの前に完了していたタスクを、後回しの `FetchCompleted` が取ると、行は出ない (`pull.record` は `Run` だけ)。

このほか、TUI で開いたとき・検索・送信のあとの読み直しが先に取り込んだ変更が出ないのは、自分のタスクと同じ。

### 5.4 重くしない工夫

- 書き込みのトランザクションごとに 1 回、`SELECT EXISTS(SELECT 1 FROM desk_links)` を見る。参照が 1 つも無ければ、`linkedProjectsTx` を呼ばない (今までと同じ重さ)。
- 参照があるときは、取ったタスク 1 件に、主キーの索引だけを使う 1 文 (4 章) が増える。**集合を先に全部読む形にはしない。** 取り込みは親 1 つのサブタスクごとなど小さな単位で何千回も呼ばれるので、上限の 10,000 件を毎回読むほうが重くなる。1 回の同期で 1 度だけ読むと、途中で並べた・外した分を見落とす。
- 目安 (SQLite 単体、タスク 20,000 件・参照 10,000 件): 今の担当の `SELECT` が合計 0.18 秒、足す 1 文が合計 0.54 秒、集合を 1 回読むのが 3.6 ミリ秒。全件の取り込みでも増えるのは 1〜2 秒の見込み (1 日 1 回)。
- 前後を読んで比べるのは、並べたタスクとその子孫だけ。

### 5.5 1000 行の上限

上限は変えない。増えるのは並べたタスクとその子孫が変わった分だけで、`watch` は 2 秒ごとに読むので困らない。長く止めていた読み手は、大きなボードを並べてまとめて変更されると `gap` になりやすくなる。`gap` のときに読み直す決まりは今と同じ。文書に一言足す。

### 5.6 アカウントと、外に出さないこと

- アカウントが変わったら `asana_changes` を空にする動きは、そのまま新しい列にも効く。参照 (`desk_links`) は残る。
- `local_project_gids` を読むのは `AsanaChangesAfter` と手元の動きの読み出しだけ。outbox・push・Asana のクライアントは、どちらの表も読まない。出るのは store.db と、利用者が動かした CLI・MCP の答えだけ。
- `asagao hook allow-local-only` は `list_task_changes` を今までどおり許さない。

## 6. 手元の動き

`activityRow` に `localProjects []string` を足す (`projects` と同じく、nil なら `logRow` が決める。`logWith` と `logApprovalTx` は `nonNilStrings` を通し、「無し」と決めたものを決め直させない)。`rowProjects` の隣の `rowLocalProjects(action, target, project, sentTo)`:

- 対象がタスクで、行に `project` が無いとき: `linkedProjectsTx(target)`。
- `sentTo` が Asana のタスクのとき: `linkedProjectsTx(sentTo)` を足す (並べたタスクの下に上げた)。
- ほかは無し。`link_task`・`unlink_task`・`move_link` は行に `project` (窓口) があるので付かない。付けると、窓口 A での並べ替えの行が、同じタスクを並べた窓口 B の `--project` にも出てしまう。
- 動かした行 (`move_task`・`set_parent`) は、`project_gids` と同じく動かしたあとの場所で決める。

先に決めておく行:

| 行 | 所 |
|---|---|
| `delete_task`・`delete_anchored` | `desk_delete.go` で `taskProjectsTx` と同じ所 (消す前) で引き、`logWith` に渡す |
| 承認の結果 | `approvalNote.localProjects`。`approvalNoteTx` が全部の書き込みの対象 (タスクだけ) と、上げるローカルのタスクの分を合わせる。初期化で消える承認は、表を消す前に集める今の道に乗る |

## 7. 読む道と絞り込み

- `readmodel.AsanaChange`・`readmodel.DeskActivity`・`app.AsanaChangeItem`・`app.LocalActivityItem`・`cli.watchLine` に `LocalProjectGIDs []string` (`json:"local_project_gids,omitempty"`、`project_gids` の次)。`watchAsanaLine` は `AsanaChangeItem` を埋め込んでいるので、そのまま出る。
- 絞り込みは `inProjects(project_gids, want) || inProjects(local_project_gids, want)`。`AsanaChanges` の 2 か所と `LocalActivity` の 3 か所。`next_after`・`has_more`・`gap` の決まりは変えない。
- **MCP の `list_task_changes` は、今 `desk:` の gid を断る** (`mcpserver/desk.go` の `refuseDesk`。Asana だけに働く道具の決まり)。3 のために `deskTools` に足す。`LocalOnlyHookRules` には足さない。CLI は今も `desk:` の gid を受けている。
- 名前での指定 (`--project "API 窓口"`) は `ResolveActivityProjects` のままで足りる。

## 8. MCP の道具の説明の大きさ

今 46,923 文字で、上限 47,000 (`toolsize_test.go`)。上限は上げず、2 つの道具の説明と `projects` の説明の中で縮める。下の文で **46,980 文字** (+57。残り 20。ほかの MCP の変更を先に取り込んだら測り直す)。

`list_local_activity` (974 → 1,016):

> List the changes to the local-only data (on this computer only), newest first: each item has seq, at, by (who wrote: tui is the user in the TUI; mcp:&lt;name&gt; is the name an MCP client gave, not a proof), lane (the writer's, or an approval's for its outcome; an unchecked label), op, the gid it is about (task_gid, section_gid or project_gid), project_gids (its task's projects) and local_project_gids (the local projects listing its Asana task, or one above it, by reference); lane and local_project_gids are absent for none. No names nor texts: read a thread with get_local_thread, a local task with get_task. Start without after nor since, then pass next_after as after: every row comes once. has_more: call again. gap: rows after your after were dropped unread (500 are kept): read again the tasks you watch. An approval's outcome is a row too: op approval_sent (sent_to: the Asana gid a local task went to), approval_rejected (discarded), approval_failed or approval_held (not sent yet), with approval_id and kind.

`list_task_changes` (908 → 934):

> List the changes the syncs found to my Asana tasks, and to anyone's listed in a local project by reference (their subtasks too), newest first: each item has seq, at (when it was recorded here, not Asana's modified_at), op, task_gid, project_gids and local_project_gids (the local projects listing it; always there on a task not mine). op is task_added (a task of mine came in), task_changed (changed: what changed, e.g. due, completed, assignee, projects, tags, custom_fields; other: only Asana's modified_at, e.g. a comment), task_removed (gone from Asana or not shown to me) or write_dropped (a write to Asana was dropped: write_kind, and discard_id, its id in asagao outbox discarded). No names nor texts: read a task with get_task. Any sync records them. Start without after, then pass next_after as after: every row comes once. has_more: call again. gap: rows after your after were dropped unread: read again the tasks you watch.

`projects` (両方同じ。185・162 → 168):

> only the rows with one of these (names or gids; at most 10) in project_gids or local_project_gids; next_after goes past those left out (has_more may come with few rows)

`instructions` は変えない。

## 9. 今の読み手への影響

「`source: "asana"` の行はどれも自分のタスク」と思っている読み手には、ほかの人のタスクの行が増える。**参照を 1 つも並べていなければ何も変わらない。**

- 見分け方: `local_project_gids` が無い行は、今までどおり自分のタスク (と自分の書き込みの取りやめ)。付いている行は自分のタスクのこともあるので、担当は `task show` で見る。今までと同じ行だけが要る読み手は、`task_changed`・`task_removed` で `local_project_gids` のある行の担当を確かめる。
- `--project <Asana のプロジェクト>` で絞っている読み手にも、そこにある並べたタスクの行が、担当に関係なく出る。
- `--project <窓口>` で手元の動きを絞っている読み手には、並べたタスクの子と会話の行が増える。

直す文書 (日本語と `docs/en/` を同じコミットで):

| 文書 | 直す所 |
|---|---|
| `docs/sync.md` | 「自分のタスクの変更の記録」: 見出しと固定リンクは残し、最初の段落に並べたタスクも記録すること、例の行、`project_gids` の次に `local_project_gids`、`op` (`task_added` は自分だけ)、1000 行の一言、「記録に出ない変更」に 5.3 の表と例外、跳ね返りの 2 分の決まり (手元の時計が 2 分を超えて遅れていると、自分のコメントも出る)。「ローカルだけのデータ」に、変更の記録に並べた先の gid を残すこと (Asana には送らない) |
| `docs/local.md` | 「参照」に窓口の見張り方を 1 項目。「参照の下に開いた Asana のサブタスクは、窓口に並べたものではありません」に、変更の記録ではサブタスクの行にも窓口の gid が付くことを書き分ける。「外から読む」の例・項目・`--project`。「watch で見張る」の例と `--project`。「承認の結果を待つ」の項目 |
| `docs/mcp.md` | `list_local_activity`・`list_task_changes` の行 |
| `docs/cli.md` | `task changes`・`local activity`・`watch` の行 |
| `docs/agents.md` | 「利用者の書き込みに気づく」に、窓口で振り分ける 1 段落。`agent-guide` の写し |
| CLI のヘルプ | `task changes`・`watch` の `Short`/`Long`、`--source`、`projectFlagUsage`・`projectFlagLong` |
| `internal/cli/agentguide.go` | `my Asana tasks` の文に、並べたタスクも出ることと `local_project_gids` |

## 10. テスト

store は `storefile`、同期は `fakeasana`。

1. 並べた、担当がほかの人のタスク: 期日が変わると `task_changed` が 1 行、もう一度取り込んでも増えない。外したあとは出ない。並べていない他人のタスクは出ない。
2. サブタスク: 並べたタスクの子と孫 (担当がほかの人) の変更が出る。自分を 1 段目と数えて 8 段目の親に並べてあれば出て、9 段目なら出ない。サブタスク自身と親を別の窓口に並べると両方入る。並べたタスクの下へ移ってきた・下から出ていったサブタスクも 1 行出て、項目が付く。窓口 A の下から B の下へ移ると両方入る。
3. 複数の窓口: 全部が gid の順で入る。行のあとに外しても、行は変わらない。
4. 記録しないもの: 自分のコメントの跳ね返り (他人のタスクで `modified_at` が送信の 2 分後ちょうどまで。超えれば `other` が出る。自分のタスクは今のまま)、手元に無かった他人のタスク、初めての同期、初期化のあとの同期、`PruneTasks`、片付けのあとの `refetchLinks`。
5. 並べた直後: 手元が古ければ 1 行、新しければ 0 行。並べたことで初めて同期するプロジェクトのほかのタスクは 0 行。
6. `task_removed`: Events で 404 になった並べたタスクが 1 行、次の同期で増えない。`write_dropped` に付く。
7. 不変条件: 担当が自分でない行には必ず `local_project_gids` がある (変わり方を組み合わせて確かめる)。未送信の `set_parent` で並べていない親の下へ移し、取った親は並べてある場合は、行ができない。
8. 手元の動き: 並べたタスクの子・孫・会話・`delete_task`・`delete_anchored`・`sent` (並べたタスクの下に上げた)・承認の 4 種・初期化で消える承認に付く。`link_task`・`unlink_task`・`move_link` とローカルのプロジェクトの中のタスクには付かない。キャッシュに無い並べたタスクの会話にも付く。
9. 絞り込み: CLI・MCP・`watch` を窓口の gid と名前で。`list_task_changes` が `desk:` を受け (今は断るテスト `TestAttackProjectsNarrowsAndNoLeak`・`TestAttackProjectsArgument` を直す。後者は `ten` を `list_local_activity` だけにしている分岐と注釈を消し、両方で通す)、`next_after` は捨てた行も越える。フックは許さない。
10. 移行 46: 前からある行は項目なしで読める。無いときは JSON に項目が出ない。アカウントが変わると空になる。
11. 漏れ: 並べたタスクを変えて送る同期で、偽の Asana に届いた要求のどこにも `desk:` が無い。
12. 重さ: 参照が無いとき、足すのはトランザクションごとの `EXISTS` だけ (問い合わせの数を数える)。`TestToolListBudget` は上限のまま通る。

# 設計: 返事待ちの印 (Issue #282)

背景は #278 の 6。エージェントがローカルの会話で人に聞いたことに、人がまだ返事していないものを、TUI・CLI・MCP で同じ決まりで示す。

## 1. 用語

- **会話**: `desk_comments` の行。`task_gid` が `desk:` のもの (ローカルのタスクの会話) と、Asana のタスクの gid のもの (Asana のタスクに付けたローカルの会話、#151。以下「スレッド」)。
- **人**: 書き手が `tui`・`cli`。**AI**: `desk.IsAI` が真 (`cli:agent`・`mcp`・`mcp:<名前>`)。

## 2. 返事待ちの決まり

タスク T が返事待ち ⇔ 次のすべてを満たす。

1. T の会話のうち、**数える発言**の最後 (`created_at` の新しい順、同じなら `rowid` の大きい順) の書き手が AI。
2. T がまだ完了していない。ローカルのタスクは `desk_tasks.completed = 0` で、一覧に出るもの (`deskTaskShown`: 上げた・消したものでない)。スレッドは、キャッシュにある Asana のタスク (`tasks.gid`) で `completed = 0`。
3. スレッドは、キャッシュに無い (「⌂ 置き場所が見つからない」) なら返事待ちにしない。

**数える発言**: 次のどれにも当たらない発言。

- `created_by = 'system'`。
- `source_by <> ''` (Asana から写した発言。写した人の名前で `created_by` が入るので除く。`desk_copy.go`)。
- ローカルのタスクの発言で、`created_at` がそのタスクの `created_at` と同じもの。写す・戻すは、タスクと発言を 1 つのトランザクションで同じ時刻 (`w.at`) に書くので、これで写した発言を外せる。`source_by` は、移行 35 より前に写したものと、Asana の書き手の名前が空のもの (`desk_copy.go` の `copyComments`) で `''` のままのため、`source_by` だけでは外しきれない。ふつうの書き込みでタスクと発言が同じ時刻になることは無い (別のトランザクションで、それぞれ `now` を取る)。

**数える書き手** (承認のときに足した決まり): スレッドの発言は、Asana に送ったとき、送った人で数える。

- 人が確かめて送ったもの (`DeskSendComment` で `in.Auto` が偽。送った記録 (`item_links` の `'sent'` 行) の `sent_values` の `by` が人) は、`sending`・`done`・`maybe` (送り中・送った・Asana にあるかもしれない) のあいだ、**人の発言**として数える。人が確かめて送ったのは、AI の問いを受け取ったしるしのため。
- エージェントがひとりで送ったもの (`Auto`、`by` が AI) は、元のとおり AI の発言として数える。
- 送るのを取りやめて戻った (`returned`) ものは、元の書き手 (`created_by`) で数える。
- 並べる順番は発言の `created_at` のまま (送った時刻ではない)。

SQL は「`sent` 行が `sending`・`done`・`maybe` で `by` が空でなければ `by`、そうでなければ `created_by`」を数える書き手として返し、Go はそれを `AwaitsReply` に渡す。`awaiting_reply_by` もこの書き手。

- 人が返事する (会話に書く) と、最後の数える発言が人になり、外れる。
- AI の発言を消すと、その前の発言で決め直す (状態を持たないので、読むたびに求める)。
- 発言を直しても (`comment edit`)、書いた時刻と書き手は変わらないので、返事待ちは変わらない。
- 「⌂ 会話」のメモのタスク (`memo_for`) も、ほかのローカルのタスクと同じに扱う。
- タスクを開いただけでは外れない (決めること 2)。
- Asana のタスクの印は、そのタスク自身のスレッドだけを見る。下に付けたローカルのサブタスクの会話は、そのサブタスク (ローカルのタスク) の返事待ちとして別に数える。

### 2.1 AI のメモで印が埋まらないように

エージェントは、調べたことのメモを会話に書くことがある (docs/agents.md の「ローカルに置く」)。この決まりのままでは、メモを書いたタスクもすべて返事待ちになる。そこで、エージェントへの案内 (`internal/cli/agentguide.go`・MCP の instructions・`add_comment` の説明・docs/agents.md) を次のように決める。

- 会話に書くのは、人に聞く・知らせるとき。返事が要らないメモは、ローカルのタスクの説明 (`notes`) に書く (ローカルのタスクならそのタスク、Asana のタスクなら付けたローカルのサブタスク。Asana のタスクの説明はほかの人に見えるので書かない)。
- 聞いたものに返事が来たかは `list_tasks {awaiting_reply: true}` で確かめる。

それでも残る「返事の要らない AI の発言」は、人が完了するか、短く返事して外す。外す操作を足すかは決めること 2。

決まりは `internal/domain/desk` に 1 つだけ置く:

```go
// CountsForReply: 返事待ちを決めるときに数える発言か。copied は「タスクと同じ時刻」。
func CountsForReply(createdBy, sourceBy string, copied bool) bool // sourceBy == "" && createdBy != BySystem && !copied
// AwaitsReply: 数える発言の最後の書き手が by のとき、返事待ちか。
func AwaitsReply(lastBy string) bool // IsAI(lastBy)
```

SQL は「数える発言の最後」だけを選び (`CountsForReply` の条件を SQL に書く。表で突き合わせるテストを置く)、AI かどうかは Go で `AwaitsReply` が決める。

## 3. タスクの changed_by は変えない

Issue の「会話に書いても `changed_by` が変わらない」は、印が出ない理由として書かれている。直し方は 2 つあった。

- (A) 会話に書いたら、タスクの `changed_by`・`changed_at` を書き手と時刻にする。
- (B) タスクはそのままにして、返事待ちを会話から求める。

(B) にする。

- (A) では、人の返事も `changed_by` を `tui` にするだけで、「AI が聞いて、人がまだ返事していない」は分からない。結局、会話の最後の書き手を読む必要がある。
- (A) は `--modified-within`・`modified_at` の並べ替え・一覧の `AI·2分` (タスクの中身を変えた人) の意味を変える。会話だけで「AI がタスクを変えた」と出るのは誤り。
- (B) は書き込みを 1 つも変えないので、エディタの上書きの確かめ (`desk-overwritten.jsonl` を書く判断) にも触らない。

## 4. TUI

### 4.1 一覧の行

ローカルのタスク (返事待ち) の右は、タスクの `AI·2分` の代わりに `? AI·2分` を出す。時刻は**最後の AI の発言**のもの。いつも `local` の色 (青) で出す (10 分を過ぎても薄くしない)。

```
 ⌂ 作業メモ — Asana には送りません (4)
 ☐ API の移行案                                ? AI·2分
 ☐ #123 を直す手順                               AI·45分
 ☐ 再現テストを書く                           ? AI·昨日
 ☑ 古い質問 (完了)                                        ← 完了は出さない
```

一覧の内側が 40 桁未満で右の列を出さないときは、名前のあとに ` ?` だけを足す (今の `Asana にあるか確かめ中` と同じ回し方)。列 (#271 の `"`) を出しているときも、名前のあとに ` ?` を足す。

Asana のタスクの行 (スレッドが返事待ち) は、`⌂` の印に `?` を挟み、時刻を最後の AI の発言にする:

```
 ☐ #124 画像の遅延読み込み       ⌂ 会話 3 ? AI·2分       12/20
 ☐ #125 ログインの不具合         ⌂ 2/4 ? AI·10分         12/21
 ☐ #126 文言の見直し             ⌂ 会話 2 AI·1時間       12/22   ← 返事待ちでない (今のまま)
```

印は `?` (ASCII、1 桁) にする (決めること 1)。今ある印 (`⏳` 承認待ち・`✉` 受信トレイ・`↑` 未送信) と重ならず、幅の数え違いが起きない。

### 4.2 サイドバー

「⌂ ローカル」の節の「⌂ ローカルの動き」のすぐ下に、「⌂ 返事待ち N」を置く。

```
 ⌂ ローカル
 ⌂ ローカルの動き  3
 ⌂ 返事待ち        2      ← N は local の色。0 のときは数を出さない
 ⌂ 進み具合        4
 ⌂ 作業メモ        7
 Asana
 ...
```

- 節があるとき (ローカルのデータがあるとき) はいつも出す。数が 0 になっても行は消さない (2 秒ごとの読み直しで行が出たり消えたりして、カーソルの下がずれないように)。
- N は返事待ちのタスクの数 (ローカルのタスクとスレッドの合計)。開いても減らない。
- 2 秒ごとの読み直し (今の desk の版数を見るもの) と、同期で一覧を読み直したとき (`AnchorSummaries` を読み直すのと同じ時) に数え直す。スレッドの Asana のタスクが同期で完了しても desk の版数は変わらないので、後者が要る (実装で、同期のあとに `m.desk.anchors` と同じく読み直されることを確かめる)。

### 4.3 「⌂ 返事待ち」の一覧

選ぶと、返事待ちのタスクを、**最後の AI の発言の新しい順**に並べる。各タスクの下に、その発言の 1 行目を薄い字で出す (「⌂ 進み具合」の 2 行の形と同じ。`desk.OneLine` を通し、`│` を外す)。

```
 ⌂ 返事待ち (2)
 ? API の移行案                 ⌂ 作業メモ            AI claude-code·2分
     │ 移行は 2 段に分けますか? それとも 1 回で…
 ? #124 画像の遅延読み込み      Webサイト改修 ⌂ 会話  AI claude-code·1時間
     │ 遅延の閾値を 200px にしてよいですか?
```

- 右は書き手 (`format.ThreadWho` のまま。`AI` を前に付けるので、`あなた` を名乗る MCP クライアントも人に見えない) と時刻。
- `enter`: ローカルのタスクはその詳細を開く。スレッドは Asana のタスクの `;` の画面 (ローカルの会話) を開く。
- 返事したら、2 秒以内の読み直しで一覧から外れる。今いる行が外れたら、カーソルは同じ位置の次の行へ。
- 無いとき: 「返事待ちはありません」。
- このリストでは、タスクの操作 (`x`・`e` など) は出さない (`deskList()` に足す)。`enter` で開いた先で操作する。

### 4.4 詳細

ローカルのタスクの詳細で、会話の見出しの右に「? 返事待ち — c で返事」を `local` の色で出す。スレッドの詳細の「⌂ ローカルの会話」の見出しも同じ (返事のキーは `;`)。

## 5. CLI・MCP

### 5.1 行の項目

`readmodel.TaskSummary` に 2 つ足す:

```go
AwaitingReply   bool   `json:"awaiting_reply,omitempty"`    // 2 章の返事待ち
AwaitingReplyAt string `json:"awaiting_reply_at,omitempty"` // 最後の AI の発言の時刻 (RFC 3339)
AwaitingReplyBy string `json:"awaiting_reply_by,omitempty"` // その書き手 (mcp:claude-code、cli:agent)
```

- 付くのは、一覧の読み出し (`ListTasksNoted`) を通る行 (`task list`・`list_tasks`・`task search`・`search_tasks`) と、`task show --json`・`get_task`。ローカルのタスクにも、スレッドのある Asana のタスクにも付く。`include_subtasks` のサブタスクの行 (`ListTasksTree`) には付けない。
- 返事待ちでないときは出さない (`omitempty`。ほかの行の大きさを増やさない)。
- `--redact` でも残す (書き手はエージェントの名乗りで、人の名前ではない)。
- エージェントは `awaiting_reply_by` で、自分の聞いたものだけを選べる (`get_task` を行ごとに呼ばなくてよい)。値は 64 文字で切り、`desk.OneLine` を通す。

### 5.2 絞り込み

CLI `asagao task list --awaiting-reply`、MCP `list_tasks {awaiting_reply: true}`。

- 返事待ちのタスクだけを返す。並びは**最後の AI の発言の新しい順**。
- `where` を渡さないときは `asana` と `local` の両方 (`WhereWritable`) を読む。CLI は `--where` の既定値が `asana` なので、`cmd.Flags().Changed("where")` で渡したかを見分ける。担当者を渡さないときは担当者で絞らない。今の `AssigneeDefaulted` はローカルの側だけで外しているので、`AwaitingReply` のときは Asana の側でも外す。スレッドは自分のタスクに限らないため。
- `limit` は、並べ替えたあとに切る。`AwaitingReply` のときは store を `Limit` 0 で読み (`GIDs` で件数が限られる)、2 つの置き場所の行を合わせて `At` の新しい順に並べてから `limit` で切る。
- `--modified-within` (`modified_within_days`) とは一緒に使えない (「返事待ちは会話の時刻で並ぶので、--modified-within とは一緒に使えません」で断る)。会話に書いてもタスクの `changed_at` は変わらず (3 章)、並びもぶつかるため。
- `where: github` だけのときは、「返事待ちはローカルの会話だけで分かります」で断る。
- `project`・`section`・`completion`・`due_*`・`limit`・`field`・`tag` は、ほかの絞り込みと同じく AND で効く。`completion: completed`/`all` を渡しても、完了したタスクは 2 章で返事待ちでないので出ない (エラーにはしない)。
- `view`・`group_by`・`include_subtasks` とは一緒に使えない (それぞれ今の「一緒に使えない」の文言で断る)。

### 5.3 求め方 (一覧の速さ)

store に 1 つの読み出しを足す:

```go
// DeskAwaitingReplies: 返事待ちのタスク (ローカルのタスクとスレッド) を、最後の AI の発言の新しい順に。
func (s *Store) DeskAwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error)

type AwaitingReply struct {
    TaskGID string // desk:… か Asana の gid
    At      string // 最後の AI の発言の created_at
    By      string // その書き手
    Text    string // その発言の先頭 (anchorLastTextMax と同じ 400 字まで)
}
```

SQL は、**未完了の候補**から始めて、候補ごとに索引 `desk_comments_task(task_gid, created_at)` で「数える発言の最後」を 1 行だけ引く。候補は 2 つ:

- ローカルのタスク: `desk_tasks t` で `t.completed = 0 AND <deskTaskShown>`。
- スレッド: `desk_anchors a` (`kind` がタスク) ⋈ `tasks k ON k.gid = a.gid` で `k.completed = 0 AND k.gid NOT IN <deletedTasks>` (削除を積んだタスクは一覧に出ないので外す。サイドバーの数と一覧を合わせる)。

```sql
WITH cand(gid, born) AS (
  SELECT t.gid, t.created_at FROM desk_tasks t WHERE t.completed = 0 AND <deskTaskShown>
  UNION ALL
  SELECT a.gid, '' FROM desk_anchors a JOIN tasks k ON k.gid = a.gid
   WHERE a.kind = ? AND k.completed = 0 AND k.gid NOT IN <deletedTasks>),
last AS (
  SELECT cand.gid,
         (SELECT c.rowid FROM desk_comments c
           WHERE c.task_gid = cand.gid AND c.source_by = '' AND c.created_by <> ? AND c.created_at <> cand.born
           ORDER BY c.created_at DESC, c.rowid DESC LIMIT 1) AS rid
  FROM cand)
SELECT c.task_gid, c.created_at, <数える書き手 (2 章)>, substr(c.text_md, 1, 400)
FROM last JOIN desk_comments c ON c.rowid = last.rid
```

結果の行を Go で `desk.AwaitsReply(By)` で選び、`At` の新しい順に並べる。

- 手間は「未完了の候補の数 × 索引の 1 回の引き」。完了したタスク・上げたタスクの会話がたまっても重くならない (`SELECT DISTINCT task_gid FROM desk_comments` は索引をまるごと読むので使わない)。未完了の候補が 1,000 件で数 ms を見込む。
- 一覧の読み出し (`app.Query.ListTasksNoted`) は、この結果を **1 回だけ**読み、`map[gid]AwaitingReply` で行に付ける。行ごとに SQL を足さない。
- 絞り込みは、
  - ローカルのタスク: `TaskFilter.GIDs` に返事待ちのローカルの gid を渡す (今の `GIDs` の仕組み。空なら何も返さない)。
  - Asana のタスク: 同じく返事待ちのスレッドの gid を `GIDs` に渡す。
  - `GIDs` がすでにある (検索の結果など) ときは、その積にする。
  - 返事待ちが 0 件 (積が空) のときは、`GIDs` を nil でなく `[]string{}` にする (nil は「絞らない」になる)。
- `TaskFilter` に `AwaitingReply bool` を足すが、JSON には出さない (`json:"-"`。ビューに保存しない)。
- TUI は、サイドバーの数・「⌂ 返事待ち」の一覧・行の印の 3 つを、desk の版数が変わったときの 1 回の `DeskAwaitingReplies` から作る (今の `AnchorSummaries` を読む時と同じ時)。
- `get_task`・`task show` は、1 件なので同じ条件をその gid だけで引く (`DeskAwaitingReplyOf(ctx, gid)`)。
- `DeskAnchorSummary` に `AwaitingReply bool`・`AwaitingAt string` を足し、`deskAnchorSummaries` は `DeskAwaitingReplies` の結果から付ける (決まりを 2 か所に書かない)。

### 5.4 書き手の詐称

- 印は書き手の名乗り (`created_by`) で決まる。名乗りは証しではない (#278 の 1、docs/local.md)。
- MCP の書き手はいつも `mcp` か `mcp:<名前>` (`ByMCPClient` が前に付ける) で、クライアントが `tui`・`cli` を名乗る道は無い。MCP の**発言**で返事待ちが外れることは無い。
- ただし、MCP からでも次の操作では外れる (または戻る)。どれも今ある権限のままで、この変更では狭めない。
  - タスクを完了する。
  - 自分の発言 (AI の発言) を消す。
  - ローカルのタスクの、人の返事を消す (返事待ちに戻る。`desk:` のタスクの発言は、書いた人を確かめずに消せる)。
- CLI の `cli:agent` は環境変数 (CLAUDECODE など) で決めるので、それを外して動かしたエージェントは `cli` (人) になり、返事待ちを外せる。これは今の「⌂ ローカルの動き」の未読や `AI·2分` と同じ限界で、この変更では扱わない (起きても、印が早く消えるだけで、データは変わらない)。
- `awaiting_reply_at` と本文の先頭は、もう store にあるもの (TUI で出しているもの) を出すだけ。画面には `desk.OneLine` (端末の制御文字・改行を外す) を通す。CLI の文字の出力は今の writer (termsafe) を通る。

## 6. 文言 (i18n)

| 鍵 | 日本語 | 英語 |
|---|---|---|
| `tAwaitingScope` | 返事待ち | Awaiting reply |
| `tAwaitingNone` | 返事待ちはありません | Nothing awaits your reply |
| `tAwaitingHead` | ? 返事待ち — %s で返事 | ? Awaiting reply — %s to reply |
| `tAwaitingGitHub` | 返事待ちはローカルの会話だけで分かります | awaiting reply is known only from local conversations |
| `tAwaitingModified` | 返事待ちは会話の時刻で並ぶので、--modified-within とは一緒に使えません | --awaiting-reply cannot be used with --modified-within |
| CLI の `--awaiting-reply` の説明 | Tasks whose local conversation ends with an agent's comment and no reply after it, newest first | (英語のみ) |

## 7. 文書

- `docs/local.md`: 印の表に `? AI·2分` と `⌂ 会話 3 ? AI·2分`、「返事待ち」の節 (決まり・外れ方・サイドバー)。
- `docs/tui.md`: 一覧の印の表、サイドバーの「⌂ 返事待ち」。
- `docs/cli.md`: `task list --awaiting-reply`、`awaiting_reply`・`awaiting_reply_at`。
- `docs/mcp.md`: `list_tasks` の `awaiting_reply`、行の項目。
- `docs/agents.md`: 2.1 の案内 (会話は人に聞くとき、メモは説明に。`list_tasks {awaiting_reply: true}` と `awaiting_reply_by` で自分の聞いたものの返事を確かめる)。
- 英語版 (`docs/en/` の同じファイル)。
- `internal/cli/agentguide.go`・`internal/mcpserver/server.go` の instructions・`add_comment` の説明に、2.1 の案内を 1 行。

## 8. テスト

1. 決まり (store): AI → 返事待ち。AI → 人 → 外れる。人 → AI → 返事待ち。AI の発言を消す → 前の発言で決め直す。`system` と写した発言 (`source_by` あり、Asana の書き手の名前が空で `source_by` が空の写し、タスクと同じ時刻の発言) は数えない。同じ `created_at` は `rowid` で決める。スレッドの AI の発言を人が確かめて送ると外れ (送り中・送った・あるかもしれない)、エージェントがひとりで送っても外れず、取りやめて戻るとまた返事待ちになる。
2. 完了したタスク・上げたタスク・消したタスク・削除を積んだ Asana のタスク・キャッシュに無いスレッドは返事待ちにしない。完了を戻すと返事待ちに戻る。
3. `CountsForReply` の SQL と Go の突き合わせ (書き手の表)。
4. 速さ: 会話のあるタスク 2,000 件・発言 20,000 件で `DeskAwaitingReplies` の `EXPLAIN QUERY PLAN` が `desk_comments_task` を引き (SEARCH)、`desk_comments` を SCAN しない (時間では測らない)。
5. app: `--awaiting-reply` の既定の `where` (CLI は `--where` を渡したかで分ける) と、両方の置き場所の担当者、`GIDs` との積、0 件で空を返すこと、`where: github`・`view`・`group_by`・`include_subtasks`・`--modified-within` との断り、`limit` が件数より小さく両方の置き場所が混ざるときの並びと中身。
6. CLI・MCP: 行の `awaiting_reply`・`awaiting_reply_at`・`awaiting_reply_by`、`get_task`、検索の行、返事待ちでない行とサブタスクの行に項目が無いこと。
7. TUI: 行の `? AI·2分` (広い・狭い・列あり)、Asana のタスクの行の `⌂ 会話 3 ? AI·2分`、サイドバーの「⌂ 返事待ち N」(0 でも行がある)、一覧の並びと `enter`、返事したあと外れること。
8. MCP の書き手が `tui` を名乗れないこと (`ByMCPClient("tui")` は `mcp:tui`)。

## 決めること

1. **印の形**: `?` (勧め) / `返事待ち` の文字 / `💬`。
2. **開いただけで消すか**: 消さない (勧め。返事・完了・AI の発言を消す、で外れる。AI のメモは 2.1 の案内で減らす) / 開いたら消す (タスクごとの「見た時刻」を持つ表が要る) / 「返事しない」の操作で消す (同じく表が要る。AI のメモが多いときに効く)。
3. **スレッドも同じ `awaiting_reply` で扱うか**: 扱う (勧め) / ローカルのタスクだけ。
4. **一覧の置き場所**: サイドバーの「⌂ 返事待ち」の一覧 (勧め) / 数だけ / ビューの条件 (ローカルのプロジェクトにはビューが無いので、#278 の 5 が先に要る)。
- 決めたこと: 完了したタスクは数えない (完了で質問を閉じる)。

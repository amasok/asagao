# 設計 (段 2): Asana の分と取り込みの錠の見直し (Issue #279)

段 1 は `design.md`。ここは、自分の Asana のタスクの変更・取りやめになった書き込みを記録して流すことと、取り込むだけの同期の錠の見直し (結論は今のまま。5 章)。

## 1. 決めたこと

| 問い | 決めたこと (ユーザーの確認待ちは「決めること n」) | 理由 |
|---|---|---|
| 「自分のタスク」 | 担当が自分のタスク。変わる**前か後**のどちらかで自分なら記録する (決めること 1) | 外されたことも知りたい。フォロワーはキャッシュに無い |
| 記録の場所 | 新しい表 `asana_changes` (移行)。`desk_activity` に混ぜない | ローカルの 500 行を Asana の変更で押し出さない。TUI の「⌂ ローカルの動き」も変えない |
| 記録する時 | **同期の取り込み (`Puller.run`) で手元の行が変わったときだけ**。送信のあとの読み直し (`Pusher.refresh`)・検索・開いたときの 1 件の取得 (`FetchDetails`)・プロジェクトを開いた時の取得 (`OpenProject`)・完了済みの取り込み (`FetchCompleted`) では記録しない | 自分の送信の跳ね返りを出さない。「同期で分かった変化」に絞る。漏れる場合は文書に書く (3.3) |
| 大量の記録を防ぐ | 初めての同期 (`last_sync_at` が無い) は記録しない。`task_added` は、Asana の `modified_at` が前の同期 (`last_sync_at` − 余裕) より後のものだけ。`task_changed` は実際に差があるものだけ (変わらない行は書かない、#223) | 移動・タグの変更は Asana の `modified_at` を動かさないので、`task_changed` を時刻で絞ると漏れる |
| 自分のコメントの跳ね返り | 送ったタスクに手元の時刻 `local_sent_at` を付け、その後の取り込みで `modified_at` だけが動いた (`other` だけ) なら記録しない (3 章) | コメントは Asana の `modified_at` を動かすが、送信はタスクを読み直さない |
| 取りやめた書き込み | 同じ表に `op: "write_dropped"`。Asana の分だけ (GitHub の分・初期化・アカウントの変更で一度に捨てたものは除く) (決めること 3) | 1 つの番号で読める。理由の文は出さず、`discard_id` で `outbox discarded` を引ける |
| 取り込みの錠 | **今のまま** (取り込むだけの同期も送信の錠を持つ)。`--sync` の最短を 5 分にし、送信が遅れうることを文書に書く (決めること 2。分ける案は 5.3) | 分けると、並んだ送信の結果を取り込みが古い版で戻す所が多く (5.3)、守りが大きくなる |
| 外から読む | CLI `asagao task changes` と MCP `list_task_changes` (決めること 4) | TUI・CLI・MCP をそろえる。`watch` は CLI のプロセスだけ |

## 2. 表 `asana_changes` (移行)

```sql
CREATE TABLE asana_changes (
	id           INTEGER PRIMARY KEY AUTOINCREMENT, -- seq (消しても番号を使い回さない)
	at           TEXT NOT NULL,                     -- 記録した時刻 (手元の時計、RFC3339Nano UTC)
	op           TEXT NOT NULL,                     -- 3 章
	task_gid     TEXT NOT NULL DEFAULT '',
	project_gids TEXT NOT NULL DEFAULT '[]',        -- JSON の配列 (記録した時の所属)
	changed      TEXT NOT NULL DEFAULT '[]',        -- JSON の配列 (変わった項目の名前、3 章)
	modified_at  TEXT NOT NULL DEFAULT '',          -- Asana の modified_at
	place        TEXT NOT NULL DEFAULT 'asana',     -- write_dropped: 'asana' か 'github'
	write_kind   TEXT NOT NULL DEFAULT '',          -- write_dropped: outbox の種類
	discard_id   INTEGER NOT NULL DEFAULT 0         -- write_dropped: discarded_changes.id
);
```

- 残すのは新しい 1000 行。古い行は記録するトランザクションで、古い順に続けて消す (残す例外は無い)。読んでいない行が消えたかは `after < MIN(id) - 1` で分かるので、鍵は持たない (`sync_state` は初期化で消えるため、置かない)。
- `AUTOINCREMENT` なので、番号は戻らない。初期化 (`store.Reset`) はこの表を消さない。
- **アカウントが変わったとき** (`SetMeGID` で前と違う me を書くとき) は、この表の行を全部消す (番号は続く。消した分は `gap` になる)。前のアカウントのタスクの gid を、次のアカウントのエージェントに見せない。アカウントを変えるには初期化が要り、初期化は `sync_state` (me の置き場所) を消すので、表の行がどのアカウントのものかは別の表 `asana_changes_meta` (`key = 'me'`。初期化で消さない) に持ち、`SetMeGID` はそれと比べる (実装で足した)。
- 移行で `tasks` に 2 つの列を足す: `local_sent_at` (このタスクへの送信を記録した手元の時刻。`CompleteOp`・`CompleteComment`・`CompleteCreate` と同じトランザクションで書く)、`pulled_at` (同期の取り込みがこの行を書いた手元の時刻)。
- 名前・本文・理由の文 (Asana から来た文字列) は持たない。`changed` は 3 章の決まった名前だけ。

## 3. 記録する行

| `op` | いつ | 主な項目 |
|---|---|---|
| `task_added` | 手元に無かったタスクを取り込み、担当が自分 | `task_gid`・`project_gids`・`modified_at` |
| `task_changed` | 手元のタスクの行・所属・タグ・カスタムフィールドが変わり、担当が前か後で自分 | 上と `changed` |
| `task_removed` | 担当が自分のタスクを、Asana が「無い・見せない」と答えて手元から消した (`DeleteGoneTasks`) | `task_gid` |
| `write_dropped` | Asana への書き込みが取りやめになった (`recordDiscard`。`Discard.IsReset` のもの・GitHub の分・アカウントの変更で一度に捨てたものは除く) | `task_gid`・`write_kind`・`discard_id` |

- 全件の取り直しの片付け (`PruneTasks`) は記録しない。保つ期間を過ぎた完了済みのタスクも消すので、「消えた」の意味が違う。そのため、同期しないプロジェクトのタスクで担当を外されたことは、出てこない (3.3)。

- `changed` の名前: `name`・`notes`・`completed`・`assignee`・`due`(`due_on`/`due_at`)・`start_on`・`resource_subtype`・`parent`・`projects` (所属・セクション)・`tags`・`custom_fields`・`other` (`modified_at` だけが動いた。コメント・添付などは Asana の `modified_at` を動かすが、手元の列は変わらない)。
- **比べ方**: `upsertTaskTx` の前に今の行 (未送信の手元の変更を含んだもの) を読み、`upsertTaskTx` のあと (未送信の変更を当て直したあと) の行と比べる。未送信の手元の変更があるだけでは「変わった」にならない。変わらない行は今も書かない (#223) ので、比べるのは書いた行だけ。
- **担当**: 「自分」は `sync_state` の me の gid。前の行の `assignee_gid` か、あとの行のどちらかが自分なら記録する。
- 比べる項目は 3 章の名前のものだけ。フォロワー・いいね・承認の状態・依存・`num_subtasks` は比べない (`changed` に出さない)。一部だけ取ったタスク (`Task.Partial`・カスタムタイプを取らない取り方) は、取らなかった項目を比べない。
- 前の行を読むのは、取り込んだ版か手元の行の担当が自分のときだけ (全件の取り直しを重くしない)。
- **大量を防ぐ** (1 章): `last_sync_at` が無い (初めて・初期化のあと) ときは記録しない。`task_added` は Asana の `modified_at` が `last_sync_at − modifiedSinceMargin` より後のときだけ。
- **自分の送信の跳ね返り**: 変わったのが `other` だけ (`modified_at` だけ) で、`local_sent_at` が `pulled_at` より新しい (前の取り込みのあとに自分が送った) なら記録しない。同じ間にほかの人がコメントしても出ない (文書に書く)。送信の読み直し (`Pusher.refresh`) が失敗して、送った項目がそのまま差として出るのは記録する (まれ)。

### 3.1 `watch` の行

```jsonl
{"source":"asana","seq":17,"at":"2026-12-16T09:05:01Z","op":"task_changed","task_gid":"1209876543210","project_gids":["1208000000000001"],"changed":["due","completed"],"modified_at":"2026-12-16T09:03:12.456Z"}
{"source":"asana","seq":18,"at":"2026-12-16T09:05:01Z","op":"task_added","task_gid":"1209876543299","project_gids":[],"modified_at":"2026-12-16T09:04:00Z"}
{"source":"asana","seq":19,"at":"2026-12-16T09:10:00Z","op":"write_dropped","task_gid":"1209876543210","write_kind":"update_task","discard_id":42}
{"source":"asana","op":"gap","at":"2026-12-16T12:00:00Z","after":3}
```

- Asana の行に `by` は無い (誰が変えたかは取り込みでは分からない)。中身は `asagao task show <gid> --json`、取りやめの理由は `asagao outbox discarded --json` の `id` で読む。
- `--source local|asana` で片方だけ出す (既定は両方)。`--state` は `{"local": 1045, "asana": 19}`。`--after` はローカルだけ。Asana の始めを決めるのは `--after-asana <seq>` (`--state` と一緒なら `asana` だけを置き換える。段 1 の `--after` と同じ)。
- 行は段 1 と同じく `termsafe.JSON` を通して書く。
- 並び: 1 回の読みの中では、ローカル・Asana の順に、それぞれ古い順。出所をまたいだ時刻の順は保証しない (`at` で並べ直せる)。

### 3.2 待ち方

- 2 秒ごとに `desk_meta.rev` と `SELECT MAX(id) FROM asana_changes` を読み、どちらかが変わったら、その出所だけを読む (段 1 の 5 章と同じ。1 回 500 行まで、`has_more` を読み続ける)。
- 記録するのは誰の同期でもよい (TUI の 5 分ごとの同期・`asagao sync`・MCP の `sync`)。TUI を開いていなければ、`--sync` を付ける。

### 3.3 漏れる場合 (docs/sync.md に書く)

- 同期より先に、開いた時の取得・検索・送信の読み直しがほかの人の変更を手元に入れると、同期では差が無く、記録されない。
- 同期しないプロジェクトのタスクで担当を外されたことは出ない (My Tasks は担当が自分のものだけを取るため)。
- 自分が送った直後のコメントと同じ間のほかの人のコメントは出ない (3 章)。

## 4. `watch --sync <dur>`

- `--sync 5m` で、取り込むだけの同期 (#272 の `PullOnly`) を起動時と 5 分ごとに回す。`5m`〜`24h` (TUI の同期と同じ間が最短。錠を今のまま持つので、短くすると送信の遅れが増える。決めること 2)。付けなければ同期しない (段 1 と同じ、Asana につながない)。
- 同期の結果は出力しない。失敗は標準エラーに 1 行 (`--jsonl` でも標準エラー)。オフライン・ログアウト・ほかが同期中 (`ErrPushBusy`) は、その回を飛ばして次の間に試す。アカウントが変わった (`ErrAccountChanged`) ときはコード 1 で終わる (同期は何もしない作り、#272)。
- 同期の間も、2 秒ごとのローカルの読みは止めない (同期は別の goroutine。終わるまで次の同期は始めない)。
- `SIGINT` で、同期の途中なら context を止めて終わる (同期は途中で止めてもキャッシュを壊さない作り。sync-pull の「途中で失敗しても」)。

## 5. 取り込むだけの同期の錠

### 5.1 今

`Puller.run` は、取り込むだけでも、初めから終わりまで送信の錠 (`<store>.push.lock`) を持つ。持つ理由はコメントのとおり 2 つ: (a) 送信と取り込みの間に別のプロセスが送らない、(b) 送ってから取り込むまでの間に初期化 (`store.Reset`) が入らない。取り込むだけなら (a) の「自分の送信」は無いが、ほかのプロセスの送信 (`Push`) は `ErrPushBusy` で後回しになる (TUI は 5 秒〜1 分あとに再試行)。

### 5.2 決めたこと: 錠は今のまま (決めること 2 の B)

- 取り込むだけの同期は、今のまま送信の錠を持つ。`watch --sync` の最短は 5 分 (TUI の同期と同じ間)。
- 送信が `ErrPushBusy` になると、TUI は 5 秒〜1 分あとに再試行する。遅れるのは、取り込みが続いている間 (多くは数秒、プロジェクトが多いと数十秒) だけ。`docs/sync.md` に「`watch --sync` を動かしていると、取り込みの間は送信が少し遅れる」と書く。
- MCP の書き込み (送れなければ「次の同期で送る」と答える) は、今と同じ答えになる。データの安全は今と同じ。

### 5.3 選ばなかった案: 取り込みの錠を分ける (決めること 2 の A)

取り込むだけの同期を、送信の錠ではなく取り込みの錠 (`<store>.pull.lock`) にすると、送信は待たない。ただし、並んだ送信の結果を取り込みが前に取った古い版で戻す所が多く、守りが大きくなる。

| 守る所 | 起きること | 要る守り |
|---|---|---|
| 送信の読み直しのあとの上書き | 移動・タグは Asana の `modified_at` を動かさないので、`modified_at` で比べても古い所属を書き戻す | `local_sent_at` が取り込みの開始 (手元の時計) より後の行は、上書きも入れ直しもしない |
| 送信の記録と読み直しの間 | `CompleteOp` で記録を消してから `refresh` する間に古い版が書かれ、当て直す記録も無い | 同上 (`local_sent_at` は記録と同じトランザクションで書く) |
| 送信で消したタスク | 前に取った一覧から入れ直す | 消した gid の墓標 (gid と時刻) を短い間残す |
| 全件の片付け | 送信が作ったタスク・開いた時に入れたタスクを、自分の `keep` に無いとして消す | `pulled_at`・`local_sent_at` が開始より後の行は消さない |
| プロジェクトを開く・完了済みの取り込み | 今は送信の錠で取り込み同士を分けている (`lazy.go` の `OpenProject`・`FetchCompleted`) | これらも取り込みの錠に移す |
| 初期化 | 取り込みの間に消す | 両方の錠を取る |

- 送信と取り込みの錠を両方取る人 (`Run`・初期化) は、送信 → 取り込みの順に取る。`Run` が送信の錠を取ったあと取り込みの錠が取れなければ、送ってから取り込みを飛ばして返す。
- 取り込みの錠が取れないことは、`ErrPushBusy` と同じ「ほかが同期中」として、CLI の `sync`・MCP の `sync`・`mcp --pull-only`・TUI で知らせる。
- 遅れを減らせるのは送信だけで、ふだんの使い方 (TUI 1 つ) では効かない。守りの割に得が小さいので、B を勧める。A を選ぶときは、段 2a の前に 1 つの段を足す。

## 6. 外から読む `task changes`・`list_task_changes`

```
asagao task changes [--after <seq>] [--limit <n>] [--json]
```

- `local activity` と同じ形 (`items` は新しい順・`next_after`・`has_more`・`gap`)。`--since` は無い (`at` は手元の記録の時刻で、`modified_at` とは違うため。最初は引数なしで今の番号を取る)。
- MCP `list_task_changes {after, limit}`: 結果は同じ形。読むだけなので `--read-only` でも出し、`asagao hook allow-local-only` では許さない (Asana のタスクの情報なので)。`toolnames.go`・`--tool-prefix` にも足す。
- 読み出しは `app.Query.AsanaChanges` に 1 つにまとめ、`watch` もこれを使う。

## 7. 層ごとの変え方

- `internal/store/schema.go`: 移行 1 つ (`asana_changes`、`tasks.local_sent_at`・`tasks.pulled_at`)。
- `internal/store/asana_changes.go` (新): 記録 (`noteTaskChange`・`noteDropped`・古い行を消す)、`AsanaChangesAfter` (読み取りのトランザクション、`DeskActivityAfter` と同じ形)。`write.go` の `UpsertTasks` に、記録するかを渡す版 (`UpsertPulledTasks(ctx, tasks, me, since)`)。`discard.go` の `recordDiscard` から `noteDropped` (外すものは 3 章)。`DeleteGoneTasks` から `task_removed`。`outbox_send.go` の `CompleteOp`・`CompleteComment`・`CompleteCreate` で `local_sent_at`。`SetMeGID` で me が変わったら表を空に。
- `internal/sync`: `Puller.run` の中の取り込み (`lazy.go` の `upsert`・`events.go` の `applyEvents`) だけを `UpsertPulledTasks` に。`OpenProject`・`FetchCompleted` も同じ `Puller.upsert` を通るので、記録するかを `pull` (`pl`) に持たせ、`run` が作る `pull` だけ記録する。ポート (`ports.go`) に足す。錠は変えない。
- `internal/app`: `Query.AsanaChanges`・`AsanaChangesInput`・`AsanaChangesPage` (JSON の名前は 3.1)。
- `internal/cli`: `watch.go` に `--sync`・`--source`、`task changes`。`internal/mcpserver`: `list_task_changes`。
- 文書: `docs/sync.md` (記録・漏れる場合・送信の遅れ)・`docs/cli.md`・`docs/mcp.md`・`docs/agents.md` と英語版。

## 8. 安全

- 表に Asana から来た文字列を持たない (gid・時刻・決まった名前・数だけ)。`project_gids` の JSON を読むときも `termsafe.Unmarshal` を通し、出す行は `termsafe.JSON` を通す (GitHub の分は記録しないが、gid の形を当てにしない)。
- 記録は取り込みと同じトランザクション。取り込みが失敗して戻れば、記録も残らない (記録だけ残ることも、変更だけ残ることも無い)。
- 1000 行を超える変更は `gap` で知らせる。1 回の読みは 500 行まで。
- `--read-only` の MCP でも出す: 返すのは `list_tasks` が返す範囲より狭い (gid と項目の名前だけ)。

## 9. 段階

段 2 は 2 つに分け、担当を替える。

- **2a** (store・sync): 移行、記録、跳ね返りの抑え、アカウントの変更で空に、`Query.AsanaChanges`。
- **2b** (入り口・文書): `watch --sync`・`--source`・`--state` の `asana`、`task changes`、`list_task_changes`、文書。

## 10. 受け入れ条件 (段 2 のテスト)

1. 偽 Asana で自分のタスクの期日を変えて取り込むと、`task_changed` (`changed: ["due"]`) が 1 行。もう一度取り込んでも増えない。
2. ほかの人のタスクの変更・未送信の手元の変更だけ・`Pusher.refresh`・`add_comment` を送ったあとの取り込み (`modified_at` だけが動く) では記録しない。担当を自分から外したタスク (同期するプロジェクトのもの) は記録する。
2b. 別のセクションへの移動・タグの変更 (`modified_at` は動かない) は `task_changed` (`projects`・`tags`) として記録する。
3. 初めての同期・`FetchCompleted`・`OpenProject`・全件の取り直しの片付け (`PruneTasks`) では記録しない。`modified_at` が古いタスクの `task_added` も記録しない。
4. 取り込みが途中で失敗すると、そのトランザクションの記録も残らない。
5. 取りやめになった種類の付け替え (`WithdrawMilestone`) で `write_dropped` が 1 行、`discard_id` が `outbox discarded` の `id` と同じ。初期化 (`reset`・`reset_returned`)・GitHub の分・アカウントの変更では記録しない。
6. 1001 行記録したあと古い `after` で読むと `gap: true`。初期化のあとも番号は戻らず、初期化の前に消えていた分も `gap: true`。
7. 別のアカウントで同期すると、表が空になり、古い `after` で読むと `gap: true`。
8. 取り込むだけの同期の錠は今のまま (送信と排他) であることを、今のテストが通ることで確かめる。
9. `watch --sync 5m --once` は 1 回取り込んで、記録を出して終わる。オフラインでは標準エラーに 1 行で、標準出力は汚さない。
10. `list_task_changes` は `--read-only` で出て、`allow-local-only` のフックでは許されない。

# 設計: Asana のタスクをローカルのプロジェクトに参照で並べる (Issue #313)

## 1. 今どうなっているか

| 場所 | 今の振る舞い |
|---|---|
| `internal/store/schema.go` | ローカルの表 (`desk_*`) に、Asana のタスクをローカルのプロジェクトに結ぶ表は無い。最後の移行は 43 |
| `internal/store/desk_anchors.go` の `anchorTask` | Asana のタスクにローカルのものを付けるとき、キャッシュにあるかを確かめ、名前を `desk_anchors` (kind `task`) に残す。キャッシュから消えても最後に見た名前で出せる |
| `internal/app/desk_query.go` の `listNoted` | 絞り込みのプロジェクトが `desk:` なら `where` を `local` にして、ローカルのタスクだけを読む |
| `internal/app/views.go` | ローカルのプロジェクトのビューは `where` を書かず、ローカルのタスクだけを出す |
| `internal/store/write.go` の `PruneTasks` | 全件の同期で取れなかったタスク (同期しないプロジェクトのものを含む) をキャッシュから消す |
| `internal/tui/keymap.go` | `~` は、ローカルのタスクで「上げる」、Asana のタスクで「ローカルに写す・移す」 |

逆の向き (ローカルのタスクを Asana のプロジェクトに置く) は `desk_tasks.project_gid` に Asana の gid を入れ、リストではセクションの中で Asana のタスクの後ろに並べている。今回はその対になる形にする: ローカルのプロジェクトのセクションの中で、ローカルのタスクの後ろに参照を並べる。

## 2. 参照の決まり

### 2.1 並べられるもの

- キャッシュにある Asana のタスク (サブタスク・マイルストーン・承認・完了したものも)。
- 断るもの: ローカルのタスク (`desk:`。ローカルのタスクは `task move` で動かす)、まだ送っていない Asana のタスク (`local:…`。送ってから並べる)、削除を送るのを待っているタスク、GitHub の Item (`gh:`)、キャッシュに無い gid (`search_tasks remote=true` などで先にキャッシュに入れる)。
- 並べ先: store にあり、上げていない (上げている途中でもない) ローカルのプロジェクト。アーカイブしたものにも並べられる (ローカルのタスクと同じ)。

### 2.2 置き方

- セクション: ローカルのプロジェクトのセクションに置く。省くと先頭のセクション。
- 並び: セクションの中で、ローカルのタスクの後ろに、並べた順。並べ替えはしない (やらないこと)。セクションを移すと、そのセクションの最後に付く。
- 同じタスクを、複数のローカルのプロジェクトに並べられる。1 つのローカルのプロジェクトには 1 回だけ (2 回目はセクションを移すだけ。同じセクションなら何もしない)。
- サブタスク: 並べたタスクのサブタスクは、今の Asana のタスクの行と同じく `↳ 3` で畳み、開ける。サブタスクを単独で並べたときは、親の名前を `⊂ 親` で添える (検索と同じ)。
- 上限: 1 つのローカルのプロジェクトに参照 1,000 件、全部で 10,000 件、1 つのタスクを 20 のローカルのプロジェクトまで。
- もう一度並べる: セクションを指定すればそこへ移す。省けば並べ済みなら何もしない (先頭へ動かさない)。MCP の 1 つの配列に同じプロジェクトが 2 回 (プロジェクトとそのセクション、2 つのセクション) 入ればエラー。

### 2.3 スキーマの移行 (44。取り込む順はリーダーが決める)

```sql
CREATE TABLE desk_links (
	task_gid    TEXT NOT NULL,   -- Asana のタスクの gid
	project_gid TEXT NOT NULL,   -- desk: のプロジェクト
	section_gid TEXT NOT NULL,   -- desk: のセクション
	position    INTEGER NOT NULL DEFAULT 0,
	created_at  TEXT NOT NULL DEFAULT '',
	created_by  TEXT NOT NULL DEFAULT '',
	asana_projects TEXT NOT NULL DEFAULT '[]', -- 最後に見た Asana の所属 (7 章)
	checked_at  TEXT NOT NULL DEFAULT '',      -- 見つからないときに最後に取り直した時刻
	PRIMARY KEY (task_gid, project_gid)
);
CREATE INDEX desk_links_place ON desk_links(project_gid, section_gid, position);
```

- 外部キーは持たない (ほかの `desk_*` と同じ)。同期・初期化・アカウントの切り替えは触らない。SQL は store の `desk*.go` だけ (`archtest` の `TestDeskTablesStayInTheStore`)。
- 並べるときに `anchorTask` で `desk_anchors` (kind `task`) に名前を残す。元が見えなくなったときの名前はここから出す。

## 3. 入り口

| 操作 | TUI | CLI | MCP |
|---|---|---|---|
| 並べる | Asana のタスク (印を付けたものも) で `~` →「⌂ ローカルのプロジェクトに並べる」→ プロジェクト → セクション | `task link <gid>... --project <ローカル> [--section <セクション>]` | `update_task` の `add_local_projects` |
| セクションを移す | 参照の行で `m`、ボードで `H`/`L` | `task link <gid> --project <ローカル> --section <セクション>` | `add_local_projects` にセクションの `desk:` の gid |
| 外す | 参照の行で `space Z`、または `~` →「参照を外す」 | `task unlink <gid>... --project <ローカル>` | `update_task` の `remove_local_projects` |
| 見る | ローカルのプロジェクトを開く | `task list --project <ローカル>` | `list_tasks` の `project` |

名前は Issue の例のとおりにする (`task link`/`unlink`、`add_local_projects`/`remove_local_projects`)。`pr link` (PR を結ぶ) とは親のコマンドが違うので紛れない。

### 3.1 CLI

- `task link` の `<gid>` は 50 個まで。1 つでも並べられなければ何もしない (理由を gid ごとに出す)。`--project` はローカルのプロジェクトだけを探す (名前か `desk:`。Asana のプロジェクトの名前と同じでもローカルを選び、ローカルに無ければ「ローカルのプロジェクトが見つかりません」)。`--section` は名前か `desk:` の gid。
- 結果: `⇢ 2 件を「<prj> 窓口」の「今週」に並べました (Asana には送りません)`。`--json` は `{"linked": [{"gid", "project_gid", "section_gid"}], "local_only": true}`。
- `task unlink`: 並べていないものは「並べていません」で、ほかは外す (外すのは失うものが無いので、全部か無しかにしない)。`--project` を省くと、並べたすべてのローカルのプロジェクトから外す。

### 3.2 MCP

- `update_task` に `add_local_projects` (名前か `desk:` のプロジェクトかセクションの gid の配列、20 個まで) と `remove_local_projects` (同じく、セクションは取らない)。`gid` が Asana のタスクのときだけ受ける。ローカルのタスクに渡すと「use move_task for a local-only task」で断る。
- ほかの項目と一緒のとき: まず全部を確かめ、どれかが誤っていれば何も変えない。参照は手元ですぐ書き (承認に積まない、送らない)、ほかの項目は今の道 (outbox・承認・`--allow-write`) を通る。結果に `local_projects_added`・`local_projects_removed` と `local_only` の説明を足す。
- 説明文: "local-only projects (names or desk: gids; a desk: section gid places it in that section) to also list this Asana task in, on this computer only: never sent to Asana, Asana's projects unchanged"。
- `--read-only` では断る (書き込み)。`--pull-only` では受ける (送らない)。
- `--allow-write`: `internal/mcpserver/allow.go` の `checkUpdateArgs` で、この 2 つは `updateTaskAlways` と同じく数えない (送らないため。`--allow-write update_task:name` の下でも使える)。`--allow-write update_task:add_local_projects` と書くと「ローカルだけの引数は許可が要らない」のエラーで起動しない。
- 参照だけの `update_task` は outbox を送らず (`s.push` を呼ばない)、`localOnlyOutput` で返す。フックで許した呼び出しが送信の引き金にならないため。`dry_run`・`confirm` とは一緒に使えない (今の `fieldsOnly` の検査で断る)。
- エラーに出す名前 (エージェントが渡したもの) は 64 バイトで切り、termsafe を通す。

### 3.3 一覧の形

`task list --project <ローカル> --json`・`list_tasks` の参照の行は、Asana のタスクの今の形に次を足す。

```json
{"gid": "1209876543210", "name": "API 仕様のレビュー", "completed": false, "due_on": "2026-12-24",
 "memberships": [{"project": {"gid": "1201111111111", "name": "API 移行"}, "section": {"gid": "…", "name": "進行中"}}],
 "linked": true,
 "link": {"project_gid": "desk:0b1c2d3e4f5a6b7c", "section_gid": "desk:…", "section_name": "今週"}}
```

- `memberships` は Asana の所属のまま。手元の置き場所は `link`。`local_only` は付けない (Asana のタスクなので)。
- 見つからない参照 (6 章) は `{"gid", "name": "<最後に見た名前>", "linked": true, "missing": true, "link": {…}}` だけ。
- `get_task`・`task show` には `local_projects: [{"gid", "name", "section_gid", "section_name"}]` (並べていなければ省く)。

## 4. 読む

`listNoted` で、絞り込みのプロジェクト (かセクション) が `desk:` のとき:

| `where` | 返すもの |
|---|---|
| 省いたとき・`all` | セクションの順に、各セクションの中でローカルのタスク、そのあとに参照 (`position` の順)。TUI と同じ並び。`all` は GitHub を含まない (ローカルのプロジェクトに GitHub の Item は無い) |
| `local` | ローカルのタスクだけ (今と同じ) |
| `asana` | 参照だけ |
| `github` | エラー (今と同じ) |

- 参照は、`desk_links` の gid を `TaskFilter.GIDs` にして `ListTasks` (キャッシュ) で読み、`link` を付ける。状態・期日・タグ・担当者・フィールドなどの条件はそのまま Asana のタスクに当てる。担当者の既定 (`me`) は当てない (ローカルのタスクと同じく、窓口の中は全員のものを見せる)。頼んだ担当者は当てる。
- 見つからない参照は、条件が状態 (未完了・すべて) だけのときに出し、ほかの条件があれば出さない (中身が分からないため)。
- `Filter.Limit` は合わせた数に当てる。
- 参照を混ぜるのは `TaskList.IncludeLinks` を立てた読み手だけ。CLI と MCP は段 1 で、TUI は段 3 で立てる (段 3 の振り分けの前に TUI に参照の行が出て、`space Z` が Asana の削除を積むのを防ぐ)。
- 変わり目: 今は `list_tasks {project: desk:…, where: "asana"}` でもローカルのタスクが返るが、これからは参照だけになる。`docs/mcp.md` に書く。
- ローカルのプロジェクトを指定しない一覧 (`--where local` だけ、`search_tasks`) には参照を出さない (参照は Asana のタスクで、そちらの一覧には今までどおり出る)。

## 5. 編集

参照の行の gid は Asana のタスクの gid なので、操作は元のタスクに効く。

| 操作 | 効き先 |
|---|---|
| 完了・期日・名前・説明・担当者・タグ・フィールド・コメント・サブタスクを作る・親を変える | 元の Asana のタスク (outbox に積む。承認の要る書き手なら承認待ち。行に `↑`・`⏳`) |
| `m`・ボードの `H`/`L` | 参照のセクションを移す (手元だけ、outbox に積まない) |
| `space Z` | 参照を外す (確認あり、既定「やめる」。Asana は変えない)。元のタスクを消すことは、参照の行からはしない |
| `~` | 「ローカルに写す」「ほかのローカルのプロジェクトにも並べる」「参照を外す」。「移す」(Asana から消す) は参照の行では出さない (窓口の操作のつもりで Asana から消さないため) |
| `;` (ローカルの画面) | 今の Asana のタスクと同じ (ローカルのサブタスク・会話) |
| `P` (プロジェクト) | Asana のプロジェクトの所属 (送る)。ローカルの参照は変えない |

- ローカルのプロジェクトの画面の振り分けは、gid ではなく**行の種類** (ローカルのタスク・参照・参照の下に開いた Asana のサブタスク) で決める。`m`・`H`/`L`・`space Z` は、ローカルのプロジェクトの画面では Asana の移動・削除の道を通さない。
  - 印を付けた行が混ざるとき: `m` はローカルのタスクを移し、参照のセクションを変える。開いたサブタスクの印は「Asana のサブタスクは移せません」で除いて知らせる。
  - 開いたサブタスクの行: `m`・`H`/`L` は断る。`space Z` は今の Asana の削除の確認で、文に「Asana から消します」を出す。
- 完了・期日などは gid で今の道に渡す (参照も開いたサブタスクも Asana のタスク)。
- 書き手 (`created_by`) は残すが、外す・移すのに権利の差は付けない (失うものが無い)。

## 6. 元が消えた・見えなくなったとき (おすすめ: 残す)

- 参照は外さない。行は薄い字で `⇢ 名前 (Asana に見つかりません)`、名前は `desk_anchors` の最後に見た名前。
- 理由: 見えないのが一時のこともある (権限が戻る、同期しないプロジェクトに移った、別のアカウント)。黙って外すと並べた手間が消え、戻せない。今の「Asana の置き場所が消えてもローカルは残る」と同じ決まりにする。
- できること: 外す・セクションを移す・`enter` (オンラインなら取り直しを試し、取れれば元の行に戻る。取れなければ「Asana に見つかりません」)。ほかの操作は「Asana のタスクが見つかりません」で断る。
- サイドバーの「⌂ 置き場所が見つからない」には入れない (そこはローカルのものの置き場所の話。参照は窓口の中で薄い字に見えれば足りる)。

## 7. キャッシュを新しく保つ (段 1 と段 2 は同じリリースに入れる)

- `desk_links.asana_projects` に、並べたときと、同期で見たときの Asana の所属 (サブタスクは親をたどった最初の所属) を残す。キャッシュから消えても (初期化・同期しないプロジェクトへの移動・片付け) 残るので、同期するプロジェクトを決め直せる。
- 同期の部品は `desk_links` を直に読まない。store の `desk*.go` にポートを置き、`ProjectTaskStates` でお気に入りと同じく `TasksWanted` として足す (`internal/sync/lazy.go` の `toSync`)。これで参照したタスクは差分で新しくなり、全件の片付け (`PruneTasks`) でも消えない。同期で見たとき、`asana_projects` と `desk_anchors` の名前を直す (最後に見た名前が古くならないため)。
- 上限: 参照のために足すプロジェクトは 50 まで (並べた参照の多い順)。超えた分は足さず、`asagao sync` の最後の行に「参照のために取るプロジェクト 50 (足せなかった 3)」と出す。足せなかったプロジェクトの参照は、キャッシュにあるあいだは出て、消えれば 6 章の「見つからない」になる。
- 外す: 参照が無くなったプロジェクトは、開いた・お気に入りでなければ、次の同期で参照のための取得をやめる (参照のために足したかを store に覚えておき、それだけを外す)。
- 見つからない参照の取り直し: オンラインの同期のたびに、`checked_at` の古い順に 20 件まで gid で取る (batch)。取れたらキャッシュに入れて元に戻し、404・403 なら `checked_at` だけ進める。
- 自分が担当でも所属も無いタスクは足すプロジェクトが無いので、片付けで消えたら上の取り直しで戻る。

## 8. ほかの機能との関係

| 機能 | 振る舞い |
|---|---|
| ローカルのプロジェクトを上げる (`project send`・`send_to_asana`・サイドバーの `~`) | 既定では参照を送らない。確認と `--dry-run` に「参照 N 件は Asana に送りません」と出す。参照を外すのは、プロジェクトが「上げた印」になる store の書き込み (`desk_send.go` の送れたときの処理) と同じトランザクション。上げられずに戻った (承認で断った・捨てた・初期化した、`deskReturnSend`) ときは参照を残す。外した参照はローカルの動きに残す。確認で「参照も入れる」を選ぶ (CLI `--include-links`・MCP `include_links`) と、参照のタスクを新しいプロジェクトの同じ名前のセクションに入れる (Asana に送る。承認の決まりに従う)。既定は入れない |
| ローカルのプロジェクトを消す | 参照もいっしょに消す。`backups/desk-deleted.jsonl` の記録に `links` を入れ、「ローカルの動き」から戻すと参照も戻る (元が見えなくても戻す)。戻すと上限を超える参照は飛ばし、「参照 N 件は上限のため戻しませんでした」と出す。戻す記録の `task_gid` は数字の gid だけを受ける。消す確認 (TUI のサイドバーの `space Z`・CLI の `project rm`) に参照の件数を出す |
| ローカルのセクションを消す | 参照のあるセクションは、ローカルのタスクのあるときと同じく「空でない」で断る |
| アーカイブ | 参照は残る |
| 名前付きビュー | ローカルのプロジェクトのビューも `where` を持てる (`local`・`asana`、書かなければ両方)。今あるビュー (`where` を書いていない) は両方になるが、参照が無ければ今と同じ。タグ・担当者などの条件は今までどおり持てない |
| TUI の `f` の置き場所 | ローカルのプロジェクトでも「すべて / ローカルだけ / Asana だけ」が効く (今は変えても同じ) |
| `project ask` の材料 | ローカルのプロジェクトの材料に、参照のタスク (名前・状態・期日・所属) を「⇢ Asana のタスク (参照)」として足す。見つからないものは名前だけ |
| ローカルの動き (`local activity`) | `op` に `link_task`・`unlink_task`・`move_link`。`task_gid` は Asana のタスク、`project_gid`・`project_gids` はローカルのプロジェクト。上げ終えて外したときは `by: system` の `unlink_task` |
| 書き出し (`local export`) | 各プロジェクトに `links: [{"task_gid", "section_gid", "position", "name", "created_by", "created_at"}]` (`name` は最後に見た名前)。Asana のタスクの中身は書き出さない |
| `hook allow-local-only` | `update_task` の入力の鍵が `gid` と `add_local_projects`・`remove_local_projects` だけのとき、gid が Asana のものでも許す。ほかの鍵が 1 つでもあれば今の判定 (`desk:` の gid だけ許す)。判定は `internal/app/hook.go` の `LocalOnlyRule` に「この鍵だけ」の項目 (`OnlyKeys`) を足し、`internal/mcpserver/desk.go` の `LocalOnlyHookRules` に置く。同期のプロジェクトが増えるのは 7 章の上限で抑える |
| 写す・移す | 変えない (参照の行の `~` には「移す」を出さない)。ほかの画面から移す (Asana から消す) と、参照は 6 章の「見つからない」になる |

## 9. TUI

### 9.1 一覧 (ローカルのプロジェクト)

```
 ⌂ API 窓口 — Asana には送りません (5)
 ▾ 今週
   ☐ 計測の手順を決める                         @AI  12/23
   ☐ レビューの観点をまとめる                    AI·2分
   ⇢ ☐ API 仕様のレビュー            API 移行   ↑      12/24
   ⇢ ◆ 公開の判断                    基盤        12/26
 ▾ あとで
   ⇢ ☐ 古いエンドポイントの棚卸し  (Asana に見つかりません)
```

- 行頭の `⇢` が参照 (`marks.go` に `markLink`。`docs/tui.md` の印の一覧にも足す)。色は Asana のタスクと同じ (ローカルの青にしない)。名前の右に、Asana のプロジェクトの名前 (薄い字、1 つ目。幅が無ければ出さない)。
- `↑`・`⏳`・`◆`・`⌂ 2/4` などの印は、Asana のタスクの行と同じに出る。
- 見つからない参照は薄い字で、名前のあとに `(Asana に見つかりません)`。
- ペインの題名の数は、ローカルのタスクと参照の未完了の合計。

### 9.2 ボード・カレンダー・タイムライン

- ボードの列はローカルのセクション。参照のカードは `⇢` で始まる。`H`/`L` は参照のセクションを移す。
- カレンダーとタイムラインは、参照のタスクを Asana の期日で並べる。

### 9.3 詳細

Asana のタスクの詳細 (どこから開いても) に、並べたローカルのプロジェクトの行を足す。

```
 プロジェクト  API 移行 / 進行中
 ⌂ ローカル    API 窓口 / 今週、リリース窓口 / 待ち      (Asana には送りません)
```

### 9.4 並べる確認

`~` →「⌂ ローカルのプロジェクトに並べる」で、ローカルのプロジェクトの選び窓 (上げていないもの。アーカイブは後ろ)、セクションが 2 つ以上ならセクションの選び窓。並べたあと下の行に「⇢ 「API 窓口」の「今週」に並べました (Asana には送りません)」。並べ済みのプロジェクトは `✓` を付け、選ぶとセクションを移す。

### 9.5 外す確認

```
 「API 仕様のレビュー」をこの窓口から外しますか?
 Asana のタスクは変わりません。
   やめる   外す
```

## 10. 文言・文書

- 新しい文言は `internal/i18n` の組で書く (日本語・英語)。Asana から来た名前は termsafe を通す (今の読み取りの道を使えば通る)。
- 文書: `docs/local.md` に「ローカルのプロジェクトに Asana のタスクを並べる」の節と手順の表の行、`docs/cli.md` の task の表、`docs/mcp.md` の `update_task`・`list_tasks`・`get_task`、`docs/tui.md` の印と `~`、`docs/features.md` のビューの `where`、`docs/sync.md` の同期するプロジェクトの表。英語版も同じコミットで。

## 11. テスト

[design-tests.md](design-tests.md) に分けた (25KB の上限のため)。

## 決まったこと

- 元が消えた・見えなくなったとき: 残して薄い字 (6 章)。
- 名前: Issue の例のとおり (3 章)。
- 一覧の既定: ローカルのプロジェクトを指定した一覧は、ローカルのタスクと参照の両方 (Issue のお願い 3)。

## 決めたこと (2026-12-21、#313 で依頼者が承認。1 は (b)、2 は (a))

1. ローカルのプロジェクトを上げるとき、参照をどうするか: (a) 送らずに外す (b) 確認で選べる。選ぶと参照のタスクを新しい Asana のプロジェクトの同じ名前のセクションにも入れる (Asana に送る) (c) いつも入れる。おすすめ (b)、既定は入れない。この設計は (a) の振る舞いで書き、(b) なら段 2 に足す
2. ローカルのプロジェクトの画面から、Asana のタスクを探して並べる操作: (a) 要らない (Asana のタスクや検索の結果で `~`) (b) 足す (ローカルのプロジェクトで `a` のあと `tab` で「⇢ Asana のタスクを並べる」、名前で探して選ぶ)。おすすめ (a) で始め、使ってみて要れば足す

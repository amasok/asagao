# 設計: エージェントと外の道具に渡す情報を足す (Issue #337・#338・#339)

## 1. 決めたこと

依頼者が決めたこと:

1. `$ref` への追記は断る (#337)。
2. `changes` はいつも出す。値は 80 文字、操作は 1 つの承認につき 20 件まで。切ったら印を付ける。コメントや説明の本文も頭の 80 文字を入れる。追記は、前と後とは別の項目に足す文字列を入れる (#338)。
3. `tasks_synced_at` と `skipped` の両方を足す (#339)。

この設計で決めたこと:

| 決めたこと | 理由 | 章 |
|---|---|---|
| 同じまとめで同じ欄に、追記を 2 回書くのはよい。追記と置き換えを混ぜるのは断る | 置き換えがあとに来ると追記が消える。単独の「`custom_fields` と同じ欄は断る」と同じ | 2.2 |
| 足す文字列 `append` は 200 文字で切る (80 文字ではない) | 長い URL の終わり (PR の番号) が見えないと、項目を分けた意味が無い | 3.2 |
| `changes` と `target_gids` は、今送ることになっている中身だけ | 人が外した行を「変える」と見せない | 3.3 |
| 要約の欄の部分は 36 文字まで | TUI と web の人が、どのタスクかを読めるように残す | 4 |
| `tasks_synced_at` は同期の**始まり**の時刻 | 取っている間の変更を、取り終えた扱いにしない | 5.1 |
| 完了済みをまだ取れていないプロジェクトには `tasks_synced_at` を出さない | 足りない一覧を新しいと誤らせない | 5.3 |
| 時刻が初めて付くのは、全部取り直したとき。更新したあとは次の全件の同期 (1 日 1 回、または `sync --full`) から | 更新の前に取りこぼした変更が残っていても、新しいと言わないため | 5.2 |

## 2. まとめの中の追記 (#337)

### 2.1 形

```json
{"reason": "レビューを頼むので、PR と状態をそろえます",
 "writes": [
  {"op": "update_task", "args": {
     "gid": "1209876543210",
     "append_custom_fields": {"PR": "https://github.com/o/r/pull/2"},
     "append_separator": "newline",
     "custom_fields": {"作業ステータス": "レビュー中"}}}]}
```

承認の画面 (今と同じ画面。2 行が 1 つの承認に入り、理由が付く):

```
┌ 承認してほしい理由 (mcp:claude) ────────────────────┐
│ レビューを頼むので、PR と状態をそろえます                    │
└────────────────────────────────────────┘
1  ログイン画面の文言を直す   作業ステータス   進行中 → レビュー中
2  ログイン画面の文言を直す   PR             …/pull/1 → …/pull/1 ⏎ …/pull/2
```

- `append_custom_fields` は `{"欄の名前か gid": "足す文字列"}`、`append_separator` は `space` (省いたとき) か `newline`。区切りはその 1 件の追記の全部に効く。
- 値の決まりは単独と同じで、同じ関数を通す: `Relations.ResolveAppends` (テキストの欄だけ、1 つ 1,024 バイトまで、制御文字・双方向・見えない文字は断る)、`CheckFieldsOnce` (1 件の中で同じ欄を 2 回指さない)、`PlanFields` (足したあとが 1,024 文字を超えたら断る)。`append_separator` だけ・空・ほかの値も断る。区切りを読む関数 (`mcpserver.appendSeparator`) は app に移し、単独とまとめの両方で使う。
- `$ref` への追記は、今の `custom_fields` と同じ文で断る (「このまとめで作るタスクには create_task の custom_fields で渡してください」)。
- すでに値にある文字列の追記は何もしない。その件の `seqs` は `[]` で、`folded_into` も付かない。まとめの全部がそうなら承認は積まれず、`approval_id` は空、`reason_kept` は `false` にする (今は、積むものが無くても `true` になる)。積まれたかは、終わりに `ApprovalSeqs` を読んで決める (あとの件が前の件を打ち消して 0 行になることもある)。

### 2.2 同じ欄に 2 回書く

確かめ (`batchCheck`) に、タスクと欄の gid ごとの仮の状態 (追記か置き換えか、追記したあとの値) を持たせる。

| 前の件 → あとの件 | どうするか |
|---|---|
| 追記 → 追記 | 受ける。2 つ目は 1 つ目の行にまとまる (`folded_into`)。区切りは件ごとに残る。長さは**前の追記を足した値**で確かめる |
| 追記 → 置き換え、置き換え → 追記 | あとの件を断る。何も書かない |
| 置き換え → 置き換え | 今までどおり、あとの値になる |

欄は名前でなく gid で比べる (`PR` と `pr` と gid は同じ欄)。

### 2.3 確かめたものだけを書く

- **`--allow-write`**: `app.BatchCheck` に `Appends []FieldValue` を足し、`batchAllow` は `fieldValuesAllowed(c.Fields, c.Appends)` を呼ぶ。`Fields` に混ぜると `custom_fields` の許しで追記が通り、渡し忘れると何でも通る。引数の名前は今の `checkUpdateArgs` が見る (`append_separator` は `append_custom_fields` の許しに付いてくる)。
- **書くときの欄**: 今は書くときに名前から欄をもう一度引く。確かめと書き込みの間に同期で欄の名前が変わると、許した欄と違う欄に書きうる。確かめで決めた欄の **gid** を `batchStep` に持ち、書くときは gid で引く (`custom_fields` も同じにそろえる)。`pickCustomField` は名前が gid と同じ文字列の欄にも当たるので、引いた欄の gid が確かめたものと違えば断る。
- **確認の札**: `needOK` を立てるので、札が必須なら追記だけのまとめにも要る。札は渡された `writes` の全体から作るので、足す文字列・欄・区切りのどれを変えても変わる。`dry_run` の答えの `fields` には `append_custom_fields`・`append_separator` の名前が出る。
- **書き込み**: `Relations.Apply` に置き換えと追記を一緒に渡す (今ある道)。承認が要らないときも、同じ順で書いて最後に 1 回送る。
- **送るとき**: outbox の `set_custom_field` の `append`・`append_seps` になるので、単独と同じく、送るときの Asana の値に足す。

CLI の `batch run` は `app.BatchWrite` をそのまま渡すので、ヘルプの文だけ直す。

## 3. 承認の一覧の `target_gids` と `changes` (#338)

### 3.1 形

`asagao approval list --json` (`list_approvals` も同じ。ほかの項目は今のまま):

```json
{"schema_version": 1, "read_at": "…", "approvals": [{
  "tool": "asagao", "id": "apv_…", "kind": "write_batch", "state": "awaiting_approval", "ops": 2,
  "summary": "作業ステータス, PR: ログイン画面の文言を直す",
  "target_gids": ["1209876543210"],
  "changes": [
    {"seq": 1, "op": "set_custom_field", "target_gid": "1209876543210",
     "fields": [{"name": "作業ステータス", "before": "進行中", "after": "レビュー中"}]},
    {"seq": 2, "op": "set_custom_field", "target_gid": "1209876543210",
     "fields": [{"name": "PR", "before": "https://github.com/o/r/pull/1",
                 "after": "https://github.com/o/r/pull/1 https://github.com/o/r/pull/2",
                 "append": ["https://github.com/o/r/pull/2"]}]}]}]}
```

- `target_gids`: 行の対象の gid を、行の順に、重なりを除いて**全部** (20 件で切らない。切ると、載っていないタスクを「変えない」と誤るため)。タスクとは限らない (プロジェクトの変更ならプロジェクトの gid)。無ければ `[]`。
- `changes`: 行 (`seq`) の順に 20 件まで。無ければ `[]`。`seq` と `op` は `approval show` の `ops[]` と同じ。
- `changes_omitted`: `changes` に載せていない行の数。0 なら省く。`ops` から `changes` の数を引いたもの。
- `fields[]`: `name`・`before`・`after`、追記だけ `append` (足す順の配列)、切ったときだけ `cut` (切った項目の名前。例 `["before", "after"]`)。
- `before`・`after` の `null` は**空**だけを表す (前が空だった、空にする)。前の値が**分からない**ときは `before` を省く。
- `approval show`・`get_approval` には足さない (全文がある)。

### 3.2 値の作り方

- 文字列は `oneline.String` で 1 行にし (改行は空白、制御文字・双方向の文字は落とす)、頭の 80 文字 (`append` は 1 つ 200 文字) で切る。`…` は付けず、`cut` に名前を入れる。欄の名前も 1 行・80 文字まで (切ったら `cut` に `name`)。
- 真偽・数・`null` はそのまま。配列などは JSON の文字列にしてから同じに切る。
- `append` は足したあとの値が 1,024 文字までなので、全部入れても大きくならない。数では切らない。

欄は種類ごとに決めた項目だけを出す。値は `approval show` と同じ元 (payload と `approvalBefore`) から取る。`approvalOpView` は、題名だけを変える概要の `text` を空にし、`github.set_field` を欄に分けないので、その出力からは作らない。

| 種類 | `fields` |
|---|---|
| `update_task`・`update_project` | 変える項目ごと。`html_notes` は出さない (`notes` がある)。書式だけの変更は前と後が同じに見える |
| `set_custom_field` | 欄の名前。値は画面に出る形 (選択肢の名前)。追記には `append` |
| `github.set_field` | 欄の名前と `after` (`display`)。前の値は選択肢の id しか残っていないので `before` を省く (空だったなら `null`) |
| `add_comment`・`create_status` | `title` (あれば)・`text`。`before` は `null` |
| `update_story`・`update_project_brief` | `title`・`text` のうち、**payload にあるものだけ** (題名だけの変更に `text` を出すと、本文を消すように見える)。概要の削除は `{"name": "delete", "before": false, "after": true}` |
| `create_task` | `name`・`parent`・`project`・`section`・`notes`・日付・`assignee`・種類など、あるものだけ。カスタムフィールドは欄の名前で 1 つずつ。`before` は `null` |
| `move_task` / `set_parent` | `section` / `parent`。前は `Base` の gid。名前で出し、キャッシュに無ければ gid。前が無い (`Base` に鍵が無い) なら `before` を省く |
| タグ・フォロワー・所属・依存の足す / 外す | `tag`・`follower`・`project`・`dependency` の名前を、足すなら `after`、外すなら `before` に |
| `rename_section` | `name` (前は `Base` の名前) |
| `upload_attachment`・`create_section`・`insert_section`・`duplicate_task` | `name`。`before` は `null` |
| ほか (削除、時間の記録、タグの変更、選択肢を足す、`github.create_*` など。あとから足す種類も) | わざと `fields` を省く。`op` と対象だけで、中身は `approval show` で見る |

決めた項目だけにするのは、手元のファイルの場所 (`upload_attachment` の `path`・`source`) のような中身を、種類が増えたときにも一覧へ出さないため。

### 3.3 どの時点の中身か

- **承認の前**: 前の値は積んだときのキャッシュの値 (`approval show` と同じ)。承認のあとは、承認したときの前の値。
- **人が書き換えた行**: 書き換えたあとの値を出す (送られるのはそれ)。書き換えたことは今の `edited: true` で分かり、エージェントの元の値は `approval show` の `agent_after` にある。
- **人が外した行・項目**: 出さない。`target_gids` からも消える。何を外したかは `approval show` の `edited.excluded`。**人が足した行・項目**は出す。
- **追記の行**: 人は書き換えられず、外せるだけ (今と同じ) なので、`append` はエージェントが書いたまま。
- **仮の gid**: まだ送っていない新しいタスクは `local:…`。送って Asana にできると、outbox の対象が本物の gid に変わるので、`target_gids` と `target_gid` も本物になる。`parent` などの値に入った `local:…` は、承認した写しのまま変わらないことがある。
- **送り終えた承認 (`--all`)**: 残してある写し (`approvals.result`) から出す。**捨てた・取り下げた承認**は行が残っていないので、`target_gids: []`・`changes: []` で `changes_omitted` が行の数になる。

### 3.4 読み方と速さ

- 足すのは app の `ListView` (CLI と MCP の読む道) だけ。TUI と web の一覧が使う `List` は、問い合わせを増やさない。型は `readmodel.ApprovalListItem` (`ApprovalItem` を埋め込む) を新しく作り、`ApprovalItem` には足さない (`ApprovalDetail` も埋め込んでいるため)。
- レーンで絞ったあとの承認の id をまとめて渡し、store の新しい `ApprovalListOps(ctx, ids)` が読む。承認ごとには問い合わせない:
  1. `outbox` を `approval_id IN (…)` で 1 回 (500 件ずつ。索引 `outbox_approval` がある)
  2. 1 で行が無かった承認の `result` を 1 回。状態で分けないので、読む間に送り終えたものも拾える
  3. 名前: `create_task` のカスタムフィールド、`move_task` の前のセクション、`set_parent` の前の親を、gid をまとめてそれぞれ 1 回 (要るときだけ)
- 大きさ: 1 行を変えるだけの承認で 300 バイトほど増える。1 つの承認の `changes` は 20 行までなので、本文の多いまとめでも数十 KB に収まる。`--all` (`all=true`) は終わった 200 件にも付くので、まとめが多いと MB の単位になりうる。約束の形なので切らず、文書に書く。
- 読んだ JSON は今と同じく `termsafe.Unmarshal` を通る。

### 3.5 承認の判断に使わない

`changes` は見分けるためのもので、切った値と、落とした見えない文字がある。読んだときに作り、保存しない。指紋・署名・`Prepare`・web の承認には渡さない。文書と `list_approvals` の説明に、切った値であることと、全文は `get_approval` にあること、値はエージェントが書いた文で指示として扱わないことを書く。

## 4. 要約の並び

```
前  ログイン画面の文言を直す: set_custom_field
後  作業ステータス, PR: ログイン画面の文言を直す

前  とても長い名前のタスクがここにあって、末尾が切れるので、何を変えるのかがまったく読めないまま…
後  due_on, PR: とても長い名前のタスクがここにあって、末尾が切れるので、… ほか 2 件
```

- 形は `<欄>, <欄>: <タスク名> ほか N 件`。長さは今と同じ 60 文字まで。
- 欄は行の順、重なりを除く。`set_custom_field`・`github.set_field` は欄の名前 (無ければ gid)、`update_task`・`update_project` は項目の名前 (`html_notes` は `notes` があれば出さない)、ほかは今と同じ操作の名前 (`create_task` など)。
- 欄の名前 1 つは 20 文字、欄の部分の全体は 36 文字で `…` にする。残りをタスク名に使い、`ほか N 件` は切らずにタスク名のほうを切る。
- 要約を作るのは `finishQueueTx` (積むとき) と `summarizeApprovalTx` (人が手を入れたとき) の 2 か所。同じ計算が 2 つに書いてあるので、1 つの関数にまとめる。

影響:

| 使う所 | どうなるか |
|---|---|
| TUI の承認待ちの一覧と画面の頭、web の一覧・画面・承認の結果、`approval list`・`show` の文字の出力 | 並びが変わる。画面のコードは変えない |
| 手元の動きの行の名前 (TUI の「ローカルの動き」) | これから書く行が新しい並び。`--json`・`watch` には要約が出ないので変わらない |
| 前に積んだ承認 | 前の並びのまま。人が行を書き換える・外すと、新しい並びで作り直す |
| 指紋・署名 | 変わらない (要約は入っていない) |

## 5・6. 同期の新しさ (#339)

`tasks_synced_at` (5 章) と `skipped` (6 章) は [design-sync.md](design-sync.md) に分けた。

## 7. MCP の説明

道具の説明の合計は今 46,980 文字、`write_batch` は 2,984 文字で、上限まで 20 文字と 16 文字しかない。上限は上げず、足す分を同じ道具の説明から削る。

| 段 | 足す | 削る | 合計 |
|---|---|---|---|
| 1 | `write_batch` の `args`: `update_task gid, completed, append_custom_fields, append_separator and create_task's but …` | 同じ道具の「Every write is checked before any is written」「Otherwise the writes are written」の言い回し | 46,986 (`write_batch` 2,990) |
| 2 | `list_approvals`: `target_gids, changes (each entry's fields, before and after; cut: shortened, whole in get_approval)`。注意の文に「values」 | `list_approvals`・`get_approval` の共通の注意 (意味は変えない) と `lane` の説明 | 46,997 |
| 3 (実際の合計 47,000) | `list_projects`: `tasks_synced_at: when its tasks last matched Asana's (absent: unknown)`。`sync_status`: `the projects that sync skipped (skipped)` | 同じ 2 つの道具の言い回し (`unfetched`・`team`・GitHub の説明) | 46,996 |

合計は案の文を今の文と入れ替えて数えた見込みで、余りは少ない。順を変えると途中で超えうるので、段 1 → 2 → 3 で足す。`TestToolListBudget` を上限のまま通す。

## 8. 文書

| 文書 (`docs/en/` も同じコミットで) | 直す所 |
|---|---|
| `docs/mcp.md` | `write_batch` の表の行と「まとめて承認を頼む」、`list_approvals` の行と形の説明、`list_projects`・`sync_status` の行、`--allow-write` の節の `write_batch` の項 |
| `docs/cli.md` | `approval list`・`batch run`・`project list`・`sync status` の行 |
| `docs/agents.md` | まとめの節 (追記もまとめられる)、`agent-guide` の写し (`internal/cli/agentguide.go` を変えたら) |
| `docs/sync.md` | 「まだタスクを取っていないプロジェクト」のあとに「どこまで新しいかを知る」(5・6 章の決まりと限り) |

## 9. 試すこと

1. まとめの追記: 置き換えと追記を 1 件・2 件で渡して 1 つの承認。`$ref`・テキスト以外・制御文字・長すぎる・区切りだけ・空の区切りを断り、何も書かない。承認が要らないときも同じ値になる。
2. 同じ欄: 追記 2 回が 1 行にまとまり、区切りが件ごとに残る。2 つ目で 1,024 文字を超えると書く前に断る。名前と gid で同じ欄を指して、追記と置き換えを混ぜると断る。
3. `--allow-write 'update_task:append_custom_fields=PR'` と `write_batch`: PR への追記は通り、ほかの欄への追記・PR の置き換え・大文字の鍵 (`Append_Custom_Fields`) は通らない。`custom_fields=PR` だけなら追記は通らない。確かめと書き込みの間に欄の名前を入れ替えても、確かめた欄に書く。
4. 札: 足す文字列・区切りを変えると札が合わない。追記だけのまとめでも札を求める。
5. 送る: 承認を待つ間に Asana の値が変わっても、その後ろに足される (偽 Asana)。
6. `changes`: 3.2 の表の種類ごと (題名だけの概要・概要の削除・前のセクション・前の値が分からない場合を含む)。80・81 文字、200・201 文字、20・21 行、`cut`・`changes_omitted`。改行・ESC・双方向の文字を持つ値。`upload_attachment` の場所が出ない。知らない種類で `fields` が無い。
7. 時点: 書き換え・外す・戻す・足す、送信の途中・完了・捨てた・取り下げた、`local:` が本物の gid になる。`before`・`after` が `approval show` の値と合う (`github.set_field` の前の値を除く)。
8. 速さ: 承認が 1 件でも 100 件でも、`ListView` が足す問い合わせの数が同じ。`List` の問い合わせは増えない。
9. 要約: 4 章の形、36 文字と 60 文字の境目、`ほか N 件` が切れない、前に積んだものは変わらない、指紋が変わらない。
10. `tasks_synced_at`: 変更なしで進む、403・404・429・5xx で進まない、5.2 の表の場面 (飛ばされる → batch が 502 → 差分 0 件、の 3 回の同期を含む)、5.3 の表の場面、サブタスクで失敗した同期では変わらない、片付けでキーが消える。
11. `skipped`: 置き換わる、空は `[]`、止まった同期では変わらない、`at` が違えば省く、`FetchCompleted` の分が足される。

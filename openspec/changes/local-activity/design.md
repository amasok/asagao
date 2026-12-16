# 設計: ローカルの動きを、ツールの外から読む (Issue #267)

## 1. 決めたこと (Issue の案だけでは決まらない点)

| 問い | 決めたこと (ユーザーの確認待ちのものは「決めること n」) | 理由 |
|---|---|---|
| 続きの区切り | **通し番号 `seq` (`desk_activity.id`)**。`--after <seq>` と `next_after`。最初の 1 回だけ `--since <RFC3339>` も使える (決めること 1) | 時刻では「取りこぼしも重なりも無い」を保証できない (2.1) |
| `op` の名前 | **`desk_activity.action` の名前をそのまま** (`add_comment`・`complete_task`・`sent` など 32 種) (決めること 2) | TUI の行と 1 対 1。対応表を持たずに済み、種類が増えても自然に出る |
| `--after`・`--since` を省いたとき | **新しい `limit` 行と `next_after`** (TUI を開いたときと同じ) (決めること 3) | 見張りを始めるときは「今の番号」がほしいだけで、エラーにすると 1 回余計に呼ぶ |
| 会話の発言の gid (Issue の例の `gid: desk:c2`) | **返さない** (決めること 4)。`task_gid` だけ返し、見張る側はその会話を読む | 今の行に発言の gid が無い。持たせるには移行が要る |
| 1 回に返す数 | 既定 100、上限 500 (残す行の数と同じ) | 上限より多いときは `has_more: true` で続ける |

## 2. 続きの区切り

### 2.1 今の記録の持ち方 (調べたこと)

- `desk_activity` (`internal/store/schema.go` の移行 27) は `id INTEGER PRIMARY KEY` (rowid。AUTOINCREMENT 無し)・`at`・`by`・`action`・`target_gid`・`project_gid`・`name`。
- 行は `deskWrite.log` (`internal/store/desk.go`) が、ローカルへの書き込みと同じトランザクションで足す。`at` は**トランザクションを始める前に**呼び手が取った時刻 (`deskTx` の `now`) を `RFC3339Nano` の UTC の文字列にしたもの。1 つの書き込みで複数の行を足すときは、どれも同じ `at` になる (上げる・戻すで、タスクとその下のものなど)。
- 同じ `log` が、新しい 500 行 (`desk.ActivityKept`) より古い行を消す。ただし、エージェントが 1 時間以内に送った行 (`send_comment_auto`) は数えるために残す。ほかに `desk_activity` を消す所は無く、初期化 (`reset`) も `desk_*` を消さない。

ここから:

- **時刻では保証できない。** `at` は錠を取る前の時刻なので、2 つのプロセス (TUI と MCP、CLI) が同時に書くと、後に書き終えた行のほうが古い `at` を持ちうる。見張る側が `next_since` = 最後に見た `at` を渡すと、その後に書き終わった古い `at` の行を取りこぼす。同じ `at` の行が複数あるので、`>` でも `>=` でも、取りこぼしか重なりのどちらかが起きる。さらに `RFC3339Nano` は末尾の 0 を省くので (`…:00Z` と `…:00.5Z`)、文字列の大小は時刻の前後と合わない。
- **`id` なら保証できる。** SQLite の書き手は常に 1 つで、`id` は「その時の最大 + 1」で書き込みの中で決まる。後から始まった書き込みは前の書き込みが終わるまで書けないので、**`id` の順は書き終えた順**になる。読み手が見た最大の `id` より小さい行が、あとから現れることは無い (取り消した書き込みの `id` は使われず、次の書き込みが同じ番号を使うだけ)。いちばん新しい行は消されないので、番号が使い回されることも無い。

### 2.2 `seq`・`next_after`・`has_more`

- 各行に `seq` (= `id`) を付ける。
- `--after <seq>` は `id > seq` の行を、`id` の古いほうから `limit` 行まで取り、新しい順に並べて返す。`next_after` は返した中の最大の `seq`。返す行が無ければ、渡した `after` をそのまま返す (ただし 2.4 の場合を除く)。
- まだ続きがあれば `has_more: true`。見張る側は `has_more` が `false` になるまで `next_after` で呼び続ければ、取りこぼしも重なりも無い。
- `--since <RFC3339>` は最初の 1 回のためのもの。残っている**全部の**行 (500 行と、残した送信の行。件数で切らない) のうち、`at` を**時刻として読んで** `since` より後のものを、`id` の古いほうから `limit` 行まで返す。`at` が空か読めない行は含めない。`has_more` なら `next_after` は返した中の最大の `seq`、`has_more` でなければ**読んだ時点の `MAX(id)`** (行が無ければ 0)。返した中の最大にすると、`at` が `since` 以前で後から書き終えた行が、次の `--after` で返ってしまうため。2 回目からは `--after` を使う。`since` の比べ方は時刻なので、同時に書いた別のプロセスの行の扱いは「だいたい」になる。これは文書に書く。
- `--after` と `--since` は一緒に渡せない。
- どちらも渡さないとき (1 章の決めること 3) は、新しい `limit` 行と、`next_after` = 読んだ時点の `MAX(id)`、`has_more: false`・`gap: false`。見張りはこの形で始める (`after=0` は、一度でも行が消えた store では毎回 `gap: true` になる)。
- 「省いた」と「0」を分ける。MCP の入力は `After *int64`・`Since *string`、CLI は `cmd.Flags().Changed("after")` で見分ける。
- 1 回の中は新しい順、続きは古いほうから進む。`has_more` のときの `items[0]` は全体でいちばん新しい行ではない (MCP の説明と docs/local.md に書く)。

### 2.3 読んでいない行が消えていた (`gap`)

500 行より多く変わると、見張る側がまだ読んでいない行が消える。それを `gap: true` で知らせる (その時は見張る側が、気になるタスクを読み直す)。

- `log` が行を消すとき、消した行の `id` の最大を `desk_meta` の `activity_dropped` に残す (今より大きいときだけ書く。同じトランザクション)。キーが無い古い store では、送信の行 (`send_comment_auto`) を除いた `MIN(id) - 1` を使う (残した送信の行が最小になって小さく出るのを避ける。それでも鍵ができるまでの間はおおよそ)。`activity_dropped` は下げない (残した送信の行が後で消えても、今より大きいときだけ書く)。
- `--after` で `after < activity_dropped` なら `gap: true`。`--since` では `gap` を付けない (消した行の時刻は残っていないので、`since` より後の行が消えたかは分からない。最初の 1 回だけに使うため)。

`activity_dropped` を足すのは `desk_meta` の行で、表は変えないので移行は要らない。

### 2.4 store を作り直したとき

`after` が今のいちばん新しい `seq` より大きいときは、store が作り直されたとみなし、`after = 0` として読み、`gap: true` を付ける。`next_after` はこの 0 からの結果で決める (行が無ければ 0)。渡された `after` は返さない (返すと毎回 `gap: true` になる)。作り直した後に `after` を超えるまで書かれていると気づけないが、利用者が store を消したときだけなので、文書に書くだけにする。

## 3. CLI `asagao local activity`

```
asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]
```

- `--limit` は 1〜500 (既定 100)。範囲の外・`--after` が負・`--since` が読めない・両方を渡した、はエラーで何も読まない。
- 読むのは `Query.LocalActivity` (5 章) だけ。TUI の「⌂ ローカルの動き」と同じ表の同じ行。

### 3.1 `--json`

```json
{
  "items": [
    {"seq": 1042, "at": "2026-12-15T00:50:00.123Z", "by": "tui", "op": "add_comment",
     "task_gid": "1209876543210"},
    {"seq": 1041, "at": "2026-12-15T00:49:12Z", "by": "mcp:claude-code", "op": "complete_task",
     "task_gid": "desk:8f3a1c0e5b7d2a94", "project_gid": "desk:0b1c2d3e4f5a6b7c"},
    {"seq": 1040, "at": "2026-12-15T00:48:00Z", "by": "cli", "op": "create_section",
     "section_gid": "desk:5d6e7f8091a2b3c4", "project_gid": "desk:0b1c2d3e4f5a6b7c"}
  ],
  "next_after": 1042,
  "has_more": false,
  "gap": false
}
```

- 行の項目は `seq`・`at` (記録のまま)・`by` (書き手。`tui`・`cli`・`cli:agent`・`mcp`・`mcp:<クライアントの名前>`・`system`。64 文字で切る、7 章)・`op`・対象の gid (5.1 の表で 1 つ) と `project_gid` (あれば)。
- `name`・本文は返さない。空の項目は出さない。`items` は無いとき `[]`。

### 3.2 `--json` なし (画面のモック)

```
$ asagao local activity --after 1039
12-15 09:50  #1042  あなた         コメント      1209876543210
12-15 09:49  #1041  AI claude-code 完了          desk:8f3a1c0e5b7d2a94
12-15 09:48  #1040  CLI            追加 (セクション) desk:5d6e7f8091a2b3c4
続きは --after 1042
```

- 時刻は手元のタイムゾーン、書き手と動詞は TUI と同じ言葉 (`format.DeskActor`・`format.DeskActivityVerb`)。名前は出さない (`--json` と同じものだけ)。
- `has_more` なら最後の行を「まだあります。続きは --after 1042」、`gap` なら先頭に「500 件より前の動きは残っていません。読んでいない動きがあります」。行が無いときは「新しい動きはありません (続きは --after 1039)」。
- 文言は `internal/cli` の `text_desk.go` に i18n の組で足す。

## 4. MCP `list_local_activity`

- 引数: `after` (整数、0 以上。省いたのと 0 は違う、2.2)・`since` (RFC3339)・`limit` (1〜500、既定 100)。結果は CLI の `--json` と同じ形 (同じ型を返す)。
- 注釈は `ReadOnlyHint: true`・`IdempotentHint: true`。説明: 「ローカルのデータ (この PC だけ) への変更を新しい順に。本文と名前は返さない。`next_after` を次の `after` に渡すと続きが読める。会話は `get_local_thread`、ローカルのタスクは `get_task` で読む」。
- **`--read-only` でも出す。** 読むだけで、`get_local_thread` (いま `--read-only` で出している) が返す本文より少ないものしか返さない。`allow.go` の `readTools` に足す。
- **`asagao hook allow-local-only` でいつも許す** (`desk.go` の `LocalOnlyHookRules` に `{Always: true}`)。ローカルのものだけを読む。`LocalOnlyHookRules` のコメント (「deskTools の道具だけ」) は、`list_local_activity` を deskTools に入れて保つ。`hook_prefix_test.go` の `hookPrefixInputs` にも 1 行。
- `toolnames.go` の名前の一覧、`--tool-prefix` の名前の付け替えにも足す。

## 5. 層ごとの変え方

### 5.1 対象の種類 (`internal/domain/desk`)

`desk.ActivityTarget(action Action, target, project string) (kind string)`:

| `op` | 返す項目 |
|---|---|
| `create_project`・`update_project`・`delete_project`・`send_project` | `project_gid` (`target` と同じ) だけ |
| `create_section`・`rename_section`・`move_section`・`delete_section` | `section_gid` と `project_gid` |
| `restore` で `target == project` (プロジェクトを戻した) | `project_gid` だけ |
| ほか (タスク・会話・上げる・戻す・写す) | `task_gid` と `project_gid` (あれば) |

会話の行 (`add_comment` など) の `target_gid` は、ローカルのタスクの gid か、会話の付いた Asana のタスクの gid (`desk.IsAnchor`) なので、`task_gid` にそのまま入る。知らない `action` (新しい版の store を古い版で読んだ) は、`op` をそのまま、`task_gid` に入れる。

### 5.2 store (`internal/store/desk.go`)

- `DeskActivityAfter(ctx, after int64, limit int) (readmodel.DeskActivityPage, error)`: `s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` の 1 つの読み取りのトランザクション (`s.tx` は `_txlock=immediate` で書き込みの錠を取るので使わない。`desk_rows.go` の前例のとおり) で、`id > after ORDER BY id ASC LIMIT limit+1` の行 (`has_more` のため 1 行多く)・`MAX(id)`・`activity_dropped` (無ければ `MIN(id) - 1`) を読む。`limit <= 0` は「件数で切らない」(今の `DeskActivity` の「0 は 500」とは違うので、関数のコメントとテストで固める)。`--since` は、同じ関数を `after = 0`・`limit = 0` で呼んで残る行 (500 行と残した送信の行) を全部読み、app で時刻で絞る。
- `log` に `activity_dropped` の書き込み (2.3)。消す前に `SELECT MAX(id)` を、消す条件と同じ条件で取る。

### 5.3 app (`internal/app/desk_read.go`)

- `Query.LocalActivity(ctx, LocalActivityInput{After *int64, Since *time.Time, Limit int}) (LocalActivityPage, error)`: 2 章の決まりをここだけで行う (`gap`・作り直し・`--since` の時刻での絞り・`next_after`)。CLI と MCP は、この結果をそのまま JSON にする。
- `LocalActivityPage`・`LocalActivityItem` の型と JSON の名前は app に置く (CLI と MCP で形をずらさない)。
- 入力の確かめ (`limit` の範囲、両方の指定、負の `after`) も app で、i18n の組のエラーにする。
- ローカルが無い (`q.Desk == nil`) なら、空の `items` と `next_after: 0`。

### 5.4 TUI

変えない。今の `Query.DeskActivity` を使い続ける。

## 6. 文書

- `docs/cli.md`: `local` の表に `local activity` の行。
- `docs/mcp.md`: 道具の表に `list_local_activity`、`--read-only` で出る道具・フックでいつも許す道具の表に足す。
- `docs/local.md`: 「⌂ ローカルの動き」の節に、外から読む方法と、見張り方 (引数なしで始めて `next_after` を渡し続ける、`gap` のときは読み直す、2 回目からは `--since` を使わない、本文は `local thread` で読む、1 回の中の並びと続きの進み方)。`op` の一覧 (少なくとも会話の `add_comment`・`edit_comment`・`delete_comment`・`delete_anchored`・`send_comment`・`send_comment_auto`) と、`by` は名乗りであること。
- `docs/agents.md`: ローカルの会話の節に 1 行 (人の書き込みに気づくには `list_local_activity` を `by` で選ぶ)。`internal/cli/agentguide.go` のガイドと MCP の instructions (`server.go`) にも 1 行。
- 英語版 (`docs/en/` の同じファイル) も同じコミットで。

## 7. 安全

- **本文と名前を返さない。** 行の `name` 列は読むが、出力の型に入れない (型に項目が無いことをテストで確かめる)。見張る側に渡るのは gid・時刻・書き手・操作だけ。
- **書き手の名前**: `by` の `mcp:<名前>` は MCP のクライアントが名乗った名前 (`desk.ByMCPClient` で 1 行にし、制御文字を除いて保存したもの。長さは絞っていないので、出力では 64 文字で切る)。`LocalActivityItem` を作る app の 1 か所で、文字の境目を壊さずに 64 文字で切る (CLI の表示・`--json`・MCP のどれにも効く。64 文字以下の名前は変わらないので、見張る側が自分の書き込みを外す使い方はそのまま)。表示の CLI では、さらに writer の termsafe を通す。名乗りなので、人 (`tui`) と区別する以上の信用には使わないことを `docs/local.md` に書く。`tui`・`cli` は入り口が決めるので、エージェントは名乗れない (今のまま)。
- **大きさ**: 1 回 500 行まで。`--since` で読む行も、残る行 (500 行と 1 時間の送信の行) だけ。
- **`--read-only`**: 書かない。返す範囲は `get_local_thread` より狭い (どのタスクで動きがあったかは、`get_task` の `local_thread_total` でも分かる)。

## 8. 段階

1. **store・app・CLI** (5.1〜5.3、3 章): `ActivityTarget`、`DeskActivityAfter`・`activity_dropped`、`Query.LocalActivity`、`asagao local activity`。テストは 9 章の 1〜8。
2. **MCP と文書** (4 章、6 章): `list_local_activity`、`readTools`・`LocalOnlyHookRules`・`toolnames.go`、文書と英語版、ガイド・instructions。テストは 9 章の 9〜11。

## 9. 受け入れ条件 (テスト)

1. `--after n` は `seq > n` の行だけを、新しい順に返す。
2. 2 つの書き手で、先に始めて後に書き終えた書き込み (`at` が古い) があっても、`next_after` を渡し続けると全部の行がちょうど 1 回ずつ返る (`at` を逆にした行を直に入れて確かめる)。
3. 同じ `at` の行が 3 つあり、`limit 2` で読むと、2 回でちょうど 3 行 (`has_more` が 1 回目だけ `true`)。
2b. 同じ store のファイルを 2 つの `Store` で開き、`deskTx` で同時に書き続ける間に、見張る側が `next_after` で読み続けると、どの `seq` もちょうど 1 回ずつ返る。
3b. 残りがちょうど `limit` 行のときは `has_more: false`。
4. 501 行書いてから古い `after` で読むと `gap: true`。読んでいない行が消えていなければ `false` (送信の行を残したための飛び番号でも `true` にならない)。
5. `after` が今の最大より大きい → 最初から読み、`gap: true`。
6. `--since` は末尾の 0 を省いた `at` (`…:00Z` と `…:00.5Z`) でも時刻で比べる。500 行と残した送信の行があり、`since` をいちばん新しい行の直前にすると、その行が返る。`since` の後に、`at` が `since` 以前で後から書き終えた行があっても、次の `--after` で返らない。
6b. 引数なし・`after` を省いた MCP の呼び出しと `after: 0` は違う結果 (前者は `gap: false`)。store を作り直したときの `next_after` は 0 からの結果。鍵が無いときの代わりの値、`activity_dropped` が下がらないこと。
6c. 長い `mcp:<名前>` の行は、JSON と表示の両方で `by` が 64 文字以下。
7. 出力に `name`・本文が無い (名前に印を入れて、JSON と表示のどちらにも出ないことを確かめる)。
8. 入力の誤り (`limit` 0・501、`after` -1、`since` が読めない、両方) はエラー。
9. MCP: `--read-only` の `tools/list` に `list_local_activity` があり、CLI の `--json` と同じ結果を返す。
10. `asagao hook allow-local-only` が `list_local_activity` を許す。
11. 文書と実装の照合のテスト (道具の一覧) が通る。

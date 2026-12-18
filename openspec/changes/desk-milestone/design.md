# 設計: ローカルのマイルストーン (Issue #293)

## 1. 今どうなっているか

| 場所 | 今の振る舞い |
|---|---|
| `internal/store/schema.go` の `desk_tasks` | 種類の列が無い |
| `internal/domain/desk/desk.go` の `NewTask`・`TaskChanges` | 種類の欄が無い |
| `internal/app/desk_route.go` の `createOnDesk`・`CreateHere` | `Subtype` を渡すと `resource_subtype cannot be set on a local-only task` で断る (#280) |
| 同 `resolveDeskUpdate`・`updateOnDesk` | `update_task` の `resource_subtype` を断る |
| `internal/store/desk_tasks.go` の `deskTaskSummary` | ローカルの行の `ResourceSubtype` を常に `"default_task"` にする |
| `internal/app/desk_query.go` の `listNoted` | 種類で絞ると、ローカルを読まない (#166「マイルストーンは Asana だけ」) |
| `internal/store/desk_send.go` の `DeskSendTask` | 上げるタスクごとに `task.NewTask` を作る。`Subtype` は空 |
| `internal/store/outbox_local.go` の `createSubtype` | `task.NewTask.Subtype` が `milestone` なら、作成の payload に `resource_subtype` を入れる (#280)。開始日があれば断る |
| `internal/tui/listitem.go`・`board.go`・`boardcard.go`・`timeline.go` | `ResourceSubtype == "milestone"` なら置き場所を問わず `◆`。ローカルの行は常に `default_task` なので出ない |
| `internal/tui/view.go` の `renderDetailKind` | ローカル (`local`) では「種類」を出さない |
| `internal/app/quickadd.go` の `ParseQuickAddDates` | ローカルのクイック追加は `type:…` を名前に残し、「ローカルのタスクは種類を持たない」と知らせる |

つまり、種類を持てない理由は保存先が無いことで、上げる流れ (outbox の作成) と画面の印は、行が本当の種類を持てばそのまま働く。

## 2. 種類の決まり

### 2.1 持てる種類

- ローカルのタスクの種類は `default_task` (普通のタスク) と `milestone` だけ。
- `approval` とカスタムタイプは、今までどおり断る。断りの文に「ローカルのタスクはタスクとマイルストーンだけ。承認は `send_to_asana` で上げてから」と書く。
- 種類の名前は Asana と同じ読み方 (`task.ParseSubtype`: `milestone`・`マイルストーン`・`task`・`default` ほか)。

### 2.2 マイルストーンの決まり (Asana と同じ)

- 開始日を持てない。`task.CheckMilestoneStart` (#62) を、ローカルの作成・変更にもそのまま当てる。
  - マイルストーンを開始日付きで作る → 断る (何も作らない)。
  - マイルストーンに開始日を付ける → 断る。
  - 開始日のあるタスクをマイルストーンにする → 断る。「先に開始日を消してください」と書く。同じ呼び出しで `start_on: ""` も渡せば通る (Asana のタスクと同じ)。
- 期日は要らない (Asana も期日なしのマイルストーンを作れる)。
- 完了・サブタスク・コメント・カスタムフィールドのローカルの値は、普通のタスクと同じに持てる。マイルストーンの下にサブタスク、サブタスクがマイルストーン、のどちらも持てる (Asana も持てる)。

### 2.3 置き場所

`internal/domain/desk/desk.go`:

```go
type NewTask struct { …; Subtype string }          // "" と "default_task" は普通のタスク
type TaskChanges struct { …; Subtype *string }
func CheckSubtype(s string) error                   // default_task・milestone 以外を断る
```

`NewTask.Check` と `TaskChanges.Check(startOn, dueOn, subtype)` が、2.1 と 2.2 を確かめる (store も同じ関数で確かめ直す)。

## 3. 作る・変える

### 3.1 スキーマの移行 (39)

```sql
ALTER TABLE desk_tasks ADD COLUMN resource_subtype TEXT NOT NULL DEFAULT 'default_task';
```

- 今ある行は全部 `default_task` になる (今は種類を持てなかったので、意味は変わらない)。
- CHECK は付けない (承認を足すときに表を作り直さないため)。値は domain と store で確かめる。
- 番号は、ほかのブランチと取り込む順番で決まる (リーダーが決める)。

`readmodel.DeskTaskRow` に `ResourceSubtype string \`json:"resource_subtype"\``。`desk_rows.go` の `deskTaskOwnColumns`・`scanDeskTask` に足す。`desk_tasks.go` の `createTask`・`DeskUpdateTask`、`desk_return.go` の `insertTask`、`desk_restore.go` の `restore` の INSERT に足す。

### 3.2 入り口

| 入り口 | 作る | 変える |
|---|---|---|
| MCP | `create_task {local_only: true, resource_subtype: "milestone"}`、`desk:` の `project`・`parent` に作るときも同じ | `update_task {gid: "desk:…", resource_subtype: "milestone"}` |
| CLI | `task create --local-only --type milestone` | `task update desk:… --type milestone` |
| TUI | クイック追加 (`a`) の `type:milestone` | 詳細の「種類」で `enter` (6.3) |

- `app.Tasks.createOnDesk`・`CreateHere` (`desk_route.go`): `Subtype` を断る代わりに `task.ParseSubtype` で読み、`desk.CheckSubtype` を通して `desk.NewTask.Subtype` に入れる。`CustomType` は今までどおり断る。
- `--allow-write` で許可を絞ったサーバー: ローカルの作成でも、種類を渡したら `in.Allow(CreateKind{Subtype: …}, fields)` を呼ぶ (Asana の作成と同じく `update_task` の `resource_subtype` の許可に従う。今は fields があるときだけ呼んでいる)。
- `resolveDeskUpdate`・`updateOnDesk`: `resource_subtype` を断るものから外し、`desk.TaskChanges.Subtype` に渡す。`approval_status`・`custom_type`・`custom_type_status` は今までどおり断る。
- 活動の記録は今の `update_task` のまま (新しい種類の活動は足さない)。
- MCP の `create_task` の `resource_subtype` の説明: 「Not for a local-only task」を「A local-only task takes default_task or milestone only」に。
- 種類を変えても、変えた人と時刻 (`changed_by`・`changed_at`) は普通の変更と同じに書く。

### 3.3 クイック追加

`app.ParseQuickAddDates` は、末尾の `type:<種類>` を `task.ParseSubtype` で読み、`default_task`・`milestone` なら `QuickAddResult.Subtype` に入れる。それ以外 (承認・カスタムタイプ・読めないもの) は今までどおり名前に残し、知らせる文を「ローカルのタスクはタスクとマイルストーンだけを選べるので、type: は名前に残しました」にする。期日と並べて書ける (`設計の合意 12/20 type:milestone`)。

## 4. 読む

- `deskTaskSummary` は `ResourceSubtype` を行の値にする。`get_task`・`list_tasks`・`task show --json`・`task list --json` のローカルの行に、本当の種類が出る。
- 種類で絞る (`list_tasks {resource_subtype: "milestone"}`・`task list --type milestone`・ビューの種類の条件):
  - `desk_query.go` の `listNoted`: ローカルを外すのを、`approval` とカスタムタイプのときだけにする。
  - `store.DeskTasks`: `f.Subtype` があれば `t.resource_subtype = ?` で絞る (`default_task` もそのまま)。
- 書き出し (`asagao local export`) と、消すときの書き残し (`desk-deleted.jsonl`)・上書きの書き残しは `DeskTaskRow` の JSON なので、`resource_subtype` が入る。前に書き残したもの (欄が無い) を戻すと `default_task` にする。戻す値が `default_task`・`milestone` 以外なら `default_task` にし、マイルストーンに開始日があれば開始日を外す (書き残しは手で書き換えられうる)。

## 5. 上げる・戻す・写す

### 5.1 上げる (`send_to_asana`・`task send`・TUI の `~`)

`DeskSendTask` のループで、上げる行ごとに `task.NewTask{…, Subtype: subtypeToSend(t.ResourceSubtype)}` (`default_task` は `""`)。根とサブタスクは同じループを通るので、サブタスクのマイルストーンも保つ。作成の payload の `resource_subtype` は #280 の `createSubtype` がそのまま積む (Asana の 1 回の作成で種類が決まる)。キャッシュの `local:` のタスクにも種類が入るので、上げている途中の行もキャッシュで `◆` になる。

- 開始日のあるマイルストーンは、2.2 でローカルに作れない。それでも (書き残しから戻したものなど) あれば、`createSubtype` が断り、上げる全体が何も積まずに失敗する。断りの文に「開始日を消してから上げ直してください」とタスクの gid を書く。
- Asana に置いたローカルのタスク (#151) を行き先なしで上げるときも、同じループなので種類を保つ。

### 5.2 dry_run

`app.DeskPreviewTask` に `ResourceSubtype string \`json:"resource_subtype"\`` (`tasks` と `kept_subtasks` の各タスク。いつも出す)。

```json
{"dry_run": {"tasks": [
  {"gid": "desk:a1", "name": "設計の合意", "resource_subtype": "milestone"},
  {"gid": "desk:a2", "name": "モックを作る", "resource_subtype": "default_task"}],
  "comments": [], "comments_sent": false}}
```

CLI の `task send --dry-run` は、作る行の説明の名前の頭に `◆ ` を付ける (`printSendPreview`)。

```
作るもの (API 移行):
  create_task  ◆ 設計の合意
  create_task  モックを作る
```

承認待ち (#246) の写しは dry_run と同じものから作るので、承認の画面にも種類が出る。

### 5.3 上げられずに戻る・Asana にあるか照合する

- `readmodel.DeskSentValues` に `ResourceSubtype string \`json:"resource_subtype,omitempty"\``。上げたときの種類を記録する。
- 戻す (`desk_return.go` の `returnTask`): キャッシュの `local:` のタスクの種類が、上げたときと違えば (上げている間に TUI で変えた、など) ローカルに書き戻す。ただし書き戻すのは `default_task`・`milestone` だけで、承認・カスタムタイプに変えられていたら書き戻さずに上げたときの種類のまま残す。マイルストーンに書き戻すとき開始日が残っていれば、開始日を外す。
- Asana にあると分かったとき (`desk.Kept`): `SentSubtype`・`Subtype` を足し、ローカルで種類を変えていれば、メモのタスクの「ローカルで変えたもの」の行に「種類: マイルストーン」を足す。

### 5.4 写す・移す (`copy_to_local`)

- `desk_copy.go` の `cachedTree` で `resource_subtype` も読み、`milestone` ならマイルストーンのまま写す (開始日はあっても写さない。Asana のマイルストーンは開始日を持たない)。
- `approval` とカスタムタイプのタスクは普通のタスクとして写し、`dropped` に `resource_subtype` を足す (今は黙って普通のタスクになる)。

### 5.5 GitHub に送る

`send_to_github` は種類を運ばない (draft・issue に種類は無い)。断らず、`github_dry_run` にも出さない。文書 (`docs/local.md`) に 1 行書く。

## 6. TUI

### 6.1 一覧・ボード・タイムライン

データが本当の種類を持てば、今の描き方で `◆` が付く。ローカルだけのプロジェクトの一覧:

```
 ⌂ 依頼 A 対応              Asana には送りません
┃ ○ ◆ 設計の合意                         12/20
┃   2 件のサブタスク
│ ○ モックを作る                 AI·2分
│   12/18
│   ○ ◆ モックの確認
│     12/19
│ ✓ ◆ 要件の聞き取り
│     12/10
```

Asana のタスクに混じるとき (マイタスクなど) は `⌂` のあとに `◆`: `○ ⌂ ◆ 設計の合意`。ボードのカードの枠は、Asana のマイルストーンと同じ金 (種類の色がローカルの青より先。`cardKind` の今の順)。`⌂` は今までどおりカードに出すので、色が無くても分かる。完了したマイルストーンの `◆` は灰色 (今と同じ)。

### 6.2 詳細

`renderDetailKind` の `!local` を外し、ローカルのタスクにも「種類」を出す (普通のタスクは、詳細ペインにフォーカスがあるときだけ。Asana のタスクと同じ)。

```
 ⌂ 設計の合意                          ローカル
 ──────────────────────────────────────────
 状態      未完了
 種類      ◆ マイルストーン
 期日      2026-12-20
 開始日    —
 親        —
```

### 6.3 種類を選ぶ

詳細の「種類」で `enter` を押すと、今の種類の選び窓を出す。ローカルのタスクでは「タスク」と「マイルストーン」だけを並べ、カスタムタイプは並べない (`deps.go` の `openSubtypePicker` で `t.Place.IsDesk()` を見る)。

```
 種類（設計の合意）
 ──────────────────────
   タスク
 > マイルストーン        今
 ──────────────────────
 ローカルのタスクは、タスクとマイルストーンだけを選べます
```

開始日のあるタスクをマイルストーンにしようとしたら、2.2 の断りを下の行に出して何も変えない。

### 6.4 上げる確認

`~` の確認の説明の行に、マイルストーンの数を足す。

```
 「設計の合意」を Asana の「API 移行」に上げますか
 ◆ マイルストーンのまま上げます。サブタスク 2 件（うちマイルストーン 1 件）、コメント 0 件
 Asana のプロジェクトのメンバーに見えます
 > やめる   上げる   コメントも上げる
```

根もサブタスクも普通のタスクなら、今の文のまま。

## 7. 文言 (i18n)

新しい組は `internal/app/text_desk.go` (断り 2 つ)・`internal/tui/text_desk.go` (クイック追加の知らせ、選び窓の下の行、上げる確認のマイルストーンの数) に置く。英語も同じ組で書く。

## 8. 文書

- `docs/local.md`: 使える項目に「種類 (タスク・マイルストーン)」。上げると種類を保つこと。GitHub には運ばないこと。
- `docs/mcp.md`: `create_task` の `resource_subtype` が `local_only` でも `milestone` を受けること。`send_to_asana` の dry_run の `resource_subtype`。
- `docs/cli.md`: `task create --local-only --type milestone`、`task update --type` がローカルでも働くこと。
- `docs/tui.md`: ローカルのクイック追加の `type:milestone`、詳細の種類。
- `docs/en/` の同じファイル。

## 9. テスト

1. 移行: 移行前の行が `default_task` になる (`storefile` の移行済みの store と、移行の前の版から上げる試験)。
2. 作る: MCP・CLI・TUI のクイック追加でマイルストーンができ、`get_task`・`list_tasks` が `milestone` を返す。開始日付き・`approval`・カスタムタイプは断り、何も作らない。
3. 変える: `update_task` でタスク ⇔ マイルストーン。開始日のあるタスクをマイルストーンにすると断る。同じ呼び出しで `start_on: ""` なら通る。マイルストーンに開始日を付けると断る。
4. 絞る: `list_tasks {resource_subtype: "milestone"}` にローカルのマイルストーンが入り、`approval` では入らない。
5. 上げる: 根がマイルストーン・サブタスクの 1 つがマイルストーンのとき、偽 Asana に届く作成の本文の `resource_subtype` がそれぞれ `milestone` で、普通のタスクには付かない。dry_run の各タスクに種類が出る。
6. 戻す: 上げている間に種類を変えてから作成を捨てると、ローカルに書き戻る。`approval` に変えていたら書き戻らない。
7. 写す: Asana のマイルストーンを写すとマイルストーン、承認を写すと普通のタスクで `dropped` に `resource_subtype`。
8. 書き残しから戻す: 欄の無い古い書き残しは `default_task`。開始日付きのマイルストーンは開始日が外れる。
9. TUI: ローカルのマイルストーンの行に `◆`、詳細に「種類」、選び窓が 2 つだけ (スナップショット)。
10. `--allow-write` で `update_task` の `resource_subtype` を許していないサーバーで、ローカルのマイルストーンの作成を断る。

## 決めること

1. **承認 (`approval`) の種類もローカルで受けるか。** 推す案: 受けない (マイルストーンだけ)。承認には状態 (承認待ち・承認・却下・修正依頼) があり、ローカルで持つと「手元で承認済みにして上げる」が Asana の承認の意味 (Asana で人が決める) とずれる。要る使い方があれば、状態を持たない「承認待ちとして上げる」だけを別の Issue で足す。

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
- **承認をローカルで受けないことは決まったこと** (要望者の返事、2026-12-18)。理由:
  - 承認には状態 (承認待ち・承認・却下・修正依頼) があり、ローカルで持つには状態の列と、その変え方・上げ方が要る。
  - 承認の状態は Asana で承認する人が決めるもの。手元で「承認済み」にして上げる流れは、その意味とずれる。
  - 要望者の使い方 (案をローカルに作り、人が確かめてから上げる) では、確かめるのは上げる前の人の目で、承認のタスクは要らない。
- カスタムタイプはプロジェクトに属し、ローカルのプロジェクトには無いので受けない。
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

`NewTask.Check` と `TaskChanges.Check(startOn, dueOn, subtype)` が、2.1 と 2.2 を確かめる (store も同じ関数で確かめ直す)。`TaskChanges.Empty()` と、完了だけの変更を見分けるところ (`store/desk_tasks.go` の `DeskUpdateTask`) にも `Subtype` を入れる (種類だけの変更が空振りしないように)。

ローカルで使える項目の表 `desk.TaskFields` (`capability.Of(PlaceDesk)` が読む) に `resource_subtype` を足す。MCP の `update_task` は `resolveDeskUpdate` より先にこの表で断る (`app/place.go` の `RefuseUnsupported`) ので、足さないと通らない。`approval_status`・`custom_type`・`custom_type_status` は足さない。承認とカスタムタイプは、項目ではなく値で断る (2.1 の文)。断りの文の「使える項目」の並び (`desk_route.go` の 2 か所の手書きの文と、`app/desk.go` の CLI 向けの文) にも種類を足す。

## 3. 作る・変える

### 3.1 スキーマの移行 (40)

```sql
ALTER TABLE desk_tasks ADD COLUMN resource_subtype TEXT NOT NULL DEFAULT 'default_task';
```

- 今ある行は全部 `default_task` になる (今は種類を持てなかったので、意味は変わらない)。
- CHECK は付けない (承認を足すときに表を作り直さないため)。値は domain と store で確かめる。
- 番号は 40。#292 (変更 approval-events) の移行 39 を先に取り込む予定のため。取り込むときにリーダーが確かめ直す。

`readmodel.DeskTaskRow` に `ResourceSubtype string \`json:"resource_subtype"\``。`desk_rows.go` の `deskTaskOwnColumns`・`scanDeskTask` に足す。`desk_tasks.go` の `createTask`・`DeskUpdateTask`、`desk_return.go` の `insertTask`、`desk_restore.go` の `restore` の INSERT に足す。

### 3.2 入り口

| 入り口 | 作る | 変える |
|---|---|---|
| MCP | `create_task {local_only: true, resource_subtype: "milestone"}`、`desk:` の `project`・`parent` に作るときも同じ | `update_task {gid: "desk:…", resource_subtype: "milestone"}` |
| CLI | `task create --local-only --type milestone` | `task type desk:… milestone` (開始日があれば `--start ""` も) |
| TUI | クイック追加 (`a`) の `type:milestone` | 詳細の「種類」で `enter` (6.3) |

- `app.Tasks.createOnDesk`・`CreateHere` (`desk_route.go`): `Subtype` を断る代わりに `task.ParseSubtype` で読み、`desk.CheckSubtype` を通して `desk.NewTask.Subtype` に入れる。`CustomType` は今までどおり断る。
- `--allow-write` で許可を絞ったサーバー: ローカルの作成でも、種類を渡したら `in.Allow(CreateKind{Subtype: …}, fields)` を呼ぶ (Asana の作成と同じく `update_task` の `resource_subtype` の許可に従う。今は fields があるときだけ呼んでいる)。
- `resolveDeskUpdate`・`updateOnDesk`: `resource_subtype` を断るものから外し、`desk.TaskChanges.Subtype` に渡す。`approval_status`・`custom_type`・`custom_type_status` は今までどおり断る。
- `update_task` の種類の許可は、今の `checkUpdateArgs` (`mcpserver/tasks.go`) が置き場所を問わず見る。
- `--allow-write` で `copy_to_local`・`send_to_asana` を許したサーバーでは、`resource_subtype` を許していなくても、Asana のマイルストーンを写して上げればマイルストーンを作れる。上げるときのローカルのカスタムフィールドの値と同じ扱いで、この 2 つは道具ごとの許可 (上げるもの全部を任せる) なので、変えない。文書 (`docs/mcp.md` の許可の節) に 1 行書く。
- 活動の記録は今の `update_task` のまま (新しい種類の活動は足さない)。
- MCP の `create_task` の `resource_subtype` の説明: 「Not for a local-only task」を「A local-only task takes default_task or milestone only」に。`update_task` の `resource_subtype` の説明にも同じ 1 文を足す。
- 種類を変えても、変えた人と時刻 (`changed_by`・`changed_at`) は普通の変更と同じに書く。

### 3.3 クイック追加

`app.ParseQuickAddDates` は、末尾の `type:<種類>` を `task.ParseSubtype` で読み、`default_task`・`milestone` なら `QuickAddResult.Subtype` に入れる。読めた `type:` の語は名前から外す (今は `type:` の語を全部名前に残している)。それ以外 (承認・カスタムタイプ・読めないもの) は今までどおり名前に残し、知らせる文を「ローカルのタスクはタスクとマイルストーンだけを選べるので、type: は名前に残しました」にする。期日と並べて書ける (`設計の合意 12/20 type:milestone`)。

## 4. 読む

- `deskTaskSummary` は `ResourceSubtype` を行の値にする。`get_task`・`list_tasks`・`task show --json`・`task list --json` のローカルの行に、本当の種類が出る。
- 種類で絞る (`list_tasks {resource_subtype: "milestone"}`・`task list --type milestone`・ビューの種類の条件。ローカルのプロジェクトのビューは種類の条件を持てないので、ビューで効くのは Asana のプロジェクトに置いたローカルのタスクだけ):
  - `desk_query.go` の `listNoted`: ローカルを外すのを、`approval` とカスタムタイプのときだけにする。
  - `store.DeskTasks`: `f.Subtype` があれば `t.resource_subtype = ?` で絞る (`default_task` もそのまま)。
- 書き出し (`asagao local export`) と、消すときの書き残し (`desk-deleted.jsonl`)・上書きの書き残しは `DeskTaskRow` の JSON なので、`resource_subtype` が入る。前に書き残したもの (欄が無い) を戻すと `default_task` にする。戻す値が `default_task`・`milestone` 以外なら `default_task` にし、マイルストーンに開始日があれば開始日を外す (書き残しは手で書き換えられうる)。

## 5. 上げる・戻す・写す

### 5.1 上げる (`send_to_asana`・`task send`・TUI の `~`)

`DeskSendTask` のループで、上げる行ごとに `task.NewTask{…, Subtype: subtypeToSend(t.ResourceSubtype)}` (`default_task` は `""`)。根とサブタスクは同じループを通るので、サブタスクのマイルストーンも保つ。作成の payload の `resource_subtype` は #280 の `createSubtype` がそのまま積む (Asana の 1 回の作成で種類が決まる)。キャッシュの `local:` のタスクにも種類が入るので、上げている途中の行もキャッシュで `◆` になる。

- 開始日のあるマイルストーンは、2.2 でローカルに作れない。それでも (書き残しから戻したものなど) あれば、`createSubtype` が断り、上げる全体が何も積まずに失敗する。断りの文に「開始日を消してから上げ直してください」とタスクの gid を書く。
- Asana に置いたローカルのタスク (#151) を行き先なしで上げるときも、同じループなので種類を保つ。

### 5.2 dry_run

`app.DeskPreviewTask` に `ResourceSubtype string \`json:"resource_subtype,omitempty"\``。Asana に上げる 3 つの道 (タスクの dry_run の `tasks`・`kept_subtasks`、プロジェクトを上げる dry_run の CLI `projectSendPreview` と MCP `mcpserver/desk.go`) は、行から下見の 1 件を作る 1 つの関数 `app.DeskPreviewOf(row)` を使い、種類をいつも入れる (`default_task` も)。GitHub の `Checklist` は同じ型を使うが種類を入れないので、`omitempty` で出ない (5.5)。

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

承認が必須のサーバー (#246) で上げると、承認の画面は作成の payload を `app.ApprovalCreateItems` で見せる。payload には `createSubtype` が種類を入れるので、「種類: マイルストーン」が出る。

### 5.3 上げられずに戻る・Asana にあるか照合する

- `readmodel.DeskSentValues` に `ResourceSubtype string \`json:"resource_subtype,omitempty"\``。上げたときの種類を記録する。
- 比べるときは、送った記録の種類の `""` (この変更の前に送り始めた記録) を `default_task` と同じに扱う。戻すとき (`returnTask`) と照合のとき (`Kept.Changed`・`KeptNotes`) の両方。そうしないと、変えていない種類を「変えた」と誤る。
- 戻す (`desk_return.go` の `returnTask`): キャッシュの `local:` のタスクの種類が、上げたときと違えば (上げている間に TUI で変えた、など) ローカルに書き戻す。ただし書き戻すのは `default_task`・`milestone` だけで、承認・カスタムタイプに変えられていたら書き戻さずに上げたときの種類のまま残す。書き戻しを全部当てたあとで、行がマイルストーンで開始日があれば開始日を外す (種類は上げたときのまま、開始日だけ書き戻るときも)。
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

Asana のタスクに混じるとき (マイタスクなど) は `⌂` のあとに `◆`: `○ ⌂ ◆ 設計の合意`。ボードのカードの枠は、Asana のマイルストーンと同じ金 (種類の色がローカルの青より先。`cardKind` の今の順)。枠の色は 1 つなので、複数行のカード (`boardcard.go` の `cardName`) でも、Asana のタスクに混じるローカルのタスクには `⌂` を `◆` の前に付ける (今はマイルストーンが勝って `⌂` が出ない。一覧の `taskName` と同じ並びにする)。1 行のカードは今も `⌂` を別に描く。完了したマイルストーンの `◆` は灰色 (今と同じ)。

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
- `docs/cli.md`: `task create --local-only --type milestone`、`task type` がローカルでも働くこと。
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
11. MCP の `update_task` でローカルの種類を変えられ、`approval_status` は断る。CLI の `task type desk:… milestone`。
12. プロジェクトを上げる dry_run に `milestone` が出て、`github_dry_run.checklist` に種類のキーが無い。
13. 種類の欄の無い古い送った記録で、戻しても照合しても `changed_at` もメモも変わらない。
14. `--require-approval` で上げると、承認の画面に「種類: マイルストーン」が出る。
15. TUI: Asana のプロジェクトに置いたローカルのマイルストーンの複数行のカードに `⌂ ◆`。

## 決まったこと

1. 承認 (`approval`) の種類はローカルで受けない。マイルストーンだけにする (2.1)。
2. `copy_to_local` はマイルストーンのまま写し (5.4)、種類で絞るとローカルのタスクも入れる (4 章)。どちらも要望者が確かめた。

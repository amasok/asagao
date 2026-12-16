# 設計: ローカルのプロジェクトの名前付きビュー (Issue #284)

今の作り (#242・#270・#271) を前提に、置き場所の検査と、ローカルのプロジェクトで使えるものを足す。

- `readmodel.SavedView` の `project` は今、数字の gid だけ (`app.validateView` の `isNumericGID`)。
- `app.Query.ViewProject`・`ResolveView` は、`ResolveProjectAny` が `PlaceDesk` を返すと `ErrViewNotAsana`。
- TUI の `viewsProject` (internal/tui/views.go) は、`sc.local`・`app.LocalOnly(sc.project)` で `""` を返す (タブの行も `` ` `` も出ない)。
- ローカルのタスクが持つ項目は `desk.TaskFields` (`name`・`notes`・`completed`・`due_on`・`start_on`) とセクション。担当者・タグは無く、ローカルのプロジェクトのタスクはカスタムフィールドも持てない (store の `desk_fields.go`: 「in a local project: none」)。グループ分けはセクションだけ (`capability.OpGroupBy` が無い)。
- ローカルのプロジェクトの gid は `desk:` と 16 桁の小文字の 16 進数 (store の `newDeskGID` = `randomID()`)。消して戻しても同じ gid (docs/local.md「消す・戻す」)。

## 1. ビューのキーと置き場所

### 1.1 キーは gid (決めること 1)

`views.toml` の `project` に、ローカルのプロジェクトの gid をそのまま書く。

```toml
[[view]]
project = "desk:8f3a1c0e5b7d2a94"
name = "未完了のボード"
mode = "board"

[[view]]
project = "desk:8f3a1c0e5b7d2a94"
name = "今週"
mode = "calendar"
status = "due_week"
columns = ["due"]
```

- 名前を変えても、ビューは付いたまま (gid は変わらない)。Asana のプロジェクトと同じ。
- 消して「⌂ ローカルの動き」から戻すと同じ gid で戻るので、ビューもそのまま使える (5 章)。
- 名前をキーにする案は選ばない: 名前を変えるとビューが外れ、同じ名前のローカルのプロジェクト (と Asana のプロジェクト) を区別できない。

### 1.2 `project` の検査 (`validateView`)

`project` は次のどちらかでなければならない (それ以外は今と同じく `project` の欄のエラー、ファイル全体を読まない)。

| 形 | 決まり |
|---|---|
| Asana | 今と同じ: 数字だけ、1〜64 桁 (`isNumericGID`) |
| ローカル | `desk:` のあとに `[0-9a-f]` がちょうど 16 個 (新しい `isDeskViewGID`)。大文字・空白・`desk:` だけ・17 桁以上はエラー |

- 16 進数の桁を決めて受けるのは、手で書いたファイルやエージェントの入力に、制御文字・長い文字列・`desk:` の後ろに何でも、を許さないため。store が作る形と同じ。
- 検査は store を読まずにできる (今の `ValidateView` と同じく、キャッシュを見ない)。
- エラーの文 `tViewProject` を「Asana のプロジェクトの gid (数字) か、ローカルのプロジェクトの desk:… (16 桁の 16 進数) にしてください」に変える。

### 1.3 どちらのビューかで変わる検査

`validateView` は、`project` が `desk:` で始まるとき、2 章の「使えないもの」を **書いていない** ことも確かめる (キャッシュを見ずに、形だけで決まるため)。合わなければ、その鍵の欄のエラー (`tViewDeskOnly`「ローカルのプロジェクトのビューには書けません」)。

- 手で書いたファイルにそれがあれば、今の決まりどおりファイル全体を読み込みのエラーにする (保存・削除もしない)。理由と鍵がエラーに出るので、手で直せる。
- 手で書いた既定値 (`where = "all"`・`tag_match = "any"`・`assignees = ["any"]`) も、ローカルのプロジェクトのビューでは書けない鍵として断る (そのファイルは全体が読めなくなる)。厳しめだが、黙って受けると何を許すかが分かりにくい。docs/features.md に書く。
- 「外して読む」案は選ばない: 黙って外すと、ファイルを書き直したときに値が消える (上書きで残す、という #242 の決まりと合わない)。

数の上限 (1 プロジェクト 20 個・全体 500 個・16KB・1MiB) は今と同じで、ローカルのプロジェクトも 1 つのプロジェクトとして数える。

## 2. 使える条件と列 (決めること 3)

| 鍵 | Asana のプロジェクト | ローカルのプロジェクト | 理由 |
|---|---|---|---|
| `mode` | 4 つ | 4 つ (`list`・`board`・`timeline`・`calendar`) | `v` でもう 4 つとも使える。ボードはセクション、タイムラインは開始日・期日、カレンダーは期日 |
| `status` | 5 つ | 5 つ (`open`・`due_week`・`overdue`・`completed`・`all`) | 完了と期日はある |
| `tags`・`tag_match` | ○ | × | タグが無い |
| `assignees` | ○ | × | 担当者が無い |
| `fields` | ○ | × | ローカルのプロジェクトのタスクはフィールドを持てない |
| `group_by` | ○ | × (空だけ = セクション) | `OpGroupBy` が無い |
| `where` | `all`・`local`・`asana` | 書かない | いつもローカルのタスクだけ (下) |
| `columns` | `assignee`・`due`・`tags`・`field:`・`none` | `due`・`none` | 期日だけが値を持つ |

- **`where`**: ファイルには書かない (`validateView` は `desk:` のビューの `where` を `""` か `local` だけ受ける。`all`・`asana` はエラー)。CLI の `--where local`・MCP の `where: "local"` は受けて、書かずに保存する (`Compact` で落とす)。`asana`・`all` は「ローカルのプロジェクトのビューは、いつもローカルのタスクだけです」のエラー。
  - 一覧を取るとき (`ViewWhere`) は `""` で `WhereWritable` を返すが、`ListTasksNoted` が `desk:` のプロジェクトで `WhereLocal` にするので、ローカルのタスクだけになる (今と同じ道)。
- **`columns`**: `["due"]`・`["none"]`・書かない (プロジェクトの設定に従う) の 3 通り。少ないが、期日を出す・何も出さない・出さないを切り替えたい場面 (メモの一覧) はある。
- 返事待ち (#282) は条件にしない (決めること 4、7 章)。

## 3. TUI

### 3.1 タブの行

ローカルのプロジェクトでも、ビューがあれば見出しの下にタブの行を出す (形は #242 の 3.1 と同じ)。

```
 asagao  ⌂ 調査メモ                                          同期 12:03
  [未完了]
  [1 未完了のボード]  2 今週  3 終わったもの                      ` ビュー
┌ 調べる ──────────┐┌ 書く ────────────┐┌ 確かめる ────────┐
│ ○ ログの形を見る  ││ ○ 設計を書く     ││ ○ 再現する       │
│            12/18 ││                  ││            12/20 │
└──────────────────┘└──────────────────┘└──────────────────┘
```

- `viewsProject` は、ローカルのプロジェクト (`sc.local`、`app.LocalOnly(sc.project)`) でもその gid を返す。GitHub の Project・My Tasks・ローカルの動き・受信箱では今と同じく `""`。
- `1`〜`9`・`` ` `` (一覧・保存・上書き・削除) は、ローカルのプロジェクトでも同じに動く。keymap の `views` の `ready` はもう `viewsReady` なので、`viewsProject` を変えるだけで出る。
- オフラインでも使える (ビューは `views.toml`、タスクは store だけ)。

### 3.2 今の状態とビュー (`currentView`・`applyView`)

ローカルのプロジェクトでは、2 章の「使えないもの」を今の状態に入れない。

- `currentView`: `Tags`・`Fields`・`Assignees`・`TagMatch`・`GroupBy`・`Where` を空にする。`Columns` は `due` と `none` だけを残す (3.3)。こうして、保存するビューはいつも 1.3 を通る。
- `applyView`: 表示形式・状態・列を流し込み、タグ・項目・担当者の条件を外す (今と同じ「軸ごとに置き換え、無ければ外す」)。**`m.list.where` は変えない** (ローカルのプロジェクトでは効かない値なので、ほかの Asana のプロジェクトへ移ったときの「すべて / ローカルだけ」を変えないため)。グループ分けの記憶は `SetGroupBy(project, "")` で今と同じ。
- `flowViews`: ローカルのプロジェクトのビューは `f.Where = ""` にする (手で書いた `where = "local"` のビューも、`currentView` と同じ形にして `*` を付けないため)。
- 比べ方 (`Same`) は今のまま。上の 2 つが同じ形を作るので、切り替えた直後に `*` は付かない。
- ローカルのプロジェクトで `T` などでタグを付けた状態 (今も一覧は空になり「タグ・担当者はありません」と出る) は、ビューの比べ方には入らない (`*` も付かない)。

### 3.3 `"` (カード・行の項目)

ローカルのプロジェクトでは、`"` の一覧に「期日」だけを出す (担当者・タグは値が無く、選んでも何も出ないため)。

```
┌ カードの表示: 調査メモ (ビュー「今週」: 1 個) ─┐
│ > [x] 期日                                      │
│   ────────                                      │
│   ↺ ビューの列を外す (プロジェクトの設定に従う) │
└─────────────────────────────────────────────────┘
```

- プロジェクトの設定 (`cardFields`) に前から担当者・タグがあっても、ローカルのプロジェクトでは出さない (`shownItems` で落とす)。設定は書き換えない。
- ビューを選んだまま変えたら `*` が付き、上書きで `columns` に入る (#271 と同じ)。全部外すと `["none"]`。

## 4. CLI・MCP

`ViewProject` と `ResolveView` が、ローカルのプロジェクトを受ける。

- `ViewProject(arg)`: 数字か `desk:` の 16 桁 (1.2) なら、そのまま受ける (store に無くても。消したプロジェクトのビューを一覧・削除できるように)。それ以外は `ResolveProjectAny` で探し、`PlaceAsana` か `PlaceDesk` なら gid、GitHub は `ErrViewNotAsana` (文を「ビューは Asana のプロジェクトとローカルのプロジェクトに作れます」に)。
  - `desk:` で始まるが形が合わない (`desk:XYZ`) ものは探さずに `project` のエラー (`tViewProject`)。
  - 名前が Asana のプロジェクトとローカルのプロジェクトの両方に当たるとき、`ResolveProjectAny` は今どおり Asana のほうを選ぶ。docs に「ローカルのほうは `desk:…` で」と書く。
- `ResolveView` (保存の道) は、`desk:` のプロジェクトを store で確かめる。`ResolveProjectWhere` は `desk:` で始まる引数を store を見ずに返すので、ここで足す。
  1. 引数が `desk:` で始まるなら、先に `isDeskViewGID` (1.2) を見る。合わなければ `project` のエラー。
  2. `Desk.DeskProject` でプロジェクトがあり、上げ済み (上げた印) でないことを確かめる。無い・上げ済み・`q.Desk == nil` は `project` のエラー (`tViewDeskGone`「そのローカルのプロジェクトはありません (消したか、Asana に上げました)」)。
  - こうして、エージェントが無い gid に 20 個ずつ保存して全体の上限 (500) を埋めることを防ぐ。store を見ずに受けるのは `ViewProject` (一覧・削除・`--view` の読み取り) だけ。
- `ResolveView`: プロジェクトが `PlaceDesk` なら、1.3 と 2 章の決まりで先に断る (`tags`・`fields`・`assignees`・`group_by`・`where` の `all`/`asana`・`columns` の `assignee`/`tags`/`field:`)。タグ・フィールド・担当者を gid に直す道 (`BuildFilter`・`viewTagGIDs` など) は通らない。`columns` は今の `parseViewColumns` (大文字・前後の空白を許す) のあとで決める。
  - `group_by` は、引数の `groupBy` (CLI の `--group-by`、MCP の `group_by`) が空でないときに断る (`ResolveView` は最初に `in.GroupBy` を空にするので、それを見ると黙って捨てることになる)。
  - `where` の検査 (`parseViewWhere`) はプロジェクトを決める前に動くので、`github` などの文 `tViewWhere` から「ビューは Asana のプロジェクトのものなので」を外し、「all・local・asana のどれか」だけにする。`ErrViewNotAsana` は GitHub の Project だけを断るものになるので、名前を `ErrViewOnGitHub` に、文を「GitHub の Project にはビューを作れません」に変える。
  - 断るときのエラーは、どの鍵かと、使えるもの (`--mode`・`--status`・`--column due|none`) を挙げる。

```
$ asagao views save 今週 --project desk:8f3a1c0e5b7d2a94 --mode calendar --status due_week --column Due
「今週」を保存しました

$ asagao views save 急ぎ --project 調査メモ --tag 急ぎ
Error: view "急ぎ" of project "desk:8f3a1c0e5b7d2a94": tags: ローカルのプロジェクトのビューには書けません (使えるのは mode・status・columns の due と none)

$ asagao views list
調査メモ (ローカル)   1  未完了のボード  board
調査メモ (ローカル)   2  今週            calendar due_week columns=due
新居                  1  担当者別        group_by=assignee
```

- `views list`・`list_views`: `ViewListing` に `local bool` (`json:"local,omitempty"`) と `sent bool` (`json:"sent,omitempty"`) を足し、表では名前のあとに「(ローカル)」。名前は store のローカルのプロジェクト (`DeskProject`) から読む。
  - `DeskProject` は上げたプロジェクトの行も返すので、上げ済みなら `missing` と `sent` にする (表は `desk:… (上げました)`)。
  - 無い (`ErrNotFound`)・`q.Desk == nil`・ほかのエラーは、一覧全体を失敗にせず `missing` にする (表は `desk:… (ありません)`)。
- `task list --project <ローカル> --view <名前>`・`list_tasks {project, view}`: 今の `ViewSpec` の道のまま (`ViewProject` が広がるだけ)。
- MCP の `save_view` の `project` の説明を「Asana のプロジェクトかローカルのプロジェクト (gid・名前・desk:…)」に、`where`・`tags` などに「ローカルのプロジェクトでは使えない」を足す。`allow.go`・`LocalOnlyHookRules` は変えない (`save_view` は今も `views.toml` だけを書く)。
- 監査 (`[audit]`)・`views-kept.jsonl` は今と同じ (`project` に `desk:…` が入るだけ)。

## 5. 消したとき・上げたとき (決めること 2)

### 5.1 消したとき

ビューは消さずに残す (今の Asana のプロジェクトがキャッシュから消えたときと同じ)。

- `views list`・`list_views` は `missing: true` (表は `desk:… (ありません)`)。`views rm --project desk:… <名前>`・`delete_view` で消せる。
- 「⌂ ローカルの動き」から戻すと、同じ gid なので、ビューもそのまま使える。
- 一緒に消す案は選ばない: 戻したときにビューが戻らず、`views.toml` と store を 1 つの操作で書くことになる (片方だけ書けたときの扱いが要る)。消したビューは 1 プロジェクトで 20 個までなので、残しても全体の上限 (500) をすぐには埋めない。
- 残ったビューは上限に数える。`views list` で `missing` のものをまとめて消す操作は、今回は足さない。

### 5.2 Asana に上げたとき

ローカルのプロジェクトを上げると (`project send`)、Asana に新しい gid のプロジェクトができ、`desk:` の gid は「上げた印」になる。

- ビューは `desk:` の gid に残り、`views list` では `missing`・`sent` (「(上げました)」) になる。上げ済みの gid には新しく保存できない (4 章)。
- 上げた先へ自動で移すことはしない: `where` を持たない・条件の少ないビューを Asana のプロジェクトに移すと、上げた先では「すべて (Asana とローカル)」の意味に変わる。必要なら、上げた先で保存し直す (docs/local.md に書く)。

## 6. #281・#282 との関係

- **#281** (`asagao --project desk:… --view <名前>`): 起動の引数の設計 2.2 は「`viewsProject() != ""` ならビューを当てる」なので、3.1 で `viewsProject` が広がれば、そのまま効く。#281 の「ローカルのプロジェクトなので名前付きビューを当てられません」の文は、この変更が先に入れば使わなくなる。後に入るほうが、その文と docs を直す (tasks.md 3.1)。#281 の設計の `desk:` の gid の例 (`desk:01JF…`、31 文字) も、実際の形 (`desk:` と 16 桁の 16 進数、21 文字) に直す。
- **#282** (返事待ち): 7 章。

## 7. 返事待ちを条件にするか (決めること 4)

この変更では入れない (勧め)。

- #282 の設計では、返事待ちは TUI のサイドバーの「⌂ 返事待ち」の一覧と、CLI・MCP の `--awaiting-reply` で出す。TUI の一覧の絞り込みのキー (`f` など) には無いので、ビューの「今の表示を保存」で作れない。条件にすると、CLI・MCP からしか作れないビューになる。
- `views.toml` の新しい鍵 (`awaiting_reply = true`) は、前の版の asagao でファイル全体が読めなくなる (`where`・`columns` と同じ)。
- 入れるなら、#282 とこの変更が入ったあとに別の Issue で、TUI の `f` に「返事待ち」を足すのと一緒に設計する。

## 8. 型と置き場所

| 場所 | 変えること |
|---|---|
| `internal/app/views.go` | `isDeskViewGID`、`validateView` の `project` と `desk:` の決まり (1.2・1.3)、`tViewProject`・`tViewNotAsana` の文、`tViewDeskOnly`・`tViewDeskWhere`・`tViewDeskGone`、`tViewWhere` の文、`ErrViewNotAsana` → `ErrViewOnGitHub`、`ViewProject`・`ResolveView` (4 章)、`ListViews` の名前と `Local` |
| `internal/readmodel/views.go` | 変えない (`Compact` は `where = "local"` を落とさないので、`ResolveView` で `desk:` のときに空にする) |
| `internal/tui/views.go` | `viewsProject`、`flowViews`・`currentView`・`applyView` (3.2) |
| `internal/tui/cardfields.go` | `shownItems`・`refreshCardFields` でローカルのプロジェクトは期日だけ (3.3) |
| `internal/cli/views.go`・`internal/mcpserver/views.go` | フラグ・引数の説明、`views list` の「(ローカル)」 |
| docs | `features.md` (ビューの節: ローカルのプロジェクト、使えるもの、前の版で読めないこと)・`local.md` (消す・上げるとビュー)・`tui.md`・`cli.md`・`mcp.md` と `docs/en/` |

## 9. テストの観点

1. `validateView`: `desk:` + 16 桁は通る。15・17 桁、大文字、`desk:`、`desk:../x`、制御文字はエラー。`desk:` のビューに `tags`・`assignees`・`fields`・`group_by`・`where = "asana"`/`"all"`・`columns = ["tags"]`/`["field:1"]` を書いたファイルは、その鍵のエラーで全体を読まず、保存も削除もしない。`where = "local"`・`columns = ["due"]`/`["none"]` は通る。
2. 今のファイル (数字の gid だけ、`where`・`columns` あり) が、変わらず読めて同じ一覧になる。
3. `ViewProject`: 消したローカルのプロジェクトの gid を受け、`views rm` で消せる。名前で探して `desk:` を返す。GitHub の Project はエラー。
4. `ResolveView`: CLI の `--column Due` が `["due"]` で入る。`--where local` は書かれない。`--tag`・`--group-by assignee` などはエラーで何も書かない。store に無い `desk:0000000000000000`・上げ済みの gid・`desk:XYZ` は `project` のエラー。
3b. `ListViews`: 上げたプロジェクトのビューは `missing`・`sent`。`q.Desk` が無くても一覧は失敗しない。
5. `task list --project <ローカル> --view 今週` が、そのプロジェクトの今週が期日の未完了のローカルのタスクを返す。
6. TUI: ローカルのプロジェクトでタブの行が出て、`2` でカレンダーと `due_week` に変わり、`*` が付かない。`` ` `` で保存したビューが 1.3 を通る (タグを付けた状態からでも)。手で書いた `where = "local"` のビューを当てても `*` が付かない。Asana のプロジェクトで「ローカルだけ」にしてからローカルのビューを当て、Asana のプロジェクトに戻ると「ローカルだけ」のまま。`"` が期日だけを出す。
7. 1 つのローカルのプロジェクトで 21 個目はエラー。

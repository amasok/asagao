# 設計: 作るときに種類とカスタムフィールドを決められるようにする (Issue #280)

## 0. 今の作り

- MCP の `CreateTaskInput` (`mcpserver/io.go`) と `app.CreateTaskInput` (`app/tasks.go`) には、種類とフィールドが無い。`update_task` には `resource_subtype`・`custom_type`・`custom_fields` がある。
- `outbox.CreateTask` は `ResourceSubtype`・`CustomType`・`CustomFields` を持てる。`pushCreate` (`sync/push_tasks.go`) は payload の欄をそのまま Asana の `POST /tasks` に渡す。`custom_fields` を持つ作成は、オプションの作成・フィールドの追加が積まれていれば待つ (`waitsForField`)。
- まだ送っていない作成に同じ呼び出しから変更を足すと、作成の payload に畳まれる: 種類は `updateTaskLocal` が `MergeFields` で、フィールドは `setCustomFieldTx` が `EditPayload` で入れる。カスタムタイプだけは畳まず、作成のあとに送る `update_task` の行にする (`TouchesCustomType`、#59)。
- 承認待ちは 1 回の呼び出し (`approval.Decision` の ID) ごとに 1 件。別の呼び出しから、承認待ちの行を変えると `approval.ErrFold`。
- `task.CheckMilestoneStart` は、マイルストーンに開始日を付ける変更を積む前に断る。`store.ResolveCustomField` は**タスク**のフィールド (値と、入っているプロジェクトのフィールド) から探す。作る前のタスクには使えない。

## 1. 入力

### 1.1 MCP の `create_task`

```json
{"name": "create_task", "arguments": {
  "name": "β版リリース", "project": "開発", "due_on": "2026-12-25",
  "resource_subtype": "milestone",
  "custom_fields": {"優先度": "高", "見積もり": 3}
}}
```

`CreateTaskInput` に 2 つ足す。

| 引数 | 型 | 説明 (jsonschema の文の要点) |
|---|---|---|
| `resource_subtype` | string | `default_task`・`milestone`・`approval`、または `project` のカスタムタイプの名前か gid (カスタムタイプは作成のあとに付く)。`start_on` と `milestone` は一緒に使えない |
| `custom_fields` | object | `project` のカスタムフィールドを名前か gid で。値の書き方は `update_task` と同じ (enum は選択肢の名前、multi_enum は名前の配列、数、文字、日付、人)。`null`・空文字は使えない。`project` が要る (サブタスク・My Tasks では使えない) |

返事 (`WriteOutput`) の形は変えない。カスタムタイプを渡したときは、`note` に「カスタムタイプは作成のあとに付けます (同じ承認待ち)」を足す。

### 1.2 CLI の `task create`

```
$ asagao task create "β版リリース" --project 開発 --due 2026-12-25 \
    --type milestone --field 優先度=高 --field 見積もり=3
Created: β版リリース (local:…) — sent
```

- `--type <種類>`: MCP の `resource_subtype` と同じ。
- `--field <名前>=<値>`: 繰り返せる。cobra の `StringArray` で受ける (`StringSlice` は `,` で割るので、multi_enum の `タグ=A,B` が壊れる)。最初の `=` で分ける (名前に `=` を含むフィールドは gid で指す)。値は文字として `ParseFieldValue` に渡す (multi_enum・人は `,` 区切り。`task field` と同じ)。`=` が無い・値が空なら断る。
- `--quick` と一緒に使える。`--dry-run` も今のまま (写しの上で実行)。

### 1.3 書く前の検査 (app)

`app.CreateTaskInput` に `Subtype string` と `Fields map[string]any` を足す。`createInAsana` は、今の検査 (期日・開始日・担当・作る先) のあとに、次の順で確かめる。どれかで断ったら何も書かない (`*FieldError`)。

1. **種類** (`resource_subtype`): `task.ParseSubtype`。読めなければ、作る先のプロジェクトのカスタムタイプから名前か gid で探す (store に `ProjectKind(projectGID)` を足す。`TaskKind` の選択肢をプロジェクトから作る部分を分ける)。プロジェクトが無い (サブタスク・My Tasks) ならカスタムタイプは断る (「カスタムタイプはプロジェクトに作るときだけ」)。見つからなければ、今の `tSubtypeOrCustom` と同じく使える名前を並べて断る。
2. **マイルストーンと開始日**: `task.CheckMilestoneStart(task.SubtypeDefault, "", {"resource_subtype": 種類, "start_on": 開始日})` (開始日が空なら渡さない)。断りは `start_on` の `*FieldError` (「マイルストーンには開始日を付けられません。start_on を外してください」)。Asana はマイルストーンの開始日を 400 で断る (#62) ので、積む前に止める。カスタムタイプのタスクは開始日を持てるので通す。
3. **フィールド** (`custom_fields`):
   - プロジェクトが無ければ断る (「カスタムフィールドは project に作るときだけ。サブタスクには作ったあとで update_task」)。
   - 作る先のワークスペースで、Asana がカスタムフィールドを 402 で断ってから `plan.RecheckAfter` 経っていなければ断る (`planOffered(plan.CustomFields, ws)`、今の `refused` と同じ文)。
   - 名前は、プロジェクトのフィールド (`project_custom_fields`) から、`ResolveCustomField` と同じ決まり (gid か名前の完全一致 (大小を無視)、なければ一意な部分一致、複数なら候補を並べて断る) で探す。store に `ResolveProjectCustomField(projectGID, arg)` を足す (`ResolveCustomField` と探す部分を共有)。
   - 2 つの名前が同じフィールドに当たったら断る (「同じフィールドを 2 回」)。
   - 書けないフィールド (式・読み取り専用、`Editable` が false) は断る。
   - 値は `ParseFieldValue` (`update_task` と同じ)。`null`・空文字・空の配列は断る (作るタスクには消す値が無い。typo を見逃さない)。無い選択肢は、`update_task` と同じく候補を並べて断る (`add_missing_options` は作成には無い)。
   - 名前は鍵を `TrimSpace` してから探す。名前と値の大きさは `update_task` と同じ上限 (文字は 1 行の決まりは無く、`ParseFieldValue` の上限)。鍵の数は、プロジェクトのフィールドの数を超えると必ずどれかが重なるか見つからないので、別の上限は置かない。
4. 解決した種類とフィールドを `task.NewTask` に入れる (2 章)。

順番を決めておくのは、1 回の呼び出しで最初の誤りだけを返すため (今の `ResolveUpdate` と同じ)。エラーの文に出す名前 (フィールド・選択肢・カスタムタイプ) は store から読むので、driver の termsafe を通る。入力の鍵をそのまま文に戻すときは、今の `ResolveCustomField` の断りと同じく `%q` で出す。

## 2. 積む (store)

`task.NewTask` に足す。

```go
Subtype    string                 // "" or default_task: not sent
CustomType string                 // gid of a custom type: set after the create
Fields     []readmodel.FieldWrite // resolved values (stored form)
```

`CreateTaskLocal` の 1 つのトランザクションで、次を全部書く (どれかが失敗したら全部書かない)。

1. `createTaskTx` が作成の行を積む。`Subtype` が `milestone`・`approval` なら payload の `ResourceSubtype` と `tasks.resource_subtype` に入れる。
2. `Fields` を 1 つずつ `setCustomFieldTx` で書く。今の作りで、まだ送っていない作成の `CustomFields` に畳まれ、キャッシュの `task_custom_fields` にも入る (一覧・詳細にすぐ出る)。
3. `CustomType` があれば `updateTaskLocal(tx, gid, {resource_subtype: custom, custom_type: gid})`。今の作りで、作成のあとに送る `update_task` の行になる。

同じ呼び出し (同じ `approval.Decision`) の書き込みなので、承認が要るときは 1〜2 行が 1 件の承認待ちに入る。タグは今のまま、作成のあとの別のトランザクション (失敗しても作成は残る)。

## 3. 送る (sync)

- `pushCreate` は今のまま `resource_subtype` と `custom_fields` を `POST /tasks` に渡す (足すのはテストだけ)。
- **フィールドを断られたとき**: 作成が `custom_fields` を持ち、Asana が次のどれかで答えたら、フィールドだけを取りやめ、残りの作成をすぐに送り直す (`startOnWithdrawn` と同じ形の `fieldsWithdrawn`)。
  - 402: ワークスペースに `plan.CustomFields` の断りを記録する (以後、1.3 の 3 で積む前に断る)。理由は `PlanUnavailableMessage(plan.CustomFields)`。
  - 400・403・422 で、答えがフィールドか選択肢の gid を名指ししている (`rejectedFields` と同じ見分け方を、ローカルだけのタスクの送り以外にも使えるようにする)。理由は Asana の答え。
  - 取りやめたフィールドは、`discarded_changes` に 1 件ずつ (フィールドの名前と値の表示) 記録し、送った結果 (`PushResult.Discarded`) に出す。キャッシュの `task_custom_fields` からも外す。
  - Asana は 4xx の作成を作っていないので、送り直しで二重にはならない。
  - 名指しの無い 400 などは今のまま (失敗として残る)。
- 開始日もある作成の 402 は、フィールドを先に取りやめる (カスタムタイプを先に外す今の決まりと同じ)。送り直しがまた 402 なら、今の開始日の扱い (取りやめ、`plan.StartOn` を記録) になる。
- 種類の 4xx: 作成の種類 (`milestone`・`approval`) は無料のプランでも使えるので、特別な扱いは足さない。マイルストーンと開始日は積む前に断るので届かないが、届いたら今の `isMilestoneStartRefused` が開始日を外す。
- カスタムタイプは今の `update_task` の送り (`push_customtypes.go`) のまま。402・400・403・422 なら種類とステータスだけを取りやめる。
- 照合 (送れたか分からない作成を探す `findCreatedTask`) は変えない。名前・期日・担当・説明で探す。

## 4. 入り口ごとの決まり

### 4.1 ローカルだけのタスク (`local_only`・`desk:` の親・プロジェクト)

- `resource_subtype` は断る。ローカルだけのタスクは種類を持たない (`update_task` で `desk:` に渡したときと同じ `DeskUnsupportedError`)。
- `custom_fields` は、置いた先が Asana のプロジェクト (`--project` が Asana のプロジェクト) か Asana のタスクの下なら、その先のフィールドのローカルの値として書く (#151 段 3。`update_task` で `desk:` に渡したときと同じ決まり: 選択肢は足せない)。置いた先がローカルのプロジェクトなら断る。
- 書く前に全部確かめ、作成と値を 1 つのトランザクションで書く (store のローカルの作成に値の組を渡す)。Asana には何も積まない。

### 4.2 GitHub

`gh:` の親・プロジェクトには今のまま書かない (読み取りだけ)。

### 4.3 確認札の必須 (`[write] require_confirm`)

作成のカスタムフィールドは、確認札の対象にしない。`create_task` 自体が札の対象外で、作るタスクには「前」の値が無く、札で守る「知らないうちに既存の値を変える」が起きないため。docs/mcp.md・docs/agents.md の「対象と対象外」の表に、`create_task`・`task create` のフィールドは対象外と書く。

### 4.4 承認の画面

承認待ちの作成の行 (`format` の詳細、TUI の承認の画面と Web の承認) に、次を足す。人が承認する中身を全部見えるようにするため。

```
作成: β版リリース
  種類: マイルストーン
  優先度: 高
  見積もり: 3
  説明: …
```

- 値は `FieldValueDisplay` で表示の文にする (gid ではなく選択肢・人の名前)。フィールドの名前と値は Asana から来た文字列なので termsafe を通す (store の driver)。
- カスタムタイプは、同じ承認待ちの `update_task` の行に今どおり出る。

## 5. 文書

- docs/mcp.md: 道具の表の `create_task`、`create_task` の節に例、承認待ちの節に「種類・フィールドは `create_task` で一緒に渡すと 1 件にまとまる」、確認札の対象外。
- docs/agents.md: マイルストーンの作り方 (1 回の `create_task`)、承認待ちで 2 回に分けると断られること。
- docs/cli.md: `task create` の `--type`・`--field`。
- docs/local.md: ローカルだけのタスクでの扱い (4.1)。
- それぞれ `docs/en/` も。

## 6. 段 2: クイック追加の `type:`

TUI の作成 (`a`・`S`) は 1 行の入力なので、クイック追加の文法に種類を足す。CLI の `task create --quick` も同じ文法を使う。

```
┌ タスクを追加 ─────────────────────────────┐
│ β版リリース 12/25 type:milestone          │
└───────────────────────────────────────────┘
作成: β版リリース  期日: 12/25  種類: マイルストーン
```

- 末尾から読む語に `type:<種類>` を足す。値は `task.ParseSubtype` が読むもの (`milestone`・`マイルストーン`・`approval`・`承認`・`task`) と、作る先のプロジェクトのカスタムタイプで空白を含まない名前。
- 読めない `type:…` は、`due:…` と同じく読むのを止め、名前に残し、ステータス行に「読まなかった: type:…」を出す。
- `type:` が 2 つあれば、末尾に近いほうを使い、もう一方で読むのを止める (今の期日と同じ)。
- マイルストーンと開始日: TUI のクイック追加は開始日を読まないので、ぶつからない。カレンダーで選んだ日は期日なので、そのまま使う。
- `ParseQuickAdd` の結果 (`QuickAddResult`) に `Subtype` (と `CustomType`) を足し、`CreateHereInput` にも同じ欄を足して 2 章の store に渡す。
- TUI の作成でカスタムフィールドは入れない。TUI の書き込みは承認を通らないので、作ってすぐ詳細 (`enter`) で変えれば足りる。

## 7. 試すこと

- MCP: `resource_subtype: milestone` と `custom_fields` で作ると、outbox は `create_task` 1 行で、payload に両方がある。オンラインなら偽の Asana の `POST /tasks` の本文に `resource_subtype` と `custom_fields` (gid → API の値) が入る。
- 承認が要る設定 (`--require-approval`) で、同じ呼び出しが承認待ち 1 件になり、承認すると 1 回で作られる。カスタムタイプを渡すと、承認待ち 1 件に `create_task` と `update_task` の 2 行。
- 断り (何も書かない、outbox もキャッシュも変わらない): マイルストーン＋`start_on`、プロジェクト無しの `custom_fields`、無いフィールド、2 つの名前が同じフィールド、`null` の値、無い選択肢、読めない種類、プロジェクト無しのカスタムタイプ、402 を記録したワークスペース、`local_only` の `resource_subtype`。
- 作成の 402 で、フィールドだけが取りやめになり、タスクは作られ、`Discarded` に理由が出て、`plan.CustomFields` が記録される。名指しの 400 でも同じ (記録はしない)。名指しの無い 400 は今どおり失敗。
- `local_only` で Asana のプロジェクトに置くと、フィールドがローカルの値になり outbox に積まれない。ローカルのプロジェクトなら断る。
- CLI: `--field タグ=A,B` (multi_enum) が 2 つの選択肢になる。`--field 名前` (`=` 無し) と `--field 名前=` は断る。
- 承認の画面の詳細に種類とフィールドの表示が出る。フィールドの名前の制御文字は取り除かれる。
- 段 2: `β版 type:milestone` が種類になる。`β版 type:foo` は名前に残り、ステータス行に出る。

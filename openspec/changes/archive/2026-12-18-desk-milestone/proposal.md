# ローカルのタスクでもマイルストーンを作り、種類を保って Asana に上げる (Issue #293)

振る舞いを足す変更。スキーマの移行が 1 つある (`desk_tasks` に `resource_subtype` の列)。

## なぜ

- 要望者は、依頼を受けたらまず asagao のローカル (`desk:`) にタスクとマイルストーンの案を作り、人が確かめてから `send_to_asana` で Asana に上げている。
- 今のローカルのタスクは種類を持てない。`create_task` の `resource_subtype` は「Not for a local-only task」で、ローカルに渡すと断る (`internal/app/desk_route.go` の `createOnDesk`・`CreateHere`)。#280 で作るときに種類を決められるようになったが、対象は Asana のタスクだけだった。
- そのため今は、名前の頭に印を付けた普通のタスクとして作り、Asana に上げたあとに人が種類を変えている。

## 何を変えるか

- **ローカルのタスクに種類を持たせる** (design.md 2 章): `desk_tasks.resource_subtype` (`default_task` か `milestone`)。マイルストーンは Asana と同じく開始日を持てない。承認 (`approval`) とカスタムタイプは、今までどおりローカルでは断る。
- **作る・変える** (design.md 3 章): MCP の `create_task(local_only: true, resource_subtype: "milestone")`、CLI の `task create --local-only --type milestone`、TUI のクイック追加の `type:milestone`。作ったあとの種類の変更 (`update_task`・`task type`・TUI の詳細の「種類」) もローカルで受ける。
- **読む** (design.md 4 章): `get_task`・`list_tasks`・`task show`・`task list` のローカルの行の `resource_subtype` に本当の種類を返す (今は常に `default_task`)。種類での絞り込み (`resource_subtype: milestone`・`--type milestone`) にローカルの行も入れる。
- **上げる** (design.md 5 章): `send_to_asana` は、上げるタスクとサブタスクのそれぞれの種類を保って Asana に作る。`dry_run` の各タスクに `resource_subtype` を出す。上げられずにローカルに戻るときと、Asana にあるか照合するときも種類を扱う。
- **写す・移す** (design.md 5.4): `copy_to_local` で Asana のマイルストーンを写すと、マイルストーンのまま写す。
- **TUI** (design.md 6 章): ローカルの一覧・ボード・タイムラインで、Asana のマイルストーンと同じく名前の頭に金色の `◆`。詳細に「種類」を出し、選べるのは「タスク」と「マイルストーン」だけにする。
- **文書** (design.md 8 章): `docs/local.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md` と英語版。

## 変えないこと

- Asana のタスクの種類の扱い (#280 の作成、#62 の開始日の決まり)。
- ローカルのタスクで使えない項目 (担当者・タグ・承認・カスタムタイプほか) を断ること。
- `send_to_github`: GitHub の draft・issue に種類は無いので、種類は運ばない (design.md 5.5)。

## やらないこと

- 承認 (`approval`) の種類をローカルで持つこと (要望者と決めた。design.md 2.1)。承認の状態 (`approval_status`) をローカルで持つ必要があり、手元で「承認済み」を決めて上げる流れが Asana の承認の意味と合わないため。
- カスタムタイプ (#59) をローカルで持つこと。プロジェクトに属すもので、ローカルのプロジェクトには無い。

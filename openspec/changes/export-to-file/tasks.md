# タスク

設計のレビューと、利用者の確認の後に実装する。Issue ごとに PR を分ける (design.md 1 章)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。

## 1. #168 行の `ancestors`

- [x] 1.1 readmodel: `TaskSummary` に `Ancestors []TaskRef` (`json:"ancestors,omitempty"`、gid と名前) と `AncestorsPartial bool` (`json:"ancestors_partial,omitempty"`)
- [x] 1.2 store: `fillRelations` で、行の `parent_gid` をまとめて再帰 CTE 1 本で祖先を引く (根が先、キャッシュにない段で止める、32 段・同じ gid を 2 度通らない)。手元の行・GitHub の行には付けない
- [x] 1.3 テスト (design.md 9 章の段 1)。docs/mcp.md・docs/cli.md の行の説明

## 2. #166 `type` と `include_subtasks`

- [x] 2.1 store・app (`Query`): 種類の絞り込み (`resource_subtype`)、根の行の下のサブタスクを深さ優先・`subtask_position` の順に足す (`completion` は行を出すかだけに効かせて木はたどる、根の行どうしが親子なら上の木の中に 1 回だけ、32 段、`limit` は全部の行で数えて切ったら `note`)
- [x] 2.2 MCP `list_tasks`: `type`・`include_subtasks`、`group_by`・`where` が `asana` 以外との組み合わせを断る。ツールの説明
- [x] 2.3 CLI `task list`: `--type`・`--include-subtasks`、文字の表示の字下げ
- [x] 2.4 テスト (design.md 9 章の段 2)。docs/mcp.md・docs/cli.md

## 3. #164 書き出しの部品・`task list --output`・定期実行の例

- [x] 3.1 `internal/privfile`: `WriteFile` (0600、名前がシンボリックリンク・ふつうのファイルでないなら断る、同じフォルダの一時ファイルから `rename` で入れ替え、失敗で一時ファイルを消す)
- [x] 3.2 `local export` を `privfile.WriteFile` に替え、`internal/cli/desk.go` の `writePrivateFile` を消す
- [x] 3.3 CLI `task list --output <ファイル>` (`--json` と同じ中身、知らせは標準エラー、`-` は標準出力)
- [x] 3.4 docs/sync.md に定期実行の例 (スクリプト・launchd・cron、同期できたときだけ書き出す、`asagao` は絶対パス、同期中の動き、トークンの保存先、フォルダごとマウントする、`--json` に `note` がない、`--type` だけなら担当者は `me`)、docs/cli.md、docs/local.md (`local export` の書き方の変わる点)
- [x] 3.5 テスト (design.md 9 章の段 3)

## 4. #163 MCP の `out`

- [x] 4.1 `internal/privfile`: `OpenDir` (実パス、`/`・ホーム・ホームの親・`xdg.OwnDirs()`・持ち主が自分でない・`g+w`/`o+w`・実パスのどこかに `.` で始まるフォルダがある・`~/Library` の中・`.git` を含むなら断る、dev・inode を覚える、10 分より古い一時ファイルを消す) と `Dir.Write` (名前の決まり、`os.OpenRoot` で開いて同じフォルダか確かめ、上書きは自分の 0600 のファイルだけ、`.json` 200 個まで、`Root.OpenFile`・`Root.Rename` で入れ替え、64 MiB)。unix だけ
- [x] 4.2 CLI `asagao mcp --out-dir` (起動のときに `OpenDir`、だめなら起動しない)
- [x] 4.3 MCP `list_tasks`・`get_task` の `out` (中身は今の返事、返事は件数・パス・`note`、`out` のときの `limit` の上限 5,000)、`--out-dir` のときだけツールの説明に書くことを足し `readOnlyHint` を外す
- [x] 4.4 docs/mcp.md (書き出し専用のフォルダを作って渡す、`.mcp.json` の例)・docs/agents.md
- [x] 4.5 テスト (design.md 9 章の段 4、攻撃のテストを含む)

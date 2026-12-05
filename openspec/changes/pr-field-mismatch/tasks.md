# タスク

proposal.md の「何を変えるか」「PR の URL の比べ方」が仕様。スキーマの移行はない。

## 1. 比べる部品と JSON (MCP・CLI)

- [ ] 1.1 `internal/domain/pullreq/prfield.go` (新規): `type Key struct{ Repo string; Number int }` (`Repo` は書かれた綴りの `owner/repo`)、`ParseField(s string) (keys []Key, truncated bool)` (先頭 4 KiB を最後の区切りで切る、20 個まで、proposal の 2 つの形だけ、同じ鍵は 1 つ)、`Diff(linked, field []Key) (onlyLinked, onlyField []Key)` (小文字の `owner/repo` と番号で比べ、鍵の順に並べる)。`pullreq.URL` で URL に組み直す
- [ ] 1.2 テスト: 大文字小文字・`/files`・`?…`・`#…`・短い形・先頭の 0・同じ PR を 2 回、似たホスト (`github.com.example.net`・`evilgithub.com`・`x.github.com`・`https://evil.example/github.com/…`・`?u=github.com/…`)・`/issues/`・`/pull/12x`・`0`・11 桁・制御文字・4 KiB の境目の URL・21 個目 (`truncated`)
- [ ] 1.3 `internal/settings/settings.go` の `GitHubConfig` に `PRField string \`toml:"pr_field"\`` (空なら `"PR"`)、`internal/config/config.go` の `validateGitHub` で長さ (100 文字まで) と改行・制御文字を断る
- [ ] 1.4 `internal/readmodel/tasks.go`: `TaskSummary` に `PRFieldMismatch *PRFieldMismatch \`json:"pr_field_mismatch,omitempty"\`` (`Field string`・`OnlyLinked []string`・`OnlyInField []string`・`MoreLinked int`、空・0 は `omitempty`)。store が返す `PRFieldValue{Field string; Text string}` (欄の名前、値の文字列。複数の欄は改行でつなぐ) も readmodel に置く
- [ ] 1.5 `internal/store/customfields.go` に `PRFieldValues(ctx, taskGIDs []string, field string) (map[string]readmodel.PRFieldValue, error)`: `loadFieldDefs` から `text` 型で名前 (前後の空白を除いて `strings.EqualFold`) か gid が合う欄を選び、`task_custom_fields` の行と、行の無いタスクはプロジェクトの欄 (`project_custom_fields`・`task_memberships`、`taskCustomFields` と同じ) から返す (欄の付いていないタスクは map に無い)。値は `decodeCFValue` (`termsafe.Unmarshal`) で読む。`field` は欄の並びで最初の名前。500 件ずつ
- [ ] 1.6 `internal/store/gh_view.go` に `KeptPulls(ctx, keys []readmodel.PullSpec) (map[string]bool, error)`: `gh_pulls` に行があり `missing` でない PR を、小文字の `owner/repo#番号` の鍵で返す (`lower(repo)` で比べる)
- [ ] 1.7 `internal/app/pulls_query.go`: `PullQueryStore` に `PRFieldValues`・`KeptPulls` を足し、`Query.FillPRFieldMismatch(ctx, tasks []readmodel.TaskSummary) error` (Asana のタスク (`gid.IsServer`) だけ、`GitHubView` が `InUse` のときだけ。`TaskPulls`・`PRFieldValues`・`KeptPulls` を 1 回ずつ。proposal の「片方にだけあるもの」の決まり: 閉じた PR を除く、`truncated` なら `only_linked` を出さない、`Repo` が空の結び付きがあれば `only_in_field` を出さない、20 個と `more_linked`) と、1 件用に `PullsOfTask` の結果へ同じものを入れる `TaskPullsView.FieldMismatch`。`internal/app/usecases.go` に `WithPRField(name string)` (`WithGitHubViaGH` と同じ形) を足し、`internal/cli/root.go:224` で設定から渡す
- [ ] 1.8 MCP: `internal/mcpserver/tasks.go` の `fillTask` で `d.PRFieldMismatch` を入れ、`listTasksAsIs` は `ListTasks`・`ListTasksNoted`・`ListTasksTree` の結果 (グループに分ける前、サブタスクの木の各行) に `FillPRFieldMismatch` をかける
- [ ] 1.9 CLI: `internal/cli/task.go` の `task show` (JSON) と `task list` (`ListTasksTree`・`ListTasksNoted` の各所、`--output` を含む) で同じものを入れる
- [ ] 1.10 テスト (`storefile`・GitHub のキャッシュに行を入れる): spec の「結び付いた PR と PR 欄の食い違いを出す」「片方にだけある PR の決まり」のシナリオ と「PR 欄の値の読み方」の全シナリオ、取り込み待ちの結び付き、`group_by`・`include_subtasks` の行にも出る

## 2. 文字の出力・TUI・文書

- [ ] 2.1 CLI: `internal/cli/pr_show.go` の `printTaskPulls` に、`v.FieldMismatch` があれば `! PR 欄と食い違い: 結び付きだけ <owner/repo#番号> … / PR 欄だけ …` の 1 行 (結び付いた PR が 0 件でも。`more_linked` は「ほか n 件」)
- [ ] 2.2 TUI: `internal/tui/pulls.go` の `renderPulls` に同じ行 (proposal のモック、`ansi.Truncate` で幅に切る)。結び付いた PR が 0 件で食い違いがあるときも節の見出しと行を出す。選べる行にはしない
- [ ] 2.3 テスト: spec の「文字の出力と TUI」(行が出る・出ない)
- [ ] 2.4 docs/github.md (PR 欄と `pr_field`、食い違いの読み方、proposal の「docs に書くこと」、出るのは `get_task`・`list_tasks`・`task show`・`task list` だけ)、docs/mcp.md・docs/cli.md (`pr_field_mismatch`)

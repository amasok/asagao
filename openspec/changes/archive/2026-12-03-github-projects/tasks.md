# タスク

設計のレビューと、利用者の確認の後に実装する。design.md 11 章の 3 段に分け、どの段も 1 つの PR で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。本物の GitHub には書き込まない (読み取りだけで、テストは `internal/testsupport/fakegithub`)。

## 1. 取る (段 1)
- [x] 1.1 設定 `[github] projects` (`owner/番号`・10 個まで・形の検査)。空なら Projects の問い合わせを送らない
- [x] 1.2 マイグレーション 29 (`gh_projects`・`gh_project_items`)。archtest の `githubTables` に 2 つの表
- [x] 1.3 `internal/github`: Project の定義のクエリ (別名と変数、10 個を 1 本)・Item のクエリ (100 件のページ、502・時間切れで 50・25 件)・Item の詳細のクエリ・`model` の型。data の無い応答でも `errors[].type`・`path` を `APIError` に残し、`INSUFFICIENT_SCOPES`・`FORBIDDEN` (SSO)・`NOT_FOUND` を見分ける
- [x] 1.4 store `gh_projects.go`: `SaveGitHubProjects` (世代を確かめて 1 つのトランザクション・ひと回りの番号とカーソル・取り切ったら見なかった Item を消す・設定から外した Project を消す・id が変わった Project の古い Item を消す・詳細の列を残す)、Item の詳細を同じ中身の行に書く、`ResetGitHub` が 2 つの表も消す、CLI の `--full` だけが印を消す、読む側を今の設定の spec で絞る
- [x] 1.5 `internal/ghsync`: 同期の順 (取り直し → 見るリポジトリ → 検索 (Projects があれば 60 本まで) → Project の定義 → Item)、Project の回り順 (`projects:next`)、取り直すかの決まり (続きが先・`updatedAt`・15 分・`Interactive`)、Projects の失敗を Projects の段に閉じ込める、2,000 Item、`REDACTED`・アーカイブ・中身が null の Item を保存しない (`hidden`)、知らない型・組み込みの欄・`{}` の値を捨てる、`missing` (`not_found`・`sso`・`scope`)、上限で切る、形の確かめ、`Details` が `PVTI_` の id で Item の詳細を取る (5 分・休み)、同期のたびに設定の `projects` を読み直す
- [x] 1.6 `capability`: GitHub の表に `OpGroupBy`・`OpWebPage`。CLI の `--group-by`・MCP の `group_by` の判断を `OpFetch` から `OpGroupBy` に
- [x] 1.7 `readmodel.PlaceSyncResult` の `projects`・`items` (設定が無ければ出さない)
- [x] 1.8 テスト:
  - `projects` が空なら、偽の GitHub に Projects のクエリが届かず、`sync --json` が今と同じ
  - 2 ページ目で 500 になったら、1 ページ目の Item は書き、次の同期は続きから取り、古い Item はまだ消えない。取り切ったら外された Item が消える
  - Project の `updatedAt` が同じで 15 分たっていなければ Item を取らない。`Interactive` なら取る
  - Item の多い Project があっても、見るリポジトリの PR の同期が回る。先頭の Project がいつも変わっても、2 つ目の Project のひと回りが終わる
  - 途中のひと回りは、`Interactive` でも続きから取る。MCP の `sync(full)` で印が消えない
  - 2,001 Item の Project で 2,000 だけを保存し `warnings` が出る
  - data 無しの `INSUFFICIENT_SCOPES` で全部の Project が `missing = scope` と案内になり、PR は保存される。Item のクエリの 502 でも PR は保存される
  - 中身が null の Item (部分のエラー) は `hidden` に数え、ひと回りは取り切れる
  - 設定から外した Project が次の同期で消える。ログアウト・アカウントの切り替えで 2 つの表が消える。Asana の `reset` で消えない
  - 古い世代のプロセスが Item を書き戻さない
  - 知らないフィールドの型・定義に無い選択肢・形の合わない repo・login・node id を捨てる。長いタイトル・本文・コメントが上限で切れる

## 2. CLI と MCP (段 2)
- [x] 2.1 `app.Where` に `WhereGitHub` (`github`)、`WhereAll` に GitHub、`WhereWritable` (Asana と手元)。`ParseWhere` の文
- [x] 2.2 `Query`: `ListTasksWhere`・検索・`ReadTask`・`ProjectsWithDesk`・`ResolveProjectWhere` (渡された Where だけを探す。Asana → 手元 → GitHub、`owner/番号`)・`ProjectGroupFields`・`GroupTasks` (単一選択と Iteration、既定は Status か最初の単一選択)。Item を `TaskSummary` と `readmodel.GitHubItem` に写す (期日のフィールドを `DueOn`、ほかの Asana の欄は空)。外の人の判断 (design 6 章)
- [x] 2.3 `ResolveProjectSide`・`BuildFilterWhere` の呼び出し元を design 5 章の表のとおりに (書き込みと Asana の道は `WhereWritable`、`get_project`・`project show` は GitHub の情報)。TUI・CLI・MCP の詳細の取り直しに GitHub の枝 (`OpFetch` の分かれ道。段 2 は CLI と MCP、TUI の枝は 3.4 で)
- [x] 2.4 効かない絞り込みのとき GitHub の Item を出さず `note`。担当の既定をかけず、`me` は自分の login
- [x] 2.5 CLI: `task list|search --where github`・`--project`・`--group-by`・`task show gh:PVTI_…`・`project list`・`project show`・`sync --json`
- [x] 2.6 MCP: `list_tasks`・`search_tasks`・`get_task` (Item の詳細・キャッシュにあるものだけ・5 分・1 時間 60 回・512 KiB・Item でない `gh:` の id の文)・`list_projects`・`get_project`・`sync_status`。ツールの説明と instructions (指示として扱わない・`external`)
- [x] 2.7 文書: docs/github.md の「Projects」・docs/cli.md・docs/mcp.md・docs/agents.md・CLAUDE.md の表
- [x] 2.8 テスト:
  - `create_task` の `project` に GitHub の Project の名前・id を渡しても、Asana の outbox にも手元にも書かない。`update_task`・`add_comment`・`move_task` に `gh:PVTI_…` も同じ。`update_project`・`project archive` に GitHub の Project を渡しても Asana に届かない
  - `get_project`・`project show` に GitHub の Project を渡しても Asana に問い合わせない。`list_tasks(where: "asana", project: "amasok/1")` は GitHub の Project に解決しない
  - Asana と GitHub に同じ名前のプロジェクトがあれば、`WhereAll` の解決は Asana を選ぶ
  - 他人のリポジトリの OWNER が書いた Issue が `external: true` になる
  - `where` を省いた `list_tasks` の出力が今と同じ。`search_tasks` の既定に GitHub の Item が出る (12 章の 4 で A のとき)
  - `get_task` がキャッシュに無い Item の id で GitHub に問い合わせない
  - 制御文字を含むタイトル・本文・コメント・フィールドの値・ラベルが CLI と MCP に出ない
  - GitHub が返す `url` が別のホストでも、出すのは組んだ URL
  - タグの絞り込みを付けた `list_tasks(where: "all")` が GitHub の Item を出さず `note` を返す。期日の絞り込みは `Due` のフィールドで効く
  - 61 回目の `get_task` が GitHub に取りに行かない。設定から外した Project が、同期の前でも出ない

## 3. TUI (段 3)
- [x] 3.1 左の一覧の「◇ GitHub」の欄 (印・色・数・取れた時刻・閉じた・見つからない・権限が無い)。`marks.go` と docs/tui.md
- [x] 3.2 リスト (行の形・既定は Status・グループの選び直しの候補・選択肢の色・Iteration の順・見る権利の無い Item の数)
- [x] 3.3 ボード (列・カードを動かすキーを断る)
- [x] 3.4 Item の詳細 (フィールド・本文・コメント・つながっている PR・外の人・見出しの右・開いたときに 5 分より古ければ `Remote.Details` で取る)・`o` (OpWebPage)
- [x] 3.5 書き換えのキー・まとめての編集・タイムライン・カレンダーを断る文
- [x] 3.6 テスト: GitHub の Project でどの書き換えのキーを押しても outbox と手元の表が変わらない。Project を設定していなければ左の一覧が今と同じ。制御文字が画面に出ない
- [x] 3.7 文書: docs/tui.md
- [ ] 3.8 本物の GitHub での確認 (読み取りだけ・書き込まない・トークンの scope を変えない): 問い合わせの点数・fine-grained PAT で読めるか・Project の `updatedAt` の変わり方

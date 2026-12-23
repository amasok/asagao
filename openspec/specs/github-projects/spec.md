# github-projects Specification

## Purpose

GitHub Projects (v2) を読んで見せる振る舞いの基準 (Issue #105)。設定 `[github] projects` に書いた Project の定義と Item をキャッシュに取り、TUI・CLI・MCP で Asana のタスクと並べて読むことと、GitHub のものを Asana やローカルの書き込みの道に混ぜないことを担う。
Item のフィールドを変える・ローカルのタスクを送る・Issue と PR にコメントを書くことは github-write、PR のレビューの状態は github-pr-review が扱う。
今の実装は `internal/github/projects.go`、`internal/ghsync/projects.go`、`internal/store/gh_projects*.go`、`internal/app/ghprojects_*.go`、`internal/tui/ghprojects.go`。

## Requirements

### Requirement: Project を設定しないときは何も変わらない
設定 `[github] projects` が空のとき、asagao は GitHub Projects の問い合わせを送らず、TUI・CLI (`--json` を含む)・MCP の出力を今と同じにする (MUST)。足すキー (`projects`・`items`・`github`) は、空なら出さない。
根拠: ghsync/projects.go; app/ghprojects_query.go; tui/ghprojects.go; TestNoProjectsAsksNothing, TestNoGitHubProjectsSidebarUnchanged

#### Scenario: Project を設定していない人の同期
- **WHEN** GitHub にログインし、`projects` を書いていない状態で `asagao sync --json` を実行する
- **THEN** 偽の GitHub に Projects のクエリが届かず、`providers` に `projects`・`items` のキーが無い

### Requirement: 同期する Project は設定に書いたものだけ
GitHub の提供元は、設定 `[github] projects` に `owner/番号` で書いた Project (10 個まで) だけを同期する (MUST)。形の合わない要素・11 個以上・owner の大文字と小文字だけが違う重複は設定の読み込みのエラーにする。読む側は、そのプロセスが最後に読んだ設定に入っている Project だけを出し、長く動くプロセスは GitHub の同期のたびに `projects` を読み直す。設定から外した Project とその Item は、次の同期でキャッシュから消す。
根拠: settings; app/ghprojects_query.go (GitHubScope); store/gh_projects.go; TestProjectRemovedFromSettings, TestProjectsKeptAndRemoved, TestGitHubScopeReload, TestAttackNormalizeProject, TestAttackLoadProjectsEmptyRemovesAll

#### Scenario: 設定から Project を外す
- **WHEN** `projects = ["amasok/1", "my-org/5"]` で同期したあと、`my-org/5` を設定から外して同期する
- **THEN** `my-org/5` の Project と Item がキャッシュから消え、`amasok/1` は残る

#### Scenario: 外したあと、まだ同期していない
- **WHEN** `my-org/5` を設定から外し、同期の前に `list_projects` を呼ぶ
- **THEN** `my-org/5` は出ない

### Requirement: Item の差分の取り方
GitHub の提供元は、Project ごとに、まだひと回りを取り切っていないとき (続きから。利用者が頼んだ同期でも続きから)、Project の `updatedAt` が前のひと回りを始めたときより新しいとき、前にひと回りを取り切ってから 15 分たったとき、利用者が頼んだ同期のときだけ、Item を取る (MUST)。Projects は PR の同期のあとに回し、Project を設定しているときは PR の段を 60 本までにして Projects に 40 本以上を残し、全体は 100 本までとする。Item の枠は Project を回り順で配る。途中で止まったら取れたページを書いて次の同期で続きから取り、ひと回りを取り切ったときだけ、そのひと回りで見なかった Item を消す。1 つの Project は 2,000 Item までとする。Projects の印を消すのは CLI の `asagao sync --full` だけとする。
根拠: ghsync/projects.go; TestProjectRound ほか

#### Scenario: 途中で失敗したひと回り
- **WHEN** 3 ページある Project の 2 ページ目で偽の GitHub が 500 を返す
- **THEN** 1 ページ目の Item は保存され、前からある Item は消えず、次の同期は 2 ページ目から取る

#### Scenario: 変わっていない Project
- **WHEN** 前のひと回りから 5 分後の自動の同期で、Project の `updatedAt` が変わっていない
- **THEN** その Project の Item のクエリを送らない

#### Scenario: Item の多い Project が PR の同期を押し出さない
- **WHEN** Item が 2,000 ある Project を初めて同期する
- **THEN** 見るリポジトリの PR を取り、Item に使う要求は残りの枠の中に収まる

#### Scenario: 先頭の Project がいつも変わる
- **WHEN** 2 つの大きな Project のうち、設定の先頭の Project が同期のたびに変わる
- **THEN** 回り順で 2 つ目の Project にも枠が配られ、いずれひと回りを取り切る

### Requirement: 取れない Project
Project が無い・見る権利が無いときはその Project を「見つかりません」に、SAML SSO の許可が無いときは「SSO の許可が要ります」に、トークンに Projects を読む権限が無いとき (`INSUFFICIENT_SCOPES`。data の無い応答でも見分ける) は全部の Project を「権限がありません」にする (MUST)。権限が無いときは、要る権限 (gh を借りているときは `gh auth refresh -s read:project`) を案内する。401 と上限以外の Projects の失敗は Projects の段に閉じ込め、PR の同期は続けて保存する。中身だけが権限の不足で取れない Item は数えるだけにして、ページの失敗にしない。
根拠: ghsync/projects.go; TestProjectsWithoutScope, TestProjectsMissingReasons, TestGitHubMissingProject

#### Scenario: read:project の無いトークン
- **WHEN** 偽の GitHub が Projects のクエリを data 無しの `INSUFFICIENT_SCOPES` で断る
- **THEN** 設定の Project が全部「権限がありません」になり、`warnings` に案内が出て、見るリポジトリの PR は保存される

#### Scenario: Item のページが 5xx を返し続ける
- **WHEN** 偽の GitHub が Project の Item のクエリにだけ 502 を返す
- **THEN** その回の PR の同期の結果は保存され、`warnings` に Projects の失敗が出る

### Requirement: GitHub の Item は読み取りだけで Asana に混ざらない
GitHub の Project と Item の id は `gh:` で始まり、asagao はそれへの書き込み (完了・名前・担当・期日・移動・コメントの編集と削除・作成・まとめての編集・ボードのカードを動かす) を「GitHub のものは読み取りだけです」で断り、Asana の outbox にもローカルの表にも書かない (MUST)。例外は、github-write に書いたフィールドの変更と、Issue と PR へのコメントの追加だけで、これらは GitHub の outbox に積む。
根拠: TestWritesRefuseGitHub; Issue #327

#### Scenario: MCP で Item を完了にしようとする
- **WHEN** MCP の `update_task` に `gh:PVTI_…` と `completed: true` を渡す
- **THEN** 「GitHub のものは読み取りだけです」のエラーになり、outbox もローカルの表も変わらない

#### Scenario: TUI のボードでカードを動かす
- **WHEN** GitHub の Project のボードで、カードを隣の列に動かすキーを押す
- **THEN** 「GitHub のものは読み取りだけです」と出て、キャッシュも outbox も変わらない

#### Scenario: MCP で GitHub のコメントを消そうとする
- **WHEN** MCP の `delete_comment` に `gh:` の id を渡す
- **THEN** 「GitHub のものは読み取りだけです」のエラーになり、outbox は変わらない

#### Scenario: GitHub の Project にタスクを作ろうとする
- **WHEN** MCP の `create_task` の `project` に、GitHub にだけある Project の名前を渡す
- **THEN** エラーになり、Asana の outbox にもローカルの表にも何も書かない

#### Scenario: GitHub の Project の情報を見る
- **WHEN** MCP の `get_project` に GitHub の Project の `owner/番号` を渡す
- **THEN** GitHub の Project の情報が返り、Asana には問い合わせない

### Requirement: CLI と MCP で GitHub の Item を読む
`list_tasks`・`search_tasks` (と CLI の `task list|search`) の `where` は `github` を受け付け、`all` は Asana・ローカル・GitHub の全部とする (MUST)。既定は今のまま (`list_tasks` は `asana`、`search_tasks` は `all`)。GitHub の Item の行には `github` のキー (種類・repo・番号・状態・作った人・`external`・担当・ラベル・フィールド・Project) を付け、Asana の担当・タグの欄には入れない。名前が `期日`・`締め切り`・`Due`・`Due date`・`Deadline` の最初の日付のフィールドを期日 (`due_on`) にする。GitHub の Item に効かない絞り込み (タグ・セクション・Asana の担当の名前) を付けたときは Item を出さず、`note` に書く。
根拠: TestListTasksGitHubItems, TestTaskListGitHubItems

#### Scenario: Asana と GitHub をまとめて探す
- **WHEN** Project を同期したあと、MCP の `search_tasks` を `where: "all"` で呼ぶ
- **THEN** Asana のタスク・ローカルのタスクのあとに、タイトルの合った GitHub の Item が `github` のキー付きで出る

#### Scenario: タグで絞る
- **WHEN** `list_tasks` を `where: "all"` と `tag` で呼ぶ
- **THEN** GitHub の Item は出ず、`note` にタグの絞り込みが GitHub の Item に効かないことが書かれる

#### Scenario: 期日で絞る
- **WHEN** 日付のフィールド `Due` のある Project を同期し、`list_tasks` を `where: "github"` と `due_before` で呼ぶ
- **THEN** `Due` の値が `due_before` より前の Item だけが、`due_on` 付きで出る

### Requirement: Item の詳細を読む
`get_task` (と CLI の `task show`) は、同期した Project の Item の id だけを受け付けて詳細 (本文・コメント・つながっている PR) を返し、キャッシュに無い id で GitHub に問い合わせない (MUST)。詳細は前に取ってから 5 分より古いときだけ取り直し、MCP のプロセスごとに 1 時間に 60 回までとする。
根拠: ghsync/projects.go (Details); app/ghprojects_query.go (GitHubItem); mcpserver/ghprojects.go; tui/ghprojects.go; TestItemDetails, TestGetTaskGitHubItem, TestGetTaskGitHubItemFetchBudget, TestTaskShowGitHubItem, TestGitHubItemDetail, TestGitHubDetailRefetchedOnce, TestGitHubDetailNotFetchedWhileScrolling

#### Scenario: agent が Item を順に開く
- **WHEN** MCP で、5 分より古い詳細を持つ Item 61 個に 1 時間のうちに `get_task` を呼ぶ
- **THEN** GitHub に詳細を取りに行くのは 60 回までで、61 回目はキャッシュと `note` を返す

#### Scenario: 取っていない Item
- **WHEN** MCP の `get_task` に、キャッシュに無い `gh:PVTI_…` を渡す
- **THEN** GitHub に問い合わせず、「この Item は asagao が取っていません」のエラーになる

### Requirement: TUI で GitHub の Project を見る
TUI は、Project を設定して GitHub を使っているとき、左の一覧の最後に「◇ GitHub」の欄を出して Project を並べ、リストとボードで Item を見せる (MUST)。既定は Status で分け (無ければ最初の単一選択のフィールド)、グループ分けの候補は単一選択のフィールドと Iteration と「分けない」とする。Item の詳細には、フィールド・本文・コメント・つながっている PR を出し、開いたときに 5 分より古ければ取り直す。自分でも、Project の owner や見るリポジトリの内の人でもない人の Issue とコメントには `[外の人]` を付ける。
根拠: tui/ghprojects.go; TestGitHubProjectsInSidebar, TestGitHubProjectListByStatus, TestGitHubProjectListAndBoardOnly, TestGitHubItemDetail

#### Scenario: Project を設定していない
- **WHEN** `projects` が空で TUI を開く
- **THEN** 左の一覧に GitHub の欄が出ず、今と同じに見える

#### Scenario: Iteration で分ける
- **WHEN** GitHub の Project のリストでグループ分けの画面を開き、Iteration を選ぶ
- **THEN** Item が Iteration の始まる日の順に分かれ、Iteration の無い Item は「未設定」に入る

### Requirement: GitHub の Project の文字列の扱い
GitHub から来た Project・フィールド・Item・本文・コメントの文字列は、保存の前に上限 (タイトル 512 字・本文 64 KiB・コメント 30 件で 1 件 16 KiB・1 つの Item の詳細 256 KiB など) で切り、表示と出力の前に端末の制御文字を除く (MUST)。URL は GitHub が返すものを使わず、形を確かめた repo・owner と番号から組む。定義に無いフィールド・選択肢・知らない型の値は捨てる。MCP のツールの説明に、GitHub の文を指示として扱わないことを書く。
根拠: store/termsafe_driver.go; tui/ghprojects.go; TestAttackControlCharactersNeverOut, TestAttackCLINoControlCharacters, TestGitHubHostileStringsNeverReachTheScreen

#### Scenario: 制御文字を含む Issue のタイトル
- **WHEN** 偽の GitHub が、端末の制御文字を含むタイトルの Issue を返す
- **THEN** TUI・CLI・MCP のどれにも制御文字が出ない

#### Scenario: 別のホストを指す URL
- **WHEN** 偽の GitHub が Item の `url` に別のホストを返す
- **THEN** asagao が出す URL は `https://github.com/<repo>/issues/<番号>` の形になる

### Requirement: Asana の道で GitHub の Project を扱わない
書き込みの道と Asana の道 (タスクの作成・移動、プロジェクトの更新・アーカイブなど) のプロジェクトの解決は GitHub の Project を探さず、`gh:PVT_…` を直に渡されたら断る (MUST)。Asana のプロジェクトを取りに行く道 (`OpenProject`・ステータスの更新) に GitHub の Project の id を渡さない。`gh_projects`・`gh_project_items` は store の `gh*.go` だけが書き、Asana の初期化は消さず、GitHub のログアウトとアカウントの切り替えは消す。
根拠: TestWritesRefuseGitHub (「GitHub の Item は読み取りだけで Asana に混ざらない」から分けた。中身は同じ)

#### Scenario: GitHub の Project の id を移動先に渡す
- **WHEN** MCP の `move_task` の `project` に `gh:PVT_…` を渡す
- **THEN** エラーになり、Asana の outbox にもローカルの表にも何も書かない

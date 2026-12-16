## ADDED Requirements

### Requirement: ビューの表示するタスクの置き場所
ビューは表示するタスクの置き場所 `where` (`all`・`local`・`asana`) を持たなければならない (MUST)。既定の `all` は書かず、`where` の無いビューは `all` (Asana とローカル) として読む。CLI の `views save --where` と MCP の `save_view` の `where` は、前後の空白と大文字を許して小文字の名前で書き、`github` とほかの値はエラーにする。`list_views`・`views list --json` は `where` を出す。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 今の表示のまま保存する
- **WHEN** 「すべて」のままのプロジェクトで、ビューを「急ぎボード」として保存する
- **THEN** その `[[view]]` に `where` は書かれない

#### Scenario: ローカルだけを保存する
- **WHEN** 「ローカルだけ」に切り替えたプロジェクトで、ビューを「手元のメモ」として保存する
- **THEN** その `[[view]]` に `where = "local"` が入る

#### Scenario: GitHub の置き場所で保存する
- **WHEN** `asagao views save 手元 --project 新居 --where github` を動かす
- **THEN** `all`・`local`・`asana` のどれか、というエラーになり、ファイルは変わらない

#### Scenario: 前からあるファイル
- **WHEN** `where` の鍵が 1 つも無い `views.toml` を読む
- **THEN** エラーにならず、どのビューも Asana とローカルのタスクを出す

## MODIFIED Requirements

### Requirement: ビューの決まり
ビューの名前は 1〜40 文字で、前後に空白を持たず、制御文字・改行を含まず、同じプロジェクトの中で重ならない (MUST)。1 つのプロジェクトに 20 個、ファイル全体で 500 個まで、ファイルは 1MiB までとする。表示形式・状態・置き場所 (`where`)・一致の仕方は決まった値だけで、条件は複数条件の絞り込みと同じ上限を持つ。保存の前にも大きさを見て、上限を超える保存は書かずにエラーにする。決まりに合わないビューが 1 つでもあれば、ファイル全体を読み込みのエラーにし、保存も削除もしない。
根拠: internal/app/views.go (ValidateView・validateViews); internal/config/views.go; TestValidateView, TestViewsRefuseBrokenFile, TestViewFileRefusesTooLarge

#### Scenario: 21 個目を保存する
- **WHEN** ビューが 20 個あるプロジェクトで、もう 1 つ保存しようとする
- **THEN** 20 個までというエラーになり、ファイルは変わらない

#### Scenario: 1MiB を超える保存
- **WHEN** 保存するとファイルが 1MiB を超えるビューを `save_view` で保存しようとする
- **THEN** 大きすぎるというエラーになり、前のファイルがそのまま残って読める

#### Scenario: 手で壊したファイル
- **WHEN** `views.toml` に知らない鍵を持つビューがある状態で、CLI の `views save` を動かす
- **THEN** ファイルの場所と理由を添えたエラーになり、ファイルは書き換えられない

#### Scenario: 手で書いた知らない置き場所
- **WHEN** `views.toml` のビューに `where = "github"` か `where = "Local"` が書いてある
- **THEN** そのビューの `where` が決まった値でないというエラーで読み込めず、TUI はタブの行を出さず、保存も削除もしない

### Requirement: TUI のタブの行と切り替え
ビューのある Asana のプロジェクトを開いているとき、TUI は見出しの下にビューを番号付きで並べたタブの行を出す (MUST)。`1`〜`9` は N 番目のビューに切り替え、表示形式・状態の絞り込み・表示するタスクの置き場所・タグ・項目・担当者の条件・グループ分けを今の状態に流し込み、グループ分けはプロジェクトの記憶にも書く。光らせるのは、最後に選んだビューがあればそれ (置き場所を含めて今の表示と違えば `*` を付ける)、無ければ今の表示と中身が同じ最初のビューで、ビューは gid に直した形で比べる。ビューの無いプロジェクトではタブの行を出さない。プロジェクトを移っただけでは、ビューを流し込まない。
根拠: internal/tui/views.go (applyView・activeView); internal/tui/view.go (renderViewTabs); TestViewDigitApplies, TestViewTabModified, TestViewNotAppliedOnScopeMove

#### Scenario: 数字で切り替える
- **WHEN** 2 番目のビュー「期限切れボード」(`mode = "board"`、`status = "overdue"`) のあるプロジェクトのリストで `2` を押す
- **THEN** ボードに変わり、状態の絞り込みが期限切れになり、タブの「2 期限切れボード」が光る

#### Scenario: 切り替えた後に絞り込みを変える
- **WHEN** 「担当者別」に切り替えた後で `T` からタグを 1 つ足す
- **THEN** タブが「1 担当者別*」になり、もう一度 `1` を押すとタグが外れて `*` が消える

#### Scenario: 切り替えた後に置き場所を変える
- **WHEN** `where` の無いビュー「担当者別」に切り替えた後で、`f` から「ローカルだけ」を選ぶ
- **THEN** タブが「1 担当者別*」になり、もう一度 `1` を押すと「すべて」に戻って `*` が消える

#### Scenario: 消えたタグを持つビュー
- **WHEN** ビューが持つタグの 1 つがキャッシュから消えた後で、そのビューに切り替える
- **THEN** そのタグを除いた条件が流し込まれ、外したことが状況の行に出て、`views.toml` は変わらない

### Requirement: ビューで一覧を取る
CLI の `task list --view` と MCP の `list_tasks` の `view` は、指定したプロジェクトのビューの状態の絞り込み・置き場所・条件・グループ分けで一覧を返し、表示形式は使わない (MUST)。`where` の無いビューは Asana とローカルのタスクを返す。条件の指定や、CLI の `--where`・MCP の `where` と一緒ならエラーにする。ビューの gid が使えなくなっていれば、外さずにエラーにする。
根拠: internal/cli/task.go; internal/mcpserver/tasks.go; TestTaskListViewRefusesFilters, TestListTasksView

#### Scenario: CLI で保存して一覧を取る
- **WHEN** `asagao views save 期限切れ --project 新居 --status overdue --group-by assignee` の後に `asagao task list --project 新居 --view 期限切れ --json` を動かす
- **THEN** 新居の期限切れの未完了タスクを、Asana のものもそこに置いたローカルのものも、担当者ごとのグループで返す

#### Scenario: ローカルだけのビュー
- **WHEN** `where = "local"` のビュー「手元のメモ」で `asagao task list --project 新居 --view 手元のメモ` を動かす
- **THEN** 新居に置いたローカルのタスクだけを返す

#### Scenario: ビューと条件を一緒に指定する
- **WHEN** MCP の `list_tasks` に `{"project": "新居", "view": "期限切れ", "tags": ["急ぎ"]}` が渡る
- **THEN** ビューと条件は一緒に使えない、というエラーになる

#### Scenario: ビューと置き場所を一緒に指定する
- **WHEN** `asagao task list --project 新居 --view 期限切れ --where asana` を動かす
- **THEN** ビューと `--where` は一緒に使えない、というエラーになる

# project-views Specification

## Purpose

プロジェクトごとに絞り込み・グループ分け・表示の組を名前付きのビューとして保存して切り替える決まり (Issue #242)。ビューの中身と置き場所、TUI のタブと一覧、CLI と MCP のビューの操作を書く。今の実装は `internal/config/views.go`、`internal/app/views.go`、`internal/tui/views.go`、`internal/cli/views.go`、`internal/mcpserver/views.go`。

## Requirements

### Requirement: ビューの中身と置き場所
Asana のプロジェクトごとに、名前・表示形式 (`list`・`board`・`timeline`・`calendar`)・状態の絞り込み・タグ (と一致の仕方)・カスタムフィールド・担当者の条件・グループ分けの組を、名前付きのビューとして `$XDG_CONFIG_HOME/asagao/views.toml` に保存する (MUST)。タグ・項目・担当者は gid で書き、グループ分けは `ViewState.GroupBy` と同じ形で書く。並び順は持たない。保存は一時ファイルからの置き換えで行い、変更はプロセスをまたいで 1 つずつ行う。
根拠: internal/config/views.go; internal/app/views.go; TestViewFileRoundTrip, TestViewFileConcurrentSaves

#### Scenario: 今の表示を保存する
- **WHEN** 担当者 › 優先度で分け、タグ「急ぎ」で絞ったボードのプロジェクトで、ビューを「急ぎボード」として保存する
- **THEN** `views.toml` に、そのプロジェクトの gid・`mode = "board"`・タグの gid・`group_by = "assignee,field:<優先度の gid>"` を持つ `[[view]]` が足される

#### Scenario: 2 つの asagao が同時に保存する
- **WHEN** TUI と CLI がほぼ同時に別の名前のビューを保存する
- **THEN** どちらのビューもファイルに残る

### Requirement: ビューの決まり
ビューの名前は 1〜40 文字で、前後に空白を持たず、制御文字・改行を含まず、同じプロジェクトの中で重ならない (MUST)。1 つのプロジェクトに 20 個、ファイル全体で 500 個まで、ファイルは 1MiB までとする。表示形式・状態・一致の仕方は決まった値だけで、条件は複数条件の絞り込みと同じ上限を持つ。保存の前にも大きさを見て、上限を超える保存は書かずにエラーにする。決まりに合わないビューが 1 つでもあれば、ファイル全体を読み込みのエラーにし、保存も削除もしない。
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

### Requirement: TUI のタブの行と切り替え
ビューのある Asana のプロジェクトを開いているとき、TUI は見出しの下にビューを番号付きで並べたタブの行を出す (MUST)。`1`〜`9` は N 番目のビューに切り替え、表示形式・状態の絞り込み・タグ・項目・担当者の条件・グループ分けを今の状態に流し込み、グループ分けはプロジェクトの記憶にも書く。光らせるのは、最後に選んだビューがあればそれ (今の表示と違えば `*` を付ける)、無ければ今の表示と中身が同じ最初のビューで、ビューは gid に直した形で比べる。ビューの無いプロジェクトではタブの行を出さない。プロジェクトを移っただけでは、ビューを流し込まない。
根拠: internal/tui/views.go (applyView・activeView); internal/tui/view.go (renderViewTabs); TestViewDigitApplies, TestViewTabModified, TestViewNotAppliedOnScopeMove

#### Scenario: 数字で切り替える
- **WHEN** 2 番目のビュー「期限切れボード」(`mode = "board"`、`status = "overdue"`) のあるプロジェクトのリストで `2` を押す
- **THEN** ボードに変わり、状態の絞り込みが期限切れになり、タブの「2 期限切れボード」が光る

#### Scenario: 切り替えた後に絞り込みを変える
- **WHEN** 「担当者別」に切り替えた後で `T` からタグを 1 つ足す
- **THEN** タブが「1 担当者別*」になり、もう一度 `1` を押すとタグが外れて `*` が消える

#### Scenario: 消えたタグを持つビュー
- **WHEN** ビューが持つタグの 1 つがキャッシュから消えた後で、そのビューに切り替える
- **THEN** そのタグを除いた条件が流し込まれ、外したことが状況の行に出て、`views.toml` は変わらない

### Requirement: TUI のビューの一覧
`` ` `` (space メニューでも `` ` ``) はビューの一覧を開き、ビューへの切り替え、今の表示を新しいビューとして保存、光っているビューに `*` があるときの上書き、一覧から選んだビューの削除 (確かめてから、切り替えずに) を選べる (MUST)。条件の一部を見つからずに外したビューを上書きするときは、外した値をファイルに残す。`views.toml` が読めないときは、タブの行を出さず、一覧の代わりに読み込みのエラーを出し、保存・削除をしない。
根拠: internal/tui/views.go (openViewPicker); internal/tui/keymap.go; TestViewPickerSaveOverwriteDelete, TestViewsBrokenFileInTUI, TestAttackMenuKeysUnique

#### Scenario: 新しく保存する
- **WHEN** ビューの一覧で「今の表示を新しいビューとして保存」を選び、「担当者別」と入れる
- **THEN** ビューが保存され、タブの行に「担当者別」が光って出る

#### Scenario: 削除を取りやめる
- **WHEN** 光っているビューの「削除」を選び、確かめの一覧で「いいえ」を選ぶ
- **THEN** ビューは消えず、ファイルも変わらない

### Requirement: CLI と MCP のビュー
CLI の `views list|save|rm` と MCP の `list_views`・`save_view`・`delete_view` は、TUI と同じ `views.toml` を同じ決まりで読み書きする (MUST)。保存のときはプロジェクト・タグ・項目・担当者の名前を gid に直し、知らない名前は近い名前を添えたエラーにし、ローカルのプロジェクトと GitHub の Project はエラーにする。削除は数字の gid ならキャッシュに無いプロジェクトでも受ける。`save_view`・`delete_view` は書き込みのツールで、読み取り専用のサーバーには出さない。
根拠: internal/cli/views.go; internal/mcpserver/views.go; internal/app/views.go (ResolveView); TestCLIViewsRoundTrip, TestMCPSaveViewLimits, TestReadOnlyServerHasNoSaveView

#### Scenario: 消したプロジェクトのビューを消す
- **WHEN** キャッシュに無くなったプロジェクトの gid を `--project` に渡して `asagao views rm 担当者別` を動かす
- **THEN** そのビューが消える

#### Scenario: エージェントが長すぎる名前で保存する
- **WHEN** MCP の `save_view` に 41 文字の名前か、改行を含む名前が渡る
- **THEN** ファイルを開かずにエラーを返す

### Requirement: ビューで一覧を取る
CLI の `task list --view` と MCP の `list_tasks` の `view` は、指定したプロジェクトのビューの状態の絞り込み・条件・グループ分けで一覧を返し、表示形式は使わない (MUST)。条件の指定と一緒ならエラーにする。ビューの gid が使えなくなっていれば、外さずにエラーにする。
根拠: internal/cli/task.go; internal/mcpserver/tasks.go; TestTaskListViewRefusesFilters, TestListTasksView

#### Scenario: CLI で保存して一覧を取る
- **WHEN** `asagao views save 期限切れ --project 新居 --status overdue --group-by assignee` の後に `asagao task list --project 新居 --view 期限切れ --json` を動かす
- **THEN** 新居の期限切れの未完了タスクを、担当者ごとのグループで返す

#### Scenario: ビューと条件を一緒に指定する
- **WHEN** MCP の `list_tasks` に `{"project": "新居", "view": "期限切れ", "tags": ["急ぎ"]}` が渡る
- **THEN** ビューと条件は一緒に使えない、というエラーになる

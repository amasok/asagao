# project-views Specification

## Purpose

プロジェクトごとに絞り込み・グループ分け・表示の組を名前付きのビューとして保存して切り替える決まり (Issue #242)。ビューの中身 (状態・タグ・項目・担当者・グループ分け・表示形式と、ローカルだけ / Asana だけの `where`、Issue #270、リストの列とカードに出す項目、Issue #271) と置き場所、TUI のタブと一覧、CLI と MCP のビューの操作 (一覧・保存・名前の変更・削除) を書く。ビューは Asana のプロジェクトとローカルのプロジェクト (`desk:`、Issue #284。使えるのは表示形式・状態・期日の列だけ。ローカルのプロジェクトの `where` は、並べた Asana の参照を出すか (local / asana)、Issue #313) のもので、GitHub の Project・保存した検索・マイタスクの表示は扱わない。今の実装は `internal/config/views.go`、`internal/app/views.go`、`internal/tui/views.go`、`internal/cli/views.go`、`internal/mcpserver/views.go`。

## Requirements

### Requirement: ビューの中身と置き場所
Asana のプロジェクトごとに、名前・表示形式 (`list`・`board`・`timeline`・`calendar`)・状態の絞り込み・タグ (と一致の仕方)・カスタムフィールド・担当者の条件・グループ分けの組を、名前付きのビューとして `$XDG_CONFIG_HOME/asagao/views.toml` に保存する (MUST)。タグ・項目・担当者は gid で書き、グループ分けは `ViewState.GroupBy` と同じ形で書く。並び順は持たない。保存は一時ファイルからの置き換えで行い、変更はプロセスをまたいで 1 つずつ行う。 ローカルのプロジェクトのビューは「ローカルのプロジェクトのビュー」に従う。
根拠: internal/config/views.go; internal/app/views.go; TestViewFileRoundTrip, TestViewFileConcurrentSaves

#### Scenario: 今の表示を保存する
- **WHEN** 担当者 › 優先度で分け、タグ「急ぎ」で絞ったボードのプロジェクトで、ビューを「急ぎボード」として保存する
- **THEN** `views.toml` に、そのプロジェクトの gid・`mode = "board"`・タグの gid・`group_by = "assignee,field:<優先度の gid>"` を持つ `[[view]]` が足される

#### Scenario: 2 つの asagao が同時に保存する
- **WHEN** TUI と CLI がほぼ同時に別の名前のビューを保存する
- **THEN** どちらのビューもファイルに残る

### Requirement: ビューの決まり
ビューの名前は 1〜40 文字で、前後に空白を持たず、制御文字・改行を含まず、同じプロジェクトの中で重ならない (MUST)。名前と列は、絵文字のゼロ幅接合子のほかに、見えない書式文字 (Unicode Cf。旗のタグ文字も) を含まない (MUST。前の版で保存した名前は、読めて消せる)。1 つのプロジェクトに 20 個、ファイル全体で 500 個まで、ファイルは 1MiB までとする。表示形式・状態・置き場所 (`where`)・一致の仕方は決まった値だけで、条件は複数条件の絞り込みと同じ上限を持つ。保存の前にも大きさを見て、上限を超える保存は書かずにエラーにする。決まりに合わないビューが 1 つでもあれば、ファイル全体を読み込みのエラーにし、保存も削除もしない。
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
ビューのある Asana のプロジェクトかローカルのプロジェクトを開いているとき、TUI は見出しの下にビューを番号付きで並べたタブの行を出す (MUST)。`1`〜`9` は N 番目のビューに切り替え、表示形式・状態の絞り込み・表示するタスクの置き場所 (Asana のみ)・タグ・項目・担当者の条件・グループ分けを今の状態に流し込み、グループ分けはプロジェクトの記憶にも書く。光らせるのは、最後に選んだビューがあればそれ (置き場所を含めて今の表示と違えば `*` を付ける)、無ければ今の表示と中身が同じ最初のビューで、ビューは gid に直した形で比べる。ビューの無いプロジェクトではタブの行を出さない。プロジェクトを移っただけでは、ビューを流し込まない。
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
CLI の `views list|save|rename|rm` と MCP の `list_views`・`save_view`・`rename_view`・`delete_view` は、TUI と同じ `views.toml` を同じ決まりで読み書きする (MUST)。名前の変更は、ビューの中身と並びの番号を変えず、同じ名前がもうあればエラーにする。削除は数字の gid か `desk:` の gid なら、キャッシュに無いプロジェクトでも受ける。`save_view`・`rename_view`・`delete_view` は書き込みのツールで、読み取り専用のサーバーには出さない。
根拠: internal/cli/views.go; internal/mcpserver/views.go; internal/app/views.go (ResolveView); TestCLIViewsRoundTrip, TestMCPSaveViewLimits, TestReadOnlyServerHasNoSaveView; Issue #334

#### Scenario: 消したプロジェクトのビューを消す
- **WHEN** キャッシュに無くなったプロジェクトの gid を `--project` に渡して `asagao views rm 担当者別` を動かす
- **THEN** そのビューが消える

#### Scenario: 名前だけを変える
- **WHEN** 3 つのビューの 1 番目に `asagao views rename 担当者別 担当別 --project "Web サイト改修"` を動かす
- **THEN** 1 番目のまま名前だけが変わり、監査の記録に 1 行残る

#### Scenario: もうある名前に変える
- **WHEN** MCP の `rename_view` の `new_name` に、同じプロジェクトにある名前を渡す
- **THEN** エラーになり、ファイルは変わらない

#### Scenario: GitHub の Project に保存する
- **WHEN** `asagao views save 進行中 --project owner/3` を動かす
- **THEN** ビューは Asana のプロジェクトとローカルのプロジェクトに作れる、というエラーになり、ファイルは変わらない

#### Scenario: エージェントが長すぎる名前で保存する
- **WHEN** MCP の `save_view` に 41 文字の名前か、改行を含む名前が渡る
- **THEN** ファイルを開かずにエラーを返す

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

### Requirement: ビューの表示するタスクの置き場所
ビューは表示するタスクの置き場所 `where` (`all`・`local`・`asana`) を持たなければならない (MUST)。既定の `all` は書かず、`where` の無いビューは `all` (Asana とローカル) として読む。CLI の `views save --where` と MCP の `save_view` の `where` は、前後の空白と大文字を許して小文字の名前で書き、`github` とほかの値はエラーにする。`list_views`・`views list --json` は `where` を出す。 ローカルのプロジェクトのビューは「ローカルのプロジェクトのビュー」に従う。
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

### Requirement: ビューの列
名前付きビューは、カードとリストの行に出す項目を `columns` (`assignee`・`due`・`tags`・`field:<gid>` を出す順に並べたもの、何も出さないときは `["none"]`) として持てる (MUST)。`columns` の無いビューはプロジェクトの設定に従う。TUI でビューを選ぶとその項目を使い、列を決めたビューを選んだまま `"` で変えるとタブに `*` が付き、上書きで保存する (プロジェクトの設定は変えない)。ビューを選んでいないとき・列を決めないビューを選んでいるときの `"` はプロジェクトの設定を変える。並びの違うビューは別のものとみる。見つからないフィールドの列は除いて出し、上書きで残す。 ローカルのプロジェクトのビューは「ローカルのプロジェクトのビュー」に従う。
根拠: 実装で書く (design-views.md 1 章・3 章)

#### Scenario: 自分のタスクのビュー
- **WHEN** `columns = ["due", "tags"]` のビューを選ぶ
- **THEN** カードとリストの行に担当者が出ず、リストの列は期日・タグの順になる

#### Scenario: ビューの中で変える
- **WHEN** ビューを選んだまま `"` でタグを外す
- **THEN** タブに `*` が付き、プロジェクトの設定は変わらず、上書きするとビューの `columns` からタグが消える

#### Scenario: 見つからない列
- **WHEN** `columns = ["due", "field:999"]` のビューで、999 がもうプロジェクトに無いときに上書きする
- **THEN** 期日だけが出て、`*` は付かず、上書きしたあとも `field:999` が残る

#### Scenario: 列を決めないビュー
- **WHEN** `columns` の無いビューを選ぶ
- **THEN** プロジェクトの設定 (無ければ最初の表示) の項目が出る

### Requirement: ビューの列の検査
ビューの `columns` は、33 個まで (ローカルのプロジェクトは別の要件) (フィールドは 30 個まで)、1 つ 120 バイトまで、`assignee`・`due`・`tags`・`none`・`field:<名前か gid>` のどれか、制御文字なし、重なりなし、`none` は単独とし、合わないときは `columns` の欄を示すエラーにする (MUST)。CLI の `views save --column` (繰り返し) と MCP の `save_view` の `columns` は、決まった名前の大文字・小文字と前後の空白を許し、数の上限をキャッシュを読む前に見て、`field:` の名前をプロジェクトのフィールドの gid にして保存する。名前が曖昧・見つからない・フィールドが取れないプロジェクトはエラーにする。エラーに含める値は制御文字を除いて 64 バイトで切る。`views list` と `list_views` には `columns` を出す。
根拠: 実装で書く (design-views.md 2 章・4 章)

#### Scenario: CLI で保存
- **WHEN** `asagao views save today --project Home --column Due --column "field:見積もり"` を実行する
- **THEN** ビューは `columns = ["due", "field:<見積もりの gid>"]` で保存され、`views list` に `columns=due,field:<gid>` が出る

#### Scenario: 知らない名前
- **WHEN** MCP の `save_view` に `columns: ["owner"]` を渡す
- **THEN** `columns` の欄のエラーになり、何も保存されない

#### Scenario: 重なり
- **WHEN** `--column "field:見積もり" --column field:<見積もりの gid>` で保存する
- **THEN** 列を 2 回書いているエラーになる

#### Scenario: 多すぎる
- **WHEN** MCP の `save_view` に 34 個の `columns` を渡す
- **THEN** キャッシュを読む前に、列は 33 個までのエラーになる

### Requirement: ローカルのプロジェクトのビュー
ビューの `project` は、Asana のプロジェクトの数字の gid か、ローカルのプロジェクトの `desk:` と 16 桁の小文字の 16 進数の gid でなければならない (MUST)。ローカルのプロジェクトのビューが持てるのは、名前・表示形式 (4 つ)・状態 (5 つ)・列 (`due` か `["none"]`)・`where` (`local` か `asana`) だけで、ほかの鍵を書いたビューは、その鍵のエラーにする (手で書いたファイルなら、ファイル全体を読み込みのエラーにして保存も削除もしない)。数の上限は Asana のプロジェクトと同じに数える。保存は、store にあって上げていないローカルのプロジェクトにだけできる。
根拠: Issue #284 (design.md 1・2 章)、参照は Issue #313 (local-link の design.md 8 章)

#### Scenario: ローカルのプロジェクトに保存する
- **WHEN** `asagao views save 今週 --project desk:8f3a1c0e5b7d2a94 --mode calendar --status due_week --column Due --where local` を動かす
- **THEN** `views.toml` に `project = "desk:8f3a1c0e5b7d2a94"`・`mode = "calendar"`・`status = "due_week"`・`columns = ["due"]`・`where = "local"` を持つ `[[view]]` が足される

#### Scenario: 無いローカルのプロジェクトに保存する
- **WHEN** MCP の `save_view` に、store に無い `desk:0000000000000000` が渡る
- **THEN** `project` の欄のエラーになり、ファイルは変わらない

#### Scenario: タグを付けて保存する
- **WHEN** MCP の `save_view` に、ローカルのプロジェクトと `tags: ["急ぎ"]` が渡る
- **THEN** `tags` の欄の、ローカルのプロジェクトのビューには書けないというエラーになり、ファイルは変わらない

#### Scenario: 形の合わない gid
- **WHEN** `views.toml` のビューに `project = "desk:XYZ"` が書いてある
- **THEN** `project` の欄のエラーで読み込めず、TUI はタブの行を出さず、保存も削除もしない

#### Scenario: ビューで一覧を取る
- **WHEN** 参照の無いローカルのプロジェクト「調査メモ」で `asagao task list --project 調査メモ --view 今週` を動かす
- **THEN** 「調査メモ」の、今週が期日の未完了のタスクを返す

### Requirement: ローカルのプロジェクトのビューと消す・上げる
ローカルのプロジェクトを消しても、上げても (Asana に送っても)、そのビューは `views.toml` に残さなければならない (MUST)。`views list`・`list_views` はそれを `missing` (上げたものは `sent` も) として出し、`views rm --project desk:…`・`delete_view` は store に無い `desk:` の gid でも受けて消す。同じ gid で戻したローカルのプロジェクトでは、ビューをそのまま使える。上げた先の Asana のプロジェクトへビューを移さない。
根拠: Issue #284 (design.md 5 章)

#### Scenario: 消して戻す
- **WHEN** ビュー「今週」のあるローカルのプロジェクトを消し、「⌂ ローカルの動き」から戻す
- **THEN** 消したあいだは `views list` に「ありません」と出て、戻したあとは TUI のタブの行に「今週」が出る

#### Scenario: 消したプロジェクトのビューを消す
- **WHEN** 消したローカルのプロジェクトの gid で `asagao views rm 今週 --project desk:8f3a1c0e5b7d2a94` を動かす
- **THEN** そのビューが消える

### Requirement: ローカルのプロジェクトのビューを TUI と CLI・MCP で使う
ローカルのプロジェクトのビューを当てるとき、TUI は置き場所 (`f` の「すべて / ローカルだけ / Asana だけ」) を変えず、タグ・項目・担当者の条件を外し、ビューが持てないものを `*` の比べ方に入れない (MUST)。`"` はローカルのプロジェクトでは期日だけを出す。CLI と MCP はローカルのプロジェクトを名前か `desk:` の gid で受け、`views list` と `list_views` はそのビューに `local` を付ける。
根拠: Issue #284 (design.md 3・4 章)

#### Scenario: ローカルのプロジェクトで切り替える
- **WHEN** ビュー「今週」(`mode = "calendar"`、`status = "due_week"`) のあるローカルのプロジェクトで `2` を押す
- **THEN** カレンダーに変わり、状態が今週になり、タブの「2 今週」が `*` なしで光る

#### Scenario: ローカルのビューは置き場所を変えない
- **WHEN** Asana のプロジェクトで `f` から「ローカルだけ」を選び、ローカルのプロジェクトに移ってビューを当て、Asana のプロジェクトに戻る
- **THEN** Asana のプロジェクトは「ローカルだけ」のまま

### Requirement: ローカルのプロジェクトのビューの置き場所
ローカルのプロジェクトのビューは、`where` の無いときローカルのタスクと参照で並べた Asana のタスクの両方を、`local` のときローカルのタスクだけを、`asana` のとき参照だけを出さなければならない (MUST)。
根拠: Issue #313 (local-link の design.md 8 章)

#### Scenario: 参照だけのビュー
- **WHEN** `where = "asana"` のローカルのプロジェクトのビュー「Asana の分」で `asagao task list --project 調査メモ --view Asana の分` を動かす
- **THEN** 調査メモに参照で並べた Asana のタスクだけを返す

### Requirement: CLI と MCP のビューの保存の検査
CLI と MCP でビューを保存するとき、プロジェクト・タグ・項目・担当者の名前を gid に直し、知らない名前は近い名前を添えたエラーにし、GitHub の Project はエラーにする (MUST)。
根拠: internal/app/views.go (ResolveView); TestMCPSaveViewLimits (「CLI と MCP のビュー」から分けた。中身は同じ)

#### Scenario: 知らないタグの名前で保存する
- **WHEN** 条件に、無いタグの名前を書いてビューを保存する
- **THEN** 近い名前を添えたエラーになり、ファイルは変わらない

## ADDED Requirements

### Requirement: ローカルのプロジェクトのビュー
ビューの `project` は、Asana のプロジェクトの数字の gid か、ローカルのプロジェクトの `desk:` と 16 桁の小文字の 16 進数の gid でなければならない (MUST)。ローカルのプロジェクトのビューが持てるのは、名前・表示形式 (4 つ)・状態 (5 つ)・列 (`due` か `["none"]`) だけで、タグ・一致の仕方・カスタムフィールド・担当者・グループ分け・`local` 以外の `where`・`due` と `none` 以外の列を書いたビューは、その鍵のエラーにする (手で書いたファイルなら、ファイル全体を読み込みのエラーにして保存も削除もしない)。`where` は書かず、いつもローカルのタスクだけを出す。数の上限は Asana のプロジェクトと同じに数える。
根拠: Issue #284 (design.md 1・2 章)

#### Scenario: ローカルのプロジェクトに保存する
- **WHEN** `asagao views save 今週 --project desk:8f3a1c0e5b7d2a94 --mode calendar --status due_week --column Due --where local` を動かす
- **THEN** `views.toml` に `project = "desk:8f3a1c0e5b7d2a94"`・`mode = "calendar"`・`status = "due_week"`・`columns = ["due"]` を持ち、`where` を持たない `[[view]]` が足される

#### Scenario: タグを付けて保存する
- **WHEN** MCP の `save_view` に、ローカルのプロジェクトと `tags: ["急ぎ"]` が渡る
- **THEN** `tags` の欄の、ローカルのプロジェクトのビューには書けないというエラーになり、ファイルは変わらない

#### Scenario: 形の合わない gid
- **WHEN** `views.toml` のビューに `project = "desk:XYZ"` が書いてある
- **THEN** `project` の欄のエラーで読み込めず、TUI はタブの行を出さず、保存も削除もしない

#### Scenario: ビューで一覧を取る
- **WHEN** `asagao task list --project 調査メモ --view 今週` を動かす
- **THEN** ローカルのプロジェクト「調査メモ」の、今週が期日の未完了のタスクを返す

### Requirement: ローカルのプロジェクトのビューと消す・上げる
ローカルのプロジェクトを消しても、上げても (Asana に送っても)、そのビューは `views.toml` に残さなければならない (MUST)。`views list`・`list_views` はそれを `missing` として出し、`views rm --project desk:…`・`delete_view` は store に無い `desk:` の gid でも受けて消す。同じ gid で戻したローカルのプロジェクトでは、ビューをそのまま使える。上げた先の Asana のプロジェクトへビューを移さない。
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

## MODIFIED Requirements

### Requirement: TUI のタブの行と切り替え
ビューのある Asana のプロジェクトかローカルのプロジェクトを開いているとき、TUI は見出しの下にビューを番号付きで並べたタブの行を出す (MUST)。`1`〜`9` は N 番目のビューに切り替え、表示形式・状態の絞り込み・表示するタスクの置き場所・タグ・項目・担当者の条件・グループ分けを今の状態に流し込み、グループ分けはプロジェクトの記憶にも書く。光らせるのは、最後に選んだビューがあればそれ (置き場所を含めて今の表示と違えば `*` を付ける)、無ければ今の表示と中身が同じ最初のビューで、ビューは gid に直した形で比べる。ビューの無いプロジェクトではタブの行を出さない。プロジェクトを移っただけでは、ビューを流し込まない。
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

### Requirement: CLI と MCP のビュー
CLI の `views list|save|rm` と MCP の `list_views`・`save_view`・`delete_view` は、TUI と同じ `views.toml` を同じ決まりで読み書きする (MUST)。保存のときはプロジェクト・タグ・項目・担当者の名前を gid に直し、知らない名前は近い名前を添えたエラーにし、GitHub の Project はエラーにする。削除は数字の gid か `desk:` の gid なら、キャッシュに無いプロジェクトでも受ける。`save_view`・`delete_view` は書き込みのツールで、読み取り専用のサーバーには出さない。
根拠: internal/cli/views.go; internal/mcpserver/views.go; internal/app/views.go (ResolveView); TestCLIViewsRoundTrip, TestMCPSaveViewLimits, TestReadOnlyServerHasNoSaveView

#### Scenario: 消したプロジェクトのビューを消す
- **WHEN** キャッシュに無くなったプロジェクトの gid を `--project` に渡して `asagao views rm 担当者別` を動かす
- **THEN** そのビューが消える

#### Scenario: エージェントが長すぎる名前で保存する
- **WHEN** MCP の `save_view` に 41 文字の名前か、改行を含む名前が渡る
- **THEN** ファイルを開かずにエラーを返す

#### Scenario: GitHub の Project に保存する
- **WHEN** `asagao views save 進行中 --project owner/3` を動かす
- **THEN** ビューは Asana のプロジェクトとローカルのプロジェクトに作れる、というエラーになり、ファイルは変わらない

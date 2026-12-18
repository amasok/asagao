# task-filter Specification

## Purpose

タスクの絞り込みの決まり。同じ軸に複数の値を指定するとき (Issue #240) は、同じ軸の値は OR、違う軸は AND、タグは「すべて付いている」も選べ、CLI・MCP・保存した検索・TUI で同じに扱い、値の 1 つずつを検査する。TUI で Asana とローカルが混ざる画面 (Asana のプロジェクトと検索) を、ローカルだけ / Asana だけに切り替えること (Issue #270) と、CLI・MCP で返事待ちのタスクだけに絞ること (`--awaiting-reply`・`awaiting_reply`、Issue #282) もここで決める。種類での絞り込みにローカルのマイルストーンを入れること (Issue #293)、ローカルのタスクを担当と前提 (待っている・止めている) で絞ること (CLI・MCP の `--where` の項目と TUI の `f`、Issue #296) もここ。CLI・MCP の `--where` の読み方そのものは local-tasks が受け持つ。今の実装は `internal/readmodel/filter.go`、`internal/store/filter.go`、`internal/app/searches.go`。

## Requirements

### Requirement: 同じ軸の複数の値は OR、違う軸は AND
タスクの絞り込み (TUI・CLI の `task list`・`search`、MCP の `list_tasks`・`search_tasks`、保存した検索) は、タグ・担当者・カスタムフィールドに複数の値を持てなければならない (MUST)。同じ軸の値はどれかに当たれば残し、違う軸どうしはすべてに当たるものだけを残す。カスタムフィールドは項目ごとに 1 つの軸とし、同じ項目の値は OR、違う項目は AND とする。項目は、書いた名前か gid を大文字小文字を区別せずに比べて数える。同じ値を 2 回書いても 1 回と同じ、空の値は無いものとして扱う。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 担当者を 2 人
- **WHEN** 担当者に自分と田中さんを指定して一覧を出す
- **THEN** 担当者が自分か田中さんのタスクが出る

#### Scenario: 2 つの項目
- **WHEN** `優先度=高`・`優先度=中`・`ステータス=進行中` を指定する
- **THEN** 優先度が高か中で、かつステータスが進行中のタスクだけが出る

#### Scenario: 1 つだけのとき
- **WHEN** 今までどおりタグを 1 つだけ指定する
- **THEN** 結果は複数指定を入れる前と同じ

### Requirement: タグは「すべて付いている」も選べる
タグの条件は、既定ではどれかのタグが付いたタスクを残し、一致の仕方に `all` を選んだときはすべてのタグが付いたタスクだけを残さなければならない (MUST)。一致の仕方は `any`・`all`・空 (`any` と同じ) だけを受け付け、ほかはエラーにする。
根拠: 実装で書く (design.md 1 章)

#### Scenario: すべて
- **WHEN** `--tag 急ぎ --tag 確認待ち --tag-match all` で一覧を出す
- **THEN** 両方のタグが付いたタスクだけが出る

#### Scenario: 知らない一致の仕方
- **WHEN** MCP の `tag_match` に `both` を渡す
- **THEN** `tag_match` のエラーになり、何も出さない

### Requirement: 複数の値の 1 つずつを検査する
絞り込みは、複数の値の 1 つずつに単数のときと同じ検査をかけなければならない (MUST): 知らないタグ・項目名はその値と近い名前を出してエラー、項目名の空はエラー、担当者を決められなければエラー。全員 (`any`・`all`) をほかの担当者と一緒に書いたとき、1 つの軸の値が 20 個より多いときもエラーにする。キャッシュを読まない形の検査 (数・長さ・混在) を名前の検査より先にし、名前はタグ・項目・担当者の順、軸の中は書かれた順に見て、最初のエラーを返し何も出さない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: 2 つ目のタグの書き間違い
- **WHEN** タグに `急ぎ` と `desing` を指定し、キャッシュに `design` はあるが `desing` は無い
- **THEN** `desing` が無いことと近い名前 `design` を示すエラーになる

#### Scenario: 全員と人を混ぜる
- **WHEN** 担当者に `any` と `田中` を指定する
- **THEN** `assignee` のエラーになる

#### Scenario: 多すぎる
- **WHEN** MCP の `tags` に 21 個の違うタグ (キャッシュに無いものを含む) を渡す
- **THEN** 20 個までであることを示すエラーになる

### Requirement: 単数の指定はそのまま使える
CLI は `--tag`・`--field`・`--assignee` を繰り返して書けなければならず (MUST)、1 つだけ書いたときと書かなかったときは今と同じ意味にする。MCP は今の `tag`・`field`・`assignee` を残し、配列の `tags`・`fields`・`assignees` と両方あれば 1 つの条件にまとめる。担当者の既定 (自分、プロジェクトを指定したときは全員) は、担当者を 1 つも書かなかったときだけ効かせる。
根拠: 実装で書く (design.md 3・4 章)

#### Scenario: 単数と配列を合わせる
- **WHEN** `list_tasks` に `tag: "A"` と `tags: ["B"]` を渡す
- **THEN** A か B が付いたタスクが出る

#### Scenario: 配列だけの担当者
- **WHEN** `list_tasks` に `assignees: ["田中"]` だけを渡す
- **THEN** 既定の「自分」は加わらず、田中さんのタスクだけが出る

### Requirement: 保存した検索の複数の鍵
`searches.toml` は、今の `tag`・`field`・`assignee` に加えて、`tags`・`fields`・`assignees` (文字列の配列) と `tag_match` を読めなければならない (MUST)。単数と複数の両方があればまとめる。`searches save` は値が 1 つなら単数の鍵、2 つ以上なら複数の鍵だけに書く。値ごとに制御文字・改行を検査する。
根拠: 実装で書く (design.md 5 章)

#### Scenario: 値 1 つの保存
- **WHEN** `asagao searches save s --tag 急ぎ` を実行する
- **THEN** ファイルには `tag = "急ぎ"` が書かれ、`tags` は書かれない

#### Scenario: まとめると 1 つ
- **WHEN** `asagao searches save s --tag 急ぎ --tag 急ぎ --tag-match all` を実行する
- **THEN** ファイルには `tag = "急ぎ"` だけが書かれ、`tags`・`tag_match` は書かれない (前の asagao でも読める)

#### Scenario: 値 2 つの保存と実行
- **WHEN** `asagao searches save s --tag 急ぎ --tag 確認待ち` のあと `run_saved_search` で `s` を走らせる
- **THEN** ファイルには `tags = ["急ぎ", "確認待ち"]` が書かれ、どちらかが付いたタスクが出る

### Requirement: TUI で条件を付け外しして見せる
TUI のタグ・カスタムフィールド・担当者の絞り込みのピッカーは、選ぶたびにその値を付け外しし、開いたまま一覧を読み直さなければならない (MUST)。「絞り込みを外す」でその軸の条件を全部外す。タグのピッカーでは一致の仕方を切り替えられる。ヘッダーには軸ごとに 1 つの札を出し、札の中は OR を `|`、タグの AND を `&` でつなぐ。マイタスクの一覧では担当者のピッカーを開かない。
根拠: 実装で書く (design.md 6 章)

#### Scenario: 2 つのタグを付ける
- **WHEN** タグのピッカーで `#急ぎ` と `#確認待ち` を選ぶ
- **THEN** ピッカーは開いたままで、ヘッダーに `#急ぎ|#確認待ち` が出て、一覧はどちらかが付いたタスクになる

#### Scenario: 1 つだけ外す
- **WHEN** 付いている `優先度: 中` をもう一度選ぶ
- **THEN** `優先度: 中` だけが外れ、ほかの条件は残る

#### Scenario: マイタスクで担当者
- **WHEN** マイタスクの一覧で担当者で絞るメニューを選ぶ
- **THEN** ピッカーは開かず、マイタスクでは担当者で絞れないと出る

### Requirement: ローカルだけのタスクと GitHub の Item
ローカルだけのタスクは、担当者の条件をローカルの担当で見て (`me` は担当 `me`、`agent` は担当 `agent`、`none` は未設定、`any` は全部、人の gid か名前には当たらない)、タグの条件が 1 つでもあれば出さず、カスタムフィールドの条件はローカルの値で同じ決まり (項目ごとに AND、値は OR) で見なければならない (MUST)。担当の既定 (`list_tasks` の `me`) はローカルに当てない。GitHub の Item は、タグ・カスタムフィールドの条件があれば出さず、`unapplied` にその条件の名前を出す。担当者の条件に自分が入っていれば、ほかの人と一緒でも自分の Item を出し、自分が入っていなければ出さずに `unapplied` に `assignee` を出す (`agent`・`none` だけのときは、どの Item にも当たらないので出さず、`unapplied` にも出さない)。
根拠: 実装で書く (design.md 7 章)。ローカルの担当は Issue #296 (design.md 5.1)

#### Scenario: 自分と他人
- **WHEN** `where: "all"` で担当者に自分と田中さんを指定する
- **THEN** 自分の GitHub の Item と、担当 `me` のローカルのタスクが出る

#### Scenario: 他人だけ
- **WHEN** `where: "all"` で担当者に田中さんだけを指定する
- **THEN** GitHub の Item とローカルのタスクは出ず、`unapplied` に `assignee` が出る

### Requirement: TUI で表示するタスクの置き場所を切り替える
TUI の状態の絞り込み (`f`) の一覧は、状態とは別の組として「すべて」「ローカルだけ」「Asana だけ」を持たなければならない (MUST)。状態とは AND で掛かり、既定は「すべて」で、TUI を起動するたびに「すべて」に戻る。効くのは Asana のプロジェクトの一覧・ボード・タイムライン・カレンダーと検索だけで、マイタスク・受信トレイ・最近の変更・保存した検索・ローカルのプロジェクト・GitHub の Project では選べず (理由を添えて出す) 中身を変えない。検索の「Asana だけ」は GitHub の Item を出さず、「すべて」は今と同じく Asana・ローカル・GitHub の Item を出す。「すべて」以外で効く画面にいるときは、見出しに今の切り替えを出す。
根拠: 実装で書く (design.md 1〜3 章)

#### Scenario: 期限切れのローカルだけ
- **WHEN** Asana のプロジェクトのボードで、`f` から「期限切れ」を選び、もう一度 `f` から「ローカルだけ」を選ぶ
- **THEN** そのプロジェクトに置いた期限切れのローカルのタスクだけが出て、見出しに `[期限切れ]` と `[⌂ ローカルだけ]` が出る

#### Scenario: 検索で Asana だけ
- **WHEN** 「Asana だけ」にして `/` で検索する
- **THEN** Asana のタスクだけが出て、ローカルのタスクと GitHub の Item は出ない

#### Scenario: マイタスクでは効かない
- **WHEN** 「ローカルだけ」にしたままマイタスクを開く
- **THEN** マイタスクは今と同じ Asana のタスクを出し、見出しに札は出ず、`f` の一覧の「表示するタスク」の組は選べない

#### Scenario: プロジェクトのカレンダー
- **WHEN** 「すべて」のまま、期日のあるローカルのタスクを置いた Asana のプロジェクトのカレンダーを開く
- **THEN** そのローカルのタスクもカレンダーに出る

#### Scenario: ローカルだけで Asana にも探す
- **WHEN** 「ローカルだけ」で検索した後に `g` を押す
- **THEN** Asana には問い合わせず、ローカルだけを表示中だと状況の行に出る

### Requirement: 返事待ちで絞る
`asagao task list --awaiting-reply` と MCP の `list_tasks {awaiting_reply: true}` は、返事待ち (local-tasks の「返事待ちの決まり」) のタスクだけを、最後の AI の発言の新しい順に返す (MUST)。`where` を渡さないときは Asana のタスクとローカルのタスクの両方を読み、担当者を渡さないときは担当者で絞らない。ほかの絞り込みとは AND で効く。`limit` は、両方の置き場所の行を合わせて並べたあとに切る。`where` が `github` だけのときと、`view`・`group_by`・`include_subtasks`・`modified_within_days` (`--modified-within`) と一緒のときは断る。絞り込みはビューに保存しない。CLI は、`--project` を渡さないとき `.asana.json` のプロジェクトで絞らない (返事待ちは、どこのものでも全部を出す)。
根拠: Issue #282 (design.md 5.2)

#### Scenario: 既定で両方を読む
- **WHEN** 返事待ちのローカルのタスクと、他人が担当の Asana のタスクのスレッドが返事待ちのとき、`list_tasks {awaiting_reply: true}` を呼ぶ
- **THEN** 両方が、最後の AI の発言の新しい順に返る

#### Scenario: .asana.json のあるフォルダ
- **WHEN** `.asana.json` がプロジェクト A を指すフォルダで、プロジェクト B のタスクのスレッドが返事待ちのとき、`asagao task list --awaiting-reply` を実行する
- **THEN** プロジェクト B のタスクも出る

#### Scenario: GitHub だけ
- **WHEN** `asagao task list --awaiting-reply --where github` を実行する
- **THEN** エラーで終わる

### Requirement: 行に返事待ちを付ける
`task list --json`・`list_tasks` の行と、`task show --json`・`get_task` は、返事待ちのタスクにだけ `awaiting_reply: true`・`awaiting_reply_at` (最後の AI の発言の時刻、RFC 3339)・`awaiting_reply_by` (その書き手) を付ける (MUST)。返事待ちでないタスクには、どれも出さない。一覧は返事待ちを 1 回の読み出しで求め、行ごとに読み直さない。
根拠: Issue #282 (design.md 5.1・5.3)

#### Scenario: 返事待ちでない行
- **WHEN** 会話の最後が人の発言のタスクを `task list --where local --json` で読む
- **THEN** その行に `awaiting_reply`・`awaiting_reply_at`・`awaiting_reply_by` のどれも無い

#### Scenario: limit より多い返事待ち
- **WHEN** 返事待ちが Asana のタスクに 3 件、ローカルのタスクに 3 件あり、`list_tasks {awaiting_reply: true, limit: 2}` を呼ぶ
- **THEN** 置き場所にかかわらず、最後の AI の発言の新しい 2 件が返る

### Requirement: 種類で絞るとローカルのマイルストーンも入る
MCP の `list_tasks {resource_subtype: …}`・CLI の `task list --type`・ビューの種類の条件で `milestone` か `default_task` を選んだときは、ローカルのタスクも、その種類のものを返さなければならない (MUST)。`approval` とカスタムタイプで絞るときは、ローカルのタスクを読まない (ローカルはその種類を持たない)。
根拠: Issue #293 (design.md 4 章)

#### Scenario: マイルストーンで絞る
- **WHEN** Asana のマイルストーンとローカルのマイルストーンと、ローカルの普通のタスクがあるときに `list_tasks {resource_subtype: "milestone"}` を呼ぶ
- **THEN** 2 つのマイルストーンが返り、ローカルの普通のタスクは返らない

### Requirement: ローカルだけの担当の値
`list_tasks`・`search_tasks` の `assignee`・`assignees` と CLI の `task list`・`search` の `--assignee` は、`agent` と `none` を受け、Asana のタスクと GitHub の Item には当てない (MUST)。`where` を渡さずにローカルだけの値 (`agent`・`none`・`blocking`・`blocking_agent`) を渡したら Asana とローカルの両方を読み、`where` が `asana` か `github` なら断る。`agent`・`none` だけのときは Asana のタスクを返さない。ローカルの `me` はログインしていなくても使える。`me`・`agent`・`none` は混ぜられ (どれかに当たるもの)、`any` は今と同じくほかと混ぜられない。
根拠: Issue #296 (design.md 5.1)

#### Scenario: エージェントの持っているもの
- **WHEN** `asagao task list --assignee agent` を実行する
- **THEN** 担当 `agent` のローカルのタスクだけが出る

#### Scenario: where を省いて list_tasks で agent
- **WHEN** 担当 `agent` のローカルのタスクと Asana のタスクがあるときに `list_tasks {"assignee": "agent"}` を呼ぶ
- **THEN** 担当 `agent` のローカルのタスクだけが返る

#### Scenario: Asana だけで agent
- **WHEN** `list_tasks {"where": "asana", "assignee": "agent"}` を呼ぶ
- **THEN** `agent` はローカルのタスクだけの値だというエラーになる

### Requirement: 前提で絞る
`list_tasks`・`search_tasks` の `blocked`・`blocking`・`blocking_agent` (CLI は `--blocked`・`--blocking`・`--blocking-agent`) は、終わっていない前提のあるタスク、未完了のタスクに待たれているタスク、担当 `agent` の未完了のタスクに待たれているタスクだけを返す (MUST)。`blocked` は Asana のタスク (キャッシュの未完了の依存) とローカルのタスクに効き、`blocking`・`blocking_agent` は Asana のタスクには当たらない。`blocking` と `blocking_agent` は一緒に渡せず、`view`・`group_by`・`include_subtasks`・`awaiting_reply` とも一緒に渡せない。
根拠: Issue #296 (design.md 5.2)

#### Scenario: AI を待たせている自分のタスク
- **WHEN** 担当 `me` の B を担当 `agent` の A が待ち、担当 `me` の C を担当 `me` の D が待つときに `asagao task list --where local --assignee me --blocking-agent` を実行する
- **THEN** B だけが出る

#### Scenario: where を省いて前提待ち
- **WHEN** 未完了の依存のある Asana のタスクと、前提待ちのローカルのタスクがあるときに `list_tasks {"assignee": "any", "blocked": true}` を呼ぶ
- **THEN** Asana のタスクだけが返る (`blocked` はローカルだけの値ではないので、`where` は既定の `asana` のまま)

#### Scenario: 前提待ち
- **WHEN** 同じ状態で `list_tasks {"where": "local", "blocked": true}` を呼ぶ
- **THEN** A と D が出る

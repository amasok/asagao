# 機能

TUI・CLI・MCP のどこからでも使える機能です。カスタムタイプ・タイムトラッキング・テンプレートは Asana の有料プランの機能で、プランにないときは Asana が 402 を返したのを覚えて自動で隠し、あとで試し直します。

| 機能 | プラン | TUI | CLI | MCP |
|---|---|---|---|---|
| [カスタムタイプ](#カスタムタイプ) | 有料（Starter から） | 詳細の「種類」「ステータス」の行 | `task type` / `task status` | `update_task`（`custom_type`・`custom_type_status`） |
| [タイムトラッキング](#タイムトラッキング) | 有料（Advanced から） | `space t h` | `time` | `*_time_entry` |
| [テンプレート](#テンプレート) | プランによる | `space t n` / `space p n` / `space p d` | `template` / `project duplicate` | `*_template*` / `duplicate_project` |
| [保存した検索](#保存した検索) | どれでも | `f` | `searches` | `list_saved_searches` / `run_saved_search` |
| [プロジェクトの名前付きビュー](#プロジェクトの名前付きビュー) | どれでも | `1`〜`9` で切り替え、`v s` で保存 | `views` / `task list --view` | `list_views` / `save_view` / `rename_view` / `delete_view`（組 view。[道具の組](mcp.md#道具の組--tools)）/ `list_tasks` の `view` |

## カスタムタイプ

Asana の有料プラン（Starter から）では、タスクの種類（バグ・依頼など）を自分で作り、種類ごとにステータスを持たせられます。asagao はプロジェクトで使える種類とステータスを同期のときに取り、詳細には「種類: バグ」「ステータス: 対応中」のように、一覧には `[バグ: 対応中]` のように出します。

- CLI は `task show`、MCP は `get_task`・`list_tasks`（`custom_type`・`custom_type_status`。`get_task` は選べる種類 `custom_types` も）に出します。
- 変えるのは TUI の詳細の「種類」「ステータス」の行、CLI の `task type` / `task status`、MCP の `update_task`（`custom_type`・`custom_type_status`。`resource_subtype` に種類の名前も可）です。オフラインでも積み、同期のときに送ります。
- 種類だけを変えたときは、その種類の最初のステータス（完了でないもの）にします。完了のステータスにするとタスクも完了になります。ステータスは、そのタスクの種類のものだけ選べます。
- Asana が種類の設定を受け付けなかった（API が対応していない、プランにない）ときは、種類とステータスの変更だけを理由付きで取りやめ、タスクの種類を元に戻します。同じ変更のほかの項目（名前など）はそのまま送ります。
- 種類やステータスそのものを作ったり変えたりすることは、Asana の API ではできません（Asana の画面で行います）。
- オフラインで作ったタスクの種類は、タスクを作ったあとで送ります。
- ワークスペースのプランにない（Asana が 402 を返した）ときは、そのワークスペースでは 24 時間問い合わせず、選択肢にも出しません（そのあと試し直します）。

## タイムトラッキング

Asana の有料プラン（Advanced から）では、タスクに作業時間を日ごとに記録できます。TUI は`space t h`、CLI は `time`、MCP は `*_time_entry` のツールで使います。

| 入れるもの | 書き方 |
|---|---|
| 時間 | `90`（分）・`90m`・`1h30m`・`1.5h`・`1:30`（1 件は 24 時間まで） |
| 日 | 期日と同じ書き方（`2026-11-12`・`昨日`・`-2d`）。省くと今日 |
| TUI での入力 | `1h30m 昨日` のように続けて入れる |

- 記録は見るときに Asana から取ります（同期では取りません）。記録・修正・削除はほかの変更と同じく、オフラインでも積んで次の同期で送ります。
- 送るのは時間と日だけです。説明・請求の区分・分類は Timesheets & Budgets のアドオンが要るので扱いません（読めた分類の名前は表示します）。
- Asana が 402（プランにない機能）を返したら、そのワークスペースでは 24 時間問い合わせません（すべてのワークスペースで返ったら、メニューやツールにも出しません）。24 時間たつとまた試すので、プランを上げれば自然に使えるようになります。

## テンプレート

Asana のタスクテンプレート・プロジェクトテンプレートから作れます。作るのは Asana の非同期の処理なので、オンラインのときだけです（outbox には積みません）。終わるまで最大 1 分待ち、作られたものをキャッシュに取り込みます。それより長くかかったときは、作られた分だけ取り込み、残りは次の同期で入ります。送ったあとで接続が切れたときは、Asana の一覧を見て、作られていればそれを使います（二重には作りません）。

```sh
asagao template tasks 新居                                 # このプロジェクトのタスクテンプレート
asagao template new-task 新居 週次レビュー --name 今週のレビュー
asagao template projects                                   # プロジェクトテンプレートと、求められる日付・役割
asagao template new-project 引っ越し 新しい家 --date 開始日=2026-12-01 --role 担当=me
asagao project duplicate 新居 "新居 2027"                  # テンプレートがなくても使える
```

- テンプレートはプランによって使えません。Asana が 402 を返したら、そのワークスペースでは TUI のメニューからその項目を消します（1 日たったら、また確かめます）。テンプレートが 1 つもないときも、TUI のメニューには出しません。
- TUI はメニューを開いたときと同期のあとに、テンプレートの一覧を Asana から取ります（10 分に 1 回まで）。
- プロジェクトテンプレートが求める日付（開始日など）を指定しなければ、今日の日付で作ります。
- `project duplicate` はフォーム（有料の機能）と、タスクが入っているほかのプロジェクトはコピーしません。

## 保存した検索

よく使う絞り込みに名前を付けて保存し、CLI・TUI（`space` `/`）・MCP から呼び出せます。保存先は `~/.config/asagao/searches.toml`（config.toml とは別のファイル）です。

```sh
asagao searches save 今週 --due-before +7d             # task list と同じフラグ
asagao searches save 請求 --query 請求書 --open         # --query があると search と同じ（全員の・完了済みも）
asagao searches save 今週 --due-before +14d --force     # 同じ名前は --force で上書き
asagao searches list                                   # 一覧（--json も可）
asagao searches run 今週                               # 実行（--limit で件数を変える）
asagao searches rm 今週
```

- 期日の相対指定（`+7d` など）はそのまま保存し、実行した日から数えます。プロジェクト名や担当者は実行するときに探します。
- `--query` のない検索は `task list` と同じく自分の未完了のタスク（`--project` なら全員の）を、ある検索は `search` と同じく全員の・完了済みも含むタスクを探します。`--assignee`・`--open`・`--completed`・`--all` で変えられます。
- searches.toml は手で書き換えてもかまいません（`[[search]]` の表を並べ、キーは `name`・`query`・`assignee`・`assignees`・`project`・`section`・`tag`・`tags`・`tag_match`・`field`・`fields`・`due_before`・`due_after`・`completion`・`overdue`・`modified_within_days`・`limit`）。読めない内容や知らないキーがあるとエラーになり、ファイルは書き換えません。保存すると書き直すので、コメントは残りません。
- 名前は 100 文字まで、保存できる検索は 500 個まで、1 つの値（`query`・`tag` など）は 1024 バイトまで、ファイルは 1MiB までです。超えた searches.toml を読むとエラーになります。500 個を超えたときは `asagao searches rm` で減らせます（増やす保存と上書きはできません）。ファイルが 1MiB を超えたときは、searches.toml から要らない `[[search]]` を手で消してください。値が長すぎる検索があるときも、どの検索のどのキーかがエラーに出るので、searches.toml を手で直してください。
- `--tag`・`--field`・`--assignee` を繰り返して保存すると（[CLI](cli.md) の絞り込みと同じ読み方）、値が 1 つなら今までの単数のキー（`tag = "急ぎ"`）、2 つ以上なら並びのキー（`tags = ["急ぎ", "確認待ち"]`）に書きます。`tag_match = "all"` は、タグが 2 つ以上で `--tag-match all` のときだけ書きます。単数と並びの両方があれば、単数を先頭にしてまとめます。
- 並びのキー（`tags`・`fields`・`assignees`・`tag_match`）を使った検索があると、それより前の asagao では保存した検索の一覧がエラーになります（黙って広く出すことはありません）。値が 1 つの検索は今までと同じファイルなので、前の asagao でも読めます。

## プロジェクトの名前付きビュー

Asana のプロジェクトと[ローカルのプロジェクト](#ローカルのプロジェクトのビュー)ごとに、表示形式・状態・タグ・カスタムフィールド・担当者・グループ分け・どのタスクを出すか（Asana のタスク・ローカルのタスク・両方）・行に出す項目（列）の組に名前を付けて保存します。TUI ではプロジェクトの見出しの下にタブとして並び、CLI・MCP からも保存・一覧・名前の変更・削除と、その条件での一覧ができます。保存先は `~/.config/asagao/views.toml` です。

```sh
asagao views save 担当者別 --project 新居 --group-by assignee,優先度
asagao views save 期限切れボード --project 新居 --mode board --status overdue
asagao views save 急ぎ --project 新居 --mode calendar --tag 急ぎ --field 優先度=高 --assignee me
asagao views save 手元のメモ --project 新居 --mode board --where local   # ローカルのタスクだけ
asagao views save 今日 --project 新居 --status due_week --assignee me --column tags --column field:見積もり
asagao views list --project 新居                   # 一覧（--json も可）
asagao task list --project 新居 --view 担当者別      # そのビューの条件で一覧
asagao views rename 担当者別 担当別 --project 新居   # 名前だけを変える
asagao views rm 急ぎ --project 新居
```

```toml
[[view]]
project = "1209876543210"
name = "担当者別"
group_by = "assignee,field:1203"

[[view]]
project = "1209876543210"
name = "急ぎ"
mode = "calendar"
tags = ["1201", "1202"]
tag_match = "all"
fields = ["1203=高"]
assignees = ["me"]

[[view]]
project = "1209876543210"
name = "手元のメモ"
mode = "board"
where = "local"

[[view]]
project = "1209876543210"
name = "今日"
status = "due_week"
assignees = ["me"]
columns = ["tags", "field:1209876543211"]   # 担当者と期日は出さない
```

- キーは `project`（Asana のプロジェクトの gid か、ローカルのプロジェクトの `desk:` と 16 桁の 16 進数）・`name`・`mode`（`list`・`board`・`timeline`・`calendar`）・`status`（`open`・`due_week`・`overdue`・`completed`・`all`）・`tags`・`tag_match`（`any`・`all`）・`fields`（`"<項目の gid>=<値>"` か `"<項目の gid>"`）・`assignees`（`"me"` か人の gid）・`group_by`（`assignee`・`field:<gid>` を `,` で 2 つまで。空はセクション）・`where`（`all`・`local`・`asana`）・`columns`（下）。既定の値（`list`・`open`・`any`・`all`・空）は書きません。
- 保存するときは、タグ・項目・人の名前をキャッシュで確かめて gid で書きます（名前が変わっても外れません）。手で書くときは名前も使えます。
- 名前は 40 文字まで、1 つのプロジェクトに 20 個まで（ファイル全体で 500 個、1 つのビューは 16KB、ファイルは 1MiB まで）。同じプロジェクトに同じ名前は置けず、上書きは `--force`（MCP は `overwrite: true`）です。
- 名前は、CLI の `views rename`・MCP の `rename_view` で変えられます。中身とタブの番号はそのままです。同じプロジェクトにその名前のビューがあれば断ります。
- 名前と列には、制御文字や見えない文字（ゼロ幅スペースなどの書式文字）を使えません。絵文字をつなぐゼロ幅接合子（家族の絵文字など）は使えますが、タグ文字を使う旗（イングランドの旗など）は使えません。前の版で保存した、見えない文字を含む名前のビューも、そのまま読めて消せます。
- 保存した検索（`searches.toml`）とは別のファイルで、役目も違います。保存した検索はプロジェクトをまたぐ絞り込み、ビューは 1 つのプロジェクトの見せ方です。
- 読めない内容や知らないキーがあるとエラーになり、ファイルは書き換えません。保存のたびにファイルを書き直すので、手で書いたコメントは消えます。
- CLI（`views save --force`・`views rm`）と MCP（`save_view` の `overwrite: true`・`delete_view`）で上書き・削除しようとするビューは、先に `~/.local/share/asagao/backups/views-kept.jsonl` に 1 行ずつ残します（[置き場所](setup.md)）。名前の変更では残しません（変わるのは名前だけのため）。CLI も MCP も、保存・名前の変更・削除のたびに、書き込みの記録（`[audit] file`）に `place` が `local`、`target` の `kind` が `view` の行を書きます。
- `where` は、どのタスクを出すかです。`all`（無いときも同じ）は Asana のタスクとプロジェクトに置いたローカルのタスクの両方、`local` はローカルのタスクだけ、`asana` は Asana のタスクだけ。`github` は使えません（GitHub の Project にはビューを作れません）。`where` の無い前からのファイルは、そのまま `all` として読みます。
- `where` を書いたビューのあるファイルは、`where` を知らない前の版の asagao では「知らないキー」として読み込みのエラーになります（ファイルは書き換えません）。前の版の MCP サーバーが動いたままなら、起動し直してください。
- `columns` は、TUI のカードとリストの行に出す項目を、出す順に並べたものです。`assignee`（担当者）・`due`（期日）・`tags`（タグ）・`field:<項目の gid>`（カスタムフィールド。手で書くときは `field:<名前>` も使え、CLI・MCP から保存するときは gid にします）。何も出さないときは `["none"]`（`none` はほかと一緒に書けません）。`columns` の無いビューは列を決めず、プロジェクトの設定に従います。33 個（フィールドは 30 個）まで、1 つは 120 バイトまでで、同じ項目は 2 回書けません。
- `columns` を書いたビューのあるファイルは、`columns` を知らない前の版の asagao では「知らないキー」として読み込みのエラーになります（ファイルは書き換えません）。
- `task list --view`（MCP は `list_tasks` の `view`）は、ビューの `group_by` が空なら平らな一覧です（TUI のセクションの見出しは出ません）。表示形式の `mode` と `columns` は TUI だけで使います。

### ローカルのプロジェクトのビュー

[ローカルのプロジェクト](local.md)にも、名前付きビューを作れます。`project` はローカルのプロジェクトの gid（`desk:` と 16 桁の 16 進数）で、名前を変えてもビューは付いたままです。

```sh
asagao views save 今週 --project 調査メモ --mode calendar --status due_week --column due
asagao views save 未完了のボード --project desk:8f3a1c0e5b7d2a94 --mode board
asagao task list --project 調査メモ --view 今週
```

```toml
[[view]]
project = "desk:8f3a1c0e5b7d2a94"
name = "今週"
mode = "calendar"
status = "due_week"
columns = ["due"]
```

- 使えるのは `mode`（4 つとも）・`status`（5 つとも）・`columns` の `due` か `none` だけです。ローカルのタスクには担当者・タグ・カスタムフィールドが無いので、`tags`・`tag_match`・`assignees`・`fields`・`group_by` は書けません（CLI・MCP はエラーにして何も書きません）。
- `where` は `local`（ローカルのタスクだけ）か `asana`（[参照で並べた](local.md#asana-のタスクを並べる参照) Asana のタスクだけ）です。書かなければ両方です。CLI の `--where all`・MCP の `where: "all"` は受けて、書かずに保存します。`github` はエラーです。TUI では `f` の置き場所で選び、Asana のプロジェクトの置き場所とは別に覚えます。
- 手で書いたファイルに、ローカルのプロジェクトのビューで書けないキーがあると、既定の値（`tag_match = "any"`・`assignees = ["any"]`）でも、ファイル全体が読み込みのエラーになります（ファイルは書き換えません）。エラーにどのキーかが出るので、手で直してください。
- 名前が Asana のプロジェクトとローカルのプロジェクトの両方に当たるときは、Asana のほうになります。ローカルのほうは `desk:…` の gid で指定してください。
- 1 つのローカルのプロジェクトにも 20 個まで、ファイル全体の 500 個に数えます。
- ローカルのプロジェクトを消しても、Asana に上げても、ビューは残します（[消す・戻す](local.md#消す戻す)・[上げる](local.md#上げるasana-に送る)）。`views list` では「(ありません)」「(上げました)」と出し（`--json` は `missing: true`、上げたものは `sent: true` も）、`views rm --project desk:… <名前>` で消せます。無いプロジェクトや上げたプロジェクトには、新しく保存できません。
- ローカルのプロジェクトのビューのあるファイルは、前の版の asagao では `project` の誤りとして読み込みのエラーになります（ファイルは書き換えません）。

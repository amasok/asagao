# 機能

TUI・CLI・MCP のどこからでも使える機能です。カスタムタイプ・タイムトラッキング・テンプレートは Asana の有料プランの機能で、プランにないときは Asana が 402 を返したのを覚えて自動で隠し、あとで試し直します。

| 機能 | プラン | TUI | CLI | MCP |
|---|---|---|---|---|
| [カスタムタイプ](#カスタムタイプ) | 有料（Starter から） | 詳細の「種類」「ステータス」の行 | `task type` / `task status` | `update_task`（`custom_type`・`custom_type_status`） |
| [タイムトラッキング](#タイムトラッキング) | 有料（Advanced から） | `space h` | `time` | `*_time_entry` |
| [テンプレート](#テンプレート) | プランによる | `space G` / `space B` / `space S` | `template` / `project duplicate` | `*_template*` / `duplicate_project` |
| [保存した検索](#保存した検索) | どれでも | `space /` | `searches` | `list_saved_searches` / `run_saved_search` |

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

Asana の有料プラン（Advanced から）では、タスクに作業時間を日ごとに記録できます。TUI はスペースメニューの `h`、CLI は `time`、MCP は `*_time_entry` のツールで使います。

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
- `--tag`・`--field`・`--assignee` を繰り返して保存すると（[CLI](cli.md) の絞り込みと同じ読み方）、値が 1 つなら今までの単数のキー（`tag = "急ぎ"`）、2 つ以上なら並びのキー（`tags = ["急ぎ", "確認待ち"]`）に書きます。`tag_match = "all"` は、タグが 2 つ以上で `--tag-match all` のときだけ書きます。単数と並びの両方があれば、単数を先頭にしてまとめます。
- 並びのキー（`tags`・`fields`・`assignees`・`tag_match`）を使った検索があると、それより前の asagao では保存した検索の一覧がエラーになります（黙って広く出すことはありません）。値が 1 つの検索は今までと同じファイルなので、前の asagao でも読めます。

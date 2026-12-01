# MCP サーバー（AI から使う）

Claude Code などの MCP クライアントから、ローカルストアの検索や、タスクの作成・完了・コメントができます。

```sh
claude mcp add asana -- asagao mcp               # 読み書き
claude mcp add asana -- asagao mcp --read-only   # 読み取りだけ
```

Docker Sandboxes の中の Claude Code から使うときは、[下の手順](#docker-sandboxessbxの中の-claude-code-から使う)で登録します。

```mermaid
flowchart LR
    AI["Claude Code など"] -- "stdio" --> MCP["asagao mcp"]
    MCP -- "読む" --> DB[("ローカルストア")]
    MCP -- "書く" --> OB["未送信の変更<br>（TUI・CLI と同じ）"]
    OB -- "オンラインならすぐ送る" --> Asana[("Asana")]
```

- 読み取りはローカルストアから行うので、高速でオフラインでも動きます。
- 書き込みは TUI・CLI と同じ「未送信の変更」を通ります。オンラインならすぐに送り、結果の `sent` で送れたかどうかが分かります。
- 期日は `YYYY-MM-DD` のほか、`today` / `tomorrow` / `+7d` などで指定できます。
- 説明とコメントはマークダウンで読み書きし、Asana のリッチテキストに変換します。画像は `![画像](asana:<ID>)` で表し、`get_attachment` で中身を見られます。
- TUI でできる操作は、MCP でもすべてできます（表示の切り替えなど画面の操作を除く）。

## ツール

### 読む

`--read-only` でも使えます。

| ツール | 内容 |
|--------|------|
| `list_tasks` | タスク一覧（デフォルトは自分の未完了。プロジェクト・セクション・担当者・期日・期限切れ・タグで絞り込み。`modified_within_days` で最近の更新）。プロジェクトを指定して `group_by`（`section`・`assignee`・単一選択のカスタムフィールドの名前か gid）を渡すと、TUI のグループ分けと同じ順で `groups`（`name`・`color`・`value`・`count`・`tasks`）に分けて返す（このとき `tasks` は null）。指定したプロジェクトのタスクをまだ取っていなければ、その場で取る（取れなければ `note` に書く） |
| `search_tasks` | タスク名・説明・コメントを全文検索（`remote: true` で Asana も探し、見つかったタスクをキャッシュに入れる） |
| `get_task` | タスク詳細。説明とコメントをマークダウンで返す（サブタスク・タグ・添付・カスタムタイプとその選択肢込み。オンラインなら最新を取得） |
| `get_attachment` | 添付ファイル。画像は画像として返すので、AI が中身を見られる |
| `list_projects` | プロジェクトとセクション（お気に入り → チームの順。`team` で絞る。タスクをまだ取っていないものは `unfetched: true`） |
| `get_project` | プロジェクトの説明（マークダウン）・オーナー・期間・色・進み具合・ブリーフ・セクション・メンバー・ステータス更新・カスタムフィールド（`include_available_fields` で追加できるワークスペースのフィールドも） |
| `get_project_brief` | プロジェクトブリーフをマークダウンで取る |
| `list_tags` | タグとタスク数 |
| `list_users` | ワークスペースのメンバー（担当者の指定に使う） |
| `list_saved_searches` / `run_saved_search` | 保存した検索の一覧 / 名前を指定して実行（読み取りだけ。保存・削除は CLI から） |
| `list_goals` / `get_goal` | ゴールの一覧（`period` で期間に絞る。期間の一覧も返す） / ゴールの説明（マークダウン）・進み具合・支えているもの。プランにないワークスペースでは出ない |
| `list_portfolios` / `get_portfolio` | 自分のポートフォリオの一覧 / 中身（プロジェクトとポートフォリオ、最新のステータス）。プランにないワークスペースでは出ない |
| `list_task_templates` / `list_project_templates` | タスクテンプレート / プロジェクトテンプレート（求められる日付・役割つき）の一覧。Asana から取る（オンラインのみ） |
| `list_inbox` | 受信トレイ（Asana の通知）。取得できないときは理由と最近の更新を返す |
| `list_time_entries` | タスクに記録した作業時間と合計（[タイムトラッキング](features.md#タイムトラッキング)。プランで使えなければ出さない） |
| `get_context` | 起動したフォルダの `.asana.json`（作業中のプロジェクト・セクション・タスク）。gid と名前を引いて返す |
| `sync_status` | 最終同期の時刻と、未送信の変更・競合 |
| `sync` | 未送信の変更を送り、Asana の変更を取り込む（`--read-only` では取り込むだけで、未送信の変更は送らない） |

### 書く

どれも `--read-only` では無効です。

| ツール | 内容 |
|--------|------|
| `create_task` | タスクを作成（`start_on` で開始日も。`due_on` が要る） |
| `update_task` | 完了 / 未完了・名前・説明（マークダウン）・期日・開始日（`start_on`。期日が要り、期日より後にはできない）・担当者・タグ・フォロワー・いいね・所属プロジェクト・カスタムフィールド・種類（[カスタムタイプ](features.md#カスタムタイプ)とそのステータスも）を変更（`add_missing_options` で、選択式に無い選択肢を足して設定する） |
| `duplicate_task` / `upload_attachment` | 複製 / ファイルを添付（添付できるフォルダは[下記](#添付できるフォルダ)） |
| `move_task` | 別のセクションへ移動・セクションの中で並べ替え（`insert_before` / `insert_after`） |
| `set_parent` | 親タスクを付け替える / 親から外す |
| `delete_task` | タスクをサブタスクごと削除（`dry_run` で消えるものを確かめられる） |
| `add_comment` | コメント（マークダウン） |
| `rename_section` | セクションの名前を変更 |
| `create_section` / `move_section` / `delete_section` | セクションを作成 / 並べ替え / 削除 |
| `create_project` / `update_project` | プロジェクトを作る（`team`） / 説明・オーナー・日付・色を変える（オフラインでも積む）、アーカイブ・メンバー（オンラインのみ） |
| `update_project_brief` | プロジェクトブリーフのタイトル・本文を書き換える、作る、`delete` で削除（オフラインでも積む） |
| `update_project_custom_fields` | ワークスペースのカスタムフィールドをプロジェクトに追加 / 外す（オフラインでも積む） |
| `create_status_update` | ステータス更新を投稿 |
| `create_task_from_template` / `create_project_from_template` / `duplicate_project` | テンプレートからタスク / プロジェクトを作る、プロジェクトを複製（オンラインのみ） |
| `mark_notifications` | 通知を既読 / 未読にする |
| `add_time_entry` / `update_time_entry` / `delete_time_entry` | 作業時間を記録する / 直す / 削除する |
| `resolve_outbox` | 送れなかった変更を解決（こちらを採用 / Asana を採用 / 再送 / 取り消し） |

## プロンプト

定型のプロンプトもあります（Claude Code では `/mcp__asana__standup` のように呼べます）。どれも引数 `project` を省くと `.asana.json` のプロジェクト、それもなければ自分のタスク全体が対象です。

| プロンプト | 内容 |
|------------|------|
| `standup` | 昨日やったこと・今日やること・困っていること |
| `triage_overdue` | 期限切れのタスクを 1 件ずつ見て、新しい期日・完了・任せる先を提案（変更は了承を得てから） |
| `weekly_review` | 1 週間で終わったこと・遅れていること・来週やること。プロジェクトならステータス更新の下書きも |

## 添付できるフォルダ

`upload_attachment` で Asana に送れるのは、次のフォルダの中のファイルだけです（シンボリックリンクはたどった先で判定します）。AI が読んだ文章に仕込まれた指示で、鍵やトークンのファイルを送らされないようにするためです。CLI の `task attach` には制限はありません。

| 送れる | 送れない |
|---|---|
| MCP サーバーを起動したフォルダ（`/`、ホームフォルダ、ホームの隠しフォルダの中のときは除く） | 隠しファイル・隠しフォルダ（名前が `.` で始まる）の中 |
| `~/Downloads`、`~/Desktop` | asagao 自身の設定・データ・キャッシュのフォルダ |
| `config.toml` の `[mcp] upload_dirs` に書いたフォルダ | ハードリンクが複数あるファイル |

左の列のフォルダの中でも、右の列に当たるものは送れません。

```toml
[mcp]
upload_dirs = ["~/Documents/見積", "/Volumes/share/資料"]
```

## Docker Sandboxes（sbx）の中の Claude Code から使う

[Docker Sandboxes](https://docs.docker.com/ai/sandboxes/)（`sbx`）で作った sandbox の中の Claude Code からも使えます。asagao は sandbox の中には入れず、**ホストで動かして、sandbox の MCP gateway 越しに見せます**。`sbx mcp add --command` で登録した stdio のサーバーは、sandbox の中ではなくホストで動きます（`sbx help mcp add`）。

```mermaid
flowchart LR
    subgraph host["ホスト（macOS など）"]
        A["asagao mcp"]
        DB[("~/.local/share/asagao<br>store.db（1 つだけ）")]
        T["トークンの保存先<br>（キーチェーンなど）"]
        A --- DB
        A --- T
    end
    subgraph sbx["sandbox（Linux の VM）"]
        C["Claude Code"]
        W["ワークスペース<br>（ホストと同じ絶対パス）"]
    end
    C -- "MCP gateway" --> A
    A -- "HTTPS" --> Asana[("Asana")]
```

```sh
# 1. ホストで登録する（コマンドは絶対パスで。--dir は asagao を動かすフォルダ）
sbx mcp add asana --command "$(command -v asagao)" --args mcp --dir ~/src/myrepo

# 2. sandbox を作るときに入れる
sbx run claude --static-mcp asana ~/src/myrepo

#    動いている sandbox には、あとから入れられる（エージェントの再起動は要らない）
sbx mcp load asana --sandbox <sandbox の名前>
```

この形だと:

| よいところ | 説明 |
|---|---|
| **トークンは sandbox に入りません** | ホストの asagao が、いつもの保存先（キーチェーンなど）のトークンで Asana と話します。PAT を環境変数で中に渡したり、sandbox の外向きの通信で `app.asana.com` を許したりする必要はありません |
| **Linux 用のバイナリは要りません** | ホストに入れた asagao をそのまま使います |
| **キャッシュ（store.db）はホストの 1 つだけです** | TUI・CLI と同じキャッシュと未送信の変更を使い、sandbox を消しても残ります |

登録するときの注意:

- ホストで動く MCP サーバーは、あなたの権限で動きます（`sbx help mcp add` の "Local servers run on the host with your full permissions"）。sandbox の中のエージェントに Asana を書き換えさせたくないときは、読み取りだけで登録します: `--args mcp,--read-only`（`--args` はカンマで区切ります）。
- `--dir` に作業するリポジトリを指定すると、その `.asana.json`（[AI エージェントから使う](agents.md#asanajson)）を `get_context` などで使い、`upload_attachment` でそのフォルダの中のファイルを送れます（上の[添付できるフォルダ](#添付できるフォルダ)の決まり）。sandbox はワークスペースをホストと同じ絶対パスでマウントするので、中のエージェントが見ているパスのまま渡せます。リポジトリごとに名前を変えて登録してもかまいません（`asana-myrepo` など）。
- `--static-mcp` は sandbox を作るときにだけ決まります。作ったあとに足すときは `sbx mcp load` を使います。

### sandbox の中で asagao を動かさない理由

sandbox の中は Linux の VM なので、中で動かすには Linux 用のバイナリ、中への Asana のトークン、外向きの通信の許可が要り、キャッシュも sandbox ごとに別になります。

> [!WARNING]
> ホストの `~/.local/share/asagao` をマウントしてキャッシュを共有するのは避けてください。
>
> - ホストと中の asagao の版が違うと、新しい方がキャッシュのスキーマを進め、古い方では開けなくなります。
> - ホストと VM から同じ SQLite のファイルに書くと、ファイルのロックが VM の境目を越えて効く保証がなく、キャッシュや未送信の変更が壊れるおそれがあります。

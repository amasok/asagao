# AI エージェントから使う

Claude Code などの AI エージェントに、リポジトリの作業と Asana のタスクを結び付けて使わせるための仕組みです。

## `.asana.json`

リポジトリのルート（またはその下のフォルダ）に `.asana.json` を置くと、そのフォルダで作業中のプロジェクト・セクション・タスクを決められます。

```json
{"project": "新居", "section": "家具", "task": "1203455468597469"}
```

| キー | 書くもの |
|---|---|
| `project` | gid か名前（`--project` と同じ） |
| `section` | gid か名前（`--section` と同じ）。`project` と一緒に書く |
| `task` | タスクの gid（数字） |

どれも省略できます。`asagao context` で、書かれた内容をキャッシュで引いて表示します（`--json` も可）。MCP では `get_context` です。

### どの `.asana.json` を使うか

```mermaid
flowchart TD
    Start["カレントディレクトリ"] --> G{"git のリポジトリの中?"}
    G -- "はい" --> Up["カレントディレクトリから<br>リポジトリのルート（.git のあるフォルダ）まで<br>上に向かって探し、最初に見つかったもの"]
    G -- "いいえ" --> Here["カレントディレクトリだけを見る"]
```

- ホームフォルダより上は探しません。
- ほかのユーザーのファイル（共有の `/tmp` に置かれたものなど）はエラーにします。
- 知らないキーや読めない内容があるとエラーにして、何もしません（書き間違いのせいで、別のプロジェクトで作業してしまわないように）。

### `.asana.json` を使うコマンド

| コマンド | `.asana.json` があると | 使わないとき |
|---|---|---|
| `task create` | `--project`（と `--parent`）がないとき、`.asana.json` のプロジェクト（と、`--section` がなければセクション）に作る | `--project ""` |
| `task list` | `--project` がないとき、`.asana.json` のプロジェクトの未完了タスク（全員の）を表示する | 全体を見るには `--project ""` |
| `task show` | gid を省くと、`.asana.json` のタスクを表示する | gid を指定する |

- `.asana.json` を使ったときは、エラー出力にそのファイルを書きます（`--json` の出力は変わりません）。
- `--no-context` を付けると `.asana.json` を使いません（`asagao mcp --no-context` も同じ）。

## `--dry-run`

書き込み系のコマンド（`task create` / `complete` / `move` / `assign` / `tag` / `field` / …、`comment add`、`section rename`、`project status post` / `create` / `archive` / `members`、`inbox read`、`outbox resolve` / `retry` / `discard`、`git scan`）は、`--dry-run` を付けると何も変えずに、行われる変更だけを表示します。

```sh
$ asagao task complete 1203455468597469 --dry-run
--dry-run: 次の変更をするところでした（何も変えていません）:
  - ソファを買う: 完了にする
```

- ローカルストアの使い捨ての写し（自分だけが読める一時フォルダ）の上で同じ処理をするので、本番と同じ検査（日付の形式、セクションの有無など）が行われます。写しは終わったら消し、Ctrl-C で止めたときも消します（強制終了で残ったものは、次の `--dry-run` が消します）。
- Asana には何も送らず、ローカルストアや未送信の変更（outbox）、添付ファイルのキャッシュにも何も書きません。
- `--json` では `{"dry_run": true, "planned": [{"kind": "update_task", "task_gid": "…", "description": "…", "payload": {…}}]}` を返します。取り消される未送信の変更は `cancelled` に入ります。

## CLAUDE.md に貼るブロック

`asagao agent-guide` で、エージェント向けの使い方を表示します。リポジトリの `CLAUDE.md`（や `AGENTS.md`）に貼ってください。

```sh
asagao agent-guide >> CLAUDE.md
```

貼られる内容:

````markdown
## Asana（asagao）

このリポジトリの作業は Asana で管理している。Asana の操作には `asagao` を使う。

- 作業中のプロジェクト・タスクは `.asana.json` にある。最初に `asagao context --json` で確かめる。
- 読む: `asagao task list --json`（.asana.json のプロジェクトの未完了タスク）、`asagao task show [<gid>] --json`（gid を省くと .asana.json のタスク）、`asagao search <語> --json`（`--remote` で Asana も探す）。
- 書く前に、同じコマンドに `--dry-run` を付けて、何が変わるかを確かめる。`--dry-run` は Asana にも outbox にも何も書かない。
- 書く: `asagao comment add <gid> <本文>`（進捗の報告）、`asagao task complete <gid>`、`asagao task create <名前> [--due <日付>]`（.asana.json のプロジェクトに作る）、`asagao task move <gid> --section <セクション>`。
- 書き込みはオフラインでも受け付け、次の同期で送る。`--json` の `sent` が false なら未送信。勝手に再送したり `asagao outbox` を操作したりしない。
- プロジェクトのアーカイブ、ほかの人への割り当て、ほかの人が担当するタスクの完了は、ユーザーに頼まれたときだけ行う。
- MCP サーバー（`asagao mcp`）が使えるなら、`get_context` で .asana.json を読み、定型の手順はプロンプト（standup・triage_overdue・weekly_review）を使う。
````

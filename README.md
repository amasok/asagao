# asagao

ターミナルで Asana のタスクを確認・操作するための TUI / CLI / MCP サーバー。

![asagao の TUI。左からプロジェクト・タスク一覧・詳細の 3 ペイン](docs/images/tui.png)

<sub>画面の中のプロジェクト・タスク・人名は、説明のための架空のものです（[scripts/demodata](scripts/demodata/screenshot.sh) で作っています）。</sub>

- 要件定義: [docs/requirements.md](docs/requirements.md)
- 現在の状態: 最初のリリース v0.2.0 の準備中（ボード表示・セクション移動/名前変更/折りたたみ・タグ絞り込み・詳細の全画面表示・画像表示）

## 主な特徴

- **ローカルにキャッシュして速い。** Asana のデータを SQLite に同期しておき、一覧や検索はキャッシュから出します。オフラインでも見られます。
- **オフラインでも書ける。** 完了・作成・コメントなどの変更は「未送信の変更」に積み、つながったときに送ります。Asana 側と食い違ったら競合として知らせます。
- **3 つの入り口。** キーボードで操作する TUI（リスト・ボード・タイムライン・カレンダー）、スクリプトや `--json` に向いた CLI、Claude Code などの AI から使う MCP サーバー。
- **AI エージェントと組む。** `.asana.json` でリポジトリとプロジェクトを結び付け、`--dry-run` で変更を確かめてから書けます。
- **エディタで編集。** タスクの説明はマークダウンで `$EDITOR` を使って書き、Asana のリッチテキストに変換します。画像は、対応する端末なら端末の中に表示します。

<img src="docs/images/tui-timeline.png" width="49%" alt="タイムライン表示。タスクの期間を棒で描き、今日に縦の線"> <img src="docs/images/tui-outbox.png" width="49%" alt="未送信の変更の一覧。送信待ち・競合・送れなかった変更が並ぶ">

ボード・カレンダー・詳細・space メニューなど、ほかの画面は [docs/tui.md](docs/tui.md#画面ごとの動き) にあります。

## インストール

macOS / Linux（amd64・arm64）向けです。

### Homebrew

```sh
brew install amasok/tap/asagao
```

`amasok/homebrew-tap` の cask で入れます。バイナリは署名していないので、macOS で初めて動かすときに止められないよう、入れるときに quarantine（ダウンロードした印）を外します。

### go install

```sh
go install github.com/amasok/asagao/cmd/asagao@latest   # または @v0.2.0 のようにバージョンを指定
```

Go 1.27.4 以上が要ります。

入ったバージョンは `asagao --version` で確かめられます。

## はじめる

いちばん手軽なのは Personal Access Token (PAT) でのログインです。設定ファイルは要りません。

1. https://app.asana.com/0/my-apps の「Personal access tokens」でトークンを作り、コピーする
2. ログインして同期し、TUI を起動する

```sh
asagao auth login --pat   # トークンを貼り付ける（入力は表示されません）
asagao sync
asagao                    # TUI を起動（迷ったら space か ? を押す）
```

トークンは既定でキーチェーンに保存します。OAuth でのログインや、1Password・ファイルへの保存、設定ファイルは [docs/setup.md](docs/setup.md) を見てください。

Claude Code から使うには、MCP サーバーとして登録します（Docker Sandboxes の中から使うときは [docs/mcp.md](docs/mcp.md#docker-sandboxessbxの中の-claude-code-から使う)）。

```sh
claude mcp add asana -- asagao mcp   # 読み取りだけなら asagao mcp --read-only
```

## ドキュメント

| ページ | 内容 |
|--------|------|
| [セットアップ](docs/setup.md) | PAT と OAuth のログイン、設定ファイル、環境変数、データの置き場所、旧名からの移行 |
| [TUI](docs/tui.md) | キー操作（space メニュー）、画面ごとの動き、クイック追加、詳細画面、エディタでの編集、画像の表示、見た目とキーの設定 |
| [コマンド (CLI)](docs/cli.md) | コマンドの一覧と絞り込み、git 連携、API を直接呼ぶ |
| [MCP サーバー](docs/mcp.md) | ツールとプロンプトの一覧、添付できるフォルダ、Docker Sandboxes（sbx）からの使い方 |
| [AI エージェントから使う](docs/agents.md) | `.asana.json`、`--dry-run`、CLAUDE.md に貼るブロック |
| [同期とオフライン](docs/sync.md) | 何をいつ同期するか、オフラインの変更と競合、キャッシュにないタスクを探す |
| [機能](docs/features.md) | カスタムタイプ、タイムトラッキング、テンプレート、保存した検索 |
| [設計](docs/design/README.md) | 開発者向けの設計の文書 |

## 旧名 asana-tui から

asana-tui から asagao に名前を変えました。手で移すものはありません。設定・データ・ログインは、起動したときに `asagao` の名前で使えるようにします（古い方は残します）。MCP サーバーは、都合のよいときに `claude mcp add asana -- asagao mcp` で登録し直してください。詳しくは [docs/setup.md](docs/setup.md#旧名-asana-tui-から) にあります。

## 開発

```sh
go test ./...
go run ./cmd/asagao --help
```

README と docs の画像は `scripts/demodata/screenshot.sh` で撮り直せます（架空のデータを一時フォルダに作って撮るので、ふだんのデータやトークンは使いません）。

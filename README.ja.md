# asagao

[![CI](https://github.com/amasok/asagao/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/amasok/asagao/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/amasok/asagao)](https://github.com/amasok/asagao/releases)
[![License](https://img.shields.io/github/license/amasok/asagao)](LICENSE)
[![Go](https://img.shields.io/github/go-mod/go-version/amasok/asagao)](go.mod)

> ターミナルで Asana を: 速いオフラインのキャッシュに、TUI・CLI・AI エージェント向けの MCP サーバー。

[English](README.md)

**使い方サイト**: <https://amasok.github.io/asagao/>（日本語。サイト内検索・やりたいことから探す・キーの早見表）

![asagao の TUI。マイタスクを動き、タスクを開き、プロジェクトをボードで見て、担当・期日・タグ付きでタスクを足し、space メニューを出す](docs/images/demo.gif)

<sub>画面の中のプロジェクト・タスク・人名は、説明のための架空のものです（[scripts/demodata](scripts/demodata/try.sh) で作っています）。</sub>

## 主な特徴

- **ローカルにキャッシュして速い。** Asana のデータを SQLite に同期しておき、一覧や検索はキャッシュから出します。オフラインでも見られます。
- **オフラインでも書ける。** 完了・作成・コメントなどの変更は「未送信の変更」に積み、つながったときに送ります。Asana 側と食い違ったら競合として知らせます。急ぐものだけを先に送ることもできます。
- **3 つの入り口。** キーボードで操作する TUI（リスト・ボード・タイムライン・カレンダー）、スクリプトや `--json` に向いた CLI、Claude Code などの AI から使う MCP サーバー（下の表）。
- **AI エージェントと組む。** `.asana.json` でリポジトリとプロジェクトを結び付け、`--dry-run` で変更を確かめてから書けます。
- **ローカルだけのタスク。** エージェントの作業メモや人に見せる前の下書きを、Asana に送らないローカルのプロジェクト（`⌂`）に置けます。Asana を散らかさず、ほかの人に通知も飛びません。必要になったら Asana に上げられます。決めておいた言葉が入っていれば上げる前に知らせ、AI の書き換えは前の値に戻せます（[しくみの図](docs/local.md#仕組み)）。
- **カスタムフィールドに追記し、前と後を確かめてから書く**（#165）。PR の URL などを、ほかの人が足したものを消さずにテキストのフィールドに足せます。
- **人の名前を伏せる**（#169）。CLI の `--redact`、MCP の `redact` で、共有する JSON から人の名前と gid を外します。
- **GitHub の PR と Project をタスクの隣に。** Asana の PR 欄と結び付いた PR が食い違うと知らせます（#167）。Project の Issue と PR には、コメントも書けます。
- **タスクについてエージェントに聞く**（#173）。TUI（`@`）・CLI（`asagao task ask`）・MCP（プロンプト `ask_task`）から。
- **タスクの説明を自分のコマンドで開く**（#445）。設定 `[explain]` に置いたコマンドに gid だけを渡す。TUI（`o p`）・CLI（`asagao explain`）から（[設定](docs/setup.md#タスクの説明を自分のコマンドで開く任意)）。
- **Chrome で Asana の横に**（#367）。サイドパネルに、開いているタスクのローカルのサブタスク・会話・PR と、返事や承認を待っているものを出します（[Chrome の拡張](docs/chrome.md)）。
- **エディタで編集。** タスクの説明はマークダウンで `$EDITOR` を使って書き、Asana のリッチテキストに変換します。画像は、対応する端末なら端末の中に表示します。
- **日本語と英語。** TUI・CLI・MCP の表示は、ロケール（`LANG` が `ja` で始まれば日本語、ほかは英語）か、設定の `[ui] language`・環境変数 `ASAGAO_LANG` で決まります（[表示の言語](docs/setup.md#表示の言語)）。CLI のヘルプと MCP の道具の説明は英語です。

ボード・タイムライン・カレンダー・詳細・`space` の窓など、ほかの画面は [docs/tui.md](docs/tui.md#使う場面ごとの動き) にあります。

## インストール

macOS / Linux（amd64・arm64）向けです。

### Homebrew

```sh
brew install amasok/tap/asagao
```

`amasok/homebrew-tap` の cask で入れます。バイナリは署名していないので、macOS で初めて動かすときに止められないよう、入れるときに quarantine（ダウンロードした印）を外します。

### リリースのバイナリ

[Releases のページ](https://github.com/amasok/asagao/releases) から OS と CPU に合うもの（`asagao_<版>_<os>_<arch>.tar.gz`）を選ぶか、`gh` で最新を落とします。

```sh
gh release download --repo amasok/asagao --pattern '*_darwin_arm64.tar.gz' --pattern '*_checksums.txt'
grep darwin_arm64 asagao_*_checksums.txt | shasum -a 256 -c   # Linux は sha256sum -c
tar xzf asagao_*_darwin_arm64.tar.gz asagao
mv asagao ~/.local/bin/                                         # PATH の通ったフォルダへ
```

v0.25.0 より後の版は、配布物がこのリポジトリの CI で作られたものかも確かめられます（GitHub の attestation）。

```sh
gh attestation verify asagao_*_darwin_arm64.tar.gz --repo amasok/asagao
# Homebrew で入れるものを確かめるとき
brew update && brew fetch --cask amasok/tap/asagao
gh attestation verify "$(brew --cache --cask amasok/tap/asagao)" --repo amasok/asagao
```

macOS では、ブラウザで落としたバイナリは初めて動かすときに「開発元を確認できない」と止められます。quarantine（ダウンロードした印）を外してください。

```sh
xattr -d com.apple.quarantine ~/.local/bin/asagao
```

### go install

```sh
go install github.com/amasok/asagao/cmd/asagao@latest   # または @v0.4.0 のようにバージョンを指定
```

Go 1.27.4 以上が要ります。

入ったバージョンは `asagao --version` で確かめられます。

## はじめる（最初の同期まで）

1. https://app.asana.com/0/my-apps の「Personal access tokens」でトークンを作り、コピーする
2. ログインして同期し、TUI を起動する

```sh
asagao auth login --pat   # トークンを貼り付ける（入力は表示されません）
asagao sync
asagao                    # TUI を起動（迷ったら space か ? を押す。q で終わる）
```

トークンは既定でキーチェーンに保存します。キーチェーンが使えないとき（Secret Service のない Linux など）や、Claude Code への登録までの続きは [はじめる](docs/getting-started.md) にあります。

## 3 つの入り口

| | 向いていること | 始め方 | 文書 |
|---|---|---|---|
| TUI | キーボードでタスクを見る・変える | `asagao` | [docs/tui.md](docs/tui.md) |
| CLI | スクリプト、`--json` | `asagao --help` | [docs/cli.md](docs/cli.md) |
| MCP | Claude Code などの AI エージェント | `claude mcp add asana -- asagao mcp`（読み取りだけなら `--read-only`、書くが送らないなら `--pull-only`、決まった書き込みだけなら `--allow-write`） | [docs/mcp.md](docs/mcp.md) |

## 文書

目次は [docs/README.md](docs/README.md) にあります（はじめる、入り口ごと、同期とオフライン、ローカルだけのタスク、GitHub、困ったとき）。旧名 asana-tui からの移行は [セットアップ](docs/setup.md#旧名-asana-tui-から) にあります。

README と docs の画像・GIF は `scripts/demodata/screenshot.sh` で撮り直せます（架空のデータを一時フォルダに作って撮るので、ふだんのデータやトークンは使いません）。日本語の画面は `docs/images/`、英語の画面 (英語の架空のデータ) は `docs/images/en/` に置きます (`screenshot.sh ja` / `screenshot.sh en` で片方だけ)。Chrome の拡張の絵 (`chrome-panel.png`) だけは、このスクリプトでは撮れません (架空のデータで手で撮っています)。

## コントリビュート

[CONTRIBUTING.md](CONTRIBUTING.md)（英語）を見てください。Issue と PR は日本語で書いてかまいません。

## ライセンス

[MIT](LICENSE)

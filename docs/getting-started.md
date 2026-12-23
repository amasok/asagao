# はじめる

インストールから、最初の同期、TUI、Claude Code への登録までの 1 本道です。分かれ道（OAuth・1Password・設定ファイル）は [セットアップ](setup.md) にあります。

## 1. インストール

macOS / Linux（amd64・arm64）向けです。どれか 1 つで入れます。

```sh
brew install amasok/tap/asagao                          # Homebrew
go install github.com/amasok/asagao/cmd/asagao@latest   # Go 1.27.4 以上
```

リリースのバイナリは、[Releases のページ](https://github.com/amasok/asagao/releases) から OS と CPU に合うもの（`asagao_<版>_<os>_<arch>.tar.gz`）を選びます。`gh` と確かめ方の例は [README](../README.ja.md#リリースのバイナリ) にあります。

入ったら、版を確かめます。

```sh
asagao --version
```

macOS で「開発元を確認できない」と止められたときは、ダウンロードした印を外します（Homebrew で入れたときは cask が外すので要りません）。

```sh
xattr -d com.apple.quarantine "$(command -v asagao)"
```

## 2. Personal Access Token を作る

1. ブラウザで https://app.asana.com/0/my-apps を開く
2. 「Personal access tokens」で、名前（`asagao` など）を付けてトークンを作る
3. 出たトークンをコピーする（あとからは見られません）

トークンに期限はなく、Asana で取り消すまで使えます。1 時間ごとに更新する OAuth でのログインは [OAuth でログインする](setup.md#oauth-でログインする) にあります。

## 3. ログインする

```sh
asagao auth login --pat   # トークンを貼り付ける（入力は表示されません）
asagao auth status        # ログインしているアカウントと保存先が出る
```

CLI のヘルプと、ログインから最初の同期までの出力は英語です（`Logged in as … (Personal Access Token, saved in keychain)` など）。MCP サーバーの説明も英語です。

標準入力からも渡せます。トークンはシェルの履歴に残らないよう、コマンドの引数では受け付けません。

```sh
pbpaste | asagao auth login --pat
op read "op://Private/Asana/token" | asagao auth login --pat
```

- ログインのときに Asana に問い合わせてトークンを確かめてから、保存します。保存先の既定はキーチェーン（macOS のキーチェーン、Linux の Secret Service）です。
- 設定に `auth.client_id` がなければ、`--pat` を付けなくても PAT でのログインになります。OAuth と PAT はいつでも乗り換えられます（あとからログインした方に置き換わります）。

### キーチェーンが使えないとき

Secret Service のない Linux（サーバー・コンテナ・WSL など）では、キーチェーンに保存できません。設定ファイル `~/.config/asagao/config.toml`（`XDG_CONFIG_HOME` を設定していれば `$XDG_CONFIG_HOME/asagao/config.toml`）を作り、次の 1 行を書いてからログインし直します。

```toml
[auth]
token_store = "file"
```

トークンは同じフォルダの `token.json` に、自分だけが読める権限（0600）で保存します。1Password に保存するときは [設定ファイルを作る](setup.md#2-設定ファイルを作る) を見てください。保存したトークンを別の保存先に移すときは `asagao auth migrate --to file` です。

> [!NOTE]
> トークンを取り消した・失効した場合は、TUI / CLI / MCP にその旨と `asagao auth login --pat` が表示されます。新しいトークンでログインし直せば、未送信の変更はそのまま送られます（TUI と MCP サーバーは再起動不要）。

> [!WARNING]
> 前と違うアカウントでログインすると、保存したデータを守るため同期を止めて案内を出します。

## 4. 最初の同期

```sh
asagao sync
```

最初は全件を取ります。プロジェクトの一覧と、マイタスク（自分の担当）・受信トレイ・一部のプロジェクトのタスクを取り（ほかのプロジェクトのタスクは、開いたときに取ります）、進み具合を標準エラーに出します。かかる時間はタスクの数しだいで、数十秒から数分です。終わると次のような行が出ます。

```text
Synced (full): workspaces 1 / projects 8 (23 more listed only) / tasks fetched 412 / removed 0 / requests 57 (38.2s)
```

2 回目からは前回からの変更分だけを取ります（24 時間ごとに全件）。どのプロジェクトのタスクをいつ取るかは [同期とオフライン](sync.md) にあります。TUI は、起動したときと 5 分ごと、`r` を押したときに自分で同期します。MCP サーバーでは、エージェントが `sync` ツールを呼んで同期します。

## 5. TUI を開く

```sh
asagao
```

最初に押すキー:

| キー | 動作 |
|---|---|
| `!` | あなたが決めるもの・答えるもの（待っているもの） |
| `a` / `s` / `x` | タスクを足す / 項目（期日・担当など）を変える / 済みにする |
| `space` | ほかの操作。続けて `/` で、名前で探せる |
| `?` | ヘルプ（この画面で効くキー。`tab` ですべてのキー） |
| `q` | 終わる |

移動は `j` / `k`（`↑` / `↓`）、開くのは `enter` です。くわしくは [TUI](tui.md#キー操作) にあります。

## 6. Claude Code に登録する

```sh
claude mcp add asana -- asagao mcp               # 読み書きする
claude mcp add asana -- asagao mcp --read-only   # 読むだけ
```

使えるツールと、毎回聞かずに許可する設定は [MCP サーバー](mcp.md) にあります。リポジトリの `CLAUDE.md` に貼る使い方は `asagao agent-guide` で出ます（[AI エージェントから使う](agents.md#claudemd-に貼るブロック)）。

## 7. 次に読むもの

- キーボードで使う: [TUI](tui.md)
- スクリプトから使う: [コマンド (CLI)](cli.md)
- AI から使う: [MCP サーバー](mcp.md)、[AI エージェントから使う](agents.md)
- うまくいかない: [困ったとき](troubleshooting.md)

# セットアップ

ログイン・設定ファイル・環境変数・データの置き場所と、旧名 asana-tui からの移行についてです。

ログインの方法は 2 つあります。設定ファイルを作らずにすぐ使えるのは Personal Access Token (PAT) です。

| 方法 | 手間 | トークン |
|------|------|----------|
| Personal Access Token | トークンを作って貼るだけ | 期限なし（Asana で取り消すまで有効） |
| OAuth | OAuth アプリの登録と `auth.client_id` の設定が必要 | 1 時間ごとに自動更新 |

## Personal Access Token でログインする（かんたん）

1. https://app.asana.com/0/my-apps の「Personal access tokens」でトークンを作り、コピーする
2. ログインして同期する

```sh
asagao auth login --pat   # トークンを貼り付ける（入力は表示されません）
asagao sync
```

標準入力からも渡せます。トークンはシェルの履歴に残らないよう、コマンドの引数では受け付けません。

```sh
pbpaste | asagao auth login --pat
op read "op://Private/Asana/token" | asagao auth login --pat
```

- `auth.client_id` が設定されていなければ、`--pat` を付けなくても PAT でのログインになります。
- ログイン時に `/users/me` で確かめてから、OAuth と同じ保存先（`auth.token_store`。既定はキーチェーン）に保存します。保存先を変えるときだけ下の設定ファイルを作ってください。
- OAuth と PAT はいつでも乗り換えられます（あとからログインした方に置き換わります）。

> [!NOTE]
> トークンを取り消した・失効した場合は、TUI / CLI / MCP にその旨と `asagao auth login --pat` が表示されます。新しいトークンでログインし直せば、未送信の変更はそのまま送られます（TUI と MCP サーバーは再起動不要）。

> [!WARNING]
> 前と違うアカウントでログインすると、ローカルのデータを守るため同期を止めて案内を出します。

## OAuth でログインする

### 1. Asana に OAuth アプリを登録する

1. https://app.asana.com/0/my-apps で「Create new app」
2. **OAuth** の設定で Redirect URL を 2 つ追加する
   - `http://localhost:8976/callback`（通常のログイン用。ポートは `auth.redirect_port` に合わせる）
   - `urn:ietf:wg:oauth:2.0:oob`（`--manual` 用。SSH 先などブラウザがない環境向け）
3. **Permission scopes** で「Full permissions」を選ぶ
4. Client ID と Client secret を控える

### 2. 設定ファイルを作る

`~/.config/asagao/config.toml`:

```toml
[auth]
client_id = "1234567890"
token_store = "keychain"   # keychain / 1password / file
# redirect_port = 8976

# token_store = "1password" のとき
[auth.onepassword]
vault = "Private"
item = "asagao"
# account = "my.1password.com"   # 複数アカウントがある場合

[sync]
completed_days = 14     # 完了済みタスクを何日分保存するか（0 なら完了済みは取らない）
# lazy_projects = false # 参加しているプロジェクトのタスクを最初から全部取る（前のふるまい）
# all_projects = true   # 全部のプロジェクトのタスクを最初から取る（参加していないものも）
```

同期は、プロジェクトの一覧は全部取りますが、タスクを最初から取るのは一部のプロジェクトだけです。決まりは [プロジェクトのタスクは開いたときに取る](sync.md#プロジェクトのタスクは開いたときに取る) にあります。

PAT だけで使う場合は `[auth]` の `client_id` は不要です（保存先を変えるときだけ `token_store` を書きます）。

1Password に保存する場合は、[1Password CLI](https://developer.1password.com/docs/cli/get-started/) をインストールし、デスクトップアプリとの連携を有効にしてください。リフレッシュトークン（PAT でログインした場合は PAT）と Client secret が指定した保管庫のアイテムに保存されます。

### 3. ログインして同期する

```sh
asagao auth login     # ブラウザが開く。Client secret を聞かれたら入力
asagao sync           # ローカルストアに同期
asagao sync status
```

## 環境変数

| 変数 | 内容 |
|------|------|
| `ASANA_TOKEN` | Personal Access Token。設定されていれば保存したトークンより優先（CI・ヘッドレス用。ふだんは `auth login --pat` で保存する方が手軽） |
| `ASANA_CLIENT_ID` | `auth.client_id` を上書き |
| `ASANA_CLIENT_SECRET` | ログイン時に Client secret を聞かずにこれを使う（例: `op run` と組み合わせる） |
| `ASAGAO_ACTOR` | CLI で[手元だけのタスク](local.md)を書いたのがだれかを決める。`agent`（または `ai`）なら AI（`cli:agent`）、`cli`（または `human`・`user`）なら人（ただし Claude Code・Gemini CLI の中では AI のまま）。省くと、Claude Code（`CLAUDECODE`）や Gemini CLI（`GEMINI_CLI`）の中では AI、それ以外は人（[書き手](agents.md#書き手asagao_actor)） |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | 設定 / データの置き場所 |

## データの置き場所

| もの | 場所 |
|---|---|
| 設定 | `~/.config/asagao/config.toml` |
| 保存した検索 | `~/.config/asagao/searches.toml`（権限 600） |
| ローカルストア | `~/.local/share/asagao/store.db`（SQLite、権限 600）。Asana のキャッシュと、[手元だけのタスク](local.md)が入っている。消す前に `asagao local export` で手元を書き出す |
| 消した手元のデータ | `~/.local/share/asagao/backups/desk-deleted.jsonl`（権限 600、追記）。TUI の「⌂ 手元の動き」から戻すときに読む |
| 上書きした・保存できなかった手元の内容 | `~/.local/share/asagao/backups/desk-overwritten.jsonl`（権限 600、追記） |
| 初期化の前の未送信の変更 | `~/.local/share/asagao/backups/reset-<日時>-….json`（初期化のたびに 1 つ） |

## 旧名 asana-tui から

asana-tui から asagao に名前を変えました。手で移すものはありません。

| もの | 起動したときにすること |
|---|---|
| 設定・データ・キャッシュのフォルダ（`~/.config/asana-tui` など） | `asagao` に移し、元の場所には新しいフォルダへのリンクを残す。`asagao` のフォルダがすでにあれば、そちらを使い、古いフォルダはそのまま残す |
| キーチェーン（サービス `asana-tui`）と 1Password（設定で項目名を変えていなければ項目 `asana-tui`）に保存したログイン | `asagao` の名前で保存し直して使う。古い方は残す（`auth logout` では両方を消す） |
| MCP サーバーの登録 | そのまま。都合のよいときに `claude mcp add asana -- asagao mcp` で登録し直す |

古い `asana-tui` が MCP サーバーとして登録されたままでも、同じローカルストアと未送信の変更を使います。

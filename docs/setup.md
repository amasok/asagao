# セットアップ

ログイン・設定ファイル・環境変数・データの置き場所と、旧名 asana-tui からの移行についてです。

ログインの方法は 2 つあります。設定ファイルを作らずにすぐ使えるのは Personal Access Token (PAT) です。

| 方法 | 手間 | トークン |
|------|------|----------|
| Personal Access Token | トークンを作って貼るだけ | 期限なし（Asana で取り消すまで有効） |
| OAuth | OAuth アプリの登録と `auth.client_id` の設定が必要 | 1 時間ごとに自動更新 |

## Personal Access Token でログインする（かんたん）

`asagao auth login --pat` でトークンを貼り付けるだけです。トークンの作り方、標準入力から渡す方法、キーチェーンが使えないときの設定は [はじめる](getting-started.md#2-personal-access-token-を作る) にあります。

- PAT でもログイン時に Asana で確かめてから、OAuth と同じ保存先（`auth.token_store`。既定はキーチェーン）に保存します。保存先を変えるときだけ下の設定ファイルを作ってください。
- OAuth と PAT はいつでも乗り換えられます（あとからログインした方に置き換わります）。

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

## GitHub の PR も見る（任意）

Asana のタスクに結び付いた GitHub の PR のレビューの状態も見るなら、GitHub にもログインし、見るリポジトリを設定に書きます。詳しくは [GitHub の PR](github.md)。

```sh
asagao auth login --provider github   # Personal Access Token を貼り付ける
```

```toml
# ~/.config/asagao/config.toml
[github]
repos = ["amasok/asagao"]   # 見るリポジトリ（owner/name）
# token = "gh"              # gh にログインしていれば、そのトークンを借りる
```

## AI が Asana にコメントを送るのを止める（任意）

AI（MCP・`ASAGAO_ACTOR=agent` の CLI）は、手元の会話に書いた自分の発言を、決まった手順で Asana のコメントとして送れます（1 時間に 10 回まで。[会話の発言を Asana のコメントにする](local.md#会話の発言を-asana-のコメントにする)）。止めるなら次のように書きます。送るたびに読み直すので、書けばすぐ効きます。あなたが TUI や端末で確かめて送るのは止まりません。

```toml
# ~/.config/asagao/config.toml
[local]
agent_send = false   # 既定は true
```

## AI の書き込みに確認札を必須にする（任意）

AI がカスタムフィールドとコメントを Asana に書くとき、`--dry-run`（`dry_run`）で前と後を出してからでないと書けないようにします。CLI と MCP の両方に効き、書き込みのたびに読み直します。TUI には効きません。必須のあいだは `asagao api` の書き込み（`-X POST` / `PUT` / `DELETE`）も断ります。

```toml
# ~/.config/asagao/config.toml
[write]
require_confirm = true   # 既定は false。読めない設定は必須として扱う
```

MCP サーバーだけを必須にするなら、利用者の設定に `claude mcp add -s user asana -- asagao mcp --require-confirm` で登録します。対象と対象外、守れないことは [確認札を必須にする](agents.md#確認札を必須にするwrite-require_confirm) にあります。

## 環境変数

| 変数 | 内容 |
|------|------|
| `ASANA_TOKEN` | Personal Access Token。設定されていれば保存したトークンより優先（CI・ヘッドレス用。ふだんは `auth login --pat` で保存する方が手軽） |
| `ASANA_CLIENT_ID` | `auth.client_id` を上書き |
| `ASANA_CLIENT_SECRET` | ログイン時に Client secret を聞かずにこれを使う（例: `op run` と組み合わせる） |
| `ASAGAO_ACTOR` | CLI で[手元だけのタスク](local.md)を書いたのがだれかを決める。`agent`（または `ai`）なら AI（`cli:agent`）、`cli`（または `human`・`user`）なら人（ただし Claude Code・Gemini CLI の中では AI のまま）。省くと、Claude Code（`CLAUDECODE`）や Gemini CLI（`GEMINI_CLI`）の中では AI、それ以外は人（[書き手](agents.md#書き手asagao_actor)） |
| `ASAGAO_SKIP_MIGRATION_BACKUP` | `1` なら、ローカルストアを新しい版に移行する前の写し（[更新したあと前の版に戻す](#更新したあと前の版に戻す)）を残さずに移行する。空きがなくて写しが取れず、起動が止まったときに使う |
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
| 移行の前のローカルストア | `~/.local/share/asagao/backups/store-v<版>-<UTC の日時>.db`（権限 600、新しい 3 つを残す）。下の「更新したあと前の版に戻す」で使う |

## 更新したあと前の版に戻す

asagao を新しい版に更新すると、最初に起動したとき（TUI・CLI・MCP サーバーのどれでも）に、ローカルストアを新しい形に移行します。移行は元に戻せないので、移行の前の `store.db` を `~/.local/share/asagao/backups/store-v027-20261202T150405.000000000Z.db` のような名前で写してから移行します（`v027` は移行の前の版、日時は UTC）。写しは新しいものから 3 つ残します。

更新した版に不具合があって前の版に戻すときは:

1. asagao の TUI と MCP サーバーをすべて止める（Claude Code などの MCP クライアントも閉じる）。
2. 前の版の asagao を入れ直す。
3. `~/.local/share/asagao/store.db` をどけて（`store.db-wal`・`store.db-shm` があれば一緒に）、戻したい写しを `store.db` という名前で置く。写しは、更新したあと最初に起動したときのものを選ぶ（それより後にできた写しは、新しい版がとちゅうまで移行したもので、前の版では開けないことがある）。
   ```sh
   cd ~/.local/share/asagao
   mkdir -p moved && mv store.db store.db-wal store.db-shm moved/ 2>/dev/null
   cp backups/store-v027-20261202T150405.000000000Z.db store.db && chmod 600 store.db
   ```
4. 前の版の asagao を起動して、同期する。

写してから後の変更（未送信の変更・手元だけのデータ）は、戻した `store.db` には入っていません。どけた `store.db` は、新しい版でなら開けます。

写しを残せないとき（ディスクの空きがない、など）は、同期し直せば戻るキャッシュ（Asana・GitHub）だけなら、注意を出して写しなしで移行します。未送信の変更や手元だけのデータがあるときは、移行せずに止まり、その理由を表示します（MCP サーバーでは、MCP クライアントのログに出ます）。空きを作ってから起動し直すか、写しなしで移行してよければ `ASAGAO_SKIP_MIGRATION_BACKUP=1` を付けて一度起動します。

## 旧名 asana-tui から

asana-tui から asagao に名前を変えました。手で移すものはありません。

| もの | 起動したときにすること |
|---|---|
| 設定・データ・キャッシュのフォルダ（`~/.config/asana-tui` など） | `asagao` に移し、元の場所には新しいフォルダへのリンクを残す。`asagao` のフォルダがすでにあれば、そちらを使い、古いフォルダはそのまま残す |
| キーチェーン（サービス `asana-tui`）と 1Password（設定で項目名を変えていなければ項目 `asana-tui`）に保存したログイン | `asagao` の名前で保存し直して使う。古い方は残す（`auth logout` では両方を消す） |
| MCP サーバーの登録 | そのまま。都合のよいときに `claude mcp add asana -- asagao mcp` で登録し直す |

古い `asana-tui` が MCP サーバーとして登録されたままでも、同じローカルストアと未送信の変更を使います。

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
asagao sync           # キャッシュに同期
asagao sync status
```

## 表示の言語

TUI・CLI の出力・MCP の結果の文は、日本語か英語で出します。次の順に、最初に決まったものを使います。

| 順 | どこで | 値 |
|---|---|---|
| 1 | 環境変数 `ASAGAO_LANG` | `ja` / `en`（ほかの値は無視して次へ） |
| 2 | `config.toml` の `[ui] language` | `ja` / `en` / `auto`（書かなければ `auto`） |
| 3 | ロケール（`LC_ALL` → `LC_MESSAGES` → `LANG` の、空でない最初の 1 つ） | `ja` で始まれば（`ja_JP.UTF-8` など）日本語、ほか（`en_US.UTF-8`・`C` など）と、どれもないときは英語 |

```toml
# ~/.config/asagao/config.toml
[ui]
language = "ja"   # 既定は "auto"（ロケールに従う）
```

- 一度だけ変えるなら `ASAGAO_LANG=en asagao task list`。`LANG` を持たない GUI のアプリから MCP サーバーを起こすと英語になるので、日本語にしたいなら `[ui] language = "ja"` か、MCP の設定の環境変数に `ASAGAO_LANG=ja` を書きます。
- CLI のヘルプ、`auth`・`sync` の出力、MCP の道具の説明は、どちらの言語でも英語です。
- ローカルのプロジェクト「作業メモ」（英語なら `Work notes`）や複製の名前（`<名前> のコピー` / `Copy of <name>`）は、作ったときの言語で決まり、あとで言語を変えても名前は変わりません。`--redact` の役割名（「自分」「担当者」など）は、値で比べられるよう、どちらの言語でも日本語です。

> [!IMPORTANT]
> **今まで日本語の画面で使っていた人へ**: 前の版は、ロケールにかかわらず日本語でした。今の版は `[ui] language` を書かなければロケールに従うので、`LANG` が `en_US.UTF-8` か、設定されていない（macOS で `LC_CTYPE` だけがある場合を含む）と、英語に変わります。日本語のままにするなら、上の `[ui] language = "ja"` を書いてください。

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

AI（MCP・`ASAGAO_ACTOR=agent` の CLI）は、ローカルの会話に書いた自分の発言を、決まった手順で Asana のコメントとして送れます（1 時間に 10 回まで。[会話の発言を Asana のコメントにする](local.md#会話の発言を-asana-のコメントにする)）。止めるなら次のように書きます。送るたびに読み直すので、書けばすぐ効きます。あなたが TUI や端末で確かめて送るのは止まりません。

```toml
# ~/.config/asagao/config.toml
[local]
agent_send = false   # 既定は true
```

## 上げる前に知らせる言葉を決める（任意）

ローカルのタスクを Asana や GitHub に上げるとき、決めておいた言葉が入っていれば、確認の画面と `--dry-run` で知らせます。社内だけの言葉を、うっかり外に出さないためのものです。既定では何も知らせません。

```toml
# ~/.config/asagao/config.toml
[local]
send_warn_words = ["社内", "社外秘", "confidential"]   # 50 個、1 つ 40 文字まで
```

- **止めません。** `! 「社内」が説明にあります。ほか 1 語` のように知らせるだけで、そのまま上げられます。
- **知らせるとき**: ローカルのタスクやプロジェクトを Asana に上げるとき、GitHub に送るとき、ローカルの会話の発言を Asana に送るとき。TUI の確認、CLI の `task send`・`project send` の `--dry-run` と `local send` の確認、MCP の `send_to_asana`・`send_to_github`・`send_comment_to_asana` の `dry_run` に出ます。
- **見るもの**: 実際に送るものだけです（名前・説明・一緒に送るサブタスクとコメント・カスタムフィールドの文字・セクションの名前）。一緒に送るかを確認で選べるコメントやサブタスクの値にだけ言葉があるときは、`! コメントも上げると「社内」が入ります` のように分けて出します。
- **見ないもの**: Asana や GitHub に直に書くとき（`comment add`・`task create` など）と、承認待ちの画面。
- **比べ方**: 言葉が文の一部にあれば当たります。大文字と小文字、全角と半角は区別しません。
- 確認や `--dry-run` のたびに設定を読み直します。空の言葉や、改行・見えない文字を含む言葉があると、何番目かを出して起動しません。

## AI の書き込みに確認札を必須にする（任意）

AI がカスタムフィールドとコメントを Asana に書くとき、`--dry-run`（`dry_run`）で前と後を出してからでないと書けないようにします。CLI と MCP の両方に効き、書き込みのたびに読み直します。TUI には効きません。必須のあいだは `asagao api` の書き込み（`-X POST` / `PUT` / `DELETE`）も断ります。

```toml
# ~/.config/asagao/config.toml
[write]
require_confirm = true   # 既定は false。読めない設定は必須として扱う
```

MCP サーバーだけを必須にするなら、利用者の設定に `claude mcp add -s user asana -- asagao mcp --require-confirm` で登録します。対象と対象外、守れないことは [確認札を必須にする](agents.md#確認札を必須にするwrite-require_confirm) にあります。

## AI の書き込みを承認してから送る（任意）

AI（MCP・CLI）が Asana と GitHub に書く変更を、すぐには送らず承認待ちに積み、あなたが TUI で見て承認したものだけを送ります。書き込みのたびに読み直します。TUI の書き込みには効きません。

```toml
# ~/.config/asagao/config.toml
[write]
approval = "required"   # 既定は "off"。読めない設定・誤った値・他人が書ける設定は required として扱う
```

「他人が書ける設定」には、設定のフォルダ（`~/.config/asagao`）がリンク・自分の持ち物でない・グループかほかの人が書ける（`chmod go-w` で外す）、そこまでの道のりのフォルダ（途中のリンクの置き場所を含む）がほかの人に書き換えられる、`config.toml` がシンボリックリンク、のときも含みます。このときは `config.toml` が無くても required で、`[agent] command`・`[explain] command`・`[audit] file` も使いません（dotfiles などで `config.toml` をリンクにしているなら、実のファイルを置いてください）。

MCP サーバーだけを必ず承認待ちにするなら `asagao mcp --require-approval` で登録します（設定では切れません）。あるエージェントの環境だけなら、`ASAGAO_REQUIRE_APPROVAL=1` を、そのエージェントが書けない利用者の設定でエージェントの環境に置きます（CLI に効きます。MCP サーバーには、その登録の `env` に置くか `--require-approval` を付けます）。承認は TUI の `!` の「承認待ち」のタブでします（[未送信の変更・競合](tui.md#未送信の変更競合)）。エージェントは `asagao approval list|show`・MCP の `list_approvals`・`get_approval` で状態を読めるだけで、承認も却下もできません。守ることと守れないことは [書き込みを承認してから送る](agents.md#書き込みを承認してから送るwrite-approval) にあります。

### ブラウザで passkey で承認する（任意）

承認待ちを、TUI のほかにブラウザ（`asagao web`）でも、passkey（Touch ID など）で承認できます。既定では無効です。

```toml
[web_approval]
enabled = true   # 既定は false。読めない設定・誤り・他人が書ける設定なら無効
```

passkey は TUI の `space w` → `a` で登録します。使い方と守れないことは [asagao web](web.md) にあります。

## MCP の道具を選ぶ（任意）

MCP サーバー（`asagao mcp`）が出す道具は、既定では core の組（タスクを読み書きする・コメント・ローカルの会話・承認・PR を結ぶ、27 個）だけです。ほかの組を使うなら、登録の引数 `--tools` か、設定で足します（組の一覧は [道具の組](mcp.md#道具の組--tools)）。

```toml
[mcp]
tools = ["core", "time", "view"]   # ["all"] で全部。--tools を付けて起動すると、こちらは使わない
```

```sh
claude mcp add -s user asana -- asagao mcp --tools core,time,view
```

`tools = []`（空）や知らない名前では、サーバーは起動しません。

## AI のコメントの末尾に 1 行を付ける（任意）

AI（MCP のクライアントと `cli:agent`）が Asana に書くコメントの末尾に、決まった 1 行を付けます。読む人に「人が書いたものではない」と分かるようにするためです。既定では付けません。

```toml
# ~/.config/asagao/config.toml
[write]
agent_comment_footer = "🤖 {by} が書きました"   # {by} は送り手の名前 (mcp:claude-code など)
```

- **付けるもの**: `add_comment`・`update_comment`（CLI の `comment add`・`comment edit`）、ローカルの会話の発言を AI だけで送るとき（`send_comment_to_asana`・`local send --yes`。いつもの `— asagao から … が送信` の代わり）、ローカルのタスクと一緒に上げる AI の発言（`include_comments`・`--with-comments`）。本文の末尾に空行を挟んで、ただの文字として足します（リンク・強調・メンションになりません）。本文が既にその 1 行で終わっていれば、二重には付けません。`--dry-run`（`dry_run`）の本文と確認札も、付けた後のものです。
- **付けないもの**: TUI と、人が端末で打った CLI（`cli`）のコメント、ローカルだけのコメント、GitHub に送るもの（コメントも。GitHub 用の署名が付きます）、`git scan` のコメント。
- **`{by}`**: 0 回か 1 回まで書けます。送り手の名前は MCP のクライアントが名乗るので、英数字と `_-` だけに削ってから差し込み、差し込んだ後も下の決まりに合わない文字は取り除きます。ほかの `{`・`}` は書けません。
- **断る値**: 1 行・200 文字まで。改行・タブ・制御文字・向きを変える文字・幅のない文字・見えない文字・U+0020 と U+3000 以外の空白を含むと、起動しません（絵文字の U+200D・U+FE0F は使えます）。
- CLI と MCP は、書くたびに設定を読み直します。設定が読めないときは、AI の Asana のコメントを書かずに断ります（付けずに送ることはしません）。
- これは守りではありません。AI は環境変数を外して `cli` として CLI を動かせますし、設定ファイルを書き換えられる者は文言も変えられます。

## 書き込みを記録する（任意）

TUI・CLI・MCP が Asana と GitHub に書いた変更を、1 行 1 件の JSON（監査ログ）として追記します。AI が何を書いたかを、あとから確かめるためのものです。既定では記録しません。

```sh
mkdir -p ~/.local/state/asagao   # フォルダは asagao が作らないので、先に作る
```

```toml
# ~/.config/asagao/config.toml
[audit]
file = "~/.local/state/asagao/audit.jsonl"   # 絶対パスか ~/ で始まるパス。空なら記録しない（既定）
text = "cut"   # 長い文（説明・コメント・本文）の書き方: cut（既定）| hide | full
```

- 書き込みのたびに設定を読み直すので、起動したままの TUI や MCP サーバーにも、次の書き込みから効きます。
- 送ったのが別のプロセスでも（MCP が積んだ変更を TUI の同期が送るなど）、同じファイルに書きます。
- 相対パス・`~user`・環境変数は使えません。ファイルは権限 600 で作り、シンボリックリンク・ほかの人の持ち物・ほかの人に権限があるファイル・実行できるファイル・ハードリンクが 2 つ以上のファイルには書きません。行の中の `$` とバッククォートは `\u0024`・`\u0060` と書きます（JSON としては同じ値です）。設定ファイルをほかの人が書けるときも記録しません。
- 記録が書けなくても、書き込みはそのまま進めます。書けなかったことは、TUI は状態の行、CLI は標準エラー、MCP は返事の `note` で知らせます（[困ったとき](troubleshooting.md#書き込みの記録が書けないと出る)）。
- `text`: `cut` は 200 文字を超える長い文を `{"cut":"<先頭 200 文字>…","len":<文字数>}` に、`hide` は `{"hidden":true,"len":<文字数>}`（中身を書かない）に、`full` はそのまま（1 つの値は 64 KiB まで）書きます。説明やコメントに秘密を書くことがあるなら `hide` にします。名前（タスク・プロジェクトなど）は `text` によらず 500 文字までで残します。

### 行の中身

行の種類（`event`）は 3 つです。

| `event` | いつ |
|---|---|
| `queued` | 変更を outbox に積んだとき（書いたプロセスが書く） |
| `result` | 送った結果が決まったとき。`result` は `sent`（送れた）・`conflict`（競合）・`failed`（失敗）・`discarded`（捨てた） |
| `refused` | MCP・CLI の Asana・GitHub に書く道具が、何も書かずに断ったとき |

| 項目 | 中身 |
|---|---|
| `v` | 形の版（`1`） |
| `ts` | 書いた時刻（ローカルの時刻、時差付き） |
| `pid` | 書いたプロセス |
| `by` | 入り口: `tui`・`cli`・`cli:agent`・`mcp:<クライアントの名前>`。送った結果の行は、送ったプロセスの入り口。CLI の `cli` と `cli:agent` は環境変数（`ASAGAO_ACTOR`・`CLAUDECODE` など）による自己申告で、証明ではありません（環境変数を外せば、AI でも `cli` になります）。MCP の `mcp:<名前>` も、クライアントが名乗る名前で、証明ではありません |
| `tool` | MCP は道具の名前、CLI は命令の語（`task edit`）、TUI は変更の種類。同期で送った結果は `push`。outbox を通らずにすぐ送るもの（プロジェクトの作成・アーカイブ・メンバー・複製、テンプレート、ローカルのプロジェクトの送信）は `create_project` などの名前、`asagao api` は `api` |
| `place` | `asana`・`github`・`local`（ローカルのファイルだけ: ビューの保存・名前の変更・削除） |
| `call` | 1 回の呼び出しの印（`queued`・`refused`）。1 回で何件も積んだ行をまとめる |
| `op`・`queued_at` | outbox の番号と、積んだ時刻。この 2 つで `queued` の行と `result` の行を結ぶ（すぐ送るものにはない） |
| `attempts` | 送った回数（`result`） |
| `target` | 書いたもの（`kind`・`gid`・`name`）。`asagao api` は `kind` が `api`、`name` が方法とパス（`PUT /tasks/123`。`?` から後と本文は書かない） |
| `changes` | 欄ごとの前と後（`{"due_on":{"before":"…","after":"…"}}`） |
| `item` | 付けた・外したもの（タグ・フォロワーなど） |
| `reason` | `code` と `message`（英語）。`failed`・`discarded`・`refused` のとき。`code` は `gone`・`rejected`・`offline`・`user_discarded`・`not_allowed`（MCP サーバーの [`--allow-write`](mcp.md#書き込みを絞る--allow-write) で許していない）・`tool_not_listed`（MCP サーバーの [`--tools`](mcp.md#道具の組--tools) で出していない組の道具）など |
| `note` | 補い（`changes_cut` など） |
| `verified` | 送れたか分からなかったものを、次の同期で照合して送れていたと確かめた |

トークン・HTTP のヘッダー・URL のクエリ・`asagao api` の本文は書きません。エラーの文の中のトークンの形は `[redacted]` に置き換えます。文字列の中の制御文字・向きを変える文字・見えないタグ文字は `\uXXXX` で書くので、`cat` や `tail -f` で見ても端末は動かされません。

### jq で読む

```sh
# 送れなかった・捨てた変更
jq -c 'select(.event == "result" and .result != "sent")' ~/.local/state/asagao/audit.jsonl
# AI（MCP と cli:agent）が積んだ変更
jq -c 'select(.event == "queued" and (.by | startswith("mcp:") or . == "cli:agent"))' ~/.local/state/asagao/audit.jsonl
# 何も書かずに断った呼び出し
jq -c 'select(.event == "refused") | {ts, by, tool, reason}' ~/.local/state/asagao/audit.jsonl
```

`jq -r` で文字列を取り出すと、`\uXXXX` にした制御文字が元に戻り、端末に届きます。AI の書いた文を `-r` で出すときは `| cat -v` を付けるか、`-r` を使わずに読みます。

送れた件数を数えるときは、`sent` の行を `op` と `queued_at` でまとめます。同期の途中で落ちると、次の同期が同じ 1 件にもう 1 行（`verified: true`）を書くことがあるためです（書き漏らすより、二重に書く側に倒しています）。`failed` の行は、やり直した本当の 2 回目もあるので `attempts` で分けます。outbox を通らずにすぐ送る書き込み（`op` のない行）は、下の例とは別に数えます。ふだんは二重になりませんが、同じローカルのプロジェクトを 2 か所から同時に上げると、`made` の行が二重になることがあります。作ったあとで続きが失敗したもの（作ったものの読み込みなど）は、Asana にあるので `sent` に `note` の `made_with_error` を付けます。ローカルのプロジェクトを上げるときに、作れたか分からなかったもの（届いたあとで切れたなど）は `failed` に `note` の `maybe_made` を付けます。あとで Asana を探して結果が分かると、もう 1 行書きます。見つかれば `sent`（`verified: true`、`note` の `made`）、探しても見つからず作り直すときは `failed`（`note` の `not_made`）です。

```sh
jq -s '[.[] | select(.event == "result" and .result == "sent" and .op)] | unique_by([.op, .queued_at]) | length' ~/.local/state/asagao/audit.jsonl
```

### ファイルを回す

asagao はファイルを回しません（大きさの目安は 1 行 0.5〜2 KiB、1 日に 1,000 件書いて 2 MB ほど）。1 行ごとに開いて閉じるので、外の道具が名前を変えれば、次の行は新しいファイルに入ります。新しいファイルの持ち主を自分にし、権限を 600 にしてください。root の持ち物になると、asagao は書きません。

macOS（newsyslog）: `/etc/newsyslog.d/asagao.conf` に書きます（`sudo` が要ります）。持ち主を `owner:group` で書き、シグナルを送らない `N` を付けます。

```
# logfilename                                     [owner:group]    mode count size when flags
/Users/<you>/.local/state/asagao/audit.jsonl      <you>:staff      600  8     *    $W0  N
```

Linux（logrotate）: `create` で持ち主と権限を書きます。`copytruncate` は使いません（書いている行が切れることがあるため）。

```
/home/<you>/.local/state/asagao/audit.jsonl {
    weekly
    rotate 8
    missingok
    notifempty
    create 0600 <you> <group>
}
```

## タスクの説明を自分のコマンドで開く（任意）

タスクごとの説明のページ（自分で作った HTML など）を開くコマンドを持っているなら、設定に書いておくと、TUI の `o p`（[説明を開く](tui.md#コピー)）と `asagao explain <gid>`（[CLI](cli.md#asagao-explain)）から、タスクの gid を渡して動かせます。既定では何も設定されておらず、行もコマンドも出ません。

```toml
# ~/.config/asagao/config.toml
[explain]
command = ["my-explain", "open", "{gid}"]
```

- **配列で書きます。** シェルは通しません（`|`・`>`・`$HOME`・`*` はただの文字です）。先頭は、名前だけ（PATH から探します）か、絶対パスか、`~/…` です。
- **置き換えるのは `{gid}` だけ**です。2 番目から後ろの要素の中の `{gid}` を、要素の一部でも、すべて gid に置き換えます（`"--task={gid}"`、`"/Users/me/pages/{gid}.html"`）。`{name}` などはそのまま渡します。タスクの名前・説明・URL は、引数にも環境変数にも標準入力にも入れません。
- `~/` をホームに置き換えるのは先頭の要素だけです。**引数のパスは絶対パスで**書いてください（引数の `~/…` はそのまま届きます）。
- **渡す gid の形**は、数字だけ（1〜32 文字。`1210512345678901`）か、ローカルのタスクの `desk:` と 16 進の小文字 16 文字（`desk:0123456789abcdef`）のどちらかです。`-` で始まらず、空白・`/`・`.` も入りません。`desk:` の `:` は、ファイル名や URL に入れるならコマンドの側で置き換えてください。まだ送っていないタスク（`local:…`）と GitHub の Item（`gh:…`）には使えません。
- **設定の誤り**は起動のときに知らせて止まります（`explain.command:` で始まる文）: 文字列で書いた（`配列で書いてください`）、空の配列、`{gid}` がどこにも無い、先頭に `{gid}` がある、先頭が `./x` のような相対パス、要素が 32 個より多いか 1 つが 1024 バイトより長い。
- **動かし方**: 端末は渡しません（新しいセッションで動かすので、`less` のように端末の中で読むコマンドには使えません。ブラウザやビューアを開いてすぐ終わるコマンド向けです）。標準入力は空、標準出力は捨てます。フォルダは asagao を起動したフォルダのままです。0 以外で終わったときだけ、標準エラーの最初の空でない 1 行を、制御文字を落として 200 文字まで出します（読むのは先頭の 4 KiB）。
- **渡さない環境変数**: `[agent]` のコマンドと同じ絞り方に加えて、AI の鍵も渡しません。名前が `ASANA_`・`ASAGAO_`・`OP_` で始まるもの、`_TOKEN`・`_KEY`・`_SECRET`・`_PASSWORD`・`_PASS` などで終わるもの（`GH_TOKEN` など）、`SSH_AUTH_SOCK`、`PGPASSWORD`・`MYSQL_PWD` のように名前の決まった秘密（[一覧](agents.md#設定)）、値にパスワード付きの URL があるものは渡しません。AI のエージェントの鍵（`ANTHROPIC_API_KEY`・`ANTHROPIC_AUTH_TOKEN`・`CLAUDE_CODE_OAUTH_TOKEN`・`OPENAI_API_KEY`・`GEMINI_API_KEY`・`AWS_BEARER_TOKEN_BEDROCK`・`ANTHROPIC_CUSTOM_HEADERS`）と、名前が `_AUTH` で終わる `CLAUDE_CODE_SKIP_*_AUTH` も、`[agent]` には渡しますが、ここでは渡しません。`PATH`・`HOME`・`LANG`・`XDG_*` などは渡します。コマンドの中で AI を使うなど、鍵が要るなら、コマンドの側で（ファイルや keychain から）読んでください。asagao が `ASAGAO_REQUIRE_APPROVAL` か（`asagao explain` の）`--require-approval` でオンなら、`ASAGAO_REQUIRE_APPROVAL=1` を渡します。コマンドの中から asagao を呼ぶと、`ASAGAO_LANG`・`ASAGAO_ACTOR` は届かず、トークンを `ASANA_TOKEN` だけで渡している場合はキャッシュの読み取りだけになります。
- **10 秒**たっても終わらなければ、待つのをやめて「説明のコマンドがまだ動いています (止めません)」と出します。コマンドは止めません。asagao が終わっても残ります。
- **同時に 4 個**まで動かします（まだ終わっていないものを数えます）。5 個目は動かしません。
- 長く残って標準エラーにたくさん書くプログラムを起動するコマンドは、自分で標準エラーを捨ててください（`2>/dev/null` に当たること。asagao は受けた標準エラーを一時ファイルに置き、その大きさを限れません）。
- 設定は起動のときに 1 回読みます。TUI を開いたまま書き換えたら、開き直してください。
- コマンドを決められるのは、この `config.toml` だけです。`.asana.json`・タスクの中身・CLI のフラグ・環境変数・MCP からは決められません。設定ファイルをほかの人が書けるとき（[他人が書ける設定](#ai-の書き込みを承認してから送る任意)）は使いません。MCP と Chrome 拡張には、このコマンドを動かす道具がありません（[AI エージェントから使う](agents.md#タスクの説明を自分のコマンドで開くexplain)）。
- unix（macOS・Linux）だけで使えます。

## 環境変数

| 変数 | 内容 |
|------|------|
| `ASANA_TOKEN` | Personal Access Token。設定されていれば保存したトークンより優先（CI・ヘッドレス用。ふだんは `auth login --pat` で保存する方が手軽）。asagao が開くエディタ（`$EDITOR` など）にも、ほかの環境変数と一緒に渡る |
| `ASANA_CLIENT_ID` | `auth.client_id` を上書き |
| `ASANA_CLIENT_SECRET` | ログイン時に Client secret を聞かずにこれを使う（例: `op run` と組み合わせる） |
| `ASAGAO_ACTOR` | CLI で[ローカルだけのタスク](local.md)を書いたのがだれかを決める。`agent`（または `ai`）なら AI（`cli:agent`）、`cli`（または `human`・`user`）なら人（ただし Claude Code・Gemini CLI の中では AI のまま）。省くと、Claude Code（`CLAUDECODE`）や Gemini CLI（`GEMINI_CLI`）の中では AI、それ以外は人（[書き手](agents.md#書き手asagao_actor)） |
| `ASAGAO_LANE` | CLI と MCP が積む承認待ちと、書いたローカルの動きの行に付けるレーン（確かめていない目印。`--lane` が勝つ）。TUI と `asagao web` は読まない（[承認待ちをレーンで分ける](agents.md#承認待ちをレーンで分けるlane)） |
| `ASAGAO_LANG` | 表示の言語（`ja` / `en`）。設定の `[ui] language` とロケールより先に見る（[表示の言語](#表示の言語)） |
| `ASAGAO_SKIP_MIGRATION_BACKUP` | `1` なら、キャッシュを新しい版に移行する前の写し（[更新したあと前の版に戻す](#更新したあと前の版に戻す)）を残さずに移行する。空きがなくて写しが取れず、起動が止まったときに使う |
| `XDG_CONFIG_HOME` / `XDG_DATA_HOME` | 設定 / データの置き場所 |

## データの置き場所

| もの | 場所 |
|---|---|
| 設定 | `~/.config/asagao/config.toml`（1 MiB まで） |
| 保存した検索 | `~/.config/asagao/searches.toml`（権限 600） |
| プロジェクトの名前付きビュー | `~/.config/asagao/views.toml`（権限 600。[名前付きビュー](features.md#プロジェクトの名前付きビュー)） |
| キャッシュ | `~/.local/share/asagao/store.db`（SQLite、権限 600）。Asana のキャッシュと、[ローカルだけのタスク](local.md)が入っている。消す前に `asagao local export` でローカルを書き出す |
| 消したローカルのデータ | `~/.local/share/asagao/backups/desk-deleted.jsonl`（権限 600、追記）。TUI の「⌂ ローカルの動き」から戻すときに読む |
| 上書きした・保存できなかったローカルの内容 | `~/.local/share/asagao/backups/desk-overwritten.jsonl`（権限 600、追記） |
| CLI・MCP で上書き・削除した名前付きビュー | `~/.local/share/asagao/backups/views-kept.jsonl`（権限 600、追記。1 行に `at`・`by`・`kind`（`overwritten`・`deleted`）・`view`） |
| 初期化の前の未送信の変更 | `~/.local/share/asagao/backups/reset-<日時>-….json`（初期化のたびに 1 つ） |
| 書き込みの記録 | `[audit] file` に書いた場所（[書き込みを記録する](#書き込みを記録する任意)。例 `~/.local/state/asagao/audit.jsonl`、権限 600、追記） |
| 移行の前のキャッシュ | `~/.local/share/asagao/backups/store-v<版>-<UTC の日時>.db`（権限 600、新しい 3 つを残す）。下の「更新したあと前の版に戻す」で使う |
| Chrome の拡張 | `~/.local/share/asagao/chrome/`（権限 700）。`asagao chrome install` が書く拡張のファイル（`extension/`）と、Chrome が起動するスクリプト（`host`）。`asagao chrome uninstall` で消える（[Chrome の拡張](chrome.md)） |
| Chrome から asagao を呼ぶ設定 | Chrome の設定のフォルダの `NativeMessagingHosts/io.github.amasok.asagao.json`（権限 600）。macOS は `~/Library/Application Support/Google/Chrome/`、Linux は `~/.config/google-chrome/` の下 |

## 更新したあと前の版に戻す

asagao を新しい版に更新すると、最初に起動したとき（TUI・CLI・MCP サーバーのどれでも）に、キャッシュを新しい形に移行します。移行は元に戻せないので、移行の前の `store.db` を `~/.local/share/asagao/backups/store-v027-20261202T150405.000000000Z.db` のような名前で写してから移行します（`v027` は移行の前の版、日時は UTC）。写しは新しいものから 3 つ残します。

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

写してから後の変更（未送信の変更・ローカルだけのデータ）は、戻した `store.db` には入っていません。どけた `store.db` は、新しい版でなら開けます。

写しを残せないとき（ディスクの空きがない、など）は、同期し直せば戻るキャッシュ（Asana・GitHub）だけなら、注意を出して写しなしで移行します。未送信の変更やローカルだけのデータがあるときは、移行せずに止まり、その理由を表示します（MCP サーバーでは、MCP クライアントのログに出ます）。空きを作ってから起動し直すか、写しなしで移行してよければ `ASAGAO_SKIP_MIGRATION_BACKUP=1` を付けて一度起動します。

## 旧名 asana-tui から

asana-tui から asagao に名前を変えました。手で移すものはありません。

| もの | 起動したときにすること |
|---|---|
| 設定・データ・キャッシュのフォルダ（`~/.config/asana-tui` など） | `asagao` に移し、元の場所には新しいフォルダへのリンクを残す。`asagao` のフォルダがすでにあれば、そちらを使い、古いフォルダはそのまま残す |
| キーチェーン（サービス `asana-tui`）と 1Password（設定で項目名を変えていなければ項目 `asana-tui`）に保存したログイン | `asagao` の名前で保存し直して使う。古い方は残す（`auth logout` では両方を消す） |
| MCP サーバーの登録 | そのまま。都合のよいときに `claude mcp add asana -- asagao mcp` で登録し直す |

古い `asana-tui` が MCP サーバーとして登録されたままでも、同じキャッシュと未送信の変更を使います。

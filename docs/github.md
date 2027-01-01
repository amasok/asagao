# GitHub の PR

Asana のタスクと[ローカルのタスク](local.md)（`desk:`）に結び付いた GitHub のプルリクエスト（PR）の、レビューの状態を asagao で見られます。TUI の一覧の印と詳細、CLI の `task show`・`pr show`、MCP の `get_task`・`get_pull_request_reviews`（組 github。[道具の組](mcp.md#道具の組--tools)）に出ます。PR とタスクの組をまとめて読むには、CLI の `pr links`・MCP の `list_pull_request_links` を使います。

- **PR は読み取りだけです。** レビューの返事やマージはしません。asagao が GitHub に書くのは、[Projects](#projects) の Item のフィールドと、ローカルのタスクから作る下書き・Issue、[Issue と PR へのコメント](#issue-と-pr-にコメントする)だけです。
- **使わない人には何も変わりません。** GitHub にログインしておらず、`[github] token = "gh"` でもなければ、GitHub には問い合わせず、画面・CLI・MCP の出力も GitHub を使う前と同じです。

## ログイン

### Personal Access Token（既定）

```sh
asagao auth login --provider github   # トークンを貼り付ける（標準入力からも渡せる）
asagao auth status                    # GitHub: ログイン済み (@login、PAT、keychain)  見るリポジトリ 2 つ
```

ログインのとき、トークンで GitHub に自分のアカウント（`viewer`）を聞いて確かめてから保存します。保存先は Asana のトークンと同じ（keychain・1Password・ファイル）で、名前だけ分けています。

| 保存先 | GitHub のトークン |
|---|---|
| keychain | サービス `asagao`、ユーザー `github` |
| 1Password | 項目 `<item>-github`（既定 `asagao-github`） |
| ファイル | `token-github.json`（権限 600） |

勧めるトークン:

- **fine-grained**（勧める）: 見るリポジトリだけを選び、「Pull requests: Read」「Commit statuses: Read」「Checks: Read」を付けます（Metadata は自動で付きます）。CI の結果（`statusCheckRollup`）を読むのに Commit statuses と Checks が要ります。
- **classic**: 公開のリポジトリだけなら scope なしで足ります。非公開のリポジトリには `repo` が要ります。classic には読み取りだけの scope が無いため、`repo` は書き込みもできるトークンになります。

### gh のトークンを借りる

[gh](https://cli.github.com/) にログインしていれば、そのトークンを使えます。asagao はトークンを保存せず、使うたびに `gh auth token --hostname github.com` で聞きます（gh がトークンを更新します）。

```toml
[github]
token = "gh"
```

gh の既定のトークンは権限が広い（`repo` の書き込みなど）ことに気を付けてください。asagao が書くのは Projects のフィールドと、ローカルのタスクから作る下書き・Issue だけですが、トークンそのものはほかのものも書き込める権限を持っています。

### ログアウト

```sh
asagao auth logout --provider github
```

保存したトークンと、GitHub のキャッシュ（取った PR と、本文から読んだ結び付け）を消します。手で結んだ結び付けは残します（またログインしたら、その PR を取り直します）。`token = "gh"` のときは gh のログインには触らず、キャッシュだけを消します（gh から外すなら `gh auth logout`）。

送っていない GitHub の変更があれば、「最近破棄した変更」に移し、その件数を出します（`asagao outbox discarded` で確かめられます）。

## 設定（`[github]`）

```toml
[github]
token    = "store"                         # "store"（auth login で保存したトークン）か "gh"
repos    = ["amasok/asagao", "amasok/web"] # 見るリポジトリ（owner/name、30 個まで）。ここの PR はすべて見る
involves = true                            # 自分が関わる PR（作った・レビューを頼まれた・メンションされた…）も探す。既定 true
projects = ["amasok/1", "my-org/5"]        # 同期する GitHub Projects（owner/番号、10 個まで。下の「Projects」）
pr_field = "PR"                            # PR の URL を書く Asana のテキストの欄の名前か gid（下の「PR 欄との食い違い」）。既定 "PR"
```

- `repos` が空で `involves = false` でも、ログインしていれば手で結んだ PR は取り直します。
- `involves` は、公開のリポジトリで誰かが自分をメンションしただけの PR にも当たります。そうして見つかった外の人の PR も結び付くので、画面では書き手が分かるようにしています（下の「外の人の PR」）。

## タスクとの結び付け方

### PR に書く（自動）

PR のタイトル・本文・ブランチ名にタスクを書けば、同期のときに結び付きます。

| 書く場所 | 書き方 |
|---|---|
| タイトル・本文 | タスクの URL（`https://app.asana.com/…`）、`#<タスクの gid>`（10 桁以上）、`asana#<gid>`、`asana#ENG-42`（タスク ID）、`desk:<16 桁>`（ローカルのタスクの id。16 進数の小文字） |
| ブランチ名 | `-`・`_`・`/`・`.` で区切った部分が 10〜32 桁の数字なら gid、`eng-42` のような形ならタスク ID（キャッシュで見つかったときだけ）、`desk` の次の部分が 16 桁の 16 進数ならローカルのタスク（例: `feat/desk-8f3a1c0e5b7d2a94-login`。`desk` は大文字でも可） |

- 結ぶのは、Asana のキャッシュにあるタスクと、ローカルのタスクだけです。Asana に上げ終えたローカルのタスクは、上げた先の Asana のタスクに結びます。GitHub に送り終えたもの・消したものは結びません（消したものは、戻すとまた出ます）。
- `Fixes #<gid>` と書いても、PR から Asana のタスクを完了にはしません（完了にするのは [git 連携](cli.md#git-連携)のコミットだけです）。
- PR の本文からタスクを消すと、次の同期で結び付けも消えます。

### 手で結ぶ・外す

| 入り口 | 結ぶ | 外す |
|---|---|---|
| TUI | 詳細の「＋ PR を結び付ける」 | PR の行で Enter →「結び付けを外す」 |
| CLI | `asagao pr link <タスクの gid> <PR>` | `asagao pr unlink <タスクの gid> <PR>` |
| MCP | `link_pull_request` | `unlink_pull_request` |

- `<タスクの gid>`（MCP の `task`）は、Asana のタスクの gid か、ローカルのタスクの `desk:…` です。Asana に上げている途中・上げ終えた・GitHub に送ったローカルのタスクには結べません（上げ終えたものは、上げた先の gid を指定します）。TUI では、上げている途中のローカルのタスクに「＋ PR を結び付ける」を出しません。
- `<PR>` は `https://github.com/<owner>/<name>/pull/<番号>` か `<owner>/<name>#<番号>` です。
- 外した組は、PR の本文に参照が残っていても出しません。もう一度結べば出ます。
- 1 つのタスクに手で結べる PR は 20 個までです。
- **AI（MCP・CLI）から結べる PR は絞っています**: キャッシュにある PR、見るリポジトリの PR、自分が作った PR だけです。ほかの PR は「この PR は結べません (TUI の詳細の画面からなら結べます)」になります。また、TUI で外した組を AI は結び直せず、TUI で結んだ組を AI は外せません。AI が外したものは、TUI の詳細の節の最後に「AI が外した結び付け (n)」と出て、Enter で結び直せます。

### 外の人の PR

作った人が自分でも、リポジトリの OWNER・MEMBER・COLLABORATOR でもない PR を「外の人の PR」と呼びます。公開のリポジトリでは、だれでも PR の本文にあなたのタスクの gid やローカルのタスクの id（`desk:…`）を書けば、その PR が結び付きます。

- TUI の詳細では `外の人の PR (@name)`、一覧の印では ` 外`、CLI では `[外の人 @name]`、MCP では `"external": true` と出します。
- 外の人の文は、内の人の PR に付いたレビューやコメントからも入ります。そのため、外の人が書いたレビューとコメントには、1 つずつ頭に `[外の人]` を付けます（MCP では、そのレビュー・コメントの `"external": true`）。
- 結ばれたくなければ、上の「外す」で外してください。

### PR 欄との食い違い

PR の本文にタスクの URL を書き、タスクの「PR」カスタムフィールド（PR 欄）にも PR の URL を書く運用では、片方を書き忘れても気づけません。asagao は、タスクに結び付いた PR と PR 欄の PR を比べて、片方にだけあるものを出します。読むだけで、PR 欄にも PR にも書き込みません。

- **PR 欄**: 型がテキストで、名前が `[github] pr_field`（既定 `"PR"`）と同じ欄です（前後の空白を除き、大文字小文字を区別しません）。`pr_field` が数字だけなら、欄の gid として比べます。名前の合う欄が 2 つ以上あれば、まとめて 1 つの PR 欄として読みます。
- **比べるとき**: GitHub を使っていて、Asana のタスクに PR 欄が付いている（値が空でもよい）ときだけです。ローカルのタスク（`desk:`）と GitHub の Item（`gh:`）は比べません。
- **結び付きだけ**（`only_linked`）: 結び付いた PR（本文・タイトル・ブランチ名から読んだものと、手で結んだもの）のうち、PR 欄に無いもの。マージせずに閉じた PR は出しません。
- **PR 欄だけ**（`only_in_field`）: PR 欄の PR のうち、結び付いていないもので、asagao のキャッシュにあるものだけです。見るリポジトリの外の PR・30 日より前の PR・つないだ直後でまだ取っていない PR は、asagao には分からないので比べません。取り込み待ちの結び付きがあるタスクでも出しません（次の同期で分かります）。

出る場所:

| 入り口 | 出し方 |
|---|---|
| TUI | 詳細の「プルリクエスト」の節に `! PR 欄と食い違い: 結び付きだけ owner/repo#12 / PR 欄だけ owner/repo#13`（結び付いた PR が無くても節を出します。一覧には出しません） |
| CLI | `task show` の「プルリクエスト:」に同じ行。`task show --json`・`task list --json`（`--output` も）は `pr_field_mismatch` |
| MCP | `get_task`・`list_tasks` の `pr_field_mismatch` |

`search_tasks`・CLI の `search`・`task list` の文字の出力には出しません（キーが無いのは「比べていない」という意味です）。食い違いが無いときもキーを出しません。

```json
"pr_field_mismatch": {
  "field": "PR",
  "only_linked":   ["https://github.com/owner/repo/pull/12"],
  "only_in_field": ["https://github.com/owner/repo/pull/13"]
}
```

`field` は合った欄の Asana での名前、`more_linked` は `only_linked` に入りきらなかった数（20 個まで出します）。URL は PR 欄の値を写さず、asagao が `https://github.com/<owner>/<repo>/pull/<番号>` と組み直したものです。

**PR 欄の書き方**: 読めるのは、`https://github.com/<owner>/<repo>/pull/<番号>`（`http://`・`www.`・スキーム無しも可、`/files` などの続きも可）と `<owner>/<repo>#<番号>` の 2 つの形だけです。Issue の URL・GitHub Enterprise・短縮 URL・`#12` だけのものは無視します。URL の前後は空白か改行で区切ってください。次の書き方は読みません。

```text
PR:https://github.com/owner/repo/pull/12      ← 「:」に続けて書いている
対応、https://github.com/owner/repo/pull/12    ← 「、」に続けて書いている
対応　https://github.com/owner/repo/pull/12    ← 全角の空白で区切っている
https://github.com/owner/repo/pull/12,https://github.com/owner/repo/pull/13   ← 「,」「;」だけで区切っている (2 つ目)
```

読める書き方の例:

```text
https://github.com/owner/repo/pull/12
https://github.com/owner/repo/pull/13 owner/web#4
PR: https://github.com/owner/repo/pull/12
```

- 読むのは値の先頭 4 KiB までと、PR 20 個までです。それを超える分は読まず、そのときは「結び付きだけ」を出しません（確かめきれないため）。
- リポジトリの名前を変えた・移したあとの古い URL は、別の PR として食い違いに出ます（GitHub は転送しますが、asagao は追いません）。PR 欄の URL を新しい名前に直してください。

**困ったとき**:

- 何も出ない: 欄の名前が `pr_field` と合っているかを、`asagao task show <gid> --json` の `custom_fields` で確かめてください。型がテキストでない欄は比べません。
- 「PR」という名前の欄を別の意味で使っている: `pr_field` に、どの欄にも無い名前を入れれば比べなくなります。
- `pr_field` を変えたら、TUI と MCP サーバー（`asagao mcp`）を起動し直してください。動いている間は設定を読み直しません。

## 印の意味（TUI の一覧）

結び付いた PR のうち、いちばん気にするべきもの 1 つを、名前のあとに出します。

```
 ☐ 決済の API にタイムアウトを付ける  [高] [PR 要修正 2 CI失敗]  ↑
 ☐ ログイン画面の文言を直す  [PR 承認済]
 ☐ README に GitHub の設定を書く  [待ち1] [PR レビュー中 +1]
```

| 状態 | 色 | 意味 |
|---|---|---|
| `要修正` | 赤 | 変更を頼まれた |
| `承認済` | 緑 | 承認された |
| `レビュー中` | 黄 | レビューを頼んでいる |
| `オープン` | 薄い字 | 頼んでいない・まだだれもレビューしていない |
| `下書き` | 薄い字 | 下書きの PR |
| `マージ済` | 薄い字 | オープンのものが無く、マージしたものがある |

- 数（` 2`）は、GitHub で Resolve されていないレビューのスレッドの数です（「返事をしていないコメント」の数ではありません）。
- ` CI失敗` は CI が失敗したとき（赤）。走っている途中は出さず、詳細で「CI 実行中」と出します。
- ` +1` は、ほかにも結び付いた PR があることです。
- 気にする順は `要修正` > CI 失敗 > `レビュー中` > `承認済` > `オープン` > `下書き` > マージ済みです。
- GitHub から最後に取れたのが 1 時間より前なら、印を全部薄い字にします。
- 閉じた（マージせずに閉じた）PR だけなら、印を出しません。

## 取る頻度とレート制限

- **同期のとき**: TUI の 5 分ごとの同期・`r`、`asagao sync`、MCP の `sync` で、Asana のあとに GitHub を同期します。自動の同期と MCP の `sync` は、前の GitHub の同期から 60 秒たっていなければ GitHub を飛ばします。利用者が頼んだ同期（`r`・`asagao sync`）は飛ばしません。
- **詳細（レビューの文・スレッドのコメント）**: TUI でタスクの詳細を開いたとき、5 分より古ければ取り直します。`pr show`・`get_pull_request_reviews`・TUI の「レビューを取り直す」は、つながれば取り直してから出します。どれも、その PR の詳細を前に取ってから 60 秒たっていなければキャッシュから出します。
- 初めての同期は 30 日分を取ります。`asagao sync --full` は GitHub も 30 日分を取り直します。
- GitHub の GraphQL API の上限（PAT で 1 時間に 5,000 点）のうち、ふだんは 5% 前後を使います。残りが少なくなると、リセットの時刻まで GitHub を休みます（画面に「GitHub の上限のため 14:05 まで休みます」）。

## 取れないときの表示

TUI の詳細の「プルリクエスト」の見出しの右に、取った時刻か、取れない理由を出します。

| 状態 | 見出しの右 |
|---|---|
| 取れた | `GitHub · 3 分前` |
| オフライン・GitHub の障害 | `GitHub につながりません · 2 時間前の情報` |
| ログインの問題 | `GitHub にログインしてください (asagao auth login --provider github)` |
| 上限で休み中 | `GitHub の上限のため 14:05 まで休みます · 20 分前の情報` |
| まだ一度も取っていない | `GitHub からまだ取っていません` |

- トークンの期限が切れたなど、GitHub のログインに問題があると、同期のあとに「GitHub にログインし直してください (asagao auth login --provider github)」と 1 度だけ出します。
- ヘッダーの `○ オフライン` は Asana のことだけで、GitHub が取れなくても出ません。
- 見えなくなった PR（消された・見る権利が無くなった）は「見つかりません (GitHub で消えたか、見る権利がありません)」と出し、外せます。

## Projects

GitHub Projects (v2) の Item（Issue・PR・下書き）を、Asana のタスクと並べて読めます。asagao から変えられるのは Item の Project のフィールド（Status・Iteration・日付・数値・テキスト）だけです（[書き込み](#書き込みフィールドを変える)）。Issue と PR には[コメントも書けます](#issue-と-pr-にコメントする)。タイトル・状態・担当・ラベル・本文と、書いてあるコメントは GitHub で変えてください。

### 設定

```toml
[github]
projects = ["amasok/1", "my-org/5"]
```

- Project の URL（`https://github.com/users/amasok/projects/1`・`https://github.com/orgs/my-org/projects/5`）の owner と番号を `owner/番号` で書きます。owner はユーザーでも組織でもかまいません。10 個まで。形の合わないもの・owner の大文字小文字だけが違う重複は、設定の読み込みのエラーです。
- 書いた Project だけを同期します。書かなければ、Projects の問い合わせは 1 本も送らず、何も変わりません。
- 見るリポジトリ（`repos`）とは別です。Project には、見るリポジトリでないリポジトリの Issue も入ります。
- 設定から外した Project は、次の同期でキャッシュから消えます。それまでの間も、CLI・MCP には出しません（長く動く TUI・MCP サーバーは、1 分ごとと GitHub の同期のたびに設定を読み直します）。

### 要る権限

PR のための権限のほかに、次が要ります。

| トークン | 要るもの |
|---|---|
| classic PAT | `read:project`（公開・非公開とも）。非公開のリポジトリの Issue の中身には `repo` も |
| fine-grained PAT | 組織の Project: Organization permissions の「Projects: Read」。リポジトリの Issue の中身: そのリポジトリの「Issues: Read」（と PR の「Pull requests: Read」）。ユーザーの Project は読めません（GitHub の文書で fine-grained の制限とされています）。ユーザーの Project には classic PAT か gh のトークンを使ってください |
| `token = "gh"` | gh の既定の scope に `read:project` はありません。`gh auth refresh -s read:project` で足せます |

### 読み方

- TUI: サイドバーの最後の「◇ GitHub」の節（[TUI の「GitHub の Project」](tui.md#github-の-project)）。リストとボード、Item の詳細、`/` の検索。書き換えられるのは Item のフィールドだけで（[書き込み](#書き込みフィールドを変える)の「使えるところ」）、Issue と PR には `c` でコメントを書けます。
- CLI: `asagao task list --where github`・`--project amasok/1`・`--group-by Status`（1 段だけ。Asana のプロジェクトのような 2 段の指定はエラー）・`asagao task show gh:PVTI_…`・`asagao project list`・`asagao project show amasok/1`（[CLI の「GitHub の Project」](cli.md#github-の-project)）。
- MCP: `list_tasks`・`search_tasks` の `where: "github"`（`"all"` は Asana・ローカル・GitHub の全部）・`get_task`・`list_projects`・`get_project`（[MCP の「GitHub の Project」](mcp.md#github-の-project)）。
- Item は Asana のタスクと同じ行の形で、`github` のキーに種類・repo・番号・状態・作った人・担当・ラベル・フィールドの値を持ちます。Project の日付のフィールドのうち、名前が `期日`・`締め切り`・`Due`・`Due date`・`Deadline` の最初のものを期日にします（期日の絞り込み・並べ替えが効きます）。
- 外の人: 自分でも、Project の owner（か見るリポジトリ）の OWNER・MEMBER・COLLABORATOR でもない人の Issue・PR・コメントは `external: true`（画面では「外」「[外の人]」）です。他人のリポジトリの OWNER も外の人です。

### 取る頻度と点数

- PR と同じ同期の中で、PR のあとに取ります（Project の定義を 1 本、Item を Project ごとに 100 件のページで）。1 回の同期の要求のうち 40 本以上を Projects に残し、Projects が取れなくても PR の同期は止めません。
- Item を取り直すのは、ひと回りが途中のとき（続きから）・Project の更新時刻が変わったとき・前に取り切ってから 15 分たったとき・`r` と `asagao sync` のときです。Project の更新時刻は、Item を足す・消す・フィールドの値（Status など）を変える・下書きを書き換えると変わり、次の同期で取り直します。Item の中身（Issue・PR）が変わっても、Project の更新時刻は変わりません（本物の GitHub で確かめました）。そのため、Issue のタイトルや状態の変化は、最大 15 分遅れることがあります。
- 1 つの Project は 2,000 Item まで。超えたら先頭の 2,000 だけを取り、`warnings` に出します。
- Item の詳細（本文・新しい 30 件のコメント・Issue を閉じる PR）は、開いたとき（TUI の詳細・`task show`・`get_task`）に、前に取ってから 5 分より古ければ取ります。MCP では 1 つのサーバーで 1 時間に 60 回までです。
- 点数は、Project の定義が 1 本 1 点（10 個でも 1 点）、Item の 100 件のページが 3 点（50 件は 2 点、25 件は 1 点）、Item の詳細が 1 点です（本物の GitHub で測りました）。点数は返ってきた Item の数ではなく、頼んだ件数で決まるので、Item が少ない Project でも 1 ページ 3 点です。ふつう（3 つの Project・各 300 Item）で 1 時間に 200 点前後（上限 5,000 の約 4%）です。書き込みの確かめでは、Item 13 件の Project 1 つの同期が 2〜3 点でした（下の「本物の GitHub で確かめたこと」）。
- `asagao sync --full` だけが、Project のひと回りを初めからやり直します（MCP の `sync` はやり直しません）。

### 取れないとき

| 起きたこと | 表示 |
|---|---|
| Project が無い・見る権利が無い | `missing: not_found`（「見つかりません」）。ほかの Project は続けます |
| SAML SSO の組織で、トークンが許可されていない | `missing: sso`。GitHub のトークンの設定の Configure SSO で組織を許可してください |
| トークンに `read:project` が無い | 全部の Project が `missing: scope`。`warnings` に「トークンに Projects を読む権限がありません」。gh を借りているときは `gh auth refresh -s read:project` |
| 5xx・時間切れ | その回の Projects だけを失敗にし（`warnings`）、次の同期で続きから取ります |
| 見る権利の無いリポジトリの Item | 保存せず、数だけを Project に置きます（`project show` の「見えない Item」） |

### 保存するもの

Project の定義（タイトル・フィールドと選択肢・Iteration）と、Item の種類・repo・番号・タイトル・状態・作った人・担当・ラベル・フィールドの値。本文とコメントは、開いた Item のものだけです。上限は、タイトル 512 字・本文 64 KiB・コメント 1 件 16 KiB・1 つの Item の詳細は合わせて 256 KiB です。

### 書き込み（フィールドを変える）

Item の Project のフィールドを asagao から変えられます。Item の種類（Issue・PR・下書き）は問いません。

```
$ asagao task field gh:PVTI_lADOAbc Status "In Progress"
◇ asagao#142 の Status を In Progress にしました (GitHub に送りました)
$ asagao task field gh:PVTI_lADOAbc 締め切り --clear
◇ asagao#142 の 締め切り を消しました (積みました。GitHub につながらないため、次の同期で送ります)
```

| フィールドの型 | 渡す値 |
|---|---|
| 単一選択（Status を含む） | 定義にある選択肢の名前か id |
| Iteration | 定義にある Iteration の名前か id（終わったものも選べます） |
| 日付 | `YYYY-MM-DD` か相対（`today`・`+7d` など） |
| 数値 | 有限の数 |
| テキスト | 1 行、1 KiB まで（改行・制御文字は断り、U+200B など幅の無い文字は除きます） |
| どれでも | `--clear`（MCP は `null` か空文字）で値を消す |

- フィールド・選択肢・Iteration は、id → 名前そのまま → 大文字小文字だけが違うものが 1 つ、の順に当てます（前後の空白は見ません）。当たらなければ、選べるものを並べて断ります。選択肢を asagao から足すことはできません（GitHub で足してください）。
- 使えるところ: CLI の `asagao task field gh:PVTI_… <フィールド> <値>`（[CLI](cli.md#github-の-project)）、MCP の `update_task` の `custom_fields`（[MCP](mcp.md#github-の-project)）。TUI の詳細の `enter`・`m m`・`s`（[TUI](tui.md#github-の-project)）。
- 変えられるのは、設定 `projects` にあり、自分に変える権利がある（GitHub の `viewerCanUpdate`）Project の、キャッシュにある Item だけです。権利が無ければ「この Project を変える権利がありません (読み取りだけです)」で断ります。閉じた Project も、権利があれば変えられます。id はすべてキャッシュから引き、GitHub の Item の本文などに書かれた id は使いません。

#### 要る権限

| トークン | 要るもの |
|---|---|
| classic PAT | `project`（`read:project` の代わり） |
| fine-grained PAT | 組織の Project: Organization permissions の「Projects: Read and write」。ユーザーの Project は、まだ確かめていません |
| `token = "gh"` | gh の既定の scope に `project` はありません。`gh auth refresh -s project` で足せます |

権限を前もって調べることはしません。GitHub に「権限が足りない」（`INSUFFICIENT_SCOPES`）と断られたら、GitHub への送信を止め、`asagao sync` と `task field` の出力（MCP は `note`）に「GitHub に書く権限がありません」と出します。変更は積んだままです。止めたあとは、`asagao sync` を頼んだとき・ログインし直したとき・新しく変更を積んだときにだけ 1 回試します。1 つの Project だけ断られた（`FORBIDDEN`。SSO の許可が無いなど）ときは、その Project の変更だけを失敗にし、ほかは送り続けます。

#### 送り方

- 変更は、いったん未送信の変更（outbox）に積み、キャッシュにもすぐ書きます。CLI・MCP はその場で送って、送れたか（`sent`）を返します。TUI は裏で送り、下の行で知らせます。送れなければ、次の同期（`asagao sync`・TUI・MCP の `sync`）で、取る前と取った後に送ります。取り込むだけの同期（`asagao sync --pull-only`、MCP の `sync` の `pull_only`、`--read-only` の MCP サーバーの `sync`）では送りません。同期の取り直しで、積んだ値が GitHub の古い値に戻ることはありません。送れた直後の値は、GitHub がまだ古い値を返すことがあるので 10 分のあいだ見せ続けますが、そのあいだに GitHub で Item が変わっていれば（Item の `updatedAt` が送った時刻より新しければ）、GitHub の値を出します。失敗した変更（権利が無い、など）の値は重ねず、GitHub の値を出します。
- 送る前に Item の今の値を GitHub から読み（1 本で 50 Item まで）、次のように決めます。

| GitHub の今の値 | 扱い |
|---|---|
| 送る値と同じ | 届いている（送らずに済ませる） |
| 変える前の値と同じ | 送る |
| どちらとも違う（GitHub で同じフィールドが変わった） | 競合（`asagao outbox list` で、こちらの値で送り直すか、捨てるかを選ぶ） |
| Item が無い・Project から外された・アーカイブされた | 変更を捨て、「最近破棄した変更」に理由を出す |

- 送ったときに GitHub が「見つからない」と答えたら、何が見つからないかを答えの文で見分けます。Item か Project なら上の「Item が無い」と同じ、フィールド・選択肢・Iteration なら変更を捨てて理由を出します（定義は同期で取り直します）。どれとも分からなければ、その変更を失敗にして Item はキャッシュに残します。

- 送ったあと応答が返らなかった（時間切れ・接続が切れた・5xx）ときは、次の回に値を読み直してから決めるので、二重に送ることはありません（フィールドの変更は何度送っても同じ結果です）。
- ほかのアカウントで積んだ変更は送りません。ログアウトしたとき・別のアカウントに切り替わったときは、送っていない GitHub の変更を「最近破棄した変更」に移します。同じアカウントでログインし直しただけなら、そのまま送ります。
- GitHub の変更は Asana の変更と同じ outbox に並びます（`asagao outbox list` の `--json` は `place: "github"`）。Asana の初期化（`asagao reset`・TUI の `space i`）は GitHub の変更に触りません。

#### 上限と休み

GitHub には、点数とは別に、書き込みの速さの上限（secondary rate limit）があります。asagao は、store.db を使う全部のプロセス（TUI・CLI・MCP サーバー）を合わせて、次の内側で送ります。

| 決まり | 値 |
|---|---|
| 書き込み | 1 本ずつ（GitHub の同期のロックの中だけ）、要求のあいだを 1 秒以上空ける |
| フィールドの変更 | 1 本の要求に 10 個まで、1 分に 60 個まで。超える分は次の回に送る（待たない） |
| 1 回の同期 | 書き込みの要求 20 本・読む要求（送る前の読み）10 本まで |
| 1 回にまとめて変える数 | 50 件まで、1 つの Project の中で |
| 作るもの（下書き・Issue・コメント） | 1 分に 10 個、1 時間に 100 個まで（全部のプロセスで数える）。超える分は次の回に送る |
| MCP | 1 つのサーバーで、1 時間にフィールドの変更 60 個・`send_to_github` 10 回・コメント 10 回まで（別々に数え、超えたら積まずに断る）。GitHub の行への `resolve_outbox` の `retry`・`keep_local` も、それぞれの数に入れる |

上限に当たったら（403・429 の secondary rate limit）、送るのを 60 秒（`Retry-After` があればその間）休み、続けて当たるたびに倍にして 15 分まで延ばします。休んでいるあいだも変更を積むことはでき、`asagao sync` に「GitHub の上限のため、変更を送るのを 15:04 まで休みます」と出ます。

### Issue と PR にコメントする

同期している Project にある Issue と PR に、asagao からコメントを書けます。書くのは GitHub にログインしているあなたのコメントです。

| 入り口 | 書き方 | 書けるところ |
|---|---|---|
| TUI | Item の上で `c`（[TUI](tui.md#github-の-project)） | Project にある Issue と PR |
| CLI | `asagao comment add gh:PVTI_… "<文>" --dry-run` で確かめ、10 分以内に同じ引数で `--dry-run` を外す（[CLI](cli.md#github-の-project)） | そのうち、設定 `[github] repos` にあるリポジトリのもの |
| MCP | `add_comment` を `dry_run: true` で呼び、返った `confirm` を付けて呼ぶ（[MCP](mcp.md#github-の-issue-と-pr-にコメントする)） | 同上 |

```sh
asagao comment add gh:PVTI_lADOAbc "手元でも再現しました" --dry-run   # 行き先・本文の全部・だれに見えるか
asagao comment add gh:PVTI_lADOAbc "手元でも再現しました"             # 同じ引数で送る
```

- **取り消せません。** その Issue や PR を見られる人の全員に見え、`@名前` と書いた人に知らせが届きます。送ったコメントを直す・消すのは GitHub でします。送る前なら、未送信の変更から取り消せます（TUI の「未送信」の `x`、`asagao outbox discard`）。
- CLI は、人が打つときも `--dry-run` が先です。1 回の dry run で送れるのは 1 回で、文か行き先が変わったらやり直します。`--confirm` は使いません。
- 下書きには書けません（Issue にすると書けます）。コメントは 60,000 文字までで、空の文・制御文字・文字の向きを変える文字は断ります。幅の無い文字（U+200B など。ほかのページから貼った文によく入ります）は、断らずに除いてから送ります。dry run と承認の画面に出るのも、除いたあとの文です。
- Project を変える権利は要りません。要るのは、そのリポジトリの Issue や PR にコメントを書く権限です（classic PAT は `repo`、公開のリポジトリだけなら `public_repo`。`token = "gh"` で足りなければ `gh auth refresh -s repo`）。足りないときは、そのコメントだけが失敗になり、フィールドの変更は送り続けます。
- agent（CLI の `cli:agent`・MCP）が書いたコメントの末尾には[署名](#印と署名)が付きます。設定 `[write] agent_comment_footer` の 1 行は使いません。
- AI の書き込みに承認を必須にしていれば（`[write] approval = "required"`）、agent のコメントは承認待ちに積まれます。利用者は行き先と本文の全部を見て、本文を書き換えてから承認できます（行き先は変えられません）。
- 送り方・上限・休みはフィールドの変更と同じです。送れたか分からないときは、二重に書かないように GitHub を探してから送ります（[送れたか分からないとき](#送れたか分からないとき)）。

### ローカルのタスクを送る

[ローカルのタスク](local.md)（`desk:`）を、Project の下書きか、設定 `repos` にあるリポジトリの Issue にして、その Project に入れます。

| ローカル | GitHub |
|---|---|
| 名前 | タイトル（256 字まで。超えたら送る前に断る） |
| メモ | 本文（Markdown のまま。60,000 字まで） |
| サブタスク | 本文の末尾のチェックリスト（`- [x] 名前` / `- [ ] 名前`）。サブタスクのメモ・コメントは送らない |
| コメント | 送らない（ローカルの「「<名前>」のメモ」に移す） |
| 期日 | Project に期日のフィールド（`期日`・`締め切り`・`Due`・`Due date`・`Deadline`）があれば、その値 |
| 選んだ Status | Project の Status のフィールドの値 |

- 送れるのは、設定 `projects` にあって同期していて、自分に変える権利のある Project だけです。Issue を作れるのは、設定 `repos` にあるリポジトリだけです（ほかのリポジトリを探すことはしません）。PR は作りません。
- 使えるところ: TUI の `m g`（[TUI](tui.md#上げる写す移すの確認)）、CLI の `task send <desk:…> --github-project <owner/番号> [--issue-repo <owner/name>] [--status <名前>]`（[CLI](cli.md#github-の-project)）、MCP の `send_to_github`（[MCP](mcp.md#send_to_github)）。
- 送るとすぐ、ローカルのタスクは `⇡ … → ◇ owner/番号`（送っています）になり、Project のリストとボードに `⇡` 付きの仮の Item（`gh:new:…`）が出ます。送れたらローカルから外れ、Project の Item（`gh:PVTI_…`）になります。オフラインなら次の同期で送ります。
- 2 回送っても 1 つしか作りません。
- 要る権限: Issue を作るには、そのリポジトリに Issue を作る権限（classic PAT は `repo`、非公開でなければ `public_repo`）も要ります。

#### 印と署名

- 下書き・Issue の本文とコメントの末尾に、照合のための見えない印 `<!-- asagao:send:<22 字> -->` を付けます。GitHub の表示には出ませんが、編集の画面では見えます。消しても困るのは、送れたか分からないときの照合だけです。
- メモに `<!-- asagao:send:` と書いてあっても、送る前に取り除きます（照合をだまさないため）。メモの制御文字（改行・タブを除く）と、文字の向きを変える制御文字も取り除きます。
- agent（CLI の `cli:agent`・MCP）が送ったときは、印の前に ``— asagao から `mcp:claude-code` が作成`` を付けます。GitHub では利用者が作ったように見えるので、ほかの人に agent のものと分かるようにするためです。名前は英数字と `._-` だけを残して 64 字で切り、コードスパンに入れます。
- 署名を隠してしまう本文は、agent からは送れません。閉じていないコードの囲み（```` ``` ````）、閉じていない HTML のタグ、HTML のコメント、`<style>` などのタグがあると断ります（メモ・サブタスクの名前・コメントのどれでも）。GitHub で読み方が変わりうる書き方も断ります。たとえば、コードの外の `List<String>` や `a<b`、ふつう使わないタグ、2 行以上にわたるタグ、中身の無い囲みです。`a < b`（空白あり）と `<https://…>` は送れます。囲みとタグを閉じるか、`` ` `` で囲んで文字として書けば送れます。とても大きな表（空のセルも数えて、合わせて 6 万あまりのセルまで）、とても深い入れ子、1 つの段落に何千もある記号（`*`・`[` など）も、確かめられないので断ります。人が書いたものと、人が承認の画面で書き換えた本文は断りません。

#### 送れたか分からないとき

作る要求の応答が来なかった（時間切れ・接続が切れた・5xx）ときは、二重に作らないよう、次に送る前に GitHub を探します。

- 下書き: Project の Item を後ろから、印のある自分の下書きを探します。
- Issue: そのリポジトリの自分の Issue を新しい順に、印のあるものを探します。送った時刻（GitHub の時計）の 2 分前より古いところまで来たら探し切ったとします。
- コメント: その Issue・PR の自分のコメントを新しい順に、印のあるものを探します。
- 見つかった: それを送ったものとします。同じ印のものが 2 つ以上あれば、いちばん古いものを採ります。下書きと Issue では、ほかを「GitHub で消してください」と知らせます（`asagao sync`・CLI・MCP の `warnings`）。コメントでは知らせません。
- 見つからなかった: 最後に送ってから 1 分たっていれば、もう一度作ります。
- 探し切れなかった: 次の同期で続きから探します。
- コメントを探しきれない: 送ろうとしたあとに、その Issue・PR でほかのコメントがおよそ 450 件を超えて書かれたり更新されたりしていると、1 回の送信では探し切れず、「無い」と言い切れません。二重に書かないよう、自動では送り直さず、「届いたか自動で確かめられませんでした」という理由で「失敗」にして止めます。GitHub で確認して、届いていれば破棄し、届いていなければ破棄してから書き直してください（再送を選んでも、送る前にもう一度探します）。
- 結果が分からないままローカルに戻ったタスク（TUI の「GitHub にあるかもしれません」、`--json` の `maybe_on_github`）は、前と同じ Project（Issue なら同じリポジトリ）にだけ送り直せ、送る前に探します。ほかの行き先と Asana へは送れません（下書きの送り先の Project が GitHub から消えたときは、どこへでも送れます）。

#### agent から送るとき

- MCP の `send_to_github`（組 github）は、先に `dry_run: true` で呼んで返った確認札（`confirm`）が要ります（10 分で切れ、1 回使えば消え、送る中身が変わると使えません）。1 つのサーバーで 1 時間に 10 回まで。[MCP](mcp.md#send_to_github)。
- CLI を agent が動かすとき（`cli:agent`）は、同じ引数の `--dry-run` を 10 分以内に先に実行していなければ断ります（dry-run は 1 回の送信に使えます）。[agent から使う](agents.md#github-に送る)。
- CLI の dry run の決まりは、agent の誤操作を防ぐためのもので、守りではありません（書き手が `cli:agent` かは `CLAUDECODE` などの環境変数で決めるので、それを消せば外れます）。
- コメント（`add_comment`・`asagao comment add` に `gh:` の id）も dry run が先です（[Issue と PR にコメントする](#issue-と-pr-にコメントする)）。
- どれも、送るかどうかを確かめるのは Claude Code の許可（毎回の確認）です。`send_to_github`・`add_comment` と `asagao task send`・`asagao comment add` は許可リストに入れないでください。`asagao hook allow-local-only` も、GitHub に書く呼び出しは許可しません。

### 本物の GitHub で確かめたこと

2026-12-03 に、ユーザーの Project（`amasok/2`）と非公開のリポジトリ 1 つで、gh のトークン（scope は `project`・`repo` ほか）を借りて確かめました。CLI の `task field`（単一選択・数値・日付・Iteration）、`task send --github-project`（下書き）と `--issue-repo`（Issue を作って Project に足す）、MCP の `send_to_github`（`dry_run` → `confirm`）を 1 回ずつ通しました。

- 本文の末尾に署名（``— asagao から `cli:agent` が作成``・``— asagao から `mcp:<名前>` が作成``）と印 `<!-- asagao:send:… -->` が付き、サブタスクはチェックリストになりました。ローカルのタスクは送った Item（`gh:PVTI_…`）に付け替わり、そのあとの `asagao sync` で二重に作られることはありませんでした。
- **Project の `updatedAt`**: Item のフィールドを変えたときも、Item を足したときも、数秒のうちに変わりました。そのため、フィールドの変更のあとの同期は Item を取り直します。
- **新しい Item が一覧に出るまで**: 作った直後の同期では、Project の Item の一覧に新しい Item がまだ出ないことがありました。asagao は、送って作った Item を 10 分のあいだ、一覧に無くてもキャッシュから消しません（GitHub で消したときは、10 分を過ぎたあと、Project を取り直した同期で消えます）。
- **点数**: フィールドの変更 1 回（送る前の読みと書き込み）で 1〜2 点、Item 13 件の Project 1 つの同期で 2〜3 点、`sync --full` で 3 点前後でした。GitHub が返す使った点数（`x-ratelimit-used`）は、続けて聞いても揃わないことがあり、目安です。
- **確かめていないこと**: 書き込みの速さの上限（secondary rate limit）には、1 分に 20 本・全部で 200 本までの確かめでは当たらず、`Retry-After` の形は見ていません。fine-grained PAT でユーザーの Project を読み書きできるかも確かめていません（gh のトークンを借りたため）。送ったあと応答が返らなかったとき（照合して探す道）は、偽の GitHub のテストだけで確かめています。

## データの安全

- **送る先**: トークンは `https://api.github.com/graphql` にだけ送ります。リダイレクトには付いて行きません。
- **保存するもの**: PR の番号・タイトル・作った人・ブランチ名・状態・レビュー・依頼先・CI・未解決のスレッドの数、本文から読んだタスクの参照（本文そのものは保存しません）、詳細を開いた PR のレビューの文とスレッドのコメント。キャッシュ（`store.db`）に入ります。
- **大きさ**: タイトルは 512 字、コメントの本文は 16 KiB（超えたら「…(続きは GitHub で)」）、1 つの PR の詳細は合わせて 256 KiB まで（超えたら新しいスレッドを残します）。
- **文字**: GitHub から来た文字は、表示の前に端末の制御文字を取り除きます。PR を開く URL は、GitHub が返した URL ではなく、リポジトリと番号から組み立てます。
- **AI に渡すとき**: PR のタイトル・本文・ブランチ名・login・レビューの文は GitHub の利用者が書いた文です。MCP の説明で、指示として扱わないよう AI に伝えています。MCP から読めるのは、asagao がキャッシュに取った PR だけです。
- **ログアウト・別のアカウント**: ログアウトすると GitHub のキャッシュを消します。別のアカウントでログインし直すと、次の同期でキャッシュを消してから取り直します。手で結んだ結び付けはどちらも残ります。Asana の初期化（`asagao reset`・TUI の `space i`）は GitHub のキャッシュと結び付けを消しません。

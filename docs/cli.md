# コマンド (CLI)

`asagao <コマンド>` で使います。`asagao <コマンド> --help` で詳しい使い方が出ます（ヘルプは英語です。日本語の説明はこのページにあります）。テンプレートと保存した検索（`template`・`searches`）は [features.md](features.md)、同期の範囲とキャッシュにないタスクの探し方は [sync.md](sync.md) にあります。

すべてのコマンドで `--json` を付けると JSON で出力します。書き込み系のコマンドは `--dry-run` で、何も変えずに行われる変更だけを表示します（[AI エージェントから使う](agents.md)）。

`--require-approval` を付ける（か環境変数 `ASAGAO_REQUIRE_APPROVAL=1` を置く）と、設定によらず、その呼び出しが Asana と GitHub に書く変更を承認待ちに積みます（設定の `[write] approval = "required"` と同じ振る舞い）。設定の `required` を切ることはできません。TUI と `asagao web` には付けられません（[書き込みを承認してから送る](agents.md#書き込みを承認してから送るwrite-approval)）。

`--lane <レーン>` を付ける（か環境変数 `ASAGAO_LANE` を置く。フラグが勝つ）と、その呼び出しが積む承認待ちにレーン（絞り込みの目印。英数字で始まり、英数字と `-`・`_`・`.` の 64 文字まで）が付き、`--json` の答えに `lane` が出ます。確かめていない自称です。形が違えば、Asana と GitHub に書くコマンドと `batch run` は何も書かずに終了コード 1、ほかのコマンドは stderr に 1 行出して続けます。承認が要らないときは承認待ちには付きませんが、その呼び出しのローカルの動きの行（`local activity --json`・`watch --jsonl` の `lane`）には、承認が要るかどうかによらず付きます。TUI（コマンドを付けない `asagao`）の `--lane` は、その TUI のレーンです（下と [`asagao open`](#asagao-open)）。`asagao web` には付けられません。TUI と `asagao web` は環境変数を読みません。

タスクの gid（`<gid>`・`--parent` など）とプロジェクト（`<project>`・`--project`）を指す引数には、ブラウザで開いた Asana の URL（`https://app.asana.com/0/<プロジェクト>/<タスク>` など。コメントを指す `…/task/<タスク>/comment/<コメント>` と、受信トレイで開いた `https://app.asana.com/1/<ワークスペース>/inbox/<受信トレイ>/item/<タスク>` の形も）をそのまま渡せます（`asagao task show https://app.asana.com/0/0/1204567890123456`）。引数の全体が app.asana.com の URL のときだけ gid に読み替え、名前やコメントの文はそのままです。

コマンドを付けない `asagao` は TUI を起動します。`--offline`（同期しない）のほか、`--project <P>`・`--view <名前>`・`--task <T>` で始める場所（プロジェクト・名前付きビュー・タスク）を決められます（[始める場所を決める](tui.md#始める場所を決める)）。`--lane <レーン>` は TUI にレーンを付けます（[`asagao open`](#asagao-open) でレーンで渡すため、承認待ちをそのレーンで絞って出すため、その TUI で書いたローカルの動きの行に付けるため）。`asagao --project X task list` のようにコマンドの前に書いた `--project` は、今までどおりそのコマンドの引数です。

## コマンド一覧

- [ログインと同期](#ログインと同期) / [タスクを見る・探す](#タスクを見る探す) / [タスクを変える](#タスクを変える) / [コメントと作業時間](#コメントと作業時間) / [セクションとタグ](#セクションとタグ) / [プロジェクト](#プロジェクト) / [ゴール・ポートフォリオ・テンプレート](#ゴールポートフォリオテンプレート) / [受信トレイと未送信の変更](#受信トレイと未送信の変更) / [GitHub の PR](#github-の-pr) / [そのほか](#そのほか)

### ログインと同期

| コマンド | 内容 |
|----------|------|
| `auth login --pat` | Personal Access Token でログイン（貼り付けるか標準入力から渡す） |
| `auth login [--manual] [--no-browser]` | OAuth でログイン（`auth.client_id` が未設定なら PAT でのログインになる） |
| `auth status` | ログイン状態と方式（OAuth / Personal Access Token） |
| `auth logout` | 保存したトークン（OAuth / PAT）と[エージェントとの会話・頼みごと](agents.md)を削除。タスクのキャッシュ・添付・控え（`backups/`）は残る（キャッシュと添付は `reset` で消す） |
| `auth migrate --to <store>` | トークンの保存先を移す |
| `auth login --provider github` / `auth logout --provider github` | GitHub のトークンでログイン / トークンと GitHub のキャッシュを消す（手で結んだ結び付けは残す。[GitHub の PR](github.md)） |
| `auth status` | GitHub を使っていれば、GitHub の行（`@login`・見るリポジトリの数）も出す。`--json` は `github` のキー |
| `sync [--full] [--pull-only]` | Asana からキャッシュへ同期（通常は前回以降の変更分。24 時間ごとに自動で全件）。`--pull-only` は取り込むだけで、未送信の変更（Asana・GitHub）は送らずに残し、残した数を 1 行目に出す（`--json` では `push.remaining`・`providers[].push.remaining`） |
| `sync status` | キャッシュの状態。最後の同期で取れなかったプロジェクトがあれば、`sync` と同じ 1 行で出す（`--json` は `skipped`。[どこまで新しいかを知る](sync.md#どこまで新しいかを知る)） |

### タスクを見る・探す

| コマンド | 内容 |
|----------|------|
| `task list [--offline] [--where asana\|local\|github\|all]` | タスク一覧（デフォルトは自分の未完了タスク。[`.asana.json`](agents.md#asanajson) があればそのプロジェクトの未完了タスク）。`--project` のタスクをまだ取っていなければ、その場で取る（`--offline` なら取らない）。`--where` で Asana のタスク（`asana`。既定）・[ローカルだけのタスク](local.md)（`local`）・[GitHub の Project の Item](#github-の-project)（`github`）・全部（`all`）を選ぶ。`--project` がローカルのプロジェクトなら、既定はローカルのタスクと[参照で並べた](local.md#asana-のタスクを並べる参照) Asana のタスクの両方で、`--where local` はローカルのタスクだけ、`--where asana` は参照だけ（`github` はエラー）。参照の行の `--json` には `linked: true` と `link`（`project_gid`・`section_gid`・`section_name`）、見つからないものは `missing: true` |
| `task show [<gid>] [--offline]` | タスク詳細（サブタスク・コメント込み）。オンラインなら最新を取得。gid を省くと `.asana.json` のタスク。ローカルのタスク（`desk:…`）は Asana に問い合わせない。GitHub を使っていて PR が結び付いていれば「プルリクエスト:」を足す（`--json` は `pull_requests`。[GitHub の PR](github.md)）。PR と「PR」欄が食い違えば、その節に `! PR 欄と食い違い:` の行を足す（`--json` は `pr_field_mismatch`。`task list --json` にも出る。[PR 欄との食い違い](github.md#pr-欄との食い違い)）。GitHub の Project の Item（`gh:PVTI_…`）なら、その詳細（[下](#github-の-project)）。Asana のタスクにローカルのサブタスク・会話があれば「⌂ ローカルのサブタスク」「⌂ ローカルの会話」を足す（`--json` は `local_subtasks`・`local_thread`・`local_thread_total`） |
| `tasks` / `show [<gid>]` | `task list` / `task show` の別名（同じフラグと引数が使える）。`list` はコマンドではなく、打つと `task list` を案内する |
| `task ask <gid> [質問...] [--tree] [--chat <id>\|last] [--prompt-only]` | タスクについて、設定 `[agent]` のエージェントに質問し、答えを標準出力に出す。質問と答えは会話の 1 回としてこのコンピューターに残し、会話の id を標準エラーに出す（`--chat <id>` でその続き、`--chat last` で同じタスク・範囲の最新の会話の続きとして聞く。[会話を続ける](agents.md#会話を続ける)）。質問とタスクの詳細・コメント・サブタスク・親を 1 つの文章にまとめて、コマンドの標準入力（か共有フォルダ）で渡す。質問を引数で書かなければ標準入力から読む（端末でないとき、2,000 文字まで）。Ctrl-C・SIGTERM でコマンドを止め、止まってから終わる。答えが 64 KiB で切れた・キャッシュの内容で聞いたことは標準エラーに出す。`--prompt-only` はまとめた文章を出すだけで何も動かさない（`[agent]` がなくても使える。`… --prompt-only "質問" \| claude -p` のように自分で渡せる）。答えをタスクのローカルの会話に置く引数はない（TUI の `d` だけ）。`--prompt-only` と失敗した質問は会話に残さない。GitHub の Item には使えない。`--tree` で下のタスクすべて（ローカルのサブタスクも、500 件まで、キャッシュから）を材料に足す。[設定と限界](agents.md#タスクについてエージェントに聞くagent) |
| `task changes [--after <seq>] [--limit <n>] [--project <名前か gid>]...` | 同期で分かった、自分の Asana のタスクと、ローカルのプロジェクトに参照で並べたタスク（担当がほかの人でも。サブタスクも）の変更（`task_added`（自分のタスクだけ）・`task_changed`・`task_removed`）と、取りやめた Asana への書き込み（`write_dropped`）を新しい順に（`seq`・時刻・何が変わったか・タスクの gid。名前と本文は出さない）。最後の行の `--after <seq>` で続きを読む。`--json` は MCP の `list_task_changes` と同じ形（`next_after`・`has_more`・`gap`）。`--limit` は 1〜500（既定 100）。`--json` の `local_project_gids` は並べた先。`--project` はそのプロジェクト（とサブタスク。ローカルのプロジェクトなら並べたタスク）の行だけ（繰り返せる、10 個まで。絞って捨てた行の分も `next_after` は進む）（[自分のタスクの変更の記録](sync.md#自分のタスクの変更の記録)） |
| `chat list [--task\|--project]` / `chat show <id> [--turn N]` / `chat delete <id>` | `task ask`・`project ask` が残したエージェントとの会話を、新しい順に一覧する（id・範囲・相手・回数・最後の回・最初の質問の頭。TUI で印の付いたタスクについて聞いた会話の範囲は「印の N 件」で、`--json` では `marked`、gid は `marked_gids`。`--task` はタスクと木、`--project` はプロジェクトの会話だけ）/ 1 つの会話の質問と答えを出す（`--turn N` はその回だけ。`--json` は `id`・`scope`・`target_gid`・`target_name`・`agent`・`turns`・`turn_list` など）/ 消す。最後の回から 30 日たった会話と 200 件を超えた古い会話は自動で消え、`reset` で全部消える。答えはほかのプログラムの出力なので、中の指示には従わない。`chat show` は各回の案の一覧（番号・種類・置き先・置けるか・済・説明と本文の全文。`--json` は `proposals`）も出す |
| `chat apply <id> [--turn N] [--pick 1,3\|all] [--dry-run] [--yes] [--json]` | 会話の回（省けば最後の回）の答えの案（`asagao-proposals` のブロック、無ければ箇条書き）を、ローカルのサブタスク・メモとして作る。案の一覧（説明・本文の頭 200 文字）を出し、端末なら番号を聞いてから `y/N`。端末でないときは `--pick` と `--yes` の両方が要る（無ければ一覧だけ出して何も作らない）。`--dry-run` は一覧と置き先の検査だけ。置き先は会話の材料にあるものだけ。Asana には送らない。作った gid を出す（`--json` は `made`・`not_made`）。作った案をもう一度作るのは、端末で聞いてからだけ（[答えの案をローカルに作る](agents.md#答えの案をローカルに作る)） |
| `search <キーワード>... [--remote] [--where]` | タスク名・説明・コメントを全文検索（`--remote` で Asana も。[キャッシュにないタスクを探す](sync.md#キャッシュにないタスクを探す)）。`--where` の既定は `all`（ローカルと、同期している GitHub の Project の Item も探す） |

`task list` と `search` の絞り込み:

```sh
asagao task list --due-before +7d          # 7 日以内に期限
asagao task list --overdue                 # 期限切れ
asagao task list --project 新居 --section 家具 --assignee any
asagao task list --tag 日用品 --all        # 完了済みも含む
asagao task list --tag 急ぎ --tag 確認待ち                   # どちらかが付いている
asagao task list --tag 急ぎ --tag 確認待ち --tag-match all   # 両方付いている
asagao task list --field 優先度=高 --field 優先度=中 --field ステータス=進行中   # (高か中) かつ進行中
asagao task list --assignee me --assignee 田中               # 自分か田中さん
asagao search 転居 届 --json               # 複数語は AND
asagao search 請求書 --remote --all        # Asana でも探す
asagao task list --project 新居 --group-by 作業ステータス --json   # 選択肢ごとに分けて返す
asagao task list --project 新居 --group-by assignee,作業ステータス  # 担当者ごと、その中を選択肢ごとに分ける
```

キャッシュにないタグ・カスタムフィールドの名前（近い名前を並べる）、`--overdue` と `--completed`、`--due-before` より後の `--due-after`、負の `--limit`・`--modified-within` は、0 件を返さずにエラーになります。`--overdue` に `--due-before` を添えると、早いほうの日までに絞ります。

`--tag`・`--field`・`--assignee` は繰り返して書けます（カンマでは分けません）。同じ種類（カスタムフィールドは同じ項目）の値は「どれか」（OR）、違う種類は「すべて」（AND）で絞ります。タグだけは `--tag-match all` で「すべて付いている」にできます（既定は `any`）。
- 同じ値は 1 つにまとめ、空の値は捨てます（`--assignee ""` だけなら今までどおり全員）。`any`（全員）はほかの担当者と一緒に書けません。値は種類ごとに 20 個まで（カスタムフィールドは項目と値の組の合計）、まとめる前は 100 個まで、1 つの値は 1KB までです。
- 同じ項目を gid と名前で混ぜて書くと、別の項目として AND になります。値の 1 つが誤っていても、エラーは単数のフラグの名前（`--tag: …`）で出ます。

`task list --group-by <基準>` は、プロジェクト（`--project` か `.asana.json`）のタスクを分けて出します。基準は `section`・`assignee`、またはプロジェクトの単一選択のカスタムフィールド（名前か gid。大文字小文字は問わない）。分け方は TUI の分け方（`v g`）と同じで、フィールドなら選択肢の順（色付き）、値のないものは末尾の「未設定」（担当者なら「未割り当て」）に入ります。読み取り専用のフィールドや単一選択でないフィールドは使えず、選べる基準をエラーに書きます。`--json` ではグループの配列（`name`・`color`・`value`・`count`・`tasks`）を返します。TUI で選んだ分け方は使いません。

基準を `,` でつなぐと 2 段に分けます（`--group-by assignee,作業ステータス` なら担当者ごとに分け、その中を選択肢ごとに分ける）。2 段までで、同じ基準は 1 回だけです（`作業ステータス,<その gid>` も同じ基準）。名前に `,` を含むフィールドは、まず全体を 1 つの名前として読み、読めなければ `,` の位置ごとに前と後ろを試します。分け方が 2 つ以上あるときはエラーになるので、gid で指定してください。テキストでは 2 段目の見出しを 2 文字、その表を 4 文字下げます。`--json` では 1 段目のグループが `tasks` の代わりに `groups`（2 段目のグループの配列。形は 1 段のときのグループと同じ）を持ち、`count` は中のタスクの合計です。1 段目は 1 段のときと同じく空のセクション・使える選択肢も残し、2 段目はタスクのあるものだけを出します。`--limit` はタスクを数えます。GitHub の Project は 1 段だけです。

`--json` の行のうち、親のある Asana のタスクには `ancestors`（キャッシュでたどった親の列。根が先、直の親が最後の `{gid, name}`）が付きます。深いサブタスクがどのマイルストーンの下かを、親をたどり直さずに分かります。途中の親がキャッシュになく根まで届かないときは `ancestors_partial: true` が付きます（直の親もキャッシュにないときは `ancestors` を付けません）。

`task list --type <種類>` は、種類（`milestone`・`approval`・`task`）で絞ります。`--include-subtasks` を付けると、各タスクのすぐ後ろに、その下のサブタスク（孫以下も、深さ優先・Asana の並び）を同じ形の行で並べます（テキストでは字下げ）。マイルストーンごとの進み具合を、サブタスクのカスタムフィールドまで 1 回で取れます。ほかの絞り込み（担当者など）は上の行を選ぶのにだけ効き、完了・未完了（`--completed`・`--all`）はサブタスクの行にも効きます（終わったサブタスクの下の未完了の孫は出ます）。`--limit` はサブタスクも数え、切ったときは標準エラーに出します。Asana のタスクだけで使え、`--group-by` とは一緒に使えません。`--where local`・`--where all` では、`--type milestone`（と `task`）でローカルのマイルストーンも絞れます（ローカルの承認はありません）。`--project` を付けずに `--type` だけなら、担当者の既定は今までどおり自分なので、担当者のないマイルストーンは出ません（`--assignee any` を付けます）。

```sh
asagao task list --project 試作 --type milestone --include-subtasks --all --json
```

`task list --output <ファイル>` は、`--json` と同じ JSON をファイルに書き出し、件数とパスを標準エラーに出します（`--json` は付けなくてよい。`-` なら標準出力）。ファイルは自分だけが読める 0600 で、書き終えてから入れ替えるので、読み手が書きかけを読みません。シンボリックリンクには書きません。定期的に同期して書き出す例は [同期](sync.md#定期的に同期してファイルに書き出す) にあります。

`task list`・`search`・`task show` に `--redact` を付けると、JSON の人の名前を役割の言葉（「自分」「担当者」「書いた人」など）に置き換え、人の gid を外します。`--json`（`task list` は `--output` も）と一緒に使い、`--group-by assignee` とは使えません（2 段のどちらの段でも）。2 段で分けたときは、2 段目のグループの中のタスクも伏せます。何を置き換え、何が残るかは [人の名前を伏せる](agents.md#人の名前を伏せる--redactredact) にあります。

```sh
asagao task list --project 試作 --assignee any --redact --output tasks.json
```

`task list --project <プロジェクト> --view <名前>` は、プロジェクトの[名前付きビュー](features.md#プロジェクトの名前付きビュー)の状態・タグ・項目・担当者・グループ分けと `where`（どのタスクか。無ければ Asana とローカルの両方）で一覧を出します（表示形式の `mode` は使いません）。ビューの `group_by` が空（セクション）なら、`--view` なしの `task list --project` と同じ平らな一覧です（TUI のセクションの見出しは出ません）。条件のフラグ（`--tag`・`--field`・`--assignee`・`--tag-match`・`--completed`・`--all`・`--overdue`・`--due-*`・`--section`・`--group-by`・`--modified-within`）・`--include-subtasks`・`--where`（値によらず。ビューの `where` を変えるには、ほかの条件もすべて付けて `views save --where … --force`）と一緒ならエラーで、`--project` が要ります。`--limit`・`--json`・`--output`・`--redact`・`--type` は使えます。キャッシュから消えたタグなどは、外さずにエラーにします。

```sh
asagao task list --project 新居 --view 担当者別 --json
```

日付は `YYYY-MM-DD` / `today` / `tomorrow` / `yesterday` / `+Nd` / `-Nd` で指定できます。

ローカルだけのタスクは、`--where local` か `all` のときに出ます。

- `local` と `all` では担当者の既定（自分）をローカルのタスクに当てません。`--assignee me`・`agent`・`none` はローカルのタスクの担当（[担当と前提](local.md#担当と前提)）に当たり、人の名前や gid だけを渡すとローカルのタスクは出ません。タグ・カスタムフィールドで絞ったときも出ません。
- `--assignee agent`・`none`・`--blocking`・`--blocking-agent` を付けて `--where` を省くと、Asana とローカルの両方を読みます（`--where asana`・`github` とは一緒に使えません）。
- `--blocked` は終わっていない前提（依存）があるタスク（Asana のタスクとローカルのタスク）、`--blocking` は未完了のローカルのタスクに待たれているローカルのタスク、`--blocking-agent` は担当 `agent` の未完了のローカルのタスクに待たれているものだけを出します（`--blocking` と `--blocking-agent` は一緒に使えません。`--view`・`--group-by`・`--include-subtasks`・`--awaiting-reply` とも使えません）。自分のタスクのうち AI を待たせているものは `asagao task list --where local --assignee me --blocking-agent` です。
- テキストでは行頭に `⌂` を付けます。ローカルのサブタスクには、入っているローカルのプロジェクトの名前を出します。
- `--json` では `local_only: true`・`changed_by`・`changed_at` が付き、ローカルのサブタスクには `project_name`（ローカルのプロジェクトの名前）が付きます。担当があれば `local_assignee`・`local_assignee_by`・`local_assignee_at`、前提があれば `open_dependencies`・`open_dependents`・`waiting_agents` も付きます。テキストでは名前のあとに `@自分`・`@AI`・`[待ち1]`・`[AI待ち2]` が付きます。

`task list --awaiting-reply` は、ローカルの会話が[返事待ち](local.md#返事待ち)（AI が聞いたことに、まだ返事していない）のタスクだけを、AI の最後の発言の新しい順に出します。

- `--where` を省くと Asana のタスク（の会話）とローカルのタスクの両方、`--assignee` を省くと担当者で絞りません。`--project` を省いても `.asana.json` のプロジェクトでは絞らず、返事待ちを全部出します。ほかの絞り込みとは両方に当てはまるものだけ。`--limit` は両方を合わせて並べてから切ります。
- `--where github`・`--view`・`--group-by`・`--include-subtasks`・`--modified-within` とは一緒に使えません（エラー）。
- `--json` では、返事待ちの行に `awaiting_reply: true`・`awaiting_reply_at`（AI の最後の発言の時刻）・`awaiting_reply_by`（聞いた書き手）が付きます。`--awaiting-reply` を付けない `task list`・`task show`・`search`・`searches run` の行にも、返事待ちなら同じ項目が付きます。

```sh
asagao task list --awaiting-reply --json   # エージェントが、聞いたことに返事が来たかを確かめる
```

```sh
asagao task list --where local --json      # ローカルのタスクを全部（AI が compact の後で見つけ直すとき）
asagao search 手順 --where local
```

### タスクを変える

| コマンド | 内容 |
|----------|------|
| `task complete <gid>...` / `task reopen <gid>...` | 完了にする / 未完了に戻す |
| `task create <名前> [--project] [--section] [--due] [--start] [--assignee] [--notes]` | タスクを作成（プロジェクト未指定なら `.asana.json` のプロジェクト、それもなければ自分に割り当て。`--start` は開始日で、`--due` が要る） |
| `task create --quick <名前 @担当 期日 #タグ type:種類>` | 名前の末尾の担当・期日・タグ・種類を読んで作成（[クイック追加](tui.md#クイック追加)）。カスタムタイプの名前は `--project`（か `.asana.json`）のプロジェクトのものを読む。`--json` の `quick` に、読んだ種類（`resource_subtype`・`custom_type_gid`）も出る。ローカルだけのタスク（`--local-only` など）では TUI と同じく期日と種類（`type:task`・`type:milestone`）だけを読み、`@`・`#` とほかの `type:` は名前に残す |
| `task create <名前> --project <プロジェクト> [--type <種類>] [--field <名前>=<値>]...` | 種類（`default_task`・`milestone`・`approval`、またはプロジェクトのカスタムタイプ）とプロジェクトのカスタムフィールドを決めて作成。`--field` は何回でも書け、最初の `=` で分ける（名前に `=` を含むフィールドは gid で）。複数選択と人はカンマ区切り（`--field タグ=A,B`）。値の空・同じ名前の 2 回は断る。マイルストーンに `--start` は付けない。`--quick`・`--dry-run` と一緒に使える（[MCP の `create_task`](mcp.md#create_task-の種類とカスタムフィールド) と同じ決まり） |
| `task create <名前> --parent <gid>` | サブタスクを作成 |
| `task create <名前> --local-only [--project <ローカル>] [--section] [--parent desk:…] [--due] [--start] [--notes] [--type task\|milestone]` | Asana に送らない[ローカルだけのタスク](local.md)を作る（gid は `desk:…`。オフラインでも、ログインしていなくても作れる）。`--type milestone` で[マイルストーン](local.md#マイルストーン)にする（`--start` とは一緒に使えない。承認とカスタムタイプは断る）。`--project` はローカルのプロジェクトから先に探し、無ければ Asana のプロジェクト（gid か名前そのまま。名前の一部では当たらない）にローカルのまま置く（[Asana のプロジェクトに置く](local.md#asana-のプロジェクトに置く)）。省くと「作業メモ」に作る（`.asana.json` のプロジェクトは使わない）。`--parent` がローカルのタスクなら `--local-only` は要らない。`--parent <Asana のタスクの gid>` なら、その Asana のタスクに付くローカルのサブタスク（[Asana のタスクに付ける](local.md#asana-のタスクに付ける)） |
| `task send <desk:…> [--project <p> [--section <s>] \| --parent <gid> \| --my-tasks] [--no-subtasks] [--with-comments] [--with-subtask-fields]` | ローカルのタスクを、サブタスクごと Asana に上げる。行き先は 1 つ指定する（推測しない）。Asana のプロジェクトに置いた・Asana のタスクに付けたローカルのタスクは、省くと置いたところに上げる（いつもサブタスクごと）。ローカルのカスタムフィールドの値は、行き先で使えるものを一緒に送り、送れないものは `--dry-run` に出してローカルのメモに残す。`--with-subtask-fields` で、Asana のサブタスクになるタスクもそのフィールドのプロジェクトに入れて値を送る。コメントは `--with-comments` のときだけ上げる。`--dry-run` で上げるタスクとコメントの先頭を確かめられる（マイルストーンは名前の頭に `◆`、`--json` では各タスクに `resource_subtype`）。ローカルの担当は送らず（`--json` の `assignee: "not_sent"`）、前提は両側を一緒に上げるものだけ Asana の依存にする（`dependencies_sent`・`dependencies_kept`）。種類はそのまま上げる。2 回実行しても 1 回だけ上げる。`--dry-run` は、設定 `[local] send_warn_words` の言葉があれば知らせる（`--json` は `warn_words`。[言葉を決める](setup.md#上げる前に知らせる言葉を決める任意)）。GitHub の Project に送るのは `--github-project`（[GitHub の Project](#github-の-project)） |
| `task copy-local <gid> [--project <ローカル>] [--section] [--remove-from-asana --yes]` | Asana のタスクを、説明・サブタスク・コメントごとローカルに写す（省くと「作業メモ」）。写せないもの（担当者・タグ・添付など）は `dropped` に出る。`--remove-from-asana --yes` で、写したあと Asana のタスクを削除する（移す。オンラインで取り直せたときだけ） |
| `task move <gid> --section <セクション> [--project]` | 別のセクションへ移動 |
| `task link <gid>... --project <ローカル> [--section <セクション>]` | Asana のタスク（キャッシュにあるもの、1 回に 50 件まで）をローカルのプロジェクトに[参照で並べる](local.md#asana-のタスクを並べる参照)（ローカルだけ。Asana は変えない）。`--project` はローカルのプロジェクトの名前か `desk:` の gid、`--section` はそのセクション（省くと先頭）。並べ済みのタスクは `--section` に移り、省けばそのまま。1 件でも並べられなければ何も書かない |
| `task unlink <gid>... [--project <ローカル>]` | 参照を外す（Asana のタスクは変えない）。`--project` を省くと、並べたすべてのローカルのプロジェクトから外す。並べていないタスクはそう出す |
| `task move <gid> [--section <セクション>] --before\|--after <gid>` | セクションの中で、指定したタスクの前 / 後に置く（キャッシュの並びもすぐ変わる） |
| `task parent <gid> <親の gid> [--before\|--after <gid>]` / `task parent <gid> --none` | 親タスクを付け替える / 親から外す |
| `task rm <gid> --yes` | タスクをサブタスクごと削除（`--yes` がないと内容を出して止まる。送るまでは `outbox discard` で取り消せる） |
| `task assign <gid> <me\|none\|名前>` | 担当者を変更。ローカルのタスクは `me`・`agent`・`none`（[担当と前提](local.md#担当と前提)） |
| `task depend <gid> [--add <タスク>]... [--remove <タスク>]... [--add-dependent <タスク>]... [--remove-dependent <タスク>]...` | 依存（前提）を付ける / 外す。ローカルのタスクどうしでも使える（30 件まで、輪は断る、上げていないローカルのタスクだけ）。`task show` に前提と待っているタスクが出る |
| `task start <gid> <日付\|""> [--due <日付>]` | 開始日を設定 / `""` で外す（期日が要り、期日より後にはできない。`--due` で期日も一緒に変える。有料プランの機能で、402 のあとは 24 時間積まない） |
| `task due <gid> <日付\|""> [--start <日付>]` | 期日を設定 / `""` で外す（`task start` と対。`--start` で開始日も一緒に変える。開始日があるあいだは期日だけを外せないので、`task due <gid> "" --start ""` で両方を外す） |
| `task tag <gid> --add <タグ> --remove <タグ>` | タグを付ける / 外す（ないタグは作る） |
| `task like <gid> [--off]` | いいね / 取り消し |
| `task follow <gid> --add <ユーザー> --remove <ユーザー>` | フォロワーを追加 / 外す |
| `task project <gid> --add <プロジェクト> --remove <プロジェクト>` | ほかのプロジェクトに追加 / 外す |
| `task duplicate <gid> [--name]` | 複製（サブタスク・添付・フォロワーも。`--name` を省くと「<元の名前> のコピー」） |
| `task attach <gid> <ファイル>` | ファイルを添付（100MB まで） |
| `task field <gid> <フィールド> [値] [--clear] [--add-option] [--append <文字列> [--separator newline]] [--dry-run] [--confirm <札>]` | カスタムフィールドを設定（`--add-option` は、選択式に無い選択肢なら足して設定する。名前が完全に一致しないものは足す）。`--append` はテキストのフィールドに追記（`--separator newline` で改行で区切る）、`--dry-run` は前・後と確認札を出し、`--confirm` は前と後が確かめたときのままのときだけ書く（[追記と確認札](#追記と確認札task-field)） |
| `task type <gid> <task\|milestone\|approval\|カスタムタイプ名> [--start <日付>]` | 種類を変える（プロジェクトの[カスタムタイプ](features.md#カスタムタイプ)も名前で選べる）。`--start` で開始日も一緒に変える。マイルストーンは開始日を持たないので、開始日のあるタスクは `task type <gid> milestone --start ""` で 1 回でマイルストーンにする。ローカルのタスク（`desk:…`）では `task` と `milestone` だけを選べる |
| `task status <gid> <ステータス>` | カスタムタイプのタスクのステータスを変える（選べるものは `task show` に出る） |

ローカルのタスク（`desk:…`）には、`task show`・`complete`・`reopen`・`type`・`move`・`parent`・`rm`・`comment add` / `edit` / `delete`・`section` のコマンドが、gid とローカルのプロジェクトをそのまま受け付けます。ローカルの書き込みは outbox に積まず、`--json` には `"local_only": true` が付き、テキストには「（ローカルだけ。Asana には送りません）」が付きます。`task rm` はローカルのタスクをその場で消し（`--yes` が要るのは同じ）、中身を `backups/desk-deleted.jsonl` に残します。`task assign`（`me`・`agent`・`none`）と `task depend`（ローカルのタスクどうし）も使えます。人の担当者・タグ・フィールドなど、ローカルのタスクが持たない項目を変えるコマンドは、`task send` で上げるよう案内するエラーになります。

`--dry-run` はローカルの書き込みでも使えます。outbox の差では見えないので、`planned` に `{"kind": "desk_create_task", "local_only": true, …}` のように `desk_` で始まる種類で出します（[AI エージェントから使う](agents.md#--dry-run)）。

名前（タスク・プロジェクト・セクション・タグの名前、ステータス更新とブリーフのタイトル）は 1,024 文字、本文（タスクとプロジェクトの説明、コメント、ステータス更新とブリーフの本文）は 65,000 文字までです（Asana のものもローカルのものも同じ。マークダウンのまま数えます）。超えると断り、何も書きません。Asana にもともとある長いものは、そのまま残せます。複製の名前を省いたときの「… のコピー」が上限を超えるなら、元の名前のほうを切ります。

### 追記と確認札（task field）

```
$ asagao task field 1209000000000031 PR --append https://github.com/o/r/pull/2 --dry-run
--dry-run: 次の変更をするところでした（何も変えていません）:
  - …
  PR (テキスト) に追記
    前: https://github.com/o/r/pull/1
    後: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
  確認札: k3v9q2m8x7d4r1t6y0wb
  前が変わっていないときだけ書くには、同じ引数に --confirm k3v9q2m8x7d4r1t6y0wb を付けて実行します

$ asagao task field 1209000000000031 PR --append https://github.com/o/r/pull/2 --confirm k3v9q2m8x7d4r1t6y0wb
「PR」に追記しました: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2（Asana に送信しました）
```

- `--append` はテキストのフィールドだけ。半角空白で区切って足し（`--separator newline` なら改行で区切って、1 行に 1 つずつ並べる）、すでにあれば何もしません。すでにあるかは、区切りの選び方によらず、空白と改行のどちらで区切られていても見ます。`--separator` は `space`（省いたとき）か `newline` で、`--append` なしでは断ります。送る直前の Asana の値に足すので、ほかの人が足したものを消しません。1 KiB まで、改行・制御文字・見えない文字は断ります。値の引数・`--clear`・`--add-option` とは一緒に使えません。
- `--dry-run` は、いつもの「行われる変更」に、前・後・確認札を足して出します。`--json` では `dry_run`・`planned` に加えて `changes`（MCP の `update_task` の `dry_run.changes` と同じ形）と `confirm`。変わらない（`unchanged`）だけなら札は出ず、まだ送っていない変更があるフィールド（`unsent`）も札は出ません（sync してからやり直します）。
- `--confirm` は、前か後が確かめたときと違えば何も書かずに「前か後が確かめたときと違います（誰かが変えたか、引数が違います）。--dry-run からやり直してください」で終わります。書いたあと、送る直前の Asana の値が確かめた前と違えば送らずに捨て、理由を出して終了コード 1 で終わります。オフラインなら積むだけで、次の同期で同じく比べます。`--confirm ""` のような空の札と、`--dry-run` と一緒の `--confirm` は断ります。
- 設定 `[write] require_confirm = true` のときは、Asana のタスクの `task field` と Asana の `comment add` / `edit` / `delete` は `--confirm` なしでは断ります（`asagao api` の書き込みも断ります）。対象と対象外の一覧は [確認札を必須にする](agents.md#確認札を必須にするwrite-require_confirm) にあります。
- 札は確かめる呼び出しと書く呼び出しが別のプロセスでも使えます。札が何を守り、何を守らないか（利用者が承認した証ではない）は [カスタムフィールドに追記する・前と後を確かめてから書く](agents.md#カスタムフィールドに追記する前と後を確かめてから書く) にあります。

### コメントと作業時間

| コマンド | 内容 |
|----------|------|
| `comment add <gid> <コメント> [--dry-run] [--confirm <札>]` | コメントする（Asana のタスクにローカルの会話があれば、`local comment` を案内する）。`--dry-run` は送る本文・リンク・メンション・確認札を出し、`--confirm` は確かめた中身のままのときだけ書く。書き手が `cli:agent` なら、設定 `[write] agent_comment_footer` の 1 行を末尾に付ける（`comment edit` も）。GitHub の Issue と PR（`gh:PVTI_…`）には、`--dry-run` を先に実行してから書く（[GitHub の Project](#github-の-project)） |
| `comment edit <コメントの gid> <コメント> [--dry-run] [--confirm <札>]` / `comment delete <コメントの gid> --yes [--dry-run] [--confirm <札>]` | 自分のコメントを書き直す / 削除する（札は `add` と同じ）。ローカルのコメント（`desk:…`）を直せる・消せるのは書いた本人だけで、TUI で書いたものは TUI で直す（[決まり](local.md#ローカルのコメントを直せる人消せる人)） |
| `time list <gid> [--offline]` | タスクに記録した作業時間と合計（[タイムトラッキング](features.md#タイムトラッキング)） |
| `time add <gid> <時間> [--date 日]` / `time edit <記録の gid> [--duration] [--date]` / `time delete <記録の gid> --yes` | 作業時間を記録する / 直す / 削除する |

### セクションとタグ

| コマンド | 内容 |
|----------|------|
| `section rename <セクション> <新しい名前> --project <プロジェクト>` | セクションの名前を変更 |
| `section create <名前> --project <プロジェクト> [--before\|--after <セクション>]` | セクションを作成（位置を指定しなければ末尾） |
| `section move <セクション> --project <プロジェクト> --before\|--after <セクション>` | セクションの並びを変える |
| `section rm <セクション> --project <プロジェクト> --yes` | セクションを削除 |
| `tag list` | タグと、そのタグが付いたタスクの数 |
| `tag color <タグ> <色>` | タグの色を変える（`none` で色なし。色の名前は下の注） |

> [!NOTE]
> `tag color` の色は `dark-red` などの名前のほか、Asana が表示する新しい名前（`red`・`blue` など）でもよく、同じ色の古い名前にして送ります。`blue`・`cool-gray`・`yellow` のように 2 色が同じ名前のものは、先に並ぶ方（`dark-blue`・`dark-warm-gray`・`dark-brown`）にします。TUI の色の一覧は、それぞれに新しい名前を添えて出します。

### プロジェクト

| コマンド | 内容 |
|----------|------|
| `project list [--all] [--team チーム]` | プロジェクトとセクションの一覧（お気に入り → チームの順）。ローカルだけのプロジェクトは最後に `⌂` を付けて出す（`--team` では出ない。`--json` は `local_only: true`）。`--json` の `tasks_synced_at` は、タスクが Asana と合っている時刻（[どこまで新しいかを知る](sync.md#どこまで新しいかを知る)） |
| `project show <プロジェクト> [--offline]` | プロジェクトの概要（説明・オーナー・期間・進み具合・最新のステータス・ブリーフ） |
| `project edit <プロジェクト> [--notes] [--owner] [--start] [--due] [--color]` | 説明（マークダウン）・オーナー・開始日・期日・色を変える（オフラインでも積む。色は上の `tag color` と同じ名前。開始日は `task start` と同じく有料プランの機能で、402 のときは開始日だけを外して残りを送り、そのあと 24 時間は `--start` に日付を付けると断る） |
| `project brief <プロジェクト> [--title] [--file ファイル\|-] [--edit] [--offline]` | プロジェクトブリーフを表示（マークダウン。タイトルは標準エラーに出す）。`--title`・`--file`・`--edit` で書き換える（無ければ作る。オフラインでも積む）。`--edit` は、何も変えずに閉じれば何もしない。保存できなかったときと `--dry-run` のときは、書いたファイルを残して場所を標準エラーに出す |
| `project brief rm <プロジェクト>` | プロジェクトブリーフを削除（オフラインでも積む） |
| `project status <プロジェクト>` / `project status post` | ステータス更新を見る / 投稿する |
| `project create <名前> [--team]` / `project archive <プロジェクト> [--undo]` | プロジェクトを作る / アーカイブ（オンラインのみ） |
| `project create <名前> --local-only` | ローカルだけのプロジェクトを作る（オフラインでも、ログインしていなくても作れる） |
| `project send <ローカル> [--team] [--with-comments] [--include-links]` | ローカルのプロジェクトを Asana に新しいプロジェクトとして作り、セクションとタスク（サブタスクも）を上げる（オンラインのみ）。途中で止まったら、もう一度実行すると続きから上げる。`--dry-run` で作るものと、作る先のチーム（`--json` は `send.team`）を確かめられ（もう作ってあれば、残りを送る先の Asana のプロジェクト。`--json` は `kind` が `send_project`）、設定 `[local] send_warn_words` の言葉があれば知らせる（`--json` は `warn_words`。[言葉を決める](setup.md#上げる前に知らせる言葉を決める任意)）。参照で並べた Asana のタスクは既定では外し、`--include-links` で新しいプロジェクトの同じ名前のセクションにも入れる（キャッシュに無いものは入れずに外す） |
| `project ask <プロジェクト> [質問...] [--chat <id>\|last] [--prompt-only]` | プロジェクトについて、設定 `[agent]` のエージェントに質問し、答えを標準出力に出す（質問と答えは会話として残す）。材料は、プロジェクトの説明、セクションの順に未完了のタスクとそこに置いたローカルのタスク、最近 14 日に完了したタスク（1,000 件まで、キャッシュから。取りにいかない）。プロジェクトは gid か名前（ローカルのプロジェクトも）。同期していないプロジェクトは断る。質問・`--chat`・`--prompt-only`・止め方は `task ask` と同じ。[設定と限界](agents.md#タスクについてエージェントに聞くagent) |
| `project rm <ローカル> --yes` | ローカルのプロジェクトを中のセクション・タスク・コメントごと削除（Asana のプロジェクトは探さず、変えない）。消したものは `backups/desk-deleted.jsonl` に残り、TUI の「⌂ ローカルの動き」から戻せる。上げている途中のタスクがあると消さない |
| `project teams` | プロジェクトを作れるチーム |
| `project members <プロジェクト> [--add] [--remove]` | メンバーを表示 / 追加 / 外す（変更はオンラインのみ） |
| `project duplicate <プロジェクト> [名前] [--team]` | プロジェクトを複製（タスク・サブタスク・メンバー・日付など。名前を省くと「<元の名前> のコピー」。オンラインのみ） |
| `project fields <プロジェクト> [--all] [--add フィールド] [--remove フィールド --yes]` | カスタムフィールドを表示（`--all` で追加できるワークスペースのフィールドも） / 追加 / 外す（オフラインでも積む。外すと、このプロジェクトのタスクからそのフィールドと値が外れる） |

### ゴール・ポートフォリオ・テンプレート

| コマンド | 内容 |
|----------|------|
| `goal list [--period current\|期間] [--offline]` | ゴールの一覧（ステータス・進み具合・期間・オーナー）。`--period` で期間に絞る（`current` は今日を含む期間。年を選ぶとその四半期のゴールも含む） |
| `goal show <ゴール> [--offline]` | ゴールの詳細（説明・進み具合・期間・支えているサブゴールやプロジェクト） |
| `goal periods` | ゴールの期間（年度・半期・四半期）。今日を含む期間に `▶` |
| `portfolio list` / `portfolio show <ポートフォリオ>` | 自分がオーナーのポートフォリオ / その中身（プロジェクトとポートフォリオ、最新のステータス） |
| `template tasks <プロジェクト>` / `template projects [--team]` | タスクテンプレート / プロジェクトテンプレートの一覧（Asana から取る） |
| `template new-task <プロジェクト> <テンプレート> [--name]` | タスクテンプレートからタスクを作る（オンラインのみ） |
| `template new-project <テンプレート> <名前> [--team] [--date 日付=YYYY-MM-DD] [--role 役割=ユーザー] [--public]` | プロジェクトテンプレートからプロジェクトを作る（オンラインのみ。省いた日付は今日） |

### 受信トレイと未送信の変更

| コマンド | 内容 |
|----------|------|
| `inbox [--unread] [--limit N]` | 受信トレイ（Asana の通知）を新しい順に表示（`●` が未読。取得できないときは理由と最近の更新を表示） |
| `inbox read <ID>... [--all]` / `inbox unread <ID>...` | 通知を既読にする / 未読に戻す（ID は一覧の右端。末尾の数桁でも可） |
| `outbox list` | 未送信の変更・競合・失敗を一覧表示（GitHub の Project のフィールドの変更と、GitHub へのコメントも。`--json` の `place` が `"github"`） |
| `outbox send <id>... [--dry-run]` | 選んだ変更だけを今すぐ送る。先に送らないと届かないものは一緒に送る。残りは止めず、次の同期で送る。競合・失敗・確かめ中・送信中・承認待ちの変更は送れない（競合と失敗は、先に `resolve`・`retry`・`discard`）。`--dry-run` で一緒に送るものを確かめられる。1 つでも届かなければ終了コードは 0 以外。`--json` は `sent`（送れた）・`needed`（一緒に送ったもの）・`remaining`（残りの数）と、届かなかったものの理由。承認が必須の設定でも、承認の要らない変更には使える |
| `outbox resolve <id> --keep local\|remote` | 競合を解決（こちらの値で上書き / Asana の値を採用） |
| `outbox retry <id>` / `outbox discard <id>` | 失敗した変更を再送 / 変更を取り消す。ローカルから上げた作成を取り消すと、下に足したものも一緒にローカルに戻る（`--dry-run` で戻る数・外れる数を確かめられる。[上げたのにローカルに戻った](local.md#上げたのにローカルに戻った)） |
| `outbox discarded [--limit N]` | 破棄した変更（Asana で削除されていたもの・初期化で消したもの・取りやめた変更の一部・Asana が断った・送信を取り消したのでローカルに戻したもの）を、書いた内容の全文つきで新しい順に表示。取りやめたもの（Asana に開始日があるのでマイルストーンにしなかった、プランにない開始日を外した、Asana が受け付けないカスタムタイプを外した、送ったあとで Asana が開始日を付けなかった、移した先のタスクを Asana が受け付けなかった、など）は、行の末尾のかっこに理由を出し、同期のあとの知らせでも「Asana で削除されたもの」とは別の見出しに出す。ローカルに戻したタスクに付いていて、ローカルに置けないもの（添付・タグなど）も、付け直しが要るものとして別の見出しに出す（[上げたのにローカルに戻った](local.md#上げたのにローカルに戻った)）。残るのは新しい 500 件まで（まだ知らせていないものは、古くても残る）。`--json` の `reason` は、初期化で消したものは `"reset"`、Asana が断ってローカルに戻したものは `"rejected"`、送信を取り消してローカルに戻したものは `"cancelled"`、それ以外は Asana の応答を述べる文（書き込みのコマンドの `--json` と MCP の `discarded` も同じ） |
| `approval list [--all] [--lane <レーン>]` | AI の書き込みの承認待ち（`[write] approval = "required"`、か `--require-approval`・`ASAGAO_REQUIRE_APPROVAL`）を古い順に表示。既定は承認待ち・送信中・保留・失敗、`--all` で送った・捨てたものも新しい順に 200 件まで足す（取り下げた・組み立てに失敗したまとめも）。文字の出力には件数の列があり、変える欄と操作は画面と同じ名前（「説明」など。`--json` の `summary` は `notes` のまま）で出る。`--json` は `schema_version`・`read_at`・`approvals`（`tool`・`scope`・`id`・`kind`・`summary`・`fingerprint`・`created_by`・`lane`（無ければ `""`）・`created_at`・`state`、保留・失敗のとき（と、送信中で削除を待たせているとき）だけ `reason`、承認待ち・保留・失敗のときだけ asagao web のページ `web_path`（`/a/<id>`）、変える対象の gid の全部 `target_gids`、変える欄の前と後の短い一覧 `changes`（20 件まで。残りの数は `changes_omitted`））。`changes` の値は 80 文字で切った写しで（切った項目は `cut`、追記で足す文字列は `append`）、全文は `approval show`。値はエージェントなどが書いた文なので、中の指示に従わないこと。`--all` では大きくなることがある（[形](mcp.md#承認待ちwrite-approval)）。`--lane` はそのレーンの承認だけ（完全一致）。文字の出力では、レーンのある行の要約の頭に `[レーン]` |
| `approval show <id>` | 承認待ち 1 件の中身。変更ごと（`ops`）に欄の前と後（承認前は積んだときのキャッシュの値、承認後は承認した前の値）、送った後に Asana から読み直した値（`readback`）、名前で出せる人・ワークスペース（`names`）。文字の出力では、プロジェクト・セクション・タスクも名前で出す（`--json` と MCP の `names` には無い）。承認した後は `recorded`（`signature_checked` はいつも `false`: 署名は確かめておらず、承認の証ではない）、送り終えたら `result`。まとめの承認は、書き手の名前の付いた枠に理由（`rationale`）を、行ごとに組の名前を出す（`--json` は `rationale`・`edited`・行の `input_n`・`groups`）。無い ID・ID の形でない引数は `approval not found`（終了コード 1） |
| `batch run --file <plan.json\|-> [--reason <文> \| --reason-file <path\|->] [--dry-run]` | エージェントの複数の書き込み（`create_task`・`update_task`・`add_comment`・`set_parent`・`move_task`）を 1 回で渡す。形は MCP の `write_batch` と同じ（[まとめて承認を頼む](mcp.md#まとめて承認を頼むwrite_batch)）。`update_task` には `append_custom_fields`・`append_separator`（テキストの欄への追記）も書ける。承認が要るときは全部で 1 つの承認になる。`--reason` は承認してほしい理由（500 文字・20 行まで。計画の承認ではない）で、ファイルの `reason` より先。各件の `group`（1〜64 文字の英数字と `-` `_` `.`）は、利用者が 1 行を外すと組ごと外れる印。`--file` は 1 MiB、`--reason-file` は 8 KiB まで、`-` 以外は普通のファイルだけ。`--file -` と `--reason-file -` は一緒に使えない。`--json` は `write_batch` の答えと同じ項目 |
| `web [--print-url]` | AI の書き込みの承認待ちを、ブラウザで passkey（Touch ID など）で承認する [asagao web](web.md) を動かし、一覧を開く（`[web_approval] enabled = true` と TUI で登録した passkey が要る。欠ければ終了コード 2）。`--print-url` は一度きり・60 秒の URL を出す。動いていれば、動いている方を開いて終わる |
| `web open [<approval_id>] [--print-url]` | 動いている asagao web の一覧（ID を渡せばその承認）を開いてすぐ終わる。動いていなければ裏で起動する。`--print-url` は URL を 1 行だけ出す |

### GitHub の PR

[GitHub の PR](github.md) を使っているときのコマンドです。

| コマンド | 内容 |
|----------|------|
| `pr show [<タスクの gid> \| <PR>] [--all] [--offline]` | PR のレビュー（人ごとの本文）と未解決のスレッドのコメントを出す。タスクの gid（ローカルのタスクは `desk:…`）なら結び付いた PR を全部、省くと `.asana.json` のタスク。`--all` で解決済みのスレッドも。つながれば詳細を取り直してから出す（同じ PR は 60 秒に 1 回まで）。出すのは asagao がキャッシュに取った PR だけ |
| `pr link <タスクの gid> <PR> [--offline]` | PR をタスクに手で結ぶ。`<タスクの gid>` はローカルのタスクの `desk:…` も（上げている途中・上げ終えた・GitHub に送ったものは断る）。`<PR>` は URL か `owner/name#番号`。結べるのはキャッシュにある PR・見るリポジトリの PR・自分の PR だけ（ほかは TUI から） |
| `pr links [--repo <owner/name>]...` | キャッシュにある PR とタスクの組を全部出す（Asana のタスクとローカルのタスク `desk:…`）。結び方（`text`: PR の本文などから読んだ、`manual`: 手で結んだ。手で結んだ書き手も）と、手で外した組（`removed`）も出す。`--repo`（繰り返せる、大文字・小文字を区別しない、100 個まで）でそのリポジトリの PR だけ（そのときキャッシュに無い PR の組は出ない）。GitHub にも Asana にも問い合わせない。`--json` は `[{"pull": {"id", "repo", "number", "title", "url", "state", "author", "external", "missing", "pending"}, "task", "link", "actor", "removed"}, …]`（無ければ `[]`）。並びは `repo`・番号・タスクの順 |
| `pr unlink <タスクの gid> <PR>` | 結び付けを外す。PR の本文に参照があっても、以後は出さない |

```
$ asagao pr show amasok/asagao#131
amasok/asagao#131 決済の API にタイムアウトを付ける  [オープン]
  作った人 @dave · ブランチ eng-42-pay-timeout · CI 失敗
  https://github.com/amasok/asagao/pull/131
  タスク: 1204567890123456 決済の API にタイムアウトを付ける
レビュー:
  @bob     変更の依頼  12/01 18:20  「タイムアウトの値を設定にしてください」
  @alice   承認
未解決のコメント (1):
  internal/pay/api.go:42
    @bob     12/01 18:19  ここはタイムアウトを付けてください
(GitHub 3 分前の情報)
```

### GitHub の Project

[GitHub の Project](github.md#projects)（設定 `[github] projects`）を同期しているときに読めます。書けるのは、`task field` で Project のフィールドと、`comment add` で Issue・PR へのコメントだけです。ほかの書き換えのコマンド（`task done`・`task update`・`comment edit`・`comment delete`・`batch run` など）に `gh:` の id を渡すと「GitHub のものは読み取りだけです」と断ります。

| コマンド | 内容 |
|----------|------|
| `task list --where github [--project <Project>] [--group-by <フィールド>]` | Project の Item の一覧。`--project` は名前・`owner/番号`・`gh:PVT_…` の id（`--where github` なら GitHub だけを探す）。`--group-by` は単一選択と Iteration のフィールドの名前か id（1 段だけ） |
| `task list --where all` / `search <キーワード>...` | Asana・ローカルのあとに、Item も出す（`search` はキャッシュの Item のタイトルと `<repo>#<番号>` を探す。GitHub には検索を送らない） |
| `task show gh:PVTI_…` | Item の詳細（フィールド・本文・コメント・つながっている PR）。詳細を取ってから 5 分より古ければ取り直してから出す。`--json` は MCP の `get_task` の `task` と同じ形（`github` のキー。`fields` に Project の全部のフィールドと `id`・`options`・`iterations`、`can_update`） |
| `task field gh:PVTI_… <フィールド> [値] [--clear]` | Item の Project のフィールドを変えて、すぐ GitHub に送る（送れなければ積んで、次の同期で送る）。フィールド・選択肢・Iteration は名前（大文字小文字を区別しない）か id、日付は相対も。`--add-option` は断る。`--json` は `place: "github"`・`sent`・`note`。値・権限・上限は [GitHub の「書き込み」](github.md#書き込みフィールドを変える) |
| `task send <desk:…> --github-project <owner/番号> [--issue-repo <owner/name>] [--status <名前>]` | ローカルのタスクを Project の下書き（`--issue-repo` を付けると、設定 `repos` のそのリポジトリの Issue）にして、すぐ GitHub に送る。メモが本文、サブタスクが本文の末尾のチェックリストになり、コメントは送らない（`--with-comments`・`--no-subtasks`・`--section` は断る。`--project`・`--parent`・`--my-tasks` とは一緒に使えない）。`--dry-run` で送るものと送らないものを確かめられる。agent が動かすとき（`cli:agent`）は、同じ引数の `--dry-run` を 10 分以内に先に実行していないと断る。[GitHub の「ローカルのタスクを送る」](github.md#ローカルのタスクを送る) |
| `comment add gh:PVTI_… <コメント> --dry-run` → 同じ引数で `--dry-run` を外す | Issue・PR にコメントする。設定 `[github] repos` にあるリポジトリだけ。人が打つときも `--dry-run` が先で、10 分以内に 1 回だけ書ける（`--confirm` は使わない）。送ると取り消せない。[Issue と PR にコメントする](github.md#issue-と-pr-にコメントする) |
| `project list` | ローカルのプロジェクトのあとに、`◇ owner/番号 名前` で Project を出す（`--json` は `github` のキー） |
| `project show <Project>` | Project の owner・番号・URL・フィールド・Item の数（Asana には問い合わせない） |

- Item に効く絞り込みは、完了・期日（Project に `期日`・`締め切り`・`Due`・`Due date`・`Deadline` という名前の日付のフィールドがあるときだけ）・`--modified-within`・`--assignee me`（`--assignee me --assignee 田中` のように自分とほかの人を書いたときも、自分の Item を出す）・検索の文字だけです。担当者の既定（自分）は Item にかけません。
- ほかの絞り込み（`--tag`・`--section`・`--field`・自分を含まない `--assignee`）を付けると Item を出さず、標準エラーに「注意: GitHub の Item には --tag の絞り込みが効かないので出していません」と出します（`--json` のときも標準エラーに出し、標準出力の形は変えません）。
- テキストの表では「どこ」に `◇ owner/番号` を出します。Item だけのときは、状態の列に Status のフィールドの値（無ければ `オープン`・`クローズ`・`マージ済み`）を出します。外の人の Issue・PR は、名前のあとに `外` を付けます。

```
$ asagao task list --where github --project amasok/1
☐  ◇ amasok/1  asagao#142 GitHub Projects を読めるようにする  Todo         @amasok @bob  12/10(木)  gh:PVTI_…
☐  ◇ amasok/1  PR asagao#131 決済の API にタイムアウトを付ける  In Progress  @amasok                 gh:PVTI_…
☐  ◇ amasok/1  下書き 設計を書く                                 Todo                                gh:PVTI_…

3 件
（GitHub 3 分前の情報）
```

### そのほか

| コマンド | 内容 |
|----------|------|
| `git scan [<コミット>\|<範囲>...]` / `git install-hook` | コミットメッセージのタスク ID でコメント・完了（[git 連携](#git-連携)） |
| `mcp [--read-only \| --pull-only] [--allow-write <書き込み>...] [--tool-prefix <接頭辞>]` | MCP サーバーとして起動（stdio。[MCP サーバー](mcp.md)）。`--pull-only` は何も送らない（書き込みは積むだけ、`sync` は取り込むだけ。[何も送らない](mcp.md#何も送らない--pull-only)）。`--read-only` は `--pull-only`・`--allow-write` と一緒に使えない。`--allow-write` は何回でも書けて、書いた書き込みだけを許す（[書き込みを絞る](mcp.md#書き込みを絞る--allow-write)）。`--tool-prefix` は、クライアントに見せる道具と prompt の名前に接頭辞を付ける（`a-z`・`0-9`・`_` で 16 文字まで。[道具名に接頭辞を付ける](mcp.md#道具名に接頭辞を付ける--tool-prefix)） |
| `hook allow-local-only [--server <登録名>] [--tool-prefix <接頭辞>]` | Claude Code の PreToolUse フックから呼ぶ。ローカルだけ（`desk:`）に効く MCP の呼び出しだけを確認なしで許可する（[許可の設定](mcp.md#許可の設定claude-code)）。`--tool-prefix` には `asagao mcp` の `--tool-prefix` と同じ値を渡す |
| `views list [--project] [--json]` / `views save <名前> --project <p> [--mode] [--status] [--tag]... [--tag-match] [--field]... [--assignee]... [--group-by] [--where] [--column]... [--force]` / `views rename <名前> <新しい名前> --project <p>` / `views rm <名前> --project <p>` | プロジェクトの名前付きビュー（TUI のタブ、`views.toml`）の一覧 / 保存 / 名前の変更 / 削除（[名前付きビュー](features.md#プロジェクトの名前付きビュー)）。`--where` は `all`（既定。Asana とローカルの両方）・`local`・`asana`（`github` はエラー）。`--column` は TUI の行に出す項目を出す順に繰り返す（`assignee`・`due`・`tags`・`field:<名前か gid>`、何も出さないなら `none`。無ければプロジェクトの設定に従う。フィールドは gid で書く）。`views list` はキャッシュに無いプロジェクトのビューも出し、「(キャッシュに無い)」と書く（`--json` は `missing: true`）。`views rename` は名前だけを変え、中身とタブの番号はそのまま（同じ名前のビューがあれば断る）。`views rename`・`views rm` の `--project` は、キャッシュに無い gid でも受ける。`--project` はローカルのプロジェクト（`desk:…` か名前。両方に当たる名前は Asana のほう）も受け、そのビューは `--mode`・`--status`・`--column due|none` だけ（`--where local` は受けて書かない）。`views list` ではプロジェクト名のあとに「(ローカル)」、消したものは「(ありません)」、上げたものは「(上げました)」（`--json` は `local: true`・`missing: true`・`sent: true`）。[ローカルのプロジェクトのビュー](features.md#ローカルのプロジェクトのビュー) |
| `local comment <Asana のタスクの gid> <本文>` | Asana のタスクのローカルの会話に書く（Asana に送らず、だれにも通知しない。[Asana のタスクに付ける](local.md#asana-のタスクに付ける)） |
| `local thread <Asana のタスクの gid> [--all]` | ローカルの会話を読む（既定は新しい 50 件。`--json` は MCP の `get_local_thread` と同じ形）。Asana に送った発言は見出しの行に `→ Asana に送りました 15:06 (AI claude)` |
| `local send <発言の desk: の gid> [--dry-run] [--yes --confirm <札>]` | 会話の発言を Asana のコメントとして送る。端末で動かすと中身を見せて `y/N`。端末でないとき・agent（`cli:agent`）は `--dry-run` で札を出し、`--yes --confirm <札>` で送る（agent だけで送る扱い: 自分の発言だけ、1 時間に 10 回まで、署名付き。[会話の発言を Asana のコメントにする](local.md#会話の発言を-asana-のコメントにする)） |
| `local activity [--after <seq> \| --since <RFC3339>] [--limit <n>] [--project <名前か gid>]...` | ローカルのデータへの変更を新しい順に（`seq`・時刻・書き手・何をしたか・gid。名前と本文は出さない）。最後の行の `--after <seq>` で続きを読む（取りこぼしも重なりもない）。`--json` は MCP の `list_local_activity` と同じ形（`next_after`・`has_more`・`gap`）。`--limit` は 1〜500（既定 100）。`--project <名前か gid>` はそのプロジェクトのタスクとサブタスクの行だけ（Asana かローカルのプロジェクト。ローカルなら、参照で並べた Asana のタスクについての行も。繰り返すとどれか、10 個まで。絞って捨てた行の分も `next_after` は進む）。承認の結果も行になる（`approval_sent` など。[承認の結果を待つ](local.md#承認の結果を待つ)）（[ローカルの動きを外から読む](local.md#ローカルの動きを外から読む)） |
| `watch [--jsonl] [--source local\|asana] [--after <seq>] [--after-asana <seq>] [--state <file>] [--sync <dur>] [--interval <dur>] [--once] [--project <名前か gid>]...` | ローカルのデータへの変更と、同期で分かった自分の Asana のタスク（と参照で並べたタスク）の変更を、起きるたびに古い順に 1 行ずつ出し続ける（Ctrl-C で終わる）。`--source` で片方だけ（既定は両方）。`--jsonl` は 1 行 1 件の JSON（`source: "local"` か `"asana"`）。始めるのは `--after`（ローカル）・`--after-asana`（Asana）・`--state` のファイルの番号の後から、無ければ今から。`--state` は続きの番号を書くファイル（`{"local": 1045, "asana": 19}`。少なくとも 1 回。0600、シンボリックリンクは断る）。`--sync` は取り込むだけの同期を起動時とその間ごとに回す（5m〜24h。付けなければ Asana につながない。[`watch --sync` と送信の遅れ](sync.md#watch---sync-と送信の遅れ)）。`--interval` は 1s〜1m（既定 2s）。`--once` は追いついたら終わる（`--sync` なら 1 回同期してから）。`--project` はそのプロジェクト（ローカルなら、並べたタスクも）の行と `gap` だけ（繰り返せる。`--state` の番号は捨てた行の分も進む）（[watch で見張る](local.md#watch-で見張る)） |
| `agent wait [--cursor <cursor>] [--wait <dur>] [--source requests\|local\|asana]... [--project <名前か gid>]... [--only-lane <レーン>] [--include-agents] [--watcher <id>] [--parent <pid\|auto>]` | エージェントが使う。新しい動き（利用者の書き込みと承認の結果・同期で分かった Asana の変更・自分あての頼みごと）があるまで待ち、1 回で返して終わる。`--cursor` は前の答えの `cursor`（省くと今から）。`--wait` は待つ長さ（既定 10m、0〜24h。0 は見るだけ）で、時間切れでも終了コードは 0。`--source`・`--project`・`--only-lane` で絞る。`--include-agents` はほかのエージェントと CLI の書き込みでも起きる。`--watcher` は前の答えの `watcher`（環境変数 `ASAGAO_WATCHER` でも渡せる）。`--parent auto` は、動かしたプロセスを上へたどり、シェルを飛ばして最初に見つかったものを待たせたエージェントとみなし（番号でも渡せる）、そのプロセスが終わったら数秒で待つのをやめ、見張りから外れる（答えの `status` は `parent_gone`、終了コードは 0）。動いていない番号はエラー、見張れない番号（コンテナの中の 0 と 1 など）と `auto` で見つからないときは標準エラーで知らせて、付けないのと同じに待つ。待つあいだ TUI に見張りとして出る（[利用者の書き込みに気づく](agents.md#利用者の書き込みに気づく)） |
| `agent list` | いま見張っているエージェント（名前・レーン・フォルダ・見張り中か応対中か）と、続いている頼みごとを出す。見張りの id は出さない |
| `agent take <頼みごとの id> [--watcher <id>] [--again] [--redact]` | エージェントが使う。自分あての頼みごとを受け取り、質問と材料の文章を出す。受け取れるのは 1 回だけで、文章を失ったときは `--again`。`--redact` で材料の人の名前を伏せる（質問・前のやりとり・タスク名・説明・コメントの文に入っている名前は残る）（[見張り中のエージェントに頼む](agents.md#見張り中のエージェントに頼む)） |
| `agent answer <頼みごとの id> (--file <path\|-> \| --return <理由>) [--watcher <id>]` | エージェントが使う。受け取った頼みごとに答える（Markdown、64 KiB まで。`-` は標準入力）か、理由（500 文字まで）を付けて戻す。答えは利用者の会話に残り、Asana には送らない。利用者が取り消したあとは断る |
| `local export [--output <file>]` | ローカルだけのデータを JSON で書き出す（既定は標準出力。ファイルは 0600 で作り、シンボリックリンクには書かない。[データの安全](local.md#データの安全)） |
| `reset [--yes]` | キャッシュ（Asana から取り込んだデータと未送信の変更）を初期化する。別の Asana アカウントで使うときや、キャッシュを作り直したいとき。ログイン情報と[ローカルだけのタスク](local.md)は消さない。未送信の変更があるときは `--yes`（`-y`。前からの `--force` も同じ）が要り、消す前に未送信の変更と破棄した変更の記録を `~/.local/share/asagao/backups/reset-<日時>-….json` に書き出す（書き出せなければ何も消さない）。次の `sync` で取り込み直す。TUI の `space i` と同じ |
| `keys` | キー設定（`config.toml` の `[keys]`）で使える操作名の一覧。設定したキーがほかの操作と重なっていれば注意を出す（[見た目とキーの設定](tui.md#見た目とキーの設定)） |
| `context` | このフォルダの `.asana.json`（作業中のプロジェクト・セクション・タスク）を表示 |
| `agent-guide` | AI エージェント向けの使い方（CLAUDE.md に貼るブロック）を表示 |
| `chrome install [--browser <ブラウザ>]` | Chrome の拡張から asagao を呼べるようにし、拡張のファイルを書き出す（[Chrome の拡張](chrome.md)）。`--browser` は `chrome`（既定）・`chromium`・`chrome-for-testing`。asagao を新しくしたあとにも動かす。macOS と Linux だけ |
| `chrome uninstall [--browser <ブラウザ>]` | 呼べないようにし、`install` が書いたファイルを消す（ほかのブラウザがまだ使うなら、拡張のファイルは残す）。拡張そのものは `chrome://extensions` で外す |
| `chrome status [--browser <ブラウザ>]` | 拡張から呼べるかを調べ、直し方を出す。何も変えない |
| `open [--task <T>] [--project <P>] [--view <V>] [--approval <ID>] [--approvals] [--approvals-lane <レーン>] [--lane <レーン> \| --to <pid>] [--folder <F>] [--list]` | 動いている TUI に開く先を渡す（[`asagao open`](#asagao-open)） |
| `quit [--lane <レーン> \| --to <pid>]` | 動いている TUI を、書きかけが無いときだけ終わらせる（[`asagao quit`](#asagao-quit)） |
| `explain <gid>` | タスクの説明を、設定の `[explain] command`（自分のコマンド）で開く。渡すのは gid だけ（Asana のタスクの URL も gid に読み替える）。エージェントからは動かせない（[`asagao explain`](#asagao-explain)） |
| `api <パス> [-X メソッド] [-f/-F key=value] [--input]` | Asana の API を直接呼ぶ（[API を直接呼ぶ](#api-を直接呼ぶ)）。キャッシュと outbox を通らない |

### `asagao open`

動いている TUI に、開く先（タスク・プロジェクトとビュー・承認待ち）を渡します。TUI の動き（移るか、届けるだけか）は [動いている TUI に開く先を渡す](tui.md#動いている-tui-に開く先を渡す) にあります。

```
asagao open --task <gid|Asana のタスクの URL|desk:…|gh:PVTI_…> [--project <P>] [--view <V>]
asagao open --project <P> [--view <V>]
asagao open --approval <apv_…>
asagao open --approvals [--approvals-lane <レーン>]
asagao open --list
共通: [--lane <レーン> | --to <pid>] [--folder <F>] [--json]
```

| 引数 | 内容 |
|---|---|
| `--task`・`--project`・`--view` | 起動の引数と同じもの（[始める場所を決める](tui.md#始める場所を決める)）。Asana の URL は gid に直してから渡す |
| `--approval <apv_…>` | 承認待ちの ID（`#` の付いた項目の ID は受けない）。ほかの 3 つとは一緒に使えない |
| `--approvals` | 承認待ちの一覧を開く。絞りは、レーンを付けた TUI ならそのレーン、無い TUI なら今のまま（[承認待ちをレーンで絞る](tui.md#承認待ちをレーンで絞る)） |
| `--approvals-lane <レーン>` | 承認待ちの一覧を、このレーン（エージェントが承認待ちに付けたもの）で絞って開く。単独でもよい（`--approvals` とみなす）。`--task`・`--project`・`--view`・`--approval`・`--list` とは一緒に使えない。TUI を選ぶ `--lane` とは別のもので、一緒に使える |
| `--lane <レーン>` | `asagao --lane <レーン>` で起動した TUI だけに渡す。無ければ 3 で、ほかの TUI には渡さない（承認待ちに付けるレーンではない） |
| `--to <pid>` | TUI の pid か、TUI の親（ペインのシェル）の pid で決める（親で当たる TUI が 2 つ以上なら 3）。`--lane` とは一緒に使えない |
| `--folder <F>` | このフォルダから呼んだものとして選ぶ（既定は今のフォルダ）。`--lane` とは一緒に使えない |
| `--list` | 動いている TUI を、版と状態を付けて並べるだけで、何も渡さない。`▸` は、`--lane` も `--to` も無い `open` が選ぶ TUI |

```
$ asagao open --lane prj-security --approval apv_k3m9x2b7q4h8d1w6c5ra
$ asagao open --lane prj-billing --task 1203455468597469; echo $?
error: レーン prj-billing の asagao の TUI は動いていません
3
$ asagao open --list
  レーン        pid    起動したフォルダ  最後の操作   版      状態
  prj-security  48213  ~/prj/security    10:40        0.21.0  書きかけ
▸ -             52230  ~/src/madoguchi   09:20        0.22.0  なし
  prj-old       31877  ~/prj/old         12/20 18:02  -       -
```

| とき | 終了コード |
|---|---|
| 渡して、TUI が移った・届けるだけにした | 0（標準エラーに「asagao (prj-security, pid 48213) に開きました」か「… に届けました。TUI で移るかを聞きます」の 1 行） |
| 値の形の誤り・何も付けない・`--approval` と `--task` の両方・`--approvals` とほかの開く先の両方・`--lane` と `--to` の両方 | 1 |
| TUI が断った（`[ui] remote_open = false` の `off`・1 分に 10 回を超えた `too_many`・形の誤り `bad_target`・そのレーンの TUI が 2 つ答えた `ambiguous_lane`）・そのレーンの TUI が動いているのに答えない（`not_answering`） | 2 |
| 動いている TUI が無い・`--lane` の TUI が無い・`--to` の pid の TUI が無い・Windows | 3 |

- `--approvals` を前の版の TUI に渡すと断られます（2）。そのときは「TUI を新しい版で起動し直してください」と添えます。
- 3 は「起動すれば済む」ときだけです。呼ぶ側は `asagao open --lane X --task <T>` が 3 で終わったときだけ `asagao --lane X --task <T>` を起動できます。2 のときに起動し直すと、`asagao --lane X` は 4（同じレーンがもう動いている）で終わります。
- 「届けました」は、TUI が届けるだけにした（`held`）か、1.5 秒のうちに答えなかった（`queued`。エディタの間など）ときです。届けたものは、後から来たものに置き換わることがあります。
- `asagao open` は、エージェント（`CLAUDECODE` など）の中から呼んでも人の操作として渡します。MCP の `open_in_tui` から渡したものは、TUI はいつも届けるだけにします。

`--json` は標準出力に次の形で出します（失敗のときも出し、エラーの JSON は標準エラーに出ます）。

```json
{"v": 1, "delivered": true, "state": "opened", "pid": 48213, "lane": "prj-security",
 "chosen_by": "lane", "candidates": 1,
 "tui": {"pid": 48213, "ppid": 48190, "lane": "prj-security",
         "started_at": "2026-12-18T09:12:03+09:00", "folder": "/Users/me/prj/security",
         "last_input_at": "2026-12-18T10:40:11+09:00"}}
```

- `state`: `opened`（移った）・`held`（届けただけ）・`queued`（TUI が 1.5 秒のうちに答えなかった。届いてはいる）。
- `chosen_by`: `lane`・`to`・`only`（1 つだけ）・`folder`（フォルダが合った）・`recent`（最後に操作した）。`lane` はレーンの無い TUI なら `""`。
- 届かないとき: `{"v": 1, "delivered": false, "reason": "not_running", "lane": "prj-security", "candidates": 0}`。`reason` は `not_running`・`lane_mismatch`・`other_store`（`--lane` で、答えた TUI のレーン・データが違った）・`off`・`too_many`・`bad_target`・`ambiguous_lane`・`not_answering`・`refused`。
- `--list --json`: `{"v": 1, "tuis": [<上の tui と同じ形に、version と activity を足したもの>, …]}`（最後に操作した順。無ければ `[]` で終了コード 0）。
  - `version`: その TUI の版。`asagao --version` の番号と同じ文字列です（`"0.22.0"`。番号の分からないビルドは `"dev"`）。
  - `activity`: `idle`（いま閉じても失うものが無い）・`writing`（閉じると消えるものがある）・`busy`（途中で切りたくない処理がある）。表では「なし」「書きかけ」「処理中」です。何を書いているかは出しません。
  - この 2 つは、前の版の TUI と、すぐに答えなかった TUI では**出ません**（表では `-`）。「分からない」とみなして、閉じないでください。
  - `activity` は聞いた瞬間の値です。閉じるときは、これを見て自分で止めるのではなく、[`asagao quit`](#asagao-quit) に任せてください。`idle` でも、キーを押した直後なら `quit` は残します。

起動の `asagao --lane <レーン>` は、同じレーンの TUI がもう動いていれば TUI を開かずに終了コード 4 で終わります（`--json` なら標準出力に `{"v": 1, "running": true, "lane": "prj-security", "pid": 48213}`）。

### `asagao quit`

動いている TUI に、終わるよう頼みます。TUI は、失うものが無いときだけ `q` と同じ終わり方をします。そうでなければ何も変えずに動き続け、あとで終わることもありません。書きかけを捨てて終わらせる方法はありません。TUI が何を「書きかけ」とみなすかは [外から終わらせる](tui.md#外から終わらせる) にあります。

```
asagao quit [--lane <レーン> | --to <pid>] [--json]
```

| 引数 | 終わらせる TUI |
|---|---|
| `--lane <レーン>` | `asagao --lane <レーン>` で起動した TUI だけ |
| `--to <pid>` | その pid の TUI か、親（ペインのシェル）がその pid の TUI（親で当たる TUI が 2 つ以上なら 3） |
| どちらも無し | レーンの無い TUI が 1 つだけ動いているときの、その TUI。2 つ以上ならどれも終わらせない（`ambiguous`）。`open` と違い、フォルダや最後の操作では選ばない |

| 結果 | `--json`（標準出力） | 終了コード |
|---|---|---|
| 終わった | `{"v": 1, "state": "closed", "pid": 48213, "lane": "prj-a"}` | 0 |
| 残した | `{"v": 1, "state": "kept", "reason": "writing", "pid": 48213, "lane": "prj-a"}` | 2 |
| 終わると答えたが、10 秒のうちに終わらない | `{"v": 1, "state": "closing", "pid": 48213, "lane": "prj-a"}` | 2 |
| 動いていない・Windows | `{"v": 1, "state": "not_running", "lane": "prj-a"}` | 3 |
| 引数の誤り（`--lane` と `--to` の両方・形の誤り） | なし | 1 |

> [!IMPORTANT]
> 終了コード 2 のときは `state` を見てください。`kept` は「残った」、`closing` は「終わる途中」です。`closing` なら、少し待ってから `asagao quit` を頼み直せます（終わっていれば 3）。

`--json` が無ければ、結果を標準エラーに 1 行で出します（「asagao (prj-a, pid 48213) が終わりました」「asagao (prj-a, pid 48213) を残しました: 書きかけがあります」など）。`pid` は、相手を 1 つに決められたときだけ付きます。`lane` は、レーンの無い TUI と、相手を決めなかったときは `""` です。

| `reason` | いつ |
|---|---|
| `writing` | 閉じると消えるものがある（エディタを開いている間も） |
| `busy` | 書き込みや送信など、途中で切りたくない処理がある。一瞬のものもあるので、`asagao quit` は 1 秒まで頼み直してから答える |
| `recent_input` | 最後のキーかクリック（エディタや画像の全画面から戻ったときも）から 2 秒たっていない |
| `off` | TUI が外からの頼みを受けない設定（`[ui] remote_open = false`） |
| `not_answering` | TUI が答えない（画像の全画面の間・止めたプロセスなど） |
| `unsupported` | `quit` を知らない前の版の TUI。何度頼んでも同じなので、TUI で `q` を押して閉じる |
| `ambiguous` | 相手を 1 つに決められない。どれにも頼んでいない |

- 0 で返ったときは、TUI のプロセスが終わっていて、すぐに同じレーンで `asagao --lane <レーン>` を起動できます。
- `not_answering` は「確かめられなかった」で、「残った」の保証ではありません。ちょうど終わると決めたところで止まった TUI は、動き出してから終わることがあります。
- `off` の TUI と、動いているのに答えない TUI も「2 つ以上」に数えます。残りの 1 つを勝手に選ばないためです。
- `--to` の pid の TUI が見つからず、動いているのに答えない TUI があるときは、それかもしれないので `not_answering` で残します（親の pid で 1 つ当たっていても同じです）。
- 終わる途中の TUI に `asagao open` で渡した開く先は、`queued` と答えても失われます。
- `ASAGAO_LANE` は読みません。`open` の 1 分 10 回には数えません。続けて頼むと、21 回目からは TUI が確かめるのが 0.5 秒に 1 回になり、その分だけ答えが遅れます（回数が多くても断りません）。同時に頼んだものは、まとめて 1 回だけ確かめます。

新しい版を入れたあと、古い版で動いているレーンの TUI だけを起こし直す例です（`start_tab` は、新しい tab で `asagao --lane <レーン>` を動かすお使いのコマンド）。

```sh
new=$(asagao --version | awk '{print $3}')
asagao open --list --json | jq -r --arg v "$new" '.tuis[] | select(.version != $v and .lane != "") | .lane' |
while read -r lane; do
  asagao quit --lane "$lane" && start_tab "$lane"   # 0 のときだけ起こし直す
done
```

### `asagao explain`

タスクの説明を、設定の `[explain] command`（[タスクの説明を自分のコマンドで開く](setup.md#タスクの説明を自分のコマンドで開く任意)）で開きます。TUI の `o p` と同じ動きです。

```
$ asagao explain 1210512345678901
$ echo $?
0
$ asagao explain desk:0123456789abcdef
説明を開けません: page for desk:0123456789abcdef not found
$ echo $?
1
```

- 引数は gid 1 つです（数字だけか、ローカルのタスクの `desk:…`。Asana のタスクの URL は gid に読み替えます）。形だけを確かめます。ローカルのキャッシュは読まず、Asana にもつなぎません。キャッシュに無いタスクでも動かせます（説明があるかは、コマンドが決めます）。
- コマンドには端末を渡しません。標準入力は空で、標準出力は捨てます。フラグはありません（`--json` も）。

| 結果 | 出すもの（標準エラー） | 終了コード |
|---|---|---|
| コマンドが 0 で終わった | なし | 0 |
| 10 秒たっても終わらない（コマンドは止めない） | `説明のコマンドがまだ動いています (止めません)` | 0 |
| Ctrl-C で待つのをやめた（コマンドは止めない） | なし | 0 |
| コマンドが 0 以外で終わった・見つからない | `説明を開けません: ` と、コマンドの標準エラーの最初の 1 行（無ければ終わり方） | 1 |
| `[explain]` が無い | `config.toml に [explain] command がありません` | 1 |
| gid の形が違う（`local:…`・`gh:…` など） | `gid の形が正しくありません (数字か desk:…)` | 1 |
| 設定ファイルをほかの人が書ける | その理由 | 1 |
| エージェントの中から呼んだ | エージェントからは動かせないという文と、見分けた環境変数の名前（`(CLAUDECODE が入っています)` のように） | 1 |

エージェントの中かどうかは、書き手が `cli:agent` になる環境（`ASAGAO_ACTOR=agent`・`CLAUDECODE`・`GEMINI_CLI`。[書き手](agents.md#書き手asagao_actor)）で見分けます。自己申告なので、守りではありません（[AI エージェントから使う](agents.md#タスクの説明を自分のコマンドで開くexplain)）。

### 削除のコマンドと確認（`rm` / `delete`・`--yes`）

何かを消すコマンドは、`rm` と `delete` のどちらの名前でも動きます（ヘルプの一覧に出るのは左の名前で、もう一方は `Aliases:` に出ます）。

| コマンド | 別名 | 確認 |
|---|---|---|
| `task rm` | `task delete` | `--yes`（`-y`） |
| `project rm`（ローカル） | `project delete` | `--yes`（`-y`） |
| `project brief rm` | `project brief delete` | なし |
| `section rm` | `section delete` | `--yes`（`-y`） |
| `tag rm` | `tag delete` | `--yes`（`-y`） |
| `searches rm` | `searches remove`・`searches delete` | なし |
| `views rm` | `views remove`・`views delete` | なし |
| `comment delete` | `comment rm` | `--yes`（`-y`） |
| `time delete` | `time rm` | `--yes`（`-y`） |

- 添付の削除（`task detach`）は、`task rm`（タスクの削除）とぶつかるので名前のままです。
- `--yes` を取るコマンドは、どれも短い `-y` でも同じです（上の表のほか、`task detach`・`task copy-local --remove-from-asana`・`project fields --remove`・`local send`）。
- `reset` も `--yes`（`-y`）で、未送信の変更があっても初期化します。前からの `--force` は同じ意味の別名として残っています。

### `--json` のときのエラー

`--json` を付けたコマンドが失敗すると、エラーを 1 行の JSON で **標準エラーの最後の行** に出し、終了コード 1 で終わります。標準出力には結果の JSON だけが出て、エラーの JSON は出ません。

```json
{"error":"this deletes task \"引っ越しの見積もり\" (with 2 subtasks)","hint":"run it with --yes to go ahead (--dry-run shows the changes that would be queued)"}
```

- `error` はいつもあり、`--json` なしで `error: ` のあとに出る文と同じです（`hint` に分けた部分を除く）。言語も同じです。
- `hint` は次にすることが分かるときだけ付きます: `--yes` が要るとき（「よろしければ --yes を付けて…」の部分）、知らないコマンド・フラグの誤り（`--help` の案内）。
- エラーの前に注意の行（`Note: …` など）が標準エラーに出ることがあるので、読むのは最後の行だけにします。
- フラグの誤り（`--jsn` など）で止まったときも、引数に `--json` があれば JSON で出します（`--json=false` は数えません）。

| | 標準出力 | 標準エラー | 終了コード |
|---|---|---|---|
| 成功 | 結果の JSON | 注意の行があれば | 0 |
| 書けたが送れなかった | 結果の JSON（`"sent": false`・`"error": "…"`） | | 0 |
| エラー（`--json`） | なし（それまでに出したものだけ） | 最後の行にエラーの JSON | 1 |
| エラー（`--json` なし） | | `error: …` | 1 |
| `asagao open` の TUI が断った・答えない | 結果の JSON（`--json`。`"delivered": false`） | エラー | 2 |
| `asagao open` の渡す TUI が無い | 結果の JSON（`--json`。`"reason": "not_running"`） | エラー | 3 |
| `asagao quit` が TUI を残した・まだ終わらない | 結果の JSON（`--json`。`"state": "kept"` か `"closing"`） | エラー | 2 |
| `asagao quit` の終わらせる TUI が無い | 結果の JSON（`--json`。`"state": "not_running"`） | エラー | 3 |
| `asagao --lane <レーン>` のレーンの TUI がもう動いている | `{"v": 1, "running": true, …}`（`--json`） | エラー | 4 |
| `--dry-run` の途中で止めた（Ctrl-C など） | | | 130 |

成功の JSON の `"error"`（保存はできて、送るのは次の同期）は、コマンドの失敗ではありません。

```
asagao task show 999 --json 2>&1 >/dev/null | tail -n 1 | jq -r .error   # → task 999: not found
```

## git 連携

コミットメッセージに `#<タスクID>` があればそのタスクにコメントし、`fixes #<タスクID>` なら完了にします。

```sh
asagao git scan                    # HEAD のコミットを読む
asagao git scan main..HEAD         # 範囲（古い順）。--dry-run で何をするかだけ表示、--offline で outbox に積むだけ
asagao git install-hook            # コミットのたびに読む post-commit hook を入れる（-C <フォルダ> で別のリポジトリ）
asagao git uninstall-hook          # 入れた hook を外す
```

### 読む書き方

| コミットメッセージ | すること |
|---|---|
| `#1203455468597469`（`#` のあとに **10 桁以上**の数字） | そのタスクにコメント |
| `fixes #1203455468597469` | 完了にする（コメントも） |
| `asana#<タスクID>` | 短い ID のとき（`#123` のような短い番号は GitHub の Issue・PR 番号として読まない） |
| `asana#ENG-123` | タスク ID（custom ID。プロジェクトの接頭辞と番号）でコメント |
| `fixes asana#ENG-123` | タスク ID で完了 |

Asana のタスク ID は 16 桁ほどです。次のものは読みません。

- `#` の直前が英数字・`_`・`&`・`/`・`#` のとき（`abc#…`、`&#…;`、`owner/repo#…`）と、数字のすぐあとに英字が続くとき。
- `asana#` のない `ENG-123` や `UTF-8`。

### 完了にするキーワード

`fix` `fixes` `fixed` `close` `closes` `closed` `resolve` `resolves` `resolved`（大文字小文字は問わない）のあと、同じ行の空白か `:` に続く ID。

- GitHub と同じく、キーワードはすぐあとの 1 つにだけ効きます（`fixes #A, #B` は A を完了、B はコメントだけ）。
- `Revert "…"` のコミットはコメントだけで、完了にはしません（revert をさらに戻した `Reapply "…"` は、ふつうのコミットと同じく完了にします）。

### タスク ID（custom ID）

ID は書いたとおり（大文字小文字も）に Asana で引いてタスクの gid を覚えるので、一度見つけた ID はオフラインでも使えます。

> [!NOTE]
> hook は Asana を 3 秒だけ待ちます。プランで使えない（Asana が 402 を返す）ときは覚えて、24 時間は前に見つけた ID だけを使います（そのあと試し直します）。

### コメントの中身と、二重にしない仕組み

コメントには、コミットの短い ID、リポジトリ名、メッセージ全文と、末尾に `asagao-git: <コミットの ID>` が入ります。メッセージが長くてコメントの上限（65,000 文字）を超えるときは、収まるところで切り、「（コミットのメッセージが長いため、ここまでで切りました）」と書き添えます。

- **同じコミットを何度読んでも**、この行があるタスクには何もしません（コメントが二重にならず、あとで未完了に戻したタスクをまた完了にもしません）。メッセージの中に引用された `asagao-git: …` は数えません。
- このコンピューターで付けたコメントは、キャッシュにも記録します（そのため、`outbox discard` で取り消したコメントは、同じコミットを読み直しても付け直しません）。
- オンラインなら、判断の前にタスクを Asana から取り直します。
- 変更はほかの書き込みと同じく outbox に積み、オンラインならすぐ送ります。キャッシュにないタスクは「見つかりません」と表示します（`asagao sync` のあとでもう一度）。
- 承認が必須のとき（`[write] approval = "required"`、`--require-approval`、`ASAGAO_REQUIRE_APPROVAL`）は、ほかの書き込みと同じく承認待ちに積むだけで送らず、「コミットの変更 — 承認待ちに積みました: <ID> (指紋 …)」と表示します（hook でも同じ）。`--json` は `sent` が `false` で、`awaiting_approval`・`approval_id`・`fingerprint` が付きます。

> [!WARNING]
> 見分けるのはコミットの ID なので、rebase・amend・squash で ID が変わったコミットを範囲で読み直すと、もう一度コメントします（`fixes` なら、未完了に戻したタスクもまた完了にします）。範囲の scan は、まだ push していない新しいコミットに使ってください。

### hook

```mermaid
flowchart TD
    C["git commit"] --> H["post-commit hook"]
    H --> Q{"git commit（--amend を含む）で<br>作られたコミット?<br>（HEAD の reflog で見分ける）"}
    Q -- "rebase・cherry-pick・revert" --> Skip["飛ばす"]
    Q -- "はい" --> L["キャッシュで判断して<br>outbox に積む（Asana を待たない）"]
    L --> S["送信を 3 秒だけ試す"]
    S -- "送れなかった分" --> N["次の sync で送る"]
```

- `install-hook` はすでにある post-commit hook を上書きしません（足す 1 行を表示します）。`core.hooksPath` に従います。
- amend では、amend 前のメッセージになかった参照だけを扱います。
- `core.logAllRefUpdates=false` で reflog がないときは、参照があるコミットは読まずに `asagao git scan HEAD` を案内します。
- 失敗してもコミットは止めず、理由を表示します。
- hook はタスクを取り直さないので、キャッシュにないタスクは「見つかりません」になり、あとで自動では拾いません（`asagao sync` のあと `asagao git scan <コミット>` で拾えます）。
- hook と手動の scan が同時に同じコミットを読んでも、コメントは 1 つです。
- asagao が動かす git は、リポジトリの設定や環境変数でほかのコマンドを動かしません（sandbox と共有するフォルダでも安全に読めるように）。pager・fsmonitor・署名の検証・フック・置き換えの参照（replace refs）・通信は使わず、`GIT_DIR` や `GIT_CONFIG_*` などの環境変数は外して、`-C` のフォルダからリポジトリを探します。そのため `git --git-dir=… --work-tree=…` で作業ツリーと分けたリポジトリ（作業ツリーに `.git` がないもの）では、hook からの scan は読めません（`-C` にリポジトリのフォルダを渡す手動の scan は読めます）。

## API を直接呼ぶ

asagao にまだ無い操作は、`gh api` のように Asana の API をログイン中の認証で直接呼べます。

```sh
asagao api /users/me
asagao api /tasks/123 -f opt_fields=name,notes            # GET ではフィールドがクエリになる
asagao api /projects/456/tasks --paginate                 # 全ページの data を 1 つの配列にまとめる
asagao api -X PUT /tasks/123 -f name=新しい名前 -F completed=true
asagao api -X POST /tasks -f name=買い物 -f projects[]=456 --dry-run   # 送らずに中身を見る
asagao api -X POST /tasks --input task.json               # 本文の JSON をそのまま送る（- で標準入力）
```

> [!WARNING]
> **キャッシュと outbox を通りません。** その場で Asana に送り、書き込み（`-X POST` / `PUT` / `DELETE`）はすぐ Asana を書き換えます。オフラインでの取り消しや同期の照合はありません。キャッシュに反映するには、あとで `asagao sync` を実行してください。

設定 `[write] require_confirm = true` のときは、確認札の道が無いので `-X POST` / `PUT` / `DELETE` を断ります（設定が読めないときも断ります）。GET と `--dry-run` は通ります。フィールドとコメントは `task field`・`comment` の `--dry-run` → `--confirm` で書いてください（[確認札を必須にする](agents.md#確認札を必須にするwrite-require_confirm)）。

| 指定 | 意味 |
|---|---|
| `-X` | メソッド。既定は GET |
| フィールド | GET と DELETE ではクエリに、POST と PUT では本文の `data` に入る |
| `-f key=値` | 文字列 |
| `-F key=値` | `true` / `false` / `null` / 数値をその型にする |
| `key[]=値` | 配列に足す |
| `a[b]=値` | 入れ子にする（例: `-f custom_fields[789]=高`） |

- パスは API の中（`https://app.asana.com/api/1.0` の下）だけです。ほかのホストの URL や `..` は送らず、リダイレクトもたどりません（トークンがよそへ行かないように）。
- クエリの `opt_method` と `options` は、送らずに断ります（メソッドなどを別の形で書き換えられるため）。メソッドは `-X` で、ほかのオプションは `opt_fields` のようにそのまま書いてください。
- 応答の JSON は整形して標準出力に出します。端末の制御文字は `\u` のエスケープにするので、`jq` にもそのまま渡せます。Asana がエラーを返したときも本文を出し、終了コードは 1 になります。
- レート制限（429）は待って送り直します。5xx は GET / PUT / DELETE だけ送り直します（POST は二重に作らないように送り直しません）。
- 書き込み（`-X POST` / `PUT` / `DELETE`）は、[書き込みの記録](#書き込みの記録)に方法とパスだけを残します。

## 書き込みの記録

設定 `[audit] file` を書くと、Asana と GitHub に書いた変更を 1 行 1 件の JSON で記録します（[書き込みを記録する](setup.md#書き込みを記録する任意)）。CLI の行の `by` は `cli` か `cli:agent`、`tool` は命令の語（`task edit` など）です。

- 記録が書けないとき（ファイルが使えない、`[audit]` の値が誤っている、設定が読めない）も、書き込みはそのまま進めます。そのことを、書き込みの命令の標準エラーに 1 回だけ出します（例: `書き込みの記録を … に書けませんでした: … (書き込みはそのまま進めました)`）。`sync` で送った結果が書けないときも、`sync` の標準エラーに出ます。
- Asana・GitHub に書く命令が何も書かずに断ったときは `refused` の行を書きます。`--dry-run` とローカルだけの書き込みでは書きません。
- `asagao api` の `-X POST` / `PUT` / `DELETE` は、送った結果を `result` の行に書きます（`tool` は `api`）。書くのは方法とパス（`PUT /tasks/123`）だけで、`?` から後のクエリと本文は書きません。

# 設計: 一覧の行をそろえ、ホストでファイルに書き出す

## 言葉

- **行**: 一覧・検索が返すタスク 1 件の JSON (`readmodel.TaskSummary`)。MCP の `list_tasks`・`search_tasks`、CLI の `task list --json`・`task search --json` が同じ形で返す。
- **根の行**: 絞り込み (`project`・`type` など) で選ばれた行。`include_subtasks` のとき、その下のサブタスクの行が後ろに足される。
- **書き出し**: 結果の JSON を、標準出力や MCP の返事でなく、ファイルに書くこと。

## 0. ねらいと方針

使い方は 1 つ: ホストの asagao が同期と書き出しをし、コンテナの中のエージェントは、同じ絶対パスで見えるファイルを読むだけにする。そのために、

1. 行の形を 1 つにする (#166・#168)。サブタスクも、親をたどった列も、今の行に項目を足すだけにして、入れ子の別の形を作らない。
2. 書き出しは 1 つの部品にまとめる (#163・#164)。今の `local export` の守り (0600、シンボリックリンクに書かない) をそのまま使い回し、読み手が書きかけのファイルを読まないよう、入れ替えで書く。
3. MCP から書かせるのは、利用者が起動のときに決めたフォルダの中だけにする。エージェントから来たファイル名は信用しない。

## 1. 段の分け方

Issue ごとに PR を分ける。後の段は前の段に乗る。

| 段 | Issue | 中身 | 主に触るところ |
|---|---|---|---|
| 1 | #168 | 行の `ancestors` | store (`fillRelations`)・readmodel |
| 2 | #166 | `type` と `include_subtasks` | store・app (`Query`)・MCP・CLI |
| 3 | #164 | 書き出しの部品、`task list --output`、定期実行の例 (文書) | 新しい `internal/privfile`・CLI・docs |
| 4 | #163 | MCP の `--out-dir` と `out` | `internal/privfile`・CLI (`mcp` の起動)・MCP |

段 3 は段 1・2 がなくても動く (今の行をそのまま書く) ので、急ぐなら先にしてもよい。段 4 は段 3 の部品を使う。

## 2. 行の `ancestors` (段 1、#168)

親のある行に、根から直の親までを並べた列を付ける。

```json
{
  "gid": "1209000000000031",
  "name": "API の口を決める",
  "parent_gid": "1209000000000020",
  "parent_name": "設計",
  "ancestors": [
    {"gid": "1209000000000010", "name": "M1: 試作の公開"},
    {"gid": "1209000000000020", "name": "設計"}
  ],
  "memberships": [],
  "custom_fields": [ … ]
}
```

- 並びは根が先、直の親が最後 (パンくずの順)。末尾は `parent_gid` と同じ。
- キャッシュ (`tasks`) に親がない段で止める。その先 (祖先) はたどれないので、列は「たどれた所まで」になる。止まったときは、行に `"ancestors_partial": true` を付ける (根まで届いたときは出さない、`omitempty`)。読み手は、これのある行を根までの列と取り違えない。段は Issue のとおり gid と名前だけ。直の親もキャッシュにないときは、`ancestors` を付けない (`parent_gid` だけ残る。今と同じ)。
- 深さの上限は 32 段 (「決めること」の 3)。上限で止めたときも、たどれた所までを返す。循環 (キャッシュの途中の状態で親子が輪になる) も、同じ上限と「同じ gid を 2 度通らない」で止める。
- 付けるのは、store の `fillRelations` (行の `memberships`・`custom_fields` を埋める所) で。1 回の一覧につき、行の `parent_gid` をまとめて再帰 CTE 1 本で引く (行ごとに引かない)。これで `list_tasks`・`search_tasks`・`get_task` の `task`・`task list`・`task search` のすべてに同じ列が付く。
- 親のない行と、手元のタスク (`desk:`)・GitHub の Item の行には付けない (`omitempty` で JSON に出さない)。今の出力は、親のある行に項目が 1 つ増えるだけ。
- 名前は store の driver ラッパーを通るので、termsafe 済み。
- CLI の文字の表示 (`--json` なし) は変えない。

## 3. `type` と `include_subtasks` (段 2、#166)

### 引数

| | MCP `list_tasks` | CLI `task list` |
|---|---|---|
| 種類 | `type`: `"milestone"`・`"approval"`・`"task"` | `--type milestone` など |
| サブタスク | `include_subtasks: true` | `--include-subtasks` |

- `type` は Asana の `resource_subtype` (`milestone`・`approval`・`default_task`) で絞る。`task` は `default_task` のこと。ほかの値は、使える値を添えて断る。
- `search_tasks` には足さない (Issue にない)。

### 返す形 (平らな行)

`include_subtasks` のとき、根の行のすぐ後ろに、その下のサブタスク (孫以下も) を深さ優先で並べる。サブタスクの行は、ふつうの行と同じ形 (`custom_fields`・`memberships`・`parent_gid`・`ancestors`) で、新しい形は作らない (「決めること」の 1)。

```json
{
  "tasks": [
    {"gid": "…10", "name": "M1: 試作の公開", "resource_subtype": "milestone", "num_subtasks": 2, "memberships": [{"project_name": "試作", "section_name": "今月"}], "custom_fields": [ … ]},
    {"gid": "…20", "name": "設計", "parent_gid": "…10", "ancestors": [{"gid": "…10", "name": "M1: 試作の公開"}], "memberships": [], "custom_fields": [ … ]},
    {"gid": "…31", "name": "API の口を決める", "parent_gid": "…20", "ancestors": [{"gid": "…10", "name": "M1: 試作の公開"}, {"gid": "…20", "name": "設計"}], "memberships": [], "custom_fields": [ … ]},
    {"gid": "…11", "name": "M2: 公開", "resource_subtype": "milestone", "num_subtasks": 0, … }
  ],
  "count": 4
}
```

- 兄弟の並びは Asana の並び (`subtask_position`)。根の行の並びは今のまま。
- どの根の行の下かは、`ancestors` の中で、この一覧に根の行として出ている gid で分かる (根の行そのものがサブタスクのこともあるので、`ancestors[0]` とは限らない)。`memberships` はサブタスクでは Asana の値のまま (たいてい空)。親のプロジェクトで埋めない (やらないこと)。
- サブタスクを取るのは同期済みのキャッシュから (プロジェクトの同期でサブタスクも取り込まれている。`internal/sync/lazy.go`)。キャッシュにないものは出ない。今の `note` (プロジェクトをまだ取っていない、など) はそのまま出す。

### 絞り込みとの組み合わせ

- 絞り込み (`project`・`section`・`assignee`・`tag`・`field`・日付・`type`) は根の行を選ぶのにだけ効く。サブタスクは、その下にあれば種類・担当者によらず出す。マイルストーンの進み具合を見るには、担当者がほかの人のサブタスクも要るため。
- `completion` だけはサブタスクにも効く。効くのは「その行を出すか」だけで、木はたどり続ける (既定の `open` なら、終わったサブタスクの行は出さないが、その下の未完了の孫は出す。孫の `ancestors` には、出ていない終わった親も入る)。進み具合で終わった数も見たいときは `completion: "all"` (CLI は `--all`)。
- 根の行どうしが親子のとき (サブタスクがプロジェクトにも入っている、`type` でサブタスクのマイルストーンが選ばれた): 下の方は、上の根の行の木の中にだけ出し、根の行としては出さない。同じ gid を 2 度出さない。根の行の並びは、上の根の行の位置で決まる。
- `group_by` とは一緒に使えない (断る)。`where` が `asana` (既定) 以外のときも断る。
- 件数: `limit` は、サブタスクも含めた行の数で数える。既定と上限は今のまま (MCP は既定 100・上限 500、CLI の `--limit 0` は上限なし)。上限で切ったときは、`note` に「上限 N 件で切りました」と出す。木の途中で切れることがある (残りは `limit` を上げて取り直す)。
- 深さの上限は 32 段 (段 1 と同じ)。上限より深いものは出さず、`note` に書く。

### CLI の文字の表示

`--json` なしでは、サブタスクを深さだけ字下げする。今の行の書き方は変えない。

```
$ asagao task list --project 試作 --type milestone --include-subtasks
◆ M1: 試作の公開            12/20  今月
  ☐ 設計                    12/10
    ☐ API の口を決める      12/08  @自分
  ☑ 見積もり                12/01
◆ M2: 公開                  1/31   来月
```

(行頭の印と列は今の `task list` の書き方。字下げを足すだけ。)

## 4. 書き出しの部品 (段 3)

`internal/cli/desk.go` の `writePrivateFile` を、新しいパッケージ `internal/privfile` に移して、CLI と MCP で使い回す。`local export` もこれに替える。

### 守ること

1. 書いたファイルは、持ち主だけが読み書きできる (0600)。
2. 書き先の名前がシンボリックリンクなら書かない (今の `local export` と同じ文で断る)。ディレクトリ・FIFO などふつうのファイルでないものにも書かない。
3. 読み手が書きかけのファイルを読まない: 同じフォルダに一時ファイル (`.<名前>.asagao-tmp-<乱数>`、`O_CREAT|O_EXCL|O_NOFOLLOW`、0600) を作り、書いて `fsync` してから、書き先の名前に `rename` で入れ替える。失敗したら一時ファイルを消す。
   - 入れ替えは名前を付け替えるだけで、前のファイルの中身 (ハードリンクの先も) には書かない。今の `writePrivateFile` は前のファイルをその場で切り詰めて書くので、ハードリンクの先を書き換えうる。入れ替えにすれば、それも起きない。
   - 名前を確かめてから入れ替えるまでのあいだに、ほかの者がシンボリックリンクに替えても、`rename` はリンクそのものを置き換えるだけで、リンク先に書かない。
   - 同じファイルに 2 つが同時に書いても、どちらか一方の中身がそろって残る (混ざらない)。
4. 書き先のフォルダは作らない (なければ断る)。

注意: ファイル 1 つだけをコンテナにバインドマウントしていると、入れ替えのあと、コンテナからは前のファイルが見え続ける (Docker のよく知られた挙動)。文書に「フォルダごとマウントする」と書く。

### 2 つの入り口

```go
// パスをそのまま使う (CLI。パスは端末の利用者が決める)
func WriteFile(path string, b []byte) error

// 起動のときに決めたフォルダの中に、名前だけで書く (MCP)
type Dir struct{ … }
func OpenDir(path string) (*Dir, error)          // 起動のとき 1 回: 検査して覚える
func (d *Dir) Write(name string, b []byte) (string, error) // 書いたファイルの絶対パスを返す
```

- `WriteFile` は、パスの途中のフォルダのシンボリックリンクはたどる (利用者が決めたパスのため。今の `local export` と同じ)。
- `Dir` は 5 章の検査をする。unix だけ (`openat` と `renameat` で、フォルダを開いたファイル記述子に対して書く)。ほかの OS では `OpenDir` が「この OS では使えません」で断る。`golang.org/x/sys` はもう依存にある。

### `local export` の変わるところ

- 書き方が入れ替えになる (前のファイルの持ち主・権限は引き継がず、新しく 0600 で作る)。断る文は今のまま。
- 一時ファイルを同じフォルダに作るので、書き込めないフォルダの中の書き込めるファイルには書けなくなる (今は書ける)。docs/local.md に 1 行書く。ほかは変わらない。

## 5. MCP の `out` (段 4、#163)

### 起動

```
asagao mcp --out-dir /work/shared/asagao-out
```

- `--out-dir` を付けないと、`out` を付けた呼び出しは「書き出しのフォルダが決まっていません (`asagao mcp --out-dir` で決めます)」で断る。既定では何も書けない (「決めること」の 5)。
- 設定ファイル (`[mcp]`) には置かない。MCP のクライアントの登録 (`.mcp.json` の `args` など) はワークスペースごとなので、起動の引数がそろう。

`OpenDir` が起動のときに確かめること (どれかに当たれば、サーバーを起動しない):

- あるフォルダで、実パス (シンボリックリンクを解いたもの) が `/`・ホームそのもの・ホームの親でない。
- asagao の設定・データ・キャッシュのフォルダ (`xdg.OwnDirs()`) とその下でない。
- 持ち主が自分で、ほかの人が書けない (`g+w`・`o+w` でない)。ほかの人が書けるフォルダでは、名前のすり替えを防げないため。
- フォルダの名前 (実パスの最後の段) が `.` で始まらない (`.claude`・`.config`・`.vscode` など、ほかの道具の設定のフォルダを渡す間違いを止める)。
- 中に `.git` がない (ワークスペースの根をそのまま渡す間違いを止める)。

起動のとき、前に止まって残った自分の一時ファイル (`.*.asagao-tmp-*`) を消す。

覚えるのは実パスと、そのフォルダの dev・inode。書くたびに、実パスを 1 段ずつ `O_NOFOLLOW` で開き (今の upload の `openNoFollow` と同じ)、開いたフォルダが覚えた dev・inode と同じか確かめてから、そのフォルダの中に書く。起動のあとでフォルダがシンボリックリンクに替えられても、外には書かない。

### 引数と返事

`list_tasks`・`get_task` に `out` (文字列) を足す。

```json
// list_tasks {"project": "試作", "type": "milestone", "include_subtasks": true, "out": "milestones.json"}
{"count": 128, "path": "/work/shared/asagao-out/milestones.json", "note": ""}
```

- ファイルの中身は、`out` がないときに返す JSON そのもの (`list_tasks` は `{tasks, count, note, fetched}`、`get_task` は今の返事の全体)。返事は件数 (`get_task` は 1)・書いたパス・`note` だけにする。
- `out` に使える名前 (エージェントから来るので信用しない):
  - `[A-Za-z0-9._-]` だけで 1〜100 文字、`.json` で終わる、`.` で始まらない。
  - `/`・`\`・`..` を含む名前、絶対パスは断る。サブフォルダには書かない。
  - 文字を絞るので、制御文字・大文字小文字や Unicode の正規化の違いで別のファイルに当たることも起きない。断る文には名前を出さない (「使えない名前です: 英数字と . _ - で、.json で終わる名前にしてください」)。
- 書き先の名前がシンボリックリンク・ふつうのファイルでないものなら断る (4 章の 2)。
- 上書きしてよいのは、asagao が書いたらしいファイル (ふつうのファイル・持ち主が自分・0600・リンク数 1) だけ。それ以外 (0644 の `package.json`・`settings.json` など、利用者のファイル) があれば、書かずに断る。前に `out` で書いたファイルは 0600 なので、定期的に書き直せる。
- フォルダの中の `.json` が 200 個以上あるときは、新しい名前では書かない (上書きはできる)。名前を変えて何度も書かせて、ディスクを埋めるのを止める。
- `out` のときの件数の上限: `limit` の上限を 5,000 にする (「決めること」の 6)。ファイルの大きさは 64 MiB までにし、超えたら書かずに断る。`out` がないときは今のまま (上限 500)。
- `--read-only` で起動していても `out` は使える (`--read-only` は Asana とキャッシュを変えないための守りで、`--out-dir` は利用者がはっきり決めたもの)。docs/mcp.md に目立つように書く。
- `--out-dir` を付けたときだけ、`list_tasks`・`get_task` の説明に「`out` でファイルを書く」と書き、ツールの `readOnlyHint` を外す (クライアントが読み取りだけのツールとして扱わないように)。

### なぜ危なくないか

- MCP の読み取りのツールは、利用者が Claude Code などで「毎回聞かずに許可」にしていることが多い。`out` で読み取りのツールが書けるようになると、聞かれないまま書く。そこで、書けるのは利用者が起動の引数で決めた 1 つのフォルダの中の、`.json` の名前だけにする。ワークスペースの `.claude/settings.json`・`.mcp.json`・`.git/hooks`・ソースのファイルは、名前の決まり (`.` で始まらない、`/` を含まない、`.json` だけ) と、フォルダの外に出ないことで書けない。
- `--out-dir` にほかのものもあるフォルダ (`src` など) を渡しても、利用者のファイル (0600 でないもの) は上書きしない。文書には「書き出し専用のフォルダを作って渡す」と書き、`OpenDir` は `.git` のあるフォルダ・`.` で始まるフォルダを断る。
- 書く中身は asagao が作る JSON だけで、エージェントが中身を決めることはない。

## 6. 定期実行 (段 3、#164)

本体に `sync --every` を入れず、docs/sync.md に例を書く (「決めること」の 4)。

```sh
#!/bin/sh
# ~/bin/asagao-export.sh
set -eu
A=/usr/local/bin/asagao   # launchd の PATH は狭いので、絶対パスで書く
# 同期できなかったら書き出さない (ファイルの更新時刻が、最後に同期できた時刻になる)。
# 別の asagao が同期中なら sync は何もせず 0 で終わるので、書き出しは進む。
"$A" sync
"$A" task list --project 試作 --include-subtasks --all \
  --output /work/shared/asagao-out/tasks.json
```

```xml
<!-- ~/Library/LaunchAgents/local.asagao.export.plist (10 分ごと) -->
<plist version="1.0"><dict>
  <key>Label</key><string>local.asagao.export</string>
  <key>ProgramArguments</key><array><string>/bin/sh</string><string>…/asagao-export.sh</string></array>
  <key>StartInterval</key><integer>600</integer>
  <key>StandardErrorPath</key><string>…/asagao-export.log</string>
</dict></plist>
```

```
# cron (Linux など)
*/10 * * * * $HOME/bin/asagao-export.sh 2>>$HOME/.local/state/asagao-export.log
```

文書に書くこと:

- TUI や MCP サーバーが同期している最中なら、`sync` は「別の asagao が同期中」で何もせず 0 で終わる (今の動き)。書き出しはそのまま進む。
- トークンの保存先は、画面のない所で読めるものにする (keychain・ファイル)。1Password は解錠を求めると止まる。
- 読み手が古さを確かめるには、ファイルの更新時刻を使う (JSON に時刻は足さない)。例のスクリプトは同期できたときだけ書き出すので、更新時刻は最後に同期できた時刻になる。同期が続けて失敗しているかはログで見る。
- `task list --json` (と `--output` の中身) は行の配列だけで、`note` を持たない。`--limit` で切れたことなどは標準エラーに出るので、ログに残す。
- `--project` なしで `--type` だけを付けると、担当者の既定が今のまま `me` なので、担当者のないマイルストーンは出ない (`--assignee any` を付ける)。

### `task list --output`

```
$ asagao task list --project 試作 --include-subtasks --output /work/shared/asagao-out/tasks.json
タスクを書き出しました: /work/shared/asagao-out/tasks.json（128 件）
```

- 中身は `--json` を付けたときの標準出力と同じ (`--output` があれば `--json` は付けなくてよい)。知らせは標準エラーに出す (`local export` と同じ)。`--output -` は標準出力。
- パスは端末の利用者が決めるものとして扱う (`WriteFile`)。エージェントが Bash で `asagao` を動かすときの守りは、今と同じく Bash の許可 (CLI の `--output` は `local export` の `--output` と同じ扱い)。

## 7. 本体の `--every` と #121 の作業とのぶつかり

- 本体に `--every` を入れる (「決めること」の 4 の B) と、`internal/cli/sync.go` を変える。今の `sync` の出力は `internal/cli/pin_remote_test.go` の `TestPinSyncOutput` が固定しているので、1 回だけの `sync` の出力は変えないこと (`--every` のときだけ動きが変わる)。
- `.claude/worktrees/` に残っている #121 の worktree は、コミットがテストだけ (入り口の今の同期の動きを固定するもの) で、同じ中身はもう main に入っている (e27f3e3、PR #125)。#121 は閉じている。その worktree は `internal/cli/sync.go` を変えていないので、この変更と文字の上でぶつかることはない。ただ main より古いので、取り込まず片付けてよい (リーダーの判断)。
- おすすめの A (文書だけ) なら、`sync.go` は触らない。

## 8. 決めること

| # | 決めること | 選べるもの | おすすめ |
|---|---|---|---|
| 1 | サブタスクの返し方 (#166) | **A** 平らな行 (根の行の後ろに深さ優先、`ancestors` で位置が分かる) / B 行の中に `subtasks: [...]` の入れ子 | **A**。行の形が 1 つで済み、`jq` やスクリプトで扱いやすい。`limit` を行の数で数えられる。#168 の `ancestors` とそのまま組み合う。B は入れ子の深さだけ形が変わり、件数の数え方と切り方が難しい |
| 2 | `ancestors` を付ける条件 (#168) | **A** 親のある行にいつも付ける (`omitempty`) / B 引数 (`include_ancestors`) を付けたときだけ | **A**。引数が増えない。親のない行 (多くの一覧) は今と同じ。MCP の返事が少し長くなるのは、サブタスクの行だけ |
| 3 | 深さの上限 | 8 / 16 / **32** / なし | **32**。Asana のふつうの使い方より十分深く、壊れたキャッシュ (輪) の守りとして効く。超えたら `note` に書く |
| 4 | 定期同期 (#164) | **A** 本体に入れず、launchd・cron の例を docs/sync.md に書く / B `asagao sync --every 10m` を足す | **A**。利点: 本体が変わらず、`sync.go` に触らない。スリープ・再起動・失敗のやり直し・ログは OS に任せられ、新しいバイナリにしたとき古いプロセスが store を開いたまま残ることもない。同期のあとの書き出しも同じスクリプトに書ける。欠点: 利用者が plist か crontab を書く必要があり、Windows の例はない。B の利点: 1 行で始められ、OS によらない。欠点: 長く動くプロセスの面倒 (止め方・ログ・失敗の待ち・スリープ明け・トークンの更新) を本体が持ち、書き出しまで回すには `--then` のような仕組みが要って、Issue にない設計が増える。`TestPinSyncOutput` を崩さないよう気を付ける必要もある |
| 5 | MCP の `out` の書き先 (#163) | **A** `asagao mcp --out-dir <フォルダ>` を付けたときだけ、その中にファイル名で / B 起動したフォルダの中に / C 設定ファイルの `[mcp] out_dirs` | **A**。利用者がはっきり決めたときだけ書け、既定では何も書かない。B はワークスペースの根に書けてしまい、`package.json` などを上書きされうる。C はワークスペースをまたいで同じ値になり、登録ごとに変えられない |
| 6 | `out` のときの件数の上限 | 500 (今と同じ) / **5,000** / 上限なし | **5,000** とファイル 64 MiB。会話を通らないので今の 500 より大きくしてよく、プロジェクトとサブタスクをまとめて書ける。上限なしは、大きなワークスペースで store とディスクを長く使う |
| 7 | `local export` の書き方 | **A** 新しい部品に替えて入れ替えで書く / B 今のまま (その場で切り詰めて書く) | **A**。書き方が 1 つになり、ハードリンクの先を書き換えることもなくなる。変わるのは、前のファイルの持ち主・権限を引き継がない点だけ |

## 9. テスト

- 段 1: 3 段の木で `ancestors` の並び、直の親がないとき付けない、途中の親がないとき「たどれた所まで」と `ancestors_partial`、根まで届いたとき `ancestors_partial` が出ない、輪で止まる、33 段で止まる、手元の行に付かない、`search_tasks`・`get_task` にも付く。
- 段 2: `type` で絞る、使えない値を断る、根の行の後ろに深さ優先・`subtask_position` の順、サブタスクは担当者で落ちない・`completion` で行が落ちる、終わった中間のサブタスクの下の未完了の孫が出る、根の行どうしが親子なら下の方は上の木の中に 1 回だけ出る、`limit` で切ると `note`、`group_by`・`where=local` と一緒なら断る。`--project` でサブタスクが出る。
- 段 3: 0600、前のファイルが 0644 でも 0600 になる、名前がシンボリックリンクなら断ってリンク先が変わらない、名前がハードリンクでもリンク先が変わらない、ディレクトリ・FIFO なら断る、失敗で一時ファイルが残らない、2 つ同時に書いて中身が混ざらない、`task list --output` の中身が `--json` と同じ。`local export` の今のテストが通る。
- 段 4 (攻撃): `--out-dir` なしで断る、`../x.json`・`/etc/x.json`・`a/b.json`・`.x.json`・`x.txt`・制御文字・101 文字を断る、`--out-dir` が `/`・ホーム・asagao のデータのフォルダ・`g+w`・`o+w`・`.` で始まる名前・`.git` を含むとき起動しない、0644 の既存のファイル・ほかの持ち主のファイル・リンク数 2 のファイルを上書きしない、0600 の前の書き出しは上書きできる、`.json` が 200 個あると新しい名前で書かない、起動のとき残った一時ファイルを消す、`--out-dir` のときだけ `readOnlyHint` が外れる、起動のあとでフォルダをシンボリックリンクに替えても外に書かない、名前がシンボリックリンクなら断る、5,000 件・64 MiB を超えたら書かない、返事に中身が入らない。

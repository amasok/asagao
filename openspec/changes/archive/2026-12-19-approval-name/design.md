# 設計: 承認待ちを、依頼のときに付けた lane (レーン) で絞って開く (Issue #303)

## 1. 決めたこと (1〜3 つ目と TUI・web の絞りの始まり、レーンなしの扱いは 2026-12-19 に利用者が決めた。残りは 9 章)

- 承認に「レーン」(`lane`) を 1 つ持たせる。形は TUI の `asagao --lane` と同じ。積むときに決まり、変わらない。
- レーンは **絞り込みの目印だけ**。承認できるか・何を送るか・指紋・署名・承認の順番 (同じ欄の先のもの) に一切効かない。
- **付け方 (利用者が決めた)**: 既定は MCP サーバーの起動 `asagao mcp --lane <レーン>`。1 つのプロジェクトに 1 つのエージェント (Teams・サブエージェントもその下) なので、ふだんはそれだけを使う。別の案件として頼みたいときのために、道具の呼び出しごとの引数 `lane` で上書きできる。CLI も同じ考えで、既定は環境変数 `ASAGAO_LANE`、呼び出しごとの上書きは全体のフラグ `--lane`。
- **絞り (利用者が決めた)**: レーンを渡されて開いた TUI (`asagao --lane X` で起動したもの、`asagao open --approvals-lane X` で開かせたもの) と web (`/l/X`) は、そのレーンで絞った状態で出す。絞っていることが分かり、外せる (TUI は `n`、web は「全部を見る」)。レーンの無い TUI は全部で始まる。
- **レーンの無い承認 (利用者が決めた)**: 絞っていないとき (全部) に出ればよい。絞っているときは出ない (「ほかに N 件」に数えるだけ)。
- web は一覧のページ `/l/<レーン>` で絞る。`asagao web open --lane <レーン>` がそこを開く。

## 2. レーンを付ける道

### 2.1 今の道 (調べたこと)

| 入口 | 承認待ちに積む道 | 決める場所 |
|---|---|---|
| MCP | Asana・GitHub に書く道具 (`remoteWriteTools`) と `write_batch` | `mcpserver.auditCall` → `app.DecideApproval(ctx, required, by, tool)` |
| CLI | 書き込みのコマンドと `batch run` | `cli/audit.go` → `usecase.DecideApproval` |
| store | `createApprovalTx` が `approvals` に 1 行 | `approval.Decision{Queue, ID, By, Tool, Building, Rationale}` |

書き手 `created_by` は `mcp:<clientInfo.name>`・`cli:agent` などで、Claude Code はどれも `mcp:claude-code`。

### 2.2 MCP

- **起動**: `asagao mcp --lane <レーン>`。無ければ環境変数 `ASAGAO_LANE`。形が違えば起動を断る (終了コード 1、「--lane は英数字と - _ . の 64 文字まで (最初は英数字)」)。
- **1 回ごと**: 承認待ちに積みうる道具 (`remoteWriteTools` の全部と `write_batch`) の引数 `lane` (省略できる)。あれば起動のレーンより勝つ。形が違えば、承認が要るかどうかによらず道具をエラーにし、何も書かない (積まない・送らない)。
  - `name` にしないのは、`create_task` などの `name` がタスクの名前で、意味がぶつかるから。
  - 起動の `--lane` だけだと、`claude mcp add -s user` (利用者のどのプロジェクトでも同じ起動) では分けられない (docs/mcp.md の登録の例の多くがこれ)。1 回ごとの引数があれば、エージェントが自分のプロジェクトのレーンを渡せる。
- 承認が要らない呼び出し (`approval = off`) ではレーンは使わず、どこにも残さない。答えにも出さない。
- `--read-only` でも引数は受ける (書き込みの道具が無いので出番がないだけ)。
- **作り方**: `auditCall` は引数を受け取らないので、`schema.go` の `addTool` の中で呼び出しの引数から `lane` を読み、`ValidLane` で確かめてから `auditCall` にレーンを渡す。入力の型は `additionalProperties: false` なので、`addTool` が承認待ちに積みうる道具の入力の schema に `lane` を足す (入力の型には足さないので、型を共有する読む道具には出ない)。`write_batch` は全体の引数でだけ受け、1 件ごとの `args` には受けない (1 つの承認にレーンは 1 つ)。
- **`--allow-write`**: `lane` は許可の対象にしない。`allow.go` の `updateTaskAlways` に入れ、`--allow-write update_task:due_on` でもレーン付きの `update_task` が通り、`update_task:lane` という許可は、いつも許す引数として断る (`tErrAllowAlways`)。

### 2.3 CLI

- MCP と同じ考えで、既定は環境変数 `ASAGAO_LANE` (エージェントの環境に 1 回置く。MCP の起動の `--lane` に当たる)、呼び出しごとの上書きは全体のフラグ `--lane <レーン>` (root の persistent。TUI では同じフラグがその TUI のレーンになる。MCP の `lane` に当たる)。フラグが勝つ。
- TUI (`asagao` だけ) では、同じフラグ `--lane` がその TUI のレーン (もとの `asagao --name`) になる。`asagao web` (人の入口) はフラグを断る (`--require-approval` と同じ)。どちらも環境変数は読まずに捨てる (direnv で置いたフォルダでも TUI を開ける)。
- 形の違う値で止めるのは、承認待ちに積みうるコマンド (書き込みのコマンドと `batch run`) だけ。何も書かずに終了コード 1 (黙って捨てると、利用者の絞りから漏れたことに気づけない)。ほかのコマンド (`approval list`・`sync` など) は、環境変数の誤りを stderr に 1 行出すだけで続ける。
- `batch run` も同じ値を使う (別のフラグは足さない)。git のフック (`post-commit`) にはフラグが届かないので、環境変数を勧める (`ASAGAO_REQUIRE_APPROVAL` と同じ書き方)。

### 2.4 レーンの形

- `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` (最初の文字は英数字)。大文字と小文字は別。`.`・`..` はブラウザが URL のパスとして畳むので (`/l/..` → `/`)、web で絞れなくなるため断る。この決まりを `internal/domain/approval` の `ValidLane` に置き、TUI の `tuictl.ValidLane` もそれを呼ぶ (決まりを 1 か所に)。**TUI の `asagao --lane` も、記号で始まるレーンを断るようになる** (今まで通った `.x`・`-x`・`_x` は起動を断る。レーンは起動のたびに渡すもので、保存されたものはない)。
- 前後の空白も含め、正規化はしない (`" prj"` は断る)。空文字は「レーンなし」。
- この形なら制御文字・文字の向きを変える文字・見えない文字は入らない。読むとき (store から) も `ValidLane` を通し、合わない値 (ストアを直に書き換えたもの) は「レーンなし」として読み、画面には出さない。

## 3. store

### 3.1 移行

```sql
-- 43 (番号はリーダーが決める): 承認のレーン (Issue #303)。絞り込みの目印だけ
ALTER TABLE approvals ADD COLUMN lane TEXT NOT NULL DEFAULT '';
```

- 今までの承認は `''` (レーンなし) のまま。あとからレーンは付かない。
- 索引は足さない (一覧は最大 200 件 + 承認待ちで、絞るのは読んだ後)。

### 3.2 書く

- `approval.Decision` に `Lane string` を足し、`DecideApproval(ctx, required, by, tool, lane)` で入れる。
- `createApprovalTx` が `lane` を INSERT する。もう一度 `ValidLane` で確かめ、合わなければ `approval.ErrBadLane` (何も積まない)。
- 同じ呼び出しで 2 件目以降を足すところ (`queueOp` の `by != d.By` と `checkOpen`) は、レーンも同じかを見る (`by` と同じ扱い)。違えば `ErrSealed`。
- レーンは指紋 (`fingerprint`) と署名に入れない。送る中身ではないため。指紋に入れないので、レーンを変えても承認の中身は変わらない (レーンは変えられないが、ストアを書ける者が変えても送る中身に効かない)。
- 人の書き換え (`e`・`x`・web) はレーンを変えない。

## 4. 読む道

| 道 | 足すもの |
|---|---|
| `approval list --json`・`list_approvals` | 項目に `lane` (レーンなしは `""`、いつも出す)。絞り `approval list --lane <レーン>`・`list_approvals {lane}` |
| `approval show --json`・`get_approval` | `approval.lane` |
| 積んだ答え (MCP の書き込みの道具・`write_batch`・CLI の `--json`) | `lane` (積んだときだけ。レーンなしなら出さない) |
| `approval list` (文字) | 行の頭に `[prj-security]` (レーンがあるときだけ) |

- 絞りは完全一致。`--lane` と `all` は一緒に使える。形が違う `--lane` は終了コード 1、MCP はエラー。
- レーンなしだけを読む絞りは足さない (いらない。`lane == ""` で外のほうで分けられる)。

```
$ asagao approval list
apv_k3m9x2b7  [prj-security]  ログイン画面の文言を直す        mcp:claude-code  12/19 10:02  承認待ち
apv_p8q2w4e1  [prj-billing]   請求書の締め日を変える          mcp:claude-code  12/19 10:05  承認待ち
apv_z1x2c3v4                  ヘッダーとフッターを組む        cli:agent        12/18 22:20  保留
```

## 5. TUI

### 5.1 絞りの状態

- 承認待ちの段に「絞り」を 1 つ持つ: `全部`・`レーンなし`・`<レーン>` のどれか。
- 始まり: `asagao --lane X` で起動した TUI は `X`、レーンの無い TUI は `全部`。
- 持ち方: 読んだ承認 (`m.apv.items`) は全部のまま持つ。見える件 (`visible`) を絞りから作る。カーソル・`space`・`a`・`d`・`e`・`x`・一覧の行・`enter` は `visible` を使い、状況の行の数 (`approvalCounts`)・結果の知らせ・外から開いた件を探すのは全部を使う。
- 数えるもの: 見出しの `見えている数/全部` と「ほかに N 件」は、一覧に出る状態 (承認待ち・送信中・保留・失敗・組み立てに失敗) の件。
- `n` (承認待ちの段のとき) で選ぶ画面を出す。今の承認待ち・保留・失敗にあるレーンを件数つきで並べ、先頭に `全部`、レーンなしがあれば `レーンなし`。

```
╭─ 承認のレーンで絞る ───────────────────╮
│ ▸ 全部                          5    │
│   prj-security  (この TUI)      2    │
│   prj-billing                   2    │
│   レーンなし                      1    │
╰──────────────────────────────────────╯
 enter 選ぶ • esc やめる
```

- レーンを付けた TUI では、自分のレーンは件数 0 でも並べる (`(この TUI)`)。

### 5.2 画面 (段の見出しと一覧の行)

```
╭─ 未送信の変更 ───────────────────────────────────────────────────────────────────────────────────╮
│ 承認待ち (2/5)    未送信 (5)    レーン prj-security で絞っています · ほかに 3 件  n 切り替え        │
│                                                                                                  │
│ ┃ ログイン画面の文言を直す                                                              4 か所   │
│ ┃   prj-security · mcp:claude-code · 12/19 10:02                                                 │
│                                                                                                  │
│ │ パスワードの再発行のメールを直す                                                               │
│ │   prj-security · mcp:claude-code · 12/19 10:04                                                 │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 a 承認 • d 捨てる • space 選ぶ • n レーンで絞る • enter 全画面 • P passkey • tab 未送信 • esc 閉じる
```

- 見出しの数は `見えている数/全部`。`全部` のときは今までどおり `承認待ち (5)` で、帯は出さない。
- 2 行目の頭にレーン (あるとき)。`全部` の一覧でも出す (どのプロジェクトか分かるように)。
- 絞りで 0 件のときは「prj-security の承認待ちはありません · ほかに 3 件 (n で切り替え)」。
- 下の状況の行 `⏳ 承認待ち N` は、いつも全部の数 (絞りで隠さない)。レーンを付けた TUI で、自分のレーンの件があるときだけ `⏳ 承認待ち 5 (prj-security 2)`。
- 承認の全画面と下の中身の見出しに `レーン prj-security` を出す (書き手の前)。

### 5.3 絞りと操作

- 絞りを変えると、`space` で選んだものを外す (見えない承認をまとめて承認・捨てることがないように)。カーソルは同じ件が見えればそこ、無ければ先頭。
- 同じ欄を先に積んだ承認が隠れていても、`a` の断りは今までどおり出し、レーンも添える:「先に apv_p8q2… (prj-billing) を決めてください · n で全部を出す」。
- 書きかけ・確定のキーの 1 秒の待ちなど、今の守りは変わらない。

## 6. 外から絞って開く

### 6.1 `asagao open`

```sh
asagao open --approvals                                  # 承認待ちの一覧を開く (TUI の今の絞りのまま)
asagao open --approvals --approvals-lane prj-security     # prj-security で絞って開く
asagao open --lane prj-security --approvals              # prj-security の TUI に。絞りはその TUI の既定 (自分のレーン)
asagao open --approval apv_k3m9… --approvals-lane prj-security   # 絞って、その件にカーソル
```

- `--approvals` は新しい。`--approvals-lane` は単独でもよく (`--approvals` とみなす)、`--approvals` と一緒にも使える。`--task`・`--project`・`--view`・`--list` と、`--approval` とは断る (終了コード 1)。
- `--lane` (TUI を選ぶ) と `--approvals-lane` (絞る) は別の意味で、一緒に使える。
- レーンの無い TUI に `--approvals` だけで開くと、絞りは今のまま。
- `--approval <id>` (1 件) は、今の絞りでその件が見えればそのまま、隠れるときは絞りをその件のレーン (レーンなしなら `全部`) に変えて、下の行に「絞りを prj-billing に変えました」(件を隠して開くことはしない)。1 件を開くときにレーンは渡さない。
- 届けるだけのとき (書きかけ・エージェントから) は、`ctrl+o` で開くときに絞りを変える。届いた知らせ `↪` のレーンの欄は「承認待ち (prj-security)」。
- tuictl の `Request` に `Approvals bool`・`ApprovalsLane string` を足す (`cli/tuisock.go` で `tui.OpenRequest` に移す)。TUI は `ValidLane` で確かめ直し、合わなければ断る (`bad_target`)。
- 前の版の TUI は知らない項目のある要求を断る (`DisallowUnknownFields`)。`--approvals` を前の版の TUI に送ると `refused` (`bad_target`) になり、`asagao open` は「TUI を新しい版で起動し直してください」と添える。

### 6.2 MCP の `open_in_tui`

- `approvals: true` と `approvals_lane` を足す (`asagao open` と同じ組み合わせの決まり)。
- `approvals_lane` は `approvals` とだけ使える (`approval` の 1 件とは断る。1 件は 6.1 のとおりその件のレーンで見せる)。`approvals: true` で `approvals_lane` を省いたときは、起動の `asagao mcp --lane` を使う (無ければ絞りを変えない)。
- 渡す TUI の選び方 (`lane`・`to_pid`) は変えない。

### 6.3 `asagao web open`

```
$ asagao web open --lane prj-security --print-url
http://localhost:53122/l/prj-security?t=Zk3…
```

- `--lane` は ID と一緒には使えない (1 件のページは絞りと関係ない。終了コード 1)。
- `webctl.ValidPath` に `/l/<レーン>` (レーンは `ValidLane`) を足す。トークンは今までどおりそのパスにだけ効く。

## 7. web

- 一覧のページは `/` (全部) と `/l/<レーン>`。サーバーはどちらでも同じ `index.html` を返し、ページの JS がパスから絞りを読む。
- `/api/approvals` の項目に `lane` を足す。絞るのはページの側 (見えない数を出すため、サーバーは全部を返す)。
- レーンの選び (その時の一覧にあるレーンと件数。`全部`・`レーンなし` は括弧付きで、レーンと見分ける) は、レーンの付いた承認が 1 件でもあれば `/` にも出す (全部の一覧から絞り始められる。TUI の `n` に当たる)。選ぶと `history.pushState` で `/l/<レーン>` か `/` へ。
- 帯 (「レーン X で絞っています」「ほかに N 件」「全部を見る」) は、絞っているときだけ出す。

```
┌──────────────────────────────────────────────────────────────┐
│ 承認待ち                                                     │
│ ┌──────────────────────────────────────────────────────────┐ │
│ │ レーン prj-security で絞っています (2 件) · ほかに 3 件    │ │
│ │ [ prj-security ▾ ]   全部を見る                          │ │
│ └──────────────────────────────────────────────────────────┘ │
│ ☐ ログイン画面の文言を直す          prj-security  承認待ち   │
│    mcp:claude-code · 12/19 10:02                             │
│ ☐ パスワードの再発行のメールを直す  prj-security  承認待ち   │
│                                                              │
│              [ 選んだものを passkey で承認 ]                 │
└──────────────────────────────────────────────────────────────┘
```

- 絞りを変えると、選んだ (チェックした) ものを外す。承認の画面 `/a/<id>` から戻る先は、来た一覧 (`/l/<レーン>` か `/`)。
- レーンは `textContent` で入れる (HTML として入れない)。形は `ValidLane` なので印は入らないが、守りはそれに頼らない。
- 承認の画面 (`/a/<id>`) の見出しにもレーンを出す。

## 8. 守り (信用できない入力)

- レーンはエージェントが名乗るもので、確かめられない。ほかのプロジェクトのレーンを名乗れば、そのプロジェクトの TUI の絞りに出る。そのうえで:
  - 承認には今までどおり中身を見て `a` (または passkey) が要る。レーンで承認を飛ばす道は作らない。
  - レーンは書き手 `created_by` の横に並べて出す。レーンだけを依頼の出どころの証として出さない (文書にも「確かめていない目印」と書く)。
  - 絞りは隠すだけで、件数はいつも出す。状況の行の数は全部。絞った TUI・web でも、ほかのレーンの承認を見られなくすることはない (`n`・「全部を見る」)。
  - 選んだものを絞りの切り替えで外すので、見ていない承認をまとめて承認しない。
- 形: 1〜64 字の ASCII の英数字と `-_.` だけ。入る所すべて (MCP の起動・引数、CLI のフラグ・環境変数、tuictl の要求、web のパス、store の INSERT、store からの読み) で確かめる。合わない値は切らずに断る (読むときだけ「レーンなし」に)。
- 端末とブラウザ: 形が制御文字を許さないうえ、TUI の表示は今の `termsafe`/`format.Visible` を、web は `textContent` を通す。
- 大きさ: 64 バイト。tuictl の要求 (`MaxRequest`) と webctl の要求 (1 KiB) に収まる。
- 書き手の詐称: レーンは `created_by` を変えない。`ASAGAO_ACTOR` と同じく自称だと文書に書く。

## 9. 決まったこと (2026-12-19 ユーザー承認、案どおり)

1 章の利用者の決めたことに加えて、次の 5 つを案どおりに決めた。呼び名は lane (レーン) にする (2026-12-19 ユーザー決定。name は何か分かりにくく、project は Asana で別の意味)。

1. **レーンの形** — 2.4 章のとおり。合わなければ断る (切らない・直さない)。
2. **web の絞り方** — パス `/l/<レーン>`。帯にレーンの選びと「全部を見る」。
3. **`asagao mcp --lane` と `open_in_tui`** — 渡す先は変えない (「利用者に言われたときだけ `lane`」のまま)。`approvals`・`approval` の絞りの既定にだけ使う。
4. **読む道にレーンを出す** — `approval list|show --json`・`list_approvals`・`get_approval` の `lane`、積んだ答えの `lane`。`approval list --lane`・`list_approvals {lane}` で絞れる。
5. **守りに使わない** — レーンは絞りの目印だけ。指紋・署名・承認の可否・順番に入れない。隠れた件は数と切り替えでいつでも見られる。
6. **呼び名をそろえる** — 外から見える名前は lane: MCP は起動の `--lane`・引数 `lane`、CLI は `--lane`・`ASAGAO_LANE`、読む道の `lane`、列 `approvals.lane`、画面は「レーン」/「Lane」。TUI の `asagao --name`・`asagao open --name`・`open_in_tui` の `name` も `--lane`・`lane` にし、別名は残さない (まだ使われていない。段階 1 で変える)。

## 10. 層ごとの変え方

| 層 | 変えるもの |
|---|---|
| `internal/domain/approval` | `ValidLane`・`ErrBadLane`、`Decision.Lane` |
| `internal/store` | 移行、`createApprovalTx`・`queueOp`・`checkOpen`、一覧と 1 件の読み (`approvals_view.go`) に `lane` |
| `internal/readmodel` | `ApprovalItem.Lane`、1 件の `Name` |
| `internal/app` | `DecideApproval` にレーン、`Approvals.List` の絞り、`ApprovalCall.Lane` |
| `internal/mcpserver` | `--lane` の受け取り、`lane` の引数、答えの `lane`、`list_approvals`・`get_approval`、`open_in_tui` |
| `internal/cli` | `--lane`・`ASAGAO_LANE`、`mcp --lane`、`approval list --lane`、`open --approvals`・`--approvals-lane`、`web open --lane` |
| `internal/tuictl` | `ValidLane` を approval のものに、`Request.Approvals`・`Lane` |
| `internal/tui` | 絞りの状態・`n` の選ぶ画面・見出し・行・状況の行・外から開くとき |
| `internal/webctl`・`internal/webui` | `/l/<レーン>`、`/api/approvals` の `lane`、ページの帯 |

## 11. 段階

1. 記録と書く道・読む道 (store・domain・app・MCP・CLI の書き込みと読み、文書の agents/mcp/cli)
2. TUI の絞りと `asagao open`・`open_in_tui` (文書の tui)
3. web の絞りと `asagao web open --lane` (文書の web)

## 12. 受け入れ条件 (テスト)

1. `asagao mcp --lane prj-a` で積んだ承認の `lane` が `prj-a`。`lane: "prj-b"` を渡すと `prj-b`。
2. 形の違うレーン (`"a b"`・65 字・`"\x1b[31m"`・`"ｐｒｊ"`・`" prj"`・`"."`・`".."`・`"-x"`) は、MCP・CLI・環境変数・tuictl・webctl のどれでも断り、承認待ちも未送信も増えない。
3. 承認が要らないときにレーンを渡しても、何も残らず、書き込みは今までどおり。
4. レーンは指紋に入らない (レーンだけ違う 2 つの承認の中身から作る指紋が同じ)。
5. 移行の前の承認は `lane == ""` で読め、`--lane` の絞りに出ない。
6. ストアに直に書いた形の違うレーンは「レーンなし」として読まれる。
7. TUI: レーンを付けた TUI の `!` は自分のレーンだけを出し、見出しに `2/5` と「ほかに 3 件」。`n` で全部にできる。切り替えで選んだものが外れる。
8. TUI: 隠れた先の承認があるときの `a` の断りに、その ID とレーンが出る。状況の行は全部の数。
9. `asagao open --approval <id>` で、今の絞りで隠れる件を開くと、絞りがその件のレーンに変わる。
10. `asagao web open --lane prj-a` の URL が `/l/prj-a` にだけ効き、ページは絞りの帯と「全部を見る」を出す。絞りの切り替えで選んだものが外れる。

## 13. 先の案 (#303 には入れない。別の Issue にする)

- レーンをプロジェクト・タスクにも結び付け (例: `.asana.json` や設定で `prj-security` ↔ プロジェクト)、レーン付きの TUI を起動したら、既定でそのプロジェクトを開く。
- そうすれば `asagao --lane X` だけで、そのプロジェクトのタスクと承認待ちがそろって出る。

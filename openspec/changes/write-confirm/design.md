# 設計: 確認札をコメントに広げ、必須にでき、追記の区切りを選べるようにする

## 言葉

- **確認札** (`confirm`): `dry_run` が返す 20 桁の 16 進。書く中身と、そのときの前のハッシュ。今の項目の札 (`app/fieldchange.go` の `confirmToken`) と送る会話の札 (`app/desk_thread_send.go` の `commentConfirm`) と同じく、ストアにもメモリにも持たず、期限もない。人が確かめた証ではない。
- **必須**: 確認札のない書き込みを断ること (#189)。設定か起動の引数で有効にする。

## 0. 方針

1. 新しい仕組みは作らない。コメントの札は項目の札と同じ作り (版の文字列 + JSON の配列 → SHA-256 の先頭 20 桁、一定時間で比べる) にし、MCP の引数と返事、CLI の `--dry-run`・`--confirm` の形も項目に合わせる。
2. 札は「確かめたときのままなら書く」ための印で、承認の証ではない。必須にしても、エージェントは `dry_run` して札を得られる。必須は「書く前に、中身を返す呼び出しを必ず挟ませる」手すりで、利用者に見せるのは呼び出し側 (エージェントと Claude Code の許可の確認) の仕事、と今の説明のまま書く。
3. エージェントは MCP からも CLI (`cli:agent`) からも書ける。必須を MCP だけにすると、Bash を使える エージェントは CLI で書けてしまうので、設定ファイルの 1 つの値で両方に効かせる。
4. 新しい文言は `internal/i18n` の組 (`i18n.New(日本語, 英語)`) で書く。MCP の道具の説明と instructions は今どおり英語だけ。

## 1. 入り口ごとの形

| | MCP | CLI | TUI |
|---|---|---|---|
| コメントの前を見る (#191) | `add_comment`・`update_comment`・`delete_comment` の `dry_run: true` | `comment add/edit/delete --dry-run` | 変わらない (人が入力欄で見ている) |
| 確かめたまま書く (#191) | `confirm` | `--confirm <札>` | 変わらない |
| 札を必須に (#189) | `[write] require_confirm` か `asagao mcp --require-confirm` | `[write] require_confirm` | 効かない |
| 追記の区切り (#187) | `append_separator` | `task field --append … --separator` | 追記の入力欄で `tab` |

## 2. コメントの dry_run と confirm (#191)

### 2.1 MCP の引数

3 つの道具に同じ 2 つを足す。`update_task` と同じ意味と組み合わせの決まりにする。

```go
DryRun  bool    `json:"dry_run,omitempty" jsonschema:"write nothing: return the task, the comment as it would be sent (html_text and its links) and a confirm token"`
Confirm *string `json:"confirm,omitempty" jsonschema:"the confirm token a dry_run returned, with the same arguments: written only while what is sent and the comment now are what the dry run showed. It is a hash, not a proof that the user approved it"`
```

- `dry_run` と `confirm` を一緒に渡す、空の `confirm` を渡す → 断る (項目と同じ文: `errDryRunConfirm`・`errConfirmEmpty` を使い回す)。
- 札は引数を変えると変わる (2.4)。`delete_comment` は今の `DeleteInput` を添付と共有しているので、`delete_comment` 用の `DeleteCommentInput` に分ける (`delete_attachment` には足さない)。
- 手元だけ (`desk:`) のタスク・コメントにも使える。返事に `local_only: true` を付け、Asana には送らない。GitHub の Item は今どおり断る。

### 2.2 dry_run の返事

`WriteOutput` に `comment_dry_run` を足す (項目の `dry_run` とは別の鍵。中身の形が違うため)。

```json
{
  "task_gid": "1209000000000001",
  "sent": false,
  "comment_dry_run": {
    "op": "add",
    "task_name": "ログイン画面の不具合",
    "projects": ["Web"],
    "html_text": "<body>直しました: <a href=\"https://github.com/o/r/pull/2\">PR #2</a></body>",
    "text": "直しました: PR #2 (https://github.com/o/r/pull/2)",
    "links": [{"text": "PR #2", "href": "https://github.com/o/r/pull/2"}],
    "notify": "followers of the task are notified"
  },
  "confirm": "3f9a0c1d2e4b5a6978c0",
  "note": "dry run: nothing was written. Show the user the task, the text and each link's href, and wait for their answer; if they agree, call add_comment again with the same arguments and this confirm"
}
```

- `op`: `add`・`edit`・`delete`。`edit`・`delete` は `comment_gid` と `before_html_text`・`before_text` (今の本文) を足す。`delete` に `html_text` は無い。
- `links`: `html_text` の `<a href>` を順に並べたもの。見える文字と行き先が違うリンク (`[公式](https://evil.example)`) や、Asana の人・タスクへのリンク (Asana がメンションに変え、その人に通知が飛ぶ) を、利用者が本文を読まずに見つけられるようにする。`href` が `https://app.asana.com/` で始まるものには `asana: true` を付ける。
- `notify`: 通知が飛ぶかの一言 (Asana のコメントなら、フォロワーに通知。手元だけなら付けない)。
- 本文は切らずに全部返す (送るものそのもの)。Asana から来た文字列 (タスク名・今の本文) は今どおり termsafe を通した値。

### 2.3 confirm 付きの呼び出し

app の `Comments` に、項目の `PlanFields`・`WriteFields` に当たる 2 つを足す。

```go
// CommentOp is a comment's add (Task, MD), edit (Comment, MD) or delete (Comment).
func (c *Comments) Plan(ctx context.Context, op CommentOp) (CommentPlan, error)
func (c *Comments) Write(ctx context.Context, op CommentOp, confirm *string) (WriteResult, error)
```

- `Plan` は今の `Add`・`Edit`・`Delete` と同じ検査 (自分のコメントか、空でないか、タスクがキャッシュにあるか) をしてから、`RichText.Comment` で変換し、札を作る。何も書かない。
- `Write` は `confirm` が nil なら今の `Add`・`Edit`・`Delete` (必須のときは 4 章で先に断る)。nil でなければ、`Plan` をやり直し、札が一定時間の比較で同じときだけ書く。違えば `ErrCommentConfirm` (今の送る会話と同じ値。MCP では "confirm does not match …: call dry_run again")。
- 書き直し・削除は、ストアの `EditCommentLocal`・`DeleteCommentLocal` に「今の本文がこれのときだけ」(`Expect`: 確かめたときの `html_text`) を渡し、書き込みのトランザクションの中で比べる。同期が間にコメントを書き換えていれば何も書かずに `ErrCommentConfirm`。項目の `expect` と同じ考え。
- 送るとき (push) には比べ直さない。対象は自分のコメントだけで、ほかの人は変えられない。追加は、送り先のタスクが消えていれば今どおり捨てて記録する。

### 2.4 札の中身

項目の札と同じ関数で作る (`confirmToken` を版の文字列と部品を取る `confirmHash(version string, parts ...any)` に分け、項目と共有する)。

```
["asagao-comment-confirm/1", op, task_gid, comment_gid, account, before_html_text, html_text]
```

- `account` は同期したアカウントの gid (`SyncedMeGID`)。手元だけなら空。
- `html_text` は変換後のもの。同じ Markdown でも変換の決まりが変わる版の間では札が変わるが、そのときはやり直せばよい。
- 期限は持たない。前と後が同じなら、いつ書いても同じ中身になるため (項目と同じ)。

### 2.5 CLI

`comment add`・`comment edit`・`comment delete` の `--dry-run` は、今の写しの上の実行 (積むはずの変更) に加えて、2.2 と同じ中身と札を出す。`--json` は 2.2 の `comment_dry_run` と `confirm` を同じ鍵で出す。`--confirm <札>` は `task field` と同じく `Flags().Changed` で「渡していない」と「空」を分ける。`comment delete` は今どおり `--yes` も要る。

```
$ asagao comment add 1209000000000001 "直しました: [PR #2](https://github.com/o/r/pull/2)" --dry-run
--dry-run: 次の変更をするところでした（何も変えていません）:
  - ログイン画面の不具合: コメントを追加
  コメントを足すタスク: ログイン画面の不具合 (Web)
  送る本文:
    直しました: PR #2 (https://github.com/o/r/pull/2)
  リンク:
    PR #2 → https://github.com/o/r/pull/2
  タスクのフォロワーに通知されます
  確認札: 3f9a0c1d2e4b5a6978c0
  確かめた中身のまま書くには、同じ引数に --confirm 3f9a0c1d2e4b5a6978c0 を付けて実行します
```

書き直しは「今の本文」と「書き直した本文」を、削除は「消す本文」を出す。英語では `Comment on: …`・`Text to send:`・`Links:`・`Confirmation token:` (組で持つ)。

## 3. 追記の区切り (#187)

### 3.1 引数

- MCP `update_task`: `append_separator` (`"space"` か `"newline"`、省くと `space`)。その呼び出しの `append_custom_fields` の全部に効く。`append_custom_fields` が無いのに渡す、ほかの値を渡す → 断る。`dry_run`・`confirm` の呼び出しでも使える (`fieldsOnly` の外す一覧に足す)。
- CLI `task field <gid> <項目> --append <文字列> --separator newline`。`--append` なしの `--separator` は断る。
- TUI: 追記の入力欄で `tab` が区切りを `空白`・`改行` で切り替え、「後:」の見本に反映する。開いたときは `空白`。

### 3.2 決まり

- 前が空なら、後は足す文字列だけ (区切りは付けない。今と同じ)。前があれば、前 + 区切り + 足す文字列。
- **すでにあるか**: 区切りの選び方によらず、空白 (` `) と改行 (`\n`) の両方を境目として、足す文字列が 1 つの語として前にあれば何もしない。`A\nB` に空白区切りで `B` を足しても、`A B` に改行区切りで `B` を足しても、変えない。今の空白だけの判断から広がるが、同じ URL を二重に足さないための変更で、空白区切りでは今と同じ結果になる。
- 足す文字列そのものは今どおり 1 行 (改行・制御文字は断る)。改行は区切りとしてだけ入る。

### 3.3 outbox と送り方

- `SetCustomField` の payload に `AppendSeps []string` (`append_seps`、`omitempty`) を足す。`Append` と同じ長さで、各要素は `" "` か `"\n"`。無いとき・要素が無いときは `" "` (今の payload はそのまま読める)。
- 送る直前に Asana の値に足し直す `pushCustomField` は、`AppendAll` の代わりに、組ごとの区切りで足す。畳み込みは `Append` と同じ順に `AppendSeps` も足す。
- 札: 追記の部品に、区切りが `newline` のときだけ区切りを足す (`[field, "append", before, after, "\n"]`)。空白の札は今と同じ値のままにする。前が空だと後は区切りによらず同じだが、送るときに Asana の値が増えていれば区切りで結果が変わるので、札に入れる。
- MCP・CLI の `dry_run` の変更ごとに `separator: "newline"` を付ける (空白なら付けない)。

### 3.4 改行の見え方

- `--json`・MCP の返事では `\n` のまま (JSON の文字列)。
- CLI の文字の出力と TUI の 1 行の表示 (詳細の行、状態の行の「前 → 後」) は、`format.FieldValueShown` で `\n` を ` ⏎ ` に置き換える。TUI の追記の入力欄の「後:」も同じ。
- Asana のテキストの項目が改行を残すかは、実装の最初に試験用のワークスペースで確かめる (tasks.md 1.1)。残さないなら、`newline` を断る形に変えて利用者に知らせる。

## 4. 札を必須にする (#189)

### 4.1 有効にする方法

```toml
# config.toml
[write]
require_confirm = true
```

- 設定の値は、CLI のすべての書き込みと、`asagao mcp` の両方が読む (書き込みのたびに読み直す。`[local] agent_send` と同じ)。
- `asagao mcp --require-confirm` は、その MCP サーバーだけを必須にする。設定が `false` でも有効。設定が `true` なら、引数なしでも有効 (引数で外すことはできない)。
- MCP を `--require-confirm` 付きで登録しても、CLI には効かない (別のプロセス)。docs/setup.md・docs/agents.md に「エージェントに Bash を許しているなら、設定のほうを使う」と書く。
- 環境変数では有効にしない。エージェントが自分の環境を選べるため。

### 4.2 何を断るか

必須が有効なとき、次の書き込みは、札のない呼び出しを断る。札が違う・空なら、今の「札が違う」の断り。

| 入り口 | 対象 | 断る形 |
|---|---|---|
| MCP `update_task` | Asana のタスクの `custom_fields`・`append_custom_fields` | 札なし。ほかの引数と一緒 (分けて呼ぶよう言う) |
| MCP `add_comment`・`update_comment`・`delete_comment` | Asana のタスク・コメント | 札なし |
| CLI `task field` (設定・追記・`--clear`・`--add-option`) | Asana のタスク | `--confirm` なし |
| CLI `comment add`・`edit`・`delete` | Asana のタスク・コメント | `--confirm` なし |

- `dry_run`・`--dry-run` はいつでも使える (何も書かない)。
- **対象にしないもの**: 手元だけ (`desk:`) のタスク・コメント (Asana に送らない)、GitHub の Item の項目 (`dry_run` を持たず、送る前に GitHub の値で決める今の仕様のまま)、TUI。
- 断るのは書く前 (何も書かず、何も積まない)。`update_task` で項目とほかの引数を一緒に渡したときは、ほかの引数も書かない。

### 4.3 断りの文

MCP (英語の文。i18n の組で、日本語の利用者には日本語):

```
confirm is required (this asagao requires a confirm token for custom fields and comments):
call with dry_run: true first, show the user what it returns, then call again with the same arguments and its confirm
```

`update_task` でほかの引数と一緒のとき: `… custom_fields and append_custom_fields need their own call: make the other changes in another call, then dry_run the fields`。

CLI:

```
$ asagao task field 1209000000000001 PR --append https://github.com/o/r/pull/2
error: 確認札が要る設定です（[write] require_confirm）。先に --dry-run で前と後と札を出し、同じ引数に --confirm <札> を付けて実行してください
```

### 4.4 知らせ方

- MCP: 必須のとき、instructions に 1 段落を足す ("This server requires a confirm token for …: always dry_run first and show the user the result")。`update_task`・コメントの 3 つの説明にも「必須のときは札が要る」を足す (起動の時点で決まるので、説明の文を組み替える。`ReadOnly` と同じやり方)。
- CLI: `agent-guide` に、設定が有効なら `--dry-run` から始めることを書く。断りの文が設定の名前を言うので、エージェントは最初の断りで気づける。
- 承認の証ではないことは、今の文 ("The token is a hash of the changes, not a proof that the user saw or approved them") をそのまま使い、必須の段落にも同じ文を置く。

### 4.5 守れないこと

必須は手すりで、守りの境目ではない。

- エージェントは `dry_run` してすぐ札を付けて書ける。利用者に見せたかは asagao には分からない。見せることを強いるのは Claude Code の許可の確認 (札付きの呼び出しで止まる) の仕事。
- 設定ファイルを書き換えられるエージェントは、必須を外せる。設定のフォルダは作業フォルダの外なので、Claude Code の許可の確認で止まる (docs に書く)。
- 対象外の書き込み (`send_to_asana` の `include_comments`、`git scan` のコメント、名前・説明などの変更) は、必須でも書ける。docs と `--help` に対象の一覧を書き、「これ以外は対象外」と明記する。対象を広げるのは別の Issue にする (許可リスト #188 とあわせて考える)。

## 5. CLI と MCP で同じにできないところ

| 違い | 理由 |
|---|---|
| CLI の必須は設定だけで、起動の引数が無い | CLI はエージェントが毎回コマンド行を選ぶので、引数では縛れない。MCP の引数は利用者が登録のときに書く |
| CLI の `--dry-run` は、積むはずの変更も出す | CLI の `--dry-run` は写しの上で実行する今の仕組み。札の中身は MCP と同じものを足して出す |
| CLI の `comment delete` は `--yes` も要る | 今の削除の決まり (#34) を変えない。MCP は破壊的な印と説明で確かめている |
| CLI の `--separator` は `task field` の 1 項目だけ | CLI の `task field` は 1 回に 1 項目しか変えない |

CLI の人 (`cli`) とエージェント (`cli:agent`) は分けずに、設定が有効ならどちらも札が要る (9 章の 2)。

## 6. TUI

- 変わらない: コメントの追加・書き直し・削除、項目の設定と追記は、札なしで書く。必須の設定は TUI に効かない (人が画面で中身を見て書くため)。
- 変わる: 追記の入力欄の `tab` (3.1)、改行の見え方 (3.4)。キーの一覧とヘルプに `tab 区切り: 空白/改行` を足す。

```
 PR に追記: https://github.com/o/r/pull/3
 今: https://github.com/o/r/pull/1 ⏎ https://github.com/o/r/pull/2
 後: https://github.com/o/r/pull/1 ⏎ https://github.com/o/r/pull/2 ⏎ https://github.com/o/r/pull/3
 enter 追記  tab 区切り: 改行  esc やめる
```

## 7. エラーの値

- app: `ErrCommentConfirm` (今の値を使う)、`ErrConfirmRequired` (新しい。`worded` で CLI と MCP の 2 つの言い方を持つ。`errors.Is` で入り口が見分ける)。
- 必須かどうかは app の `UseCases` に `RequireConfirm func() bool` を持たせ、入り口が組み立てるときに渡す (CLI は設定、MCP は設定か引数)。`Comments.Write`・`Relations.WriteFields` が `confirm == nil` のときに見て断る。入り口だけで断ると、入り口を足したときに抜けるため。
- 手元だけのタスク・コメント、GitHub の Item は `WriteFields`・`Write` の中で対象外にする (4.2)。

## 8. テスト

- app: コメントの札が変わるもの (本文、タスク、アカウント、op、今の本文) と変わらないもの。札付きの書き直しで、間に同期が本文を変えたら書かない (ストアのトランザクションの中で比べる)。必須で札なしを断り、何も積まない。手元だけは必須でも書ける。
- outbox・sync: `append_seps` の無い payload を空白として送る。改行区切りの追記を Asana の値に足し直す。空白と改行の追記の畳み込み。すでにあるかの判断 (空白・改行の両方)。
- MCP: 3 つの道具の `dry_run` の返事 (`links`・`asana: true`)、札付きで書く、札違い・空・`dry_run` と一緒を断る。`--require-confirm` で札なしの `add_comment`・`update_task` の項目を断り、名前だけの `update_task` は書ける。項目と名前を一緒に渡すと、名前も書かない。
- CLI: `comment add --dry-run` の文字と `--json`、`--confirm` で書く、`[write] require_confirm` で `cli` と `cli:agent` の両方を断る。`--separator` の検査。
- TUI: 追記の欄の `tab` と見本、改行の ` ⏎ `。
- 攻撃: 見える文字と `href` が違うリンクが `links` に出る。`javascript:` などの `href` は今の変換で消える (変換の今のテストを指す)。`confirm` に長い文字列・制御文字を渡しても、比べて断るだけ。
- i18n: 新しい組が両方の言語を持つ (今の抜けの検査が見る)。

## 9. 決めること

1. **必須の設定の場所と名前**: (a) `[write] require_confirm` (新しい節) — おすすめ。書き込み全体の決まりで、`[mcp]` (MCP だけ) にも `[local]` (手元のもの) にも合わない。(b) `[mcp] require_confirm` を CLI も読む。
2. **CLI で人 (`cli`) にも効かせるか**: (a) 効かせる — おすすめ。エージェントは環境変数を変えて `cli` を名乗れるので、`cli:agent` だけにすると手すりにもならない。人のふだんの入り口は TUI で、CLI で書くときも `--dry-run` してから `--confirm` すればよい。(b) `cli:agent` だけ。
3. **追記の区切りの指定の単位**: (a) 呼び出しごとに 1 つ (`append_separator`) — おすすめ。1 回に区切りの違う追記を混ぜる場面が見当たらず、引数が単純。(b) 項目ごと (`append_custom_fields` の値を `{text, separator}` にもできる形)。
4. **フック `hook allow-local-only` が `dry_run: true` の呼び出しを許すか**: (a) 今回は入れない — おすすめ。必須にすると 1 回の書き込みで許可の確認が 2 回になるが、まず使ってみて煩わしければ別の Issue にする。(b) 入れる (`dry_run` が真の bool で `confirm` が無いときだけ許す)。

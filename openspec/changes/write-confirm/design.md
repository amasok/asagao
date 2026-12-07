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
    "mentions": [{"gid": "1201", "name": "佐藤", "type": "user"}],
    "notify": "followers of the task and the people mentioned are notified"
  },
  "confirm": "3f9a0c1d2e4b5a6978c0",
  "note": "dry run: nothing was written. Show the user the task, the text and each link's href, and wait for their answer; if they agree, call add_comment again with the same arguments and this confirm"
}
```

- `op`: `add`・`edit`・`delete`。`edit`・`delete` は `comment_gid` と `before_html_text`・`before_text` (今の本文) を足す。`delete` に `html_text` は無い。
- `links`: `html_text` の `<a href>` を順に並べたもの。見える文字と行き先が違うリンク (`[公式](https://evil.example)`) を、利用者が本文を読まずに見つけられるようにする。URL を解析し、ホストが `app.asana.com` (大文字小文字を区別しない) なら `asana: true` (Asana がメンションに変えうる)、scheme が `http`・`https`・`mailto` 以外 (`javascript:` など。今の Markdown→HTML の変換は scheme を確かめずに `href` に書く) なら `unsafe_scheme: true` を付け、note でも知らせる。
- `mentions`: `href` の無い `<a data-asana-gid>` (Markdown の `[名前](asana:user:<gid>)` の変換。通知が確実に飛ぶ形) を、gid・キャッシュで引いた名前 (termsafe を通す)・種類で並べる。
- `notify`: 通知が飛ぶかの一言。追加ならフォロワーとメンションした人、書き直しなら「新しく足したメンションの人」。削除と手元だけなら付けない。
- 本文は切らずに全部返す (送るものそのもの)。ただし `Plan` で Markdown の大きさに上限 (今のコメントの上限があればそれ、なければ 64 KiB) を確かめ、超えれば断る。Asana から来た文字列 (タスク名・今の本文) は今どおり termsafe を通した値。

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
- **追加の札は 1 回だけ効く**: 追加は同じ札で 2 回書くと 2 件になるので、札にそのタスクの自分のコメントの数と最後の gid を入れ、ストアの `AddRichCommentLocal` に同じ `Expect` を渡して書き込みのトランザクションの中で比べる。1 回書けば数が変わるので、同じ札の 2 回目と、並行した 2 つ目は断られる。
- 書き直しの `Expect` は `html_text` と `text` の両方を比べる (`html_text` が空の行があるため)。
- 送るとき (push) には比べ直さない。対象は自分のコメントだけで、ほかの人は変えられない。追加は、送り先のタスクが消えていれば今どおり捨てて記録する。

### 2.4 札の中身

項目の札と同じ関数で作る (`confirmToken` を版の文字列と部品を取る `confirmHash(version string, parts ...any)` に分け、項目と共有する)。

```
["asagao-comment-confirm/1", op, task_gid, comment_gid, account, before_html_text, before_text, html_text, mine_count, mine_last_gid]
```

- `mine_count`・`mine_last_gid` は追加のときだけ (2.3)。書き直し・削除は空。
- `account` は同期したアカウントの gid (`SyncedMeGID`)。手元だけなら空。
- `html_text` は変換後のもの。同じ Markdown でも変換の決まりが変わる版の間では札が変わるが、そのときはやり直せばよい。
- 期限は持たない。前と後が同じなら、いつ書いても同じ中身になるため (項目と同じ。追加は上の数で 1 回に限る)。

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
  メンション: 佐藤
  タスクのフォロワーとメンションした人に通知されます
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

design-require-confirm.md に分けた (この文書の 4.1〜4.5 は、そちらの章を指す)。7 章のエラーの値と断る場所も、そちらの 4.2 と合わせて読む。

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
- 必須かどうか (`RequireConfirm func() (bool, error)`) は、`UseCases` の全体 (TUI と共有) には持たせない。CLI と MCP が `Relations` と `Comments` を組み立てるときだけ渡す (`relations.Guarded(fn)`・`comments.Guarded(fn)`。TUI と CLI の写しのストアは渡さない)。
- 断るのは、札なしで実際に書くすべての道の入り口: `Relations.Apply` (fields が空でないとき)、`FieldOptions.Set`、`WriteFields` (`confirm == nil`)、`Comments.Add`・`Edit`・`Delete`。札付きの道 (`WriteFields` の `confirm`・`Comments.Write` の `confirm`) は通す。入り口だけで断ると、入り口を足したときに抜けるため。
- MCP の `update_task` は、名前などを書く `tasks.UpdateHere` より前に、項目があって札が無ければ断る (`Apply` で断ると名前だけが残るため)。
- 手元だけのタスク・コメント、GitHub の Item は、上の道の中で対象外にする (4.2)。
- テスト: CLI と MCP の書き込みの道を全部、必須にして札なしで呼び、何も積まないことを確かめる表のテスト (道を足して漏らしたら落ちる)。

## 8. テスト

- app: コメントの札が変わるもの (本文、タスク、アカウント、op、今の本文) と変わらないもの。札付きの書き直しで、間に同期が本文を変えたら書かない (ストアのトランザクションの中で比べる)。必須で札なしを断り、何も積まない。手元だけは必須でも書ける。
- outbox・sync: `append_seps` の無い payload を空白として送る。改行区切りの追記を Asana の値に足し直す。空白と改行の追記の畳み込み。すでにあるかの判断 (空白・改行の両方)。
- MCP: 3 つの道具の `dry_run` の返事 (`links`・`asana: true`)、札付きで書く、札違い・空・`dry_run` と一緒を断る。`--require-confirm` で札なしの `add_comment`・`update_task` の項目を断り、名前だけの `update_task` は書ける。項目と名前を一緒に渡すと、名前も書かない。
- CLI: `comment add --dry-run` の文字と `--json`、`--confirm` で書く、`[write] require_confirm` で `cli` と `cli:agent` の両方を断る、必須でも `--dry-run` は通る、設定が壊れていれば断る。`--separator` の検査。
- TUI: 追記の欄の `tab` と見本、改行の ` ⏎ `。
- 攻撃: 見える文字と `href` が違うリンクが `links` に出る。`[x](javascript:alert(1))` が `unsafe_scheme: true` で出て、note が知らせる。`[佐藤](asana:user:1201)` が `mentions` に出る。同じ札の `add_comment` の 2 回目と、並行した 2 つの呼び出しで、コメントは 1 件だけ。`confirm` に長い文字列・制御文字を渡しても、比べて断るだけ。
- i18n: 新しい組が両方の言語を持つ (今の抜けの検査が見る)。

## 9. 決めること

1. **必須の設定の場所と名前**: (a) `[write] require_confirm` (新しい節) — おすすめ。書き込み全体の決まりで、`[mcp]` (MCP だけ) にも `[local]` (手元のもの) にも合わない。(b) `[mcp] require_confirm` を CLI も読む。
2. **CLI で人 (`cli`) にも効かせるか**: (a) 効かせる — おすすめ。エージェントは環境変数を変えて `cli` を名乗れるので、`cli:agent` だけにすると手すりにもならない。人のふだんの入り口は TUI で、CLI で書くときも `--dry-run` してから `--confirm` すればよい。(b) `cli:agent` だけ。
3. **追記の区切りの指定の単位**: (a) 呼び出しごとに 1 つ (`append_separator`) — おすすめ。1 回に区切りの違う追記を混ぜる場面が見当たらず、引数が単純。(b) 項目ごと (`append_custom_fields` の値を `{text, separator}` にもできる形)。
4. **フック `hook allow-local-only` が `dry_run: true` の呼び出しを許すか**: (b) 入れる — **ユーザーが決めた (2026-12-07)**。必須にすると 1 回の書き込みで許可の確認が 2 回になり、`dry_run` は何も書かないため。許すのは、`dry_run` が JSON の真偽値の `true` で、`confirm` が無いときだけにする。文字列の `"true"`・キーの重なった JSON・`confirm` との組み合わせは許さない (フックとサーバーの読み方がずれると、本番の書き込みが確認なしに通るため)。サーバーの側でも、`dry_run` の呼び出しが何も積まないことをテストで確かめる。Issue #189 で要望した人に確かめていて、答えで変えることがある。(a) 今回は入れない。
5. **環境変数で必須を外せること (4.5)**: (a) 文書に書いて受け入れる — おすすめ。store.db に印を置いても別の store で外せ、守りの境目は Claude Code の許可の確認のまま。(b) 印を store.db にも置き、どちらかが真なら必須にする (外すのは TUI だけ)。手間に比べて閉じられる穴が小さい。
6. **必須のときの `send_to_asana`**: (a) 対象外のまま文書に書き、別の Issue にする — おすすめ。`send_to_asana` は自分の `dry_run` を持ち、フック `allow-local-only` も許さない (Claude Code が毎回聞く) ので、利用者の目は通る。(b) 必須のとき `include_comments` と手元の項目の値の送り出しを断る。

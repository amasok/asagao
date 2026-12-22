# 設計: ローカルのタスクのコメントの権利と、動きの行の comment_gid (Issue #324)

## 1. 決めたこと

依頼者が決めたこと (3 つともおすすめどおり):

1. ローカルのタスクのコメントを消せるのは、書いた本人と TUI の利用者。
2. TUI の利用者も、ほかの書き手のコメントは直せない。直したいときは新しいコメントを書く。
3. `comment_gid` は `add_comment`・`edit_comment`・`delete_comment`・`send_comment`・`send_comment_auto` の行に付ける。ローカルのタスクのコメントと会話の両方。

この設計で決めたこと:

- 決まりは新しく作らず、会話の `desk.CanEditComment`・`desk.CanDeleteComment` をそのまま使う。確かめる場所も今と同じ `writableComment` の 1 か所 (2 章)。
- TUI の詳細では、断る操作をそもそも出さない (4 章)。
- MCP の `get_task` の `mine` を正しくする (3.3)。今のままだと「`mine: true` のものは直せる」という道具の説明が嘘になる。
- `cli` (人が CLI で書いた) と `tui` は別の書き手のまま。TUI で書いたコメントを `asagao comment edit` で直すことはできなくなり、逆も同じ (5 章)。会話と同じ決まりで、`cli` は人だと確かめられないため。
- 戻す行 (`restore`) には `comment_gid` を付けない (6.3)。

## 2. 断る条件

`internal/store/desk_comments.go` の `writableComment(g, edit)` で、会話だけだった確かめを、ローカルのタスクのコメントにも当てる。

| 操作 | できる書き手 | それ以外 |
|---|---|---|
| 直す | `by == created_by` | `NotAuthorError{Edit: true}` |
| 消す | `by == created_by`、または `by == "tui"` | `NotAuthorError{Edit: false}` |

ローカルのタスクのコメントで確かめる順は「ある → 送った・送っている途中でない → 付いているタスクに書ける → **書き手**」。先の理由があればそちらを返す。タスクが消えた・上げたときに、書いた本文を `desk-overwritten.jsonl` に残す今の動き (`notSaved`) を変えないため。書き手の確かめは `touchAnchorOf` の前に置く。断ったときはトランザクションごと戻り、本文・動きの行・`rev`・書き残し (`desk-deleted.jsonl`) のどれも変わらない。

`writableComment` を呼ぶのは次の 3 つだけなので、これで全部の入り口に効く。

| 呼び元 | 入り口 |
|---|---|
| `DeskEditCommentExpect` | TUI の書き直し、`comment edit`、`update_comment` (`confirm` ありも) |
| `DeskDeleteCommentExpect` | TUI の削除、`comment delete`、`delete_comment` (`confirm` ありも) |
| `DeskCommentRecord` | `--dry-run`・`dry_run` と、`confirm` の前の計算 (`Comments.Plan`) |

dry run は本番と同じ理由で断り、確認札を返さない。だれかの札を別の書き手が使っても、書き込みのトランザクションの中でもう一度確かめるので断る。

ローカルのコメントの編集・削除は承認待ちに入らない。ローカルの書き込みは outbox を通らず、`--require-approval` のサーバーでもすぐ書くため、「承認した人の権限で書く」場面は無い。まとめて書く `write_batch`・`batch run` にも、コメントの編集・削除の操作は無い。

## 3. CLI と MCP

### 3.1 断りの文

`readmodel.NotAuthorError` に `Thread bool` (会話の発言か) を足し、文を分ける。会話の文は変えない。

| | ローカルのタスクのコメント |
|---|---|
| 直す (日) | ほかの書き手 (AI claude) のコメントは直せません。新しいコメントとして書いてください |
| 直す (英) | Cannot edit what another writer (AI claude) said: write it as a new comment (会話と同じ) |
| 消す (日) | ほかの書き手 (AI claude) のコメントは消せません（消せるのは書いた本人と TUI だけです） |
| 消す (英) | Cannot delete what another writer (AI claude) said (only its writer and the TUI can) (会話と同じ) |
| MCP 直す | this local comment was written by mcp:claude-code; only they can change it (write a new comment instead) |
| MCP 消す | this local comment was written by mcp:claude-code; only they (or the user, in the TUI) can delete it |

書き手が `tui` のとき、今の `format.NotAuthor` は「ほかの書き手 (あなた)」と書く。この文が出るのは TUI 以外 (CLI) だけで、読むのは多くが AI なので、「あなた」が AI 自身に読める。`NotAuthor` の中だけ「TUI の利用者」/ "the TUI user" とする (会話の文でも同じ)。利用者が自分の TUI のコメントを CLI で直そうとしたときのために、直すほうの文の末尾に「（TUI で書いた本人は、TUI で直せます）」/ " (if you wrote it in the TUI, edit it there)" を足す。

MCP の文は書き手の名前をそのまま埋めている。古い版で書いたコメントには、改行や `│` を含む名前や、とても長い名前が残っていることがある。`NotAuthorError.Error` の中で `desk.OneLine` を通し、動きの `by` と同じ 64 文字で切る (会話の文でも同じ)。名前を比べるときは元の値のまま。

### 3.2 見え方

```console
$ asagao comment edit desk:5c1e… "承認しました"             # 書き手は cli:agent、コメントは tui が書いた
ほかの書き手 (TUI の利用者) のコメントは直せません。新しいコメントとして書いてください（TUI で書いた本人は、TUI で直せます）
$ asagao comment edit desk:5c1e… "承認しました" --dry-run   # 同じ文で断る。確認札は出ない
$ asagao comment delete desk:5c1e… --yes
ほかの書き手 (TUI の利用者) のコメントは消せません（消せるのは書いた本人と TUI だけです）
```

エラーの頭の付け方・終了コード・`--json` の形は、会話の発言を断るときの今の形のまま (上の例は頭を省いた)。MCP は `isError: true` で 3.1 の英語の文 (これも今の形)。

### 3.3 `get_task` の `mine`

`internal/mcpserver/tasks.go` の `getDeskTask` は、ローカルのタスクのコメントを全部 `mine: true` で返している。`update_comment`・`delete_comment` の説明と引数は「`mine: true` の自分のコメント」と書いているので、`created_by` が呼んだ本人 (`s.actor(ctx)`) のときだけ `true` にする (`localComment` と同じ式)。それ以外は、Asana のコメントと同じく項目が無い。道具の説明は変えなくて済む。

`redact` は、ローカルのタスクのコメントでは `mine` を見ないので変わらない。CLI の `task show --json` には `mine` が無く、書き手の名前が出ている。変えない。

## 4. TUI

TUI の書き手はいつも `tui` なので、消すのは全部でき、直せるのは「あなた」のコメントだけ。

ローカルのタスクの詳細 (今は、どのコメントにも「（enter で編集・削除）」が付く):

```text
コメント (2)
 AI claude  今日 14:03  （enter で削除）
  この手順で進めてよいですか？
 ──────────────────────────────
▸あなた  今日 14:20  （enter で編集・削除）
  承認します
```

自分のコメントで `enter` は今までどおり。ほかの書き手のコメントで `enter`:

```text
╭ コメント「この手順で進めてよいですか？」 ─────╮
│  ほかの書き手 (AI claude) のコメントは直せませ │
│  ん。新しいコメントとして書いてください        │
│                                                │
│ ▸ 削除する…                                    │
╰────────────────────────────────────────────────╯
```

- 「書き直す（エディタ）」を出さないので、エディタを開いて書いたあとに断られることは無い。書き手はコメントができたあと変わらないので、開いている間に権利が変わることも無い。
- いつもの癖で `enter` を続けて押しても、次は「削除する…」の確認で、既定は「やめる」。消えることはない。
- 削除の確認と、「ローカルの動き」から戻せる案内は今のまま。
- `c`・`C` (新しいコメント) と、`;` の会話の画面・`~` は変えない。

直すところ:

- `internal/tui/comment_edit.go`: `isMyComment` を `canEditComment`・`canDeleteComment` に分ける。ローカルなら `desk.CanEditComment(desk.ByTUI, 書き手)`・`desk.CanDeleteComment(desk.ByTUI, 書き手)`、Asana なら 2 つとも今の「自分のコメント」。`openCommentActions` は消せないなら何もせず、直せないなら `body` に断りの文を入れて「書き直す」を外す。
- `internal/tui/view.go` (詳細のコメントの行): 選べるのは `canDeleteComment`。案内は直せるなら今の文、直せないなら「（enter で削除）」/ "(enter: delete)"。
- `capability.OpAnyComment` は「どのコメントも利用者のもの」という意味で、嘘になる。`OpCommentByActor` (コメントの書き手はログインでなく入り口の名前で見る) に名前と注釈を変える。表の値は同じ。

## 5. だれが書いたことになるか

`created_by` は、コメントを足したときに 1 回決まり、どの処理も書き換えない。

| 場面 | `created_by` | 直せる人 (消せるのはこの人と TUI) |
|---|---|---|
| 上げている途中 | そのまま | だれも直せず消せない (今のまま。書き手より先に断る) |
| 上げ終えた | ローカルの行は消え、Asana のコメントになる | Asana の決まり |
| 上げるのに失敗して戻った | そのまま | 書いた本人 |
| 上げずに残り、「メモ」に移した | そのまま (`task_gid` だけ変わる) | 書いた本人 |
| `copy_to_local`・`~` で Asana から写した | 写した人 (元の名前は `source_by` と本文の頭) | 写した人。Asana で書いた人の名前とは比べない |
| 消したあと戻した | 書き残しのまま (同じ gid) | 書いた本人。戻した人ではない |
| エージェントとの会話の案から作った | 作る操作をした入り口 | その入り口 |
| 空 (列の既定値。今の入り口は空の書き手を断るので、ふつうは無い) | 空のまま | だれも直せない。TUI は消せる。断りの文の名前は `?` |

- **内部の処理**: 上げる・付け替える・戻す・照合する・メモに移す・写す・まとめて消す・戻すは、SQL を直に実行し、`writableComment` を通らない。そこに書き手の確かめを足さない。`DeskDeleteTask`・`DeskDeleteProject`・`DeskDeleteAnchored` も今のまま、中のコメントをだれが書いたものでも消す。
- **`cli` と `tui`**: 同じ人が使っていても別の書き手なので、TUI で書いたコメントは CLI では直せず、消せない。CLI で書いたコメントは、TUI では消せるが直せない。`cli` は、エージェントが印を消しても名乗れる名前なので、`tui` と同じには扱わない。文書に書く。
- **名前が変わったとき**: MCP のクライアントが名乗る名前を変えると、前の名前で書いたコメントは直せない。新しく書くか、TUI で消す。

## 6. 動きの行の `comment_gid`

### 6.1 記録

移行 47 (`internal/store/schema.go` の末尾。番号は取り込むときにリーダーが確かめる):

```sql
ALTER TABLE desk_activity ADD COLUMN comment_gid TEXT NOT NULL DEFAULT '';
```

`activityRow` に `comment` を足し、次の 4 か所で `w.log` の代わりに `w.logRow` へ渡す。書き込みと同じトランザクションなので、行とコメントは食い違わない。

| 行 | 書く所 | 入る gid |
|---|---|---|
| `add_comment` | `DeskAddCommentExpect` | 足したコメント |
| `edit_comment` | `DeskEditCommentExpect` | 直したコメント |
| `delete_comment` | `DeskDeleteCommentExpect` | 消したコメント |
| `send_comment`・`send_comment_auto` | `DeskSendComment` | **ローカルの**発言 (`desk:…`)。Asana にできるコメントの gid ではない |

いつも `desk:` の gid で、`get_task` の `comments[].gid`・`get_local_thread` の gid と同じもの。索引は付けない (これで絞らない)。

### 6.2 読み出し

`DeskActivity`・`LocalActivityItem`・`watchLine` に `comment_gid` (空なら省く) を `task_gid` の次に足す。

```jsonl
前 {"source":"local","seq":1050,"at":"…","op":"edit_comment","task_gid":"desk:8f3a…","project_gid":"desk:0b1c…","project_gids":["desk:0b1c…"],"by":"mcp:claude-code"}
後 {"source":"local","seq":1050,"at":"…","op":"edit_comment","task_gid":"desk:8f3a…","comment_gid":"desk:5c1e…","project_gid":"desk:0b1c…","project_gids":["desk:0b1c…"],"by":"mcp:claude-code"}
```

`local activity --json` と `list_local_activity` の行にも同じ項目が入る。本文は出さない。ほかの行・`gap`・更新前に書いた行は 1 文字も変わらない (列の既定値が空で、項目を省くため)。文字の行と TUI は変えない。

### 6.3 付けない行

- `restore`: 依頼の 5 つに無い。戻したコメントは同じ gid なので、`delete_comment` の `comment_gid` を覚えていれば、タスクか会話を読み直して戻ったことが分かる。
- 会話の発言を送ったあとの行 (`sent`・`maybe_cleared`・戻る行): 発言 1 つについての行だが、依頼の 5 つに無い。どの発言が送れた・戻ったかは、`get_local_thread` の `sent_to_asana` で分かる。文書にも書く。
- `delete_task`・`delete_project`・`delete_anchored`・写す行・タスクを上げる行: 1 行にコメントがいくつも関わるか、タスクについての行。今のまま。
- TUI の「戻す」(`RestoreActivity`・`deskDeletedOf`) は、今の時刻での突き合わせのまま。更新前の行も戻せる必要があり、2 通りにする理由が無い。

### 6.4 MCP の説明の大きさ

今 46,980 文字、上限 47,000。`list_local_activity` の説明を次のように変え、**増やさない** (今 1,016 文字)。

- `the local-only data (on this computer only)` → `the local-only data`
- `section_gid or project_gid), ` の後に `comment_gid (a comment row's), ` を足す
- `lane and local_project_gids are absent for none` → `lane, comment_gid and local_project_gids are absent for none`
- `read a thread with get_local_thread, a local task with get_task.` → `read them with get_local_thread or get_task.`

ほかの道具の説明は変えない (3.3)。

## 7. 移行と互換

- 移行 47 は列を足すだけ。コメントの行は書き換えない。前からあるコメントにも、その `created_by` で同じ決まりがすぐ効く。
- 使い勝手が変わるのは次の 4 つ。リリースの説明に書く: (1) TUI でほかの書き手のコメントを直せない、(2) AI・CLI がほかの書き手のコメントを直せず消せない、(3) TUI と CLI は別の書き手、(4) `get_task` の `mine` が自分のものだけになる。
- 更新前から動いている asagao のプロセスからは、終わるまで今までどおり直せる (守りではないので許す)。そのプロセスが書いた行には `comment_gid` が付かない。

## 8. 文書

日本語版と `docs/en/` を同じコミットで直す。

| 場所 | 内容 |
|---|---|
| `docs/local.md` (192 行あたりと、ローカルのタスクの説明) | 決まりはタスクのコメントと会話で同じ。TUI と CLI は別の書き手。同じ名前 (`cli:agent` どうし、同じ `mcp:<名前>`) は区別しない。**守りではなく、うっかりの書き換えを防ぎ、後から追うためのもの** |
| `docs/local.md` (376・390・416 行あたり) | JSON の例と `comment_gid` の説明 (付く行、`desk:` の gid、更新前の行には無い、`restore` と送ったあとの結果の行には無い。どの発言かは会話を読む) |
| `docs/local.md` (「書き足した内容がメモに移った」) | メモのコメントも、直せるのは書いた本人だけ |
| `docs/tui.md` (1124 行あたり) | 「だれが書いたものでも書き直し・削除ができます」を直す |
| `docs/mcp.md` (100・319・343 行あたり) | `comment_gid`、`mine`、コメントの決まり |
| `docs/cli.md` (183 行あたり) | ローカルのコメントの決まりへの案内 |

## 9. テスト

直す前のコードで失敗するものにする (4・6 の一部は、今の動きを壊さないことの確かめ)。

1. store: `mcp:a` のコメントを `mcp:b`・`cli:agent`・`cli`・`tui` が直す → `ErrNotAuthor`、本文・`rev`・動きの行がそのまま。`mcp:a` は直せる
2. store: `mcp:b` が `mcp:a` と `tui` のコメントを消す → 断り、`keep` が呼ばれない。`mcp:a` のコメントは `mcp:a` と `tui` が消せる
3. store: `DeskCommentRecord` が 1・2 と同じ答え。別の書き手の `CommentExpect` (札) でも断る
4. store: 断る順。上げている途中・上げた・消えたタスクのコメントは、ほかの書き手でも今と同じエラー
5. store: 書き手が空の行 → だれも直せず、`tui` は消せる
6. store: 上げてメモに移したコメント・戻ったコメント・写したコメント・消して戻したコメントの `created_by` と、直せる人 (5 章の表)。ほかの書き手のコメントを含むタスク・プロジェクトの削除と、上げる・戻すが通る
7. store: 5 つの op の行の `comment_gid` (タスクのコメントと会話)。ほかの op は空。移行 46 の store を開くと前の行は空で読める
8. app・cli・mcp: `comment_gid` が 3 つの出口に出て、前の行と `gap` では項目が無く、本文が出ない
9. cli・mcp: 直す・消す・dry run・confirm が 3.1 の文で断る (日英)。`tui` が書いたものの文に「あなた」が出ない。改行・`│`・制御文字入りや長い名前の書き手でも、MCP の文は 1 行で名前は 64 文字まで
10. mcp: `get_task` の `mine` が自分のコメントだけ。`TestToolListBudget` が上限のまま通る
11. tui: ほかの書き手のコメントは案内が「（enter で削除）」、選び窓に「書き直す」が無く断りの文が出る、エディタが開かない、削除して戻せる。自分のコメントは今のまま。英語でも。低い画面でも「削除する…」が見える

今のテストのうち、ほかの書き手のコメントを直す・消しているもの (`store/desk_test.go` の `TestDeskComments`、`mcpserver/redact_copy_attack_test.go`、`tui/desk_fixes_test.go` の `TestDeskActivityPutsBackDeletes`) は、書いた本人が直す・消す形に変える。

# #327: GitHub の Item にコメントを書く

## 1. 調べたこと

GitHub の公開 GraphQL スキーマで確かめた。

- `addComment(input: {subjectId, body})`。`subjectId` に渡せるのは `Issue` と `PullRequest` だけ。返りは `commentEdge.node`。
- 下書き (`DraftIssue`) には `comments` が無い。下書きにはコメントを書けない。
- `clientMutationId` の説明は「要求した側の目印」だけで、二重の投稿を防ぐとは書かれていない。照合は今と同じく本文の印で行う。
- `Issue.comments`・`PullRequest.comments` は `orderBy: {field: UPDATED_AT}` を取れる。`IssueComment` には `viewerDidAuthor`・`body`・`createdAt`・`updatedAt` がある。

## 2. 画面

```
╭ コメント ─────────────────────────────────────── GitHub  acme/web#12 ╮
│ 再現しました。Safari だけで起きます。▌                               │
│                                                                      │
│ この Issue を見られる人の全員に見えます。@名前 と書いた人に知らせが  │
│ 届きます                                                             │
╰──────────────────────────────────────────────────────────────────────╯
 enter 送る   shift+enter 改行   esc やめる
```

- `c` は、Item の一覧・ボード・詳細のどこでも、カーソルの下の 1 件に効く。キーの扱い (`enter`・改行・貼り付け・書きかけ) は今の書く窓のまま。⌂ のタブは出さない (GitHub の Item にはローカルの会話が無い)。
- `enter` で送る。確かめの窓は出さない (Asana のコメントと同じ)。行き先は窓の頭に出し続ける。
- 下書きの上では窓を開かず、「下書きにはコメントを書けません。Issue にすると書けます」。
- 印があるときの `c` も、今と同じくカーソルの 1 件だけ。
- 送る前のコメントは、詳細の会話の末尾に「未送信」と付けて出す (outbox から描く)。「未送信」のタブにも `コメント → acme/web#12` で出る。直すことはできず、`d` で取り消す。
- 送れたら、その Item の詳細を取った時刻を消し、次に開いたときに取り直す。印は、画面にも `--json` にも出さない。

## 3. 積む

outbox の種類 `github.add_comment` を 1 つ足す。表の列は変えない。

| 欄 | 中身 |
|---|---|
| `task_gid` | `gh:PVTI_…` |
| `content` | Issue か PR の id。キャッシュの `content_id` から取り、引数では受けない |
| `repo`・`number`・`item_name` | 積んだときの行き先。画面・承認・未送信の一覧は、キャッシュではなくここから描く。承認の指紋に入る |
| `body` | 署名と印を付けた、送る本文そのもの |
| `marker`・`viewer`・`by` | `github.create_issue` と同じ |
| `server_at`・`cursor`・`seen` | 照合の続き。今と同じく承認の指紋から外す (`push_approval.go` の `pushWritten` に足す。漏れると承認が毎回「中身が違う」で止まる) |

- **今の「作るもの」の関数は、仮の Item (`gh:new:…`) を本物に付け替える前提でできている。** 検査 (`checkGitHubSend`)・完了 (`GitHubCreateMade`)・失敗 (`sendFailed`) には乗せず、コメント用を別に書く。送り始め・照合の続き・回数の数え方は共通のものを使い、対象の種類に足す。完了は行を消して詳細の時刻を消すだけ。
- `Creates: true`。コメントどうしはまとめない。取り消しは行を消すだけ。
- 書ける相手は、設定にある Project の、キャッシュにある Issue と PR。Project を変える権利 (`can_update`) は見ない (コメントの権利はリポジトリのもので、別だから)。断るのは GitHub に任せる。
- 本文: 空と空白だけを断る。書く人の文は 60,000 文字まで。署名と印を足して 65,536 文字まで。改行とタブのほかの制御文字と、正しくない UTF-8 を断る。`StripGitHubMarkers` で印の始まりを取り除く。Markdown はそのまま送る。
- エージェントの本文は、閉じていない ``` の囲みと HTML のタグ、HTML のコメント、中身の読まれ方が違うタグ (`<style>`・`<svg>` など) があれば断る (コードの中は構わない)。末尾の署名がその中に入り、GitHub で見えなくなるため。人が承認で書き換えた本文は、人が見ているので断らない。

## 4. 送る

今の `push_send.go` の道に入れる。上限 (作る 10 回/分・100 回/時、書き込みの間 1 秒)・休み・アカウント違いは、作るものと合わせて同じ数え方をする。

1. 初めて送る行は `addComment` を呼ぶ。答えの id が正しければ済み。
2. 答えが無ければ `verify` にし、次に送る前に探す。`comments(first: 50, orderBy: {field: UPDATED_AT, direction: DESC})` を新しい方から読み、`viewerDidAuthor` が真で、本文の末尾に行の印があるものを探す。
3. 見つかれば済み。最後まで読んだか、そのページの `updatedAt` が「最初に送った GitHub の時刻 − 2 分」より古くなったら、探し切ったとする。コメントの `updatedAt` は作った時刻より前にならないので、これで見落とさない。GitHub の時刻が分からない行は、最後まで読む。
4. 送り直すのは、最後に送ってから 1 分たったあとに、**頭から始めて**探し切り、無かったときだけ。前の回の続き (`cursor`) から読み終えたときは、続きを消して次の回に頭から読み直す。読んでいる間に現れたものを見落とさないためで、今の「作るもの」より 1 回多く読む。読み切れなければ送らない。
5. 同じ Issue への前のコメントが照合待ちの間は、後ろのコメントを送らない (順が入れ替わるため)。
6. 断られたら (会話のロック、アーカイブ、権限なし、Issue が消えた) 「失敗」にし、GitHub の理由を今と同じ長さで残す。Project を「書けない」にも、Item を「消えた」にもしない。
   照合で読むこと自体を断られたときも同じ。GitHub が答えたのに読めなかったとき (大きすぎる、GitHub の中のエラー) は、その行だけを照合待ちのまま残して知らせ、ほかの変更は送る。
7. トークンの権限 (scope) が足りないときも、**その行だけを「失敗」にし**、要る権限を出す。今の作るものと違い、GitHub への送信の全部は止めない。Project だけを書けるトークンの人が、フィールドの変更まで送れなくなるため。

## 5. CLI と MCP

- 今の `add_comment` の入り口に `gh:PVTI_…` を渡せるようにする。`update_comment`・`delete_comment` と `write_batch` は、今までどおり断る。
- **書けるのは `[github] repos` のリポジトリだけ。** Issue を作るときと同じ範囲にする。Project には、よその公開リポジトリの Issue も入れられるため。TUI には、この限りを付けない。
- **先に dry run がいつも要る** (`[write] require_confirm` が切でも)。GitHub に出たコメントは asagao から消せないため。GitHub に送る今の 2 つの仕組みを使い、Asana のコメントの札 (`comments_confirm.go`) は使わない。
  - MCP: `send_to_github` と同じ札 (乱数、プロセスの中だけ、10 分、1 回)。`dry_run: true` が、行き先・本文の全部・知らせが届く相手の説明・札を返す。
  - CLI: `RememberGitHubDryRun` / `TakeGitHubDryRun` と同じ形 (札は無く、10 分以内の同じ `--dry-run` を 1 回使う)。
  - 比べる中身は、相手の id・`repo#番号`・送る本文 (印を除く)。
- エージェントが書いたものには、今の `desk.GitHubSignature` の 1 行を付ける。`agent_comment_footer` は Asana のコメントの設定なので使わない。
- MCP は、1 つのサーバーで 1 時間に 10 回まで。`asagao hook allow-local-only` は許可しない。
- `approval = "required"` なら承認を待つ。承認の画面 (TUI と Web) には行き先と本文の全部を出し、本文だけを書き換えられる。書き換えの決まりは `github.create_issue` の本文と同じ: 印は asagao が付け直し、署名は本文の 1 行として見えていて、そのまま残る (二重に付けない)。

## 6. テスト

偽の GitHub で: 作ったあと答えが来ない (mutation は 1 本)、作られていない (30 秒後は送らず 90 秒後に 1 本)、ほかの人が同じ印を書いた、印の後ろに文を足された、照合の途中で読む上限に当たる、アカウントを替えた、会話のロック。本文に印の始まりを書く、制御文字、65,536 文字。下書き・キャッシュに無い id・`repos` に無いリポジトリ。札なし・札の使い回し・dry_run のあとの変更。承認で本文だけ書き換える (署名が 1 行のまま)。承認したあと送る前に照合の続きが書かれても止まらない。積んだあとに同期で Item の中身が替わる・消える (行き先は積んだときのまま)。scope の足りないコメントとフィールドの変更が一緒にある (フィールドは送れる)。

## 7. 触るファイル

`internal/domain/outbox/github_send.go`・`internal/domain/approval/fields.go`・`internal/github/send.go`・`internal/ghsync/push_send.go`・`push_approval.go`・`internal/store/gh_send.go`・`approvals_edit*.go`・`internal/app/comments*.go`・`ghfields.go`・`internal/mcpserver/comments.go`・`desk_github.go`・`internal/cli/write.go`・`internal/ui/format/ghwrite.go`・`internal/tui/writewindow.go`・`ghwrite.go`・`ghprojects.go`・`verbhints.go`

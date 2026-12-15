# 設計: 手元のタスクにも PR を結び付ける (Issue #263)

## 1. 決めたこと (Issue の「設計で決めること」への答え)

| 問い | 決めたこと | 理由 |
|---|---|---|
| 手で結ぶだけか、本文・ブランチ名の `desk:` からも自動で結ぶか | **両方**。本文・タイトルの `desk:<16 桁>` と、ブランチ名の `desk-<16 桁>` から結ぶ (3 章) | エージェントは PR を作るときに本文へ id を書くのがいちばん手軽。Asana のタスクと同じ使い方にそろう |
| Asana・GitHub に送ったとき引き継ぐか | **Asana は引き継ぐ** (本物の gid に付け替わるのと同じトランザクションで行を移す)。**GitHub は引き継がない** (下見で件数を知らせ、行は消さずに残す) (5 章) | Asana のタスクには PR の節がある。GitHub の Item には無い |
| PR 欄との食い違い | **手元のタスクでは比べない**。上げたあとは Asana のタスクとして比べる | 手元のタスクには Asana の PR 欄が無い。手元のカスタムフィールドの値は Asana に無い値なので、比べても「書き忘れ」の合図にならない |
| AI から結べる PR の制限 | **今と同じ** (2 章)。加えて、手元のタスクを経由しても TUI の決めたことを覆せないようにする (5.2) | Issue のとおり |

## 2. 手で結ぶ・外す

### 2.1 受け付けるタスク

`ManualLinks.task` (`internal/app/pulllink_manual.go`) を次のようにする。

| タスクの gid | 今 | これから |
|---|---|---|
| Asana の gid (`gid.IsServer`) でキャッシュにある | 結ぶ | 結ぶ (変えない) |
| `desk:…` で手元にある (上げていない・照合待ちも含む) | `ErrLinkTask` | **結ぶ** |
| `desk:…` で上げている途中・上げた後・GitHub に送った後 | `ErrLinkTask` | `readmodel.DeskSentError` (今の手元の書き込みと同じ文。上げた先の gid を挙げる) |
| `desk:…` で手元に無い (消した・無い) | `ErrLinkTask` | `ErrLinkTask` |
| `local:…`・`gh:…`・それ以外 | `ErrLinkTask` | `ErrLinkTask` |

`ErrLinkTask` の文は「結べるのは、キャッシュにある Asana のタスクか、手元のタスク (desk:) だけです (タスクの gid を指定してください)」に変える (英語も)。

**確かめはトランザクションの中でもう一度する**。`ManualLinks.task` は早く断るためだけに使い、`SetPullLink` の中で、手元のタスクが今もあって送り終えていないこと (`deskNotDone` と同じ条件、かつ上げている途中でないこと) を確かめる。外の確かめと書き込みの間に上げ終える (5 章で行を移す) と、移したあとに手元の gid の行ができて迷子になるため。中で断ったときは `readmodel.DeskSentError` を返す。

### 2.2 変えないこと

- PR の受け付け方 (`ParsePullSpec`)、GitHub から取る手順、つながらないときは何も書かない。
- AI (MCP・CLI) が結べる PR は、キャッシュにある PR・見るリポジトリの PR・自分が作った PR だけ。ほかは保存せず「この PR は結べません」。
- TUI が外した組を AI は結び直せず、TUI が結んだ組を AI は外せない。AI が外したものは「AI が外した結び付け (n)」に出る。
- 1 つのタスクに手で結べる PR は 20 個まで (手元のタスクも、その gid ごとに数える)。
- MCP の 2 つのツールは 1 プロセスで 1 時間に 60 回まで。`--read-only` で隠す。`asagao hook allow-local-only` の許可には入れない。

### 2.3 store の変え方 (`internal/store/links.go`・`gh_view.go`)

`item_links` の `ref` の行の `dst_place` を、タスクの gid から決める (`asana` か `desk`)。今 `dst_place = 'asana'` と書いている所を、置き場所を引数で受けるか、`dst_place IN ('asana','desk')` にする。

| 関数 | 変え方 |
|---|---|
| `SetPullLink` | `w.Task` の置き場所で `dst_place` を決める。手元なら 2.1 の確かめをトランザクションの中で行う。上限の数え方も同じ置き場所で |
| `PullLinked` | 同上 |
| `TaskPulls` | `dst_place IN ('asana','desk')` (gid は重ならないので、gid だけで引ける) |
| `PullsRemovedByAI` | 同上 |
| `GitHubLinkedTasks` (`pr show` の「結び付いたタスク」) | 手元の行は、手元のタスクが今あって送り終えていないものだけ出す (5.3 の残した行を出さない) |
| `replaceRefsTx` | 3.3 |

## 3. 本文・ブランチ名から自動で結ぶ

### 3.1 読む形 (`internal/domain/commitref/pull.go`)

| 書く場所 | 形 | 例 |
|---|---|---|
| タイトル・本文 | `desk:` と 16 桁の 16 進数 (小文字)。前が英数字・`_`・`:` でなく、後ろが英数字・`_` でない | `desk:8f3a1c0e5b7d2a94` |
| ブランチ名 | `-`・`_`・`/`・`.` で区切った部分が `desk` (大文字小文字を区別しない) で、その次の部分が 16 桁の 16 進数 | `feat/desk-8f3a1c0e5b7d2a94-login` |

- `Ref` に `DeskID string` (`desk:` を付けた形) を足す。`refKey` は `desk:` の形で重ねない。1 つの PR で読む参照は今と同じ 50 個まで (`MaxPullRefs`)、本文は先頭 64 KiB まで。
- git のコミットのメッセージを読む `Parse` は変えない (コミットから手元のタスクを完了にはしない)。`ParseText`・`ParseBranch`・`ParsePull` だけが読む。
- ブランチ名は `:` を含められないので `desk-` の形にする。`desk` の部分を求めるのは、コミットの短い SHA などの 16 進数を取り違えないため。

### 3.2 解決 (`internal/app/pulllinks.go` の `Resolve`)

| 手元のタスクの状態 | 結ぶ先 | もう一度試すか |
|---|---|---|
| 手元にある (上げていない・照合待ち・上げている途中) | その `desk:` | 試さない (解決済み) |
| Asana に上げ終えた | 上げた先の Asana の gid (キャッシュにあれば) | キャッシュに無ければ次の同期で試す |
| GitHub に送り終えた・手元に無い (消した・別の PC の id) | 結ばない | 試さない |

- store に `DeskRefTargets(ctx, ids) (map[string]string, error)` を足す (`PullLinkStore`)。`desk_tasks` と `sent` の行から上の表を返す。消した手元のタスクも「手元に無い」として扱う。手元のタスクの id は 64 ビットの乱数なので、別の PC の id がこの PC で当たることはない。
- 外の人の PR でも結ぶ (Asana の gid と同じ扱い)。結んだ PR には今と同じく「外の人の PR」の印が付く。手元の id を知られていないと結べないので、当たる範囲は Asana の gid より狭い。

### 3.3 書き込み (`SetGitHubRefs`・`replaceRefsTx`)

- `tasks` に Asana の gid と `desk:` の id が混ざって来る。`replaceRefsTx` は `(dst_place, dst_id)` の組で比べて入れ直す (今は `dst_place = 'asana'` に絞っている)。
- **トランザクションの中で、手元の id を `sent` の行に通して読み直す**: 3.2 の解決とこの書き込みの間に上げ終えていたら、上げた先の gid に替える。GitHub に送り終えていたら書かない。解決と書き込みの間に 5 章の移しが入っても、行が迷子にならないため。
- 前に取った PR の `refs` は、次に PR が変わって取り直したときに読み直す (移行で全部を読み直すことはしない)。

## 4. 見る (TUI・CLI・MCP)

GitHub を使っていないときは、Asana のタスクと同じく何も出さない。

### 4.1 TUI の詳細 (`internal/tui/model.go` の詳細を読む所、`pulls.go`・`detailnav.go`)

今は `!d.Place.IsDesk()` のときだけ `PullsOfTask` を読む。手元のタスクでも読み、同じ節を出す。

```
 ⌂ 手元だけ — Asana には送りません
   作った人 AI claude-code · 最後に変えた人 あなた 3 分前
 ログイン画面の直し
 ────────────────────────────────────────────────
 期日      12/18
 プロジェクト ⌂ 作業メモ
 ────────────────────────────────────────────────
 プルリクエスト (1)                                     GitHub · 3 分前
 › amasok/asagao#270 ログイン画面のエラーの文を直す    (AI が結んだ) レビュー中
     レビュー  依頼中 @alice
     CI 成功
   ＋ PR を結び付ける
 ────────────────────────────────────────────────
 コメント (2)
```

- 行の操作 (`enter`: レビューを読む・ブラウザで開く・取り直す・結び付けを外す) と「AI が外した結び付け (n)」は Asana のタスクと同じ。
- PR 欄との食い違いの行は出さない。
- 上げている途中 (`⇡`) のタスクの詳細では、節は出すが「＋ PR を結び付ける」は出さない (選ぶと今の「Asana に上げている途中です」と同じ断り)。

### 4.2 TUI の一覧 (`internal/tui/pulls.go` の `pullBadges`)

手元の行の gid も集めて `PullBadges` に渡す。印は Asana のタスクと同じ。

```
 ⌂ 作業メモ — Asana には送りません (3)
   ログイン画面の直し              12/18  [PR レビュー中]   AI·2分
   設定の読み込みを速くする                [PR 要修正 2 CI失敗]
   調べもの: passkey
```

検索など混ざった一覧の手元の行 (行頭に `⌂`) にも出す。

### 4.3 CLI

```
$ asagao pr link desk:8f3a1c0e5b7d2a94 amasok/asagao#270
amasok/asagao#270 を desk:8f3a1c0e5b7d2a94 に結び付けました

$ asagao pr link desk:8f3a1c0e5b7d2a94 amasok/asagao#270    # 上げ終えた後
エラー: この手元のタスクは Asana に上げました (1209876543210)。そちらを指定してください
```

- `pr link`・`pr unlink` の `<task-gid>` に `desk:…` を受ける (ヘルプの文と例に足す)。
- `task show desk:…` に「プルリクエスト:」を出す (Asana のタスクと同じ形)。`--json` に `pull_requests`。`pr_field_mismatch` は出さない。
- `pr show desk:…` (タスクの PR をまとめて見る) で手元の gid を受ける (`internal/cli/pr_show.go` の `taskGIDRe` に `desk:` の形を足す)。

### 4.4 MCP

- `link_pull_request`・`unlink_pull_request` の `task` に `desk:…` を受ける。説明の文に「手元のタスク (desk:) も」と足す。
- `get_task` の手元の道 (`getDeskTask`) で `pull_requests` を返す (Asana の道と同じ形)。
- `get_pull_request_reviews` の `task` に `desk:…` を受ける (`internal/mcpserver/pull_reviews.go` の `taskGIDRe`)。
- `list_tasks` は今も PR を返さない。変えない。

```json
{"task": {"gid": "desk:8f3a1c0e5b7d2a94", "name": "ログイン画面の直し", "local_only": true, "...": "..."},
 "pull_requests": [{"id": "gh:PR_kwDO...", "repo": "amasok/asagao", "number": 270, "state": "OPEN",
   "status": "in_review", "link": "manual", "actor": "mcp:claude-code", "external": false, "...": "..."}]}
```

## 5. 送ったときの結び付き

### 5.1 Asana に上げ終えたら移す (`internal/store/links_send.go` の `repointSendTx`)

上げ終える (`sent` の行が `done` になり、本物の gid に付け替わる) のは `repointSendTx` の 1 か所 (上げる・照合で見つかった・戻すときの照合)。ここで、`src` が手元のタスクで行き先が Asana なら、同じトランザクションで次を行う。

1. `kind = 'ref' AND dst_place = 'desk' AND dst_id = <手元の gid>` の行 (本文から読んだもの・手で結んだもの・外したもの) を選ぶ。
2. 上げた先 (`dst_place = 'asana' AND dst_id = <本物の gid>`) に同じ `(src_id, origin)` の行が無ければ、`dst_place`・`dst_id` を書き換える (`actor`・`state`・`created_at` はそのまま)。
3. あれば 5.2 で 1 つにし、手元の側を消す。

サブタスクごと上げたときは、サブタスクそれぞれの `repointSendTx` で移る。上げている途中・照合待ち・手元に戻したときは移さない (手元のタスクのまま)。

```mermaid
flowchart LR
    D["desk:8f3a… の結び付き<br>(本文 / 手で / 外した)"] -- "上げ終えた<br>(repointSendTx と同じ tx)" --> A["1209… (Asana) の結び付き"]
    D -- "GitHub に送り終えた" --> K["行は残す (出さない)"]
    D -- "上げられず戻った" --> D
```

### 5.2 同じ組が両方にあるとき

上げた先がもともと Asana にあったタスク (照合で見つかった) なら、同じ PR の行が両方にあり得る。

| origin | 残すもの |
|---|---|
| `text` | Asana の側 (次に PR が変わったとき読み直す) |
| `manual` | `actor` が `tui` のほう。両方 `tui`・両方 AI なら `updated_at` の新しいほう |

TUI の行を AI の行で上書きしないので、AI が手元のタスクに結んでから上げても、TUI が外した組は外れたまま。移したあとに手で結んだ PR が 20 個を超えても消さない (上限は新しく結ぶときだけ数える)。

### 5.3 GitHub に送ったら引き継がない

- 行はそのまま手元の gid に残す (消さない。出す所が無いので見えない)。`GitHubLinkedTasks` (2.3) も出さない。
- 送る前の下見に件数を出す。

```
GitHub に送る: ログイン画面の直し → ◇ amasok/1 (下書き)
  サブタスク 2 件は本文のチェックリストに、コメント 1 件はメモに移します
  結び付いた PR 1 件は引き継ぎません (GitHub の Item には PR を結べません)
送りますか? [y/N]
```

- CLI の `task send … --github-project … --dry-run`、MCP の `send_to_github` の `dry_run` の結果にも同じ文と `pull_requests_not_carried: <n>` (0 なら出さない)。

### 5.4 消す・戻す

手元のタスクを消しても行は消さない。「⌂ 手元の動き」から同じ gid で戻すと、そのまま出る。消しているあいだは出す所が無い (`GitHubLinkedTasks` も、手元に無いものは出さない)。

## 6. 文書

| 文書 | 変えること |
|---|---|
| `docs/github.md` (`docs/en/github.md`) | 「タスクとの結び付け方」: 書き方の表に `desk:<16 桁>`・ブランチ名の `desk-<16 桁>`。「結ぶのは、Asana のキャッシュにあるタスクと、この PC の手元のタスクです」。手で結ぶの表の `<タスクの gid>` に `desk:…`。「PR 欄との食い違い」は今の「手元のタスクは比べない」のまま |
| `docs/local.md` (`docs/en/local.md`) | 手元のタスクで使える項目に「PR の結び付き」。「上げる」に「結び付いた PR は上げた先に移る」、「GitHub に送る」に「引き継がない」。消す・戻すで行が残ること |
| `docs/tui.md` (`docs/en/tui.md`) | 「プルリクエスト」の節の 1 行目に「手元のタスクにも出ます」。印の一覧は変えない (同じ印) |
| `docs/mcp.md` (`docs/en/mcp.md`) | `link_pull_request`・`get_pull_request_reviews` の `task` に `desk:…` |
| `docs/cli.md` (`docs/en/cli.md`) | `pr link`・`pr unlink`・`pr show` の引数 |

## 7. 段階

| 段 | 中身 | 主に触るファイル |
|---|---|---|
| 1 | 手で結ぶ・外すと、上げたときの移し (2 章・5 章)。CLI・MCP の `pr link`/`link_pull_request` は app を通るのでここで手元を受ける | `internal/app/pulllink_manual.go`・`text_github.go`、`internal/store/links.go`・`gh_view.go`・`links_send.go`、`internal/app/desk_github.go` (下見の件数)、`internal/mcpserver/pulls.go` (説明の文)、`internal/cli/pr.go` (ヘルプ) |
| 2 | 見る (4 章) と文書 (6 章の手で結ぶ分) | `internal/tui/model.go`・`pulls.go`・`detailnav.go`・`desk*.go` (詳細の節)、`internal/cli/task.go`・`pr_show.go`、`internal/mcpserver/tasks.go` (`getDeskTask`)・`pull_reviews.go`、docs |
| 3 | 本文・ブランチ名から自動で結ぶ (3 章) と文書 (6 章の書き方の表) | `internal/domain/commitref/pull.go`・`commitref.go`、`internal/app/pulllinks.go`、`internal/store/links.go`・`gh_pulls.go`、`internal/readmodel/github.go`、docs/github.md |

段 1 だけでは画面に出ない (CLI・MCP の `--json` の結果と `get_pull_request_reviews` には出る) ので、段 1・2 は同じリリースに入れる。段 3 は単独でもよい。

## 8. 受け入れ条件 (テスト)

1. `pr link desk:<手元> o/r#7` で `item_links` に `dst_place='desk'` の `manual` の行ができ、`task show desk:… --json` の `pull_requests` に出る。`pr unlink` で `removed` になり出なくなる。
2. 上げている途中・上げた後の手元のタスクに `link_pull_request` を呼ぶと、上げた先の gid を挙げたエラーで、行は増えない。
3. **競合**: `ManualLinks.task` を通ったあと、`SetPullLink` の前に上げ終えた (store の偽で間に `repointSendTx` を入れる) とき、`SetPullLink` は断り、手元の gid の行は残らない。`SetGitHubRefs` も同じ (上げた先の gid に替えて書く)。
4. **移し**: 手で結んだ・本文から読んだ・AI が外した手元の行を持つタスクを上げ終えると、同じトランザクションで上げた先の gid に移り、`task show <本物の gid> --json` に同じ PR と `actor` が出る。手元の gid の行は残らない。
5. **TUI の決めたことを守る**: 上げた先に `tui` が外した `manual` の行があり、手元に AI が結んだ同じ組があるとき、上げ終えたあとも外れたまま。
6. 上げられずに戻ったとき (Asana が断った・取り消し) は、行は手元の gid のまま。
7. GitHub に送る下見に件数が出て、送り終えたあとも行は手元の gid に残り、`pr show` の結び付いたタスクに出ない。
8. AI (MCP・CLI) は、キャッシュに無く・見るリポジトリでなく・自分が作ったのでもない PR を手元のタスクに結べず、`gh_pulls` に保存しない。手元のタスクに 21 個目を結ぶと断る。
9. 本文の `desk:<手元>` で結ぶ。`desk:` の後ろが 17 桁・前が英数字のとき・手元に無い id は結ばない。ブランチ名 `x/desk-<手元>-y` で結び、`x/<手元>` (前に `desk` が無い) では結ばない。本文から消すと次の同期で外れる。
10. 本文の `desk:<上げ終えたもの>` は上げた先の gid に結ぶ。GitHub に送り終えたものは結ばない。
11. TUI: 手元のタスクの詳細に「プルリクエスト」の節と「＋ PR を結び付ける」が出て、一覧の手元の行に `[PR …]` が出る。GitHub を使っていないときは出ない。
12. 手元のタスクの `get_task`・`task show --json` に `pr_field_mismatch` は出ない (Asana の PR 欄を持つプロジェクトに置いた手元のタスクでも)。

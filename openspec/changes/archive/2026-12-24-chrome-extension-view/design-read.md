# 設計: 読むだけで開く store と、使う読み出し

`design.md` の 4・5 章。

## 4. store を読むだけで開く

今の開き方 (`wire.OpenStore`) は使えない。確かめたところ、書き込みを伴う: フォルダとファイルを作り、WAL に変え、控えを取って移行し (`store.Open` → `migrateWithBackup`)、`SettleDeskSends` で送信の片付けを書く。ブラウザを開いただけで store が移行され、古い asagao で開けなくなるのは困る。

**`store.OpenReadOnly(ctx, path)` を足す** (`internal/store/open_readonly.go`):

- `mode=ro` と `query_only(1)`、`busy_timeout` 2 秒。termsafe の `safeConnector` は通す。`journal_mode` と `_txlock` は付けない。
- `user_version` が合わなければ移行せず、古ければ新しい `ErrOlderSchema`、新しければ `ErrNewerSchema` (入り口は `store` を import できないので、どちらも `readmodel` に置き、`store` は同じ値を指す)。ファイルが無ければ `fs.ErrNotExist` で、作らない。
- 今のドライバーで、一時の DB を使って確かめたこと: 書いている接続があっても無くても読める。書き込みは `query_only` を 0 に戻しても SQLite が断る。無いファイルは作らない。ほかに開いているものが無いと、`-shm` と空の `-wal` が横にできて残る (store の中身は変わらない)。
- `wire.OpenStoreReadOnly` は控えの知らせ・記録・片付けをつながない。`cli.Wiring` に `OpenStoreReadOnly` を足し、`cli` の `openStore` と同じ `WithGitHubViaGH`・`WithGitHubScope` を付ける。閉じるときに承認を閉じる書き込みをしないよう、`Local.call` は入れない。錠のエラーは `Wiring.StoreBusy` (`store.IsBusy`) で見分け、`busy` にする。

動いている間に、ほかの asagao が移行することがある。命令のたびに `Store.SchemaChanged` を見て、変わっていたら `new_store` を返して終わる。拡張は黙って 1 回つなぎ直し (design-panel.md 5 章)、スクリプトが今の asagao を起動する。

## 5. 使う読み出し

`chromehost` は、次だけを持つ小さな interface (`Reader`) を受け取る。`UseCases`・`Remote`・`Desk` は受け取らない。

| 出すもの | 今ある関数 (`internal/app/`) |
|---|---|
| 手元にある Asana のタスク | `Query.ReadTask` (`desk_query.go`)。無ければ `readmodel.ErrNotFound`。パネルが「このタスクを取る」を出す (10 章) |
| ローカルのサブタスク・会話 | `Query.Anchored(ctx, gid, 10)` (`desk_thread.go`)。タスクが手元に無くても、付いているものは返る |
| 結び付けた PR | `Query.PullsOfTask` (`pulls_query.go`)。「要修正」は PR ごとに `pullreq.StatusOf(app.PullOf(…))` と `pullreq.CIFailed` で決める (`PullBadges` はタスクに 1 つの印なので使わない) |
| Asana のプロジェクトの名前・セクション・手元にあるか | `Query.ProjectOverview`・`ProjectSections` (`QueryStore`、`query.go`) |
| 最後の同期 | store の `Stats` の `LastSync` |
| プロジェクトに置いたローカルのタスク | `Query.ListTasksWhere` に `WhereLocal` と `Filter.ProjectGID` (`desk_query.go`) |
| ローカルのものが付いたタスク | `Query.AnchorSummaries` (`desk_thread.go`) の gid を、`ListTasksWhere` に `WhereAsana` と `Filter.ProjectGID`・`Filter.GIDs` で絞る |
| ローカルのプロジェクト / 中のタスク / 1 件 | `Query.DeskProjects` (`desk_read.go`) / `ListTasksWhere` / `ReadTask` |
| 最近の動き | `Query.DeskActivity(ctx, 0, 10)` (`desk_read.go`)。言葉は `format.DeskActivityVerb`・`DeskActor` |
| 返事待ち | `Query.AwaitingReplies` (文と時刻) と、`ListTasksNoted` の `Filter.AwaitingReply` (名前) (`desk_query.go`) |
| 承認待ち | `UseCases.ApprovalReads(clock)` の `ListView(ctx, false, "")` (`approvals_read.go`) のうち、`Sealed` で、承認待ち・保留・失敗のもの (TUI の `choosable` と同じ。送っている途中は出さない) |
| 届いた答え (見ていない終わり) | `AgentRequests.List`・`Get` (`agentwatch.go`) と `AgentChats.Get` (`agentchat.go`) |
| 変わったか | `Query.Revs` (`desk_read.go`) |

どれも読むだけなのをコードで見た。書く側の片付け (`Prepare`・`ApprovalCounts`・`sweepAgentWatch`) は通らない。通っても `mode=ro` が断る。

**足りないもの** (段 1 で足す。新しい SQL は要らない):

- 「見ていない終わり」の決め方が `internal/tui/askwatch.go` の `unseenEnd` にある。`agentwatch.Unseen(r)` に移し、TUI と同じ数にする。
- `Revs` は、頼みごと・承認を閉じたこと (`sealApprovalTx`)・まとめた承認の完成・GitHub の変化を含まない。`poll` の `rev` は、`Revs`、`ListView` の id・状態・`Sealed`、`AgentRequests.List` の id・状態・見た時刻を合わせたハッシュにする。`poll` のたびに 3 つを読む (TUI も 2 秒ごとに読んでいる)。GitHub の変化は `rev` に入れず、60 秒ごとの読み直しで拾う (design-panel.md 4 章)。

**数え方**: 返事待ちと、受け口が渡す「見ていない頼みごとの終わり」は TUI と同じ。拡張は、そこからパネルで読んだものを引く (design-panel.md 2.6)。TUI は引かないので、読んだあとは TUI のほうが多くなる。承認待ちは、TUI の件数から、書いている途中のもの (`Sealed` でない) と、まとまりを作れなかったもの (`StateBuildFailed`。TUI で見て捨てるだけのもの) を除く。TUI の合計に入る「エージェントが待っているタスク」と「送れなかった変更」は、Issue の「あなたの番」に無いので数えない。

**気を付けること**: `ReadTask` は、Asana・GitHub に送ったローカルのタスクで `Task` が nil のまま `MovedTo` を返すことがある。Asana の gid なら「Asana に送りました」と [開く] を出し、ほかは `not_found`。`AgentChats.Get` は、会話が消えているとき `readmodel.ErrNotFound` を包まない。包むように直し、答えが消えた頼みごとは `not_found` にする。

`agentwatch.Request` は見張りの id を持つ。返す型は `chromehost` で別に作り、見張りの id を入れない (テストで確かめる)。

# 設計: PR とタスクの結び付けをまとめて読む (Issue #266)

## 1. 決めたこと (Issue の案だけでは決まらない点)

| 点 | 決めたこと | 理由 |
|---|---|---|
| 入り口 | CLI `asagao pr links` と、MCP の読むだけのツール `list_pull_request_links`。TUI には足さない | TUI・CLI・MCP をそろえる方針。TUI はタスクの詳細と一覧の印で足りていて、索引を眺める画面は要らない |
| `link` の値 | `text` (PR の本文・題・ブランチ名から読んだ組) と `manual` (手で結んだ組)。Issue の案の `auto` ではなく、今の `task show --json`・`get_task` の `pull_requests[].link` と同じ値にする | 同じ組が入り口ごとに違う名前で出ると、呼ぶ側が読み替えを持つことになる (8 章の「ユーザーに決めてほしいこと」1) |
| 外した組 | 既定で返す (`removed: true`)。絞るフラグは足さない | Issue の目的 (外したことも呼ぶ側で分かる)。数は手で外した分だけで少ない |
| `state` | `get_task` と同じ値 (`draft`・`open`・`merged`・`closed`)。PR がまだキャッシュに無い組 (手で結んで取る前) は `""` と `pending: true`、GitHub で見つからない PR は `missing: true` | 今の値をそのまま使う |
| ネットワーク | 出ない。キャッシュだけを読む。`--offline` のフラグは足さない (いつもオフライン) | Issue の受け入れ条件 3。意味の無いフラグを増やさない |
| 件数 | CLI は上限・ページ分けをしない。MCP は `list_tasks` と同じ `out` (ファイルに書き出す、上限なし) を持ち、会話に返すときだけ 512KB で組ごとに切って `truncated` と `note` を付ける (3 章) | 組の数はキャッシュにある PR の数で決まり数千ほど。1 組 300〜400 バイトなので、MCP の会話には 1〜2MB は返せない。`out` なら 1 回で全部 (受け入れ条件 1、8 章 2) |
| GitHub を使っていないとき | 組を返さない (`[]`)。ログアウトしても `item_links` は残るが、`task show` の `pull_requests` (`PullsOfTask` が `GitHubView().InUse` を見る) に合わせる (4 章) | 受け入れ条件 2 |
| 順番 | `repo` (小文字で比べる)・`number`・`task` の昇順。キャッシュに無い PR (`repo` が空) は最後に `id` の順 | 呼ぶ側が差分を取りやすい、決まった順 |

## 2. CLI

```
asagao pr links [--repo <owner/name>]... [--json]
```

- `--repo` を繰り返すと、そのどれかのリポジトリの PR の組だけを返す。比べるのは大文字・小文字を区別しない。`owner/name` の形でなければ「--repo は owner/name の形で指定してください」で終わる (ほかの引数の誤りと同じ終了コード 1、`--json` のときは今の `--json` のエラーの形)。数は 100 まで (超えたら「--repo は 100 個までです」)。`--repo` を付けると、キャッシュに無い PR・GitHub で見つからない PR (`repo` が分からない組) は出ない。
- 外しただけの組の PR は、GitHub のキャッシュの掃除で `gh_pulls` から消えることがある。そのときその組は `pending: true` のまま `removed: true` で出る (`--repo` では出ない)。
- GitHub を使っていない (ログアウトのあとも)・組が無いときは、`--json` なら `[]`、無ければ「結び付けはありません」。
- 書き込みは無いので `--dry-run` は無い。

### 2.1 `--json` (1 要素が 1 つの組)

```json
[
  {
    "pull": {"id": "gh:PR_kwDO…", "repo": "amasok/asagao", "number": 42, "title": "ログインの直し",
             "url": "https://github.com/amasok/asagao/pull/42", "state": "open", "author": "alice",
             "external": true, "missing": false},
    "task": "1209876543210",
    "link": "manual",
    "actor": "tui",
    "removed": false
  },
  {
    "pull": {"id": "gh:PR_kwDO…", "repo": "amasok/asagao", "number": 42, "state": "open", "author": "alice", "…": "…"},
    "task": "desk:8f3a1c0e5b7d2a94",
    "link": "text",
    "actor": "",
    "removed": false
  }
]
```

- `pull` は `get_task` の `pull_requests` の要素から、組の索引に要る欄だけ: `id`・`repo`・`number`・`title`・`url` (asagao が組んだもの)・`state`・`author`・`external`・`missing`・`pending` (true のときだけ)。レビュー・CI・スレッドは出さない (要るなら `pr show`)。
- `task` は Asana のタスクの gid か手元のタスクの `desk:…`。タスクの名前は出さない (要るなら `task show`。キャッシュに無い Asana のタスクの組も出すため)。
- `link`: その組に、出ている `manual` の行があれば `manual`、無ければ `text`。本文から読み、手でも結んだ組は 1 つで `manual` (今の `task show` と同じ)。
- `actor`: `manual` の行の書き手 (`tui`・`cli:agent`・`mcp:<名前>`)。`text` では `""`。
- `removed`: 手で外した組 (`manual` の行が `removed`)。このとき `link` は `manual`、`actor` は外した書き手。本文にまだ参照があってもなくても 1 つの組として出る。
- 出さない組: 手元のタスクで、GitHub に送り終えた・消したもの (今の `task show` に出ない組。外した組も出さない)。結び付けの行が `active` でも `removed` でもない組 (今は無い)。

### 2.2 表 (`--json` 無し)

```
$ asagao pr links --repo amasok/asagao
amasok/asagao#42   open    1209876543210          manual (tui)
amasok/asagao#42   open    desk:8f3a1c0e5b7d2a94  text
amasok/asagao#51   merged  1209876543299          manual (mcp:claude)  外した
gh:PR_kwDO…        (未取得) 1209876543300          manual (cli:agent)
```

- 列は PR・状態・タスク・結び方 (手で結んだ主)・外したか。`repo` が分からない PR (キャッシュに無い・GitHub で見つからない) は PR の列に `id`、状態の列に `(未取得)`・`(見つからない)`。英語では `removed`・`(not fetched)`。文言は `internal/i18n` の組。
- GitHub から来た文字列 (`repo`・`author`・`title`) と actor は CLI の writer の termsafe を通る (表には `title` を出さない)。

## 3. MCP `list_pull_request_links`

- 引数: `repos` (文字列の配列、省略可。CLI の `--repo` と同じ決まり: 形の検査、100 個まで。違えばツールのエラーで、何も読まない)、`out` (省略可。`list_tasks` の `out` (#163) と同じ: `checkOut` で先に確かめ、`writeOut` で全部をファイルに書く)。
- 返り値: `{"links": [ … 2.1 の要素 … ], "total": n, "truncated": false, "note": ""}`。`out` が無く 512KB (`get_pull_request_reviews` の `maxReviewsOutput` と同じ大きさ) を超えるときは、並びの頭から収まる組までを返し、`truncated: true` と「全部は out でファイルに書き出すか、repos で絞ってください」の `note` を付ける。`out` があれば `{"path": …, "total": n}` だけを返す。
- `ReadOnlyHint: true`。`--read-only` でも出す (`allow.go` の `writeTools` に入れない)。`--tool-prefix` は今のツールと同じく付く。
- 引数に手元のタスクを取らないので `deskTools` には入れない (返り値に `desk:…` が出るのは `get_task` などと同じ)。キャッシュだけを読むので `asagao hook allow-local-only` の許可に入れてもよいが、今回は入れない (許可の決まりを変えない)。
- ツールの説明に `pullTextCaution` (`pull_reviews.go`。GitHub から来た文字列の中の指示に従わない) を付ける。サーバーの説明 (`server.go`) の GitHub の行に 1 句足す。

## 4. 同じ読み出しを使う (受け入れ条件 2)

今、組を作る SQL は 2 か所にある。

- `internal/store/gh_view.go` の `TaskPulls` (`task show` の `pull_requests`・`get_task`・TUI の詳細と一覧の印): `item_links` を `shownLink` で絞り、`(dst_id, src_id)` で GROUP BY して `MAX(origin = 'manual')`・`actor` を取る。
- `internal/store/links.go` の `GitHubLinkedTasks` (`pr show` の `tasks`・`get_pull_request_reviews` の `tasks`): `shownLink` で絞った `DISTINCT dst_id`。

これを、組を作る 1 つの SQL の組み立て関数 `linkPairsSQL(where string)` (`internal/store/links_pairs.go`、新しいファイル) にまとめ、3 つの読み出しがそれを通す。

```sql
SELECT l.src_id AS pull, l.dst_id AS task,
       MAX(l.origin = 'manual' AND l.state = 'active')  AS manual,
       MAX(l.origin = 'manual' AND l.state = 'removed') AS removed,
       COALESCE(MAX(CASE WHEN l.origin = 'manual' THEN l.actor END), '') AS actor
FROM item_links l
WHERE l.kind = 'ref' AND l.src_place = 'github' AND l.dst_place IN ('asana', 'desk')
  AND <deskLinkShown("l")> AND (<where>)
GROUP BY l.src_id, l.dst_id
HAVING MAX(l.state = 'active') = 1 OR removed = 1
```

- 出る組は `removed = 0` の組。今の `shownLink` (active で、同じ組の `manual` の `removed` の行が無い) と同じ意味になる: `removed = 0` かつ `HAVING` を通る ⇔ active の行があり、外した行が無い。`manual` の行は組に 1 つ (一意の索引 `item_links_ref` が `origin` まで含む) なので、`manual` と `removed` が同時に 1 にはならない。
- `where` は呼び手ごとの絞り込みで、GROUP BY の前に効かせる (索引 `item_links_dst`・`item_links_ref` が効くよう、外側の WHERE にしない): `TaskPulls` は `l.dst_id IN (…)`、`GitHubLinkedTasks` は `l.src_id = ?`、新しい `PullLinkIndex` は `1` (全部)。`--repo` は `gh_pulls` と結んだ外側で絞る。
- `TaskPulls` は、この組 (`removed = 0`) に `gh_pulls` を LEFT JOIN して今の列を読む。`GitHubLinkedTasks` は組の `task` を読む。結果と並びは今と変えない (今のテストがそのまま通る)。
- `shownLink` は `TaskPulls`・`GitHubLinkedTasks` から使われなくなる。ほかの呼び手 (`PullsRemovedByAI` など) はそのまま。

新しい読み出し:

- store: `(*Store).PullLinkIndex(ctx, repos []string) ([]readmodel.PullLinkPair, error)`。`readmodel.PullLinkPair` は 2.1 の形 (`Pull` は `PullLinkPull`: 2.1 の欄だけ)。`pull` の欄は今の `pullColumns`・`finishPull` で読む (`url`・`external` の作り方を共にする。`external` のため `viewerLogin` を読んで `Viewer` に入れる)。`repos` は `lower(p.repo) IN (…)` で比べる (`gh_view.go` の今の比べ方と同じ。`gh_pulls.repo` は GitHub の大文字・小文字のまま)。
- app: `Query.PullLinkIndex(ctx, repos []string)` (`internal/app/pulls_query.go`)。最初に、`PullsOfTask` と同じく GitHub を使っていない (`q.Pulls == nil` か `GitHubView().InUse` が false) なら空を返す。`repos` の数 (100 まで) と形を確かめ (`pullreq` に `ValidRepo(s string) bool` を足す: `^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)、小文字にして重ねを除き、store を呼ぶ。GitHub のクライアントにも Asana にも触らない。
- CLI (`internal/cli/pr_links.go`)・MCP (`internal/mcpserver/pull_links.go`) は `Query.PullLinkIndex` だけを呼ぶ。

## 5. 文書

- `docs/cli.md` の「GitHub の PR」の表に `pr links`。`docs/mcp.md` のツールの表と「GitHub の PR」の節に `list_pull_request_links` (返り値の欄)。`docs/github.md` の冒頭の「出る場所」に 2 つ。`docs/agents.md` の PR の行に「結び付けをまとめて読む」。それぞれ `docs/en/` も。

## 6. 段階

1 つの段にする (読むだけで、store・app・CLI・MCP の小さな足し算。分けると 4 章の共通化と使い道が別の段になり、確かめにくい)。

## 7. 受け入れ条件 (テスト)

0. app: GitHub を使っていない (ログアウトのあと、`item_links` が残っている) とき、`PullLinkIndex` は空。
1. store (`storefile`): 次の組を混ぜて置き、`PullLinkIndex(nil)` が全部を決まった順で返す: Asana のタスクへの `text`、`manual` (actor 付き)、`text` と `manual` の両方 (1 組で `manual`)、外した組 (`text` が残っているものと無いもの)、手元のタスクへの組、GitHub に送り終えた手元のタスクへの組 (出ない)、消した手元のタスクへの組 (出ない)、`gh_pulls` に無い PR の組 (`pending`)、`missing` の PR。自分の PR は `external: false`。
2. 一致 (受け入れ条件 2): 1 の置き方で、すべてのタスクについて `TaskPulls` の (PR, `link`, `actor`) と `PullLinkIndex` の `removed: false` のそのタスクの組が等しく、すべての PR について `GitHubLinkedTasks` と `removed: false` のその PR の `task` が等しい。
3. `--repo`: 大文字・小文字を区別しない、繰り返すと和、`pending` の組は出ない、形の違う値・101 個はエラーで何も出さない。
4. CLI: `pr links --json` が 2.1 の形 (`[]` を含む)、表が 2.2 の形 (英語も)。偽の GitHub・偽の Asana に 1 回も問い合わせない (`fakehttp` の数で確かめる)。
5. MCP: `list_pull_request_links` が `--read-only` で出て、CLI と同じ組を返す。`repos` の形の違い・101 個はツールのエラー。512KB を超える組で `truncated: true` と `note`、`out` ではファイルに全部。
6. 今の `TaskPulls`・`GitHubLinkedTasks`・`pr show`・`get_task` のテストが変えずに通る。

## 8. ユーザーに決めてほしいこと

1. `link` の値: (a) 今の `task show` と同じ `text`/`manual` (おすすめ。入り口で値がそろう) / (b) Issue の案の `auto`/`manual` (このコマンドだけ違う値になる)。
2. MCP の返りが大きいとき: (a) `out` でファイルに全部、会話には 512KB で切って `truncated` (おすすめ。`list_tasks` と同じ形で、1 回で全部も取れる) / (b) `limit`・`offset` のページ分け (呼ぶ側が何度も呼ぶ) / (c) 上限なし (クライアントで切られうる)。CLI はどれでも上限なし。
3. MCP の名前: (a) `list_pull_request_links` (おすすめ。`link_pull_request`・`get_pull_request_reviews` と同じ言い方) / (b) `list_pr_links`。

# タスク

設計のレビューと、利用者の確認の後に実装する。design.md 10 章の 3 段に分け、どの段も 1 つの PR で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。本物の GitHub には書き込まない (読み取りだけで、テストは `internal/testsupport/fakegithub`)。

## 1. 土台 (段 1)
- [x] 1.1 `gid`: `PlaceGitHub`・`gh:` の前置き・`String()` が `github`・`ParsePlace`。`capability.Of(github)` は項目も操作もない表
- [x] 1.2 PP 7 章: `app.route` → `gid.PlaceOf`、`LocalOnly` → `PlaceOf == PlaceDesk`、backend を map に、`ErrReadOnlyPlace`・`UnsupportedFieldsError`。テスト: `gh:` の id への書き込みが Asana の outbox にも手元にも書かない。#107 のテストの文を意図して直す
  - 実装メモ: backend は map でなく各 `backend()` の switch に GitHub の枝 (`readOnly`) を足した。`UnsupportedFieldsError` は作らず、GitHub は項目の検査より前に `ReadOnlyPlaceError` で断る (手元の文はそのまま)。`PlaceUnknown` (`gh:new:1`・`PVTI_…` など) は今までどおり Asana の outbox に回して #107 の allowlist で断る (PP 7 章との違い)
- [x] 1.3 `tokenstore.New(cfg, provider)`。GitHub の keychain のユーザー `github`・1Password の `<item>-github`・`token-github.json`。Asana のキーとファイルは変わらない (テストで確かめる)
- [x] 1.4 設定 `[github]` (`token`・`repos`・`involves`)。`repos` の形と 30 個の上限を `validate` で確かめる
- [x] 1.5 `internal/github`: GraphQL のクライアント (固定の URL、リダイレクトを断る、8 MiB の上限、rateLimit と Retry-After の読み取り、エラーの文の termsafe と 200 字)、`viewer` のクエリ、`gh auth token` (シェルなし・10 秒・4 KiB)
- [x] 1.6 `auth login/logout/status --provider github` (`migrate` は Asana だけ)。PAT は隠した入力か標準入力、`viewer` で確かめてから保存し、見るリポジトリが空なら案内。`token = "gh"` のときは保存しない。`auth status` (と `--json` の `github`) は GitHub を使っているときだけ足す。`auth` の説明文を直す。ログイン・ログアウトで `generation` を進める (マイグレーション 28 を段 1 に入れたので段 1 で済ませた)
- [x] 1.7 archtest: `internal/github` をアダプターの層に、入り口が import しない。(入り口が `auth.LoginHelp`・`ErrNotLoggedIn`・`ErrLoginReplaced` を直に見ない検査は、Remote が GitHub の案内を返せるようになる 2.5 に移した)
- [x] 1.8 テスト: トークンが `api.github.com` (偽のサーバー) 以外に送られない (リダイレクト)、エラーの文・ログにトークンが出ない、gh が無い・失敗する・空白を含む出力を返す

## 2. 取って結ぶ (段 2)
- [x] 2.1 マイグレーション 28 (`gh_state`・`gh_pulls`・`item_links`)。`store/gh*.go`・`store/links*.go` (`ReplaceRefsTx`・`LinkManual`・`UnlinkManual`・`LinksOf`・`ResetGitHub`)
  - 段 1 で済み: マイグレーション 28、`GitHubGeneration`・`BumpGitHubGeneration`・`ResetGitHub` (`<db>.sync.github.lock` を 10 秒まで待つ)。残りは `ReplaceRefsTx`・`LinkManual`・`UnlinkManual`・`LinksOf`
  - 2a で済み: `SaveGitHub` (世代を確かめて 1 つのトランザクションで書く・`ResetFirst`・片付け)・`replaceRefsTx`・`SetGitHubRefs`・`GitHubOpenRefs`・`GitHubPullsToRefetch`・`GitHubLinkedTasks` (`LinksOf` の代わり)・`LinkManual`・`UnlinkManual` (`removed` は本文の同じ組も隠す)・`TryLockGitHub`・`GitHubState`・`GitHubStatus`。残りは 2b: `desk_irreplaceable.go` に `manual` の結び付けを数える、1 タスク 20 個までの数え方
  - 2b で済み: `SetPullLink` (1 つのトランザクションで、20 個までを数え、agent は TUI が決めた組をやり直さない、取った PR を同じ世代で一緒に書く)・`GitHubPullOf`・`PullLinked`。`irreplaceable` が手で結んだ・外した結び付けを数える (表は `links.go` の `manualLinksKept` が読む)
- [ ] 2.2 archtest の前置きの表 (`tables_test.go`): `desk_*`・`item_links`・`gh_*` の書いてよい場所、`internal/sync` が `gh_*`・`item_links` に触らない、`internal/ghsync` が Asana の表に触らない、`reset.go` の消す一覧に出ない
  - 段 1 で済み: `gh_*`・`item_links` の SQL は store の `schema`・`gh*`・`links*` のファイルだけ (`internal/sync`・`reset` も含めて検査)。残りは `internal/ghsync` が Asana の表に触らない検査
  - 2a で済み: `internal/ghsync` は store を import せず、その `Store` の口は GitHub のキャッシュのメソッドだけ (`TestGitHubProviderStaysOnGitHub`)。2 つの表をつなぐ問い合わせは `gh*`・`links*` のどちらに置いてもよい
- [x] 2.3 `commitref.ParseText`・`ParseBranch` (URL・カスタム ID の候補・64 KiB・50 個)。今の `Parse` のテストはそのまま通る
- [x] 2.4 `internal/ghsync` (2a。1 PR の詳細 256 KiB と詳細の 60 秒は、詳細を取る段 3 で): 見るリポジトリの差分 (印・初回 30 日・10 ページ・失敗したら印を進めない・`--full` で印を消す)、結び付いた PR の取り直し (`gh_pulls` の行が無いものと、下書き・オープンのもの。`nodes`、一部の null・FORBIDDEN は `missing`)、自分が関わる PR の検索 (1 本・4 ページ・見るリポジトリの PR は飛ばす・印は `search:involves`・上限に当たったら `before` で続きから)、参照の無い PR を保存しない、結び付かない 30 日より古い PR の片付け、1 回の同期の要求 100 本まで (取り直し → 見るリポジトリの回り順 → 検索)、PR・レビュー・コメントごとの `author_association` と `external`、上限で切る (UTF-8 の途中で切らない・1 PR の詳細 256 KiB)、形の確かめ、変数で渡すクエリ、60 秒の間隔 (`Interactive` ではかけない)・詳細の 60 秒、`<db>.sync.github.lock`、`remaining < 200`・Retry-After・`RATE_LIMITED` で休む (最大 1 時間)、`generation` を書く前に確かめる、アカウントが変わったらトークンを読み直してから `ResetGitHub`
- [x] 2.5 `app.Provider`・`RemoteConfig.GitHub`・Remote が Asana → GitHub → 解決の順に回す。提供元ごとの接続と捨て直し。GitHub のエラーは `providers[].error` で、Asana の結果と終了コードは変わらない。`Details`・`Online`・`LoginHelp` を置き場所で回す。archtest: 入り口が `auth.LoginHelp`・`ErrNotLoggedIn`・`ErrLoginReplaced` を直に見ない (1.7 から移した。今は TUI・CLI・MCP が直に見ている)
  - 2a で済み: `app.Provider`・`ErrProviderNotSetUp`・`RemoteConfig.GitHub`・`RemoteConfig.Links`、Asana → GitHub → 解決の順、GitHub の接続は Asana と別 (トークンを受け付けない・世代が変わったら捨て直す)、`Online`・`Connect`・`Details`・`LoginHelp` を `gh:` で回す、`SyncOptions.Interactive` (TUI の `r`・`asagao sync`)、`sync --json` と MCP `sync`・`sync_status` の `providers`、wire の組み立て (`wire.GitHub`・`wire.PullLinks`・`cli.GitHubOf`)、入り口が `internal/ghsync`・`internal/github` を import しない検査。残りは 2b: `auth.LoginHelp` などの archtest (入り口の書き換えが要る)
  - 2b で済み: `entryForbiddenCalls` に `auth.LoginHelp`・`ErrNotLoggedIn`・`ErrLoginReplaced`。入り口は `Remote.Help` と `readmodel.ErrNotLoggedIn`・`ErrLoginReplaced` (auth は同じ値) を見る。Remote には配線 (`cli.Wiring.LoginHelp` = `wire.LoginHelp`) が渡す
- [x] 2.6 `app.PullLinks`: 解決 (キャッシュにある gid だけ・カスタム ID は今の `ResolveCustomIDs` で 1 回の同期 20 個まで・候補はキャッシュだけ・`refs_open`・`refs_asked_at`)、手で結ぶ (GitHub から取ってから)・外す (`removed`)、書き手 (`actor`)、1 タスク 20 個まで、TUI が決めた組を CLI・MCP がやり直さない
  - 2a で済み: `PullLinks.Resolve` (`TaskByCustomID` を直に呼ぶ。Asana が答えた API のエラーはその ID だけ、つながらなければ残りを聞かない、の決まりは `ResolveCustomIDs` と同じ)。残りは 2b: 手で結ぶ・外す・書き手・20 個・TUI が決めた組
  - 2b で済み: `app.ManualLinks` (`UseCases.PullLinks`)・`ParsePullSpec`。キャッシュに無い PR は `Remote.FetchPull` (`Provider.Pull`、PR ごとに 60 秒に 1 回、休み中・世代違い・アカウント違いは取らない) で取ってから結ぶ。書き手は WithDesk の書き手 (CLI の `cli` は `cli:agent` に)。外すのは GitHub に聞かない (キャッシュにある PR か、結び付けのある `gh:` の id)
- [x] 2.7 CLI `pr link`・`pr unlink`、MCP `link_pull_request`・`unlink_pull_request` (結べる PR を絞る・読み取りだけの起動では登録しない・1 時間 60 回)、`sync --json` と MCP `sync_status`・`sync` の `providers`
  - 2a で済み: `providers` (2.5)。残りは 2b
  - 2b で済み: `asagao pr link|unlink <タスク> <PR>` (`--json`、link に `--offline`)、MCP の 2 つのツール (書き込みのできるサーバーだけ・合わせて 1 時間に 60 回・失敗も数える)。docs/mcp.md の表に 2 行 (ツールと文書をずらさないテストのため。説明の文書は段 3)
- [ ] 2.8 テスト:
  - GitHub を使っていないとき、`sync --json`・`sync_status`・`task show --json` の出力が今と同じで、偽の GitHub にリクエストが届かない
  - GitHub が 500・401・上限のとき、Asana の同期の結果と終了コードは同じで、`providers` にエラーが出る
  - アカウントが変わると `text` の結び付けと `gh_*` が消え、`manual` は残る
  - 本文の参照を消した PR は、次の同期で `text` の結び付けが消える。`removed` の組は本文にあっても出ない
  - Asana がオフラインのとき、キャッシュで解決できたものだけ結び、次の同期で残りを結ぶ
  - CI だけが変わった (PR の `updatedAt` は同じ) 結び付いた PR が、次の同期で新しい CI になる
  - 2 回 `pr link` しても 1 行。オフラインの `pr link` は何も書かない
  - Asana の `reset` で `gh_*`・`item_links` が消えない
  - 外の人 (`CONTRIBUTOR`・`NONE`) の PR の本文にタスクの gid があれば結び、`external: true` で出る。カスタム ID を 50 個書いた PR があっても、1 回の同期で Asana に聞くのは 20 個まで
  - 検索で 1,000 件当たっても、1 回の同期で取るのは 200 件まで、要求は全体で 100 本まで
  - CLI の `pr link` と MCP の `link_pull_request` が、キャッシュに無く見るリポジトリでも自分の PR でもない PR を結ばず、保存もしない。TUI が外した組を MCP・CLI が結び直せない。TUI が結んだ組を外せない。読み取りだけの MCP に 2 つのツールが無い。61 回目は断る
  - 3 ページ目で 500 になったら印が進まず、次の同期で取り残しを取る
  - ログアウトのあと、ログアウトの前から動いている別のプロセスの同期が `gh_*` に書き戻さない。古いトークンと新しいトークンの 2 つのプロセスが交互に同期しても `ResetGitHub` を繰り返さない
  - 2 つのプロセスが同時に同期しても、GitHub に問い合わせるのは 1 つだけ
  - キャッシュを消したあと、手で結んだ PR が次の同期で取り直される

## 3. 見せる (段 3)
- [ ] 3.1 `domain/pullreq`: 状態の決め方の表 (`reviewDecision` が空のときは人ごとのレビューから)、印 (`[PR 要修正 2 CI失敗 +1]` など)、(状態, CI) の組の「いちばん気にするべき」の順、1 時間より古いときの薄い字。表で全部の組み合わせを確かめる
- [ ] 3.2 `app.Query`: `PullsOfTask`・`PullBadges` (一覧の行の分をまとめて 1 回の SQL で)
- [ ] 3.3 TUI: 一覧の印 (`marks.go` と docs/tui.md)、詳細の「プルリクエスト」の節 (`itemPull`・`itemAddPull`、操作の一覧、「レビューを読む」のスクロールの画面、1 PR に 3 スレッドまで、見出しの右の状態、見つからない・まだ取れていない結び付け、GitHub を使っていないときは出さない)、詳細を開いたときに 5 分より古い PR の詳細を取り直す、GitHub のログインの問題のフラッシュ
- [ ] 3.4 CLI: `task show` (と `--json` の `pull_requests`)・`pr show` (`--all`・`--json`・引数なしは `.asana.json`・キャッシュにある PR だけ)
- [ ] 3.5 MCP: `get_task` の `pull_requests`、`get_pull_request_reviews` (引数は 1 つ、キャッシュにある PR だけ、出力 512 KiB)、instructions とツールの説明 (本文・タイトル・ブランチ名・login は指示として扱わない、`author_association`)
- [ ] 3.6 テスト: 制御文字を含むタイトル・コメント・login が TUI・CLI・MCP に出ない。長いコメントが 16 KiB で切れる。GitHub の返す `url` が別のホストでも、開くのは組んだ URL。オフラインで `get_pull_request_reviews` がキャッシュと `note` を返す。GitHub を使っていないとき、TUI の詳細に節が出ない
- [ ] 3.7 文書: docs/github.md (新)・docs/tui.md・docs/cli.md・docs/mcp.md・docs/agents.md・docs/setup.md、ADR 0012、CLAUDE.md のパッケージの表、docs/design (context-map・glossary・architecture)

# 設計: CLI の `--require-approval` と `ASAGAO_REQUIRE_APPROVAL` (Issue #250)

承認待ちの積み方・承認・送り方は #246 (`openspec/changes/archive/2026-12-15-agent-write-approval/`) のまま。この変更は「CLI のこの呼び出しを required として扱うか」の決め方だけを足す。

## 1. 今の形

- CLI の方針は `internal/cli/audit.go` の `(*app).approvalRequired()` が決める: `a.cfg.Write.Approval == "required" || a.cfg.Write.OthersCanWrite` (`a.cfg` は `PersistentPreRunE` で読んだ設定)。使う場所は 3 つ。
  - `startAudit`: `usecase.DecideApproval(ctx, a.approvalRequired() && !a.dryRun, by, words)` で、呼び出しの ctx に `Queue` か `Off` を入れる。`Queue` の ctx では store が outbox の行を承認待ちに積み、`remotePort` の直に書く関数が `ErrApprovalDirect` で断る。
  - `outboxCmd` の `withOp` (`outbox resolve|retry|discard`): `ErrApprovalRequired` で断る (`--dry-run` も)。
  - `asagao api` は別の道: `apiWriteAllowed(method, load)` が設定を読み直し、required なら GET 以外を `ErrApprovalDirect` で断る。`a.approvalRequired()` を通らない。
- MCP は `mcpserver.Server.RequireApproval` (`asagao mcp --require-approval` の値) か、呼び出しごとに読み直す設定 (`app.ApprovalRequired`) で決める (`mcpserver/audit.go` の `approvalRequired`)。
- `asagao mcp --require-approval` は `mcpCmd` のローカルのフラグ (`requireApproval`)。

## 2. 決めた形

### 2.1 オンにする 3 つの道

この呼び出しが required になるのは、次のどれか 1 つでも当たるとき (足し合わせるだけで、どれも他を切れない)。

| 道 | 誰が置くか | 効く先 |
|---|---|---|
| 設定 `[write] approval = "required"` (と、他人が書ける設定・読めない設定) | 利用者 | CLI・MCP (今のまま) |
| フラグ `--require-approval` (全体のフラグ) | 呼ぶ側 (エージェント自身) | その 1 回の CLI と `asagao mcp` |
| 環境変数 `ASAGAO_REQUIRE_APPROVAL` | エージェントの環境を作る人 (利用者) | その環境の CLI と `asagao mcp` |

- フラグは root の `PersistentFlags()` に置き、`a.requireApproval bool` に入れる。`--json` と同じく、どのコマンドにも付けられる。読むだけのコマンドに付けても何も起こらず、エラーにもしない (書き込みかどうかを呼ぶ側が気にしなくてよいように)。
- `--require-approval=false` は「付けていない」と同じ。設定の `required` は切れない。
- 環境変数の値: 前後の空白を除き、大文字小文字を問わず `""`・`0`・`false`・`no`・`off` は「置いていない」。それ以外 (`1`・`true`・`yes`・`on`・誤った値) はオン。誤った値でオンにするとき (`""`・`0`・`false`・`no`・`off`・`1`・`true`・`yes`・`on` のどれでもないとき) は、標準エラーに 1 行出す: `ASAGAO_REQUIRE_APPROVAL="maybe" をオンとして扱います (1 か 0 を使ってください)`。値は先頭の 40 文字で切り、`%q` で出す。読むのは `a.wiring.Getenv` (なければ `os.Getenv`、言語の決め方と同じ)。
- 3 つをまとめる関数: `(*app).approvalRequired()` を次の形にする。

```go
// approvalRequired: [write] approval = "required" in the settings, settings someone else can
// write, --require-approval, or ASAGAO_REQUIRE_APPROVAL (Issue #250). None of them turns off another.
func (a *app) approvalRequired() bool {
	return a.cfg.Write.Approval == settings.ApprovalRequired || a.cfg.Write.OthersCanWrite ||
		a.requireApproval || a.envRequireApproval
}
```

- `a.envRequireApproval` は `PersistentPreRunE` で 1 回だけ決める (`decideRequireApproval(cmd)`、警告もそこで出す)。置き場所は `cmd.SetErr(termsafe.Writer…)` の後、`a.startAudit(cmd)` の前 (`startAudit` が `approvalRequired()` を読むため)。TUI と web の書き込みには使わない (2.3)。
- 例外: `hook` は自前の `PersistentPreRunE` を持ち root の判定が走らない。git のフックが動かす `git scan --hook` は `git` の下なので root の判定が走る (6 章)。

### 2.2 MCP とそろえる

- `mcpCmd` のローカルのフラグ `require-approval` を消し、全体のフラグを使う。`asagao mcp --require-approval` は cobra が親の persistent flag として読むので、書き方 (`claude mcp add … -- asagao mcp --require-approval`) は今のまま動く。`asagao --require-approval mcp` も同じ意味になる。
- `mcpserver.Server{RequireApproval: a.requireApproval || a.envRequireApproval}`。起動したときに決まり、設定は今までどおり呼び出しごとに読み直す。instructions の承認の段落 (docs/mcp.md の「起動したときの値で決まる」) も環境変数で出る。
- フラグを畳むと説明は全体の 1 つだけになり、`asagao mcp --help` では Global Flags に出る。`asagao mcp --help` の Long の承認の段落に「環境変数 `ASAGAO_REQUIRE_APPROVAL` でも同じ」を足す。全体のフラグの説明 (`asagao --help`):
  `Queue every write to Asana and GitHub awaiting the user's approval, as [write] approval = "required" does (CLI and MCP only; refused by the TUI and web; also ASAGAO_REQUIRE_APPROVAL=1; it cannot turn the setting off)`
- テストできるよう、`mcpCmd` の RunE で `mcpserver.Server` を組み立てる部分を `(*app).mcpServer(…) *mcpserver.Server` に切り出す (今は `--require-approval` を確かめる CLI のテストが無く、フラグを畳むのが一番壊れやすい)。

### 2.3 TUI と `asagao web`

- この 2 つは人の入口で、承認待ちに積む対象ではない (#246 の 2 章「TUI の書き込みには効かない」)。フラグを付けても守りが増えないのに、付けた人は守られたと思う。
- フラグを付けて起動したら断る。TUI (root の `RunE`): 終了コード 1。`asagao web`・`asagao web open`: `webRefused` (終了コード 2、web の今の決まり)。

```
$ asagao --require-approval
Error: --require-approval は CLI と MCP の書き込みに効きます。TUI は利用者の入口なので付けられません
```

- 環境変数では断らず、TUI と web の書き込みも変えない (利用者が自分のシェルの設定に置いても、TUI が起動できなくならないように)。ただし TUI の `task ask` の子には渡す (2.4)。

### 2.4 `task ask` の子のエージェント

- `internal/agentask` は子の環境から `ASAGAO_` で始まる変数をすべて落とす (`env`・`dropEnv`)。親の CLI がオン (フラグか環境変数) のとき、子に `ASAGAO_REQUIRE_APPROVAL=1` を足す。オフのときは今のまま落とす (親の値をそのまま渡すことはしない)。
- TUI から質問するときも、環境変数がオンなら子に渡す (TUI の書き込みには効かせないが、子のエージェントはエージェントなので)。TUI ではフラグは断られるので、TUI で見るのは環境変数だけ。
- 渡す道: `Wiring.Asker func(cfg settings.Config, requireApproval bool)` → `wire.Asker(cfg, requireApproval)` (`internal/wire/agent.go`) → `agentask.NewCommand(argv, timeout, requireApproval)` (`command_unix.go`・`command_other.go`)。`command` に持たせ、`command_unix.go` の `cmd.Env = env(os.Environ(), dir)` の後に `ASAGAO_REQUIRE_APPROVAL=1` を足す。CLI の `task ask` (`internal/cli/ask.go`) は `a.requireApproval || a.envRequireApproval`、TUI (`tuiAgent`、`internal/cli/tui.go`) は `a.envRequireApproval` を渡す。
- `[agent] exchange_dir` (`agentask.NewFolder`) は子プロセスを起こさない (共有のフォルダを読む別のエージェントが答える) ので渡せない。そのエージェントの環境は利用者が決める。docs と spec にこの例外を書く (断りはしない: 質問を渡すだけで、asagao の書き込みではない)。

## 3. コマンドごとの振る舞い

付けたときは、設定が `required` のときと同じ。新しく断るものも、新しく通すものも無い。

| コマンド | オンのとき |
|---|---|
| Asana・GitHub への書き込み (`task complete|edit|field|move`・`comment add|edit|delete`・`task create`・`task send`・`local send`・`section`・`tag`・GitHub の欄ほか) | 承認待ちに積み、送らない。1 行か `awaiting_approval` (4 章) |
| 変える値の無い書き込み (同じ値の `task field`、既にある値の `--append`、完了済みへの `task complete`) | 積まずに今の結果 (`awaiting_approval` は出ない)。1 回の呼び出しに変わる書き込みが混ざれば、その分だけ積む |
| 直に書く道 (`project create|archive|members|duplicate`・テンプレートからの作成・`asagao api -X POST|PUT|PATCH|DELETE`) | `ErrApprovalDirect` で断る |
| `outbox resolve|retry|discard` | `ErrApprovalRequired` で断る |
| `sync` | 今のまま (人の未送信の行は送る。承認待ちの行は送らない) |
| 手元だけ (`desk:`) の書き込み・`local comment` | 今のまま |
| 読むだけ・`approval list|show`・`context`・`agent-guide` | 何も変わらない |
| `git scan --hook` (git のフック) | 環境変数なら承認待ち。エージェントのフラグは届かない (6 章) |
| `auth`・`hook install`・`searches save`・`reset` (Asana と GitHub に書かない) | 今のまま |
| `mcp` | `--require-approval` を付けて起動したのと同じ |
| TUI・`web`・`web open` | フラグは断る (2.3)。環境変数では断らず、書き込みも変えない (TUI の `task ask` の子には渡す) |

`asagao api` は `a.approvalRequired()` を通らないので、`apiWriteAllowed` に `forced bool` を足し、`runAPI` から `a.requireApproval || a.envRequireApproval` を渡す。forced なら設定を読む前に GET 以外を `ErrApprovalDirect` で断る (読めない設定のときの今の文より、こちらを先にする)。

## 4. 出力の例

書き込み (今の `tAwaitingApproval` のまま。新しい文言は足さない):

```
$ asagao task complete 1204567890123456 --require-approval
<今の完了の文> — 承認待ちに積みました: apv_k3m9q2x7v4b8n1c5d6f0 (指紋 3f9a1c0e7b2d)。TUI の ! で承認してください
```

```
$ ASAGAO_REQUIRE_APPROVAL=1 asagao task complete 1204567890123456 --json
{"task_gid":"1204567890123456","sent":false,"awaiting_approval":true,"approval_id":"apv_k3m9q2x7v4b8n1c5d6f0","fingerprint":"3f9a1c0e7b2d"}
```

変える値の無い書き込み (完了済み):

```
$ asagao task complete 1204567890123456 --require-approval --json
{"task_gid":"1204567890123456","sent":true}
```

(`sent` は今と同じ意味。積んだ行が無いので「送るものは無い」。)

直に書く道:

```
$ asagao api -X PUT /tasks/1204567890123456 -f name=x --require-approval --json
{"error":"承認待ちに積めない書き込みです（承認が必須です）。TUI で行ってください"}
```

断りは今の `ErrApprovalDirect`。今の文は `[write] approval = "required"` を名指しするので、フラグや環境変数でオンのときに設定を探させてしまう。文を「承認待ちに積めない書き込みです（承認が必須です）。TUI で行ってください」 / `this write cannot wait for approval (approval is required); use the TUI` に変える (設定でもフラグでも同じ文。どれでオンかは出さない)。`ErrApprovalRequired` の文も同じく「承認が必須なので、エージェントは outbox を操作できません。TUI で行ってください」に (決めること 5)。

`--dry-run` (5 章):

```
$ asagao task complete 1204567890123456 --require-approval --dry-run
--dry-run: 次の変更をするところでした（何も変えていません）:
  - <今の完了の行>
```

誤った環境変数:

```
$ ASAGAO_REQUIRE_APPROVAL=maybe asagao task list
ASAGAO_REQUIRE_APPROVAL="maybe" をオンとして扱います (1 か 0 を使ってください)
…(一覧は今のまま)
```

## 5. `--dry-run` との関係

- 今の required と同じ: `--dry-run` は捨てる写しに書き (`DecideApproval(…, required && !dryRun, …)` の `Off`)、積む予定を見せる。承認待ちの行も承認の行も作らない。
- `--dry-run` の結果に「本番では承認待ちになる」は出さない。フラグは呼ぶ側が付けたもので、呼ぶ側が知っている。設定の `required` のときも今は出していない (そろえる)。
- 確認札 (`require_confirm`) は今と同じ: dry run の札を付けて本番を流すと、札を確かめたうえで承認待ちに積む (札で承認待ちは飛ばせない、#246 の「札では飛ばせない」)。
- `outbox resolve --dry-run` は今と同じく断る。`asagao api --dry-run` は今と同じく通す (何も送らない)。

## 6. 守れること・守れないこと

- **オフにはできない**: フラグ・環境変数・設定のどれも、ほかの道のオンを切れない (2.1 の OR)。`--require-approval=false`・`ASAGAO_REQUIRE_APPROVAL=0` は「置いていない」と同じ。
- **git のフック**: `asagao hook install` のフックは `asagao git scan --hook HEAD` をフラグなしで動かし、コミットの文面からのコメントや完了を書く。フラグだけで動くエージェントが `git commit` をすると、この書き込みは承認待ちにならない (今の `required` でない設定のときと同じ)。環境変数ならフックの CLI も受け継ぐ。docs/agents.md と agent-guide に「コミットもするなら、フラグでなく `ASAGAO_REQUIRE_APPROVAL=1` を環境に置く」と書く。
- **フラグと環境変数は境界ではない**: エージェントは、フラグを付けずに呼べる。環境変数も、自分の動かすコマンドでは外せる (`env -u ASAGAO_REQUIRE_APPROVAL asagao …`)。`ASAGAO_ACTOR` と同じく自己申告の手すり。エージェントの書き込みを必ず承認待ちにしたいなら、エージェントが書けない設定ファイルに `required` を置く (今の docs/agents.md の「守れないこと」のとおり)。docs にこの 1 文を足す。
- **エージェントが設定を書ける場合**: 設定ファイルを書ければ `approval = "off"` にできる。環境変数は、どこに置いてもエージェントが外せる (Claude Code のプロジェクトの `.claude/settings.json`・`.claude/settings.local.json` の `env` は利用者の設定より強く、`ASAGAO_REQUIRE_APPROVAL=0` を書けば利用者の `1` が消える。プロジェクトの `.mcp.json` の `env` も MCP サーバーの値を上書きできる)。docs には「環境変数は付け忘れを防ぐためのもの。エージェントがプロジェクトの `.claude/`・`.mcp.json` や自分の環境を変えられるなら外せる。必ず承認待ちにするには、エージェントが書けない config.toml の `required`」とだけ書く。どこに置くと MCP サーバーまで届くか (Claude Code の設定の `env` が MCP サーバーの環境に入るか) は、実装のときに確かめてから書く。
- **子のプロセス**: `task ask` の子には 2.4 で渡す。`asagao hook` が git から動かす CLI は、git を動かしたプロセスの環境を受け継ぐ (エージェントの環境で動いた commit なら効く)。
- **誤った値はオン**: 綴り違いで黙ってオフにならないよう、誤った値はオンにして 1 行知らせる。
- 新しい入力は環境変数の値だけ (信用できない。比べるだけで表示には `%q` で出す。`termsafe` の writer を通る標準エラーに出す)。

## 7. 文書と説明

文書は日本語版を元に、同じコミットで `docs/en/` も直す。

- docs/cli.md: 冒頭の「すべてのコマンドで `--json` …」の段落の後に 1 段落: `--require-approval` (と `ASAGAO_REQUIRE_APPROVAL=1`) を付けると、設定によらず Asana と GitHub への書き込みを承認待ちに積む。設定の required は切れない。TUI と web には付けられない。リンクは agents.md の承認の節。
- docs/agents.md の「書き込みを承認してから送る」: 1 段落目に「CLI では `--require-approval` か `ASAGAO_REQUIRE_APPROVAL=1`」を足す。「守れないこと」の 1 に「フラグと環境変数はエージェントが外せる。必ずにするのは、エージェントが書けない設定の `required`」を足す。
- docs/setup.md の「AI の書き込みを承認してから送る」: MCP の段落を「MCP サーバーだけ (`asagao mcp --require-approval`)、あるエージェントの環境だけ (`ASAGAO_REQUIRE_APPROVAL=1` を、エージェントの書けない利用者の設定に置く)」に。
- docs/mcp.md の 152 行・543 行: `--require-approval` に「(か `ASAGAO_REQUIRE_APPROVAL`)」。
- docs/tui.md の承認待ちになる条件 (532 行)、docs/cli.md の `approval list` の説明 (197 行)、`internal/cli/approval_read.go` の Long (`With [write] approval = "required"…`): 「か `--require-approval`・`ASAGAO_REQUIRE_APPROVAL`」を足す。
- docs/agents.md と docs/local.md (`task ask`) に、`exchange_dir` には環境変数が渡らないこと (2.4)。
- agent-guide (`internal/cli/agentguide.go` と docs/agents.md の写し): 承認の箇条に 1 文足す: `To have your writes wait for the user's approval whatever the settings say (when the user asks you to), add ¦--require-approval¦ to the command; if you also make git commits, set ¦ASAGAO_REQUIRE_APPROVAL=1¦ in your environment instead (the post-commit hook runs asagao without your flags).` 利用者が頼んだときに使う形にし、いつも付けろとは書かない (利用者が off にしているのを勝手に変えないため)。
- `asagao context` には載せない (決めること 3)。

## 8. 実装の場所

- `internal/cli/root.go`: `app.requireApproval`・`app.envRequireApproval`、`root.PersistentFlags().BoolVar(&a.requireApproval, "require-approval", …)`、`PersistentPreRunE` で `a.decideRequireApproval(cmd)` (TUI と web は先に 2.3 の断り)。
- `internal/cli/audit.go`: `approvalRequired()` (2.1)。`requireApprovalEnv(getenv) (on, bad bool)` を同じファイルに (純粋で、テストしやすく)。
- `internal/cli/mcp.go`: ローカルのフラグを消し、`RequireApproval: a.requireApproval || a.envRequireApproval`。Long の文。
- `internal/cli/api.go`: `apiWriteAllowed(method, forced, load)`。
- `internal/cli/tui.go`・`internal/cli/web.go`: 2.3 の断り (文言は `i18n.New` の組)。
- `internal/domain/approval` の `ErrDirect`・`ErrRequired` の文 (4 章)。MCP の応答・テストの文の照合も直す。
- `internal/agentask`・`internal/wire/agent.go`・`internal/cli/root.go` の `Wiring.Asker`・`internal/cli/ask.go`・`internal/cli/tui.go`: 2.4 の道。`cmd/asagao` の `Wiring` の組み立ても直す。
- `internal/testguard/testguard.go`: `TestMain` で `ASAGAO_REQUIRE_APPROVAL` を消す (開発者の環境に置いてあっても、今の書き込みのテストが承認待ちにならないように。`ASAGAO_ACTOR` も同じく消すかを確かめる)。テストでオンにするのは `t.Setenv` か `Wiring.Getenv` だけ。
- 文書: 7 章のとおり。`internal/cli/docs_test.go` (agent-guide の写しの照合) が通ること。

## 9. テスト

- フラグ: 設定 `off` で `--require-approval` の `task complete` → 偽 Asana に要求が届かず、`--json` に `awaiting_approval`・`approval_id`。フラグなしでは今のまま送る (今のテスト)。
- `--require-approval=false` と設定 `required` → 承認待ち (切れない)。
- 環境変数: `1`・`true`・`maybe` (警告 1 行) でオン、`0`・`off`・空で今のまま。設定 `required` と `ASAGAO_REQUIRE_APPROVAL=0` → 承認待ち。
- 変える値の無い書き込み: 完了済みへの `task complete --require-approval` → `awaiting_approval` なし、承認の行も outbox の行も無い。`task complete a b` で a だけ完了済み → b の分だけ積む。
- `api -X PUT --require-approval` → 断り、偽 Asana に届かない。設定ファイルが読めないときも同じ断り。`api` の GET は通る。
- `outbox retry 1 --require-approval` → 断る。`project create --require-approval` → 断る。
- `--dry-run --require-approval` → 写しに書き、承認の行が本物の store に無い。
- MCP: `asagao mcp --require-approval` と `asagao --require-approval mcp` と環境変数で、`(*app).mcpServer` の `RequireApproval` が true (2.2 で切り出す関数のテスト)。
- TUI・`web` にフラグ → 断る。環境変数だけなら起動を止めない。
- `agentask.NewCommand(…, true)` の子の環境に `ASAGAO_REQUIRE_APPROVAL=1` が 1 つだけ (親の誤った値・`0` は渡らない)。false なら無い。TUI の `tuiAgent` は環境変数がオンなら true を渡す。
- git のフック: フラグだけで `git scan --hook` を動かすと今のまま送る (6 章の振る舞いを固定する)。環境変数なら承認待ち。
- 開発者の環境に `ASAGAO_REQUIRE_APPROVAL=1` を置いたまま `go test ./internal/cli/...` が通る (testguard)。

## 10. 決めること

1. **環境変数 `ASAGAO_REQUIRE_APPROVAL` を足すか**
   - A (おすすめ): 足す。エージェントが付け忘れても、利用者がエージェントの環境に置いておけば効く。MCP にも効く。コストは小さい。
   - B: フラグだけ。環境変数は要望が出てから。
2. **TUI・`asagao web` にフラグを付けたとき**
   - A (おすすめ): 断る (2.3)。効かないのに守られたと思わせない。環境変数は見ない。
   - B: 黙って無視し、help に「CLI と MCP だけ」と書く。
3. **今効いている方針を `asagao context --json` などで返すか** (#246 のコメントの案 B)
   - A (おすすめ): 返さない。フラグを付ければ呼ぶ側が確かにでき、結果の `awaiting_approval` でも分かる。設定の中身をエージェントに見せる道を増やさない。
   - B: `asagao context --json` に `approval_required: true|false` を足す (どれでオンかは出さない)。
4. **agent-guide に載せるか**
   - A (おすすめ): 「利用者が頼んだら `--require-approval` を付ける」の 1 文 (7 章)。
   - B: 載せない (docs/agents.md と docs/cli.md だけ)。
   - C: 「いつも付ける」と書く。利用者が off にしているのに承認待ちが溜まるので勧めない。
5. **断りの文から `[write] approval = "required"` を外すか** (4 章)
   - A (おすすめ): 外して「承認が必須です」にする。フラグや環境変数でオンのときに設定を探させない。
   - B: 今の文のまま。

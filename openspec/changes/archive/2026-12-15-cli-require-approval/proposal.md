# CLI の書き込みを、設定によらず必ず承認待ちに積む `--require-approval` (Issue #250)

振る舞いを足す変更。スキーマの移行はない (承認待ちの積み方・承認・送り方は #246 のまま)。

## なぜ

- #246 で、エージェントの書き込みを承認待ちに積む仕組みが入った。必ず承認待ちにする手段は、設定の `[write] approval = "required"` と `asagao mcp --require-approval` の 2 つだけで、CLI には無い。
- CLI を呼ぶエージェントから「設定によらず必ず承認待ちに積む方法」を求められた (#246 のコメント)。今は呼ぶ側が config.toml を自分で読み、`approval` の値と「他人が書ける設定」の判定をまねるしかない。

## 何を変えるか

- **全体のフラグ `--require-approval`**: すべてのコマンドが受け付ける (`--json`・`--no-context` と同じ root の persistent flag)。付けたコマンドは、設定が `required` のときとまったく同じに動く: Asana と GitHub への書き込みは承認待ちに積み、直に書く道 (`asagao api` の書き込み・プロジェクトの作成ほか) と `outbox resolve|retry|discard` は断る。オンにできるだけで、`--require-approval=false` でも設定の `required` は切れない。
- **環境変数 `ASAGAO_REQUIRE_APPROVAL`**: `1` などを置くと、その環境で動く CLI と `asagao mcp` がフラグを付けたのと同じになる。利用者がエージェントの環境 (Claude Code の利用者の設定の `env`、コンテナの環境) に置いておけば、エージェントが付け忘れても効く。値で切ることはできない。
- **`asagao mcp --require-approval`**: 書き方も意味も今のまま。中では全体のフラグと同じ 1 つの値を読む (MCP 専用のフラグを畳む)。
- **TUI と `asagao web`**: 人の入口なので、フラグを付けたら断る (何も起こさないのに守られたと思わせないため)。環境変数では断らず、書き込みも変えない。
- **変える値の無い書き込み**: 今と同じく積まず、通常の結果を返す (`awaiting_approval` は出ない)。
- **`task ask` の子のエージェント**: オンのとき (CLI はフラグか環境変数、TUI は環境変数)、子に `ASAGAO_REQUIRE_APPROVAL=1` を渡す (今は `ASAGAO_` で始まる変数をすべて落としている)。`[agent] exchange_dir` は子を起こさないので渡せない。
- **git のフック**: フックが動かす `git scan --hook` にエージェントのフラグは届かない。コミットもするエージェントには環境変数を勧める (docs・agent-guide)。
- **文書と説明**: docs/cli.md・docs/agents.md・docs/setup.md・docs/mcp.md (英語版も)、`asagao --help` のフラグの説明、`asagao mcp --help`、`agent-guide`。

詳しくは design.md。

## 変えないこと

- 承認待ちの積み方・指紋・署名・TUI と web の承認・送る前後の確かめ (#246・#247)。
- フラグと環境変数は、呼ぶ側 (エージェントやその環境) が自分を縛るためのもの。守りの境界は今までどおり、エージェントが書けない設定ファイルの `required` と、エージェントが書けない場所に登録した MCP サーバーの起動の引数。docs にもそう書く。
- 読むだけのコマンド、手元だけ (`desk:`) の書き込み、`auth`・`hook install`・`searches save` など Asana と GitHub に書かないコマンドは、設定の `required` のときと同じく今のまま。

## やらないこと

- 今効いている承認の方針を返すコマンドや `asagao context` の欄 (#246 のコメントの案 B)。design.md 「決めること」の 3。
- `--dry-run` の結果に「本番では承認待ちになる」を出すこと (付けたのは呼ぶ側なので、呼ぶ側が知っている)。

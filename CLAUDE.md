# asagao (Claude 向けメモ)

Asana をローカルの SQLite にキャッシュして扱う Go 製ツール。TUI (Bubble Tea v2)・CLI (cobra)・MCP サーバー (stdio) の 3 つの入り口がある。オフラインの変更は outbox に積んで、同期 (sync) のときに送る。

## パッケージ

| パッケージ | 役割 |
|---|---|
| `cmd/asagao` | エントリポイント |
| `internal/wire` | アダプター (store・Asana クライアント・トークンの保存先) と、その上のユースケース (`app.UseCases`)・同期を組み立てて入り口に渡す |
| `internal/tui` / `internal/cli` / `internal/mcpserver` | 3 つの入り口 (Markdown⇔HTML 変換や `*Local` 直呼びは禁止、`archtest` で検証)。MCP は読み取りをキャッシュから、書き込みを outbox 経由で行う。Asana には `app.Remote` を通して届く (`internal/sync` は import しない、ADR 0011) |
| `internal/chromehost` | Chrome 拡張の受け口 (`asagao chrome host`、Native Messaging)。1 通の読み書き・命令の表・入力の検査。`Reader` (読む関数だけ) を通して、`store.OpenReadOnly` で開いた store を読む。書くユースケース・`app.Remote`・`net`・`os/exec`・adapter は使わない (`archtest`、ADR 0013)。例外は、Asana から 1 件取る `pull_task` と、ローカルの会話に書く `add_comment` (書き手 `chrome`、#436) で、どちらも `cli` (`chrome_pull.go`・`chrome_comment.go`) が渡す関数を 1 つ呼ぶ。標準出力はメッセージだけ、エラーは種類だけを出す (#367) |
| `internal/chromesetup` | Chrome から asagao を呼べるようにする (`asagao chrome install`・`uninstall`・`status`、#367)。拡張のファイル (`extension/`、同梱)・起動のスクリプト・ブラウザの設定ファイルを書く、消す、調べる。拡張の JavaScript のテストは `exttest/` (`npm run -s ext:test`)。Asana のページの中には拡張の枠 (`inline.html`) だけを置き、ページの中のスクリプト (`inline.js`) にはローカルの中身を渡さず、`chrome.storage` なども使わせない (ADR 0015、`extension_test.go` の `TestContentScriptStaysApart`、#436。例外は、設定 `inlineMarks` を入にしたときの一覧の印の gid と件数だけ)。拡張のファイルを消したら `embed.go` の `formerFiles` に足す |
| `internal/app` | ユースケース層 (入り口共通の書き込み・プラン判定・`Query` の共通の読み取り)。`Remote` が置き場所のサービスへの接続を持ち回る (つなぐ・捨て直す・エラーに置き場所を付ける) |
| `internal/domain` (`outbox`・`task`・`project`・`tag`・`plan`・`rich`・`gid`・`timetrack`・`commitref`・`pullreq`) | 純粋ドメインロジック (`time.Now`・`os`・外部依存禁止、`archtest` で検証) |
| `internal/domain/desk` | 手元だけのデータ (`desk:`、Asana に送らない) の決まり: 書き手 (`tui`・`cli:agent`・`mcp:<名前>`)、使える項目、活動の種類、作業メモ。利用者向けは docs/local.md |
| `internal/domain/agentwatch` | 待っているエージェント (見張り) と、TUI の `@` で頼むこと (頼みごと) の決まり: 見張りの状態、頼みごとの段階と断る理由、だれに渡すか (#361)。見張りの id は出力・エラーに出さない |
| `internal/readmodel` | store が表示用に返す DTO の型 |
| `internal/ui/format` | 画面向けの表示名 (outbox の操作の説明など)。日本語と英語は `internal/i18n` の組で持つ (#184) |
| `internal/asana` (`model`) | Asana REST クライアント (batch、events、custom fields、dependencies、レート制限と任意のリミッター)。`model` は API が返す型 |
| `internal/auth` (`tokenstore`) | OAuth (PKCE)・PAT、トークンの保存先 (keychain / 1Password / ファイル) |
| `internal/store` | SQLite キャッシュ。マイグレーションは `schema.go` の `migrations` (末尾に足すだけ)。outbox もここ |
| `internal/sync` | Push (outbox 送信、照合) と Pull (Events API の差分、`modified_since`、全件)。push は flock で排他。部品 (`Pusher`・`Puller`・`Details`・`Goals`・`Templates`・`Search`・`Projects`) ごとに小さなポート、`Syncer` がまとめる。Asana の提供元として `app.Remote` に包まれる (入り口は直に持たない) |
| `internal/github` (`model`) | GitHub の GraphQL クライアント (読むのと、Projects の Item のフィールドを書く (`write.go`)・下書きと Issue を作る (`send.go`)・Issue と PR にコメントを書く (`comment.go`)。トークンは api.github.com だけ、gh のトークンを借りる)。入り口は import しない |
| `internal/ghsync` | GitHub の提供元 (`app.Provider`): PR の同期・詳細・1 件を取る。Projects (v2) の定義と Item・Item の詳細を取る (読むのは `app` の `ghprojects_query.go`、設定の `[github] projects` だけ)。outbox の GitHub の行 (`place='github'`、`github.set_field`・`github.create_*`・`github.add_comment`) を送る (`push.go`: 先読み・競合・上限と休み、`push_send.go`: 手元のタスクを作る・印で照合する、`push_comment.go`: コメント。積むのは `app` の `ghfields.go`・`desk_github.go`・`comments_github.go`)。ログインの世代 (`gh_state.generation`) が変われば書かない。`gh_*`・`item_links` の SQL は store の `gh*.go`・`links*.go` だけ (ADR 0012、利用者向けは docs/github.md) |
| `internal/netlimit` | 進まなくなった HTTP の要求をあきらめる (`Client` で `http.Client` を包む。包むのは `auth` で、Asana との通信に効く)。つながるまで・本文を送る・返事が始まる・返事の続き、のどれかが 60 秒 (`Stall`) 止まったら `StallError`。サーバーに届いたかは分からない。遅い回線の大きな添付を切らないよう、要求全体の時間には上限を付けない |
| `internal/richtext` | Asana の `html_text` ⇔ エディタ用 Markdown |
| `internal/termsafe` | 端末の制御文字を取り除く |
| `internal/imageview` | インライン画像 (kitty プレースホルダ)、添付を開く |
| `internal/config` / `internal/settings` | 設定ファイル (`$XDG_CONFIG_HOME/asagao/config.toml`) の読み書きと、設定の型 |
| `internal/textdiff` | 文字 (書記素、`uax29`) と行の差分 (Myers と近い編集のまとめ)。編集の数と歩数の予算 (`Budget`) で打ち切る。TUI の承認待ちの画面が使う |
| `internal/xdg` | 設定・データの置き場所 (XDG ベースディレクトリ) |
| `internal/repoctx` | フォルダとプロジェクトを結び付ける `.asana.json` を読む |
| `internal/dates` | 相対・絶対の日付の解釈 (CLI・TUI・MCP 共通) |
| `internal/i18n` | 表示の言語 (日本語・英語) と文言の組 (`New`・`NewN`)、言語の決め方 (`Detect`)、組で書くエラー (`Errorf`・`Message`)。標準ライブラリだけで、どの層からも使える。言語を決めるのは `cli/root.go` の `a.decideLang` だけ (`archtest`。例外は英語の作り物のデータを作る `scripts/demodata`) |
| `internal/browser` | URL をブラウザで開く |
| `internal/gitrepo` | git のコマンドを動かす (コミットを読む、フックの置き場所)。入り口は `os/exec` で git を直接動かさない (`archtest`) |
| `internal/procid` | 前に見たプロセスがまだ動いているか (番号の使い回しとゾンビも見分ける)。`agent wait --parent` が使う (#372)。`--parent auto` のために、シェルを飛ばして呼び出し元を探す (`Caller`)。見るだけで、シグナルは送らず、相手の引数は読まず、名前はパッケージの外へ出さない |
| `internal/agentask` | `[agent]` のエージェントにタスクについて質問する (#173)。設定のコマンドを新しいセッションで動かし、まとめた文章 (`app` の `AskText`) を標準入力に渡す。トークンの環境変数を外し、時間・大きさに上限、止めたらプロセスグループごと止める。入り口は `os/exec` でなくこれを使う (`archtest`) |
| `internal/explain` | `[explain]` の、利用者が設定した自分のコマンドでタスクの説明を開く (#445)。引数の `{gid}` だけを gid に置き換え (形を確かめる)、シェルを通さず、新しいセッション (端末なし)・標準入力は空・標準出力は捨てて動かす。環境変数は `[agent]` と同じ絞り方 (`childenv.Narrow`) に加え、AI の鍵も渡さない (`childenv.WithoutAgentKeys`)。標準エラーは名前の無い一時ファイルで受け、失敗のときに先頭の 1 行だけを出す。同時に 4 個まで。止めない (待つのをやめるだけ)。使うのは `tui`・`cli` だけで、`mcpserver`・`webui`・`chromehost` は import しない (`archtest`) |
| `internal/childenv` | asagao が動かすコマンドに渡す環境変数。自分の道具 (git・gh・op・open) には asagao の秘密だけを落とし (`Environ`)、利用者のコマンド (`[agent]`・`[explain]`) にはトークン・鍵・パスワード付きの URL も落とす (`Narrow`)。AI の鍵は `[agent]` にだけ渡す (`[explain]` は `WithoutAgentKeys` で落とす) |
| `internal/archtest` / `internal/testguard` | アーキテクチャ依存・`TestMain` 隔離の自動検証 |
| `internal/testsupport` (`fakehttp`・`fakeasana`・`fakegithub`・`storefile`・`poll`) | テスト専用の偽のサービス (新しいテストの偽 Asana はここを使う) と、移行済みの store をテストごとにコピーする `storefile` (新しいテストの store はこれで作る)、条件が真になるまで上限つきで見直す `poll`。本番のコードからは import しない (`archtest`) |

## 確認コマンド

```sh
gofmt -l ./cmd ./internal   # 何も出なければよい
go build ./... && go vet ./...
go test -race ./internal/<pkg>/ -run <関係するテスト>   # 全体は PR の CI に任せる
npm run -s spec:validate    # 仕様 (openspec/) を変えたとき
npm run -s ext:test         # Chrome 拡張 (internal/chromesetup/extension) か asagao web の app.js を変えたとき
```

`.claude/settings.json` の `env` で、Bash の既定の上限を 10 分 (`BASH_DEFAULT_TIMEOUT_MS`)、`go test` の上限を 20 分 (`GOFLAGS=-timeout=20m`) にしてある。`-timeout` や Bash の `timeout` は付けなくてよい。

CI は PR のとき ubuntu で `go vet`・`go test -race`・govulncheck (依存の脆弱性)・仕様の検証 (design.md の大きさを含む)・`scripts/land_test.sh` とフックのテストを回す (README.md・README.ja.md・docs/ の変更でも、文書と実装の照合のテストのために回る)。変わっていないパッケージは前に通った結果を使う (テストの中で `go build`・`go list` を動かすパッケージを足したら、ci.yml の `-count=1` の一覧にも足す)。main へのマージのあとにも、次の PR が使うキャッシュを作るために回る。macOS は週に 1 回と手動 (`gh workflow run CI`) だけで、このときは全部を走らせる。PR はいくつかの作業をまとめて 1 つにする。出力を読むときは `| grep -v '^ok\|no test files'` で失敗だけに絞る。

- **コミットの前に `gofmt -w` をかける。** `gofmt -l ./cmd ./internal` が空になってからコミットする。CI (`vuln` ジョブ) も同じことを確かめ、空でなければ落ちる。

## 守ること

- **機能は、設計を承認してから実装する。** 使い勝手が変わる機能の Issue は、いきなりコードを書かない。
  1. `openspec/changes/<変更>/` に proposal・design (画面のモック付き)・tasks・specs を書き、`openspec validate <変更> --strict` を通す。design.md は 25KB まで。超えるなら段階ごとのファイル (`design-<段階>.md`) に分ける (`npm run spec:validate` の `scripts/check_design_size.sh` が確かめる)。
  2. 名前を付けないレビューのサブエージェント 1 人に、観点 (使い勝手・データの安全性など) を並べて渡して見てもらい、high/medium を直す。
  3. リーダーが要点と「決めること」をユーザーに見せる。ユーザーが確かめたら、リーダーが `openspec/changes/<変更>/APPROVED` (日付と「ユーザー承認」) を置く。実装担当は自分で置かない。
  4. 実装・テスト・レビュー。
  - `scripts/hooks/openspec-guard.sh` (`.claude/settings.json` の PreToolUse フック) が、APPROVED を足していないブランチでの `cmd/`・`internal/` の `.go` の書き換えを止める。設計を main に取り込み済みなら、ブランチ名を `<変更>-…` (例: `custom-field-confirm-1`) にすれば止まらない。不具合の修正はブランチ名を `fix-<Issue 番号>` にすれば止まらない。`/mutation` の一時の worktree (ブランチ `mut-<branch>`) とマージの途中 (ぶつかったところの解決) も止まらない。
  - `cmd/`・`internal/` の `.go` は Edit / Write で書き換える。sed -i・リダイレクト・tee・python の書き込みなど、シェルでの書き換えは `scripts/hooks/no-shell-go-edit.sh` (Bash の PreToolUse フック) が止める。新しいファイルは Write、名前の変更は `git mv`、たくさんの箇所を同じように直すときは Edit の `replace_all` を使う。`gofmt -w`・`git mv`・リポジトリの外 (スクラッチパッドなど) への書き込みは通る。
  - 設計のレビューは 1 回にする。直したあとの確認は、high と medium の箇所だけを 1 人に見てもらう。
- **信用できない入力を扱う変更は、レビューにセキュリティの観点を入れる。** agent (MCP・CLI) からの入力、ファイル・パス、外の URL、外のサービスから来た文字列を扱う変更が対象。大きさの上限、書き手の詐称、シンボリックリンク、端末の制御文字を見る。
- **リリースの前に、全体のセキュリティレビューを 1 回する** (名前を付けないサブエージェント)。もとからあるコードの穴は、変更ごとのレビューでは見つからないため。
  - 前の版からの差分だけにしない。外から来た文章 (Asana・GitHub・エージェント・ファイル) が、**出口に届くまでの道を、毎回端からたどる**。
  - 出口ごとに担当を分けて見る: 端末 (TUI・CLI)、ブラウザ (`asagao web`・Chrome 拡張)、エージェント (MCP・`--json`・`[agent]` に渡す文章)、外へ送るもの (Asana・GitHub・起動するコマンド)。
- **本物の Asana に書き込まない。** テストは `httptest` の偽サーバーを使う。
  - 例外は、本物での確認 (#31・#47) のテスト用ワークスペース (gid `1220646164450270`) だけ。必ず `~/asagao-test/asagao` (設定・データ・トークンを `~/asagao-test` に分けたもの) を通す。
  - 書き込むのは、確認のために作ったもの (前置き付きのプロジェクトとその中のもの、テンプレート・カスタムフィールド・ゴール・ポートフォリオ) だけ。ほかのユーザーのものや既存のものには触らない。作ったものは最後に消す。
  - 書き込みは無料プランで 150 回/分に収める。ふだんのトークン・keychain・`~/.config/asagao` には触らない。
- **本物の `~/.local/share/asagao/store.db` を、作業中のブランチのビルドで開かない。** スキーマが進んで、元に戻せなくなる。動かして確かめるときは `XDG_DATA_HOME` と `XDG_CONFIG_HOME` を一時ディレクトリに向ける。
- **テストで固定の時間を待たない** (`time.Sleep`、短い `time.After`。ADR 0014、`archtest`)。終わった知らせを待つ・偽の相手を止めて放す・`testing/synctest` で時計を進める・後ろに目印の操作を流す。知らせてもらう手段が無いとき (別のプロセス・ファイルのロック・store の中身) だけ `internal/testsupport/poll` の `poll.Until` を使う。
- **マイグレーション** は `internal/store/schema.go` の末尾に足す。並行するブランチで番号がぶつかるので、取り込む順番はリーダーが決める。
- **Asana から来た文字列は termsafe を通す。** 主な通り道は 3 つ: store の driver ラッパー (`termsafe_driver.go`)、JSON 列をデコードする場所 (`termsafe.Unmarshal`)、CLI の writer。新しく表示やエラーメッセージに出すときも通す。
  - **入口で通しただけでは足りない。** そのあとで文字を元に戻す処理 (HTML・Markdown の文字参照、JSON や URL のエスケープ、描画のライブラリ) は、取り除いた文字をまた作れる。元に戻す処理を足すとき・使うときは、そのあとでもう一度確かめる。
  - テストは、生の制御文字だけでなく `&#27;` のような書き方でも試し、途中の値でなく、出口に最後に出る中身を見る。
- **文書は日本語版 (`docs/*.md`・`README.ja.md`) が元。** 英語版のあるもの (`docs/en/` にあるもの全部と `README.md`) に当たる日本語版を変えたら、同じコミットで英語版も直す。
- **ユーザーに判断を押し付けない。** 同期の状態があいまいなとき (送れたか分からない、など) は、Asana を見て自動で照合する。確かめられなければ保留にして、次の同期で再確認する。ユーザーに聞くのは、どうしても決められないときだけ。
- **git**
  - commit や push は、頼まれたときだけ。
  - `git add -A` は使わない。ほかの人の未コミットのファイルを巻き込むので、ファイルを指定する。
  - 並行して作業するときは `.worktrees/<branch>` に worktree を切る。
  - worktree に `node_modules` のリンクを置かない。openspec は PATH に入っているので、worktree の中でもそのまま `npm run -s spec:validate` が動く。未追跡のリンクが残ると、`scripts/land.sh merge` が「未コミットの変更がある」として止まる。
  - `git checkout -- .` や `reset --hard` は、自分専用の worktree の中でだけ使う。
- 依存を足すときは、理由をコミットメッセージに書く。
- **エージェントの署名**: `git log`・PR・Issue (コメント含む) で書き込み元が分かるよう、Claude Code は system-reminder 指定の `Co-Authored-By` (`LAND_TRAILERS` 含む) と `🤖 Generated with [Claude Code](https://claude.com/claude-code)` を必ず付ける（Gemini 側は `Co-Authored-By: Gemini (Antigravity) <noreply@google.com>` と `🤖 Generated with Gemini (Antigravity)` を使用）。
  - PR の本文と Issue (コメント含む) は日本語で書く。コミットのメッセージと PR のタイトルは英語でよい。

- **現在仕様の目次**: `openspec/SPEC-INDEX.md` は `scripts/gen_spec_index.py` の生成物 (手で編集しない)。変更は同じ PR 内でアーカイブまで行い (実装コミットとアーカイブコミットは分ける)、アーカイブ時に触った領域の `## Purpose` を見直して、`npm run spec:index` の差分をアーカイブコミットに含める。Purpose は要件の言い換えではなく「この領域が担うこと／担わないこと」を人間が読んで分かる 2〜4 行で書く。生成し忘れは CI の spec ジョブが落とす。

## チームで作業するとき

進め方の決まり (名前付きのチームメイトは 1 Issue につき実装担当だけ、テストとレビューはサブエージェント、など) は `~/.claude/CLAUDE.md` にある。ここには asagao に固有のことだけを書く。

- 役割ごとの決まりは `.claude/agents/` にある (`asagao-coder` / `asagao-tester` / `asagao-reviewer`)。汎用の `coder` などより、こちらを使う。
- テストとレビューの両方を呼ぶのは、`sync` / `store` / マイグレーション / セキュリティ / 複数層の変更に絞る。
- 全パッケージの `go test -race ./...` は手元では回さず、PR の CI (ubuntu、`-race` 付き) に任せる。実装担当とテスト担当は、変えたパッケージだけを回し、重いもの (`internal/tui` など) は `-run` で絞る。CI で落ちたら、落ちたテストだけを手元で回して直す。
- 同じ文書 (docs/*.md など) を書き換える作業を並行させない。並行するなら、文書は片方のブランチにまとめる (取り込みのときにぶつかるため)。

- `/land`: ブランチを取り込み、確認して PR を作る。`scripts/land.sh status` で worktree・origin との差・開いている PR と CI を 1 回で見る
- `/issue`: Issue を作る
- `/mutation`: テストの強さを確かめる

<!-- GENERATED from openspec/specs/ by gen_spec_index.py. Do not edit by hand. -->

# 現在仕様インデックス

正は `openspec/specs/`。ここは「今どうなってるか」を一望するための目次。

| 領域 | 概要 | 要件数 |
|---|---|---|
| [agent-support](specs/agent-support/spec.md) | Claude Code などの AI エージェントが asagao を使うときの入り口の振る舞いを決める: 作業の文脈 (`.asana.json`・`get_… | 47 |
| [agent-watch](specs/agent-watch/spec.md) | 開いているエージェントのセッションが、利用者の書き込み・承認の結果・Asana の変更・自分あての頼みごとを待ち (`wait_for_activity`・`a… | 13 |
| [ask-agent](specs/ask-agent/spec.md) | TUI・CLI・MCP から、タスク・木・プロジェクト (TUI では印を付けた 20 件までのタスクも) の中身と質問を 1 つの文章にまとめて、設定 `[a… | 18 |
| [audit-log](specs/audit-log/spec.md) | Records the writes that the TUI, the CLI and the MCP server make to Asana and Gi… | 8 |
| [auth-token](specs/auth-token/spec.md) | Asana にログインし、トークンを保存して使う振る舞いの基準。OAuth (PKCE) と Personal Access Token (PAT)、トークンの… | 14 |
| [chrome-extension](specs/chrome-extension/spec.md) | Asana を開いている Chrome の横のサイドパネルに、この PC にだけあるもの (ローカルのサブタスク・会話、結び付けた PR) と、利用者を待ってい… | 21 |
| [docs-and-help](specs/docs-and-help/spec.md) | How asagao's help and documents are written and kept true: the CLI help, the fir… | 3 |
| [explain-command](specs/explain-command/spec.md) | 利用者が `config.toml` の `[explain] command` に置いた自分のコマンドで、タスクの説明 (自分で作ったページなど) を開く領域… | 7 |
| [git-link](specs/git-link/spec.md) | コミットメッセージに書いたタスクの参照 (`#<gid>`、`asana#<gid か custom ID>`) を読み、そのタスクにコミットを記録するコメント… | 8 |
| [github-pr-review](specs/github-pr-review/spec.md) | Asana のタスクとローカルのタスク (`desk:`、Issue #263) に結び付いた GitHub のプルリクエストを読み取りだけで取り、そのレビュー… | 27 |
| [github-projects](specs/github-projects/spec.md) | GitHub Projects (v2) を読んで見せる振る舞いの基準 (Issue #105)。設定 `[github] projects` に書いた Pro… | 10 |
| [github-write](specs/github-write/spec.md) | asagao が GitHub に書くことの基準。Item のフィールドを変える、ローカルのタスク (`desk:`) を下書きか Issue として送る (I… | 21 |
| [local-tasks](specs/local-tasks/spec.md) | この PC にだけ置き、Asana に送らない「ローカル」のプロジェクト・セクション・タスク・コメント (`desk:`) の基準 (Issue #99)。持て… | 104 |
| [outbox-push](specs/outbox-push/spec.md) | ローカルの変更を outbox (送信待ちの操作) に積み、Asana に送り (push)、送れたか分からないときに Asana を見て照合する振る舞いの基準… | 93 |
| [place-providers](specs/place-providers/spec.md) | TUI・CLI・MCP サーバーの 3 つの入り口が、置き場所のサービス (今は Asana) に `app.Remote` を通して届くときの基準。接続の持ち… | 7 |
| [project-views](specs/project-views/spec.md) | プロジェクトごとに絞り込み・グループ分け・表示の組を名前付きのビューとして保存して切り替える決まり (Issue #242)。ビューの中身 (状態・タグ・項目・… | 14 |
| [remote-search](specs/remote-search/spec.md) | キャッシュにないタスク・ユーザー・タグを Asana で探す振る舞いの基準 (Issue #36)。検索 API と typeahead (プランで使えなければ… | 9 |
| [rich-text](specs/rich-text/spec.md) | Asana の rich text (`html_notes` / `html_text`) と、エディタで書く Markdown を相互に変換する振る舞いの基… | 29 |
| [store-lifecycle](specs/store-lifecycle/spec.md) | キャッシュ (SQLite の `store.db`) を開く・移行する・排他する・初期化する振る舞いの基準。TUI・CLI・MCP サーバーの複数のプロセスが… | 14 |
| [sync-pull](specs/sync-pull/spec.md) | Asana の変更をキャッシュに取り込む振る舞い (pull) の基準。全件・poll (modified_since)・Events API の差分の 3 つ… | 55 |
| [task-export](specs/task-export/spec.md) | タスクの一覧の行の形 (親をたどった `ancestors`、種類の絞り込み、サブタスクを平らに並べること) と、一覧をホストのファイルに書き出す振る舞いの基準… | 14 |
| [task-filter](specs/task-filter/spec.md) | タスクの絞り込みの決まり。同じ軸に複数の値を指定するとき (Issue #240) は、同じ軸の値は OR、違う軸は AND、タグは「すべて付いている」も選べ、… | 13 |
| [task-grouping](specs/task-grouping/spec.md) | タスクの一覧を 2 段までの基準でグループ分けする決まり (Issue #241)。TUI での選び方、入れ子の見出しとたたみ方、ボード・カレンダーでの扱い、記… | 5 |
| [tui-bulk-edit](specs/tui-bulk-edit/spec.md) | TUI のタスク一覧 (とタイムライン) で、印を付けた複数のタスクに同じ変更をまとめてかける操作の基準。Asana の Web の複数選択の「フィールドを編集… | 10 |
| [tui-keys](specs/tui-keys/spec.md) | TUI のキーの決め方の基準 (Issue #326)。同じ動詞はどの画面でも同じキーで動き、値や行き先は重ねた窓で選ぶこと、消す・上書きするキーは確かめてから… | 15 |
| [tui-layout](specs/tui-layout/spec.md) | TUI の画面の配置と、ボードとリストの見せ方の決まり (Issue #243・#259・#268・#271・#290・#306)。ボードの列幅 (段階と自動)… | 25 |
| [tui-navigation](specs/tui-navigation/spec.md) | TUI の中をどう動くかの決まり。ページ移動のキーをどの画面でもそろえ、ボードの最初と最後の列、リストの次と前のグループへ跳ぶキーを持つ (Issue #244… | 24 |
| [ui-language](specs/ui-language/spec.md) | TUI・CLI・MCP の表示を日本語と英語で出す。言語は `ASAGAO_LANG`、設定の `[ui] language`、ロケールの順に決め、3 つの入り… | 4 |
| [web-approval](specs/web-approval/spec.md) | 承認待ちの書き込みを、TUI の外からブラウザで passkey (WebAuthn) を使って承認するための基準。`asagao web` は localho… | 10 |
| [write-approval](specs/write-approval/spec.md) | エージェント (CLI と MCP) の書き込みを outbox に承認待ちとして積み、人が TUI (と web の passkey) で中身を見て承認したも… | 44 |
| [write-flow](specs/write-flow/spec.md) | TUI・CLI・MCP サーバーの 3 つの入り口が、書き込みを受けてからローカルに反映し、outbox に積み、送り、結果を知らせるまでの流れの基準。入り口ご… | 59 |

## agent-support — agent-support Specification

Claude Code などの AI エージェントが asagao を使うときの入り口の振る舞いを決める: 作業の文脈 (`.asana.json`・`get_context`)、書き込みを試す `--dry-run`、MCP の道具の組 (`--tools`、既定は core だけ) と道具名の接頭辞、instructions・定型プロンプト・`agent-guide` で伝える使い方とその大きさの上限、何も送らない形 (`--pull-only`)、変更や承認の結果を外から読み・待つ入り口 (`task changes`・`watch`。プロジェクトや、タスクを参照で並べたローカルのプロジェクトで絞れる)、TUI に開く先を知らせる `open_in_tui`。 道具ごとの読み書きの中身や、書き込みの許可 (`--allow-write`・承認) の細部、組 `watch` の道具で待つことと頼みごとに答えること (agent-watch) は扱わない (それぞれの領域が持つ)。主な実装は `internal/repoctx`・`internal/cli` (dryrun.go・agentguide.go)・`internal/mcpserver` (server.go・toolgroups.go・toolnames.go・agent.go)。

- .asana.json を探す
- .asana.json の検査
- CLI の既定に .asana.json を使う
- asagao context
- MCP の get_context
- MCP の定型プロンプト
- エージェント向けの使い方のブロック
- CLI と MCP でタスクを分けて返す
- 分けられないときと、分けないとき
- MCP の instructions にローカルの使い方を書く
- ローカルに関わるツールの説明
- ローカルへの書き込みだけを許すフック
- エージェントガイドに書くローカルの使い方
- エージェントガイドの今の行をローカルに合わせる
- MCP の文書とサーバーをずらさない
- instructions とガイドに Asana に置くローカルのものと送り方の決まりを書く
- フックはローカルへの書き込みを許し、送るのは許さない
- 確認札が必須なことをエージェントに知らせる
- MCP の書き込みを起動の引数で絞る
- update_task の引数と欄を許可で確かめる
- 許可の指定の誤りで起動しない
- 許されている書き込みをエージェントに知らせる
- --json のときのエラーを JSON で出す
- MCP の道具名に接頭辞を付ける
- 接頭辞の形を起動のときに確かめる
- 案内の文の道具名を見える名前に合わせる
- 道具名と同じ綴りの値には接頭辞を付けない
- ローカルへの書き込みを許すフックと接頭辞
- list_local_activity は読むだけの道具として扱う
- MCP の sync を取り込むだけにする引数
- 送らない MCP サーバー
- 送らない MCP サーバーで隠す道具
- MCP の create_task で種類とフィールドを渡す
- CLI の task create で種類とフィールドを渡す
- 許可を絞ったサーバーの作成の種類とフィールド
- watch で Asana の変更の記録を流す
- watch の取り込むだけの同期
- Asana の変更の記録を CLI と MCP で読む
- Asana の変更の記録をプロジェクトで絞る
- 承認の結果を watch で待てることを案内する
- まとめと理由と人の書き換えを案内する
- ローカルの担当と前提の使い方を案内する
- MCP の open_in_tui
- MCP の道具を組に分けて既定では core だけを出す
- 出していない道具を呼ばれたら断る
- 承認必須のサーバーはどの引数でも断る道具を出さない
- 既定の道具の一覧と instructions の大きさに上限を置く

詳細: [specs/agent-support/spec.md](specs/agent-support/spec.md)

## agent-watch — agent-watch Specification

開いているエージェントのセッションが、利用者の書き込み・承認の結果・Asana の変更・自分あての頼みごとを待ち (`wait_for_activity`・`agent wait`)、その間「見張り中」として TUI に出て、`@` からの頼みごとを 1 回だけ受け取って答える流れを決める (Issue #361)。見張りの状態、待たせたエージェントが落ちたときの片付け (`agent wait --parent`)、だれが頼めてだれが答えられるか、期限切れ・取り消し・見失わないための見せ方を含む。 頼みごとは承認の代わりにならない。Asana への書き込みの確認と承認、記録そのものの中身、Asana との同期は扱わない (それぞれの領域が持つ)。質問をまとめる文章と会話の残し方、`[agent]` のコマンドに聞くことは ask-agent が扱う。 主な実装は `internal/domain/agentwatch`・`internal/app` (agentwait.go・agentwatch.go・ask_watcher.go)・`internal/store` (agentwatch.go)・`internal/procid` と各入り口。

- 新しい動きを待って返す
- 取りこぼさずに続きから待つ
- 自分とほかのエージェントの書き込みでは起きない
- 見張り中のエージェントを出す
- 見張り中のエージェントに頼む
- 頼みごとを 1 回だけ受け取り、1 回だけ答える
- 答えが来ないときに利用者が抜けられる
- 頼みごとを作れるのは TUI の利用者だけ
- 頼みごとの文章と、承認の決まり
- 待たせたエージェントがいなくなったら待つのをやめる
- 待たせたエージェントを自分で見つける
- 見る相手の pid を待つ前に確かめる
- 使い方のブロックで見る相手を渡させる

詳細: [specs/agent-watch/spec.md](specs/agent-watch/spec.md)

## ask-agent — ask-agent Specification

TUI・CLI・MCP から、タスク・木・プロジェクト (TUI では印を付けた 20 件までのタスクも) の中身と質問を 1 つの文章にまとめて、設定 `[agent]` のエージェント (コマンドか共有フォルダ) か、TUI では見張り中のエージェントに聞き、続けて聞ける会話としてこのコンピューターに残す (30 日・件数の上限で消える)。 答えは表示するだけで、利用者が選んで確かめたときだけ、答えをローカルの会話に下書きとして置くか、答えの案をローカルのサブタスク・メモとして作る。 Asana には何も送らず (送るのはローカルのものを送るいつもの操作)、エージェントを動かす仕組みそのもの (トークンを外す・上限・止める) は `internal/agentask` が、見張り中のエージェントに頼みごとを渡して答えを受け取る流れは agent-watch が担う。

- 質問とタスクの中身を 1 つの文章にまとめる
- 設定のコマンドで答えを受け取る
- エージェントにトークンを渡さない
- 名前の決まった秘密を渡さない
- エージェント自身の鍵と設定は渡す
- パスワード付きの URL を渡さない
- 設定を確かめてから動かす
- 共有フォルダで答えを受け取る
- 答えは表示と人が決めた下書きにだけ使う
- TUI・CLI・MCP から質問できる
- 木とプロジェクトを材料にして聞く
- 前の質問と答えを踏まえて続けて聞く
- 会話をこのコンピューターに残し、決まりで消す
- 答えの案を、人が選んで確かめてからローカルに作る
- 会話を CLI と MCP から扱う
- MCP から保存した会話の案を作る
- 印を付けたタスクについて質問できる
- エージェントに頼む窓は enter まで何も渡さない

詳細: [specs/ask-agent/spec.md](specs/ask-agent/spec.md)

## audit-log — audit-log Specification

Records the writes that the TUI, the CLI and the MCP server make to Asana and GitHub as one JSON line each (queued, result, refused), when `[audit] file` is set, so that what an AI wrote can be checked later.

- 設定で書き込みの記録を有効にする
- 積んだときを記録する
- 送った結果を記録する
- 断ったときを記録する
- 長い文の扱いを選べる
- 記録のファイルを守る
- 記録が書けなくても書き込みは進める
- 許可にない書き込みを断ったときの理由

詳細: [specs/audit-log/spec.md](specs/audit-log/spec.md)

## auth-token — auth-token (認証とトークンの保存)

Asana にログインし、トークンを保存して使う振る舞いの基準。OAuth (PKCE) と Personal Access Token (PAT)、トークンの保存先 (keychain / 1Password / ファイル) の選び方、更新したトークンの保存、ログインしていないときの知らせ方、環境変数の秘密をほかのコマンドに渡さないことを書く。コンテキストは「認証」(docs/design/context-map.md)。今の実装は `internal/auth` (oauth.go、tokensource.go)、`internal/auth/tokenstore`、`internal/cli/auth.go`、`internal/config`。

- OAuth は PKCE と state で守る
- client ID と client secret
- PAT は確かめてから保存する
- トークンの選び方
- 更新したトークンを保存する
- 保存先の選び方
- 旧名 asana-tui で保存したログインも使う
- ログアウトは旧名のログインも消す
- ファイルの保存先は自分だけが読める
- ファイルの保存先のシンボリックリンクは確かめてから使う
- トークンのファイルは自分のものだけを読む
- ログインしていないときの知らせ方
- 保存先を移す
- 動かすコマンドに Asana の秘密を渡さない

詳細: [specs/auth-token/spec.md](specs/auth-token/spec.md)

## chrome-extension — chrome-extension (Chrome の拡張)

Asana を開いている Chrome の横のサイドパネルに、この PC にだけあるもの (ローカルのサブタスク・会話、結び付けた PR) と、利用者を待っているもの (返事待ち・答え・承認待ち) を見せる流れを決める (Issue #367)。同じものを、Asana のページの中 (タスクの詳細・プロジェクトの一覧の上・サイドバー) に置く拡張の枠にも出し、設定で選べば一覧の行に件数の印を出す (Issue #436)。拡張が同じ PC の asagao を呼ぶ受け口、呼べるようにする `asagao chrome install`・`uninstall`・`status`、「隠す」と件数を含む。 Asana には書かない。ローカルに書けるのは、開いているタスクのローカルの会話に発言を 1 つ足すこと (書き手 `chrome`) と、利用者が押したときに Asana から 1 件取ってキャッシュに入れることだけ。直す・消す・済みにする・承認する・Asana に送ることは扱わず、TUI と asagao web に案内する (write-approval・web-approval が持つ)。書き手と直す権利は local-tasks、Chrome からの発言で待ちが終わることは agent-watch が持つ。store を読むだけで開く決まりは store-lifecycle が持つ。 主な実装は `internal/chromehost`・`internal/chromesetup` (拡張は `extension/`)・`internal/cli` (chrome*.go)。

- 受け口は決まった拡張の、決まった命令にだけ答える
- 手元にないタスクを、押したときだけ 1 件取る
- 受け取る 1 通の検査
- 返す 1 通は 1 MB に収める
- 版の食い違いを伝える
- つなぐコマンド
- 外すコマンドと、調べるコマンド
- ローカルの中身は拡張のページの中にだけ出す
- 信用できない文字を HTML にしない
- このページの中身を出す
- ローカルのプロジェクトをどのページからでも見る
- あなたの番を古い順に出し、承認は案内だけにする
- パネルで読んだ答えは消える
- 隠している間は何も出さない
- 名前や文を拡張に残さない
- Asana のページの決まった場所にだけ枠を置く
- 枠に出すものはタブの URL だけで決める
- ページの中の欄は控えめに出し、続きはパネルに任せる
- ローカルのコメントをパネルから足す
- ページの中の枠からは書かせずパネルを開く
- 一覧の印は設定で選んだときだけ出す

詳細: [specs/chrome-extension/spec.md](specs/chrome-extension/spec.md)

## docs-and-help — docs-and-help Specification

How asagao's help and documents are written and kept true: the CLI help, the first-run output and the MCP server are in English, the Japanese pages are the originals with English versions of the main ones in docs/en/, and tests check the documents against the commands and tools.

- CLI のヘルプと最初の同期までの出力は英語
- MCP の説明とプロンプトは英語
- 文書の CLI のコマンドとフラグを実装とずらさない

詳細: [specs/docs-and-help/spec.md](specs/docs-and-help/spec.md)

## explain-command — explain-command Specification

利用者が `config.toml` の `[explain] command` に置いた自分のコマンドで、タスクの説明 (自分で作ったページなど) を開く領域。 担うのは、設定の検査、gid だけを渡して端末と秘密なしで動かすこと、結果を 1 行で知らせること、TUI の `o p` と CLI の `asagao explain` の入り口。 説明の中身を作ること・コマンドを止めること・端末の中で読むコマンドに端末を渡すことは担わない。MCP と Chrome 拡張には入り口を置かず、エージェントからは動かさない。

- 設定のコマンドにタスクの gid だけを渡して動かす
- 説明のコマンドの設定を確かめてから使う
- 説明のコマンドに端末と秘密を渡さない
- 説明のコマンドの結果は 1 行だけ出す
- 説明のコマンドを同時に動かす数を限る
- TUI の `o p` で説明を開く
- CLI の `asagao explain` で説明を開く

詳細: [specs/explain-command/spec.md](specs/explain-command/spec.md)

## git-link — git-link Specification

コミットメッセージに書いたタスクの参照 (`#<gid>`、`asana#<gid か custom ID>`) を読み、そのタスクにコミットを記録するコメントを付け、閉じるキーワード付きの参照は完了にする振る舞いの基準 (Issue #8)。`git scan`、post-commit hook (`git install-hook` / `git uninstall-hook`)、同じコミットを二度処理しない印 (`asagao-git:`) を書く。書き込みは outbox を通す。今の実装は `internal/domain/commitref`、`internal/app/gitlink.go`、`internal/cli/git.go`。

- コミットメッセージのタスク参照
- 完了にするキーワード
- コミットの印
- 同じコミットを二重に処理しない
- git scan の dry-run
- post-commit hook の出し入れ
- hook で読むコミット
- hook はコミットを待たせない

詳細: [specs/git-link/spec.md](specs/git-link/spec.md)

## github-pr-review — github-pr-review (GitHub の PR のレビューの状態)

Asana のタスクとローカルのタスク (`desk:`、Issue #263) に結び付いた GitHub のプルリクエストを読み取りだけで取り、そのレビューの状態を TUI・CLI・MCP に出す振る舞いの基準 (Issue #104)。PR の本文・ブランチ名から読んだ参照と手で結んだもので PR とタスクを結び (その組はキャッシュからまとめても読める、Issue #266)、取る範囲と頻度を GitHub の上限の中に収め、GitHub から来た文字列を安全に出す。コンテキストは「GitHub 連携」と「GitHub の PR」(docs/design/context-map.md)、決めたことは ADR 0012。今の実装は `internal/github` (GraphQL のクライアント)、`internal/ghsync` (提供元)、`internal/domain/pullreq` (状態と印)、`internal/store/gh*.go`・`links*.go`、`internal/app/pull*.go`。利用者向けは docs/github.md。

- GitHub を使わないときは何も変わらない
- GitHub には読み取りだけ
- GitHub のトークンの取り方と送り先
- 提供元ごとのトークンの保存先
- PR の参照からタスクに結び付ける
- 手で結ぶ・外す
- MCP から結ぶ・外すときの決まり
- 自分が関わる PR の検索の量
- PR の取り方
- GitHub に問い合わせる頻度
- レート制限で休む
- GitHub の失敗は Asana に影響しない
- GitHub のキャッシュの消し方
- GitHub から来た文字列の扱い
- 一覧の行の印
- 詳細の画面とコマンドと MCP でレビューを見る
- レビューを読める範囲
- 結び付いた PR と PR 欄の食い違いを出す
- 片方にだけある PR の決まり
- 食い違いの行
- PR 欄の値の読み方
- ローカルのタスクに PR を結び付ける
- PR の本文・ブランチ名のローカルの id から結ぶ
- 結び付けをまとめて読む
- 結び付けの一覧をリポジトリで絞る
- MCP の結び付けの一覧の大きさ
- 結び付けの読み出しをそろえる

詳細: [specs/github-pr-review/spec.md](specs/github-pr-review/spec.md)

## github-projects — github-projects Specification

GitHub Projects (v2) を読んで見せる振る舞いの基準 (Issue #105)。設定 `[github] projects` に書いた Project の定義と Item をキャッシュに取り、TUI・CLI・MCP で Asana のタスクと並べて読むことと、GitHub のものを Asana やローカルの書き込みの道に混ぜないことを担う。 Item のフィールドを変える・ローカルのタスクを送る・Issue と PR にコメントを書くことは github-write、PR のレビューの状態は github-pr-review が扱う。 今の実装は `internal/github/projects.go`、`internal/ghsync/projects.go`、`internal/store/gh_projects*.go`、`internal/app/ghprojects_*.go`、`internal/tui/ghprojects.go`。

- Project を設定しないときは何も変わらない
- 同期する Project は設定に書いたものだけ
- Item の差分の取り方
- 取れない Project
- GitHub の Item は読み取りだけで Asana に混ざらない
- CLI と MCP で GitHub の Item を読む
- Item の詳細を読む
- TUI で GitHub の Project を見る
- GitHub の Project の文字列の扱い
- Asana の道で GitHub の Project を扱わない

詳細: [specs/github-projects/spec.md](specs/github-projects/spec.md)

## github-write — github-write (GitHub に書く)

asagao が GitHub に書くことの基準。Item のフィールドを変える、ローカルのタスク (`desk:`) を下書きか Issue として送る (Issue #106)、Issue と PR にコメントを書く (Issue #327) の 3 つについて、送る前の確かめ、速さの上限、送れたか分からないときの印での照合、agent (CLI・MCP) からの書き込みの守り、別のアカウントで黙って送らないことを担う。 Project と Item を読んで見せることは github-projects、承認待ちの見せ方と書き換えは write-approval が扱う。コメントを直す・消す、Issue の題や本文を変えることはしない。 今の実装は `internal/ghsync` (push・push_send・push_comment)、`internal/github` (write・send・comment)、`internal/app` (ghfields・desk_github・comments_github)、`internal/store` (gh_outbox・gh_push・gh_send・gh_comments)。利用者向けは docs/github.md。

- 書かない人には何も変わらない
- Item のフィールドを outbox を通して変える
- Asana と GitHub の outbox が混ざらない
- 送る前に GitHub の今の値で決める
- 送れたか分からないフィールドの変更を二重に扱わない
- secondary rate limit の中に収める
- 書く権限が足りないときは止めて案内する
- 別のアカウントでは黙って送らない
- 仮の Item と作ったばかりの Item をキャッシュから消さない
- agent からの書き込みの守り
- ローカルの送る記録を item_links に移す
- ローカルのタスクを GitHub に送る
- 送れたか分からない作成は印で照合する
- send_to_github は確認札が要る
- Issue と PR の Item にコメントを書く
- 送れたか分からないコメントは印で照合する
- 断られたコメントはほかの送信を止めない
- エージェントの GitHub のコメントの守り
- 止まった承認の返事の無い変更は承認待ちのまま残す
- 送る直前に変わった GitHub の行は送らない
- 確認で見せたものだけを GitHub に送る

詳細: [specs/github-write/spec.md](specs/github-write/spec.md)

## local-tasks — local-tasks (ローカルだけのプロジェクトとタスク)

この PC にだけ置き、Asana に送らない「ローカル」のプロジェクト・セクション・タスク・コメント (`desk:`) の基準 (Issue #99)。持てる項目、同期・初期化・アカウントの切り替えで消えないこと、Asana との行き来 (上げる・写す・参照で並べる) と失敗したときに戻すこと (Asana が断ったタスクの下に作ったものも。Issue #472)、確認で見せたものだけを上げて消すこと、担当と前提、返事待ち、だれが直せる・消せるかを担う。 ローカルへの変更の記録 (ローカルの動き) も担う。見せ方、外から読むこと (`local activity`・`watch`)、消したものと変えた項目を前の値に戻すこと (Issue #329) を含む。 GitHub に送ることは github-write、上げる確認で語を知らせることは write-flow、結んだ PR の見せ方は github-pr-review、キーの決め方は tui-keys が扱う。 今の実装は `internal/store` (desk*.go)・`internal/app` (desk*.go)・`internal/domain/desk`・各入り口。利用者向けは docs/local.md。

- ローカルのデータの置き場所と ID
- ローカルはオフラインでもログインなしでも使える
- ローカルのタスクで使える項目
- 作り先の決め方
- 書いた入り口と時刻を残す
- 同時の編集でローカルの変更を黙って失わない
- MCP のツールがローカルを扱う
- MCP と CLI の where
- ローカルの出力の形
- 上げた後の古い gid
- Asana に上げる
- 上げるのは 1 回だけ
- 上げるときのコメントと下見
- 上げたものの付け替え
- 上げられなかったらローカルに戻す
- Asana にあるかもしれないものは照合してから決める
- 上げている途中のものは消させない
- ローカルのプロジェクトを上げる
- 上げる前に作る先のチームを見せる
- もう作ってあるプロジェクトのチームを確かめる
- ローカルに写す・移す
- ローカルを消すときは書き残し、戻せる
- 書き出し
- TUI でローカルをひと目で分ける
- TUI はほかのプロセスのローカルの変更に気づく
- TUI の上げる・写すの操作
- ローカルの説明のページ
- Asana のタスクにローカルのサブタスクと会話を付ける
- Asana のプロジェクトにローカルのタスクを置く
- Asana の置き場所が消えてもローカルは残る
- カスタムフィールドのローカルの値
- フィールドの定義が変わってもローカルの値は消さない
- 書き手と直す権利
- Asana に置いたローカルのものの大きさの上限
- Asana のものとローカルのものを分けて見せる
- 会話の発言を Asana のコメントとして送る
- 送ったか分からない発言を照合する
- 確かめて送ると agent だけで送る
- agent だけで送るときの手すり
- Asana に置いたローカルのタスクを行き先なしで上げる
- Asana に置いたローカルのものを消す・戻す・書き出す
- agent だけで送るときの末尾の 1 行
- 上げたら PR の結び付きを引き継ぐ
- ローカルの動きを外から読む
- ローカルの動きの読み方の指定
- ローカルの動きの続きを取りこぼさない
- 読んでいない動きが消えたら知らせる
- TUI の a でローカルに切り替えられることを見せる
- TUI の a はローカルの置き先がある画面ならどこでも切り替えられる
- TUI の a は開いたときの置き先に作る
- 返事待ちの決まり
- 送った発言を数える書き手
- TUI で返事待ちを示す
- MCP の書き手は人を名乗れない
- ローカルの動きを流し続ける
- watch の始める位置と続きの保存
- watch で読んでいない動きが消えたら知らせる
- 承認の結果をローカルの動きに残す
- 消える承認と捨てる承認の行
- 送ったときの前と後の gid を載せる
- ローカルの動きの行にプロジェクトの gid を載せる
- ローカルの動きをプロジェクトで絞る
- ローカルのマイルストーン
- ローカルのマイルストーンは開始日を持てない
- 上げるときに種類を保つ
- TUI でローカルのマイルストーンを示す
- 承認の結果の行に人の書き換えを印で載せる
- ローカルのタスクの担当
- ローカルのタスクの前提
- 前提が終わったかの決め方
- エージェントは人のタスクを片付けられない
- 担当と前提を出す
- 上げるときの担当と前提
- 消したタスクの前提を書き残す
- TUI で担当と AI が待っている自分のタスクを示す
- Asana のタスクをローカルのプロジェクトに参照で並べる
- 参照の上限
- 参照を外す・セクションを移すのは手元だけ
- 参照の行での編集は元の Asana のタスクに効く
- ローカルのプロジェクトの一覧に参照を出す
- 元の Asana のタスクが見えなくなっても参照は残す
- 参照とほかのローカルの機能
- 参照も入れてプロジェクトを上げる
- 参照だけの update_task をフックで許す
- TUI で参照を示す
- ローカルの動きの行に書いた入り口の lane を載せる
- 承認の行と asagao 自身の行の lane
- ローカルの動きの行に並べた先のローカルのプロジェクトを載せる
- ローカルのタスクのコメントの書き手は変わらない
- TUI は直せないコメントに書き直しを出さない
- MCP の mine は自分のコメントだけ
- コメントの行にコメントの gid を載せる
- ローカルの動きは見たと決めたときに既読にする
- 返事は不要の印は人だけが付ける
- ⌂ 進み具合の開き方
- ローカルの項目の変更を前の値に戻す
- 前の値の大きさと見せる所
- 確認で見せたものだけを上げる
- 確認より多くのローカルのものを消さない
- 断られたタスクの下のものもローカルに戻す
- 送信を取り消したときも下のものを戻す
- 取り消す前に何が戻るかを見せる
- 戻すときローカルに置けないものは記録する
- 断られて戻したものの書き手と記録

詳細: [specs/local-tasks/spec.md](specs/local-tasks/spec.md)

## outbox-push — outbox-push (送信待ちの操作・送信・照合)

ローカルの変更を outbox (送信待ちの操作) に積み、Asana に送り (push)、送れたか分からないときに Asana を見て照合する振る舞いの基準。操作の種類、ローカル gid、畳み込みの規則、送る順番、結果ごとの扱い、再送してよいかの判断、照合、状態の移り変わり (Issue #387)、利用者による解決、選んだ変更と先に要るものだけを送ること (Issue #331)、捨てた・取りやめた・ローカルに戻した変更の知らせ分けを書く。ローカルに何を戻すかは local-tasks が扱う。GitHub に固有の送り方は github-write が扱う。コンテキストは「送信待ち」と「同期」(docs/design/context-map.md)。今の実装は `internal/domain/outbox` (state.go・moves.go: 状態と移り変わりの表)、`internal/store` (outbox.go、outbox_states.go、outbox_move.go、outbox_send.go、task_edit.go、tags.go、relations.go、customfields.go、dependencies.go、sections.go、projects.go、notifications.go、results.go、discard*.go) と `internal/sync` (push.go、push_entry.go、withdrawal.go、batch.go、reconcile.go)、`internal/app/outbox.go` (利用者による解決)、`internal/domain/outbox/needs.go`・`internal/app/sendonly.go` (選んだものだけ送る)。

- 操作の種類
- タスク以外への操作の種類
- 操作の状態
- ローカル gid
- 未送信の作成への畳み込み
- 更新の畳み込みと取り消し
- ほかの操作の畳み込みと打ち消し
- 更新の検証
- カスタムの種類の検証
- 送る順番と排他
- まとめて送る
- 1 回の push の上限
- 作成が成功したときの記録
- 作成以外が成功したときの記録
- 競合の判断
- 404 の扱い
- 404 以外の応答の扱い
- 接続のエラーの扱い
- 自分のコメントだけを変える
- 送る前のコメントと添付への変更
- 消した添付のファイルは残さない
- コメントと添付の変更の送り方
- 再送してよいかの判断
- 照合は Asana を見て自動で決める
- 照合で同じとみなす条件
- 利用者による解決
- 自動で捨てた変更を残す
- 取りやめた変更は削除と分けて理由付きで知らせる
- 捨てた理由と要約には表示の文言を保存しない
- 送った記録は使われている間残す
- 送り先の制限は変換のときにかける
- 古い形のコメントと status update は送る前に直す
- タスクの削除
- タスクの削除の送信
- 外へ移したサブタスクを待つ削除
- サブタスクが戻る削除の取りやめ
- 食い違う付け替えと削除の待ち
- 途中の親がキャッシュに無いときの確かめ
- 確かめられないときの削除
- 途中の親が分からない移動の取り消し
- 親タスクの付け替え
- オフラインで作った親への付け替え
- セクションの中の位置
- 削除予定のタスクとセクションの削除
- オフラインで作ったセクション
- 作ったセクションの取り消し
- セクションの作成の照合
- セクションとタグの変更の再適用
- 消えたものの削除
- プランにない機能
- マイタスクのセクションへの移動
- プロジェクトの編集は update_project に積む
- プロジェクトの編集の検査
- 取り込みで未送信のプロジェクトの編集を残す
- update_project の送り方
- 作業時間の記録の送信
- 作業時間の記録の作成の照合
- 作られていない記録の変更
- タイムトラッキングがプランにないとき
- オフラインで足した選択肢
- 足した選択肢の gid の置き換え
- 選択肢の照合
- 足した選択肢の取り消し
- フィールドの付け外し
- フィールドの付け外しの送信
- カスタムフィールドの変更をプランで断られたとき
- カスタムフィールドの変更を権限で断られたとき
- カスタムフィールドの値の書き込み形式
- カスタムタイプの変更
- ステータスと完了
- カスタムタイプをやめる
- オフラインで作ったタスクの種類
- カスタムタイプを送る
- Asana が受け付けないカスタムタイプ
- カスタムタイプの 402
- 並べ替えはキャッシュにもすぐ出す
- 並べ替えをやめたら元の場所に戻す
- ローカルのタスクが指すローカル gid の対応は残す
- ローカルのものは outbox に積まない
- 上げたものの付け替えでローカルも書き換える
- 上げる作成を捨てるときはローカルに戻す
- 確認札を付けた項目の変更は Asana の前が変わっていれば送らない
- 追記は送る直前の Asana の値に足す
- 項目の変更の畳み込み
- 追記の区切りを送るときも守る
- 作成のカスタムフィールドを断られたらフィールドだけを取りやめる
- 選んだ変更と前提だけを送る
- 1 件だけ送るときの前提
- 届いたかもしれない操作の記録を失わない
- 送る直前に変わった操作は確かめ直す
- 断られてローカルに戻したものの答え
- 付け直しの要るものを分けて知らせる
- 作れなかったタスクの移動は取りやめとして知らせる

詳細: [specs/outbox-push/spec.md](specs/outbox-push/spec.md)

## place-providers — place-providers Specification

TUI・CLI・MCP サーバーの 3 つの入り口が、置き場所のサービス (今は Asana) に `app.Remote` を通して届くときの基準。接続の持ち回り (つなぐ・持っておく・ログインの問題で捨てる・上限と後片付け)、エラーの置き場所、読み取りだけと dry-run の守りを書く。設計と、GitHub などの置き場所を足すときの方針は `openspec/changes/archive/2026-12-02-place-providers/design.md` と ADR 0011。

- 入り口は同期の部品を持たない
- つながらないときの口
- 接続は失敗を覚えず、ログインの問題で捨て直す
- 送らないモードでは接続しない
- 詳細の取り直しは id の置き場所で決める
- エラーは置き場所を持ち、文は変わらない
- 書き換えの前後で出力が同じ

詳細: [specs/place-providers/spec.md](specs/place-providers/spec.md)

## project-views — project-views Specification

プロジェクトごとに絞り込み・グループ分け・表示の組を名前付きのビューとして保存して切り替える決まり (Issue #242)。ビューの中身 (状態・タグ・項目・担当者・グループ分け・表示形式と、ローカルだけ / Asana だけの `where`、Issue #270、リストの列とカードに出す項目、Issue #271) と置き場所、TUI のタブと一覧、CLI と MCP のビューの操作 (一覧・保存・名前の変更・削除) を書く。ビューは Asana のプロジェクトとローカルのプロジェクト (`desk:`、Issue #284。使えるのは表示形式・状態・期日の列だけ。ローカルのプロジェクトの `where` は、並べた Asana の参照を出すか (local / asana)、Issue #313) のもので、GitHub の Project・保存した検索・マイタスクの表示は扱わない。今の実装は `internal/config/views.go`、`internal/app/views.go`、`internal/tui/views.go`、`internal/cli/views.go`、`internal/mcpserver/views.go`。

- ビューの中身と置き場所
- ビューの決まり
- TUI のタブの行と切り替え
- TUI のビューの一覧
- CLI と MCP のビュー
- ビューで一覧を取る
- ビューの表示するタスクの置き場所
- ビューの列
- ビューの列の検査
- ローカルのプロジェクトのビュー
- ローカルのプロジェクトのビューと消す・上げる
- ローカルのプロジェクトのビューを TUI と CLI・MCP で使う
- ローカルのプロジェクトのビューの置き場所
- CLI と MCP のビューの保存の検査

詳細: [specs/project-views/spec.md](specs/project-views/spec.md)

## remote-search — remote-search Specification

キャッシュにないタスク・ユーザー・タグを Asana で探す振る舞いの基準 (Issue #36)。検索 API と typeahead (プランで使えなければ覚えて切り替える)、custom ID でのタスクの取得、見つかったものをキャッシュに入れる規則、CLI・TUI・MCP の入り口を書く。今の実装は `internal/asana/search.go`、`internal/sync/search.go`、`internal/app/remotesearch.go`。

- Asana でも検索する
- Asana に届かないときの検索
- 検索 API がないプランでは typeahead を使う
- キャッシュにない名前は Asana に聞く
- 見つけた人とタグはキャッシュにないものだけ入れる
- タスクの ID (custom ID) の参照
- タスクの ID を gid に解決する
- custom ID の API が 500 を返したら検索 API に切り替える
- タスクの ID がないプラン

詳細: [specs/remote-search/spec.md](specs/remote-search/spec.md)

## rich-text — rich-text (説明文の変換)

Asana の rich text (`html_notes` / `html_text`) と、エディタで書く Markdown を相互に変換する振る舞いの基準。送り先 (タスクの説明・コメント・status update) ごとに、Asana が受け付けるタグだけを送る。コンテキストは「説明文」(docs/design/context-map.md)。今の実装は `internal/richtext` (richtext.go が html → Markdown、frommd.go が Markdown → html、target.go が送り先)。

- 送り先は 3 つ
- 見出し・区切り線・画像はタスクの説明にだけ送る
- 表のタグはどの送り先にも送らない
- タスクの説明の変換は固定の入力集の結果と同じ
- 入れ子の決まりを守る (#60)
- 文字にした入れ子は打ったとおりに残す
- 文字にした入れ子は、もう一度変換しない
- 生の HTML は文字として扱う
- コードのブロックは行をそのまま残す
- コードのブロックの言語名を送る
- 改行をまたぐインラインのコード
- 改行は LF にそろえる
- 書式なしの文字でブロックは行を分ける
- メンションと画像の書き方
- エディタの往復は 1 回で落ち着く
- 隣り合うリストは分けたまま
- リンクの文字の端の空白はリンクの外に出す
- 字下げした setext の見出しは、字下げを除いて送る
- 入れ子のリストのあとの文は、そのリストの最後の項目に入れる
- 空行のあとでも、項目の内容の桁まで字下げした行は項目の続き
- リスト項目の中のブロックは、読むときに文字にする
- 強調は隣の文字によらず残す (#58)
- 強調を Markdown で書ける形にする (#58)
- 空白のあとと同じ所で Linkify がリンクにする (#77)
- エスケープを含む URL は文字のまま残す (#77)
- 文の文字は往復で落とさない
- 見出しの中の装飾とメンションを残す
- 変換で落ちるもの
- 長い説明でも時間が線形

詳細: [specs/rich-text/spec.md](specs/rich-text/spec.md)

## store-lifecycle — store-lifecycle (キャッシュの開き方・ロック・移行・初期化)

キャッシュ (SQLite の `store.db`) を開く・移行する・排他する・初期化する振る舞いの基準。TUI・CLI・MCP サーバーの複数のプロセスが同じファイルを同時に使っても壊れないこと、未送信の変更を失わないこと (送り済みの行は未送信に数えない) を書く。Chrome の拡張の受け口のように、移行も片付けもせず、今のまま (読むだけ、または同じ版にだけ書く) で開く開き方も含む。何を読んで見せるかは、それぞれの領域が持つ。コンテキストは「キャッシュ」(docs/design/context-map.md)。今の実装は `internal/store` (store.go、schema.go、lock*.go、reset*.go、termsafe_driver.go)。

- 開き方
- 旧名 asana-tui のフォルダを移す
- 旧名のフォルダを移せなくても起動する
- 移行は末尾に足し、1 回だけ当てる
- 送信と初期化は 1 つのプロセスだけ
- 未送信の変更があれば初期化しない
- 読んだ文字は端末で安全にする
- 大きな取り込みでもほかの書き手を待たせない
- ゴールとポートフォリオのキャッシュの片付け
- ローカルの表に触ってよい場所
- ローカルの表の移行
- 読むだけで開く
- 今の版のまま書ける形で開く
- 初期化は送り済みの行を未送信に数えない

詳細: [specs/store-lifecycle/spec.md](specs/store-lifecycle/spec.md)

## sync-pull — sync-pull (同期: 取り込み)

Asana の変更をキャッシュに取り込む振る舞い (pull) の基準。全件・poll (modified_since)・Events API の差分の 3 つの取り方の選び方、記録 (sync_state) を進める時機、失敗したときにキャッシュを壊さないこと、未送信のローカルの変更を上書きしないこと、消えたタスクの片付け (prune。まだ届いていない変更のあるタスクは残し、送り済みの行だけなら消す、Issue #393)、未送信の変更を送らずに取り込むだけの同期 (`pull_only`・`--pull-only`、Issue #272)、キャッシュを変えたことをほかのプロセスの TUI に知らせる Asana の版数 (`desk_meta.asana_rev`、Issue #283)、取り込みで分かった自分のタスクの変更と取りやめた書き込みの記録 (`asana_changes`、Issue #279。ローカルのプロジェクトに参照で並べたタスクとその子孫は担当がほかの人でも記録し、並べた先の gid を載せる、Issue #319。所属の無いサブタスクは祖先の所属を載せる、Issue #292。読む入り口は agent-support) と、ローカルのプロジェクトに並べた Asana のタスクのプロジェクトも取り込む先に足すこと (50 件まで、Issue #313) を書く。プロジェクトごとにタスクを合わせ終えた時刻 (`tasks_synced_at`) と、最後の同期で飛ばしたプロジェクト (`skipped`) を残すこと、差分に出た変更を取れなかったときに取りこぼさず、同じ取り直しを続けないこともここで決める (Issue #339)。応答の来ない Asana との通信を打ち切ることは、送信の分もここで決める。GitHub の取り込みは扱わない。コンテキストは「同期」(docs/design/context-map.md)。今の実装は `internal/sync` (sync.go の `Syncer.Run`、events.go、inbox.go) と、`internal/store` の upsert と prune。

- 同期は送ってから取り込む
- アカウントが変わったら何もしない
- 取り方の選び方
- 時刻は Asana の時計で記録する
- Events の token は全部しまってから進める
- Events が使えないときはそのプロジェクトを取り直す
- batch で取れないときも modified_since で取る
- 1 つのプロジェクトだけの失敗では止めない
- Asana 全体が答えないときは止める
- 飛ばしたプロジェクトを知らせる
- 途中で失敗してもキャッシュを壊さない
- 未送信の変更は取り込みで上書きしない
- 未送信のコメントの編集と削除は取り直しで戻さない
- 消えたタスクの片付け
- Asana が見せないタスクは消す
- 受信箱の取り込み
- 再試行
- マイタスクのセクションの取得
- マイタスクのセクションが取れないとき
- チームとお気に入りの取り込み
- プロジェクトの概要は開いたときに取る
- 作業時間の記録は開いたときに取る
- ワークスペースのカスタムフィールドの取得
- ゴールとポートフォリオは表示するときに取る
- プランにない機能は 1 日隠して、また試す
- カスタムタイプの取得
- カスタムタイプの取得の 402
- タスクの種類を読む
- 種類の gid を名指しして読む
- 種類を読めていなかったキャッシュ
- タスクを取るのは同期するプロジェクトだけ
- 初めて取るものは未完了を先に取る
- どこまで取れたかを覚える
- 開いたときに取る
- 開いても取れないとき
- 未取得のプロジェクトを見せる
- タスクの並びを取り込む
- 並びを取れないとき
- 並びの分からないタスク
- 取り込みはローカルのデータに触らない
- ローカルの gid で Asana に問い合わせない
- 取り込むだけの同期は GitHub にも送らない
- CLI の取り込むだけの同期
- TUI はほかのプロセスの Asana の変更に気づく
- 取り込みで変わった自分のタスクを記録する
- 取りやめになった書き込みを記録する
- 自分の送信を Asana の変更として記録しない
- アカウントが変わったら変更の記録を消す
- Asana の変更の記録のサブタスクにプロジェクトを載せる
- 参照したタスクのプロジェクトも同期する
- 参照で並べたタスクの変更も記録する
- Asana の変更の記録に並べた先のローカルのプロジェクトを載せる
- プロジェクトのタスクを合わせた時刻を出す
- 進みの止まった通信は打ち切る
- 消すタスクの名前は、まだ指すものがあれば残す

詳細: [specs/sync-pull/spec.md](specs/sync-pull/spec.md)

## task-export — task-export Specification

タスクの一覧の行の形 (親をたどった `ancestors`、種類の絞り込み、サブタスクを平らに並べること) と、一覧をホストのファイルに書き出す振る舞いの基準。CLI の `task list --output` と、MCP の `list_tasks`・`get_task` の `out` (`asagao mcp --out-dir` で決めたフォルダの中だけ) が、自分だけが読めるファイルに入れ替えで書く。サンドボックスのエージェントが、会話を通さずにホストの書き出したファイルを読めるようにするため。Issue #163・#164・#166・#168 の変更 `export-to-file` (archive) で作った。共有の場に置くために人の名前を役割の言葉に置き換える `--redact`・`redact` は、Issue #169 の変更 `redact-names` (archive) で足した。

- 行に親をたどった列を付ける
- 種類で絞る
- サブタスクを平らな行で足す
- サブタスクの木の切り方と重なり
- 自分だけが読めるファイルに入れ替えで書き出す
- task list の書き出し
- 定期実行の例を文書に書く
- MCP の書き出しは決めたフォルダの中だけ
- 書き出しのフォルダの検査
- out の名前と上書き
- MCP の書き出しの返事と上限
- 人の名前を伏せた出力
- 名前の入りやすいほかの欄も伏せる
- 伏せる出力の組み合わせ

詳細: [specs/task-export/spec.md](specs/task-export/spec.md)

## task-filter — task-filter Specification

タスクの絞り込みの決まり。同じ軸に複数の値を指定するとき (Issue #240) は、同じ軸の値は OR、違う軸は AND、タグは「すべて付いている」も選べ、CLI・MCP・保存した検索・TUI で同じに扱い、値の 1 つずつを検査する。TUI で Asana とローカルが混ざる画面 (Asana のプロジェクトと検索) を、ローカルだけ / Asana だけに切り替えること (Issue #270) と、CLI・MCP で返事待ちのタスクだけに絞ること (`--awaiting-reply`・`awaiting_reply`、Issue #282) もここで決める。種類での絞り込みにローカルのマイルストーンを入れること (Issue #293)、ローカルのタスクを担当と前提 (待っている・止めている) で絞ること (CLI・MCP の `--where` の項目と TUI の `f`、Issue #296) もここ。CLI・MCP の `--where` の読み方そのものは local-tasks が受け持つ。今の実装は `internal/readmodel/filter.go`、`internal/store/filter.go`、`internal/app/searches.go`。

- 同じ軸の複数の値は OR、違う軸は AND
- タグは「すべて付いている」も選べる
- 複数の値の 1 つずつを検査する
- 単数の指定はそのまま使える
- 保存した検索の複数の鍵
- TUI で条件を付け外しして見せる
- ローカルだけのタスクと GitHub の Item
- TUI で表示するタスクの置き場所を切り替える
- 返事待ちで絞る
- 行に返事待ちを付ける
- 種類で絞るとローカルのマイルストーンも入る
- ローカルだけの担当の値
- 前提で絞る

詳細: [specs/task-filter/spec.md](specs/task-filter/spec.md)

## task-grouping — task-grouping Specification

タスクの一覧を 2 段までの基準でグループ分けする決まり (Issue #241)。TUI での選び方、入れ子の見出しとたたみ方、ボード・カレンダーでの扱い、記憶した分け方の互換を書く。今の実装は `internal/app/grouping.go`、`internal/tui/grouping.go`、`internal/tui/collapse.go`。

- グループ分けは 2 段まで、同じ基準は 1 回
- TUI で 2 段を選ぶ
- 入れ子の見出しと、たたみ方
- ボードとカレンダーは 2 段目を使わない
- 記憶した分け方の互換

詳細: [specs/task-grouping/spec.md](specs/task-grouping/spec.md)

## tui-bulk-edit — tui-bulk-edit (TUI のまとめて操作)

TUI のタスク一覧 (とタイムライン) で、印を付けた複数のタスクに同じ変更をまとめてかける操作の基準。Asana の Web の複数選択の「フィールドを編集」にあたる。印の付け方 (`V`・`*`・`shift+↓`)、「項目を変える」窓 (`s`)、グループ分け中の `m`、今の値とこれからの値を並べる確かめ、まとめて消すこと、 1 件ずつ outbox に積む流れを書く。今の実装は `internal/tui` (bulk.go、bulkedit.go、grouping.go) と、書き込みの守り (`internal/store` の customfields.go、tags.go)。Issue #100 の変更 (openspec/changes/archive/2026-12-01-bulk-edit-fields) で足した。

- まとめて「フィールドを編集」する
- 印がないときの「フィールドを編集」
- まとめての書き込みは 1 件ずつ、1 件のときと同じ操作で積む
- 持てないカスタムフィールドは書かない
- 複数選択のフィールドは選んだ値に置き換える
- グループ分け中の m は基準の値を変える
- 範囲とグループで印を付ける
- まとめての確かめは今の値とこれからの値を並べる
- 印の付いたものをまとめて消す
- 実行のあとは、できなかった件の印だけを残す

詳細: [specs/tui-bulk-edit/spec.md](specs/tui-bulk-edit/spec.md)

## tui-keys — tui-keys Specification

TUI のキーの決め方の基準 (Issue #326)。同じ動詞はどの画面でも同じキーで動き、値や行き先は重ねた窓で選ぶこと、消す・上書きするキーは確かめてから動くこと、下の案内の数、詳細のタブ、タスクをセクションの中で上下に動かすキー (Issue #330)、利用者の `[keys]` が既定に勝つこと、外に送るのは `y`・捨てるのは `x`・返事は `r`・会話の一覧は `A` とし、送る・捨てるキーを `[keys]` で前の字に戻せること、送るキーを押したままでも 1 件しか決めないこと (Issue #455)、前のキーを押した人への案内と、前のキーの設定 (`[ui] keymap`) が残っていても起動できることを担う。 それぞれの操作が何を書き込むか (write-flow・tui-bulk-edit・local-tasks)、一覧やカードの見た目 (tui-layout)、待っているものの中身 (write-approval)、頼む窓が渡す材料 (ask-agent) は扱わない。 今の実装は `internal/tui` の `verbkeys.go`・`keymap.go`・`spacewindow.go`・`verbhints.go`・`keysnotice.go`・`screenkeys.go`。

- 同じ動詞は同じキーで動く
- 今までの操作を 1 つも失わない
- 窓を重ねて選ぶ
- 消す・上書きするキーは確かめてから動く
- keys の上書きは既定のキーに勝つ
- キーが変わったことを知らせる
- 下の案内は 6 個まで
- 詳細をタブに分ける
- サイドバーで選んだプロジェクトの概要を右に出す
- タスクをセクションの中で上下に動かす
- キーの決め方は 1 組だけにする
- 外に送るのは y、捨てるのは x
- 送るキーを続けて押しても次に進まない
- 送る・捨てるキーを前のキーに戻せる
- 返事の r と会話の一覧の A

詳細: [specs/tui-keys/spec.md](specs/tui-keys/spec.md)

## tui-layout — tui-layout Specification

TUI の画面の配置と、ボードとリストの見せ方の決まり (Issue #243・#259・#268・#271・#290・#306)。ボードの列幅 (段階と自動)、枠付きのカードと 1 行の表示、カードとプロジェクトのリストの行に出す項目の選択と並べ替え (`v p` の窓。キーとマウスのドラッグ、プロジェクトごと)、リストの行の列、リストの詳細ペインを隠すことと、それらを覚えること、一覧だけを一時的に全画面にすること (`v z`。覚えない) を担う。一覧の行を左の帯と札の付いた 2 行の項目で描くこと (`v l` で 1 行に戻す)、送信待ち・受信箱・活動などの一覧の見せ方、カードとリストの行の色分け (担当者・期日の色、タグの札、種類の枠、`◆`・承認の印の色、色の無い端末での出し方) もここで決める。配色・窓の形・行の札 (Issue #326) も含み、キーの決め方は tui-keys が受け持つ。タスクのデータそのものや、ビューに列を保存すること (project-views)、承認待ちの中身の見せ方 (write-approval) は扱わない。今の実装は `internal/tui/board.go`・`boardcard.go`・`cardfields.go`・`layout.go`・`view.go`・`write.go` (送信待ち)。

- ボードの列幅を段階で変える
- リストの詳細ペインを隠す
- 列幅と詳細ペインの表示を覚える
- ボードのカードを枠付きの複数行で出す
- ボードのカードの送りと狭い画面
- ボードのカードと 1 行の表示を切り替える
- カードに出すフィールドをプロジェクトごとに選ぶ
- カードに出すフィールドを覚える
- カードと一覧の文字を要素ごとの色で出す
- タグを色の札で出す
- カードの枠の色で種類を示す
- 一覧の行でマイルストーンと承認を色で示す
- 表示する項目をカードと一覧で共通に使う
- 表示する項目を並べ替える
- プロジェクトのリストの行に表示する項目を列で出す
- リストの列の色
- 一覧の件を 2 行と縦棒と背景で出す
- 自分が何かするべきものを札で出す
- 一覧を 1 行の表示に切り替える
- キーの案内を点で区切る
- 色の無い端末で件と札を見分ける
- ほかの一覧の画面を同じ見た目にする
- 一覧だけを一時的に全画面にする
- 色と窓
- 行の札

詳細: [specs/tui-layout/spec.md](specs/tui-layout/spec.md)

## tui-navigation — tui-navigation Specification

TUI の中をどう動くかの決まり。ページ移動のキーをどの画面でもそろえ、ボードの最初と最後の列、リストの次と前のグループへ跳ぶキーを持つ (Issue #244)。起動の引数 `--project`・`--view`・`--task` で、始める場所 (プロジェクト・名前付きビュー・タスク) を決める (Issue #281)。選んでいるタスクやプロジェクトの URL・Markdown のリンク・gid を `y` でクリップボードに写す (Issue #287)。動いている TUI が、別のプロセス (`asagao open`・MCP の `open_in_tui`) から開く先を受け、移るか届けるだけにして `ctrl+o` で移ることと、`asagao --lane` でレーンを付けた TUI だけに渡すこと (Issue #297)、レーンを付けた TUI の承認待ちをそのレーンで絞って始めること (Issue #303)、動いている TUI の版と手の状態を外から読み、失うものが無いときだけ `asagao quit` で終わらせること (Issue #368・#369) を決める。キーの割り当ての変更 (`[keys]`)・ビューの中身そのもの・ソケットの作りは担わない。今の実装は `internal/tui/pagekeys.go`・`keymap.go`・`start.go`・`arrive.go`・`copy.go`・`holds.go`・`closing.go`、`internal/clipboard`、`internal/tuictl`、`internal/cli/tui.go`・`open.go`・`quit.go`。

- ページ移動のキーはどの画面でも同じ
- ボードで最初と最後の列へ移る
- リストで次と前のグループへ跳ぶ
- 移動のキーをヘルプと文書に載せる
- 起動の引数で始める場所を決める
- 始める場所が見つからないときは開いて知らせる
- 始める場所の引数の形を確かめる
- 選んでいるタスクの URL・リンク・gid をコピーする
- コピーする名前と URL の形を確かめる
- 動いている TUI に開く先を渡す
- TUI の受ける口は本人だけが使える
- 受ける口の回数と相手のデータ
- 名前で TUI を名指しする
- 複数の TUI から渡す先を選ぶ
- 書きかけがある TUI は移らずに知らせる
- 外から開いた承認待ちは選んだことにしない
- 外から承認待ちをレーンで絞って開く
- 外から開いた承認を絞りで隠さない
- 動いている TUI の版と手の状態を外から読む
- 失うものが無いときだけ外から TUI を終わらせる
- 終わると決めたあとは何も始めない
- 終わらないときは何もしない
- 終わったことを確かめてから返る
- 終わらせる TUI を推し量らない

詳細: [specs/tui-navigation/spec.md](specs/tui-navigation/spec.md)

## ui-language — ui-language Specification

TUI・CLI・MCP の表示を日本語と英語で出す。言語は `ASAGAO_LANG`、設定の `[ui] language`、ロケールの順に決め、3 つの入り口で同じ言語を使う。

- 表示の言語を環境と設定で決める
- 人に見せる文を選んだ言語で出す
- 文言は両方の言語を持つ
- 英語でも画面の幅に収まる

詳細: [specs/ui-language/spec.md](specs/ui-language/spec.md)

## web-approval — web-approval Specification

承認待ちの書き込みを、TUI の外からブラウザで passkey (WebAuthn) を使って承認するための基準。`asagao web` は localhost だけで待ち受け、TUI で登録した鍵での確かめを通った承認だけを `user:web` として記録する。web の入り口からは、承認と、passkey で確かめた承認の書き換え (欄を変える・外す・足す。保存のあとは承認し直す、Issue #294) のほかは書かせない (Issue #247)。ローカルのタスクを上げる承認では、Asana に送らない担当と前提も見せる (Issue #296)。一覧は `/l/<レーン>` で承認のレーンに絞って開けるが、絞りは見せ方だけで、承認の確かめには効かない (Issue #303)。

- asagao web を起動する条件
- localhost の Web サーバーの守り
- passkey の本人確認つきで承認する
- web の入口は承認だけを書く
- passkey の登録は TUI だけ
- 直リンクを開く
- web の承認の画面に理由と書き換えを見せる
- web で書き換え・外す
- ローカルのタスクを上げる承認に担当と前提を見せる
- web の一覧をレーンで絞る

詳細: [specs/web-approval/spec.md](specs/web-approval/spec.md)

## write-approval — write-approval Specification

エージェント (CLI と MCP) の書き込みを outbox に承認待ちとして積み、人が TUI (と web の passkey) で中身を見て承認したものだけを Asana と GitHub に送るための基準。承認の内容は指紋とホストだけが持つ鍵 (`approval.key`) の HMAC 署名で守り、送る直前に確かめ直す。読む道 (`approval list`・`list_approvals`) は承認も却下もできない (Issue #246)。エージェントがいくつかの書き込みを理由とともに 1 つの承認待ちにまとめること (`write_batch`・`batch run`) と、人が承認する前に TUI と web で中身を書き換える・外す・足すこと (書き手と AI の値を残し、指紋が変わって承認し直す) もここで決める (Issue #294)。外す・捨てるときは、その行だけが作るもの (タスク・セクション・選択肢など) を指す行も数えて、確かめに出す (Issue #422)。承認待ちの一括への書き込みの追記 (Issue #337) と、`list_approvals` で各承認待ちが何を変えるかを返すこと・要約で項目を先に並べること (Issue #338) も含む。TUI の承認待ちの画面 (上の一覧と下の中身、違う所の色と色の無い端末での印、差分を計算する手間の上限) もここで決める (Issue #290)。承認待ち・返事待ち・AI が待っているもの・未送信を 4 つのタブの 1 つの画面にまとめて同じキーで決めること、未送信を捨てる・上書きする前に確かめること、値を直して送ること (Issue #326) も含む。送る・捨てるキーの字と、押したままの守りは tui-keys が扱う。承認待ちに付けるレーン (エージェントが名乗る、確かめていない絞りの目印。指紋・署名・承認の可否には入れない) もここで決める (Issue #303)。レーンは承認が要るかどうかによらずローカルの動きの行にも残り、承認の結果の行は承認待ちのレーンを持つ (Issue #315、行の決まりは local-tasks)。

- 承認の方針を決める
- エージェントと CLI の書き込みを承認待ちに積む
- TUI で承認し、署名して送る
- 送る直前に確かめ、送った後に読み直す
- 承認の記録を読む
- CLI の呼び出しを必ず承認待ちにする
- フラグと環境変数が効く入口
- TUI の承認待ちを一覧と変更の中身に分ける
- 下に出した中身のまま承認する
- 変更の中身で変わった文字を色分けする
- 承認の中身を人が読める形で、送るものを省かずに出す
- 複数の書き込みを 1 つの承認依頼にまとめる
- まとめの件に外せない組を付ける
- まとめの件と承認の行を結ぶ
- write_batch は書き込みの許可に従う
- まとめは書く前に確かめ、全部か無しかで積む
- 組み立て中のまとめは承認できない
- まとめの取り下げは承認の外のものを消さない
- まとめが受けない引数と、承認が要らないとき
- 承認依頼に理由のコメントを付ける
- 理由のコメントを書き手の枠に出す
- 承認の前に人が書き換える
- 書き換えと外すを通す条件
- 承認の中の変更を外す
- 人が手を入れたことを記録する
- まとめの送信の途中で断られたときを見せる
- 全部の欄を書き換えられる
- 人が欄と行を足す
- 書き換えたあとの行の全部の欄をもう一度確かめる
- 欄を消す・AI の値に戻す
- GitHub の作成の行を書き換える
- 承認依頼にレーンを付ける
- 承認のレーンの形と決まる時
- 承認のレーンは絞り込みの目印だけ
- 承認のレーンを読み、レーンで絞る
- TUI の承認待ちをレーンで絞る
- まとめの中でテキストの欄に追記する
- 承認にはフィールドの送る値を出す
- 承認の一覧に対象と変更の短い一覧を出す
- 承認の要約は欄の名前を先に書く
- 待っているものを 4 つのタブで見て同じキーで決める
- 未送信を捨てる・上書きする前に確かめる
- 未送信の変更の値を直して送る
- 人が足す行の知らない欄とタスクでない対象を断る

詳細: [specs/write-approval/spec.md](specs/write-approval/spec.md)

## write-flow — write-flow (入り口ごとの書き込みの流れ)

TUI・CLI・MCP サーバーの 3 つの入り口が、書き込みを受けてからローカルに反映し、outbox に積み、送り、結果を知らせるまでの流れの基準。入り口ごとの違い (タスク作成の欄と、作るときに決める種類・カスタムフィールド、クイック追加の文法、名前の解決、期日と開始日の変え方、知らせ方、足す窓とコメントの窓が打った文の読み方と送り先を見せること、ローカルのものを上げる確認で設定した語を知らせること (Issue #328)) も、今の振る舞いとして書く。outbox に積んだあとの送り方と照合は outbox-push、承認は write-approval が扱う。今の実装は `internal/app` (tasks.go、task_edit.go、create_fields.go、quickadd.go ほか)、`internal/tui` (write.go、quickadd.go ほか)、`internal/cli` (write.go、quickadd.go、project.go)、`internal/mcpserver` (server.go、upload.go)。

- 書き込みはローカルが先
- 入り口ごとの送り方
- 即時送信の判定
- CLI の送れたかの知らせ方
- MCP と TUI の送れたかの知らせ方
- タスク作成の入力
- TUI のタスク作成の入力
- クイック追加の文法
- 作成先と担当の決め方
- 説明とコメントは送り先を決めて変換する
- 期日の解釈
- 添付のアップロードの制限
- 削除は確かめてから行う
- プロジェクトの作成とアーカイブはオンラインだけ
- クイック追加で読めないトークン
- CLI のクイック追加
- CLI の --dry-run は写しの上で実行する
- --dry-run の検査と出力
- セクションとタグの削除の確認
- タグの色
- テンプレートからの作成と複製はオンラインだけ
- 送ったか分からない作成は照合し、作り直さない
- テンプレートが無いときは出さない
- 作業時間の書き方
- 作業時間の記録の削除の確認
- 無い選択肢を足して設定する
- 書き込みは gid でローカルと Asana に分ける
- ローカルの書き込みの知らせ方
- テキストのカスタムフィールドへの追記
- カスタムフィールドの変更の前後を確かめる
- CLI の項目の変更の前後と確認札
- 確認札を付けた変更は前が変わっていれば書かない
- TUI の追記と前後の知らせ
- コメントを書く前に送る中身を確かめる
- コメントは確かめた中身のときだけ札で書く
- CLI のコメントの確認札
- 確認札を必須にする
- 必須の札の対象と限り
- 削除のコマンドは rm と delete の両方で動く
- 確認のフラグは --yes と -y
- MCP の削除の道具の dry_run
- エージェントのコメントの末尾に設定の 1 行を付ける
- 一緒に上げるコメントの末尾の 1 行
- 送り手の名前の差し込み
- 末尾の 1 行の見せ方と札
- 末尾の 1 行の設定の検査
- 作成の種類とフィールドは書く前に確かめる
- 作成のカスタムタイプは作成のあとに付ける
- ローカルだけのタスクの作成の種類とフィールド
- 承認の画面に作成の種類とフィールドを出す
- クイック追加の種類の読み方
- クイック追加の種類を読まないとき
- CLI で期日だけを変える
- CLI で種類と開始日を一緒に変える
- 足す窓は打った文の読み方を見せ、続けて足せる
- コメントの送り先を書く窓で見せる
- 上げる確認で設定した語を知らせる
- Asana のタスクの編集は全部か無しか
- 確認より多くのサブタスクを消さない

詳細: [specs/write-flow/spec.md](specs/write-flow/spec.md)

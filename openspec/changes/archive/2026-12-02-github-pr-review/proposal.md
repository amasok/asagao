# Asana のタスクに結び付いた GitHub の PR のレビューを見る (Issue #104)

振る舞いを足す変更。スキーマの移行を 1 つ足す (今の末尾 27 番の次の 28 番。取り込む順番はリーダーが決める)。GitHub には読み取りだけで、書き込まない。

## なぜ

コードは GitHub、ほかの人に見せる進み具合は Asana で扱っている。Asana のタスクを見ながら、結び付いた PR のレビューがどこまで進んだか (誰が承認したか、何を直すよう言われたか、CI が通ったか) を確かめるには、今はブラウザで GitHub を開くしかない。エージェントも「このタスクの PR で何を言われたか」を読めないので、直す作業を頼むたびに人が写して渡している。

## 何を変えるか

- **GitHub にログインする**: `asagao auth login --provider github` で、読み取りだけの PAT を今の保存先 (keychain・1Password・ファイル) に置く。設定 `github.token = "gh"` のときだけ、保存せずに `gh auth token` を借りる (#110 でユーザーが決めた)。ログインしていない人の画面と出力は今と同じ。
- **PR とタスクを結び付ける**: 設定 `github.repos` に書いたリポジトリの PR と、自分が関わる PR (GitHub の検索 `is:pr involves:@me`) を取り、タイトル・本文・ブランチ名に書かれたタスクの参照 (コミットと同じ `#<gid>`・`asana#<gid か カスタム ID>` と、Asana のタスクの URL。ブランチ名は gid とカスタム ID) から結び付ける。誰の PR でも結ぶが、外の人の PR はそうと分かるように出す。手でも結び付け・外せる (TUI・CLI・MCP。書き手を記録し、MCP が結べる PR を絞り、TUI で決めたことを CLI・MCP がやり直さない)。結び付けは新しい表 `item_links` (種類 `ref`) に置く。
- **PR の状態を取ってキャッシュする**: 下書き・オープン・マージ済み・クローズ、レビューの依頼先とそれぞれの結果、未解決のレビューのスレッドの数、CI の結果。同期のたびに `updatedAt` の新しい順に差分だけを取り (GraphQL)、結び付いたオープンの PR は毎回取り直す (CI は `updatedAt` を変えないため)。レビューのコメントの本文は、詳細を開いたときに取る。
- **見せる**:
  - TUI: 一覧の行の名前のあとに `[PR 要修正 2 CI失敗]` のような印。詳細の画面に「プルリクエスト」の節 (レビューの一覧・CI・未解決のコメント・レビューを読む・結び付ける / 外す・ブラウザで開く)。
  - CLI: `task show` (と `--json` の `pull_requests`)、`pr show`・`pr link`・`pr unlink`。`sync --json` に `providers`。
  - MCP: `get_task` に `pull_requests`、新しいツール `get_pull_request_reviews` (レビューとコメントの本文)・`link_pull_request`・`unlink_pull_request`。`sync_status` に `providers`。
- **土台** (#110 の設計 place-providers の 7 章・4 章・3 章・2 章・1 章から、いま要るものだけ): 置き場所 `github` (`gh:` の id)、置き場所の二択の前提を外す、`app.Provider` と提供元を順に回す `app.Remote`、トークンを提供元ごとに保存、GitHub の GraphQL のアダプター `internal/github` と提供元 `internal/ghsync`、`gh_*` と `item_links` の表、archtest の前置きの表。
- **文書**: docs/github.md (新しいページ: ログイン・設定・印の意味・取る頻度・データの安全)、docs/tui.md の印と色の一覧、docs/cli.md・docs/mcp.md・docs/agents.md・docs/setup.md、ADR 0012 (GitHub の提供元の形)。

詳しくは design.md。11 章に、ユーザーが決めたことがある。

## やらないこと

- GitHub への書き込み (レビューを書く・マージする・コメントに返事をする)。#106 で扱う。
- GitHub Projects (v2) の読み書き、Issue を取ること。#105・#106。
- outbox の置き場所の列、置き場所ごとの送信のロック、手元の送る記録を `item_links` に移すこと、`item_links` の `sent`・`mirror` の種類とその列 (#106 で列を足す)。
- 置き場所ごとの初期化のコマンド (`asagao reset --provider` など。#105)。GitHub のキャッシュは、アカウントが変わったときとログアウトのときに自動で消す。
- GitHub Enterprise Server (api.github.com だけ)、GitHub App・Webhook、OAuth のログイン (PAT と `gh` だけ)。
- 環境変数でトークンを渡すこと (place-providers の案 C)。要るときに足す。
- 手元のタスク (`desk:`) や送る前のタスク (`local:`) に PR を結び付けること。Asana のタスクだけ。
- PR のコミットのメッセージから結び付けること (コミットは今の `git scan` がタスクにコメントする)。
- PR が閉じた・マージされたときに、Asana のタスクを完了にすること。
- 一覧を PR の状態で絞り込む・並べ替えること。

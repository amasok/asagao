# GitHub Projects (v2) を TUI・CLI・MCP で読む (Issue #105)

振る舞いを足す変更。スキーマの移行を 1 つ足す (今の末尾 28 番の次の 29 番。取り込む順番はリーダーが決める)。GitHub には読み取りだけで、書き込まない。下敷きは #104 (github-pr-review) の土台 (トークン・`gh:` の id・`gh_state`・`app.Remote` の GitHub の提供元)。

## なぜ

GitHub との連携の第 2 段階。Asana のプロジェクトは asagao の中で見られるが、GitHub Projects (v2) で進めている作業 (Issue・PR・下書き) を見るには、ブラウザで GitHub を開くしかない。エージェントも Asana のタスクと GitHub の Issue をまとめて見渡せないので、人が写して渡している。

## 何を変えるか

- **同期する Project を設定で選ぶ**: 設定 `[github] projects = ["amasok/1", "my-org/5"]` (owner/番号、10 個まで)。書いていなければ、今と何も変わらない (問い合わせもしない)。
- **Project と Item を取ってキャッシュする**: Project の名前・フィールドの定義 (単一選択・Iteration・日付・数値・テキスト)、Item (Issue・PR・下書き) のタイトル・状態・担当・ラベル・フィールドの値。同期のたびに Project の `updatedAt` を見て、変わっていれば (または前に全部を取ってから 15 分たっていれば) Item を取り直す。PR の同期のあとに回し、Projects が失敗しても PR の同期は止めない。本文・コメント・つながっている PR は、詳細を開いたときに取る。新しい表 `gh_projects`・`gh_project_items`。名前が `期日`・`Due` などの日付のフィールドを期日として扱う (12 章の 6)。
- **見せる**:
  - TUI: 左の一覧の最後に「◇ GitHub」の欄を足し、Project を並べる (印 `◇` と紫の色)。リストとボードで見る。既定は Status で分け、#94 のグループ分けでほかの単一選択のフィールドや Iteration でも分けられる。Item の詳細 (フィールド・本文・コメント・つながっている PR)。書き換えのキーは「GitHub のものは読み取りだけです」で断る。
  - CLI: `task list|search --where github`、`task show gh:PVTI_…`、`project list` に GitHub の Project。`sync --json` の `providers` に Project と Item の数。
  - MCP: `list_tasks`・`search_tasks` の `where` に `github` を足し、`all` に GitHub も含める。`get_task` が Item の id を受け付ける。`list_projects` に GitHub の Project。出力の行に `github` のキー (種類・リポジトリ・番号・URL・状態・担当・ラベル・フィールド)。
- **Asana への書き込みに混ざらない**: id は `gh:` (#104 のとおり読み取りだけの置き場所)、表は `gh_*` (archtest)、書き換えの操作は `capability` で断る、書き込みの道のプロジェクトの解決は GitHub を探さない、Asana の初期化は GitHub の表に触らない。
- **文書**: docs/github.md (Projects の節)・docs/tui.md・docs/cli.md・docs/mcp.md・docs/agents.md。

詳しくは design.md。12 章に、ユーザーに決めてもらう点がある。

## やらないこと

- GitHub への書き込み (Item を動かす・フィールドを変える・Issue を作る・コメントする)。#106 で扱う。#106 のための列や仕組みも先回りして入れない。
- Projects (classic)、Project のビュー (保存されたフィルター・並び・レイアウト) を写すこと。asagao の並びとグループ分けで見る。
- 見られる Project を全部同期すること、TUI から同期する Project を選ぶこと (設定に書く。12 章の 1)。
- GitHub の Issue と Asana のタスクを結び付けること (#104 の `item_links` は PR だけのまま)。
- Project に入っていない Issue を取ること、リポジトリの Issue の一覧。
- アーカイブした Item、見る権利のない Item (`REDACTED`) の中身。数だけを出す。
- タイムラインとカレンダーで GitHub の Project を見ること (開始日に当たるものが決まらないため)。担当で分けること (担当が何人もいるため)。
- PR の Item の、レビューのスレッドの本文 (それは #104 の `pr show`・`get_pull_request_reviews` で読む)。
- GitHub Enterprise Server (api.github.com だけ。#104 と同じ)。

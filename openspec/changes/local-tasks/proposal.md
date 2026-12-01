# 手元だけのプロジェクトとタスク (Issue #99)

振る舞いを足す変更。スキーマの移行を 1 つ足す (今の末尾 26 番の次の 27 番。取り込む順番はリーダーが決める)。

## なぜ

asagao で作ったタスクは、すべて outbox を通って Asana に送られる。エージェントが作業中に使う細かい ToDo や、人に見せる前の下書きのように、この PC の利用者とローカルのエージェントだけが分かればよいタスクを置く場所がない。Asana に置くと、通知・アクティビティ・ほかのメンバーの画面を汚す。

## 何を変えるか (1 段目)

- **手元だけのデータ** (以下「手元」): 手元のプロジェクトと、その中のセクション・タスク・サブタスク・コメントを、キャッシュとは別の表 (`desk_*`) に置く。gid は `desk:` と 16 桁の 16 進数。outbox に積まず、取り込み (pull) の整理・アカウントの切り替え・「ローカルデータを初期化」(I) でも消さない。
- **Asana に上げる**: 手元のタスク (既定でサブタスクごと。コメントは MCP・CLI では頼んだときだけ) を Asana のプロジェクト・セクション・親タスク・マイタスクに上げる。既存の作成の経路 (`local:` の gid で outbox に積み、送れたら本物の gid に付け替える) を使う。2 回呼んでも 1 回だけ上げる。送れたことが確かめられるまで手元の元データを残し、作成が捨てられたら (取り消し・初期化・Asana が断った) 同じトランザクションで手元に戻す。一度送っていたら Asana を照合してから決め、二重に作らない。手元のプロジェクトごと上げることもできる (オンラインのときだけ)。
- **手元に写す・移す**: Asana のタスクを手元に写す。「移す」(TUI・CLI だけ) は、オンラインで詳細を取り直してから、写しと一緒に Asana のタスクの削除を outbox に積む (写らないものを示した確認を挟み、送るまでは取り消せる)。
- **MCP**: 既存のツール (`create_task`・`update_task`・`delete_task`・`move_task`・`set_parent`・`add_comment`・`get_task`・`list_tasks`・`search_tasks`・`list_projects`・`create_project`・`update_project`・`sync_status`) が `desk:` の gid と `local_only` をそのまま扱う。セクションのツールも手元を扱い、それ以外のツールは共通のエラーにする。`list_tasks`・`search_tasks` に `where` を足す。新しいツールは `send_to_asana`・`copy_to_local`・`delete_local_project` の 3 つ。instructions に、手元と Asana のどちらに置くかの目安と、`desk:` と `local:` の違いを書く。docs に、手元への書き込みだけを自動で許すフックの例を載せる。
- **CLI**: `task create --local-only`、`task list --where local|asana|all`、`task send`・`task copy-local`、`project create --local-only`・`project send`・`project rm`、`local export`。既存の `task complete`・`task rm`・`comment add` などは `desk:` の gid をそのまま受け付ける。
- **TUI**: サイドバーに「⌂ 手元」の節 (手元のプロジェクトと「手元の動き」)、手元を表す `⌂` の印と青の色、行とヘッダーに AI による変更、`u` で Asana に上げる / 手元に写す・移す。手元で使えない操作は出さない。ほかのプロセス (MCP・CLI) が手元を変えたら 2 秒以内に画面に出す。AI が消した手元のタスクを「手元の動き」から戻せる。
- **文書**: 新しいページ docs/local.md (図・見分け方・手順・データの安全) と、docs/tui.md (印と色の一覧を新設)・docs/mcp.md・docs/agents.md・docs/cli.md・docs/sync.md・docs/setup.md・README の更新。`scripts/demodata` に手元のデータを足して、スクリーンショットを全部撮り直す。文書とツールの一覧・instructions・agent-guide がずれないことをテストで確かめる。
- **安全**: 手元の表は sync と初期化の消す処理の対象に入れず、外部キーの CASCADE も付けない。outbox の gid の項目に `desk:` があれば store が断り、sync と Asana のクライアントは `desk:` で問い合わせない (三重の守り)。消した手元のデータは JSON に追記して残し、同時の編集で上書きされた内容も残す。`local export` で書き出せる。

詳しくは design.md。

## やらないこと

- Asana のタスクの下に、手元だけのサブタスクやメモを付けること (2 段目。design.md の「今後」)。
- 手元のタスクの担当者・タグ・フォロワー・カスタムフィールド・依存・添付・作業時間・いいね・承認・カスタムタイプ。上げてから Asana で付ける。
- 手元のデータを別の PC と共有・同期すること。書き出した JSON から読み込む `local import` (書き出しだけ作る)。
- MCP の「移す」(Asana から消す)。`copy_to_local` の後に今の `delete_task` を使う。
- 手元だけを書ける MCP の起動 (`--desk-only`)。docs のフックの例で代える (「決めること」の 13)。
- 手元のタスクをマイタスクに混ぜて出すこと (「決めること」の 3)。
- Asana のプロジェクトをまるごと手元に写すこと (タスク単位だけ)。
- 上げた後に、Asana 側の変更を手元に書き戻すこと。上げたら Asana のタスクとして扱う。

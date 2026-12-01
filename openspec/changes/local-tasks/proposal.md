# 手元だけのプロジェクトとタスク (Issue #99)

振る舞いを足す変更。スキーマの移行を 1 つ足す (今の末尾 26 番の次の 27 番。取り込む順番はリーダーが決める)。

## なぜ

asagao で作ったタスクは、すべて outbox を通って Asana に送られる。エージェントが作業中に使う細かい ToDo や、人に見せる前の下書きのように、この PC の利用者とローカルのエージェントだけが分かればよいタスクを置く場所がない。Asana に置くと、通知・アクティビティ・ほかのメンバーの画面を汚す。

## 何を変えるか (1 段目)

- **手元だけのデータ** (以下「手元」): 手元のプロジェクトと、その中のセクション・タスク・サブタスク・コメントを、キャッシュとは別の表 (`desk_*`) に置く。gid は `desk:` と 16 桁の 16 進数。outbox に積まず、取り込み (pull) の整理・アカウントの切り替え・「ローカルデータを初期化」(I) でも消さない。
- **Asana に上げる**: 手元のタスク (サブタスク・コメントごと) を Asana のプロジェクト・セクション・親タスク・マイタスクに上げる。既存の作成の経路 (`local:` の gid で outbox に積み、送れたら本物の gid に付け替える) を使う。送れたことが確かめられるまで手元の元データを残し、送れなかったら自動で手元に戻す。手元のプロジェクトごと上げることもできる (オンラインのときだけ)。
- **手元に写す・移す**: Asana のタスクを手元に写す。「移す」は写したあと Asana のタスクの削除を outbox に積む (確認を挟み、送るまでは取り消せる)。
- **MCP**: 既存のツール (`create_task`・`update_task`・`delete_task`・`move_task`・`set_parent`・`add_comment`・`get_task`・`list_tasks`・`search_tasks`・`list_projects`・`create_project`・`update_project`・`sync_status`) が `desk:` の gid と `local_only` をそのまま扱う。新しいツールは `send_to_asana`・`copy_to_local`・`delete_project` (手元だけ) の 3 つ。instructions に、手元と Asana のどちらに置くかの目安を書く。
- **CLI**: `task create --local-only`、`task list --where local|asana`、`task send`・`task copy-local`、`project create --local-only`・`project send`・`project rm`、`local export`。既存の `task complete`・`task rm`・`comment add` などは `desk:` の gid をそのまま受け付ける。
- **TUI**: サイドバーに「⌂ 手元」の節 (手元のプロジェクトと「最近の手元」)、手元を表す `⌂` の印と青の色、ヘッダーに手元の最近の変更 (エージェントによるものを含む)、`u` で Asana に上げる / 手元に写す・移す。ほかのプロセス (MCP・CLI) が手元を変えたら 2 秒以内に画面に出す。
- **安全**: 手元の表は sync と初期化の消す処理の対象に入れない。outbox に `desk:` を含む操作を積もうとしたら store が断る (二重の守り)。消した手元のデータは JSON に追記して残す。`local export` で書き出せる。

詳しくは design.md。

## やらないこと

- Asana のタスクの下に、手元だけのサブタスクやメモを付けること (2 段目。design.md の「今後」)。
- 手元のタスクの担当者・タグ・フォロワー・カスタムフィールド・依存・添付・作業時間・いいね・承認・カスタムタイプ。上げてから Asana で付ける。
- 手元のデータを別の PC と共有・同期すること。書き出した JSON から読み込む `local import` (書き出しだけ作る)。
- 手元のタスクをマイタスクに混ぜて出すこと (「決めること」の 3)。
- Asana のプロジェクトをまるごと手元に写すこと (タスク単位だけ)。
- 上げた後に、Asana 側の変更を手元に書き戻すこと。上げたら Asana のタスクとして扱う。

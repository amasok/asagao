# タスク

設計のレビューと、利用者の確認の後に実装する。段ごとに Issue と PR を分ける (大きければ段の中を a: store・app・MCP・CLI と b: TUI に分ける)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。

## 1. 段 1: 付け先の手元のサブタスクと会話

- [x] 1.1 `internal/domain/desk`: 置き場所の判定 (数字の gid)、上限の定数、発言の直す・消す権利、書き手の表示名と 1 行にする削り方
- [x] 1.2 今の手元の読み書きの前提 (手元のプロジェクト・手元のタスク) を洗い出し、Asana の置き場所のものを入れる・入れないを決める (design.md 14 章の一覧)
- [x] 1.3 `schema.go` の末尾 (32 番) に `desk_anchors`
- [x] 1.4 store: 付け先の下の手元のサブタスク (木の全体で `project_gid = ''`、`set_parent`・`move_task` で木ごと)・発言を書く (キャッシュにあること、上限をトランザクションの中で数える、`desk_anchors` を同じトランザクションで)、付け先ごとの読み取り (詳細・行の件数のまとめ・「進み具合」・「置き場所が見つからない」)。段 1a で書く・詳細の読み取りまで、行の件数のまとめ・「進み具合」・「見つからない」は TUI と一緒に 1b。「⌂ 進み具合」はサイドバーに、付けたものがあるときだけ出す。space メニューのキーは `k` がページ送りと重なるので `;`
- [x] 1.5 app: `Desk`・`Query` (付け先の詳細に付け足し)、付け忘れの `note`
- [x] 1.6 消す前の書き残しと戻す処理 (置き場所の名前、上限、送っている途中は消せない)、`local export` の `placed`
- [x] 1.7 MCP: `create_task` の `parent`、`add_local_comment`・`get_local_thread`、`get_task` の `local_*` (10 件・2,000 文字)、instructions、hook
- [x] 1.8 CLI: `task create --parent --local-only`、`local comment`・`local thread`、`task show` の節 (本文の行に `│`)
- [x] 1.9 TUI: 一覧の行の `⌂ 2/4 AI·2分`、詳細の欄、`;` の画面 (`a`・`c`・`C`・`x`・`e`・`m`・`space Z`・`esc`、`rev`)、「⌂ 進み具合」「⌂ 置き場所が見つからない」、手元の動きの行
- [x] 1.10 テスト (design.md 15 章の段 1)、文書

## 2. 段 2: プロジェクトの手元のタスク

- [x] 2.1 store・app: Asana のプロジェクト・セクションに置く・動かす、名前の探し方 (手元のプロジェクトが先)、プロジェクトごとの上限、リスト・ボードの読み取りに手元のタスクを足す (app の `Query` の 1 か所)
- [x] 2.2 MCP・CLI: `create_task`・`task create` の `--project` (Asana)、`move_task`、`list_tasks` の `where`
  - メモ (段 2a): Asana のプロジェクトは gid か名前そのままで探す (名前の一部では反対側に置かない。今の「作業メモ」の決まりと同じ)。削除を送るのを待っている Asana のタスク・セクションには置かない。書き出しの `placed` に `kind: project` を足した。TUI (2.3) は段 2b。
- [x] 2.3 TUI: リスト・ボードに並べる (行頭の `⌂`、Asana の後ろ、件数の `⌂3`)、`a` の `tab`、`H`/`L`・`m`・`K`/`J`、「セクションが見つかりません」の群れと列
- [x] 2.4 テストと文書
  - メモ (段 2b): 手元のタスクの行は、今の検索結果と同じく `☐ ⌂ 名前` (☐ の後ろに ⌂)。手元のタスクどうしの `K`/`J` の並び替えは、TUI にタスクの並び替えが今まだ無く (`J`/`K` は印付け)、足さなかった (作った順)。サイドバーの `⌂3` は未完了の数。オフラインで作ったセクション (`local:`) への移動は「まだ Asana に送っていません」と断る (2a の low)。件数は「全部 ⌂手元」(`家具 (2 ⌂1)` は Asana 1・手元 1。モックの「Asana の数 ⌂手元」から変えた。一覧の数と揃えるため)。サイドバーはサブタスクも含む未完了の数、題名と列は一覧に出ている数。オフラインで作ったプロジェクト・セクション・タスクでは tab を出さず、app でも言葉で断る。

## 3. 段 3: カスタムフィールドの手元の値

- [x] 3.1 `schema.go` の末尾 (33 番) に `desk_field_values`
- [x] 3.2 store・app: 使えるフィールド (置き先・付け先)、値の検査 (今の Asana のタスクと同じ)、`readmodel.CustomFieldView` にして返す、定義が変わったときの表示 (使えない選択肢・外れたフィールド)
- [ ] 3.3 グループ分け・絞り込み・まとめて編集 (Asana と手元が混ざる)・ボードの列
- [ ] 3.4 MCP の `custom_fields`、CLI の `task field`、TUI の詳細のフィールドの行と `space $`
  - メモ (段 3a): MCP・CLI は済み (TUI は段 3b)。選択肢を足す (`add_missing_options`・`--add-option`) は断る。置いていない手元のタスクの `custom_fields` は、今までどおり「手元のタスクに無い項目」として断る。1 回の `update_task` の複数のフィールドは、全部書くか何も書かない。
- [ ] 3.5 テストと文書

## 4. 段 4: Asana に送る

- [ ] 4.1 store: 発言を送る (`addCommentLocal`・`claimSendTx`、`sent_values` に本文と利用者の gid)、送れたら残して `done`、捨てられたら `returned` か `maybe`
- [ ] 4.2 照合: `findComment` の判定を使い回し、同じ利用者のときだけ、猶予を守る。403 は `maybe`
- [ ] 4.3 app: 確かめて送る・agent だけで送る (自分の発言だけ、札、回数を `BEGIN IMMEDIATE` の中で数える、署名、`agent_send` を毎回読む)
- [ ] 4.4 MCP の `send_comment_to_asana` (`deskTools`)、CLI の `local send` (端末と書き手、`--dry-run`・`--yes --confirm`)、TUI の `u` と確認 (直してから送る)、`⌂→`、TUI の知らせ
- [ ] 4.5 上げる: 行き先を省くと置き先・付け先へ、手元の値を payload に、送れない値は `dropped_fields` とメモ、サブタスクとして上がるものの値は既定でメモに残し、`with_subtask_fields` のときだけプロジェクトにも入れて送る、値のせいの 400 で原因の値を出す
- [ ] 4.6 テスト (design.md 15 章の段 4) と文書

# タスク

設計のレビューと、利用者の確認の後に実装する。どの段も `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。

## 1. store: 手元の表と守り
- [x] 1.1 `internal/domain/gid` に `DeskPrefix`・`IsDesk`・`NewDesk` を足す
- [x] 1.2 `schema.go` の末尾 (27 番) に `desk_*` の 6 つの表を足す (外部キーの CASCADE なし)
- [x] 1.3 `desk*.go` に手元の読み書き (`TaskSummary`・`TaskDetail`・`ProjectView` を返す読み取り、活動の記録・`rev`)
- [x] 1.4 `domain/outbox` に操作ごとの gid の項目の一覧、`saveOp`・`savePayload` と push の前で `desk:` を断る (`ErrDeskInOutbox`)
- [x] 1.4b `gid.IsServer`、sync の入口で `desk:` を飛ばす、`internal/asana` がパスの `desk:` を断る
- [x] 1.5 テスト: 全件の同期・Events の 404・`ResetUpTo`・`ReplaceSections`・アカウントの切り替え・`INSERT OR REPLACE` で手元が残る。偽サーバーへのリクエストに `desk:` が出ない
- [x] 1.6 archtest: `desk_` を含む SQL の置き場所、移行の外の `REPLACE`・`DROP`、`internal/sync` から手元を呼ばない

## 2. app: 手元のユースケース
- [x] 2.1 `Desk` (作る・変える・消す・動かす・親・コメント・プロジェクト・セクション)、使えない項目のエラー、「作業メモ」の gid、`changed_by` (`ASAGAO_ACTOR`)、同時の編集の書き残し
- [x] 2.2 既存のユースケース (design.md 2 章の一覧、`*Here` を含む) が `desk:` を `Desk` に回す。Asana と手元をまたぐ操作と、手元に使えないユースケースの `ErrDeskUnsupported`
- [x] 2.3 `Query`: `where` (既定 asana / 検索は all)、手元とキャッシュを合わせた一覧・検索・詳細、上げた後の gid の案内、名前の解決を手元と Asana で分ける
- [x] 2.4 消す前の `backups/desk-deleted.jsonl` と戻す処理、上げている途中を含む削除を断る、`local export`

## 3. app + store: 上げる・写す
- [x] 3.1 上げる (条件付きの更新で権利を取り、1 つのトランザクションで `local:` のタスクと、頼まれたコメントを積み、`sent_to` を書く。Markdown を Asana の形に。2 回目は前の結果)
- [x] 3.2 `replaceLocalTaskGID`・`ReplaceLocalStory` で手元を付け替える。`resultTables` に `desk_tasks.sent_to`。上げなかったコメントをメモのタスクに移す
- [x] 3.3 捨てる処理 (`DiscardOp`・`discardLocalTask`・`DiscardDeletedTask`・`ResetUpTo`) から手元に戻す。`sent_values` と比べて違う項目だけ書き戻す。4xx の `rejected`。`maybe_in_asana_since` の照合 (`send_target`、今の照合の部品、照合できない間は上げるのを断る。サブタスクは親の照合が済んでから)。`SettleDeskSends` (読み取りで調べ、要るときだけ書く)
- [x] 3.4 手元のプロジェクトを上げる (条件付きの `sending_since`、照合、10 分と 2 回で作り直す、セクションを名前で再利用)
- [x] 3.5 写す (`dropped`)・移す (詳細を取り直してから、TUI・CLI だけ)
- [x] 3.6 テスト: 2 回呼ぶ、オフラインで上げて取り消す、送ったあと初期化、400 で戻る、502 で照合、親だけ送れて子が断られる、コメントが断られる、移行前からの古いプロセスが送った後の付け替え、プロジェクトを同時に上げる

## 4. MCP
- [x] 4.1 既存のツールに `local_only`・`where`・出力の `local_only` を足す
- [x] 4.2 `send_to_asana` (`dry_run`・`kept_local`)・`copy_to_local`・`delete_local_project`、表にないツールの共通のエラー
- [x] 4.3 instructions とツールの説明 (`delete_task` の例外を含む)、`changed_by` に clientInfo の名前
- [x] 4.4 `asagao hook allow-local-only` (決まった項目の前方一致、`--server`) とテスト (Asana の gid・本文の `desk:`・`send_to_asana`・別の登録名を許可しない)

## 5. CLI
- [x] 5.1 `--local-only`・`--where`、既存のコマンドが `desk:` を受け付ける
- [x] 5.2 `task send`・`task copy-local`・`project send`・`project rm`・`local export`、`--dry-run`
- [x] 5.3 `agent-guide` と docs/agents.md

## 6. TUI
- [x] 6.1 サイドバーの「⌂ 手元」の節と「Asana」の見出し、`⌂` と `local` の色、ペインの題名、行の `AI·2分`、件数を右に、「Asana にあるか確かめ中」の表示、印の文字を定数にまとめる
- [x] 6.2 「手元の動き」(削除から戻す)、ヘッダーの `⌂ AI` と削る順番、`rev` を 2 秒ごとに読んでサイドバー・一覧・詳細を読み直す、TUI 以外の変更だけを知らせる
- [x] 6.3 `u` / `^` で上げる・写す・移す、picker の説明の行、手元で使えない操作を隠す、直接キーの案内、混ざった印、クイック追加、space `N` の作り先の選択、エディタの同時の編集と保存できないときの書き残し、初期化の確認の文言

## 7. 文書とスクリーンショット (design.md 8 章)
- [x] 7.1 docs/local.md (新規。3 つの Mermaid の図、見分け方、手順を TUI・CLI・MCP で、データの安全、よくある問い)
- [x] 7.2 docs/tui.md (画面の構成、印と色の一覧の節を実装から起こして場所ごとの表に、今の `▲`・`×` の誤りも直す、`u`・`^`・`N`、手元の動き、確かめ中、確認、初期化)
- [x] 7.3 docs/mcp.md (ツールの表、手元のタスクの節、instructions の全文、許可のフックの例、目安)
- [x] 7.4 docs/agents.md (作業メモの節、CLAUDE.md に貼るブロック。今ある `--dry-run` と `sent` の 2 行を直し、MCP の行に `local_only`・`where`) と `agent-guide`
- [x] 7.5 docs/cli.md・docs/sync.md・docs/setup.md・README.md・docs/design/context-map.md・glossary.md
- [x] 7.6 `scripts/demodata` に手元のデータ (作業メモ・ブログ下書き・上げている途中・活動の記録・一時ディレクトリの `desk-deleted.jsonl`) を足し、`screenshot.tape` の既存の場面の移動を新しいサイドバーに合わせて直し、3 つの場面を足して、`docs/images` を全部撮り直す。撮ったあと全部を目で確かめ、画像の説明文 (alt) を直す
- [x] 7.7 テスト: 登録したツールの名前がすべて docs/mcp.md に出る、instructions の全文が docs/mcp.md にある、TUI の印の文字がすべて docs/tui.md の一覧に出る、`TestAgentGuideInDocs` (手元の文を含む)

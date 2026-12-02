# タスク

設計のレビューと、利用者の確認の後に実装する。design.md 1 章の段に分け、どの段も 1 つの PR で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。テストは `internal/testsupport/fakegithub` の偽の GraphQL で行い、本物の GitHub には design.md 10 章の決まりのときだけ書く。

## 1. フィールド (段 1)
- [x] 1.1 移行 30: `outbox.place`・`discarded_changes.place`・`outbox_place` の索引・`gh_projects.can_update`。Project の定義のクエリに `viewerCanUpdate`
- [x] 1.2 (`domain/gid` の `IsGitHubNew`・`PlaceOf` は段 3 で足す)。`domain/outbox`: `Spec.Place`・`AllKinds(place)`・`SubjectGitHubItem`・`github.set_field` の payload (`viewer`)・`CheckGitHubOnly`・畳み込みと打ち消し・`SafeToResend`・取り消しの undoer。Asana の行の `CheckAsanaOnly` を `place` で選ぶ
- [x] 1.3 store `outbox_github.go`: 積む (キャッシュもすぐ書く)・同期の書き直しで積んだ値を残す・置き場所で絞る関数 (`PendingOps`・`RecoverInterruptedOps`・`ResetUpTo`・`ResetWithBackup`・件数)・GitHub の 2 つの初期化が `push.github.lock` の中で送っていない GitHub の行を破棄の記録に移す・送れた直後の値を残す (`sent:`)・ひと回りの削除から仮の Item を外す・付け替えた行の `pass`。`gh_push.go` (`gh_state` の休み・止める理由・間隔・回数)
- [x] 1.4 `capability`: GitHub の表に `OpSend` と `custom_fields`。`OpSend` を見ている道を洗い出して置き場所で分ける
- [x] 1.5 `internal/github`: `Mutate` (`Retry-After`・secondary rate limit・`INSUFFICIENT_SCOPES` を見分ける)・フィールドの mutation (別名 10 個)・先読み (`nodes`)
- [x] 1.6 `ghsync.Pusher`: `push.github.lock` (同期の終わりまで持つ)・止める理由・viewer の確かめ・`FORBIDDEN` を Project に閉じ込める・先読みと競合・別名ごとの結果・送れないときの表・6 章の上限。`app.Provider.Push`、`Remote` が同期の前とすぐ送るときに呼ぶ
- [x] 1.7 `app.SetGitHubField`: 書ける Project・キャッシュにある Item・定義にある値・テキストの形。まとめての道 (1 つの Project・50 件)
- [ ] 1.8 TUI: 詳細のフィールドの行 (値の無いものも出す・`enter`)・ボードの `H` / `L`・リストの `m`・`space $`・`!` の `◇` と止める理由・`can_update` が偽のときの文
- [x] 1.9 CLI `task field gh:…` (`--clear`・`--add-option` を断る)・`outbox` の `place`。MCP `update_task` の `custom_fields`・`get_task` の `id`・`options`・`iterations`・`can_update`・回数の上限・説明文。`hook allow-local-only` が `gh:` を許可しないテスト
- [ ] 1.10 `ui/format` の操作の説明・docs (github・tui・cli・mcp・sync)・CLAUDE.md の表 (TUI の docs/tui.md は段 1b)
- [ ] 1.11 テスト (design.md 10 章の段 1 と「混ざらない」「agent」)

## 2. 記録を移す (段 2)
- [ ] 2.1 移行 31: design.md 1 章の SQL (`item_links` の列と `item_links_sent`・タスク・コメント・プロジェクトの移し替え・索引を消してから列を消す)
- [ ] 2.2 `links*.go` の送る口 (`ClaimSendTx`・`SetSendingTx`・`RepointTx`・`ReturnSendTx`・`SettleMaybeTx`)、`desk*.go` の SQL の条件の書き換え、`desk_restore.go`・`DeskExport`・`desk_copy.go`・件数・既定のプロジェクトの判定
- [ ] 2.3 `SendInput{From, To, Target}` と送る組の map (今は手元 → Asana だけ)。入り口は変えない
- [ ] 2.4 テスト: 移し替えの表・`maybe` のタスクと送ったプロジェクトを消して戻しても送れない・移行の前の JSONL を戻せる・移行の後に古い SQL で付け替えに失敗した作成を二重にしない・Asana に上げる出力が今と同じ

## 3. GitHub に送る (段 3)
- [ ] 3.1 `domain/outbox`: `github.create_draft`・`github.create_issue`・`github.add_to_project`、印 (22 字)、署名
- [ ] 3.2 `internal/github`: `addProjectV2DraftIssue`・`createIssue`・`addProjectV2ItemById`・リポジトリの id・照合の読む要求
- [ ] 3.3 `ghsync`: 作る → (Issue は `add_to_project` のあと) Item の id で付け替え → 手元の後始末、印での照合 (GitHub の `Date` の時刻・探し切るまで送り直さない・偽の印を取り除く)、再送でも照合を残す、仮の id の対応 (`gh_state` の `id:`)
- [ ] 3.4 app: 手元 → GitHub の送り方 (送るもの・サブタスクのチェックリスト・期日と Status の `set_field`・長さの検査)
- [ ] 3.5 TUI の `u` の行き先と確認。CLI `task send --github-project --issue-repo --status`。MCP `send_to_github` (確認札・回数の上限・許可リストに入れない・`deskTools` に足す)。CLI の agent は `--dry-run` を先に求める。署名の名前を整える
- [ ] 3.6 docs (local・github・tui・cli・mcp)
- [ ] 3.7 テスト (design.md 10 章の段 3)

## 4. 本物で確かめる (段 1・3 のあと、利用者の了承を得て)
- [ ] 4.1 design.md 10 章の決まりで、フィールドの変更・下書きと Issue の作成を 1 回ずつ確かめ、分かったことを docs/github.md に書く。作ったものを消す

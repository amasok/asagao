# タスク

設計のレビューと、利用者の確認の後に実装する。1 段 (権利と `comment_gid` は同じ関数を触るので分けない)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。store のテストは `storefile`。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 権利 (design.md 2〜5 章)

- [ ] 1.1 `internal/store/desk_comments.go` の `writableComment`: ローカルのタスクのコメントでも、`writableTask` のあと `touchAnchorOf` の前に `desk.CanEditComment`・`CanDeleteComment` を見る。このファイルと `internal/domain/desk/desk.go` の、thread comment だけと書いた注釈を直す
- [ ] 1.2 `internal/readmodel/desk.go`: `NotAuthorError.Thread` と `Error` の文 (名前は `desk.OneLine` と 64 文字まで)
- [ ] 1.3 `internal/ui/format/thread.go` の `NotAuthor` (会話かどうかの引数、書き手が `tui` のときの名前と案内)・`text.go` の文の組。呼び元の `internal/cli/root.go` の `cliMessage`、`internal/tui/anchor.go` の 2 か所
- [ ] 1.4 `internal/mcpserver/tasks.go` の `getDeskTask`: `Mine` を `s.actor(ctx)` と比べる
- [ ] 1.5 `internal/domain/capability/capability.go`: `OpAnyComment` → `OpCommentByActor` (使っているテスト 2 つも)
- [ ] 1.6 `internal/tui/comment_edit.go` (`isMyComment` → `canEditComment`・`canDeleteComment`、`openCommentActions`)、`view.go` の詳細のコメントの行、`detailnav.go` の `itemComment` の注釈、`text_view.go` に「（enter で削除）」

## 2. comment_gid (design.md 6 章)

- [ ] 2.1 `internal/store/schema.go`: 末尾に移行 47。番号はリーダーに確かめる。`internal/wire/backup_notice_attack_test.go` の `undoNewestMigration` に 47 (`ALTER TABLE desk_activity DROP COLUMN comment_gid`)
- [ ] 2.2 `internal/store/desk.go`: `activityRow.comment`、`logRow` の `INSERT`、`deskActivityColumns`・`scanDeskActivity`。`internal/readmodel/desk.go` の `DeskActivity.CommentGID`
- [ ] 2.3 `DeskAddCommentExpect`・`DeskEditCommentExpect` (`desk_comments.go`)、`DeskDeleteCommentExpect` (`desk_delete.go`)、`DeskSendComment` (`desk_thread_send.go`) で渡す
- [ ] 2.4 `internal/app/desk_activity.go` の `LocalActivityItem`・`localActivityItem`、`internal/cli/watch.go` の `watchLine` と `(*watcher).print` の写し
- [ ] 2.5 `internal/mcpserver/desk_activity.go`: 説明を 6.4 の文に

## 3. 仕上げ

- [ ] 3.1 文書: design.md 8 章の表
- [ ] 3.2 テスト: design.md 9 章の 1〜11 と、今のテスト 3 つの直し
- [ ] 3.3 archive (`OPENSPEC_TELEMETRY=0 openspec archive desk-comment-author -y`)、`local-tasks` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

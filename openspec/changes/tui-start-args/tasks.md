# タスク

設計のレビューと利用者の確認の後に実装する。1 段 (ブランチ `tui-start-args-1`)。変えたパッケージ (`internal/cli`・`internal/tui`) の `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 起動の引数で始める場所を決める

- [x] 1.1 `internal/cli/root.go`: `root.Flags()` に `--project`・`--view`・`--task` (app に `startProject`・`startView`・`startTask`)。help の 1 行ずつ (design.md 1.1)
- [x] 1.2 `internal/cli/asanaurl.go`: ルートのコマンドのときだけ `--task` の URL を gid に直す (`flags` に足す。`chat --task` は真偽なので触らない) (design.md 1.1)
- [x] 1.3 `internal/cli/tui.go`: `startArgs` (空・256 バイト・`termsafe.Safe` と改行・タブ・`--task` の形・`local:`・`--view` だけ)。エラーの文は値を出さない。通った値を `tui.Deps.Start` に (design.md 1.3)
- [x] 1.4 `internal/tui/start.go` (新): `StartAt`、`findStartScope` (gid → `owner/番号` → 完全一致 → 大文字小文字を区別しない完全一致 → 一部、あいまいは候補)、`m.start` の状態、最初と同期のあとの `scopesLoadedMsg` で探す、利用者が動いたらやめる、下の行の文と候補の切り方 (design.md 2.1・2.4・4 章)
- [x] 1.5 `internal/tui/views.go`: `viewsThenName` で名前のビューを当てる。ビューの無い・置けないプロジェクトの文 (design.md 2.2)
- [x] 1.6 `internal/tui/desk.go`: `goToDeskTarget` のタスクの分かれ道を `openTaskAt(read, project)` に切り出し、始めのタスクで使う。一覧に出ないときは全画面の詳細、選んだら詳細にフォーカス。キャッシュに無いときは同期のあとにもう一度 (design.md 2.3)
- [x] 1.7 `internal/tui/model.go`: `Deps.Start`、`New` で `m.start`、`onScopesLoaded`・`onSyncDone` (成功・失敗・busy)・`onTasksLoaded`・`projectOpenedMsg` から始めの場所へ、`Update` の頭でキーとマウスが来たらやめる (design.md 2.3・2.4)
- [x] 1.8 文書: `docs/tui.md` (起動の例・「始める場所を決める」の節)・`docs/cli.md`、`docs/en/tui.md`・`docs/en/cli.md` (design.md 5 章)
- [x] 1.9 テスト:
  - CLI: 1.3 の表の各行がエラーになり TUI を開かない (エラーの文に渡した値が出ない)。`--project` の Asana の URL・`--task` のタスクの URL が gid になって `Deps.Start` に届く。`asagao task list --project X` の振る舞いが変わらない。
  - `findStartScope`: gid・`desk:`・`gh:`・`owner/番号`・完全一致がローカルにだけあって一部が Asana にある・完全一致が 2 つ・一部が 2 つ・アーカイブ済み・大文字小文字。
  - TUI (レビューで足したもの): 同期の失敗・busy のあとに成功・同期の途中のローカルの見直しの `scopesLoaded` で判断しない、取っていないプロジェクト + `--task`、ビューで隠れるタスクとビューのあとのフォーカス・下の行の文、ZWJ を含む名前で開ける、`j` を押したら跳ばない、形の合わない GitHub の値が最初のプロジェクトに当たらない、`--project` が無い + `--task`、タスクのプロジェクトがサイドバーに無い。
  - TUI: `--project` のローカル・Asana (取っていないものは取りに行く)・GitHub で開く。`--view` が当たる・無い・ローカルで当てない。`--task` の最上位・サブタスク・送ったローカルのタスク・キャッシュに無い・ビューの条件で隠れる。あいまいで My Tasks のまま候補が出る。同期のあとに見つかる。待つ間に利用者が動いたら跳ばない。下の行に制御文字が出ず、長い名前が切られる。キーのぶつかりの文が消えない。

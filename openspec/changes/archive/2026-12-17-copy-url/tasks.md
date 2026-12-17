# タスク

設計のレビューと利用者の確認の後に実装する。1 段 (ブランチ `copy-url-1`)。変えたパッケージ (`internal/clipboard`・`internal/tui`・`internal/cli`・`internal/archtest`) の `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. `y` でコピーする

- [x] 1.1 `internal/clipboard/clipboard.go` (新): `Copy(ctx, text) (Result, error)`、`ErrNoCommand`、コマンドを探す順 (`findCommand`。macOS は `/usr/bin/pbcopy` に固定)、標準入力で渡す・出力をつながない・2 秒と `WaitDelay`・環境変数の許すもの (`childEnv`)・macOS の `LC_CTYPE`・16 KiB の上限。`text.go` に文言 (design.md 4.2)
- [x] 1.2 `internal/archtest`: `rules_test.go`・`checker_test.go`・`deps_test.go` の `entryAdapters` と、`os/exec` を使ってよいアダプターに `internal/clipboard` を足す。`deps_test.go` の文言 (「auth, richtext, … agentask」) も直す (design.md 4.2)
- [x] 1.3 `internal/tui/copy.go` (新): `copyTarget` (タスク・プロジェクト・名前・gid・URL・place・下書き)、`copyURLOK(place, u)`、`asanaFallbackURL`、`markdownLink(name, url, lang)`、`copyGIDOK`、`copyItems` (`pickerItem` の 3 行と灰色の理由)、`openCopyMenu`、`copyReady`・`copyReadyInSidebar`、`copyChosen` (`tea.Batch(tea.SetClipboard, m.copyText)`)、`copyDoneMsg` (通し番号) と知らせ、SSH の先では OS のコマンドを動かさない (design.md 1・2・4.3・5 章)
- [x] 1.4 `internal/tui/keymap.go`: `actions()` の `browser` の後に `copy_link`。`withBindings` で、利用者が `y` をほかの操作に付けていれば `copy_link` の既定の `y` を外す (`key: ":"`、`shortcut: "y"`、`ctx: ctxTask|ctxSidebar`、`needTask`・`noTask`・`ready`) (design.md 3.1)
- [x] 1.5 `internal/tui/board.go`: `pickCopy` の種類、`handlePickerKey` の頭で `u`・`m`・`g`・`y` (`pickCopy` のときだけ。`g`・`G`・`/` を素通りさせない)、灰色の行の `u`・`m` で理由を出す (design.md 2.3)
- [x] 1.6 `internal/tui/ghprojects.go` の `githubHides`・`internal/tui/desksend.go` の `deskSendingRefuses` に `copy_link` を足す (design.md 3.1)
- [x] 1.7 `internal/tui/model.go`: `Deps.CopyText func(ctx context.Context, text string) (string, error)` (使ったコマンドの名前を返す)、`scope.permalink` を `setProjects` で入れる。`internal/tui/ghprojects.go` の GitHub の `scope` は `gh.URL` を使う (design.md 1.2)
- [x] 1.8 `internal/tui/text_keymap.go` ほか: `tActCopy`、メニューの題・行の名前・灰色の理由・3 つの知らせ・「(名前なし)」(design.md 2・4.3・5.2)
- [x] 1.9 `internal/cli/tui.go`: `tui.Deps` に `CopyText` (`clipboard.Copy` を包んで `Result.Command` を返す)
- [x] 1.10 文書: `docs/tui.md`・`docs/en/tui.md` (space メニューの表の `:` の行、「コピー」の節、tmux の `set-clipboard on`) (design.md 6 章)
- [x] 1.11 テスト (design.md 7 章):
  - `copy.go`: URL の確かめ (https 以外・別ホスト・`user@`・ポート・括弧・空白・制御文字・2048 バイト超・大文字のホスト)、Markdown のエスケープ (`]`・`\`・`<a href=…>`・`<https://…>`・バッククォート・`&`・`*`・`|`・`![`・改行・U+2028・制御文字・OSC 52 の列・200 文字の境目・空)、gid の形、空の `PermalinkURL` の組み立て。
  - TUI: 一覧・ボード・詳細・受信トレイ・GitHub の Issue と下書き・ローカルのタスク・送っている途中のローカルのタスク・サイドバーの Asana / GitHub / ローカルのプロジェクト・My Tasks のメニュー。`u`・`m`・`g`・`y y`・`esc`。偽の `CopyText` に渡った中身と `tea.SetClipboard` (Cmd を実行して msg を `reflect.DeepEqual` で比べる)。知らせの各行 (SSH の先・時間切れを含む)。`CopyText` が nil。開いたあとに一覧が変わっても開いたときのタスク。結果が逆の順で届く。[keys] で `y` を別の操作に付けた人。確認・承認・提案・bulk・会話の削除の画面で `y` がメニューを開かない。space `:`。`[keys] copy_link`。
  - `internal/clipboard`: 偽の `PATH` のスクリプトで、探す順 (wl-copy が無ければ xclip へ)・標準入力・環境変数 (トークンが渡らない・macOS は `LC_ALL` を渡さず `LC_CTYPE=UTF-8`)・裏に子を残しても止まらない・時間切れ・見つからない・16 KiB 超。

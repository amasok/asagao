# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 追記の区切り (#187)

- [x] 1.1 試験用のワークスペース (`~/asagao-test/asagao`) で、テキストのカスタムフィールドに `\n` を含む値を PUT して、読み直して残るかを確かめる。残らなければ止めて、リーダーに知らせる (design.md 3.4)
  - 無料プランでは確かめられない (カスタムフィールドの作成が 402 `custom_fields_premium_only`)。#187 で利用者に確かめ中。改行が消えると分かったら、別の Issue で `newline` を断る形に変える
- [x] 1.2 domain/outbox (`append.go`): 区切りを取る `AppendTextSep`・`AppendAllSeps`、空白と改行の両方を境目にする `HasAppended`。payload `SetCustomField.AppendSeps` (`omitempty`、無ければ空白)
- [x] 1.3 store (`customfields.go`・`desk_fields.go`): `FieldWrite.Separator` を積む・畳み込む (前の payload に `AppendSeps` が無ければ、前の `Append` の長さまで空白で埋めてから足す)。sync (`push_fields.go`): 組ごとの区切りで足し直す
- [x] 1.4 app (`fieldchange.go`): `FieldValue.Separator`、`ResolveAppends` が区切りを受ける、札の部品 (改行のときだけ足す)
- [x] 1.5 MCP `update_task` の `append_separator` (検査・`fieldsOnly`・`dry_run` の `separator`)。CLI `task field --separator`。TUI 追記の欄の `tab`、改行の ` ⏎ ` (値を 1 行で出すところすべてが通る `format.FieldValueShown` の 1 か所に置き、`task show`・一覧の列・outbox の表示もそこを通るか確かめる)
- [x] 1.6 テスト (design.md 8 章の outbox・sync・各入り口)

## 2. コメントの dry_run と confirm (#191)

- [x] 2.1 app (`fieldchange.go`): `confirmHash(version, parts...)` を分け、項目の札は値を変えない (今のテストで確かめる)
- [x] 2.2 app (`comments.go`): `CommentOp`・`CommentPlan`・`Comments.Plan`・`Comments.Write`。リンクの一覧 (`asana`・`unsafe_scheme`)、メンションの一覧、通知の一言、本文の大きさの上限
- [x] 2.3 store (`comment_edits.go`・`outbox_local.go`): `EditCommentLocal`・`DeleteCommentLocal` に `Expect` (トランザクションの中で今の `html_text`・`text` と比べる)、`AddRichCommentLocal` に自分のコメントの数と最後の gid の `Expect`。手元の会話 (`deskComments`) にも同じ比べ方
- [x] 2.4 MCP (`comments.go`・`io.go`・`register.go`): 3 つの道具の `dry_run`・`confirm`、`DeleteCommentInput`、`comment_dry_run` の返事、説明
- [x] 2.5 CLI (`write.go`): `comment add/edit/delete` の `--dry-run` の中身と札 (文字・`--json`)、`--confirm`
- [x] 2.6 テスト (design.md 8 章の app・MCP・CLI・攻撃)

## 3. 札を必須にする (#189)

- [x] 3.1 settings: `[write] require_confirm`。app: `UseCases.RequireConfirm`、`ErrConfirmRequired` (`worded`)、`Relations`・`Comments` の `Guarded` と、札なしで書く道 (`Apply`・`FieldOptions.Set`・`WriteFields`・`Comments.Add/Edit/Delete`) で断る (手元だけと GitHub の Item は対象外、TUI と CLI の写しのストアは Guarded にしない)
- [x] 3.2 MCP: `asagao mcp --require-confirm`、`update_task` で項目とほかの引数が一緒なら `UpdateHere` の前に全部断る、instructions と説明の組み替え
- [x] 3.3 CLI: 設定を読んで `task field`・`comment add/edit/delete` で断る (`cli`・`cli:agent` とも)。`agent-guide`
- [x] 3.4 テスト (design.md 8 章の必須の部分。断る場所は design.md 7 章)
- [x] 3.5 フック `hook allow-local-only`: `update_task`・`add_comment`・`update_comment`・`delete_comment` で、`dry_run` が JSON の真偽値の `true` で `confirm` が無い呼び出しを許す (design.md 9 章の 4)。文字列の `"true"`・キーの重なった JSON・`confirm` 付き・ほかの道具は許さない。テスト: 許すもの・許さないものの表と、MCP で同じ引数が何も積まないこと。始める前に Issue #189 の答えを見る

## 4. 文書

- [ ] 4.1 docs/mcp.md・docs/cli.md・docs/tui.md・docs/agents.md・docs/setup.md と、それぞれの docs/en/ の版。必須の対象の一覧と「対象外」、札は承認の証ではないこと
  - 段 3 からの申し送り: agent-guide の 1 行 (`[write] require_confirm` のときは `--dry-run` から) は、照合のテストのため段 3 で docs/agents.md・docs/en/agents.md の貼り付け用の欄に入れ済み。残りは次のとおり。MCP の instructions に足した段落 (必須のときだけ出る。docs の instructions の写しは必須でないときのもの)。`asagao mcp --require-confirm` を利用者の設定 (`-s user`) に登録すること。設定が読めなければ必須として扱うこと (CLI は設定を読めないと書き込みの前に止まる)。フック `allow-local-only` が 4 つの道具の `dry_run: true` (`confirm` なし) を許すことと、キーの重なった入力には何も許さないこと。`task field`・`comment` の `--help` に必須の対象を書くこと (今は `asagao mcp --help` だけ)。`asagao api` (Asana に直に書ける) も対象外であること (`asagao api --help` には段 3 で書いた。必須のときに断るかは、別の Issue で決める)

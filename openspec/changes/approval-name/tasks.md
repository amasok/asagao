# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分ける (段ごとに担当を替える)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 記録・書く道・読む道 (design.md 2〜4・8 章)

- [ ] 1.1 `internal/domain/approval`: 新しい `name.go` に `ValidName` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)・`ErrBadName`。`approval.go` の `Decision` に `Name`。`internal/tuictl/tuictl.go` の `ValidName` は `approval.ValidName` を呼ぶ (TUI の `--name` も記号で始まる名前を断るようになる。`docs/tui.md` を直す)
- [ ] 1.2 `internal/store/schema.go`: 移行 (`approvals.name`)。番号はリーダーに確かめる
- [ ] 1.3 `internal/store/approvals.go`: `createApprovalTx` で `name` を確かめて INSERT、`queueOp` (`by != d.By` の横) と `checkOpen` で名前も比べる
- [ ] 1.4 `internal/store/approvals_view.go`: `listApprovals`・`GetApproval` で `name` を読み、`ValidName` に合わなければ `""`
- [ ] 1.5 `internal/readmodel/approval.go`: `ApprovalItem.Name` (`json:"name"`、いつも出す)、1 件 (`ApprovalShow` の承認) に `Name`
- [ ] 1.6 `internal/app/approvals.go`: `DecideApproval` に `name`、`ApprovalCall.Name`。`approvals_decide.go`・`approvals_read.go` の `List`・`ListView` に名前の絞り
- [ ] 1.7 `internal/mcpserver`: `cli/mcp.go` の `--name` と `ASAGAO_APPROVAL_NAME` を `Server` に。`schema.go` の `addTool` で引数の `approval_name` を読んで確かめ、`audit.go` の `auditCall` に渡す (起動の名前より勝つ)。`remoteWriteTools` の道具の入力の型と `batch.go` の全体の入力に `ApprovalName` (読む道具の共有の型には出さない)。`allow.go` の `updateTaskAlways` に `approval_name`。答えは `approval.go` の `markAwaiting` で `ApprovalID` の横に `approval_name`。`approvals.go` の `listApprovals` に `name`
- [ ] 1.8 `internal/cli`: `root.go` に persistent `--approval-name`、`audit.go` で環境変数と合わせて決める。TUI・web ではフラグだけを断り、環境変数は読まない。形の誤りで止めるのは書き込みのコマンドと `batch run` だけ (ほかは stderr に 1 行)。`approval.go` の答えに `approval_name`。`approval_read.go` の `list` に `--name`、文字の行に `[名前]`
- [ ] 1.9 `internal/cli/agentguide.go`・MCP の instructions: 名前の付け方を 1 行 (確かめていない目印であること)
- [ ] 1.10 文書: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/setup.md` (環境変数) と `docs/en/`
- [ ] 1.11 テスト: design.md 12 章の 1〜6 と、`--allow-write update_task:due_on` で `approval_name` を付けた `update_task` が通ること、`ASAGAO_APPROVAL_NAME` の誤りで `approval list` が止まらず TUI が開けること

## 2. TUI と外から開く (design.md 5・6.1・6.2 章)

- [ ] 2.1 `internal/tuictl/tuictl.go`: `Request` に `Approvals`・`ApprovalName`、`internal/cli/tuisock.go` (`tui.OpenRequest` に移す所)、`internal/tui/arrive.go` の `OpenRequest`・`checkOpen`・`openArrivedApproval`・`arrivalName`
- [ ] 2.2 `internal/tui/approval.go`: 絞りの状態 (`m.apv` に)、始まり (TUI の名前)、`m.apv.items` は全部のまま持ち、見える件 (`visible`) を作る (カーソル・`chosenApprovals`・`chosenToDiscard`・`showApprovalCursor` などは `visible`、`approvalCounts`・結果の知らせ・`approvalIndex` の外から開いた件探しは全部)、`approvalListLines`・`approvalItemLines` に名前、`approvalTabs` の帯、`handleApprovalKey` の `n`、絞りの切り替えで選んだものを外す、`approvalCounts` と状況の行
- [ ] 2.3 `internal/tui`: `n` の選ぶ画面 (今の選ぶ画面の部品を使う)、先に決める承認の断りに名前、全画面と下の中身の見出しに名前。文言は `text_approval.go`
- [ ] 2.4 `internal/cli/open.go`: `--approvals`・`--approval-name` と組み合わせの確かめ
- [ ] 2.5 `internal/mcpserver/open_in_tui.go`: `approvals`・`approval_name`、起動の名前を既定に (`openRequest`)
- [ ] 2.6 文書: `docs/tui.md`・`docs/cli.md` (open)・`docs/mcp.md` (open_in_tui) と `docs/en/`
- [ ] 2.7 テスト: design.md 12 章の 7〜9

## 3. web (design.md 6.3・7 章)

- [ ] 3.1 `internal/webctl/webctl.go`: `ValidPath` に `/n/<名前>`
- [ ] 3.2 `internal/webui/server.go`・`screens.go`: `/n/<名前>` で `index.html`、`getApprovals` の項目に `name`、承認の画面の見出しに名前
- [ ] 3.3 `internal/webui/assets/app.js`・`index.html`・`app.css`: パスから絞りを読む、名前の選び (`/` にも)・帯・「全部を見る」、切り替えで選んだものを外す、`/a/<id>` から戻る先、名前は `textContent`
- [ ] 3.4 `internal/cli/web.go`: `web open --approval-name` (ID と一緒は断る)
- [ ] 3.5 文書: `docs/web.md` と `docs/en/web.md`
- [ ] 3.6 テスト: design.md 12 章の 10
- [ ] 3.7 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-name -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

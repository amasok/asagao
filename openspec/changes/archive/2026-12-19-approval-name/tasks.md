# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分ける (段ごとに担当を替える)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store は `storefile`。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 記録・書く道・読む道 (design.md 2〜4・8 章)

- [x] 1.1 `internal/domain/approval`: 新しい `lane.go` に `ValidLane` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)・`ErrBadLane`。`approval.go` の `Decision` に `Lane`。`internal/tuictl/tuictl.go` の `ValidName` は `approval.ValidLane` を呼ぶ (TUI の `--name` も記号で始まるものを断るようになる)
- [x] 1.2 `internal/store/schema.go`: 移行 (`approvals.lane`)。番号はリーダーに確かめる
- [x] 1.3 `internal/store/approvals.go`: `createApprovalTx` で `lane` を確かめて INSERT、`queueOp` (`by != d.By` の横) と `checkOpen` でレーンも比べる
- [x] 1.4 `internal/store/approvals_view.go`: `listApprovals`・`GetApproval` で `lane` を読み、`ValidLane` に合わなければ `""`
- [x] 1.5 `internal/readmodel/approval.go`: `ApprovalItem.Lane` (`json:"lane"`、いつも出す。1 件 (`ApprovalShow` の承認) は埋め込みで出る)、`ApprovalRecord.Lane`
- [x] 1.6 `internal/app/approvals.go`: `DecideApproval` に `lane`、`ApprovalCall.Lane`。`approvals_decide.go`・`approvals_read.go` の `List`・`ListView` にレーンの絞り
- [x] 1.7 `internal/mcpserver`: `cli/mcp.go` の `--lane` と `ASAGAO_LANE` を `Server` に。`schema.go` の `addTool` で引数の `lane` を読んで確かめ、`audit.go` の `auditCall` に渡す (起動のレーンより勝つ)。`remoteWriteTools` の道具 (`write_batch` を含む) の入力の schema に `addTool` が `lane` を足す (入力の型には足さないので、読む道具の共有の型には出ない)。`allow.go` の `updateTaskAlways` に `lane`。答えは `approval.go` の `markAwaiting` で `ApprovalID` の横に `lane`。`approvals.go` の `listApprovals` に `lane`
- [x] 1.8 `internal/cli`: `root.go` に persistent `--lane`、`audit.go` で環境変数と合わせて決める。TUI・web ではフラグを断り (TUI のレーンにするのは 2.0)、どちらも環境変数は読まない。形の誤りで止めるのは書き込みのコマンドと `batch run` だけ (ほかは stderr に 1 行)。`approval.go` の答えに `lane`。`approval_read.go` の `list` に `--lane`、文字の行に `[レーン]`
- [x] 1.9 `internal/cli/agentguide.go`・MCP の instructions: レーンの付け方を 1 行 (確かめていない目印であること)
- [x] 1.10 文書: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/setup.md` (環境変数) と `docs/en/`
- [x] 1.11 テスト: design.md 12 章の 1〜6 と、`--allow-write update_task:due_on` で `lane` を付けた `update_task` が通ること、`ASAGAO_LANE` の誤りで `approval list` が止まらず TUI が開けること

## 2. TUI と外から開く (design.md 5・6.1・6.2 章)

- [x] 2.0 呼び名をそろえる (9 章の 6、段階 1 から回した): TUI の `asagao --name` を root の persistent `--lane` (段階 1 で足した) に替える (`cli/root.go`・`cli/tuisock.go`、段階 1 の TUI での `--lane` の断りを外す)。`asagao open --name`・`open_in_tui` の `name` を `--lane`・`lane` に、答えの `name`・`chosen_by: "name"`・`ambiguous_name` もそろえる (`tuictl`・`cli/open.go`・`mcpserver/open_in_tui.go`)。別名は残さない。文言の「名前」を「レーン」に。`docs/tui.md`・`docs/cli.md`・`docs/mcp.md`・`docs/features.md` と `docs/en/`
- [x] 2.1 `internal/tuictl/tuictl.go`: `Request` に `Approvals`・`ApprovalsLane`、`internal/cli/tuisock.go` (`tui.OpenRequest` に移す所)、`internal/tui/arrive.go` の `OpenRequest`・`checkOpen`・`openArrivedApproval`・`arrivalName`
- [x] 2.2 `internal/tui/approval.go`: 絞りの状態 (`m.apv` に)、始まり (TUI のレーン)、`m.apv.items` は全部のまま持ち、見える件 (`visible`) を作る (カーソル・`chosenApprovals`・`chosenToDiscard`・`showApprovalCursor` などは `visible`、`approvalCounts`・結果の知らせ・`approvalIndex` の外から開いた件探しは全部)、`approvalListLines`・`approvalItemLines` にレーン、`approvalTabs` の帯、`handleApprovalKey` の `n`、絞りの切り替えで選んだものを外す、`approvalCounts` と状況の行
- [x] 2.3 `internal/tui`: `n` の選ぶ画面 (今の選ぶ画面の部品を使う)、先に決める承認の断りにレーン、全画面と下の中身の見出しにレーン。文言は `text_approval.go`
- [x] 2.4 `internal/cli/open.go`: `--approvals`・`--approvals-lane` と組み合わせの確かめ
- [x] 2.5 `internal/mcpserver/open_in_tui.go`: `approvals`・`approvals_lane`、起動のレーンを既定に (`openRequest`)
- [x] 2.6 文書: `docs/tui.md`・`docs/cli.md` (open)・`docs/mcp.md` (open_in_tui) と `docs/en/`
- [x] 2.7 テスト: design.md 12 章の 7〜9

## 3. web (design.md 6.3・7 章)

- [x] 3.1 `internal/webctl/webctl.go`: `ValidPath` に `/l/<レーン>`
- [x] 3.2 `internal/webui/server.go`・`screens.go`: `/l/<レーン>` で `index.html`、`getApprovals` の項目に `lane`、承認の画面の見出しにレーン
- [x] 3.3 `internal/webui/assets/app.js`・`index.html`・`app.css`: パスから絞りを読む、レーンの選び (`/` にも)・帯・「全部を見る」、切り替えで選んだものを外す、`/a/<id>` から戻る先、レーンは `textContent`
- [x] 3.4 `internal/cli/web.go`: `web open --lane` (ID と一緒は断る)
- [x] 3.5 文書: `docs/web.md` と `docs/en/web.md`
- [x] 3.6 テスト: design.md 12 章の 10
- [x] 3.7 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-name -y`)、触った領域の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

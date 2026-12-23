# タスク

利用者の確認 (APPROVED) の後に実装する。5 段で、1 段 = 1 人の担当 = 1 つの PR。順は 1 → 2 → 3 → 4 → 5。ブランチは `agent-watch-<段>`。

全部の段に共通:

- 読むのは `design.md` と、段に書いた章だけ。
- テストは変えたパッケージの関係するものだけを `go test -race`。store のテストは `storefile`、偽 Asana は `fakeasana`。実際に待たない (時計と待ちを差し替える)。`gofmt`、`go build ./... && go vet ./...`。
- 文言は `i18n` の組で日本語と英語。文書 (`docs/`) は段 5 にまとめる。文書と実装を照合するテストが落ちる表だけは、その段で直す。
- 段ごとにテストとレビューの両方を呼び、レビューにはセキュリティの観点を入れる。
- **段 5 が終わるまでリリースしない** (design.md 6 章)。

## 1. 決まりと store (design.md 3・4 章、design-wait.md 5 章、design-ask.md 1・2・4・6 章)

- [x] 1.1 `internal/domain/agentwatch` (新規): `Watcher`・`Request`・`StateOf`・`RequestStateOf` (期限)・`Default` (だれに渡すか)・上限の定数。`CLAUDE.md` のパッケージの表に 1 行
- [x] 1.2 `internal/store/schema.go`: マイグレーション 51。`internal/store/reset.go` の `ResetUpTo` に `agent_requests`
- [x] 1.3 `internal/store/agentwatch.go` (新規): `PutWatcher`・`BeatWatcher`・`EndWatcher`・`Watchers`、`AddAgentRequest` (`Replaces`・上限・片付け)・`AgentRequest`・`AgentRequests`・`WaitingRequestsFor`・`TakeAgentRequest` (受け取った分の `again` も)・`AnswerAgentRequest`・`ReturnAgentRequest`・`CancelAgentRequest`・`SeeAgentRequest`
- [x] 1.4 `internal/store/agentchat.go`: `AddAgentChatTurn` の中身を `addAgentChatTurnTx` に分ける。新しい会話の `agent` の決まり (design-ask.md 4 章)。`answered_by` の読み書き (`internal/readmodel/agentchat.go` の `AgentChatTurn`・`AgentChatTurnIn`)
- [x] 1.5 `internal/app/agentwatch.go` (新規): ポート `AgentWatchStore`、`AgentRequests` (`Create`・`Take`・`Answer`・`Return`・`Cancel`・`List`)、断る理由の印。`internal/wire` でつなぐ
- [x] 1.6 `internal/archtest`: `AgentRequests.Create` を呼ぶのは `internal/tui` だけ
- [x] 1.7 テスト: design-ask.md 7 章のうち状態・同時・上限・相手の決め方、design-wait.md 6 章のうち見張りの状態、マイグレーションの前後

## 2. 待つ口 (design.md 5 章、design-wait.md)

- [x] 2.1 `internal/app/agentwait.go` (新規): `Activity.Wait`、`cursor` の読み書き、起こす行の決まり。`Query.DeskRev`・`AsanaChangesRev`・`LocalActivity`・`AsanaChanges` を使う
- [x] 2.2 `internal/mcpserver/watch.go` (新規): `wait_for_activity`、サーバーの見張りの id と合図の goroutine、`Server.StopWatching`、同時に 4 つまで。`register.go` の `New` から登録
- [x] 2.3 `internal/mcpserver/toolgroups.go` の `toolGroups`・`groupOrder` に `watch` (この段では `wait_for_activity` だけ)、`allow.go` の `readTools`、`desk.go` の `deskTools` (`projects` に `desk:` を渡せるように)、`instructions.go` の `groupInstructions`。`internal/cli/mcp.go`: `--tools` の説明、`Run` のあとに `StopWatching`
- [x] 2.4 `internal/cli/agentwatch.go` (新規): `asagao agent wait`・`agent list`。Ctrl-C と SIGTERM は `watch.go` と同じ扱い。`root.go` に足す
- [x] 2.5 `toolsize_test.go` に `TestWatchToolBudget` (組で 3,000 字、段落 500 字)。core の数と字数が変わらないこと
- [x] 2.6 テスト: design-wait.md 6 章

## 3. 受け取る・答える (design.md 4.3〜4.6、design-ask.md 3・4 章)

- [x] 3.1 `internal/app/ask.go`: `AskForWatcher`、`askScopeOf` で `marked` を通す、`AskInput` に文章とやりとりの上限と `Redact` (`MaxAskText` を直に使う `ask_marked.go`・`ask_project.go` も)。`askPreface`・`askLang`・`askProposals`・`askHistory`。`text_ask.go` の文
- [x] 3.2 `internal/app/agentwatch.go` の `Take` に、文章を作ってから受け取る順を入れる
- [x] 3.3 `internal/mcpserver/watch.go`: `take_agent_request`・`answer_agent_request` (`--read-only` では登録しない)。`allow.go` の `writeTools`、組の表。見張りの `takes`
- [x] 3.4 `internal/cli/agentwatch.go`: `agent take`・`agent answer` (`--file`・`--return`)、`agent take --again`。`get_agent_chat`・`chat show --json` に `answered_by`
- [x] 3.5 テスト: design-ask.md 7 章の残り、`--allow-write` と `--pull-only` と承認必須、見張りの id が、`agent wait` の自分の分のほかは出力・エラー・記録のどこにも出ないこと

## 4. TUI: 頼む・待つ・読む (design-tui.md、design-tui-answer.md の 4・7・8・9 章)

- [x] 4.1 `internal/tui/askwatch.go` (新規): 見張りと頼みごとの読み取り (`updateDesk` の `deskTickMsg` から)、頼みごとを作る (`fetchToAsk` のあと)、待つ画面とそのキー、結果で会話の画面に替える
- [x] 4.2 `internal/tui/askverbs.go`: `askWindow` に相手、`openAskWindow` (`[agent]` が無くても見張りがいれば開く)、`askRows` の `t`、`chooseAskRow`、`renderAskWindow` の下の行。相手を選ぶ `picker` (`pickers.go`)。`ask.go` の `startAsk` を相手で分ける
- [x] 4.3 `internal/tui/view.go` の `renderHeader` と `verbhints.go` の `narrowHeader`: `◉ 見張り N`・`答え N`
- [x] 4.4 `internal/tui/talkverbs.go` の `turnMeta`: 回ごとの `answered_by`。`screenkeys.go` に `screenAskWait`、`text_askverbs.go`、ヘルプと印の表
- [x] 4.5 テスト: design-tui-answer.md 9 章のうち段 4 の画面。描いた画面と設計の絵を 80 桁と 120 桁で照合し、違いと理由を PR に載せる

## 5. TUI: 見失わない・文書 (design-tui-answer.md の 5・6 章、design.md 7 章)

- [ ] 5.1 `internal/tui/chatlist.go`・`chatlistverbs.go`: 見張りの行、頼みごとの行、状態の列、`enter` と `d`
- [ ] 5.2 `internal/tui/detailverbs.go`: 詳細の 1 行。下の行の知らせ (`askwatch.go`)、見た印
- [ ] 5.3 文書: design.md 7 章と `docs/en/`。`internal/cli/agentguide.go`。`docs/images/tui-ask.png` (`scripts/demodata` に見張りを足す)
- [ ] 5.4 テスト: design-tui-answer.md 9 章の残り、2 つの TUI、開き直し
- [ ] 5.5 archive (`OPENSPEC_TELEMETRY=0 openspec archive agent-watch -y`)、`agent-watch`・`ask-agent`・`agent-support` の `## Purpose`、`npm run spec:index` を、実装とは別のコミットにする

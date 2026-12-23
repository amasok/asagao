# 開いているエージェントが、頼みごとと書き込みを待てるようにする (`agent-watch`)

使い勝手が変わる変更。Issue #361。

## なぜ

- エージェントが新しい動きを待つ手段は、CLI の `asagao watch --jsonl` を外で動かしておく形だけ。MCP には待つ道具が無く、`list_local_activity`・`list_task_changes` を何度も読むしかない。
- TUI の `@` は、`[agent]` のコマンドを毎回新しく起動する。もう開いていて経緯を知っているエージェントには頼めない。
- 見張っているエージェントがいるかどうかが、TUI から分からない。

## 何を変えるか

1. **待つ口** (design-wait.md): MCP の新しい組 `watch` に `wait_for_activity`。利用者のローカルの書き込み・承認の結果・Asana の変更・自分あての頼みごとの、どれかが来るまで待って返す。CLI は `asagao agent wait`。
2. **見張り中の表示** (design-wait.md 5 章、design-tui.md・design-tui-answer.md): 待っているエージェントの名前・レーン・いつからかを、ヘッダー・`@` の窓・会話の一覧に出す。CLI は `asagao agent list`。
3. **頼みごと** (design-ask.md): `@` の質問を、選んだ見張りに渡す。見張りは `take_agent_request` で受け取り、`answer_agent_request` で答えるか戻す。答えは今の会話に 1 回として残る。見張りがいなければ、今までどおり `[agent]` のコマンドを使う。
4. **store** (design.md 3 章): マイグレーション 51 で表を 2 つ、会話の回に列を 1 つ足す。
5. **文書**: `docs/agents.md`・`mcp.md`・`cli.md`・`local.md`・`tui.md` と `docs/en/`。

## 変えないこと

- 承認 (`[write] approval`)・確認の札 (`require_confirm`)・`--allow-write` の決まり。頼みごとは、どの承認の代わりにもならない。
- `asagao watch` の動きと出力。`list_local_activity`・`list_task_changes` の形。
- `[agent]` のコマンドと共有フォルダの動き。見張りがいないときの `@` の動き (窓に 1 行増えるだけ)。
- 既定の `asagao mcp` が出す道具 (core の 27 個) と、その説明の字数。
- `classic` のキーの画面。頼む相手は `[agent]` だけのまま。

## やらないこと

- CLI や MCP から頼みごとを作ること。頼めるのは TUI の利用者だけ (design.md 4.2)。
- 「だれでもよい」あての頼みごとと、戻された・答えの来ない頼みごとを、asagao がほかのエージェントに自動で回すこと (同じ作業が二重に行われるため)。
- エージェントどうしの頼みごと、途中経過の表示、1 つの頼みごとへの追加の一言 (続きは次の回で聞く)。
- 待つ道具が自分で Asana と同期すること。
- web の画面に出すこと、OS の通知。
- `asagao watch` を「見張り中」に数えること (だれのためのスクリプトか分からず、頼みごとも受け取れない)。
- 残っているエージェントのプロセスを起こす・止めること。

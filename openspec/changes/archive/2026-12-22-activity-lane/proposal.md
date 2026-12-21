# ローカルの動きの行に、書いた入り口の lane を載せる (Issue #315)

振る舞いを足す変更。`desk_activity` に列を 1 つ足す移行 (45) を 1 つ含む。

## なぜ

- lane は承認待ち (`approvals.lane`) にだけ付いている。`asagao --lane prj-a` で起こした TUI からローカルの会話に書いても、`watch --jsonl` と `local activity --json` の行は `by: "tui"` だけで、どの作業場 (lane) の書き込みかが分からない。
- 外の見回り (hub) は「この行には、どの作業場のエージェントが答えるか」を決めたい。今はタスクのプロジェクトの gid から推し量るしかなく、1 つのプロジェクトを 2 つの作業場で使うと決められない。

## 何を変えるか

- **記録** (design.md 3 章): `desk_activity` に `lane` の列を足す (移行 45)。書いたときの lane をその行に残す。前からある行は lane なし (`''`)。
- **書く道** (design.md 4 章): TUI (`--lane`)・MCP (`asagao mcp --lane` / `ASAGAO_LANE`、道具の引数 `lane` があればそれ)・CLI (`--lane` / `ASAGAO_LANE`) の書き込みの行に、その入り口の lane を付ける。承認の行 (`approval_*`) は、その承認待ちに付いていた lane にする (承認した TUI の lane ではない)。asagao が自分でする書き込み (`by: "system"`、送ったあとの後始末) には付けない。
- **読む道** (design.md 5 章): `local activity --json`・MCP の `list_local_activity`・`watch --jsonl` の local の行に `lane` を出す。lane が無い行には欄を出さない。
- **文書**: `docs/local.md`・`docs/agents.md`・`docs/mcp.md` と `docs/en/`、`list_local_activity` の説明。

## 変えないこと

- lane の形 (`approval.ValidLane`) と、各入り口での lane の決め方 (Issue #303)。
- `by` の決め方と、承認の流れ。lane は見回りが振り分けるための目印で、書けるかどうかには効かない。
- Asana 側の行 (`watch --source asana`、`asana_changes`、`list_task_changes`) には lane を付けない。
- TUI の「⌂ ローカルの動き」と `local activity` の文字の行 (lane は出さない)。

## やらないこと

- lane で絞る引数 (`watch --lane`・`local activity --lane`・`list_local_activity` の `lane`)。要るようになったら別の Issue にする。
- 前からある行に、あとから lane を付けること。
- lane を書き手の証しにすること (確かめていない目印のまま。design.md 7 章)。

# 新しい出来事を JSONL で流し続ける `asagao watch` (Issue #279)

振る舞いを足す変更。段 1 はスキーマの移行が無い。段 2 は表を 1 つと `tasks` の列を 2 つ足す移行を含む。

## なぜ

- #278 の窓口の使い方では、外の見回りのプロセスが新着をファイルに足し、エージェントは `tail -F` で待つ。今は `asagao local activity --after` をシェルの繰り返しで呼ぶしかなく (#278 の 1 つ目の回答の例)、続きの番号の保存・`has_more` の読み続け・`gap` の扱いを、使う人が毎回書くことになる。
- 自分の Asana のタスクが変わったことは、今はどこにも記録していない。`task list --modified-within` で差を取るしかない。
- 取り込むだけの同期 (#272) は、取り込みの間ずっと送信の錠を持つ (`internal/sync/sync.go` の `run`)。`watch` が N 分ごとに取り込むと、そのたびに利用者の送信が後回しになる (リリース前のセキュリティレビューの low)。
- 送ったあとに取りやめになった書き込み (種類の付け替えが断られた、など) は、承認待ち・送信の結果・`outbox discarded` には残るが、見張る側には届かない。

## 何を変えるか

- **段 1: ローカルの分** (design.md 2〜5 章)
  - CLI `asagao watch [--jsonl] [--after <seq>] [--state <file>] [--interval <dur>] [--once]` を足す。ローカルの動き (#267 の `seq`) を続きから読み、新しい出来事を古い順に 1 行ずつ標準出力に出し、そのまま待ち続ける。
  - 待ち方は TUI と同じで、`desk_meta.rev` を 2 秒ごとに読み、変わったときだけ中身を読む。Asana にはつながない。
  - 1 行は `source`・`seq`・`at`・`op`・対象の gid・`by` だけ。本文と名前は出さない。
  - `--state <file>` は、出し終えた続きの番号をファイルに残し、次の起動はそこから読む (少なくとも 1 回。重なりは `source` と `seq` で除ける)。
- **段 2: Asana の分** (design-asana.md)
  - 同期の取り込みで、自分のタスク (担当が自分。前か後のどちらか) が変わったら、表 `asana_changes` (移行で足す) に 1 行残す。`watch` はそれを `source: "asana"`・`op: "task_changed"` などの行として流す。
  - Asana への書き込みが送ったあとに取りやめになったら、同じ表に `op: "write_dropped"` として残して流す (決めること 3)。
  - 自分が送ったコメントで `task_changed` が跳ね返らないよう、送ったタスクに手元の時刻を残す。
  - `watch --sync <dur>` (5 分以上) で、取り込むだけの同期を回す。
  - 取り込むだけの同期の錠は、見直した結果、今のまま (送信の錠を持つ) とし、送信が遅れうることを文書に書く。錠を分ける案は、並んだ送信の結果を古い版で戻す所が多く、守りが大きい (design-asana.md 5 章、決めること 2)。
  - 記録を外から読む CLI `asagao task changes` と MCP `list_task_changes` を足す (決めること 4。TUI・CLI・MCP をそろえる)。
- **文書**: `docs/cli.md`・`docs/local.md`・`docs/agents.md`・`docs/sync.md`・`docs/mcp.md` と英語版。

## 変えないこと

- `desk_activity` の表・残す行の数・`asagao local activity`・`list_local_activity` の形。
- TUI の振る舞いと、同期の錠。
- 本文・名前を出さないこと。Asana から来た文字列は行に入れない (gid と、決まった言葉だけ)。

## やらないこと

- MCP の「待つ」道具 (エージェントのターンを使って待つことになる。#278 の回答のとおり、`tail -F` のほうが安い)。
- 書き手や操作で絞る引数 (`jq` の `select` で絞る)。`--source` だけは足す (段 2)。
- Asana の Events API の `user` (誰が変えたか) を行に入れること。`modified_since` の取り込みでは分からないため、Asana の行に `by` は無い。
- 自分がフォロワーのタスク・同期しているプロジェクトの全部のタスク (決めること 1)。

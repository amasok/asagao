# Asana のタスクを、Asana に送らずにローカルのプロジェクトにも並べる (Issue #313)

振る舞いを足す変更。スキーマの移行が 1 つある (`desk_links` の表)。

## なぜ

- 要望者は、仕事のまとまりごとにローカルのプロジェクト「<prj> 窓口」を作り、TUI で開いている (`asagao --lane <prj> --project <desk:…>`)。
- そこに、その仕事に関係する Asana のタスク・マイルストーン (Asana の複数のプロジェクトにまたがる) も並べたい。
- 今できるのは、写す (`copy_to_local`。別のタスクになり、元と同期しない)・移す (Asana から消える)・`update_task` の `add_projects` (Asana に送られる) だけで、どれも「Asana 側はそのまま、手元の窓口にも並べる」にならない。
- 逆の向き (ローカルのタスクを Asana のプロジェクトに置く、Asana のタスクにローカルのサブタスクを付ける) はできる。

## 何を変えるか

- **参照** (design.md 2 章): キャッシュにある Asana のタスクを、ローカルのプロジェクト (とそのセクション) に「参照」として並べる。中身は Asana のキャッシュをそのまま見せ、Asana には何も送らず、Asana 側の所属も変えない。同じタスクを複数のローカルのプロジェクトに並べられる。表は `desk_links` (移行 1 つ)。
- **入り口** (design.md 3 章): CLI の `task link <gid> --project <desk:…> [--section <desk:…>]`・`task unlink <gid> --project <desk:…>`、MCP の `update_task` の `add_local_projects`・`remove_local_projects`、TUI の `~` の「⌂ ローカルのプロジェクトに並べる」と、参照の行の `space Z`「参照を外す」。
- **読む** (design.md 4 章): `task list --project <desk:…>`・`list_tasks` は、ローカルのタスクのあとに参照した Asana のタスクを `linked: true` 付きで返す。`where` で分けられる (`local`: ローカルのタスクだけ、`asana`: 参照だけ、既定は両方)。`get_task`・`task show` に、そのタスクを並べたローカルのプロジェクト (`local_projects`)。
- **編集** (design.md 5 章): 参照の行での操作 (完了・期日・名前・コメントなど) は元の Asana のタスクに効く (今の Asana のタスクの書き込みと同じ。承認が要る設定なら承認待ちに積む)。セクションを移す・外すは手元だけで、Asana に何も送らない。
- **元が消えた・見えないとき** (design.md 6 章): 参照は外さず、最後に見た名前で薄い字に残す。外すのは利用者。
- **キャッシュを新しく保つ** (design.md 7 章): 参照したタスクのプロジェクトも「同期するプロジェクト」に入れる。
- **ほかの機能** (design.md 8 章): ローカルのプロジェクトを上げる・消す・戻す・アーカイブ、名前付きビューの `where`、`project ask` の材料、ローカルの動き、書き出し、`hook allow-local-only`。
- **TUI** (design.md 9 章): 参照の行の印 `⇢`、詳細の「⌂ ローカルのプロジェクト」の行。
- **文書**: `docs/local.md`・`docs/cli.md`・`docs/mcp.md`・`docs/tui.md`・`docs/features.md`・`docs/sync.md` と英語版。

## 変えないこと

- Asana のタスクへの書き込みの流れ (outbox・承認・`--allow-write`・`--pull-only`)。参照の行からの書き込みも、gid が Asana のものなので今と同じ道を通る。
- 写す・移す・`add_projects`。
- ローカルのタスク (`desk:`) の置き場所の決まり。ローカルのタスクは今までどおり 1 つのプロジェクトにだけ置く (参照は Asana のタスクだけ)。

## やらないこと

- 参照の並び替え (セクションの中は並べた順)。要るなら別の Issue。
- 参照した Asana のタスクの変更をローカルの動き (`local activity`) に出すこと。Asana の変更は `task changes --project` で読む。
- GitHub の Item (`gh:`) と、まだ送っていない Asana のタスク (`local:…`) の参照。

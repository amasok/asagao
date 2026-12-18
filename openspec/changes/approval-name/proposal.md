# 承認待ちを、依頼のときに付けた name で絞って開く (Issue #303)

振る舞いを足す変更。`approvals` に列を 1 つ足す移行を 1 つ含む。

## なぜ

- いくつかのプロジェクトのエージェントが同時に承認を頼むと、承認待ちの一覧 (TUI の `!`・asagao web) に全部が混ざって出る。外から開いても (`asagao open --approval`・`open_in_tui`・`asagao web open`)、どのプロジェクトの依頼か分かりにくい。
- 書き手の名前 `mcp:<clientInfo.name>` は、Claude Code ならどのセッションも `claude-code` なので分けられない。
- TUI には、プロジェクトごとに付ける名前 `asagao --name <名前>` がもうある (Issue #297)。yugao の `yugao tui --name` も同じ形。同じ名前を承認の依頼に付ければ、「そのプロジェクトの TUI でそのプロジェクトの承認を見る」ができる。

## 何を変えるか

- **承認に名前を持たせる** (design.md 3 章): `approvals` に `name` の列を足す (移行)。名前は TUI の `--name` と同じ形 (英数字と `-`・`_`・`.` の 1〜64 文字、大文字と小文字は別)。積むときに決まり、あとから変わらない。
- **名前を付ける道** (design.md 2 章): MCP は起動の `asagao mcp --name <名前>` を既定にし、承認待ちに積みうる道具 (`write_batch` を含む) の引数 `approval_name` で 1 回ごとに上書きできる。CLI は全体のフラグ `--approval-name` と環境変数 `ASAGAO_APPROVAL_NAME`。形の違う名前は断り、何も積まない。
- **読む道に出す** (design.md 4 章): `approval list|show --json`・`list_approvals`・`get_approval` の項目に `name`、積んだ答えに `approval_name`。`approval list --name`・`list_approvals` の `name` で絞れる。
- **TUI で絞る** (design.md 5 章): 承認待ちの段に名前の絞りを足す。名前を付けた TUI は自分の名前で、名前の無い TUI は全部で始まり、`n` で切り替える。絞っていることと、隠れた件の数を段の見出しに出す。
- **外から絞って開く** (design.md 6 章): `asagao open --approvals [--approval-name <名前>]`、`open_in_tui` の `approvals`・`approval_name`、`asagao web open --approval-name <名前>` (`/n/<名前>`)。
- **web で絞る** (design.md 7 章): 一覧のページ `/n/<名前>` で絞り、帯で絞っていることと「全部を見る」を出す。
- **文書**: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/web.md` と `docs/en/`、`asagao agent-guide`。

## 変えないこと

- 承認の流れ (積む・承認する・書き換える・送る・捨てる)、指紋と署名、承認の守り。名前は絞り込みの目印だけで、承認できるかどうか・何を送るかに効かない。
- `asagao open --name`・`open_in_tui` の `name` (TUI を選ぶ名前) の意味と選び方。
- 名前の無い承認 (今まで積んだものを含む) の扱い。名前は後から付かない。
- 状況の行の数 (`⏳ 承認待ち N`) は、いつも全部の数。

## やらないこと

- 承認の結果の出来事 (`watch --jsonl` の `approval_*`) に名前を載せること (エージェントは `approval_id` で待てる)。
- 名前を `.asana.json` やフォルダから自動で決めること。
- `asagao mcp --name` で `open_in_tui` の渡す先の TUI を変えること (design.md 9 章の「決めること」6)。
- 名前を承認の後から書き換えること。

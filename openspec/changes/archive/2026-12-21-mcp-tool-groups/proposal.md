# MCP の道具を組に分け、既定では基本の組だけを出す (Issue #314)

振る舞いを変える変更 (既定で出す道具が 72 個から 27 個に減る)。SQLite のスキーマの移行はない。設定を 1 つ足す (`[mcp] tools`)。決めること 1〜4 は、依頼者のおすすめどおりにユーザーが決めた (12/21): 既定は core だけ、出していない道具は断る、フラグと config.toml の両方、まとめるのは get_project_brief だけ。承認必須のときに断る道具を外すことと、説明を短くすることも、おすすめどおり入れる。v0.15.0 に #313 (local-link) と一緒に出す。

## なぜ

- エージェントは、道具の一覧を読むだけでトークンを使う。今は 72 個、説明 3.7 万字・入力スキーマ 5.5 万字、instructions 8,550 字 (承認必須・`--tool-prefix asagao_` のとき。Issue 本文の表)。instructions は毎ターン払い、クライアントによっては先頭だけ残して切られる。
- 依頼者の 1 か月の会話の記録で、エージェントが呼んだのは 14 個。手順書で使うものを足しても 25 個ほど。
- 今ある絞り込み (`--read-only`・`--allow-write`・`--pull-only`) は、書き込みの許可の仕組みで、読み取りの道具や、使わない組の道具を減らせない。承認必須のときは、どの引数でも断られる道具まで一覧に残る。

## 何を変えるか

- **組** (design.md 1 章): すべての道具を 14 の組 (core・project・local・template・time・tag・view・agent_chat・inbox・attachment・comment_edit・github・outbox・goal) のどれか 1 つに入れる。表は `internal/mcpserver/toolgroups.go` の 1 か所に置き、登録した道具が表に無いとテストが落ちる。
- **選び方** (design.md 2 章): `asagao mcp --tools core,time` (くり返しても、`,` でつないでもよい) と、config.toml の `[mcp] tools = ["core", "time"]`。両方あればフラグだけを使う。どちらも無ければ `core` だけ。`all` で今と同じ全部。組の名前のほかに、道具の名前 1 つずつも書ける (`--tools core,list_tags`)。知らない名前は起動しない (終了コード 1)。
- **断る** (design.md 3 章): 出していない道具を名前で呼ばれたら、何もせずに断る (`--allow-write` と同じ)。断りの文で、その道具の組と、利用者に `--tools` か `[mcp] tools` で足してもらえることを伝える。今の断り (`--pull-only`・承認・`--allow-write`) が当たるものは今の文のまま。`--allow-write` に書いた道具は、組によらず一覧に出す。
- **承認必須のとき** (design.md 4 章): 承認必須で起動したサーバーは、どの引数でも断られる道具 (resolve_outbox・create_task_from_template・create_project_from_template・duplicate_project) を一覧から外し、名前で呼ばれたら今と同じ理由で断る (`--pull-only` と同じ扱い)。
- **まとめる** (design.md 3.4): get_project_brief を無くし、get_project の `brief` に `state` を足す。呼ばれたら get_project を案内して断る。unlink_pull_request と set_parent は残し、組 (github・project) で隠すだけにする。
- **文を短くする** (design-text.md 3・4 章): instructions を、どの組でも言う部分と、組ごとの段落に分け、出している組の段落だけを言う。道具の説明と重なる文を削る。list_tasks と search_tasks で重なる文 (filterListsNote・GitHub Projects の説明) は list_tasks だけに置く。目安: 既定の instructions は 4,500 字以下 (今 7,135 字)、既定の一覧の説明とスキーマの合計は 47,000 字以下 (今の core 27 個で 53,242 字)。大きい 5 個にも上限 (design-text.md 2 章)。
- **測る** (design-text.md 5 章): 既定の起動の instructions と一覧の字数に上限を置くテスト (`TestToolListBudget`)。`-v` で道具ごとの字数の表を出す。
- **文書** (design.md 5 章): `docs/mcp.md` に「道具の組 (`--tools`)」の節 (組の表)、`docs/setup.md`・`docs/agents.md` の登録の例、英語版、`asagao mcp --help`。リリースノートに、アップグレードで消える道具と出し方を書く。

## 変えないこと

- 各道具の引数と返り値 (get_project の `brief.state` を足すことと、get_project_brief を無くすことを除く)。
- `--read-only`・`--allow-write`・`--pull-only`・`--require-confirm`・`--require-approval`・`--tool-prefix` の意味。組はこれらと重ねがけ (どれかが外せば出ない)。
- `write_batch` の 5 つの書き込み (create_task・update_task・move_task・set_parent・add_comment)。組は一覧を減らす仕組みで、書き込みの許可ではない。許可は `--allow-write` が決める (design.md 3.3)。
- `asagao hook allow-local-only` の判定。出していない道具はサーバーが断るので、フックは今のまま (design.md 3.5)。
- プロンプト (standup など) は core の道具だけを使うので、そのまま出す。
- TUI と CLI。

## やらないこと

- unlink_pull_request を link_pull_request の `remove` に、set_parent を update_task の `parent` に寄せること (Issue の提案 4 の残り。決めること 4 で見送り)。
- 起動した後に組を変えること (`tools/list_changed`)。エージェントが自分で出す道具を増やす口は作らない。
- 名前の決まったプロファイル (minimal・full など)。
- 道具ごとの呼ばれた回数の記録。

## 影響

- 既定で一覧に出る道具が 72 → 27 個 (引数なしの起動で、説明とスキーマは 8.8 万字 → 4.7 万字以下、instructions は 7,135 → 4,500 字以下)。
- アップグレードした利用者のエージェントは、core 以外の道具 (save_view・list_time_entries・create_section など) を使えなくなる。呼ぶと、組の名前と足し方が返る。リリースノートの「変わったこと」の先頭に書き、`--tools all` で元に戻せることを書く。
- `--allow-write` に書いた書き込みの道具は、組によらず一覧に出す。今 `--allow-write` で core 以外の道具を許している利用者は、そのまま使える。
- #313 (local-link) の後に取り込む。#313 が足す引数 (update_task の `add_local_projects`・`remove_local_projects`、send_to_asana の `include_links`) は core の道具の中なので、組の表は変わらない。字数の上限は #313 を取り込んだ後で測る。

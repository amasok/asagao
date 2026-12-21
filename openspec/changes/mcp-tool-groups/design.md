# 設計: MCP の道具の組 (Issue #314)

文を短くすることと字数の測り方は design-text.md に分ける。

## 1. 組

### 1.1 表

`internal/mcpserver/toolgroups.go` (新) に、道具の内側の名前 (接頭辞なし) → 組の表 `toolGroups` と、組の並び `groupOrder` を置く。道具はちょうど 1 つの組に入る。

| 組 | 既定 | 道具 | 数 |
|---|---|---|---|
| core | 出す | list_tasks, search_tasks, get_task, list_projects, get_project, list_users, sync, sync_status, get_context, get_attachment, list_local_activity, list_task_changes, create_task, update_task, move_task, add_comment, add_local_comment, get_local_thread, send_comment_to_asana, send_to_asana, write_batch, delete_task, list_approvals, get_approval, open_in_tui, link_pull_request, list_pull_request_links | 27 |
| project | | create_project, update_project, update_project_custom_fields, update_project_brief, create_status_update, duplicate_project, duplicate_task, create_section, rename_section, move_section, delete_section, set_parent | 12 |
| local | | copy_to_local, delete_local_project | 2 |
| template | | list_project_templates, list_task_templates, create_task_from_template, create_project_from_template | 4 |
| time | | list_time_entries, add_time_entry, update_time_entry, delete_time_entry | 4 |
| tag | | list_tags, update_tag, delete_tag | 3 |
| view | | list_views, save_view, delete_view, list_saved_searches, run_saved_search, list_my_sections | 6 |
| agent_chat | | list_agent_chats, get_agent_chat, apply_agent_chat_proposals | 3 |
| inbox | | list_inbox, mark_notifications | 2 |
| attachment | | upload_attachment, delete_attachment | 2 |
| comment_edit | | update_comment, delete_comment | 2 |
| github | | send_to_github, get_pull_request_reviews, unlink_pull_request | 3 |
| outbox | | resolve_outbox | 1 |
| goal | | list_goals, get_goal, list_portfolios, get_portfolio | 4 |

- Issue の表との違い: get_project_brief は無くす (3.4)。Issue の表に無かった 6 個を足す。set_parent は project (タスクの組み立て)、unlink_pull_request は github (付けた組を外すのは人の片付け)、ゴールとポートフォリオの 4 個は新しい組 goal (プランで出る道具。依頼者の環境では出ていなかったので表に無かった)。
- time と goal の道具は、今と同じくプランが出すときだけ登録する。組に入れても、プランが出さなければ出ない。

### 1.2 表を正しく保つテスト

`toolgroups_test.go`:

- 登録できる道具を全部登録したサーバー (書ける・プランで出るものも出す偽の環境・`--tools all`) の一覧の名前の集まりが、`toolGroups` のキーの集まりと等しい。新しい道具を足して組を決めないと落ちる (失敗の文に「toolgroups.go の toolGroups に組を書く」)。
- `toolGroups` の値は、すべて `groupOrder` にある。
- core の数は 27 (増やすときはテストを直す: 既定の一覧が増えることを、変更の中で決めたことにする)。
- 組の名前と道具の名前は重ならない (2.1 で同じ口で受けるため)。

## 2. 選び方

### 2.1 書き方

- フラグ: `asagao mcp --tools core,time` (`StringArrayVar`、くり返しても `,` でつないでもよい。前後の空白は捨てる)。
- 設定: config.toml の `[mcp] tools = ["core", "time"]` (`settings.MCPConfig.Tools []string`)。
- 値は、組の名前・道具の内側の名前・`all` のどれか。集まりは、書いた組の道具と、書いた道具の和。`core` は自動では入らない (読むだけの道具に絞る使い方もあるため)。core を書かずに起動したら、標準エラーに 1 行「core の組を出していません」と書く (止めない)。
- 決め方: フラグが 1 つでもあればフラグだけ。無ければ設定。設定に `tools` が無ければ `["core"]`。設定の `tools = []` (空) は誤り (何も出さないサーバーは使えない)。
- `ParseToolSet(values []string) (*ToolSet, error)` (mcpserver) が形を確かめ、`Server.Tools *ToolSet` に渡す。nil は core だけと同じ (テストと、Server を直に作る呼び手のため)。

### 2.2 起動しないとき (終了コード 1、`--json` のエラーの形は今の `asagao mcp` と同じ)

| 場合 | 文 (日本語) |
|---|---|
| 知らない名前 | `--tools の "tme" を知りません。組: core, project, …, goal。all で全部` |
| 空の値・空の設定 | `--tools に組の名前を書いてください` (設定のときは `[mcp] tools が空です`) |
| `--tool-prefix` の付いた名前 (`asagao_list_tags`) | `--tools には接頭辞を付けない名前を書きます: list_tags` (`allowWritePrefixed` と同じ) |
| 無くした名前 (`get_project_brief`) | `get_project_brief は get_project にまとめました (brief)` |
| `--allow-write` の道具が出ていない (3.2) | `--allow-write の "save_view" は出していない組 view の道具です。--tools に view を足してください` |

`--read-only` と一緒に書き込みの道具の名前を書いても、誤りにはしない (`--read-only` が外す。組の中に読み書きが混ざるため)。

### 2.3 エージェントが変えられないこと

- `--tools` は起動の引数なので、`-s user` (利用者の設定) で登録すればエージェントは変えられない (`--allow-write` と同じ)。
- config.toml はエージェントが書けるファイルのこともある。そのため、断りの文は「利用者に頼む」と書き、エージェントが自分で設定を直すようには言わない (3.1)。`docs/mcp.md` に、境目にしたいならフラグで `-s user` に登録することを書く。
- 起動した後に組を変える道具・引数は作らない。

### 2.4 画面 (CLI) のモック

```
$ asagao mcp --tools core,tme
Error: --tools の "tme" を知りません。組: core, project, local, template, time, tag, view, agent_chat, inbox, attachment, comment_edit, github, outbox, goal。all で全部
$ asagao mcp --tools time
asagao mcp: core の組を出していません (list_tasks・update_task などが無いサーバーです)
```

`asagao mcp --help` (英語、`Long` に足す段落):

```
By default only the core tools are listed (27: reading and writing tasks, comments, the local
thread, approvals, pull request links). --tools (or [mcp] tools in config.toml) picks the groups:
  claude mcp add -s user asana -- asagao mcp --tools core,time,view
Groups: core, project, local, template, time, tag, view, agent_chat, inbox, attachment,
comment_edit, github, outbox, goal; a tool's name adds that tool; all lists every tool.
A tool not listed is refused when called. --tools replaces [mcp] tools.
```

## 3. 外すことと断ること

### 3.1 出していない道具を呼ばれたら

- `New` の最後で、出していない組の道具を `srv.RemoveTools` で外す (`--allow-write`・`--pull-only` と同じ場所)。
- `receive` の中で、`refusePullOnly`・`refuseNotAllowed` より前に `refuseNotListed` を呼ぶ。`toolGroups` にあって出していない道具なら、ハンドラを呼ばずに `IsError: true` の結果を返す。`--read-only` で外れた書き込みの道具は今のまま (SDK の知らない道具)。
- 返す文 (`ToolNotListedError`、`readmodel.ErrToolNotListed`、`RefusalCode` は `tool_not_listed`。日英の組):
  - en: `save_view is not on this server: its group "view" is not enabled. Nothing was done. If the user needs it, ask the user to add "view" to asagao mcp --tools (or [mcp] tools in config.toml) and restart the server; do not change the settings yourself.`
  - ja: `save_view はこのサーバーにありません (組 "view" を出していません)。何もしていません。必要なら、asagao mcp --tools (か config.toml の [mcp] tools) に "view" を足してサーバーを起動し直すよう、利用者に頼んでください。設定を自分で変えないでください。`
  - 道具の名前は `--tool-prefix` の見える名前で書く (今の断りと同じく `ToolPrefix.Text` を通す)。
- 書き込みの道具なら、今の `refuseNotAllowed` と同じく書き込みの記録 (`auditCall`・`auditDone`) に refused の行を書く。読み取りの道具は書かない。
- 無くした名前 (get_project_brief) は `retiredTools` (名前 → 代わりの案内) で同じ口から断る: `get_project_brief was merged into get_project: read its brief (brief.state, brief.title, brief.markdown).`

### 3.2 ほかの絞り込みと重ねる

出る条件は「どれも外さない」こと。断りの文は先に当たったもの。

| 仕組み | 外すもの | 呼ばれたとき | 当たる順 |
|---|---|---|---|
| `--read-only` | 書き込みの道具 | SDK の知らない道具 (今のまま) | 0 (登録しない) |
| 組 (`--tools`) | 出していない組の道具 | `tool_not_listed` | 1 |
| 承認必須 (4 章) | どの引数でも断られる 4 個 | 今の承認の断り | 2 |
| `--pull-only` | Asana にすぐ書く 3 個 | `pull_only` (今のまま) | 3 |
| `--allow-write` | 許していない書き込み | 許していない (今のまま) | 4 |

- `--allow-write` に、出していない組の書き込みの道具 (`update_task:…` も含む。組は道具の単位) を書いたら起動しない (2.2)。`CheckPullOnlyAllow` と同じ形の `CheckListedAllow(values, set)`。
- `--allow-write write_batch` は今のまま。

### 3.3 write_batch の中の書き込み

write_batch (core) の 5 つの書き込みのうち set_parent は project の組だが、write_batch の中では組で断らない。組は一覧の大きさを減らす仕組みで、書き込みを許す・許さないは `--allow-write` (今の `batchAllow`) が決める。write_batch の説明は今のまま (set_parent を op として書いている)。`docs/mcp.md` の組の節に、このことを 1 行書く。

### 3.4 get_project_brief を get_project にまとめる

- get_project の `brief` (`BriefOutput`) に `state` (`none`・`available`・`unavailable`・`empty`、get_project_brief と同じ) を足し、ブリーフが無いときも `brief: {state: "none"}` を返す。`markdown` の作り方 (`briefMarkdown`、asana-html の囲み) は get_project_brief と同じであることをテストで確かめる。
- get_project の説明に「brief: the project's brief as Markdown; keep its ```asana-html blocks as they are when giving it to update_project_brief」の 1 文を足す。
- `addBriefTools` を消す。`readTools` から外す。`update_project_brief` の説明の「get_project_brief」を「get_project's brief」に。

### 3.5 asagao hook allow-local-only

フックの判定は変えない。フックが許す道具 (set_parent・update_comment・セクションの 4 個・update_project など) が組で出ていなくても、呼べばサーバーが 3.1 で断り、何も書かない。フックは `--tools` を知らない (サーバーの起動の引数を読まない)。組で判定を変えると、フックとサーバーの設定がずれたときに危ない側に倒れうる。今のまま「フックはローカルへの書き込みだけを許し、最後に断るのはサーバー」とする。

## 4. 承認必須のときに外す道具

- `approvalHidden` (allow.go の `pullOnlyHidden` と並べる): resolve_outbox (`app.RefuseWhenApproving`)、create_task_from_template・create_project_from_template・duplicate_project (`remotePort.direct` を通る)。どの引数でも承認必須では断られるものだけ。create_project (`local_only: true` は通る)・update_project (アーカイブとメンバーだけ断る) は残す。duplicate_task・create_section などは outbox に積むので断られず、残す。
- 外すのは、起動したときに承認必須 (今の `approvalsAtStart` が真) のとき。起動した後に承認必須が切り替わっても一覧は変えない。外した道具を呼ばれたら、今と同じ承認の断り (`approval.ErrRequired`・`ErrDirect` の文と RefusalCode) を、ハンドラを呼ばずに返す。起動のときは承認必須でなく、後で承認必須になった場合は、一覧に残り、呼べば今と同じく app 層で断られる。
- instructions の承認の段落の「Creating projects, templates, duplicating and the outbox tools (resolve_outbox) are refused.」は、「Writes that go to Asana at once (creating an Asana project, archiving one, changing its members) are refused.」に縮める (外した道具は名前を言わない)。
- 4 個は表のテストで、承認必須で呼ぶと断られ、偽 Asana へのリクエストが 0 であることを確かめる。今の `TestApprovalAttackDirectWritesAreRefused`・`TestApprovalRequiredRefusesOutboxAndDirectWrites` は、外した道具を呼ぶ形のまま通ること (断りの文と RefusalCode が同じ) を確かめる。

## 5. 文書と既存の利用者への案内

- `docs/mcp.md`: 「## 道具の組 (`--tools`)」の節を「## ツール」の前に。1.1 の表 (日本語の理由付き)、書き方、決め方、断りの文、3.2 の表、3.3、`--tools all` で元に戻すこと。各ツールの表に「組」の列は足さない (組の表から引ける)。`--allow-write`・`--pull-only` の節に 1 行ずつ。「承認待ち」の節に 4 章。get_project_brief の行を消し、get_project の行に `brief.state`。
- 文書のテスト (`docs_test.go`): `docs/mcp.md` の組の表の行が `toolGroups` と等しい (組ごとの道具の集まり)。英語版も。今の `TestDocsListEveryTool` は `--tools all` で登録した道具で回す。
- `docs/setup.md`・`docs/agents.md` (と英語版) の `claude mcp add` の例に、既定は core だけで、使う組を `--tools` で足すことを 1 行。
- 設定の表 (`docs/setup.md` の config.toml) に `[mcp] tools`。
- リリースノート (v0.15.0、「Changes」の先頭。リーダーが書くので、tasks.md に文案を置く): 既定で出す道具が core の 27 個になったこと、ほかの組の道具は呼ぶと断られること、`--tools all` (か `[mcp] tools = ["all"]`) で元に戻ること、`--allow-write` に core 以外の書き込みを書いていると起動しないこと (`--tools` を足す)、get_project_brief が get_project にまとまったこと、承認必須では 4 個が一覧から消えること。

## 6. テスト

| テスト | 確かめること |
|---|---|
| `toolgroups_test.go` | 1.2 の 4 つ |
| `mcp_tools_test.go` (cli) | 2.2 の表の全部 (終了コード 1・文)、フラグが設定に勝つ、設定だけ、どちらも無い → core、`all`、`,` とくり返し、道具の名前、core 無しの標準エラーの 1 行 |
| `tools_listed_test.go` | 既定の一覧が core の 27 個と等しい。`--tools core,time` で time が出る。出していない道具を呼ぶと `tool_not_listed`・ハンドラが呼ばれない・書き込みの道具なら記録に refused の行。接頭辞付きの名前で呼んでも同じ。get_project_brief の案内 |
| `tools_listed_attack_test.go` | `--tools core` で、`tools/call` に save_view・resolve_outbox・update_comment・create_section を直に送っても何も書かれない (store・outbox・views.toml・偽 Asana へのリクエストが 0)。write_batch の set_parent は組で断られず、`--allow-write` では今のとおり断られる (3.3) |
| `approval_hidden_test.go` | 承認必須で起動すると 4 個が一覧に無く、`--tools all` でも無い。呼ぶと今と同じ断りで、偽 Asana へのリクエストが 0。承認なしなら出る |
| `brief_test.go` (直す) | get_project の `brief.state` の 4 つ、markdown が今の get_project_brief と同じ |
| `allow_test.go` (足す) | `--allow-write` に出していない組の道具を書くと起動しない、`--tools` に足せば起動する |

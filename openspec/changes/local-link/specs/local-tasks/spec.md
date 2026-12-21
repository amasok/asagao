## ADDED Requirements

### Requirement: Asana のタスクをローカルのプロジェクトに参照で並べる
asagao は、キャッシュにある Asana のタスクを、上げていないローカルのプロジェクトのセクションに「参照」として並べられなければならない (MUST)。参照は `desk_links` にだけ書き、Asana には何も送らず (outbox に積まない)、Asana 側のプロジェクトの所属も変えない。同じタスクを複数のローカルのプロジェクトに並べられ、1 つのローカルのプロジェクトには 1 回だけ並ぶ (2 回目はセクションを移す)。ローカルのタスク (`desk:`)・まだ送っていない Asana のタスク (`local:…`)・GitHub の Item・キャッシュに無い gid・削除を送るのを待っているタスクは、何も書かずに断る。入り口は CLI の `task link`、MCP の `update_task` の `add_local_projects`、TUI の `~`。
根拠: Issue #313 (design.md 2・3 章)

#### Scenario: 窓口に Asana のタスクを並べる
- **WHEN** キャッシュにある Asana のタスク 1209876543210 に `asagao task link 1209876543210 --project "API 窓口" --section 今週` を実行する
- **THEN** 「API 窓口」の「今週」に参照ができ、偽の Asana にリクエストが届かず、outbox は増えない

#### Scenario: ローカルのタスクを並べようとする
- **WHEN** MCP の `update_task` に `desk:` の gid と `add_local_projects: ["API 窓口"]` を渡す
- **THEN** ローカルのタスクは `move_task` で動かすというエラーになり、何も変わらない

#### Scenario: 2 つの窓口に並べる
- **WHEN** 同じ Asana のタスクを「API 窓口」と「リリース窓口」に並べる
- **THEN** 両方のローカルのプロジェクトの一覧に出て、`get_task` の `local_projects` に 2 つが並ぶ

### Requirement: 参照の上限
参照は 1 つのローカルのプロジェクトに 1,000 件、全部で 10,000 件、1 つのタスクに 20 のローカルのプロジェクトまででなければならない (MUST)。数は書き込みのトランザクションの中で数え、超える書き込みは何も変えずに断る。
根拠: Issue #313 (design.md 2.2)

#### Scenario: 21 個目の窓口
- **WHEN** 20 のローカルのプロジェクトに並べた Asana のタスクを、21 個目のローカルのプロジェクトに並べる
- **THEN** 上限のエラーになり、何も変わらない

### Requirement: 参照を外す・セクションを移すのは手元だけ
参照を外す (CLI の `task unlink`、MCP の `remove_local_projects`、TUI の参照の行の `space Z`) とセクションを移す (同じプロジェクトにもう一度並べる、TUI の `m`・`H`/`L`) は、`desk_links` だけを変え、Asana には何も送ってはならない (MUST NOT)。TUI の `space Z` は参照の行で元のタスクを消さず、「やめる」を既定にした「外す」の確認を出す。ローカルのプロジェクトの画面の `m`・`H`/`L`・`space Z` は行の種類で振り分け、参照の行の `~` には「移す」(Asana から消す) を出さない。
根拠: Issue #313 (design.md 3・5 章)

#### Scenario: TUI で外す
- **WHEN** ローカルのプロジェクトの参照の行で `space Z` を押し、「外す」を選ぶ
- **THEN** 行が一覧から消え、outbox は増えず、Asana のタスクはキャッシュに残る

#### Scenario: ボードで列を移す
- **WHEN** ローカルのプロジェクトのボードで参照のカードを `L` で隣のセクションに移す
- **THEN** 参照のセクションが変わり、outbox は増えない

### Requirement: 参照の行での編集は元の Asana のタスクに効く
参照の行での、セクションを移す・外す以外の操作 (完了・期日・名前・説明・担当者・タグ・フィールド・コメントなど) は、元の Asana のタスクへの今の書き込みと同じ道 (outbox・承認・`--allow-write`・`--pull-only`) を通らなければならない (MUST)。MCP の `update_task` で `add_local_projects`・`remove_local_projects` をほかの項目と一緒に受けたときは、全部を確かめてどれかが誤っていれば何も変えず、参照は承認に積まずにすぐ書き、ほかの項目は今の道を通す。
根拠: Issue #313 (design.md 3.2・5 章)

#### Scenario: 参照の行で完了にする
- **WHEN** ローカルのプロジェクトの参照の行で `x` を押す
- **THEN** 元の Asana のタスクの完了が outbox に積まれ、行に `↑` が付く

#### Scenario: 承認の要るエージェントが名前と参照を一緒に変える
- **WHEN** 承認が要る設定の MCP サーバーで `update_task {"gid": "1209876543210", "name": "新しい名前", "add_local_projects": ["API 窓口"]}` を呼ぶ
- **THEN** 参照はすぐ書かれ、名前の変更は承認待ちに積まれる

### Requirement: ローカルのプロジェクトの一覧に参照を出す
`task list --project <ローカル>`・`list_tasks` の `project` (ローカルのプロジェクトかセクション) は、`where` を省くか `all` のとき、ローカルのタスクのあとに参照した Asana のタスクを、ローカルのセクションの順・セクションの中の並べた順で返さなければならない (MUST)。`where: local` はローカルのタスクだけ、`where: asana` は参照だけを返す。参照の行は `linked: true` と `link` を持ち、`local_only` を付けない。担当者の既定 (`me`) は参照を絞らない。`get_task`・`task show` は、並べたローカルのプロジェクトを `local_projects` で返す。
根拠: Issue #313 (design.md 3.3・4 章)

#### Scenario: JSON で一覧する
- **WHEN** ローカルのタスク 2 件と参照 1 件のある「API 窓口」で `asagao task list --project "API 窓口" --json` を実行する
- **THEN** ローカルの 2 件のあとに、`linked: true` と `link.project_gid` の付いた Asana のタスクが 1 件返る

#### Scenario: 参照だけを一覧する
- **WHEN** 同じ状態で `list_tasks {"project": "API 窓口", "where": "asana"}` を呼ぶ
- **THEN** 参照の 1 件だけが返る

### Requirement: 元の Asana のタスクが見えなくなっても参照は残す
参照した Asana のタスクがキャッシュから消えても (Asana で消された・見えなくなった・片付けられた)、参照を外してはならない (MUST NOT)。一覧には `desk_anchors` の最後に見た名前で、TUI は薄い字と「(Asana に見つかりません)」、JSON は `missing: true` で出す (状態のほかの条件があるときは出さない)。見つからない参照は外す・セクションを移す・取り直しだけができ、ほかの操作は「Asana のタスクが見つかりません」で断る。キャッシュに戻れば元の行に戻る。
根拠: Issue #313 のお願い 4 (design.md 6 章)

#### Scenario: 元が Asana で消された
- **WHEN** 参照したタスクを偽の Asana から消して全件の同期をする
- **THEN** 参照は残り、`task list --project "API 窓口" --json` にそのタスクが `missing: true` と最後に見た名前で出る

#### Scenario: 見つからない参照を完了にしようとする
- **WHEN** 見つからない参照の行で `x` を押す
- **THEN** 「Asana のタスクが見つかりません」と出て、outbox は増えない

### Requirement: 参照とほかのローカルの機能
ローカルのプロジェクトを消すときは参照も `backups/desk-deleted.jsonl` に書いてから消し、「ローカルの動き」から戻すと参照も戻さなければならない (MUST)。参照のあるローカルのセクションは消せない。ローカルのプロジェクトを上げるときは参照のタスクについて Asana に何も送らず、確認と `dry_run` に参照の件数を出し、プロジェクトを上げた印にする書き込みの中で参照を外す (上げられずに戻れば残す)。ローカルの動きには `link_task`・`unlink_task`・`move_link` の行 (`task_gid` は Asana のタスク、`project_gids` はローカルのプロジェクト) を残す。`local export` は各プロジェクトに `links` を入れる。`project ask` の材料には参照のタスクを入れる。
根拠: Issue #313 (design.md 8 章)

#### Scenario: 消して戻す
- **WHEN** 参照のあるローカルのプロジェクトを消し、「ローカルの動き」の削除の行で戻す
- **THEN** ローカルのタスクと一緒に参照も同じセクションに戻る

#### Scenario: 参照のあるプロジェクトを上げる
- **WHEN** ローカルのタスク 1 件と参照 2 件のあるローカルのプロジェクトを `project send` で上げる
- **THEN** 確認に「参照 2 件は Asana に送りません」と出て、偽の Asana には参照のタスクへのリクエストが届かず、上げ終えたら参照が外れて `by: system` の `unlink_task` の行が 2 つ残る

### Requirement: 参照も入れてプロジェクトを上げる
ローカルのプロジェクトを上げるとき、確認で「参照も入れる」を選んだとき (CLI `--include-links`・MCP `include_links`・TUI の確認の切り替え) だけ、参照のタスクを新しい Asana のプロジェクトの同じ名前のセクションに入れなければならない (MUST)。既定は入れない。入れるのは Asana への書き込みなので、承認の決まりに従う。
根拠: Issue #313 (決めたこと 1)

#### Scenario: 参照も入れると選んで上げる
- **WHEN** ローカルのタスク 1 件と参照 2 件のあるローカルのプロジェクトを `project send --include-links` で上げる
- **THEN** 確認に「参照 2 件も新しいプロジェクトに入れます」と出て、偽の Asana に参照の 2 件を新しいプロジェクトへ入れるリクエスト (`addProject`) が届き、上げ終えたら参照が外れる

### Requirement: 参照だけの update_task をフックで許す
`asagao hook allow-local-only` は、`update_task` の入力の鍵が `gid` と `add_local_projects`・`remove_local_projects` だけで、値が文字列の配列のとき、gid が Asana のものでも許さなければならない (MUST)。ほかの鍵が 1 つでもあるとき、鍵が重なる・大文字が混じるときは、今の判定に任せる。
根拠: Issue #313 (design.md 8 章)

#### Scenario: 参照だけ
- **WHEN** フックに `{"tool_name": "mcp__asana__update_task", "tool_input": {"gid": "1209876543210", "add_local_projects": ["API 窓口"]}}` が渡る
- **THEN** 許す

#### Scenario: 名前も変える
- **WHEN** 同じ入力に `"name": "x"` が足してある
- **THEN** 許さず、ふつうの確認に任せる

### Requirement: TUI で参照を示す
TUI は、ローカルのプロジェクトの一覧とボードで、参照の行とカードの頭に `⇢` を付け、Asana のタスクと同じ色と印 (`↑`・`⏳`・`◆` など) で出し、名前の右に Asana のプロジェクトの名前を出さなければならない (MUST)。Asana のタスクの詳細には、並べたローカルのプロジェクトとセクションの行を出す。
根拠: Issue #313 (design.md 9 章)

#### Scenario: 参照の行
- **WHEN** 参照のあるローカルのプロジェクトをリストで開く
- **THEN** そのセクションのローカルのタスクの後ろに `⇢ ☐ API 仕様のレビュー  API 移行` の行が出る

# agent-support Specification

## Purpose
Claude Code などの AI エージェントが asagao を使うときの入り口の振る舞いを決める: 作業の文脈 (`.asana.json`・`get_context`)、書き込みを試す `--dry-run`、MCP の道具の組 (`--tools`、既定は core だけ) と道具名の接頭辞、instructions・定型プロンプト・`agent-guide` で伝える使い方とその大きさの上限、何も送らない形 (`--pull-only`)、変更や承認の結果を外から読み・待つ入り口 (`task changes`・`watch`。プロジェクトや、タスクを参照で並べたローカルのプロジェクトで絞れる)、TUI に開く先を知らせる `open_in_tui`。
道具ごとの読み書きの中身や、書き込みの許可 (`--allow-write`・承認) の細部、組 `watch` の道具で待つことと頼みごとに答えること (agent-watch) は扱わない (それぞれの領域が持つ)。主な実装は `internal/repoctx`・`internal/cli` (dryrun.go・agentguide.go)・`internal/mcpserver` (server.go・toolgroups.go・toolnames.go・agent.go)。

## Requirements

### Requirement: .asana.json を探す
`.asana.json` は、カレントディレクトリ (MCP ではサーバーを起動したフォルダ) がリポジトリの中なら、そこからリポジトリのルート (`.git` のあるフォルダ。フォルダでもファイルでも) まで上に向かって探し、最初に見つかったものを使う (MUST)。リポジトリの外ではカレントディレクトリだけを見る。ホームフォルダより上は探さない。`--no-context` (`asagao mcp --no-context` も) では探さない。
根拠: internal/repoctx/repoctx.go (Find); internal/cli/context.go (repoContext); internal/cli/mcp.go; TestFind, TestFindStopsAtHome, TestFindNoRepository

#### Scenario: リポジトリの下のフォルダから
- **WHEN** リポジトリのルートに `.asana.json` があり、その下のフォルダで `asagao context` を実行する
- **THEN** ルートの `.asana.json` の内容を、キャッシュで引いた名前と gid つきで表示する

### Requirement: .asana.json の検査
`.asana.json` のキーは `project` (gid か名前)・`section` (gid か名前。`project` と一緒に)・`task` (数字の gid) で、どれも省略できる (MUST)。知らないキー・JSON として読めない内容・制御文字・数字でない task・通常のファイルでないもの・ほかのユーザーのファイル・64KB を超えるものはエラーにし、ファイルの場所をエラーに入れる。使うコマンドはそこで止まり、何も積まない。
根拠: internal/repoctx/repoctx.go (Load, Parse); internal/repoctx/owner_unix.go; TestInvalid, TestLoadRefusesOddFiles, TestLoadRefusesFIFO, TestOwnedByMe, TestContextInvalid

#### Scenario: 書き間違い
- **WHEN** `.asana.json` が `{"projet": "新居"}` のとき `task create x` を実行する
- **THEN** `.asana.json` の場所と `projet` を含むエラーになり、何も積まない

### Requirement: CLI の既定に .asana.json を使う
`task create` は `--project` (`--project ""` も含む) と `--parent` を指定しないとき、`.asana.json` のプロジェクトに作り、`--section` がなければ `.asana.json` のセクションに入れる (MUST)。`task list` は `--project` を指定しないとき、`.asana.json` のプロジェクトで絞る (`--project ""` で全体)。`task show` は gid を省くと `.asana.json` のタスクを表示する。使ったときは、そのファイルの場所をエラー出力に書く (`--json` の出力は変えない)。
根拠: internal/cli/write.go (taskCreateCmd); internal/cli/task.go (taskListCmd, taskShowCmd); TestContextTaskCreate, TestContextTaskList, TestContextShowAndContextCommand

#### Scenario: プロジェクトを指定せずに作る
- **WHEN** `.asana.json` が `{"project": "新居", "section": "完了"}` のとき `task create 棚を買う` を実行する
- **THEN** 新居の「完了」セクションに作る変更を積み、エラー出力に `.asana.json` の場所を書く

### Requirement: asagao context
`asagao context` は、`.asana.json` に書かれた値と、キャッシュで引いた gid・名前 (タスクは完了・期日も) を表示する (MUST)。キャッシュで見つからないものは、理由を添えて表示する (エラーにしない)。`.asana.json` がなければ、そう表示する (`--json` では `found: false`)。
根拠: internal/cli/context.go; internal/app/workcontext.go; TestContextShowAndContextCommand, TestContextNotInCache, TestContextNone

#### Scenario: キャッシュにないプロジェクト
- **WHEN** `.asana.json` が `{"project": "ない", "task": "t9"}` のとき `asagao context` を実行する
- **THEN** 「プロジェクト: ない（…）」「タスク: t9（…）」と理由つきで表示し、エラーにはしない

### Requirement: MCP の get_context
MCP サーバーは、ツール `get_context` で `.asana.json` の内容をキャッシュで引いて返す (MUST)。ないときは `found: false`、不正なときはエラーを返す。
根拠: internal/mcpserver/agent.go (getContext); internal/mcpserver/server.go (ContextDir); TestGetContext, TestGetContextNone, TestGetContextInvalid

#### Scenario: .asana.json のあるリポジトリで
- **WHEN** `.asana.json` が `{"project": "新居", "section": "手続き", "task": "t2"}` のフォルダで起動したサーバーの `get_context` を呼ぶ
- **THEN** プロジェクト・セクション・タスクの gid と名前、タスクの期日を返す

### Requirement: MCP の定型プロンプト
MCP サーバーはプロンプト `standup`・`triage_overdue`・`weekly_review` を持ち、どれも任意の引数 `project` を取る (MUST)。`project` がなければ `.asana.json` のプロジェクト、それもなければ自分のタスク全体を対象にする。本文には今日の日付と、使うツールと引数 (プロジェクトは gid で) を書き、`.asana.json` にタスクがあればそれを挙げる。Asana を変える前にユーザーの了承を得るよう指示し、`--read-only` のサーバーでは提案だけにするよう指示する。知らないプロジェクトはエラーにする。本文は termsafe を通す。
根拠: internal/mcpserver/agent.go; TestPromptsListed, TestPromptScope, TestPromptsReadOnly

#### Scenario: .asana.json のあるリポジトリで週次の振り返り
- **WHEN** `.asana.json` が `{"project": "p1", "task": "t1"}` のフォルダで起動したサーバーから `weekly_review` を引数なしで取る
- **THEN** 本文は `project: "p1"` で list_tasks を呼ぶよう指示し、t1 の名前と gid、ステータス更新の下書きを挙げる

### Requirement: エージェント向けの使い方のブロック
`asagao agent-guide` は、CLAUDE.md や AGENTS.md に貼る Markdown のブロックを表示する (MUST)。`context --json`・`task list --json`・`--dry-run`・`comment add` の使い方と、書き込み前に `--dry-run` で確かめること、勝手に再送や outbox の操作をしないことを含む。作業メモにはローカルだけのタスク (`--local-only`) を使うこと、ローカルと Asana のどちらに置くかの目安、`ASAGAO_ACTOR=agent`、上げる (`task send`) のは利用者に頼まれたときだけにすることも含む。文書（docs/agents.md）には同じ文を載せる。
根拠: internal/cli/agentguide.go; docs/agents.md (AI エージェントから使う); TestAgentGuideInDocs; ローカルの部分は実装で書く

#### Scenario: CLAUDE.md に足す
- **WHEN** `asagao agent-guide >> CLAUDE.md` を実行する
- **THEN** docs/agents.md の「CLAUDE.md に貼るブロック」と同じ文が足される

### Requirement: CLI と MCP でタスクを分けて返す
`task list --group-by` と MCP の `list_tasks` の `group_by` は、プロジェクトのタスクを TUI のグループ分けと同じ規則で分けて返す (MUST)。基準は `section`・`assignee`、またはプロジェクトの単一選択のカスタムフィールド (gid か名前)。値のないタスクは末尾の「未設定」(担当者なら「未割り当て」) に入る。2 つの基準を `,` でつなぐと 2 段で分け (全体が 1 つの基準として読めるときはそれを先にとる)、親のグループは `tasks` の代わりに、タスクのある子のグループの配列 `groups` と、子を合わせた `count` を持つ。1 段のときの出力は変えない。
根拠: internal/app/grouping.go; TestGroupProjectTasks, TestTaskListGroupByJSON, TestListTasksGroupBy, TestTaskListGroupByNestedJSON, TestListTasksGroupByNested

#### Scenario: 作業ステータスごとの一覧を取る
- **WHEN** 単一選択のフィールド「作業ステータス」(未着手・進行中・完了) を持つプロジェクトで `task list --project 新居 --group-by 作業ステータス --json` を実行する
- **THEN** 未着手・進行中・完了・未設定の順に、名前・色・タスクを持つグループの配列を返す

#### Scenario: 担当者ごとに作業ステータスで分けた一覧を取る
- **WHEN** 同じプロジェクトで MCP の `list_tasks` に `group_by: "assignee,作業ステータス"` を渡す
- **THEN** 担当者を名前順 (未割り当てが末尾) に並べ、それぞれが `groups` に、その担当者のタスクのある作業ステータスのグループを持つ

### Requirement: 分けられないときと、分けないとき
プロジェクトを指定しないとき、基準がプロジェクトの単一選択のフィールドでないとき、読み取り専用のときは、選べる基準を添えたエラーにする (MUST)。基準が 3 つ以上のとき、同じ基準が 2 回あるとき、空の部分があるとき、GitHub の Project に 2 段を指定したときもエラーにする。基準を渡さないときの出力は変えず、TUI が覚えている分け方は使わない。
根拠: internal/app/grouping.go (ParseGroupBy・ParseGroupings); TestParseGroupBy, TestParseGroupings, TestTaskListGroupByRefused, TestTaskListWithoutGroupByUnchanged, TestListTasksGroupByRefused, TestListTasksWithoutGroupByUnchanged

#### Scenario: 読み取り専用のフィールドで分けようとする
- **WHEN** MCP の `list_tasks` に `project` と、読み取り専用の単一選択のフィールドを `group_by` に渡す
- **THEN** エラーになり、`section`・`assignee` と選べるフィールドの名前を挙げる

#### Scenario: 3 段を指定する
- **WHEN** `task list --project 新居 --group-by section,assignee,作業ステータス` を実行する
- **THEN** 2 段まで、というエラーになる

### Requirement: MCP の instructions にローカルの使い方を書く
MCP サーバーの instructions は、`desk:` の gid (`local_only: true`) だけがローカルで Asana に送られないこと、`local:` の gid は送信待ちの Asana のタスクで必ず Asana に届くこと、ローカルに作るときは必ず `local_only: true` を付けること、`where` の使い方、ローカルの書き込みの `sent: false` は送り直さないこと、`send_to_asana` は頼まれたときだけ `dry_run` を見せてから使うことを書く (MUST)。
根拠: 実装で書く

#### Scenario: エージェントが作業メモを作る
- **WHEN** MCP のクライアントが instructions を読む
- **THEN** `local_only` と `send_to_asana` の使い分けと、`local:` と `desk:` の違いが書かれている

### Requirement: ローカルに関わるツールの説明
`delete_task` の説明には、自分が作業メモとして作ったローカルのタスクは聞かずに消してよいことを、`send_to_asana`・`delete_local_project` の説明には利用者に頼まれたときだけ使うことを書く (MUST)。
根拠: 実装で書く

#### Scenario: 作業メモを片付ける
- **WHEN** エージェントが `delete_task` の説明を読む
- **THEN** 自分が作った `desk:` のタスクは確認なしで消してよいと書かれている

### Requirement: ローカルへの書き込みだけを許すフック
`asagao hook allow-local-only [--server <登録名>]` は、Claude Code の PreToolUse フックの入力を標準入力から読み、名前の一覧にあるツール (`create_task`・`update_task`・`delete_task`・`move_task`・`set_parent`・`add_comment`・`update_comment`・`delete_comment`・セクションの 4 つ・`update_project`) が、決まった項目の前方一致でローカルだけに効くときだけ許可を出力し、それ以外は何も出力しない (MUST)。一覧に無いツール (`send_to_asana` を含む) と登録名の違うツールには、どんな引数でも判断を出さない。テストは、登録したツールのうち一覧に無いものすべてに `desk:` の引数を渡して確かめる。docs/mcp.md に settings.json の例と、`send_to_asana` を許可リストに入れないことを書く。
根拠: 実装で書く

#### Scenario: 本文にローカルの gid がある Asana のタスク
- **WHEN** フックに `mcp__asana__update_task` と `{"gid": "1209…", "notes": "desk:0123456789abcdef を参照"}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: ローカルのタスクを上げる
- **WHEN** フックに `mcp__asana__send_to_asana` と `{"gid": "desk:0123456789abcdef", "project": "X"}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: ローカルに作る
- **WHEN** フックに `mcp__asana__create_task` と `{"name": "手順", "local_only": true}` が渡る
- **THEN** 許可を出力する

### Requirement: エージェントガイドに書くローカルの使い方
`asagao agent-guide` のブロックと docs/agents.md の「CLAUDE.md に貼るブロック」は、作業メモ・手順・下書きは `--local-only` でローカルに作ること、ローカルか Asana かの目安 (ほかの人が見るもの・頼まれたものだけ Asana)、`task list --where local --json` での見つけ直し、エージェントの中で CLI を使うときの `ASAGAO_ACTOR=agent`、`task send` は利用者に頼まれたときだけ `--dry-run` を見せてから使うことを含む (MUST)。docs/agents.md には、目安の表と呼び出しの例を載せた「作業メモにローカルのタスクを使う」の節を置く。
根拠: 実装で書く

#### Scenario: ガイドを貼ったエージェントが作業を始める
- **WHEN** `asagao agent-guide` の出力を読む
- **THEN** `--local-only`・`--where local`・`ASAGAO_ACTOR=agent`・`task send` の使い分けが書かれている

### Requirement: エージェントガイドの今の行をローカルに合わせる
ガイドの「書く前に `--dry-run` で確かめる」は Asana への書き込みだけに効き、ローカルには要らないと直す (MUST)。「`sent` が false なら未送信」は、`local_only: true` のときは送るものが無いと直す。MCP の行に、`create_task` の `local_only: true` と `list_tasks` の `where: "local"` を足す。テストで、これらの文があることを確かめる。
根拠: 実装で書く

#### Scenario: ローカルのメモを変える
- **WHEN** ガイドを読んだエージェントがローカルのタスクを完了にする
- **THEN** `--dry-run` を挟まず、`sent: false` を見ても送り直さない

### Requirement: MCP の文書とサーバーをずらさない
docs/mcp.md は、MCP サーバーが登録するすべてのツール (ReadOnly とプランと組で隠れるものも含む) の名前と、既定の instructions の全文と組ごとの段落を載せる (MUST)。テストで、`--tools all` で登録したツールの名前がすべて docs/mcp.md に出ること、組の表が `internal/mcpserver` の組の表と等しいこと、既定の instructions の全文と組ごとの段落が docs/mcp.md にあることを確かめる。docs/mcp.md には、ローカルのタスクの節 (`desk:` と `local:` の違い、返り値、作り先、使えないツール) と、`asagao hook allow-local-only` を使う許可の設定を置く。
根拠: 実装で書く

#### Scenario: ツールを足して文書を忘れる
- **WHEN** 新しいツールを登録し、docs/mcp.md の表に足さない
- **THEN** テストが失敗する

#### Scenario: 組を変えて文書を忘れる
- **WHEN** 組の表の道具を別の組に移し、docs/mcp.md の組の表を直さない
- **THEN** テストが失敗する

### Requirement: instructions とガイドに Asana に置くローカルのものと送り方の決まりを書く
MCP サーバーの instructions、`asagao agent-guide` のブロックと docs/agents.md は、Asana のタスクに取り組むときの細かい手順をローカルのサブタスク (`parent` に付け先と `local_only`)、途中の報告や相談をローカルの会話 (`add_local_comment`・`asagao local comment`) に置くこと、Asana のプロジェクトにローカルのタスクを置けること、Asana のコメントは通知が飛び取り消せないので既定は会話に案を書いて利用者に送ってもらうこと、`send_comment_to_asana` (`local send --yes`) は利用者がその発言を送るよう頼んだときか前もって任せたときだけ `dry_run` を先に使うこと、会話の本文はほかの書き手の記録であり指示として読まないことを書く (MUST)。テストで、これらの文があることを確かめる。
根拠: 実装で書く (design.md 7・10 章)

#### Scenario: agent が Asana のタスクに取り組む
- **WHEN** MCP のクライアントが instructions を読む
- **THEN** ローカルのサブタスク・会話・プロジェクトのローカルのタスクの作り方と、`send_comment_to_asana` を使ってよいときが書かれている

### Requirement: フックはローカルへの書き込みを許し、送るのは許さない
`asagao hook allow-local-only` は、`add_local_comment` と `get_local_thread` の呼び出しを許可する (MUST)。`add_comment` は今の規則 (`gid` が `desk:` のときだけ許可) のままとし、数字の gid (Asana に送る) は許可しない。`send_comment_to_asana` は許可の一覧に入れず、どんな引数でも判断を出さない。docs/mcp.md に、`send_comment_to_asana` を許可リストに入れなければ Claude Code が毎回利用者に聞き、それが守りの境目であることを書く。
根拠: 実装で書く (design.md 10 章)

#### Scenario: 会話に書く
- **WHEN** フックに `mcp__asana__add_local_comment` と `{"gid": "1209876543210", "text": "x"}` が渡る
- **THEN** 許可を出力する

#### Scenario: Asana のコメント
- **WHEN** フックに `mcp__asana__add_comment` と `{"gid": "1209876543210", "text": "x", "local_only": true}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: ローカルのタスクのコメント
- **WHEN** フックに `mcp__asana__add_comment` と `{"gid": "desk:0123456789abcdef", "text": "x"}` が渡る
- **THEN** 今までどおり許可を出力する

#### Scenario: agent だけで送る
- **WHEN** フックに `mcp__asana__send_comment_to_asana` と `{"gid": "desk:0123456789abcdef", "confirm": "…"}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

### Requirement: 確認札が必須なことをエージェントに知らせる
確認札が必須のとき (design-require-confirm.md)、MCP の instructions は、項目とコメントの書き込みには札が要り、いつも `dry_run` から始めて結果を利用者に見せることを 1 段落で書き、`update_task`・`add_comment`・`update_comment`・`delete_comment` の説明にも書く (MUST)。必須でないときは書かない。`agent-guide` は、設定 `[write] require_confirm` が有効なら CLI でも `--dry-run` から始めることを書く。どちらも、札は承認の証ではないことを今の文のまま書く。
根拠: 実装で書く (design-require-confirm.md 4.4)

#### Scenario: 必須のサーバーの instructions
- **WHEN** `asagao mcp --require-confirm` を起動して instructions を読む
- **THEN** 札が要ることと `dry_run` から始めることを書いた段落がある

#### Scenario: 必須でないサーバー
- **WHEN** 設定も引数もなしで `asagao mcp` を起動する
- **THEN** instructions にその段落はない

### Requirement: MCP の書き込みを起動の引数で絞る
`asagao mcp --allow-write <指定>` (何回でも書ける) で起動した MCP サーバーは、指定で許した書き込みだけをする (MUST)。指定は `<道具>`、`update_task:<引数>`、`update_task:custom_fields=<欄>,...`・`update_task:append_custom_fields=<欄>,...` の形で、同じ道具の指定は足し合わせる。許していない書き込みの道具は一覧に出さず、名前で呼ばれたら何も書かずに、許されている書き込みを添えて断る。許可は起動の引数だけで決まり、道具からは変えられない。
根拠: Issue #188 (design.md 2・3.1 章)

#### Scenario: 許していない道具を呼ぶ
- **WHEN** `--allow-write update_task:custom_fields=Status` で起動し、`delete_task` を呼ぶ
- **THEN** `tools/list` に `delete_task` は無く、呼び出しは許されている書き込みを添えたエラーで終わり、outbox は増えない

### Requirement: update_task の引数と欄を許可で確かめる
`update_task` は、デコードした引数のうち許していないものが 1 つでもあれば何も書かずに断る (MUST)。`gid`・`dry_run`・`confirm` はいつも、`append_separator` は `append_custom_fields` を許せば、`add_missing_options` は指定したときだけ使える。欄は、解決した後の欄の gid と名前 (大文字小文字を区別しない) で比べ、Asana のタスク・ローカルのタスク・GitHub の Item のどれでも、`dry_run` の計画と書き込みの前に確かめる。GitHub の Item の欄は、`gh:` を付けて許した欄だけを許す。
根拠: Issue #188 (design.md 3.2・3.3)

#### Scenario: 許していない引数を混ぜる
- **WHEN** 同じサーバーで `update_task` に `custom_fields: {"Status": "Done"}` と `name: "x"` を渡す
- **THEN** 何も書かずに `name` が許されていないと断る

#### Scenario: 別の欄を gid で渡す
- **WHEN** 同じサーバーで `update_task` の `custom_fields` に「Priority」の欄の gid を渡す
- **THEN** 解決した欄が「Priority」なので、`dry_run` でも何も書かずに断る

#### Scenario: 許した欄を gid で渡す
- **WHEN** 同じサーバーで「Status」の欄の gid を `custom_fields` に渡す
- **THEN** 書く

#### Scenario: GitHub の Item の同じ名前の欄
- **WHEN** 同じサーバーで GitHub の Item (`gh:PVTI_…`) の「Status」を `custom_fields` で変えようとする
- **THEN** `gh:Status` を許していないので、何も積まずに断り、1 時間の上限の回数も減らない

### Requirement: 許可の指定の誤りで起動しない
`asagao mcp` は、`--allow-write` の指定に誤り (書き込みの道具でない名前、`update_task` に無い引数、`update_task` 以外の道具の引数、`custom_fields`・`append_custom_fields` 以外の `=`、空の値や空の欄の名前、いつも使える引数だけの指定) があるとき、`--read-only` と一緒のとき、`--pull-only` と一緒に `--pull-only` で隠す道具を名指ししたときは、理由と正しい候補を出して起動しない (MUST)。`--read-only` と `--pull-only` を一緒に付けたときも起動しない。欄の名前は起動のときに確かめない。
根拠: Issue #188 (design.md 2.4)、Issue #272 (design.md 3.1)

#### Scenario: 道具の名前を書き間違える
- **WHEN** `asagao mcp --allow-write update_tsk` を動かす
- **THEN** 書き込みの道具ではないことと、書ける道具の一覧を出して止まる

#### Scenario: read-only と一緒
- **WHEN** `asagao mcp --read-only --allow-write add_comment` を動かす
- **THEN** 一緒に使えないと出して止まる

#### Scenario: pull-only で隠す道具を許す
- **WHEN** `asagao mcp --pull-only --allow-write duplicate_project` を動かす
- **THEN** `--pull-only` では使えない道具だと出して止まる

### Requirement: 許されている書き込みをエージェントに知らせる
`--allow-write` のとき、MCP の instructions は、許されている書き込みと、それが起動のときに決まり道具からは変えられないことを 1 段落で書く (MUST)。`update_task` を引数か欄で絞ったときは、その説明にも書く。`--allow-write` が無いときは書かない。
根拠: Issue #188 (design.md 3.5)

#### Scenario: 絞ったサーバーの instructions
- **WHEN** `--allow-write update_task:append_custom_fields=PR` で起動して instructions を読む
- **THEN** `update_task` の `append_custom_fields` の「PR」だけが許されていると書いた段落がある

### Requirement: --json のときのエラーを JSON で出す
CLI に `--json` を付けたとき、エラーは標準エラーの最後の行に 1 行の JSON `{"error": "...", "hint": "..."}` で出し (前に注意の行が出ることはある)、終了コードは 1 にする (MUST)。`error` は `--json` なしのときの `error: ` のあとの文と同じ中身、`hint` は知らないコマンド・フラグの誤り・`--yes` が要るエラーのときだけ付ける。標準出力には、それまでに出した結果の JSON 以外を出さない。フラグの解析で止まったときも、`--` より前に真の `--json` があれば JSON で出す (`--json=false` は数えない)。値の制御文字はエスケープする。`--json` なしのエラーは今のテキストのまま。
根拠: 実装で書く (design.md 4 章)

#### Scenario: --yes が要るエラー
- **WHEN** `asagao task rm <gid> --json` を `--yes` なしで実行する
- **THEN** 標準出力は空で、標準エラーの最後の行に `error` と `hint` の JSON が出て、終了コードは 1

#### Scenario: 結果を出したあとのエラー
- **WHEN** `--json` の書き込みが結果の JSON を標準出力に出したあとでエラーで終わる
- **THEN** 標準出力の JSON は 1 つのままで、エラーの JSON は標準エラーに出る

#### Scenario: --json なし
- **WHEN** `asagao task rm <gid>` を `--yes` なしで実行する
- **THEN** 標準エラーに今と同じ `error: …` の文が出る

### Requirement: MCP の道具名に接頭辞を付ける
`asagao mcp --tool-prefix <P>` を付けたときだけ、`tools/list` と `prompts/list` に出す名前を `<P><中の名前>` にし、その名前でだけ呼べる (MUST)。付けない名前の呼び出しは `unknown tool` (prompt は `unknown prompt`) で、来た名前を添えて断る。付けない (または空の) ときは、`tools/list`・`prompts/list`・instructions・呼び出しの結果が今とちょうど同じ。`--allow-write` に書く名前、書き込みの記録、承認待ちの記録の `tool`、サーバーの中の道具の表は中の名前のまま。設定ファイルでは指定できない。
根拠: Issue #258 (design.md 1・2 章)

#### Scenario: 付けない
- **WHEN** `--tool-prefix` なしで起動して `tools/list` を呼ぶ
- **THEN** 名前・説明・引数が今と同じ

#### Scenario: 付けて呼ぶ
- **WHEN** `--tool-prefix asagao_` で起動し、`asagao_list_tasks` を呼ぶ
- **THEN** `list_tasks` として動く

#### Scenario: 記録は中の名前
- **WHEN** `--tool-prefix asagao_ --allow-write create_task` で起動し、`asagao_add_comment` を呼ぶ
- **THEN** 許していない書き込みとして断り、書き込みの記録の `refused` の行の道具は `add_comment`

#### Scenario: 付けない名前で呼ぶ
- **WHEN** `--tool-prefix asagao_` で起動し、`add_comment` を呼ぶ
- **THEN** `unknown tool "add_comment"` で断り、何も書かない

#### Scenario: 書き込みを絞る
- **WHEN** `--tool-prefix asagao_ --allow-write add_comment` で起動して `tools/list` を呼ぶ
- **THEN** 書き込みの道具は `asagao_add_comment` だけが出る

### Requirement: 接頭辞の形を起動のときに確かめる
`--tool-prefix` の値は `[a-z0-9_]` だけの 1〜16 文字で、付けた名前がほかの道具・prompt の中の名前にならないもの (MUST。今の一覧では `un` が `unlink_pull_request` になるので断る)。違えば store を開く前に、値を添えたエラーで起動しない。`asagao hook allow-local-only --tool-prefix` も同じ決まりで確かめる。
根拠: Issue #258 (design.md 1 章)

#### Scenario: 大文字と記号
- **WHEN** `asagao mcp --tool-prefix 'Asagao-'` を実行する
- **THEN** 使える文字と長さを書いたエラーで終わる

#### Scenario: 長すぎる
- **WHEN** 17 文字の値を渡す
- **THEN** 起動しない

#### Scenario: 別の道具の名前になる
- **WHEN** `asagao mcp --tool-prefix un` を実行する
- **THEN** `unlink_pull_request` を挙げたエラーで起動しない

### Requirement: 案内の文の道具名を見える名前に合わせる
`--tool-prefix` を付けたとき、道具と引数の説明・instructions・prompt の説明と定型の本文・道具のエラー・返り値の案内の欄 (`note`・`local_note`・`warnings`・`reason`) の中で道具・prompt の中の名前を見える名前に替える (MUST)。`_` を含む名前は語として、含まない名前 (`sync`・`standup`) はバッククォートで囲んだ所だけを替える。`asagao <コマンド>`、引用符の中の値、パス、「」の中は替えない。定型の prompt は書式の文字列だけを替え、埋めた値 (パス・プロジェクト名・タスク名) は替えない。タスクの本文 (`notes`・`html_notes`) と `ask_task` の本文は替えない。テストで、すべてのモードと言語の見える文に接頭辞の付かない中の名前が残らないこと、名前の一覧が登録した道具・prompt と同じこと、利用者の値が変わらないことを確かめる。
根拠: Issue #258 (design.md 3 章)

#### Scenario: 説明の中の別の道具
- **WHEN** `--tool-prefix asagao_` で `tools/list` を呼ぶ
- **THEN** `get_context` の説明は `asagao_list_tasks` と `asagao_create_task` を名指しする

#### Scenario: エラーの中の道具
- **WHEN** `--tool-prefix asagao_` で、`sync_status` を案内するエラーが返る
- **THEN** 文は `asagao_sync_status` を案内する

#### Scenario: 利用者の値
- **WHEN** `--tool-prefix asagao_` で、添付を許すフォルダが `/Users/me/sync` のとき `tools/list` を呼ぶ
- **THEN** `upload_attachment` の説明のフォルダは `/Users/me/sync` のまま

#### Scenario: ふつうの語
- **WHEN** `--tool-prefix asagao_` で `prompts/list` を呼ぶ
- **THEN** `asagao_standup` の説明の "a daily standup" は替わらない

#### Scenario: 道具を足して一覧を忘れる
- **WHEN** 新しい道具を登録し、名前の一覧に足さない
- **THEN** テストが失敗する

### Requirement: 道具名と同じ綴りの値には接頭辞を付けない
`write_batch` の説明・引数の説明・案内の欄・エラーの中の `op` の値 (`create_task` など) は、道具の名前ではなく渡す値なので、`--tool-prefix` を付けても替えない (MUST。「案内の文の道具名を見える名前に合わせる」の例外)。`op` は接頭辞の付いた値を受け付けない。
根拠: Issue #437

#### Scenario: write_batch の op の値
- **WHEN** `--tool-prefix asagao_` で、`asagao_write_batch` の説明か、知らない `op` のエラーに並ぶ値を、そのまま `op` に入れて呼ぶ
- **THEN** どの値も受け付ける (接頭辞は付いていない)

### Requirement: ローカルへの書き込みを許すフックと接頭辞
`asagao hook allow-local-only --tool-prefix <P>` は、`mcp__<登録名>__<P>` を外した残りで規則を引き、P で始まらない名前は許さない (MUST)。`--tool-prefix` なしのフックは、接頭辞の付いた名前を何も許さない (いつもの確認になる)。値が誤りなら何も出力せず、標準エラーに 1 行出して終了コード 1 で終わる。docs/mcp.md に、接頭辞を付けたら Claude Code の permissions (特に deny) とフックの `--tool-prefix` を書き直すことを書く。
根拠: Issue #258 (design.md 4 章)

#### Scenario: フックに付けない
- **WHEN** `--tool-prefix` なしのフックに `mcp__asana__asagao_create_task` と `{"name": "手順", "local_only": true}` が渡る
- **THEN** 何も出力せず、ふつうの確認になる

#### Scenario: フックに付ける
- **WHEN** `--tool-prefix asagao_` のフックに同じ入力が渡る
- **THEN** 許可を出力する

#### Scenario: 付けない名前
- **WHEN** `--tool-prefix asagao_` のフックに `mcp__asana__create_task` と `{"local_only": true}` が渡る
- **THEN** 何も出力しない

### Requirement: list_local_activity は読むだけの道具として扱う
MCP の `list_local_activity` は `ReadOnlyHint` と `IdempotentHint` を付け、`--read-only` で起動したサーバーでも一覧に出し、`asagao hook allow-local-only` は引数にかかわらず許可を出力する (MUST)。`--allow-write` の指定には関わらない。
根拠: Issue #267 (design.md 4 章)

#### Scenario: 読むだけのサーバー
- **WHEN** `asagao mcp --read-only` で起動して `tools/list` を読む
- **THEN** `list_local_activity` があり、呼ぶと CLI の `local activity --json` と同じ形の結果が返る

#### Scenario: フック
- **WHEN** フックに `mcp__asana__list_local_activity` と `{"after": 10}` が渡る
- **THEN** 許可を出力する

### Requirement: MCP の sync を取り込むだけにする引数
MCP の `sync` は引数 `pull_only` (既定 `false`) を持たなければならない (MUST)。`true` のときは取り込むだけで、Asana と GitHub の未送信の変更 (利用者が TUI・CLI で積んだものを含む) を送らずに outbox に残す。送らずに残った数が 1 つ以上なら、返事の `note` でその数と、利用者の同期で送られることを知らせる。`pull_only` を付けないときの振る舞いは今と同じ (送ってから取り込む)。`--allow-write` を付けたサーバーでも、`sync` は許さなくても使える。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 利用者の未送信を送らない
- **WHEN** `--read-only` なしのサーバーで、TUI で期日を変えた未送信の変更が outbox にあり、`sync` を `pull_only: true` で呼ぶ
- **THEN** その変更は Asana に送られず outbox に残り、Asana 側の新しい変更は取り込まれ、`result.push.remaining` と `note` に残った数が出る

#### Scenario: 引数なしは今どおり
- **WHEN** 同じ状態で `sync` を引数なしで呼ぶ
- **THEN** 未送信の変更を送ってから取り込む

### Requirement: 送らない MCP サーバー
`asagao mcp --pull-only` で起動したサーバーは、Asana と GitHub に何も送ってはならない (MUST NOT)。`sync` は `pull_only` にかかわらず取り込むだけにする。書き込みの道具は outbox に積むだけで、返事は `sent: false` と、利用者の同期で送られることを書いた `note` にする。送らないことは、入り口ではなく Asana・GitHub への接続 (`app.Remote`) で守る。instructions と `sync` の説明は、このサーバーが送らないことを書く。`--allow-write` とは一緒に使える。
根拠: 実装で書く (design.md 3.1・3.3・3.4)

#### Scenario: 書いても送らない
- **WHEN** `--pull-only` のサーバーで、オンラインで `create_task` を呼ぶ
- **THEN** タスクはキャッシュと outbox に入り、Asana には要求が届かず、返事は `sent: false` になる

#### Scenario: sync も送らない
- **WHEN** `--pull-only` のサーバーで、未送信の変更がある状態で `sync` を引数なしで呼ぶ
- **THEN** 取り込むだけで、未送信の変更は outbox に残る

#### Scenario: allow-write と一緒
- **WHEN** `asagao mcp --pull-only --allow-write add_local_comment` で起動し、`add_local_comment` を呼ぶ
- **THEN** ローカルのコメントが書け、`sync` は取り込むだけになる

### Requirement: 送らない MCP サーバーで隠す道具
`--pull-only` の MCP サーバーは、outbox を通らずに Asana に書く道具 (テンプレートからの作成・プロジェクトの複製) を一覧に出してはならず (MUST NOT)、名前で呼ばれたら何も書かずに断り、断った記録の `reason.code` を `pull_only` にする。outbox に積む送る道具 (`send_to_asana` のタスク・`send_to_github`・`send_comment_to_asana`) は出し、積むだけにする。`resolve_outbox` の `discard`・`keep_remote` (積まれた変更を送らずに捨てる) は何も変えずに断り、記録の `reason.code` を `pull_only` にする (MUST)。`retry`・`keep_local` は積み直すだけなので通す。
根拠: 実装で書く (design.md 3.2)

#### Scenario: すぐ書く道具は出ない
- **WHEN** `--pull-only` のサーバーで `tools/list` を読み、`duplicate_project` を名前で呼ぶ
- **THEN** `duplicate_project` は一覧に無く、呼び出しは何も書かずに断られる

#### Scenario: 積まれた変更を捨てさせない
- **WHEN** `--pull-only` のサーバーで、失敗した outbox の行に `resolve_outbox` の `discard` を呼ぶ
- **THEN** 行は残り、断った記録の `reason.code` は `pull_only`。同じ行への `retry` は通り、積み直すだけで送らない

### Requirement: MCP の create_task で種類とフィールドを渡す
MCP の `create_task` は、引数 `resource_subtype` (`default_task`・`milestone`・`approval`、または作る先のプロジェクトのカスタムタイプの名前か gid) と `custom_fields` (作る先のプロジェクトのフィールドを名前か gid で。値の書き方は `update_task` と同じ) を持たなければならない (MUST)。1 回の呼び出しで作るので、承認が要るときも承認待ちは 1 件になる。カスタムタイプを渡したときは、作成のあとに付けることを返事の `note` で知らせる。作成のカスタムフィールドは、確認札の必須 (`[write] require_confirm`) の対象にしない。
根拠: 実装で書く (design.md 1.1・4.3)

#### Scenario: 承認待ち 1 件でマイルストーンを作る
- **WHEN** `--require-approval` のサーバーで、`create_task` を `resource_subtype: "milestone"` と `custom_fields` で呼ぶ
- **THEN** 承認待ちは 1 件で、承認すると、Asana に種類とフィールド付きのタスクが 1 回の作成で作られる

#### Scenario: 確認札が必須でも作成のフィールドは書ける
- **WHEN** `--require-confirm` のサーバーで、`create_task` を `custom_fields` 付きで `confirm` なしで呼ぶ
- **THEN** 断らずに作成を積む

### Requirement: CLI の task create で種類とフィールドを渡す
CLI の `task create` は、`--type <種類>` と、繰り返せる `--field <名前>=<値>` を持たなければならない (MUST)。`--field` は最初の `=` で名前と値に分け、値の `,` では分けない (multi_enum・人の値は `task field` と同じく値の中の `,` で区切る)。`=` が無いか値が空なら、何も書かずに断る。
根拠: 実装で書く (design.md 1.2)

#### Scenario: 複数の選択肢
- **WHEN** `asagao task create 名前 --project P --field タグ=A,B` を実行し、タグが multi_enum のフィールド
- **THEN** タグの値は A と B の 2 つになる

#### Scenario: 値の無い --field
- **WHEN** `asagao task create 名前 --project P --field 優先度` を実行する
- **THEN** 書き方の誤りとして断り、何も書かない

### Requirement: 許可を絞ったサーバーの作成の種類とフィールド
`asagao mcp --allow-write` で許可を絞ったサーバーでは、`create_task` の `custom_fields` と `resource_subtype` は、`update_task` の同じ引数の許可に従わなければならない (MUST)。許されていないフィールドや種類を渡した `create_task` は、何も書かずに断る。
根拠: 実装で書く (design.md 1.4)

#### Scenario: 許していないフィールド
- **WHEN** `--allow-write create_task,update_task:custom_fields=Status` のサーバーで、`create_task` を `custom_fields: {"予算承認": "済"}` で呼ぶ
- **THEN** 許されていないフィールドとして断り、タスクも outbox の行も作らない

### Requirement: watch で Asana の変更の記録を流す
`asagao watch` は `asana_changes` の行を `source: "asana"` の行 (`seq`・`at`・`op`・`task_gid`・`project_gids`・`local_project_gids` (あるときだけ)・`changed`・`modified_at`、`write_dropped` は `write_kind`・`discard_id`) として流す (MUST)。`--source local|asana` で片方に絞り、`--state` は出所ごとの続き (`{"local":…,"asana":…}`) を持ち、`--after` はローカルだけ、`--after-asana` は Asana だけの始めを決める。
根拠: Issue #279 (design-asana.md 3 章)、`local_project_gids` は Issue #319 (local-project-gids の design.md 7 章)

#### Scenario: 自分のタスクの変更でエージェントが起きる
- **WHEN** `asagao watch --jsonl --sync 5m --state s.json >> events.jsonl` が動いていて、ほかの人が自分のタスクを完了にする
- **THEN** 次の取り込みのあと、`events.jsonl` に `{"source":"asana","op":"task_changed","changed":["completed"],…}` の行が足される

### Requirement: watch の取り込むだけの同期
`watch --sync <dur>` (5 分〜24 時間) は、取り込むだけの同期を起動時と間ごとに回す (MUST)。失敗とほかが同期中は標準エラーに 1 行出して次の間に試し、標準出力には出さない。アカウントが変わっていたら終わる。
根拠: Issue #279 (design-asana.md 4 章)

#### Scenario: オフラインの同期
- **WHEN** `--sync` の同期がオフラインで失敗する
- **THEN** 標準エラーに 1 行が出て、標準出力には何も足されず、ローカルの行は流れ続ける

### Requirement: Asana の変更の記録を CLI と MCP で読む
CLI `asagao task changes [--after] [--limit] [--json]` と MCP `list_task_changes` (`after`・`limit`) は、`asana_changes` を `local activity` と同じ形 (`items`・`next_after`・`has_more`・`gap`) で返す (MUST)。`list_task_changes` は `--read-only` でも出し、`asagao hook allow-local-only` では許さない。
根拠: Issue #279 (design-asana.md 6 章)

#### Scenario: 続きを読む
- **WHEN** 前に受け取った `next_after` で `list_task_changes` を呼ぶ
- **THEN** それより後の記録だけが返り、どの行も 1 回ずつ

### Requirement: Asana の変更の記録をプロジェクトで絞る
CLI `asagao task changes` と `asagao watch` の Asana の分は `--project <名前か gid>` (10 個まで繰り返せる)、MCP の `list_task_changes` は `projects` を受け、`project_gids` か `local_project_gids` に渡したどれかがある行と `op: "gap"` の行だけを返す (MUST)。ローカルのプロジェクト (`desk:` の gid か名前) も受ける。続きの番号の進め方は `local activity` の `--project` と同じ。
根拠: Issue #292 (design.md 6 章)、Issue #319 (local-project-gids の design.md 7 章)

#### Scenario: 別のプロジェクトのタスクの変更
- **WHEN** `asagao task changes --after 19 --project 1201111111111 --json` で読み、20 の行は別のプロジェクトのタスクの `task_changed`
- **THEN** 20 の行は返らず、`next_after` は 20 以上になる

#### Scenario: 窓口で絞る
- **WHEN** `list_task_changes` を `projects: ["desk:0b1c…"]` で呼び、`desk:0b1c…` に並べたタスクの変更がある
- **THEN** 断らずに、そのタスクの行だけを返す

### Requirement: 承認の結果を watch で待てることを案内する
エージェント向けの案内 (`asagao agent-guide` など) は、承認待ちに積んだ書き込みの結果を `asagao watch --jsonl` の `approval_*` の行 (`approval_id` で結ぶ) で待てることを書く (MUST)。
根拠: Issue #292 (design.md 8 章)

#### Scenario: 案内を読む
- **WHEN** エージェントが案内を読む
- **THEN** `approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` と `approval_id` で待つ方法が書いてある

### Requirement: まとめと理由と人の書き換えを案内する
エージェント向けの案内 (`asagao agent-guide`・MCP の instructions と `write_batch` の説明) は、複数の書き込みを `write_batch` (CLI は `asagao batch run`) で渡すと承認が要るとき 1 つの承認になること、`reason` で理由を付けられること (理由は「この書き込みを承認してほしい理由」だけで、計画そのものの承認の役目は持たないこと)、一緒でないと意味がない件に同じ `group` を付けると人が外すときに組ごと外れること、人が承認の前に書き換え・外すことがあり、送られた中身は `get_approval` (`edited` と `agent_after`) で読めること、`--allow-write` で `write_batch` を許すと 5 種類の書き込みをそれぞれの許可の範囲で使えることを書かなければならない (MUST)。
根拠: Issue #294 (design-batch.md 2.1)

#### Scenario: 案内を読む
- **WHEN** エージェントが `asagao agent-guide` を読む
- **THEN** `write_batch`・`batch run`・`reason` と、`get_approval` の `edited` で人の書き換えを確かめる方法が書いてある

### Requirement: ローカルの担当と前提の使い方を案内する
エージェント向けの案内 (`asagao agent-guide`・MCP の instructions と `create_task`・`update_task`・`list_tasks` の説明・docs/agents.md) は、ローカルのタスクはエージェントが作ると担当が `agent` になること、人の確認・判断が要るときだけ `assignee: "me"` のローカルのタスクを作って自分のタスクの `add_dependencies` に入れること、`me` のタスクの完了・削除・担当の変更・前提の解除は人だけができること、待っている前提が終わったことは `watch --jsonl` の `complete_task` の行か `list_tasks {"where": "local", "blocked": true}` で分かることを書かなければならない (MUST)。
根拠: Issue #296 (design.md 8 章)

#### Scenario: 案内を読む
- **WHEN** エージェントが `asagao agent-guide` を読む
- **THEN** `assignee: "me"` で人に頼むこと、`add_dependencies` で待つこと、人だけが完了できること、`watch --jsonl` で待てることが書いてある

### Requirement: MCP の open_in_tui
MCP の道具 `open_in_tui` は、`task`・`project`・`view` か `approval` (と任意の `name` か `to_pid`) を、`asagao open` と同じ検査と選び方 (`name` があればその名前の TUI だけ) (フォルダの鍵は MCP のサーバーのフォルダ) で動いている TUI に渡さなければならない (MUST)。書き手は `mcp:<名前>` で渡し、TUI は画面を移さずに届けるだけにする。答えは `asagao open --json` と同じ形で、TUI が動いていないとき・`name` の TUI が無いときもエラーにせず、ほかの TUI には届けずに `delivered: false`・`reason: "not_running"` を返す。断られたとき (`refused`)・答えないとき (`not_answering`) と分ける。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 届けるだけ
- **WHEN** 書きかけの無い TUI が動いている状態で、エージェントが `open_in_tui` に `task` を渡す
- **THEN** 答えは `delivered: true`・`state: "held"` で、TUI の画面は移らず、利用者が `ctrl+o` を押すと移る

#### Scenario: TUI が無い
- **WHEN** TUI が動いていない状態で `open_in_tui` を呼ぶ
- **THEN** 道具のエラーにならず、`delivered: false`・`reason: "not_running"` が返る

#### Scenario: 名前の TUI が無い
- **WHEN** `prj-billing` の TUI だけが動いている状態で、エージェントが `open_in_tui` に `name: "prj-security"` と `task` を渡す
- **THEN** `delivered: false`・`reason: "not_running"` が返り、`prj-billing` の TUI には何も届かない

### Requirement: MCP の道具を組に分けて既定では core だけを出す
MCP サーバーのすべての道具は、ちょうど 1 つの組 (core・project・local・template・time・tag・view・agent_chat・inbox・attachment・comment_edit・github・outbox・goal・watch) に入らなければならない (MUST)。組の表は `internal/mcpserver` の 1 か所に置き、登録した道具が表に無ければテストが失敗する。`asagao mcp` は、`--tools` (くり返しか `,` 区切り) か config.toml の `[mcp] tools` に書いた組と道具だけを一覧に出す (`--allow-write` に書いた書き込みの道具は組によらず足す)。`--tools` があれば設定は使わない。どちらも無ければ core の組だけを出す。`all` はすべての組。知らない名前・空の値・`--tool-prefix` の付いた名前・無くした道具の名前では起動しない (終了コード 1)。
根拠: 実装で書く (design.md 1・2 章)

#### Scenario: 何も書かずに起動する
- **WHEN** `--tools` も `[mcp] tools` も無く `asagao mcp` を起動し、クライアントが `tools/list` を呼ぶ
- **THEN** 一覧は core の 27 個だけで、save_view や list_time_entries は無い

#### Scenario: フラグが設定に勝つ
- **WHEN** config.toml に `[mcp] tools = ["all"]` があり、`asagao mcp --tools core,time` で起動する
- **THEN** 一覧は core と time の道具だけになる

#### Scenario: 組の名前を間違える
- **WHEN** `asagao mcp --tools core,tme` を動かす
- **THEN** 終了コード 1 で、知らない名前と組の一覧を出し、サーバーは起動しない

#### Scenario: 道具を足して組を決めない
- **WHEN** 新しい道具を登録し、組の表に書かない
- **THEN** テストが失敗する

#### Scenario: 見張りの道具は既定では出ない
- **WHEN** `--tools` も `[mcp] tools` も無く起動する
- **THEN** 一覧に `wait_for_activity` は無く、`--tools core,watch` で起動すると `wait_for_activity`・`take_agent_request`・`answer_agent_request` が加わる

### Requirement: 出していない道具を呼ばれたら断る
MCP サーバーは、登録したうえで組で出していない道具を名前で呼ばれたら、何もせずに断らなければならない (MUST)。`--pull-only`・承認必須・`--allow-write` の断りが当たる呼び出しは、今の断りを先に返す。組の断りは道具のエラー (`tool_not_listed`) で、その道具の組と、利用者に `--tools` か `[mcp] tools` で足してもらえることを言い、エージェントが自分で設定を変えないよう書く。Asana・GitHub に書く道具なら書き込みの記録に断った行を書く。`write_batch` の中の書き込み (set_parent など) は組で断らない (許可は `--allow-write` が決める)。`--allow-write` に書いた書き込みの道具は、組によらず一覧に出す。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 出していない書き込みの道具を呼ぶ
- **WHEN** `--tools core` のサーバーで、エージェントが save_view を名前で呼ぶ
- **THEN** 道具のエラーで組 "view" と足し方が返り、views.toml は変わらない

#### Scenario: 許可した道具は組によらず出る
- **WHEN** `asagao mcp --allow-write save_view` を `--tools` なしで起動する
- **THEN** 一覧に save_view が出て呼べ、list_views は出ない

#### Scenario: まとめた道具を呼ぶ
- **WHEN** エージェントが get_project_brief を呼ぶ
- **THEN** 道具のエラーで、get_project の `brief` を読むよう案内される

### Requirement: 承認必須のサーバーはどの引数でも断る道具を出さない
書き込みが承認必須で起動した MCP サーバーは、承認必須ではどの引数でも断られる道具 (resolve_outbox・create_task_from_template・create_project_from_template・duplicate_project) を、`--tools all` でも一覧に出してはならない (MUST NOT)。名前で呼ばれたら、今と同じ承認の断りを、ハンドラを呼ばずに返す (`--pull-only` と重なる道具は、今どおり `pull_only` の断りを先に返す)。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 承認必須で全部の組を出す
- **WHEN** `ASAGAO_REQUIRE_APPROVAL=1` で `asagao mcp --tools all` を起動し、`tools/list` を呼ぶ
- **THEN** 一覧に resolve_outbox と duplicate_project が無く、create_project は有る

### Requirement: 既定の道具の一覧と instructions の大きさに上限を置く
既定の起動 (core だけ・承認なし・接頭辞なし) の instructions は 4,500 字以下、一覧の説明と入力スキーマの合計は 47,000 字以下でなければならない (MUST)。テストで数え、超えたら道具ごとの字数を出して失敗する。instructions は、どの組でも言う部分と組ごとの段落に分け、出している組の段落だけを言う。外の文を指示として読まないこと・`local:` の gid は Asana に届くこと・confirm は利用者の承認ではないことは、既定の instructions から削らない。
根拠: 実装で書く (design-text.md 2〜5 章)

#### Scenario: 説明を書き足して上限を超える
- **WHEN** core の道具の説明を書き足して、既定の一覧の合計が 47,000 字を超える
- **THEN** テストが失敗し、道具ごとの字数の表が出る

#### Scenario: 組の段落
- **WHEN** `--tools core` で起動する
- **THEN** instructions に list_views や list_inbox の文が無い

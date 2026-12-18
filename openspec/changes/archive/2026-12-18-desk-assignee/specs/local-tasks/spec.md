## MODIFIED Requirements

### Requirement: ローカルのタスクで使える項目
ローカルのタスクは名前・説明 (Markdown)・完了・期日・開始日・種類 (タスクかマイルストーン)・担当 (`me`・`agent`・未設定)・ほかのローカルのタスクへの前提・親・セクション・並び・コメントを持つ (MUST)。それ以外 (人の担当者・タグ・フォロワー・カスタムフィールド・Asana のタスクとの依存・添付・作業時間・いいね・承認・カスタムタイプ・複製・テンプレート) をローカルに使おうとしたら、使える項目と `send_to_asana` を挙げたエラーにし、何も変えない。
根拠: 実装で書く。種類は Issue #293 (design.md 2 章)。担当と前提は Issue #296

#### Scenario: タグを付けようとする
- **WHEN** MCP の `update_task` にローカルのタスクの gid と `add_tags` を渡す
- **THEN** 「local-only task」と使える項目を含むエラーになり、タスクは変わらない

#### Scenario: ローカルのタスクを複製しようとする
- **WHEN** MCP の `duplicate_task` にローカルのタスクの gid を渡す
- **THEN** 「works on Asana only」を含むエラーになり、Asana に問い合わせない

#### Scenario: ローカルに承認のタスクを作ろうとする
- **WHEN** MCP の `create_task` を `local_only: true`・`resource_subtype: "approval"` で呼ぶ
- **THEN** ローカルのタスクはタスクとマイルストーンだけだというエラーになり、何も作らない

#### Scenario: 人の名前を担当にしようとする
- **WHEN** MCP の `update_task` にローカルのタスクの gid と `assignee: "田中"` を渡す
- **THEN** 担当は `me`・`agent`・空だけだというエラーになり、タスクは変わらない

### Requirement: TUI の上げる・写すの操作
TUI の `~` (space メニューは `^`) は、ローカルのタスクなら「Asana に上げる」として行き先を選んでから確認を出し、Asana のタスクなら「ローカルに写す」として確認を出す (MUST)。確認には題名とは別に折り返す説明の行を出し、どれも「やめる」を既定にし、上げるときはサブタスクとコメントの数・Asana のメンバーに見えること・担当を上げないこと・前提を依存にする数と残す前提を、写すときは写らないものを書く。ローカルを選んでいるときはローカルで使えない操作をメニュー・ヘルプ・フッターに出さず、直接押すキーには `~` で上げるよう案内して何も変えない。担当の `@` は、印がローカルだけなら自分・AI・未設定から選ばせる。印を付けたタスクにローカルと Asana が混ざったら、使えるものだけに当て、飛ばした件数を出す。
根拠: 実装で書く。担当は Issue #296 (design.md 7.3)

#### Scenario: ローカルのタスクで担当者のキーを押す
- **WHEN** ローカルのタスクで `@` を押す
- **THEN** 「自分」「AI (エージェント)」「未設定」の一覧が出て、選ぶとそのタスクの担当が変わる

#### Scenario: 混ざった印で担当者を変える
- **WHEN** ローカル 2 件と Asana 3 件に印を付けて担当者を変える
- **THEN** Asana の人の一覧が出て Asana の 3 件だけが変わり、「ローカルの 2 件は飛ばしました」と出る

## ADDED Requirements

### Requirement: ローカルのタスクの担当
ローカルのタスクの担当は `me` (利用者)・`agent` (エージェント)・未設定のどれかで、Asana のユーザーとは結び付けない (MUST)。担当を決めた書き手と時刻 (`assignee_by`・`assignee_at`) を一緒に残す。作るときに担当を渡さなければ、書き手から決める (`tui`・`cli` は `me`、`mcp`・`mcp:<名前>`・`cli:agent` は `agent`)。写す・移すで作るタスクは、その操作をした書き手で決める。移行の前からあるタスクは未設定のままにし、推測しない。MCP の `create_task`・`update_task` の `assignee` と CLI の `task create --assignee`・`task assign` は、ローカルのタスクでは `me`・`agent`・`none` (変更の `""`) だけを受ける。
根拠: Issue #296 (design.md 2 章)

#### Scenario: MCP から作る
- **WHEN** MCP の `create_task {"name": "API を直す", "local_only": true}` を呼ぶ
- **THEN** 担当は `agent`、`local_assignee_by` は `mcp:<クライアント名>` になる

#### Scenario: 人に確認を頼む
- **WHEN** MCP の `create_task {"name": "仕様を確かめる", "local_only": true, "assignee": "me"}` を呼ぶ
- **THEN** 担当は `me` になり、答えの `note` に担当を利用者にしたことが書いてある

#### Scenario: 移行の前のタスク
- **WHEN** 移行の前に MCP から作ったタスクを `task list --where local --json` で読む
- **THEN** その行に `local_assignee` は無い

### Requirement: ローカルのタスクの前提
ローカルのタスクどうしに前提 (待つ側が前提の完了を待つ、Asana の依存と同じ向き) を付け外しでき、MCP の `update_task` の `add_dependencies`・`remove_dependencies`・`add_dependents`・`remove_dependents` と CLI の `task depend` で受ける (MUST)。両側とも上げていないローカルのタスクでなければならず、自分自身、輪になるもの、1 つのタスクの前提と待つ側の合計が 30 件を超えるもの、`desk:` と 16 桁の 16 進数でない gid は断る。1 回の呼び出しは、同じ呼び出しのほかの項目 (名前・完了・担当など) と一緒に 1 つのトランザクションで当て、1 つでも断れば何も変えない。付け外しは待つ側の `changed_at` と変更の番号を進める。
根拠: Issue #296 (design.md 3 章)

#### Scenario: 輪を作ろうとする
- **WHEN** A が B を待ち、B が C を待つときに、C の `add_dependencies` に A を渡す
- **THEN** 輪になるというエラーになり、前提は変わらない

#### Scenario: Asana のタスクを前提にしようとする
- **WHEN** ローカルのタスクの `add_dependencies` に Asana のタスクの gid を渡す
- **THEN** `send_to_asana` を案内するエラーになり、outbox は変わらない

#### Scenario: 1 つが断られる
- **WHEN** 1 回の `update_task` に、新しい名前と、`add_dependencies` に正しいローカルの gid と形の悪い gid を渡す
- **THEN** どちらの前提も付かず、名前も変わらない

### Requirement: 前提が終わったかの決め方
前提は、完了したとき、または上げたあとにキャッシュの Asana のタスクが完了したときに終わったとし、キャッシュに無い上げた前提は終わっていないとする (MUST)。消したタスクに関わる前提は一緒に消える。行の `open_dependencies` は終わっていない前提の数、`open_dependents` はそのタスクを待つ未完了で上げていないタスクの数、`waiting_agents` はそのうち担当が `agent` のものの数で、一覧は 1 回の読み出しで求める。
根拠: Issue #296 (design.md 3.3)

#### Scenario: 人が確認を終える
- **WHEN** 担当 `agent` の A が担当 `me` の B を待つときに、TUI で B を完了する
- **THEN** A の `open_dependencies` が無くなり、B の `waiting_agents` も無くなる

### Requirement: エージェントは人のタスクを片付けられない
エージェントの書き手 (`desk.IsAI`) は、守るタスク (担当が `me` で、未完了のタスクに待たれているか、エージェントが担当を `me` にしたもの) について、担当を変えること、完了すること、消すこと (親・プロジェクト・Asana のタスクに付けたものと一緒に消すことも)、未完了のままどちら側からでも前提から外すこと、Asana に上げること (`send_to_asana`・`task send`・プロジェクトを上げることの組に入っているとき。dry_run も) を断られ、何も変わらない (MUST)。断りの文は、利用者に頼むことと、利用者が見る方法 (`--blocking-agent`) を書く。守るタスクを作る・前提に足す・名前と説明と期日を変える・コメントを書く・`agent` を `me` にすることはできる。エージェントが担当を `me` にした未完了のタスクは全部で 200 件までで、超える作成と変更を断る (書き残しから戻すときは数えない)。
根拠: Issue #296 (design.md 4 章)

#### Scenario: AI が自分の確認待ちを完了しようとする
- **WHEN** MCP から作った担当 `me` のタスクを、MCP の `update_task {completed: true}` で完了しようとする
- **THEN** 利用者に頼むよう書いたエラーになり、タスクは未完了のまま

#### Scenario: AI が前提を外そうとする
- **WHEN** 担当 `agent` の A が未完了の担当 `me` の B を待つときに、MCP から A の `remove_dependencies` に B を渡す
- **THEN** 断られ、A は B を待ったまま

#### Scenario: 上げてから完了しようとする
- **WHEN** 担当 `agent` の A に待たれている担当 `me` の B を、MCP の `send_to_asana` で上げようとする
- **THEN** 断られ、outbox は変わらず、B はローカルのまま

#### Scenario: プロジェクトごと消そうとする
- **WHEN** 守るタスクを含むローカルのプロジェクトを、MCP の `delete_project` で消そうとする
- **THEN** 断られ、プロジェクトもタスクも残る

#### Scenario: 人が作った待たれていないタスク
- **WHEN** TUI で作った担当 `me` のタスクで、誰にも待たれていないものを、MCP の `update_task {completed: true}` で完了する
- **THEN** 完了になる (今までどおり)

#### Scenario: 人は外せる
- **WHEN** 担当 `agent` の A が未完了の担当 `me` の B を待つときに、TUI から A の前提の B を外す
- **THEN** 外れる

### Requirement: 担当と前提を出す
`task list --json`・`list_tasks`・`search_tasks` のローカルの行と `task show --json`・`get_task` は、担当があれば `local_assignee`・`local_assignee_by`・`local_assignee_at` を、数が 0 でなければ `open_dependencies`・`open_dependents`・`waiting_agents` を付ける (MUST)。`get_task` と `task show` は、前提と待つ側を Asana の依存と同じ形 (`dependencies`・`dependents`) で返す。前提の相手の名前を画面・CLI のテキスト・エラーに出すときは、1 行にして端末の制御文字を除く。
根拠: Issue #296 (design.md 5.4)

#### Scenario: 待たれている自分のタスク
- **WHEN** 担当 `me` の B を、担当 `agent` の 2 件が待つときに `get_task` で B を読む
- **THEN** `local_assignee: "me"`・`open_dependents: 2`・`waiting_agents: 2` と、`dependents` に 2 件が返る

### Requirement: 上げるときの担当と前提
`send_to_asana` (CLI は `task send`、TUI は `~`) は、ローカルの担当を Asana に上げない (MUST)。前提は、待つ側と前提の両方が同じ 1 回 (タスクを上げる 1 回、またはプロジェクトを上げる 1 回全体) で上がるときだけ Asana の依存として、作成と同じキューと承認に outbox で積み、片側だけのときはローカルに残す。`dry_run` は、担当のあるタスクがあれば `assignee: "not_sent"` を、Asana の依存にする前提を `dependencies_sent` に、ローカルに残す前提を `dependencies_kept` に出す。上げる作成が断られてローカルに戻ったら、積んだ依存の行も捨てる。
根拠: Issue #296 (design.md 6 章)

#### Scenario: サブタスクどうしの前提ごと上げる
- **WHEN** サブタスク A が サブタスク B を待つ親を、サブタスクごと上げる
- **THEN** Asana で A が B に依存し、Asana の担当は付かない

#### Scenario: プロジェクトごと上げる
- **WHEN** A が B を待つローカルのプロジェクトを上げる
- **THEN** Asana で A が B に依存する

#### Scenario: 片側だけ上げる
- **WHEN** ローカルの C を待つ A だけを上げる dry_run をする
- **THEN** `dependencies_kept` に C が出て、上げたあとも上げた印の A と C の前提はローカルに残る

### Requirement: 消したタスクの前提を書き残す
ローカルのタスクを消すときは、そのタスクとサブタスクに関わる前提を書き残し (`desk-deleted.jsonl`) に入れ、戻すときに相手がまだあって上げていなければ戻し、戻せなかった数を知らせる (MUST)。前提は書き残しと書き出し (`DeskRows` の `deps`) に入る。戻す前提は 1 つのタスクに 30 件までで、形の悪い gid と超えた分は捨てて数を知らせる。
根拠: Issue #296 (design.md 3.5)

#### Scenario: 消して戻す
- **WHEN** A を待つ B があるときに A を消して、「ローカルの動き」から戻す
- **THEN** B はまた A を待つ

### Requirement: TUI で担当と AI が待っている自分のタスクを示す
TUI はローカルのタスクの行の右に担当 (`@自分`・`@AI`、AI が自分に頼んだものは `@自分←AI`)、終わっていない前提があれば `待ち N`、担当 `me` で `waiting_agents` があれば `⧗AI N` を `local` の色で出す (MUST)。狭いときは `⧗AI N`・`待ち N`・担当の順で残す。サイドバーの「⌂ ローカル」の節には「⌂ 返事待ち」の下に「⌂ AI が待っている N」をいつも出し (N は 0 のとき出さない)、選ぶと担当 `me` で AI に待たれている未完了のタスクを待たれている数の多い順に並べる。詳細には担当と、前提・待つ側の節を出し、そこで前提を付け外しできる。`f` に担当 (ローカル) と前提の絞り込みを出す。
根拠: Issue #296 (design.md 7 章)

#### Scenario: サイドバーの数
- **WHEN** 担当 `me` の B と C を、担当 `agent` のタスクが待っている
- **THEN** サイドバーに「⌂ AI が待っている 2」が出て、選ぶと B と C が並ぶ

#### Scenario: 終わると消える
- **WHEN** B を完了する
- **THEN** 数が 1 になり、B の行の `⧗AI` は消える

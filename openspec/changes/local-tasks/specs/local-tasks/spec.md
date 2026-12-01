## ADDED Requirements

### Requirement: 手元のデータの置き場所と ID
手元だけのプロジェクト・セクション・タスク・コメントは、キャッシュの表とは別の `desk_*` の表に置き、gid は `desk:` と 16 桁の 16 進数 (crypto/rand の 8 バイト) にする (MUST)。判定は `internal/domain/gid` の `IsDesk` で行い、`IsLocal` は `desk:` に対して false を返す。手元のデータはワークスペースとアカウントに結び付けない。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 手元のタスクを作る
- **WHEN** 手元のプロジェクトにタスクを作る
- **THEN** gid は `desk:` で始まり、`tasks` の表にも outbox にも行が増えない

### Requirement: 手元はオフラインでもログインなしでも使える
手元の読み書きは、オフラインでも、Asana にログインしていなくてもできる (MUST)。Asana に問い合わせない。
根拠: 実装で書く

#### Scenario: ログインしていない
- **WHEN** 一度もログインしていない状態で `asagao project create メモ --local-only` と `asagao task create 下書き --project メモ` を実行する
- **THEN** どちらも成功し、`task list --where local` に出る

### Requirement: 手元のタスクで使える項目
手元のタスクは名前・説明 (Markdown)・完了・期日・開始日・親・セクション・並び・コメントを持つ (MUST)。担当者・タグ・フォロワー・カスタムフィールド・依存・添付・作業時間・いいね・承認・カスタムタイプを変えようとしたら、使える項目と `send_to_asana` を挙げたエラーにし、何も変えない。MCP の `assignee: "me"` だけは何もせずに受け付ける。
根拠: 実装で書く

#### Scenario: タグを付けようとする
- **WHEN** MCP の `update_task` に手元のタスクの gid と `add_tags` を渡す
- **THEN** 「local-only task」と使える項目を含むエラーになり、タスクは変わらない

### Requirement: 作り先の決め方
タスクの作成は、親が手元なら手元に、プロジェクトが手元のプロジェクトなら手元に、`local_only` (CLI は `--local-only`) だけを指定したら手元のプロジェクト「作業メモ」(無ければ同じトランザクションで作る) に作る (MUST)。`local_only` と Asana のプロジェクトか親を一緒に指定したらエラーにする。どれでもなければ今までどおり Asana に作る。プロジェクトの名前が手元と Asana の両方に当たるときは、候補に印を付けてエラーにする。
根拠: 実装で書く

#### Scenario: 親が手元
- **WHEN** MCP の `create_task` に `parent: "desk:…"` だけを渡す (`local_only` なし)
- **THEN** 親と同じ手元のプロジェクトにサブタスクができ、outbox は変わらない

#### Scenario: 同じ名前のプロジェクト
- **WHEN** 手元と Asana の両方に「新居」という名前のプロジェクトがあり、`create_task` に `project: "新居"` を渡す
- **THEN** 両方を候補に挙げたエラーになり、どちらにも作らない

### Requirement: 書いた入り口と時刻を残す
手元への書き込みは、同じトランザクションで `changed_at`・`changed_by` (`tui`・`cli`・`mcp:<クライアント名>`)・活動の記録 (`desk_activity`、新しい 500 件)・変更の番号 (`desk_meta.rev`) を更新する (MUST)。作成では `created_at`・`created_by` も書く。
根拠: 実装で書く

#### Scenario: MCP から完了にする
- **WHEN** Claude Code から MCP の `update_task` で手元のタスクを完了にする
- **THEN** タスクの `changed_by` が `mcp:claude-code` になり、活動の記録に「完了」が 1 件増え、`rev` が 1 増える

### Requirement: MCP のツールが手元を扱う
MCP の `create_task`・`update_task`・`delete_task`・`move_task`・`set_parent`・`add_comment`・`update_comment`・`delete_comment`・`get_task`・`list_tasks`・`search_tasks`・`list_projects`・`create_project`・`update_project`・`sync_status` は、`desk:` の gid と手元のプロジェクトをそのまま扱う (MUST)。`create_task` と `create_project` は `local_only` を、`list_tasks` は `where` (`local`・`asana`、省くと両方) を受け取る。手元のタスクとプロジェクトの出力には `local_only: true` を付け、書き込みの出力は `sent: false`・`local_only: true` と、Asana に送らないことを書いた `note` を返す。
根拠: 実装で書く

#### Scenario: 作業メモを作って消す
- **WHEN** `create_task {"name": "手順", "local_only": true}` で作り、その gid を親にサブタスクを 2 つ作り、親を `delete_task` で消す
- **THEN** 親とサブタスクが消え、outbox にも Asana にも何も行かず、`list_tasks {"where": "local"}` に出ない

#### Scenario: 手元だけを一覧する
- **WHEN** 手元のタスク 2 件と Asana のタスク 3 件があるとき `list_tasks {"where": "local"}` を呼ぶ
- **THEN** 手元の 2 件だけを `local_only: true` 付きで返す

### Requirement: 上げた後の古い gid
上げた後 (`sent_to` がある) の手元の gid で読むと、上げた先のタスクを、上げたことを書いた `note` 付きで返す (MUST)。書き込みは行わず、上げた先の gid を挙げたエラーにする。上げている途中 (`sent_to` が `local:`) も同じく書き込みをエラーにする。
根拠: 実装で書く

#### Scenario: 上げた後にコメントを足そうとする
- **WHEN** 上げて本物の gid `1209…` になった手元のタスクの古い gid に `add_comment` を呼ぶ
- **THEN** `1209…` を挙げたエラーになり、Asana にもキャッシュにもコメントは増えない

### Requirement: Asana に上げる
`send_to_asana` (CLI は `task send`、TUI は `u`) は、手元のタスクと (既定で) サブタスク・コメントを、1 つのトランザクションでキャッシュに `local:` のタスクとして作り、`create_task`・`add_comment` を outbox に積み、手元の行に `sent_to` (その `local:` の gid) を書く (MUST)。途中で失敗したら何も積まず、手元も変えない。行き先は `project` (と `section`)・`parent`・`my_tasks` のどれか 1 つを必ず指定させ、`.asana.json` などから推測しない。説明とコメントは app が Markdown から Asana の形に変える。オンラインならその場で送る。返り値は上げた先の gid と、手元の gid ごとの行き先 (`moved`)。
根拠: 実装で書く

#### Scenario: サブタスクごと上げる
- **WHEN** サブタスク 2 件・コメント 1 件を持つ手元のタスクを、オンラインで `send_to_asana {"gid": "desk:…", "project": "API 移行"}` で上げる
- **THEN** Asana に親・サブタスク 2 件・コメント 1 件ができ、`moved` に 3 つの対応が入り、手元のプロジェクトの一覧から消える

#### Scenario: 行き先がない
- **WHEN** `send_to_asana` に `gid` だけを渡す
- **THEN** `project`・`parent`・`my_tasks` のどれかが要るというエラーになり、何も積まない

### Requirement: 上げたタスクの片付け
作成が送れて `local:` の gid が本物に付け替わったら、同じトランザクションで手元の `sent_to` を本物の gid にし、手元の中身を消して gid・名前・行き先だけを残す (MUST)。push の後・起動のとき・手元を読むときに、`sent_to` が `local:` のままの手元のタスクを調べ、キャッシュにも送った記録にもその `local:` が無ければ (作成を取り消した・捨てた)、利用者に聞かずに手元に戻し、活動の記録に残す。送った記録だけがあれば付け替える。
根拠: 実装で書く

#### Scenario: 上げる作成を取り消した
- **WHEN** オフラインで上げたあと、「未送信の変更」(!) でその作成を取り消す
- **THEN** 手元のタスクは中身ごと手元のプロジェクトに戻り、「最近の手元」に「上げられなかったので手元に戻しました」が出る

#### Scenario: 送ったか分からない
- **WHEN** 上げた作成の POST が 502 で失敗し、照合でも見つからない
- **THEN** 手元のタスクは上げている途中のまま残り、次の同期の照合の結果で付け替えか手元に戻すかが決まる

### Requirement: 手元のプロジェクトを上げる
手元のプロジェクトを上げるのはオンラインのときだけにする (MUST)。先に `sending_since` に時刻を書いてから Asana にプロジェクトを作り、5xx や接続切れのときは同じ名前でその時刻より後に作られたプロジェクトを探して使う。見つからなければ作り直さず、手元のままにする。作れたらセクションを名前で作り、タスクを 1 つずつ上げる。全部が付け替わったら手元のプロジェクトを印だけにし、手元に戻ったタスクがあればプロジェクトを手元に残す。
根拠: 実装で書く

#### Scenario: 作った後に接続が切れた
- **WHEN** プロジェクトの作成が接続切れで失敗したが、Asana にはできている
- **THEN** そのプロジェクトを使い、もう一度は作らない

### Requirement: 手元に写す・移す
`copy_to_local` (CLI は `task copy-local`、TUI は `u`) は、キャッシュにある Asana のタスクを、説明 (Markdown にする)・サブタスク・コメント (書いた人と時刻を本文の先頭に) ごと、1 つのトランザクションで手元に作る (MUST)。`remove_from_asana` のときは、同じトランザクションで Asana のタスクの削除を outbox に積む。削除を取り消しても手元の写しは残す。CLI は `--remove-from-asana` に `--yes` を求め、TUI は「やめる」を既定にした確認を出し、MCP は破壊的な操作の印を付ける。
根拠: 実装で書く

#### Scenario: 移す
- **WHEN** TUI で Asana のタスクに `u` を押し、「手元に移す」を選ぶ
- **THEN** 手元の「作業メモ」に写しができ、outbox に `delete_task` が 1 件積まれる

### Requirement: 手元を消すときは書き残す
手元のタスク・プロジェクトを消すときは、消す前に中身を `<データ>/asagao/backups/desk-deleted.jsonl` (0600、追記、fsync) に書き、書けなければ消さない (MUST)。TUI は「やめる」を既定にした確認を、CLI の `task rm`・`project rm` は `--yes` を求める。MCP の `delete_project` は手元のプロジェクトだけを消し、Asana のプロジェクトはエラーにする。
根拠: 実装で書く

#### Scenario: 書き残せない
- **WHEN** backups のフォルダに書けない状態で手元のタスクを消す
- **THEN** エラーになり、タスクは残る

### Requirement: 書き出し
`asagao local export [--output <file>]` は、手元のプロジェクト・セクション・タスク・コメントを JSON で書き出す (MUST)。ファイルは 0600 で作る。上げた印だけの行は書き出さない。
根拠: 実装で書く

#### Scenario: ファイルに書き出す
- **WHEN** `asagao local export --output desk.json` を実行する
- **THEN** 0600 の `desk.json` に、手元のプロジェクトごとのタスクとコメントが入る

### Requirement: TUI で手元をひと目で分ける
TUI はサイドバーのマイタスク・受信トレイの下に「⌂ 手元」の節 (「⌂ 最近の手元」と手元のプロジェクト) を出し、手元のものに `⌂` の印と `local` の色 (青) を付ける (MUST)。手元のプロジェクトのペインの題名に「Asana には送りません」を出し、タスクの行に最後に変えた人 (AI・CLI・あなた) と時刻を出す。上げている途中のタスクは `⇡ 名前 → 行き先` と薄い字で出す。手元のものに未送信の `↑` は付けない。
根拠: 実装で書く

#### Scenario: エージェントが作ったタスク
- **WHEN** MCP からタスクが作られた手元のプロジェクトを開く
- **THEN** そのタスクの行に「AI」と時刻が出る

### Requirement: TUI はほかのプロセスの手元の変更に気づく
TUI は 2 秒ごとに `desk_meta.rev` を読み、変わっていたら開いている手元の一覧と「最近の手元」を読み直し、フッターに変わった件数を一時的に出す (MUST)。ヘッダーの右に、最後のエージェントによる手元の変更 (`⌂ AI 2分前`) を、10 分以内なら `local` の色で、24 時間以内なら薄い字で出す。
根拠: 実装で書く

#### Scenario: MCP が完了にした
- **WHEN** TUI で手元のプロジェクトを開いているあいだに、MCP からそのタスクが完了にされる
- **THEN** 2 秒以内に一覧の印が ☑ になり、フッターに「AI が手元のタスクを 1 件変えました」が出る

### Requirement: TUI の上げる・写すの操作
TUI の `u` (space メニューは `^`) は、手元のタスクなら行き先を選んでから確認を出して上げ、Asana のタスクなら「やめる・手元に写す・手元に移す」の確認を出す (MUST)。確認はどれも「やめる」を既定にし、上げるときはサブタスクとコメントの数と、Asana のメンバーに見えることを書く。手元のタスクで手元では使えない操作を選ぶと、`u` で上げるよう案内し、何も変えない。
根拠: 実装で書く

#### Scenario: 手元のタスクで担当者を選ぶ
- **WHEN** 手元のタスクで `@` を押す
- **THEN** 「手元のタスクには使えません。u で Asana に上げてから設定してください」と出て、何も変わらない

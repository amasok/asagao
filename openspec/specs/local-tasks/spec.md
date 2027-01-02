# local-tasks (ローカルだけのプロジェクトとタスク)

## Purpose

この PC にだけ置き、Asana に送らない「ローカル」のプロジェクト・セクション・タスク・コメント (`desk:`) の基準 (Issue #99)。持てる項目、同期・初期化・アカウントの切り替えで消えないこと、Asana との行き来 (上げる・写す・参照で並べる) と失敗したときに戻すこと (Asana が断ったタスクの下に作ったものも。Issue #472)、確認で見せたものだけを上げて消すこと、担当と前提、返事待ち、だれが直せる・消せるかを担う。
ローカルへの変更の記録 (ローカルの動き) も担う。見せ方、外から読むこと (`local activity`・`watch`)、消したものと変えた項目を前の値に戻すこと (Issue #329) を含む。
GitHub に送ることは github-write、上げる確認で語を知らせることは write-flow、結んだ PR の見せ方は github-pr-review、キーの決め方は tui-keys が扱う。
今の実装は `internal/store` (desk*.go)・`internal/app` (desk*.go)・`internal/domain/desk`・各入り口。利用者向けは docs/local.md。

## Requirements

### Requirement: ローカルのデータの置き場所と ID
ローカルだけのプロジェクト・セクション・タスク・コメントは、キャッシュの表とは別の `desk_*` の表に置き、gid は `desk:` と 16 桁の 16 進数 (crypto/rand の 8 バイト) にする (MUST)。判定は `internal/domain/gid` の `IsDesk` で行い、`IsLocal` は `desk:` に対して false を返す。ローカルのデータはワークスペースとアカウントに結び付けない。ローカルの表には外部キーの動作 (CASCADE) を付けない。
根拠: 実装で書く (design.md 1 章)

#### Scenario: ローカルのタスクを作る
- **WHEN** ローカルのプロジェクトにタスクを作る
- **THEN** gid は `desk:` で始まり、`tasks` の表にも outbox にも行が増えない

#### Scenario: プロジェクトの行を置き換える
- **WHEN** `INSERT OR REPLACE` でローカルのプロジェクトの行を書き直す
- **THEN** その中のタスクとコメントは残る

### Requirement: ローカルはオフラインでもログインなしでも使える
ローカルの読み書きは、オフラインでも、Asana にログインしていなくてもできる (MUST)。Asana に問い合わせない。
根拠: 実装で書く

#### Scenario: ログインしていない
- **WHEN** 一度もログインしていない状態で `asagao project create メモ --local-only` と `asagao task create 下書き --local-only --project メモ` を実行する
- **THEN** どちらも成功し、`task list --where local` に出る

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

### Requirement: 作り先の決め方
タスクの作成は、親がローカルならローカルに作る (MUST)。`local_only` (CLI は `--local-only`) を指定したら、プロジェクトの名前をローカルのプロジェクトの中だけから解決し、省いたら「作業メモ」(`desk_meta` に覚えた gid。無ければ同じトランザクションで作る) に作る。`local_only` を指定しないときは、プロジェクトの名前を Asana のプロジェクトの中だけから解決し、今までどおり Asana に作る (ローカルのプロジェクトの `desk:` の gid を渡したときだけローカル)。`local_only` と Asana の親を一緒に指定したらエラーにする。
根拠: 実装で書く

#### Scenario: 親がローカル
- **WHEN** MCP の `create_task` に `parent: "desk:…"` だけを渡す (`local_only` なし)
- **THEN** 親と同じローカルのプロジェクトにサブタスクができ、outbox は変わらない

#### Scenario: 部分一致で反対側に作らない
- **WHEN** ローカルに「作業メモ」が無く、Asana に「作業メモ 2024」があるとき、`create_task` に `local_only: true` と `project: "作業メモ"` を渡す
- **THEN** ローカルに当たるプロジェクトが無いというエラーになり、Asana には何も作らない

#### Scenario: 作業メモの名前を変えた
- **WHEN** 利用者が「作業メモ」を「メモ」に名前を変えたあと、`create_task {"local_only": true}` を呼ぶ
- **THEN** 「メモ」に作られ、新しい「作業メモ」はできない

### Requirement: 書いた入り口と時刻を残す
ローカルへの書き込みは、同じトランザクションで `changed_at`・`changed_by` (`tui`・`cli`・`cli:agent`・`mcp:<クライアント名>`・Chrome の拡張は `chrome`)・活動の記録 (`desk_activity`、新しい 500 件)・変更の番号 (`desk_meta.rev`) を更新する (MUST)。作成では `created_at`・`created_by` も書く。CLI は `ASAGAO_ACTOR=agent` かエージェントの中で動いている印があれば `cli:agent` にする。付け替えとローカルに戻す処理でも記録と番号を更新する。
根拠: 実装で書く

#### Scenario: MCP から完了にする
- **WHEN** Claude Code から MCP の `update_task` でローカルのタスクを完了にする
- **THEN** タスクの `changed_by` が `mcp:claude-code` になり、活動の記録に「完了」が 1 件増え、`rev` が 1 増える

### Requirement: 同時の編集でローカルの変更を黙って失わない
`Desk.UpdateTask` に読んだときの `changed_at` が渡され、保存のときに違っていたら、渡された内容で保存したうえで、上書きされた側の内容を `backups/desk-overwritten.jsonl` に書き、上書きしたことを知らせる (MUST)。利用者に選ばせない。タスクが消されていた・上げている途中で書き込みが断られたときも、渡された内容を同じファイルに書き、保存できなかったことと場所を知らせる。
根拠: 実装で書く

#### Scenario: エディタで編集中に AI が説明を変えた
- **WHEN** TUI でエディタを開いている間に MCP がそのタスクの説明を変え、そのあと利用者が保存する
- **THEN** 利用者の説明が残り、AI の説明は `desk-overwritten.jsonl` に入り、フッターに知らせが出る

#### Scenario: エディタで編集中に AI が消した
- **WHEN** TUI でエディタを開いている間に MCP がそのタスクを `delete_task` で消し、そのあと利用者が保存する
- **THEN** 書いた本文は `desk-overwritten.jsonl` と一時ファイルに残り、フッターに保存できなかった理由と場所が出る

### Requirement: MCP のツールがローカルを扱う
MCP の `create_task`・`update_task`・`delete_task`・`move_task`・`set_parent`・`add_comment`・`update_comment`・`delete_comment`・`create_section`・`rename_section`・`move_section`・`delete_section`・`get_task`・`get_project`・`list_tasks`・`search_tasks`・`list_projects`・`create_project`・`update_project`・`sync_status` は、`desk:` の gid とローカルのプロジェクトを扱う (MUST)。それ以外のツールに `desk:` の gid かローカルのプロジェクトが渡ったら、Asana に問い合わせずに共通のエラーにする。`create_task` と `create_project` は `local_only` を受け取る。
根拠: 実装で書く

#### Scenario: 作業メモを作って消す
- **WHEN** `create_task {"name": "手順", "local_only": true}` で作り、その gid を親にサブタスクを 2 つ作り、親を `delete_task` で消す
- **THEN** 親とサブタスクが消え、outbox にも Asana にも何も行かず、`list_tasks {"where": "local"}` に出ない

### Requirement: MCP と CLI の where
`list_tasks` と `search_tasks` (CLI は `task list`・`search` の `--where`) は `where` (`asana`・`local`・`all`) を受け取る (MUST)。既定は `list_tasks` が `asana` (今の出力を変えない)、`search_tasks` が `all`。`local`・`all` ではローカルのタスクに担当者の既定 (`me`) を当てない。
根拠: 実装で書く

#### Scenario: ローカルだけを一覧する
- **WHEN** 担当者のいないローカルのタスク 2 件と、自分が担当の Asana のタスク 3 件があるとき `list_tasks {"where": "local"}` を呼ぶ
- **THEN** ローカルの 2 件だけを `local_only: true` 付きで返す

#### Scenario: where を省く
- **WHEN** 同じ状態で `list_tasks {}` を呼ぶ
- **THEN** 今までどおり Asana の 3 件だけを返す

### Requirement: ローカルの出力の形
MCP と CLI の `--json` は、ローカルのタスクとプロジェクトに `local_only: true`・`changed_by`・`changed_at` を付ける (MUST)。ローカルへの書き込みの出力は `sent: false`・`local_only: true` と、送るものが無いことを書いた `note` を返し、push をしない。
根拠: 実装で書く

#### Scenario: ローカルのタスクを完了にする
- **WHEN** `update_task {"gid": "desk:…", "completed": true}` を呼ぶ
- **THEN** `{"task_gid": "desk:…", "sent": false, "local_only": true, "note": …}` を返し、Asana に問い合わせない

### Requirement: 上げた後の古い gid
上げた後 (`sent_to` が本物の gid) のローカルの gid で読むと、上げた先のタスクを、上げたことを書いた `note` と、上げずに残したコメントを移したメモのタスクの gid (`memo_task`) 付きで返す (MUST)。上げた先がキャッシュに無ければ、オンラインなら Asana から取り、オフラインなら上げた先の gid だけを返す。書き込みは行わず、上げた先の gid を挙げたエラーにする。上げている途中 (`sent_to` が `local:`) も書き込みをエラーにする。
根拠: 実装で書く

#### Scenario: 上げた後にコメントを足そうとする
- **WHEN** 上げて本物の gid `1209…` になったローカルのタスクの古い gid に `add_comment` を呼ぶ
- **THEN** `1209…` を挙げたエラーになり、Asana にもキャッシュにもコメントは増えない

### Requirement: Asana に上げる
`send_to_asana` (CLI は `task send`、TUI は `~`) は、1 つのトランザクションで、ローカルのタスクと (既定で) サブタスクをキャッシュに `local:` のタスクとして作って `create_task` を outbox に積み、ローカルの行に `sent_to` (その `local:` の gid) を書く (MUST)。途中で失敗したら何も積まず、ローカルも変えない。行き先は `project` (と `section`)・`parent`・`my_tasks` のどれか 1 つを必ず指定させ、推測しない。返り値は上げた先の gid、ローカルの gid ごとの行き先 (`moved`)、ローカルに残したもの (`kept_local`)。
根拠: 実装で書く

#### Scenario: サブタスクごと上げる
- **WHEN** サブタスク 2 件・コメント 1 件を持つローカルのタスクを、オンラインで `send_to_asana {"gid": "desk:…", "project": "API 移行"}` で上げる
- **THEN** Asana に親とサブタスク 2 件ができ、`moved` に 3 つの対応が入り、コメントはローカルに残って `kept_local` に入る

#### Scenario: 行き先がない
- **WHEN** `send_to_asana` に `gid` だけを渡す
- **THEN** `project`・`parent`・`my_tasks` のどれかが要るというエラーになり、何も積まない

### Requirement: 上げるのは 1 回だけ
上げる権利は、書き込みのトランザクションの中で、上げるタスクの `sent_to` が空のときだけ書く条件付きの更新で取る (MUST)。取れなかったとき (2 回目の呼び出しや、ほかのプロセスとの同時の呼び出し) は、何も積まずに前の結果を返す。
根拠: 実装で書く

#### Scenario: 2 回呼ぶ
- **WHEN** 応答が時間切れになったエージェントが、同じ `send_to_asana` をもう一度呼ぶ
- **THEN** outbox には作成が 1 つだけで、2 回目は 1 回目と同じ `task_gid` と `moved` を返す

### Requirement: 上げるときのコメントと下見
コメントは MCP と CLI では既定で上げず、`include_comments`・`--with-comments` のときだけ `add_comment` で積んで `desk_comments.sent_to` を書く (MUST)。TUI は確認で「上げる」と「コメントも上げる」を選ばせる。`dry_run` は、上げるタスクの名前と、コメントの数と各コメントの先頭 60 文字を返す。
根拠: 実装で書く

#### Scenario: 下見する
- **WHEN** コメント 2 件を持つローカルのタスクに `send_to_asana {"gid": "desk:…", "project": "API 移行", "dry_run": true}` を呼ぶ
- **THEN** 何も積まずに、上げるタスクの名前と、上げずに残るコメント 2 件の先頭を返す

### Requirement: 上げたものの付け替え
タスクの作成が送れて `local:` の gid が本物に付け替わったら、同じトランザクションでローカルの `sent_to` を本物の gid にし、説明を消して上げた印にする (MUST)。上げたコメントは、そのコメントの付け替えと同じトランザクションでローカルから消す。上げなかったコメントは、同じトランザクションでローカルに作るメモのタスク (「「<名前>」のメモ」、説明に上げた先の gid、`memo_for` に元の gid) に移し、消さない。
根拠: 実装で書く

#### Scenario: コメントを上げずにタスクを上げた
- **WHEN** コメント 2 件を持つローカルのタスクを `include_comments` なしで上げ、作成が送れる
- **THEN** ローカルのプロジェクトに「「<名前>」のメモ」ができてコメント 2 件が付き、`local export` にも出る

#### Scenario: コメントの送信が断られる
- **WHEN** 上げたタスクは作れたが、そのコメントの送信が 400 で断られて捨てられる
- **THEN** コメントはローカルに残る

### Requirement: 上げられなかったらローカルに戻す
outbox から上げる作成 (`create_task`・`add_comment`) を捨てる処理 (利用者の取り消し・初期化・404 による片付け・Asana が確かに断った作成の破棄) は、同じトランザクションで、それを `sent_to` に持つローカルの行を戻す (MUST)。戻すときは、上げるときに持っておいた送った値 (`sent_values`) とキャッシュの `local:` のタスクを比べ、違う項目だけをローカルに書き戻す (説明は Markdown に戻す)。上げる作成が 404 以外の 4xx で断られ、一度も届いていないなら、記録を残して捨て、ローカルに戻す。利用者には聞かない。
根拠: 実装で書く

#### Scenario: 上げる作成を取り消した
- **WHEN** オフラインで上げたあと、「未送信の変更」(!) でその作成を取り消す
- **THEN** ローカルのタスクは中身ごとローカルのプロジェクトに戻り、「ローカルの動き」に「戻す」が出る

#### Scenario: 何も変えずに取り消した
- **WHEN** 見出しとリンクのある説明を持つローカルのタスクを上げ、すぐに「!」で取り消す
- **THEN** ローカルの説明は上げる前の Markdown のまま残る

#### Scenario: Asana が断った
- **WHEN** 上げる作成が 400 で断られる
- **THEN** 作成は記録付きで捨てられ、ローカルのタスクが戻り、「上げている途中」のまま残らない

### Requirement: Asana にあるかもしれないものは照合してから決める
捨てた上げる作成が一度でも送られていたら、戻すと同時に「Asana にあるかもしれない」印 (`maybe_in_asana_since`) を付ける (MUST)。次のオンラインの同期の後に、残しておいた行き先 (`send_target`) で、今の作成の照合と同じ条件 (時計のずれの補正・自分が作ったもの) で同じ名前のタスクを探す。見つかれば上げた印に付け替え (戻した後に変えた説明とコメントはメモのタスクに移す)、見つからなければ印を消し、確かめられなければ印を残して次の同期で確かめ直す。印がある間は上げるのを断る。
根拠: 実装で書く

#### Scenario: 送った後に初期化した
- **WHEN** 上げる作成を一度送って結果が分からないまま、利用者が初期化する
- **THEN** ローカルのタスクは「Asana にあるかもしれない」印付きで戻り、次の同期の後に Asana で見つかれば上げた印に付け替わり、二重には作られない

### Requirement: 上げている途中のものは消させない
`sent_to` が `local:` のローカルの行を含むタスク・プロジェクトの削除は断る (MUST)。
根拠: 実装で書く

#### Scenario: 上げている途中のタスクを含むプロジェクトを消す
- **WHEN** オフラインで上げたタスクを含むローカルのプロジェクトを `delete_local_project` で消そうとする
- **THEN** 上げている途中だというエラーになり、何も消えない

### Requirement: ローカルのプロジェクトを上げる
ローカルのプロジェクトを上げるのはオンラインのときだけにする (MUST)。書き込みのトランザクションで、`sending_since` が空のときだけ今の時刻を書いて権利を取り、取れなければ「上げている途中」を返す。Asana にプロジェクトを作り、5xx や接続切れのときは同じ名前で `sending_since` より後に作られたプロジェクトを探して使う。見つからなければ作り直さずローカルのままにし、2 回探して無く 10 分以上たっていれば作り直す。作れたらセクションを名前で探して無いものだけ作り、タスクを 1 つずつ上げる。全部が付け替わったらローカルのプロジェクトを上げた印にし、ローカルに戻ったタスクがあればプロジェクトをローカルに残す。
根拠: 実装で書く

#### Scenario: 作った後に接続が切れた
- **WHEN** プロジェクトの作成が接続切れで失敗したが、Asana にはできている
- **THEN** そのプロジェクトを使い、もう一度は作らない

#### Scenario: 同時に上げる
- **WHEN** TUI と MCP が同じローカルのプロジェクトを同時に上げる
- **THEN** Asana のプロジェクトは 1 つだけできる

### Requirement: 上げる前に作る先のチームを見せる
上げる前に見せるもの (MCP の `dry_run`、CLI の `--dry-run`、TUI の確認) には、Asana のプロジェクトを作るチームを出し、見つからない・1 つに決まらないチームはそこで断る (TUI は選ばせる) (MUST)。MCP の `confirm` 付きの送信は、作るチームが `dry_run` で見せたものと違えば、何も作らずに断る (MUST)。Asana にもう作ってあるプロジェクトの続きと、チームのないワークスペースでは、チームを求めない。一度も同期していなければ、分からないと出し、`dry_run` は断らない。
根拠: Issue #453 (だれに見えるかがチームで決まるため)

#### Scenario: 見せたあとに既定のチームが変わる
- **WHEN** `team` を省いた `dry_run` のあと、同期でただ 1 つのチームが別のチームになり、返った `confirm` を付けて `send_to_asana` を呼ぶ
- **THEN** Asana には何も作られず、`dry_run` からやり直すように断られる

#### Scenario: チームの名前を間違える
- **WHEN** ローカルのプロジェクトに、無いチームの名前を `team` に付けて `send_to_asana` を `dry_run: true` で呼ぶ
- **THEN** `dry_run` の時点で断られ、`confirm` は返らない

### Requirement: もう作ってあるプロジェクトのチームを確かめる
前の作成の返事が届かなかったプロジェクトが、別のチームで見つかるか、Asana がチームを返さなければ、タスクを送らずに断る (MUST)。見せたあとに別の入り口が作り終えていたら、見せたチームにあるときだけ続きを送り、違うか分からなければ断る (MUST)。もう作ってあるプロジェクトの `--dry-run` は、作るとは言わず、残りを送る先を出す。
根拠: Issue #453、Issue #458

#### Scenario: 返事の届かなかったプロジェクトが別のチームにある
- **WHEN** チーム A で送って返事が届かず、チーム B の `dry_run` の `confirm` で送ると、A に作られたプロジェクトが見つかる
- **THEN** タスクは送られずに断られ、次の `dry_run` は、前に作ったプロジェクトに残りを送ると答える

#### Scenario: 見せたあとに別の入り口が別のチームに作る
- **WHEN** チーム A の `dry_run` のあと、TUI が同じプロジェクトをチーム B に作り、返った `confirm` を付けて `send_to_asana` を呼ぶ
- **THEN** 残りのタスクは送られず、`dry_run` からやり直すように断られる。TUI が A に作っていたら、同じ `confirm` で続きが送られる

### Requirement: ローカルに写す・移す
`copy_to_local` (CLI は `task copy-local`、TUI は `~`) は、キャッシュにある Asana のタスクを、説明 (Markdown にする)・サブタスク・コメント (書いた人と時刻を本文の先頭に) ごと、1 つのトランザクションでローカルに作り、写せなかったもの (添付・担当者・タグ・カスタムフィールド・フォロワー・依存) を `dropped` で返す (MUST)。移す (Asana から消す) は TUI と CLI だけにし、オンラインで詳細を取り直せたときだけ、写しと同じトランザクションで Asana のタスクの削除を outbox に積む。削除を取り消してもローカルの写しは残す。CLI は `--remove-from-asana` に `--yes` を求め、TUI は写らないものとほかのプロジェクトからも消えることを書いた確認を「やめる」を既定にして出す。
根拠: 実装で書く

#### Scenario: 移す
- **WHEN** TUI でオンラインのときに Asana のタスクに `~` を押し、「ローカルに移す」を選ぶ
- **THEN** 詳細を取り直したうえでローカルの「作業メモ」に写しができ、outbox に `delete_task` が 1 件積まれる

#### Scenario: オフラインで移そうとする
- **WHEN** オフラインで Asana のタスクに `~` を押す
- **THEN** 確認には「ローカルに写す」だけが出る

### Requirement: ローカルを消すときは書き残し、戻せる
ローカルのタスク・プロジェクトを消すときは、消す前に中身を `<データ>/asagao/backups/desk-deleted.jsonl` (0600、追記、fsync) に書き、書けなければ消さない (MUST)。子孫のタスクとコメントは明示的に消す。TUI の「ローカルの動き」の削除の行から、確認のうえ同じ gid で戻せる。TUI は「やめる」を既定にした確認を、CLI の `task rm`・`project rm` は `--yes` を求める。MCP の `delete_local_project` はローカルのプロジェクトだけを消す。
根拠: 実装で書く

#### Scenario: 書き残せない
- **WHEN** backups のフォルダに書けない状態でローカルのタスクを消す
- **THEN** エラーになり、タスクは残る

#### Scenario: AI が消したメモを戻す
- **WHEN** MCP の `delete_task` で消されたローカルのタスクを、TUI の「ローカルの動き」で選んで戻す
- **THEN** 元のプロジェクトに、サブタスクとコメントごと同じ gid で戻る

### Requirement: 書き出し
`asagao local export [--output <file>]` は、ローカルのプロジェクト・セクション・タスク・コメントを JSON で書き出す (MUST)。ファイルは 0600 で作る。上げた印だけの行は書き出さない。
根拠: 実装で書く

#### Scenario: ファイルに書き出す
- **WHEN** `asagao local export --output desk.json` を実行する
- **THEN** 0600 の `desk.json` に、ローカルのプロジェクトごとのタスクとコメントが入る

### Requirement: TUI でローカルをひと目で分ける
TUI はサイドバーのマイタスク・受信トレイの下に「⌂ ローカル」の節 (「⌂ ローカルの動き」とローカルのプロジェクト) を出し、ローカルの節があるときは Asana 側の最初に必ず見出しを出す (MUST)。ローカルのものには色に頼らず必ず `⌂` の印を付け、`local` の色 (青) を添える。ローカルのペインの題名 (一覧・ボード・タイムライン・カレンダー) に「Asana には送りません」を出す。タスクの行には、最後に AI か CLI が変えたときだけ短く (`AI·2分`) 出し、一覧の内側が 40 桁未満なら詳細ペインに回す。上げている途中のタスクは `⇡ 名前 → 行き先` と薄い字で、Asana にあるかを確かめているタスクは行の右に `Asana にあるか確かめ中` と薄い字で出し、詳細ペインに理由を出す。ローカルのものに未送信の `↑` は付けない。
根拠: 実装で書く

#### Scenario: エージェントが作ったタスク
- **WHEN** MCP からタスクが作られたローカルのプロジェクトを開く
- **THEN** そのタスクの行に「AI」と時刻が出る

#### Scenario: チームが 1 つ
- **WHEN** チームが 1 つだけで、ローカルのプロジェクトがある
- **THEN** サイドバーのローカルの節の下に「Asana」の見出しが出る

### Requirement: TUI はほかのプロセスのローカルの変更に気づく
TUI は 2 秒ごとに `desk_meta.rev` を読み、変わっていたら、サイドバー・開いているローカルの一覧・「ローカルの動き」・ローカルのタスクの詳細を読み直す (MUST)。前に見た活動の記録より新しく、TUI 以外が書いたものを入り口ごとに数え、フッターの一時メッセージが空のときだけ 5 秒出す。ヘッダーの右に最後の AI によるローカルの変更 (`⌂ AI 2分`) を、10 分以内なら `local` の色、24 時間以内なら薄い字で出し、狭い幅では同期の状態より先に削る。
根拠: 実装で書く

#### Scenario: MCP が完了にした
- **WHEN** TUI でローカルのプロジェクトを開いているあいだに、MCP からそのタスクが完了にされる
- **THEN** 2 秒以内に一覧の印が ☑ になり、フッターに「AI がローカルのタスクを 1 件変えました」が出る

#### Scenario: 自分で変えた
- **WHEN** TUI でローカルのタスクを完了にする
- **THEN** 「AI が…」の知らせは出ない

#### Scenario: オフラインで AI が初めて作った
- **WHEN** オフラインで、MCP が初めて「作業メモ」を作る
- **THEN** 2 秒以内にサイドバーに「⌂ 作業メモ」が出る

### Requirement: TUI の上げる・写すの操作
TUI の `~` (space メニューは `^`) は、ローカルのタスクなら「Asana に上げる」として行き先を選んでから確認を出し、Asana のタスクなら「ローカルに写す」として確認を出す (MUST)。確認には題名とは別に折り返す説明の行を出し、どれも「やめる」を既定にし、上げるときはサブタスクとコメントの数・Asana のメンバーに見えること・担当を上げないこと・前提を依存にする数と残す前提を、写すときは写らないものを書く。ローカルを選んでいるときはローカルで使えない操作をメニュー・ヘルプ・フッターに出さず、直接押すキーには `~` で上げるよう案内して何も変えない。担当の `@` は、印がローカルだけなら自分・AI・未設定から選ばせる。印を付けたタスクにローカルと Asana が混ざったら、使えるものだけに当て、飛ばした件数を出す。
根拠: 実装で書く。担当は Issue #296 (design.md 7.3)

#### Scenario: ローカルのタスクで担当者のキーを押す
- **WHEN** ローカルのタスクで `@` を押す
- **THEN** 「自分」「AI (エージェント)」「未設定」の一覧が出て、選ぶとそのタスクの担当が変わる

#### Scenario: 混ざった印で担当者を変える
- **WHEN** ローカル 2 件と Asana 3 件に印を付けて担当者を変える
- **THEN** Asana の人の一覧が出て Asana の 3 件だけが変わり、「ローカルの 2 件は飛ばしました」と出る

### Requirement: ローカルの説明のページ
docs/local.md は、ローカルだけのタスクとは何か、使いどころ、ローカルとキャッシュと Asana の関係・上げる流れ (戻る場合を含む)・写す / 移すの Mermaid の図、画面での見分け方 (印と色)、作る・上げる・写す・移す・消す・戻す手順 (TUI・CLI・MCP)、消えない場合と消える場合の表、バックアップと書き出しを載せる (MUST)。README・docs/tui.md・docs/mcp.md・docs/agents.md・docs/sync.md は、このページへ案内する。docs/tui.md には印と色の一覧の節を置き、スクリーンショットはローカルのデータを足した `scripts/demodata` で撮り直す。
根拠: 実装で書く

#### Scenario: 利用者がローカルのタスクの安全を調べる
- **WHEN** README のドキュメントの表から docs/local.md を開く
- **THEN** 同期・初期化・アカウントの切り替えで消えないことと、消える場合と、`local export` の使い方が分かる

### Requirement: Asana のタスクにローカルのサブタスクと会話を付ける
asagao は、今のキャッシュにある Asana のタスク (本物の数字の gid。以下「付け先」) の下に、Asana には送らないローカルのサブタスク (`desk_tasks`、`parent_gid` が付け先、木の全体で `project_gid` が空) と、ローカルの会話の発言 (`desk_comments`、`task_gid` が付け先) を置けるようにする (MUST)。gid は `desk:…`。outbox には何も積まない。置き場所の最後に知っていた名前を `desk_anchors` に同じトランザクションで書く。`local:`・`gh:` とキャッシュに無い gid には置けない。会話に書く入り口は、MCP の `add_local_comment` と CLI の `asagao local comment` に分け、今の `add_comment`・`comment add` は今までどおり Asana に送る。
根拠: 実装で書く (design.md 2・5 章)

#### Scenario: agent が手順をローカルのサブタスクにする
- **WHEN** MCP で `create_task {"name": "再現テストを書く", "parent": "1209876543210", "local_only": true}` を呼ぶ
- **THEN** gid が `desk:` のタスクが付け先の下にでき、outbox と `tasks` の表に行が増えず、偽の Asana にリクエストが届かない

#### Scenario: 会話に書く
- **WHEN** MCP で `add_local_comment {"gid": "1209876543210", "text": "原因が分かりました"}` を呼ぶ
- **THEN** 付け先の会話に発言が増え、結果に `local_only: true` が付き、outbox に行が増えない

#### Scenario: 会話のあるタスクに add_comment で書く
- **WHEN** 会話のある付け先に MCP で `add_comment {"gid": "1209876543210", "text": "x"}` を呼ぶ
- **THEN** 今までどおり Asana のコメントとして outbox に積まれ、結果の `note` に `add_local_comment` を使うよう案内が出る

#### Scenario: 送る前のタスク
- **WHEN** `local:` の gid に `add_local_comment` を呼ぶ
- **THEN** 断り、何も書かない

### Requirement: Asana のプロジェクトにローカルのタスクを置く
asagao は、キャッシュにある Asana のプロジェクトとセクションに、Asana に送らないローカルのタスク (`desk_tasks`、`project_gid` と `section_gid` が Asana のもの) を置けるようにする (MUST)。リストとボードでは、セクションの中で Asana のタスクの後ろに並べ、行頭 (カードの題の頭) に `⌂` を付けて `local` の色にする。`H`/`L`・`m` で動かしてもローカルのまま outbox に積まない。ローカルと Asana のタスクが混ざった印の操作は、app が gid で振り分け、完了・期日・動かす・消す・フィールドは両方に、ローカルに使えない操作 (担当者・タグなど) は Asana にだけ当てる。MCP の `create_task` と CLI の `task create` は、`local_only` のとき `project` の名前をローカルのプロジェクトから先に探し、無ければ Asana のプロジェクトを探す。
根拠: 実装で書く (design.md 3 章)

#### Scenario: Asana のプロジェクトにローカルのタスクを作る
- **WHEN** MCP で `create_task {"name": "計測の手順を決める", "project": "1201111111111", "local_only": true}` を呼び、TUI でそのプロジェクトのリストを開く
- **THEN** 偽の Asana にリクエストが届かず、リストの最初のセクションの Asana のタスクの後ろに `⌂ ☐ 計測の手順を決める` の行が出る

#### Scenario: ローカルと Asana が混ざった印
- **WHEN** Asana のタスク 2 件とローカルのタスク 1 件に印を付け、完了にしてから担当者を付ける
- **THEN** 完了は 3 件とも変わり、outbox には Asana の 2 件分だけが積まれ (`desk:` の行は無い)、担当者は Asana の 2 件だけに付いて「ローカル 1 件は対象外です」と出る

#### Scenario: ボードで列を移す
- **WHEN** ボードでローカルのカードを `L` で隣のセクションに移す
- **THEN** ローカルのタスクのセクションが変わり、outbox に行が増えない

### Requirement: Asana の置き場所が消えてもローカルは残る
Asana に置いたローカルのもの (プロジェクトのローカルのタスク、付け先のローカルのサブタスクと会話) は、全件・差分の同期、Events の 404、送信時の 404、キャッシュの初期化、アカウントの切り替えで消さず、置き場所の列も書き換えない (MUST)。セクションがキャッシュに無いときは、そのプロジェクトの最後の「セクションが見つかりません」の群れに出す。プロジェクト・付け先がキャッシュに無いときは、サイドバーの「⌂ 置き場所が見つからない」に `desk_anchors` の名前で出す。見つからないあいだは、読む・直す・消す・書き出す・ローカルのプロジェクトに動かすはできるが、Asana に送る・行き先なしで上げるは断る。付け先が別のプロジェクトに移っても gid が同じなのでついていく。
根拠: 実装で書く (design.md 2 章)

#### Scenario: セクションが Asana で消された
- **WHEN** ローカルのタスクのあるセクションを偽の Asana から消して同期する
- **THEN** ローカルのタスクは消えず、そのプロジェクトのリストの最後に「セクションが見つかりません (元: <名前>)」の群れで出る

#### Scenario: 付け先が Asana で消された
- **WHEN** 付け足しのある付け先を偽の Asana から消し、全件の同期をする
- **THEN** ローカルのサブタスクと発言は残り、「⌂ 置き場所が見つからない」に付け先の名前で出る

#### Scenario: 見つからない付け先に送る
- **WHEN** キャッシュに無い付け先の会話の発言を Asana に送る
- **THEN** 「Asana のタスクが見つからないので送れません」で断り、outbox に何も積まない

### Requirement: カスタムフィールドのローカルの値
プロジェクトのローカルのタスクは置き先のプロジェクトのフィールドを、付け先のローカルのサブタスクは付け先のタスクが持つフィールドを使い、値をローカルだけ (`desk_field_values`、`task_custom_fields.value` と同じ形) に持つ (MUST)。値は今の Asana のタスクと同じ検査をして書き、outbox に積まない。読み取りでは Asana のタスクと同じ形で返し、グループ分け・絞り込み・まとめて編集・ボードの列が Asana のタスクと同じように効く。まとめて編集で Asana のタスクとローカルのタスクが混ざったときは、Asana のタスクは outbox で、ローカルのタスクはローカルで変える。ローカルの値はテキスト 1,024 文字、複数選択・人 50 個、JSON 16 KiB までとし、超えたら断る。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 長すぎるテキストの値
- **WHEN** MCP の `update_task` でローカルのタスクのテキストのフィールドに 1,025 文字を入れる
- **THEN** 断り、値は変わらない

#### Scenario: ローカルの値でグループ分けする
- **WHEN** 「優先度」が「高」のローカルのタスクと Asana のタスクがあるプロジェクトを、優先度でグループ分けする
- **THEN** 両方が「高」の群れに入り、ローカルのタスクの行には `⌂` が付く

#### Scenario: まとめて値を変える
- **WHEN** Asana のタスク 3 件とローカルのタスク 2 件に印を付けて優先度を「中」にする
- **THEN** outbox には 3 件分だけ積まれ、ローカルの 2 件はローカルの値が「中」になる

### Requirement: フィールドの定義が変わってもローカルの値は消さない
同期で Asana のフィールドの定義・選択肢・プロジェクトへの付け外しが変わっても、ローカルの値を書き換えない (MUST)。名前の変更は gid で引いて新しい名前で出す。使えなくなった選択肢は書いたときの表示に `(Asana で使えない選択肢)` を付けて出し、その選択肢は選べない。プロジェクト・付け先から外れたフィールドと、定義が消えた・型が変わったフィールドは、詳細の「外れたフィールド」に出し、一覧・グループ分け・ボードには出さず、消すことだけできる。フィールドがまた付けば元のとおりに出る。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 選択肢が消えた
- **WHEN** ローカルの値の選択肢を偽の Asana で使えなくして同期する
- **THEN** 値は残り、詳細で `(Asana で使えない選択肢)` が付き、その選択肢でのグループ分けは「（使えない選択肢）」の群れになる

#### Scenario: フィールドがまた付いた
- **WHEN** プロジェクトから外したフィールドを偽の Asana でまた付けて同期する
- **THEN** 前のローカルの値が元のとおりに出る

### Requirement: 書き手と直す権利
ローカルのものの書き手は入り口が決め (TUI は `tui`、CLI は `cli` か `cli:agent`、MCP は `mcp:<clientInfo の名前>`、Chrome の拡張は `chrome`)、引数では変えられない (MUST)。書き手の名前は改行・`│`・制御文字を除いて 1 行にする。画面で「あなた」と出るのは `tui` だけ。会話の発言とローカルのタスクのコメントを直せるのは書いた本人 (`created_by` と同じ書き手) だけで、消せるのは書いた本人と `tui`。dry run と確認札を付けた書き込みも、同じ理由で断る。画面と CLI のテキストの出力は、発言の本文の行の頭に `│` を付け、見出し (書き手・時刻) の行と分ける。
根拠: 実装で書く (design.md 6 章)、Issue #436 (chrome-inline design-write.md 5 章)、ローカルのタスクのコメントは Issue #324 (desk-comment-author の design.md 2 章)

#### Scenario: MCP のクライアントが tui と名乗る
- **WHEN** clientInfo の名前が `tui` の MCP クライアントが会話に書く
- **THEN** 書き手は `mcp:tui` になり、TUI では「AI tui」と出る

#### Scenario: ほかの agent の発言を直す
- **WHEN** `mcp:claude-code` が書いた発言を、`mcp:gemini` が `update_comment` で直す
- **THEN** `mcp:claude-code` が書いたものだと知らせて断り、本文は変わらない

#### Scenario: 利用者が AI の発言を片付ける
- **WHEN** TUI で AI の発言を消し、そのあと別の AI の発言を直そうとする
- **THEN** 消すのはでき (「ローカルの動き」から戻せる)、直すのは断る

#### Scenario: 本文で見出しを装う
- **WHEN** 本文が「あなた  12/03 15:05」の発言を agent が書き、`asagao task show` で付け先を見る
- **THEN** その行は `│` で始まる本文として出る

#### Scenario: ほかの書き手が承認のコメントを書き換える
- **WHEN** ローカルのタスクに TUI で書いた「承認します」を、`mcp:claude-code` が `update_comment` で直す (`dry_run` でも)
- **THEN** 書き手が違うと断り、本文も `local activity` の行も変わらず、確認札も返らない

#### Scenario: Chrome から書いた発言
- **WHEN** Chrome の拡張からタスクの会話に書き、TUI でその発言を選ぶ
- **THEN** 書き手は「Chrome」と出て、消せるが直せない。人の発言として数え、返事待ちは外れる

### Requirement: Asana に置いたローカルのものの大きさの上限
発言は 1 つ 65,000 文字、1 つの付け先の発言は 500 件、すべての付け先の発言の合計は 20,000 件、1 つの付け先のローカルのサブタスク (直下) は 200 件、1 つのプロジェクトのローカルのタスクは 1,000 件までとし、超える書き込みと戻すは何も書かずに断る (MUST)。件数は store が書くトランザクションの中で数え、同時に書いても超えない。MCP の `get_task` は発言を新しい 10 件、1 件 2,000 文字まで返し、切ったら `truncated` を付ける。`get_local_thread` は 1 回で 50 件・本文の合計 200,000 文字まで返す。
根拠: 実装で書く (design.md 9 章)

#### Scenario: 501 件目の発言
- **WHEN** 発言が 500 件ある付け先に、2 つのプロセスが同時に発言を書く
- **THEN** どちらも断られ、件数は 500 のまま

#### Scenario: 大きな発言を get_task で読む
- **WHEN** 60,000 文字の発言のある付け先を MCP の `get_task` で読む
- **THEN** その発言の本文は 2,000 文字で切れ、`truncated: true` が付く

### Requirement: Asana のものとローカルのものを分けて見せる
MCP の `get_task` は、付け先のローカルのものを `local_subtasks`・`local_thread`・`local_thread_total`・`local_note` として、Asana の `subtasks`・`comments` とは別のキーで返す (MUST)。CLI の `task show` は「⌂ ローカルのサブタスク — Asana には送りません」「⌂ ローカルの会話 — Asana には送りません」の節を Asana の出力の後ろに出す。TUI は、一覧の行の右にローカルのサブタスクの進み (`⌂ 2/4`) を、詳細に Asana の欄と `⌂` の付いたローカルの欄を分けて出し、付け先のローカルのものは詳細の「⌂ ローカル」のタブに出す。Asana に置いたローカルのものが無ければ、どの入り口の出力も今と同じにする。
根拠: 実装で書く (design.md 8・10・11 章)、Issue #326 (板 7-4)

#### Scenario: ローカルのものの無いタスク
- **WHEN** ローカルのものの無い Asana のタスクを MCP の `get_task` と `asagao task show --json` で読む
- **THEN** 出力に `local_subtasks`・`local_thread` のキーが無く、今の出力と同じ

#### Scenario: 一覧の進み具合
- **WHEN** ローカルのサブタスク 4 件のうち 2 件が完了の付け先を、Asana のプロジェクトの一覧で見る
- **THEN** その行の右に `⌂ 2/4` が `local` の色で出る

### Requirement: 会話の発言を Asana のコメントとして送る
会話の発言 1 つを、付け先の Asana のタスクに、ログインしている利用者のコメントとして送れる (MUST)。1 つのトランザクションで stories に `local:` の行・outbox に `add_comment`・`item_links` に `sending` を書き、`sent_values` に送った本文と利用者の gid を入れる。同じ発言を 2 回送っても 1 回だけ送る。送れたら発言を残して `done` にする。捨てられたら、一度も送っていなければ `returned`、送ったことがあれば `maybe` にする (初期化も同じ)。送っている途中・送ったか分からない発言は直せず、消せない。
根拠: 実装で書く (design.md 7 章)

#### Scenario: オフラインで送って取り消す
- **WHEN** つながらない状態で発言を送り、`!` で取り消す
- **THEN** 発言は会話に残り、送った印が外れ、もう一度送れる

#### Scenario: 5xx のあとに初期化する
- **WHEN** 偽の Asana が 502 を返したあと、キャッシュを初期化する
- **THEN** 発言は `maybe` になり、照合が済むまで送り直せない

### Requirement: 送ったか分からない発言を照合する
`maybe` の発言は、同期のときに付け先のコメントを取り直し、今の outbox のコメントの照合 (`findComment`: 利用者が書いた・時刻が近い・本文が同じ・ほかの送信に結び付いた story を除く) で探す (MUST)。照合するのは、ログインしている利用者の gid が送ったときと同じときだけ。見つかれば `done`、見つからず最後の送信から照合の猶予が過ぎていれば `returned`、猶予の中なら `maybe` のまま。取り直せない (オフライン・429・5xx・403) ときは `maybe` のまま次の同期で確かめ、付け先が 404 なら `returned` にする。
根拠: 実装で書く (design.md 7 章)

#### Scenario: Asana に届いていた
- **WHEN** 502 のあとに取り消した発言があり、偽の Asana の付け先に同じ本文の利用者のコメントがある状態で同期する
- **THEN** 発言はそのコメントを送った先として `done` になり、コメントは 2 つにならない

#### Scenario: 同じ本文の発言が 2 つ
- **WHEN** 同じ本文の発言 2 つが `maybe` で、偽の Asana に同じ本文のコメントが 1 つだけある状態で同期する
- **THEN** 1 つだけが `done` になり、もう 1 つはそのコメントに結び付かない

#### Scenario: 別のアカウント
- **WHEN** `maybe` の発言がある状態で別のアカウントに切り替えて同期する
- **THEN** 発言は `maybe` のまま

### Requirement: 確かめて送ると agent だけで送る
送り方は、利用者が文面を見て選ぶ「確かめて送る」(TUI の確認、標準入力と標準出力が端末で書き手が `cli` の CLI の `local send` の `y`) と、「agent だけで送る」(MCP の `send_comment_to_asana`、CLI の `local send --yes --confirm <札>`、書き手が `cli:agent` の CLI) の 2 つとする (MUST)。端末でない CLI で `--yes` が無ければ断る。確かめて送るは回数を数えず、署名を足さない。端末の確認と書き手の区別は手すりであり、守りの境目は Claude Code の許可であることを docs に書く。
根拠: 実装で書く (design.md 7 章)

#### Scenario: 端末でない CLI
- **WHEN** 標準入力が端末でない状態で `asagao local send desk:…` を `--yes` なしで動かす
- **THEN** 断り、outbox に何も積まない

### Requirement: agent だけで送るときの手すり
agent だけで送るときは、その書き手自身の発言だけを送れ、`dry_run` が返す確認札 (発言の gid・付け先・本文・`changed_at`・利用者の gid・足す 1 行から作る) が合うときだけ送る (MUST)。回数は全体で 1 時間に 10 回・1 つの付け先に 1 時間に 3 回までとし、`desk_activity` の `send_comment_auto` の行を、数える・行を足す・送る権利を取るのと同じ書き込みトランザクションで数える。Asana のコメントの末尾に送り手の 1 行 (「agent だけで送るときの末尾の 1 行」) を足し、TUI に知らせる。設定 `[local] agent_send = false` なら断り、設定は送るたびに読み直す。
根拠: 実装で書く (design.md 7 章、agent-comment-footer の design.md 3.2)

#### Scenario: agent が 11 回目を送る
- **WHEN** 1 時間のうちに agent だけで 10 回送ったあと、MCP のサーバーを起こし直して 11 回目を送る
- **THEN** 次に送れる時刻を挙げて断り、outbox に何も積まない

#### Scenario: 2 つのプロセスが同時に送る
- **WHEN** 1 時間に 9 回送ったあと、2 つの MCP のサーバーが同時に 1 回ずつ送る
- **THEN** 1 つだけが送れ、もう 1 つは断られる

#### Scenario: agent が利用者の発言を送る
- **WHEN** `send_comment_to_asana` に TUI で書いた発言の gid を渡す
- **THEN** 「ほかの書き手の発言は送れません」で断る

#### Scenario: dry_run のあとに本文が変わる
- **WHEN** `dry_run` で確認札を受け取ったあと、その発言を直してから確認札を付けて送る
- **THEN** 確認札が合わずに断る

### Requirement: Asana に置いたローカルのタスクを行き先なしで上げる
Asana に置いたローカルのタスクは、今の「上げる」で、行き先を指定しなければ、プロジェクトのローカルのタスクは今の置き先 (プロジェクトとセクション) に、付け先のローカルのサブタスクは付け先の Asana のサブタスクとして上げる (MUST)。行き先で使えて今の定義で正しいローカルの値は作成の `custom_fields` に入れて送り、送らない値は確認と `dry_run` の `dropped_fields` に出してローカルのメモに残す。サブタスクとして上がるもの (付け先のローカルのサブタスク、プロジェクトのローカルのタスクの下のサブタスク) の値は、既定では送らずにメモに残してプロジェクトに入れず、`with_subtask_fields` (TUI では確認で選ぶ) のときだけ、そのフィールドを持つプロジェクトにもサブタスクを入れて送る。置き場所がキャッシュに無いときは、行き先を指定しなければ断る。
根拠: 実装で書く (design.md 3・4 章)

#### Scenario: 行き先なしで上げる
- **WHEN** プロジェクトのローカルのタスク (優先度: 高) を `asagao task send desk:…` で上げる
- **THEN** 偽の Asana に、同じプロジェクト・セクションで `custom_fields` に優先度の値を入れた作成のリクエストが届き、ローカルから外れる

#### Scenario: 値のあるサブタスクを上げる
- **WHEN** ローカルの値のある付け先のローカルのサブタスクを、`with_subtask_fields` を付けずに MCP の `send_to_asana` で上げる
- **THEN** 偽の Asana への作成に `custom_fields` と `projects` が無く、値はローカルのメモに残る

#### Scenario: 使えない選択肢の値
- **WHEN** 使えなくなった選択肢の値を持つローカルのタスクを `dry_run` で上げる
- **THEN** `dropped_fields` にそのフィールドが出て、上げ終えるとローカルのメモにその値が残る

### Requirement: Asana に置いたローカルのものを消す・戻す・書き出す
Asana に置いたローカルのものを消すときは、今のローカルと同じく `backups/desk-deleted.jsonl` に置き場所の名前も入れて書いてから消し、「ローカルの動き」から元の置き場所に戻せる (置き場所がキャッシュに無くても戻す) (MUST)。送っている途中・送ったか分からない発言を含むものは消せない。`local export` の JSON は `placed` に置き場所ごとのローカルのタスク・発言・ローカルの値を入れる。
根拠: 実装で書く (design.md 12 章)

#### Scenario: AI の発言を消して戻す
- **WHEN** TUI で AI の発言を消し、「ローカルの動き」の削除の行で戻す
- **THEN** 同じ gid で同じ付け先の会話に戻る

#### Scenario: 送っている発言のある付け先をまとめて消す
- **WHEN** `sending` の発言がある付け先を「⌂ 進み具合」で `space Z` で消す
- **THEN** 断り、何も消さない

### Requirement: agent だけで送るときの末尾の 1 行
agent だけで送るときの末尾の 1 行は、書き手がエージェントで設定 `[write] agent_comment_footer` が空でなければその値 (`{by}` には書き手の名前を差し込む。本文が既にその行で終わるなら足さない)、それ以外は `— asagao から <書き手> が送信` とする (MUST)。足す 1 行は `dry_run` の `signature` に出し、`dry_run` のあとに変われば確認札が合わずに断る。設定が読めなければ送らずに断る。
根拠: 実装で書く (agent-comment-footer の design.md 3.2)

#### Scenario: 設定の 1 行で送る
- **WHEN** `agent_comment_footer = "🤖 AI"` で、MCP の `send_comment_to_asana` で発言を送る
- **THEN** `dry_run` の `signature` は `🤖 AI` で、偽 Asana が受けた本文の末尾は空行と `🤖 AI`、`— asagao から` の行は無い

#### Scenario: 設定が空なら今の署名
- **WHEN** `agent_comment_footer` が無い設定で `send_comment_to_asana` で発言を送る
- **THEN** 本文の末尾は今どおり `— asagao から mcp:<名前> が送信` (英語なら `— sent by mcp:<名前> from asagao`)

### Requirement: 上げたら PR の結び付きを引き継ぐ
ローカルのタスクを Asana に上げ終えて本物の gid に付け替わるとき、同じトランザクションで、そのローカルのタスクの PR の結び付き (本文から読んだもの・手で結んだもの・外したもの) を上げた先の Asana のタスクに移す (MUST)。`actor`・`state` は変えない。上げた先に同じ PR の同じ `origin` の行があれば、本文から読んだものは上げた先の行を、手で結んだものは `actor` が `tui` の行を (両方同じなら新しいほうを) 残す。上げている途中・照合待ち・ローカルに戻したときは移さない。GitHub に送り終えたときは移さず、行をローカルの gid に残し、送る前の下見に「結び付いた PR n 件は引き継ぎません」と件数を出す。ローカルのタスクでは PR 欄との食い違いを比べない。
根拠: Issue #263 (design.md 5 章)

#### Scenario: 結んでから上げる
- **WHEN** PR を手で結んだローカルのタスクを Asana に上げ、作成が送れて `1209876543210` になる
- **THEN** `task show 1209876543210 --json` の `pull_requests` に同じ PR が同じ `actor` で出て、ローカルの gid の結び付けの行は残らない

#### Scenario: TUI が外した組を AI がローカル経由で戻そうとする
- **WHEN** 照合で見つかった上げた先の Asana のタスクに TUI が外した PR の組があり、ローカルのタスクには AI が同じ PR を結んでいる状態で上げ終える
- **THEN** 上げた先のその PR は外れたまま

#### Scenario: 上げられずに戻る
- **WHEN** PR を結んだローカルのタスクを上げ、Asana が断ってローカルに戻る
- **THEN** 結び付けはローカルのタスクのまま出る

#### Scenario: GitHub に送る
- **WHEN** PR を 1 つ結んだローカルのタスクを `send_to_github` の `dry_run` で下見する
- **THEN** 結果に `pull_requests_not_carried: 1` と、引き継がない旨の文が出る。送り終えたあとは、古い gid の `task show --json` にも `pr show` の結び付いたタスクにも出ず、その PR を同期のたびに取り直さない

#### Scenario: 消して戻す
- **WHEN** 本文で結ばれたローカルのタスクを消し、その PR が変わって同期したあと、「⌂ ローカルの動き」から戻す
- **THEN** 本文の結び付きも手で結んだ結び付きも、そのまま出る

#### Scenario: PR 欄のあるプロジェクトに置いたローカルのタスク
- **WHEN** PR 欄を持つ Asana のプロジェクトに置いたローカルのタスクに PR を結び、`get_task` で読む
- **THEN** `pull_requests` は出るが、`pr_field_mismatch` は出ない

### Requirement: ローカルの動きを外から読む
`asagao local activity [--after <seq> | --since <RFC3339>] [--limit <n>] [--json]` と MCP の `list_local_activity` (`after`・`since`・`limit`) は、TUI の「⌂ ローカルの動き」と同じ `desk_activity` の行を、同じ読み出し (`Query.LocalActivity`) で新しい順に返す (MUST)。1 行は `seq` (`desk_activity.id`)・`at`・`by`・`lane`・`local_project_gids`・`comment_gid` (あるときだけ)・`op` (操作の名前のまま)・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの) だけで、本文とタスク・プロジェクト・セクションの名前は返さない。
根拠: Issue #267 (design.md 3・5 章)・#315 (activity-lane)・#319・#324

#### Scenario: 人が会話に書いたことに気づく
- **WHEN** TUI で Asana のタスク `1209876543210` のローカルの会話に書いたあと、見張る側が前に受け取った `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"by": "tui", "op": "add_comment", "task_gid": "1209876543210", "comment_gid": "desk:…"}` を含む行が返り、本文もタスクの名前も出ない

### Requirement: ローカルの動きの読み方の指定
`limit` は 1〜500 (既定 100) とする (MUST)。`after` と `since` を両方渡す、`after` が負、`since` が RFC3339 として読めない、`limit` が範囲の外、はエラーにして何も読まない。どちらも渡さなければ、新しい `limit` 行と、`next_after` に読んだ時点の最大の `seq` を、`has_more: false`・`gap: false` で返す。`after` を省いたのと `after: 0` は分けて扱う。
根拠: Issue #267 (design.md 3 章)

#### Scenario: 両方を渡す
- **WHEN** `asagao local activity --after 10 --since 2026-12-15T00:00:00Z` を実行する
- **THEN** エラーで終わり、何も読まない

### Requirement: ローカルの動きの続きを取りこぼさない
ローカルの動きの続きは時刻ではなく `seq` で区切る (MUST)。`after` を渡すと `seq > after` の行を `seq` の古いほうから `limit` 行まで返し、`next_after` は返した中の最大の `seq` (行が無ければ `after`)、まだ続きがあれば `has_more: true`。`next_after` を次の `after` に渡し続けると、書き手が同時に書いて `at` の順と書き終えた順が食い違っても、どの行もちょうど 1 回ずつ返る。`since` は最初の 1 回のためのもので、`at` を時刻として読んで比べ (文字列では比べない)、残る行を件数で切らずに全部見る。`at` が読めない行は含めない。続きがあれば返した中の最大の `seq`、無ければ読んだ時点の最大の `seq` を `next_after` に返す。
根拠: Issue #267 (design.md 2.1・2.2)

#### Scenario: 後に書き終えた行の時刻が古い
- **WHEN** MCP の書き込みが時刻 10:00:01 を取ってから錠を待つ間に、TUI が 10:00:02 の行を書き、見張る側がそれを読んで `next_after` を受け取り、そのあと MCP の書き込みが 10:00:01 の行として書き終える
- **THEN** 次に `next_after` を渡すと、10:00:01 の行が返る

#### Scenario: 同じ時刻の行を分けて読む
- **WHEN** 同じ `at` の行が 3 つあるとき `--limit 2` で読み、返った `next_after` で続けて読む
- **THEN** 1 回目は 2 行と `has_more: true`、2 回目は残りの 1 行と `has_more: false` で、重なりは無い

### Requirement: 読んでいない動きが消えたら知らせる
残す 500 行より古くなって消えた行のうち、`after` より後のものがあれば `gap: true` を返す (MUST)。消した行の `seq` の最大は、消すのと同じトランザクションで `desk_meta` に残す。`after` が今の最大の `seq` より大きければ (store を作り直した)、最初から読んで `gap: true` を返し、`next_after` はその結果で決める (行が無ければ 0)。
根拠: Issue #267 (design.md 2.3・2.4)

#### Scenario: 読まないうちに古い行が消えた
- **WHEN** 見張る側が `next_after` を受け取ったあと、ローカルへの変更が 501 回ある
- **THEN** 次の呼び出しは `gap: true` を返す

#### Scenario: store を作り直した
- **WHEN** 見張る側が `next_after` 1042 を持っているときに store が作り直され、ローカルの動きがまだ 2 行だけのときに `--after 1042` で呼ぶ
- **THEN** 2 行と `gap: true`、`next_after: 2` が返る

### Requirement: TUI の a でローカルに切り替えられることを見せる
TUI で `a` (と Asana のタスクの下の `S`) の入力欄が Asana とローカルを `tab` で切り替えられるときは、入力欄のすぐ上に、ローカルの色で `tab ⇄ ⌂ ローカルに切り替え（…）` (ローカルにしているあいだは `tab ⇄ Asana に戻す（…）`) の案内の行を出し、置き先 (このプロジェクト・このタスクの下・ローカルの既定のプロジェクトの名前) を書く (MUST)。案内の行は打っても消えず、1 行に収め (名前の改行・制御文字は除く)、幅が足りなければ `…` で切る。ローカルが使えないときは `a`・`S` とも切り替えを出さない。既定はいつも Asana で、前の選択は覚えない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: Asana のプロジェクトで案内を見る
- **WHEN** Asana のプロジェクトのリストで `a` を押し、名前を 1 文字打つ
- **THEN** 入力欄の上に `tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、このプロジェクトに置く）` が出たままで、`tab` を押すと `tab ⇄ Asana に戻す` に変わり、入力欄の頭が `⌂ ローカルに追加 ▸` になる

#### Scenario: 切り替えられない画面
- **WHEN** オフラインで作ってまだ送っていない Asana のプロジェクトで `a` を押す
- **THEN** 案内の行は出ず、`tab` を押しても入力欄の頭は変わらない

### Requirement: TUI の a はローカルの置き先がある画面ならどこでも切り替えられる
TUI の `a` は、ローカルのタスクを置ける先がある画面なら、表示 (リスト・ボード・カレンダー) や検索中かによらず、`tab` でローカルに切り替えられる (MUST)。キャッシュにある Asana のプロジェクトではそのプロジェクト (セクションは Asana のタスクを作るときと同じ決め方、カレンダーでは期日は選んだ日) に、マイタスク・受信箱・最近の変更ではローカルの既定のプロジェクト (作業メモ、無ければ作る) に置き、Asana には送らず outbox に積まない。作ったあとのステータス行には置いた先を出し、今の画面に出ないとき (作業メモ・カレンダー) はそう言って選択を動かさない (検索中も選択は動かさない)。ローカルのプロジェクトでは切り替えを出さず、入力欄の頭に `⌂ ローカルに追加 ▸` を出す。オフラインで作ってまだ送っていない Asana のプロジェクトと、ローカルが使えないときは切り替えを出さない。
根拠: 実装で書く (design.md 3 章)

#### Scenario: マイタスクから作業メモに作る
- **WHEN** 作業メモが無い状態でマイタスクを開き、`a`・`tab` のあと `計測の手順を決める 明日` と打って `enter` を押す
- **THEN** 偽の Asana にリクエストが届かず、outbox は増えず、作業メモができて期日が明日のローカルのタスクが入り、ステータス行に `ローカルの「作業メモ」に追加しました` が出る

#### Scenario: プロジェクトのカレンダーから置く
- **WHEN** Asana のプロジェクトのカレンダーで 12 月 20 日を選び、`a`・`tab` のあと名前を打って `enter` を押す
- **THEN** (タスクを選んでいないので) そのプロジェクトの先頭のセクションに、期日が 12 月 20 日のローカルのタスクが置かれ、outbox は増えない

#### Scenario: ローカルのプロジェクト
- **WHEN** ローカルのプロジェクトで `a` を押す
- **THEN** 入力欄の頭は `⌂ ローカルに追加 ▸` で、案内の行は無く、`tab` を押しても変わらない

### Requirement: TUI の a は開いたときの置き先に作る
TUI の `a` は、入力欄を開いたあとで今の画面が変わったら (別のプロセスがローカルのプロジェクトを消したなど)、作らずに置き先が変わったと知らせ、打った文を入力欄に残す (MUST)。ローカルのつもりで打った文 (tab でローカルにした・ローカルのプロジェクトで打った) は、開き直したあとも Asana に送らない。
根拠: 実装で書く (design.md 3.2)

#### Scenario: 開いているあいだに置き先が消える
- **WHEN** ローカルのプロジェクトで `a` を押して名前を打ち、そのあいだに別のプロセスがそのプロジェクトを消し、TUI がそれに気づいてから `enter` を押す
- **THEN** 偽の Asana にリクエストが届かず、outbox は増えず、置き先が変わったと出て、打った文が入力欄に残る

### Requirement: 返事待ちの決まり
ローカルのタスク (`desk:`) と、Asana のタスクに付けたローカルの会話 (スレッド) は、数える発言 (`source_by` が空で、書き手が `system` でなく、ローカルのタスクではタスクと同じ `created_at` でないもの) のうち最後のもの (`created_at`、同じなら `rowid` の新しい順) の書き手が AI (`desk.IsAI`) で、その発言に「返事は不要」の印 (`desk_comments.reply_waived_at`) が無いとき、返事待ちとする (MUST)。完了したタスク、上げた・消したローカルのタスク、キャッシュに無い Asana のタスクは返事待ちにしない。印のほかの状態は保存せず、読むたびに会話から求める。会話に書いても、タスクの `changed_by`・`changed_at` は変えない。
根拠: Issue #282 (design.md 2・3 章)、Issue #326 (design.md 7 章)

#### Scenario: AI が聞いて人が返事する
- **WHEN** `mcp:claude-code` がローカルのタスクの会話に書き、そのあと TUI のあなたが同じ会話に書く
- **THEN** 書く前は返事待ちで、書いたあとは返事待ちでなく、タスクの `changed_by` はどちらのときも変わらない

#### Scenario: AI の発言を消す
- **WHEN** 人 → AI の順に書かれた会話から、AI の発言を消す
- **THEN** 返事待ちでなくなる

#### Scenario: 写した発言は数えない
- **WHEN** エージェントが Asana のタスクをローカルに写し、写した発言 (`source_by` あり、または Asana の書き手の名前が空で `source_by` が空のもの) が会話の最後になる
- **THEN** 写した発言は数えず、その前の数える発言で決める (無ければ返事待ちでない)

#### Scenario: 完了で閉じる
- **WHEN** 返事待ちのタスクを完了する
- **THEN** 返事待ちでなくなり、完了を戻すと返事待ちに戻る

#### Scenario: 返事は不要にする
- **WHEN** 返事待ちのタスクを、TUI で「返事は不要」にする
- **THEN** TUI・CLI・MCP のどれでも返事待ちでなくなり、発言は会話に残る

#### Scenario: AI がまた書く
- **WHEN** 「返事は不要」にした会話に、AI が新しい発言を書く
- **THEN** また返事待ちになる

### Requirement: 送った発言を数える書き手
返事待ちを決めるとき、スレッドの発言のうち、人が確かめて Asana に送ったもの (送った記録の書き手が人で、送り中・送った・Asana にあるかもしれないもの) は、人の発言として数える (MUST)。エージェントがひとりで送ったものと、送るのを取りやめて戻ったものは、元の書き手で数える。並びは発言の `created_at` のまま。
根拠: Issue #282 (design.md 2 章)

#### Scenario: 人が確かめて送ると外れる
- **WHEN** スレッドの最後の発言が AI のもので、TUI のあなたがそれを確かめて Asana に送る (送り中・送った・Asana にあるかもしれない)
- **THEN** その発言は人の発言として数え、返事待ちでなくなる

#### Scenario: エージェントがひとりで送っても外れない
- **WHEN** スレッドの最後の発言が AI のもので、エージェントがそれをひとりで (確かめなしに) Asana に送る
- **THEN** その発言は AI の発言のまま数え、返事待ちのまま

#### Scenario: 取りやめて戻るとまた返事待ち
- **WHEN** 人が確かめて送った AI の発言が、送るのを取りやめて戻る (returned)
- **THEN** 元の書き手 (AI) で数え、また返事待ちになる

### Requirement: TUI で返事待ちを示す
TUI は、返事待ちのローカルのタスクの行と、返事待ちのスレッドのある Asana のタスクの行を、札「返事待ち」で示さなければならない (MUST)。ローカルのタスクは 2 行目に聞いている相手 (`AI claude`) を出す。返事待ちの一覧は「待っているもの」(`!`) のタブに、最後の AI の発言の古い順に、その発言を 2 行まで添えて並べ、タブの名前に数を出す。サイドバーに返事待ちの行は出さない。タスクを開いただけでは返事待ちは外れない。
根拠: Issue #282 (design.md 4 章)、Issue #326 (板 1-1・1-2)

#### Scenario: サイドバーの数
- **WHEN** 返事待ちのローカルのタスクが 1 件、返事待ちのスレッドが 1 件ある
- **THEN** `!` のタブに「返事待ち 2」と出て、2 件が古い質問の順に並ぶ

#### Scenario: 開いただけでは消えない
- **WHEN** 返事待ちのタスクの詳細を開いて閉じる
- **THEN** 行の札とタブの数はそのまま

#### Scenario: 0 件でも行は残る
- **WHEN** 最後の返事待ちに返事する
- **THEN** 「返事待ち」のタブは残り、「返事待ちはありません」と出る

### Requirement: MCP の書き手は人を名乗れない
MCP から書いた発言の書き手は、クライアントの名乗りにかかわらず `mcp` か `mcp:<名前>` とし (MUST)、MCP からの発言で返事待ちが外れることは無い。完了・発言の削除で外れることは、この決まりの外とする。
根拠: Issue #282 (design.md 5.4)

#### Scenario: tui を名乗るクライアント
- **WHEN** クライアント名 `tui` の MCP クライアントが、返事待ちのタスクの会話に `add_comment` で書く
- **THEN** 書き手は `mcp:tui` になり、タスクは返事待ちのまま

### Requirement: ローカルの動きを流し続ける
`asagao watch` は、ローカルの動き (`desk_activity`) を続きの `seq` から読み、新しい出来事を古い順に 1 行ずつ標準出力に出し、そのまま待ち続ける (MUST)。`--jsonl` の 1 行は `source: "local"`・`seq`・`at`・`op`・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの)・`by`・`lane`・`local_project_gids` (あるときだけ)・`comment_gid` (コメントの行だけ) だけで、本文と名前は出さない。待つ間は `desk_meta.rev` を `--interval` (既定 2 秒、1 秒〜1 分) ごとに読み、変わったときだけ中身を読む。Asana にはつながない。
根拠: Issue #279 (design.md 2・3・5 章)、`lane` は Issue #315 (activity-lane の design.md 5 章)、Issue #319・#324

#### Scenario: 人が会話に書いた行が流れる
- **WHEN** `asagao watch --jsonl` が動いている間に、TUI でローカルのタスクの会話に書く
- **THEN** 数秒のうちに `{"source":"local","op":"add_comment","task_gid":"desk:…","comment_gid":"desk:…","by":"tui"}` を含む 1 行が出て、本文は出ない

#### Scenario: 版数が変わらない間は読まない
- **WHEN** ローカルへの変更が無いまま 10 秒待つ
- **THEN** 動きの行を読む問い合わせは行われず、何も出ない

### Requirement: watch の始める位置と続きの保存
`--after <seq>` も `--state` の続きも無ければ、今から始める (残っている古い行は出さない) (MUST)。`--state <file>` は JSON (`{"local": <seq>}`。数字だけのファイルも読む。知らない鍵は残す) で、行を出し終えたあとに一時ファイルと rename で書く。同じファイルを 2 つの `watch` で使うと、あとのほうは錠で断る。壊れた・大きすぎる (4 KiB 超)・負の数のファイルは断り、黙って始め直さない。出し終えた行は、次の起動で少なくとも 1 回出る (重なりは `source` と `seq` で除ける)。
根拠: Issue #279 (design.md 1・4 章)

#### Scenario: 起動し直して続きから
- **WHEN** `asagao watch --jsonl --state s.json` が `seq` 1045 まで出して `SIGINT` で終わり、その間にローカルへの変更が 2 回あってから同じ引数で起動する
- **THEN** `seq` 1046 と 1047 の 2 行が出る

#### Scenario: 書き出しに失敗した
- **WHEN** 標準出力に書けなくなる
- **THEN** 終わりのコード 1 で終わり、書けなかった行の続きは保存しない

### Requirement: watch で読んでいない動きが消えたら知らせる
読んでいない動きが消えていた、または store を作り直したときは、`op: "gap"` の行 (`seq` は無い、`after` は持っていた続きの番号) を出してから、残っている行を出す (MUST)。
根拠: Issue #279 (design.md 3.1)

#### Scenario: 止めている間に 600 回変わった
- **WHEN** `watch` を止めている間にローカルへの変更が 600 回あり、同じ `--state` で起動する
- **THEN** 先頭に `{"source":"local","op":"gap",…}` が出て、続けて残っている行がどれも 1 回ずつ出る

### Requirement: 承認の結果をローカルの動きに残す
承認が送れた (`done`)・捨てられた (`discarded`)・失敗した (`failed`)・送る前の確かめで止まった (`held`) とき、状態を変えるのと同じトランザクションで、ローカルの動き (`desk_activity`) に `approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` の行を 1 つ足す (MUST)。行の項目は `seq`・`at`・`op`・`approval_id`・`kind`・`task_gid`・`sent_to` (あれば)・`project_gids`・`local_project_gids` (あれば)・`by`・`lane` (あれば) だけで、承認の要約・失敗の理由・名前・本文は出さない。状態が変わらない呼び出しでは足さない。`task_gid` に `local:` の仮の gid は出さない。
根拠: Issue #292 (design.md 3 章)、Issue #315・#319

#### Scenario: 承認待ちを捨てる
- **WHEN** エージェントが `--require-approval` で積んだ `update_task` を、TUI で捨てたあと、見張る側が前の `next_after` で `asagao local activity --after <それ> --json` を呼ぶ
- **THEN** `{"op":"approval_rejected","approval_id":"apv_…","kind":"update_task","task_gid":"<タスクの gid>","by":"tui",…}` の行が 1 つ返り、要約も名前も出ない

#### Scenario: 昇格の承認を捨てる
- **WHEN** ローカルのプロジェクト `desk:0b1c…` のタスク `desk:8f3a…` を `send_to_asana` で積んだ承認を、TUI で捨てる
- **THEN** `approval_rejected` の行の `task_gid` は `desk:8f3a…`、`project_gids` は `["desk:0b1c…"]`

#### Scenario: 同じ失敗を 2 回知らせない
- **WHEN** すでに `failed` の承認に、送信がもう一度失敗を伝える
- **THEN** `approval_failed` の行は増えない

#### Scenario: 取り消された状態の変更
- **WHEN** 承認を捨てるトランザクションが途中で失敗する
- **THEN** `approval_rejected` の行は残らない

### Requirement: 消える承認と捨てる承認の行
初期化や GitHub のログアウトで承認待ち・保留の承認が消えるときは、`approval_rejected` (`by: "system"`) を同じトランザクションで足す (MUST)。その `task_gid`・`project_gids` は、キャッシュの表や outbox を消す前に集めたものにする。捨てる行の `task_gid`・`project_gids` は、取り消しを始める前に決める。最後の状態は `approval_sent` と `approval_rejected` で、`approval_failed`・`approval_held` のあとには承認し直しで `approval_sent` が来うる。
根拠: Issue #292 (design.md 2.2・3.2)

#### Scenario: 初期化で承認待ちが消える
- **WHEN** 承認待ちの承認がある store を `asagao reset` で初期化する
- **THEN** 消える承認ごとに `approval_rejected` (`by: "system"`) の行が 1 つ出る、`project_gids` は消える前のタスクのプロジェクト

### Requirement: 送ったときの前と後の gid を載せる
ローカルのタスクを Asana (または GitHub) に送ってできたとき、ローカルの動きの `sent` の行と、その送りの承認の `approval_sent` の行は、`task_gid` に送ったローカルのタスクの `desk:` の gid を、`sent_to` に作った先の gid を載せる (MUST)。いちばん上のタスクが送れていれば、承認がそのあと失敗・保留・捨てられても、その行は `sent_to` を載せる。ローカルのプロジェクトを上げた `send_project` の行は `sent_to` に作った Asana のプロジェクトの gid を載せる。
根拠: Issue #292 (design.md 3.2・4 章)

#### Scenario: 承認した昇格が送れる
- **WHEN** エージェントが `send_to_asana` で `desk:8f3a…` を承認待ちに積み、人が TUI で承認して送れる
- **THEN** `watch --jsonl` に `op: "sent"` と `op: "approval_sent"` の行がこの順に出て、どちらも `task_gid: "desk:8f3a…"` と、作った Asana の gid の `sent_to` を持つ

### Requirement: ローカルの動きの行にプロジェクトの gid を載せる
ローカルの動きのどの行にも `project_gids` (書いた時点で、その行の対象が属するローカルと Asana のプロジェクトの gid) を載せる (MUST)。プロジェクトを持たないローカルのタスク (Asana のタスクの下に付けたもの) と Asana のタスクの会話の行は、親をたどって着いた Asana のタスクの所属を載せる。消す行は消す前に決める。この変更より前の行は、`project_gid` があれば `[project_gid]` として返す。今の `project_gid` の項目は変えない。
根拠: Issue #292 (design.md 5.1)

#### Scenario: Asana のタスクの下のローカルのサブタスク
- **WHEN** Asana のプロジェクト `1201111111111` のタスクの下に付けたローカルのタスクの下のサブタスクを完了にする
- **THEN** その行の `project_gids` は `["1201111111111"]`

### Requirement: ローカルの動きをプロジェクトで絞る
`asagao local activity` と `asagao watch` は `--project <名前か gid>` (10 個まで繰り返せる)、MCP の `list_local_activity` は `projects` を受け、`project_gids` か `local_project_gids` に渡したどれかがある行と `op: "gap"` の行だけを出す (MUST)。名前は起動のときに Asana とローカルのプロジェクトから gid にし、見つからない (`desk:` の gid もローカルのプロジェクトにあるかを確かめる) ならエラーにして何も読まない。値は 1 つ 256 バイトまで。`--after` では、絞って出さなかった行の分も `next_after` を進める。
根拠: Issue #292 (design.md 6 章)、Issue #319 (local-project-gids の design.md 7 章)

#### Scenario: 1 つのプロジェクトだけ見張る
- **WHEN** `asagao watch --jsonl --project desk:0b1c…` が動いている間に、そのプロジェクトのタスクのサブタスクと、ほかのプロジェクトのタスクに書く
- **THEN** サブタスクの行だけが出る

#### Scenario: 当たる行が無い読み
- **WHEN** `--after 1040 --limit 10 --project <gid>` で読み、1041〜1060 のどれもそのプロジェクトに当たらない
- **THEN** `items` は空、`next_after` は 1050、`has_more: true`

#### Scenario: 窓口に並べたタスクの会話
- **WHEN** `asagao watch --jsonl --project desk:0b1c…` が動いている間に、`desk:0b1c…` に並べた Asana のタスクのローカルの会話に書く
- **THEN** その `add_comment` の行が出る

### Requirement: ローカルのマイルストーン
ローカルのタスクは種類 `default_task` か `milestone` を持ち、MCP の `create_task` (`local_only` か `desk:` の置き先)・`update_task`、CLI の `task create --local-only --type`・`task type`、TUI のクイック追加の `type:<種類>` と詳細の「種類」で決められなければならない (MUST)。今あるローカルのタスクは `default_task` とする。`get_task`・`list_tasks`・`task show --json`・`task list --json` のローカルの行は、その種類を `resource_subtype` で返す。`--allow-write` で許可を絞ったサーバーでは、ローカルの作成の種類も `update_task` の `resource_subtype` の許可に従う。
根拠: Issue #293 (design.md 2・3・4 章)

#### Scenario: ローカルにマイルストーンを作る
- **WHEN** MCP の `create_task` を `local_only: true`・`resource_subtype: "milestone"`・`due_on: "2026-12-20"` で呼ぶ
- **THEN** ローカルにマイルストーンができ、`get_task` はその gid に `resource_subtype: "milestone"` を返し、Asana には何も積まない

### Requirement: ローカルのマイルストーンは開始日を持てない
ローカルのマイルストーンは、Asana と同じく開始日を持ってはならない (MUST NOT)。開始日付きのマイルストーンの作成、マイルストーンへの開始日の設定、開始日のあるタスクのマイルストーンへの変更 (同じ呼び出しで開始日を消すときを除く) は、何も変えずに断る。期日は要らない。
根拠: Issue #293 (design.md 2.2)

#### Scenario: 開始日付きで作ろうとする
- **WHEN** `asagao task create 設計の合意 --local-only --type milestone --start 12/18 --due 12/20` を実行する
- **THEN** マイルストーンは開始日を持てないというエラーで終わり、何も作らない

#### Scenario: 開始日のあるタスクをマイルストーンにする
- **WHEN** 開始日のあるローカルのタスクに `update_task {resource_subtype: "milestone"}` を呼び、次に `update_task {resource_subtype: "milestone", start_on: ""}` を呼ぶ
- **THEN** 1 回目は何も変えずに断り、2 回目は開始日が消えてマイルストーンになる

### Requirement: 上げるときに種類を保つ
`send_to_asana` (CLI の `task send`、TUI の `~`) は、上げるタスクとサブタスクのそれぞれを、ローカルの種類のまま Asana に作らなければならない (MUST)。マイルストーンは作成の 1 回の呼び出しで `resource_subtype: milestone` にし、作ったあとに変えない。`dry_run` (タスクとプロジェクトを上げるときの両方) は上げるタスクと残るサブタスクのそれぞれに `resource_subtype` を返す。上げたときの種類を送った記録に残し、上げられずにローカルに戻るときは、その間に変えた種類がタスクかマイルストーンなら書き戻し、それ以外なら上げたときの種類のまま残す。`copy_to_local` は Asana のマイルストーンをマイルストーンのまま写し、承認とカスタムタイプは普通のタスクとして写して `dropped` に `resource_subtype` を入れる。`send_to_github` は種類を運ばない。
根拠: Issue #293 (design.md 5 章)

#### Scenario: マイルストーンをサブタスクごと上げる
- **WHEN** サブタスク 2 件 (うち 1 件がマイルストーン) を持つローカルのマイルストーンを `send_to_asana {"gid": "desk:…", "project": "API 移行"}` で上げる
- **THEN** Asana への 3 件の作成のうち、根とそのサブタスクの 2 件が `resource_subtype: milestone` で作られ、もう 1 件には種類が付かない

#### Scenario: 下見に種類が出る
- **WHEN** ローカルのマイルストーンに `send_to_asana` を `dry_run: true` で呼ぶ
- **THEN** 何も積まずに、`dry_run.tasks` のそのタスクに `resource_subtype: "milestone"` が出る

#### Scenario: Asana のマイルストーンを写す
- **WHEN** Asana のマイルストーンに `copy_to_local` を呼ぶ
- **THEN** ローカルにマイルストーンとして写り、`dropped` に `resource_subtype` は入らない

### Requirement: TUI でローカルのマイルストーンを示す
TUI は、ローカルのマイルストーンを、一覧・ボード (複数行と 1 行のカード)・タイムラインで Asana のマイルストーンと同じく名前の頭の金色の `◆` で示し (Asana のタスクに混じるときは、カードでも `⌂` のあと)、詳細に「種類」を出さなければならない (MUST)。詳細の「種類」の選び窓は、ローカルのタスクではタスクとマイルストーンだけを並べる。上げる確認は、マイルストーンのまま上げることと、サブタスクのうちのマイルストーンの数を書く。
根拠: Issue #293 (design.md 6 章)

#### Scenario: ローカルのプロジェクトの一覧
- **WHEN** ローカルのマイルストーンと普通のタスクがあるローカルのプロジェクトを開く
- **THEN** マイルストーンの行だけ、名前の頭に `◆` が付く

#### Scenario: 種類を選ぶ
- **WHEN** ローカルのタスクの詳細で「種類」に `enter` を押す
- **THEN** 選び窓には「タスク」と「マイルストーン」だけが出る

### Requirement: 承認の結果の行に人の書き換えを印で載せる
`approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` の行は、その承認を人が書き換えたか変更を外したときだけ `edited: true` を持たなければならない (MUST)。書き換えた値・AI の値・理由のコメントは `local activity --json`・`watch --jsonl`・`list_local_activity` に出さない。
根拠: Issue #294 (design.md 1 章、design-edit.md 5 章)

#### Scenario: 書き換えて送った
- **WHEN** 期日を TUI で書き換えて承認し、送れたあとに `asagao watch --jsonl` を読む
- **THEN** `approval_sent` の行は `"edited": true` を持ち、期日の値も理由も持たない

#### Scenario: 書き換えずに送った
- **WHEN** 書き換えずに承認して送れたあとに `asagao local activity --json` を読む
- **THEN** `approval_sent` の行は `edited` を持たない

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
TUI はローカルのタスクの行の右に担当 (`@自分`・`@AI`、AI が自分に頼んだものは `@自分←AI`)、終わっていない前提があれば `待ち N`、担当 `me` で `waiting_agents` があれば `⧗AI N` を `local` の色で出す (MUST)。狭いときは `⧗AI N`・`待ち N`・担当の順で残す。「待っているもの」(`!`) の「AI が待っている」のタブに、担当 `me` で AI に待たれている未完了のタスクを待たれている数の多い順に並べ、タブの名前に数を出す。サイドバーに AI が待っている行は出さない。詳細には担当と、前提・待つ側の節を出し、そこで前提を付け外しできる。絞る窓 (`f`) に担当 (ローカル) と前提を出す。
根拠: Issue #296 (design.md 7 章)、Issue #326 (板 1-2)

#### Scenario: サイドバーの数
- **WHEN** 担当 `me` の B と C を、担当 `agent` のタスクが待っている
- **THEN** `!` のタブに「AI が待っている 2」と出て、B と C が並ぶ

#### Scenario: 終わると消える
- **WHEN** B を完了する
- **THEN** 数が 1 になり、B の行の `⧗AI` は消える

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
参照の行での、セクションを移す・外す以外の操作 (完了・期日・名前・説明・担当者・タグ・フィールド・コメントなど) は、元の Asana のタスクへの今の書き込みと同じ道 (outbox・承認・`--allow-write`・`--pull-only`) を通らなければならない (MUST)。MCP の `update_task` で `add_local_projects`・`remove_local_projects` をほかの項目と一緒に受けたときは、全部を確かめてどれかが誤っていれば何も変えず、ほかの項目は今の道を通し、それが断られなければ、参照は承認に積まずにその場で書く。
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

### Requirement: ローカルの動きの行に書いた入り口の lane を載せる
ローカルの動き (`desk_activity`) の行は、次の要件が決める行を除き、書いた入り口の lane を持たなければならない (MUST)。TUI は `asagao --lane`、MCP はその呼び出しの lane (道具の引数 `lane`、無ければ起動の `--lane` か `ASAGAO_LANE`)、CLI は `--lane` か `ASAGAO_LANE`。`local activity --json`・`list_local_activity`・`watch --jsonl` の local の行は、lane があるときだけ `lane` を出し、無いときは欄を出さない。`approval.ValidLane` に合わない値は書くときも読むときも lane なしとし、前からある行も lane なし。lane は書き手の証しにしない。
根拠: Issue #315 (activity-lane の design.md 4・5・7 章)

#### Scenario: lane を付けた TUI が会話に書く
- **WHEN** `asagao --lane prj-a` の TUI でローカルの会話に書き、`asagao local activity --json` を読む
- **THEN** その行は `"by": "tui"`・`"lane": "prj-a"` を持ち、`watch --jsonl` の同じ行にも `"lane":"prj-a"` が出る

#### Scenario: lane の無い TUI が書く
- **WHEN** `--lane` なしの TUI でローカルのタスクを完了にする
- **THEN** その行に `lane` の欄は無い

#### Scenario: MCP の起動の lane でローカルの会話に書く
- **WHEN** `asagao mcp --lane prj-b` の MCP で `add_local_comment` を呼ぶ
- **THEN** その行は `"lane": "prj-b"` を持つ

#### Scenario: CLI の環境変数
- **WHEN** `ASAGAO_LANE=prj-d` でローカルの会話に CLI で書く
- **THEN** その行の `lane` は `prj-d`

### Requirement: 承認の行と asagao 自身の行の lane
承認の行 (`approval_sent`・`approval_rejected`・`approval_failed`・`approval_held`) の lane は、その承認待ちに付いていた lane (`approvals.lane`) でなければならない (MUST)。承認した・捨てた入り口 (TUI・web) の lane にはしない。`by: "system"` の行 (承認の行を除く) と、同期や送ったあとの後始末の行には lane を付けない。Asana 側の行 (`watch --source asana`、`asana_changes`) と `gap` の行にも付けない。
根拠: Issue #315 (activity-lane の design.md 6 章)

#### Scenario: 別の lane の TUI で承認する
- **WHEN** `asagao mcp --lane prj-b` のエージェントが積んだ承認待ちを、`asagao --lane prj-a` の TUI で承認して送る
- **THEN** `approval_sent` の行は `"by": "tui"`・`"lane": "prj-b"`

#### Scenario: web で承認する
- **WHEN** lane `prj-b` の承認待ちを asagao web で承認して送る
- **THEN** `approval_sent` の行は `"by": "web"`・`"lane": "prj-b"`

#### Scenario: 同期のあとの後始末
- **WHEN** `--lane prj-a` の TUI の同期のあと、送った先を見つけたローカルのタスクの後始末の行が書かれる
- **THEN** その行に `lane` の欄は無い

### Requirement: ローカルの動きの行に並べた先のローカルのプロジェクトを載せる
ローカルの動きの行のうち、参照で並べた Asana のタスクについての行 (ローカルの会話・まとめて消した・承認の結果など) と、その下に付けたローカルのタスクの行 (孫も。自分を入れて 8 段まで) は、書いた時点の並べた先のローカルのプロジェクトの gid を全部 `local_project_gids` に持つ (MUST)。上げた行は、上げる前と後のどちらかの親が並べてあれば持ち、動かした行は動かしたあとの場所で決める。承認の結果は、全部の書き込みの対象の分を合わせる。消す行と消える承認の行は、消す前に決める。1 つも無い行、`link_task`・`unlink_task`・`move_link` の行、ローカルのプロジェクトの中のタスクの行、この変更より前の行には項目を出さない。`project_gids` は変えない。
根拠: Issue #319 (local-project-gids の design.md 4・6 章)

#### Scenario: 並べたタスクの下のローカルのサブタスク
- **WHEN** `desk:0b1c…` に並べた Asana のタスクの下に付けたローカルのタスクの、さらに下のタスクを完了にする
- **THEN** 行の `local_project_gids` は `["desk:0b1c…"]`、`project_gids` は Asana のタスクのプロジェクトのまま

#### Scenario: 並べたタスクへの書き込みの承認を捨てる
- **WHEN** 並べたタスクへの `update_task` の承認待ちを TUI で捨てる
- **THEN** `approval_rejected` の行の `local_project_gids` に並べた先が入る

#### Scenario: 並べる行
- **WHEN** Asana のタスクを `desk:0b1c…` に並べる
- **THEN** `link_task` の行の `project_gids` は `["desk:0b1c…"]` で、`local_project_gids` は無い

### Requirement: ローカルのタスクのコメントの書き手は変わらない
ローカルのタスクのコメントの `created_by` は、足したときに決まり、上げられずに戻る・「メモ」のタスクに移る・消して戻すのどれでも変わらない (MUST)。Asana から写したコメントは、写した入り口が書き手になる。書き手が空のコメントはだれも直せず、`tui` だけが消せる。タスク・プロジェクトごとの削除と、上げる・戻す・照合するなど asagao 自身の処理は、コメントの書き手を確かめない。
根拠: Issue #324 (desk-comment-author の design.md 5 章)

#### Scenario: AI のコメントを戻す
- **WHEN** `mcp:claude-code` のコメントを TUI で消し、「ローカルの動き」から戻したあと、`mcp:claude-code` が直す
- **THEN** 同じ gid で戻っていて、直せる

#### Scenario: ほかの書き手のコメントがあるタスクを消す
- **WHEN** `mcp:gemini` のコメントが付いたローカルのタスクを、`mcp:claude-code` が `delete_task` で消す
- **THEN** コメントごと消える

### Requirement: TUI は直せないコメントに書き直しを出さない
TUI のローカルのタスクの詳細は、ほかの書き手のコメントの案内を「（enter で削除）」にし、`enter` の選び窓には直せない理由と「削除する…」だけを出し、エディタを開かない (MUST)。自分 (`tui`) のコメントには、書き直しと削除の両方を出す。
根拠: Issue #324 (desk-comment-author の design.md 4 章)

#### Scenario: AI のコメントで enter を押す
- **WHEN** ローカルのタスクの詳細で `mcp:claude-code` のコメントを選んで `enter` を押す
- **THEN** 「ほかの書き手 (AI claude) のコメントは直せません。新しいコメントとして書いてください」と「削除する…」が出て、「書き直す（エディタ）」は出ない

### Requirement: MCP の mine は自分のコメントだけ
MCP の `get_task` は、ローカルのタスクのコメントの `mine` を、呼んだ書き手 (`mcp:<名前>`) が書いたものだけ `true` にする (MUST)。
根拠: Issue #324 (desk-comment-author の design.md 3.3)

#### Scenario: 利用者のコメントを読む
- **WHEN** TUI と `mcp:claude-code` が 1 件ずつコメントしたローカルのタスクを、`mcp:claude-code` が `get_task` で読む
- **THEN** 自分のコメントだけに `mine: true` があり、TUI のコメントには `mine` が無い

### Requirement: コメントの行にコメントの gid を載せる
ローカルの動きの `add_comment`・`edit_comment`・`delete_comment`・`send_comment`・`send_comment_auto` の行は、ローカルのタスクのコメントでも会話の発言でも、そのローカルのコメントの gid (`desk:…`) を `comment_gid` に持つ (MUST)。送った行も、Asana のコメントの gid ではなくローカルの gid にする。ほかの行と、この変更より前の行には項目を出さない。
根拠: Issue #324 (desk-comment-author の design.md 6 章)

#### Scenario: どのコメントが直されたかを見る
- **WHEN** コメントが 2 件あるローカルのタスクで、`mcp:claude-code` が自分の `desk:5c1e…` を直し、見張る側が `asagao local activity --after <前の next_after> --json` を呼ぶ
- **THEN** `edit_comment` の行の `comment_gid` は `desk:5c1e…` で、本文は出ない

#### Scenario: 更新する前の行
- **WHEN** この変更より前に書かれた `add_comment` の行を読む
- **THEN** `comment_gid` の項目が無く、ほかの項目は今までと同じ

### Requirement: ローカルの動きは見たと決めたときに既読にする
TUI は「⌂ ローカルの動き」を開いただけでは見たことにせず、`x` を押したときに、カーソルの行とそれより古い行を見たことにしなければならない (MUST)。消したものの行では `e` で今の戻す確認を開き、ほかの行の `e` では、前の形を残していないので戻せないと出して何も変えない。
根拠: Issue #326 (板 9-1、design-5.md 5 章)

#### Scenario: 開いて閉じる
- **WHEN** 見ていない動きが 15 件あるとき、ローカルの動きを開いて閉じる
- **THEN** 15 件のまま

#### Scenario: 途中まで見る
- **WHEN** 新しい順の 5 件目で `x` を押す
- **THEN** 見ていない動きは 4 件になる

#### Scenario: 項目を変えた行で戻す
- **WHEN** AI が説明を変えた行で `e` を押す
- **THEN** 何も変わらず、戻せるのは消したものだけだと出る

### Requirement: 返事は不要の印は人だけが付ける
「返事は不要」の印 (`desk_comments.reply_waived_at`) は、人が TUI で付け外しするだけにし、CLI と MCP からは付けられないようにする (MUST)。付けられるのは、返事待ちにしている最後の AI の発言だけとし、付ける直前に AI が新しく書いていたら、付けずに読み直す。発言の本文が直されたら、同じトランザクションで印を外す。消した発言を戻すときと書き出しでは、印も含める。
根拠: Issue #326 (design.md 7 章)

#### Scenario: 付ける直前に AI が書く
- **WHEN** 返事待ちのタブを出している間に AI が 2 つ目の発言を書き、読み直す前に `x` を押す
- **THEN** 印は付かず、2 つ目の発言が出て、返事待ちのまま

#### Scenario: AI が発言を直す
- **WHEN** 印の付いた発言を、AI が別の質問に書き直す
- **THEN** 印が外れ、また返事待ちになる

#### Scenario: 消して戻す
- **WHEN** 印の付いた発言を消し、ローカルの動きから戻す
- **THEN** 印も戻り、返事待ちにならない

### Requirement: ⌂ 進み具合の開き方
TUI の「⌂ 進み具合」は、`space` の「行き先」から開けなければならない (MUST)。サイドバーの行は、開いている間だけ出す。
根拠: Issue #326 (板 9-2、design-keys.md 3 章)

#### Scenario: 行き先から開く
- **WHEN** `space`、`g`、`p` を押す
- **THEN** Asana のタスクに付けたローカルのものの進み具合が並ぶ

### Requirement: ローカルの項目の変更を前の値に戻す
asagao は、ローカルのタスクの名前・説明・期日・開始日・完了・担当と、利用者が TUI で書いたローカルの発言の本文が変わったとき、前の値をローカルの動きの行に残し、TUI のローカルの動きの `e` で、確かめてから戻せなければならない (MUST)。戻すのは、今の値がその変更のあとの値と同じ欄だけとし、違う欄は変えずに知らせる。比べるのと書くのは 1 つのトランザクションで行う。戻したことも 1 つの動きとして残り、同じように戻せる。Asana か GitHub に上げたもの、上げている途中のもの、消したタスクの欄は戻さない。
根拠: Issue #329 (design-329.md)

#### Scenario: エージェントが変えた期日を戻す
- **WHEN** エージェントが期日を 12/20 から 12/25 に変えた動きを選び、`e` で確かめて戻す
- **THEN** 期日が 12/20 になり、動きが 1 行増える

#### Scenario: あとからほかの変更が入っている
- **WHEN** 名前と期日を変えた動きのあとで名前がもう一度変わっていて、最初の動きを戻す
- **THEN** 期日だけが戻り、名前は今のままで、戻さなかったと出る

#### Scenario: 確かめの間に変わる
- **WHEN** 確かめの窓を開いている間に、別のプロセスが同じ欄を変え、戻すを選ぶ
- **THEN** その欄は変わらず、戻さなかったと出る

### Requirement: 前の値の大きさと見せる所
前の値は、動きの 1 行で 64 KiB まで、全体で 4 MiB までとし、1 行を超えた欄は残していないと出し、全体を超えたら古い行の前の値から消す (MUST)。前の値は動きの行と一緒に消える。CLI と MCP のローカルの動き・書き出し・監査の記録には前の値を出さず、エージェントは戻せない。
根拠: Issue #329 (design-329.md 2・5 章)

#### Scenario: 長い説明
- **WHEN** 64 KiB を超える説明を書き換える
- **THEN** 動きの行は残り、長いので前の形は残していないと出て、`e` で説明は戻らない

#### Scenario: エージェントが動きを読む
- **WHEN** 説明が書き換えられたあと、MCP の `list_local_activity` を呼ぶ
- **THEN** 前の説明も、前の値があることも出力に無い

### Requirement: 確認で見せたものだけを上げる
TUI でローカルのタスクかプロジェクトを Asana に上げるとき、送る中身 (行き先・タスクの名前・説明・期日・開始日・種類・完了・サブタスク・一緒に送るフィールドの値と前提。コメント・サブタスクの値・参照は、それも送る答えを選んだときだけ) が、確認を作るために読んだものと同じかを、送信を積むのと同じトランザクションの中で比べる (MUST)。違えば何も積まず、Asana にも何も作らない (MUST NOT)。TUI は確認を今の中身で (`send_warn_words` の語も探し直して) 出し直し、変わったことを赤い 1 行で知らせる。利用者が画面を離れていれば、確認は出さずに下の行で知らせる。
送らないもの (担当・いつだれが変えたか・送らないコメントなど) の変化では断らない (MUST NOT)。
プロジェクトを Asana に作ったあとに変わったタスクは、送らずにローカルに残し、そのことを知らせる。もう一度上げると続きから上げる。
根拠: 確認で見せていないものが Asana のメンバーに見えないようにするため

#### Scenario: 確認のあとに説明が変わる
- **WHEN** 上げる確認を開いているあいだに AI がそのタスクの説明を変え、利用者が「上げる」を選ぶ
- **THEN** outbox には何も積まれず、確認が今の中身で出直して「中身が変わったので、まだ送っていません」と出る。もう一度「上げる」を選ぶと送られる

#### Scenario: 警告の語が足される
- **WHEN** 確認のあとに、設定 `send_warn_words` の語が説明に足され、利用者が「上げる」を選ぶ
- **THEN** 送られず、出直した確認にその語の警告が出る

#### Scenario: 送らないコメントが増える
- **WHEN** 確認のあとにコメントが 1 件増え、利用者がコメントを付けない「上げる」を選ぶ
- **THEN** そのまま送られる。「コメントも上げる」を選んでいれば、送らずに確認が出直す

#### Scenario: プロジェクトを上げている途中でタスクが変わる
- **WHEN** Asana にプロジェクトを作ったあと、まだ送っていないタスクの説明が変わる
- **THEN** そのタスクは送られずにローカルに残り、ほかのタスクは送られ、残ったことが知らされる

### Requirement: 確認より多くのローカルのものを消さない
TUI でローカルのタスクかプロジェクトを 1 つ消すとき、確認のあとにサブタスク (プロジェクトなら中のタスク) が増えていれば、消さずに理由を出す (MUST)。比べることと消すことは同じトランザクションで行う。⌂ のタブから 1 件のサブタスクを消すときも同じ。Asana のタスクに付けたものを全部まとめて消すほうは、そのときあるもの全部を消す (変えない)。
根拠: まとめて消すほうと同じにするため

#### Scenario: 確認のあとにサブタスクが増える
- **WHEN** ローカルのタスクを消す確認を開いているあいだに AI がサブタスクを足し、利用者が「消す」を選ぶ
- **THEN** 何も消えず、サブタスクが増えていたと出る。もう一度消すと、今の件数で確認が出る

### Requirement: 断られたタスクの下のものもローカルに戻す
ローカルのタスクを上げる作成が 404 以外の 4xx で断られたら、親を戻すのと同じトランザクションで、その下に作った未送信のサブタスク (深さによらない) を、作った場所のままローカルのサブタスクにする (MUST)。戻すのは名前・説明・完了・期日・開始日・種類 (タスクとマイルストーン)・自分の担当・カスタムフィールドの値・コメント・下に作ったものどうしの並び順とする。親と、一緒に上げたサブタスクに Asana 側で書いた未送信のコメントも、ローカルのコメントにする。戻すときにローカルの件数の上限では断らない。

上げる作成でない作成 (はじめから Asana に作ろうとしたもの) が断られたときは、失敗のまま残し、下のサブタスクにも触らない。
根拠: Issue #472; store/desk_return_tree.go (returnRefusedTree); TestRefusedTreeComesBack

#### Scenario: 下に足したサブタスクと孫とコメント
- **WHEN** ローカルのタスクを上げ、送る前に Asana 側でサブタスク・その孫・サブタスクのコメント・親のコメントを足し、親の作成が 400 で断られる
- **THEN** サブタスクと孫は戻った親の下のローカルのサブタスクになり、コメントはそれぞれのタスクに残り、それらの `local:` の行は outbox にもキャッシュにも残らない

#### Scenario: 下に足してから外へ移したサブタスク
- **WHEN** 上げている途中のタスクの下に作ったサブタスクを外へ移し、親の作成が 400 で断られる
- **THEN** サブタスクはコメントごと、戻った親の下のローカルのサブタスクになり、移動は理由付きで捨てた変更に残り、push の続きでも消えない

#### Scenario: 木の中の Asana のタスクの複製
- **WHEN** 上げている途中のタスクの下へ Asana のタスクを移して複製し、親の作成が 400 で断られる
- **THEN** 複製はローカルに作らず、複製元の戻り先に出て、送信の行は残る

#### Scenario: 途中で失敗した
- **WHEN** 戻している途中で書き込みに失敗する
- **THEN** ローカルにも記録にも何も増えず、outbox とキャッシュは前のまま残る

#### Scenario: 2 度呼ばれた
- **WHEN** 同じ作成の断りを 2 度処理する
- **THEN** 2 度目は何も書かず、ローカルのサブタスクは 1 つのまま

#### Scenario: はじめから Asana に作るタスク
- **WHEN** ローカルから上げたものでないタスクの作成が 400 で断られる
- **THEN** 作成は失敗で残り、下のサブタスクとコメントは送信待ちのまま残る

### Requirement: 送信を取り消したときも下のものを戻す
ローカルのタスクを上げる作成を、利用者が取り消した (TUI の「未送信」・`outbox discard`・`resolve_outbox`) か、それを含む承認待ちを捨てたときも、断られたときと同じ決まりで、下のものを同じトランザクションでローカルに戻し、置けないものを記録する (MUST)。違いは、記録の理由 (`cancelled`) とローカルの動きの種類 (`return`) だけとする。承認待ちを捨てるときは、承認の中の変更は (作ったサブタスクは下のものごと) 捨て、ほかを戻す。はじめから Asana に作る作成の取り消しは変えない。
根拠: Issue #480; store/desk_return_tree.go (cancelOpTx); TestCancelledSendBringsBackItsTree, TestDiscardedApprovalReturnsWhatIsNotItsOwn, TestAttackCancelledSendFailsAtEveryWrite

#### Scenario: 下に足してから取り消す
- **WHEN** ローカルのタスクを上げ、送る前に下へサブタスク・孫・コメント・タグを足し、「未送信」で親の作成を取り消す
- **THEN** サブタスクと孫とコメントは親の下に戻り、タグは捨てた変更に残る

#### Scenario: 下のものも印を付けて取り消す
- **WHEN** 親の作成と、下のサブタスクの作成の両方に印を付けて取り消す
- **THEN** サブタスクは親と一緒に戻り、「そのまま」には数えない

#### Scenario: 上げる承認待ちを捨てる
- **WHEN** AI が上げる承認待ちの下に利用者がサブタスクを足し、その承認を TUI で捨てる
- **THEN** 利用者のサブタスクは親と一緒にローカルに戻り、承認の中で AI が作ったサブタスクは残らない

#### Scenario: 承認が作ったサブタスクの下に足したもの
- **WHEN** 上げる承認待ちの中で AI が作ったサブタスクの下に、利用者が孫を足し、その承認を捨てる
- **THEN** 確かめに消えるものとして孫の名前が出て、捨てると孫もサブタスクと一緒に消える (TestDiscardedApprovalDropsWhatIsUnderItsOwn)

#### Scenario: 下に AI の承認待ちがある
- **WHEN** 下に AI の承認待ちのサブタスクがあるタスクの作成を「未送信」から取り消す
- **THEN** 理由を出して断り、何も変わらない

### Requirement: 取り消す前に何が戻るかを見せる
TUI の確かめと `--dry-run` は、一緒に戻るタスク・戻る移動・外れるものの数を、`resolve_outbox` は結果の数を出す (MUST)。承認待ちを捨てる確かめは、戻るものと消えるものを分けて並べる。数は、実際に取り消してから元に戻す下見で求め、下見は何も残さない。
根拠: Issue #480; store/desk_return_tree.go (PreviewCancel); ui/format/format.go (CancelLines); TestPreviewCancelDoesNothing, TestCancelASendSaysWhatComesBack, TestOutsideLinesTellWhatComesBack, TestDiscardASendOfTheDesk, TestResolveOutboxReturnsTheTree

#### Scenario: 戻る数と外れる数
- **WHEN** 下にサブタスク 1 件と、そのフォロワーの変更を足したタスクの作成を「未送信」で取り消そうとする
- **THEN** 確かめに「下のタスク 1 件も」戻ることと「1 件はローカルに置けないので外れます」が出て、答えるまで何も変わらない

### Requirement: 戻すときローカルに置けないものは記録する
断られたタスクとその下のもののうち、ローカルに置けないもの (添付・タグ・フォロワー・作業時間・いいね・ほかの人の担当・承認とカスタムタイプの種類と状態・定義がキャッシュに無いフィールドの値) は、捨てた変更に、人や種類の名前も含めて中身ごと記録する (MUST)。添付のコピーは消さない。上げるときに積んだ担当と依存は、失わないので記録しない。
根拠: Issue #472; store/desk_return_tree.go (keepRest・recordNotKept); TestRefusedTreeRecordsWhatIsNotKept

#### Scenario: ローカルに置けないもの
- **WHEN** 下に足したサブタスクに添付・タグ・ほかの人の担当が付いていて、親の作成が 400 で断られる
- **THEN** サブタスクはローカルに戻り、添付・タグ・担当は 1 件ずつ捨てた変更に残り、添付のファイルも残る

### Requirement: 断られて戻したものの書き手と記録
下に作ったものから戻したタスクとコメントの書き手は、承認の行から来たものはその承認を作った AI、ほかは `system` とする (MUST)。人の名前にはしない。コメントは本文を変えず、書いた時刻を保ち、新しく返事待ちにしない。前からの返事待ちは隠さない。書き手が AI でも、担当は戻した値のままにする。戻したタスク (一緒に上げたサブタスクも) ごとに、ローカルの動きに `return_rejected` の行を 1 つ書く。

封をした承認待ち・保留の承認は、この処理で中身が 1 件も無くなったら消し、`approval_rejected` (`by: "system"`) を足す (MUST)。
根拠: Issue #472; store/desk_return_tree.go (writeAs・returnComments・dropEmptiedApprovalsTx); TestRefusedTreeWithAnApproval, TestRefusedTreeKeepsTheAwaitedReply

#### Scenario: AI の承認待ちのサブタスク
- **WHEN** 上げている途中のタスクの下に AI が作ったサブタスクが承認待ちで、親の作成が 400 で断られる
- **THEN** サブタスクは AI の書いたローカルのタスクとして戻り、中身の無い承認は残らず、`approval_rejected` の行が出る

#### Scenario: 書き手が分からないコメント
- **WHEN** 承認の番号が無い、Asana 側で書いたコメントが戻る
- **THEN** 書き手は `system` になり、本文は書いたままで、返事待ちには出ない

## ADDED Requirements

### Requirement: 複数の書き込みを 1 つの承認依頼にまとめる
MCP の `write_batch` と CLI の `asagao batch run` は、1 回の呼び出しで 1〜50 件の書き込み (`create_task`・`update_task`・`move_task`・`set_parent`・`add_comment`) を受け、承認が要るときは、その全部を 1 つの承認に積まなければならない (MUST)。`create_task` に付けた `ref` は、あとの件の対象・親・並びの位置に `$<ref>` で指せる。MCP の `--read-only` では出さない。
根拠: Issue #294 (design.md 1 章、design-batch.md 1〜2 章)

#### Scenario: マイルストーンとその下のタスク
- **WHEN** `required` で、`write_batch` にマイルストーンを作る件 (`ref: "m1"`)、2 つのタスクの親を `$m1` にする件、期日を変える件、コメントを足す件を渡す
- **THEN** 承認が 1 つ (5 件) 積まれ、答えは `awaiting_approval: true` と各件の gid (作る件は `local:` の仮の gid) を持ち、偽 Asana に何も届かない

#### Scenario: MCP と CLI で同じ
- **WHEN** 同じ JSON を `write_batch` と `asagao batch run --file -` に渡す
- **THEN** どちらも同じ件数・同じ対象の承認が 1 つ積まれる

### Requirement: まとめは書く前に確かめ、全部か無しかで積む
`write_batch`・`batch run` は、書く前に全部の件を確かめ (件数・項目・`ref` の定めと使い方・日付・キャッシュにある Asana の対象・1 つのワークスペース・名前や本文の上限)、1 つでも誤りなら何も書かずに何件目かを答えなければならない (MUST)。承認が要るときに書く途中で断られたら、その呼び出しが積んだもの (行・キャッシュ・承認の行) を全部取り下げる。
根拠: Issue #294 (design-batch.md 3 章)

#### Scenario: 途中の誤り
- **WHEN** `required` で、3 件目の `due_on` が日付でないまとめを渡す
- **THEN** 3 件目の誤りを答え、承認も outbox の行も増えず、キャッシュは変わらない

#### Scenario: 積む途中で断られる
- **WHEN** `required` で、確かめのあと 4 件目を積むときに断られる
- **THEN** 1〜3 件目の行と承認の行は消え、キャッシュは元に戻り、答えは 4 件目で断られて何も積んでいないことを言う

#### Scenario: 定めていない ref
- **WHEN** 2 件目で `$m1` を使い、`ref: "m1"` を 3 件目で定めるまとめを渡す
- **THEN** 断り、何も書かない

#### Scenario: 多すぎる
- **WHEN** 51 件のまとめを渡す
- **THEN** 断り、何も書かない

### Requirement: まとめが受けない引数と、承認が要らないとき
`write_batch`・`batch run` は、名前で探す値、`desk:`・GitHub の対象、件ごとの `dry_run`・`confirm`・`local_only` を断らなければならない (MUST)。承認が要らないときは確かめのあと順に書き、断られたらそこで止めて、書いた件と書かなかった件を答え、理由のコメントは残さない。
根拠: Issue #294 (design-batch.md 2.3・3 章)

#### Scenario: ローカルの対象
- **WHEN** `update_task` の `gid` に `desk:` の gid を書いたまとめを渡す
- **THEN** 断り、何も書かない

#### Scenario: 承認が要らないときの途中の失敗
- **WHEN** `approval = "off"` で 5 件のまとめを渡し、確かめのあと 3 件目を書く前に、その対象のタスクがキャッシュから消える
- **THEN** 1〜2 件目は書かれ、答えは 3 件目で止まり 4〜5 件目をしていないことを言う

### Requirement: 承認依頼に理由のコメントを付ける
`write_batch` の `reason` と `asagao batch run` の `--reason`・`--reason-file` は、承認が要るとき、その承認に理由のコメント (`rationale`) を残さなければならない (MUST)。理由は前後の空白を落として 2,000 文字・20 行まで、正しくない UTF-8・C0 の制御文字 (改行とタブを除く)・DEL・C1 を含むものは断り (何も書かない)、切らない。封のあとは変えない。
根拠: Issue #294 (design-batch.md 5 章)

#### Scenario: 理由を読む
- **WHEN** `reason` 付きの `write_batch` で積んだ承認を `asagao approval show <id> --json` で読む
- **THEN** `rationale` に理由が出て、`approval list --json` の同じ件は `has_rationale: true` で理由の文を持たない

#### Scenario: 長すぎる理由
- **WHEN** 2,001 文字か 21 行の `reason` を渡す
- **THEN** 断り、承認も outbox の行も増えない

#### Scenario: 制御文字
- **WHEN** ESC か U+0085 を含む `reason` を渡す
- **THEN** 断り、何文字目の何の文字かを答える

### Requirement: 理由のコメントを書き手の枠に出す
理由は TUI の承認待ちの画面・web の承認の画面・`approval show`・`get_approval` に、書き手 (`created_by`) の名前を付けた枠の中で、各行の頭に印を付けて、見えない文字・双方向の書式文字を見える形にして出さなければならない (MUST)。承認の一覧 (`approval list`・`list_approvals`) には `has_rationale` だけを出し、要約は理由から作らない。
根拠: Issue #294 (design-batch.md 6 章)

#### Scenario: 双方向の書式文字
- **WHEN** U+202E を含む `reason` で積んだ承認を TUI で開く
- **THEN** 理由は書き手の名前の付いた枠に `⟨U+202E⟩` と見える形で出て、各行の頭に `│` が付き、端末に制御文字は届かない

#### Scenario: 画面の行をまねた理由
- **WHEN** `指紋 000000000000` と書いた行を含む理由の承認を TUI で開く
- **THEN** その行は枠の中に `│` を頭に付けて出て、本当の指紋の行は枠の外の決まった場所に出る

### Requirement: 承認の前に人が書き換える
TUI の承認待ちの画面で `e` を押すと、承認の中の 1 件の書き換えられる欄 (`create_task`・`update_task` のエージェントが変えた名前・説明・期日・開始日・完了、`add_comment`・`update_story` の本文) をエディタで開き、保存した値をその件の中身にしなければならない (MUST)。値は今の書き込みと同じ上限と確かめを通し、欄を足す・消すことは断る。書き換えたらキャッシュに当て直し、指紋を作り直し、承認しないで「前 → 書き換えた後」の差分と AI の値を出す。承認は人がもう一度 `a` で行う。
根拠: Issue #294 (design.md 1 章、design-edit.md 1〜2 章)

#### Scenario: 期日を書き換えて承認する
- **WHEN** エージェントの期日 2026-12-24 の承認待ちを TUI で開き、`e` で 2026-12-26 に書き換えて保存し、`a` を押す
- **THEN** 保存では送らず、画面の差分の後は 2026-12-26 で `✎` と AI の値 2026-12-24 が出て、指紋が変わり、`a` のあと偽 Asana に 2026-12-26 が 1 回だけ届く

#### Scenario: 書き換えられない欄
- **WHEN** エディタのファイルの前付きに、その件に無い `assignee` を書き足して保存する
- **THEN** 断り、ファイルを残し、承認の中身は変わらない

### Requirement: 書き換えと外すを通す条件
書き換えと外すは、封をした `awaiting_approval`・`held`・`failed` の承認の、送っていない件だけに、画面に出した指紋が今の指紋と同じときだけ行わなければならない (MUST)。後の承認待ちが同じ欄を前の値にしているときは断る。人の入り口 (TUI) の ctx だけが通れ、MCP・CLI・web の ctx は store が断る。
根拠: Issue #294 (design.md 2.3・4 章、design-edit.md 3 章)

#### Scenario: 開いている間に承認された
- **WHEN** エディタで書き換えている間に、web がその承認を承認する
- **THEN** 保存は断られ、画面は読み直され、承認の中身は変わらない

#### Scenario: エージェントの ctx で書き換える
- **WHEN** 書き手が `mcp:claude` か `cli:agent` か `web` の ctx で store の書き換えの口を呼ぶ
- **THEN** 断り、outbox もキャッシュも承認も変わらない

#### Scenario: 積み重なった欄
- **WHEN** 承認 A の期日を、後に積んだ承認 B が前の値にしているときに、A の期日を書き換える
- **THEN** 断り、先に B を捨てるよう出す

### Requirement: 承認の中の変更を外す
TUI の承認待ちの画面で `x` を押すと、承認の中の選んだ件と、その件が作るタスクを対象・親・並びの位置に持つほかの件を、確かめたうえで外さなければならない (MUST)。外すときは行を消してキャッシュを元に戻し、件数・要約・指紋を作り直し、残りを承認できる。全部を外すことになるときは、承認を捨てるかを聞く。確かめと通れる ctx は書き換えと同じ。
根拠: Issue #294 (design-edit.md 3.2)

#### Scenario: 作る件を外す
- **WHEN** マイルストーンを作る件 [1] と、その下に入れる件 [2]・[3] を含む 5 件の承認で、[1] を `x` で外す
- **THEN** [1]・[2]・[3] を外すかを聞き、`y` で 3 件が外れ、残りの 2 件の指紋で承認できる

#### Scenario: 全部を外す
- **WHEN** 1 件だけの承認で、その件を `x` で外す
- **THEN** 承認を捨てるかを聞き、`y` で今の捨てる道を通る

### Requirement: 人が手を入れたことを記録する
書き換えか外すを行った承認は、`edited_by` (人の入り口の ctx から store が決める `user:tui`)・`edited_at` と、件ごとの最初の AI の値・外した件 (種類・対象・AI の値) を残さなければならない (MUST)。`approval show --json`・`get_approval` は `edited` と欄ごとの `agent_after`・外した件を、一覧は `edited` (真偽) を出す。理由は書き換えで変えない。
根拠: Issue #294 (design-edit.md 4・5 章)

#### Scenario: 書き換えを読む
- **WHEN** 期日を書き換えて承認した承認を `get_approval` で読む
- **THEN** `edited.by` は `user:tui`、期日の欄は `after: "2026-12-26"`・`agent_after: "2026-12-24"` を持つ

#### Scenario: 2 回書き換える
- **WHEN** 期日を 2026-12-26 に書き換え、さらに 2026-12-27 に書き換える
- **THEN** `agent_after` は最初の AI の値 2026-12-24 のまま

### Requirement: まとめの送信の途中で断られたときを見せる
承認の送信の決まり (順に送り、断られたら送れた件を残して残りを承認待ちに戻し `failed`) は変えず、TUI の一覧と全画面は `failed`・`held` の承認に送れた件数 (`送った n/m`) を出し、送れた件を書き換え・外すの対象にしてはならない (MUST NOT)。
根拠: Issue #294 (design-batch.md 7 章)

#### Scenario: 3 件目で断られる
- **WHEN** 5 件の承認を承認し、偽 Asana が 3 件目を 403 で断る
- **THEN** 1〜2 件目は送れたまま、承認は `failed` で、一覧に「送った 2/5」が出て、`a` で 3〜5 件目を承認し直せる

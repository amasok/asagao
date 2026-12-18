## ADDED Requirements

### Requirement: 承認依頼にレーンを付ける
エージェントの書き込みを承認待ちに積むとき、レーン (英数字で始まり、英数字と `-`・`_`・`.` の 1〜64 文字。大文字と小文字は区別する。TUI の `asagao --lane` も同じ形にそろえる) を承認に付けられなければならない (MUST)。MCP は起動の `asagao mcp --lane` (無ければ環境変数 `ASAGAO_LANE`) を既定にし、承認待ちに積みうる道具と `write_batch` の引数 `lane` で 1 回ごとに上書きする。CLI は全体のフラグ `--lane` (無ければ `ASAGAO_LANE`) を使い、TUI と `asagao web` ではフラグを断り環境変数は読まない。積んだ答えには `lane` を付ける。
根拠: Issue #303 (design.md 2 章)

#### Scenario: 起動のレーンで積む
- **WHEN** `asagao mcp --lane prj-a --require-approval` の MCP で `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、答えの `lane` と `list_approvals` の項目の `lane` が `prj-a`

#### Scenario: 引数で上書きする
- **WHEN** `asagao mcp --lane prj-a --require-approval` の MCP で `write_batch` を `lane: "prj-b"` で呼ぶ
- **THEN** 1 つの承認が積まれ、その `lane` は `prj-b`

#### Scenario: 形の違うレーン
- **WHEN** CLI で `ASAGAO_LANE=$'prj\x1b[31m' asagao task update <gid> --name 新しい名前 --require-approval` を動かす
- **THEN** 終了コード 1 で終わり、承認待ちも未送信の変更も増えない

#### Scenario: 承認が要らないとき
- **WHEN** 承認が要らない設定で、`lane: "prj-a"` を付けて `update_task` を呼ぶ
- **THEN** 今までどおり書き込まれ、承認は作られず、レーンはどこにも残らない

### Requirement: 承認のレーンの形と決まる時
形の違うレーンは、承認待ちに積みうる呼び出しでは承認が要るかどうかによらず断り、何も書いてはならない (MUST)。レーンは積むときに決まり、人の書き換えでも変わらない。承認が要らない呼び出しではレーンを残さない。
根拠: Issue #303 (design.md 2.4・3 章)

#### Scenario: 点だけのレーン
- **WHEN** `lane: ".."` を付けて `update_task` を呼ぶ
- **THEN** 道具はエラーになり、承認待ちも未送信の変更も増えない

### Requirement: 承認のレーンは絞り込みの目印だけ
承認のレーンは絞り込みと表示の目印にだけ使い、承認できるかどうか・送る中身・指紋・署名・同じ欄の承認の順番に効いてはならない (MUST NOT)。レーンは書き手 (`created_by`) と並べて出し、確かめていない目印として扱う。前からある承認とレーンを付けなかった承認は「レーンなし」(`""`) とし、後からレーンを付けない。ストアから読んだレーンが形に合わなければ「レーンなし」として読む。
根拠: Issue #303 (design.md 3・8 章)

#### Scenario: レーンは指紋に入らない
- **WHEN** 中身が同じでレーンだけが違う 2 つの承認の指紋を作る
- **THEN** 2 つの指紋は同じ

#### Scenario: 前からある承認
- **WHEN** 移行の前に積んだ承認を `approval list --json` で読む
- **THEN** その項目の `lane` は `""` で、`approval list --lane prj-a` には出ない

### Requirement: 承認のレーンを読み、レーンで絞る
`approval list --json`・`list_approvals` の項目と、`approval show --json`・`get_approval` の承認は `lane` を持たなければならない (MUST)。`approval list --lane <レーン>` と `list_approvals` の `lane` は、そのレーンに完全一致する承認だけを返す。形の違うレーンは断る (何も読まない)。
根拠: Issue #303 (design.md 4 章)

#### Scenario: レーンで絞って読む
- **WHEN** `prj-a` の承認 2 件と `prj-b` の承認 1 件がある状態で `list_approvals {lane: "prj-a"}` を呼ぶ
- **THEN** `prj-a` の 2 件だけが返り、どの項目にも `lane` が付く

### Requirement: TUI の承認待ちをレーンで絞る
TUI の承認待ちの段は、レーンの絞り (`全部`・`レーンなし`・レーン) を持たなければならない (MUST)。`asagao --lane <レーン>` で起動した TUI はそのレーンで、レーンの無い TUI は `全部` で始まる。`n` でその時の承認にあるレーン (件数つき) から選び直せる。絞っているときは段の見出しに見えている数と全部の数・レーン・隠れた件の数を出す。下の状況の行の承認待ちの数は、絞りによらず全部の数。絞りを変えると、`space` で選んだものを外す。隠れた承認が同じ欄の先にあって承認できないときは、その ID とレーンを断りに出す。
根拠: Issue #303 (design.md 5 章)

#### Scenario: レーンを付けた TUI で開く
- **WHEN** `prj-a` の承認 2 件、ほかに 3 件がある状態で、`asagao --lane prj-a` の TUI で `!` を開く
- **THEN** `prj-a` の 2 件だけが並び、見出しに `2/5` と「ほかに 3 件」が出て、状況の行は `⏳ 承認待ち 5` の数のまま

#### Scenario: 絞りを変えると選んだものが外れる
- **WHEN** `全部` の一覧で 2 件を `space` で選び、`n` で `prj-a` に絞る
- **THEN** 選んだものは無くなり、`a` は選んだものをまとめて承認しない

#### Scenario: 隠れた先の承認
- **WHEN** `prj-a` に絞った一覧で、`prj-b` の承認が同じ欄を先に積んでいる件で `a` を押す
- **THEN** 承認せず、`prj-b` の承認の ID とレーン、`n` で全部を出す案内が出る

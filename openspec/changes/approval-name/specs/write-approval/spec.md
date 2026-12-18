## ADDED Requirements

### Requirement: 承認依頼に名前を付ける
エージェントの書き込みを承認待ちに積むとき、名前 (英数字で始まり、英数字と `-`・`_`・`.` の 1〜64 文字。大文字と小文字は区別する。TUI の `asagao --name` も同じ形にそろえる) を承認に付けられなければならない (MUST)。MCP は起動の `asagao mcp --name` (無ければ環境変数 `ASAGAO_APPROVAL_NAME`) を既定にし、承認待ちに積みうる道具と `write_batch` の引数 `approval_name` で 1 回ごとに上書きする。CLI は全体のフラグ `--approval-name` (無ければ `ASAGAO_APPROVAL_NAME`) を使い、TUI と `asagao web` ではフラグを断り環境変数は読まない。積んだ答えには `approval_name` を付ける。
根拠: Issue #303 (design.md 2 章)

#### Scenario: 起動の名前で積む
- **WHEN** `asagao mcp --name prj-a --require-approval` の MCP で `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、答えの `approval_name` と `list_approvals` の項目の `name` が `prj-a`

#### Scenario: 引数で上書きする
- **WHEN** `asagao mcp --name prj-a --require-approval` の MCP で `write_batch` を `approval_name: "prj-b"` で呼ぶ
- **THEN** 1 つの承認が積まれ、その `name` は `prj-b`

#### Scenario: 形の違う名前
- **WHEN** CLI で `ASAGAO_APPROVAL_NAME=$'prj\x1b[31m' asagao task update <gid> --name 新しい名前 --require-approval` を動かす
- **THEN** 終了コード 1 で終わり、承認待ちも未送信の変更も増えない

#### Scenario: 承認が要らないとき
- **WHEN** 承認が要らない設定で、`approval_name: "prj-a"` を付けて `update_task` を呼ぶ
- **THEN** 今までどおり書き込まれ、承認は作られず、名前はどこにも残らない

### Requirement: 承認の名前の形と決まる時
形の違う名前は、承認待ちに積みうる呼び出しでは承認が要るかどうかによらず断り、何も書いてはならない (MUST)。名前は積むときに決まり、人の書き換えでも変わらない。承認が要らない呼び出しでは名前を残さない。
根拠: Issue #303 (design.md 2.4・3 章)

#### Scenario: 点だけの名前
- **WHEN** `approval_name: ".."` を付けて `update_task` を呼ぶ
- **THEN** 道具はエラーになり、承認待ちも未送信の変更も増えない

### Requirement: 承認の名前は絞り込みの目印だけ
承認の名前は絞り込みと表示の目印にだけ使い、承認できるかどうか・送る中身・指紋・署名・同じ欄の承認の順番に効いてはならない (MUST NOT)。名前は書き手 (`created_by`) と並べて出し、確かめていない目印として扱う。前からある承認と名前を付けなかった承認は「名前なし」(`""`) とし、後から名前を付けない。ストアから読んだ名前が形に合わなければ「名前なし」として読む。
根拠: Issue #303 (design.md 3・8 章)

#### Scenario: 名前は指紋に入らない
- **WHEN** 中身が同じで名前だけが違う 2 つの承認の指紋を作る
- **THEN** 2 つの指紋は同じ

#### Scenario: 前からある承認
- **WHEN** 移行の前に積んだ承認を `approval list --json` で読む
- **THEN** その項目の `name` は `""` で、`approval list --name prj-a` には出ない

### Requirement: 承認の名前を読み、名前で絞る
`approval list --json`・`list_approvals` の項目と、`approval show --json`・`get_approval` の承認は `name` を持たなければならない (MUST)。`approval list --name <名前>` と `list_approvals` の `name` は、その名前に完全一致する承認だけを返す。形の違う名前は断る (何も読まない)。
根拠: Issue #303 (design.md 4 章)

#### Scenario: 名前で絞って読む
- **WHEN** `prj-a` の承認 2 件と `prj-b` の承認 1 件がある状態で `list_approvals {name: "prj-a"}` を呼ぶ
- **THEN** `prj-a` の 2 件だけが返り、どの項目にも `name` が付く

### Requirement: TUI の承認待ちを名前で絞る
TUI の承認待ちの段は、名前の絞り (`全部`・`名前なし`・名前) を持たなければならない (MUST)。`asagao --name <名前>` で起動した TUI はその名前で、名前の無い TUI は `全部` で始まる。`n` でその時の承認にある名前 (件数つき) から選び直せる。絞っているときは段の見出しに見えている数と全部の数・名前・隠れた件の数を出す。下の状況の行の承認待ちの数は、絞りによらず全部の数。絞りを変えると、`space` で選んだものを外す。隠れた承認が同じ欄の先にあって承認できないときは、その ID と名前を断りに出す。
根拠: Issue #303 (design.md 5 章)

#### Scenario: 名前を付けた TUI で開く
- **WHEN** `prj-a` の承認 2 件、ほかに 3 件がある状態で、`asagao --name prj-a` の TUI で `!` を開く
- **THEN** `prj-a` の 2 件だけが並び、見出しに `2/5` と「ほかに 3 件」が出て、状況の行は `⏳ 承認待ち 5` の数のまま

#### Scenario: 絞りを変えると選んだものが外れる
- **WHEN** `全部` の一覧で 2 件を `space` で選び、`n` で `prj-a` に絞る
- **THEN** 選んだものは無くなり、`a` は選んだものをまとめて承認しない

#### Scenario: 隠れた先の承認
- **WHEN** `prj-a` に絞った一覧で、`prj-b` の承認が同じ欄を先に積んでいる件で `a` を押す
- **THEN** 承認せず、`prj-b` の承認の ID と名前、`n` で全部を出す案内が出る

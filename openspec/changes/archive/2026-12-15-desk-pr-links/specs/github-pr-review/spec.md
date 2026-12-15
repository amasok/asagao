## ADDED Requirements

### Requirement: 手元のタスクに PR を結び付ける
`asagao pr link`・`pr unlink`・TUI の「＋ PR を結び付ける」と「結び付けを外す」・MCP の `link_pull_request`・`unlink_pull_request` は、Asana のタスクと同じ決まりで、手元にある手元のタスク (`desk:…`) も受け付ける (MUST)。AI (MCP・CLI) が結べる PR の制限、TUI の決めたことを AI が覆せないこと、1 つのタスクに手で結べる PR は 20 個まで、は Asana のタスクと同じ。上げている途中・上げた後・GitHub に送った後の手元のタスクには結ばず、手元への書き込みと同じく送った先を挙げたエラーにする。手元のタスクが今あって送り終えていないことは、結び付けを書くトランザクションの中で確かめる。
根拠: Issue #263 (design.md 2 章)

#### Scenario: 手元のタスクに結ぶ
- **WHEN** 手元のタスク `desk:8f3a1c0e5b7d2a94` に `asagao pr link desk:8f3a1c0e5b7d2a94 o/r#7` を実行する
- **THEN** 結び付けができ、`task show desk:8f3a1c0e5b7d2a94 --json` の `pull_requests` に `o/r#7` が出る

#### Scenario: 上げた後の手元のタスク
- **WHEN** Asana に上げて `1209876543210` になった手元のタスクの古い gid に `link_pull_request` を呼ぶ
- **THEN** 「この手元のタスクは Asana に上げました (1209876543210)。そちらを指定してください」で断り、`item_links` は変わらない

#### Scenario: AI が関係のない PR を手元のタスクに結ぼうとする
- **WHEN** MCP の `link_pull_request` に、手元のタスクと、キャッシュに無く・見るリポジトリでもなく・作者が自分でもない PR を渡す
- **THEN** 結び付けを作らず、その PR を `gh_pulls` に保存しない

#### Scenario: 確かめと書き込みの間に上げ終える
- **WHEN** 手元のタスクに結ぶ確かめを通ったあと、書き込む前にそのタスクの上げが終わる
- **THEN** 書き込みは断られ、手元の gid の結び付けの行は残らない

### Requirement: PR の本文・ブランチ名の手元の id から結ぶ
GitHub の提供元は、PR のタイトル・本文の `desk:` と 16 桁の小文字の 16 進数 (前が英数字・`_`・`:` でなく、後ろが英数字・`_` でない) と、ブランチ名の `desk` の部分のすぐ次の 16 桁の 16 進数の部分を、手元のタスクの参照として読む (MUST)。解決は、手元にあるならその手元のタスク、Asana に上げ終えたなら上げた先の Asana のタスク (キャッシュに無ければ次の同期で試す)、GitHub に送り終えた・手元に無いなら結ばない。書き込むトランザクションの中で、上げ終えていれば上げた先に替える。git のコミットのメッセージからは手元のタスクを読まない。
根拠: Issue #263 (design.md 3 章)

#### Scenario: 本文の手元の id
- **WHEN** 見るリポジトリの PR の本文に、手元にある `desk:8f3a1c0e5b7d2a94` があって同期する
- **THEN** その PR が手元のタスクに結び付き、TUI の詳細と一覧の行に出る

#### Scenario: ブランチ名の手元の id
- **WHEN** PR のブランチ名が `feat/desk-8f3a1c0e5b7d2a94-login` で、その手元のタスクがある
- **THEN** その PR が手元のタスクに結び付く

#### Scenario: desk の無い 16 進数
- **WHEN** PR のブランチ名が `feat/8f3a1c0e5b7d2a94` で、その id の手元のタスクがある
- **THEN** 何も結び付けない

#### Scenario: 上げ終えた手元の id
- **WHEN** PR の本文の `desk:…` が、Asana に上げて `1209876543210` になった手元のタスクを指す
- **THEN** その PR は `1209876543210` に結び付く

## MODIFIED Requirements

### Requirement: 手で結ぶ・外す
`asagao pr link <タスク> <PR>`・TUI の「＋ PR を結び付ける」・MCP の `link_pull_request` は、PR がキャッシュに無ければ GitHub から取ってから `manual` の結び付けを作り、書き手 (`tui`・`cli:agent`・`mcp:<名前>`) を `actor` に記録する (MUST)。GitHub につながらなければ何も書かない。2 回結んでも 1 行。`pr unlink`・TUI・`unlink_pull_request` で外すと `manual` の行を `removed` にし、本文から読んだ同じ組も出さない。タスクはキャッシュにある Asana のタスクか手元のタスク (`desk:…`)、PR は `https://github.com/<owner>/<name>/pull/<番号>` か `<owner>/<name>#<番号>` の形だけを受け付ける。
根拠: 実装で書く、Issue #263 (desk-pr-links の design.md 2 章)

#### Scenario: 本文にある結び付けを外す
- **WHEN** 本文の参照で結ばれた PR を `pr unlink` で外し、もう一度同期する
- **THEN** その PR はタスクに出ない

#### Scenario: オフラインで結ぶ
- **WHEN** GitHub につながらない状態で `pr link` を実行する
- **THEN** 「GitHub につながらないので結び付けられません」と出し、`item_links` は変わらない

#### Scenario: local の gid
- **WHEN** オフラインで作ってまだ送っていない `local:…` のタスクに `pr link` を実行する
- **THEN** 「結べるのは、キャッシュにある Asana のタスクか、手元のタスク (desk:) だけです」と出し、`item_links` は変わらない

### Requirement: 詳細の画面とコマンドと MCP でレビューを見る
TUI の詳細の画面は、GitHub を使っていて結び付いた PR があるとき「プルリクエスト」の節に、PR ごとの状態・人ごとのレビューと依頼先・CI・未解決のコメント・取った時刻 (取れないときはその理由) を出す (MUST)。CLI の `task show` (と `--json` の `pull_requests`)・`pr show`、MCP の `get_task` の `pull_requests` と `get_pull_request_reviews` も同じ中身を出す。手元のタスク (`desk:…`) の詳細・`task show`・`pr show`・`get_task`・`get_pull_request_reviews` の `task` も同じ。`pr show` と `get_pull_request_reviews` はつながれば取り直してから、だめならキャッシュとその時刻の注記を返す。GitHub を使っていないときは、節も `pull_requests` も出さない。
根拠: 実装で書く (design.md 7 章)、Issue #263

#### Scenario: オフラインでレビューを読む
- **WHEN** GitHub につながらない状態で、前に詳細を取った PR の `get_pull_request_reviews` を呼ぶ
- **THEN** キャッシュのレビューとコメントを返し、`note` に何分前の情報かが入る

#### Scenario: 見つからない結び付け
- **WHEN** 手で結んだ PR を取り直したら GitHub に無かった
- **THEN** 詳細の画面に「見つかりません」と出て、その行から結び付けを外せる

#### Scenario: 手元のタスクの詳細
- **WHEN** GitHub を使っていて、PR を結んだ手元のタスクを TUI で開く
- **THEN** 詳細に「プルリクエスト」の節と「＋ PR を結び付ける」が出て、一覧のその行に `[PR …]` の印が出る

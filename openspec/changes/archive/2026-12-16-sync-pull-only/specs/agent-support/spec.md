## ADDED Requirements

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
`--pull-only` の MCP サーバーは、outbox を通らずに Asana に書く道具 (テンプレートからの作成・プロジェクトの複製) を一覧に出してはならず (MUST NOT)、名前で呼ばれたら何も書かずに断り、断った記録の `reason.code` を `pull_only` にする。outbox に積む送る道具 (`send_to_asana` のタスク・`send_to_github`・`send_comment_to_asana`) は出し、積むだけにする。
根拠: 実装で書く (design.md 3.2)

#### Scenario: すぐ書く道具は出ない
- **WHEN** `--pull-only` のサーバーで `tools/list` を読み、`duplicate_project` を名前で呼ぶ
- **THEN** `duplicate_project` は一覧に無く、呼び出しは何も書かずに断られる

## MODIFIED Requirements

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

## MODIFIED Requirements

### Requirement: 承認の方針を決める
設定 `[write] approval` は `off` (既定) か `required` を取り、asagao は CLI と MCP の書き込みのたびに読み直す (MUST)。設定ファイルが読めない・値が誤り・他人が書けるときは `required` として動く。`asagao mcp --require-approval`、CLI の全体のフラグ `--require-approval`、環境変数 `ASAGAO_REQUIRE_APPROVAL` (`0`・`false`・`no`・`off`・空以外) は、その呼び出しを設定によらず `required` にし、どれもほかの道のオンを切れない。TUI と `asagao web` の書き込みには効かない。
根拠: 実装で書く (agent-write-approval の design.md 2 章、cli-require-approval の design.md 2 章)

#### Scenario: 他人が書ける設定ファイル
- **WHEN** 設定ファイルが `approval = "off"` で、グループに書き込みの権限がある状態で MCP の `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、偽 Asana に何も届かない

#### Scenario: 読めない設定
- **WHEN** 設定ファイルが TOML として誤りの状態で MCP の `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、偽 Asana に何も届かない

#### Scenario: 読めない設定のコメント
- **WHEN** 設定ファイルが TOML として誤りの状態で `add_comment` を呼ぶ
- **THEN** `require_confirm` も必須として働くので、承認待ちに積まれる前に「confirm is required」で断られ、何も積まれず送られない

#### Scenario: 既定
- **WHEN** 設定も引数も環境変数も無い状態で `update_task` を呼ぶ
- **THEN** 今までどおり送られる

## ADDED Requirements

### Requirement: CLI の呼び出しを必ず承認待ちにする
CLI は全体のフラグ `--require-approval` と環境変数 `ASAGAO_REQUIRE_APPROVAL` を受け付け、どちらかがオンの呼び出しを、設定が `required` のときと同じに扱う (MUST): Asana と GitHub への書き込みは承認待ちに積み、直に書く道と `outbox resolve|retry|discard` は断り、変える値の無い書き込みは積まずに通常の結果を返す。`--require-approval=false` や `ASAGAO_REQUIRE_APPROVAL=0` は設定の `required` を切らない。環境変数の誤った値はオンとして扱い、標準エラーに 1 行出す。
根拠: 実装で書く (design.md 2.1・3 章)

#### Scenario: フラグで積む
- **WHEN** `approval = "off"` で `asagao task complete <gid> --require-approval --json` を実行する
- **THEN** 偽 Asana に書き込みの要求は届かず、JSON に `awaiting_approval: true` と `approval_id` が出る

#### Scenario: 環境変数で積む
- **WHEN** `approval = "off"` で `ASAGAO_REQUIRE_APPROVAL=1` を置き、`asagao comment add <gid> 進めました` を実行する
- **THEN** 承認待ちに積まれ、偽 Asana に何も届かない

#### Scenario: 切れない
- **WHEN** `approval = "required"` で `ASAGAO_REQUIRE_APPROVAL=0` を置き、`asagao task complete <gid> --require-approval=false` を実行する
- **THEN** 承認待ちに積まれる

#### Scenario: 誤った値
- **WHEN** `approval = "off"` で `ASAGAO_REQUIRE_APPROVAL=maybe` を置き、`asagao task complete <gid>` を実行する
- **THEN** 標準エラーにオンとして扱う旨の 1 行が出て、承認待ちに積まれる

#### Scenario: 変える値の無い書き込み
- **WHEN** 完了済みのタスクに `asagao task complete <gid> --require-approval --json` を実行する
- **THEN** `awaiting_approval` は出ず、承認の行も outbox の行も増えない

#### Scenario: 直に書く道
- **WHEN** `approval = "off"` で `asagao api -X PUT /tasks/1 -f name=x --require-approval` を実行する
- **THEN** 断り、偽 Asana に要求が届かない

#### Scenario: dry run
- **WHEN** `asagao task complete <gid> --require-approval --dry-run` を実行する
- **THEN** 積む予定を表示し、本物の store に承認の行も outbox の行も増えない

### Requirement: フラグと環境変数が効く入口
`asagao mcp` は全体のフラグ `--require-approval` か環境変数 `ASAGAO_REQUIRE_APPROVAL` で、`--require-approval` を付けたのと同じになる (MUST)。TUI と `asagao web` にフラグを付けたら断る。環境変数では断らず、TUI と web の書き込みにも効かせない。オンの CLI (と、環境変数がオンの TUI) が `task ask` で動かす子のエージェントのコマンドには `ASAGAO_REQUIRE_APPROVAL=1` を渡す (`[agent] exchange_dir` は子を起こさないので除く)。git のフックが動かす CLI には、エージェントのフラグは届かない。
根拠: 実装で書く (design.md 2.2〜2.4)

#### Scenario: MCP の書き方
- **WHEN** `asagao mcp --require-approval`、`asagao --require-approval mcp`、`ASAGAO_REQUIRE_APPROVAL=1 asagao mcp` のどれかで起動して `update_task` を呼ぶ
- **THEN** どれも承認待ちに積まれる

#### Scenario: TUI に付ける
- **WHEN** `asagao --require-approval` で TUI を起動する
- **THEN** 起動せずに断り、終了コード 1 で終わる。`ASAGAO_REQUIRE_APPROVAL=1` だけなら TUI は起動する

#### Scenario: task ask の子
- **WHEN** `asagao task ask <gid> 質問 --require-approval` で設定のエージェントを動かす
- **THEN** 子の環境に `ASAGAO_REQUIRE_APPROVAL=1` が 1 つだけあり、ほかの `ASAGAO_` の変数は無い

#### Scenario: TUI の task ask の子
- **WHEN** `ASAGAO_REQUIRE_APPROVAL=1` の環境で TUI を起動し、タスクについて設定のエージェントのコマンドに質問する
- **THEN** TUI の書き込みは今のまま送られ、子の環境には `ASAGAO_REQUIRE_APPROVAL=1` がある

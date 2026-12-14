# write-approval Specification

## Purpose

エージェント (CLI と MCP) の書き込みを outbox に承認待ちとして積み、人が TUI (と web の passkey) で中身を見て承認したものだけを Asana と GitHub に送るための基準。承認の内容は指紋とホストだけが持つ鍵 (`approval.key`) の HMAC 署名で守り、送る直前に確かめ直す。読む道 (`approval list`・`list_approvals`) は承認も却下もできない (Issue #246)。

## Requirements

### Requirement: 承認の方針を決める
設定 `[write] approval` は `off` (既定) か `required` を取り、asagao は CLI と MCP の書き込みのたびに読み直す (MUST)。設定ファイルが読めない・値が誤り・他人が書けるときは `required` として動く。`asagao mcp --require-approval` はその MCP サーバーを設定によらず `required` にし、設定で切れない。TUI の書き込みには効かない。
根拠: 実装で書く (design.md 2 章)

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
- **WHEN** 設定も引数も無い状態で `update_task` を呼ぶ
- **THEN** 今までどおり送られる

### Requirement: エージェントと CLI の書き込みを承認待ちに積む
`required` のとき、MCP と CLI (書き手の名乗りによらない) の Asana と GitHub への書き込みは、outbox に `awaiting_approval` の状態で積み、1 回の呼び出しを 1 つの承認 (`apv_` で始まる ID) にまとめる (MUST)。push・sync・書いた直後の送りは、承認されていない行を送らない。手元だけのデータ (`desk:`) は今のまま。承認待ちの行と、人の未送信の行・ほかの承認の行は畳み込まない。入口が方針を決めていない書き込みを store は断る。outbox を通らずに直に書く道 (`asagao api` の書き込み、プロジェクトの作成・アーカイブ・メンバー・テンプレートからの作成・複製) は断る。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 欄・完了・期日・コメント
- **WHEN** `required` で、MCP の `update_task` に `custom_fields`・`completed`・`due_on` のどれかを渡すか、`add_comment` を呼び、続けて `sync` を呼ぶ
- **THEN** 偽 Asana に書き込みの要求は届かず、応答は `sent: false`・`awaiting_approval: true`・`approval_id`・`fingerprint` (12 桁) を持つ

#### Scenario: 名乗らない CLI
- **WHEN** `required` で、`cli:agent` を名乗らない CLI の `task done` を実行する
- **THEN** 承認待ちに積まれ、送られない

#### Scenario: 札では飛ばせない
- **WHEN** `required` かつ `require_confirm` で、`dry_run` の札を付けて `add_comment` を呼ぶ
- **THEN** 承認待ちに積まれ、送られない

#### Scenario: 人の未送信の行に混ぜない
- **WHEN** TUI で期日を変えて送る前に、`required` の MCP が同じタスクの名前を変える
- **THEN** outbox は 2 行に分かれ、push は TUI の行だけを送る

#### Scenario: outbox の道具で送らせない
- **WHEN** `required` で、承認待ちの行か人の未送信の行に `resolve_outbox` の `retry`・`keep_local`・`discard` を呼ぶ
- **THEN** 断り、行は変わらない

#### Scenario: 人の未送信の行を打ち消さない
- **WHEN** TUI でタグ T を足して送る前に、`required` の MCP の `update_task` で `remove_tags: [T]` を渡す
- **THEN** 人の `add_tag` の行は残り、`remove_tag` の行が承認待ちに積まれる

#### Scenario: 人が作った未送信のものを消さない
- **WHEN** TUI で作って送っていないタスクかコメントを、`required` の MCP の `delete_task`・`delete_comment` で消そうとする
- **THEN** 断り、人の作成の行は残る

#### Scenario: 呼び出しの途中の承認は承認できない
- **WHEN** 1 回の呼び出しが 2 つのトランザクションで積む途中で、TUI がその承認を承認しようとする
- **THEN** 封をしていない承認は一覧の承認の対象に出ず、呼び出しが終わってから承認できる

#### Scenario: 直に書く道
- **WHEN** `required` で `asagao api -X PUT /tasks/1 -f name=x` を実行するか、MCP の `create_project` で Asana にプロジェクトを作る
- **THEN** 断り、偽 Asana に要求が届かない

#### Scenario: off では今のまま
- **WHEN** `approval = "off"` で、今の `update_task`・`add_comment`・CLI の書き込みのテストを回す
- **THEN** すべて今のまま通る

### Requirement: TUI で承認し、署名して送る
承認は TUI の承認待ちの画面からだけ行い、画面には書き手・タスク名と gid・欄ごとの before (開いたときに Asana から読み直した値) と after・コメントの全文を出す (MUST)。承認は、画面に出した中身の指紋 (操作の種類・対象・before・after・本文・アカウントを正規化した JSON の SHA-256) と、`approved_by` (`user:tui`)・時刻を記録し、`$XDG_CONFIG_HOME/asagao/approval.key` (32 バイト、0600、シンボリックリンク不可、自分の持ち物、最初の承認で作る) の HMAC-SHA256 で行ごとに署名し、その場で送る。画面を開いた後に中身が変わった承認は承認しない。捨てると行を消してキャッシュを元に戻す。MCP と CLI には承認・却下・捨てる道具とコマンドを置かない。
根拠: 実装で書く (design.md 4 章・6 章、design-tui.md)

#### Scenario: 承認すると 1 回だけ送る
- **WHEN** `update_task` の承認待ちを TUI で承認する
- **THEN** 偽 Asana に 1 回だけ送られ、承認は `done` になり、読み直した値が記録される

#### Scenario: エージェントには承認の道具が無い
- **WHEN** `required` の MCP の `tools/list` と、CLI のコマンドの一覧を見る
- **THEN** 承認・却下・承認待ちを捨てる道具とコマンドが無い

#### Scenario: 鍵の置き場所が正しくない
- **WHEN** `approval.key` がシンボリックリンクか、0644 のときに承認する
- **THEN** 承認できず、わけを出し、何も送らない

### Requirement: 送る直前に確かめ、送った後に読み直す
承認の行を送る直前に、asagao は署名・承認の写しと今の行・承認のすべての行から作り直した指紋・取り消しの一覧・Asana の今の値 (承認した before と同じか) を確かめ、1 つでも合わなければ送らずに承認を `held` (理由つき) にする (MUST)。送った後に読み直して after と比べ、違えば `done` に `mismatch: true` と読み直した値を付け、再送しない。`done`・`discarded` の承認の ID は鍵の隣の取り消しの一覧に書き、ストアの状態を書き戻しても送らない。
根拠: 実装で書く (design-send.md 1 章、design.md 6 章)

#### Scenario: 署名の無い承認
- **WHEN** ストアに直接、`approval_id` を持つ `pending` の行を、署名なしか違う鍵の署名で足して push する
- **THEN** 送られず、その承認は `held` になる

#### Scenario: 承認の後に Asana の値が変わった
- **WHEN** 期日の変更を承認した後、送る前に偽 Asana の期日を別の値にする
- **THEN** 送られず `held` になり、理由に期日が変わったことが出る

#### Scenario: 読み直した値が違う
- **WHEN** 承認して送った後、偽 Asana が after と違う値を返す
- **THEN** 承認は `done` で `mismatch: true` と読み直した値を持ち、再送しない

#### Scenario: 済んだ承認を送り直させる
- **WHEN** `done` の承認の行を、同じ署名のままストアに書き戻して push する
- **THEN** 取り消しの一覧にあるので送られず `held` になる

### Requirement: 承認の記録を読む
`asagao approval list [--all] [--json]`・`asagao approval show <id> [--json]` と MCP の `list_approvals`・`get_approval` は、何も書かず、Asana と鍵を読まずに承認の記録を返す (MUST)。一覧の 1 件は `tool`・`scope`・`id`・`kind`・`summary`・`fingerprint`・`created_by`・`created_at`・`state` (と、`held`・`failed` の `reason`) を持ち、`web_path` は asagao web があるときだけ出す。`recorded.signature_checked` はいつも `false`。MCP の 2 つの道具は `--read-only` でも出す。
根拠: 実装で書く (design-read.md)

#### Scenario: 一覧の形
- **WHEN** 承認待ちが 1 件ある状態で `asagao approval list --json` を実行する
- **THEN** `schema_version: 1` と、上の鍵を持つ 1 件が返り、`web_path` は無い

#### Scenario: 読むだけの MCP
- **WHEN** `asagao mcp --read-only` で `list_approvals` を呼ぶ
- **THEN** 承認待ちの一覧が返る

#### Scenario: 署名を確かめたと言わない
- **WHEN** 承認済みの承認を `get_approval` で読む
- **THEN** `recorded.signature_checked` は `false`

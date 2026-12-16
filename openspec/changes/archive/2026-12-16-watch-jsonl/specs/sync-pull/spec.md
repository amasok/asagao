## ADDED Requirements

### Requirement: 取り込みで変わった自分のタスクを記録する
同期の取り込み (`Puller.run`) で、担当が変わる前か後で自分のタスクの手元の行・所属・タグ・カスタムフィールドが変わったとき、または新しく入ったとき、取り込みと同じトランザクションで `asana_changes` に 1 行 (`task_changed`・`task_added`、変わった項目の名前) を残す (MUST)。担当が自分のタスクを Asana が無い・見せないと答えて手元から消したときは `task_removed` を残す。未送信の手元の変更があるだけ、送信のあとの読み直し、検索・1 件の取得・プロジェクトを開いた時の取得・完了済みの取り込み、全件の取り直しの片付けでは残さない。初めての同期では残さず、`task_added` は Asana の `modified_at` が前の同期より後のものだけ残す。名前・本文など Asana から来た文字列は持たない。残すのは新しい 1000 行で、番号は使い回さない。
根拠: Issue #279 (design-asana.md 2・3 章)

#### Scenario: ほかの人が自分のタスクの期日を変えた
- **WHEN** Asana で自分のタスクの期日が変わり、取り込むだけの同期をする
- **THEN** `asana_changes` に `op: "task_changed"`・`changed: ["due"]` の行が 1 行でき、もう一度同期しても増えない

#### Scenario: 自分の送信の跳ね返り
- **WHEN** 手元で期日を変えて送り、送信がその答えで手元を読み直してから取り込む
- **THEN** `asana_changes` に行はできない

### Requirement: 取りやめになった書き込みを記録する
Asana への書き込みが取りやめになって破棄の記録 (`discarded_changes`) に入るとき、同じトランザクションで `asana_changes` に `op: "write_dropped"` (`task_gid`・`write_kind`・`discard_id`) を残す (MUST)。初期化で消したもの・GitHub の分・アカウントの変更で一度に捨てたものは残さない。理由の文は持たない。
根拠: Issue #279 (design-asana.md 3 章)

#### Scenario: マイルストーンへの付け替えを取りやめた
- **WHEN** 開始日のあるタスクをマイルストーンにする変更を送り、Asana 側に開始日があるため種類の変更が取りやめになる
- **THEN** `write_dropped` の行ができ、その `discard_id` は `asagao outbox discarded --json` の `id` と同じ

### Requirement: 自分の送信を Asana の変更として記録しない
送信が手元の記録を終えるときと同じトランザクションで、そのタスクに手元の時刻 (`local_sent_at`) を残す (MUST)。取り込みで変わったのが Asana の `modified_at` だけで、前の取り込みのあとに自分が送っていたタスクは、`asana_changes` に記録しない。
根拠: Issue #279 (design-asana.md 2・3 章)

#### Scenario: 自分のコメントの跳ね返り
- **WHEN** MCP の `add_comment` で自分のタスクにコメントを送り、そのあと同期で取り込む
- **THEN** `asana_changes` に行はできない

### Requirement: アカウントが変わったら変更の記録を消す
同期で前と違うアカウントを記録するとき、`asana_changes` の行を全部消す (MUST)。番号は続け、前の番号で読むと `gap` になる。
根拠: Issue #279 (design-asana.md 2 章)

#### Scenario: 別のアカウントでログインし直す
- **WHEN** 別のアカウントでログインし直して同期し、前の `next_after` で `asagao task changes` を呼ぶ
- **THEN** 前のアカウントのタスクの gid は返らず、`gap: true` が返る

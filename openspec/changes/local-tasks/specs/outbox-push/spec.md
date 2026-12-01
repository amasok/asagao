## ADDED Requirements

### Requirement: 手元が指すローカル gid の対応は残す
手元のタスクの `sent_to` がローカル gid を指している間は、そのローカル gid と本物の gid の対応 (`gid:`) を消さない (MUST)。今の「送った記録は使われている間残す」の条件に足す。
根拠: 実装で書く

#### Scenario: 手元だけが上げた先を指している
- **WHEN** outbox にもキャッシュにも無いローカル gid を、手元のタスクの `sent_to` だけが指している
- **THEN** その gid の対応は消さない

### Requirement: 手元のものは outbox に積まない
outbox に積む共通の入口 (`saveOp`・`savePayload`) は、`task_gid`・payload・base のどこかに `desk:` を含む操作を `ErrDeskInOutbox` で断り、何も積まない (MUST)。push も送る前に同じ検査をし、含んでいたら Asana に送らずに失敗にする。
根拠: 実装で書く

#### Scenario: コードの誤りで手元の gid が payload に入る
- **WHEN** `create_task` の payload の `parent` に `desk:` の gid を入れて積もうとする
- **THEN** `ErrDeskInOutbox` になり、outbox は変わらない

### Requirement: 上げた作成の付け替えで手元も書き換える
`replaceLocalTaskGID` は、ローカル gid を本物に書き換えるのと同じトランザクションで、そのローカル gid を `sent_to` に持つ手元のタスクの `sent_to` を本物の gid にし、手元の中身 (説明とコメント) を消して印だけにする (MUST)。
根拠: 実装で書く

#### Scenario: 上げたタスクが送れた
- **WHEN** 手元から上げた `local:` のタスクの作成が送れる
- **THEN** 手元の `sent_to` が本物の gid になり、手元のプロジェクトの一覧に出なくなる

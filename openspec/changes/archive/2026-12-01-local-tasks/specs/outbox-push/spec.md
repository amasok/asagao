## ADDED Requirements

### Requirement: 手元が指すローカル gid の対応は残す
手元のタスクの `sent_to` がローカル gid を指している間は、そのローカル gid と本物の gid の対応 (`gid:`) を消さない (MUST)。今の「送った記録は使われている間残す」の条件 (`resultTables`) に `desk_tasks.sent_to` を足す。
根拠: 実装で書く

#### Scenario: 手元だけが上げた先を指している
- **WHEN** outbox にもキャッシュにも無いローカル gid を、手元のタスクの `sent_to` だけが指している
- **THEN** その gid の対応は消さない

### Requirement: 手元のものは outbox に積まない
outbox に積む共通の入口 (`saveOp`・`savePayload`) は、操作の `task_gid` と、操作の種類ごとの gid の項目 (`parent`・`project(s)`・`section`・`insert_before`/`insert_after`・`dependencies`/`dependents`・`tags`・`followers` など、`domain/outbox` の一覧) に `desk:` があれば `ErrDeskInOutbox` で断り、何も積まない (MUST)。名前・説明・コメントの本文は見ない。push も送る前に同じ検査をし、含んでいたら Asana に送らずに失敗にする。
根拠: 実装で書く

#### Scenario: コードの誤りで手元の gid が payload に入る
- **WHEN** `create_task` の payload の `parent` に `desk:` の gid を入れて積もうとする
- **THEN** `ErrDeskInOutbox` になり、outbox は変わらない

#### Scenario: 本文に手元の gid が書いてある
- **WHEN** 説明に `desk:0123456789abcdef` を含む Asana のタスクを作る
- **THEN** ふつうに積まれて送られる

### Requirement: 上げたものの付け替えで手元も書き換える
`replaceLocalTaskGID` は、ローカル gid を本物に書き換えるのと同じトランザクションで、そのローカル gid を `sent_to` に持つ手元のタスクの `sent_to` を本物の gid にし、説明を消して上げた印にする (MUST)。コメントの付け替え (`ReplaceLocalStory`) は、同じトランザクションで、そのローカルのコメントの gid を `sent_to` に持つ手元のコメントを消す。
根拠: 実装で書く

#### Scenario: 上げたタスクが送れた
- **WHEN** 手元から上げた `local:` のタスクの作成が送れる
- **THEN** 手元の `sent_to` が本物の gid になり、手元のプロジェクトの一覧に出なくなる

### Requirement: 上げる作成を捨てるときは手元に戻す
`create_task`・`add_comment` を outbox から捨てる処理 (`DiscardOp`・`discardLocalTask`・`DiscardDeletedTask`・`ResetUpTo`) は、同じトランザクションで、そのローカル gid を `sent_to` に持つ手元の行を手元に戻す (MUST)。手元から上げた作成が 404 以外の 4xx で断られ、一度も届いていないときは、push は理由 `rejected` で記録して捨て、手元に戻す。手元から上げたものでない作成の扱いは変えない。
根拠: 実装で書く

#### Scenario: 手元から上げた作成が 400
- **WHEN** 手元から上げたタスクの作成が 400 で断られる
- **THEN** 作成は破棄の記録 (理由 `rejected`) に入り、手元のタスクが戻る

#### Scenario: ふつうの作成が 400
- **WHEN** 手元と関係のない作成が 400 で断られる
- **THEN** 今までどおり失敗として outbox に残る

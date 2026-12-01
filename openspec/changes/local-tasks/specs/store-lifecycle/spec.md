## MODIFIED Requirements

### Requirement: 未送信の変更があれば初期化しない
初期化は、指定した番号より新しい outbox の操作があれば `ErrUnsentChanges` を返し、何も消さない (MUST)。消すときは 1 つのトランザクションで、outbox の操作を「破棄した変更」(理由は `reset`) として記録してから、キャッシュの表を消す。バックアップ付きの初期化は、先に操作と破棄の記録を JSON (0700 のフォルダ、fsync) に書き、書けなければ何も消さない。手元だけのデータ (`desk_*` の表) は消さない。TUI の初期化の確認には、手元のタスクが消えないことと、その件数を書く。
根拠: internal/store/reset.go:38-130; reset_backup.go:18-110; TestResetRefusesWithUnsentChanges, TestResetDeletesOnlyConfirmedChanges, TestResetWithBackup; 手元の部分は実装で書く

#### Scenario: 確認のあとに新しい操作が積まれた
- **WHEN** 利用者が確認したあとに、ほかのプロセスが新しい操作を積む
- **THEN** 初期化は `ErrUnsentChanges` で止まり、新しい操作は残る

#### Scenario: 手元のタスクがある
- **WHEN** 手元のタスクが 5 件ある store を初期化する
- **THEN** キャッシュは消え、手元のタスク 5 件はそのまま残る

## ADDED Requirements

### Requirement: 手元の表に触ってよい場所
`desk_` を含む SQL の文字列は、`internal/store` の手元を扱うファイル (`desk*.go`)・移行 (`schema.go`)・付け替えと戻すときの呼び出し口だけに置く (MUST)。`desk_` を含む `REPLACE` と `DROP` は移行の外では書かない。`internal/sync` は手元の store の関数を呼ばない。archtest でこれを確かめ、表の名前を組み立てる SQL を見落とさないよう、同期と初期化の後に手元の行が残ることを動かして確かめるテストと組み合わせる。
根拠: 実装で書く

#### Scenario: 同期の片付けに手元の表を足してしまう
- **WHEN** `write.go` の消す処理に `DELETE FROM desk_tasks` を書く
- **THEN** archtest が失敗する

### Requirement: 手元の表の移行
手元の表 (`desk_projects`・`desk_sections`・`desk_tasks`・`desk_comments`・`desk_activity`・`desk_meta`) は、`migrations` の末尾に足す 1 つの移行で作る (MUST)。既存の表は変えない。
根拠: 実装で書く

#### Scenario: 前の版の store を開く
- **WHEN** 26 個の移行が当たった store.db を開く
- **THEN** 手元の表ができ、キャッシュと outbox はそのまま残る

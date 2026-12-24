## MODIFIED Requirements

### Requirement: 未送信の変更があれば初期化しない
初期化は、指定した番号より新しい、届いていない操作 (`outbox.Undelivered`) があれば `ErrUnsentChanges` を返し、何も消さない (MUST)。消すときは 1 つのトランザクションで、その操作を「破棄した変更」(理由は `reset`) として記録してから、キャッシュの表を消す。バックアップ付きの初期化は、先にその操作と破棄の記録を JSON (0700 のフォルダ、fsync) に書き、書けなければ何も消さない。ローカルだけのデータ (`desk_*` の表) は消さない。TUI の初期化の確認には、ローカルのタスクが消えないことと、その件数を書く。
根拠: store/reset.go; reset_backup.go; TestResetRefusesWithUnsentChanges, TestResetDeletesOnlyConfirmedChanges, TestResetWithBackup; ローカルの部分は実装で書く

#### Scenario: 確認のあとに新しい操作が積まれた
- **WHEN** 利用者が確認したあとに、ほかのプロセスが新しい操作を積む
- **THEN** 初期化は `ErrUnsentChanges` で止まり、新しい操作は残る

#### Scenario: ローカルのタスクがある
- **WHEN** ローカルのタスクが 5 件ある store を初期化する
- **THEN** キャッシュは消え、ローカルのタスク 5 件はそのまま残る

## ADDED Requirements

### Requirement: 初期化は送り済みの行を未送信に数えない
承認が片付くまで残る送り済み (`sent`) の行は、初期化の未送信の件数・断る判断・JSON への書き出し・破棄した変更・監査の記録のどれにも入れずに消す (MUST)。GitHub のログアウトとアカウントの切り替えで GitHub の行を消すときも同じ。
根拠: Issue #393; store/reset.go; reset_backup.go (`asanaUndelivered`); gh_outbox.go (`discardGitHubOpsTx`); TestResetLeavesSentEntriesOut, TestGitHubLogoutLeavesSentEntriesOut, TestGitHubLogoutKeepsTheIssueMade

#### Scenario: 送り済みの行と未送信の行がある
- **WHEN** 1 件が送り済み、1 件が断られた承認がある store を初期化する
- **THEN** 未送信は 1 件と数え、破棄した変更に残るのも断られた 1 件だけになる

#### Scenario: 送り済みの行だけがある
- **WHEN** outbox に送り済みの行だけがある store を、確認なしで初期化する
- **THEN** 断られずに初期化され、破棄した変更にも監査の記録にも、捨てたとは残らない

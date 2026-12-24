## ADDED Requirements

### Requirement: 初期化は届いていない変更だけを未送信に数える
初期化の前に見せる未送信の件数、初期化を断る判断、JSON への書き出し、破棄した変更と監査の記録は、Asana にまだ届いていない行 (`outbox.Undelivered`) だけを対象にする (MUST)。承認が片付くまで残る送り済み (`sent`) の行は、どれにも入れずに消す。GitHub のログアウトとアカウントの切り替えで GitHub の行を消すときも同じ。
根拠: Issue #393; store/reset.go, reset_backup.go (asanaUndelivered), gh_outbox.go (discardGitHubOpsTx); TestResetLeavesSentEntriesOut, TestGitHubLogoutLeavesSentEntriesOut

#### Scenario: 送り済みの行と未送信の行がある
- **WHEN** 1 件が送り済み、1 件が断られた承認がある store を初期化する
- **THEN** 未送信は 1 件と数え、破棄した変更に残るのも断られた 1 件だけになる

#### Scenario: 送り済みの行だけがある
- **WHEN** outbox に送り済みの行だけがある store を、確認なしで初期化する
- **THEN** 断られずに初期化され、破棄した変更にも監査の記録にも、捨てたとは残らない

## ADDED Requirements

### Requirement: 進みの止まった通信は打ち切る
Asana への要求とトークンの取得・更新は、進みが 60 秒止まったら打ち切り、接続のエラーとして扱う (MUST)。進みとは、要求の本文の次の部分を送り出すこと、送り終えたあとに応答が始まること、応答の本文の次の部分が届くこと。送り出した本文のうち回線に残りうる分 (4 MiB まで) には、毎秒 32 KiB で運べるだけの時間を足す。要求全体の時間には上限を付けない (MUST NOT)。打ち切ったあとは送信のロックを放し、次の同期を始められる。打ち切った要求は、クライアントの中では送り直さない。
根拠: internal/netlimit/netlimit.go; TestNoAnswer, TestAnswerStops, TestSlowUpload, TestUploadStops, TestSilentAsanaIsGivenUpOn

#### Scenario: 応答が来ない
- **WHEN** Asana が接続を保ったまま、60 秒のあいだ何も返さない
- **THEN** 同期は接続のエラーで終わり、次の同期を始められる

#### Scenario: 遅い回線で大きな添付を送る
- **WHEN** 添付の送信に 60 秒より長くかかるが、送り続けている
- **THEN** 打ち切らずに送り終える

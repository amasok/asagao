## MODIFIED Requirements

### Requirement: 接続のエラーの扱い
接続のエラーでは、届いていないと分かれば (接続できない、DNS、ログインしていない、トークンの更新の失敗) `pending` に戻して試した回数を戻す (MUST)。それ以外は、再送してよい操作なら `pending`、再送してはいけない操作なら自動確認中にする。どちらも push はそこで止める。
根拠: push.go:392-405, :419-425, :605-625; TestPushOfflineKeepsQueue, TestPushConnectionDroppedDuringCreate, TestPushOfflineDoesNotCountAttempts, TestPushStalledWriteIsVerified

#### Scenario: オフラインで送る
- **WHEN** 接続できない状態で push する
- **THEN** 操作は `pending` のまま残り、`attempts` は増えない (TestPushOfflineDoesNotCountAttempts)

#### Scenario: 作成のあとに接続が切れた
- **WHEN** `create_task` を送ったあと、応答の前に接続が切れる
- **THEN** 再送せず自動確認中にする

#### Scenario: 作成の応答が来ないので打ち切った
- **WHEN** `create_task` を送ったあと、応答が来ないまま時間切れになる
- **THEN** 自動確認中にし、次の push で Asana を見て、届いていれば送り直さない (TestPushStalledWriteIsVerified)

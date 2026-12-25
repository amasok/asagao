## MODIFIED Requirements

### Requirement: 自分とほかのエージェントの書き込みでは起きない
省いたときに起こすローカルの行は、書き手が `tui`・`web`・`chrome` の行と承認の結果だけとしなければならない (MUST)。`include_agents` でほかのエージェントと CLI の行も起こすが、書き手とレーンがどちらも自分と同じ行では起こさない。`projects` はローカルと Asana の行を、`lane` はローカルの行を絞る。絞りで落とした行の先まで `cursor` を進める。自分あての頼みごとは絞らない。
根拠: Issue #361 (design-wait.md 1・4 章)、Issue #436 (chrome-inline design-write.md 5 章)

#### Scenario: 自分の書き込み
- **WHEN** 待っているエージェントと同じサーバーから、ローカルの会話に書く
- **THEN** 待ちは終わらない

#### Scenario: 絞りの外の頼みごと
- **WHEN** プロジェクト A に絞って待つ見張りを、利用者が選んで、プロジェクト B のタスクについて頼む
- **THEN** 待ちは終わり、その頼みごとが返る

#### Scenario: 自分の書き込みがたくさん続いた後ろ
- **WHEN** 自分の書いた 150 行の後ろに、利用者の書いた 1 行がある `cursor` で待つ
- **THEN** 待たずに、利用者の 1 行が返る

#### Scenario: Chrome から返事を書く
- **WHEN** `include_agents` を付けずに待っている間に、利用者が Chrome の拡張から会話に書く
- **THEN** 待ちは終わり、`by` が `chrome` の行が返る

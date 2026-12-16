## MODIFIED Requirements

### Requirement: Item のフィールドを outbox を通して変える
asagao は、書ける Project (設定にあり、`missing` でなく、`can_update` が真) のキャッシュにある Item の、定義にある単一選択・Iteration・日付・数値・テキストのフィールドの値を変える・消す操作を、`place = 'github'` の `github.set_field` として outbox に積み、キャッシュの値をすぐ変える (MUST)。つながっていればすぐ送り、つながらなければ次の同期で送る。ただし送らない MCP サーバー (`--pull-only`) では積むだけで、取り込むだけの同期 (`PullOnly`) でも送らない。同期で Item を書き直すときは、送っていない・送っている途中・競合の `github.set_field` の値を残す。
根拠: 実装で書く (design.md 3・4 章)、Issue #272 (design.md 1.2・3.1)

#### Scenario: オフラインで Status を変える
- **WHEN** つながらない状態で Item の Status を In Progress にし、そのあとつながって同期する
- **THEN** 変えた直後から一覧の Item は In Progress で、同期で偽の GitHub に `updateProjectV2ItemFieldValue` が 1 本届き、outbox の行が消える

#### Scenario: 送る前の同期で値が戻らない
- **WHEN** Status を変えて送る前に、偽の GitHub が古い Status を返す Item の同期を行う
- **THEN** キャッシュの Item の Status は変えた値のまま

#### Scenario: 書けない Project
- **WHEN** `viewerCanUpdate` が偽の Project の Item の Status を CLI で変える
- **THEN** 「この Project を変える権利がありません」で断り、outbox に何も積まない

#### Scenario: 送らないサーバーで Status を変える
- **WHEN** `--pull-only` の MCP サーバーで、つながった状態で Item の Status を変える
- **THEN** 一覧の Item はすぐ変わり、偽の GitHub に mutation は届かず、`github.set_field` が outbox に残る

## ADDED Requirements

### Requirement: 取り込みは手元のデータに触らない
差分・全件の同期、Events、batch の 404/403、プロジェクトとワークスペースの片付け、セクションとコメントの入れ直しは、手元のデータ (`desk_*` の表) を消さず、書き換えない (MUST)。アカウントが変わって同期が止まったときも、手元はそのまま読み書きできる。
根拠: 実装で書く

#### Scenario: 全件の同期
- **WHEN** 手元のプロジェクトとタスクがある store で、全件の同期をする
- **THEN** 手元のプロジェクトとタスクは 1 件も減らず、中身も変わらない

#### Scenario: 別のアカウントでログインし直した
- **WHEN** 同期が `ErrAccountChanged` で止まる
- **THEN** 手元のタスクは一覧に出て、作る・変えることができる

### Requirement: 手元の gid で Asana に問い合わせない
sync の入口 (`FetchDetails`・`OpenProject`・`WantProject` など) は、`gid.IsServer` でない gid (`local:`・`desk:`) を問い合わせずに飛ばし、キャッシュの状態も書かない (MUST)。Asana のクライアントは、パスに `desk:` を含むリクエストを送らずにエラーにする。
根拠: 実装で書く

#### Scenario: TUI で手元のプロジェクトを開く
- **WHEN** オンラインの TUI で手元のプロジェクトとタスクを開く
- **THEN** 偽の Asana サーバーへのリクエストのどの URL にも `desk:` が出ず、`sync_state` に `desk:` のキーが増えない

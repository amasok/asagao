## ADDED Requirements

### Requirement: 読むだけで開く
`store.OpenReadOnly` は、store を `mode=ro` と `query_only` で開き、フォルダも store のファイルも作らず、移行・控え・片付けをしない (MUST)。スキーマの版がこのビルドと違えば、古いときは `ErrOlderSchema`、新しいときは `ErrNewerSchema` で開かない。読んだ文字は `store.Open` と同じく termsafe を通す。
根拠: 実装で書く (chrome-extension-view design-read.md 4 章)

#### Scenario: store が無い
- **WHEN** store のファイルが無い場所を読むだけで開く
- **THEN** 失敗し、フォルダもファイルもできない

#### Scenario: 古い版の store
- **WHEN** このビルドより古い版の store を読むだけで開く
- **THEN** `ErrOlderSchema` を返し、版も中身も変わらず、`backups/` に控えもできない

#### Scenario: 書き込む
- **WHEN** 読むだけで開いた store で書き込みの関数を呼ぶ
- **THEN** SQLite が断り、中身は変わらない

#### Scenario: ほかのプロセスが書いている
- **WHEN** TUI が書いている間に、読むだけで開いて読む
- **THEN** 読めて、TUI の書き込みも失敗しない

### Requirement: 今の版のまま書ける形で開く
`store.OpenCurrent` は、もうある、このビルドと同じ版の store だけを書ける形で開き、作成・移行・控え・送信の片付けをしない (MUST)。版が違えば `ErrOlderSchema` か `ErrNewerSchema` で開かない。開いたあとに版が変わったら、書き込みのトランザクションは何も書かずに失敗する。
根拠: 実装で書く (chrome-extension-view design-pull.md 10.4 章)

#### Scenario: 古い版か、無い store
- **WHEN** このビルドより古い版の store か、store の無い場所を開く
- **THEN** 失敗し、版も中身も変わらず、控えも新しいファイルもできない

#### Scenario: 開いている間の移行
- **WHEN** 開いたあとで、ほかの新しい asagao が store を移行し、それから書く
- **THEN** 書き込みは `ErrNewerSchema` で失敗し、中身は変わらない

## ADDED Requirements

### Requirement: Issue と PR の Item にコメントを書く
asagao は、設定にある Project の、キャッシュにある Item の中身が Issue か PR のとき、コメントを `place = 'github'` の `github.add_comment` として outbox に積み、`addComment` で送る (MUST)。相手の id はキャッシュから取り、引数では受けない。下書きの Item・キャッシュに無い Item・空の本文・60,000 文字を超える本文・改行とタブのほかの制御文字を含む本文は、積まずに断る。本文に書かれた asagao の印の始まりは取り除く。コメントの編集と削除はしない。
根拠: Issue #327 (design-327.md)

#### Scenario: Issue にコメントを書く
- **WHEN** TUI で Issue の Item を選び、`c` で文を書いて `enter` を押す
- **THEN** 偽の GitHub に `addComment` が 1 本届き、本文の末尾に行の印が付き、画面には印が出ない

#### Scenario: 下書きに書こうとする
- **WHEN** 下書きの Item で `c` を押す
- **THEN** 書く窓は開かず、下書きにはコメントを書けないと出る

#### Scenario: オフラインで書く
- **WHEN** つながらない状態でコメントを書く
- **THEN** 詳細の会話の末尾に「未送信」と出て、次につながった同期で 1 本届く

### Requirement: 送れたか分からないコメントは印で照合する
`addComment` に応答が来なかったとき、asagao は、送り直す前に、相手のコメントを更新の新しい順に読み、viewer が書いて本文の末尾に行の印があるものを探し、見つかれば送ったものとする (MUST)。最後まで読むか、更新が「GitHub の時刻で最初に送った 2 分前」より古いコメントに届いたら探し切ったとし、最後に送ってから 1 分たったあとに頭から探し切ったときだけ送り直す。探し切れなければ送り直さず、次の回に続ける。同じ相手への後ろのコメントは、その間は送らない。
根拠: Issue #327 (design-327.md 4 章)

#### Scenario: 書かれていた
- **WHEN** 偽の GitHub がコメントを作ったあと応答を返さず、そのあと同期する
- **THEN** `addComment` は全部で 1 本で、outbox の行が消える

#### Scenario: ほかの人が印を写した
- **WHEN** 応答が来なかったあと、ほかの人が同じ印で終わるコメントを書いている
- **THEN** それを送ったものとせず、探し切ってから送り直す

### Requirement: 断られたコメントはほかの送信を止めない
GitHub がコメントを断ったとき (会話のロック・権限・トークンの scope の不足・相手が無い) は、asagao はその行だけを「失敗」にして理由を残し、ほかの GitHub の変更は送り続ける (MUST)。Project を書けないものにも、Item を消えたものにもしない。
根拠: Issue #327 (design-327.md 4 章)

#### Scenario: コメントの権限だけが無い
- **WHEN** Project は書けてリポジトリには書けないトークンで、コメントとフィールドの変更を積んで同期する
- **THEN** コメントは要る権限を添えて「失敗」になり、フィールドの変更は届く

### Requirement: エージェントの GitHub のコメントの守り
MCP と CLI からの GitHub のコメントは、設定 `[github] repos` のリポジトリの Issue と PR にだけ書け、10 分以内に同じ相手と本文で dry run をしていて、それをまだ使っていないときだけ積む (MUST)。MCP は dry run が返した確認札で、CLI は記録した dry run で確かめる。エージェントが書いたものには署名の 1 行を付け、その署名が GitHub で隠れる本文 (閉じていないコードの囲みやタグ、HTML のコメントなど) は断る。1 つの MCP サーバーで 1 時間に 10 回を超えたら断る。`approval = "required"` なら承認を待ち、承認の画面には行き先と本文の全部を出し、人が書き換えられるのは本文だけにする。`asagao hook allow-local-only` は許可しない。
根拠: Issue #327 (design-327.md 5 章)

#### Scenario: 設定に無いリポジトリ
- **WHEN** Project に入っている、`[github] repos` に無いリポジトリの Issue の Item に、MCP の `add_comment` を呼ぶ
- **THEN** 断り、outbox に何も積まない

#### Scenario: 署名を隠す
- **WHEN** MCP の `add_comment` の本文の最後の行が `<!--` で終わる
- **THEN** 断り、outbox に何も積まない

#### Scenario: 札を付けない
- **WHEN** `dry_run` を呼ばずに `gh:PVTI_…` へ `add_comment` を呼ぶ
- **THEN** 断り、outbox に何も積まない

#### Scenario: 承認で本文を書き換える
- **WHEN** 承認待ちの GitHub のコメントの本文を人が書き換えて承認する
- **THEN** 書き換えた本文の末尾に印が付いて、積んだときの Issue に 1 本届く

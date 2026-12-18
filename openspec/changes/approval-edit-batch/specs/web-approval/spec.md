## ADDED Requirements

### Requirement: web の承認の画面に理由と書き換えを見せる
`asagao web` の承認の画面は、承認の理由のコメントを書き手の名前の付いた枠に文字として (エスケープし、見えない文字・双方向の書式文字を見える形にして) 出し、変更に番号を付け、人が書き換えた欄に印と AI の値を、外した変更の一覧を出さなければならない (MUST)。
根拠: Issue #294 (design-edit.md 6 章、design-batch.md 6 章)

#### Scenario: 理由のある承認を開く
- **WHEN** `<script>` と U+202E を含む理由の承認を web で開く
- **THEN** 理由は文字として枠に出て、スクリプトは動かず、U+202E は見える形で出る

#### Scenario: TUI で書き換えた後の web の承認
- **WHEN** web で中身を開いた承認を、TUI で書き換えてから、web で承認する
- **THEN** その承認は外れて承認されず、中身が変わったと出る

### Requirement: web で書き換え・外す
`asagao web` の承認の画面は、承認の行の書き換えと「この変更を外す」を受け、保存は、画面の指紋・下書きの SHA-256・セッションを混ぜた書き換え用のチャレンジ (2 分・1 度きり、承認のチャレンジと使い回せない) に対する UV つきの assertion を、登録した鍵で確かめたときだけ行わなければならない (MUST)。要求は今の `/api/` の守りと本文 256 KiB の上限を通し、値はサーバーが確かめる。書き手は `user:web` として残し、保存したら承認はせず、新しい画面で差分を出し直して、もう一度 passkey で承認させる。
根拠: Issue #294 (design-web-edit.md)

#### Scenario: 期日を書き換えて承認する
- **WHEN** web で期日を書き換え、preview を見て passkey で保存し、新しい画面で passkey で承認する
- **THEN** `edited_by` は `user:web`、書き換えの履歴に web の 1 回が残り、書き換えた期日が送られる

#### Scenario: チャレンジの使い回し
- **WHEN** 書き換えのチャレンジへの assertion を `/api/approve/finish` に送るか、承認のチャレンジへの assertion を `/api/edit/finish` に送る
- **THEN** どちらも何もしない

#### Scenario: 守りに合わない要求
- **WHEN** CSRF のトークン違い・`Origin` 違い・256 KiB を超える本文の `POST /api/edit/preview` か、UV の無い assertion の `POST /api/edit/finish` を送る
- **THEN** どれも断り、承認もキャッシュも変わらない

#### Scenario: その間に TUI が書き換えた
- **WHEN** web で preview を作ったあとに TUI が同じ承認を書き換え、web で finish を送る
- **THEN** 何も変えず、中身が変わったと出る

## MODIFIED Requirements

### Requirement: web の入口は承認だけを書く
web の入口の書き手 (`web`) は、本人確認の証を受け取る承認の口と、passkey で確かめた書き換え・外す・足すの口 (`approval.WebVerified` の印のある ctx) からだけ書け、ほかの書き込み (捨てる・outbox の解決・タスクの書き込み) は store が断る (MUST)。印を付けられるのは web の確かめの口だけで、store は印を確かめてから承認の書き換えに切り替える。TUI の承認の口は web から、web の承認の口は TUI から呼べない。
根拠: Issue #247 (design.md 2.1)、Issue #294 (design-web-edit.md 2 章)

#### Scenario: web の ctx で書く
- **WHEN** 書き手が `web` の ctx でタスクの書き込みか承認を捨てる道を呼ぶ
- **THEN** 断り、outbox もキャッシュも変わらない

#### Scenario: 印の無い web の ctx で書き換える
- **WHEN** passkey の確かめの印の無い `web` の ctx で、store の承認の書き換え・外す・足すの口を呼ぶ
- **THEN** 断り、承認も outbox もキャッシュも変わらない


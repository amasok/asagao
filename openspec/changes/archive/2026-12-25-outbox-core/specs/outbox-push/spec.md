## MODIFIED Requirements

### Requirement: 操作の状態
操作の状態は `pending`・`sending`・`conflict`・`failed`・`awaiting_approval`・`sent` の 6 つ (MUST)。`awaiting_approval` は承認を待つ行、`sent` は届いた承認の行だけが持ち、承認が終わるまで残る。ほかに「自動確認中」の印 `verify` と、`sent_at`・`last_sent_at`・`attempts` を持つ。`sending` は未送信の数に入れ、承認の行は入れない。
根拠: internal/domain/outbox (状態の定数と移り変わりの表)、Issue #387 (design-state.md)

#### Scenario: タスク名を変える
- **WHEN** 送っていないタスクの名前を変える
- **THEN** `update_task` の操作が `pending` で積まれ、payload に `name`、base に元の名前が入る

## ADDED Requirements

### Requirement: 届いたかもしれない操作の記録を失わない
操作が届いたと分かったら、送っている間に状態が変わっていても、届いたと記録しなければならない (MUST)。届いたと記録した承認の行は、ほかの状態に戻さない。届いたか分からず、もう一度送ると二重になりうる操作には、送っている間に承認が止まっていても `verify` を付け、次に送る前に照合する。5xx が続いて `failed` にする承認の行も同じ (承認の外の行は、利用者がやり直すとそのまま送る)。照合している間に承認が止まったら、送らない。
根拠: Issue #387 (design-state.md 2.2〜2.3)

#### Scenario: 送っている間に承認が止まり、承認し直す
- **WHEN** 承認の `add_comment` を送っている間にその承認が止まり、Asana はコメントを作ったが答えは 5xx で、利用者が承認し直す
- **THEN** 送る前に Asana を照合して見つけ、コメントは 1 つだけになる

### Requirement: 送る直前に変わった操作は確かめ直す
送れるかを確かめてから送り始めるまでの間に操作の中身が変わったら、送らずに戻し、変わった中身で確かめ直してから送らなければならない (MUST)。
根拠: Issue #387 (design-push.md 2.1)

#### Scenario: 送り始める直前の編集
- **WHEN** 期日の変更を送り始める直前に、同じタスクの名前を変えて同じ操作に合わさる
- **THEN** 期日と名前の両方が Asana に届き、名前の変更は失われない

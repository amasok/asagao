## ADDED Requirements

### Requirement: 承認の結果の行に人の書き換えを印で載せる
`approval_sent`・`approval_rejected`・`approval_failed`・`approval_held` の行は、その承認を人が書き換えたか変更を外したときだけ `edited: true` を持たなければならない (MUST)。書き換えた値・AI の値・理由のコメントは `local activity --json`・`watch --jsonl`・`list_local_activity` に出さない。
根拠: Issue #294 (design.md 1 章、design-edit.md 5 章)

#### Scenario: 書き換えて送った
- **WHEN** 期日を TUI で書き換えて承認し、送れたあとに `asagao watch --jsonl` を読む
- **THEN** `approval_sent` の行は `"edited": true` を持ち、期日の値も理由も持たない

#### Scenario: 書き換えずに送った
- **WHEN** 書き換えずに承認して送れたあとに `asagao local activity --json` を読む
- **THEN** `approval_sent` の行は `edited` を持たない

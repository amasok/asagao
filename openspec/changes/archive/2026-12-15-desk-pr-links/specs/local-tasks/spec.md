## ADDED Requirements

### Requirement: 上げたら PR の結び付きを引き継ぐ
手元のタスクを Asana に上げ終えて本物の gid に付け替わるとき、同じトランザクションで、その手元のタスクの PR の結び付き (本文から読んだもの・手で結んだもの・外したもの) を上げた先の Asana のタスクに移す (MUST)。`actor`・`state` は変えない。上げた先に同じ PR の同じ `origin` の行があれば、本文から読んだものは上げた先の行を、手で結んだものは `actor` が `tui` の行を (両方同じなら新しいほうを) 残す。上げている途中・照合待ち・手元に戻したときは移さない。GitHub に送り終えたときは移さず、行を手元の gid に残し、送る前の下見に「結び付いた PR n 件は引き継ぎません」と件数を出す。手元のタスクでは PR 欄との食い違いを比べない。
根拠: Issue #263 (design.md 5 章)

#### Scenario: 結んでから上げる
- **WHEN** PR を手で結んだ手元のタスクを Asana に上げ、作成が送れて `1209876543210` になる
- **THEN** `task show 1209876543210 --json` の `pull_requests` に同じ PR が同じ `actor` で出て、手元の gid の結び付けの行は残らない

#### Scenario: TUI が外した組を AI が手元経由で戻そうとする
- **WHEN** 照合で見つかった上げた先の Asana のタスクに TUI が外した PR の組があり、手元のタスクには AI が同じ PR を結んでいる状態で上げ終える
- **THEN** 上げた先のその PR は外れたまま

#### Scenario: 上げられずに戻る
- **WHEN** PR を結んだ手元のタスクを上げ、Asana が断って手元に戻る
- **THEN** 結び付けは手元のタスクのまま出る

#### Scenario: GitHub に送る
- **WHEN** PR を 1 つ結んだ手元のタスクを `send_to_github` の `dry_run` で下見する
- **THEN** 結果に `pull_requests_not_carried: 1` と、引き継がない旨の文が出る。送り終えたあとは、古い gid の `task show --json` にも `pr show` の結び付いたタスクにも出ず、その PR を同期のたびに取り直さない

#### Scenario: 消して戻す
- **WHEN** 本文で結ばれた手元のタスクを消し、その PR が変わって同期したあと、「⌂ 手元の動き」から戻す
- **THEN** 本文の結び付きも手で結んだ結び付きも、そのまま出る

#### Scenario: PR 欄のあるプロジェクトに置いた手元のタスク
- **WHEN** PR 欄を持つ Asana のプロジェクトに置いた手元のタスクに PR を結び、`get_task` で読む
- **THEN** `pull_requests` は出るが、`pr_field_mismatch` は出ない

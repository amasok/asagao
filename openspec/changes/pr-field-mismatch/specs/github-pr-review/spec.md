## ADDED Requirements

### Requirement: 結び付いた PR と PR 欄の食い違いを出す
GitHub を使っているとき、Asana のタスクに PR 欄 (型が `text` で、名前が設定 `[github] pr_field` (既定 `"PR"`) と大文字小文字を区別せずに同じカスタムフィールド。数字だけなら gid) が付いていれば、asagao はタスクに結び付いた PR (`pull_requests` に出るもの) と、PR 欄の値から読んだ PR を比べ、片方にだけあるものを `pr_field_mismatch` (`field`・`only_linked`・`only_in_field`) として出す (MUST)。MCP の `get_task`・`list_tasks`、CLI の `task show --json`・`task list --json` に出し、CLI の `task show` の文字の出力と TUI の詳細には印の行を出す。食い違いが無いとき・PR 欄が無いとき・GitHub を使っていないときはキーを出さない。PR 欄にもタスクにも書き込まない。
根拠: Issue #167

#### Scenario: PR 欄の書き忘れ
- **WHEN** 本文にタスクの URL を書いた PR `owner/repo#12` がタスクに結び付き、タスクの PR 欄が空
- **THEN** `get_task` の `task.pr_field_mismatch.only_linked` が `["https://github.com/owner/repo/pull/12"]` で、`only_in_field` は無い

#### Scenario: 本文の書き忘れ
- **WHEN** タスクの PR 欄に `https://github.com/owner/repo/pull/13` があり、その PR はタスクに結び付いていない
- **THEN** `list_tasks` のそのタスクの `pr_field_mismatch.only_in_field` が `["https://github.com/owner/repo/pull/13"]` になる

#### Scenario: 書き方が違っても同じ PR
- **WHEN** 結び付いた PR が `owner/repo#12` で、PR 欄が `https://GitHub.com/Owner/Repo/pull/12/files`
- **THEN** `pr_field_mismatch` は出ない

#### Scenario: PR 欄の無いタスク
- **WHEN** PR が結び付いたタスクに、名前が `pr_field` と合う `text` の欄が付いていない
- **THEN** `pr_field_mismatch` は出ない

#### Scenario: GitHub を使っていない
- **WHEN** GitHub にログインしておらず、`[github] token = "gh"` でもない状態で、PR 欄に URL のあるタスクを `get_task` で読む
- **THEN** `pr_field_mismatch` は出ない

### Requirement: PR 欄の値の読み方
PR 欄の値は信用できない文字列として、先頭 4 KiB までから PR を 20 個まで読む (MUST)。読むのは、ホストが `github.com` か `www.github.com` の `/<owner>/<repo>/pull/<番号>` の URL (番号のあとは終わりか英数字と `_` 以外) と、`<owner>/<repo>#<番号>` の形だけで、Issue の URL やほかのホストは無視する。比べる鍵は小文字にした `owner/repo` と番号。出す URL は値を写さず、検めた `owner`・`repo`・番号から `https://github.com/<owner>/<repo>/pull/<番号>` に組み直す。
根拠: Issue #167

#### Scenario: 似たホスト
- **WHEN** PR 欄が `https://github.com.example.net/owner/repo/pull/1 https://evilgithub.com/owner/repo/pull/2`
- **THEN** どちらも PR として読まない

#### Scenario: 続きのある番号
- **WHEN** PR 欄が `https://github.com/owner/repo/pull/12x`
- **THEN** PR として読まない

#### Scenario: 制御文字を含む値
- **WHEN** PR 欄が `https://github.com/owner/repo/pull/5` のあとに端末の制御文字を含む
- **THEN** `only_in_field` の URL は `https://github.com/owner/repo/pull/5` で、制御文字は出力のどこにも出ない

#### Scenario: たくさんの URL
- **WHEN** PR 欄に 30 個の PR の URL がある
- **THEN** 読むのは先頭の 20 個まで

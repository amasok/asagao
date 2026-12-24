# タスク

利用者の承認のあとに、1 人が 1 段で実装する。マイグレーションは無い。本物の store・TUI・Asana は使わない (一時の `XDG_*`)。

- [x] 1.1 `internal/procid/` (新規): `procid.go` (`Process`・`Find`・`Gone`・`ErrGone`・`ErrUnknown`)、`procid_darwin.go`、`procid_linux.go` (`parseStat`)、`procid_other.go`。design.md 3 章
- [x] 1.2 `internal/archtest`: `rules_test.go` の層の表・`entryAdapters`・`external` の `golang.org/x/sys`、`texts_test.go` の一覧。`CLAUDE.md` と `docs/design/architecture.md` のパッケージの表に 1 行
- [x] 1.3 `internal/app/agentwait.go`: `WaitParentGone`、`WaitInput.Gone`、`Activity.Wait` の順 (design.md 4 章)
- [x] 1.4 `internal/store/agentwatch.go` の `EndWatcher`: 頼みごとが残るときの `ended_at` を空にする。`internal/domain/agentwatch/agentwatch.go` の `StateOf`: 片付けた CLI の見張りを「いない」にする (design.md 5 章)。コメントも直す
- [x] 1.5 `internal/cli/agentwatch.go`: `agentWaitCmd` (`--parent` の `Value`、相手の検査、知らせ、説明)、`cliWatcher.end`、`agentWaitAgain`、`printAgentWait`。`watchHooks` に偽の `Find`。文は `text_agentwatch.go`
- [x] 1.6 `internal/cli/agentguide.go` の見張りの行と、`docs/agents.md`・`docs/cli.md`、`docs/en/` の同じ箇所 (同じコミットで)。例は `--parent auto`。`auto` が効かない使い方、`parent_gone` とエラーのときは `--parent` を外して待ち直すこと、コンテナの中の知らせ (design.md 6・9 章)
  - 済み: 許可の確認、`docs/cli.md`・`docs/agents.md` (英語版も) の `--parent <pid>` の説明
  - 決定: Claude Code の Manual モードが `$PPID` を止めたので、例は `--parent $PPID` でなく `--parent auto` にする (APPROVED の追記)
- [x] 1.7 テスト: design.md 8 章 (1〜6)。`procid` は macOS の手元でも回す
- [x] 1.8 レビュー (誤って終わらないか・頼みごとを失わないか・入力)
- [x] 1.10 `--parent auto`: `internal/procid` の `Caller` (`caller.go`、OS ごとの親と名前)、`internal/cli/agentparent.go` の値と知らせ、ヘルプ。テストは design.md 8 章の 7・8
- [x] 1.11 `--parent auto` の確かめ: 一時の `XDG_*` で、エージェント役を止めると `parent_gone` になる。`claude -p` の Manual モードで、`Bash(asagao agent wait *)` を許可すれば止まらず、見つけた相手が Claude Code のプロセスである
- [x] 1.12 `auto` のレビュー (正しさ・安全)
- [x] 1.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive agent-wait-parent -y`)。`agent-watch` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

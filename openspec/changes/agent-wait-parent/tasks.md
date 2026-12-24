# タスク

利用者の承認のあとに、1 人が 1 段で実装する。マイグレーションは無い。本物の store・TUI・Asana は使わない (一時の `XDG_*`)。

- [x] 1.1 `internal/procid/` (新規): `procid.go` (`Process`・`Find`・`Gone`・`ErrGone`・`ErrUnknown`)、`procid_darwin.go`、`procid_linux.go` (`parseStat`)、`procid_other.go`。design.md 3 章
- [x] 1.2 `internal/archtest`: `rules_test.go` の層の表・`entryAdapters`・`external` の `golang.org/x/sys`、`texts_test.go` の一覧。`CLAUDE.md` と `docs/design/architecture.md` のパッケージの表に 1 行
- [x] 1.3 `internal/app/agentwait.go`: `WaitParentGone`、`WaitInput.Gone`、`Activity.Wait` の順 (design.md 4 章)
- [x] 1.4 `internal/store/agentwatch.go` の `EndWatcher`: 頼みごとが残るときの `ended_at` を空にする。`internal/domain/agentwatch/agentwatch.go` の `StateOf`: 片付けた CLI の見張りを「いない」にする (design.md 5 章)。コメントも直す
- [x] 1.5 `internal/cli/agentwatch.go`: `agentWaitCmd` (`--parent` の `Value`、相手の検査、知らせ、説明)、`cliWatcher.end`、`agentWaitAgain`、`printAgentWait`。`watchHooks` に偽の `Find`。文は `text_agentwatch.go`
- [ ] 1.6 `internal/cli/agentguide.go` の見張りの行と、`docs/agents.md`・`docs/cli.md`、`docs/en/` の同じ箇所 (同じコミットで)。`$PPID` をそのまま書くこと、`parent_gone` とエラーのときは `--parent` を外して待ち直すこと、コンテナの中の知らせ。先に、Claude Code が `$PPID` の入ったコマンドに許可を求めるかを見る (design.md 6 章)
  - 済み: 許可の確認、`docs/cli.md`・`docs/agents.md` (英語版も) の `--parent <pid>` の説明
  - 保留: ガイドと文書の例の `--parent $PPID`。Claude Code 2.1.358 の Manual モードでは、`Bash(asagao agent wait *)` を許可していても `A variable in this command can't be checked before it runs` で許可を求められた (`claude -p` で確かめた)。利用者に相談して決める
- [x] 1.7 テスト: design.md 8 章 (1〜6)。`procid` は macOS の手元でも回す
- [x] 1.8 レビュー (誤って終わらないか・頼みごとを失わないか・入力)
- [ ] 1.9 archive (`OPENSPEC_TELEMETRY=0 openspec archive agent-wait-parent -y`)。`agent-watch` の `## Purpose` を見直し、`npm run spec:index` の差分を含めて、実装とは別のコミットにする

# タスク

設計のレビューと、利用者の確認の後に実装する。3 つの段に分け、段ごとに担当を替える (1 つの PR にまとめてよい)。どの段も、`go test -race ./internal/mcpserver/... ./internal/cli/... ./internal/app/...` のうち変えたパッケージと `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。

## 1. 引数を読み、道具を絞る

- [x] 1.1 `internal/mcpserver/allow.go` (新): 型 `WriteAllow` (道具ごと・`update_task` の引数ごと・欄ごとの許可)、`ParseAllowWrite(values []string) (*WriteAllow, error)` (design.md 2.4 のエラー)、`writeTools` (書き込みの道具の一覧)、`updateTaskArgs()` (`UpdateTaskInput` の json の名前を反射で集める)、`(*WriteAllow).Summary(lang)` (instructions・エラーに出す 1 行、欄の名前は termsafe と引用符)
- [x] 1.2 `internal/app/refusal.go`: `ErrWriteNotAllowed`、`RefusalCode` で `audit.ReasonNotAllowed`。`internal/audit/record.go`: `ReasonNotAllowed = "not_allowed"`
- [x] 1.3 `internal/mcpserver/server.go`: `Server.AllowWrite *WriteAllow`。`register.go` の `New`: 登録の後に、許していない `writeTools` を `srv.RemoveTools`。instructions に 1 段落 (design.md 3.5)
- [x] 1.4 `internal/mcpserver/desk.go` の `receive`: `writeTools` の名前で許していない呼び出しを、`refuseDesk` より前に断る (design.md 4.1)。`audit.go` の `refused` をここから呼ぶ (`auditCall` と同じ「誰が・どの道具」を付け、`*WriteNotAllowedError` を `err` として渡す)
- [x] 1.5 `internal/cli/mcp.go` の `mcpCmd`: `--allow-write` (`StringArrayVar`)、`--read-only` と一緒なら止める、`ParseAllowWrite` の誤りで起動しない。キャッシュに無い欄の名前は標準エラーに 1 行の注意。`Long` に例
- [x] 1.6 テスト (design.md 11 章の `allow_test.go`・道具・記録のミドルウェアの分)。`writeTools` と「引数なしの登録 − `--read-only` の登録」の突き合わせ

## 2. `update_task` の引数と欄

- [x] 2.1 `internal/mcpserver/allow.go`: `(*WriteAllow).checkUpdateArgs(in UpdateTaskInput) error` (ゼロでない欄を反射で集める。`gid`・`dry_run`・`confirm` はいつも、`append_separator` は `append_custom_fields` を許せば)、`checkFields(arg string, fields []allowField) error` (解決した gid と名前で比べる)
- [x] 2.2 `internal/mcpserver/tasks.go` の `updateTask`: 最初 (手元・GitHub・Asana に分かれる前) で `checkUpdateArgs`。`update_task` の説明に 1 文 (`register.go`)
- [x] 2.3 欄を比べる (design.md 3.3): Asana と手元は `internal/mcpserver/fieldconfirm.go` の `resolveFieldValues` の中 (解決の後、返す前)。GitHub は `internal/app/ghfields.go` の `GitHubFields` に `Allow func(fieldID, fieldName string) error` を足し、`Set` で全件を `fieldWrite` (`pick`) してから積む前に確かめる。`internal/mcpserver/ghfields.go` の `updateGitHubItem` は `gh:` の許可から `Allow` を作って渡し、欄で断ったら `githubFieldWrites` の回数を戻す
- [x] 2.4 テスト (design.md 11 章の `update_task`・欄。3 つの道と、`dry_run`・`confirm`・札なし。記録の `not_allowed`)

## 3. 文書

- [ ] 3.1 docs/mcp.md (起動の引数・許可の書き方と例・断ったときの文・`--read-only` との違い・送ることは全部許可と同じこと・`-s user` で登録すること) と docs/en/mcp.md
- [ ] 3.2 docs/cli.md の `mcp` の行 (`[--read-only | --allow-write ...]`) と docs/en/cli.md
- [ ] 3.3 docs/agents.md (コンテナのエージェントに渡すとき: MCP だけを渡し、asagao のコマンド・トークン・データを渡さない。CLI には同じ仕組みが無いこと) と docs/en/agents.md
- [ ] 3.4 書き込みの記録の理由のコードの一覧があれば `not_allowed` を足す
- [ ] 3.5 README.ja.md の MCP の行 (`--read-only` に触れている所) に `--allow-write` の一言を足し、README.md も直す。docs/getting-started.md の例は変えない

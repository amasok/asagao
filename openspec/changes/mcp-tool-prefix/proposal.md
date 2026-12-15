# MCP の道具名に接頭辞を付ける: `asagao mcp --tool-prefix` (Issue #258)

振る舞いを足す変更。スキーマの移行は無い。フラグを付けなければ、今とちょうど同じ。

## なぜ

- Docker Sandboxes (`sbx`) の MCP gateway は、道具名をサーバーごとに分けずに平らに並べる。yugao の MCP を入れた sandbox に asagao を足すと、`add_comment`・`get_approval`・`list_approvals` がぶつかり、gateway が 502 で断る。
- Docker の MCP gateway 本体には名前を分ける手段 (`tool-name-prefix` の feature、カタログの `prefix:`) があるが、`sbx mcp add` にはそれに当たる指定が無い。gateway 側がいつ変わるか分からないので、自衛の手段を asagao に入れる。
- yugao にも同じフラグを入れる (amasok/yugao#189)。

## 何を変えるか

- **フラグ** (design.md 1 章): `asagao mcp --tool-prefix <文字列>`。任意で、既定は空。使える文字は `[a-z0-9_]`、16 文字まで。形の違うもの・付けると別の道具の名前になるものは、起動のときに断る。設定ファイルには足さない。
- **見える名前** (design.md 2 章): 付けたときだけ、`tools/list` と `prompts/list` に出す名前を `<接頭辞><名前>` にし、その名前でだけ呼べる。付けない名前は `unknown tool` で断る。
- **中の名前は今のまま** (design.md 2 章): `--allow-write` に書く名前、書き込みの記録 (audit)、承認待ちの記録の `tool`、`remoteWriteTools` などの表、`asagao hook` の規則の表。名前の付け外しは、受け取りの一番外の middleware の 1 か所でする。
- **案内の文** (design.md 3 章): 道具の説明・引数の説明・instructions・prompt の文・エラー・`note` などの案内の欄で、別の道具を名指ししている所を、付けた名前に合わせる。道具名の一覧から機械的に置き換え、漏れはテストで確かめる。
- **フック** (design.md 4 章): `asagao hook allow-local-only --tool-prefix <文字列>` を足す。付けない hook は接頭辞の付いた名前を何も許さない (いつもの確認になる) ので、守りは減らない。
- **文書** (design.md 5 章): docs/mcp.md・docs/en/mcp.md に節を足す。エージェントガイドの MCP の行に 1 文足す。

## 変えないこと

- `--tool-prefix` を付けないときの `tools/list`・`prompts/list`・呼び出し・文・記録。
- `--read-only`・`--allow-write`・`--require-confirm`・`--require-approval` の判断 (どれも中の名前で決める)。
- `asagao hook allow-local-only` を `--tool-prefix` なしで使うときの判断。
- CLI (`asagao task …` など) の出力と、`asagao mcp` の起動のときのエラー (標準エラーに出るもの)。

## やらないこと

- 設定ファイル (`[mcp] tool_prefix` など) での指定。
- 道具の改名 (案 B)。
- Claude Code の `permissions` (allow・deny・ask) を asagao が読んで直すこと。文書と起動のときの 1 行で知らせるだけ。
- 道具の `title` への接頭辞。

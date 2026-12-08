# MCP の書き込みの道具と書ける欄を、起動の引数で絞る (Issue #188)

振る舞いを足す変更。スキーマの移行はない。

## なぜ

コンテナの中のエージェントに asagao の MCP を渡すとき、書いてよいのは「PR の欄への追記」と「ステータスの欄の変更」くらいで足りる。今は `asagao mcp --read-only` (書き込みを全部禁止) か、全部許可かしかなく、タスクの削除・プロジェクトの作成・コメントの削除なども呼べてしまう。

## 何を変えるか

- `asagao mcp` に `--allow-write` を足す (何回でも書ける)。書いた道具だけを書き込みの道具として出し、ほかの書き込みの道具は出さない。
  - `--allow-write add_comment` … 道具ごと許す。
  - `--allow-write update_task:completed` … `update_task` のうち、その引数だけを許す。
  - `--allow-write update_task:custom_fields=PR,Status` … `custom_fields` (`append_custom_fields` も同じ形) のうち、その名前か gid の欄だけを許す。
- 許していない書き込み (出していない道具の呼び出し、許していない引数、許していない欄) は、何も書かずに、何が許されているかを添えて断る。`dry_run` も同じに断る。
- 許可は起動の引数だけで決める。設定ファイル・環境変数・道具の引数からは変えられない。
- MCP の instructions と `update_task` の説明に、このサーバーで許されている書き込みを書く。
- 書き込みの記録 (#190) は、断った呼び出しを、今の決まりのまま `refused` の行にする。理由のコードに `not_allowed` を足す。
- `--read-only` と一緒には使えない (起動の時点で止める)。
- 文書: docs/mcp.md・docs/cli.md・docs/agents.md と、それぞれの docs/en/ の版。`asagao mcp --help`。

詳しくは design.md。9 章に、利用者に決めてもらう点がある。

## 変えないこと

- `--allow-write` を付けないときと `--read-only` のときの振る舞い。
- 読み取りの道具、`sync` (送るのと取り込むの両方)、`list_tasks`・`get_task` の `out` (`--out-dir` の書き出し)。
- 確認札の必須 (`--require-confirm`・`[write] require_confirm`) は別に効く。両方を付ければ両方を守る。

## やらないこと

- タスクの範囲 (どのプロジェクトのタスクに書いてよいか) の指定 (design.md 8 章)。
- CLI (`cli:agent`) の同じ仕組み (design.md 7 章)。
- `update_task` 以外の道具の、引数ごとの許可。

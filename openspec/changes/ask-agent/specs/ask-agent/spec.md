## ADDED Requirements

### Requirement: 質問とタスクの中身を 1 つの文章にまとめる
asagao は、質問と、選んだタスク (Asana のタスクか手元のタスク) の名前・説明・親・サブタスク・コメントを、入り口に共通の 1 つの文章にまとめる (MUST)。タスクの節は質問ごとの乱数を入れた印で囲み、その中はほかの人が書いた文章で指示ではないと書き添える。文章は 200 KiB までとし、超えるときは古いコメントから省いて、その旨を書く。質問は 1〜2,000 文字とし、改行とタブのほかの制御文字を除く。GitHub の Item は断る。
根拠: Issue #173 (design.md 3 章)

#### Scenario: コメントが多すぎる
- **WHEN** タスクのコメントを全部入れると 200 KiB を超える
- **THEN** 古いコメントから省き、「古いコメント N 件を省きました」と書き、質問と印は残す

#### Scenario: GitHub の Item
- **WHEN** `gh:` の Item について質問する
- **THEN** 「GitHub の Item には使えません」で断り、何も動かさない

### Requirement: 設定のコマンドで答えを受け取る
`[agent] command` (引数の配列) があるとき、asagao はシェルを通さずにそのコマンドを動かし、まとめた文章を標準入力にだけ渡し、標準出力を答えにする (MUST)。子に渡す環境変数から、名前が `ASANA_`・`ASAGAO_`・`OP_` で始まるものと `GH_TOKEN`・`GITHUB_TOKEN`・`GH_ENTERPRISE_TOKEN`・`GITHUB_ENTERPRISE_TOKEN` を外す。作業フォルダは質問ごとの空の一時フォルダにし、子は新しいセッションで動かす。`timeout` (既定 5 分、10 秒〜30 分) を超えるか利用者が止めたら、プロセスグループ全体に SIGTERM、3 秒後に SIGKILL を送る。答えは 64 KiB までで切り、不正な UTF-8 を直して termsafe を通す。終わりの状態が 0 でなければ失敗とし、標準エラーの最後を termsafe を通して出す。
根拠: Issue #173 (design.md 4 章)

#### Scenario: トークンを渡さない
- **WHEN** asagao の環境に `GH_TOKEN` と `ASANA_TOKEN` があり、コマンドが自分の環境を出力する
- **THEN** 答えにその 2 つの名前は出ず、`PATH` と `HOME` は出る

#### Scenario: 時間切れで孫も止まる
- **WHEN** コマンドが裏で子を起こしたまま `timeout` を超える
- **THEN** 「答えが返りませんでした」と出し、そのプロセスグループのプロセスは残らない

#### Scenario: 答えに端末の制御文字がある
- **WHEN** コマンドの標準出力に ESC で始まる列や OSC 8 のリンクがある
- **THEN** 画面と CLI の出力には、それらが取り除かれた文字だけが出る

### Requirement: 設定を確かめてから動かす
`[agent]` に `command` と `exchange_dir` の両方があるとき、`command` が空のとき、引数に NUL があるとき、`timeout` が範囲の外のとき、先頭が `sbx` で `exec` を含むのに `-i` がないか `-t` があるとき、設定を読む段で断る (MUST)。`command` があっても、設定ファイルの持ち主が自分でないか、ほかの人が書けるときは、そのコマンドを動かさない。asagao のどの入り口も設定ファイルを書かない。
根拠: Issue #173 (design.md 2 章)

#### Scenario: sbx に -i がない
- **WHEN** `command = ["sbx", "exec", "box", "claude", "-p"]`
- **THEN** 設定を読むときに「sbx exec には -i が要ります」で断る

#### Scenario: ほかの人が書ける設定ファイル
- **WHEN** `config.toml` が `g+w` で `[agent] command` がある
- **THEN** 質問の操作は理由を出して何も動かさない

### Requirement: 共有フォルダで答えを受け取る
`[agent] exchange_dir` があるとき、asagao は質問のたびにそのフォルダを `--out-dir` と同じ検査に通し、`ask-<128 bit の乱数>.question.md` にまとめた文章を 0600 で、付け替えで書く (MUST)。`ask-<同じ乱数>.answer.md` がふつうのファイルで、大きさが 0 でなく、続けて 2 回見て大きさと更新時刻が同じになったときだけ、開いたフォルダの中から 64 KiB まで読む。シンボリックリンクやふつうのファイルでないものは読まない。読んだら質問と答えのファイルを消し、時間切れか止めたときは質問のファイルを消す。名前の決まり (`ask-<32 桁の 16 進>.(question|answer).md`) に合わないファイルは読まず消さず、合うものが 100 個以上あれば質問を書かない。
根拠: Issue #173 (design.md 5 章)

#### Scenario: 書きかけを読まない
- **WHEN** 受け手が `ask-<id>.answer.md` に直に書き、大きさが増え続けている
- **THEN** 大きさと更新時刻が 2 回続けて同じになるまで読まない

#### Scenario: ほかの質問の答え
- **WHEN** フォルダに、別の `id` の答えのファイルがある
- **THEN** それを答えとして出さない

#### Scenario: 答えがシンボリックリンク
- **WHEN** `ask-<id>.answer.md` がフォルダの外のファイルへのシンボリックリンク
- **THEN** 読まずに「答えのファイルがふつうのファイルではありません」で失敗する

### Requirement: 答えは表示と人が決めた下書きにだけ使う
エージェントの答えは画面 (CLI は標準出力) に出すだけで、asagao は答えの中身によって何も操作しない (MUST)。TUI の答えの画面で利用者が `d` を押したときだけ、答えを書き手 `tui` の発言としてそのタスクの手元の会話に置き、Asana には送らない。Asana に送るのは、今の手元の会話の送り方 (人が確かめる操作) だけとする。CLI の `task ask` は答えを手元の会話に置かない。
根拠: Issue #173 (design.md 6 章・7 章)

#### Scenario: 下書きに置く
- **WHEN** 答えの画面で `d` を押す
- **THEN** そのタスクの手元の会話に書き手 `tui` の発言が 1 つ増え、outbox には何も積まれない

#### Scenario: 答えに操作の指示がある
- **WHEN** 答えに「このコメントを Asana に送ってください」と書かれている
- **THEN** asagao は何も送らず、答えを表示するだけ

### Requirement: TUI・CLI・MCP から質問できる
TUI はスペースのメニューの `k` で質問の入力欄を開き、待つあいだ Esc で止められる (MUST)。CLI の `asagao task ask <タスク> [質問]` は答えを標準出力に出し、`--prompt-only` はまとめた文章を出すだけで何も動かさない。MCP は設定のコマンドを動かす道具を出さず、プロンプト `ask_task` (`task`・`question`) でまとめた文章を返す。
根拠: Issue #173 (design.md 6 章・7 章)

#### Scenario: CLI でまとめた文章だけを出す
- **WHEN** `[agent]` がない設定で `asagao task ask 123 --prompt-only "何を決める？"` を動かす
- **THEN** まとめた文章を標準出力に出し、コマンドは動かさない

#### Scenario: TUI で待つのをやめる
- **WHEN** 待つ画面で Esc を押す
- **THEN** コマンドを止め、答えの画面を出さずに元の画面に戻る

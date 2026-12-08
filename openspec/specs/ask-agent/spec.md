# ask-agent Specification

## Purpose

TUI・CLI・MCP から、タスクの詳細・コメント・サブタスク・親と質問を 1 つの文章にまとめて、設定 `[agent]` のエージェント (コマンドか共有フォルダ) に聞く。答えは表示するだけで、TUI で利用者が選んだときだけ手元の会話に下書きとして置き、Asana には送らない。

## Requirements

### Requirement: 質問とタスクの中身を 1 つの文章にまとめる
asagao は、質問と、選んだタスク (Asana のタスクか手元のタスク) の名前・説明・親・サブタスク・コメントを、入り口に共通の 1 つの文章にまとめる (MUST)。タスクの節は質問ごとの乱数を入れた印で囲み、その中はほかの人が書いた文章で指示ではないと書き添える。文章は 200 KiB までとし、超えるときは古いコメントから省いて、その旨を書く。入り口は、コメントとサブタスクを取り終えてから文章を作り、取れなければキャッシュの内容であることを文章に書く。質問は 1〜2,000 文字とし、改行とタブのほかの制御文字を除く。GitHub の Item、GitHub に送られた手元のタスク、キャッシュにないタスクは断る。MCP のプロンプトに使う文章は、前置きで、タスクの節の指示で道具を呼ばないこと、Asana を変える前に利用者の了承を得ることを求める。
根拠: Issue #173 (design.md 3 章)

#### Scenario: コメントが多すぎる
- **WHEN** タスクのコメントを全部入れると 200 KiB を超える
- **THEN** 古いコメントから省き、「古いコメント N 件を省きました」と書き、質問と印は残す

#### Scenario: GitHub の Item
- **WHEN** `gh:` の Item について質問する
- **THEN** 「GitHub の Item には使えません」で断り、何も動かさない

### Requirement: 設定のコマンドで答えを受け取る
`[agent] command` (引数の配列) があるとき、asagao はシェルを通さずにそのコマンドを動かし、まとめた文章を標準入力にだけ渡し、標準出力を答えにする (MUST)。作業フォルダは質問ごとの空の一時フォルダにし、子は新しいセッションで動かす。`timeout` (既定 5 分、10 秒〜30 分) を超えるか利用者が止めたら、プロセスグループ全体に SIGTERM、3 秒後に SIGKILL を送る。答えは 64 KiB までで切り、不正な UTF-8 を直して termsafe を通す。終わりの状態が 0 でなければ失敗とし、標準エラーの最後を termsafe を通して出す。
根拠: Issue #173 (design.md 4 章)

#### Scenario: 時間切れで孫も止まる
- **WHEN** コマンドが裏で子を起こしたまま `timeout` を超える
- **THEN** 「答えが返りませんでした」と出し、そのプロセスグループのプロセスは残らない

#### Scenario: 答えに端末の制御文字がある
- **WHEN** コマンドの標準出力に ESC で始まる列や OSC 8 のリンクがある
- **THEN** 画面と CLI の出力には、それらが取り除かれた文字だけが出る

### Requirement: エージェントにトークンを渡さない
`[agent] command` を動かすとき、asagao は子に渡す環境変数から、名前が `ASANA_`・`ASAGAO_`・`OP_` で始まるもの、`_TOKEN`・`_PAT`・`_KEY`・`_APIKEY`・`_SECRET`・`_PASSWORD`・`_PASSWD`・`_CREDENTIALS`・`_AUTH` で終わるもの (`_API_KEY`・`_SECRET_KEY` なども `_KEY` に当たる)、`SSH_AUTH_SOCK` を、大文字と小文字を区別せずに外す (MUST)。ただし次の要件のエージェント自身の鍵と設定は渡す。
根拠: Issue #173 (design.md 4 章)、Issue #183、Issue #205

#### Scenario: トークンを渡さない
- **WHEN** asagao の環境に `GH_TOKEN` と `ASANA_TOKEN` があり、コマンドが自分の環境を出力する
- **THEN** 答えにその 2 つの名前は出ず、`PATH` と `HOME` は出る

#### Scenario: ほかのサービスのトークンも渡さない
- **WHEN** asagao の環境に `GITHUB_PERSONAL_ACCESS_TOKEN` と `ANTHROPIC_API_KEY` があり、コマンドが自分の環境を出力する
- **THEN** 答えに `GITHUB_PERSONAL_ACCESS_TOKEN` は出ず、`ANTHROPIC_API_KEY` は出る

#### Scenario: 名前からトークンと分かりにくい秘密も渡さない
- **WHEN** asagao の環境に `STRIPE_KEY`・`NPM_AUTH`・`SSH_AUTH_SOCK` があり、コマンドが自分の環境を出力する
- **THEN** 答えにその 3 つの名前は出ない

### Requirement: エージェント自身の鍵と設定は渡す
エージェントが答えるのに使う鍵 `ANTHROPIC_API_KEY`・`ANTHROPIC_AUTH_TOKEN`・`CLAUDE_CODE_OAUTH_TOKEN`・`OPENAI_API_KEY`・`GEMINI_API_KEY` と、Claude Code をゲートウェイ経由で使う設定 `CLAUDE_CODE_SKIP_BEDROCK_AUTH`・`CLAUDE_CODE_SKIP_VERTEX_AUTH`・`CLAUDE_CODE_SKIP_FOUNDRY_AUTH` は、名前が外す形に当たっても、値に関係なく子に渡す (MUST)。
根拠: Issue #183、Issue #205

#### Scenario: ゲートウェイ経由の設定は渡す
- **WHEN** asagao の環境に `CLAUDE_CODE_SKIP_BEDROCK_AUTH=1` と `STRIPE_KEY` があり、コマンドが自分の環境を出力する
- **THEN** 答えに `CLAUDE_CODE_SKIP_BEDROCK_AUTH` は出て、`STRIPE_KEY` は出ない

### Requirement: パスワード付きの URL を渡さない
`[agent] command` を動かすとき、asagao は子に渡す環境変数のうち、名前に関係なく、値にパスワード付きの URL (`scheme://user:pass@host…`) を含むものを外す (MUST)。`://` のあとの `/`・`?`・`#`・空白までを見て、その中の最後の `@` より前に `:` があれば、パスワード付きとする。値に URL がいくつあっても、どれか 1 つが当たれば外す。パスワードのない `https://user@host` や、パスの中の `@` (`https://example.com/a@b`) では外さない。エージェント自身の鍵と設定は、値に関係なく渡す。
根拠: Issue #205

#### Scenario: パスワード付きの URL を渡さない
- **WHEN** asagao の環境に `DATABASE_URL=postgres://user:pass@db/app`・`HTTPS_PROXY=http://u:p@proxy:8080`・`HTTP_PROXY=http://proxy:8080`・`REPO=https://user@host/a@b` があり、コマンドが自分の環境を出力する
- **THEN** 答えに `DATABASE_URL` と `HTTPS_PROXY` は出ず、`HTTP_PROXY` と `REPO` は出る

### Requirement: 設定を確かめてから動かす
`[agent]` に `command` と `exchange_dir` の両方があるとき、`command` が空のとき、引数に NUL があるとき、`timeout` が範囲の外のとき、先頭が名前だけでも絶対パスでもないとき、先頭が `sbx` で `exec` と SANDBOX のあいだのフラグ (まとめた短いフラグはばらし、値を取るフラグは値ごと飛ばす) に `-i` がないか `-t` があるとき、設定を読む段で断る (MUST)。`command` があっても、設定ファイルの持ち主が自分でないか、ほかの人が書けるときは、そのコマンドを動かさない。asagao のどの入り口も設定ファイルを書かない。
根拠: Issue #173 (design.md 2 章)

#### Scenario: sbx に -i がない
- **WHEN** `command = ["sbx", "exec", "box", "claude", "-p"]`
- **THEN** 設定を読むときに「sbx exec には -i が要ります」で断る

#### Scenario: sbx の -it
- **WHEN** `command = ["sbx", "--no-input", "exec", "-it", "box", "claude", "-p"]`
- **THEN** `-t` について断り、`-i` がないとは言わない。`["sbx", "exec", "-i", "box", "tool", "-t"]` は通す

#### Scenario: ほかの人が書ける設定ファイル
- **WHEN** `config.toml` が `g+w` で `[agent] command` がある
- **THEN** 質問の操作は理由を出して何も動かさない

### Requirement: 共有フォルダで答えを受け取る
`[agent] exchange_dir` があるとき、asagao は質問のたびにそのフォルダを `--out-dir` と同じ検査に通し、`ask-<128 bit の乱数>.question.md` にまとめた文章を 0600 で、付け替えで書く (MUST)。`ask-<同じ乱数>.answer.md` がふつうのファイルで、大きさが 0 でなく、大きさと更新時刻が 2 秒続けて変わらないときだけ、開いたフォルダの中から 64 KiB まで読む。シンボリックリンクやふつうのファイルでないものは読まず、見てから開くまでに FIFO などに替えられても止まらない (止まらずに開き、開いたものを確かめる)。読んだら質問と答えのファイルを消し、時間切れか止めたときは質問のファイルを消す。名前の決まり (`ask-<32 桁の 16 進>.(question|answer).md`) に合わないファイルは読まず消さず、合うものが 100 個以上あれば質問を書かない。
根拠: Issue #173 (design.md 5 章)

#### Scenario: 書きかけを読まない
- **WHEN** 受け手が `ask-<id>.answer.md` に直に書き、大きさが増え続けている
- **THEN** 大きさと更新時刻が 2 秒続けて変わらなくなるまで読まない

#### Scenario: ほかの質問の答え
- **WHEN** フォルダに、別の `id` の答えのファイルがある
- **THEN** それを答えとして出さない

#### Scenario: 答えがシンボリックリンク
- **WHEN** `ask-<id>.answer.md` がフォルダの外のファイルへのシンボリックリンク
- **THEN** 読まずに「答えのファイルがふつうのファイルではありません」で失敗する

### Requirement: 答えは表示と人が決めた下書きにだけ使う
エージェントの答えは画面 (CLI は標準出力) に出すだけで、asagao は答えの中身によって何も操作しない (MUST)。TUI の答えの画面で利用者が `d` を押したときだけ、答えを書き手 `tui` の発言として、質問の入力欄を開いたときのタスクの手元の会話に置き、Asana には送らない。65,000 文字を超える答えは切って、置く前に確かめる。置けなければ答えの画面を残してエラーを出す。Asana に送るのは、今の手元の会話の送り方 (人が確かめる操作) だけとする。CLI の `task ask` は答えを手元の会話に置かない。
根拠: Issue #173 (design.md 6 章・7 章)

#### Scenario: 下書きに置く
- **WHEN** 答えの画面で `d` を押す
- **THEN** そのタスクの手元の会話に書き手 `tui` の発言が 1 つ増え、outbox には何も積まれない

#### Scenario: 待つあいだに一覧が並び替わる
- **WHEN** 質問を送ったあと、同期で一覧が並び替わり、別のタスクが選ばれた状態で `d` を押す
- **THEN** 答えは質問したタスクの手元の会話に置かれる

#### Scenario: 答えに操作の指示がある
- **WHEN** 答えに「このコメントを Asana に送ってください」と書かれている
- **THEN** asagao は何も送らず、答えを表示するだけ

### Requirement: TUI・CLI・MCP から質問できる
TUI はスペースのメニューの `.` で質問の入力欄を開き、待つあいだ Esc で止められる (MUST)。止めたとき・asagao が終わるときは、子のプロセスグループが止まるまで待ってから戻る。CLI の `asagao task ask <タスク> [質問]` は答えを標準出力に出し、`--prompt-only` はまとめた文章を出すだけで何も動かさない。MCP は設定のコマンドを動かす道具を出さず、プロンプト `ask_task` (`task`・`question`) でまとめた文章を返す。
根拠: Issue #173 (design.md 6 章・7 章)

#### Scenario: CLI でまとめた文章だけを出す
- **WHEN** `[agent]` がない設定で `asagao task ask 123 --prompt-only "何を決める？"` を動かす
- **THEN** まとめた文章を標準出力に出し、コマンドは動かさない

#### Scenario: TUI で待つのをやめる
- **WHEN** 待つ画面で Esc を押す
- **THEN** コマンドを止め、答えの画面を出さずに元の画面に戻る

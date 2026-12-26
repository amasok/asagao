# explain-command Specification

## Purpose

利用者が `config.toml` の `[explain] command` に置いた自分のコマンドで、タスクの説明 (自分で作ったページなど) を開く領域。
担うのは、設定の検査、gid だけを渡して端末と秘密なしで動かすこと、結果を 1 行で知らせること、TUI の `o p` と CLI の `asagao explain` の入り口。
説明の中身を作ること・コマンドを止めること・端末の中で読むコマンドに端末を渡すことは担わない。MCP と Chrome 拡張には入り口を置かず、エージェントからは動かさない。

## Requirements

### Requirement: 設定のコマンドにタスクの gid だけを渡して動かす
`config.toml` の `[explain] command` (引数の配列) があるとき、asagao は、利用者の操作で、その配列をシェルを通さずに動かさなければならない (MUST)。2 番目から後ろの要素の中の `{gid}` は、要素の一部であっても、すべてタスクの gid に置き換える。先頭の要素は置き換えない。gid のほか (タスクの名前・説明・URL) を、引数・環境変数・標準入力に入れてはならない (MUST NOT)。渡す gid は、動かす直前に形を確かめ、数字だけ (1〜32 文字) か、`desk:` と 16 進の小文字 16 文字のものだけを通す。
根拠: Issue #445 (explain-command design.md 2 章)

#### Scenario: Asana のタスクで動かす
- **WHEN** `command = ["my-explain", "open", "{gid}"]` の設定で、gid `1210512345678901` のタスクについて動かす
- **THEN** `my-explain open 1210512345678901` が、シェルを通さずに動く

#### Scenario: 要素の一部を置き換える
- **WHEN** `command = ["viewer", "--task={gid}", "/pages/{gid}.html"]` の設定で、ローカルのタスク `desk:0123456789abcdef` について動かす
- **THEN** 引数は `--task=desk:0123456789abcdef` と `/pages/desk:0123456789abcdef.html` になる

#### Scenario: 形の違う gid を渡さない
- **WHEN** gid が `--help`・`../1`・`local:abc`・空白や改行を含むもののどれかである
- **THEN** コマンドを動かさず、gid の形が正しくないと知らせる

### Requirement: 説明のコマンドの設定を確かめてから使う
`[explain] command` は、起動のときに確かめなければならない (MUST)。配列でない (文字列で書いた)、空の配列、`{gid}` がどこにも無い、先頭の要素に `{gid}` がある、先頭の要素が名前だけでも絶対パスでも `~/…` でもない、要素に NUL がある、要素が 32 個より多いか 1 つが 1024 バイトより長い、のどれかなら、`explain.command:` で始まる文で誤りを知らせる。設定ファイルやその置き場所をほかの人が書けるときは、コマンドを使ってはならず (MUST NOT)、その理由を出す。コマンドを決められるのは利用者の `config.toml` だけで、`.asana.json`・store・タスクの中身・CLI のフラグ・環境変数・MCP の引数からは決められない。
根拠: Issue #445 (explain-command design.md 3・7 章)

#### Scenario: 文字列で書く
- **WHEN** `command = "my-explain open {gid}"` と書いて asagao を動かす
- **THEN** 配列で書くようにという文と例が出て、コマンドは動かない

#### Scenario: `{gid}` が無い
- **WHEN** `command = ["my-explain", "open"]` と書いて asagao を動かす
- **THEN** 引数のどこかに `{gid}` を書くようにという文が出る

#### Scenario: ほかの人が設定を書ける
- **WHEN** `config.toml` がグループから書ける権限になっている
- **THEN** TUI の `o` の窓の `p` の行は選べず、理由が出る。`asagao explain` も動かさずに理由を出す

### Requirement: 説明のコマンドに端末と秘密を渡さない
説明のコマンドは、新しいセッション (制御端末なし) で、標準入力を空に、標準出力を捨てて動かさなければならない (MUST)。環境変数は、`[agent]` のコマンドと同じ決まりで絞り、さらに `[agent]` には渡すエージェント自身の鍵と設定も落とす: 名前が `ASANA_`・`ASAGAO_`・`OP_` で始まるもの、トークン・鍵・パスワードの名前のもの、`SSH_AUTH_SOCK`、`PGPASSWORD` など名前の決まった秘密、値にパスワード付きの URL があるもの、AI のエージェントの鍵 (`ANTHROPIC_API_KEY`・`ANTHROPIC_AUTH_TOKEN`・`CLAUDE_CODE_OAUTH_TOKEN`・`OPENAI_API_KEY`・`GEMINI_API_KEY`・`AWS_BEARER_TOKEN_BEDROCK`・`ANTHROPIC_CUSTOM_HEADERS`) と `CLAUDE_CODE_SKIP_*_AUTH` を渡してはならない (MUST NOT)。鍵が要るコマンドは、自分で読む。
根拠: Issue #445 (explain-command design.md 4・6 章)、Issue #453

#### Scenario: トークンを環境変数で持っている
- **WHEN** `ASANA_TOKEN` と `GH_TOKEN` を持った端末で TUI を開き、`o p` を押す
- **THEN** コマンドの環境に `ASANA_TOKEN` も `GH_TOKEN` も無く、`PATH` と `HOME` はある

#### Scenario: AI の鍵を環境変数で持っている
- **WHEN** `ANTHROPIC_API_KEY` を持った端末で TUI を開き、`o p` を押す
- **THEN** コマンドの環境に `ANTHROPIC_API_KEY` は無い (`[agent]` のコマンドには渡る)

#### Scenario: コマンドが端末を読もうとする
- **WHEN** コマンドが標準入力と `/dev/tty` を読もうとする
- **THEN** 標準入力はすぐ終わりになり、`/dev/tty` は開けず、TUI の画面とキーは乱れない

### Requirement: 説明のコマンドの結果は 1 行だけ出す
コマンドが 0 で終わったら、何も出してはならない (MUST NOT)。0 以外で終わったら、標準エラーの最初の空でない 1 行を、端末の制御文字を落とし、200 文字までにして出さなければならない (MUST)。標準エラーが空なら、コマンドの名前と終了の番号を出す。標準エラーで読むのは先頭の 4 KiB まで。10 秒たっても終わらなければ、待つのをやめて、まだ動いていると 1 行出す。コマンドは止めず、asagao が先に終わっても、コマンドが標準エラーへの書き込みで終わってしまわないようにする。
根拠: Issue #445 (explain-command design.md 1.2・4 章)

#### Scenario: ページが無い
- **WHEN** コマンドが標準エラーに `page not found` と、続けて何行かを書いて 1 で終わる
- **THEN** 下の行に「説明を開けません: page not found」だけが出る

#### Scenario: 制御文字を書く
- **WHEN** コマンドが標準エラーに、画面を消すエスケープを含む 1 行を書いて 1 で終わる
- **THEN** エスケープを落とした文字だけが出て、画面は乱れない

#### Scenario: 終わらない
- **WHEN** コマンドが 10 秒たっても終わらない
- **THEN** 「説明のコマンドがまだ動いています (止めません)」と出て、TUI はそのまま使える。コマンドは動き続け、外からの TUI の終了も断らない

#### Scenario: asagao が先に終わる
- **WHEN** `asagao explain` が 10 秒で終わったあとに、動き続けているコマンドが標準エラーに書く
- **THEN** コマンドはそれで終わらず、動き続ける

### Requirement: 説明のコマンドを同時に動かす数を限る
1 つの asagao のプロセスが同時に動かす説明のコマンドは、4 個までにしなければならない (MUST)。数えるのは、まだ終わっていないもの (10 秒を過ぎて待つのをやめたものを含む)。5 個目は動かさずに、そのことを知らせる。
根拠: Issue #445 (explain-command design.md 5 章)

#### Scenario: 終わらないコマンドを続けて動かす
- **WHEN** 終わらないコマンドの設定で `o p` を 5 回押す
- **THEN** 4 個だけが動き、5 回目は動かさずに、4 個動いていると出る

### Requirement: TUI の `o p` で説明を開く
`[explain] command` があるとき、TUI の `o` (外で開く・コピー) の窓に `p` の行を出さなければならない (MUST)。一覧ではカーソルのタスク (開いたサブタスクの行ならそのサブタスク)、詳細では詳細のタスク、詳細のサブタスクの行 (「⌂ ローカル」のタブのローカルのサブタスクを含む) にカーソルがあるときはそのサブタスクの gid を渡す。ローカルのタスクは `desk:…` をそのまま渡す。設定が無いときは、行も案内も出してはならない (MUST NOT)。まだ送っていないタスク (`local:…`)・GitHub の Item・印を付けた何件かのときは、行を選べなくして理由を出す。サイドバーのプロジェクトでは行を出さない。
根拠: Issue #445 (explain-command design.md 1.2 章)

#### Scenario: 一覧のタスク
- **WHEN** 設定があり、一覧でタスクを選んで `o` `p` と押す
- **THEN** そのタスクの gid でコマンドが動き、0 で終われば下の行には何も残らない

#### Scenario: 詳細のサブタスク
- **WHEN** 詳細でサブタスクの行にカーソルを置いて `o` を押す
- **THEN** `p` の行は「サブタスクの説明を開く」になり、押すとそのサブタスクの gid でコマンドが動く

#### Scenario: 設定が無い
- **WHEN** `[explain]` の無い設定で `o` を押す
- **THEN** 窓に `p` の行は無く、`p` を押しても何も動かない

#### Scenario: まだ送っていないタスク
- **WHEN** オフラインで作って、まだ送っていないタスクで `o` を押す
- **THEN** `p` の行は選べず、まだ Asana に送っていないタスクだと出る

### Requirement: CLI の `asagao explain` で説明を開く
`asagao explain <gid>` は、TUI の `o p` と同じ決まりでコマンドを動かさなければならない (MUST)。0 で終われば何も出さず終了コード 0、0 以外なら 1 行を標準エラーに出して終了コード 1、10 秒たったらまだ動いていると標準エラーに出して終了コード 0 で終わる。store を開かず、Asana にもつながない。エージェントの中からの呼び出し (書き手が `cli:agent` になる環境) では、コマンドを動かしてはならない (MUST NOT)。MCP と Chrome 拡張の受け口には、コマンドを動かす道具も、設定を変える道具も置かない。
根拠: Issue #445 (explain-command design.md 1.3・1.4・7 章)

#### Scenario: 端末から動かす
- **WHEN** 利用者が端末で `asagao explain 1210512345678901` を動かし、コマンドが 0 で終わる
- **THEN** 何も出ずに、終了コード 0 で終わる

#### Scenario: エージェントが動かす
- **WHEN** `CLAUDECODE=1` の環境で `asagao explain 1210512345678901` を動かす
- **THEN** コマンドは動かず、エージェントからは動かせないという文が出て、終了コード 1 で終わる

#### Scenario: 設定が無い
- **WHEN** `[explain]` の無い設定で `asagao explain 1210512345678901` を動かす
- **THEN** 設定が無いという文が出て、終了コード 1 で終わる

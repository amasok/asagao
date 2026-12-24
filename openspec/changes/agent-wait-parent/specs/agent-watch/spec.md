## ADDED Requirements

### Requirement: 待たせたエージェントがいなくなったら待つのをやめる
`asagao agent wait --parent <pid>` は、そのプロセスが終わったら、数秒のうちに待つのをやめ、見張り中から外さなければならない (MUST)。ゾンビになったときと、pid が別のプロセスに使い回されたときも、終わったとみなす。終わったと確かめられないだけのときは、待つのをやめてはならない (MUST NOT)。やめる前に新しい動きを 1 回読み、あれば `activity`、無ければ `parent_gone` を `cursor`・`watcher` と一緒に返す (どちらも終了コード 0)。頼みごとは消さず、段階も変えない。`--parent` を省いたら、呼んだプロセスの生死を見ない。
根拠: Issue #372 (agent-wait-parent design.md 1・3・4・5 章)

#### Scenario: エージェントが落ちる
- **WHEN** エージェントがシェルから `asagao agent wait --json --parent $PPID` を動かし、待っている間に `kill -9` で落ちる
- **THEN** 間のシェルが生き残っていても待ちは終わり、数秒で `agent list` と TUI の見張り中から外れる

#### Scenario: 起動したシェルが先に終わる
- **WHEN** エージェントが `nohup asagao agent wait --json --parent $PPID &` を動かし、シェルだけが先に終わる
- **THEN** エージェントが動いている間は、待ち続ける

#### Scenario: 同時に頼みごとが届く
- **WHEN** エージェントが落ちるのと同時に、利用者の頼みごとがその見張りに届く
- **THEN** 頼みごとは受け取り待ちのまま残り、TUI は見張りがいなくなったと出す

#### Scenario: 取り違えた pid が終わる
- **WHEN** エージェントが生きたまま `parent_gone` を受け取り、返った `cursor` と `watcher` で、`--parent` を付けずに待ち直す
- **THEN** 同じ見張りとして戻り、その間の動きと、残っている頼みごとが返る

### Requirement: 見る相手の pid を待つ前に確かめる
`--parent` は、10 進の数でない値・負の数・自分自身・動いていないプロセスを、待つ前にエラーで断らなければならない (MUST)。0 と 1、終わったかどうかをこの環境で読めない相手は、そのことを標準エラーに 1 行出して、`--parent` を付けないのと同じに待つ。別の利用者のプロセスも受ける。相手にシグナルを送らず、相手の名前や引数を出力に含めない。
根拠: Issue #372 (agent-wait-parent design.md 2・7 章)

#### Scenario: もういない pid
- **WHEN** 終わったプロセスの pid を `--parent` に渡す
- **THEN** 待たずに、`--parent` を外して待ち直すよう言うエラーで終わり、見張りとして記録されない

#### Scenario: コンテナの中
- **WHEN** コンテナの中で `$PPID` が 0 か 1 になるシェルから、`--parent $PPID` で待つ
- **THEN** 見張れないことが標準エラーに出て、待ちは続く

### Requirement: 使い方のブロックで見る相手を渡させる
`asagao agent-guide` の見張りの例は、`asagao agent wait --json --parent $PPID` としなければならない (MUST)。`$PPID` をスクリプトや `sh -c` の中でなく、自分の動かすコマンドにそのまま書くことと、動いているのに `parent_gone` かエラーになったら `--parent` を外して待ち直すことを添える。
根拠: Issue #372 (agent-wait-parent design.md 6 章)

#### Scenario: ガイドのとおりに待つ
- **WHEN** エージェントが `asagao agent-guide` の見張りの例を、そのまま自分のシェルで動かす
- **THEN** 待っている間にエージェントが落ちると、見張り中から外れる

## MODIFIED Requirements

### Requirement: 見張り中のエージェントを出す
待っているエージェントの名前・レーン・フォルダの名前・始めた時刻を store に記録し、TUI のヘッダー (数)・`@` の窓・会話の一覧と、CLI の `asagao agent list` に出さなければならない (MUST)。待っている間は 10 秒ごとに合図を書き、30 秒途絶えたら見張り中と出さない。待ち終えて 2 分以内か、頼みごとを受け取って 30 分以内は「応対中」と出す。ただし、CLI の見張りが `--parent` の相手が終わって片付いたあとは、待ち直すまで見張り中とも応対中とも出さず、新しい頼みごとの相手にしない。名前・レーン・フォルダは確かめていない自称として、1 行にし、端末の制御文字を除いて出す。記録できなくても待ちは続ける。この記録を、承認や送信の判断に使わない。
根拠: Issue #361 (design-wait.md 5 章、design-tui.md)、Issue #372 (agent-wait-parent design.md 5 章)

#### Scenario: エージェントが落ちる
- **WHEN** 待っている MCP サーバーが強制終了される
- **THEN** 30 秒ほどで、TUI の見張りの数から外れる

#### Scenario: 名前で利用者を装う
- **WHEN** MCP のクライアントが `tui` という名前でつなぎ、待つ
- **THEN** TUI には `AI tui` と出て、書き手は `mcp:tui` のまま残る

#### Scenario: 前に頼みごとに答えた見張りが落ちる
- **WHEN** 5 分前に頼みごとに答えた CLI の見張りが、`--parent` を付けて待ち直している間に、エージェントごと落ちる
- **THEN** 数秒で「応対中」とも出なくなり、`@` の相手に選べない

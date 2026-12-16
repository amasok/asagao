## ADDED Requirements

### Requirement: ローカルの動きを流し続ける
`asagao watch` は、ローカルの動き (`desk_activity`) を続きの `seq` から読み、新しい出来事を古い順に 1 行ずつ標準出力に出し、そのまま待ち続ける (MUST)。`--jsonl` の 1 行は `source: "local"`・`seq`・`at`・`op`・対象の gid (`task_gid`・`section_gid`・`project_gid` のうち当てはまるもの)・`by` だけで、本文と名前は出さない。待つ間は `desk_meta.rev` を `--interval` (既定 2 秒、1 秒〜1 分) ごとに読み、変わったときだけ中身を読む。Asana にはつながない。
根拠: Issue #279 (design.md 2・3・5 章)

#### Scenario: 人が会話に書いた行が流れる
- **WHEN** `asagao watch --jsonl` が動いている間に、TUI でローカルのタスクの会話に書く
- **THEN** 数秒のうちに `{"source":"local","op":"add_comment","task_gid":"desk:…","by":"tui"}` を含む 1 行が出て、本文は出ない

#### Scenario: 版数が変わらない間は読まない
- **WHEN** ローカルへの変更が無いまま 10 秒待つ
- **THEN** 動きの行を読む問い合わせは行われず、何も出ない

### Requirement: watch の始める位置と続きの保存
`--after <seq>` も `--state` の続きも無ければ、今から始める (残っている古い行は出さない) (MUST)。`--state <file>` は JSON (`{"local": <seq>}`。数字だけのファイルも読む。知らない鍵は残す) で、行を出し終えたあとに一時ファイルと rename で書く。同じファイルを 2 つの `watch` で使うと、あとのほうは錠で断る。壊れた・大きすぎる (4 KiB 超)・負の数のファイルは断り、黙って始め直さない。出し終えた行は、次の起動で少なくとも 1 回出る (重なりは `source` と `seq` で除ける)。
根拠: Issue #279 (design.md 1・4 章)

#### Scenario: 起動し直して続きから
- **WHEN** `asagao watch --jsonl --state s.json` が `seq` 1045 まで出して `SIGINT` で終わり、その間にローカルへの変更が 2 回あってから同じ引数で起動する
- **THEN** `seq` 1046 と 1047 の 2 行が出る

#### Scenario: 書き出しに失敗した
- **WHEN** 標準出力に書けなくなる
- **THEN** 終わりのコード 1 で終わり、書けなかった行の続きは保存しない

### Requirement: watch で読んでいない動きが消えたら知らせる
読んでいない動きが消えていた、または store を作り直したときは、`op: "gap"` の行 (`seq` は無い、`after` は持っていた続きの番号) を出してから、残っている行を出す (MUST)。
根拠: Issue #279 (design.md 3.1)

#### Scenario: 止めている間に 600 回変わった
- **WHEN** `watch` を止めている間にローカルへの変更が 600 回あり、同じ `--state` で起動する
- **THEN** 先頭に `{"source":"local","op":"gap",…}` が出て、続けて残っている行がどれも 1 回ずつ出る

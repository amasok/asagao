## ADDED Requirements

### Requirement: 動いている TUI に開く先を渡す
`asagao open` は、`--task`・`--project`・`--view` (起動の引数と同じ形) か `--approval <承認の ID>` を、同じ OS のユーザーの動いている TUI に渡して、すぐ終わらなければならない (MUST)。新しく TUI を起動してはならない。渡せる TUI が無いときは終了コード 3、TUI が断ったときは 2 で終わる。値の形の誤りと、`--approval` とほかの引数の両方は終了コード 1。`--json` は `v: 1` を持ち、渡した先の TUI (pid・親の pid・名前・起動した時刻・フォルダの鍵・最後の操作の時刻)、移ったか届けただけか (`opened`・`held`・`queued`)、選んだ理由 (`name`・`to`・`only`・`folder`・`recent`)、読めた TUI の数を返す。tty は返さない。`--list` は渡さずに動いている TUI を並べる。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 渡して移る
- **WHEN** 書きかけの無い TUI が 1 つ動いている状態で、`asagao open --task <そのタスクの gid>` を動かす
- **THEN** TUI はそのタスクを開いて選び、`asagao open` は終了コード 0 ですぐ終わる

#### Scenario: 動いていない
- **WHEN** TUI が動いていない状態で `asagao open --task <gid> --json` を動かす
- **THEN** 終了コード 3 で終わり、`{"v": 1, "delivered": false, "reason": "not_running"}` を出し、TUI は起動しない

#### Scenario: 両方の引数
- **WHEN** `asagao open --task <gid> --approval apv_…` を動かす
- **THEN** 終了コード 1 で終わり、何も渡さない

### Requirement: TUI の受ける口は本人だけが使える
TUI は、`$XDG_STATE_HOME/asagao/tui/<pid>.sock` (名前のある TUI は `tui/n-<名前の鍵>.sock`) で待ち受けなければならない (MUST)。フォルダは 0700 で自分の持ち物、ソケットは 0600 とし、フォルダがシンボリックリンク・他人の持ち物・ほかの人も使えるなら待ち受けない。相手の uid が違う接続は答えずに閉じる。1 つの接続は 1 回の要求だけで、4 KiB まで、2 秒まで、知らない項目は断る。受けた値は TUI でももう一度確かめ、外れたら画面に何も出さずに断る。古いソケットは、つながらず、その pid のプロセスが無いときだけ消す。
根拠: 実装で書く (design-socket.md 1・2 章)

#### Scenario: 別のユーザー
- **WHEN** 別の uid のプロセスが TUI のソケットにつなぐ
- **THEN** TUI は答えずに閉じ、画面は変わらない

#### Scenario: 古いソケット
- **WHEN** 落ちた TUI の `tui/<pid>.sock` が残っていて、その pid のプロセスが無い状態で `asagao open --list` を動かす
- **THEN** そのソケットは消され、一覧に出ない

#### Scenario: 壊れた値
- **WHEN** 同じユーザーのプロセスが、端末の制御文字を含む `project` を TUI のソケットに送る
- **THEN** TUI は `bad target` で断り、下の行には何も出さない

### Requirement: 受ける口の回数と相手のデータ
TUI は、`[ui] remote_open = false` のとき `open` を受けてはならず (MUST NOT)、断って `asagao open` を終了コード 2 (動いていない 3 と分ける) で終わらせる。`open` は 1 分に 10 回まで受け、超えたら断る (終了コード 2)。`asagao open` は、答えの store の印が自分と違う TUI (別のデータの asagao) を無いものとして扱う。
根拠: 実装で書く (design-socket.md 2 章、design-name.md 2.1)

#### Scenario: 切ってある
- **WHEN** `remote_open = false` で `--name prj-security` の TUI が動いている状態で `asagao open --name prj-security --task <gid>` を動かす
- **THEN** 終了コード 2 で終わり、画面は変わらない

#### Scenario: 回数を超えた
- **WHEN** 1 分のうちに 11 回目の `asagao open` を同じ TUI に送る
- **THEN** TUI は `too many` で断り、`asagao open` は終了コード 2 で終わり、画面は変わらない

#### Scenario: 別のデータの TUI
- **WHEN** `XDG_DATA_HOME` を変えた試しの TUI だけが動いている状態で、ふだんの `asagao open --task <gid>` を動かす
- **THEN** 終了コード 3 で終わり、試しの TUI には何も届かない

### Requirement: 名前で TUI を名指しする
`asagao --name <名前>` は、名前 (英数字と `-`・`_`・`.` の 1〜64 文字。大文字と小文字は区別する) を付けて TUI を起動し、その名前で待ち受けなければならない (MUST)。同じ名前の TUI がもう動いていれば、TUI を開かずに終了コード 4 で終わる。`asagao open --name <名前>` は、その名前の TUI だけにつなぎ、答えの名前が完全一致し、相手の pid と答えの pid が合うときだけ渡す。無い・合わないときは終了コード 3、その名前のロックが持たれているのに答えないとき・その名前で答えた TUI が 2 つ以上のときは終了コード 2 で終わり、どちらもほかの TUI には決してつながず、新しく起動もしない。`asagao open` は名前のソケットを消さない。名前のある TUI は、受けられないままロックを持ち続けてはならず、起動のときに待ち受けられなければ起動を断り、動いている間に受けられなくなれば作り直し、作り直せなければ名前を手放す。
根拠: 実装で書く (design-name.md)

#### Scenario: 名前で渡す
- **WHEN** `prj-security` と `prj-billing` の名前の TUI が動いていて、`prj-billing` のほうが最近操作された状態で `asagao open --name prj-security --task <gid>` を動かす
- **THEN** `prj-security` の TUI に渡り、`--json` の `name` は `prj-security`、`chosen_by` は `name`

#### Scenario: 名前の TUI が無い
- **WHEN** `prj-billing` の TUI だけが動いている状態で `asagao open --name prj-security --task <gid>` を動かす
- **THEN** 終了コード 3 で終わり、`prj-billing` の TUI には何も届かない

#### Scenario: 同じ名前で起動
- **WHEN** `prj-security` の TUI が動いている状態で `asagao --name prj-security` を動かす
- **THEN** TUI は開かず、終了コード 4 で、動いている TUI の pid と `asagao open --name` の案内を出す

#### Scenario: 動いているのに答えない
- **WHEN** `prj-security` のロックを持った TUI が、ソケットを作り直している途中でつながらない状態で `asagao open --name prj-security --task <gid>` を動かす
- **THEN** 終了コード 2 (`not_answering`) で終わり、名前のソケットは消されない

#### Scenario: 名前なしの open
- **WHEN** 名前のある TUI だけが動いている状態で、名前を付けずに `asagao open --task <gid>` を動かす
- **THEN** 終了コード 3 で終わり、名前のある TUI には何も届かない

### Requirement: 複数の TUI から渡す先を選ぶ
名前の指定 (`--name`) が無いとき、`asagao open` は、`--to <pid>` (TUI の pid かその親の pid。名前のある TUI も当たる) があればその TUI に、無ければ名前の無い TUI だけを相手にして、動いている TUI が 1 つならそれに、フォルダの鍵 (`.asana.json` のフォルダ、無ければ git のルート、無ければそのフォルダ) の中に呼んだフォルダ (`--folder`、無ければ今のフォルダ) がある TUI があれば、鍵がいちばん深く、その中で最後に操作したものに、無ければ全部の中で最後に操作したものに渡さなければならない (MUST)。TUI の答え (名前・フォルダ・時刻) は、形・長さ・制御文字を確かめ、外れた TUI は無いものとして扱う。
根拠: 実装で書く (design-socket.md 3 章)

#### Scenario: フォルダが合う
- **WHEN** `~/src/a` と `~/src/b` で起動した TUI があり、`~/src/b` の TUI のほうが前に操作された状態で、`~/src/b/sub` から `asagao open --task <gid>` を動かす
- **THEN** `~/src/b` の TUI に渡り、`chosen_by` は `folder`

### Requirement: 書きかけがある TUI は移らずに知らせる
開く先を受けた TUI は、下の行の入力・検索・選ぶ画面・y/n の問い・エディタの最中・承認を送っている最中・承認の書き換えの下書きのどれかが開いているとき、移ってはならない (MUST NOT)。開く先を 1 つ覚え (新しく届けば置き換え、10 分で捨てる)、下の行の右に印を出し、利用者が `ctrl+o` を押したときに移る。書きかけのために届けた開く先は、書きかけが閉じたときに移るかを y/N で聞く。エージェント (MCP) から届いた開く先 (人の CLI かどうかは環境変数ではなく呼び出しの経路で決め、CLI の `asagao open` は人として扱う)、最後のキーから 2 秒以内に届いた開く先、承認待ちの一覧か承認の画面を開いている最中に届いた `--approval`、答えの期限 (1.5 秒) を過ぎてから TUI が受け取った開く先も、書きかけが無くても移らずに同じく届けるだけにする。移ったときは、その直後 0.4 秒のキーを捨てる。移ってから 1 秒以内に届いた次の開く先は届けるだけにする。
根拠: 実装で書く (design.md 2 章)

#### Scenario: コメントを書きかけ
- **WHEN** コメントの入力欄に文字を打っている TUI に、`asagao open --task <gid>` が届く
- **THEN** 入力欄と打った文字はそのまま残り、下の行の右に `↪ (ctrl+o)` が出て、`asagao open` は「届けました」で終わる

#### Scenario: あとで移る
- **WHEN** 同じ状態でコメントを送り、出た「移りますか (y/N)」に `y` を押す
- **THEN** 届いたタスクに移る

#### Scenario: エージェントから
- **WHEN** 書きかけの無い TUI に、MCP の `open_in_tui` で開く先が届く
- **THEN** 画面は移らず、下の行の右に印が出る

#### Scenario: 打ちかけのキー
- **WHEN** 外から開く先が届いて移った 0.2 秒後に `c` が届く
- **THEN** 開いたタスクは完了にならない

#### Scenario: 操作の最中
- **WHEN** 利用者が 1 秒前にキーを押した TUI に `asagao open --task <gid>` が届く
- **THEN** 画面は移らず、下の行の右に印が出る

#### Scenario: エディタを閉じた直後
- **WHEN** エディタで説明を書いている TUI に開く先が届き、`asagao open` が `queued` で終わったあと、エディタを閉じる
- **THEN** 画面は移らず、下の行の右に印が出る

### Requirement: 外から開いた承認待ちは選んだことにしない
`--approval` を受けて移った TUI は、承認待ちの一覧を開いてその承認にカーソルを置かなければならない (MUST) が、画面が替わってから 1 秒は確定のキー (`a`・`enter`・`d`・`x`・`e`・`y`・`space`) を受けてはならず、その承認を「選んだ」扱いにしてはならず、利用者が `enter`・`j`・`k` で選び直して中身の下見が描かれるまで、一覧の `a` で承認してはならない。その承認が承認待ちに無いときは、一覧の先頭のまま知らせる。
根拠: 実装で書く (design.md 2.3・3.3)

#### Scenario: 開いてすぐ a
- **WHEN** `asagao open --approval apv_…` で TUI が承認待ちを開き、利用者がすぐ `a` を押す
- **THEN** 承認されず、中身を確かめて選んでから `a` で承認することが下の行に出る

#### Scenario: 選び直して承認
- **WHEN** 同じ状態で `enter` を押して中身を開き、`a` を押す
- **THEN** その承認が承認されて送られる

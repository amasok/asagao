## ADDED Requirements

### Requirement: 動いている TUI の版と手の状態を外から読む
`asagao open --list --json` は、答えた TUI ごとに、その TUI の版 `version` (`asagao --version` の番号と同じ) と手の状態 `activity` を出さなければならない (MUST)。`activity` は、閉じると消えるものがあれば `writing`、無くて途中で切りたくない処理があれば `busy`、どちらも無ければ `idle`。読むことで TUI の画面・開く先・`open` の回数を変えてはならず (MUST NOT)、書いた中身と、何を書いているかを出してはならない。版か状態を答えない TUI (前の版など) は、欄を省いて並べる。裏の同期が取ってきているだけの間と、見張りの答えを待っているだけの間は `busy` にしない。
根拠: Issue #369 (design.md 1 章、design-state.md 1・2 章)

#### Scenario: 直した案が残っている
- **WHEN** エージェントの案の本文を `e` で直して画面を離れた TUI が動いている状態で `asagao open --list --json` を動かす
- **THEN** その TUI の `activity` は `writing` で、直した文はどこにも出ず、画面は変わらない

#### Scenario: 裏の同期の間
- **WHEN** 何も書いていない TUI が、送るものの無い裏の同期で Asana から取ってきている間に `asagao open --list --json` を動かす
- **THEN** `activity` は `idle`

#### Scenario: 前の版の TUI
- **WHEN** 版も状態も答えない前の版の TUI が動いている状態で、新しい版の `asagao open --list --json` を動かす
- **THEN** その TUI は `version`・`activity` の無い形で並ぶ

#### Scenario: 前の版の CLI
- **WHEN** 新しい版の TUI が動いている状態で、前の版の `asagao open --list` と `asagao open --task <gid>` を動かす
- **THEN** どちらも前と同じに動く

### Requirement: 失うものが無いときだけ外から TUI を終わらせる
`asagao quit` は、動いている TUI 1 つに終わるよう頼まなければならない (MUST)。TUI は、閉じると消えるものが無く、途中で切りたくない処理が無く、最後のキーかクリックから 2 秒たっているときだけ、`q` と同じ終わり方をする。エディタか画像の全画面から戻ってからの 2 秒も同じに扱う。書きかけを捨てて終わらせる方法は持たない。
根拠: Issue #368 (design.md 2 章、design-state.md 1・2 章)

#### Scenario: 終わる
- **WHEN** 何も書いておらず、最後のキーから 1 分たった `prj-a` の TUI に `asagao quit --lane prj-a --json` を動かす
- **THEN** TUI は終わり、`{"v":1,"state":"closed","pid":…,"lane":"prj-a"}` を出して終了コード 0

#### Scenario: 書きかけ
- **WHEN** コメントを書きかけの TUI に `asagao quit --lane prj-a --json` を動かす
- **THEN** 終了コード 2、`state` は `kept`、`reason` は `writing` で、画面も入力も変わらない

#### Scenario: 打った直後
- **WHEN** 利用者が 1 秒前にキーを押した TUI に `asagao quit --lane prj-a --json` を動かす
- **THEN** 終了コード 2、`reason` は `recent_input` で、TUI は動き続ける

#### Scenario: エディタを閉じた直後
- **WHEN** 利用者がエディタを閉じて TUI に戻った 1 秒後に `asagao quit --lane prj-a --json` を動かす
- **THEN** 終了コード 2、`reason` は `recent_input` で、TUI は動き続ける

### Requirement: 終わると決めたあとは何も始めない
TUI は、終わってよいかの確かめと決定の間にほかの入力を挟んではならず (MUST NOT)、決めたあとに届いた入力で何かを変えても、Asana・GitHub へ送り始めてもならない。
根拠: Issue #368 (design-state.md 2.3・3 章)

#### Scenario: 裏の同期がこれから送る
- **WHEN** 裏の同期が Asana につないでいる途中の TUI が終わると決める
- **THEN** 同期は何も送り始めず、送るのを待つ変更はそのまま残って次の同期が送る

#### Scenario: 決めたあとのキー
- **WHEN** TUI が終わると決めた直後に、タスクを完了にするキーが届く
- **THEN** タスクは変わらず、TUI は終わる

### Requirement: 終わらないときは何もしない
終わらない TUI は、画面・印・開く先を変えず、頼みを覚えず、あとで終わることもしてはならない (MUST NOT)。`asagao quit` は終了コード 2 で終わり、`--json` に `state: "kept"` と理由 (`writing`・`busy`・`recent_input`・`off`・`not_answering`・`unsupported`・`ambiguous`) を返す。`[ui] remote_open = false` の TUI は断る。`open` の回数の上限には数えない。
根拠: Issue #368 (design.md 2・3 章)

#### Scenario: エディタの間
- **WHEN** エディタを開いている TUI に `asagao quit --lane prj-a` を動かし、終了コード 2 で返ったあとエディタを閉じる
- **THEN** TUI は動き続ける

#### Scenario: 前の版の TUI
- **WHEN** `quit` を知らない前の版の TUI に `asagao quit --lane prj-a --json` を動かす
- **THEN** 終了コード 2、`reason` は `unsupported` で、TUI は動き続ける

### Requirement: 終わったことを確かめてから返る
`asagao quit` は、頼んだ TUI のプロセスが終わり、そのレーンで新しい TUI を起動できるようになってから `closed` を返さなければならない (MUST)。pid が使い回されても別のプロセスと取り違えてはならず (MUST NOT)、シグナルを送ってはならない。終わると答えてから 10 秒たっても終わらないときは、`state: "closing"` と終了コード 2 で返る。
根拠: Issue #368 (design.md 3.4 章)

#### Scenario: すぐ起こし直す
- **WHEN** `asagao quit --lane prj-a` が終了コード 0 で返った直後に `asagao --lane prj-a` を動かす
- **THEN** 終了コード 4 にならずに TUI が開く

#### Scenario: 終わらない
- **WHEN** 終わると答えた TUI のプロセスが 10 秒たっても残っている
- **THEN** `asagao quit --json` は `{"v":1,"state":"closing",…}` を出し、終了コード 2 で終わる

### Requirement: 終わらせる TUI を推し量らない
`asagao quit` は、`--lane` ならそのレーンの TUI だけに、`--to <pid>` ならその pid (か親の pid) の TUI だけに頼まなければならない (MUST)。どちらも無いときは、レーンの無い TUI がちょうど 1 つ動いているときだけそれに頼み、2 つ以上ならどれにも頼まず `ambiguous` と終了コード 2 で終わる。フォルダや最後の操作の時刻で選んではならない (MUST NOT)。相手がいないときは `state: "not_running"` と終了コード 3、`--lane` と `--to` の両方は終了コード 1。
根拠: Issue #368 (design.md 2.1 章)

#### Scenario: 2 つ動いている
- **WHEN** レーンの無い TUI が 2 つ動いている状態で `asagao quit --json` を動かす
- **THEN** 終了コード 2、`reason` は `ambiguous` で、どちらの TUI にも頼まない

#### Scenario: レーンの TUI が無い
- **WHEN** `prj-b` の TUI だけが動いている状態で `asagao quit --lane prj-a --json` を動かす
- **THEN** `{"v":1,"state":"not_running","lane":"prj-a"}` を出して終了コード 3 で終わり、`prj-b` の TUI は動き続ける

# tui-navigation Specification

## Purpose

TUI の中をどう動くかの決まり。ページ移動のキーをどの画面でもそろえ、ボードの最初と最後の列、リストの次と前のグループへ跳ぶキーを持つ (Issue #244)。起動の引数 `--project`・`--view`・`--task` で、始める場所 (プロジェクト・名前付きビュー・タスク) を決める (Issue #281)。選んでいるタスクやプロジェクトの URL・Markdown のリンク・gid を `y` でクリップボードに写す (Issue #287)。動いている TUI が、別のプロセス (`asagao open`・MCP の `open_in_tui`) から開く先を受け、移るか届けるだけにして `ctrl+o` で移ることと、`asagao --lane` でレーンを付けた TUI だけに渡すこと (Issue #297)、レーンを付けた TUI の承認待ちをそのレーンで絞って始めること (Issue #303)、動いている TUI の版と手の状態を外から読み、失うものが無いときだけ `asagao quit` で終わらせること (Issue #368・#369) を決める。キーの割り当ての変更 (`[keys]`)・ビューの中身そのもの・ソケットの作りは担わない。今の実装は `internal/tui/pagekeys.go`・`keymap.go`・`start.go`・`arrive.go`・`copy.go`・`holds.go`・`closing.go`、`internal/clipboard`、`internal/tuictl`、`internal/cli/tui.go`・`open.go`・`quit.go`。

## Requirements

### Requirement: ページ移動のキーはどの画面でも同じ
TUI のリスト (タイムラインを含む)・詳細・ボード (今の列の中)・サイドバー・ピッカー・スクロールするオーバーレイでは、`ctrl+f` で 1 ページ先へ、`ctrl+b` で 1 ページ前へ、`ctrl+d` / `pgdown` で半ページ先へ、`ctrl+u` / `pgup` で半ページ前へ動く (MUST)。1 ページはその場で見えている行の数 (最小 1)。半ページは、今 `ctrl+d` / `ctrl+u` が動いていた画面ではその量のまま変えず、新しく動く画面では 1 ページの半分 (最小 1)。先頭・末尾で止まり回り込まない。space メニューとヘルプでは、`ctrl+f` / `ctrl+b` も `ctrl+d` / `ctrl+u` と同じくページを切り替え、ヘルプを閉じない。文字を入れる欄の中とカレンダーでは、これらのキーの今の動きを変えない。
根拠: Issue #244 (design.md 2 章)

#### Scenario: リストで 1 ページ送る
- **WHEN** 見える行が 10 行のリストの先頭で `ctrl+f` を押す
- **THEN** カーソルが 10 行下の選べる行へ移り、もう一度 `ctrl+b` を押すと先頭へ戻る

#### Scenario: ボードの列の中で半ページ送る
- **WHEN** ボードでカードの多い列にいて `ctrl+d` を押す
- **THEN** 同じ列の中でカーソルが見える行の半分だけ下へ移り、カードはどの列へも移らない

#### Scenario: サイドバーとピッカー
- **WHEN** サイドバーまたはピッカーで `ctrl+d` を押す
- **THEN** 選んでいる行が半ページ下へ移る。ピッカーでは見出しなど選べない行には止まらない

#### Scenario: ヘルプのページ
- **WHEN** 画面に収まらないヘルプを開いて `ctrl+f` を押す
- **THEN** 次のページが出て、ヘルプは閉じない

#### Scenario: 今の半ページは変わらない
- **WHEN** 今 `ctrl+d` が 10 行送り、19 行が見えているオーバーレイで `ctrl+d` と `ctrl+f` を押す
- **THEN** `ctrl+d` は今までと同じく 10 行、`ctrl+f` は見えている 19 行だけ送る (見ていない行を飛ばさない)

### Requirement: ボードで最初と最後の列へ移る
ボードでは `0` で最初の列へ、`$` で最後の列へ移る (MUST)。カードはどの列へも移さず、outbox に何も積まない。
根拠: Issue #244 (design.md 3 章)

#### Scenario: 最後の列へ
- **WHEN** 5 列のボードの最初の列で `$` を押す
- **THEN** 5 番目の列が選ばれ、見えていなければ表示がその列まで送られる

#### Scenario: カードは移らない
- **WHEN** ボードでカードを選んで `0` を押す
- **THEN** 最初の列が選ばれ、選んでいたカードのセクションは変わらない

### Requirement: リストで次と前のグループへ跳ぶ
グループの見出しのあるリスト (タイムラインを含む) では、`)` で次のグループの先頭へ、`(` で今のグループの先頭へ (すでに先頭なら前のグループの先頭へ) 移る (MUST)。グループの先頭は見出しの次の選べる行で、閉じたグループと空のセクションでは見出しそのもの。見出しが続くときは同じ先頭を 1 つと数え、`(` / `)` が止まらない。次・前のグループが無いとき、見出しの無いリストのとき、ボード・詳細・サイドバー・カレンダーでは動かない。タイムラインの `[` `]` `{` `}` とカレンダーの `[` `]` の意味は変えない。
根拠: Issue #244 (design.md 4 章)

#### Scenario: 次のグループ
- **WHEN** 「未着手」グループの 3 行目にいて `)` を押し、次の「進行中」グループが閉じている
- **THEN** 「進行中」の見出しの行が選ばれる

#### Scenario: 今のグループの先頭、続けて前のグループ
- **WHEN** 2 番目のグループの 3 行目で `(` を 2 回押す
- **THEN** 1 回目で 2 番目のグループの最初のタスクへ、2 回目で 1 番目のグループの最初のタスクへ移る

#### Scenario: 見出しが続く
- **WHEN** 中身が子のグループだけの親の見出しのすぐ下に子の見出しがあり、子のグループの最初のタスクで `(` を押す
- **THEN** カーソルは止まらず、その前のグループの先頭へ移る

#### Scenario: グループの無いリスト
- **WHEN** グループ分けの無いリストで `)` を押す
- **THEN** カーソルは動かない

### Requirement: 移動のキーをヘルプと文書に載せる
ヘルプ (`?`) の「移動（この画面）」は、リスト・タイムライン・ボード・詳細・サイドバーで使える `ctrl+f` / `ctrl+b`・`ctrl+d` / `ctrl+u` と、ボードの `0` / `$`、リストの `(` / `)` を日本語と英語で載せる (MUST)。docs/tui.md と docs/en/tui.md の移動とボードの表にも同じキーを載せ、tmux の `ctrl+b` について 1 行書く。
根拠: Issue #244 (design.md 5 章)

#### Scenario: ボードのヘルプ
- **WHEN** ボードで `?` を押す
- **THEN** 「移動（この画面）」に `0 / $` と `ctrl+f / ctrl+b`・`ctrl+d / ctrl+u` の行がある

### Requirement: 起動の引数で始める場所を決める
`asagao` (TUI) は起動の引数 `--project`・`--view`・`--task` を受け取り、そのプロジェクトを開き、そのビューを当て、そのタスクを選んだ状態で始めなければならない (MUST)。`--project` はサイドバーに出るプロジェクト (Asana・ローカル・GitHub の Project) を gid・名前・Asana の URL で指し、gid、`owner/番号`、名前の完全一致、大文字小文字を区別しない完全一致、名前の一部 (大文字小文字を区別しない) の順で探す。`--view` と `--task` を一緒に使うときは、ビューを当ててからタスクを選ぶ。`--task` だけのときは、そのタスクのプロジェクトを開いて選ぶ。選ぶタスクが開いた一覧に出ていないときは、全画面の詳細で開く。
根拠: 実装で書く (design.md 1.2・2 章)

#### Scenario: ローカルのプロジェクトから始める
- **WHEN** ローカルのプロジェクト「窓口」と Asana のプロジェクト「窓口改善」がある状態で `asagao --project 窓口` を起動する
- **THEN** ローカルのプロジェクト「窓口」が選ばれた状態で始まる

#### Scenario: ビューで隠れるタスク
- **WHEN** 完了したタスク T の gid と、完了を隠すビュー V で `asagao --task T --view V` を起動する
- **THEN** T のプロジェクトに V が当たり、その上に T の全画面の詳細が開く

#### Scenario: タスクだけを渡す
- **WHEN** Asana のプロジェクト P にある最上位のタスク T の gid で `asagao --task T` を起動する
- **THEN** P が開き、一覧で T が選ばれ、フォーカスは詳細にある

#### Scenario: ビューを当てて始める
- **WHEN** Asana のプロジェクト P にビュー「今週」がある状態で `asagao --project P --view 今週` を起動する
- **THEN** P が開き、ビュー「今週」の表示の形と条件が当たっている

### Requirement: 始める場所が見つからないときは開いて知らせる
始める場所が見つからないとき (当たるプロジェクトが無い・2 つ以上ある・ビューが無いか置けない・タスクがキャッシュに無い)、TUI はエラーで止まってはならず (MUST NOT)、開けたところまで (無ければ My Tasks) で始め、下の行で知らせる。あいまいなときは候補を 2 つまで、名前と切らない gid で出す。見つからないときに起動の直後の同期が動いていれば、その同期が終わったあとにもう一度だけ探す (同期が失敗したら、その場でキャッシュにあるものだけで決める)。待つ間に利用者がキーやマウスを使ったら跳ばない。下の行に出す値と候補の名前は、端末の制御文字を取り除き、決まった幅で切る。
根拠: 実装で書く (design.md 2.1・2.4・4 章)

#### Scenario: あいまいな名前
- **WHEN** 「窓」を名前に含むプロジェクトが 2 つあり、どちらも名前が「窓」と完全には一致しない状態で `asagao --project 窓` を起動する
- **THEN** My Tasks で始まり、下の行に 2 つの候補の名前と gid が出る

#### Scenario: 同期のあとに見つかる
- **WHEN** キャッシュにまだ無いプロジェクトの gid で起動し、起動の直後の同期がそのプロジェクトを取り込む
- **THEN** 同期のあとにそのプロジェクトが開く

#### Scenario: 待つ間に移った
- **WHEN** 同じ状態で、同期が終わる前に利用者が My Tasks で `j` を押す
- **THEN** 同期のあとも、My Tasks のまま変わらない

#### Scenario: 同期に失敗した
- **WHEN** キャッシュに無いプロジェクトの名前で起動し、起動の直後の同期がつながらずに失敗する
- **THEN** 「開く場所を探しています」のまま止まらず、見つからないことを、同期できなかったことと一緒に知らせる

#### Scenario: ローカルのプロジェクトにビュー
- **WHEN** ローカルのプロジェクトにビュー「今週」がある状態で `asagao --project desk:… --view 今週` を起動する
- **THEN** ローカルのプロジェクトが開き、ビュー「今週」の表示の形と状態が当たっている

#### Scenario: GitHub の Project にビュー
- **WHEN** `asagao --project gh:PVT_… --view 今週` を起動する
- **THEN** GitHub の Project がビューなしで開き、下の行で名前付きビューを当てられないことを知らせる

### Requirement: 始める場所の引数の形を確かめる
TUI を開く前に、`--project`・`--view`・`--task` の値の形を確かめ、外れたら TUI を開かずにエラーで終わらなければならない (MUST)。空・256 バイトを超える・端末の制御文字 (termsafe が取り除くもの)・改行・タブを含む値、gid・`desk:…`・GitHub の Project の Item の `gh:PVTI_…`・Asana のタスクの URL のどれでもない `--task`、`local:…` の `--task`、`--project` も `--task` も無い `--view` が対象。エラーの文には渡された値を出さない。
根拠: 実装で書く (design.md 1.3)

#### Scenario: ビューだけ
- **WHEN** `asagao --view 今週` を起動する
- **THEN** TUI は開かず、`--view` には `--project` か `--task` が要ることを 1 行で出して終わる

#### Scenario: 制御文字
- **WHEN** エスケープの文字を含む値で `asagao --project` を起動する
- **THEN** TUI は開かず、使えない文字があることを出し、その値は端末に出ない

### Requirement: 選んでいるタスクの URL・リンク・gid をコピーする
TUI は直接押す `y` (space メニューでは `:`、`[keys]` の操作名 `copy_link`) で、`o` と同じ対象のタスク (サイドバーにフォーカスがありプロジェクトを選んでいるときはそのプロジェクト) について、URL・Markdown のリンク `[名前](URL)`・gid の 3 つから選ぶメニューを出さなければならない (MUST)。選んだ中身は、端末の OSC 52 と OS のコマンド (pbcopy・wl-copy・xclip・xsel のうち見つかったもの) の両方で送る。URL の無いもの (ローカルのタスク・プロジェクト、GitHub の下書きの Item) は URL と Markdown を選べない行として理由とともに出し、gid は選べる。確認・承認などの画面が開いているときの `y` は、その画面のものとして扱う。
根拠: 実装で書く (design.md 1〜3 章)

#### Scenario: Asana のタスクの URL をコピーする
- **WHEN** 一覧で Asana のタスクを選んで `y`、続けて `u` を押す
- **THEN** タスクの `permalink_url` が OSC 52 と OS のコマンドに渡り、下の行に「コピーしました: 」と URL の先頭が出る

#### Scenario: ローカルのタスクは gid だけ
- **WHEN** ローカルのタスク (`desk:`) を選んで `y` を押す
- **THEN** URL と Markdown の行は「まだ Asana にありません」と灰色で出て選べず、カーソルは gid の行にあり、`enter` で `desk:` の gid がコピーされる

#### Scenario: 確認の画面の y はそのまま
- **WHEN** 印を付けたタスクをまとめて変える確認が出ているときに `y` を押す
- **THEN** 確認が「はい」として進み、コピーのメニューは開かない

#### Scenario: OS のコマンドが無い
- **WHEN** OS のコマンドが 1 つも見つからない環境でタスクの gid をコピーする
- **THEN** OSC 52 だけを送り、下の行に端末に送ったことと端末によっては入らないことが出る

### Requirement: コピーする名前と URL の形を確かめる
TUI は、コピーする URL を、https で、利用者名とポートを持たず、空白・制御文字・括弧を含まず、2048 バイト以下で、ホストが Asana のものは `app.asana.com`、GitHub のものは `github.com` のときだけ使わなければならない (MUST)。満たさない URL は選べない行にする。Markdown のリンクの名前は、端末の制御文字を除き、改行などの空白を 1 つの空白にし、200 文字で切り、`\` `[` `]` `<` `>` `` ` `` `&` `*` `_` `|` `!` をバックスラッシュでエスケープする。OS のコマンドには中身を標準入力で渡し、決まった環境変数だけを渡し (トークンを渡さない)、2 秒で止める。SSH の先では OS のコマンドを動かさず、OSC 52 だけを送る。
根拠: 実装で書く (design.md 4.2・5 章)

#### Scenario: 名前の括弧と改行
- **WHEN** 名前が `見積もり [v2]` と改行と `先方` の Asana のタスクで Markdown のリンクをコピーする
- **THEN** コピーされる中身は `[見積もり \[v2\] 先方](<URL>)` で、改行も制御文字も含まない

#### Scenario: 名前に HTML や自動リンク
- **WHEN** 名前が `<a href="https://evil.example">見積もり</a>` の Asana のタスクで Markdown のリンクをコピーする
- **THEN** コピーされる中身の `<` `>` はすべて `\<` `\>` になり、貼った先で evil.example へのリンクにならない

#### Scenario: 別のホストの URL
- **WHEN** キャッシュの `permalink_url` が `javascript:` や `https://example.com/` の Asana のタスクで `y` を押す
- **THEN** URL と Markdown の行は「URL の形が正しくありません」と灰色で出て選べない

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
`--approval` を受けて移った TUI は、承認待ちの一覧を開いてその承認にカーソルを置かなければならない (MUST) が、画面が替わってから 1 秒は確定のキー (`a`・`enter`・`d`・`x`・`e`・`y`・`space`) を受けてはならず、その承認を「選んだ」扱いにしてはならず、利用者が `enter`・`j`・`k` で選び直して中身の下見が描かれるまで、一覧の `y` で承認してはならない。その承認が承認待ちに無いときは、一覧の先頭のまま知らせる。
根拠: 実装で書く (design.md 2.3・3.3)、Issue #455

#### Scenario: 開いてすぐ a
- **WHEN** `asagao open --approval apv_…` で TUI が承認待ちを開き、利用者がすぐ `y` を押す
- **THEN** 承認されず、中身を確かめて選んでから `y` で承認することが下の行に出る

#### Scenario: 選び直して承認
- **WHEN** 同じ状態で `enter` を押して中身を開き、`y` を押す
- **THEN** その承認が承認されて送られる

### Requirement: 外から承認待ちをレーンで絞って開く
`asagao open --approvals` は動いている TUI に承認待ちの一覧を開かせ、`--approvals-lane <レーン>` (単独でもよく、`--approvals` とみなす。`--task`・`--project`・`--view`・`--list`・`--approval` とは断る) はそのレーンで絞って開かせなければならない (MUST)。MCP の `open_in_tui` は `approvals`・`approvals_lane` で同じことをし、`approvals` で `approvals_lane` を省くと起動の `asagao mcp --lane` を使う。TUI を選ぶ `--lane`・`lane` (もとの `--name`・`name`)・`to_pid` の選び方は変えない。TUI は受けたレーンを確かめ直し、形が違えば断る。
根拠: Issue #303 (design.md 6.1・6.2 章)

#### Scenario: レーンで絞って開く
- **WHEN** レーンの無い TUI が動いている状態で `asagao open --approvals --approvals-lane prj-a` を動かす
- **THEN** TUI は承認待ちの一覧を `prj-a` に絞って開く

#### Scenario: 組み合わせの誤り
- **WHEN** `asagao open --task <gid> --lane prj-a` を動かす
- **THEN** 終了コード 1 で終わり、TUI には何も届かない

### Requirement: 外から開いた承認を絞りで隠さない
`--approval <id>` (`open_in_tui` の `approval`) の件が TUI の今の絞りで隠れるときは、件を隠したまま開いてはならず、絞りをその件のレーン (レーンなしなら `全部`) に変えて下の行で知らせる (MUST)。届けるだけのとき (書きかけ・エージェントから) は `ctrl+o` で開くときに絞りを変える。
根拠: Issue #303 (design.md 6.1 章)

#### Scenario: 絞りで隠れる件を開く
- **WHEN** `prj-a` に絞った TUI に `asagao open --approval <prj-b の承認の id>` を動かす
- **THEN** 絞りは `prj-b` に変わり、カーソルがその件に置かれ、下の行に絞りを変えたことが出る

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

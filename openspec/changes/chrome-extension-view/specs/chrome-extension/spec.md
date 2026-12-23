## ADDED Requirements

### Requirement: 受け口は決まった拡張の、読むだけの命令にだけ答える
`asagao chrome host` は、第 1 引数が決まった拡張の origin とちょうど同じときだけ動き、`hello`・`poll`・`page`・`local`・`project`・`task`・`queue`・`answer` の 8 つの命令にだけ答える (MUST)。store は読むだけで開き、Asana・GitHub に問い合わせず、トークンを読まず、ほかのプログラムを起動しない。標準出力にはメッセージのほかを書かない。
根拠: 実装で書く (design.md 1・3・7 章)

#### Scenario: ほかの origin
- **WHEN** 違う拡張の origin か、引数なしで `asagao chrome host` を動かす
- **THEN** store を開かず、標準出力に何も書かず、終了コード 2 で終わる

#### Scenario: 知らない命令
- **WHEN** 表に無い名前の命令を送る
- **THEN** `unknown_command` を返し、何も変わらない

#### Scenario: 全部の命令を動かす
- **WHEN** 8 つの命令を順に送る
- **THEN** 前後で store のどの表も同じで、Asana・GitHub への要求は 1 つも無い

### Requirement: 受け取る 1 通の検査
受け口は、8 KiB を超える 1 通を本文を読まずに `too_large` で断って終わり、知らない項目・余りの文字・決まった形でない値を `bad_request` で断る (MUST)。URL は `https://app.asana.com/` の決まった形だけを読み、ほかは「決まらないページ」として扱う。
根拠: 実装で書く (design.md 3.3 章)

#### Scenario: 大きすぎる長さ
- **WHEN** 長さに 4 GB と書いた 1 通を送る
- **THEN** その大きさのメモリを取らず、`too_large` を返して終わる

#### Scenario: ほかのサイトの URL
- **WHEN** `page` に `https://app.asana.com.evil.example/0/1/2` を渡す
- **THEN** `kind` は `none` で、store のどのタスクも返らない

### Requirement: 返す 1 通は 1 MB に収める
受け口は、件数と文字数の上限で切ってから返し、切ったことを `cut` か `…_total` で伝える (MUST)。それでも 1,000,000 バイトを超えるときは、中身を送らず `too_large` を返す。見張りの id・ファイルのパス・エラーの中身は返さない。
根拠: 実装で書く (design.md 3.4・3.5・5 章)

#### Scenario: 長い会話
- **WHEN** 500 件の会話が付いたタスクを `page` で読む
- **THEN** 新しい 10 件と、全部で 500 件あることが返る

#### Scenario: 上限いっぱいの中身
- **WHEN** どの項目も上限まで、JSON で 6 バイトになる文字で埋めて読む
- **THEN** 1 通は 1,000,000 バイトを超えない

### Requirement: 版の食い違いを伝える
やりとりの 1 通は版 `v` を持ち、受け口は知らない版に `protocol` と使える版を返す (MUST)。拡張は、自分のほうが新しければ asagao の更新を、古ければ `asagao chrome install` と読み込み直しを案内する。版が同じで拡張のファイルだけが古いときは、中身を出したまま案内する。
根拠: 実装で書く (design.md 2.3・3.1 章、design-panel.md 5 章)

#### Scenario: パネルを開いたまま更新する
- **WHEN** パネルを開いたまま asagao を更新し、新しい asagao が store を移行する
- **THEN** パネルは案内を出さずにつなぎ直し、新しい受け口から中身を出す

#### Scenario: asagao だけを更新した
- **WHEN** やりとりの版が同じまま asagao を更新し、書き出した拡張が古い
- **THEN** パネルは今までどおり中身を出し、上に拡張を新しくできることを 1 行出す

### Requirement: つなぐコマンド
`asagao chrome install` は、拡張のファイル、受け口を起動するスクリプト、この拡張の origin だけを許すホストの設定ファイルを、利用者だけが書ける場所にこの順で書く (MUST)。スクリプトには、更新しても変わらない asagao の絶対パスと、設定されていた `XDG_*` を書く。版の付いたフォルダか一時フォルダの asagao しか分からないときは、書かずに断る。対応は macOS と Linux の Google Chrome・Chromium・Chrome for Testing。
根拠: 実装で書く (design.md 2 章)

#### Scenario: brew で入れた asagao
- **WHEN** `PATH` の `asagao` が `Caskroom` の中のファイルへのリンクの状態で `install` する
- **THEN** スクリプトにはリンクのほうのパスが入り、asagao を更新したあとも受け口が動く

#### Scenario: 引用が要るパス
- **WHEN** `XDG_DATA_HOME` に空白と `'` を含むフォルダを設定して `install` する
- **THEN** スクリプトはそのフォルダの store を読み、ほかの命令は動かない

#### Scenario: 他人が書けるフォルダ
- **WHEN** データのフォルダにほかの利用者が書ける状態で `install` する
- **THEN** 断り、ホストの設定ファイルを書かない

### Requirement: 外すコマンドと、調べるコマンド
`asagao chrome uninstall` は、asagao が書いたホストの設定・スクリプト・拡張のファイルだけを消し、無くても失敗しない (MUST)。`asagao chrome status` は、つながらない理由を調べて出し、設定・スクリプト・拡張のファイル・store の中身を変えない。
根拠: 実装で書く (design.md 2.4 章)

#### Scenario: ほかのアプリの設定
- **WHEN** 同じフォルダにほかのアプリのホストの設定がある状態で `uninstall` する
- **THEN** asagao の設定だけが消える

### Requirement: ローカルの中身はサイドパネルにだけ出す
拡張は、Asana のページに何も書かず、content script を持たない (MUST)。ページから受け取るのは、開いているタブの URL だけ。権限は `nativeMessaging`・`sidePanel`・`alarms`・`storage` と `https://app.asana.com/*` だけで、中身を拡張の保存場所に残さず、どこにも送らない。
根拠: 実装で書く (design.md 7.3 章)

#### Scenario: 権限が増える
- **WHEN** manifest に決めた権限のほかを足す
- **THEN** テストが失敗する

### Requirement: 信用できない文字を HTML にしない
拡張は、名前・会話・答え・PR の題名を文字としてだけ出す (MUST)。リンクは `https://github.com/` の PR と、拡張が数字の gid から組み立てた Asana の URL だけ。写すコマンドには、形を確かめた gid と承認の id だけを入れる。
根拠: 実装で書く (design.md 7.3 章)

#### Scenario: タグの入った会話
- **WHEN** 会話の文が `<img src=x onerror=alert(1)>` のタスクを開く
- **THEN** その文字がそのまま見え、画像の要素はできない

#### Scenario: おかしな承認の id
- **WHEN** 承認の id が決まった形でない
- **THEN** 写すコマンドを出さない

### Requirement: このページの中身を出す
「このページ」は、開いている URL がタスクなら、ローカルのサブタスク・会話・結び付けた PR を、プロジェクトなら、そこに置いたローカルのタスクと、ローカルのものが付いた Asana のタスクを出す (MUST)。呼べない・まだ同期していない・手元に無い・ローカルのものがない・タスクが決まらない、のそれぞれで、次にすることを出す。
根拠: 実装で書く (design-panel.md 2・5 章)

#### Scenario: タスクを移る
- **WHEN** Asana で別のタスクを開く
- **THEN** パネルはそのタスクの中身に変わり、前のタスクの答えが遅れて届いても出さない

#### Scenario: 手元に無いタスク
- **WHEN** 同期していないプロジェクトのタスクを開き、ローカルのものも無い
- **THEN** `asagao task show <gid>` を写せる形で案内し、受け口は Asana に問い合わせない

### Requirement: ローカルのプロジェクトをどのページからでも見る
「ローカル」は、どのサイトを開いていても、ローカルのプロジェクトと未完了の数、選んだプロジェクトの未完了のタスク、最近の動きを出す (MUST)。ローカルのタスクはパネルの中で開き、ページは動かさない。
根拠: 実装で書く (design-panel.md 2.3・2.4 章)

#### Scenario: Asana でないページ
- **WHEN** Asana でないサイトを開いてパネルの「ローカル」を選ぶ
- **THEN** ローカルのプロジェクトが出る

### Requirement: あなたの番を古い順に出し、承認は案内だけにする
「あなたの番」は、返事待ち・見ていない頼みごとの終わり・承認待ち (保留と失敗を含む) を古い順に出し、合計をアイコンに出す (MUST)。返事待ちと頼みごとの終わりは TUI と同じ数え方で、承認は、書き終わっていて TUI で承認するか捨てるかを選べるものを数える。承認も、見た印を付けることもできず、承認は `asagao web open <id>` (無効なら `asagao open --approval <id>`) を写せる形で案内する。Asana のタブは、利用者が「開く」を押したときだけ移る。
根拠: 実装で書く (design-panel.md 2.5・4 章)

#### Scenario: 3 種類がある
- **WHEN** 12 分前の返事待ち、4 分前の答え、1 分前の承認待ちがある
- **THEN** この順に並び、アイコンの数は 3

#### Scenario: 書いている途中の承認
- **WHEN** エージェントの呼び出しが承認を積んでいる途中で件数を読み、呼び出しが終わったあとにもう一度読む
- **THEN** 1 回目は数えず、2 回目は数え、開いている「あなたの番」にも出る

#### Scenario: パネルを閉じている
- **WHEN** パネルを閉じている間に、エージェントが返事を求める会話を書く
- **THEN** Chrome が動いていれば、アイコンの数が次の確かめ (ふつう 1 分以内) で増える

### Requirement: 隠している間は何も出さない
「隠す」を押すと、中身・件数・アイコンの数をすべての窓から消し、「もう一度出す」を押すまで受け口を呼ばない (MUST)。Chrome を起動し直しても隠れたままで、隠しているかを読めないときは、隠している扱いにする。
根拠: 実装で書く (design-panel.md 6 章)

#### Scenario: 読んでいる途中で隠す
- **WHEN** 中身か件数を読んでいる間に「隠す」を押し、そのあと答えが届く
- **THEN** 中身も数も出ない

#### Scenario: 隠したまま起動し直す
- **WHEN** 隠したまま Chrome を起動し直し、パネルを開く
- **THEN** 一瞬も中身を出さずに「中身を隠しています」が出る

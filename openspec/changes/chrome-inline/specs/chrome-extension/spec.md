## RENAMED Requirements

- FROM: `### Requirement: ローカルの中身はサイドパネルにだけ出す`
- TO: `### Requirement: ローカルの中身は拡張のページの中にだけ出す`

## MODIFIED Requirements

### Requirement: 受け口は決まった拡張の、決まった命令にだけ答える
`asagao chrome host` は、第 1 引数が決まった拡張の origin とちょうど同じときだけ動き、`hello`・`poll`・`page`・`local`・`project`・`task`・`queue`・`answer` の 8 つの読む命令と、書く命令 `pull_task`・`add_comment` にだけ答える (MUST)。読む命令は、store を読むだけで開き、Asana・GitHub に問い合わせず、トークンを読まず、ほかのプログラムを起動しない。書く命令は、プロセスの最初の 1 通としてだけ受け、答えたら終わる。標準出力にはメッセージのほかを書かない。
根拠: 実装で書く (design.md 1・3・7 章)、Issue #436 (chrome-inline design-write.md 2 章)

#### Scenario: ほかの origin
- **WHEN** 違う拡張の origin か、引数なしで `asagao chrome host` を動かす
- **THEN** store を開かず、標準出力に何も書かず、終了コード 2 で終わる

#### Scenario: 知らない命令
- **WHEN** 表に無い名前の命令を送る
- **THEN** `unknown_command` を返し、何も変わらない

#### Scenario: 読む命令を全部動かす
- **WHEN** 8 つの読む命令を順に送る
- **THEN** 前後で store のどの表も同じで、Asana・GitHub への要求は 1 つも無い

#### Scenario: 2 通目に書く命令
- **WHEN** `hello` のあと、同じプロセスに `add_comment` を送る
- **THEN** `bad_request` を返し、何も書かれない

### Requirement: 受け取る 1 通の検査
受け口は、16 KiB を超える 1 通を本文を読まずに `too_large` で断って終わり、知らない項目・余りの文字・決まった形でない値を `bad_request` で断る (MUST)。URL は `https://app.asana.com/` の決まった形 (受信トレイから開いたタスク `/1/<数字>/inbox/<数字>/item/<数字>` を含む) だけを読み、ほかは「決まらないページ」として扱う。
根拠: 実装で書く (design.md 3.3 章)、Issue #436 (chrome-inline design.md 2.3 章)

#### Scenario: 大きすぎる長さ
- **WHEN** 長さに 4 GB と書いた 1 通を送る
- **THEN** その大きさのメモリを取らず、`too_large` を返して終わる

#### Scenario: ほかのサイトの URL
- **WHEN** `page` に `https://app.asana.com.evil.example/0/1/2` を渡す
- **THEN** `kind` は `none` で、store のどのタスクも返らない

#### Scenario: 受信トレイから開いたタスク
- **WHEN** `page` に `https://app.asana.com/1/1/inbox/2/item/3/story/4` を渡す
- **THEN** `kind` は `task` で、gid `3` のタスクの中身が返る

### Requirement: 版の食い違いを伝える
やりとりの 1 通は版 `v` を持ち、受け口は知らない版に `protocol` と使える版を返す (MUST)。受け口は、命令や引数を足しただけの前の版も受け、聞かれた版で答える。拡張は、自分のほうが新しければ asagao の更新を、古ければ `asagao chrome install` と読み込み直しを案内する。版が同じで拡張のファイルだけが古いときは、中身を出したまま案内する。
根拠: 実装で書く (design.md 2.3・3.1 章、design-panel.md 5 章)、Issue #436 (chrome-inline design.md 7 章)

#### Scenario: パネルを開いたまま更新する
- **WHEN** パネルを開いたまま asagao を更新し、新しい asagao が store を移行する
- **THEN** パネルは案内を出さずにつなぎ直し、新しい受け口から中身を出す

#### Scenario: asagao だけを更新した
- **WHEN** やりとりの版が同じまま asagao を更新し、書き出した拡張が古い
- **THEN** パネルは今までどおり中身を出し、上に拡張を新しくできることを 1 行出す

#### Scenario: 版を上げた asagao と前の拡張
- **WHEN** 命令を足して版を上げた asagao に、前の版の拡張がつなぐ
- **THEN** 前の拡張は今までどおり中身を出し、拡張を新しくできることを 1 行出す

### Requirement: ローカルの中身は拡張のページの中にだけ出す
拡張は、ローカルの中身 (名前・文・書き手) を、サイドパネルと、Asana のページに置く拡張の枠 (iframe) の中にだけ出す (MUST)。Asana のページに書くのは、空の枠と、利用者が設定で選んだときの件数の印だけ。content script は、枠を置く・外す・明暗・高さ・印だけを受け持ち、ローカルの中身を受け取らない (印のための gid と件数を除く)。枠のページを枠に入れられるのは `https://app.asana.com` だけ。権限は `nativeMessaging`・`sidePanel`・`alarms`・`storage` と `https://app.asana.com/*` だけ。
根拠: 実装で書く (design.md 7.3 章)、Issue #436 (chrome-inline design.md 3 章、ADR 0015)

#### Scenario: 権限が増える
- **WHEN** manifest に決めた権限のほかを足す
- **THEN** テストが失敗する

#### Scenario: ページのプログラムが枠の中を読む
- **WHEN** ローカルの会話があるタスクで、Asana のページのプログラムが枠の `contentDocument` を読む
- **THEN** 中身は読めず、ページの DOM にも名前・文・書き手はどこにも無い

#### Scenario: content script に届くもの
- **WHEN** 詳細・一覧・サイドバーに枠を出し、印の設定が切のまま使う
- **THEN** content script に届くのは場所の名前・その場所に出すものがあるか (はい・いいえ)・高さだけで、gid・件数・名前・文は届かない

### Requirement: 隠している間は何も出さない
「隠す」を押すと、中身・件数・アイコンの数と、Asana のページの枠・印・書きかけのコメントをすべての窓から消し、「もう一度出す」を押すまで受け口を呼ばない (MUST)。Chrome を起動し直しても隠れたままで、隠しているかを読めないときは、隠している扱いにする。
根拠: 実装で書く (design-panel.md 6 章)、Issue #436 (chrome-inline design.md 5 章)

#### Scenario: 読んでいる途中で隠す
- **WHEN** 中身か件数を読んでいる間に「隠す」を押し、そのあと答えが届く
- **THEN** 中身も数も出ない

#### Scenario: 隠したまま起動し直す
- **WHEN** 隠したまま Chrome を起動し直し、パネルを開く
- **THEN** 一瞬も中身を出さずに「中身を隠しています」が出る

#### Scenario: ページの枠
- **WHEN** 2 つの窓で Asana を開いて枠が出ているときに、パネルの「隠す」を押し、そのあと新しい Asana のタブを開く
- **THEN** どの窓の枠も消え、新しいタブにも枠は置かれない

## ADDED Requirements

### Requirement: 名前や文を拡張に残さない
拡張は、名前や文を拡張の保存場所に残さず、どこにも送らない (MUST)。例外は、書きかけのコメントを、Chrome を閉じるまで `storage.session` に置くことだけ。content script から拡張の保存場所を読み書きできないようにする。
根拠: Issue #436 (chrome-inline design.md 3.5・8 章、design-write.md 4 章)

#### Scenario: 書きかけのまま Chrome を閉じる
- **WHEN** 枠でコメントを書きかけたまま Chrome を閉じ、また開く
- **THEN** 書きかけは残っておらず、拡張の保存場所に名前も文も無い

### Requirement: Asana のページの決まった場所にだけ枠を置く
拡張は、タスクの詳細 (コメントの列の直前)・プロジェクトの一覧の上・サイドバーのプロジェクトの下に、決めた目印が全部そろったときだけ、枠を 1 つずつ置く (MUST)。目印が 1 つでも欠けるか、2 つ以上当たるときは、その場所に何も置かず、置いてある枠も外す。自分が置いたもののほかは、ページの要素を足さず、動かさず、書き換えない。Asana が詳細を作り直したら置き直し、消され続けるときは、ページを移るまで諦める。枠は桃色の帯と「自分だけに見えます」で Asana のものと区別し、コメントの列の中には置かない。
根拠: Issue #436 (chrome-inline design.md 2 章、design-view.md 1・2 章)

#### Scenario: 別のタスクを開く
- **WHEN** 詳細を開いたまま、一覧で別のタスクを押す
- **THEN** 新しい詳細に枠が 1 つだけあり、前のタスクの中身は出ない

#### Scenario: Asana の HTML が変わった
- **WHEN** 詳細の目印のクラスが 1 つ無くなったページでタスクを開く
- **THEN** ページには何も足されず、サイドパネルは今までどおり中身を出し、「このページには欄を置けませんでした」と添える

#### Scenario: 前から開いているページ
- **WHEN** 拡張を読み込み直したあと、読み込み直していない Asana のタブを見る
- **THEN** 前の枠は外れ、パネルに、ページを読み込み直すと出ることが出る

### Requirement: 枠に出すものはタブの URL だけで決める
枠に出すタスク・プロジェクトは、service worker がタブの URL から決める (MUST)。枠・content script・ページの言う番号や URL を使わない。答えが来たときに URL が変わっているか隠されていれば、中身を渡さない。`https://app.asana.com` のページの中の枠でないものには答えず、1 つのタブの読む回数に上限を置く。
根拠: Issue #436 (chrome-inline design.md 3 章)

#### Scenario: 枠が別のタスクを頼む
- **WHEN** ページのプログラムが枠の住所を書き換えるか、枠をもう 1 つ作る
- **THEN** どの枠にも、そのタブの URL のタスクのものだけが出る

#### Scenario: 読んでいる間にページを移る
- **WHEN** タスク A の中身を読んでいる間に、タスク B に移る
- **THEN** A の中身は B の詳細に出ない

#### Scenario: 一覧を見ながらタスクを次々に開く
- **WHEN** プロジェクトの一覧で、右のペインのタスクを次々に替える
- **THEN** 一覧の上の枠の高さは変わらず、一覧は上下に動かない

#### Scenario: 枠のページを直に開く
- **WHEN** 枠のページの住所を新しいタブで開く
- **THEN** asagao は呼ばれず、中身は出ない

### Requirement: ページの中の欄は控えめに出し、続きはパネルに任せる
枠には、件数と行数を限って出し、残りはサイドパネルで見られるようにする (MUST)。つながらない・まだ同期していない・隠しているときは、ページには案内を出さない。枠からは、直す・消す・済みにする・Asana に送る・Asana から取ることはできない。場所ごとに設定で切れ、切ればすぐ、開いているページからも消える。
根拠: Issue #436 (chrome-inline design.md 4・6 章、design-view.md 1・2 章)

#### Scenario: サイドバーのローカルのプロジェクトを押す
- **WHEN** サイドバーの枠で、ローカルのプロジェクトを押す
- **THEN** サイドパネルがそのプロジェクトを選んだ形で開き、Asana のページは動かない

#### Scenario: asagao を呼べない
- **WHEN** 受け口を起動できない状態で Asana のタスクを開く
- **THEN** ページには何も見えず、パネルに直し方が出る

### Requirement: ローカルのコメントをその場で足す
拡張は、開いている Asana のタスクのローカルの会話に、利用者が打って「ローカルに置く」を押した文を 1 つ足せる (MUST)。入力欄はふだん閉じておく。`add_comment` は、タブの URL のタスクと、画面に出していたタスクが同じときだけ、書き手 `chrome` で書く。2,000 文字・1 分 10 件・1 時間 60 件までで、超えたら何も書かずに断る。Asana・GitHub には問い合わせず、outbox に積まず、store を移行しない。エージェントが起動した Chrome からは断る。枠では、入力欄とボタンが何にも覆われずに見えているときだけ、ボタンでもキーでも送れる。結果が分からないときは、送ったときの状態のまま送り直して受け口が決め、同じ文を 2 つ書かない。
根拠: Issue #436 (chrome-inline design-write.md)

#### Scenario: 返事待ちに答える
- **WHEN** エージェントの返事待ちの発言があるタスクで、枠から返事を書く
- **THEN** 会話と「⌂ ローカルの動き」に `chrome` の発言が 1 つ増え、返事待ちとアイコンの数が減り、Asana への要求は無い

#### Scenario: 書いている間にページが変わる
- **WHEN** タスク A を見て書いた文を置く前に、タブがタスク B に移る
- **THEN** どちらのタスクにも書かれず、文は残る

#### Scenario: 答えが届かなかった
- **WHEN** 書いたあとで受け口の答えが時間切れになり、利用者がもう一度押す
- **THEN** 発言は 1 つだけ

#### Scenario: 答えの前に別のタスクへ移る
- **WHEN** 置くのを押してすぐ別のタスクに移り、元のタスクに戻ってもう一度押す
- **THEN** 発言は 1 つだけ

#### Scenario: 結果が分からないまま文を直した
- **WHEN** 書けていたのに答えが届かず、利用者が文を直してもう一度押す
- **THEN** 会話を出し直して確かめを求め、自動では 2 つ目を書かない

#### Scenario: 枠の上に重ねる
- **WHEN** ページが枠を透明にするか、上に別の要素を重ねて、ボタンか `⌘⏎` を押させる
- **THEN** 何も書かれない

### Requirement: 一覧の印は設定で選んだときだけ出す
一覧のタスクの行にローカルのものの件数を出す設定は、初めは切とする (MUST)。入のときだけ、そのプロジェクトの、ローカルのものが付いたタスクの gid と件数を content script に渡す。名前・文・返事待ちは渡さない。設定には、件数が Asana の側から見えることを書く。
根拠: Issue #436 (chrome-inline design-view.md 3 章)

#### Scenario: 初めのまま
- **WHEN** 設定を変えずに、ローカルのものが付いたタスクのある一覧を開く
- **THEN** 行に印は無く、gid も件数も content script に届かない

#### Scenario: 一覧をスクロールする
- **WHEN** 印を入にして長い一覧をスクロールし、Asana が行を別のタスクに使い回す
- **THEN** ローカルのものが無いタスクの行に印は残らない

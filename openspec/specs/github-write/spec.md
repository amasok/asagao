# github-write (GitHub に書く)

## Purpose

asagao が GitHub に書くことの基準。Item のフィールドを変える、ローカルのタスク (`desk:`) を下書きか Issue として送る (Issue #106)、Issue と PR にコメントを書く (Issue #327) の 3 つについて、送る前の確かめ、速さの上限、送れたか分からないときの印での照合、agent (CLI・MCP) からの書き込みの守り、別のアカウントで黙って送らないことを担う。
Project と Item を読んで見せることは github-projects、承認待ちの見せ方と書き換えは write-approval が扱う。コメントを直す・消す、Issue の題や本文を変えることはしない。
今の実装は `internal/ghsync` (push・push_send・push_comment)、`internal/github` (write・send・comment)、`internal/app` (ghfields・desk_github・comments_github)、`internal/store` (gh_outbox・gh_push・gh_send・gh_comments)。利用者向けは docs/github.md。

## Requirements

### Requirement: 書かない人には何も変わらない
GitHub の outbox (`place = 'github'` の行) が空のとき、asagao は GitHub に mutation も先読みも送らず、TUI・CLI (`--json` を含む)・MCP の出力を今と同じにする (MUST)。足すキー (`by_place`・`can_update` など) は、GitHub を使っていなければ出さない。
根拠: 実装で書く (design.md 0 章)

#### Scenario: Project の Item を変えていない人の同期
- **WHEN** GitHub にログインし、Project を同期していて、GitHub の outbox が空の状態で `asagao sync` を実行する
- **THEN** 偽の GitHub に mutation と `nodes` の先読みが届かない

### Requirement: Item のフィールドを outbox を通して変える
asagao は、書ける Project (設定にあり、`missing` でなく、`can_update` が真) のキャッシュにある Item の、定義にある単一選択・Iteration・日付・数値・テキストのフィールドの値を変える・消す操作を、`place = 'github'` の `github.set_field` として outbox に積み、キャッシュの値をすぐ変える (MUST)。つながっていればすぐ送り、つながらなければ次の同期で送る。ただし送らない MCP サーバー (`--pull-only`) では積むだけで、取り込むだけの同期 (`PullOnly`) でも送らない。同期で Item を書き直すときは、送っていない・送っている途中・競合の `github.set_field` の値を残す。
根拠: 実装で書く (design.md 3・4 章)、Issue #272 (design.md 1.2・3.1)

#### Scenario: オフラインで Status を変える
- **WHEN** つながらない状態で Item の Status を In Progress にし、そのあとつながって同期する
- **THEN** 変えた直後から一覧の Item は In Progress で、同期で偽の GitHub に `updateProjectV2ItemFieldValue` が 1 本届き、outbox の行が消える

#### Scenario: 送る前の同期で値が戻らない
- **WHEN** Status を変えて送る前に、偽の GitHub が古い Status を返す Item の同期を行う
- **THEN** キャッシュの Item の Status は変えた値のまま

#### Scenario: 書けない Project
- **WHEN** `viewerCanUpdate` が偽の Project の Item の Status を CLI で変える
- **THEN** 「この Project を変える権利がありません」で断り、outbox に何も積まない

#### Scenario: 送らないサーバーで Status を変える
- **WHEN** `--pull-only` の MCP サーバーで、つながった状態で Item の Status を変える
- **THEN** 一覧の Item はすぐ変わり、偽の GitHub に mutation は届かず、`github.set_field` が outbox に残る

### Requirement: Asana と GitHub の outbox が混ざらない
store は、操作の種類の置き場所と行の `place` が違う行を積まない (MUST)。Asana の行には `gh:` の id を、GitHub の行には GitHub の形でない id を積まない。Asana の送信・照合・初期化は `place = 'asana'` の行だけに、GitHub の送信は `place = 'github'` の行だけに触る。`ResetGitHub` は Asana の行に触らない。
根拠: 実装で書く (design.md 4・7 章)

#### Scenario: GitHub の行があるときの Asana の送信と初期化
- **WHEN** GitHub の outbox に送っていない行がある状態で、Asana の push と `asagao reset` を行う
- **THEN** 偽の Asana に GitHub の行の要求が届かず、GitHub の行は残る

#### Scenario: Asana の行に GitHub の id
- **WHEN** `place = 'asana'` の行の `task_gid` に `gh:PVTI_…` を入れて積もうとする
- **THEN** store が断り、行は増えない

### Requirement: 送る前に GitHub の今の値で決める
GitHub の送信は、`github.set_field` を送る前に Item の今の値を読み、送る値と同じなら送らずに済ませ、積んだときの値 (base) と同じなら送り、どちらとも違えば `conflict` にする (MUST)。Item が無い・アーカイブ・別の Project なら、選択肢・Iteration・フィールドが定義から消えたなら、行を破棄の記録に移す。
根拠: 実装で書く (design.md 5 章)

#### Scenario: GitHub でも Status が変わっていた
- **WHEN** Todo の Item をこちらで Done にし、送る前に偽の GitHub で In Progress に変える
- **THEN** mutation を送らず、行が `conflict` になり、GitHub の値 In Progress を持つ

#### Scenario: Item が Project から外されていた
- **WHEN** 送る前に偽の GitHub から Item を消す
- **THEN** mutation を送らず、行が理由 `github_item_gone` で破棄の記録に移る

### Requirement: 送れたか分からないフィールドの変更を二重に扱わない
`github.set_field` の要求に応答が来なかった (時間切れ・接続が切れた・5xx) とき、GitHub の送信はその要求の行を `verify` 付きで `pending` に戻し、次の回の先読みで、届いていれば送らずに済ませる (MUST)。利用者に聞かない。
根拠: 実装で書く (design.md 5 章)

#### Scenario: 当てたあと接続が切れた
- **WHEN** 偽の GitHub が値を当てたあと応答を返さず、そのあと同期する
- **THEN** 2 回目の同期で先読みだけが届き、mutation は全部で 1 本、outbox の行が消える

### Requirement: secondary rate limit の中に収める
GitHub への書き込みは `<db>.push.github.lock` の中で 1 本ずつ送り、mutation を含む要求のあいだを 1 秒以上空け、1 本の要求のフィールドの変更を 10 個まで、1 分のフィールドの変更を 60 個まで、作る操作を 1 分に 10・1 時間に 100 まで、1 回の送信の書き込みの要求を 20 本までとする (MUST)。数は store.db を使うプロセスで合わせて数える。secondary rate limit に当たったら、その回の送信をやめ、`Retry-After` (無ければ 60 秒、続けて当たるたびに倍、15 分まで) のあいだ GitHub に書き込みを送らず、行の `attempts` を増やさない。
根拠: 実装で書く (design.md 6 章)

#### Scenario: 11 件のフィールドの変更
- **WHEN** 11 件の Item の Status を変えて送る
- **THEN** 偽の GitHub に mutation を含む要求が 2 本届き、2 本のあいだは注入した時計で 1 秒以上空く

#### Scenario: secondary rate limit
- **WHEN** 偽の GitHub が 403 と `Retry-After: 120` を返す
- **THEN** 120 秒のあいだの同期では mutation を送らず、行は `pending` のまま `attempts` が増えず、120 秒のあとの同期で送る

### Requirement: 書く権限が足りないときは止めて案内する
mutation が `INSUFFICIENT_SCOPES` で断られたとき、GitHub の送信は行を `pending` のまま残して GitHub の書き込みを止め、`warnings` と未送信の変更の一覧に要る権限の案内 (gh を借りているときは `gh auth refresh -s project`) を出す (MUST)。止めているあいだは、利用者が頼んだ同期・ログインの世代が変わったとき・利用者が新しく GitHub の変更を積んだときだけ 1 回試す。`FORBIDDEN` (その Project・リポジトリへの権利) は、その Project の行だけを `failed` にして `can_update` を偽にし、ほかの行は送り続ける。
根拠: 実装で書く (design.md 2・5 章)

#### Scenario: `project` の scope が無いトークン
- **WHEN** 偽の GitHub が mutation に `INSUFFICIENT_SCOPES` を返し、そのあと自動の同期が 2 回走る
- **THEN** 2 回の自動の同期では mutation を送らず、行は `pending` のまま、案内が出る

#### Scenario: 1 つの Project だけ権利が無い
- **WHEN** 2 つの Project の Item の Status を変え、偽の GitHub が 1 つ目の Project の mutation に `FORBIDDEN` を返す
- **THEN** 1 つ目の行は `failed`、2 つ目の行は送られる

### Requirement: 別のアカウントでは黙って送らない
GitHub の送信は、積んだときの viewer と今の viewer が違う行があれば、その回は GitHub の行を送らない (MUST)。同じ viewer なら、ログインの世代が進んでいても送る。別のアカウントと分かった初期化とログアウトは、`push.github.lock` の中で、送っていない GitHub の行を破棄の記録 (`place = 'github'`) に移してから消し、作る行の `item_links` を、送っていなければ `returned`、送れたか分からなければ `maybe` にする。
根拠: 実装で書く (design.md 5・7 章)

#### Scenario: 別のアカウントでログインし直した
- **WHEN** Status を変えて送る前に、別のアカウントでログインし直して同期する
- **THEN** 送っていなかった行は破棄の記録に移り、偽の GitHub に mutation が届かない

#### Scenario: 同じアカウントでトークンを入れ直した
- **WHEN** Status を変えて送る前に、同じアカウントの別のトークンで `auth login` し直して同期する
- **THEN** 偽の GitHub に mutation が 1 本届き、outbox の行が消える

### Requirement: 仮の Item と作ったばかりの Item をキャッシュから消さない
Project のひと回りを取り切ったときに見なかった Item を消す処理は、仮の id (`gh:new:…`) の行を消さず、付け替えで本物の id になった行は今のひと回りで見たものとして扱う (MUST)。送って作った Item は、作ってから 10 分のあいだ、ひと回りで見なくても消さない (MUST。GitHub は新しい Item を少し遅れて一覧に出す)。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 送っている途中にひと回りを取り切る
- **WHEN** 下書きの作成を積んで送る前に、その Project のひと回りを取り切る同期を行う
- **THEN** 仮の Item はキャッシュに残り、ローカルと Project に `⇡` が出たまま

#### Scenario: 作った直後のひと回りに新しい Item が出ない
- **WHEN** 下書きを作った直後に、その Item を含まない一覧でひと回りを取り切る同期を行う
- **THEN** 作った Item はキャッシュに残り、作ってから 10 分たったあとのひと回りで見なければ消える

### Requirement: agent からの書き込みの守り
MCP と CLI の agent からの GitHub への書き込みで、asagao は、書き手 (`by`) を入り口が決めて引数で変えさせず、キャッシュにある Item・定義にある値・設定 `repos` のリポジトリにだけ書き、利用者や agent の文字列を GitHub の node id として送らない (MUST)。テキストの値は 1 行・1 KiB・制御文字なしに限る。1 つの MCP サーバーのプロセスで、1 時間にフィールドの変更 60 回・`send_to_github` 10 回を超えたら断り、積まない。`asagao hook allow-local-only` は `gh:` の id への書き込みと `send_to_github` を許可しない。
根拠: 実装で書く (design.md 9 章)

#### Scenario: キャッシュに無い Item
- **WHEN** MCP の `update_task` に、キャッシュに無い `gh:PVTI_…` と `custom_fields` を渡す
- **THEN** 断り、outbox に何も積まず、偽の GitHub に何も届かない

#### Scenario: 61 回目のフィールドの変更
- **WHEN** 1 つの MCP サーバーで 1 時間に 61 回 GitHub の Item の `update_task` を呼ぶ
- **THEN** 61 回目は「1 時間に GitHub に書ける回数を超えました」で断り、積まない

#### Scenario: フックが GitHub への書き込みを許可しない
- **WHEN** `asagao hook allow-local-only` に `update_task` の `gid: "gh:PVTI_…"` の入力を渡す
- **THEN** 何も出力しない (許可しない)

### Requirement: ローカルの送る記録を item_links に移す
移行 31 は、ローカルのタスク・コメント・プロジェクトの送る記録の列を、置き場所の設計 1 章の判定の順で `item_links` の `sent` の行に移し、列を消す (MUST)。移したあとも、Asana に上げる流れの出力は今と同じで、送れたか分からないタスクや送ったプロジェクトを消して戻しても二重に送れない。
根拠: 実装で書く (design.md 1 章、place-providers の design.md 1 章)

#### Scenario: returned と maybe が両方入ったタスク
- **WHEN** `returned_at` と `maybe_in_asana_since` の両方が入ったローカルのタスクがある store.db を開く
- **THEN** `item_links` に `maybe` の行ができ、そのタスクは Asana に上げられない (照合を待つ)

### Requirement: ローカルのタスクを GitHub に送る
asagao は、ローカルのタスクを、書ける Project の下書きか、設定 `repos` のリポジトリの Issue として作って Project に入れ、選んだ Status と期日のフィールドを設定する (MUST)。サブタスクは本文のチェックリストにし、コメントは送らずローカルのメモに残す。同じローカルのタスクを 2 回送っても、GitHub に作るのは 1 つで、2 回目は 1 回目の結果を返す。送ったものの本文の末尾に、行ごとに違う印 `<!-- asagao:send:… -->` を付ける。
根拠: 実装で書く (design.md 8 章)

#### Scenario: 2 回送る
- **WHEN** 同じローカルのタスクを `send_to_github` で 2 回 (どちらも確認札を付けて) 送る
- **THEN** 偽の GitHub に作る mutation は 1 本だけ届き、2 回目は 1 回目と同じ Item の id を返す

#### Scenario: Issue を作ったあと Project に足すのに失敗する
- **WHEN** `createIssue` は成功し、`addProjectV2ItemById` が 502 を返し、そのあと同期する
- **THEN** 偽の GitHub の Issue は 1 つで、2 回目の同期で `addProjectV2ItemById` だけが届き、Item ができる

### Requirement: 送れたか分からない作成は印で照合する
作る操作に応答が来なかったとき、GitHub の送信は、送り直す前に、viewer が作った下書き・Issue のうち本文の末尾に行の印があるものを探し、見つかればそれを送ったものとする (MUST)。探し切ったか (下書きは Project の Item を全部、Issue は GitHub の時刻で最初に送った 2 分前より古い Issue まで) はローカルの時計を使わずに決め、探し切って見つからず最後に送ってから 1 分たっていれば送り直し、探し切れなければ送り直さずに次の回に続ける。2 つ以上見つかったときはいちばん古いものを採り、`warnings` に出す。利用者に聞かない。再送 (`R`・`resolve_outbox` の `retry`) でも、一度送った作る行は照合してから送る。
根拠: 実装で書く (design.md 8 章)

#### Scenario: 作られていた
- **WHEN** 偽の GitHub が下書きを作ったあと応答を返さず、そのあと同期する
- **THEN** 2 回目の同期で照合の読む要求が届き、作る mutation は全部で 1 本、ローカルのタスクは送ったものになる

#### Scenario: ローカルの時計が進んでいる
- **WHEN** ローカルの時計が GitHub より 5 分進んだ状態で、偽の GitHub が Issue を作ったあと応答を返さず、そのあと同期する
- **THEN** 照合で Issue を見つけ、作る mutation は全部で 1 本

#### Scenario: 作られていなかった
- **WHEN** 偽の GitHub が作らずに接続を切り、30 秒後と 90 秒後に同期する
- **THEN** 30 秒後は照合だけで送り直さず、90 秒後に作る mutation を 1 本送り直す

### Requirement: send_to_github は確認札が要る
MCP の `send_to_github` は、`dry_run: true` で送るもの・送らないもの・確認札を返し、本番の呼び出しは、同じ引数で、送る中身が変わっておらず、10 分以内に作った、まだ使っていない札を付けたときだけ送る (MUST)。札はプロセスのメモリにだけ置く。
根拠: 実装で書く (design.md 8 章)

#### Scenario: 札を付けずに送る
- **WHEN** `dry_run` を呼ばずに `send_to_github` を呼ぶ
- **THEN** 「先に dry_run: true で呼び、利用者に見せてから、返った confirm を付けてください」で断り、outbox に何も積まない

#### Scenario: dry_run のあとで中身が変わった
- **WHEN** `dry_run` のあとでローカルのタスクのメモを変え、前の札で `send_to_github` を呼ぶ
- **THEN** 断り、outbox に何も積まない

### Requirement: Issue と PR の Item にコメントを書く
asagao は、設定にある Project の、キャッシュにある Item の中身が Issue か PR のとき、コメントを `place = 'github'` の `github.add_comment` として outbox に積み、`addComment` で送る (MUST)。相手の id はキャッシュから取り、引数では受けない。下書きの Item・キャッシュに無い Item・空の本文・60,000 文字を超える本文・改行とタブのほかの制御文字を含む本文は、積まずに断る。幅の無い文字 (U+200B など) は断らずに除き、dry run・承認の画面・送る本文を同じにする。本文に書かれた asagao の印の始まりは取り除く。コメントの編集と削除はしない。
根拠: Issue #327 (design-327.md)

#### Scenario: Issue にコメントを書く
- **WHEN** TUI で Issue の Item を選び、`c` で文を書いて `enter` を押す
- **THEN** 偽の GitHub に `addComment` が 1 本届き、本文の末尾に行の印が付き、画面には印が出ない

#### Scenario: 下書きに書こうとする
- **WHEN** 下書きの Item で `c` を押す
- **THEN** 書く窓は開かず、下書きにはコメントを書けないと出る

#### Scenario: オフラインで書く
- **WHEN** つながらない状態でコメントを書く
- **THEN** 詳細の会話の末尾に「未送信」と出て、次につながった同期で 1 本届く

### Requirement: 送れたか分からないコメントは印で照合する
`addComment` に応答が来なかったとき、asagao は、送り直す前に、相手のコメントを更新の新しい順に読み、viewer が書いて本文の末尾に行の印があるものを探し、見つかれば送ったものとする (MUST)。最後まで読むか、更新が「GitHub の時刻で最初に送った 2 分前」より古いコメントに届いたら探し切ったとし、最後に送ってから 1 分たったあとに頭から探し切ったときだけ送り直す。探し切れなければ送り直さず、次の回に続ける。同じ相手への後ろのコメントは、その間は送らない。
何回かに分けて最後まで読んでも見つからず、そのあいだに見たコメントが 1 回の送信で読める数 (450 件) を超えていたら、無いとは言い切れないので、自動では送り直さず (MUST NOT)、行を「失敗」にし、届いたか確かめられなかったことを理由として残す (MUST)。承認付きの行なら、その承認も同じ理由で失敗にする。利用者が再送を選んだときも、頭から探してから決める。
根拠: Issue #327 (design-327.md 4 章)、Issue #415

#### Scenario: 書かれていた
- **WHEN** 偽の GitHub がコメントを作ったあと応答を返さず、そのあと同期する
- **THEN** `addComment` は全部で 1 本で、outbox の行が消える

#### Scenario: ほかの人が印を写した
- **WHEN** 応答が来なかったあと、ほかの人が同じ印で終わるコメントを書いている
- **THEN** それを送ったものとせず、探し切ってから送り直す

#### Scenario: そのあとのコメントが多すぎる
- **WHEN** 応答が来ず、作られてもいなかったコメントのあとに、同じ Issue にほかの人のコメントが 700 件あり、同期を続ける
- **THEN** 最後まで読んだ回でその行が「失敗」になり、届いたか確かめられなかったと出る。`addComment` は全部で 1 本で、そのあとの同期では探さない

#### Scenario: 2 つのコメントで読む数を分け合う
- **WHEN** 応答が来なかったコメントが 2 つの Issue に 1 つずつあり、どちらもそのあとのコメントが 300 件で、続けて同期する
- **THEN** 「失敗」にはならず、それぞれを頭から探し切った回に 1 本ずつ送り直す

#### Scenario: 探すのが途中で切れ続ける
- **WHEN** そのあとのコメントが 300 件で、ほかの行に読む数を取られて、頭から探し直しても 2 回続けて途中で切れる
- **THEN** 見た数を足して 450 件を超えるので、2 回目に最後まで読んだところで「失敗」にし、送り直さない

### Requirement: 断られたコメントはほかの送信を止めない
GitHub がコメントを断ったとき (会話のロック・権限・トークンの scope の不足・相手が無い) は、asagao はその行だけを「失敗」にして理由を残し、ほかの GitHub の変更は送り続ける (MUST)。Project を書けないものにも、Item を消えたものにもしない。
根拠: Issue #327 (design-327.md 4 章)

#### Scenario: コメントの権限だけが無い
- **WHEN** Project は書けてリポジトリには書けないトークンで、コメントとフィールドの変更を積んで同期する
- **THEN** コメントは要る権限を添えて「失敗」になり、フィールドの変更は届く

### Requirement: エージェントの GitHub のコメントの守り
MCP と CLI からの GitHub のコメントは、設定 `[github] repos` のリポジトリの Issue と PR にだけ書け、10 分以内に同じ相手と本文で dry run をしていて、それをまだ使っていないときだけ積む (MUST)。MCP は dry run が返した確認札で、CLI は記録した dry run で確かめる。エージェントが書いたものには署名の 1 行を付け、その署名が GitHub で隠れる本文 (閉じていないコードの囲みやタグ、HTML のコメントなど) は断る。1 つの MCP サーバーで 1 時間に 10 回を超えたら断る。`approval = "required"` なら承認を待ち、承認の画面には行き先と本文の全部を出し、人が書き換えられるのは本文だけにする。`asagao hook allow-local-only` は許可しない。
根拠: Issue #327 (design-327.md 5 章)

#### Scenario: 設定に無いリポジトリ
- **WHEN** Project に入っている、`[github] repos` に無いリポジトリの Issue の Item に、MCP の `add_comment` を呼ぶ
- **THEN** 断り、outbox に何も積まない

#### Scenario: 署名を隠す
- **WHEN** MCP の `add_comment` の本文の最後の行が `<!--` で終わる
- **THEN** 断り、outbox に何も積まない

#### Scenario: 札を付けない
- **WHEN** `dry_run` を呼ばずに `gh:PVTI_…` へ `add_comment` を呼ぶ
- **THEN** 断り、outbox に何も積まない

#### Scenario: 承認で本文を書き換える
- **WHEN** 承認待ちの GitHub のコメントの本文を人が書き換えて承認する
- **THEN** 書き換えた本文の末尾に印が付いて、積んだときの Issue に 1 本届く

### Requirement: 止まった承認の返事の無い変更は承認待ちのまま残す
フィールドの変更を送っている間に、その変更の承認が止まったとき、GitHub に届いたものは送ったと記録し、要求に返事が無いものは `awaiting_approval` のまま `verify` を付けなければならない (MUST)。`pending` には戻さない。送り始める前に承認が止まった変更は、送ってはならない (MUST NOT)。
根拠: Issue #387 (design-state.md 2.3)

#### Scenario: 一緒に送った 1 つだけが断られる
- **WHEN** 同じ承認のフィールドの変更 2 つを一緒に送り、1 つ目が断られ、2 つ目が成功する
- **THEN** 承認は失敗になり、2 つ目は承認し直しても送られない

#### Scenario: 承認が止まったあとに返事が無い
- **WHEN** 変更の要求を送っている途中で、別の操作がその承認を止め、要求には返事が無い
- **THEN** その変更は承認待ちで残り、承認し直すと GitHub の今の値を読んでから決める

#### Scenario: まとめて送る準備の間に承認が止まる
- **WHEN** 一緒に送る変更のうち、前に断られたプロジェクトの変更が失敗になり、同じ承認が止まる
- **THEN** 同じ承認のほかの変更は GitHub に送られない

### Requirement: 送る直前に変わった GitHub の行は送らない
GitHub の送信は、読んで確かめた行を「送信中」にするときに、その行がまだ `pending` で、確かめたときと同じ変更のままかを同じトランザクションで見る (MUST)。変わっていれば送らず (MUST NOT)、GitHub に同じ値があったとして済ませることもせず、行を今の中身のまま残し、次の送信で頭から確かめ直す。コメントなら、同じ相手への後ろのコメントもその回は送らない。
根拠: Issue #385、Issue #415

#### Scenario: 待っている間に値を変える
- **WHEN** Status を Done にした行を送る前の 1 秒の間に、別のプロセスが同じ Item の Status を In Progress に変える
- **THEN** Done は偽の GitHub に届かず、行は In Progress で残り、次の送信で In Progress が届く

### Requirement: 確認で見せたものだけを GitHub に送る
TUI でローカルのタスクを GitHub に送るとき、確認を作るために読んだ中身と同じかを、送信を積むのと同じトランザクションの中で比べる (MUST)。違えば何も積まず (MUST NOT)、確認を今の中身で出し直して、変わったことを知らせる。比べ方は、エージェントの確認札と同じにする。札は送らずに残すコメントも含むので、コメントが増えたときも確認を出し直す。
根拠: 確認で見せていないものが GitHub に出ないようにするため

#### Scenario: 確認のあとに名前が変わる
- **WHEN** 送る確認を開いているあいだに AI がそのタスクの名前を変え、利用者が「送る」を選ぶ
- **THEN** outbox には何も積まれず、確認が新しい名前で出直す

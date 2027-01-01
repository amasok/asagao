# write-approval Specification

## Purpose

エージェント (CLI と MCP) の書き込みを outbox に承認待ちとして積み、人が TUI (と web の passkey) で中身を見て承認したものだけを Asana と GitHub に送るための基準。承認の内容は指紋とホストだけが持つ鍵 (`approval.key`) の HMAC 署名で守り、送る直前に確かめ直す。読む道 (`approval list`・`list_approvals`) は承認も却下もできない (Issue #246)。エージェントがいくつかの書き込みを理由とともに 1 つの承認待ちにまとめること (`write_batch`・`batch run`) と、人が承認する前に TUI と web で中身を書き換える・外す・足すこと (書き手と AI の値を残し、指紋が変わって承認し直す) もここで決める (Issue #294)。外す・捨てるときは、その行だけが作るもの (タスク・セクション・選択肢など) を指す行も数えて、確かめに出す (Issue #422)。承認待ちの一括への書き込みの追記 (Issue #337) と、`list_approvals` で各承認待ちが何を変えるかを返すこと・要約で項目を先に並べること (Issue #338) も含む。TUI の承認待ちの画面 (上の一覧と下の中身、違う所の色と色の無い端末での印、差分を計算する手間の上限) もここで決める (Issue #290)。承認待ち・返事待ち・AI が待っているもの・未送信を 4 つのタブの 1 つの画面にまとめて同じキーで決めること、未送信を捨てる・上書きする前に確かめること、値を直して送ること (Issue #326) も含む。送る・捨てるキーの字と、押したままの守りは tui-keys が扱う。承認待ちに付けるレーン (エージェントが名乗る、確かめていない絞りの目印。指紋・署名・承認の可否には入れない) もここで決める (Issue #303)。レーンは承認が要るかどうかによらずローカルの動きの行にも残り、承認の結果の行は承認待ちのレーンを持つ (Issue #315、行の決まりは local-tasks)。

## Requirements

### Requirement: 承認の方針を決める
設定 `[write] approval` は `off` (既定) か `required` を取り、asagao は CLI と MCP の書き込みのたびに読み直す (MUST)。設定ファイルが読めない・値が誤り・他人が書けるときは `required` として動く。`asagao mcp --require-approval`、CLI の全体のフラグ `--require-approval`、環境変数 `ASAGAO_REQUIRE_APPROVAL` (`0`・`false`・`no`・`off`・空以外) は、その呼び出しを設定によらず `required` にし、どれもほかの道のオンを切れない。TUI と `asagao web` の書き込みには効かない。
根拠: 実装で書く (agent-write-approval の design.md 2 章、cli-require-approval の design.md 2 章)

#### Scenario: 他人が書ける設定ファイル
- **WHEN** 設定ファイルが `approval = "off"` で、グループに書き込みの権限がある状態で MCP の `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、偽 Asana に何も届かない

#### Scenario: 読めない設定
- **WHEN** 設定ファイルが TOML として誤りの状態で MCP の `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、偽 Asana に何も届かない

#### Scenario: 読めない設定のコメント
- **WHEN** 設定ファイルが TOML として誤りの状態で `add_comment` を呼ぶ
- **THEN** `require_confirm` も必須として働くので、承認待ちに積まれる前に「confirm is required」で断られ、何も積まれず送られない

#### Scenario: 既定
- **WHEN** 設定も引数も環境変数も無い状態で `update_task` を呼ぶ
- **THEN** 今までどおり送られる

### Requirement: エージェントと CLI の書き込みを承認待ちに積む
`required` のとき、MCP と CLI (書き手の名乗りによらない) の Asana と GitHub への書き込みは、outbox に `awaiting_approval` の状態で積み、1 回の呼び出しを 1 つの承認 (`apv_` で始まる ID) にまとめる (MUST)。push・sync・書いた直後の送りは、承認されていない行を送らない。ローカルだけのデータ (`desk:`) は今のまま。承認待ちの行と、人の未送信の行・ほかの承認の行は畳み込まない。入口が方針を決めていない書き込みを store は断る。outbox を通らずに直に書く道 (`asagao api` の書き込み、プロジェクトの作成・アーカイブ・メンバー・テンプレートからの作成・複製) は断る。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 欄・完了・期日・コメント
- **WHEN** `required` で、MCP の `update_task` に `custom_fields`・`completed`・`due_on` のどれかを渡すか、`add_comment` を呼び、続けて `sync` を呼ぶ
- **THEN** 偽 Asana に書き込みの要求は届かず、応答は `sent: false`・`awaiting_approval: true`・`approval_id`・`fingerprint` (12 桁) を持つ

#### Scenario: 名乗らない CLI
- **WHEN** `required` で、`cli:agent` を名乗らない CLI の `task done` を実行する
- **THEN** 承認待ちに積まれ、送られない

#### Scenario: 札では飛ばせない
- **WHEN** `required` かつ `require_confirm` で、`dry_run` の札を付けて `add_comment` を呼ぶ
- **THEN** 承認待ちに積まれ、送られない

#### Scenario: 人の未送信の行に混ぜない
- **WHEN** TUI で期日を変えて送る前に、`required` の MCP が同じタスクの名前を変える
- **THEN** outbox は 2 行に分かれ、push は TUI の行だけを送る

#### Scenario: outbox の道具で送らせない
- **WHEN** `required` で、承認待ちの行か人の未送信の行に `resolve_outbox` の `retry`・`keep_local`・`discard` を呼ぶ
- **THEN** 断り、行は変わらない

#### Scenario: 人の未送信の行を打ち消さない
- **WHEN** TUI でタグ T を足して送る前に、`required` の MCP の `update_task` で `remove_tags: [T]` を渡す
- **THEN** 人の `add_tag` の行は残り、`remove_tag` の行が承認待ちに積まれる

#### Scenario: 人が作った未送信のものを消さない
- **WHEN** TUI で作って送っていないタスクかコメントを、`required` の MCP の `delete_task`・`delete_comment` で消そうとする
- **THEN** 断り、人の作成の行は残る

#### Scenario: 呼び出しの途中の承認は承認できない
- **WHEN** 1 回の呼び出しが 2 つのトランザクションで積む途中で、TUI がその承認を承認しようとする
- **THEN** 封をしていない承認は一覧の承認の対象に出ず、呼び出しが終わってから承認できる

#### Scenario: 直に書く道
- **WHEN** `required` で `asagao api -X PUT /tasks/1 -f name=x` を実行するか、MCP の `create_project` で Asana にプロジェクトを作る
- **THEN** 断り、偽 Asana に要求が届かない

#### Scenario: off では今のまま
- **WHEN** `approval = "off"` で、今の `update_task`・`add_comment`・CLI の書き込みのテストを回す
- **THEN** すべて今のまま通る

### Requirement: TUI で承認し、署名して送る
承認は TUI の承認待ちの画面からだけ行い、画面には書き手・タスク名と gid・欄ごとの before (開いたときに Asana から読み直した値) と after・コメントの全文を出す (MUST)。承認は、画面に出した中身の指紋 (操作の種類・対象・before・after・本文・アカウントを正規化した JSON の SHA-256) と、`approved_by` (`user:tui`)・時刻を記録し、`$XDG_CONFIG_HOME/asagao/approval.key` (32 バイト、0600、シンボリックリンク不可、自分の持ち物、最初の承認で作る) の HMAC-SHA256 で行ごとに署名し、その場で送る。画面を開いた後に中身が変わった承認は承認しない。捨てると行を消してキャッシュを元に戻す。MCP と CLI には承認・却下・捨てる道具とコマンドを置かない。
根拠: 実装で書く (design.md 4 章・6 章、design-tui.md)

#### Scenario: 承認すると 1 回だけ送る
- **WHEN** `update_task` の承認待ちを TUI で承認する
- **THEN** 偽 Asana に 1 回だけ送られ、承認は `done` になり、読み直した値が記録される

#### Scenario: エージェントには承認の道具が無い
- **WHEN** `required` の MCP の `tools/list` と、CLI のコマンドの一覧を見る
- **THEN** 承認・却下・承認待ちを捨てる道具とコマンドが無い

#### Scenario: 鍵の置き場所が正しくない
- **WHEN** `approval.key` がシンボリックリンクか、0644 のときに承認する
- **THEN** 承認できず、わけを出し、何も送らない

### Requirement: 送る直前に確かめ、送った後に読み直す
承認の行を送る直前に、asagao は署名・承認の写しと今の行・承認のすべての行から作り直した指紋・取り消しの一覧・Asana の今の値 (承認した before と同じか) を確かめ、1 つでも合わなければ送らずに承認を `held` (理由つき) にする (MUST)。送った後に読み直して after と比べ、違えば `done` に `mismatch: true` と読み直した値を付け、再送しない。`done`・`discarded` の承認の ID は鍵の隣の取り消しの一覧に書き、ストアの状態を書き戻しても送らない。
根拠: 実装で書く (design-send.md 1 章、design.md 6 章)

#### Scenario: 署名の無い承認
- **WHEN** ストアに直接、`approval_id` を持つ `pending` の行を、署名なしか違う鍵の署名で足して push する
- **THEN** 送られず、その承認は `held` になる

#### Scenario: 承認の後に Asana の値が変わった
- **WHEN** 期日の変更を承認した後、送る前に偽 Asana の期日を別の値にする
- **THEN** 送られず `held` になり、理由に期日が変わったことが出る

#### Scenario: 読み直した値が違う
- **WHEN** 承認して送った後、偽 Asana が after と違う値を返す
- **THEN** 承認は `done` で `mismatch: true` と読み直した値を持ち、再送しない

#### Scenario: 済んだ承認を送り直させる
- **WHEN** `done` の承認の行を、同じ署名のままストアに書き戻して push する
- **THEN** 取り消しの一覧にあるので送られず `held` になる

### Requirement: 承認の記録を読む
`asagao approval list [--all] [--json]`・`asagao approval show <id> [--json]` と MCP の `list_approvals`・`get_approval` は、何も書かず、Asana と鍵を読まずに承認の記録を返す (MUST)。一覧の 1 件は `tool`・`scope`・`id`・`kind`・`summary`・`fingerprint`・`created_by`・`created_at`・`state`・`target_gids`・`changes` (と、`held`・`failed` の `reason`) を持ち、`web_path` は asagao web があるときだけ出す。`recorded.signature_checked` はいつも `false`。MCP の 2 つの道具は `--read-only` でも出す。
根拠: 実装で書く (design-read.md)、Issue #338

#### Scenario: 一覧の形
- **WHEN** 承認待ちが 1 件ある状態で `asagao approval list --json` を実行する
- **THEN** `schema_version: 1` と、上の鍵を持つ 1 件が返り、`web_path` は無い

#### Scenario: 読むだけの MCP
- **WHEN** `asagao mcp --read-only` で `list_approvals` を呼ぶ
- **THEN** 承認待ちの一覧が返る

#### Scenario: 署名を確かめたと言わない
- **WHEN** 承認済みの承認を `get_approval` で読む
- **THEN** `recorded.signature_checked` は `false`

### Requirement: CLI の呼び出しを必ず承認待ちにする
CLI は全体のフラグ `--require-approval` と環境変数 `ASAGAO_REQUIRE_APPROVAL` を受け付け、どちらかがオンの呼び出しを、設定が `required` のときと同じに扱う (MUST): Asana と GitHub への書き込みは承認待ちに積み、直に書く道と `outbox resolve|retry|discard` は断り、変える値の無い書き込みは積まずに通常の結果を返す。`--require-approval=false` や `ASAGAO_REQUIRE_APPROVAL=0` は設定の `required` を切らない。環境変数の誤った値はオンとして扱い、標準エラーに 1 行出す。
根拠: 実装で書く (design.md 2.1・3 章)

#### Scenario: フラグで積む
- **WHEN** `approval = "off"` で `asagao task complete <gid> --require-approval --json` を実行する
- **THEN** 偽 Asana に書き込みの要求は届かず、JSON に `awaiting_approval: true` と `approval_id` が出る

#### Scenario: 環境変数で積む
- **WHEN** `approval = "off"` で `ASAGAO_REQUIRE_APPROVAL=1` を置き、`asagao comment add <gid> 進めました` を実行する
- **THEN** 承認待ちに積まれ、偽 Asana に何も届かない

#### Scenario: 切れない
- **WHEN** `approval = "required"` で `ASAGAO_REQUIRE_APPROVAL=0` を置き、`asagao task complete <gid> --require-approval=false` を実行する
- **THEN** 承認待ちに積まれる

#### Scenario: 誤った値
- **WHEN** `approval = "off"` で `ASAGAO_REQUIRE_APPROVAL=maybe` を置き、`asagao task complete <gid>` を実行する
- **THEN** 標準エラーにオンとして扱う旨の 1 行が出て、承認待ちに積まれる

#### Scenario: 変える値の無い書き込み
- **WHEN** 完了済みのタスクに `asagao task complete <gid> --require-approval --json` を実行する
- **THEN** `awaiting_approval` は出ず、承認の行も outbox の行も増えない

#### Scenario: 直に書く道
- **WHEN** `approval = "off"` で `asagao api -X PUT /tasks/1 -f name=x --require-approval` を実行する
- **THEN** 断り、偽 Asana に要求が届かない

#### Scenario: dry run
- **WHEN** `asagao task complete <gid> --require-approval --dry-run` を実行する
- **THEN** 積む予定を表示し、本物の store に承認の行も outbox の行も増えない

### Requirement: フラグと環境変数が効く入口
`asagao mcp` は全体のフラグ `--require-approval` か環境変数 `ASAGAO_REQUIRE_APPROVAL` で、`--require-approval` を付けたのと同じになる (MUST)。TUI と `asagao web` にフラグを付けたら断る。環境変数では断らず、TUI と web の書き込みにも効かせない。オンの CLI (と、環境変数がオンの TUI) が `task ask` で動かす子のエージェントのコマンドには `ASAGAO_REQUIRE_APPROVAL=1` を渡す (`[agent] exchange_dir` は子を起こさないので除く)。git のフックが動かす CLI には、エージェントのフラグは届かない。
根拠: 実装で書く (design.md 2.2〜2.4)

#### Scenario: MCP の書き方
- **WHEN** `asagao mcp --require-approval`、`asagao --require-approval mcp`、`ASAGAO_REQUIRE_APPROVAL=1 asagao mcp` のどれかで起動して `update_task` を呼ぶ
- **THEN** どれも承認待ちに積まれる

#### Scenario: TUI に付ける
- **WHEN** `asagao --require-approval` で TUI を起動する
- **THEN** 起動せずに断り、終了コード 1 で終わる。`ASAGAO_REQUIRE_APPROVAL=1` だけなら TUI は起動する

#### Scenario: task ask の子
- **WHEN** `asagao task ask <gid> 質問 --require-approval` で設定のエージェントを動かす
- **THEN** 子の環境に `ASAGAO_REQUIRE_APPROVAL=1` が 1 つだけあり、ほかの `ASAGAO_` の変数は無い

#### Scenario: TUI の task ask の子
- **WHEN** `ASAGAO_REQUIRE_APPROVAL=1` の環境で TUI を起動し、タスクについて設定のエージェントのコマンドに質問する
- **THEN** TUI の書き込みは今のまま送られ、子の環境には `ASAGAO_REQUIRE_APPROVAL=1` がある

### Requirement: TUI の承認待ちを一覧と変更の中身に分ける
TUI の `!` の承認待ちのタブは、端末の高さが 20 行以上なら、上に承認待ちの一覧、下に選んでいる件の「変更の中身」を出さなければならない (MUST)。上の一覧は、高さ 40 行以上で 5 件、30〜39 行で 3 件を 1 件 2 行 (要約と、書き手・時刻) で、20〜29 行で 3 件を 1 件 1 行で出し、残りの高さを下に回す。件が少なければ上を縮める。20 行未満では分けず、一覧だけを出す。下の中身は全画面と同じく `Prepare` で前の値を読み直したもので、全画面と同じ行 (書き手・タスク名と gid・Asana での名前・警告・欄ごとの前と後・指紋) を省かずに出し、カーソルが 150 ミリ秒止まってから読み、同時に読むのは 1 件だけとし、読んだ結果は件ごとに覚える。`j`/`k` は上の一覧を動き、下の中身は `ctrl+d`/`ctrl+u` で送り、`enter` は読んだ中身のまま全画面で開く。
根拠: 実装で書く (design-1.md 1〜3 章)、Issue #326 (板 6-1)

#### Scenario: 高さ 32 の端末
- **WHEN** 高さ 32 の端末で、承認待ちが 4 件あるときに `!` を開く
- **THEN** 上に 3 件が 2 行ずつ出て、下にカーソルの件の変更の中身が出る

#### Scenario: 高さ 24 の端末
- **WHEN** 高さ 24 の端末で同じ画面を開く
- **THEN** 上の件は 1 件 1 行になり、下に変更の中身が出る

#### Scenario: 高さ 18 の端末
- **WHEN** 高さ 18 の端末で同じ画面を開く
- **THEN** 下の中身は出ず、`enter` で全画面の中身が開く

#### Scenario: j を押し続ける
- **WHEN** 承認待ちが 10 件あるときに `j` を 9 回すばやく押す
- **THEN** 前の値を読むのは、最後に止まった件の 1 回だけ (と、開いたときの 1 件目) になる

#### Scenario: 下の中身も全画面と同じ行
- **WHEN** 高さ 24 の端末で、ほかの承認待ちがエージェントの名前の変更を待っているタスクの期日の変更を開く
- **THEN** 下の中身に書き手・Asana での名前と gid・指紋の行が出て (送れば見える)、エージェントが付けた名前は出ない

#### Scenario: 下の中身を送る
- **WHEN** 中身が下の枠に入りきらない件で `ctrl+d` を押す
- **THEN** 下の中身が送られ、上の一覧のカーソルは動かない

#### Scenario: J で下を送る
- **WHEN** 前に下を送るキーだった `J` を押す
- **THEN** 下の中身も上の一覧も動かず、`ctrl+d` に変わったと出る

### Requirement: 下に出した中身のまま承認する
TUI は承認待ちの一覧で `V` で印を付けた件が無いときに `y` を押すと、カーソルの件を、下に出している中身 (`Prepare` で読んだもの) の指紋で承認しなければならない (MUST)。カーソルは件の ID で追い、利用者がキーで選んで下に中身を描いた件だけを `y` で承認する。下の中身が読めていない (読み込み中・エラー) とき、承認待ちの読み直しでカーソルの件がキー以外で替わったとき、読んでから 5 分より古いときは承認せず、わけを下の行に出す (古いときは読み直す)。`V` で印を付けた件があるときは、今と同じく 1 件ずつ全画面を開いて承認する。承認は全画面の `y` と同じ `Approvals.Approve` を通り、中身が変わっていれば承認せず、下の中身を読み直す。
根拠: 実装で書く (design-1.md 3.3、design.md 5 章「決めること」1)、Issue #455

#### Scenario: 下の中身で承認
- **WHEN** 下に中身が出ている件で `y` を押す
- **THEN** その件が承認されて 1 回だけ送られ、全画面は開かない

#### Scenario: 読み込み中の a
- **WHEN** 下の中身を読んでいる間に `y` を押す
- **THEN** 承認されず、下の行に「中身を読んでから承認します」が出る

#### Scenario: 件がずれた後の a
- **WHEN** カーソルの件が web で承認されて一覧から消え、カーソルが隣の件に替わった直後に `y` を押す
- **THEN** 承認されず、下の行に「中身を確かめてから承認します」が出る

#### Scenario: 開いた後に中身が変わった
- **WHEN** 下に中身を出した後に、エージェントが同じ承認待ちの中身を変え、`y` を押す
- **THEN** 承認されず、下の中身が読み直される

### Requirement: 変更の中身で変わった文字を色分けする
TUI の承認待ちの変更の中身 (下の枠と全画面) は、欄ごとに前と後を出し、短い欄は「前 → 後」の 1 行で変わった文字 (書記素) に濃い赤・緑の背景を、長い欄 (改行を含むか 1 行に入らない) は行の差分 (`- ` の行に薄い赤、`+ ` の行に薄い緑の背景、その中の変わった文字に濃い背景) を付けなければならない (MUST)。変わらない行も省かない。差分は Myers の差分で取り、近い編集はまとめ、変わった割合が 6 割を超える値は文字で色分けせず行ごとにする。文字の差分は 1 つの値が 2,000 書記素か編集 256 を超えたら行ごとにし、行の差分は 5,000 行・256 KiB か編集 512 を超えたら前を全部消す行・後を全部足す行にして、そのことを出す。差分は termsafe と `visible` を通した後の文字で取る。色の無い端末では、行の頭の `-`・`+` と、変わった文字を囲む `[-…-]`・`{+…+}` で示し、値にその印の文字の並びが含まれるときは囲みを付けない。
根拠: 実装で書く (design-diff.md 4 章)

#### Scenario: 名前の変更
- **WHEN** 名前を「ボタンの文言を直す」から「ログイン画面の文言を直す」に変える承認待ちを開く
- **THEN** `名前  ボタンの文言を直す → ログイン画面の文言を直す` の 1 行が出て、「ボタン」と「ログイン画面」にだけ濃い背景が付く

#### Scenario: 説明の 1 行を直す
- **WHEN** 3 行の説明の 2 行目を直す承認待ちを開く
- **THEN** 1 行目と 3 行目は薄い字で、2 行目の前が `- `、後が `+ ` で出て、その中の変わった文字に濃い背景が付く

#### Scenario: 大きすぎる差分
- **WHEN** 5,001 行の説明を全部書き換える承認待ちを開く
- **THEN** 画面は止まらず、前の行が全部 `- `、後の行が全部 `+ ` で出て、差分が大きいため前と後をそのまま出すことが出る

#### Scenario: 色の無い端末
- **WHEN** `NO_COLOR=1` で名前の変更の承認待ちを開く
- **THEN** `名前  [-ボタン-]の文言を直す → {+ログイン画面+}の文言を直す` が出る

#### Scenario: 印をまねた値
- **WHEN** `NO_COLOR=1` で、後の値に `{+` を含む名前の変更を開く
- **THEN** 囲みは付かず、値はそのまま出る

#### Scenario: 制御文字
- **WHEN** 後の値に `U+202E` と ESC を含む名前の変更を開く
- **THEN** それらは今の画面と同じく `visible` の決まり (取り除くか `⟨U+202E⟩` のような見える文字にする) で出て、差分の色分けもその後の文字で行われ、端末に制御文字は届かない

### Requirement: 承認の中身を人が読める形で、送るものを省かずに出す
TUI と web の承認の中身は、説明の `html_notes` を Markdown にして「説明」として 1 回だけ出さなければならない (MUST)。平文の `notes` を省いてよいのは、出している Markdown から書き直した HTML と平文が、どちらも元と一字一句同じときだけで、違えば両方を出す。Markdown が HTML の全部を表せないときは、送る HTML もそのまま出す。説明と本文のリンクの行き先とメンションの相手は別の行に出し、相手には番号を添える。本文のメンションは、キャッシュの利用者の名前があり、ほかと紛れなければ `@名前`、そうでなければ番号で出す。プロジェクト・セクション・親などは `名前 (番号)` で出す。知らない欄はキーと値をそのまま出し、省くのは asagao が付けた仮の番号だけにする。`approval show` の文の出力も、説明と本文を同じ条件で出す (`--json` は変えない)。
根拠: 実装で書く (承認の画面に出すものと送るものを違えない)

#### Scenario: 同じ内容の説明
- **WHEN** 平文と、それと同じ内容の HTML を持つ説明の変更を開く
- **THEN** 「説明」の差分が 1 つだけ出て、変更の数も一覧と同じ 1 か所になる

#### Scenario: HTML が平文と違う
- **WHEN** 平文が「寝室用」、HTML が「全部消してよい」の説明の変更を開く
- **THEN** 両方が出て、HTML の側に「説明 (書式付き。送るのはこちら)」と付く

#### Scenario: HTML だけにあるリンク
- **WHEN** 平文に無いリンクが HTML にある説明の変更を開く
- **THEN** リンクの文字と行き先が「リンク」の行に出る

#### Scenario: Markdown に出ない HTML
- **WHEN** コメントの HTML が、Markdown に出ない属性やタグを持つ
- **THEN** 本文の下に送る HTML がそのまま出て、リンクやメンションが「（なし）」とは出ない

#### Scenario: 別の人に見えるメンション
- **WHEN** 「山」へのメンションのすぐ後に「田太郎」と続くコメントの承認を開く
- **THEN** 本文は番号付きで出て、「@山田太郎」とは出ない

#### Scenario: 同じ名前の 2 人へのメンション
- **WHEN** 同じ名前の 2 人にメンションするコメントの承認を開く
- **THEN** 本文には番号が出て、「メンション」の行に 2 人の名前と番号が出る

### Requirement: 複数の書き込みを 1 つの承認依頼にまとめる
MCP の `write_batch` と CLI の `asagao batch run` は、1 回の呼び出しで 1〜50 件の書き込み (`create_task`・`update_task`・`move_task`・`set_parent`・`add_comment`) を受け、承認が要るときは、その全部を 1 つの承認に積まなければならない (MUST)。`create_task` に付けた `ref` は、あとの件の対象・親・並びの位置に `$<ref>` で指せる。MCP の `--read-only` では出さない。
根拠: Issue #294 (design.md 1 章、design-batch.md 1〜2 章)

#### Scenario: マイルストーンとその下のタスク
- **WHEN** `required` で、`write_batch` にマイルストーンを作る件 (`ref: "m1"`)、2 つのタスクの親を `$m1` にする件、期日を変える件、コメントを足す件を渡す
- **THEN** 承認が 1 つ積まれ、答えは `awaiting_approval: true` と、5 件それぞれの gid (作る件は `local:` の仮の gid) と入った行の番号 `seqs` を持ち、偽 Asana に何も届かない

#### Scenario: MCP と CLI で同じ
- **WHEN** 同じ JSON を `write_batch` と `asagao batch run --file -` に渡す
- **THEN** どちらも同じ行・同じ対象の承認が 1 つ積まれる

### Requirement: まとめの件に外せない組を付ける
`write_batch` と `asagao batch run` の各件は、任意の `group` (1〜64 文字の英数字と `-`・`_`・`.`) を持てなければならない (MUST)。ほかの文字の組は断り、何も書かない。組は 1 つのまとめの中だけで意味を持ち、承認の行ごとに保存し、承認の画面 (TUI・web・`approval show`) では組のある行に組の名前を出す。人が承認の前に 1 行を外すとき、同じ組の行もすべて一緒に外し (その行を指す行と合わせた範囲)、戻すときも組ごと戻す。
根拠: Issue #294 (design-batch.md 2.3、design-edit.md 3.2)

#### Scenario: 組の名前を出す
- **WHEN** マイルストーンを作る件と、その下に入れる 2 件に `group: "v1"` を付けて `write_batch` を呼ぶ
- **THEN** 承認待ちの画面と `approval show` の 3 つの行に「組 v1」が出て、`get_approval` のその行の `groups` は `["v1"]`

#### Scenario: 正しくない組の名前
- **WHEN** `group` に空白や制御文字を含む名前、または 65 文字の名前を渡す
- **THEN** 何件目かを言って断り、outbox も承認も変わらない

#### Scenario: 組ごと外す
- **WHEN** 組 v1 の 3 行と組の無い 2 行の承認で、組 v1 の 1 行を `x` で外す
- **THEN** 組 v1 の 3 行 (と、それを指す行) を外すかを聞き、`y` で外れ、`u` で組ごと戻る

### Requirement: まとめの件と承認の行を結ぶ
まとめの答えは、件 (渡した書き込み、番号 `n`) ごとに、その件が入った承認の行の番号 `seqs` を、前の件の行にまとまったときは `folded_into` を載せなければならない (MUST)。`get_approval`・`approval show --json` の行には、その行を作った件の番号 `input_n` を載せる。
根拠: Issue #294 (design-batch.md 2.1)

#### Scenario: 1 件が複数の行になる
- **WHEN** タグを足し、カスタムフィールドを変える `update_task` の 1 件をまとめで渡す
- **THEN** 答えのその件の `seqs` に 2 つ以上の番号が並び、`get_approval` のそれらの行の `input_n` はその件の番号

### Requirement: write_batch は書き込みの許可に従う
MCP の `--allow-write` で起動したとき、`write_batch` は名前で許したときだけ出し、中の各件をその `op` の道具を呼んだときと同じ許可の確かめで前もって見て、許されない件があれば何件目かを答えて何も書いてはならない (MUST NOT)。`custom_fields` の欄と `append_custom_fields` の欄は別々に確かめ、書くときは確かめた欄の gid に書く。`--pull-only` では隠さない。
根拠: Issue #294 (design-batch.md 2.1)、追記は Issue #337 (agent-info の design.md 2.3)

#### Scenario: 許していない道具
- **WHEN** `--allow-write update_task` で起動した MCP の `tools/list` を見る
- **THEN** `write_batch` は無い

#### Scenario: 許していない欄
- **WHEN** `--allow-write write_batch,update_task` (カスタムフィールドは許していない) で、2 件目が `custom_fields` を持つまとめを渡す
- **THEN** 2 件目が許されていないと答え、承認も outbox の行も増えない

#### Scenario: 追記だけを許す
- **WHEN** `--allow-write write_batch --allow-write 'update_task:append_custom_fields=PR'` で、PR への追記の件と、別のタスクの PR を `custom_fields` で置き換える件を渡す
- **THEN** 2 件目が許されていないと答え、1 件目も書かない

### Requirement: まとめは書く前に確かめ、全部か無しかで積む
`write_batch`・`batch run` は、書く前に全部の件を確かめ (全体の大きさ・件数・項目・`ref` の定めと、`ref` ごとの仮の状態で見た件どうしのつながり・日付・キャッシュにある Asana の対象・1 つのワークスペース・名前や本文の上限)、1 つでも誤りなら何も書かずに何件目かを答えなければならない (MUST)。承認が要るときに書く途中で断られたら、その呼び出しが積んだもの (行・キャッシュ・承認の行) を全部取り下げる。
根拠: Issue #294 (design-batch.md 3 章)

#### Scenario: 途中の誤り
- **WHEN** `required` で、3 件目の `due_on` が日付でないまとめを渡す
- **THEN** 3 件目の誤りを答え、承認も outbox の行も増えず、キャッシュは変わらない

#### Scenario: 積む途中で断られる
- **WHEN** `required` で、確かめのあと 4 件目を積むときに断られる
- **THEN** 1〜3 件目の行と承認の行は消え、キャッシュは元に戻り、答えは 4 件目で断られて何も積んでいないことを言う

#### Scenario: ref のつながり
- **WHEN** マイルストーンを作る件 (`ref: "m1"`) のあとに、`$m1` に開始日を付ける件を渡す
- **THEN** 2 件目を断り、何も書かない

#### Scenario: 定めていない ref
- **WHEN** 2 件目で `$m1` を使い、`ref: "m1"` を 3 件目で定めるまとめを渡す
- **THEN** 断り、何も書かない

#### Scenario: 多すぎる
- **WHEN** 51 件のまとめを渡す
- **THEN** 断り、何も書かない

### Requirement: 組み立て中のまとめは承認できない
承認が要るまとめの承認は、全部の件を積み終えるまで組み立て中の印を持ち、その間は封をしてあっても TUI・web で承認できてはならない (MUST NOT)。組み立てを終えるのは、受け取った行が全部残っていると確かめたときだけにする。取り下げは呼び出しの取り消しに関わらず行い、失敗したときやプロセスが落ちたときは組み立て中のまま残し、古くなったら封をせずに取り下げる。理由は承認の行を作るときに一緒に書く。書く前の確かめを通っても書くときに断られうるのは、確かめのあとのキャッシュの変化、store の決まり、親子の輪、ディスクと store のエラーに限る。
根拠: Issue #294 (design-batch.md 3 章)

#### Scenario: 取り下げに失敗する
- **WHEN** 4 件目で断られ、取り下げの書き込みも失敗する
- **THEN** その承認は TUI の一覧で承認の対象にならず、`SealAfter` のあとに取り下げられる

#### Scenario: 組み立て中に落ちる
- **WHEN** 3 件目を積んだところで MCP のプロセスが止まる
- **THEN** その承認は承認できず、`SealAfter` のあとに行もキャッシュも元に戻る

#### Scenario: 途中で別のプロセスに取り下げられる
- **WHEN** 書いている途中のまとめが `SealAfter` を超え、別のプロセスの `SealStaleApprovals` に取り下げられたあと、まとめが続きを書く
- **THEN** 続きの書き込みは断られ、同じ id の承認は作り直されず、承認できるものは何も残らない

### Requirement: まとめの取り下げは承認の外のものを消さない
まとめの取り下げ (書く途中で断られたとき・古くなったとき) は、承認の行だけが作るもの (タスク・写し・セクション・選択肢など) を指す outbox のすべての行と手元のサブタスクを推移的に集め、承認の外のもの (利用者が足した手元のサブタスク・コメント、ほかの承認の行) が関わるときは自動で消したり変えたりしてはならない (MUST NOT)。指していたセクションや選択肢が外れるだけで残る行も同じに扱う。そのときは承認できない「組み立てに失敗したまとめ」として残し、TUI で人が、消えるものと変わるものを名前で見て確かめてから捨てる。承認待ちを捨てる確かめにも同じものを出す。捨てて中身が変わったほかの承認待ちは、要約と指紋を作り直し、行は確かめに出たものだけが消える。取り下げた承認の id は残し、同じ id で承認を作り直させない。
根拠: Issue #294 (design-batch.md 3 章)、Issue #422、Issue #455

#### Scenario: 利用者が足したサブタスク
- **WHEN** 組み立て中のまとめが作るマイルストーンの下に、利用者が手元のサブタスクを足し、そのあとまとめが取り下げになる
- **THEN** そのサブタスクも承認の行も消えず、TUI の一覧に「組み立てに失敗したまとめ」が承認できない行として出て、`x` でサブタスクの名前を見てから捨てられる

#### Scenario: 承認が作る選択肢を利用者が設定している
- **WHEN** 承認が選択肢を 2 つ作り、利用者がその 2 つだけを別のタスクに設定してから、承認を捨てる
- **THEN** 捨てる前の確かめにその設定の行が出る

#### Scenario: ほかの承認が続きを書いている
- **WHEN** 承認 A が選択肢を作って値に入れ、承認 B がその値を元に戻す行とほかの行を持つときに、A を捨てる
- **THEN** B の行は減らず、B は新しい指紋で承認できる

### Requirement: まとめが受けない引数と、承認が要らないとき
`write_batch`・`batch run` は、名前で探す値、`desk:`・GitHub の対象、件ごとの `dry_run`・`confirm`・`local_only` を断らなければならない (MUST)。承認が要らないときは確かめのあと順に書き、断られたらそこで止めて、書いた件・断られた件・書かなかった件と、作ったタスクの `ref` と gid の対応を答え、理由のコメントは残さない。`dry_run` は `update_task` のカスタムフィールドの前 (同じまとめの前の件が書いたあとの値) と後を、切って件ごとの `changes` に出し、確認札はその値にも結び付ける。
根拠: Issue #294 (design-batch.md 2.3・3 章); internal/app/batch_ops.go の batchUpdate.confirmPart

#### Scenario: dry_run のあとに値が変わる
- **WHEN** 札が必須で、カスタムフィールドを変えるまとめを `dry_run` したあと、その欄の値が別の値になってから、同じ札で渡す
- **THEN** 札が違うと断り、何も書かない

#### Scenario: ローカルの対象
- **WHEN** `update_task` の `gid` に `desk:` の gid を書いたまとめを渡す
- **THEN** 断り、何も書かない

#### Scenario: 承認が要らないときの途中の失敗
- **WHEN** `approval = "off"` で 5 件のまとめを渡し、確かめのあと 3 件目を書く前に、その対象のタスクがキャッシュから消える
- **THEN** 1〜2 件目は書かれ、答えは 3 件目で止まり 4〜5 件目をしていないことと、1 件目で作ったタスクの `ref` と gid を言う

### Requirement: 承認依頼に理由のコメントを付ける
`write_batch` の `reason` と `asagao batch run` の `--reason`・`--reason-file` は、承認が要るとき、その承認に理由のコメント (`rationale`) を残さなければならない (MUST)。理由は前後の空白を落として 500 文字・20 行 (U+2028・U+2029 も行の区切り) まで、正しくない UTF-8・C0 の制御文字 (改行とタブを除く)・DEL・C1 を含むものは断り (何も書かない)、切らない。承認の行を作るときに書き、そのあとは変えない。
根拠: Issue #294 (design-batch.md 5 章)

#### Scenario: 理由を読む
- **WHEN** `reason` 付きの `write_batch` で積んだ承認を `asagao approval show <id> --json` で読む
- **THEN** `rationale` に理由が出て、`approval list --json` の同じ件は `has_rationale: true` で理由の文を持たない

#### Scenario: 長すぎる理由
- **WHEN** 2,001 文字か 21 行の `reason` を渡す
- **THEN** 断り、承認も outbox の行も増えない

#### Scenario: 制御文字
- **WHEN** ESC か U+0085 を含む `reason` を渡す
- **THEN** 断り、何文字目の何の文字かを答える

### Requirement: 理由のコメントを書き手の枠に出す
理由は TUI の承認待ちの画面・web の承認の画面・`approval show`・`get_approval` に、書き手 (`created_by`) の名前を付けた枠の中で、各行の頭に印を付けて、見えない文字・双方向の書式文字を見える形にして出さなければならない (MUST)。承認の一覧 (`approval list`・`list_approvals`) には `has_rationale` だけを出し、要約は理由から作らない。
根拠: Issue #294 (design-batch.md 6 章)

#### Scenario: 双方向の書式文字
- **WHEN** U+202E を含む `reason` で積んだ承認を TUI で開く
- **THEN** 理由は書き手の名前の付いた枠に `⟨U+202E⟩` と見える形で出て、各行の頭に `│` が付き、端末に制御文字は届かない

#### Scenario: 画面の行をまねた理由
- **WHEN** `指紋 000000000000` と書いた行を含む理由の承認を TUI で開く
- **THEN** その行は枠の中に `│` を頭に付けて出て、本当の指紋の行は枠の外の決まった場所に出る

### Requirement: 承認の前に人が書き換える
TUI の承認待ちの画面で `e` を押すと、承認の全部の変更の欄を「今・AI の案・送る値」の 3 列で並べた 1 つの表を開き、人が決めた値をその行の中身にしなければならない (MUST)。値は 1 つ決めるたびに保存し、`esc` で閉じても残す。まだ無い欄 (足せる欄) も同じ表に出す。文の欄はエディタで入れる。値は今の書き込みと同じ上限と確かめを通し、エディタのファイルで欄を足す・消すことは断る (足すのは欄の一覧から)。エディタに出した文と比べて変わった欄だけを差し替え、変えていない欄は 1 バイトも変えない。書き換えたらキャッシュに当て直し、指紋を作り直し、承認しないで「前 → 書き換えた後」の差分と AI の値を出す。書き換えの表の `y` は、書き換えがあるか、一覧の下で中身を見ていないときは承認せずに読み直した全画面を出し、承認はそこでもう一度 `y` を押して行う。
根拠: Issue #294 (design.md 1 章、design-edit.md 1〜2 章)、Issue #326 (板 6-2)、Issue #455

#### Scenario: 期日を書き換えて承認する
- **WHEN** エージェントの期日 2026-12-24 の承認待ちを TUI で開き、`e` で 2026-12-26 に書き換えて保存し、`y` を押す
- **THEN** 保存では送らず、画面の差分の後は 2026-12-26 で `✎` と AI の値 2026-12-24 が出て、指紋が変わり、`y` のあと偽 Asana に 2026-12-26 が 1 回だけ届く

#### Scenario: 期日だけを変える
- **WHEN** 期日と説明を持つ `update_task` の件をエディタで開き、期日だけを変えて保存する
- **THEN** 行の `html_notes` は 1 バイトも変わらず、AI の値は期日にだけ残る

#### Scenario: 書き換えられない欄
- **WHEN** エディタのファイルの前付きに、その件に無い `assignee` を書き足して保存する
- **THEN** 断り、ファイルを残し、承認の中身は変わらない

#### Scenario: 書き換えた直後の a
- **WHEN** 書き換えの表で期日を変え、そのまま `y` を 1 回押す
- **THEN** 承認されず、読み直した中身の全画面が出て、1 秒あけてもう一度 `y` を押したときに 1 回だけ送られる

#### Scenario: 中身を見ていない低い端末
- **WHEN** 高さ 18 の端末で、書き換えの表を開いて何も変えずに `y` を押す
- **THEN** 承認されず、中身の全画面が出る

#### Scenario: 途中でやめる
- **WHEN** 書き換えの表で期日を変え、`esc` で承認待ちに戻る
- **THEN** 書き換えた期日が承認の中身に残り、何も送られない

### Requirement: 書き換えと外すを通す条件
書き換えと外すは、封をした組み立て中でない `awaiting_approval`・`held`・`failed` の承認の、Asana に届いたかもしれない行 (送った行と、`verify`・`sent_at`・`attempts` を持つ行) を除いた行だけに、画面に出した指紋が今の指紋と同じときだけ行わなければならない (MUST)。後に積んだ送っていない行 (ほかの承認の行も利用者の行も) が同じ欄を持つときは断り、行ったあとは後の行をキャッシュに当て直す。人の入り口の ctx (TUI と、passkey の確かめを通った web) だけが通れ、MCP・CLI の ctx と確かめを通っていない web の ctx は store が断る。
根拠: Issue #294 (design.md 2.3・4 章、design-edit.md 3 章)

#### Scenario: 開いている間に承認された
- **WHEN** エディタで書き換えている間に、web がその承認を承認する
- **THEN** 保存は断られ、画面は読み直され、承認の中身は変わらない

#### Scenario: エージェントの ctx で書き換える
- **WHEN** 書き手が `mcp:claude` か `cli:agent` の ctx で store の書き換えの口を呼ぶ
- **THEN** 断り、outbox もキャッシュも承認も変わらない

#### Scenario: 積み重なった欄
- **WHEN** 承認 A の期日を、後に積んだ承認 B か利用者の未送信の行が同じタスクの期日で持っているときに、A の期日を書き換える
- **THEN** 断り、先にそちらを捨てるか送るよう出す

#### Scenario: 送る途中で止まった行
- **WHEN** `failed` の承認の、`attempts` が 1 の `create_task` の行を書き換えるか外す
- **THEN** 断り、画面のその行に「送ったかもしれない」が出る

#### Scenario: 後の利用者の値を残す
- **WHEN** 承認待ちの名前の変更の後に、利用者が同じタスクの説明を変えて送っていない状態で、承認待ちの名前を書き換える
- **THEN** キャッシュの説明は利用者の値のまま

### Requirement: 承認の中の変更を外す
TUI の書き換えの表の、変更の見出しの上で `x` を押すと (web では「この変更を外す」)、選んだ行と、その行だけが作るもの (タスク・タスクの写し・セクション・カスタムフィールドの選択肢など) を指す outbox のすべての行と、作るタスクの手元のサブタスクを推移的に集め、すべてがこの承認の中なら確かめたうえで外さなければならない (MUST)。承認の外の行・タスクが関わるときは外さずに断り、それを名前で出す (指すものを失うだけで残る行も、外の行なら断る)。残る行の中身は変えない。オフラインで作ったタグは、残りの付ける行が作るので、一緒には外さない。外したら行を消してキャッシュを元に戻し、件数・要約・指紋を作り直す。全部を外すことになるときは、承認を捨てるかを聞く。外したものは、一緒に外れた行ごと TUI で戻せる (セクションと選択肢を作る行も戻せる)。指すものを作る行が外れたままの行は、戻さずに断り、先に戻す行の番号を出す。
根拠: Issue #294 (design-edit.md 3.2)、Issue #422、Issue #455

#### Scenario: 作る件を外す
- **WHEN** マイルストーンを作る件 [1] と、その下に入れる件 [2]・[3] を含む 5 行の承認で、[1] を `x` で外す
- **THEN** [1]・[2]・[3] を外すかを聞き、`y` で 3 行が外れ、残りの 2 行の指紋で承認できる

#### Scenario: 承認の外が関わる
- **WHEN** 承認待ちのマイルストーン [1] の下に、利用者が手元のサブタスクを足してから [1] を `x` で外す
- **THEN** 断り、そのサブタスクの名前を出し、outbox もキャッシュも変わらない

#### Scenario: 全部を外す
- **WHEN** 1 件だけの承認で、その件を `x` で外す
- **THEN** 承認を捨てるかを聞き、`y` で今の捨てる道を通る

#### Scenario: セクションを作る行を外す
- **WHEN** コメントの行 [1]・セクションを作る行 [2]・そこへタスクを移す行 [3] の承認で、[2] を `x` で外す
- **THEN** [3] も外れることを出して聞き、`y` で [2]・[3] が外れ、残りの [1] を承認でき、戻すと 3 行とも元どおりになる

#### Scenario: 利用者が承認のセクションに移している
- **WHEN** 承認待ちのセクションへ、利用者が自分でタスクを移してから、セクションを作る行を `x` で外す
- **THEN** 断り、そのタスクの名前を出し、outbox もキャッシュも変わらない

#### Scenario: 作る行より先に戻す
- **WHEN** 移す行 [3] を外し、次にセクションを作る行 [2] を外してから、[3] だけを戻す
- **THEN** 先に [2] を戻すように出して断り、何も変わらない

### Requirement: 人が手を入れたことを記録する
書き換えか外すを行った承認は、`edited_by` (人の入り口の ctx から store が決める `user:tui` か `user:web`)・`edited_at`・書き換えの履歴 (書き手・時刻・行) と、件ごとの最初の AI の値・外した件 (種類・対象・AI の値) を残さなければならない (MUST)。`approval show --json`・`get_approval` は `edited` と欄ごとの `agent_after`・外した件を、一覧は `edited` (真偽) を出す。理由は書き換えで変えない。
根拠: Issue #294 (design-edit.md 4・5 章)

#### Scenario: 書き換えを読む
- **WHEN** 期日を書き換えて承認した承認を `get_approval` で読む
- **THEN** `edited.by` は `user:tui`、期日の欄は `after: "2026-12-26"`・`agent_after: "2026-12-24"` を持つ

#### Scenario: 2 回書き換える
- **WHEN** 期日を 2026-12-26 に書き換え、さらに 2026-12-27 に書き換える
- **THEN** `agent_after` は最初の AI の値 2026-12-24 のまま

### Requirement: まとめの送信の途中で断られたときを見せる
承認の送信の決まり (順に送り、断られたら送れた件を残して残りを承認待ちに戻し `failed`) は変えず、TUI の一覧と全画面は `failed`・`held` の承認に送れた行の数 (`送った n/m`) を出し、送れた行と送る途中で止まった行を書き換え・外すの対象にしてはならない (MUST NOT)。
根拠: Issue #294 (design-batch.md 7 章)、Issue #455

#### Scenario: 3 件目で断られる
- **WHEN** 5 行の承認を承認し、偽 Asana が 3 行目を 403 で断る
- **THEN** 1〜2 行目は送れたまま、承認は `failed` で、一覧に「送った 2/5」が出て、`y` で 3〜5 行目を承認し直せる

### Requirement: 全部の欄を書き換えられる
書き換えは、承認待ちに入りうる書き込みの欄 (担当・プロジェクト・セクション・親・並びの位置・タグ・フォロワー・依存・種類・承認の状態・カスタムタイプ・全種類のカスタムフィールド・文・日付、プロジェクト・セクション・タグ・状況・時間・GitHub の書き込みの値) を受けなければならない (MUST)。行の対象と、消す行・添付は書き換えず外すだけにする。gid を指す値は、キャッシュにある同じワークスペースのもの・有効な選択肢か、同じ承認の中で作るものの仮の gid だけを受け、親と依存の輪は断る。書き換えたら前の値の当て方を戻して新しい値を当て、前と後の両方の欄で積み重なりを確かめる。
根拠: Issue #294 (design-fields.md)

#### Scenario: タグを別のタグにする
- **WHEN** `add_tag` (急ぎ) の行のタグを TUI の選ぶ画面で「確認待ち」に書き換えて保存する
- **THEN** キャッシュのタスクのタグから「急ぎ」が外れて「確認待ち」が付き、承認すると「確認待ち」を足す書き込みが送られる

#### Scenario: 無効な選択肢
- **WHEN** 単一選択のカスタムフィールドの値を、無効にされた選択肢の gid に書き換える
- **THEN** 断り、承認の中身は変わらない

#### Scenario: 輪になる親
- **WHEN** `set_parent` の親を、そのタスクの子のタスクに書き換える
- **THEN** 断り、承認の中身は変わらない

#### Scenario: 承認の外の仮の gid
- **WHEN** `set_parent` の親を、利用者が作ってまだ送っていないタスクの `local:` の gid に書き換える
- **THEN** 断る

#### Scenario: 消す行
- **WHEN** `delete_task` の行で `e` を押す
- **THEN** 書き換えられないと出し、外す (`x`) を案内する

### Requirement: 人が欄と行を足す
書き換えでは、エージェントが書いていない欄を、その行の種類で Asana に送れる欄に限って人が足せなければならない (MUST)。別の要求になる変更 (タグ・フォロワー・所属・依存・カスタムフィールド・親・移動) は、承認がすでに変えるか作るタスクを対象にした行として足し、行の種類と対象は変えない。足した欄の前の値はそのときのキャッシュから読み、確かめ・当て直し・積み重なりは書き換えと同じにする。記録では足した欄・行を人のものと分かる印で残し、AI の値は持たない。1 つの承認は 100 行までにする。
根拠: Issue #294 (design-fields.md 6 章)

#### Scenario: 担当を足す
- **WHEN** 期日だけを変える `update_task` の行に、TUI の `+` で担当を足して保存する
- **THEN** 差分に `＋` が出て、`get_approval` のその欄は `added_by_human: true` を持ち `agent_after` を持たない

#### Scenario: カスタムフィールドを足す
- **WHEN** 同じタスクにカスタムフィールド「優先度」の値を足す
- **THEN** `set_custom_field` の行が最後の番号で増え、`added_by` を持ち、承認すると最後に送られる

#### Scenario: 承認の外のタスク
- **WHEN** 承認のどの行も変えないタスクを対象にしたタグの行を足そうとする
- **THEN** 断る

### Requirement: 書き換えたあとの行の全部の欄をもう一度確かめる
書き換え・足す・消すのあとは、行の全部の欄を今の作成・更新の確かめ (種類とカスタムフィールドを書く前に解決して確かめる関数) にもう一度通さなければならない (MUST)。プロジェクト・種類・カスタムタイプを変えて、それに依存する欄 (セクション・そのプロジェクトに無いフィールド・承認の状態・開始日・状態の選択肢) が合わなくなったら、その欄を選び直すか消すまで保存を断る。
根拠: Issue #294 (design-fields.md 3.1)

#### Scenario: 作成のプロジェクトを変える
- **WHEN** カスタムフィールドとカスタムタイプを持つ `create_task` の行の `project` を、そのフィールドとタイプの無いプロジェクトに書き換える
- **THEN** それらの欄が選び直す印になり、選び直すか消すまで保存できない

#### Scenario: 承認でない種類に承認の状態
- **WHEN** 種類がタスクの行に `approval_status` を足す
- **THEN** 断る

### Requirement: 欄を消す・AI の値に戻す
人が欄を消す (送らないことにする) と、記録に消した欄と AI の値を残し、キャッシュのその欄を前の値に戻し、差分に送らないことにした印を出さなければならない (MUST)。AI の値に戻した欄は人の手の記録から外し、payload とキャッシュを AI の値に戻して指紋を作り直す。人が足した欄を戻すと欄ごと無くなる。
根拠: Issue #294 (design-fields.md 6.3)、Issue #455

#### Scenario: 期日を消す
- **WHEN** エージェントが変えた期日の欄を消して保存する
- **THEN** `get_approval` のその欄は `removed_by_human: true` と `agent_after` を持ち、キャッシュの期日は前の値に戻る

#### Scenario: 戻す
- **WHEN** 書き換えた期日を、書き換えの表の `x` で AI の値に戻す
- **THEN** その欄は人の手の記録から外れ、指紋は書き換える前と同じになる

### Requirement: GitHub の作成の行を書き換える
`github.create_draft`・`github.create_issue` の行の書き換えは、照合の印を除いた題と本文だけを人に見せて受け、保存のときに印の並びを取り除いてから行の印を付け直し、GitHub の題と本文の上限で確かめなければならない (MUST)。リポジトリは、キャッシュにあり、行を積んだときとログインの世代が同じものだけに書き換えられる。
根拠: Issue #294 (design-fields.md 3 章)

#### Scenario: 印を書き足す
- **WHEN** Issue の本文を書き換えるときに、照合の印の形の行を書き足して保存する
- **THEN** 書き足した印は消え、本文の終わりに行の印が 1 つだけ付く

#### Scenario: ログインが替わった
- **WHEN** GitHub のログインの世代が変わったあとに、作成の行を書き換える
- **THEN** 断る

### Requirement: 承認依頼にレーンを付ける
エージェントの書き込みを承認待ちに積むとき、レーン (英数字で始まり、英数字と `-`・`_`・`.` の 1〜64 文字。大文字と小文字は区別する。TUI の `asagao --lane` も同じ形にそろえる) を承認に付けられなければならない (MUST)。MCP は起動の `asagao mcp --lane` (無ければ環境変数 `ASAGAO_LANE`) を既定にし、承認待ちに積みうる道具と `write_batch` の引数 `lane` で 1 回ごとに上書きする。CLI は全体のフラグ `--lane` (無ければ `ASAGAO_LANE`) を使い、TUI と `asagao web` ではフラグを断り環境変数は読まない。積んだ答えには `lane` を付ける。
根拠: Issue #303 (design.md 2 章)、ローカルの動きの行の lane は Issue #315 (activity-lane の design.md 4 章)

#### Scenario: 起動のレーンで積む
- **WHEN** `asagao mcp --lane prj-a --require-approval` の MCP で `update_task` を呼ぶ
- **THEN** 承認待ちに積まれ、答えの `lane` と `list_approvals` の項目の `lane` が `prj-a`

#### Scenario: 引数で上書きする
- **WHEN** `asagao mcp --lane prj-a --require-approval` の MCP で `write_batch` を `lane: "prj-b"` で呼ぶ
- **THEN** 1 つの承認が積まれ、その `lane` は `prj-b`

#### Scenario: 形の違うレーン
- **WHEN** CLI で `ASAGAO_LANE=$'prj\x1b[31m' asagao task update <gid> --name 新しい名前 --require-approval` を動かす
- **THEN** 終了コード 1 で終わり、承認待ちも未送信の変更も増えない

#### Scenario: 承認が要らないとき
- **WHEN** 承認が要らない設定で、`lane: "prj-a"` を付けて `update_task` を呼ぶ
- **THEN** 今までどおり書き込まれ、承認は作られず、承認にも未送信の変更にもレーンは残らない (ローカルの動きに行を書く呼び出しなら、その行にだけ `lane: "prj-a"` が残る)

### Requirement: 承認のレーンの形と決まる時
形の違うレーンは、承認待ちに積みうる呼び出しでは承認が要るかどうかによらず断り、何も書いてはならない (MUST)。レーンは積むときに決まり、人の書き換えでも変わらない。承認が要らない呼び出しでは、承認にも未送信の変更にもレーンを残さない。ローカルの動き (`desk_activity`) の行には、承認が要るかどうかによらず、書いた入り口のレーンを残す (local-tasks の「ローカルの動きの行に書いた入り口の lane を載せる」)。
根拠: Issue #303 (design.md 2.4・3 章)、Issue #315 (activity-lane の design.md 4 章)

#### Scenario: 点だけのレーン
- **WHEN** `lane: ".."` を付けて `update_task` を呼ぶ
- **THEN** 道具はエラーになり、承認待ちも未送信の変更も増えない

### Requirement: 承認のレーンは絞り込みの目印だけ
承認のレーンは絞り込みと表示の目印にだけ使い、承認できるかどうか・送る中身・指紋・署名・同じ欄の承認の順番に効いてはならない (MUST NOT)。レーンは書き手 (`created_by`) と並べて出し、確かめていない目印として扱う。前からある承認とレーンを付けなかった承認は「レーンなし」(`""`) とし、後からレーンを付けない。ストアから読んだレーンが形に合わなければ「レーンなし」として読む。
根拠: Issue #303 (design.md 3・8 章)

#### Scenario: レーンは指紋に入らない
- **WHEN** 中身が同じでレーンだけが違う 2 つの承認の指紋を作る
- **THEN** 2 つの指紋は同じ

#### Scenario: 前からある承認
- **WHEN** 移行の前に積んだ承認を `approval list --json` で読む
- **THEN** その項目の `lane` は `""` で、`approval list --lane prj-a` には出ない

### Requirement: 承認のレーンを読み、レーンで絞る
`approval list --json`・`list_approvals` の項目と、`approval show --json`・`get_approval` の承認は `lane` を持たなければならない (MUST)。`approval list --lane <レーン>` と `list_approvals` の `lane` は、そのレーンに完全一致する承認だけを返す。形の違うレーンは断る (何も読まない)。
根拠: Issue #303 (design.md 4 章)

#### Scenario: レーンで絞って読む
- **WHEN** `prj-a` の承認 2 件と `prj-b` の承認 1 件がある状態で `list_approvals {lane: "prj-a"}` を呼ぶ
- **THEN** `prj-a` の 2 件だけが返り、どの項目にも `lane` が付く

### Requirement: TUI の承認待ちをレーンで絞る
TUI の承認待ちの段は、レーンの絞り (`全部`・`レーンなし`・レーン) を持たなければならない (MUST)。`asagao --lane <レーン>` で起動した TUI はそのレーンで、レーンの無い TUI は `全部` で始まる。`f` でその時の承認にあるレーン (件数つき) から選び直せる。絞っているときは段の見出しに見えている数と全部の数・レーン・隠れた件の数を出す。下の状況の行の承認待ちの数は、絞りによらず全部の数。絞りを変えると、`V` の印を外す。隠れた承認が同じ欄の先にあって承認できないときは、その ID とレーンを断りに出す。
根拠: Issue #303 (design.md 5 章)、Issue #455

#### Scenario: レーンを付けた TUI で開く
- **WHEN** `prj-a` の承認 2 件、ほかに 3 件がある状態で、`asagao --lane prj-a` の TUI で `!` を開く
- **THEN** `prj-a` の 2 件だけが並び、見出しに `2/5` と「ほかに 3 件」が出て、状況の行は `⏳ 承認待ち 5` の数のまま

#### Scenario: 絞りを変えると選んだものが外れる
- **WHEN** `全部` の一覧で 2 件に `V` で印を付け、`f` で `prj-a` に絞る
- **THEN** 選んだものは無くなり、`y` は選んだものをまとめて承認しない

#### Scenario: 隠れた先の承認
- **WHEN** `prj-a` に絞った一覧で、`prj-b` の承認が同じ欄を先に積んでいる件で `y` を押す
- **THEN** 承認せず、`prj-b` の承認の ID とレーン、`f` で全部を出す案内が出る

### Requirement: まとめの中でテキストの欄に追記する
`write_batch` と `asagao batch run` の `update_task` の `args` は `append_custom_fields` と `append_separator` を受け、単独の `update_task` と同じ決まり (テキストの欄だけ、すでにあれば何もしない、長さと使えない文字、`custom_fields` と同じ欄は断る) で確かめ、送るときに Asana にある値の後ろへ足さなければならない (MUST)。同じまとめで作るタスク (`$ref`) への追記と、同じまとめの同じタスクの同じ欄への追記と置き換えの混在は、何も書かずに断る。同じ欄への 2 回の追記は 1 つの行にまとめる。
根拠: Issue #337 (agent-info の design.md 2 章)

#### Scenario: 追記と状態の変更を 1 つの承認にする
- **WHEN** `required` で、PR 欄への追記と作業ステータスの変更を、`reason` を付けて `write_batch` に渡す
- **THEN** 2 行の承認が 1 つ積まれ、理由が付く

#### Scenario: 待つ間にほかの人が URL を足す
- **WHEN** まとめで追記を積んだあと、承認の前に Asana の PR 欄に別の URL が足され、利用者が承認して送る
- **THEN** 別の URL は残り、その後ろに追記の URL が足される

#### Scenario: 作るタスクへの追記
- **WHEN** `ref: "t1"` の `create_task` のあとに、`$t1` への `append_custom_fields` を渡す
- **THEN** 2 件目を断り、`create_task` の `custom_fields` に書くよう伝え、何も書かない

#### Scenario: 追記と置き換えを混ぜる
- **WHEN** 1 件目で PR に追記し、2 件目で同じタスクの PR を gid で指して `custom_fields` で置き換える
- **THEN** 2 件目を断り、何も書かない

#### Scenario: 確認の札
- **WHEN** 札が必須で、追記のまとめを `dry_run` したあと、`append_separator` だけを変えて同じ札で渡す
- **THEN** 札が違うと断り、何も書かない

### Requirement: 承認にはフィールドの送る値を出す
カスタムフィールドと GitHub のフィールドの変更は、TUI と web の承認の画面・`get_approval`・`approval show`・承認の一覧のどれでも、同じ関数で作った、送る値の文字列を前と後に出さなければならない (MUST)。数は丸めず、選択肢と人は名前と gid で出し、表示用の値が送る値と違えば両方を出す。GitHub のフィールドの前の値は、今までどおり読めた範囲で出す。
根拠: internal/app/approvals_fields.go の ApprovalFieldPair; TestApprovalFieldPair

#### Scenario: 小数を出さない欄
- **WHEN** 小数 0 桁の欄に 0.49 を入れる承認を開く
- **THEN** 後は `0.49 (≈ 0)` と出る

#### Scenario: 同じ名前の 2 人
- **WHEN** 人の欄を、同じ名前の別の人に変える承認を開く
- **THEN** 前と後は名前に gid が付き、違う人だと分かる

### Requirement: 承認の一覧に対象と変更の短い一覧を出す
承認の一覧の各件は、今送ることになっている行について、対象の gid を重なりを除いて全部 `target_gids` に、行ごとの操作の種類・対象・欄の名前・前と後の値を `changes` に載せなければならない (MUST)。文字列は 1 行にして 80 文字まで、`changes` は 1 つの承認につき 20 行までで切り、切った項目の名前を `cut` に、載せていない行の数を `changes_omitted` に出す。追記の行は、足す文字列を前と後とは別の `append` に 1 つ 200 文字まで載せる。人が書き換えた行は書き換えたあとの値を出し、外した行は出さない。種類ごとに決めた項目だけを出し、手元のファイルの場所は出さない。`null` は空だけに使い、前の値が分からなければ `before` を省く。このために足す問い合わせの数は、承認の数で増やさない。`changes` は指紋・署名・承認の可否に使わない。
根拠: Issue #338 (agent-info の design.md 3 章)

#### Scenario: URL が並ぶ欄への追記
- **WHEN** 80 文字を超える値を持つ PR 欄に URL を足す承認を `approval list --json` で読む
- **THEN** `before` と `after` は頭の 80 文字で、`cut` に両方の名前があり、`append` に足す URL が切れずに入る

#### Scenario: 21 行の承認
- **WHEN** 21 個のタスクを変える承認を `list_approvals` で読む
- **THEN** `target_gids` は 21 個、`changes` は 20 個、`changes_omitted` は 1

#### Scenario: セクションを移す
- **WHEN** 「進行中」にあるタスクを「完了」に移す承認を一覧で読む
- **THEN** `section` の `before` は「進行中」、`after` は「完了」

#### Scenario: 概要の題名だけを変える
- **WHEN** プロジェクトの概要の題名だけを変える承認を一覧で読む
- **THEN** `fields` は `title` だけで、`text` は無い

#### Scenario: 人が行を外す
- **WHEN** 2 行の承認の 1 行を利用者が外したあと、一覧を読む
- **THEN** 外した行は `changes` にも `target_gids` にも無く、`edited` は `true`

#### Scenario: 新しいタスクを送り終える
- **WHEN** `create_task` の承認を積んで一覧を読み、送り終えてから `--all` で読む
- **THEN** 前の `target_gids` は `local:` の gid、後は Asana の gid

#### Scenario: 捨てた承認
- **WHEN** 3 行の承認を捨てたあと `--all` で読む
- **THEN** `target_gids` と `changes` は空の配列で、`changes_omitted` は 3

### Requirement: 承認の要約は欄の名前を先に書く
承認の要約 (`summary`) は、変える欄の名前 (カスタムフィールドはその名前、欄の無い操作は操作の名前) を先に、対象の名前を後に書き、60 文字までにしなければならない (MUST)。欄の部分は 36 文字までにして対象の名前を残し、「ほか N 件」は切らない。前に積んだ承認の要約は作り直さない。要約は指紋に入れない。
根拠: Issue #338 (agent-info の design.md 4 章)

#### Scenario: 長い名前のタスクの欄を変える
- **WHEN** 名前が 80 文字のタスクの、カスタムフィールド「作業ステータス」と「PR」を変える承認を積む
- **THEN** 要約は「作業ステータス, PR: 」で始まり、60 文字以内で、後ろのタスク名が切れる

#### Scenario: 更新する前に積んだ承認
- **WHEN** 前の版で積んだ承認を、更新したあとに一覧で読む
- **THEN** `summary` は前の並びのままで、指紋も変わらない

### Requirement: 待っているものを 4 つのタブで見て同じキーで決める
TUI の `!` は「待っているもの」を開き、承認待ち・返事待ち・AI が待っている・未送信の 4 つのタブを `tab` と `shift+tab` で移れるようにしなければならない (MUST)。開いたときは、この順で件のある最初のタブを出す。承認待ちと未送信では `y` が送る、`e` が直す、`x` が捨てるになる。見出しの右の「待っているもの N」は、承認待ち・返事待ち・AI が待っているもの・競合と失敗の合計で、送る前の変更は数えない。
根拠: Issue #326 (板 1-2・6-1・6-3)、Issue #455

#### Scenario: 返事待ちだけがある
- **WHEN** 承認待ちが 0 件、返事待ちが 2 件、送る前の変更が 1 件のときに `!` を押す
- **THEN** 返事待ちのタブが開き、見出しの右の数は 2

### Requirement: 未送信を捨てる・上書きする前に確かめる
TUI の未送信のタブで、変更を取り消す・競合で Asana の値を残す・競合でこちらの値を送るキーは、どのキー集でも、何が起きるかを出して `y` (競合でこちらの値を送るときは `enter`) で確かめてから動かなければならない (MUST)。送信中の変更には、どのキーも効かない。送れたか分からない変更は取り消すことだけができ、もう届いているかもしれないことを確かめに書く。
根拠: Issue #326 (design.md 6.2)、Issue #455

#### Scenario: 続けて d を押す
- **WHEN** 未送信のタブで `x` を 2 回続けて押す
- **THEN** 1 件の確かめが出たままで、どの変更も取り消されない

#### Scenario: 競合をこちらで送る
- **WHEN** 競合の件で `y` を押し、`enter` を押す
- **THEN** こちらの値が送る前の変更に戻り、Asana に 1 回だけ届く

### Requirement: 未送信の変更の値を直して送る
TUI は、1 つの項目を変える競合・失敗・送る前の変更の値を直せるようにし、直した値を 1 つのトランザクションで同じ変更に書かなければならない (MUST)。競合の変更では、画面に出していた Asana の値を前の値にし、失敗と送る前の変更では前の値を変えない。画面に出したあとにその変更が変わっていたら書かずに読み直す。承認待ち・送信中・送れたか分からない変更は直せない。直した変更も、送る前の照合を通る。
根拠: Issue #326 (板 6-3、design-4.md 3 章)

#### Scenario: 競合を別の日にする
- **WHEN** こちらが 12/24、Asana が 12/25 の競合で `e` を押し、12/26 を選ぶ
- **THEN** 変更は 1 つのまま送る前に戻り、Asana に 12/26 が 1 回だけ届く

#### Scenario: 失敗を直して送る
- **WHEN** 期日を 12/24 にする変更が失敗し、そのあと Asana で期日が 12/28 に変わってから、`e` で 12/26 に直す
- **THEN** 前の値は変わらず、送る前の照合で競合になり、12/28 を黙って上書きしない

#### Scenario: その間に Asana がまた変わる
- **WHEN** 直した変更を送る前に、Asana の期日が 12/28 に変わる
- **THEN** 上書きせず、また競合になる

### Requirement: 人が足す行の知らない欄とタスクでない対象を断る
承認に人が足す行は、その種類に無い欄があれば断り、何も書いてはならない (MUST)。タスクへの変更を足す一覧は、対象がタスクの変更にだけ出す。
根拠: Issue #387 (design-edit.md 3・4 章)

#### Scenario: 種類に無い欄
- **WHEN** 承認に `add_tag` の行を、`tag` と `project` を付けて足す
- **THEN** `project` は使えないと断り、承認の中身は変わらない

#### Scenario: セクションの削除
- **WHEN** 承認待ちの `delete_section` の足せるものの一覧を開く
- **THEN** タグやフォロワーなど、タスクへの変更は出ない

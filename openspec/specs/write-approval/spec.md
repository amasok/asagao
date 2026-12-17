# write-approval Specification

## Purpose

エージェント (CLI と MCP) の書き込みを outbox に承認待ちとして積み、人が TUI (と web の passkey) で中身を見て承認したものだけを Asana と GitHub に送るための基準。承認の内容は指紋とホストだけが持つ鍵 (`approval.key`) の HMAC 署名で守り、送る直前に確かめ直す。読む道 (`approval list`・`list_approvals`) は承認も却下もできない (Issue #246)。TUI の承認待ちの画面 (上の一覧と下の中身、違う所の色と色の無い端末での印、差分を計算する手間の上限) もここで決める (Issue #290)。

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
`asagao approval list [--all] [--json]`・`asagao approval show <id> [--json]` と MCP の `list_approvals`・`get_approval` は、何も書かず、Asana と鍵を読まずに承認の記録を返す (MUST)。一覧の 1 件は `tool`・`scope`・`id`・`kind`・`summary`・`fingerprint`・`created_by`・`created_at`・`state` (と、`held`・`failed` の `reason`) を持ち、`web_path` は asagao web があるときだけ出す。`recorded.signature_checked` はいつも `false`。MCP の 2 つの道具は `--read-only` でも出す。
根拠: 実装で書く (design-read.md)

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
TUI の `!` の承認待ちの段は、端末の高さが 20 行以上なら、上に承認待ちの一覧、下に選んでいる件の「変更の中身」を出さなければならない (MUST)。上の一覧は、高さ 40 行以上で 5 件、30〜39 行で 3 件を 1 件 2 行 (要約と、書き手・時刻) で、20〜29 行で 3 件を 1 件 1 行で出し、残りの高さを下に回す。件が少なければ上を縮める。20 行未満では分けず、一覧だけを出す。下の中身は全画面と同じく `Prepare` で前の値を読み直したもので、全画面と同じ行 (書き手・タスク名と gid・Asana での名前・警告・欄ごとの前と後・指紋) を省かずに出し、カーソルが 150 ミリ秒止まってから読み、同時に読むのは 1 件だけとし、読んだ結果は件ごとに覚える。`j`/`k` は上の一覧を動き、`J`/`K` は下の中身を 1 行ずつ送り (この画面だけ)、`enter` は読んだ中身のまま全画面で開く。
根拠: 実装で書く (design-1.md 1〜3 章)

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

#### Scenario: J で下を送る
- **WHEN** 中身が下の枠に入りきらない件で `J` を押す
- **THEN** 下の中身が 1 行送られ、上の一覧のカーソルは動かない

### Requirement: 下に出した中身のまま承認する
TUI は承認待ちの一覧で `space` で選んだ件が無いときに `a` を押すと、カーソルの件を、下に出している中身 (`Prepare` で読んだもの) の指紋で承認しなければならない (MUST)。カーソルは件の ID で追い、利用者がキーで選んで下に中身を描いた件だけを `a` で承認する。下の中身が読めていない (読み込み中・エラー) とき、承認待ちの読み直しでカーソルの件がキー以外で替わったとき、読んでから 5 分より古いときは承認せず、わけを下の行に出す (古いときは読み直す)。`space` で選んだ件があるときは、今と同じく 1 件ずつ全画面を開いて承認する。承認は全画面の `a` と同じ `Approvals.Approve` を通り、中身が変わっていれば承認せず、下の中身を読み直す。
根拠: 実装で書く (design-1.md 3.3、design.md 5 章「決めること」1)

#### Scenario: 下の中身で承認
- **WHEN** 下に中身が出ている件で `a` を押す
- **THEN** その件が承認されて 1 回だけ送られ、全画面は開かない

#### Scenario: 読み込み中の a
- **WHEN** 下の中身を読んでいる間に `a` を押す
- **THEN** 承認されず、下の行に「中身を読んでから承認します」が出る

#### Scenario: 件がずれた後の a
- **WHEN** カーソルの件が web で承認されて一覧から消え、カーソルが隣の件に替わった直後に `a` を押す
- **THEN** 承認されず、下の行に「中身を確かめてから承認します」が出る

#### Scenario: 開いた後に中身が変わった
- **WHEN** 下に中身を出した後に、エージェントが同じ承認待ちの中身を変え、`a` を押す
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

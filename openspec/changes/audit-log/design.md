# 設計: 書き込みの記録 (監査ログ)

## 言葉

- **記録**: 設定で決めたファイルに追記する、1 行 1 件の JSON。このファイルを **記録のファイル** と呼ぶ。
- **積む**: 書き込みを outbox に入れること (今のまま。オンラインなら直後に送る)。
- **送る**: push (TUI・CLI・MCP のどのプロセスでも、push のロックを取ったもの) が outbox の 1 件を Asana・GitHub に出すこと。
- **入り口**: TUI・CLI・MCP。`by` は今の書き手の値 (`desk.ByTUI`・`ByCLI`・`ByCLIAgent`・`ByMCPClient(名前)`) を使う。

## 0. 方針

1. **入り口でなく、積む所と送る所で記録する。** 積むのは store の outbox の書き込み (`saveOp`) に集まり、送るのは `internal/sync` と `internal/ghsync` の push に集まっている。入り口ごとに書くと、TUI・CLI・MCP のどれかで書き漏れる。入り口がするのは「だれが・どの道具で」を ctx に載せることだけにする。
2. **積んだときと送ったときの両方を残す。** 積んだときにしか「だれが・どの道具で」は分からず、送ったときにしか「Asana・GitHub に届いたか」は分からない。オフラインで積んで翌日に別のプロセスが送ることもある。2 つの行は outbox の番号 `op` と積んだ時刻 `queued_at` で結ぶ (2 章)。
3. **記録が書けなくても、書き込みは止めない。** 記録は後から確かめるためのもので、書き込みの可否を決める仕組みではない。書けなかったことは入り口で知らせる (5 章)。
4. **記録は asagao の中から読まない。** MCP の道具も CLI の命令も足さない。エージェントの書いた文がファイルに入るが、それをモデルに戻す道はない。

## 1. 有効にする方法

```toml
# config.toml
[audit]
file = "~/asagao-audit.jsonl"   # 絶対パスか ~/ で始まるパス。空なら記録しない (既定)
text = "cut"                     # 長い文の扱い: cut (既定) | hide | full (3 章)
```

- **設定で決め、起動の引数 (`--audit-log`) にはしない。** 送るのは push のロックを取ったプロセスで、MCP が積んだ変更を TUI の定期の同期が送ることがよくある。引数だと、そのプロセスが記録しないため、MCP の行に「送れた」の行が対にならない。設定ならどのプロセスも同じファイルに書く (決めることの 1)。
- 設定は書き込みのたびに読み直す (ファイルの更新時刻が変わったときだけ読む。`[local] agent_send` と同じ考え)。TUI や MCP を起動したまま `[audit]` を足しても、次の書き込みから記録する。
- 設定が壊れて読めないときは、最後に読めた値を使い、入り口で 1 回知らせる。初めから読めないときは記録しない (入り口はそもそも起動できない。今のまま)。
- `file` の置き換え: `~/` だけをホームに置き換える。相対パス・`~user`・環境変数は断る (起動のときと、読み直したときに知らせる)。
- 環境変数では有効にも無効にもしない。エージェントが自分の環境を選べるため。
- `asagao mcp --read-only` は書き込みの道具がないので、積む行も断る行も出ない。同期の push も止まっているので送る行も出ない (今のまま)。

## 2. 何を記録するか

行の種類 (`event`) は 3 つ。

| event | いつ | 書くプロセス |
|---|---|---|
| `queued` | store が outbox に 1 件を入れた・既存の 1 件に重ねた (fold) トランザクションが確定した直後 | 書き込んだ入り口 |
| `result` | push が 1 件の行き先を決めた直後 (送れた・競合・失敗・捨てた)。直接送る書き込みは送った直後 | push のロックを取ったプロセス |
| `refused` | 入り口の書き込みが、何も積まずにエラーで終わったとき | 書き込もうとした入り口 |

### 2.1 `queued`

- store の outbox を書く関数 (`*Local` の仲間、`DeskSendTask`、`app` の `ghfields.go`・`desk_github.go` が使う GitHub の行の書き込み) の 1 回の呼び出しにつき 1 行。fold で既存の 1 件に重なっても、その呼び出しの分だけを書く (`changes` は「この書き込みの前」と「後」。2.4)。
- ctx に記録の主 (`audit.Who{By, Tool}`) がないときは書かない。push の中の書き換え (作ったタスクの移動、照合のやり直し、`ReplaceLocalTaskGID` など) は利用者の書き込みではないので、`Pusher.Push`・`Syncer.Run`・ghsync の push は入り口で ctx から主を外す。
- 入り口は主を ctx の根で載せる: MCP は `addTool` の包み (ReadOnlyHint のない道具だけ)、CLI は書き込みの命令 (cobra の `Annotations["asagao/write"]`) の `PersistentPreRunE`、TUI は書き込みの `tea.Cmd` を作る共通の関数。`archtest` で、`Annotations` のない CLI の命令と ReadOnlyHint のない MCP の道具から outbox に書けないことを確かめる (書き込みの命令に印を付け忘れると、主がなく記録されないため。テストで止める)。
- トランザクションが失敗したら書かない (積んでいないので)。

### 2.2 `result`

`result` の値と、今のコードの決まる所:

| result | 意味 | Asana (`internal/sync/push.go`) | GitHub (`internal/ghsync`) |
|---|---|---|---|
| `sent` | 届いた | `handleOutcome` の `err == nil` (follow-up は最後の 1 回だけ)、`startOnIgnored` (`note` 付き) | `answered`・`made`・`addToProject` の成功 |
| `conflict` | 相手の値も変わっていた。利用者の解決待ち | `conflicted`、batch の `MarkOpConflict` | `MarkGitHubOpConflict` |
| `failed` | 相手が断った。outbox に失敗として残る | `handleError` の `MarkOpFailed` | `requestFailed`・`sendFailed` の failed |
| `discarded` | 送らずに outbox から消えた | `dropGone`・`DiscardRejectedSend`・`fieldBeforeChanged`・`WithdrawMilestone`・`dropped` (通知の既読) | `gone` |

- **書かないもの**: 保留 (`holdBack`・`HoldOp`・`MarkOpVerify`) は次の push で同じ 1 件の行き先が決まるので、そのとき 1 行を書く。オフライン・429・ログイン切れで止まった分も同じ。
- **利用者が捨てた・やり直した**: `outbox resolve` (CLI・MCP の `resolve_outbox`・TUI の outbox の画面、`app.Outbox.Resolve`) で捨てたら `result: "discarded"`・`reason.code: "user_discarded"`、その操作の主を `by` に書く。`retry`・`keep_local` は積み直しなので `queued` を 1 行 (`tool` は `resolve_outbox` など)。`reset` で消えた未送信は `discarded`・`reset` (件数の多い `reset` でも 1 件 1 行)。
- **書く順**: Asana・GitHub が受けたら、まず記録を書き、そのあと store の完了 (`CompleteOp` など) をする。記録と store の間でプロセスが落ちると、次の push が照合して同じ 1 件にもう一度 `sent` を書く (二重)。逆の順だと、落ちたときに `sent` の行が無くなる (書き漏れ)。二重は `op`+`queued_at`+`result` で読み手が 1 つにまとめられるが、書き漏れは分からないので、二重の側に倒す。照合で「すでに届いていた」と分かったときは `"verified": true` を付ける。
- **直接送る書き込み** (outbox を通らない): `app/online.go` の `NewProject`・`ArchiveProject`・`SetProjectMembers`・テンプレートからの作成、`desk_send.go` の手元のプロジェクトの作成 (`createProject`) と節の作成 (`EnsureSections`)、`asagao api` の `POST`・`PUT`・`DELETE`。送った直後に `result` を 1 行書く (`op` はなし)。`asagao api` は方法とパスだけを書く (クエリ文字列と本文は書かない。6 章)。
- `by` は `result` では **送ったプロセスの入り口** (TUI の同期が送れば `tui`)。だれが書いたかは、同じ `op` の `queued` の行を見る。1 件に何人かが重ねたら、`queued` の行も何行かになる。

### 2.3 `refused`

今ある断り方の範囲で、入り口の書き込みが何も積まずにエラーで終わったら 1 行。2.1 と同じ包みが、呼び出しの間に `queued` を書いたかを数え、0 件でエラーなら `refused`、1 件以上でエラーなら書かない (積んだ分は `queued` に、送った分は `result` に出る)。

- `reason.code` は、エラーの型から決める短い英語の値: `invalid_argument` (引数の誤り・日付の読み違いなど)、`too_large` (大きさの上限)、`not_found` (対象がキャッシュにない)、`agent_send_off` (`[local] agent_send = false`)、`confirm_mismatch` (#165 の項目の確認札の食い違い)、`plan` (プランで使えない)、`other`。今のエラーの型 (`app` の `StateError` など) から決まらないものは `other`。
- `reason.message` はエラーの文 (6 章の決まりで切って、伏せる)。
- MCP の SDK が引数の形 (JSON Schema) で断ったものは、道具の関数に届かないので書かない。CLI の引数の解析 (cobra のフラグの誤り) も書かない。

### 2.4 欄ごとの前と後 (`changes`)

- `queued`: 欄の名前ごとに `{"before": …, "after": …}`。`before` は書き込みの前のキャッシュの値 (今の `UpdateTaskLocal` が outbox の `base` に入れるのと同じ値)、`after` は新しい値。作る書き込みは `before` を出さない。消す書き込みは `after` を出さない。
- `result`: outbox の 1 件の `base` と `payload` (fold で重なったあとの、実際に送ったもの) から作る。欄の名前は Asana・GitHub の API の名前でなく、outbox の payload の名前 (`name`・`due_on`・`notes`・`custom_fields.<gid>`・`text` など) にする。
- 関係の書き込み (タグ・フォロワー・プロジェクト・依存) は `changes` でなく `item: {"gid","name"}` を書く。
- 添付のアップロードは、ファイル名 (パスの最後だけ) と大きさだけ。手元のパスは書かない。

### 2.5 行の例

MCP の Claude Code が期日と説明を変え、オフラインで積み、あとで TUI の同期が送った (見やすくするため折り返した。実際は 1 行)。

```json
{"v":1,"ts":"2026-12-07T10:15:03.120+09:00","event":"queued","pid":4312,
 "by":"mcp:claude-code","tool":"update_task","place":"asana",
 "op":1832,"queued_at":"2026-12-07T01:15:03Z",
 "target":{"kind":"task","gid":"1209876543210001","name":"API の設計"},
 "changes":{"due_on":{"before":"2026-12-10","after":"2026-12-12"},
            "notes":{"before":{"cut":"手順は次のとおり…","len":1840},
                     "after":{"cut":"手順は次のとおり (12/7 更新)…","len":1912}}}}
{"v":1,"ts":"2026-12-07T13:02:41.008+09:00","event":"result","pid":3990,
 "by":"tui","tool":"push","place":"asana","result":"sent",
 "op":1832,"queued_at":"2026-12-07T01:15:03Z",
 "target":{"kind":"task","gid":"1209876543210001","name":"API の設計"},
 "changes":{"due_on":{"before":"2026-12-10","after":"2026-12-12"},
            "notes":{"before":{"cut":"手順は次のとおり…","len":1840},
                     "after":{"cut":"手順は次のとおり (12/7 更新)…","len":1912}}}}
```

断った例と、捨てた例:

```json
{"v":1,"ts":"2026-12-07T10:16:00.002+09:00","event":"refused","pid":4312,
 "by":"mcp:claude-code","tool":"send_comment_to_asana","place":"asana",
 "target":{"kind":"comment","gid":"desk:c-0192"},
 "reason":{"code":"agent_send_off","message":"An agent cannot send by itself: [local] agent_send is false"}}
{"v":1,"ts":"2026-12-08T09:00:12.551+09:00","event":"result","pid":5120,
 "by":"cli","tool":"sync","place":"asana","result":"discarded",
 "op":1840,"queued_at":"2026-12-07T02:00:00Z",
 "target":{"kind":"task","gid":"1209876543210002","name":"古いタスク"},
 "reason":{"code":"gone","message":"the task was deleted in Asana"}}
```

項目の一覧:

| 項目 | 中身 |
|---|---|
| `v` | 形の版 (`1`)。項目を足しても上げない。意味を変えたら上げる |
| `ts` | 書いた時刻 (手元の時刻、RFC 3339、ミリ秒、時差付き) |
| `event`・`result` | 2 章 |
| `pid` | 書いたプロセス。同じセッションの行をまとめるため |
| `by` | 2 章 (`mcp:<名前>` の名前はクライアントが名乗ったもの。6 章) |
| `tool` | MCP は道具の名前、CLI は命令の語 (`task edit`)、TUI は同じ働きの MCP の道具の名前 (なければ outbox の種類)。push は `push`、同期は `sync`、直接送るものは `app` の関数に当たる名前 (`create_project` など) |
| `place` | `asana`・`github` |
| `op`・`queued_at` | outbox の番号と、その 1 件を初めて積んだ時刻 (`created_at`)。番号は `reset` で始めからになることがあるので、2 つで 1 件を決める |
| `target` | `kind` (`task`・`comment`・`project`・`section`・`tag`・`status`・`time_entry`・`attachment`・`item` など)・`gid` (積んだときは `local:` のこともある。送れたら `result` に Asana の gid を `gid`、積んだときの値を `local_gid` に)・`name` |
| `changes`・`item` | 2.4 |
| `reason` | `code` と `message`。`result` の `failed`・`discarded` と `refused` のとき |
| `note` | 書いた結果の補い (`startOnIgnored` の「開始日は残らなかった」など)・記録で切ったこと (4 章) |
| `verified` | 2.2 |

`discarded` の `reason.code`: `gone` (相手で消えていた)、`rejected` (相手が断り、手元だけのデータに戻した)、`before_changed` (#165 の確認した値が変わっていた)、`withdrawn` (マイルストーン・開始日を引っ込めた)、`inbox_read_only` (既読にできない)、`user_discarded`、`reset`。

## 3. 本文 (長い文) の扱い

**長い文** は、タスクの説明 (`notes`・`html_notes`)、コメント (`text`・`html_text`)、状況報告・プロジェクトの説明 (brief) の本文、テキストのカスタムフィールドの値、GitHub の Issue・下書きの本文、`refused` の `reason.message`。

| `text` | 書き方 |
|---|---|
| `cut` (既定) | 200 文字までは文字列のまま。超えたら `{"cut":"<先頭 200 文字>…","len":<元の文字数>}` |
| `hide` | 空でなければ `{"hidden":true,"len":<元の文字数>}`。中身もハッシュも書かない (短い文のハッシュは総当たりで戻せるため) |
| `full` | そのまま。ただし 1 つの値は 64 KiB まで (超えたら `cut` と同じ形で切る) |

- 名前 (タスク・プロジェクト・節・タグ・Item の名前、GitHub のタイトル) は長い文でないが、`text` によらず 500 文字で切る (`cut` の形)。`hide` でも名前は残す (何を変えたかが分からなくなるため)。
- 文字数は Unicode のコードポイントで数え、切るのはその境目にする (UTF-8 の途中で切らない)。

## 4. 大きさ

- 1 行は 256 KiB まで。超えるときは、長い文を大きい順に `cut` の形で 200 文字へ縮め、まだ超えるなら `changes` を外して `note: "changes_dropped"` を付ける。それでも超えることはない (残りは名前と短い値だけ)。
- 1 行は 1 回の `write` で書く (6 章のロックの中)。
- ファイルを回す仕組みは持たない (決めることの 4)。書き込みは 1 行ずつ開いて閉じるので、外の道具 (macOS の newsyslog、Linux の logrotate) が名前を変えても、次の行は新しいファイルに入る。docs/setup.md に、newsyslog と logrotate の例 (`create 600`、`copytruncate` は使わない) を書く。大きさの目安: 1 行は多くは 0.5〜2 KiB、1 日に 1,000 件書いても 2 MB ほど。

## 5. 書けないとき

| いつ | TUI | CLI | MCP |
|---|---|---|---|
| 起動のとき、`file` が使えない (6 章で断る) | 状態の行に 1 回 | 書き込みの命令の標準エラーに 1 回 | 起動を止めず、書き込みの道具の返事の `note` に |
| 書き込みのあと、記録が書けない | 状態の行 (同じ理由は 1 分に 1 回まで) | 標準エラー | 返事の `note` |
| 同期の push で、記録が書けない | 同期の結果の知らせに | `sync` の標準エラー | `sync` の返事の `note` |

- 文言は `internal/i18n` の組 (`internal/audit/text.go`)。例: `tAuditWriteFailed = i18n.New("書き込みの記録を %s に書けませんでした: %s (書き込みはそのまま進めました)", "Could not write the audit log to %s: %s (the write went ahead)")`。
- 書けなかった行は持ち越さない (どこにも溜めない)。次の行からまた書こうとする。
- 書き込みを断る側に倒す形 (記録が書けなければ書き込みも断る) は決めることの 5。

## 6. ファイルの守りと、信用できない中身

分冊の design-file.md にある (6.1 ファイル、6.2 制御文字、6.3 トークンと秘密、6.4 守れないこと)。

## 7. 部品と変えるところ

| 場所 | 変えること |
|---|---|
| `internal/settings` | `AuditConfig{File, Text}` (`toml:"audit"`)、`Text` の既定 `cut` |
| `internal/config` | `file` の確かめ (絶対パスか `~/`)、`text` の値の確かめ |
| 新しい `internal/audit` | `Who` と ctx (`WithWho`・`WhoFrom`・`WithoutWho`)、行の型 `Record`、本文の扱い (3 章)、大きさ (4 章)、制御文字 (6.2)、秘密の置き換え (6.3)、`Log` (設定を読み直し、6.1 で追記、書けないことを返す)、文言の組。ドメインでなくアダプター (ファイルを書く)。`archtest` で、入り口が `internal/audit` の `Log` を直に作らない (wire が作る) ことを確かめる |
| `internal/store` | outbox を書く関数が、確定のあとで `queued` を書く (store に `Audit` を持たせる。nil なら何もしない)。`saveOp` に「この書き込みの前と後」を渡す引数を足し、呼ぶ側を直す |
| `internal/sync` | `Pusher` の 2.2 の各所で `result`。`Push`・`Run` は ctx から主を外す |
| `internal/ghsync` | 2.2 の各所で `result` |
| `internal/app` | `online.go`・`desk_send.go` の直接送る所で `result`。`Outbox.Resolve`・`reset` |
| `internal/mcpserver` | `addTool` の包みで主を載せ、`refused` を書き、書けなかったことを `note` に |
| `internal/cli` | 書き込みの命令の印 (`Annotations`)、主を載せる、`refused`、標準エラーへの知らせ。`api` の `result` |
| `internal/tui` | 書き込みの `tea.Cmd` で主を載せ、`refused`、状態の行の知らせ |
| `internal/wire` | `audit.Log` を作って store・同期・`app` に渡す |

## 8. 決めること

1. **有効にする方法**: (a) 設定 `[audit] file` だけ **(おすすめ)**。どのプロセスが送っても記録が対になる。(b) Issue の形の起動の引数 `--audit-log <file>` だけ。その起動のプロセスが積んだ・送った分しか残らず、MCP が積んで TUI が送った分は `result` が欠ける。(c) 両方 (引数は、そのプロセスだけ別のファイルにも書く)。仕組みが 2 つになり、どちらに何が出るかの説明が要る。
2. **何を記録するか**: (a) 積んだとき・送ったとき・断ったときの 3 つ **(おすすめ)**。(b) 送ったときだけ。だれが書いたかが分からない (outbox に書き手を持たないため。持たせるならスキーマの移行が要る)。(c) 積んだときだけ。届いたかが分からない。
3. **本文の既定**: (a) `cut` (先頭 200 文字と長さ) **(おすすめ)**。何を書いたかの見当がつき、ファイルが膨らまない。(b) `hide`。(c) `full`。
4. **ファイルを回すか**: (a) 回さず、外の道具の例を書く **(おすすめ)**。1 日 2 MB ほどで、1 行ごとに開き直すので外の道具と合う。(b) `[audit] max_mb` を足し、超えたら `.1` に名前を変えて 1 世代だけ残す。
5. **記録が書けないとき**: (a) 書き込みは進め、入り口で知らせる **(おすすめ)**。(b) 書き込みを断る (起動のときと書き込みの前にファイルを確かめ、書けなければ断る)。ただし送った後の `result` は、相手が受けたあとなので取り消せない。
6. **`reason.message` の言語**: (a) いつも英語 **(おすすめ)**。読み手のスクリプトが言語の設定で変わらない。(b) 表示の言語。

## 9. テスト

- `internal/audit`: 3 章の 3 つの形と境目 (200・201 文字、合成文字・絵文字の途中で切らない)、名前の 500 文字、4 章の 256 KiB (長い文が何個もある・`changes` を外す)、6.2 の各文字が `\uXXXX` で出て改行が入らない、6.3 の各形が `[redacted]` になる。
- ファイル (攻撃): 名前がシンボリックリンク・FIFO・フォルダ・ハードリンク 2 つ・0644・ほかの人の持ち物なら書かず、リンク先が変わらない。書く間に名前をリンクに差し替える競争で、リンク先に書かない。ロックを持ったままのプロセスがいると 2 秒で諦め、書き込みは進む。2 つのプロセスが 500 行ずつ書いて、行が混ざらず 1,000 行ある。
- store: 1 回の書き込みで `queued` が 1 行、fold で重ねても呼び出しの分だけ、トランザクションが失敗したら出ない、主のない ctx では出ない。
- sync・ghsync (偽の Asana・GitHub): 2.2 の表の各行で `result` が 1 行。保留・オフラインでは出ず、次の push で 1 行。受けたあと store の完了の前で止めると、次の push で `verified: true` の `sent` がもう 1 行 (二重を許すことの確かめ)。push の中の書き換えで `queued` が出ない。
- 入り口: MCP・CLI・TUI で同じ書き込み (期日を変える) をし、`by`・`tool` のほかは同じ行になる。何も積まずに断ると `refused`、積んだあとのエラーでは出ない。記録が書けないとき、MCP の `note`・CLI の標準エラー・TUI の状態の行に出て、書き込みは成功する。`archtest` (2.1)。
- 設定: 読み直し (起動中に `[audit]` を足す・外す)、相対パス・`~user` を断る、壊れた設定で最後の値を使う。

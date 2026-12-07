# 設計: 書き込みの記録 (監査ログ)

## 言葉

- **記録**: 設定で決めたファイルに追記する、1 行 1 件の JSON。このファイルを **記録のファイル** と呼ぶ。
- **積む**: 書き込みを outbox に入れること (今のまま。オンラインなら直後に送る)。
- **送る**: push (TUI・CLI・MCP のどのプロセスでも、push のロックを取ったもの) が outbox の 1 件を Asana・GitHub に出すこと。
- **入り口**: TUI・CLI・MCP。`by` は今の書き手の値 (`desk.ByTUI`・`ByCLI`・`ByCLIAgent`・`ByMCPClient(名前)`) を使う。

## 0. 方針

1. **入り口でなく、積む所と送る所で記録する。** 積むのは store の outbox の書き込み (`saveOp`) に集まり、送った結果は push が使う store のポート (`CompleteOp`・`MarkOpFailed` など) に集まっている。入り口ごとに書くと、TUI・CLI・MCP のどれかで書き漏れる。入り口がするのは「だれが・どの道具で」を ctx に載せることだけにする。
2. **積んだときと送ったときの両方を残す。** 積んだときにしか「だれが・どの道具で」は分からず、送ったときにしか「Asana・GitHub に届いたか」は分からない。オフラインで積んで翌日に別のプロセスが送ることもある。2 つの行は outbox の番号 `op` と積んだ時刻 `queued_at` で結ぶ (2 章)。
3. **記録が書けなくても、書き込みは止めない。** 記録は後から確かめるためのもので、書き込みの可否を決める仕組みではない。書けなかったことは入り口で知らせる (5 章)。
4. **記録は asagao の中から読まない。** MCP の道具も CLI の命令も足さない。エージェントの書いた文がファイルに入るが、それをモデルに戻す道はない。

## 1. 有効にする方法

```toml
# config.toml
[audit]
file = "~/.local/state/asagao/audit.jsonl"   # 絶対パスか ~/ で始まるパス。空なら記録しない (既定)
text = "cut"                     # 長い文の扱い: cut (既定) | hide | full (3 章)
```

- **設定で決め、起動の引数 (`--audit-log`) にはしない。** 送るのは push のロックを取ったプロセスで、MCP が積んだ変更を TUI の定期の同期が送ることがよくある。引数だと、そのプロセスが記録しないため、MCP の行に「送れた」の行が対にならない。設定ならどのプロセスも同じファイルに書く (決めることの 1)。
- 設定は記録を書くたびに読み直す (`[local] agent_send` を読み直す `reloadAgentSend` と同じく、毎回読む)。TUI や MCP を起動したまま `[audit]` を足しても、次の書き込みから記録する。
- `[audit]` の値の確かめは `config.validate` に入れない (入れると `Load` が失敗し、3 つの入り口が起動できなくなる)。`audit.Log` が読むときに確かめ、だめなら記録せずに入り口で知らせる (5 章)。設定ファイル全体が壊れて読めないときは、最後に読めた値を使って知らせる。
- `file` の置き換え: `~/` だけをホームに置き換える。相対パス・`~user`・環境変数は使えないとして知らせる。フォルダは作らない (docs に `mkdir -p ~/.local/state/asagao` を書く)。
- 環境変数では有効にも無効にもしない。エージェントが自分の環境を選べるため。
- `asagao mcp --read-only` は書き込みの道具がないので、積む行も断る行も出ない。同期の push も止まっているので送る行も出ない (今のまま)。

## 2. 何を記録するか

行の種類 (`event`) は 3 つ。

| event | いつ | 書くプロセス |
|---|---|---|
| `queued` | store が outbox に 1 件を入れた・既存の 1 件に重ねた (fold) トランザクションが確定した直後 | 書き込んだ入り口 |
| `result` | push が 1 件の行き先を決めた直後 (送れた・競合・失敗・捨てた)。直接送る書き込みは送った直後 | push のロックを取ったプロセス |
| `refused` | Asana・GitHub に書く道具 (MCP・CLI) が、何も書かずにエラーで終わったとき | 書き込もうとした入り口 |

2.1 `queued`・2.2 `result`・2.3 `refused`・2.4 欄ごとの前と後・2.6 プロセスの入り口は、分冊の design-record.md にある。要点:

- `queued` は store の `saveOp` 1 回につき 1 行。未送信の 1 件を手元の書き込みが消したら `discarded`・`superseded`。push の中の書き換えは `audit.Internal` の印で外す。
- `result` は push が使う store のポートを包んで書き、記録を書いてから store を完了させる (二重はありうるが、書き漏れはない)。outbox を通らない書き込み (`OnlineWriter`・`DeskProjectAPI`・`asagao api`) も wire で包む。
- `refused` は Asana・GitHub に書く道具だけ (MCP と CLI)。TUI は画面に断りが出るので書かない。

### 2.5 行の例

MCP の Claude Code が期日と説明を変え、オフラインで積み、あとで TUI の同期が送った (見やすくするため折り返した。実際は 1 行)。

```json
{"v":1,"ts":"2026-12-07T10:15:03.120+09:00","event":"queued","pid":4312,
 "by":"mcp:claude-code","tool":"update_task","place":"asana",
 "call":"k3f9x0q2m7a1b8zc","op":1832,"queued_at":"2026-12-07T10:15:03+09:00",
 "target":{"kind":"task","gid":"1209876543210001","name":"API の設計"},
 "changes":{"due_on":{"before":"2026-12-10","after":"2026-12-12"},
            "notes":{"before":{"cut":"手順は次のとおり…","len":1840},
                     "after":{"cut":"手順は次のとおり (12/7 更新)…","len":1912}}}}
{"v":1,"ts":"2026-12-07T13:02:41.008+09:00","event":"result","pid":3990,
 "by":"tui","tool":"push","place":"asana","result":"sent","attempts":1,
 "op":1832,"queued_at":"2026-12-07T10:15:03+09:00",
 "target":{"kind":"task","gid":"1209876543210001","name":"API の設計"},
 "changes":{"due_on":{"before":"2026-12-10","after":"2026-12-12"},
            "notes":{"before":{"cut":"手順は次のとおり…","len":1840},
                     "after":{"cut":"手順は次のとおり (12/7 更新)…","len":1912}}}}
```

断った例と、捨てた例:

```json
{"v":1,"ts":"2026-12-07T10:16:00.002+09:00","event":"refused","pid":4312,
 "by":"mcp:claude-code","tool":"send_comment_to_asana","place":"asana","call":"p0c4d8e2f6g1h5j9",
 "target":{"kind":"comment","gid":"desk:c-0192"},
 "reason":{"code":"agent_send_off","message":"An agent cannot send by itself: [local] agent_send is false"}}
{"v":1,"ts":"2026-12-08T09:00:12.551+09:00","event":"result","pid":5120,
 "by":"cli","tool":"push","place":"asana","result":"discarded","attempts":1,
 "op":1840,"queued_at":"2026-12-07T11:00:00+09:00",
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
| `call` | 入り口の 1 回の呼び出しの印 (`queued`・`refused`)。1 回で何件も積んだ行をまとめる |
| `attempts` | outbox の送った回数 (`result`) |
| `cancels`・`prev_op` | design-record.md 2.1 |
| `by` | 2 章 (`mcp:<名前>` の名前はクライアントが名乗ったもの。6 章) |
| `tool` | MCP は道具の名前、CLI は命令の語 (`task edit`)、TUI は outbox の種類 (`update_task` など)。主のないときは `unknown`。push の `result` は `push`、直接送るものはメソッドに当たる名前 (`create_project` など) |
| `place` | `asana`・`github` |
| `op`・`queued_at` | outbox の番号と、その 1 件を初めて積んだ時刻 (`created_at` を `ts` と同じ手元の時刻・時差付きの形にしたもの)。番号は `reset` で始めからになることがあるので、2 つで 1 件を決める |
| `target` | `kind` (`task`・`comment`・`project`・`section`・`tag`・`status`・`time_entry`・`attachment`・`item` など)・`gid` (積んだときは `local:` のこともある。送れたら `result` に Asana の gid を `gid`、積んだときの値を `local_gid` に)・`name` |
| `changes`・`item` | 2.4 |
| `reason` | `code` と `message`。`result` の `failed`・`discarded` と `refused` のとき |
| `note` | 書いた結果の補い (`startOnIgnored` の「開始日は残らなかった」など)・記録で切ったこと (4 章) |
| `verified` | 2.2 |

`discarded` の `reason.code`: `gone` (相手で消えていた)、`rejected` (相手が断り、手元だけのデータに戻した)、`before_changed` (#165 の確認した値が変わっていた)、`withdrawn` (マイルストーン・開始日を引っ込めた)、`inbox_read_only` (既読にできない)、`superseded` (未送信の 1 件を手元の書き込みが消した)、`requeued` (列の後ろへ入れ直した)、`user_discarded`、`reset`。

## 3. 本文 (長い文) の扱い

**長い文** は、タスクの説明 (`notes`・`html_notes`)、コメント (`text`・`html_text`)、状況報告・プロジェクトの説明 (brief) の本文、テキストのカスタムフィールドの値、GitHub の Issue・下書きの本文。

| `text` | 書き方 |
|---|---|
| `cut` (既定) | 200 文字までは文字列のまま。超えたら `{"cut":"<先頭 200 文字>…","len":<元の文字数>}` |
| `hide` | 空でなければ `{"hidden":true,"len":<元の文字数>}`。中身もハッシュも書かない (短い文のハッシュは総当たりで戻せるため) |
| `full` | そのまま。ただし 1 つの値は 64 KiB まで (超えたら `cut` と同じ形で切る) |

- 名前 (タスク・プロジェクト・節・タグ・Item の名前、GitHub のタイトル) は長い文でないが、`text` によらず 500 文字で切る (`cut` の形)。`hide` でも名前は残す (何を変えたかが分からなくなるため)。
- `reason.message` は、6.3 で秘密を置き換えたうえで、`text` によらずいつも `cut` の形 (500 文字) にする。`hide` でも断った理由が読めるように。
- 文字数は Unicode のコードポイントで数え、切るのはその境目にする (UTF-8 の途中で切らない)。

## 4. 大きさ

- 行を作るとき、長い文と名前のほかの **すべての文字列** にも上限を付ける: gid・パス・`by`・`tool`・短い値 (日付・数・選択肢の名前など) と、`changes` の欄の名前は 200 文字 (超えたら `cut` の形)。`changes` の欄は 100 個まで (超えたら `note: "changes_cut"`)。MCP から巨大な gid が来ても、`refused` の行は小さいまま。
- 1 行は 256 KiB まで。超えるときは、長い文を大きい順に `cut` の形で 200 文字へ縮め、まだ超えるなら `changes` を外して `note: "changes_dropped"` を付ける。それでも超えることはない (残りは名前と短い値だけ)。
- 1 行は 1 回の `write` で書く (6 章のロックの中)。
- ファイルを回す仕組みは持たない (決めることの 4)。書き込みは 1 行ずつ開いて閉じるので、外の道具 (macOS の newsyslog、Linux の logrotate) が名前を変えても、次の行は新しいファイルに入る。docs/setup.md に、newsyslog (`owner:group` と `600` を書き、シグナルを送らない `N` の印) と logrotate (`create 0600 <user> <group>`、`copytruncate` は使わない) の例を書く。持ち主を書かないと、新しいファイルが root の持ち物になり、6.1 で断られる。大きさの目安: 1 行は多くは 0.5〜2 KiB、1 日に 1,000 件書いても 2 MB ほど。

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
| `internal/settings` | `AuditConfig{File, Text}` (`toml:"audit"`)、`Text` の既定 `cut`。`config.validate` には入れない (1 章) |
| 新しい `internal/audit` | `Who`・`Internal` と ctx、`call` の印、行の型 `Record`、本文の扱い (3 章)、大きさ (4 章)、制御文字 (6.2)、秘密の置き換え (6.3)、`Log` (プロセスの入り口を持つ、設定を毎回読む、`[audit]` の値を確かめる、書けないことを返す)、文言の組 |
| `internal/privfile` | 追記の `AppendLine` (6.1)。`checkOwnFile`・unix 以外の代わりの関数を使い回す |
| `internal/store` | `Audit` を持たせる (nil なら何もしない)。`saveOp` に `changes` を渡し、確定のあとで `queued`。`dropQueued` に outbox を消す所をまとめる。`requeue` の 2 行 |
| `internal/sync` | `PushStore` を包む `auditedPushStore` (design-record.md 2.2)。`Push`・`Run` は ctx に `audit.Internal` |
| `internal/ghsync` | store のポートを包む (2.2)。push の ctx に `audit.Internal` |
| `internal/app` | `Outbox.Resolve`・`reset` の行 |
| `internal/mcpserver` | `addTool` の包みで主と `call` を載せ、`remoteWriteTools` の `refused`、書けなかったことを `note` に |
| `internal/cli` | `PersistentPreRunE` で主と `call` を載せる、`Annotations["asagao/write"] = "remote"` の命令の `refused`、標準エラーへの知らせ。`api` の `result` |
| `internal/tui` | `New` に渡す ctx に `Who{By: tui}`、状態の行の知らせ |
| `internal/wire` | `audit.Log` を作って store・同期・`app` に渡す。`OnlineWriter`・`DeskProjectAPI` を包む (2.2) |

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
- store: `saveOp` 1 回で `queued` が 1 行、fold で重ねてもその書き込みの分だけ、トランザクションが失敗したら出ない、`audit.Internal` の ctx では出ない、主も印もないとテストではエラー。元の場所に戻した移動・元の値に戻した項目で `superseded` と `cancels` の行、`requeue` で `prev_op`。`DELETE FROM outbox` を書く関数が `dropQueued` のほかにない (ソースを読むテスト)。
- sync・ghsync (偽の Asana・GitHub): design-record.md 2.2 の表の各メソッドで `result` が 1 行 (batch で一緒に送った分、照合で `matched` を含む)。保留・オフラインでは出ず、次の push で 1 行。包みが行を書いたあと store の完了の前で止めると、次の push で `verified: true` の `sent` がもう 1 行 (二重を許すことの確かめ)。push の中の書き換えで `queued` が出ない。
- 直接送る書き込み: `OnlineWriter` の 6 つと `DeskProjectAPI` で、成功・失敗・オフライン (接続したあとで送る前に止まったもの) それぞれ `result` が 1 行、`refused` は出ない。`asagao api` でクエリと本文が出ない。
- 入り口: MCP・CLI・TUI で同じ書き込み (期日を変える) をし、`by`・`tool`・`call` のほかは同じ行になる。MCP と CLI で、何も書かずに断ると `refused`、積んだあとのエラーでは出ない、手元だけの道具では出ない。巨大な gid (1 MB) で断っても行は小さい。記録が書けないとき、MCP の `note`・CLI の標準エラー・TUI の状態の行に出て、書き込みは成功する。
- 設定: 読み直し (起動中に `[audit]` を足す・外す)、相対パス・`~user` を使わずに知らせる、`[audit]` の値が誤っていても入り口は起動する、壊れた設定で最後の値を使う。

# 設計: `asagao watch` で新しい出来事を流し続ける (Issue #279)

段 1 (ローカルの分) をこのファイルに、段 2 (Asana の分・取り込みの錠の見直し) を `design-asana.md` に書く。

## 1. 決めたこと

| 問い | 決めたこと (ユーザーの確認待ちは「決めること n」) | 理由 |
|---|---|---|
| コマンドの名前 | トップの `asagao watch` | Issue のまま。ローカルと Asana の両方を流すので `local` の下に置かない |
| 出し方 | 既定は人が読む行、`--jsonl` で 1 行 1 件の JSON | `--jsonl` だけにすると引数が飾りになる。人の行は `local activity` の行と同じ言葉 |
| 始める位置 | `--after`・`--state` の続きが無ければ **今から** (古い行は出さない) | `tail -f` と同じ。残っている 500 行を毎回流すと、見張る側が古い出来事で起きる |
| 続きの保存 | `--state <file>` に JSON `{"local": 1042}` (段 2 で `"asana"` が足される) | 出所ごとに番号が別。#278 の例の数字だけのファイルも読める |
| 取りこぼし・重なり | **少なくとも 1 回**。行を出し終えてから続きを保存する | 保存してから出すと、出す前に落ちたときに取りこぼす。重なりは `source` と `seq` で除ける |
| 待ち方 | `desk_meta.rev` を `--interval` (既定 2 秒) ごとに 1 行読む。変わったときだけ `Query.LocalActivity` | TUI と同じ。Asana にはつながない |
| MCP | 足さない (ローカルの分は `list_local_activity` で同じものが読める) | 待ち続けるのは CLI のプロセスの仕事。TUI・CLI・MCP の読める中身はそろう |

## 2. コマンド

```
asagao watch [--jsonl] [--after <seq>] [--state <file>] [--interval <dur>] [--once]
```

| 引数 | 意味 |
|---|---|
| `--jsonl` | 1 行 1 件の JSON (3.1)。無ければ人が読む行 (3.2) |
| `--after <seq>` | ローカルの `seq` がこれより後から出す。0 以上 |
| `--state <file>` | 続きの番号を読み書きするファイル (4 章)。無ければ作る |
| `--interval <dur>` | 版数を読む間 (既定 `2s`、`1s`〜`1m`) |
| `--once` | 追いつくまで出して終わる (cron・テスト・確かめ用)。待たない |

- `--after` は**ローカルの番号だけ**を決める。`--state` と一緒に渡すと、ファイルを読んだうえで `local` だけを `--after` に置き換えて始め、続きは同じファイルに書く (始め直したいとき用)。ほかの鍵 (段 2 の `asana`) はファイルのまま使い、残す。
- 範囲の外の `--interval`・負の `--after`・読めない `--state` のファイル (4.2) はエラーで終わり、何も出さない。
- 終わり方: `SIGINT`・`SIGTERM` で、出し終えた分の続きを保存して終わる (終わりのコード 0)。標準出力に書けなくなったら (読み手が消えた `EPIPE` など)、続きを保存せずに 0 以外で終わる (`watch` の間は `SIGPIPE` を無視して、書き込みのエラーとして受け、コード 1 にする)。

### 2.1 使い方の例

```sh
# 見回り (herdr の workspace などで動かしておく)
asagao watch --jsonl --state ~/.local/state/asagao-watch.json >> ~/inbox/events.jsonl

# エージェントは新しい行で起きる。自分の書き込みは外す
tail -n0 -F ~/inbox/events.jsonl | jq -cR --unbuffered 'fromjson? // empty | select(.by != "mcp:claude-code")'
```

- `fromjson? // empty` は、空き容量が無いなどで半端に書かれた行を飛ばすため (少なくとも 1 回なので、同じ行が次の起動でもう一度出る)。
- `events.jsonl` は大きくなり続ける。回すとき (`mv` して新しいファイル) も、`tail -F` は名前で追い直す。

## 3. 出す行

### 3.1 `--jsonl`

```jsonl
{"source":"local","seq":1043,"at":"2026-12-16T09:00:00.123Z","op":"add_comment","task_gid":"desk:8f3a1c0e5b7d2a94","project_gid":"desk:0b1c2d3e4f5a6b7c","by":"tui"}
{"source":"local","seq":1044,"at":"2026-12-16T09:00:02Z","op":"complete_task","task_gid":"1209876543210","by":"mcp:claude-code"}
{"source":"local","seq":1045,"at":"2026-12-16T09:00:05Z","op":"create_section","section_gid":"desk:5d6e7f8091a2b3c4","project_gid":"desk:0b1c2d3e4f5a6b7c","by":"cli"}
{"source":"local","op":"gap","at":"2026-12-16T09:30:00Z","after":1045}
```

- 行の項目は `app.LocalActivityItem` と同じ (`seq`・`at`・`by`・`op`・`task_gid`/`section_gid`/`project_gid`) に、`source` を足したもの。`by` は 64 文字で切ったもの (#267 の 7 章)。空の項目は出さない。
- 並びは **古い順** (流れなので、`local activity` の 1 回の中の新しい順とは逆)。
- `op: "gap"` の行: 読んでいない動きが消えていた (500 行より多く変わった) か、store を作り直した (#267 の 2.3・2.4)。`at` は気づいた時刻、`after` はその時に持っていた続きの番号。`seq` は無い。見張る側は、気になるタスクを読み直す。
- 1 行は `encoding/json` で作ったあと `termsafe.JSON` で端末の制御文字 (C1・双方向の制御文字を含む) を除き (今の CLI の `writeSafeJSON` と同じ)、改行を付けて 1 回の `Write` で書く。行ごとに出し切る (`bufio` に溜めない)。

### 3.2 `--jsonl` なし (画面のモック)

```
$ asagao watch
12-16 18:00  #1043  あなた          コメント          desk:8f3a1c0e5b7d2a94
12-16 18:00  #1044  AI claude-code  完了              1209876543210
12-16 18:00  #1045  CLI             追加 (セクション)  desk:5d6e7f8091a2b3c4
-- 500 件より前の動きは残っていません。読んでいない動きがあります
```

- 列は `local activity` の行と同じ (`printLocalActivity` の 1 行を作る部分を分けて使う)。時刻は手元のタイムゾーン。
- 始めに 1 回、標準エラーに「ローカルの動きを待っています (#1042 の後から。Ctrl-C で終わる)」。`--jsonl` のときは出さない (標準出力を汚さない。標準エラーにも出さない)。
- writer は termsafe を通す (今の CLI と同じ)。

## 4. 続きの保存 (`--state`)

### 4.1 中身と書き方

```json
{"local": 1045}
```

- 段 2 で `"asana": 17` が足される。知らない鍵は読んで、書くときもそのまま残す (古い版と新しい版を混ぜて使っても消さない)。
- 数字だけのファイル (`1045` と改行。#278 の例) は `{"local": 1045}` として読む。書くときは JSON にする。
- 書くのは、行を出し終えた**あと**。`internal/privfile` の `WriteFile` (`0600`、一時ファイルと `rename`。シンボリックリンク・普通でないファイルは断る、#163・#164) で書く。途中で落ちても、古い中身か新しい中身のどちらかが残る。
- 書くのは、出す行があった回と、`gap` を出した回だけ (何も起きない 2 秒ごとには書かない)。

### 4.2 守り

- **同じファイルを 2 つの `watch` で使わない**: `<file>.lock` に flock を取る。取れなければ「ほかの watch がこのファイルを使っています」でコード 1。2 つが同じ出来事を `>>` に足すのを防ぐ。
- 読むのと錠のファイルは `O_NOFOLLOW|O_NONBLOCK` で開き、開いたあと `fstat` で普通のファイルか確かめる。シンボリックリンク・フォルダ・FIFO・デバイスは断る (書くのも `privfile` が断る)。
- 読むのは 4 KiB まで。超える・JSON として読めない・`local` が負の数・JSON のオブジェクトなのに `local` も `asana` も無い (設定ファイルなど、ほかのファイルを渡した)、は断る (壊れたファイルを黙って 0 から読み直さない。消せば今から始まる)。

### 4.3 始める位置の決め方

| 渡したもの | 始める位置 |
|---|---|
| `--after n` | `n` |
| `--state` だけ、ファイルあり | ファイルの `local` |
| `--state` だけ、ファイル無し | 今 (`Query.LocalActivity` を引数なしで読んだ `next_after`)。すぐにファイルを書く |
| どちらも無し | 今 |

## 5. 待ち方と読み方

```
start: cursor を 4.3 で決める。rev = -1
loop:
  r := Query.DeskRev()                  // desk_meta の 1 行
  if r != rev:
    loop:                               // 追いつくまで
      page := Query.LocalActivity({After: cursor, Limit: 500})
      if page.Gap: gap の行を出す
      page.Items を古い順に出す
      cursor = page.NextAfter
      if !page.HasMore: break
    続きを保存 (出した行か gap があれば)
    rev = r
  --once なら終わる
  --interval 待つ (signal で起きる)
```

- 版数は、`desk_activity` の行の無い変更 (`bumpRev`) でも上がる。その時は読んで 0 行で、何も出さない。
- 1 回の読みは読み取りだけのトランザクション (#267 の `DeskActivityAfter`) なので、TUI・MCP の書き込みを止めない。版数を読むのも 1 行の `SELECT`。開いたまま待つ間はトランザクションを持たない (WAL の checkpoint を止めない)。
- 読むのに失敗したら (store が錠で 5 秒待っても空かない、など)、標準エラーに 1 行出し、次の間にまた試す (続きは進めない)。続けて 30 回失敗したらコード 1 で終わる。
- store のファイルを消して作り直したときは、開いたままのプロセスは古いファイルを読み続ける。そのため 1 分ごとに store のパスを `stat` し、開いた時と inode が違えば、標準エラーに 1 行出してコード 1 で終わる (見回りの仕組みが起動し直せば、#267 の 2.4 で `gap` が出る)。文書にも書く。
- store は `a.openStore` で開く (今の CLI と同じ。移行もここで済む)。同期・送信はしない (段 1)。

### 5.1 資源

- 2 秒ごとに SQLite の 1 行を読むだけ。動きがあった時だけ、最大 500 行ずつ読む。CPU・電池はほとんど使わない。Asana への問い合わせは 0。
- 持つメモリは 1 回の読み (500 行) の分だけ。出した行は持たない。

## 6. 層ごとの変え方

- `internal/app`: 足すものは無い (`Query.DeskRev`・`Query.LocalActivity` をそのまま使う)。`LocalActivityItem` に `source` は足さず、CLI の行の型 (`watchLine`) で包む (`local activity` の形を変えないため)。
- `internal/cli/watch.go` (新): コマンド・待つ繰り返し・行を書く。`watch_state.go` (新): 4 章の読み書きと錠。文言は `text_watch.go` に i18n の組で。`root.go` に `a.watchCmd()`。
- `internal/cli/desk_activity.go`: `printLocalActivity` から 1 行を書く部分を `writeActivityLine` として分ける (`local activity` の出力は変わらない)。
- `internal/cli/agentguide.go`: ローカルの会話の行に「待つなら `asagao watch --jsonl`」を 1 行。
- 時計と待ちは差し替えられるようにする (`--interval` の待ちに `a.clock`・ticker を渡す。テストで本物の 2 秒を待たない)。

## 7. 文書

- `docs/cli.md`: コマンドの表に `watch`。
- `docs/local.md`: 「ローカルの動きを外から読む」の節に、`watch` での見張り方 (2.1 の例・少なくとも 1 回・`gap`・store を作り直したら起動し直す・`--state` の錠とシンボリックリンク)。
- `docs/agents.md`: 窓口の新着で起きる形 (2.1 の例) を 1 段落。
- 英語版 (`docs/en/` の同じファイル) も同じコミットで。

## 8. 安全

- 出すのは gid・時刻・決まった言葉 (`op`・`source`)・`by` だけ。`by` はクライアントの名乗りで、64 文字で切る。行は `encoding/json` (改行は逃がされ、1 行を壊さない) のあと `termsafe.JSON` を通す (3.1)。
- `--state` のパスは利用者が渡すもの。4.2 の守り。エージェントがこのコマンドを動かしても、書けるのは渡した普通のファイルと `.lock` だけで、ほかの JSON を渡されても書き換えない。
- 本物の store を作業中のブランチで開かない (テストは `storefile`)。

## 9. 段階

1. **段 1** (この文書): `asagao watch` (ローカルの分)・`--state`・文書。
2. **段 2** (`design-asana.md`): `asana_changes` の表と記録、`write_dropped`、`watch --sync`・`--source`、取り込みの錠の見直し (今のまま)、`task changes`・`list_task_changes`、文書。

## 10. 受け入れ条件 (段 1 のテスト)

1. `--once --after n` は `seq > n` の行を古い順に出して終わる。`--jsonl` の各行は `source: "local"` を持ち、本文・名前の項目が無い。
2. 待っている間に別の `Store` で書くと、次の間に新しい行だけが出る。版数が変わらない間は `DeskActivityAfter` を呼ばない (数えて確かめる)。
3. 600 行書いてから古い `--after` で読むと、先頭に `op: "gap"` が出て、続けて残っている行が出る。`has_more` を読み続け、どの `seq` も 1 回ずつ。
4. `--state` のファイルが無ければ今から始め、すぐにファイルを書く。次の起動は保存した番号から。
5. 書き出しに失敗する writer では、続きを保存しない (次の起動で同じ行がもう 1 回出る)。
6. 数字だけのファイル・知らない鍵のあるファイルを読める。知らない鍵は書いたあとも残る。壊れた JSON・負の数・4 KiB を超えるファイルは断る。
7. 同じ `--state` で 2 つ目を起動すると、錠で断られる。
8. `by` に改行・制御文字 (C1・双方向を含む)・長い名前があっても、出力の 1 行が 1 件のままで、制御文字は除かれ、64 文字で切られる。
8b. `--after 5 --state f` で、ファイルの `asana` の鍵は残り、`local` だけが置き換わる。`--state` にシンボリックリンク・FIFO・`local` も `asana` も無い JSON を渡すと断る。
9. `--interval 0s`・`2m`・負の `--after` は断り、store を開かない。

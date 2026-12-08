# 設計: 削除のコマンドの名前・確認のフラグ・--json のエラー・MCP の削除の dry_run をそろえる (Issue #216)

## 0. 方針

1. 足すだけにする。今の名前・フラグ・出力 (テキストのエラーを含む) は、そのまま動く。スクリプトや `agent-guide` を読んだエージェントを壊さない。
2. 新しい仕組みは作らない。別名は cobra の `Aliases`、MCP の `dry_run` は `delete_task` の形 (`dry_run: true` と消す対象を返す) に合わせる。
3. 新しい文言は `internal/i18n` の組で書く。MCP の道具の説明は今どおり英語だけ。

## 1. 入り口ごとの形

| | CLI | MCP | TUI |
|---|---|---|---|
| 削除の名前 (2 章) | `rm` と `delete` の両方 | 道具の名前は `delete_*` のまま | 変わらない |
| 確認 (3 章) | `--yes` (`-y`)。`reset` も `--yes` | 説明で利用者に確かめるよう求める (今のまま) | 「やめる」を先頭にした確認 (今のまま) |
| エラー (4 章) | `--json` なら JSON | 今のまま (道具のエラー) | 変わらない |
| 消す前に見る (5 章) | `--dry-run` (今のまま) | `dry_run: true` を 4 つの道具に足す | 確認の画面 (今のまま) |

## 2. 削除のコマンドの別名

### 2.1 対象 (今のコードから洗い出したもの)

`internal/cli` で、何かを消すコマンドを全部並べた。「足す別名」が今回の変更。

| コマンド | 場所 | 今の別名 | 足す別名 | 確認 |
|---|---|---|---|---|
| `task rm <gid>` | taskops.go `taskRemoveCmd` | なし | `delete` | `--yes`・`-y` |
| `project rm <local-project>` (手元) | desk.go `projectRmCmd` | `delete` | なし | `--yes`・`-y` |
| `project brief rm <project>` | brief.go `projectBriefRmCmd` | なし | `delete` | なし (今のまま) |
| `section rm <section>` | sections.go | `delete` | なし | `--yes` (→ `-y` も) |
| `tag rm <tag>` | sections.go | `delete` | なし | `--yes` (→ `-y` も) |
| `searches rm <name>` | searches.go `searchesRmCmd` | `remove`・`delete` | なし | なし (今のまま) |
| `comment delete <comment-gid>` | write.go `commentCmd` | なし | `rm` | `--yes` (→ `-y` も) |
| `time delete <entry-gid>` | timetracking.go | なし | `rm` | `--yes` (→ `-y` も) |

足すのは 4 つ (`task delete`・`project brief delete`・`comment rm`・`time rm`)。足したあと、8 つすべてが `rm` と `delete` の両方で動く。

### 2.2 対象にしないもの

| コマンド | 理由 |
|---|---|
| `task detach <attachment-gid>` (添付の削除) | `rm`・`delete` を別名にすると、同じ `task` の下の `task rm` (タスクの削除) とぶつかる。名前のまま |
| `reset` | 手元のデータ全部を消すもので、1 件を消す動詞ではない。確認のフラグだけ 3 章でそろえる |
| `auth logout`・`git uninstall-hook` | 消すのはトークン・フックで、動詞がすでに決まった形 |
| `outbox discard` | 送っていない変更を取り消す。削除の動詞と混ぜない |
| `task tag --remove`・`task project --remove`・`project fields --remove` など | 付け外しのフラグで、コマンドではない |

### 2.3 見え方 (モック)

```
$ asagao comment --help
Comments

Usage:
  asagao comment [command]

Available Commands:
  add         Comment on a task (Markdown allowed)
  delete      Delete your own comment (cannot be undone)
  edit        Rewrite your own comment (Markdown allowed)

$ asagao comment rm --help   # (抜粋)
Delete your own comment (cannot be undone)

Usage:
  asagao comment delete <comment-gid> --yes [flags]

Aliases:
  delete, rm

Flags:
      --confirm string   …(今のまま)
      --dry-run          Show the changes without making them
  -y, --yes              Delete without asking
```

一覧に出るのは今の名前だけ (cobra は別名を `Aliases:` に出す)。`asagao comment rm 1209… --yes` は `comment delete` と同じに動く。補完 (`asagao completion`) も別名を出す。

## 3. 確認のフラグ

### 3.1 今の形

- `--yes` は 10 か所: `task rm`・`project rm`・`task copy-local --remove-from-asana` (この 3 つは `-y` も)、`section rm`・`tag rm`・`comment delete`・`time delete`・`task detach`・`project fields --remove`・`local send` (送る会話)。
- `reset` だけが `--force` (送っていない変更があっても消す)。`searches save --force` は「同じ名前を上書きする」で、削除の確認ではない。

### 3.2 決めた形

1. **`-y` をそろえる**: `--yes` のある 10 か所すべてに `-y` を付ける。意味は変えない。
2. **`reset --yes`**: `reset` に `--yes` (`-y`) を足し、`--force` は同じ意味のまま残す (どちらか一方で足りる。両方でもよい)。ヘルプは `--yes` を先に書き、`--force` は「`--yes` と同じ (前からの名前)」と書く。エラーの文の「--force を付けて」は「--yes を付けて」に変える (今の出力を変える、この変更でただ 1 つの例外。`reset_test.go` の期待も直す)。
3. `searches save --force` は変えない (上書きの指定で、確認ではない)。

```
$ asagao reset
error: Asana に送っていない変更が 3 件あり、初期化すると消えます。…
今の内容は `asagao outbox list` で見られます。よろしければ --yes を付けて実行してください

$ asagao reset --help
…
Flags:
  -y, --yes     Reset even with changes not sent yet (they are backed up automatically first)
      --force   The same as --yes (the former name)
```

`--force` は cobra のフラグをもう 1 つ定義し、同じ変数に入れる (`BoolVar(&yes, "force", …)`)。`MarkDeprecated` は使わない (警告が出て、今のスクリプトの出力が変わるため)。

## 4. --json のときのエラー

### 4.1 形

```json
{"error":"this deletes task \"引っ越しの見積もり\" (with 2 subtasks)","hint":"run it with --yes to go ahead (--dry-run shows the changes that would be queued)"}
```

- `error` (いつもある): 今 `error: ` のあとに出している文 (`cliMessage(err)`)。言語は今と同じ (`a.lang`)。
- `hint` (`omitempty`): 次に何をすればよいか。分けられるエラーだけに付ける (4.3)。
- **1 行** (インデントなし) にし、標準エラーの **最後の行** に出す。エラーの前に注意の行 (前の名前のフォルダを移せなかった `Note: …`、監査の記録が書けない、など) が標準エラーに出ることがあるため、読む側は最後の行だけを JSON として読めばよい。
- キーは英語の固定の名前。値は今と同じく termsafe を通す (`writeSafeJSON` と同じ `termsafe.JSON`)。

### 4.2 出す先と終了コード

| | 標準出力 | 標準エラー | 終了コード |
|---|---|---|---|
| 成功 (今のまま) | 結果の JSON | 注意の行 (監査の記録が書けない、など) | 0 |
| 書けたが送れなかった (今のまま) | 結果の JSON (`"sent": false`, `"error": "…"`) | | 0 |
| エラー (`--json`、新しい) | なし (それまでに出したものだけ) | 注意の行があればその後に、最後の行にエラーの JSON | 1 |
| エラー (`--json` なし、今のまま) | | `error: …` | 1 |
| `--dry-run` の途中のシグナル (今のまま) | | | 130 |

- エラーの JSON は **標準エラー** に 1 つだけ出す。標準出力は「結果の JSON だけ」のまま保つ。`reportWrite` は結果の JSON を出したあとでエラー (`errBeforeChanged`) を返すことがあり、標準出力に出すと 1 つの出力に JSON が 2 つ並んでしまう。
- 終了コードは今の 1 のまま。0 なら標準出力の JSON、0 でなければ標準エラーの最後の行の JSON を読めばよい。
- 成功の JSON の `"error"` (書けたが送れなかった) とは別のもの: 前者は「手元には書けて、送るのは次の同期」で、コマンドは成功している (今の `agent-guide` の説明のまま)。

```
$ asagao task rm 1209876543210 --json; echo "exit=$?"
{"error":"this deletes task \"引っ越しの見積もり\" (with 2 subtasks)","hint":"run it with --yes to go ahead (--dry-run shows the changes that would be queued)"}
exit=1
$ asagao task rm 1209876543210 --json 2>/dev/null   # 標準出力は空
$ asagao task show 999 --json 2>&1 >/dev/null | tail -n 1 | jq -r .error
task 999: not found
```

### 4.3 hint を分けるエラー

文ごとに扱いを決める。テキスト (`--json` なし) の出し方は、`reset` (3.2) を除いて今の文のまま。

| エラー | `error` | `hint` |
|---|---|---|
| 知らないコマンド (`tUnknownCommand`。cobra の候補 `Did you mean this?…` が入ることがある) | 最後の `\n\n` の前 | 最後の `\n\n` の後 (`Run 'asagao task --help' for usage.`)。root の知らないコマンド (cobra の文、案内なし) は実装で文を確かめて同じ形にそろえる |
| 引数の数 (`tArgsMissing`・`tArgsTooMany`・`tArgsNone`) | 今の文のまま (中に `(see … --help)` がある) | なし (二重にしない) |
| フラグの誤り (pflag の `unknown flag: --jsn` など) | pflag の文 | `asagao <コマンド> --help` を見るよう言う文。**JSON のときだけ** 付け、テキストには足さない (`SetFlagErrorFunc` で包む) |
| `--yes` が要る (`tDeleteAsk`・`tDeleteDeskAsk`・`tDeleteAsana`・`tDeleteLocal`・`tProjectRmYes`・`tSectionAsk`・`tSectionDeskAsk`・`tTagAsk`・`tFieldRemoveAsk`・`tCopyRemoveYes`・`tResetUnsent`) | 「何が起きるか」の部分 | 「よろしければ --yes を付けて…」の部分 |
| `local send` の `--yes` (`tSendNeedsTerminal`・`tSendYesConfirm`) | 今の文のまま | なし (札の手順の説明で、`--yes` を付ければ進むものではない) |
| そのほか | 今の文 | なし |

- `--yes` の組は、テキストでは今と同じ文になるようにつなぐ (日本語は `。`、英語は `; `)。今のエラー文のテストはそのまま通す。`tTagAsk` は `NewN` なので、組にも数で変わる版を用意する。
- 作り: `cli` に `hinted` (`Hint(l i18n.Lang) string` を持つエラー) を置き、上の組はそれを返す `i18n.Errorf` の仲間で作る。JSON にするときは `errors.As` で `hinted` を探す。

### 4.4 --json かどうかの見分けとテストのしかた

- `Execute` を `run(w Wiring, args []string, stdout, stderr io.Writer) int` に分け、`Execute` は `os.Exit(run(w, os.Args[1:], os.Stdout, os.Stderr))` だけにする。テストは `run` を呼んで、標準出力・標準エラー・終了コードを確かめる。
- `run` は root の `--json` の値を読む。フラグの解析で止まったとき (`--jsn` のような誤り) は値が入らないので、渡された `args` の `--` より前に `--json` か `--json=true` (`strconv.ParseBool` で真のもの) があるかでも見る。`--json=false` は数えない。
- `asagao` (TUI)・`asagao mcp` で `--json` を付けて起動に失敗したときも同じ形で出す。

### 4.5 MCP

MCP の道具のエラーは、今も道具の結果のエラー (`isError` と文) で返っていて、変わらない。

## 5. MCP の削除の dry_run

### 5.1 引数と返事

4 つの道具に `dry_run` (`bool`、`omitempty`、説明 `only tell what would be deleted; change nothing`) を足す。`dry_run: true` なら何も消さず、消す対象を返す。返事は `delete_task` と同じく `WriteOutput` を埋め込み、`dry_run: true` と対象を足す (`WriteOutput.DryRun` (項目の dry_run の欄) は外側の `dry_run` の bool が隠す。`DeleteTaskOutput` と同じ作り)。`dry_run` なしの返事は今のまま。

```jsonc
// delete_tag {"tag": "急ぎ", "dry_run": true}
{
  "sent": false,
  "dry_run": true,
  "tag": {"gid": "1208000000000001", "name": "急ぎ", "color": "dark-red", "open_tasks": 3, "tasks": 5},
  "note": "Nothing was deleted. Deleting the tag removes it from 5 tasks in the cache (3 open) and cannot be undone in Asana: show this to the user, and call again without dry_run only if they agree."
}

// delete_section {"project": "新居", "section": "保留", "dry_run": true}
{
  "sent": false,
  "dry_run": true,
  "section": {"gid": "1208000000000002", "name": "保留", "project_gid": "1208000000000003", "project": "新居"},
  "note": "Nothing was deleted. …"
}
// 手元のプロジェクトのセクションなら "local_only": true、gid は desk:…

// delete_time_entry {"gid": "1208000000000004", "dry_run": true}
{
  "task_gid": "1208000000000005",
  "sent": false,
  "dry_run": true,
  "time_entry": {"gid": "1208000000000004", "task_gid": "1208000000000005", "duration_minutes": 90,
                 "duration": "1h30m", "entered_on": "2026-12-07", "created_by": {"gid": "…", "name": "…"}, "pending": false},
  "note": "Nothing was deleted. …"
}

// delete_attachment {"gid": "1208000000000006", "dry_run": true}
{
  "task_gid": "1208000000000007",
  "sent": false,
  "dry_run": true,
  "attachment": {"gid": "1208000000000006", "name": "見積もり.pdf", "host": "asana", "size": 120345,
                 "created_at": "2026-12-01T09:00:00Z", "is_image": false},
  "note": "Nothing was deleted. …"
}
```

- `tag` は `list_tags` の 1 件 (`readmodel.TagCount`)、`time_entry` は `list_time_entries` の 1 件 (`readmodel.TimeEntryView`)、`attachment` は `get_task` の `attachments` の 1 件 (`readmodel.AttachmentView`。`local_path` は出さない) と同じ形にする。`section` は新しい型 `readmodel.SectionOf` (`gid`・`name`・`project_gid`・`project`) に置いた (実装に合わせた)。
- `note` は今の MCP の note と同じく、日本語と英語の組 (`text_notes.go`) で書く。モックは英語の版。
- 名前は Asana から来た文字列で、今の読み取りと同じ道 (store の termsafe) を通る。

### 5.2 dry_run で確かめること

`dry_run` は、本番の呼び出しが書く前に確かめること (下の表) を同じ関数で確かめ、だめなら同じエラーを返す。本番と dry_run が同じ確かめ方を使うよう、確かめる部分を関数に分けて両方から呼ぶ。

ただし、次は dry_run では分からず、本番だけがエラーになりうる (返事の `note` には書かない。文書に書く)。

- 手元でまだ送っていない添付・作業時間で、作る変更が outbox の中で見つからないとき (`ensureStoryCreateQueued` の `ErrNotFound`)。
- 添付のダウンロード済みのファイルが消せないとき (`tAttachmentNotGone`)。
- dry_run と本番の間に、ほかの書き込みや同期で状態が変わったとき。

| 道具 | 確かめること (本番と同じ) | 足す読み取り |
|---|---|---|
| `delete_tag` | タグがある (`ResolveTag`)、プランで使える (`Tags.in`) | `Tags.PlanDelete` (= `Resolve` + `in`) |
| `delete_section` | 読み取り専用でない (`refuseReadOnly`)、ある (`ResolveIn`)。Asana 側はプランで使える (`asanaSections.deleteSection` の `ofSection`)・空・最後でない (`DeleteSectionLocal`)。手元側は desk が使える (`Desk.ready`)・書ける (`writableSection`)・空・最後でない (`DeskDeleteSection`) | `Sections.PlanDelete`。`sectionBackend` に `checkDelete(ctx, g)` を足し、Asana 側・手元側それぞれ上の判定をまとめる。空・最後の判定は store の削除の関数 (削除を積んだタスクは数えない) から読む部分を分け、本番の削除もそれを使う |
| `delete_time_entry` | 記録がある、プランで使える (`AvailableFor`) | `TimeTracking.PlanDelete` (= `Entry` + `AvailableFor`) |
| `delete_attachment` | 添付がある | `Copies.PlanDetach`。store の `GetAttachment` (`AttachmentView`) には親のタスクが無いので、添付と `parent_gid` を読む関数を store に足す |

`--allow-write` (#188) で許されていない道具は今どおり並ばないので、`dry_run` も使えない。

### 5.3 確認札と `[write] require_confirm`

削除の `dry_run` は **札 (`confirm`) を返さず、`confirm` も受けない**。`delete_task`・`delete_local_project` と同じ形にする。

- `require_confirm` の対象は「項目の値」と「コメント」(追加・書き直し・削除) で、コメントの削除 (`delete_comment`) だけは札を返す。コメントは相手に見える文面で、「確かめた文面のまま」消す・書くことに意味があるため。
- 4 つの道具 (タグ・セクション・作業時間・添付) は文面を扱わない。「何が消えるか」を見せれば足り、`delete_task`・`delete_local_project` と同じ扱いにそろえる。
- だから `require_confirm` が有効でも、4 つの道具は今どおり札なしで消せる。docs/mcp.md の「必須の対象」の一覧は変えず、「削除の `dry_run` は札を返さない」と 1 行足す。

### 5.4 監査の記録とフック

- `audit.go` の `dryRunTools` に 4 つを足す。`dry_run` で失敗した呼び出しを「断られた書き込み」として記録しないため (#204 の決まり)。
- フック `hook allow-local-only` は変えない (`delete_task` の `dry_run` も許していない)。Claude Code は今どおり毎回聞く。

### 5.5 説明

4 つの説明に `delete_task` と同じく「先に dry_run で消える対象を見て、利用者に確かめる」と足す。`delete_tag` は今の「list_tags で数を伝える」を「dry_run で数を伝える」に変える。

## 6. TUI

変えない。TUI は人の入り口で、別名も `--json` もない。削除の前の確認は、すでに消す対象を見せている。

| 削除 | TUI |
|---|---|
| タグ | 「やめる」が先頭の確認。外れるタスクの数を出す (`tTagDeleteAsk`) |
| セクション | 「やめる」が先頭の確認。名前を出す |
| 作業時間の記録 | 「やめる」が先頭の確認 |
| 添付 | TUI に削除はない (今回も足さない) |

## 7. 文書

- docs/cli.md: 削除のコマンドの別名 (2.1 の表を短く)、`-y`、`reset --yes`、`--json` のエラーの形と出す先・終了コード。
- docs/mcp.md: 4 つの道具の `dry_run`、札を返さないこと。
- docs/agents.md と `agent-guide`: 「`--json` のエラーは標準エラーの最後の行に 1 行の `{"error","hint"}`、終了コードは 1」を 1 行。
- どれも docs/en/ の版も同じコミットで直す。

## 8. テスト

- CLI 別名: 2.1 の 8 つが `rm`・`delete` の両方で動く (表で回す)。`task detach` に別名が無いこと。
- `-y`: 10 か所で `-y` が `--yes` と同じ。`reset` の `--yes`・`-y`・`--force` がどれも送っていない変更を消して進む。
- `--json` のエラー (`run` を呼ぶ): 標準出力が空で、標準エラーの最後の行が 1 行の JSON (`error` あり、`hint` は 4.3 の表のとおり)、終了コード 1。注意の行が先に出る場合も最後の行が JSON。`--json=false` では JSON にしない。使い方の誤り・フラグの解析の誤り (`--jsn`)・`--yes` が要る・見つからない。`--json` なしは今の文のまま (今のテストが通る)。制御文字を含むエラーが JSON でエスケープされる。結果の JSON を出したあとのエラー (`errBeforeChanged`) で、標準出力の JSON が 1 つのまま。
- MCP: 4 つの `dry_run` が何も積まない (outbox・手元のデータが変わらない) こと、5.1 の形、5.2 のエラーが本番と同じこと (空でないセクション、最後のセクション、無いタグ、プランで使えないタグ・セクション・記録、書けない手元のプロジェクトのセクション)。手元のセクションの dry_run が `local_only: true` を返すこと。`require_confirm` が有効でも札なしで消せること。`dry_run` の失敗が監査に「断られた」と残らないこと。

## 9. 決めること

1. **`reset` の確認のフラグ**: (a) `--yes` (`-y`) を足し、`--force` を同じ意味の別名として残す — おすすめ。ほかの削除と同じ `--yes` で通り、今のスクリプトも動く。(b) 今のまま `--force` だけにし、違いを文書に書く。
2. **`-y` を `--yes` のある 10 か所すべてに付けるか**: (a) 付ける — おすすめ。今は 3 か所だけで、どこで効くか覚えられない。ぶつかる短いフラグは無い (実装で確かめる)。(b) 今のまま。
3. **`--json` のエラーの出す先**: (a) 標準エラーの最後の行に 1 行で — おすすめ。標準出力は結果の JSON だけのまま保て、結果を出したあとのエラー (4.2) で JSON が 2 つ並ばない。(b) 標準出力 (スクリプトが 1 つの流れだけを読めばよい。そのかわり 4.2 の場合に別の扱いが要る)。
4. **`hint` を付ける範囲**: (a) 4.3 の表のとおり (知らないコマンド・フラグの誤り・`--yes` が要るエラー) — おすすめ。エージェントが次の一手を取り出せるのはこの 3 つで、今の文を分けるだけで済む。(b) 使い方の誤りだけ (`--yes` の文は `error` に全部入れる)。(c) `hint` を付けない (`error` だけ)。
5. **MCP の削除の `dry_run` に確認札を付けるか**: (a) 付けない。`delete_task` と同じく対象を返すだけで、`require_confirm` の対象にも入れない — おすすめ (5.3)。(b) コメントと同じく `confirm` を返して受け、`require_confirm` の対象に入れる (`delete_task`・`delete_local_project` もそろえる必要が出て、この Issue より広がる)。

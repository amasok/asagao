# 設計 (まとめと理由): write_batch・batch run と理由のコメント

design.md 1 章の「まとまりの作り方」「一部の失敗」「理由」の中身。

## 1. 1 回の呼び出しで複数を渡す (開いて閉じる形を採らない理由)

| | (A) 1 回の呼び出しで複数 | (B) 開いて閉じる |
|---|---|---|
| 承認の単位 | 今の「1 回の呼び出し = 1 つの承認」のまま。呼び出しの終わりで封をする | 呼び出しをまたいで 1 つの承認に足す。`begin` の id を各書き込みに渡す (MCP の引数、CLI は環境変数など) |
| 閉じ忘れ | 起きない | エージェントが落ちる・忘れると、`SealAfter` まで人が承認できない |
| 途中の失敗 | 全部を確かめてから積み、積む途中で断られたら全部を取り下げる (3 章) | 失敗した書き込みの前の分が積まれたまま残る。エージェントが続けるか捨てるかを選ぶ |
| エージェントの書き方 | 先に全部を組み立てる。作るタスクは `ref` で指す | 今の道具を順に呼べる |
| 詐称・混入 | 呼び出しの中だけ | 同じ書き手の名前のほかのプロセスが id を知れば足せる |

推し A。エージェントは、作業の計画を立ててから 1 回で渡せる (Claude Code などは 1 回の道具の呼び出しに配列を書ける)。

## 2. 道具とコマンド

### 2.1 MCP `write_batch`

```json
{
  "reason": "v1.0 の作業をマイルストーンの下にまとめます。\n期日は Issue #120 の予定 (12/26) に合わせました。",
  "writes": [
    {"op": "create_task", "ref": "m1", "group": "v1",
     "args": {"name": "v1.0 リリース", "project": "1201111111111", "resource_subtype": "milestone", "due_on": "2026-12-26"}},
    {"op": "set_parent", "group": "v1", "args": {"gid": "1209876543210", "parent": "$m1"}},
    {"op": "set_parent", "group": "v1", "args": {"gid": "1209876543211", "parent": "$m1"}},
    {"op": "update_task", "args": {"gid": "1209876543210", "due_on": "2026-12-24"}},
    {"op": "add_comment", "args": {"gid": "1209876543210", "text": "マイルストーン v1.0 に入れました"}}
  ],
  "dry_run": false,
  "confirm": "…"
}
```

答え (承認が要るとき):

```json
{
  "sent": false, "awaiting_approval": true, "approval_id": "apv_k3m9…", "fingerprint": "3f9a1c0e7b2d",
  "writes": [
    {"n": 1, "op": "create_task", "ref": "m1", "gid": "local:7c1d…", "seqs": [1]},
    {"n": 2, "op": "set_parent", "gid": "1209876543210", "seqs": [2]},
    {"n": 3, "op": "set_parent", "gid": "1209876543211", "seqs": [3]},
    {"n": 4, "op": "update_task", "gid": "1209876543210", "seqs": [4]},
    {"n": 5, "op": "add_comment", "gid": "1209876543210", "seqs": [5]}
  ],
  "reason_kept": true,
  "note": "ユーザーが asagao の TUI で承認するまで待ちます。…"
}
```

- **言葉**: 「件」はエージェントが渡した書き込み 1 つ (`writes[]` の 1 つ、番号 `n`)。「行」は承認の中の outbox の行 (番号 `seq` = `approval_seq`)。1 件が 0〜複数の行になる (`update_task` のタグとフィールドは複数の行、前の件と同じ欄は前の行にまとまる)。答えの `seqs` はその件が入った行の番号、前の件の行にまとまったときは `folded_into: <seq>`、変える値が無かった件は `seqs: []`。`get_approval` の `ops[]` には、その行を作った件の番号 `input_n` (まとまった行は最初の件) を載せる。TUI の `[n]` は行の番号 (`seq`)。
- `writes` は 1〜50 件。`op` は `create_task`・`update_task`・`move_task`・`set_parent`・`add_comment` だけ (どれもタスクへの書き込みで、マイルストーンは `create_task`・`update_task` の `resource_subtype`)。
- `args` は同じ名前の道具の引数の一部 (2.3)。各道具の `dry_run`・`confirm`・`local_only` は `args` に書けない (書けば断る)。
- `dry_run: true` は何も書かず、全部を確かめて、積む予定 (各件の種類・対象・変える欄) を返す。`[write] require_confirm` のとき、コメント・カスタムフィールドを含むまとめは、まとめの dry run が返す `confirm` (まとめ全体の中身から作る) を求める。
- `--read-only` では出さない。`--pull-only` では隠さない (outbox を通るので、ほかの書き込みと同じく積むだけで送らない)。
- **許可 (`--allow-write`)**: `write_batch` を `internal/mcpserver/allow.go` の `writeTools` に足す。`--allow-write` のときは、`write_batch` を名前で許したときだけ出す (`*` か、5 種類の道具を許しただけでは出さない)。出したときも、中の各件を、その `op` の道具を呼んだときと同じ `WriteAllow` の確かめ (`AllowsTool(op)`・`checkUpdateArgs`・`createAllowed`・`fieldValuesAllowed`) で、前もっての確かめ (3 章の 1) の中で見る。許されない件があれば「n 件目の update_task (custom_fields) は許されていません」と答え、何も書かない。`app.Batch` は許可を知らず、`BatchInput.Allow func(n int, w BatchWrite) error` を mcpserver が渡す (CLI は `--allow-write` が無いので渡さない)。文書と案内に「`write_batch` を許すと、5 種類の書き込みを、それぞれの許可の範囲で使える」と書く。
- 道具の説明と案内に「承認が要るとき、全部が 1 つの承認になる」「人は承認の前に書き換え・外す・欄や行を足すことがある。結果は `get_approval` で読む」「人が足した行は `input_n` を持たず、答えの `writes[].seqs` のどれとも対応しない。そのときは `edited: true` が立つ」と書く。

### 2.2 CLI `asagao batch run`

```sh
asagao batch run --file plan.json [--reason TEXT | --reason-file PATH|-] [--dry-run] [--json]
asagao batch run --file - < plan.json
```

- `plan.json` は `write_batch` の引数と同じ形 (`writes`・`reason`・`confirm`)。`--reason` は `reason` より先。`--file -` と `--reason-file -` は同時に使えない。`--file` は 1 MiB + 1 バイトまで、`--reason-file` は 8 KiB + 1 バイトまでを `io.LimitReader` で読み、超えたら断る。`-` 以外は普通のファイルだけ (`Lstat` でシンボリックリンク・FIFO・デバイスを断る)。全体の大きさの上限 (1 MiB) は `app.Batch` が持ち、MCP の引数にも同じく効く (3 章の 1)。
- `--dry-run` は全体のフラグと同じ (積む予定を出し、本物の store に何も足さない)。
- 文字の出力:

```
承認待ちに積みました (apv_k3m9…、指紋 3f9a1c0e7b2d、5 件)。ユーザーが TUI で承認します
  1 create_task  local:7c1d…  (m1)
  2 set_parent   1209876543210
  3 set_parent   1209876543211
  4 update_task  1209876543210
  5 add_comment  1209876543210
理由を残しました (2 行)
```

- `--json` は MCP の答えと同じ項目。`cli:agent` を名乗るかどうかによらず、`--require-approval`・設定に従う (今の決まり)。

### 2.3 `args` の項目

前もって確かめられるよう、名前で探す引数は受けず、gid か `$<ref>` だけにする (名前で探すと、確かめた後に別のものに当たりうる)。

| op | 受ける項目 | `$ref` を書ける所 |
|---|---|---|
| `create_task` | `name` (要る)・`project`・`section`・`parent`・`notes` (Markdown)・`due_on`・`start_on`・`assignee` (gid・`me`)・`resource_subtype`・`custom_fields` (gid → 値) | `parent` |
| `update_task` | `gid` (要る)・`name`・`notes`・`due_on`・`start_on`・`completed`・`assignee`・`resource_subtype`・`custom_fields` | `gid` |
| `move_task` | `gid`・`project`・`section`・`insert_before`・`insert_after` | `gid`・`insert_before`・`insert_after` |
| `set_parent` | `gid`・`parent` (空で外す)・`insert_before`・`insert_after` | すべて |
| `add_comment` | `gid`・`text` (Markdown) | `gid` |

- **組 (`group`)**: どの件にも任意で付けられる組の名前。1〜64 文字の英数字と `-`・`_`・`.` だけ (`^[A-Za-z0-9._-]{1,64}$`)。ほかの文字 (空白・制御文字・英数字以外の文字) は断り、何も書かない。組は 1 つのまとめの中だけで意味を持ち、ほかのまとめの同じ名前とは関係しない。一緒でないと意味がない書き込み (マイルストーンとその下に入れるタスクなど) に同じ組を付けると、人が承認の前に 1 行を外す (`x`) とき、同じ組の行もすべて一緒に外れ、戻す (`u`) ときも組ごと戻る (design-edit.md 3.2)。保存は承認の `edits.groups` (行の番号 → 組の名前の一覧。前の件の行にまとまった件の組も足す)。答えの件に `group`、`get_approval`・`approval show --json` の行に `groups` を載せる。TUI・web・`approval show` は組のある行に「組 v1」を出す (名前は termsafe と見える形を通す)。人の入り口は組の名前を書き換えない。
- `ref` は `create_task` だけに付けられ、`^[a-z][a-z0-9_]{0,15}$`。同じまとめの中で 1 回だけ。`$<ref>` は前の件で定めたものだけ (先の件・無い名前は断る)。
- 日付は `internal/dates` の書き方 (絶対と相対)。前もっての確かめで絶対の日付に直し、積む値はそれ。
- 対象 (`gid`・`project`・`section`・`parent`) はキャッシュにある Asana のものだけ。`desk:` (ローカル) と GitHub は断る。1 つのまとめは 1 つのワークスペース (承認の `scope` は 1 つ)。

## 3. 確かめと積み方

`app.Batch.Run(ctx, in)` が MCP と CLI の共通の道 (`internal/app/batch.go`)。

1. **前もって全部を確かめる** (何も書かない): 全体の大きさ (JSON で 1 MiB)・件数・`op`・項目・`ref` の定めと使い方・日付・対象がキャッシュにあるか・ワークスペース・名前や本文の上限 (今の書き込みの確かめと同じ関数)・許可 (`Allow`、2.1)・理由 (5 章)。1 つでも誤りなら、`n` 件目と理由を返して何もしない。
   - **件どうしのつながり**: `ref` ごとに仮の状態 (ワークスペース・プロジェクト・種類 (`resource_subtype`)・親・期日と開始日) を持ち、あとの件はキャッシュのタスクと同じようにそれを見て確かめる (例: `$m1` を親にする件は `$m1` のワークスペースと同じか、マイルストーンの `$m1` に開始日を付ける件は断る)。キャッシュのタスクも、前の件が変えた値 (`update_task` の種類・日付、`set_parent` の親) を仮に当てて見る。
   - **書くときにしか分からないもの** (前もっての確かめを通っても、2 で断られうる): その間に別のプロセスがキャッシュを変えた (タスクが消えた・同期で親が変わった)、store の決まり (人の未送信の行を打ち消せない、ほかの承認が同じ行を持つ、`ErrFold`)、親子が輪になる (`set_parent` の祖先の確かめは書くときにする)、ディスクと store のエラー。仕様にこの並びを書く。
2. **順に書く**: 各件を今のユースケース (`CreateTask`・`UpdateTask`・`Move`・`SetParent`・`AddComment`) で、同じ ctx (同じ `approval.Decision`) で呼ぶ。`$ref` は、それまでの件が返した gid (`local:` の仮の gid) に置き換える。
3. **承認が要るとき、全部か無しか**:
   - `app.Batch` は `Decision` に `Building: true` と理由 (`Rationale`) を入れる。store の `createApprovalTx` は承認の行を作るときに `building = 1` と `rationale` を一緒に書く (理由を後から書く隙間を作らない。`SetApprovalRationale` は置かない)。
   - `building` は 3 つの値を持つ: `0` 組み終えた (普通の承認)、`1` 組み立て中、`2` 組み立てに失敗した (自動では消せなかった)。`1`・`2` の承認は、封をしてあっても `Prepare`・`Approve`・web の一覧の承認の対象にしない (store の `approvable` の条件に `building = 0` を足す)。
   - 2 が全部通ったら、`Batch` が `FinishBatch(ctx, id, seqs)` を呼ぶ。`seqs` は 2 で各件が返した行の番号 (まとまった件は `folded_into` の行) のすべて。store は 1 つのトランザクションで、承認がまだ `building = 1` であることを確かめてから `building = 0` にし、`seqs` のうち残っている行の `input_n` を覚える。行が無いのは、同じまとめのあとの件がその行を消したとき (値を元に戻した・タスクを元の場所に戻した、など) だけなので (呼び出しの承認の行はほかの書き込みからは消せない)、欠けた行は `input_n` に載せないだけにする。途中で別のプロセスに取り下げられていれば (承認の状態が変わっている) エラーにする (「まとめは書いている途中で取り下げられました (時間が掛かりすぎました)。何も積んでいません」)。`building = 2` にされていれば、取り下げの鍵を取り消さずに「承認できない状態で残りました」と答える。`FinishBatch` は `context.WithoutCancel(ctx)` で呼ぶ。そのあと `EndApproval` で封をする。
   - **取り下げ** (`AbandonApproval(context.WithoutCancel(ctx), id)`、2 の途中で断られたとき): その呼び出しの Queue の ctx で、組み立て中の自分の承認だけを扱う。まず外す (design-edit.md 3.2) のと同じ `entryClosureTx` で、承認の行が作るタスクを指す outbox のすべての行と手元のサブタスクを推移的に集める。
     - 集めたものがすべてこの承認の中なら、捨てるのと同じく行を消してキャッシュを元に戻す。承認の行は消さず、`state = 'abandoned'`・`building = 0` にして残す (id を覚えておくため。次の項)。答えは「n 件目で断られました。何も積んでいません」。
     - **承認の外が関わるなら** (そのあいだに利用者が手元のサブタスクやコメントを足した、など) 自動では消さない。`building = 2` にして残し、答えは「n 件目で断られました。積んだものは承認できない状態で残しました。TUI で捨ててください」。
   - **同じ id を作り直さない**: 取り下げた承認の行は `abandoned` で残るので、同じ id の続きの書き込みは `queueOp` の今の確かめ (`state <> awaiting_approval` → `approval.ErrSealed`) で断られ、`createApprovalTx` は同じ id の行を作らない。`createApprovalTx` は念のため、同じ id の行があれば (状態によらず) 断る。`abandoned` の承認は `approval list --all` に「取り下げ」として出し、`discarded` と同じく片付ける。取り下げの id は取り消しの一覧 (`approval.key` の隣) にも書く。
   - プロセスが落ちたとき・取り下げの書き込みが失敗したときは、承認は `building = 1` のまま残り、承認できない。`SealStaleApprovals` は、`SealAfter` より古い `building = 1` の承認を、封の有無によらず (取り下げに失敗した呼び出しも、終わるときに封をする) 封をせずに上の取り下げと同じ道で扱う (書き手は `system`)。取り下げに失敗した答えは「n 件目で断られ、積んだものを取り下げられませんでした。承認はできず、しばらくすると自動で取り下げます」。承認の外が関われば `building = 2` にする。#292 の `approval_rejected` は出さない (承認依頼にならなかったもの)。
   - **組み立てに失敗したまとめ** (`building = 2`): TUI の承認待ちの一覧に `組み立てに失敗したまとめ (承認できません)` として出し、`enter` で中身 (行と、関わる承認の外のもの) を見て、`d` で捨てる。捨てる前に、消えるものを名前で並べて確かめる:

```
 このまとめを捨てると、次のものも消えます:
   手元のサブタスク「文言の確認」(local:…)  ― あなたが足したもの
   コメント「確認お願いします」(local:… へ)  ― あなたが書いたもの
 捨てますか? y/n
```

     `y` で今の `Discard` (承認の外のものも `discardLocalTask` で消す)。web・CLI・MCP には出さない (`approval list --all` には状態 `build_failed` で出す)。
4. **承認が要らないとき** (`off`、「決めること」9): 1 を通ったら順に書き、途中で断られたらそこで止め、答えの `writes[]` に書いた件 (`done: true`、作った件は `ref` と gid)、断られた件 (`error`)、していない件 (`done: false`) を載せる。作ったタスクの `ref` と gid の対応は必ず載せる (エージェントが続きを書き直せるよう)。理由は残さない (答えに `reason_kept: false`)。push はまとめの終わりに 1 回。
5. 書き込みの記録 (#190): 行ごとの `queued` は今と同じ (件ではなく行の数だけ。`tool: "write_batch"`)。1 で断ったときは `refused` を 1 行 (`write_batch`、何件目か)。3 で取り下げたときは、書いた `queued` の行ごとに `result: "discarded"`・`reason.code: "batch_abandoned"` を書く。

## 4. 承認の要約と一覧

- 要約 (`approval.Summary`) は、対象が 2 つ以上なら「<1 件目の名前> ほか N 件: <変える欄>」(N は 1 件目と違う対象の数)。要約は理由から作らない。
- 一覧の 1 件 (`ApprovalItem`) に `ops` (件数) と `has_rationale`・`edited` (真偽) を足す。理由の文そのものは一覧に出さない (TUI の一覧だけ、1 行目を薄く出す: design-edit.md 1 章のモック)。

## 5. 理由のコメント

- **受ける形**: 文字列。前後の空白を落とし、空なら無いのと同じ。
- **役目**: 理由は「この書き込みを承認してほしい理由」だけ。計画そのものの承認や、まとめの外のことの承認の役目は持たない。案内 (agent guide・MCP の説明・`approvalInstructions`) と画面の枠の見出し (「承認してほしい理由」) で、そうはっきり書く。
- **上限**: 500 文字 (rune) かつ 20 行 (行の区切り `\n`・U+2028・U+2029 の数 + 1)。バイトで先に見て (`len(s) > 4*500` ならすぐ断る)、超えたら断る。切らない。
- **断る文字**: 正しくない UTF-8、C0 の制御文字 (改行 `\n` とタブを除く。`\r` も断る)、DEL、C1 (U+0080〜U+009F)。断りの文は何文字目の何 (`U+001B`) かを言う。
- **残す文字**: 双方向の書式文字 (U+202A〜U+202E・U+2066〜U+2069)・見えない文字 (U+200B など)・タグ文字 (U+E0000〜U+E007F)・異体字セレクタ (U+FE00〜U+FE0F・U+E0100〜U+E01EF) は残す。アラビア文字・絵文字などの正しい文に要ることがあるため。出すときに見える形 (`⟨U+E0041⟩`) にする。`visible` がタグ文字と異体字セレクタをまだ見える形にしていなければ、この変更で足す (絵文字の直後の U+FE0F だけは残す)。U+2028・U+2029 は出すときに改行として扱い、行の頭に `│` を付ける。
- **どこに出すか**: TUI の承認待ちの画面と下の枠、web の承認の画面、`approval show` (文字と `--json` の `rationale`)、`get_approval` の `rationale`。
- **出さない所**: `approval list`・`list_approvals` (`has_rationale` だけ)、`desk_activity`・`watch --jsonl`・`list_local_activity`、書き込みの記録 (#190 の監査のファイル)、`asagao web` の一覧の要約。
- **変えられない**: 承認の行を作るときに一緒に書き (3 章の 3)、そのあとはエージェントも人も変えない (書く口を置かない)。人の書き換えでも残す。

## 6. 理由の見せ方

TUI (全画面と下の枠の先頭):

```
 承認 apv_k3m9… (1/1)                                         書き手 mcp:claude
 積んだ時刻 2026-12-18 10:02   呼び出し write_batch   ワークスペース 開発チーム   5 件
 ┌ 理由 (mcp:claude が書いた文。asagao は中身を確かめていません) ──────────────
 │ v1.0 の作業をマイルストーンの下にまとめます。
 │ 期日は Issue #120 の予定 (12/26) に合わせました。⟨U+202E⟩
 └───────────────────────────────────────────────────────────────────
```

- 枠の見出しの書き手は `created_by` (入り口が決めた値)。文の各行の頭に `│ ` を付け、折り返した行にも付ける。文は `visible` を通す。下の枠で入りきらないときは 3 行で切り、`(理由はあと 4 行。enter で全画面)` を出す。全画面では全部を出す。
- web: 同じ見出しと、`<pre>` ではなく段落の枠に文字として入れる (テンプレートのエスケープ。双方向の書式文字は TUI と同じ置き換えで見える形に)。
- CLI `approval show`:

```
承認 apv_k3m9…  承認待ち  mcp:claude  2026-12-18 10:02  write_batch  5 件
理由 (mcp:claude が書いた文):
  │ v1.0 の作業をマイルストーンの下にまとめます。
  │ 期日は Issue #120 の予定 (12/26) に合わせました。
```

## 7. 送信の一部の失敗の見せ方

送り方は変えない (design.md 1 章)。TUI の一覧と画面で、`failed`・`held` のまとめに送れた行の数 (`送った 2/5` は 5 行のうち 2 行) を出す。

```
   [ ] apv_k3m9…  mcp:claude   12/18 10:02  5 件  v1.0 リリース ほか 2 件: 作る, 親, 期日
       失敗 (送った 2/5): 3 件目 set_parent: Asana が断りました (403)
```

全画面では送れた行の見出しに `送った`、送る途中で止まった行に `送ったかもしれない` を付け、どちらも書き換え・外す対象にしない (design-edit.md 3.1)。`a` で残りを承認し直す (`Prepare` が送れた件は承認した写しの値で見せる、今の決まり)。

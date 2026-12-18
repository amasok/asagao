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
    {"op": "create_task", "ref": "m1",
     "args": {"name": "v1.0 リリース", "project": "1201111111111", "resource_subtype": "milestone", "due_on": "2026-12-26"}},
    {"op": "set_parent", "args": {"gid": "1209876543210", "parent": "$m1"}},
    {"op": "set_parent", "args": {"gid": "1209876543211", "parent": "$m1"}},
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
    {"n": 1, "op": "create_task", "ref": "m1", "gid": "local:7c1d…"},
    {"n": 2, "op": "set_parent", "gid": "1209876543210"},
    {"n": 3, "op": "set_parent", "gid": "1209876543211"},
    {"n": 4, "op": "update_task", "gid": "1209876543210"},
    {"n": 5, "op": "add_comment", "gid": "1209876543210"}
  ],
  "reason_kept": true,
  "note": "ユーザーが asagao の TUI で承認するまで待ちます。…"
}
```

- `writes` は 1〜50 件。`op` は `create_task`・`update_task`・`move_task`・`set_parent`・`add_comment` だけ (どれもタスクへの書き込みで、マイルストーンは `create_task`・`update_task` の `resource_subtype`)。
- `args` は同じ名前の道具の引数の一部 (2.3)。各道具の `dry_run`・`confirm`・`local_only` は `args` に書けない (書けば断る)。
- `dry_run: true` は何も書かず、全部を確かめて、積む予定 (各件の種類・対象・変える欄) を返す。`[write] require_confirm` のとき、コメント・カスタムフィールドを含むまとめは、まとめの dry run が返す `confirm` (まとめ全体の中身から作る) を求める。
- `--read-only` では出さない。道具の説明と案内に「承認が要るとき、全部が 1 つの承認になる」「人は承認の前に書き換え・外すことがある。結果は `get_approval` で読む」と書く。

### 2.2 CLI `asagao batch run`

```sh
asagao batch run --file plan.json [--reason TEXT | --reason-file PATH|-] [--dry-run] [--json]
asagao batch run --file - < plan.json
```

- `plan.json` は `write_batch` の引数と同じ形 (`writes`・`reason`・`confirm`)。`--reason` は `reason` より先。`--file -` と `--reason-file -` は同時に使えない。読むのは 1 MiB まで (超えたら読まずに断る)。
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

- `ref` は `create_task` だけに付けられ、`^[a-z][a-z0-9_]{0,15}$`。同じまとめの中で 1 回だけ。`$<ref>` は前の件で定めたものだけ (先の件・無い名前は断る)。
- 日付は `internal/dates` の書き方 (絶対と相対)。前もっての確かめで絶対の日付に直し、積む値はそれ。
- 対象 (`gid`・`project`・`section`・`parent`) はキャッシュにある Asana のものだけ。`desk:` (ローカル) と GitHub は断る。1 つのまとめは 1 つのワークスペース (承認の `scope` は 1 つ)。

## 3. 確かめと積み方

`app.Batch.Run(ctx, in)` が MCP と CLI の共通の道 (`internal/app/batch.go`)。

1. **前もって全部を確かめる** (何も書かない): 件数・`op`・項目・`ref` の定めと使い方・日付・対象がキャッシュにあるか・ワークスペース・名前や本文の上限 (今の書き込みの確かめと同じ関数)・理由 (5 章)。1 つでも誤りなら、`n` 番目と理由を返して何もしない。
2. **順に書く**: 各件を今のユースケース (`CreateTask`・`UpdateTask`・`Move`・`SetParent`・`AddComment`) で、同じ ctx (同じ `approval.Decision`) で呼ぶ。`$ref` は、それまでの件が返した gid (`local:` の仮の gid) に置き換える。
3. **承認が要るとき、全部か無しか**: 2 の途中で断られたら (1 で見つけられない理由: その間にキャッシュが変わった、など)、`Batch` は store の `AbandonApproval(ctx, id)` を呼ぶ。これは、その呼び出しの Queue の ctx で、封をしていない自分の承認だけを、捨てるのと同じく行を消してキャッシュを元に戻し、承認の行も消す。答えは「n 番目で断られました。何も積んでいません」。
4. **承認が要らないとき** (`off`、「決めること」9): 1 を通ったら順に書き、途中で断られたらそこで止め、「1〜2 は書きました (送ります)。3 で断られ、4〜5 はしていません」と答える。理由は残さない (答えに `reason_kept: false`)。push はまとめの終わりに 1 回。
5. 終わったら今と同じく `EndApproval` で封をする。理由は 2 が終わって封をする前に `approvals.rationale` に書く (store の `SetApprovalRationale`: その呼び出しの Queue の ctx で、封をしていない自分の承認だけ。積んだ行が無く承認ができていなければ書かない)。

## 4. 承認の要約と一覧

- 要約 (`approval.Summary`) は、対象が 2 つ以上なら「<1 件目の名前> ほか N 件: <変える欄>」(N は 1 件目と違う対象の数)。要約は理由から作らない。
- 一覧の 1 件 (`ApprovalItem`) に `ops` (件数) と `has_rationale`・`edited` (真偽) を足す。理由の文そのものは一覧に出さない (TUI の一覧だけ、1 行目を薄く出す: design-edit.md 1 章のモック)。

## 5. 理由のコメント

- **受ける形**: 文字列。前後の空白を落とし、空なら無いのと同じ。
- **上限**: 2,000 文字 (rune) かつ 20 行 (改行の数 + 1)。バイトで先に見て (`len(s) > 4*2000` ならすぐ断る)、超えたら断る。切らない。
- **断る文字**: 正しくない UTF-8、C0 の制御文字 (改行 `\n` とタブを除く。`\r` も断る)、DEL、C1 (U+0080〜U+009F)。断りの文は何文字目の何 (`U+001B`) かを言う。
- **残す文字**: 双方向の書式文字 (U+202A〜U+202E・U+2066〜U+2069)・見えない文字 (U+200B など) は残す。アラビア文字などの正しい文に要ることがあるため。出すときに見える形にする。
- **どこに出すか**: TUI の承認待ちの画面と下の枠、web の承認の画面、`approval show` (文字と `--json` の `rationale`)、`get_approval` の `rationale`。
- **出さない所**: `approval list`・`list_approvals` (`has_rationale` だけ)、`desk_activity`・`watch --jsonl`・`list_local_activity`、書き込みの記録 (#190 の監査のファイル)、`asagao web` の一覧の要約。
- **変えられない**: 封のあとは、エージェントも人も変えない (store が断る)。人の書き換えでも残す。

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

送り方は変えない (design.md 1 章)。TUI の一覧と画面で、`failed`・`held` のまとめに送れた件数を出す。

```
   [ ] apv_k3m9…  mcp:claude   12/18 10:02  5 件  v1.0 リリース ほか 2 件: 作る, 親, 期日
       失敗 (送った 2/5): 3 件目 set_parent: Asana が断りました (403)
```

全画面では送れた件の見出しに `送った` を付け、その件は書き換え・外す対象にしない。`a` で残りを承認し直す (`Prepare` が送れた件は承認した写しの値で見せる、今の決まり)。

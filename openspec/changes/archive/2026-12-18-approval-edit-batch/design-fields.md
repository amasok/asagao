# 設計 (全部の欄): 書き換えられる欄と、欄ごとの確かめ

ユーザーの決定 (2026-12-18): 書き換えられるのは、承認待ちに入りうる書き込みの欄すべて。この文書は、行の種類ごとの欄、欄の型ごとの確かめ、TUI と web での入れ方を決める。基本の欄 (名前・説明・日付・完了・本文) の流れは design-edit.md、web の守りと画面は design-web-edit.md。

## 1. 決めたこと

- **書き換えるのは「値」で、行の「対象」は変えない**。`update_task` の対象のタスク、`set_custom_field` のフィールド、`add_comment` を書くタスクは変えない (別のものを変えたいなら、外して自分で書く)。行の値が別のものを指すとき (タグを足す行のタグ、フォロワーの人、移す先のプロジェクト・セクション、親、依存の相手) は、その値を書き換えられる。
- **欄を足せる** (ユーザーの決定、2026-12-18): エージェントが書いていない欄も、その行の種類で Asana に送れる欄なら人が足せる (6 章)。行の種類と対象は変えない。消す (その欄を変えないことにする) のは、`update_task`・`create_task`・`update_project` の任意の欄だけ (行に欄が 1 つも残らないなら外すを勧めて断る)。
- **書き換えられない行** (外すだけ): 消す行 (`delete_task`・`delete_story`・`delete_section`・`delete_tag`・`delete_attachment`・`delete_time_entry`)、`upload_attachment` (ファイルの中身)、`mark_notification`、`add_field_setting`・`remove_field_setting`、`duplicate_task` の元、`github.add_to_project`。どれも値が「どれを」だけで、変えると別の書き込みになるため。

## 2. 行の種類ごとの欄

| 行の種類 | 書き換えられる欄 | 型 (3 章) |
|---|---|---|
| `create_task` | `name`・`notes`・`due_on`・`start_on`・`completed`・`liked`・`assignee`・`resource_subtype`・`approval_status`・`custom_type`・`custom_type_status_option`・`project`・`section`・`parent`・`custom_fields` の各値 | 文・長文・日付・真偽・人・選ぶ (種類・承認・カスタムタイプとその状態)・プロジェクト・セクション・タスク・フィールド |
| `update_task` | `name`・`notes`・`due_on`・`start_on`・`completed`・`liked`・`assignee`・`resource_subtype`・`approval_status`・`custom_type`・`custom_type_status_option` | 同上 |
| `move_task` | `project`・`section`・`insert_before`・`insert_after` | プロジェクト・セクション・タスク (並び) |
| `set_parent` | `parent`・`insert_before`・`insert_after` | タスク・タスク (並び) |
| `add_project`・`remove_project` | `project`・`section` (足すときだけ) | プロジェクト・セクション |
| `add_tag`・`remove_tag` | `tag` | タグ |
| `add_follower`・`remove_follower` | `user` | 人 |
| `add_dependency`・`remove_dependency` | `dependency` | タスク |
| `set_custom_field` | `value` (フィールドの型のまま。テキストの追記 `append` は追記の文) | フィールド |
| `add_comment`・`update_story` | `text` (`html_text`) | 長文 |
| `create_status` | `title`・`text`・`status_type` | 文・長文・選ぶ |
| `update_project` | `notes`・`owner`・`start_on`・`due_on`・`color` | 長文・人・日付・選ぶ |
| `update_project_brief` | `title`・`text` | 文・長文 |
| `create_section`・`rename_section`・`insert_section` | `name` (と並びの `before`・`after`) | 文・セクション |
| `update_tag` | `name`・`color` | 文・選ぶ |
| `create_enum_option` | `name` | 文 |
| `move_my_section` | `section` (マイタスクのセクション) | セクション |
| `add_time_entry`・`update_time_entry` | `duration_minutes`・`entered_on` | 数・日付 |
| `github.set_field` | `value` (フィールドの型: 文・数・日付・単一選択・イテレーション) | GitHub のフィールド |
| `github.create_draft`・`github.create_issue` | `title`・`body` (Issue は `repo` も) | 文・長文・リポジトリ |

`*_name`・`display`・`item_name` などの表示用の鍵は、書き換えた値からキャッシュで引き直す (人もエージェントも書かない)。

## 3. 型ごとの確かめ

確かめは app (`internal/app/approvals_edit.go`) が今の書き込みと同じ関数でし、store がトランザクションの中で対象がまだあるかをもう一度見る。

| 型 | 確かめ |
|---|---|
| 文 | 前後の空白を落とす。名前の類は空にできず 1,024 文字まで、ほかは 65,000 文字まで (`desk.MaxNameLen`・`MaxTextLen`)。制御文字は今の書き込みと同じく落とす |
| 長文 (Markdown) | 65,000 文字まで。`richtext` で HTML にし、変えていなければ元の HTML のまま (design-edit.md 3.1) |
| 日付 | `YYYY-MM-DD` か空 (相対の書き方は絶対に直す)。開始日 ≦ 期日、マイルストーンは開始日を持たない (`task.CheckMilestoneStart`)。同じ承認のほかの行が同じタスクの日付を変えるなら、それも当てて見る |
| 真偽・数 | `true`/`false`。数は有限で、フィールドの桁 (`precision`) と時間の記録の上限 (今の書き込みと同じ) |
| 選ぶ (決まった値) | 種類 (`default_task`・`milestone`・`approval`)、承認の状態、色、状態の種類、など、今の書き込みが受ける値だけ |
| 人 | キャッシュのワークスペースのメンバーの gid か `me`。名前で入れたら、ちょうど 1 人に当たるときだけ gid にする |
| プロジェクト | キャッシュにある同じワークスペースのプロジェクト (アーカイブ済みは断る) |
| セクション | 同じ行・同じタスクに入るプロジェクトのセクション。プロジェクトを書き換えたら、セクションも選び直させる (前のセクションが新しいプロジェクトに無ければ断る) |
| タスク (親・依存・並び) | キャッシュにあるタスクか、**この承認の中の** `create_task` の仮の gid (`local:`)。自分自身は断る。親は輪にならない (キャッシュの親と、この承認と利用者の送っていない `set_parent`・`create_task` の親を当ててたどる)。依存は自分と、相手からの依存の輪を断る。承認の外の仮の gid (利用者の送っていない作成) は断る (外す・取り下げの範囲が承認をまたがないよう) |
| タグ | 同じワークスペースのタグ。この承認か利用者の送っていない `update_tag`・作成のタグも当てて見る |
| フィールド | フィールドの型のとおり: 文・数・日付 (上の決まり)、単一選択はフィールドの有効な選択肢の gid、複数選択は有効な選択肢の gid の重ならない並び、人はメンバーの gid の並び。カスタムタイプの状態はそのカスタムタイプの選択肢。足りない選択肢を作る (`add_missing_options`) ことは書き換えではしない |
| GitHub のフィールド | キャッシュの Projects の定義の型どおり。単一選択・イテレーションは定義にある id だけ |
| GitHub の作成 (`github.create_draft`・`github.create_issue`) | 書き換えるのは照合の印 (`<!-- asagao:send:… -->`) を除いた題と本文。エディタ・web に出す前と保存のときに `outbox.StripGitHubMarkers` をかけ (人が印を書き足しても消える)、保存のあとに行の `marker` から印を付け直す。上限は `outbox.MaxGitHubTitle`・`MaxGitHubBody` (印を付け直した後の本文で数える)。`repo` は、キャッシュにあり、ログインの世代 (`gh_state.generation`) が行を積んだときと同じリポジトリだけ (世代が変わっていたら、行ごと書き換えられない) |

すべての型で、`MCP の --allow-write` の許可は見ない (人の書き換えのため)。

### 3.1 欄どうしの組み合わせ

書き換え・足す・消すのあと、**行の全部の欄**を、今の作成・更新の確かめにもう一度通す (write-flow の「作成の種類とフィールドは書く前に確かめる」と同じ関数: `internal/app/create_fields.go` の `createKind`・`resolveNewFields`、更新は `Relations.ResolveFields`)。1 つの欄だけを見ない。

- **プロジェクトを変えたとき** (`create_task` の `project`、`move_task`・`add_project` の `project`): 前のプロジェクトにしか無いものに依存する欄 (`section`、`custom_fields` のうち新しいプロジェクトに無いフィールド、`custom_type`・`custom_type_status_option`) を、欄の一覧で「選び直してください」の印にして、保存できなくする。人が選び直すか、その欄を消す (6.3 の記録) まで保存は断る。自動で消さない。
- **種類を変えたとき** (`resource_subtype`): 承認でない種類の `approval_status`、マイルストーンの `start_on` を同じく「選び直してください」にする。
- **カスタムタイプを変えたとき**: `custom_type_status_option` をそのタイプの選択肢から選び直させる。そのタイプが無いプロジェクトの `custom_type` は断る。
- web も同じく、preview がこれらの欄を「選び直してください」として返し、finish は断る。

## 4. 件どうしのつながり

- **`$ref`・仮の gid**: 書き換えた値が仮の gid を指すときは、同じ承認の行が作るものに限る。行の値を仮の gid から外したり別の仮の gid にしたりすると、外す・取り下げの範囲 (`entryClosureTx`) が変わるので、書き換えのトランザクションの中で作り直して確かめる。
- **外したものとの関係**: 外した行の仮の gid は無くなっているので、それを指す値は「無いタスク」として断る。
- **同じ承認の中の積み重なり**: 同じタスクの同じ欄を、同じ承認の別の行も変えているときは、`seq` の順に当てて「後」を作るので、前の行を書き換えたら後の行の base も作り直す (承認の中なので、承認の外の積み重なりの断り (design-edit.md 3.3) とは別)。
- **後に積んだ行との積み重なり**: 書き換え前と後の両方の欄の鍵 (`fieldKeys`。タグを足す行なら `tag:<前の gid>` と `tag:<後の gid>`、移す行ならプロジェクトの所属) について、後に積んだ送っていない行 (ほかの承認・利用者) を見て、重なれば断る。
- **キャッシュへの当て直し**: 行の前の値の当て方を base から戻し (足したタグを外す、移したプロジェクトから戻す、など。捨てるときと同じ道)、新しい値を積んだときと同じ当て方で当て、`reapply*` で後の行を当て直す。base に無い鍵 (タグを T から T2 に変えた、など) は、当て直しの前にキャッシュから読んで base に足す。

## 5. 入れ方 (書き換え)

### 5.1 TUI

`e` は、行の欄の一覧 (書き換えの下書き) を開く:

```
 [4] タスク ログイン画面を直す (1209876543210) の書き換え           ✎ 2 か所を変えました
 > 名前          ログイン画面を直す                              文: エディタ
   期日          2026-12-24 → 2026-12-26 ✎                       日付
   担当          山田 太郎 → 佐藤 花子 ✎                          人: 選ぶ
   種類          タスク                                          選ぶ
   優先度        高                                              選択肢: 選ぶ
 ──────────────────────────────────────────────────────────────────
 enter 書き換える  E 文の欄をまとめてエディタで  u この欄を戻す  s 保存  esc やめる
```

- 文・長文は `$EDITOR` (design-edit.md 2 章のファイル)。`E` は、行の文・長文・日付・真偽の欄をまとめて 1 つのファイルで開く。
- 日付・数・短い文は下の 1 行の入力 (`internal/dates` の書き方も受ける)。
- 人・プロジェクト・セクション・タスク・タグ・選択肢は、今の詳細の画面の選ぶ画面 (担当・タグ・セクション・種類・カスタムタイプの状態・依存の相手・フィールドの値) を、承認の行の値を返す形で使う。候補はキャッシュから、3 章の決まりに合うものだけ。タスクの候補には、この承認の中で作るタスクを `[1] v1.0 リリース (この承認で作る)` として先に出す。
- `s` で下書きのすべての欄を 1 回で保存する (1 回の書き換えで指紋が 1 回変わる)。保存したら design-edit.md 1 章のとおり、差分を出し直してもう一度 `a`。

### 5.2 web

design-web-edit.md 2 章。欄の型ごとに `<input type="text">`・`<textarea>` (Markdown)・`<input type="date">`・チェックボックス・`<select>` (決まった値・選択肢・セクション)・候補を引く入力 (人・プロジェクト・タスク・タグ。候補は `/api/edit/options` からキャッシュの gid と名前だけ)。ブラウザは gid と文を送るだけで、サーバーが 3 章の確かめをする。

## 6. 欄と行を足す

### 6.1 足せる範囲

- **同じ行に欄を足す**: 行の種類の payload で Asana に送れる欄のうち、まだ無いもの。`update_task` は `name`・`notes`・`due_on`・`start_on`・`completed`・`liked`・`assignee`・`resource_subtype`・`approval_status`・`custom_type`・`custom_type_status_option`、`create_task` はそれと `project`・`section`・`parent`・`custom_fields` (フィールドごと)、`update_project` は `notes`・`owner`・`start_on`・`due_on`・`color`、`create_status` は `title`・`text`・`status_type`、`move_task`・`set_parent` は `insert_before`・`insert_after`、`add_project` は `section`、`update_tag` は `name`・`color`、`github.create_issue` は `body`。値が 1 つだけの行 (タグ・フォロワー・依存など) には足す欄が無い。
- **行を足す** (1 つの欄が別の行になるもの): Asana で別の要求になる変更 (既にあるタスクのタグ・フォロワー・プロジェクトの所属・依存・カスタムフィールド、マイルストーンの下に入れるなど) は、欄でなく**行**として、同じ承認に人が足す。足せる行の種類は `add_tag`・`remove_tag`・`add_follower`・`remove_follower`・`add_project`・`remove_project`・`add_dependency`・`remove_dependency`・`set_custom_field`・`set_parent`・`move_task` で、対象はこの承認の行がすでに変える (か作る) タスクに限る (承認の対象を新しいタスクに広げない)。`update_task` の行に `custom_fields` を足そうとしたときも、`set_custom_field` の行を足す (今の書き込みと同じ形にする)。
- 足した行は `approval_seq` の続きの番号 (最大の番号 + 1) で、送る順はいちばん後。作るタスクを対象にした行は、作る行の後なので送れる。
- 1 つの承認の行は 100 行まで (エージェントの 50 件から増える分を含む)。超える足し方は断る。

### 6.2 前の値・確かめ・当て直し

- **前の値 (base)**: 欄を足すとき・行を足すときに、キャッシュの対象の今の値を読んで base に入れる (積むときと同じ読み方)。ほかの承認待ちの値が当たっている欄なら、今の積み重なりの決まり (後の承認は先の承認が決まるまで待つ) に入る。作るタスクの欄は base が空。
- **確かめ**: 欄ごとの確かめは書き換えと同じ (3・4 章)。足した行は、その種類の今の書き込みの確かめ (`AddTag` などのユースケースの確かめ) も通す。後に積んだ送っていない行 (ほかの承認・利用者) が同じ欄を持つときは断る。
- **当て直し**: 足した欄・行は積んだときと同じ当て方でキャッシュに当て、`reapply*` で後の行を当て直す。
- **外す**: 足した行も `x` で外せる (AI の行ではないので `edits.excluded` に入れず、`edits.added_rows` から消す)。足した欄は欄の一覧の `u` で戻す。

### 6.3 記録と差分

**消す・AI の値に戻す**:
- 欄を消す (その欄を送らないことにする): `edits.entries[seq].removed: ["due_on"]` に足し、AI の値は `agent_after` に残す。キャッシュのその欄は base に戻す。読む道では `{"name": "due_on", "removed_by_human": true, "agent_after": "2026-12-24"}`、差分には `✎ 送らないことにした (AI の値 2026-12-24)` を出す。
- `u` (web は「AI の値に戻す」) で AI の値に戻した欄は、`edits.entries[seq]` からその欄を外し (`agent_after`・`removed`・`added` のどれからも)、payload を AI の値に戻し、キャッシュに当て直して指紋を作り直す。人が足した欄を `u` で戻すと、欄ごと消える (AI の値が無いため)。`entries[seq]` が空になれば消す。行のどこにも人の手が残らなければ `edited_by` は残したまま (履歴に残る)。

**足したもの**:

- `edits.entries[seq].added: ["assignee"]` (足した欄。AI の値は無い)、`edits.added_rows: [6, 7]` (足した行)、`edits.history` の 1 回に `added` を入れる。
- 読む道 (`approval show --json`・`get_approval`): 足した欄は `"added_by_human": true` で `agent_after` を持たない。足した行は `"added_by": "user:tui"` (か `user:web`) で `input_n` を持たない。#292 の行の `edited: true` は足したときも立つ。
- 差分: 足した欄は `前 → 後` に `＋ あなたが足した欄 (AI はこの欄を変えていません)`、足した行は見出しに `＋ あなたが足した変更` を付ける。

### 6.4 入れ方

TUI の欄の一覧で `+` を押すと、足せる欄と行を選ぶ:

```
 [4] タスク ログイン画面を直す (1209876543210) に足す
 > 担当              (欄)
   開始日            (欄)
   種類              (欄)
   タグを足す        (行)
   フォロワーを足す  (行)
   プロジェクトに入れる (行)
   カスタムフィールド (行)  優先度・見積・締切…
 enter 選ぶ  esc 戻る
```

選ぶと、その型の入れ方 (5.1) で値を入れ、欄の一覧に `＋` の付いた行で出る:

```
   期日          2026-12-24 → 2026-12-26 ✎                       日付
   担当          なし → 佐藤 花子 ＋                              人: 選ぶ
   [新] タグを足す  急ぎ ＋                                       タグ: 選ぶ
```

web は行ごとに「＋ 欄・変更を足す」の `<select>` (足せる欄と行) を出し、選ぶと入力が足される (design-web-edit.md 3 章)。preview の `changes` に `{"seq": 4, "field": "assignee", "value": "…", "add": true}`、`add_rows` に `{"kind": "add_tag", "target": "1209876543210", "value": "…"}` を送る。

## 7. 段階

段 3 は基本の欄 (design-edit.md 2 章) と外す。段 4a はタスクの行 (`create_task`・`update_task`・`set_custom_field`・タグ・フォロワー・所属・親・依存・移動) の欄と、欄どうしの組み合わせ (3.1)、足す・消す・戻す (6 章)。段 4b は残りの行 (プロジェクト・セクション・タグ・状況・時間・GitHub)。段 5 が web (design-web-edit.md)。

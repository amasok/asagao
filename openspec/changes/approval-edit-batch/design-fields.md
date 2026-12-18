# 設計 (全部の欄): 書き換えられる欄と、欄ごとの確かめ

ユーザーの決定 (2026-12-18): 書き換えられるのは、承認待ちに入りうる書き込みの欄すべて。この文書は、行の種類ごとの欄、欄の型ごとの確かめ、TUI と web での入れ方を決める。基本の欄 (名前・説明・日付・完了・本文) の流れは design-edit.md、web の守りと画面は design-web-edit.md。

## 1. 決めたこと

- **書き換えるのは「値」で、行の「対象」は変えない**。`update_task` の対象のタスク、`set_custom_field` のフィールド、`add_comment` を書くタスクは変えない (別のものを変えたいなら、外して自分で書く)。行の値が別のものを指すとき (タグを足す行のタグ、フォロワーの人、移す先のプロジェクト・セクション、親、依存の相手) は、その値を書き換えられる。
- **エージェントが書いた欄だけ** を書き換える (欄を足さない)。足したいなら、承認のあとに自分で書く (「決めること」で確かめる)。消す (その欄を変えないことにする) のは、`update_task`・`create_task`・`update_project` の任意の欄だけ (行に欄が 1 つも残らないなら外すを勧めて断る)。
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
| GitHub のフィールド | キャッシュの Projects の定義の型どおり。単一選択・イテレーションは定義にある id だけ。リポジトリはキャッシュにあるもの |

すべての型で、`MCP の --allow-write` の許可は見ない (人の書き換えのため)。

## 4. 件どうしのつながり

- **`$ref`・仮の gid**: 書き換えた値が仮の gid を指すときは、同じ承認の行が作るものに限る。行の値を仮の gid から外したり別の仮の gid にしたりすると、外す・取り下げの範囲 (`entryClosureTx`) が変わるので、書き換えのトランザクションの中で作り直して確かめる。
- **外したものとの関係**: 外した行の仮の gid は無くなっているので、それを指す値は「無いタスク」として断る。
- **同じ承認の中の積み重なり**: 同じタスクの同じ欄を、同じ承認の別の行も変えているときは、`seq` の順に当てて「後」を作るので、前の行を書き換えたら後の行の base も作り直す (承認の中なので、承認の外の積み重なりの断り (design-edit.md 3.3) とは別)。
- **後に積んだ行との積み重なり**: 書き換え前と後の両方の欄の鍵 (`fieldKeys`。タグを足す行なら `tag:<前の gid>` と `tag:<後の gid>`、移す行ならプロジェクトの所属) について、後に積んだ送っていない行 (ほかの承認・利用者) を見て、重なれば断る。
- **キャッシュへの当て直し**: 行の前の値の当て方を base から戻し (足したタグを外す、移したプロジェクトから戻す、など。捨てるときと同じ道)、新しい値を積んだときと同じ当て方で当て、`reapply*` で後の行を当て直す。base に無い鍵 (タグを T から T2 に変えた、など) は、当て直しの前にキャッシュから読んで base に足す。

## 5. 入れ方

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

## 6. 段階

段 3 は基本の欄 (design-edit.md 2 章) と外す、段 4 がこの文書の残りの欄 (TUI と app の確かめ)、段 5 が web (design-web-edit.md)。

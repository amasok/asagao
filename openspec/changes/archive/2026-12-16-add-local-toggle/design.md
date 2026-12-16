# 設計: a でタスクを足すとき、ローカルに切り替えられることを分かるようにする (Issue #269)

## 1. 今の作り

- `internal/tui/write.go` の `writeKey` の `case "a"`: `m.openPrompt(promptCreate)` のあと、`m.asanaPlaceHere() && !m.calendarActive()` のときだけ `m.offerLocal()`。
- `asanaPlaceHere`: 今の画面が Asana のプロジェクト (ローカルでも GitHub でもない、`placeable` = オフラインで作った `local:…` でない) で、検索中でないとき。
- `offerLocal` が `prompt.canLocal` を立て、`setCreateHead` が入力欄の頭 (`Asana に追加 ▸ ` / `⌂ ローカルに追加 ▸ `) と薄い例 (placeholder) を書き換える。案内は placeholder の末尾 `— tab でローカルに` だけ。
- `handlePromptKey` の `"tab"`: `canLocal` で `promptCreate`・`promptSubtask` なら `prompt.local` を反転。
- `createTask`: `canLocal && local` なら `in.Local = true` で今のプロジェクト (と選んだタスクのセクション) に置く。`quickCreate` → `quickCreateOnDesk` → `app.Tasks.CreateHere` → `createHereOnDesk` → `createHereLocal`。`Project`・`Parent` がどちらも空なら、`desk.NewTask` の決まりで既定のローカルのプロジェクト「作業メモ」に置く (`internal/domain/desk/desk.go` の `NewTask`。CLI の `--local-only` と同じ置き先)。
- `S` (`internal/tui/subtasks.go` の `startSubtask`): Asana のタスクの下なら `offerLocal`。

## 2. 案内の出し方

### 2.1 決めたこと

- 入力欄の頭 (`Asana に追加 ▸ ` / `⌂ ローカルに追加 ▸ `) は今のまま。
- **入力欄のすぐ上に案内の行を 1 行足す** (フッターが 2 行になる)。placeholder と違い、打っても消えず、入力の幅も食わない。色はローカルの色 (`m.st.localText`)。`tab` の部分は太字。
- placeholder の末尾の `— tab でローカルに` / `tab で Asana に` は消す (案内の行と重なるため)。ローカルの placeholder の「Asana には送りません」は残す。
- 幅が足りないときは、案内の行を `…` で切る (`ansi.Truncate`)。`tab ⇄ ⌂ ローカルに切り替え` までが先頭にあるので、切れても残る。

### 2.2 画面 (幅 100、Asana のプロジェクト「Webサイト改修」)

Asana のとき (開いた直後):

```
 tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、このプロジェクトに置く）
Asana に追加 ▸ 新しいタスク: 牛乳を買う @me 明日█
```

`tab` を押したあと:

```
 tab ⇄ Asana に戻す（今はローカル: Asana には送りません）
⌂ ローカルに追加 ▸ 新しいタスク: 計測の手順を決める 明日█
```

マイタスクで (置き先は「作業メモ」。名前は今のローカルの既定のプロジェクトの名前):

```
 tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、ローカルの「作業メモ」に置く）
Asana に追加 ▸ 新しいタスク: █
```

```
 tab ⇄ Asana に戻す（今はローカル: 「作業メモ」に置きます）
⌂ ローカルに追加 ▸ 新しいタスク: █
```

ローカルのプロジェクト (切り替えは無い。案内の行も出さない):

```
⌂ ローカルに追加 ▸ 新しいタスク: █
```

薄い例はローカルの `tCreateHintLocal` (期日だけの例) にする。

置き先が無い画面 (オフラインで作ってまだ送っていない Asana のプロジェクトなど): 今と同じく頭も案内も出さない (`タスク名  （例: …）`)。

`S` (Asana のタスクの下) も、切り替えられるときは同じ案内の行を出す (`Asana には送らず、このタスクの下に置く`)。

### 2.3 文言 (`internal/tui/text_write.go`、i18n の組)

| 名前 | 日本語 | 英語 |
|---|---|---|
| `tCreateGuideHere` | `tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、このプロジェクトに置く）` | `tab ⇄ ⌂ switch to local (not sent to Asana; placed in this project)` |
| `tCreateGuideDefault` | `tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、ローカルの「%s」に置く）` | `tab ⇄ ⌂ switch to local (not sent to Asana; placed in the local "%s")` |
| `tCreateGuideUnder` | `tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、このタスクの下に置く）` | `tab ⇄ ⌂ switch to local (not sent to Asana; placed under this task)` |
| `tCreateGuideBack` | `tab ⇄ Asana に戻す（今はローカル: Asana には送りません）` | `tab ⇄ back to Asana (local now: not sent to Asana)` |
| `tCreateGuideBackDefault` | `tab ⇄ Asana に戻す（今はローカル: 「%s」に置きます）` | `tab ⇄ back to Asana (local now: placed in "%s")` |
| `tDeskAddedHidden` | `ローカルに追加しました（Asana には送りません。この画面には出ません。リストで見られます）: ` | `Added locally (not sent to Asana; not shown here, see the list): ` |
| `tPlaceChanged` | `置き先が変わったので作りませんでした（打った文は残しています）` | `Not created: where it goes has changed (what you typed is kept)` |
| `tDeskAddedDefault` | `ローカルの「%s」に追加しました（Asana には送りません）: ` | `Added to the local "%s" (not sent to Asana): ` |

`tCreateHintAsana`・`tCreateHintLocal` は末尾の tab の案内を消す。`%s` に入れる「作業メモ」の名前は `oneline.String` (`internal/domain/oneline`。改行・タブ・制御文字を除いて 1 行にする) を通し、`truncateRunes(…, 30)` で長さを抑える (ローカルのデータは agent も書けるため。`termsafe.String` は改行を残し、案内の行が何行にもなって一覧の高さを削る)。

## 3. 切り替えられる画面と置き先

### 3.1 表

| 画面 | `a` の Asana の行き先 (今と同じ) | 切り替え | ローカルの置き先 |
|---|---|---|---|
| Asana のプロジェクト (リスト・ボード) | そのプロジェクト・選んだタスクのセクション | できる (今と同じ) | そのプロジェクト・同じセクション (今と同じ) |
| 同・カレンダー | そのプロジェクト・選んだタスクのセクション、期日は選んだ日 | **できるようにする** | Asana と同じ決め方 (そのプロジェクト・選んだタスクのセクション、無ければ先頭)、期日は選んだ日 |
| 同・検索中 | そのプロジェクト | **できるようにする** | Asana と同じ決め方 (選んだタスクがこのプロジェクトのものならそのセクション) |
| マイタスク (リスト・カレンダー・検索中) | マイタスク (自分に割り当て) | **できるようにする** | ローカルの「作業メモ」の先頭のセクション (カレンダーなら期日は選んだ日) |
| 受信箱・最近の変更 (一覧) | マイタスク | **できるようにする** | 「作業メモ」 |
| 保存した検索を開いているとき | 開いている画面 (scope) に従う | scope に従う | scope に従い、上の行と同じ |
| ローカルのプロジェクト | (Asana には作れない) | 無し。頭に `⌂ ローカルに追加 ▸` だけ | そのプロジェクト (今と同じ) |
| オフラインで作ってまだ送っていない Asana のプロジェクト (`local:…`) | そのプロジェクト | 無し (今と同じ) | 置けない |
| ローカルが使えないとき (`m.desk.on` が偽) | 今と同じ | **`a`・`S` とも出さないようにする** (今は `desk.on` を見ずに出していて、切り替えて作ると失敗する) | — |
| GitHub の Project・手元の動き・進み具合・置き場所が見つからない | `a` が出ない (今と同じ) | — | — |

- カレンダーと検索中を外していたのは、作ったローカルのタスクがその画面に出ないことがあるため (プロジェクトのカレンダーは Asana のタスクだけを読む)。今回は「置き先がある画面ならどこでも」に合わせて入れ、置いた先をステータス行で必ず言う (3.3)。
- マイタスクで「作業メモ」に置くのは、CLI の `--local-only`・MCP の `local_only: true` でプロジェクトを省いたときと同じにするため。作業メモが無ければ、作るときにその場で作る (今の `DeskDefaultProject` と同じ)。

### 3.2 作り

- `asanaPlaceHere` を `localPlace() localTarget` に置き換える。`localTarget` は `localNone`・`localHere` (今のプロジェクトに置く)・`localDefault` (作業メモに置く)。
  - `!m.desk.on` → `localNone`。
  - `sc.kind == scopeProject && sc.local` → `localNone` (頭だけ。3.1 の表)。
  - `sc.kind == scopeProject && sc.gh == nil`: `placeable(sc.project)` なら `localHere`、でなければ `localNone`。
  - `sc.kind` が `scopeMyTasks`・`scopeInbox`・`scopeRecent` → `localDefault`。
  - ほか → `localNone`。
  - 検索中・カレンダーでは外さない。
- `case "a"`: `t := m.localPlace(); if t != localNone { m.offerLocal(t) }`。ローカルのプロジェクトでは `m.setLocalOnlyHead()` (頭を `⌂ ローカルに追加 ▸ `、薄い例を `tCreateHintLocal` にする。`canLocal` は立てない)。
- `startSubtask` (`S`) も `m.desk.on` のときだけ `offerLocal(localUnder)` する。
- **開いたときの置き先を覚える**: `promptState` に `openScope` (開いたときの scope の kind・project の gid・`local`) を持たせる。入力欄を開いているあいだに `loadScopes` (agent のローカルの変更の `deskTickMsg` など) で今の画面が消えるとカーソルが動くため、`createTask` は `enter` のときの scope が `openScope` と違えば作らず、`tPlaceChanged` を出して打った文を入力欄に残す (`deskKeepTyped` に倣う)。ローカルだと約束する表示 (`⌂ ローカルに追加 ▸`) のまま Asana に送る経路を塞ぐ。
- `promptState` に `localTo localTarget` を足す (`S` の下は `localUnder` を足して同じ型で持つ)。`offerLocal(t)` が `canLocal`・`localTo` を立てる。
- 案内の行は `renderFooter` で出す: `m.prompt.canLocal && (mode == promptCreate || mode == promptSubtask)` のとき、`localTo` と `local` から 2.3 の文言を選び、`ansi.Truncate(" "+…, m.width, "…") + "\n" + m.prompt.input.View()`。`bodyHeight` は `renderFooter` の行数から決まるので、一覧の高さは自動で 1 行減る。
- 「作業メモ」の名前: `loadScopes` で `st.Query().DeskDefaultProjectName(ctx, l)` を読み、`m.desk.defaultName` に覚える (`scopesLoadedMsg` に足す)。空なら既定の名前 (`DeskDefaultProjectName` がそれを返す)。読めなくても `msg.err` には入れず (scope の読み込みを落とさない)、既定の名前を使う。作ったあとのステータス行の名前は、cmd の中で読み直す (名前の変更に追いつくため)。
- `createTask`: `canLocal && local` のとき
  - `localHere`: 今と同じ (`in.Local = true`、`placeable` でないセクションは空に。セクションは Asana と同じ決め方)。カレンダー・検索中では作ったタスクが画面に出ないことがあるので、完了の文言を `tDeskAddedHidden` にし、`keep` を真にして選択を動かさない。
  - `localDefault`: `in = app.CreateHereInput{Local: true}` (プロジェクト・セクション・担当者は付けない)。完了の文言は `markLocal + " " + tDeskAddedDefault.F(l, name)`。作ったタスクは今の画面に出ないので、`keep` を真にして選択を動かさない。
- `quickCreateOnDesk` はそのまま (期日だけを読み、`@名前`・`#タグ` は名前に残す)。

### 3.3 作ったあと

- `localDefault` はステータス行で `⌂ ローカルの「作業メモ」に追加しました（Asana には送りません）: 計測の手順を決める` のように置いた先を言う。
- `localHere` のカレンダー・検索中は `⌂ ローカルに追加しました（Asana には送りません。この画面には出ません。リストで見られます）: …`。リスト・ボードでは今の `⌂ ローカルに追加しました（Asana には送りません）: …` のまま (そこに出る)。
- どれも、画面に出ないときは選択を動かさない。

## 4. 文書

- docs/tui.md の「タスクの追加」: 入力欄の上の案内の行、切り替えられる画面 (3.1 の表を短く)、マイタスクなどでは「作業メモ」に置くこと。docs/en/tui.md も。
- docs/local.md の「作る」と「Asana のプロジェクトに置く」の TUI の行: マイタスクなどの `a` + `tab` で作業メモに作れること。docs/en/local.md も。
- 並行しているボードの色の作業 (ブランチ `board-colors`) も docs/tui.md を変えるので、取り込みの順番はリーダーが決める。

## 5. 入れないもの

- マイタスクで、置くローカルのプロジェクトをその場で選ぶ (選ぶ画面が増え、`a` が 1 手で済まなくなる)。あとで `m` で動かせる。
- 前の選択 (Asana / ローカル) を覚える。#151 で「既定はいつも Asana」と決めている。
- CLI・MCP の変更 (すでに `--local-only`・`local_only` がある)。

## 6. テスト (`internal/tui`)

- 案内の行: Asana のプロジェクトで `a` → フッターが 2 行で、1 行目に `tab ⇄ ⌂ ローカルに切り替え` と `このプロジェクト`。`tab` で `Asana に戻す` に変わる。1 文字打っても案内の行が残る。英語でも同じ。
- placeholder に `tab` の案内が無い。
- マイタスクで `a` → `tab` → 名前を打って `enter`: 偽の Asana にリクエストが届かず、outbox が増えず、作業メモにタスクができ、ステータス行に `「作業メモ」` が出る。作業メモが無い状態からでも作られる。作業メモの名前を変えてあれば、案内とステータス行に変えた名前が出る。
- マイタスクのカレンダーで選んだ日に `a` → `tab` → `enter`: 作業メモのタスクの期日がその日。
- 受信箱・最近の変更でも切り替えられる。
- Asana のプロジェクトのカレンダー・検索中で `a` → `tab` → `enter`: そのプロジェクトにローカルのタスクが置かれる (セクションは Asana と同じ決め方で、選んだタスクが無ければ先頭。カレンダーの期日は選んだ日)。
- ローカルのプロジェクト: 頭が `⌂ ローカルに追加 ▸`、案内の行が無く、`tab` で変わらない。
- `local:…` の Asana のプロジェクト、ローカルが使えないとき: 案内の行が無く、`tab` で変わらない (今と同じ)。
- `S` (Asana のタスクの下): 案内の行に `このタスクの下` が出る。
- 狭い端末 (幅 40): 案内の行が 1 行に収まって `…` で切れる。
- 作業メモの名前に改行と ESC を含めても、案内の行は 1 行で ESC が無い。
- 置き先が変わったとき: ローカルのプロジェクトで `a` → store からそのプロジェクトを消す → `deskTickMsg` → `enter` で、偽の Asana にリクエストが行かず、outbox は 0 件のまま、`tPlaceChanged` が出て打った文が残る。
- 既定が崩れていない: マイタスクで `tab` を押さずに `enter` → Asana に作られる (outbox 1 件)。`tab` を 2 回押して `enter` → Asana。
- ローカルが使えないとき、`S` にも案内の行が無い。
- プロジェクトのカレンダーで `tab` → `enter`: ステータス行に「この画面には出ません」が出て、選択が動かない。

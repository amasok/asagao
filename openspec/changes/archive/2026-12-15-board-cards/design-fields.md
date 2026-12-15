# 設計: カードに出すフィールド (Issue #259、design.md 7 章)

段 3 で読む。design.md の 2 章 (カードの形) を前提にする。

## 7.1 何を出すか

- そのプロジェクトで**選んでいない**とき: 今と同じ。Asana のプロジェクトでは `fieldBadges` と同じ条件 (`CustomFieldView.Important` が真で、単一・複数選択で、値のあるもの)。`Important` は store の `importantFields` (どれかのプロジェクトが重要にしたフィールド、`DISTINCT`) で決まる。この意味は変えない (変えるとリストの行の印もずれるため)。GitHub の Project では何も出さない (「重要」の印が無い)。
- **選んだ**とき: 選んだフィールドだけを、型を問わず、値があれば出す。並びは 7.2 の一覧の並び (プロジェクトのフィールドの順)。選んだものが 0 個なら、フィールドの行は出ない (「何も出さない」も選べる)。
- 選んだフィールドがプロジェクトから外れたり、キャッシュに無くなったりしたら、そのフィールドは出さないだけ。覚えた値は、次に一覧で変えたときに今ある id だけで書き直される。
- 1 行の表示 (`cardLine`) の印も同じものに従う (`fieldBadges(t)` を `m.cardFieldText(t)` に)。GitHub の Item は、今の `githubCardName` の後ろに、選んだ GitHub のフィールドの印を同じ形で付ける (選んでいなければ今と同じく何も付かない)。リストの行 (`view.go`) の印は変えない。

## 7.2 「カードの表示」の一覧 (`"`)

タグの一覧 (`T`)・フィールドの絞り込み (`space F`) と同じく、`enter` / `space` で切り替え、一覧は開いたまま、後ろのボードがすぐ描き直される。`esc` で閉じる。

```
┌ カードの表示 · 開発 (選んだフィールド 2) ────────────┐
│ 重要なフィールドに戻す                                │
│ 列の幅を自動に戻す (今: 34)                           │
│ [✓] 優先度                        単一選択 · 重要     │
│ [ ] 見積もり                      数値                │
│ [✓] 担当チーム                    単一選択            │
│ [ ] 締め切りの理由                テキスト            │
└ enter: 切り替え  esc: 閉じる ─────────────────────────┘
```

- 先頭の 2 行は今の状態で出し分ける: 「重要なフィールドに戻す」は選んであるときだけ、「列の幅を自動に戻す (今: N)」は段を選んであるときだけ。押すとその行は消え、カーソルは次の行へ。
- フィールドの行: 選んでいないあいだは、7.1 の既定で出るもの (`Default` が真のもの) に `[✓]` を付ける。カードに今出ているものと一覧の `[✓]` が必ず同じになる。1 つ切り替えると、その状態 (既定のもの ± 1 つ) が「選んだ」になる。題名は「(重要なフィールド)」/「(選んだフィールド N)」。右の薄い字は型と、`Default` なら「重要」。
- **フィールドの出どころ**: app に新しい読み取り `Query().CardFieldChoices(ctx, project) ([]readmodel.CardFieldChoice, CardFieldsState, error)` を足す (`internal/app/cardfields_query.go`)。`CardFieldChoice{ID, Name, Type string; Default bool}`。
  - Asana のプロジェクト: `ProjectCustomFields(ctx, project)` の並びで、`Default` は `importantFields` に入っていて単一・複数選択のもの (store の `ProjectCustomFields` は `Important` を埋めていないので、app で `importantFields` と同じ読み取りを足すか、`ProjectCustomFields` に `Important` を埋める。後者にし、`internal/store/field_ops.go` の `ProjectCustomFields` で `importantFields` を引く)。空のときは `ProjectCustomFieldsRefused` で状態を `CardFieldsPlan` (無料プランで読めない、`tFieldsPlan`) か `CardFieldsNotFetched` (`tFieldsNotFetched`) に分ける。
  - GitHub の Project: store の `GitHubProjectRow` (`githubProjectRow` と同じ読み方) の `Fields []ghmodel.ProjectField` から、`DueField` が返す期日のフィールドを除き、`ID`・名前・型を返す。`Default` はいつも偽。今の `ProjectView.GitHub.Fields` (`GitHubFieldInfo`) には id が無く、足すと MCP の `get_project`・CLI の JSON が変わるので使わない。
  - 手元のプロジェクト: 状態 `CardFieldsNone`。フィールドの行の代わりに薄い字で「このプロジェクトには選べるフィールドがありません」。先頭の「列の幅を自動に戻す」は出る。
- 読み込みは非同期 (`cardFieldsMsg`)。届いたときに今のプロジェクトでなければ捨てる (`msg.project != m.currentProject()`)。

## 7.3 覚える場所

- store の `sync_state` に、プロジェクトごとの鍵 `ui:card_fields:<project gid>` を足す。値は JSON `{"fields":["<id>", …]}`。鍵が無い = 選んでいない。`{"fields":[]}` = 何も出さない。
  - store (`internal/store/sync_state.go`): `keyCardFields = "ui:card_fields:"`、`CardFields(ctx, project) (string, error)`・`SetCardFields(ctx, project, raw string) error`・`ClearCardFields(ctx, project) error` (`GroupBy` と並べる)。`internal/store/write.go` `projectKeys` に `{keyCardFields, "{gid} GLOB '[0-9]*'"}` を足し、キャッシュから消えた Asana のプロジェクトの鍵を消す。
  - GitHub (`gh:…`)・手元 (`desk:…`) の鍵は `projects` 表に無いので消さず、Project を設定から外したり手元のプロジェクトを消したりしても**残す** (1 つ数百バイトで、数も設定した Project の数まで)。同じ Project を戻せば選択も戻る。
  - app (`internal/app/usecases.go` `ViewStateStore`): 同じ 3 つ。
- **読むときの確かめ** (`internal/tui/cardfields.go` `parseCardFields`): 元の文字列が 8 KB を超えたら解かない。JSON を解けなければ「選んでいない」。id は 30 個まで、1 つ 100 バイトまで、形は Asana が数字だけ・GitHub が `[A-Za-z0-9_-]` だけ (それ以外・空・重なりは捨てる)。Asana の 1 プロジェクトのフィールドの上限は 20 なので 30 で足りる。
- **書くとき**: 一覧で切り替えたときだけ。値はいつも選択の全部 (差分でない)。
  - 書き込みは 1 本ずつ: 書いているあいだに次の切り替えがあれば、最後の値だけを `m.cardFieldsQueued` に置き、今の書き込みが終わってから書く (`fields.go` の `fieldSaving`・`fieldQueued` と同じ形)。古い値が後から書かれて残ることがない。
  - 手元の変更を、裏の読み込みが戻さないようにする: `Model.cardFieldsGen` (手元で変えるたびに 1 増やす) を持ち、タスクの読み込みの Cmd は始めたときの値を `tasksLoadedMsg.cardFieldsGen` に入れる。`cardFieldsGen` は、手元で切り替えたときと、書き込みが終わったとき (`cardFieldsSaving` を外すとき。待っている値を書き始めるときも) の両方で 1 増やす。届いたとき、同じプロジェクトで `msg.cardFieldsGen != m.cardFieldsGen` なら、読んだ `cardFields` を捨てて手元の値を残す。書き込みの途中で始まった読み込みは、書き込みが終わった時点で番号が合わなくなるので捨てられる (同期のあとの再読み込みが、書き込みの前の値を持ってきても戻らない)。
- **読み込み**: `internal/tui/model.go` のタスクの読み込み (`resolveGrouping` を呼ぶ所) で一緒に読み、`tasksLoadedMsg.cardFields` で渡す (`grouping` と同じ流れ。プロジェクトを開くたびに読む)。
- **views.toml にしない理由**:
  1. `views.toml` は `[[view]]` だけを持ち、知らない鍵があると読み込みを断る (`DisallowUnknownFields`)。新しい鍵を足すと、古い版の asagao が `views.toml` ごと読めなくなる。
  2. `views.toml` のビューは Asana のプロジェクトだけ (`ErrViewNotAsana`)。カードのフィールドは GitHub の Project にも要る。
  3. ビューは CLI・MCP と共有する名前付きの組で、カードのフィールドは TUI のボードだけの表示。プロジェクトごとの表示の記憶 (`ui:group_by:`) と同じ場所の方が、仕組みを足さずに済む。
- **layoutState (1 つの JSON) にしない理由**: プロジェクトごとの値で、数が増え続ける。プロジェクトごとの鍵にすれば、消えた Asana のプロジェクトの分を `pruneProjectKeys` が消せる。
- 初期化 (`I`) で `sync_state` を消すと消える (選んでいない状態に戻るだけ)。

## 7.4 テスト (段 3)

- 選んでいない → 重要な単一選択だけ。一覧の `[✓]` がカードに出ているものと同じ (重要な数値のフィールドには付かない)。
- 選ぶ → 数値・テキストも `名前:値`。0 個 → 行が無い。「重要なフィールドに戻す」で鍵が消える。外れたフィールドは出ない。
- 壊れた JSON・8 KB を超える値・31 個の id・形の合わない id。
- 切り替えたあとに、切り替える前に始まった `tasksLoadedMsg` が届いても戻らない。 書き込みの途中 (切り替えた後、書き込みが終わる前) に始まった `tasksLoadedMsg` が、書き込みの終わった後に届いても戻らない。素早く 3 回切り替えると、書かれる最後の値が 3 回目のもの。
- 別のプロジェクトへ移ったあとに届いた一覧を捨てる。GitHub の Project で期日のフィールドが一覧に無く、選んだフィールドがカードと 1 行の表示に出る。手元のプロジェクトで「選べるフィールドがありません」。無料プランで読めないときは `tFieldsPlan`。
- 1 行の表示の印が選んだフィールドに従い、リストの行は変わらない。
- store: `CardFields`/`SetCardFields`/`ClearCardFields`。`pruneProjectKeys` が消えた Asana のプロジェクトの鍵を消し、`gh:`・`desk:` の鍵を残す。`ProjectCustomFields` の `Important`。
- app: `CardFieldChoices` の Asana・GitHub・手元・読めない・取ってきていない。

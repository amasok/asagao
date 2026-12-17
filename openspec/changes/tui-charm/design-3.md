# 設計 段階 3: ほかの画面を A5 にそろえる・文書

共通の決まりは design.md、差分の部品と描き方は design-diff.md 4 章、件の高さとスクロールは design-2.md 3 章。

## 1. 未送信の段 (`!` の `tab`)

### 1.1 画面 (モックの書き起こし、100×32)

```
╭─ 未送信の変更 ───────────────────────────────────────────────────────────────────────────────────╮
│  承認待ち 3      未送信 5                                                        tab で切り替え  │
│                                                                                                  │
│    ↑ 未送信 3 · 競合 1 · 失敗 1                                                                  │
│                                                                                                  │
│  ┃ ○ ロゴの配置を見直す                                                                未送信    │
│  ┃   期日を 12/22 (火) に変更                                                                    │
│                                                                                                  │
│  │ ○ アクセス解析の目標を決める                                                          競合    │
│  │   期日を 12/19 (土) に変更                                                                    │
│  │   こちら 12/19 (土)   Asana 12/18 (金)      l こちら • s Asana                                │
│                                                                                                  │
│  │ ○ 公開のお知らせを書く                                                                失敗    │
│  │   名前を「公開のお知らせ」に変更                                                              │
│  │   403 このタスクを変更する権限がありません      R 再送                                        │
│                                                                                                  │
│    最近捨てた変更  1                                                                             │
│      見積もりのたたき台 · タスクを作る                                                           │
│      Asana が受け付けなかったため、ローカルに戻しました                                          │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 l こちらで上書き • s Asana を採用 • d 取り消し • R 再送 • tab 承認待ち • esc 閉じる
```

- 1 件は 2〜3 行の A5 の件 (`renderItem`)。1 行目はタスクの名前 (GitHub の変更は今の `◇` を頭に)、右に状態の札 (未送信 = 灰、送っている途中 = 灰、競合 = 黄、失敗 = 赤)。2 行目は薄い字で変更の説明 (`format.DescribeOp`)。
- 3 行目: 競合は「こちら」と「Asana」(GitHub は「GitHub」) の値と、その場で使うキー (`l こちら • s Asana`)。失敗はわけ (`format.OpNote`) を赤で、`R 再送`。照合中などのわけは薄い字。
- 競合の値は差分の部品 (`textdiff.Chars`) で色分けする: こちらの変わった文字に `diffAddWord`、Asana の変わった文字に `diffDelWord`。1 行に入らない値は、「こちら」「Asana」をそれぞれ 1 行にして折り返す。色の無い端末では design-diff.md 4.4 の囲み。
- 頭に件数の行 (`↑ 未送信 3 · 競合 1 · 失敗 1`)。今の頭のキーの案内 (`tOutboxKeys`) はやめ、下の案内の行に出す。
- 最近捨てた変更は背景も縦棒も付けず、薄い字で下に分ける (今の `discardStatus`・`DiscardDetails` の中身はそのまま)。
- 件の高さが変わるので、`outboxCursorLine`・`showOpCursor` を件の高さで数える。

### 1.2 競合の値を取り出す

今の `format.ConflictLines` は「欄: こちら=… / Asana=…」の 1 本の文字列を返す。差分で色を付けるため、`format.ConflictValues(l, op) []ConflictValue` (`Label`・`Mine`・`Theirs`・`Where` (Asana / GitHub)) を足し、`ConflictLines` はそれを使って今と同じ文字列を作る (CLI・MCP の出力は変えない)。値は今と同じく termsafe を通し、改行を `⏎` にしたもの。

## 2. 一覧の形を使うほかの画面

次の行は、今は 1 行で、選んだ行を `highlight` の反転で示している。縦棒と背景 (`renderItem`) にそろえ、2 行に分けられるものは分ける。

| 画面 | 今の関数 | A5 の形 |
|---|---|---|
| 受信トレイ | `inbox.go` の `notificationLine` | 1 行目: 誰が・何をした (未読は太字)、右に時刻。2 行目: タスク名 · プロジェクト (薄い字) |
| 返事待ち | `awaiting.go` の `awaitingLine` | 1 行目: タスク名と「返事待ち」の札。2 行目: 聞いた人 · 聞いた時刻 · 問いの頭 (薄い字) |
| ローカルの動き | `desk.go` の `deskActivityLine` | 1 行 (時刻・誰・何を、の列がそろっているため 1 行のまま)、縦棒と背景だけ |
| 進み具合・見つからない | `anchor.go` の `anchorLine` | 1 行目: 名前、2 行目: 置き場所 (薄い字) |
| 会話の一覧 | `chatlist.go` の `renderChatList` | 縦棒と背景だけ (今の行の中身のまま) |

- `'` の 1 行の表示 (design-2.md 4 章) のときは、どれも 1 行で、縦棒と背景だけを付ける。
- 2 行にした画面は、`rowLines` (design-2.md 3 章) にその高さを返させる。
- ボードのカード・カレンダー・タイムライン・詳細ペイン・ピッカー・メニュー・GitHub の Project の Item の詳細は変えない。

## 3. 文書

文書は日本語が元。英語版 (`docs/en/tui.md`) も同じコミットで直す。

- docs/tui.md・docs/en/tui.md
  - 「画面の構成」: 一覧の件が 2 行 (縦棒・背景・件の間の空行) になったこと、`'` で 1 行に戻せること。
  - 「印と色の一覧」の「一覧の左」「一覧の名前のあと」「一覧の右」: `⏳` → 「要承認」の札、`[...]` → 札か 2 行目の薄い字、選んだ件は太い縦棒と濃い紫の背景、期日の色は今日と期限切れだけ、色の無い端末での見え方 (`│`/`┃`・`[要承認]`・`[-…-]{+…+}`)。
  - 「space メニュー」の「表示」: `'` (一覧の 2 行 ⇄ 1 行)。
  - 「未送信の変更・競合」「承認待ち」: 上下に分けた画面、高さで変わる形 (40・30・20 行)、`j/k`・`J/K`・`enter`・`a` (下の中身のまま承認)、変わった文字の色分け、差分の上限 (大きいときは前と後をそのまま出す)。
  - モックの画面を 1 つずつ (承認待ち 100×32 と、一覧の 2 件ほど)。
- README.ja.md・README.md のスクリーンショットの説明に一覧の形が書いてあれば直す (無ければ触らない)。

## 4. 触るファイルと関数

- `internal/tui/write.go`: `outboxLines` (未送信の段を A5 の件に、頭の件数の行、捨てた変更)、`outboxCursorLine`・`showOpCursor`。
- `internal/tui/approvaldiff.go`: 競合の値の 1 行の色分け (`conflictLine`) を足す。
- `internal/ui/format/format.go`: `ConflictValues`・`ConflictValue`、`ConflictLines` をそれで作る。
- `internal/tui/inbox.go` `notificationLine`、`internal/tui/awaiting.go` `awaitingLine`、`internal/tui/desk.go` `deskActivityLine`、`internal/tui/anchor.go` `anchorLine`、`internal/tui/chatlist.go` `renderChatList`: 2 章の形。
- `internal/tui/view.go`: `rowLines` にほかの種類の行の高さ。
- `internal/tui/keymap.go`: 未送信の段の `footerHints`。
- `docs/tui.md`・`docs/en/tui.md`。

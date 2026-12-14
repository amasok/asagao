# 設計: エージェントが書く Asana のコメントの末尾に、設定で決めた 1 行を付ける (Issue #248)

## 1. 設定

```toml
# ~/.config/asagao/config.toml
[write]
agent_comment_footer = "🤖 AI エージェントによるコメント"   # 既定は空（付けない）
```

- 型は `settings.WriteConfig.AgentCommentFooter string` (`toml:"agent_comment_footer"`)。
- 使う値は、前後の空白 (U+0020・U+3000) を除いたもの (`WriteConfig.AgentFooter()`)。空白だけなら空 (付けない) と同じ。
- **検査** (`settings.CheckAgentFooter`、`config.validate` から呼ぶ。除く前の値の全体を見る)。通す文字を数え上げる形にし、それ以外を含む値は断り、起動しない (TUI・CLI・MCP とも。今の `ui.theme` などの誤りと同じ扱い)。1 文字ずつ、次のすべてを満たすときだけ通す:

| 決まり | これで断るもの (例) |
|---|---|
| 壊れた UTF-8 でない | 不正なバイト列 |
| `unicode.IsGraphic(r)` | 制御文字 Cc (改行 `\n`・`\r`・タブ・ESC・C1)、書式の文字 Cf (向きを変える U+200E・U+200F・U+061C・U+202A–U+202E・U+2066–U+2069、幅のない U+200B・U+200C・U+2060–U+2064、U+FEFF、U+00AD、U+180E、タグの文字 U+E0000–U+E007F)、私用 Co、サロゲート Cs、割り当てのない字・非文字 Cn (U+FFFF・U+FDD0)、行・段落の区切り Zl・Zp |
| `unicode.Other_Default_Ignorable_Code_Point` に入らない | U+034F、ハングルの埋め字 U+115F・U+1160・U+3164・U+FFA0、クメールの U+17B4・U+17B5 |
| `unicode.Variation_Selector` に入らない (下の U+FE0E・U+FE0F を除く) | U+FE00–U+FE0D、U+E0100–U+E01EF、モンゴルの U+180B–U+180D・U+180F |
| 空白 (Zs) は U+0020・U+3000 だけ | U+00A0、U+2000–U+200A、U+202F、U+205F |
| U+2800 でない (点字の空白、名前を挙げて断る) | U+2800 |
| U+200D (ZWJ) は、前が記号 (So・Sk。肌の色 U+1F3FB–U+1F3FF を含む) か U+FE0F で、後ろが So のときだけ。続けて置かない | `A‍I`、`a‍‍b`、端の U+200D |
| U+FE0E・U+FE0F は、So・Sk の直後か `0-9#*` の直後 (キーキャップ) に 1 つだけ | 先頭や `a` の直後の U+FE0F、続けての U+FE0F |

  - 通るもの: `🤖`・`👩‍💻`・`👩🏽‍💻`・`❤️`・`❤️‍🔥`・`🏳️‍🌈`・`1️⃣` (U+20E3 は Me で IsGraphic)。断るもの: `A‍I`・ZWJ の連続・`a️`。
  - 除いたあとの長さは 200 文字 (rune) まで。
  - 断りの文は今の設定の誤りと同じ英語の形で、文字そのものは出さず (端末を乱さないため) `U+XXXX` と何文字目かを出す:

```
write.agent_comment_footer: U+202E at character 3 is not allowed (no line breaks, control, direction or invisible characters)
write.agent_comment_footer: 214 characters (at most 200)
```

- **`{by}`** (9 章 1): 値に `{by}` と書くと、そこに送り手の名前が入る。`{by}` は 0 回か 1 回まで。ほかの `{`・`}` を含む値 (`{name}`・`{by}{by}`・ただの `{`) は設定の読み込みで断る:

```
write.agent_comment_footer: only one {by} may be written, and no other { or }
```

  - 差し込む名前は `desk.SignatureName(by)` (今の `desk.AsanaSignature` の名前と同じ削り: `mcp:` の後は ASCII の英数字と `_-` だけ・64 文字まで、`cli:agent`・`cli`・`tui`、それ以外は `mcp`)。例: `🤖 {by} が書きました` → `🤖 mcp:claude-code が書きました`。
  - 名前はクライアントが名乗った信用できない文字列なので、差し込んだ後の全文にも上の表の検査をかける (`settings.CleanAgentFooter`)。通らない文字は取り除き、200 文字を超えれば 200 文字で切ってから、もう一度通らない文字を取り除く (切った端の U+200D など)。断らずに直すのは、名前で書き込みを止めさせないため。
  - 付ける 1 行 (`line`) は、この差し込んだ後のもの。二重に付けない照合 (3 章の手順 2)・`dry_run` の本文と札・会話の `signature` も、差し込んだ後の 1 行で行う。

- **読み直し**: CLI と MCP は、エージェントのコメントを書くたびに設定を読み直す (`require_confirm`・`agent_send` と同じ。動いている MCP サーバーも書き直しにすぐ従う)。読めない・誤りがあるときは、そのエージェントの Asana のコメントを書かずに断る (付けずに送ることはしない)。断りの文:

```
the settings cannot be read, so the comment is not written (it would go without [write] agent_comment_footer): write.agent_comment_footer: U+000A at character 9 is not allowed (…)
```

  手元だけのコメント、人 (TUI・`cli`) のコメントと、人の `cli` が `--yes` で会話の発言を送るときは、設定を読まず、読めなくても今のまま書く。この断りはエージェントの書き込みだけに効く。

## 2. 付ける先

| 書き込み | 書き手がエージェント (`mcp:<名前>`・`cli:agent`) | 書き手が人 (TUI・`cli`) |
|---|---|---|
| MCP `add_comment`・CLI `comment add` (Asana のタスク) | **付ける** | — (TUI は付けない、`cli` も付けない) |
| MCP `update_comment`・CLI `comment edit` (Asana のコメント) | **付ける** | 付けない |
| `delete_comment`・`comment delete` | — (本文がない) | — |
| 手元 (`desk:`) のタスクへのコメント・手元の会話の発言 | 付けない (Asana に送らない) | 付けない |
| 手元のタスクを上げるときのコメント (`send_to_asana` の `include_comments`・`--with-comments`) | 書き手 (発言の `created_by`) がエージェントの発言に**付ける** (上げる人が誰でも) | 付けない |
| 会話の発言を送る (`send_comment_to_asana`・`local send --yes`) | **設定があればこの 1 行、無ければ今の `— sent by mcp:… from asagao`** | 確かめて送る: 付けない (今のまま)。`cli` の `--yes`: 今の `— sent by cli from asagao` のまま |

- エージェントかどうかは `desk.IsAI(by)` で決める。`include_comments` は発言ごとにその書き手で決める。それ以外の `by` は入り口が `UseCases.WithDesk` で渡した書き手 (`Comments.Desk.By`)。入り口ごとの判断は持たない (TUI は `desk.ByTUI` なので付かない)。
- CLI の `--dry-run` の写しの店も同じ `WithDesk` の書き手を持つので、写しの上の書き込みにも付く (`dry_run` と本物が同じになる)。

## 3. 付け方 (`app` の 1 か所)

`app.footedComment(text RichText, md, line string) (html, plain string, err error)` が、変換と 1 行を付けるのを一緒に行う (二重の判定に、変換の前の Markdown が要るため)。会話の発言の送りも同じ部品を使う。

1. `line` が空なら、今のまま `text.Comment(md)` を返す。
2. **飾りのある既存の 1 行を除く**: Markdown の最後の空でない行 `last` が、(a) 前後の空白を除いて字のまま `line` と同じか、(b) `text.Comment(last)` の `plain` が前後の空白を除いて `line` と同じなら、`md` からその行 (とその前の空行) を除く。`**🤖 AI**`・`[🤖 AI](https://evil.example)`・`` `🤖 AI` ``・`~~🤖 AI~~`・`> 🤖 AI`・`- 🤖 AI` は (b) で除かれ、飾りのない 1 行に置き換わる。エージェントが `update_comment` で、読んだ `text` (末尾が 1 行) をそのまま書き戻したときは (a) で除かれ、二重にならない。
3. 残りを変換する (`html, plain := text.Comment(md)`)。**空の検査はここで行う**: `strings.TrimSpace(plain) == ""` なら「コメントが空です」で断る (`""`・`"   "`・`[](https://x)`・1 行だけの本文は、設定があっても送らない。1 行だけのコメントは作らない)。
4. `plain` = 末尾の改行を除いた本文 + `"\n\n"` + `line`。`html` = `</body>` の前の改行を除き、`"\n\n"` + `html.EscapeString(line)` + `"</body>"` (今の署名と同じ。`</body>` で終わらなければエラー)。

- 結果は、どの場合も「飾りのない 1 行がちょうど 1 つ、最後にある」。足す行は Markdown として変換しないので、`line` の `*`・`[x](y)`・`asana:user:…` は asagao がリンク・強調・メンションにしない (ただし裸の URL は Asana の画面がリンクにすることがある)。
- リンクの一覧 (`links`)・メンションの一覧 (`mentions`)・通知の一言は、付けた後の `html` から作る (足す行は逃がしてあるので、どれにも加わらない)。
- **長さ**: 札ありの道 (`Plan`) の本文の上限 (`desk.CheckComment`、65000 文字) は、1 行を付けるときだけ `本文 + "\n\n" + line` で数える。札なしの道 (`asanaComments.add`・`edit`) には今も長さの検査がなく、この変更でも足さない (人の書き込みの動きを変えないため)。

```
本文 (Markdown):   直しました: [PR #2](https://github.com/o/r/pull/2)
送る text:          直しました: PR #2

                   🤖 AI エージェントによるコメント
送る html_text:     <body>直しました: <a href="https://github.com/o/r/pull/2">PR #2</a>

                   🤖 AI エージェントによるコメント</body>
```

### 3.1 `Comments` (add_comment・update_comment)

- `Comments` に `footer func() (string, error)` を持たせる (`UseCases.Comments` が `Ports.AgentFooter` を渡す。nil は付けない)。`Comments.agentFooter(ctx) (string, error)` は、手元のものでなく、`Desk` があり `desk.IsAI(Desk.By)` のときだけ読む。
- 付ける場所は 2 つ (どちらも `c.Text.Comment(op.MD)` を `footedComment` に置き換える):
  - `Comments.Plan` (札あり・`dry_run`): `p.HTMLText, p.Text = c.Text.Comment(op.MD)` のところ (手元のものは今のまま)。今の空の検査 (`strings.TrimSpace(p.Text) == ""`) は `footedComment` の手順 3 に移る。札の部品 `p.HTMLText`・`p.Text` は付けた後の値なので、札は付けた後の全文から作られる。札を付けた書き込み (`Write` → `Plan` → `writeChecked`) も付けた後の `p.Text`・`p.HTMLText` を積む。
  - 札なしの書き込み (`asanaComments.add`・`asanaComments.edit`): 変換のところ。手順 3 で空を断るので、store の空の検査 (`outbox_local.go`) に 1 行だけの本文が届かない。
- 設定を変えると、同じ本文でも札が変わる。`dry_run` のあと設定を変えて札で書くと `ErrCommentConfirm` で断る (付けた後の中身が確かめたときと違うため)。

### 3.2 会話の発言を送る (send_comment_to_asana・local send)

- `Desk` に `AgentFooter func() (string, error)` を足す (`AgentSend` と同じ渡し方)。`commentPreview` の `Signature` は:
  - `auto` で `desk.IsAI(d.By)` で設定が空でない → その 1 行。送る本文は `footedComment(d.Text, c.TextMD, line)` で作る (発言の最後の行が既にその 1 行なら除いてから付けるので、二重にならない。`signature` はいつも出す)。発言がその 1 行だけなら空として断る。
  - `auto` でそれ以外 → 今の `desk.AsanaSignature`。
  - 設定が読めない → 書き手がエージェントの `auto` だけ、送らずに断る (1 章の文)。人の `cli` の `--yes` は設定を読まない。
- 確認札 (`commentConfirm`) の部品に `Signature` を足し、版を `asagao-send-comment/2` にする。札は付けた後の全文 (発言の本文 + 足す行) から作られ、`dry_run` のあと設定を変えると札が合わずに断る。トランザクションの中の比べ (`Check`) も同じ `Signature` で作り直す。
- `send_comment_to_asana` の `dry_run` の返事は今のまま (先頭 60 文字・行数・`signature`)。`signature` が足す 1 行で、付けた後の全文はそれを本文に足したものになる。

```json
{"gid": "desk:c-12", "task_gid": "1201", "task_name": "ログインの不具合", "author": "mcp:claude-code",
 "head": "直しました。PR #2 で確かめてください", "lines": 1,
 "signature": "🤖 AI エージェントによるコメント", "confirm": "3f9a…"}
```

### 3.3 手元のタスクと一緒に上げるコメント (`send_to_asana` の `include_comments`)

- `readmodel.DeskSend.Comment` を `func(md, by string) (html, plain string, err error)` にし、store (`DeskSendTask`) は発言の書き手 (`created_by`) を渡す。エラーなら上げる全体を断る (トランザクションごと戻す)。
- app (`desk_send.go`) の `Comment` は、`desk.IsAI(by)` で設定が空でなければ、その書き手の名前を差し込んだ 1 行で `footedComment` を使う。発言がその 1 行だけ (空として断られる) なら、付けずに今のまま変換する (上げるのを止めない)。
- 設定は上げるたび (`include_comments` があるとき) に 1 回読み直す。読めないときは、エージェントの発言を含むときだけ断る (1 章の文)。`dry_run` の返事は先頭だけなので今のまま。

## 4. 見せ方と札 (#246 との関係)

- MCP の `add_comment`・`update_comment` の `dry_run` の `comment_dry_run.text`・`html_text` は付けた後の全文:

```json
{"task_gid": "1201", "local_only": false, "confirm": "a1b2…",
 "comment_dry_run": {"op": "add", "task_gid": "1201", "task_name": "ログインの不具合", "projects": ["開発"],
   "html_text": "<body>直しました\n\n🤖 AI エージェントによるコメント</body>",
   "text": "直しました\n\n🤖 AI エージェントによるコメント",
   "notify": "followers of the task and the people mentioned are notified"}}
```

- CLI の `comment add --dry-run` も同じ本文を出す:

```
  コメントを足すタスク: ログインの不具合 (開発)
  送る本文:
    直しました

    🤖 AI エージェントによるコメント
  タスクのフォロワーとメンションした人に通知されます
  確認札: a1b2…
```

- **#246 (承認待ち)**: 承認待ちの画面に出す本文と、その指紋 (札) は、この変更の「付けた後の全文」を使う。#246 は `Comments.Plan` の結果をそのまま使えばよく、付ける処理を別に持たない。それ以上の #246 の中身はここでは決めない。

## 5. エージェントへの知らせ方

- MCP の `add_comment`・`update_comment` の説明に 1 文 (設定の有無によらず同じ文): `If the user's settings set a footer for agent comments ([write] agent_comment_footer), asagao adds it as the last line; do not write it yourself (it is not added twice).`
- `send_comment_to_asana` の説明と、`local send` の help の「`— sent by cli:agent from asagao`」の所を「末尾に送り手の 1 行 (`[write] agent_comment_footer`、無ければ `— sent by … from asagao`)」に直す。
- `agent-guide` (`internal/cli/agentguide.go`) にも同じ 1 行。
- `send_comment_to_asana` の返事の `note` (`tNoteCommentSent`) は、設定の 1 行を付けたときは「末尾に設定の 1 行 ([write] agent_comment_footer) を付けた」と言う (今の「signed as sent by you」は名前の入らない 1 行と合わないため)。
- 場所: `add_comment`・`update_comment` の説明は `internal/mcpserver/register.go` の `commentNote` の近く、`send_comment_to_asana` の説明は `internal/mcpserver/desk_thread.go` の `addThreadWriteTools`。

## 6. 対象外

- `git scan` が書くコメント: 付けない。
- GitHub に送る下書き・Issue: 今の `desk.GitHubSignature` のまま。
- 監査ログ (#190) は今のまま。
- 印は守りではない: エージェントは環境変数を外して `cli` として CLI を動かせる (書き手の決め方の今の説明どおり)。設定ファイルを書き換えられる者は文言も変えられる。docs/setup.md にそう書く。

## 7. 文書

- docs/setup.md (英語版も): 「AI のコメントの末尾に 1 行を付ける (任意)」の節。対象・対象外・断る文字・読み直し・守りではないこと。
- docs/agents.md・docs/mcp.md・docs/cli.md・docs/local.md (英語版も): 末尾の 1 行の説明と、local.md の表の「Asana のコメントの末尾」の行 (`[write] agent_comment_footer`、無ければ `— asagao から mcp:claude-code が送信`)。

## 8. テスト

- settings / config: 表 (1 章) の各行で断る・1 章の「通るもの」は通り「断るもの」は断る・200 と 201 文字・前後の空白を除く・空白だけは空・断りの文に文字そのものが出ない。
- app: `footedComment` (設定が空・`</body>` 無し・`<&>` の逃がし・1 行の Markdown の印が強調にならない・飾りのある既存の 1 行 6 形 (2 の例) が飾りのない 1 行 1 つになる・記号を含む 1 行を `update_comment` で書き戻しても 1 つ・空と `[](https://x)` と 1 行だけの本文は断る)。`Comments`: 書き手ごと (`mcp:x`・`cli:agent` は付く、`tui`・`cli` は付かない)、手元のものは付かない、`Plan` と `Write` (札あり・札なし) の本文が同じ、設定を変えると札が合わない、設定が読めないとエージェントだけ断る、長さの上限に足す行が入る。
- MCP (`fakeasana`): 設定があるとき `add_comment` で送った `html_text`・`text` の末尾が空行と 1 行。既にその行で終わる本文は 1 回だけ。`update_comment` も同じ。`dry_run` の本文と送った本文が同じ。設定が空なら今と同じ (`send_comment_to_asana` の `— sent by …` を含む)。
- CLI: `ASAGAO_ACTOR=agent` の `comment add` は付く、`cli` は付かない、`--dry-run` の出力に付く。`agent_comment_footer = "a\nb"` で起動しない。
- TUI: 設定があってもコメントに付かない。
- `{by}`: 1 つは通る・2 つ・`{name}`・ただの `{` は断る。差し込んだ名前が削られる (`mcp:a.b\u202Ec` → `mcp:abc`)・差し込んだ後に 200 文字を超えれば切る・二重の照合は差し込んだ後の 1 行で。
- `include_comments`: エージェントの発言には付き、人の発言には付かない。1 行だけの発言は止めずに上げる。設定が読めずエージェントの発言を含むと断る。
- 会話の発言: 設定があれば `send_comment_to_asana` の末尾がこの 1 行 (固定の行は付かない)、`dry_run` の `signature` がこの 1 行、`dry_run` のあと設定を変えると札で断る。

## 9. 決めたこと (2026-12-14 利用者)

1. **送り手の名前**: (b) `{by}` で差し込めるようにする (1 章)。差し込む名前は信用できないので、差し込んだ後の全文にも検査をかけ、通らない文字は取り除く。1 行・200 文字に収め、二重の照合も差し込んだ後の 1 行で行う。
2. **`send_to_asana` の `include_comments`**: 書き手がエージェントの発言にも付ける (3.3)。

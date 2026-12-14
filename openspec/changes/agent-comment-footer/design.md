# 設計: エージェントが書く Asana のコメントの末尾に、設定で決めた 1 行を付ける (Issue #248)

## 1. 設定

```toml
# ~/.config/asagao/config.toml
[write]
agent_comment_footer = "🤖 AI エージェントによるコメント"   # 既定は空（付けない）
```

- 型は `settings.WriteConfig.AgentCommentFooter string` (`toml:"agent_comment_footer"`)。
- 使う値は、前後の空白 (U+0020・U+3000) を除いたもの (`WriteConfig.AgentFooter()`)。空白だけなら空 (付けない) と同じ。
- **検査** (`settings.CheckAgentFooter`、`config.validate` から呼ぶ。除く前の値の全体を見る)。次を含む値は断り、起動しない (TUI・CLI・MCP とも。今の `ui.theme` などの誤りと同じ扱い):

| 断るもの | 例 |
|---|---|
| 制御文字 (Unicode の Cc: C0・DEL・C1) | 改行 `\n`・`\r`、タブ、ESC |
| 行・段落の区切り (Zl・Zp) | U+2028・U+2029 |
| 書式の文字 (Cf) | 向きを変える文字 (U+200E・U+200F・U+061C・U+202A–U+202E・U+2066–U+2069)、幅のない空白・つなぎ (U+200B・U+200C・U+2060–U+2064)、U+FEFF、U+00AD、U+180E、タグの文字 (U+E0000–U+E007F) |
| U+0020・U+3000 以外の空白 (Zs) | U+00A0、U+2000–U+200A、U+202F、U+205F |
| 私用・サロゲート (Co・Cs)、壊れた UTF-8 | U+E000 |
| 見えない字 | ハングルの埋め字 (U+115F・U+1160・U+3164・U+FFA0)、U+2800、U+034F |
| 異体字の選び (U+FE00–U+FE0D・U+E0100–U+E01EF) | 文字の中に情報を隠せるため |
| 前に字のない U+FE0E・U+FE0F、続けての U+FE0E・U+FE0F | 先頭の U+FE0F |
| 端か空白の隣にある U+200D (ZWJ) | `"‍🤖"` |

  - 絵文字に要る U+200D (字と字のあいだ) と U+FE0E・U+FE0F (字の直後に 1 つ) は通す (`👩‍💻`・`❤️`)。
  - 除いたあとの長さは 200 文字 (rune) まで。
  - 断りの文は今の設定の誤りと同じ英語の形で、文字そのものは出さず (端末を乱さないため) `U+XXXX` と何文字目かを出す:

```
write.agent_comment_footer: U+202E at character 3 is not allowed (no line breaks, control, direction or invisible characters)
write.agent_comment_footer: 214 characters (at most 200)
```

- **読み直し**: CLI と MCP は、エージェントのコメントを書くたびに設定を読み直す (`require_confirm`・`agent_send` と同じ。動いている MCP サーバーも書き直しにすぐ従う)。読めない・誤りがあるときは、そのエージェントの Asana のコメントを書かずに断る (付けずに送ることはしない)。断りの文:

```
the settings cannot be read, so the comment is not written (it would go without [write] agent_comment_footer): write.agent_comment_footer: U+000A at character 9 is not allowed (…)
```

  手元だけのコメント、人 (TUI・`cli`) のコメントは、設定が読めなくても今のまま書く (設定を読まない)。

## 2. 付ける先

| 書き込み | 書き手がエージェント (`mcp:<名前>`・`cli:agent`) | 書き手が人 (TUI・`cli`) |
|---|---|---|
| MCP `add_comment`・CLI `comment add` (Asana のタスク) | **付ける** | — (TUI は付けない、`cli` も付けない) |
| MCP `update_comment`・CLI `comment edit` (Asana のコメント) | **付ける** | 付けない |
| `delete_comment`・`comment delete` | — (本文がない) | — |
| 手元 (`desk:`) のタスクへのコメント・手元の会話の発言 | 付けない (Asana に送らない) | 付けない |
| 会話の発言を送る (`send_comment_to_asana`・`local send --yes`) | **設定があればこの 1 行、無ければ今の `— sent by mcp:… from asagao`** | 確かめて送る: 付けない (今のまま)。`cli` の `--yes`: 今の `— sent by cli from asagao` のまま |

- エージェントかどうかは `desk.IsAI(by)` で決める。`by` は入り口が `UseCases.WithDesk` で渡した書き手 (`Comments.Desk.By`)。入り口ごとの判断は持たない (TUI は `desk.ByTUI` なので付かない)。
- CLI の `--dry-run` の写しの店も同じ `WithDesk` の書き手を持つので、写しの上の書き込みにも付く (`dry_run` と本物が同じになる)。

## 3. 付け方 (`app` の 1 か所)

`app.appendFooter(html, plain, line string) (string, string, error)` を新しく置き、会話の発言の送り (`Desk.SendComment`、今の署名を足すところをこれに置き換える) と `Comments` の両方から使う。

1. `line` が空なら何もしない。
2. `plain` (Asana に送る `text`) の末尾の空白・改行を除いた最後の行が、前後の空白を除いて `line` と同じなら何もしない (二重に付けない)。
3. それ以外は `plain` = 末尾の改行を除いた本文 + `"\n\n"` + `line`。`html` = `</body>` の前の改行を除き、`"\n\n"` + `html.EscapeString(line)` + `"</body>"` (今の署名と同じ。`</body>` で終わらなければエラー)。

- Markdown として変換しない (足すのは変換のあと) ので、`line` の `*`・`[x](y)`・`asana:user:…` は、リンク・強調・メンションにならない。リンクの一覧 (`links`)・メンションの一覧 (`mentions`)・通知の一言は、付ける前の本文から今のまま作る (足す行はどれにもならない)。
- 二重の判定は Asana が見せる文字で比べる。エージェントが Markdown で書いて見え方が変わるもの (`**AI**` → `AI`) は同じと見ず、もう一度付く。
- **長さ**: 本文の上限 (`desk.CheckComment`、65000 文字) は、付けるときは `本文 + "\n\n" + line` で数える。

```
本文 (Markdown):   直しました: [PR #2](https://github.com/o/r/pull/2)
送る text:          直しました: PR #2

                   🤖 AI エージェントによるコメント
送る html_text:     <body>直しました: <a href="https://github.com/o/r/pull/2">PR #2</a>

                   🤖 AI エージェントによるコメント</body>
```

### 3.1 `Comments` (add_comment・update_comment)

- `Comments` に `footer func() (string, error)` を持たせる (`UseCases.Comments` が `Ports.AgentFooter` を渡す。nil は付けない)。`Comments.agentFooter(ctx) (string, error)` は、手元のものでなく、`Desk` があり `desk.IsAI(Desk.By)` のときだけ読む。
- 付ける場所は 2 つ:
  - `Comments.Plan` (札あり・`dry_run`): `p.HTMLText, p.Text = c.Text.Comment(op.MD)` の直後 (手元のものは除く)。札の部品 `p.HTMLText`・`p.Text` は付けた後の値なので、札は付けた後の全文から作られる。札を付けた書き込み (`Write` → `Plan` → `writeChecked`) も付けた後の `p.Text`・`p.HTMLText` を積む。
  - 札なしの書き込み (`asanaComments.add`・`asanaComments.edit`): 変換の直後。
- 設定を変えると、同じ本文でも札が変わる。`dry_run` のあと設定を変えて札で書くと `ErrCommentConfirm` で断る (付けた後の中身が確かめたときと違うため)。

### 3.2 会話の発言を送る (send_comment_to_asana・local send)

- `Desk` に `AgentFooter func() (string, error)` を足す (`AgentSend` と同じ渡し方)。`commentPreview` の `Signature` は:
  - `auto` で `desk.IsAI(d.By)` で設定が空でない → `appendFooter` が付けるならその 1 行、本文が既にその行で終わるなら空 (`signature` を出さない)。
  - `auto` でそれ以外 → 今の `desk.AsanaSignature`。
  - 設定が読めない → 送らずに断る (1 章の文)。
- 確認札 (`commentConfirm`) の部品に `Signature` を足し、版を `asagao-send-comment/2` にする。札は付けた後の全文 (発言の本文 + 足す行) から作られ、`dry_run` のあと設定を変えると札が合わずに断る。トランザクションの中の比べ (`Check`) も同じ `Signature` で作り直す。
- `send_comment_to_asana` の `dry_run` の返事は今のまま (先頭 60 文字・行数・`signature`)。`signature` が足す 1 行で、付けた後の全文はそれを本文に足したものになる。

```json
{"gid": "desk:c-12", "task_gid": "1201", "task_name": "ログインの不具合", "author": "mcp:claude-code",
 "head": "直しました。PR #2 で確かめてください", "lines": 1,
 "signature": "🤖 AI エージェントによるコメント", "confirm": "3f9a…"}
```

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
- 返事の `note` は変えない (`tNoteCommentSent` の「signed as sent by you」はそのままで合う)。

## 6. 対象外

- `send_to_asana` の `include_comments`・`--with-comments` (手元のタスクを上げるときのコメント)、`git scan` が書くコメント: 付けない。前者はエージェントが書いた発言が署名なしで Asana に行く道として残るので、docs/agents.md の「守れないこと」に書く。
- GitHub に送る下書き・Issue: 今の `desk.GitHubSignature` のまま。
- 監査ログ (#190) は今のまま。
- 印は守りではない: エージェントは環境変数を外して `cli` として CLI を動かせる (書き手の決め方の今の説明どおり)。設定ファイルを書き換えられる者は文言も変えられる。docs/setup.md にそう書く。

## 7. 文書

- docs/setup.md (英語版も): 「AI のコメントの末尾に 1 行を付ける (任意)」の節。対象・対象外・断る文字・読み直し・守りではないこと。
- docs/agents.md・docs/mcp.md・docs/cli.md・docs/local.md (英語版も): 末尾の 1 行の説明と、local.md の表の「Asana のコメントの末尾」の行 (`[write] agent_comment_footer`、無ければ `— asagao から mcp:claude-code が送信`)。

## 8. テスト

- settings / config: 表 (1 章) の各文字で断る・ZWJ と異体字の選びの絵文字は通る・200 と 201 文字・前後の空白を除く・空白だけは空・断りの文に文字そのものが出ない。
- app: `appendFooter` (空・二重・`</body>` 無し・`<&>` の逃がし・Markdown の印が強調にならない)。`Comments`: 書き手ごと (`mcp:x`・`cli:agent` は付く、`tui`・`cli` は付かない)、手元のものは付かない、`Plan` と `Write` (札あり・札なし) の本文が同じ、設定を変えると札が合わない、設定が読めないとエージェントだけ断る、長さの上限に足す行が入る。
- MCP (`fakeasana`): 設定があるとき `add_comment` で送った `html_text`・`text` の末尾が空行と 1 行。既にその行で終わる本文は 1 回だけ。`update_comment` も同じ。`dry_run` の本文と送った本文が同じ。設定が空なら今と同じ (`send_comment_to_asana` の `— sent by …` を含む)。
- CLI: `ASAGAO_ACTOR=agent` の `comment add` は付く、`cli` は付かない、`--dry-run` の出力に付く。`agent_comment_footer = "a\nb"` で起動しない。
- TUI: 設定があってもコメントに付かない。
- 会話の発言: 設定があれば `send_comment_to_asana` の末尾がこの 1 行 (固定の行は付かない)、`dry_run` の `signature` がこの 1 行、`dry_run` のあと設定を変えると札で断る。

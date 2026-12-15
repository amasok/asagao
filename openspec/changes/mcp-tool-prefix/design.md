# 設計: `asagao mcp --tool-prefix` (Issue #258)

## 0. 言葉

- **中の名前**: 今の道具・prompt の名前 (`add_comment`、`standup`)。コードの表・`--allow-write`・記録が使う。
- **見える名前**: クライアントに見せて呼ばせる名前。接頭辞 P があれば `P` + 中の名前、無ければ中の名前と同じ。
- **名前の一覧**: asagao がどのモードでも登録しうる道具・prompt の中の名前のすべて (`--read-only`・プラン・`--allow-write` で隠れるものも含む)。

## 1. フラグと、断る値

```
asagao mcp --tool-prefix asagao_
```

- 型は文字列、既定は空。空 (付けない・`--tool-prefix ""`) なら今とちょうど同じ (2 章の middleware も入れない)。
- 形: `^[a-z0-9_]{1,16}$`。最後の `_` は求めない (`asagao` でも `asagaoadd_comment` になるだけ)。MCP の道具名の上限 (128 文字) には、一番長い中の名前 (`create_project_from_template`、28 文字) + 16 で収まる。
- **別の道具になる値を断る**: P + (名前の一覧のどれか) が、名前の一覧の別の名前と同じになる P は断る。今の一覧で当たる P は無いが、道具が足されたときのためにテストではなく起動のときに確かめる (4 章の「黙って守りを失わない」の土台)。
- 確かめるのは `mcpserver.ParseToolPrefix(s string) (ToolPrefix, error)` の 1 か所。`asagao mcp` と `asagao hook allow-local-only` の両方がこれを使う。
- 断るのは、store を開く前 (`--allow-write` の確かめと同じ所)。終了コードは今の起動の誤りと同じ。

エラーの文 (i18n の組。yugao#189 と形をそろえる):

```
$ asagao mcp --tool-prefix 'Asagao-'
Error: --tool-prefix "Asagao-": use only a-z, 0-9 and _, at most 16 characters
エラー: --tool-prefix "Asagao-": 使えるのは a-z・0-9・_ だけで、16 文字までです

$ asagao mcp --tool-prefix list_
(当たる道具があったとき)
Error: --tool-prefix "list_": list_<tool> would be the name of another tool (list_tags); choose another prefix
エラー: --tool-prefix "list_": list_<道具> が別の道具の名前 (list_tags) になります。別の接頭辞にしてください
```

付けたときは、起動のときに標準エラーに 1 行だけ出す (MCP のクライアントの記録に残る):

```
asagao mcp: tool names are <prefix><tool> (e.g. asagao_add_comment). Rewrite the permission rules (allow, deny, ask) for them, and pass --tool-prefix to asagao hook allow-local-only.
```

`--allow-write` に見える名前を書いたとき (`--allow-write asagao_add_comment --tool-prefix asagao_`) は、今の「書き込みの道具ではありません」の文に 1 文足す: `--allow-write takes the name without --tool-prefix (add_comment)`。判断は今のまま (断る)。

## 2. 名前の付け外し (1 か所でする)

`internal/mcpserver/toolnames.go` (新) に置く。

```go
type ToolPrefix struct{ p string }                 // 空なら何もしない
func ParseToolPrefix(s string) (ToolPrefix, error)
func (p ToolPrefix) Public(name string) string     // 中 → 見える
func (p ToolPrefix) Internal(name string) (string, bool) // 見える → 中。P で始まらなければ false
func (p ToolPrefix) Text(s string) string          // 3 章
var toolNameList, promptNameList []string          // 名前の一覧 (手で持つ。テストで登録と突き合わせる)
```

`Server` に `ToolPrefix ToolPrefix` を足し、`New` で middleware を **一番外** に入れる。

```go
srv.AddReceivingMiddleware(s.publicNames, s.receive) // 最初のものが一番外 (go-sdk の addMiddleware)
```

`s.publicNames` がすること (P が空なら `next` をそのまま呼ぶ):

| メソッド | 来たとき | 返すとき |
|---|---|---|
| `tools/list` | そのまま | 各 `*mcp.Tool` を **浅くコピー** してから (SDK は登録した構造体を返すので、書き換えると登録が壊れる) `Name` を見える名前に、`Description` と `InputSchema` の中の `description` を `Text` に通す。`InputSchema` は JSON に直して `description` の文字列だけを置き換えたものにする |
| `tools/call` | `Params.Name` を `Internal` で戻す。P で始まらない・戻した名前が `s.registered` に無いなら、SDK と同じ `jsonrpc.Error{Code: CodeInvalidParams, Message: "unknown tool %q"}` を **来た名前で** 返す | 結果が `IsError` なら `Content` の `TextContent` を `Text` に通す。`error` (JSON-RPC の誤り) の `Message` も通す |
| `prompts/list` | そのまま | 各 `*mcp.Prompt` を浅くコピーし、`Name` と `Description`・引数の `Description` |
| `prompts/get` | `Params.Name` を戻す (戻らなければ SDK と同じ `unknown prompt` の誤りを来た名前で) | 誤りの `Message` を `Text` に通す。本文は 3 章 |
| ほか | そのまま | そのまま |

- これで `s.receive`・`refuseNotAllowed`・`refuseDesk`・`addTool` の中・audit・承認待ちは、今と同じく中の名前だけを見る。`req.Params.Name` を戻すのは、ほかの middleware より前。
- `instructions` は `New` の中で、組み上げた `text` の最後に `Text` に通してから `mcp.NewServer` に渡す (`allowInstructions`・`requiredInstructions`・`approvalInstructions` も含む)。
- `tools/list` のページ分けの順は中の名前の順のまま (同じ P が付くので見える名前の順とも同じ)。
- 道具の `title` には付けない。

## 3. 案内の文の置き換え

### 3.1 置き換えの決まり (`ToolPrefix.Text`)

- 名前の一覧 (道具と prompt) のどれかに、ちょうど当たる **語** を、見える名前に替える。語の前後は `[A-Za-z0-9_]` でない文字か、文字列の端。長い名前から当てる (1 回の走査。替えた後の文字列はもう見ない。`get_` のような P でも二重に付かない)。
- 日本語の文の中 (`sync_status を見て`) も、前後が上の文字でなければ当たる。
- **替えないもの** (CLI の言葉として書いた所):
  - 直前が `asagao ` (例: `` `asagao sync` ``)。
  - `--allow-write` の値として書いた所: 直前が `--allow-write ` か `--allow-write "`。
- `sync` は 1 語の道具名なので、「次の sync で送ります」も `asagao_sync` になる。どれも sync を呼べばよい所なので、意味は合う (5 章の残り)。

### 3.2 どこで通すか

| 文 | 通す所 |
|---|---|
| 道具の説明・引数の説明 | 2 章の `tools/list` の返り (登録のときの文はそのまま) |
| instructions | `New` |
| prompt の説明・引数の説明 | 2 章の `prompts/list` の返り |
| prompt の本文 | `standup`・`triage_overdue`・`weekly_review` は `s.prompt` の中で、`build` が返した文全体 (中身はプロジェクト・セクションの名前と決まった文だけ)。`ask_task` は決まった文 (前置き・囲みの外) だけ。タスクの中身 (囲みの中) は通さない |
| 道具のエラー | 2 章の `tools/call` の返り (`addTool` の `localize`・`withAuditNote` の後の誤りは SDK が `IsError` の結果にするので、そこで通る。`s.receive` が返す `IsError` の結果も同じ所で通る) |
| 案内の欄 | `addTool` の包みの中、`cleanNote` の隣 (`publicGuide(&out)`)。3.3 |

### 3.3 案内の欄

- 返り値 (`Out`) の中で、案内を書く欄は JSON の名前が `note`・`local_note`・`warnings`・`reason` のもの (どの深さでも。`string` と `[]string`)。今の欄は `io.go`・`desk.go`・`goals.go`・`templates.go`・`projects.go`・`sections.go`・`brief.go`・`timetracking.go`・`pull_reviews.go`・`desk_github.go` と、`app` の `desk_read.go`・`desk_keep.go` の `reason`。
- reflect で歩いて、これらの欄だけを `Text` に通す。`notes`・`html_notes` (タスクの本文) や名前・コメントの本文は通さない。
- 案内の欄の中に外の文字列 (エラーに含まれたタスクの名前など) があり、それが道具名とちょうど同じ語なら替わる。害は無いので受け入れる。

### 3.4 漏れを確かめるテスト (`toolnames_test.go`)

1. **名前の一覧**: `serverTools` (docs_test.go) と同じく、`ReadOnly` の有無・プランで隠れるもの・`OutDir` ありの Server を作り、登録された道具と prompt の名前の和が `toolNameList`・`promptNameList` とちょうど同じこと。道具を足して一覧に足し忘れると落ちる。
2. **見えるすべての文**: P = `zz_` で、言語 (ja・en) × モード (ふつう・`ReadOnly`・`AllowWrite`・`RequireConfirm`・`RequireApproval`・`OutDir`) の Server につなぎ、`initialize` の instructions・`tools/list` (説明と `InputSchema` の全文)・`prompts/list`・3 つの定型 prompt の本文を集める。どこにも、`zz_` が前に無い中の名前の語が無いこと (3.1 の「替えないもの」を除く)。道具名の一覧に無い名前ではなく、**一覧のすべて** を探すので、新しい道具が別の道具を名指ししても漏れない。
3. **文言の組のすべて**: `i18n` に登録された組 (日本語・英語) をすべて `Text` に通し、`zz_` の付かない中の名前の語が残らないこと。返り値の文はここから作られるので、置き換えの決まり (日本語の隣など) の漏れが分かる。`i18n` に、登録した組を順に渡す `Each(func(Text))` を足す (テストからだけ使う)。
4. **通り道**: P = `zz_` で、(a) `s.receive` が断る (`refuseDesk`・`refuseNotAllowed`)、(b) 道具が誤りを返す、(c) `withAuditNote` の付いた誤り、(d) `note` に道具名を含む成功、(e) `warnings`、(f) prompt の誤り、のそれぞれで中の名前が残らないこと。
5. **案内の欄の取りこぼし**: `addTool` で登録した `Out` の型を `s.outTypes` に覚え、すべての型を reflect で歩く。JSON の名前に `note`・`warning`・`reason`・`hint`・`message`・`advice` を含む `string`/`[]string` の欄は、3.3 の 4 つか、本文として通さない表 (`notes`・`html_notes`・…) のどちらかに入っていること。案内らしい欄を足して分け忘れると落ちる。
6. **付けないとき**: P が空で、`tools/list`・`prompts/list`・instructions が今と 1 バイトも違わないこと (付ける前の出力を golden に取らず、`ToolPrefix{}` と middleware 無しの Server の出力を比べる)。

## 4. フックとの関係

### 4.1 今のフック

- `asagao hook allow-local-only` は「許す」ことしかしない (断らない)。`mcp__<server>__` を外した残りが `LocalOnlyHookRules` の名前で、引数が手元だけのときだけ allow を出す。
- 接頭辞の付いた道具は `mcp__asana__asagao_create_task` で来る。今のフックでは残りが `asagao_create_task` で、規則に無いので何も出さない → Claude Code のいつもの確認になる。**守りは減らず、手元への書き込みでも聞かれるようになるだけ**。

### 4.2 足すもの: `asagao hook allow-local-only --tool-prefix <P>`

```
# settings.json の hooks.PreToolUse (matcher "mcp__asana__.*" は今のまま当たる)
asagao hook allow-local-only --server asana --tool-prefix asagao_
```

- `app.AllowLocalOnlyCall(rules, server, prefix, toolName, input)` に `prefix` を足し、`mcp__<server>__<P>` を外した残りで規則を引く。P で始まらない名前は許さない (そのサーバーは付けない名前では呼べない)。
- `--tool-prefix` の値は `ParseToolPrefix` で確かめる。誤りなら何も出さず、標準エラーに 1 行出して終了コード 1 (Claude Code は 2 以外の失敗を「止めない誤り」として扱い、いつもの確認になる)。
- `audit.go` の `refused` の判断は中の名前で引いているので、`prefix` は `""` を渡す。

### 4.3 黙って守りを失わないこと

| 場合 | どうなるか |
|---|---|
| サーバーに P、フックに無し | 4.1 のとおり何も許さない (聞かれる)。守りは減らない |
| サーバーに無し、フックに P | 名前が P で始まらないので何も許さない (聞かれる) |
| P と Q が違う | 同じく何も許さない |
| サーバーに P、フックに無しで、`P + 道具` が規則の別の道具の名前に見える | 1 章で、P + 一覧の名前が一覧の別の名前になる P を起動のときに断るので、起きない。フック側も同じ `ParseToolPrefix` を使う |
| Claude Code の `permissions` (allow・deny・ask) | 道具名で書いた規則は、接頭辞を付けると当たらなくなる。allow は聞かれるだけだが、**deny は効かなくなる**。asagao は読まないので、docs/mcp.md の節の最初に書き、1 章の起動の 1 行でも知らせる |

`--server` の既定 (`asana`) とつなぎ方は変えない。

## 5. 周りへの影響

| もの | 影響 |
|---|---|
| `--read-only` | 判断は今のまま (中の名前)。隠れる道具を名指しする文も 3 章で替わる |
| `--allow-write` | 書くのは中の名前のまま。起動のときの誤り (標準エラー) は替えない。instructions の「許している書き込み」(`Summary`) は見える名前になる (エージェントが呼ぶ名前)。1 章の見える名前を書いたときの 1 文 |
| `--require-confirm` | 判断は今のまま。instructions・説明の文 (`requiredInstructions`・`requiredToolDesc`) は 3 章で替わる |
| `--require-approval` | 判断と `remoteWriteTools` は今のまま。`approvalInstructions`・`approvalToolNote` は 3 章で替わる。`list_approvals`・`get_approval` の項目の `tool` は記録なので中の名前のまま (docs に書く) |
| 書き込みの記録 (audit) | 中の名前のまま |
| `asagao doctor` | asagao には無い。影響なし |
| エージェントガイド (`agentguide.go`) | MCP の行 (get_context・create_task・list_tasks を名指しする) に 1 文足す: "If the server was started with ¦--tool-prefix¦, the tool and prompt names start with that prefix." ガイドはフラグを知らないので名前は替えない |
| docs/mcp.md・docs/en/mcp.md | 節「道具名に接頭辞を付ける (`--tool-prefix`)」を足す: 使う場面 (sbx)、形と断る値、中の名前のまま のもの (`--allow-write`・記録・承認待ちの `tool`)、permissions の書き直し (deny を先に)、フックの `--tool-prefix`、案内の文も替わること。冒頭の `claude mcp add` の例に 1 行。docs/cli.md の `asagao mcp`・`asagao hook` のフラグの表 (英語版も) |
| 文書の照合のテスト | instructions の全文は P 無しの文なので今のまま通る。道具の表も今のまま |

残り (受け入れる): `sync` を手順の意味で書いた所 (「次の sync で」) も見える名前になる。外の文字列が道具名とちょうど同じ語なら、エラーや `note` の中で替わる。

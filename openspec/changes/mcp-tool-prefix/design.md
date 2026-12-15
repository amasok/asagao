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
- **別の道具になる値を断る**: P + (名前の一覧のどれか) が、名前の一覧の別の名前と同じになる P は断る。今の一覧では `un` が当たる (`un` + `link_pull_request` = `unlink_pull_request`)。道具が足されたときのために、テストではなく起動のときに確かめる (4 章の土台)。
- 確かめるのは `mcpserver.ParseToolPrefix(s string) (ToolPrefix, error)` の 1 か所。`asagao mcp` と `asagao hook allow-local-only` の両方がこれを使う。
- 断るのは、store を開く前。順は `--tool-prefix` → `--read-only` と `--allow-write` の組 → `ParseAllowWrite`。終了コードは今の起動の誤りと同じ。

エラーの文 (i18n の組。yugao#189 と形をそろえる):

```
$ asagao mcp --tool-prefix 'Asagao-'
Error: --tool-prefix "Asagao-": use only a-z, 0-9 and _, at most 16 characters
エラー: --tool-prefix "Asagao-": 使えるのは a-z・0-9・_ だけで、16 文字までです

$ asagao mcp --tool-prefix un
Error: --tool-prefix "un": unlink_pull_request would also be the name of un + link_pull_request; choose another prefix
エラー: --tool-prefix "un": un + link_pull_request が別の道具の名前 (unlink_pull_request) になります。別の接頭辞にしてください
```

付けたときは、起動のときに標準エラーに 1 行だけ出す (i18n の組。例の名前は渡された P で作る。MCP のクライアントの記録に残る):

```
asagao mcp: tool names are <P><tool> (e.g. <P>add_comment). Rewrite the permission rules (allow, deny, ask) for them, and pass --tool-prefix to asagao hook allow-local-only.
```

`--allow-write` に見える名前を書いたとき (`--allow-write asagao_add_comment --tool-prefix asagao_`) は、`internal/cli/mcp.go` で `ParseAllowWrite` の誤りを受けた後、値が P で始まり `Internal` で戻した名前が道具なら 1 文足す: `--allow-write takes the name without --tool-prefix (add_comment)`。`ParseAllowWrite` の引数は変えない。判断は今のまま (断る)。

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
| `tools/call` | `Params.Name` を `Internal` で戻す。P で始まらない・戻した名前が `s.registered` に無いなら、SDK と同じ `jsonrpc.Error{Code: CodeInvalidParams, Message: "unknown tool %q"}` を **来た名前で** 返す (この文は `Text` に通さない) | 結果が `IsError` なら `Content` の `TextContent` を `Text` に通す。`error` (JSON-RPC の誤り) の `Message` も通す。成功なら 3.3 の案内の欄 |
| `prompts/list` | そのまま | 各 `*mcp.Prompt` を浅くコピーし、`Name` と `Description`・引数の `Description` |
| `prompts/get` | `Params.Name` を戻す (戻らなければ SDK と同じ `unknown prompt` の誤りを来た名前で。`Text` に通さない) | 誤りの `Message` を `Text` に通す。本文は 3 章 |
| ほか | そのまま | そのまま |

- これで `s.receive`・`refuseNotAllowed`・`refuseDesk`・`addTool` の中・audit・承認待ちは、今と同じく中の名前だけを見る。`req.Params.Name` を戻すのは、ほかの middleware より前。
- `instructions` は `New` の中で、組み上げた `text` の最後に `Text` に通してから `mcp.NewServer` に渡す (`allowInstructions`・`requiredInstructions`・`approvalInstructions` も含む)。
- `tools/list` のページ分けの順は中の名前の順のまま (同じ P が付くので見える名前の順とも同じ)。
- 道具の `title` には付けない。

## 3. 案内の文の置き換え

### 3.1 置き換えの決まり (`ToolPrefix.Text`)

- **`_` を含む名前** (道具のほぼすべて): その名前にちょうど当たる **語** を、見える名前に替える。語の前後は `[A-Za-z0-9_]` でない文字か、文字列の端。長い名前から当てる (1 回の走査。替えた後の文字列はもう見ない。`get_` のような P でも二重に付かない)。日本語の文の中 (`sync_status を見て`) も当たる。
- **`_` を含まない名前** (今は道具の `sync` と prompt の `standup`): ふつうの語と区別できないので、バッククォートで囲んだ所 (`` `sync` ``) だけを替える。道具・prompt を名指ししている決まった文は、段 2 でバッククォートで書き直す (今の文: `text_notes.go` の「call sync」「see sync_status」の類、instructions の "Call sync first"、`tErrAllowSync` は起動の誤りなので対象外)。「次の同期で」「a sync fetches」のような名詞の sync、"a daily standup" は替わらない。
- **替えないもの** (利用者の値と CLI の言葉):
  - 直前が `asagao ` (例: `` `asagao sync` ``)。
  - 直前が `/`・`\`・`~`・`.`・`-`・`"`・`=` のどれか、または直後が `/`・`\`・`-`・`"`・`=` のどれか (パス、`%q` で引用した値、`custom_fields=…` の欄の名前)。`update_task:due_on` の `update_task` は替わる (instructions の許している書き込みは、エージェントが呼ぶ名前で見せる)。今の決まった文で、道具名がこの位置に来る所が無いことは確かめてある (段 2 のテスト 3.4-3 が守る)。
  - 「」の中。
- 利用者の値を埋め込んだ文は、なるべく **書式の側** で通す (3.2)。上の「替えないもの」は、全文に通すしかない所 (道具の説明に入るフォルダ、エラーの文) の守り。

### 3.2 どこで通すか

| 文 | 通す所 |
|---|---|
| 道具の説明・引数の説明 | 2 章の `tools/list` の返り。P は起動のときに決まるので、最初の 1 回の変換を道具ごとに覚えておく (`--allow-write` で隠すものは今の middleware のとおり)。説明に入るフォルダ (`s.uploadFolders()`・`OutDir.Path()`) は 3.1 の「替えないもの」で守る |
| instructions | `New`。組み上げた全文 (`allowInstructions` の `Summary` の欄の名前は引用符の中なので替わらず、道具名は替わる) |
| prompt の説明・引数の説明 | 2 章の `prompts/list` の返り |
| prompt の本文 (定型の 3 つ) | `agent.go` の `promptCommon`・`writeRule` と、各 `Sprintf` の書式の文字列に通してから値 (パス・プロジェクト名・タスク名) を埋める。`build` が返した全文には通さない |
| `ask_task` の本文 | 通さない。決まった文 (`app/text_ask.go`) に道具名が無いことをテストで確かめる |
| 道具のエラー | 2 章の `tools/call` の返り (`addTool` の誤りは SDK が `IsError` の結果にするので、そこで通る。`s.receive` が返す `IsError` の結果も同じ) |
| 案内の欄 | 2 章の `tools/call` の返り。3.3 |
| 書き込みの記録の note (`withAuditNote`) | `addTool` の中で、`withAuditNote` に渡す前の `note` に通す (成功のときは別の `TextContent` になるため) |

### 3.3 案内の欄

- 返り値の中で案内を書く欄は、JSON のキーが `note`・`local_note`・`warnings`・`reason` のもの (どの深さでも)。今の欄は `mcpserver` の `io.go`・`desk.go`・`goals.go`・`templates.go`・`projects.go`・`sections.go`・`brief.go`・`timetracking.go`・`pull_reviews.go`・`desk_github.go`、`app` の `desk_read.go`・`desk_keep.go` の `reason`、`readmodel` の `Warnings []Warning` (`MarshalJSON` を持つ。`sync` の結果)。
- Go の値を reflect で歩くのではなく、middleware で成功の結果の **JSON** を歩く: `StructuredContent` を JSON に直し、上のキーの値の文字列 (と、文字列の配列・オブジェクトの配列の中の文字列) を `Text` に通す。キーの順は保つ (`json.Decoder` のトークンで歩いて書き直す)。`StructuredContent` を書き直した `json.RawMessage` にし、`Content` のうち元の JSON と同じ文の `TextContent` を書き直したもので置き換える。ほかの `TextContent` (`get_attachment` の名前とパス、記録の note) は触らない。
- `notes`・`html_notes` (タスクの本文)、名前、コメントの本文は通さない。
- 案内の欄に外の文字列 (エラーに含まれたタスクの名前など) があっても、3.1 の「替えないもの」(引用符・パス) で多くは守られる。それでも道具名とちょうど同じ語が裸で入れば替わる。害は無いので受け入れる。

### 3.4 テスト (`toolnames_test.go`・`toolnames_text_test.go`)

漏れを確かめるのは 2・4・5。3 は置き換えの決まりの確かめ。

1. **名前の一覧**: `serverTools` (docs_test.go) と同じく、`ReadOnly` の有無・プランで隠れるもの・`OutDir` ありの Server を作り、登録された道具と prompt の名前の和が `toolNameList`・`promptNameList` とちょうど同じこと。道具を足して一覧に足し忘れると落ちる。あわせて、`LocalOnlyHookRules` のどの名前も、一覧の別の名前の真の末尾でなく、一覧の別の名前を真の末尾に持たないこと (4.3)。
2. **見えるすべての文**: P = `zz_` で、言語 (ja・en) × モード (ふつう・`ReadOnly`・`AllowWrite`・`RequireConfirm`・`RequireApproval`・`OutDir`) の Server につなぎ、instructions・`tools/list` (説明と `InputSchema` の全文)・`prompts/list`・定型 3 つの prompt の本文を集める。(a) `_` を含む中の名前の語が、`zz_` の付かない形でどこにも無いこと (3.1 の「替えないもの」を除く)。(b) `_` を含まない名前がバッククォートの中に `zz_` 無しで無いこと。一覧の **すべて** を探すので、新しい道具が別の道具を名指ししても漏れない。
3. **文言の組のすべて**: `i18n` に登録された組 (日本語・英語。`NewN` の英語は 2 つの形の両方) をすべて `Text` に通し、2 の (a)・(b) が成り立つこと。日本語の隣などの決まりの確かめ。`i18n` に、登録した組の文を順に渡す `Each(func(ja string, en ...string))` を足す (テストからだけ使う)。
4. **通り道**: P = `zz_` で、(a) `s.receive` が断る (`refuseDesk`・`refuseNotAllowed`)、(b) 道具が誤りを返す、(c) `withAuditNote` の付いた誤りと成功、(d) `note` に道具名を含む成功、(e) `sync` の結果の `warnings` (`readmodel.Warning`)、(f) prompt の誤り、のそれぞれで中の名前が残らないこと。
5. **案内の欄の取りこぼし**: `addTool` で登録した `Out` の型を `s.outTypes` に覚え、すべての型を reflect で歩く (`json.Marshaler` の型も中へ)。JSON の名前に `note`・`warning`・`reason`・`hint`・`message`・`advice`・`error` を含む欄は、3.3 の 4 つか、通さない表 (`notes`・`html_notes`・…) のどちらかに入っていること。型が `string`/`[]string` でないときも同じ。
6. **利用者の値を替えない**: P = `zz_` で、`Upload` の許すフォルダ・`OutDir`・`ContextDir` に `sync`・`get_task` という段のあるパス、`standup`・`get_task` という名前のプロジェクト、`--allow-write update_task:custom_fields=sync`・`=get_task` のそれぞれで、説明・instructions・prompt の本文の中の値が変わらないこと。
7. **付けないとき**: 空の P で `Text`・`Public`・`Internal` が入力をそのまま返すこと (3 の全部の文で)、`New` が middleware を入れないこと (`tools/list` の `*mcp.Tool` が登録したものと同じポインタ)。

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
| サーバーに無し、フックに P | 来る名前は中の名前。P を外せたとしても、残りが規則の名前になるのは「P + 規則の名前 = 一覧の別の名前」のときだけで、1 章がその P を断る。なので何も許さない (聞かれる) |
| サーバーに P、フックに無しで、`P + 道具` が規則の別の道具の名前に見える | 同じく 1 章が断るので起きない。フック側も同じ `ParseToolPrefix` を使う |
| サーバーに Q、フックに P (違う値) | フックが `Q + X` を規則の名前 Y と読むのは Q + X = P + Y のとき。Q が P より短ければ X は Y で終わる別の名前、長ければ Y は X で終わる (X は Y の真の末尾)。今の一覧で、規則の名前を真の末尾に持つ名前も、規則の名前の真の末尾になる名前も無い (`unlink_pull_request` の末尾 `link_pull_request` は規則に無い)。3.4-1 のテストでこれを守る。なので何も許さない |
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
| エージェントガイド (`agentguide.go`、写しは docs/agents.md・docs/en/agents.md で `internal/cli/context_test.go` が照合) | MCP の行 (get_context・create_task・list_tasks を名指しする) に 1 文足す: "If the server was started with ¦--tool-prefix¦, the tool and prompt names start with that prefix." ガイドはフラグを知らないので名前は替えない |
| docs/mcp.md・docs/en/mcp.md | 節「道具名に接頭辞を付ける (`--tool-prefix`)」を足す: 使う場面 (sbx)、形と断る値、中の名前のまま のもの (`--allow-write`・記録・承認待ちの `tool`)、permissions の書き直し (deny を先に。deny の代わりに、中の名前で効き続けるサーバー側の `--allow-write`・`--read-only` を勧める)、フックの `--tool-prefix` (sbx では Claude Code に見えるサーバー名が gateway の名前になるので、`--server` もそれに合わせる)、案内の文も替わること。冒頭の `claude mcp add` の例に 1 行。docs/cli.md の `asagao mcp`・`asagao hook` のフラグの表 (英語版も) |
| 文書の照合のテスト | instructions の全文は P 無しの文なので今のまま通る。道具の表も今のまま |

残り (受け入れる): 外の文字列が `_` を含む道具名とちょうど同じ語で、引用符やパスの外に裸で入ったときは、エラーや `note` の中で替わる。

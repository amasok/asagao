# 設計: TUI と CLI の表示を英語でも出す (Issue #184)

## 1. 今の様子 (調べたこと)

| もの | 今 |
|---|---|
| 日本語を含む文字列の行 (テスト以外、モジュール全体) | tui 1,279、cli 568、ui/format 257、app 241、domain 114 (`desk` 36・`pullreq` 30・`task` 22)、store 152、readmodel 77、sync 71、mcpserver 45、ghsync 37、agentask 26、config 21、privfile 18、auth 18、richtext 14、そのほか (repoctx・wire・imageview・gitrepo・dates・browser・asana・github) 40。訳さない: `scripts/realcheck` 444・`scripts/demodata` 70・`scripts/hooks` 34 (開発者の道具) |
| 英語でないエラー (adapter・readmodel) | `readmodel/errors.go` の `ErrOffline`・`ErrPushBusy`・`ErrUnsentChanges`、`sync/push.go` の `ambiguousMessage`、`ghsync/projects.go` の `Warnings`、`wire/agent.go` の `ErrNoAgent`、store の入力の誤り |
| Asana に書き込む既定の文 | 複製の名前 `"<名前> のコピー"` (`mcpserver/templates.go`・`cli/template.go`・`store/relations.go`・`tui/templates.go`・`tui/extras.go`) |
| TUI のキーの案内 | `keymap.go` の `actions()` の登録表 (`label`) がメニュー・ヘルプ (`?`)・フッターを作る。`navHelp`・`footerHints` は `[2]string` の組。`key.Binding` の `WithHelp` は使っていない |
| CLI の出力 | cobra の `cmd.OutOrStdout()`・`ErrOrStderr()` に `fmt.Fprintf`。専用の層はない |
| エラー | app は日本語の `fmt.Errorf`・sentinel、型 (`FieldError`・`DeskUnsupportedError` ほか)。`wordedError` (`desk.go`) は CLI 向けと MCP 向けの 2 つの言い方を持つ。入り口は `err.Error()` をそのまま出す (`tui/anchor.go`・`mcpserver/desk.go` ほか) |
| ui/format | `StatusLabel`・`OpStateLabel`・`FieldLabel` など日本語の表示名。tui 15・cli 11・mcpserver 1 ファイルが使う |
| MCP | 道具の説明・instructions・プロンプトは英語 (#171)。結果のメモ (`ghprojects.go`・`pull_reviews.go`) とエラー (`pulls.go`・`desk_github.go`・`projects.go`・`templates.go`) は日本語 |
| 言語 | `LANG`・`LC_*` を読むコードはない。設定に言語の項目はない |
| テスト | 日本語を含む行は tui 約 1,900・cli 約 1,280・app 約 1,380・mcpserver 約 870。`t.Parallel` は cli・app・mcpserver・tui で使っていない。`testguard.Main` は HOME と XDG を一時フォルダに向ける (言語は触らない) |
| 幅のテスト | `tui/menu_test.go` が 140x30〜40x8 でメニューを描いて確かめる。golden ファイルはない |
| 文書の照合 | `cli/docs_test.go` (コマンドとフラグ)、`mcpserver/docs_test.go` (道具の表と instructions)、`tui/marks_test.go` (docs/tui.md の印の表)。docs/en の日本語を含む行は tui.md 215・local.md 66・github.md 53・cli.md 52 など約 420 |

## 2. 言語の決め方

```
1. 環境変数 ASAGAO_LANG     ja / en (ほかの値は無視して次へ)
2. config.toml [ui] language   "ja" / "en" / "auto" ("" は auto)
3. LC_ALL → LC_MESSAGES → LANG  空でない最初の 1 つ
   ja・ja_JP.UTF-8・ja-JP のように言語の部分 (_・-・.・@ の前) が ja なら日本語、それ以外 (C・POSIX・en_US・jam_JM など) は英語
4. どれもない               英語
```

- `ASAGAO_LANG` は、一度だけ変えたいとき (`ASAGAO_LANG=en asagao task list`)、`LANG` を持たない GUI のアプリから MCP を起こすとき、テストで言語を固定するときに使う。
- 設定の値が `ja`・`en`・`auto`・`""` のほかなら、`config.validate` が今の項目と同じ形でエラーにする (`ui.language: unknown value "fr" (want auto, ja or en)`)。
- **決める場所は `internal/cli/root.go` の 1 つの関数 `a.decideLang(cfg)` だけ。** root の `PersistentPreRunE` が設定を読んだ直後に呼び、`i18n.Detect(getenv, cfg.UI.Language)` で決め、`a.lang` に持ち、`i18n.SetDefault` を呼ぶ。`PersistentPreRunE` を上書きするコマンド (`cli/hook.go`) も同じ関数を呼ぶ。TUI には `tui.Deps.Lang`、MCP には `mcpserver.Server.Lang` で渡す (TUI と MCP を組み立てるのは `cli/tui.go`・`cli/mcp.go` だけ)。`getenv` は `Wiring.Getenv` (nil なら `os.Getenv`)。
- **移している間 (段 1〜13) は `auto` を日本語として扱う。** 英語になるのは `ASAGAO_LANG=en` か `[ui] language = "en"` を明示したときだけ。途中でリリースしても、日本語と英語が混ざった画面が `LANG` だけで出ることはない。最後の段 (14) で、`auto` をロケールに従う形にする。
- その切り替えで、今まで日本語で使っていた人で `LANG` が `en_US.UTF-8` や未設定 (macOS で `LC_CTYPE` だけを持つ場合を含む) の人は、英語に変わる。リリースの知らせと docs/setup.md に `[ui] language = "ja"` を書く (10 章 1)。

## 3. 文言の持ち方

### 3.1 型と書き方

```go
package i18n // internal/i18n。標準ライブラリだけ

type Lang int
const (Ja Lang = iota; En) // 0 が日本語: 言語を渡し忘れた構造体と今のテストは日本語のまま

type Text struct{ ja, en, enOne string } // 作るのは New / NewN だけ

func New(ja, en string) Text              // 登録表に足して返す
func NewN(ja, enOne, enOther string) Text // 英語の単数と複数
func (t Text) In(l Lang) string            // そのまま
func (t Text) F(l Lang, args ...any) string        // fmt.Sprintf
func (t Text) N(l Lang, n int, args ...any) string // n が 1 なら enOne。日本語は 1 つ
func Detect(getenv func(string) string, setting string) Lang
func SetDefault(l Lang); func Default() Lang // Error() のための既定。atomic。始めは Ja
func HasJapanese(s string) bool              // ひらがな・カタカナ・CJK 統合漢字・CJK の記号と句読点 (U+3000〜303F)・全角形 (U+FF00〜FFEF)。`…`・`→`・`✓` は含めない
func Problems() []string                     // 登録表の検査 (3.3)
func Weekday(l Lang, d time.Weekday) string  // 「日」「Sun」
```

使う側は、パッケージの変数として組を書く。名前が鍵になる (文字列の鍵は作らない)。コンパイラが「使われていない・名前の誤り」を見つけ、片方の言語だけを書くことはできない。

```go
// internal/tui/text_keymap.go
var (
	tMenuSync  = i18n.New("今すぐ同期", "Sync now")
	tMarked    = i18n.NewN("印 %d 件", "%d marked", "%d marked")
)

{id: "sync", key: "r", label: tMenuSync.In(m.lang), …}
fmt.Sprintf("  %s", tMarked.N(m.lang, n, n))
```

- **名前**: `t` + 画面や機能 + 意味 (`tDeskSendDone`・`tErrNoTarget`)。パッケージの中だけで使う (公開しない)。ほかのパッケージと同じ文でも共有しない (文脈で訳が変わるため)。
- **置き場所**: パッケージごとに `text_<まとまり>.go` (`tui/text_keymap.go`・`tui/text_desk.go`・`cli/text_task.go`・`app/text_errors.go` など)。1 ファイルにまとめると、並行する段でぶつかるため。使う場所のそばに置きたい 1〜2 個の組は、そのファイルの上に書いてよい。
- **引数**: `fmt` の書き方 (`%s`・`%d`・`%q`・`%v`)。英語で順番を変えるときは `%[2]s` を使う。Asana から来た文字列は今と同じく termsafe を通してから渡す。
- **複数形**: 英語だけ `NewN` で書き分ける。件数をはさまない文 (`%d marked`) は同じ文を 2 つ書く。日本語は書き分けない。
- **組み立て**: 文の一部を足し合わせて文を作らない (`a + "。" + b` のような要約は、`%s` を持つ組にする)。語順が言語で変わるため。
- **表示の文を比べない・読まない**: 表示の文字列で分岐している所 (`what == "タスク"`・`who == "同期"`・`TrimSuffix(label, "（自分）")`) は、移す段で値 (種類・真偽・別の項目) で比べる形に直す。入力として受け付けている日本語 (`tui/edit.go` の「完了」「未完了」) は、どちらの言語でも両方の語を受け付け続け、`archtest` の例外の表に「入力の語」として載せる。各段の `rg` で `== "`・`TrimSuffix`・`HasPrefix` と日本語の組み合わせも拾う。
- **キーの名前・記号** (`space`・`enter`・`j/k`・`⌂`) は訳さない。

### 3.2 言語の渡し方

| 層 | 言語の持ち方 |
|---|---|
| tui | `Model.lang` (`Deps.Lang` から)。メソッドでない関数 (`navHelp` など) は引数で受け取る |
| cli | `a.lang` (root が決める)。コマンドは `a` を持っているので、そこから使う |
| mcpserver | `Server.Lang` |
| ui/format | 表示名を返す関数は最初の引数に `l i18n.Lang` を取る (`format.StatusLabel(l, t)`) |
| app・domain・readmodel・adapter | 言語を持たない。エラーは組と引数を持つ (4 章)。表示の文を返す関数 (`pullreq` の状態の名前と `Ago`、`task` の種類の名前、`desk.DroppedReasonText`、`app` の `UnreadReason`・要約・`DeskReturned.Reason`・`AskText`) は、引数に `l i18n.Lang` を取る (呼ぶ入り口が渡す)。言語を知らずに作って返す文 (`ghsync` の `Warnings`) は、`i18n.Errorf` と同じ組と引数の値にし、入り口が `Message` で作る |

### 3.3 抜けの検査

`i18n.New`・`NewN` は、作った組を `i18n` の登録表に足す (パッケージの変数なので、テストのバイナリが読み込んだ時点で全部そろう)。`Problems()` は次を返す (検査の本体は登録表を引数に取る内部の `problems(list)` にし、`i18n` のテストはわざと誤った組を全体の登録表に入れずに確かめる)。

1. 日本語か英語が空。
2. 英語に日本語の文字がある (データ名の引用は 5 章の例外の表で許す)。
3. 日本語と英語で、引数の数と種類 (`%d` と `%s` など、`%[n]` の番号を考えて) が違う。`NewN` の 2 つの英語も同じ。`%w` は `%v` と同じく引数 1 つと数える。

`internal/archtest/texts_test.go` が、組を作るパッケージを全部 import して (blank import) `Problems()` が空であることを確かめる。import の表に漏れがないことは、同じテストが `cmd`・`internal` の `.go` を構文で読み、`i18n.New`・`NewN` を呼ぶパッケージが表にあることで確かめる。

**移し終えたパッケージの検査**: `archtest` に「日本語の文字を含む文字列リテラルは、`i18n.New`・`NewN` の引数と、5 章の例外の表 (`desk.DefaultProjectName` など) にだけ書ける」テストを足す。対象のパッケージの表に、段を終えるたびに足していく (tui は TUI の最後の段、など)。コメントは対象にしない。

**呼び出しの検査** (`archtest/texts_test.go`): 今は `fmt.Sprintf` の引数の数を `go vet` が見ているが、組に移すと誰も見なくなる。構文で `.F`・`.N`・`i18n.Errorf` の呼び出しを読み、受け手がパッケージの変数の組なら、その書式の引数の数 (`N` は件数を除く) と比べる。あわせて、`i18n.New`・`NewN` がパッケージの変数の宣言の中だけで呼ばれていることを確かめる (関数の中で呼ぶと、呼ぶたびに登録表が増え、検査から漏れるため)。

## 4. 層とエラー

- **`internal/i18n` は domain の層に置く** (`archtest` の `layers` に `"internal/i18n": layerDomain`。`internal/dates` と同じ扱い)。標準ライブラリだけで、`os` を読まない (`Detect` は `getenv` を受け取る) ので、domain の決まり (`time.Now`・`os` の禁止) に収まり、`ui/format` (shared)・`config` (adapter) を含むすべての層から使える。
- **`SetDefault` を呼べるのは `internal/cli/root.go` だけ** (`archtest` の呼び出しの検査に足す。テストのファイルは除く)。
- **domain・app・readmodel・adapter は言語を持たず、エラーに組と引数を持たせる。** 表示の層で訳す。

```go
// internal/i18n/errors.go
type Error struct { Text Text; Args []any } // Args の中の error が %w の相手
func Errorf(t Text, args ...any) error   // 書式の %w の位置にある引数を Unwrap で返す (複数なら []error)
func (e *Error) Error() string           // Localize(Default())
func (e *Error) Localize(l Lang) string  // %w の位置は %s に置き換え、その引数を Message(l, arg) にして Sprintf
func Message(l Lang, err error) string   // 入り口が使う
```

- **`%w` は書式の中の位置で相手を決める。** 末尾でなくてもよい (`app/desk.go` の `"%w (書き残すこともできませんでした: %v)"` も書ける)。`Text.F` (`fmt.Sprintf`) には `%w` を渡さない (`Problems` が `%w` を持つ組を `F` で使っていないか見る必要はなく、`Errorf` 専用の組にする)。
- **`Message(l, err)` は、いちばん外が `Localize` を持てば `l` で作り、持たなければ `err.Error()` を返す (中を掘らない)。** ふつうの `fmt.Errorf` で包むと、その時点の `Default()` で文が固まる。前置きを足すところは `i18n.Errorf` で包む (移す段で `fmt.Errorf("日本語…: %w")` を残さない。英語の前置きの `fmt.Errorf` は今のままでよく、そのときの中身は `Default()` の言語)。
- エラーの型 (`FieldError`・`DeskUnsupportedError`・`StateError` など) は、文を作るところで組を使い、`Localize(l)` を足す。`wordedError` の 2 つの言い方 (CLI・MCP) は、それぞれ組にする。
- `errors.Is`・`errors.As` は今のまま使える (sentinel は `var errNoTarget = i18n.Errorf(tNoTarget)`。値の同一性は変わらない)。
- 入り口は `err.Error()` の代わりに `i18n.Message(m.lang, err)` を使う。使い忘れても、`Error()` が `Default()` (= 決めた言語) で作るので、本番では言語がそろう。テストでは `Default()` が日本語のままなので、英語のテスト (7 章) が使い忘れを見つける。
- **MCP**: ハンドラーが返したエラーは SDK が `err.Error()` で文にする。`mcpserver/schema.go` の `addTool` でハンドラーを包み、返すエラーを `i18n.Message(s.Lang, err)` の文に変える (1 か所)。
- **`Default()` の始めが `Ja` の理由**: 言語を決める前に作られる文 (設定の読み込みの失敗など、ほとんど英語) と、テスト (今の日本語の期待) を変えないため。言語を決めずに動く道は、`PersistentPreRunE` より前に失敗するもの (引数の誤り。cobra の英語) だけで、上書きする `hook` も `a.decideLang` を呼ぶ。
- 英語のエラー (sentinel の多く、`config.validate`、`internal/asana` のエラー) は今のまま。日本語のエラーは、層によらずすべて移す (段 2〜4)。

## 5. 訳すもの・訳さないもの

| もの | 扱い |
|---|---|
| TUI の文言、CLI の人向けの出力、MCP の結果のメモ (`Note`) と JSON の中の人向けの文 (`description`・`placed`・`note`) (構造化した結果の項目だが人向けの文なので例外として訳す) とエラー、`ui/format` の表示名、domain・app・readmodel・adapter (store・sync・ghsync・agentask・config・privfile・auth・richtext ほか) のエラーと表示の文 | 訳す |
| `app` の `AskText` (エージェントに渡す、まとめた文章の見出し) | 訳す (答えの言語がそろう) |
| Asana・GitHub のデータ、手元のデータ (desk のタスク名・コメント) | 訳さない |
| 手元のプロジェクトの名前「作業メモ」(`desk.DefaultProjectName`) | 作られた後はデータ。作るときの名前は 10 章 2 |
| Asana に書き込む既定の文 (複製の名前 `"<名前> のコピー"`) | 書いた後はデータ。書くときの言語は 10 章 3 |
| 保存した文 (outbox の `last_error`、`desk-overwritten.jsonl` の `Reason` など) | 書いた時点の言語で保存し、訳し直さない。言語の違うプロセス (英語の MCP と日本語の TUI) が同じ store に書くと混ざるが、エラーの記録なので受け入れる |
| `--json`・`--output`・MCP の構造化した結果のキーと値 (`redact` の役割名「自分」「担当者」を含む) | 変えない (10 章 4) |
| もう英語のもの (CLI のヘルプ、`auth`・`sync`・root の出力、MCP の道具の説明・instructions・プロンプト、`agent-guide`) | 英語のまま、日本語の版は作らない (10 章 5) |
| 設定のエラー (`config.validate`)・ログ | 英語のまま |
| 開発者の道具 (`scripts/realcheck`・`scripts/demodata`・`scripts/hooks`) | 訳さない |

例外の表 (英語にも日本語が入ってよいもの、リテラルを書いてよいもの) は `internal/archtest/texts_test.go` に置き、データの名前 (`作業メモ`・`自分`・`担当者`・`のコピー`、JSON の値の伏せた人の役 `フォロワー`・`書いた人`・`作成者`・`レビュアー` と数の `" 人"`、道具の説明が挙げる期日の項目名 `期日`・`締め切り`) と入力の語 (`完了`・`未完了`・編集できる画像の `画像`) だけを入れる。

MCP の結果の文も、TUI・CLI と同じ言語に従う (TUI・CLI・MCP をそろえる)。MCP を `LANG` のない GUI のアプリから起こすと英語になるが、読むのはエージェントなので困らない。日本語にしたい人は `[ui] language = "ja"` か `ASAGAO_LANG`。

## 6. 画面のモック (幅 80)

フッター (一覧):

```
日本語: j/k 移動  enter 詳細  / 検索  space メニュー  ? ヘルプ
英語:   j/k move  enter open  / search  space menu  ? help
```

space メニュー (その他):

```
 その他                                   Other
 r  今すぐ同期                            r  Sync now
 I  ローカルデータを初期化（別の…）       I  Reset local data (use another account)
 !  未送信の変更・競合                    !  Unsent changes and conflicts
 ?  ヘルプ（すべてのキー）                ?  Help (all keys)
 q  終了                                  q  Quit
```

状態の行 (エラー):

```
日本語: カスタムフィールド「Priority」は変更できません
英語:   The custom field "Priority" cannot be changed
```

カレンダーの見出しは `i18n.Weekday` (`日 月 火 …` / `Sun Mon Tue …`)。英語の曜日は 3 文字なので、列の幅 (日本語は 2 セル) を `max(幅)` で決める。

## 7. テスト

- **今のテストは日本語のまま通る。** `Lang` の 0 は日本語、`Default()` の始めは日本語で、テストは `SetDefault` を呼ばない。CLI の root を動かすテストは言語を決める (`a.decideLang`) ので、`testguard.Setup` が `ASAGAO_LANG=ja` を置いて固定する (CI の `LANG` に左右されない。子プロセスを起こすテストも `os.Environ()` を引き継ぐので届く)。
- **英語のテスト**: 段ごとに、その段で移したパッケージの文を英語で確かめる。下の層から移す (9 章) ので、TUI・CLI の段では、画面に出る domain・app のエラーや表示名はもう英語になっている。
  - domain・readmodel・adapter・app: 代表のエラーで `i18n.Message(i18n.En, err)` に日本語の文字がなく、`errors.Is`・`As` が今のまま効く。表示の文を返す関数は `i18n.En` で日本語の文字を返さない。
  - tui: `Deps.Lang = i18n.En` で `Model` を作り、`View()` に日本語の文字がない (データは ASCII の名前で作る)。
  - cli: `t.Setenv("ASAGAO_LANG", "en")` で root を動かし、stdout・stderr に日本語の文字がない。`t.Cleanup` で `i18n.SetDefault(i18n.Ja)` に戻す (ヘルパー `withLang(t, i18n.En)` を `cli` のテストに置く。`t.Setenv` は `t.Parallel` と併用できないので、`Default` を変えるテストは並行しない)。
  - mcpserver: `Server.Lang = i18n.En` で、結果のメモとエラー (`addTool` の包みを通る) に日本語の文字がない。
- **幅**: `tui/menu_test.go` の大きさの表を、日本語と英語の両方で回す。新しい `tui/width_test.go` で、移した画面を英語で 80x24 に描き、どの行も `lipgloss.Width` が 80 以下で、フッターの案内とメニューの名前が `…` で切られていないことを確かめる (TUI の段ごとに画面を足す)。CLI の表の列合わせは幅で揃えている (`go-runewidth`) ので、言語によらず崩れない。確かめは足さない。
- **登録表と呼び出し**: `archtest/texts_test.go` (3.3)。
- **全体の確かめ** (段 13): `ASAGAO_LANG=en` で、偽の Asana (`fakeasana`、ASCII のデータ) を相手に、同期のあとの TUI の主な画面と CLI の主なコマンドの出力に日本語の文字がない。

## 8. 文書

- 最後の段で、docs/en の日本語の表示の引用 (`「今すぐ同期」(Sync now)` のような書き方) を英語の表示 (`Sync now`) に直す。日本語が残るのはデータの名前と、日本語の文書へのリンクだけ。
- docs/setup.md と docs/en/setup.md に `[ui] language` と `ASAGAO_LANG`、決め方の順番を書く。README.md・README.ja.md の「TUI は日本語だけ」の行を直す。docs/tui.md は日本語の表示のまま。
- 段 1 で、`docs/design/architecture.md` のパッケージと層の表に `internal/i18n` を足し、CLAUDE.md・AGENTS.md の `ui/format` の説明 (「日本語の表示名」) を「表示名 (日本語と英語)」に直す。
- **照合のテストを足す** (最後の段):
  - `tui/docs_test.go` (新): docs/tui.md の space メニューの表に `actions()` の日本語の名前が、docs/en/tui.md の表に英語の名前があること。`marks_test.go` を docs/en/tui.md にも広げる。
  - `cli/docs_test.go`: docs/en/*.md に、例外の表 (データの名前) を除いて日本語の文字がないこと。
- 段 1〜13 の間は `auto` が日本語 (2 章) なので、docs/en の「表示は日本語、意味を添える」は正しいまま。英語を明示した人だけが英語を見る。最後の段で、文書と `auto` の切り替えを同時に入れる。

## 9. 段と大きさ

段ごとに PR を分ける。下の層から移す (上の層の英語のテストが、下の層の日本語で落ちないように)。どの段も `go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通り、日本語の表示は今と同じ。TUI の段 (7〜10) は `keymap.go`・`view.go` を段 7 で済ませ、並行させず順に進める。

14 段: 1 仕組み (新しい 400 行) → 2 domain (114) → 3 readmodel・store (229) → 4 ほかの adapter (240) → 5 app (241) → 6 ui/format (257 + 呼び出し) → 7〜10 TUI (枠 250・書き込みと編集 330・プロジェクトと GitHub 330・desk と残り 360) → 11〜12 CLI と MCP (280・330) → 13 全体の英語のテスト → 14 文書と `auto` の切り替え。触るファイルと関数は tasks.md。

## 10. ユーザーに決めてもらう点

1. **`LANG` が日本語でない・ないときは英語にする** (おすすめ。段 14 から)。今まで日本語の画面で使っていて `LANG` が `en_US.UTF-8` か未設定 (macOS で `LC_CTYPE` だけの場合を含む) の人は、英語に変わる。リリースノートと docs/setup.md で `[ui] language = "ja"` を案内する。もう 1 つの案は「`LANG` がないときだけ日本語」だが、英語の人の多くが `LANG` を持たない端末 (`C`) で日本語に出会うので、すすめない。
2. **手元のプロジェクト「作業メモ」の名前**: おすすめは「作るときの言語で決める (英語なら `Work notes`)。作った後はデータなので変えない」。もう 1 つの案は「どの言語でも `作業メモ`」(今のまま。`agent-guide` と docs の引用も今のまま)。おすすめの案なら、`agent-guide` と MCP の instructions の文を「手元のプロジェクト (`作業メモ` か `Work notes`)」に直す。
3. **複製の名前 (`"<名前> のコピー"`)**: おすすめは「書くときの言語で決める (英語なら `"Copy of <名前>"`)」。2 と同じ考え方。英語のままの MCP の schema の説明 (`mcpserver/io.go`) と CLI のヘルプ (`cli/template.go`) は「既定は表示の言語で `<name> のコピー` か `Copy of <name>`」に直す。
4. **`redact` の役割名「自分」「担当者」**: おすすめは「JSON の値なので、言語で変えない」。値で判断する使い方 (エージェント・スクリプト) を壊さないため。
5. **もう英語のもの (CLI のヘルプ、`auth`・`sync` の出力、MCP の説明・プロンプト) に日本語の版を作るか**: おすすめは「作らない」。ヘルプは #171 で英語だけと決めた。日本語の画面でもここだけ英語になるが、量 (ヘルプだけで約 400 行) に見合わない。
6. **設定の名前**: `[ui] language` と環境変数 `ASAGAO_LANG` でよいか (おすすめ: これで)。

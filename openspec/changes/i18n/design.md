# 設計: TUI と CLI の表示を英語でも出す (Issue #184)

## 1. 今の様子 (調べたこと)

| もの | 今 |
|---|---|
| 日本語を含む文字列の行 (テスト以外) | tui 約 1,270 (多いのは `keymap.go`・`desksend.go`・`view.go`・`anchor.go`・`bulkedit.go`)、cli 約 570 (`write.go`・`task.go`・`desk.go`)、app 約 230、domain 約 110 (`desk`・`pullreq`・`task/fields`)、ui/format 約 260、mcpserver 約 40 |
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
   ja・ja_JP.UTF-8・ja-JP のように ja で始まれば日本語、それ以外 (C・POSIX・en_US など) は英語
4. どれもない               英語
```

- `ASAGAO_LANG` は、一度だけ変えたいとき (`ASAGAO_LANG=en asagao task list`)、`LANG` を持たない GUI のアプリから MCP を起こすとき、テストで言語を固定するときに使う。
- 設定の値が `ja`・`en`・`auto`・`""` のほかなら、`config.validate` が今の項目と同じ形でエラーにする (`ui.language: unknown value "fr" (want auto, ja or en)`)。
- **決める場所は `internal/cli/root.go` の `PersistentPreRunE` だけ。** 設定を読んだ直後に `i18n.Detect(getenv, cfg.UI.Language)` で決め、`a.lang` に持ち、`i18n.SetDefault` を呼ぶ。TUI には `tui.Deps.Lang`、MCP には `mcpserver.Server.Lang` で渡す (TUI と MCP は CLI から起こされるので、決める場所は 1 つで足りる)。`getenv` は `Wiring.Getenv` (nil なら `os.Getenv`)。
- 今まで日本語で使っていた人で `LANG` が `en_US.UTF-8` や未設定の人は、英語に変わる。リリースの知らせと docs/setup.md に `[ui] language = "ja"` を書く (10 章 1)。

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
func SetDefault(l Lang); func Default() Lang // Error() のための既定。始めは Ja
func HasJapanese(s string) bool              // かな・漢字・全角の記号
func Problems() []string                     // 登録表の検査 (3.3)
func Weekday(l Lang, d time.Weekday) string  // 「日」「Sun」
```

使う側は、パッケージの変数として組を書く。名前が鍵になる (文字列の鍵は作らない)。コンパイラが「使われていない・名前の誤り」を見つけ、片方の言語だけを書くことはできない。

```go
// internal/tui/text_keymap.go
var (
	tMenuSync  = i18n.New("今すぐ同期", "Sync now")
	tMarked    = i18n.NewN("印 %d 件", "%d marked", "%d marked")
	tOldComments = i18n.NewN("… 古いコメント %d 件（z で全部表示）",
		"… %d older comment (z shows all)", "… %d older comments (z shows all)")
)

{id: "sync", key: "r", label: tMenuSync.In(m.lang), …}
fmt.Sprintf("  %s", tMarked.N(m.lang, n, n))
```

- **名前**: `t` + 画面や機能 + 意味 (`tDeskSendDone`・`tErrNoTarget`)。パッケージの中だけで使う (公開しない)。ほかのパッケージと同じ文でも共有しない (文脈で訳が変わるため)。
- **置き場所**: パッケージごとに `text_<まとまり>.go` (`tui/text_keymap.go`・`tui/text_desk.go`・`cli/text_task.go`・`app/text_errors.go` など)。1 ファイルにまとめると、並行する段でぶつかるため。使う場所のそばに置きたい 1〜2 個の組は、そのファイルの上に書いてよい。
- **引数**: `fmt` の書き方 (`%s`・`%d`・`%q`・`%v`)。英語で順番を変えるときは `%[2]s` を使う。Asana から来た文字列は今と同じく termsafe を通してから渡す。
- **複数形**: 英語だけ `NewN` で書き分ける。件数をはさまない文 (`%d marked`) は同じ文を 2 つ書く。日本語は書き分けない。
- **組み立て**: 文の一部を足し合わせて文を作らない (`o.Name + " のコピー"` は `New("%s のコピー", "Copy of %s")`)。語順が言語で変わるため。
- **キーの名前・記号** (`space`・`enter`・`j/k`・`⌂`) は訳さない。

### 3.2 言語の渡し方

| 層 | 言語の持ち方 |
|---|---|
| tui | `Model.lang` (`Deps.Lang` から)。メソッドでない関数 (`navHelp` など) は引数で受け取る |
| cli | `a.lang` (root が決める)。コマンドは `a` を持っているので、そこから使う |
| mcpserver | `Server.Lang` |
| ui/format | 表示名を返す関数は最初の引数に `l i18n.Lang` を取る (`format.StatusLabel(l, t)`) |
| app・domain | 言語を持たない。エラーは組と引数を持つ (4 章) |

### 3.3 抜けの検査

`i18n.New`・`NewN` は、作った組を `i18n` の登録表に足す (パッケージの変数なので、テストのバイナリが読み込んだ時点で全部そろう)。`Problems()` は次を返す。

1. 日本語か英語が空。
2. 英語に日本語の文字がある (データ名の引用は 5 章の例外の表で許す)。
3. 日本語と英語で、引数の数と種類 (`%d` と `%s` など、`%[n]` の番号を考えて) が違う。`NewN` の 2 つの英語も同じ。

`internal/archtest/texts_test.go` が、組を作るパッケージを全部 import して (blank import) `Problems()` が空であることを確かめる。import の表に漏れがないことは、同じテストが `cmd`・`internal` の `.go` を構文で読み、`i18n.New`・`NewN` を呼ぶパッケージが表にあることで確かめる。

**移し終えたパッケージの検査**: `archtest` に「日本語の文字を含む文字列リテラルは、`i18n.New`・`NewN` の引数と、5 章の例外の表 (`desk.DefaultProjectName` など) にだけ書ける」テストを足す。対象のパッケージの表に、段を終えるたびに足していく (tui は TUI の最後の段、など)。コメントは対象にしない。

## 4. 層とエラー

- **`internal/i18n` は domain の層に置く** (`archtest` の `layers` に `"internal/i18n": layerDomain`。`internal/dates` と同じ扱い)。標準ライブラリだけで、`os` を読まない (`Detect` は `getenv` を受け取る) ので、domain の決まり (`time.Now`・`os` の禁止) に収まり、すべての層から使える。
- **`SetDefault` を呼べるのは `internal/cli/root.go` だけ** (`archtest` の呼び出しの検査に足す。テストのファイルは除く)。
- **domain・app は言語を持たず、エラーに組と引数を持たせる。** 表示の層で訳す。

```go
// internal/i18n/errors.go
type Error struct { Text Text; Args []any; Err error } // Err は %w の相手 (なくてもよい)
func Errorf(t Text, args ...any) error   // 末尾の引数が error で、文に %w があれば Unwrap できる
func (e *Error) Error() string           // Default() の言語で作る (ログ・%w の包み・訳し忘れ)
func (e *Error) Localize(l Lang) string
func Message(l Lang, err error) string   // 入り口が使う: 包みをたどり、Localize を持つものは l で作る
```

- `fmt.Errorf("…: %w", err)` で日本語の前置きを足しているところは、`i18n.Errorf(tSaveFailed, err)` (`"保存できませんでした: %w"`) に変える。`Message` は `%w` の相手も `l` で作るので、前置きと中身の言語がそろう。
- エラーの型 (`FieldError`・`DeskUnsupportedError`・`StateError` など) は、文を作るところで組を使い、`Localize(l)` を足す。`wordedError` の 2 つの言い方 (CLI・MCP) は、それぞれ組にする。
- `errors.Is`・`errors.As` は今のまま使える (sentinel は `var errNoTarget = i18n.Errorf(tNoTarget)`。値の同一性は変わらない)。
- 入り口は `err.Error()` の代わりに `i18n.Message(m.lang, err)` を使う。使い忘れても、`Error()` が `Default()` (= 決めた言語) で作るので、本番では言語がそろう。テストでは `Default()` が日本語のままなので、英語のテスト (7 章) が使い忘れを見つける。
- 英語のエラー (sentinel の多く、`config.validate`、`internal/sync`・`internal/asana` のエラー) は今のまま。

## 5. 訳すもの・訳さないもの

| もの | 扱い |
|---|---|
| TUI の文言、CLI の人向けの出力、MCP の結果のメモとエラー、`ui/format` の表示名、app・domain のエラー | 訳す |
| `app` の `AskText` (エージェントに渡す、まとめた文章の見出し) | 訳す (答えの言語がそろう) |
| Asana・GitHub のデータ、手元のデータ (desk のタスク名・コメント) | 訳さない |
| 手元のプロジェクトの名前「作業メモ」(`desk.DefaultProjectName`) | 作られた後はデータ。作るときの名前は 10 章 2 |
| `--json`・`--output`・MCP の構造化した結果のキーと値 (`redact` の役割名「自分」「担当者」を含む) | 変えない (10 章 3) |
| もう英語のもの (CLI のヘルプ、`auth`・`sync`・root の出力、MCP の道具の説明・instructions・プロンプト、`agent-guide`) | 英語のまま、日本語の版は作らない (10 章 4) |
| 設定のエラー (`config.validate`)・ログ | 英語のまま |

例外の表 (英語にも日本語が入ってよいもの、リテラルを書いてよいもの) は `internal/archtest/texts_test.go` に置き、データの名前 (`作業メモ`・`自分`・`担当者`) だけを入れる。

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

- **今のテストは日本語のまま通る。** `Lang` の 0 は日本語、`Default()` の始めは日本語で、テストは `SetDefault` を呼ばない。CLI の root を動かすテストは言語を決める (`PersistentPreRunE`) ので、`testguard.Setup` が `ASAGAO_LANG=ja` を置いて固定する (CI の `LANG` に左右されない)。
- **英語のテスト**: 段ごとに、移した画面・コマンドを英語で動かすテストを足す。
  - tui: `Deps.Lang = i18n.En` で `Model` を作り、`View()` に日本語の文字がない (データは ASCII の名前で作る)。
  - cli: `t.Setenv("ASAGAO_LANG", "en")` で root を動かし、stdout・stderr に日本語の文字がない。`t.Cleanup` で `i18n.SetDefault(i18n.Ja)` に戻す (ヘルパー `withLang(t, i18n.En)` を `cli` のテストに置く)。
  - mcpserver: `Server.Lang = i18n.En` で、結果のメモとエラーに日本語の文字がない。
  - app・domain: `i18n.Message(i18n.En, err)` に日本語の文字がなく、`errors.Is`・`As` が今のまま効く。
- **幅**: `tui/menu_test.go` の大きさの表を、日本語と英語の両方で回す。新しい `tui/width_test.go` で、一覧・詳細・ボード・カレンダー・ヘルプ・メニュー・desk・outbox を英語で 80x24 に描き、どの行も `lipgloss.Width` が 80 以下で、フッターの案内と メニューの名前が `…` で切られていないことを確かめる (TUI の段ごとに、移した画面を足す)。
- **登録表**: `archtest/texts_test.go` (3.3)。
- **全体の確かめ** (最後の段): `ASAGAO_LANG=en` で、偽の Asana (`fakeasana`、ASCII のデータ) を相手に、TUI の主な画面と CLI の主なコマンドの出力に日本語の文字がない。

## 8. 文書

- 最後の段で、docs/en の日本語の表示の引用 (`「今すぐ同期」(Sync now)` のような書き方) を英語の表示 (`Sync now`) に直す。日本語が残るのはデータの名前と、日本語の文書へのリンクだけ。
- docs/setup.md と docs/en/setup.md に `[ui] language` と `ASAGAO_LANG`、決め方の順番を書く。README.md・README.ja.md の「TUI は日本語だけ」の行を直す。docs/tui.md は日本語の表示のまま。
- **照合のテストを足す**:
  - `tui/docs_test.go` (新): docs/tui.md の space メニューの表に `actions()` の日本語の名前が、docs/en/tui.md の表に英語の名前があること。`marks_test.go` を docs/en/tui.md にも広げる。
  - `cli/docs_test.go`: docs/en/*.md に、例外の表 (データの名前) を除いて日本語の文字がないこと。
- 段 1〜10 の間、docs/en は「表示は日本語、意味を添える」のままで、日本語の表示では正しい。英語の表示が出るのはリリースのあと (タグは段 11 のあと) なので、食い違いは利用者に届かない。

## 9. 段と大きさ

段ごとに PR を分ける。どの段も `go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通り、日本語の表示は今と同じ。TUI の段は互いに違うファイルを触るが、`keymap.go`・`view.go` を段 3 で済ませるので、段 4〜6 は並行させず順に進める。

| 段 | 中身 | おおよその行 |
|---|---|---|
| 1 | 仕組み: `internal/i18n`、設定、言語を決めて渡す、archtest | 新しい 300 |
| 2 | `internal/ui/format` と呼ぶ側の引数 | 260 + 呼び出し |
| 3 | TUI の枠: キーの案内・メニュー・ヘルプ・フッター・カレンダー・状態の行 | 250 |
| 4 | TUI のタスクの書き込みと編集 | 330 |
| 5 | TUI のプロジェクト・ゴール・GitHub | 330 |
| 6 | TUI の desk と残り、tui の archtest の検査を入れる | 360 |
| 7 | CLI のタスクと desk | 280 |
| 8 | CLI の残りと MCP | 330 |
| 9 | app のエラー | 230 |
| 10 | domain のエラーと全体の英語のテスト | 110 |
| 11 | 文書 | docs/en 約 420 行 |

## 10. ユーザーに決めてもらう点

1. **`LANG` が日本語でない・ないときは英語にする** (おすすめ)。今まで日本語の画面で使っていて `LANG` が `en_US.UTF-8` か未設定の人は、英語に変わる。リリースノートと docs/setup.md で `[ui] language = "ja"` を案内する。もう 1 つの案は「`LANG` がないときだけ日本語」だが、英語の人の多くが `LANG` を持たない端末 (`C`) で日本語に出会うので、すすめない。
2. **手元のプロジェクト「作業メモ」の名前**: おすすめは「作るときの言語で決める (英語なら `Work notes`)。作った後はデータなので変えない」。もう 1 つの案は「どの言語でも `作業メモ`」(今のまま。`agent-guide` と docs の引用も今のまま)。おすすめの案なら、`agent-guide` の文を「手元のプロジェクト (`作業メモ` か `Work notes`)」に直す。
3. **`redact` の役割名「自分」「担当者」**: おすすめは「JSON の値なので、言語で変えない」。値で判断する使い方 (エージェント・スクリプト) を壊さないため。
4. **もう英語のもの (CLI のヘルプ、`auth`・`sync` の出力、MCP の説明・プロンプト) に日本語の版を作るか**: おすすめは「作らない」。ヘルプは #171 で英語だけと決めた。日本語の画面でもここだけ英語になるが、量 (ヘルプだけで約 400 行) に見合わない。
5. **設定の名前**: `[ui] language` と環境変数 `ASAGAO_LANG` でよいか (おすすめ: これで)。

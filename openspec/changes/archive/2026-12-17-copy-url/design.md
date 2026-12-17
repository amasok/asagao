# 設計: TUI で選んでいるタスクの URL をコピーする `y` (Issue #287)

## 0. 今の作り

- 操作は `internal/tui/keymap.go` の `actions()` に並び、space メニュー・ヘルプ・直接押すキー (`runShortcut`)・`[keys]` の付け替え (`withBindings`、操作名は `id`) がそこから作られる。
- `o` (`id: "browser"`) は `ctx: ctxTask, needTask: true` で、`openInBrowser` が `actionTask()` の `PermalinkURL` を `Deps.OpenURL` (= `browser.Open`、https だけ) に渡す。ローカルのタスク (`desk:`) は「まだ Asana にありません」(`tNotSentYet`) と出して何もしない。
- `actionTask()` は、詳細にフォーカスがあれば詳細のタスク、無ければ一覧 (ボード・タイムラインを含む) の選択。カレンダー (`ctxCalendar`) では日を選んでいるだけで、`enter` の日のタスクの一覧から選ぶと全画面の詳細になる。
- GitHub の Project の Item の `PermalinkURL` は `app.itemURL` が作る (Issue・PR はその URL、下書きは Project の URL)。`githubHides` は `browser` を GitHub の Item でも出す。
- サイドバーの `scope` はプロジェクトの `PermalinkURL` を持っていない (`model.go` の `setProjects` が `ProjectView` から作るときに捨てている)。GitHub の Project は `scope.gh.URL` を持つ。
- 入り口 (`internal/tui`) は `os/exec` を import できない (archtest)。外のコマンドは `internal/browser`・`internal/agentask` のようなアダプターを通す。
- Bubble Tea v2.1.1 の `tea.SetClipboard(s)` は、OSC 52 (`ESC ] 52 ; c ; <base64> BEL`) を端末に書く。

## 1. 使える場所

### 1.1 タスク

`o` と同じく `actionTask()` を対象にする。

| 場所 | 対象 | URL |
|---|---|---|
| 一覧・ボード・タイムライン・受信トレイ・最近の更新・検索の結果 | 選んでいるタスク | Asana の `permalink_url` |
| 詳細 (右のペイン・全画面) | 詳細に出ているタスク (カーソルの下のサブタスクではない。サブタスクは `enter` で開いてから) | 同上 |
| カレンダー | 日の上では出さない。`enter` で日のタスクを選んで開いた詳細で使う | 同上 |
| GitHub の Project の Item | 選んでいる Item | Issue・PR の URL (下書きは 2.2) |
| ローカルのタスク (`desk:`) | 選んでいるタスク | 無い (2.2) |

印を付けたタスクがあっても、対象はカーソルのタスク 1 件だけ (`bulk` にしない)。

### 1.2 サイドバーのプロジェクト (する)

サイドバーにフォーカスがあり、プロジェクト (`scopeProject`) を選んでいるときは、そのプロジェクトをコピーする。My Tasks・受信トレイ・「ローカルの動き」などのプロジェクトでない行では出さない。

- Asana のプロジェクト: `ProjectView.PermalinkURL`。`scope` に `permalink` を足して `setProjects` で入れる。
- GitHub の Project: `scope.gh.URL`。
- ローカルのプロジェクト: gid (`desk:…`) だけ。

`.` (エージェントに聞く) がサイドバーでプロジェクトを対象にするのと同じ形にする (`ctx: ctxTask | ctxSidebar`、`noTask` で サイドバーのときに出す)。

## 2. メニュー

### 2.1 Asana のタスク

`y` を押すと、選ぶ画面 (`picker`、新しい `pickCopy`) を出す。各行の右 (`hint`) に、コピーする中身の先頭を出す。

```
╭─ コピー: 見積もりを先方に送る ──────────────────────────────╮
│ › u  URL               https://app.asana.com/0/120998…/12105… │
│   m  Markdown のリンク  [見積もりを先方に送る](https://app.a… │
│   g  gid                1210512345678901                      │
│                                                              │
│ u / m / g・enter でコピー  esc でやめる                         │
╰──────────────────────────────────────────────────────────────╯
```

コピーしたあとの下の行:

```
コピーしました: https://app.asana.com/0/120998…/1210512345678901
```

- カーソルは最初の選べる行 (ふつうは URL) から始まる。
- 右の中身は `oneline` にして、メニューの幅で切る (`…`)。
- サイドバーのプロジェクトのときは、題を「コピー: プロジェクト 営業 2026」にする。

### 2.2 URL の無いもの

ローカルのタスク・プロジェクト:

```
╭─ コピー: ⌂ 下書きのメモ ─────────────────────────────────────╮
│   u  URL               まだ Asana にありません                 │  (灰色)
│   m  Markdown のリンク  まだ Asana にありません                 │  (灰色)
│ › g  gid                desk:3f9a0c1e7b2d4a68                  │
╰──────────────────────────────────────────────────────────────╯
```

- 灰色の行は `pickerItem.disabled` で、カーソルが止まらない。`u`・`m` を押すと、メニューは閉じずに下の行へ「まだ Asana にありません」と出す。
- Asana に送っている途中 (`SendingTo`) のローカルのタスクも同じ (まだ gid が `desk:`)。
- GitHub の下書きの Item (`GitHub.Type == "draft"`) は、URL・Markdown を灰色にして「下書きには自分の URL がありません」。`o` は Project を開くが、Project の URL を下書きの URL として貼ると取り違えるので、コピーでは出さない。
- URL が 5 章の確かめで通らないときも、灰色にして「URL の形が正しくありません」。

### 2.3 メニューの中のキー

| キー | 動き |
|---|---|
| `u` / `m` / `g` | その行をすぐコピーして閉じる |
| `enter` / `space` / `y` | カーソルの行をコピーして閉じる (`y` があるので `y` `y` で URL が入る) |
| `j` `k` `↑` `↓` | カーソルを動かす |
| `esc` / `q` | やめる (何もコピーしない) |

ほかの選ぶ画面の `g` (先頭へ)・`G` (末尾へ)・`/` (絞り込み) は、`pickCopy` では使わない (3 行しかない)。`handlePickerKey` の頭で `pickCopy` のキーを先に見る (`pickCardFields` の `K`/`J` と同じ形)。

## 3. キー

### 3.1 割り当て

```go
{id: "copy_link", key: ":", shortcut: []string{"y"}, group: groupTask, label: tActCopy.In(l),
 ctx: ctxTask | ctxSidebar, needTask: true, noTask: (*Model).copyReadyInSidebar, ready: (*Model).copyReady, run: (*Model).openCopyMenu},
```

- 直接押すキーは `y`。`[keys]` の操作名は `copy_link` (`copy_link = "Y"` などで付け替えられる。`asagao keys` にも出る)。
- space メニューは `:`。英字は大文字・小文字とも埋まっていて (`j`・`k` はメニューのページ送り)、空いている記号は `:`・`=`・`@`・`(`・`)`・`[`・`]`・`{`・`}`。`=` は `+` (すべて開く) の直接のキー、`@` は担当者の直接のキーと紛れるので避けた。`:` は US 配列では `shift+;`、JIS 配列では 1 つのキー。
- ラベルは「コピー (URL・リンク・gid)」/ "Copy (URL, link, gid)"。今の UI の「写す」は `copy_to_local` (ローカルに写す) の言葉なので、この機能の文言はすべて「コピー」にし、操作名も `copy_link` にして紛れないようにする。
- もう `[keys]` で `y` をほかの操作に付けている人の付け替えを先にする: `withBindings` のあと、利用者が付け替えたどれかの操作が `y` を持っていれば、`copy_link` の既定の `y` を外す (`copy_link` 自身を付け替えていれば外さない)。`KeyConflicts` の注意はそのまま出る。
- `o` の隣 (タスクの群の末尾) に並べる。
- `githubHides` の出す操作 (`browser`・`manage_tags`) に `copy_link` を足す。`deskSendingRefuses` の止めない操作 (`send_to_asana`・`images`・`browser`) にも足す。`actionNeeds` には足さない (ローカルでも出す)。

### 3.2 ほかの `y` とぶつからないこと

`handleKey` は、次の画面が開いていればそちらに先にキーを渡すので、直接の `y` (`runShortcut`) に届かない。

| 画面 | そこでの `y` | 先に受け取る場所 |
|---|---|---|
| まとめて変える確認 | はい | `bulkAsk` (`handleBulkKey`) |
| 未送信の変更・承認・web のキーの確認 | はい / 登録 | `overlayOutbox` (`handleApprovalKey`・`webKeys.key`) |
| エージェントの答えを置く確認 | はい | `overlayAsk` |
| 会話の一覧の削除の確認 | はい | `overlayChatList` |
| 提案を作る確認 | はい | `overlayProposals` |
| 選ぶ画面・確認 (`picker` に `body`) | (`pickCopy` だけ「コピー」) | `picker` |
| space メニュー | タグの管理 | `overlayMenu` (`runMenuKey`) |

一覧・ボード・詳細・サイドバーでは、`y` は今どの操作にも付いていない (`actions()` の `shortcut` と、`handleDetailKey`・サイドバーの `switch`・`handleCalendarKey` に `y` は無い)。テストで、上の各画面で `y` を押してもコピーのメニューが開かないことを確かめる。

## 4. クリップボード

### 4.1 2 つの道を両方使う

コピーする対象 (`copyTarget`: gid・名前・URL・place・下書きか) は、メニューを開いたときに決めて `picker` に持たせる。コピーするときに `actionTask()` を読み直さない (メニューを開いているあいだに同期で一覧が変わっても、開いたときのものをコピーする)。

コピーするときは、次の 2 つを `tea.Batch` で同時に出す。`Deps.CopyText` が nil (テストなど) なら 1 だけにする。

1. OSC 52: `tea.SetClipboard(text)`。tmux・SSH の先でも、端末が受け付ければ手元のクリップボードに入る。
2. OS のコマンド: `Deps.CopyText(ctx, text)` (= `clipboard.Copy`)。手元で OSC 52 を受け付けない端末 (macOS のターミナル.app など) でも入る。

結果の知らせは 2 の結果で決める (1 は端末が受け付けたか分からない)。

### 4.2 `internal/clipboard` (新しいアダプター)

```go
// Copy puts text on the system clipboard with the first command found.
func Copy(ctx context.Context, text string) (Result, error)

type Result struct{ Command string } // "pbcopy" など。見つからなければ ErrNoCommand
```

- コマンドを探す順 (決まった名前だけで、設定やファイルからは選ばない):
  1. macOS (`runtime.GOOS == "darwin"`): `/usr/bin/pbcopy` に固定する (PATH を見ない。direnv などで PATH の前に置かれたものに中身を渡さない)。無ければ `ErrNoCommand`。
  2. `WAYLAND_DISPLAY` が空でない: `exec.LookPath("wl-copy")` (引数なし)。見つからなければ 3 に進む (XWayland)。
  3. `DISPLAY` が空でない: `xclip -selection clipboard -in`、無ければ `xsel --clipboard --input` (`exec.LookPath`。相対の PATH の要素は Go が `ErrDot` で断る)。
  4. どれも無い: `ErrNoCommand`
- 中身は標準入力で渡す (`cmd.Stdin = strings.NewReader(text)`)。引数には載せない (`ps` に出ず、`-` で始まる中身を引数と取り違えない)。シェルは通さない。
- 標準出力・標準エラーはつながない (`/dev/null`)。wl-copy・xclip・xsel は中身を配るために裏に子を残すので、パイプをつなぐと `Wait` が子の終わりまで待ってしまう。失敗の理由は終了コードだけで伝える。
- 時間の上限は 2 秒 (`context.WithTimeout`)。過ぎたら止めて「時間切れ」。`cmd.WaitDelay` も 1 秒にする。裏に残った子 (中身を配っているもの) は止めない。
- 環境変数は決まったものだけを渡す: `PATH`・`HOME`・`USER`・`LANG`・`LC_ALL`・`LC_CTYPE`・`DISPLAY`・`WAYLAND_DISPLAY`・`XDG_RUNTIME_DIR`・`XAUTHORITY`・`TMPDIR`。トークン (`ASANA_*`・`GITHUB_TOKEN`・`GH_TOKEN` など) は渡さない。
- macOS では `LC_ALL` を渡さず、`LC_CTYPE=UTF-8` をいつも渡す (pbcopy は文字コードをロケールで決める。`LC_ALL=C` などが残ると日本語の名前が化け、OSC 52 で入った正しい中身を上書きしてしまう)。
- 中身の上限は 16 KiB (5 章の上限より大きい。超えたら渡さずにエラー)。
- Windows・そのほかの OS は `ErrNoCommand` (OSC 52 だけ)。
- archtest: `internal/clipboard` は `os/exec` を使ってよいアダプター、入り口が import してよいアダプター (`entryAdapters`) に足す。`internal/cli/tui.go` で `Deps.CopyText: clipboard.Copy` を渡す。テストでは偽の関数を渡す。

### 4.3 知らせ (下の行)

| 場合 | 日本語 | English |
|---|---|---|
| OS のコマンドで入った | コピーしました: <先頭> | Copied: <head> |
| OS のコマンドが無い | 端末に送りました (OSC 52): <先頭>。端末によっては入りません | Sent to the terminal (OSC 52): <head>. Some terminals ignore it |
| OS のコマンドが失敗 | 端末に送りました (OSC 52)。pbcopy は失敗しました (終了コード 1) | Sent to the terminal (OSC 52); pbcopy failed (exit status 1) |
| OS のコマンドが時間切れ | 端末に送りました (OSC 52)。pbcopy が 2 秒で終わりませんでした | Sent to the terminal (OSC 52); pbcopy did not finish in 2 seconds |
| SSH の先 (`SSH_CONNECTION` か `SSH_TTY` がある) | 端末に送りました (OSC 52): <先頭>。端末によっては入りません | (「コマンドが無い」と同じ) |

- SSH の先では、OS のコマンドは向こうのコンピューターのクリップボードに入るだけなので、OS のコマンドは動かさず、OSC 52 だけを送る (手元に入ったと誤って知らせない)。
- 速く 2 回コピーしたとき、前の結果が後から届いても下の行を戻さないよう、`copyDoneMsg` に通し番号を付け、最後のものだけを出す。
- `<先頭>` はコピーした中身を `oneline` にして 60 桁で切ったもの。
- tmux の中で OSC 52 を通すには tmux の `set -g set-clipboard on` が要ることを、docs/tui.md に書く (asagao は tmux の設定を変えない)。

## 5. 中身を作る決まりと安全性

中身を作る関数は `internal/tui/copy.go` に置き、端末も OS も触らない純粋な関数にする (テストしやすくするため)。

### 5.1 URL

- タスクは `TaskSummary.PermalinkURL`、プロジェクトは 1.2 のもの。キャッシュの値を使い、Asana・GitHub には聞かない。
- 次をすべて満たすものだけを許す。満たさなければ URL と Markdown を灰色にする (2.2)。
  - 2048 バイト以下。
  - 文字は ASCII の `A-Z a-z 0-9 - . _ ~ : / ? # @ ! $ & ' * + , ; = %` だけ (空白・制御文字・`(` `)` `<` `>` `[` `]` `\` `"` を含まない)。
  - `url.Parse` で `Scheme == "https"`、`User == nil`、`Port() == ""`。
  - ホストが、Asana のもの (place が Asana) は `app.asana.com`、GitHub のもの (`gh:`) は `github.com`。大文字・小文字は区別しない。
- 理由: コピーしたものは Markdown の文書やチャットに貼られ、そこでリンクになる。キャッシュの値は Asana の API から来るが、`javascript:` や別のホストが入っていても、そのままリンクにしない。`(` `)` を除くのは、Markdown のリンクの括弧を閉じさせないため。
- `PermalinkURL` が空の Asana のタスク (送ったばかりで、まだ取り直していないもの) は、gid から `https://app.asana.com/0/0/<gid>` を作る (gid が数字だけのとき)。プロジェクトは `https://app.asana.com/0/<gid>`。

### 5.2 Markdown のリンク

`[<名前>](<URL>)`。名前は次の順に直す。

1. `oneline.String` (`internal/domain/oneline`) で、端末の制御文字・向きの記号を除き、改行などを空白にする。続く空白は 1 つにし、前後の空白を落とす。
2. 200 文字 (rune) を超えたら 199 文字 + `…` に切る (エスケープの前に切り、`\` の途中で切らない)。
3. ASCII の記号 `\` `[` `]` `<` `>` `` ` `` `&` `*` `_` `|` `!` の前に `\` を置く (CommonMark はどの ASCII 記号もバックスラッシュでエスケープできる)。
4. 空になったら「(名前なし)」/ "(untitled)"。

エスケープする理由: 名前はワークスペースの誰でも (ゲストも) 付けられ、コピーしたものは GitHub の PR・Issue などに貼られる。

- `<a href="https://evil.example">見積もり</a>` は、リンクの文字の中の生の HTML として通り、別の先へのリンクになる。`<https://evil.example/>` は自動リンクになり、外のリンクが崩れる。
- `` ` `` は、貼った先の後ろのバッククォートとつながってコードスパンになり、`](URL)` を飲み込む。
- `&` は実体参照、`*` `_` は強調、`|` は表の区切り、`!` は画像 (`![`) になる。

例: 名前 `見積もり [v2]\n先方` → `[見積もり \[v2\] 先方](https://app.asana.com/0/0/1210…)`。

### 5.3 gid

- `TaskSummary.GID` (Asana は数字、ローカルは `desk:…`、GitHub は `gh:PVTI_…`) をそのまま。`asagao task show <gid>` や MCP の `get_task` に渡せる形。
- 印字できる ASCII で 128 バイト以下でなければ灰色にする (ふつうは起きない)。

### 5.4 端末に出すもの

- メニューの題・右の中身・下の行に出す名前と URL は、`oneline.String` (termsafe を含む) を通す。
- OSC 52 の中身は Bubble Tea が base64 にするので、中身の制御文字が端末を動かすことはない (5.2 で除いてもいる)。

## 6. 文書

- `docs/tui.md`・`docs/en/tui.md`: space メニューの「タスク」の表に `:` の行 (直接押すキー `y`)、「コピー」の小さな節 (3 つの中身・ローカルは gid だけ・OSC 52 と OS のコマンド・tmux の `set-clipboard on`・Linux は wl-copy / xclip / xsel のどれかが要る)。「見た目とキーの設定」は `asagao keys` に `copy_link` が出るので変えない。
- ヘルプ (`?`) は `actions()` から作られるので、足すだけで出る。

## 7. テスト

- `copy.go` の純粋な関数: URL の確かめ (https 以外・別ホスト・`user@`・ポート・括弧・空白・制御文字・長すぎ・大文字のホスト)、Markdown のエスケープ (`]`・`\`・`<a href=…>`・`<https://…>`・バッククォート・`&`・`*`・`|`・`![`・改行・U+2028・向きの記号・制御文字・OSC 52 の列・200 文字の境目・空)、gid の形、`PermalinkURL` が空のときの組み立て。
- TUI: 一覧・ボード・詳細・受信トレイ・GitHub の Issue と下書き・ローカルのタスク・サイドバーの Asana / GitHub / ローカルのプロジェクト・My Tasks で、`y` のメニューの行と灰色の行。`u`・`m`・`g`・`y y`・`esc`。偽の `CopyText` に渡った中身と、`tea.SetClipboard` が出ること (返った Cmd を実行し、msg の値が `tea.SetClipboard(want)()` の msg と `reflect.DeepEqual` で等しいことを見る。型は外から見えないため)。知らせの各行 (SSH の先を含む)。`CopyText` が nil。メニューを開いたあとに一覧を読み直してから `u` を押し、開いたときのタスクがコピーされること。2 回のコピーの結果が逆の順で届いても最後のものが出ること。[keys] で `y` を別の操作に付けた人では、`y` がその操作になること。3.2 の各画面で `y` がメニューを開かないこと。space `:` で開くこと。`[keys] copy_link` の付け替え。
- `internal/clipboard`: コマンドを探す順 (偽の `PATH` に置いた小さなスクリプトで、渡った標準入力と環境変数を確かめる。トークンの変数が渡らない・macOS で `LC_CTYPE` が足される)、裏に子を残すコマンドで `Wait` が止まらない、時間切れ、見つからない、16 KiB を超える。
- archtest: `internal/clipboard` の決まり。

## 8. 決めること

1. space メニューの記号: `:` (案)。ほかに `=`・`@`・`[` など。
2. サイドバーのプロジェクトでもコピーする (案: する)。
3. GitHub の下書きの Item の URL: 出さない (案)。`o` と同じく Project の URL を出す道もある。
4. `y` を 2 回で URL (案: する)。

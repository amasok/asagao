# 設計: ヘルプと文書を整理し、英語でも書く (Issue #171)

## 1. 今の様子 (調べたこと)

| もの | 今 | この変更で |
|---|---|---|
| README.md | 日本語 94 行。インストール (Homebrew・`go install`)、はじめる、文書の表 | 英語にし、日本語は README.ja.md へ |
| docs/*.md | 10 ファイル 3,782 行。tui 926・mcp 551・github 389・cli 362・local 344・agents 317・requirements 313・sync 252・setup 164・features 70 | 目次を作り並べ替え、重なりをまとめる |
| goreleaser | `.goreleaser.yaml` と `.github/workflows/release.yml` が main にある。v0.2.0〜v0.4.0 を出した | アーカイブに入れるファイルを足すだけ |
| Homebrew | `amasok/homebrew-tap` (公開) の `Casks/asagao.rb`。`brew install amasok/tap/asagao` | そのまま |
| MCP の道具の説明・instructions | もう英語 (`register.go` ほか 70 か所、`server.go` の `instructions`) | 日本語の残り (プロンプト 4 つの題名と本文、引数の説明 6 か所、instructions の 4 行) だけ直す |
| CLI のヘルプ | 日本語。Short・Long 約 170 行、Example 41 か所、フラグの説明 約 200 | 英語にする |
| CLI の出力 | 日本語。`internal/cli` の日本語の行 約 1,200 (ヘルプを含む)、`internal/ui/format` 約 260 | 最初の同期までの道 (`cli` の `auth`・`sync`・root、`internal/sync` の進み具合、`internal/auth` の案内) だけ英語にする |
| 言語の切り替え | `LANG`・`LC_ALL` を見るコードはない | 作らない (4 章) |
| 文書と実装の照合 | `mcpserver/docs_test.go`: 道具がすべて docs/mcp.md の表にある・`## instructions` が `server.go` と同じ。`cli/context_test.go`: `agent-guide` のブロックが docs/agents.md と同じ | CLI のコマンドとフラグの照合を足す (6 章)。英語版にも広げる |
| CONTRIBUTING・テンプレート・バッジ | ない | 作る |
| CI | PR のときだけ。`**.go`・`openspec/**`・`scripts/**` などの変更でだけ回る (文書だけでは回らない) | 文書の照合のため `docs/**`・`README*.md` を足す |

テストが日本語の文言に頼っている量: ヘルプ (Short・Long・フラグの説明) の文言を比べるテストはない。最初の同期までの出力の文言は `auth_pat_test.go`・`auth_github_test.go`・`auth_github_attack_test.go`・`sync_github_attack_test.go`・`pin_remote*_test.go` などが見ている (直す行は 50〜100 の見込み)。MCP は `desk_test.go`・`upload_test.go`・`server_test.go` が説明と instructions の英語の文言を見ている (変えない部分)。プロンプトの本文を見ている `agent_test.go` は直す。

## 2. 文書の並び (docs/README.md の目次)

`docs/README.md` を新しく作り、目次にする。順番は「最初の 1 回の通し方 → 入り口ごと → しくみと機能 → 困ったとき」。

```
# asagao の文書                                   (English: docs/en/README.md)

## はじめる
- はじめる (getting-started.md)  インストール → ログイン → 最初の同期 → TUI → Claude Code に登録

## 入り口ごと
- TUI (tui.md)                    画面・印・キー・画面ごとの動き
- コマンド (cli.md)               コマンドの一覧、git 連携、API を直接呼ぶ
- MCP サーバー (mcp.md)           道具とプロンプト、instructions、許可、sbx
- AI エージェントから (agents.md) .asana.json、--dry-run、作業メモ、追記と確認、[agent] に聞く

## しくみと機能
- 設定 (setup.md)                 OAuth・設定ファイル・環境変数・置き場所
- 同期とオフライン (sync.md)
- 手元だけのタスク (local.md)
- GitHub の PR と Project (github.md)
- そのほかの機能 (features.md)    カスタムタイプ・タイムトラッキング・テンプレート・保存した検索

## 困ったとき
- 困ったとき (troubleshooting.md) 症状 → 原因 → どこを見るか

## 開発者向け
- 設計 (design/README.md)、要件定義 (design/requirements.md)
```

### 2.1 新しく作るページ

**getting-started.md** (100 行ほど): README の「はじめる」と setup.md の「Personal Access Token でログインする」をここへ移す。手順は 1 本道にし、分かれ道 (OAuth・1Password・設定ファイル) はリンクだけにする。

1. インストール (Homebrew / リリースのバイナリ / `go install`)。`asagao --version` で確かめる。ブラウザで落としたバイナリが macOS で止められるときの `xattr -d com.apple.quarantine` の 1 行もここと README に直接書く
2. PAT を作る (Asana の画面の場所)
3. `asagao auth login --pat` → `asagao auth status`。キーチェーンが使えないとき (Secret Service のない Linux など) の設定 (`config.toml` の場所と `token_store = "file"` の 1 行) をここに書く (setup.md へのリンクだけにしない)
4. `asagao sync` (初回にかかる時間、出る行の例)
5. `asagao` で TUI。最初に押すキー (`space`・`?`・`q`)
6. `claude mcp add asana -- asagao mcp` (読み取りだけなら `--read-only`)
7. 次に読むもの (入り口ごとのページ)

**troubleshooting.md**: 症状ごとの短い項目で、くわしい説明は元のページの節へリンクする (説明を写さない)。最初に入れる項目:

| 症状 | 行き先 |
|---|---|
| macOS で「開発元を確認できない」 | README のインストール (cask が quarantine を外す。`go install` やバイナリのときの `xattr`) |
| ログインしていない・トークンが切れた | getting-started 3、setup.md |
| 同期が遅い・プロジェクトのタスクが出ない | sync.md「プロジェクトのタスクは開いたときに取る」 |
| 変更が送られない・競合 | sync.md「オフライン編集」、tui.md「未送信の変更・競合」 |
| プランや権限で送れない | sync.md「プランや権限で送れないとき」 |
| GitHub の PR・Project が取れない | github.md「取れないときの表示」、「Projects」の下の「取れないとき」 |
| PR 欄と食い違う (#167) | github.md「PR 欄との食い違い」 |
| 手元のタスクが見つからない・消えた | local.md の「データの安全」、`⌂ 手元の動き` から戻す |
| エージェントに聞くが動かない (#173) | agents.md「タスクについてエージェントに聞く」の止め方・設定 |
| asagao を更新したら | sync.md「asagao を更新したら」 |
| 旧名 asana-tui から | setup.md「旧名 asana-tui から」 |
| 作り直したい (`asagao reset`) | cli.md「そのほか」 |

### 2.2 まとめる重なり

それぞれ「家」のページにだけ説明を置き、ほかはリンクと 1〜2 行の要約にする。

| 説明 | 今ある場所 | 家 |
|---|---|---|
| PAT でのログイン | README・setup.md | getting-started.md |
| 旧名 asana-tui から | README・setup.md | setup.md (README からは消す) |
| 手元だけのデータの上げる流れと照合・バックアップ | sync.md「手元だけのデータ」・local.md | local.md (sync.md は 3 行とリンク) |
| 手元か Asana かの目安 | mcp.md・agents.md | agents.md (mcp.md はリンク) |
| カスタムフィールドの追記と確認札 (#165) | cli.md・mcp.md・agents.md | agents.md に考え方。cli.md・mcp.md は引数の表だけ |
| `--redact` と `redact` (#169) | cli.md・mcp.md | cli.md・mcp.md は引数の表、考え方は agents.md に 1 節を足す |
| エージェントに聞く (#173) | tui.md・agents.md・mcp.md (`ask_task`) | agents.md (設定と止め方)。tui.md はキーと画面だけ |

プログラムの文言が文書の節を名指ししている (`app/ghprojects_query.go`・`ghsync/projects.go`・`tui/ghprojects.go`・`readmodel/push.go`・`wire/agent.go`・`tui/ask.go` の「docs/github.md の「Projects」」など)。並べ替えではこれらの見出しを残す (変えるなら同じ段階で文言も直す)。段階 2 で `grep -rn 'docs/' internal --include='*.go'` で確かめる。

`requirements.md` は v0.1 のころの要件定義で、利用者向けでないので `docs/design/requirements.md` に `git mv` し、リンクを直す (README の 1 か所)。

### 2.3 最近の機能の書き足し

文書には入っているが、README の機能の一覧にないので足す (README.md・README.ja.md とも):

- **Append to custom fields, and confirm before writing** (#165): 追記と、前と後を見せてから書く確認札
- **Redact people's names** (#169): `--redact` / `redact` で JSON から人の名前と gid を外す
- **PR field mismatch** (#167): Asana の PR 欄と結び付いた PR が食い違うと知らせる
- **Ask an agent about a task** (#173): TUI・CLI (`asagao task ask`)・MCP (`ask_task`) から `[agent]` のエージェントに聞く (TUI のキーは段階 2 で実装から写す)

## 3. README

### 3.1 README.md (英語) のモック

```
# asagao

> Asana in your terminal: a fast offline cache, with a TUI, a CLI and an MCP server for AI agents.

[CI] [Release] [License] [Go Report Card]          ← バッジ (段階 5)

[日本語](README.ja.md)

![demo](docs/images/demo.gif)
<sub>The projects, tasks and people in the recording are made up (scripts/demodata).</sub>

Note: the TUI and most messages are in Japanese for now. The CLI help, the MCP
server's tools and the getting-started guide are in English.

## Features
- Fast and offline: Asana is synced to a local SQLite cache ...
- Works offline: changes are queued and sent on the next sync; conflicts are shown ...
- Three ways in: TUI / CLI / MCP (table below)
- Local-only tasks for an agent's notes ...
- Append to custom fields and confirm before writing (#165)
- Redact people's names in JSON (#169)
- GitHub PRs and Projects next to the tasks, with PR-field mismatch warnings (#167)
- Ask an agent about a task from the TUI (#173)

## Install                 macOS / Linux, amd64 / arm64
### Homebrew       brew install amasok/tap/asagao
### Release binary Releases ページから選ぶ / gh release download の例、`asagao_<version>_checksums.txt` での確かめ方、macOS の `xattr -d com.apple.quarantine`
### go install     go install github.com/amasok/asagao/cmd/asagao@latest  (Go 1.27.4+)

## Quick start (to the first sync)
1. Create a Personal Access Token at https://app.asana.com/0/my-apps
2. asagao auth login --pat
3. asagao sync
4. asagao        # the TUI (in Japanese for now); press space or ? for the keys
More: docs/en/getting-started.md

## Three ways in
| | For | Start | Docs |
| TUI | reading and changing tasks by keyboard | asagao | docs/tui.md (Japanese) |
| CLI | scripts, --json | asagao --help | asagao <command> --help |
| MCP | Claude Code and other agents | claude mcp add asana -- asagao mcp | docs/en/mcp.md |

## Documentation   → docs/en/README.md (what is in English), docs/README.md (Japanese, all)
## Contributing    → CONTRIBUTING.md
## License         MIT
```

- 1 行の売りは英語で 1 文、README.ja.md も同じ意味の 1 文にする。
- README.md・docs/README.md から docs/en/ へのリンクは、docs/en/ ができる段階 4 で張る。それまでは日本語のページに `(Japanese)` を付けてリンクし、「CLI のヘルプは英語」などの文は段階 3 で足す (段階ごとに main に取り込んでも、リンク切れや事実と違う文を置かない)。
- リンク先が日本語だけのページは、リンクのあとに `(Japanese)` と書く。英語だけを読む人が、知らずに日本語のページへ行かないため。
- リリースのバイナリの手順は、goreleaser のアーカイブの名前 (`asagao_<version>_<os>_<arch>.tar.gz`) に合わせ、`latest` の URL を使わず「Releases ページから選ぶ」と `gh release download` の例にする (版の番号を README に書いて古くしないため)。

### 3.2 README.ja.md

今の README を元に、README.md と同じ章立てにする (冒頭に `[English](README.md)`)。「はじめる」は手順 4 行と getting-started.md へのリンクに縮め、旧名からの移行は消して setup.md へ。開発の節は CONTRIBUTING.md へのリンクにする。

## 4. CLI と MCP の英語化

### 4.1 日本語の利用者をどうするか

| 案 | 中身 | 大きさ | 判断 |
|---|---|---|---|
| A. 英語だけ | ヘルプと最初の同期までの出力を英語に書き換える | ヘルプ 約 400 の文字列、出力 約 60 行、テスト 50〜100 行 | **おすすめ** |
| B. `LANG` で切り替え | 文言を表 (英・日) にして、`LANG`/`LC_ALL` が `ja` で始まるとき日本語 | A の 2 倍の文字列と、切り替えの仕組み・テスト。TUI と出力も同じ形にしないと半端 | 今回はしない |
| C. ヘルプだけ英語 | 出力は日本語のまま | A より小さい | 英語だけの人が `auth login` の案内を読めず、終わりの条件を満たさない |

A にする理由: ヘルプは英語にしても日本語の利用者が読める程度の短い文で、日本語の説明は docs/cli.md (日本語) に残る。B は TUI・出力・エラーまで同じ仕組みに揃えないと半端になり、別の Issue として扱うほうが小さく進められる。

### 4.2 英語にするもの

| どこ | もの |
|---|---|
| `internal/cli/*.go` | `Use` (引数の名前。日本語が 48 か所: `ask <gid> [質問...]` など)・`Short`・`Long`・`Example`・フラグの説明 (全部のコマンド) |
| `internal/cli/root.go` | ルートの説明。ヘルプの最後に `Docs: https://github.com/amasok/asagao/tree/main/docs` を 1 行 |
| `internal/cli/auth.go`・`sync.go` | `auth login` (`--pat` の案内・OAuth の案内・ログインした行・注意)、`auth status`・`auth logout` の行、`sync` の進み具合と結果の行 |
| `internal/sync` の進み具合とエラー | `sync` が stderr に出す行 (`sync.go` の「プロジェクト %s」、`lazy.go` の「ワークスペース %s: 自分のタスク」など)と、同期の失敗の文 (`sync.go` の「ユーザー情報の取得」など)。段階の中で `grep` で全部を拾う |
| `internal/auth` | `tokensource.go` のトークンが無効なときの案内、`oauth.go` の OAuth の案内 (「ブラウザでログインしてください」など。OAuth も英語の道に入れる) |
| `internal/readmodel` の `ErrNotLoggedIn` | ログインしていないときの文 (TUI にも出る。TUI の中で英語の 1 行になるのは受け入れる) |
| `internal/mcpserver/agent.go` | プロンプト 4 つ (`standup`・`triage_overdue`・`weekly_review`・`ask_task`) の題名と本文、引数の説明、エラー |
| `internal/mcpserver` の引数の説明 | `jsonschema:"..."` で日本語の残る 6 か所 |
| `internal/mcpserver/server.go` | `instructions` の日本語の 4 行 (例として引いている日本語は、意味が変わらなければ英語の例にする) |
| `internal/cli/agentguide.go` と docs/agents.md のブロック | `agent-guide` が出すブロックを英語に (エージェントが読むもので、英語のほうが広く使える。テストが両方を比べる) |

**実際に出る値・名前は訳さない。** 説明の中で、ツールが出す日本語の値 (`redact` の役割名「自分」「担当者」、`![画像](asana:<gid>)` の形、手元のプロジェクト名「作業メモ」、TUI のメニュー名「ローカルデータを初期化」など) を引くところは、日本語のまま引用し英語の言い換えを添える (例: `"担当者" (assignee)`)。訳すと説明が実際の出力と食い違うため。

**確かめるテスト** (段階 3):
- CLI: root から全部のコマンドをたどって `--help` を実際に出し、出力に日本語の文字がないことを確かめる。
- 最初の同期まで: `fakeasana` を相手に `auth login --pat` (トークンは標準入力) と `sync` を動かし、stdout と stderr に日本語の文字がないことを確かめる。
- MCP: 道具・引数の説明、instructions、プロンプトの題名と本文に、引用を除いて日本語の文字がないことを確かめる。引用してよい値はテストの中の表に持つ。

英語にしないもの: TUI の画面、`internal/ui/format` の表示名、上にない CLI・MCP のエラーと出力。英語の書き方は、すでに英語の MCP の説明に合わせる (短い文、命令形のヘルプ、`--flag` は backquote なし)。

### 4.3 書き方の決まり

- `Short` は大文字で始め、終わりの `.` は付けない (cobra の慣例)。`Long` は文で書く。
- 用語は MCP の説明と揃える: local-only (手元だけ)、outbox / "changes not sent yet" (未送信の変更)、conflict、desk (`desk:` の gid の説明のときだけ)。用語の表を CONTRIBUTING.md に置く。

## 5. docs の英語版 (ユーザーに確かめる)

英語版は `docs/en/` に、日本語版と同じファイル名で置く。日本語版 (`docs/*.md`) が元で、テストも日本語版を読む今の形を変えない。

| 案 | 作るもの | 行数の見込み |
|---|---|---|
| A. 最小 | `docs/en/README.md` (英語の目次)・`getting-started.md`・`troubleshooting.md` | 約 300 |
| B. **おすすめ** | A と `mcp.md`・`agents.md` (英語で使う人の多くは AI エージェントから使うため。MCP の説明と instructions はもう英語) | 約 1,200 |
| C. 全部 | すべてのページ。日本語版は `docs/ja/` に移す案も含む | 約 3,800。直すたびに 2 か所 |

- B なら CLI の参照は `asagao <command> --help` (英語) が受け持ち、`docs/en/README.md` に「ほかのページは日本語だけ」と書く。
- 照合のテスト (6 章) は `docs/en/` も読む。`docs/en/mcp.md` があれば、道具の表と `## instructions` を同じテストで確かめる (見出しの名前は英語版も `## Tools` ではなく、テストが探す見出しを表で持つ)。
- 日本語版を変えたら、同じコミットで英語版も直す。CONTRIBUTING.md と CLAUDE.md の「守ること」に 1 行足す。

## 6. 文書と実装を照合するテスト

`internal/cli/docs_test.go` を足す。README.md・README.ja.md・`docs/*.md`・`docs/en/*.md` (design/ は除く) を読み、

1. コードの塊とインラインのコードの行を `|`・`&&`・`;`・前後が空白の単独の `--` (`claude mcp add asana -- asagao mcp` の形。`--project` などのフラグは切らない) で区切り、`asagao` で始まる部分を取り出す (行の途中の `asagao` も拾い、パイプのあとの別のコマンドのフラグは拾わない)。
2. 続く単語を `root.Find` でたどる。root は `Args: cobra.NoArgs` で `Find` が誤りを返さないため、たどり着いたコマンドに子があり、残りの単語がある (`asagao tsk list`・`asagao task lst`) か、自分では動かない (`Run` がない) ときは失敗にする。子のないコマンドは `ValidateArgs` で引数の数も確かめる (`<gid>` などの置き場所は仮の値にしてから)。
3. その部分の `--<flag>` が、たどり着いたコマンドのフラグ (親から受け継ぐものを含む) にあることを確かめる。
4. 例外 (文書の中の架空のコマンドなど) は、テストの中の小さな表に理由を付けて置く。
5. テストのテスト: `asagao tsk list`・`asagao task lst`・`asagao task list --nope` を入れた文書の断片で、照合が失敗することを確かめる。

ほかのリポジトリに写せるよう、照合の部分は `func checkDocs(t *testing.T, root *cobra.Command, files []string, skip map[string]string)` のような、asagao に頼らない関数にする (9 章)。

MCP は今の `TestDocsListEveryTool`・`TestDocsHaveInstructions` を、文書のパスと見出しの表で回す形にして `docs/en/mcp.md` にも当てる。逆向き (文書にある道具の名前がサーバーにある) は、表の 1 列目を集めて確かめる。

TUI のキーは自動では照合しない (キーの定義が画面ごとに分かれていて、表にできないため)。段階 2 で、tui.md の「キー操作」と space メニューの表を、`internal/tui` のキーの定義と手で照らし合わせる (tasks.md の確かめる項目)。

CI の `paths` に `docs/**`・`README.md`・`README.ja.md` を足す。文書だけの PR でも照合が回る (ubuntu で数分)。

## 7. デモのデータと GIF

段階 1 の担当だけが読むので [design-demo.md](design-demo.md) に分けた (`-article` のデータ、`try.sh`、README の GIF)。

## 8. 公開の準備

- **バッジ** (README.md・README.ja.md の冒頭):
  - CI: `actions/workflows/ci.yml/badge.svg?branch=main` (main では週 1 回の実行の結果になることを CONTRIBUTING に書く)
  - Release: shields.io の `github/v/release/amasok/asagao`
  - License: shields.io の `github/license/amasok/asagao`
  - Go Report Card: `goreportcard.com/badge/github.com/amasok/asagao`
- **CONTRIBUTING.md** (英語。日本語での Issue・PR も歓迎と書く): 開発の手順 (`go test ./...`、gofmt、`npm run -s spec:validate`)、機能は openspec で設計してから、本物の Asana に書き込まない (偽のサーバー)、画像の撮り直し (`screenshot.sh`)、文書は日本語版が元で英語版も直す、用語の表 (4.3)、リリースは tag で goreleaser。
- **テンプレート**: `.github/ISSUE_TEMPLATE/bug_report.yml`・`feature_request.yml`・`config.yml` (空の Issue を止めない)、`.github/pull_request_template.md`。英語で書き、日本語で書いてよいと添える。バグ報告に `asagao --version`・OS・端末・入り口 (TUI/CLI/MCP)・`--offline` で起きるか、を聞く。トークンやタスクの中身を貼らないよう注意書き。
- **goreleaser**: `archives.files` に `README.ja.md`・`LICENSE` を足す。`homebrew_casks` と release.yml はそのまま。

## 9. ほかのリポジトリに写す (yugao #21)

同じ形にできるもの (リポジトリ固有のものは置き換える):

| 部品 | asagao | 写すときに替えるもの |
|---|---|---|
| README.md (英) / README.ja.md、3.1 の章立て | そのまま | 売りの 1 行、入り口の表 |
| docs/README.md の目次の順と、getting-started・troubleshooting の 2 ページ | 2 章 | 中身 |
| docs/en/ に日本語版と同じ名前で置き、日本語版が元 (CLAUDE.md と、あれば AGENTS.md に同じ決まり) | 5 章 | 範囲。yugao は docs/en を新しく作る |
| ヘルプは英語だけ (`LANG` で切り替えない) | 4.1 | — |
| CLI の文書照合のテスト (cobra の `Find` とフラグ) | 6 章 | `checkDocs` に渡すルートのコマンドと文書のパス |
| demodata + vhs の `screenshot.sh`・`demo.tape`・`try.sh` | 7 章 | yugao にはないので作る (架空のデータを store に入れる部分から) |
| バッジ・CONTRIBUTING・テンプレート・goreleaser の cask | 8 章 | リポジトリ名 |

## 10. 段階と大きさ

| 段階 | 中身 | 大きさの見込み |
|---|---|---|
| 1 | デモのデータ (`-article`・GIF・`try.sh`) | 小 (Go は scripts/demodata だけ) |
| 2 | 文書の並べ替え・README.md (英)・README.ja.md・照合のテスト・CI | 中 (文書が主) |
| 3a | CLI のヘルプ (`Use` を含む) とそのテスト | 中〜大 (約 40 ファイル、400 を超える文字列) |
| 3b | 最初の同期までの出力 (`cli`・`sync`・`auth`・`ErrNotLoggedIn`)・MCP のプロンプトと説明・agent-guide | 中 |
| 4 | docs/en (5 章の案による) | 案 B で中 |
| 5 | バッジ・CONTRIBUTING・テンプレート・goreleaser | 小 |

段階 2 (照合のテスト)・3 は `internal/` を変えるので、APPROVED のあとに進める (フックが止める)。段階 1・4・5 は文書と scripts が主。3a と 3b は実装担当を替えて進め、PR はまとめてよい。段階ごとに main に取り込んでも、文書が事実と食い違わない順にしてある (3.1 の決まり)。

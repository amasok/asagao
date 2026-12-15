# 設計: プロジェクトごとの名前付きビュー (Issue #242)

前提: #240 (`openspec/changes/multi-filter/`) と #241 (`openspec/changes/multi-grouping/`) が main に入っている。TUI はタグ・項目・担当者の条件を gid で持ち (#240 6.3)、グループ分けは `app.Groupings` で、記憶の形は `ViewState.GroupBy` の `assignee,field:<gid>` (#241 6 章)。

## 1. ビューに入れるもの

| 鍵 (`views.toml`) | 中身 | TUI の今の状態 | 省いたとき |
|---|---|---|---|
| `project` | Asana のプロジェクトの gid | 開いているプロジェクト | (必須) |
| `name` | タブの名前 | — | (必須) |
| `mode` | `list`・`board`・`timeline`・`calendar` | `v` (`viewmode.go`) | `list` |
| `status` | `open`・`due_week`・`overdue`・`completed`・`all` | `f` (`filterMode`) | `open` |
| `tags` / `tag_match` | タグの gid の並び / `any`・`all` | `T` (#240) | 条件なし / `any` |
| `fields` | `"<項目の gid>=<値>"` か `"<項目の gid>"` の並び | `F` (#240) | 条件なし |
| `assignees` | `"me"` か人の gid の並び | 担当者で絞る (#240) | 全員 |
| `group_by` | `ViewState.GroupBy` と同じ形 (`""` = セクション) | `|` (#241) | セクション |

- **並び順は入れない。** 今の TUI に並び順の設定が無く、ビューのために新しく作るのは Issue の範囲を越える。
- 入れないもの: 検索語 (`/` の文字、その場だけのもの)、たたみ具合 (今と同じくプロジェクトごとに `ViewState` が覚える)、ペインの幅。
- 書くときは gid で書く (名前が変わっても外れない)。読むときは #240 の `FilterSpec` と同じく名前も受ける (手で書いたファイルのため)。
- 対象は Asana のプロジェクトだけ。My Tasks は Issue の範囲の外。手元のプロジェクトと GitHub の Project は、担当者・タグの条件が 0 件になり (#240 7 章)、グループ分けも違う道を通るので扱わない。

### 1.1 決まり (`app.ValidateView`)

- `name`: `ValidateSearch` (app/searches.go) と同じ決まり: 空・前後の空白は拒む (除かない)、`termsafe.Safe` で制御文字・改行・タブを拒む、文字数は rune で 40 まで。同じプロジェクトの中で同じ名前は不可 (完全一致)。違うプロジェクトなら同じ名前でよい。
- `project` は数字だけの gid。
- 1 つのプロジェクトに 20 個まで。ファイル全体で 500 個まで。1 つのビューは書いた形で 16KB まで、ファイルは 1MiB まで。**大きさは書く前にも見る**: `UpdateViews` は Marshal した大きさが 1MiB を超えれば書かずに `ErrViewsTooLarge` (前のファイルが残る。上限を超えたファイルを作って以後の読み込みを止めることがないように)。読むときは `io.LimitReader` で 1MiB + 1 バイトまでしか読まない (FIFO などへのシンボリックリンクでも止まる)。
- `mode`・`status`・`tag_match` は上の値だけ。既定の値 (`list`・`open`・`any`・空) は書かない (将来の鍵を足すときも、既定なら書かず、前の版で読めるようにする)。
- 条件の値は #240 の形の検査と上限 (1 つの軸に 20 個、1 つの値は 1KB) をそのまま使う (`FilterSpec.Normalize` と形の検査)。`status` が `open` 以外のとき、`fields` などとの矛盾は #237 の検査に任せる。
- `group_by` は、キャッシュを読まない形だけの検査 `app.CheckStoredGroupBy` (新): `,` で 2 つまで、各部分が `section`・`assignee`・`field:<数字>` のどれか、同じものを 2 回書かない、1 段のセクションは `""`。名前 (`担当者`・`優先度`) は書けない (`StoredGroupings` は 3 つ以上や重なりを黙って落とすので、検査に使わない)。
- 1 つでも決まりに合わないビューがあれば、ファイル全体を読み込みのエラーにする (保存した検索と同じ。半分だけ読んで書き戻し、残りを消すことがないように)。保存のたびにファイルは書き直すので、手で書いたコメントは消える (docs に書く)。

## 2. 置き場所: `views.toml`

```toml
[[view]]
project = "1209876543210"
name = "担当者別"
group_by = "assignee,field:1203"

[[view]]
project = "1209876543210"
name = "期限切れボード"
mode = "board"
status = "overdue"

[[view]]
project = "1209876543210"
name = "急ぎのカレンダー"
mode = "calendar"
tags = ["1201", "1202"]
tag_match = "all"
fields = ["1203=高"]
assignees = ["me"]
```

- 場所は `$XDG_CONFIG_HOME/asagao/views.toml` (`config.ViewsFilePath`)。タブの順はファイルの順 (保存した順)。
- 書き方は `searches.toml` (`config.SearchFile`) と同じ: ロック (`.views.lock`、プロセスをまたいで 1 つずつ)、同じフォルダの一時ファイル (0600) に書いて fsync してから置き換え、シンボリックリンクはたどって先を置き換える、知らない鍵はエラー (`DisallowUnknownFields`)。共通の部分 (`linkTarget`・一時ファイルからの置き換え・ロック) を `config/tomlfile.go` に移し、`SearchFile` と `ViewFile` で使う。

### 2.1 選ばなかった置き場所

| 案 | 選ばなかった理由 |
|---|---|
| SQLite (`ViewState` と同じ `sync_state`) | キャッシュなので `asagao reset` で消える。ビューは利用者が作ったもの。手で直せない、dotfiles で持ち回れない。移行の番号が並行するブランチとぶつかる |
| `searches.toml` に鍵を足して同じ一覧にする | 前の asagao が知らない鍵でファイル全体をエラーにし、保存した検索まで使えなくなる。保存した検索はプロジェクトをまたぐ問い合わせで `/` の一覧に出るが、ビューはプロジェクトの中の表示の組で出す場所も違う |

- `ViewState` (SQLite) は今のまま、その場の状態 (グループ分け・たたみ具合) を覚える。ビューを選ぶとグループ分けをそこへ書く (3.3)。ビューの中身は `views.toml` だけが持つ。
- 前の asagao は `views.toml` を読まないので、何も壊れない。

## 3. TUI

### 3.1 タブの行

ビューが 1 つ以上あるプロジェクトを開いているとき、見出しの 2 行目 (条件の札) の下にタブの行を 1 行出す。ビューが無いプロジェクトでは出さない (今と同じ高さ)。

```
 asagao  ▸ 新居                                              同期 12:03
  [未完了]  分け方: 担当者 › 優先度
  [1 担当者別]  2 期限切れボード  3 急ぎのカレンダー                ` ビュー
 ▾ 佐藤
   ▾ ● 高
       ○ 見積もりを出す                                         12/18
```

今の表示を変えたとき (例: `T` でタグを足した):

```
  [未完了]  #急ぎ  分け方: 担当者 › 優先度
  [1 担当者別*]  2 期限切れボード  3 急ぎのカレンダー               ` ビュー
```

- **光るタブ (今のビュー)**: 次の順で 1 つだけ決める。
  1. このプロジェクトでこの起動の間に最後に選んだ (または保存した) ビューがまだあれば、それが今のビュー。今の表示と同じなら反転、違えば `*` を付けて反転 (「変更あり」)。
  2. 選んだビューが無ければ、今の表示と中身が同じ最初のビュー (ファイルの順) を反転。
  3. どれでもなければ、どれも光らない。
- 比べ方 (`Same`): ビューを TUI の形に直したもの (3.3 の「流し込んだ形」: gid、`me` は自分の gid、外した値を除く) と今の状態を比べる。タグ・担当者・項目は並びの順を見ない (集合で比べる)。`group_by` は `Groupings.Stored()` で比べる。ファイルの書き方 (名前・`me`) の違いで `*` が付くことはない。
- 番号は 1〜9 (10 個目からは番号なし、一覧から選ぶ)。名前は termsafe を通す。
- 幅が足りないときは、各名前を 12 文字で切って `…`。それでも入らなければ、光るタブが見える範囲だけを出し、端に `‹`・`›` を付ける。右端の「`` ` `` ビュー」は入らなければ省く。
- 検索中 (`/` の文字があるとき) と、保存した検索を出しているときは出さない。

### 3.2 キー

| キー | 場所 | 動き |
|---|---|---|
| `1`〜`9` | リスト・ボード・タイムライン・カレンダー | N 番目のビューに切り替える (3.3)。光っているビューで押すと、保存した状態に戻す |
| `` ` `` | 同上とサイドバー | ビューの一覧を開く (3.4)。space メニューの「表示」の組でも `` ` `` |

- `` ` `` は action `views` (`[keys]` で変えられる、`needProject`)。どの画面の直接のキーにも space メニューにも今は無い。
- `1`〜`9` は移動のキーと同じ扱いで `handleKey` が読む (`[keys]` の対象にしない、`?` の「移動 (この画面)」に 1 行)。今どの画面でも使っていない。
- 並行する変更とのぶつかり: #244 は `ctrl+f`・`ctrl+b`・ボードの `0`・`$`・リストの `(`・`)`、#243 は `{`・`}`・`\`・`¥`、#240 は space メニューの `%`。`1`〜`9`・`` ` `` はどれとも重ならない。#244 の `0` (ボードの先頭の列) を避けるため、`0` は使わない。
- `[keys]` で数字を別の操作に当てると、そちらが勝ち、その数字ではビューを選べない。`` ` `` は tmux の prefix によく使われるので、そのときは `[keys]` の `views` で変えるか space メニューから開く。どちらも docs/tui.md に書く。
- ビューが無いのに `1`〜`9` を押したとき: 状況の行に「このプロジェクトにはビューがありません (` で保存)」。N 番目が無いとき: 「ビュー N はありません」。プロジェクトでない場所 (My Tasks・受信箱・手元・GitHub) では何もせず「ビューはプロジェクトで使えます」。
- 日本語キーボードでは `` ` `` は shift+@。docs に書く。

### 3.3 切り替える

ビューを選ぶと、TUI の今の状態に流し込む。

1. `m.mode` を `mode` に (プロジェクトではどれも出せる)。
2. `m.list.filter` を `status` に、タグ・`tag_match`・項目・担当者の条件を置き換える (無い軸は外す)。
3. グループ分けを `group_by` にして、今の `|` と同じく `ViewState.SetGroupBy` に書く。
4. 検索語を外す。カーソルは先頭、ボードは先頭の列。一覧を読み直す。
5. このプロジェクトで最後に選んだビューとして、その名前と、流し込んだ形 (gid に直し、外した値を除いたもの) と外した値を覚える (`Model` の中だけ。終了で忘れる)。

- 名前で書かれた値 (手で書いたファイル) は、#240 の名前の解き方で gid に直す。`me` は自分の gid に。
- 値の gid が使えなくなっているとき (タグが消えた・項目がプロジェクトから外れた): その値だけを外して流し込み、状況の行に「ビュー「担当者別」の条件のうち、見つからないもの (タグ 1 つ) を外しました」。ファイルは書き換えない (タグが戻ればまた効く)。グループ分けは `StoredGroupings` が使えない段を落とす (#241 6 章)。
- 外した値は、そのビューを上書きするときに残す (書くときに足し戻す)。見えない条件が上書きで黙って消えないように。
- 検索中 (タブの行は出ていない) でも `1`〜`9` は効き、検索語を外してビューを流し込む。
- 切り替えたあとに `f`・`T`・`F`・`|`・`v` などで変えると、タブに `*` が付く (3.1)。ビューの中身は変わらない。
- プロジェクトを移っても、ビューを自分で選ぶまでは何も流し込まない (サイドバーを `j`/`k` で動かすだけで絞り込みが変わらないように)。今と同じく、絞り込みと表示形式は画面全体で 1 組のまま。
- サイドバーを動かすと、ビューのあるプロジェクトとないプロジェクトで見出しが 1 行変わり、一覧が 1 行ずれる。空の行を常に取るより画面を広く使えるので、これでよしとする。

### 3.4 ビューの一覧 (`` ` ``)

```
┌ ビュー: 新居 ───────────────────────────────────────────┐
│ > 1 担当者別          リスト      担当者 › 優先度   現在 │
│   2 期限切れボード    ボード      期限切れ               │
│   3 急ぎのカレンダー  カレンダー  #急ぎ&#確認待ち 優先度=高 @自分 │
│   ────────                                               │
│   ＋ 今の表示を新しいビューとして保存                    │
│   ↻ 「担当者別」を今の表示で上書き                       │
│   ✕ ビューを削除…                                        │
│ enter 選ぶ  esc 閉じる                                   │
└──────────────────────────────────────────────────────────┘
```

- 開くたびに `views.toml` を読み直す (CLI・MCP で変えた分を映す)。`1`〜`9` も押したときに読み直してから選ぶ。
- 上にビュー (ファイルの順)。右に表示形式と条件の要約 (ヘッダーの札と同じ書き方、#240 6.2)。今のビュー (3.1) に「現在」(`*` なら「変更あり」)。カーソルは今のビュー (無ければ先頭)。
- 「＋ 新しく保存」: 名前を聞く (`promptViewName`、「ビューの名前:」)。今の表示 (1 章) を保存し (自分は `me` で書く)、そのビューを選んだことにする。名前が決まりに合わない・同じ名前がある・20 個ある・大きすぎる、のときは状況の行に理由を出し、入力欄を開いたままにする。
- 「↻ 上書き」: 今のビューに `*` があるときだけ出す。確かめずに上書きし、状況の行に「「担当者別」を上書きしました」を出す。前の中身には戻せない (docs に書く)。上書きの対象は今のビューだけ (別のビューを上書きしたいときは、そのビューに切り替えてから変える)。
- 「✕ ビューを削除…」: ビューの一覧をもう一度出し (`pickDeleteViewTarget`)、選んだものを「「担当者別」を削除しますか」の はい / いいえ (`pickDeleteView`、今のセクションの削除と同じ形) で確かめる。切り替えずに消せるので、グループ分けの記憶は変わらない。今のビューを消したら、何も光らない。今の表示は変えない。
- 保存・削除のあいだにほかの asagao (CLI・MCP) が同じファイルを変えても、ロックの中で読み直してから変えるので、どちらの変更も残る。保存のときに同じ名前ができていれば「同じ名前のビューがあります」。上書きの対象が消えていれば「「担当者別」はもうありません」。
- `views.toml` が読めない (TOML でない・知らない鍵・1.1 に合わない) とき: タブの行を出さず、`` ` `` は状況の行に読み込みのエラー (ファイルの場所と理由) を出す。保存・削除はしない (ファイルを壊さない)。

## 4. CLI

```
asagao views list [--project P] [--json]
asagao views save <名前> --project P [--mode board] [--status overdue]
                  [--tag T]... [--tag-match all] [--field F]... [--assignee A]...
                  [--group-by assignee,優先度] [--force]
asagao views rm <名前> --project P
asagao task list --project P --view <名前> [--json] [--limit N] [--redact]
```

- `views list`: プロジェクト・番号・名前・表示形式・条件の要約を並べる。`--project` で絞る。`--json` は 1 章の鍵の配列に、プロジェクトの名前 (`project_name`) を足したもの。
- `views save`: `--project` は今の `task list` と同じく名前の一部でもよく、gid に直して書く。手元・GitHub の Project ならエラー (「ビューは Asana のプロジェクトだけ」)。`--tag`・`--field`・`--assignee`・`--tag-match` は #240 の `task list` と同じフラグ (`listFlags` の部品を使う)。名前は #237・#240 の検査 (知らないタグは近い名前を添えたエラー) をかけ、gid に直して書く (`me` は `me` のまま)。`--group-by` は #241 の `ParseGroupings` で読み、`Stored()` の形で書く。同じ名前があれば、`--force` なしはエラー、ありは同じ位置で置き換える。
- `views rm`: 無ければエラー。`--project` が数字だけの gid なら、キャッシュに無くても (プロジェクトを消した・`reset` の直後) そのまま受けて消す。
- `views list`: キャッシュに無いプロジェクトのビューも出し、`project_name` を空、`missing: true` にする (文字の出力では「(キャッシュに無い)」)。
- `task list --view`: ビューの `status`・条件・`group_by` で一覧を出す (`mode` は使わない)。`--project` は必須。`group_by` が空 (セクション) なら、今の `task list --project` と同じ平らな一覧 (TUI のセクションの見出しは出ない。docs に書く)。`--include-subtasks` とはエラー (#241 と同じく、グループ分けと一緒に使えないため。空の `group_by` でも 1 つの決まりにそろえる)。ビューと一緒に条件のフラグ (`--tag`・`--field`・`--assignee`・`--tag-match`・`--completed`・`--all`・`--overdue`・`--due-*`・`--section`・`--group-by`・`--modified-within`) を書いたらエラー (どちらが勝つか迷わないように)。`--limit`・`--json`・`--output`・`--redact` は今と同じ。消えたタグなどは、TUI と違い外さずに #237 のエラーにする (エージェントが気づけるように)。
- `status` から `FilterSpec` へ: `open` → 未完了、`due_week` → 未完了かつ `due_before=+7d`、`overdue` → `overdue`、`completed` → 完了、`all` → すべて。TUI の `queryRows` と同じ結果になること (テスト)。担当者が無ければ全員 (プロジェクトの既定と同じ)。

## 5. MCP

| ツール | 引数 | 動き |
|---|---|---|
| `list_views` (読み取り) | `project` (任意、gid か名前) | 4 章の `--json` と同じ形 |
| `list_tasks` | 今の引数に `view` (文字列) を足す | 4 章の `--view` と同じ。`project` が必須、条件の引数・`include_subtasks`・`where` が `asana` 以外のときはエラー |
| `save_view` (書き込み) | `project`・`name`・`mode`・`status`・`tags`・`tag_match`・`fields`・`assignees`・`group_by`・`overwrite` | 4 章の `views save` と同じ。`overwrite` なしで同じ名前ならエラー |
| `delete_view` (書き込み) | `project`・`name` | 4 章の `views rm` と同じ (キャッシュに無い数字の gid も受ける) |

- `save_view`・`delete_view` は `writeTools` に入れる。読み取り専用のサーバーには出さず、`--allow-write` で名前を挙げて許せる。
- 今の安全の仕組みとの関係:
  - 承認 (`[write] approval = "required"`): Asana にも outbox にも書かない手元のファイルだけの変更なので、承認待ちにせず通す (ツールの説明に承認の注記 `approvalToolNote` を付けない)。docs/mcp.md に書く。
  - 監査 (`audit.go`): ほかの書き込みのツールと同じく `auditCall`・`auditDone` で残す (誰がいつビューを消した・上書きしたかが分かるように)。
  - 注記: `delete_view` に `DestructiveHint: true`。`save_view` は `overwrite` で置き換えうるので `DestructiveHint: true`、`IdempotentHint: true`。
  - `asagao hook allow-local-only` (`desk.go` の `LocalOnlyHookRules`): 両方を入れる (手元だけの書き込みで、毎回利用者に聞かずに済むように)。
- 入力は信用できないものとして扱う: 1.1 の上限 (名前の決まり、20 個/プロジェクト、500 個/ファイル、16KB/ビュー、1MiB/ファイル、条件は #240 の上限) をファイルを開く前に見る (ファイル全体の大きさはロックの中で)。保存の `project` はキャッシュにある Asana のプロジェクトだけ (知らない gid の行を作らせない)。
- 保存した検索の MCP は読み取りだけだが、ビューは書き込みも出す (TUI・CLI・MCP でそろえるため)。ビューは表示の組で、Asana のデータも利用者の検索も変えない。消すのはビューの 1 行だけ。
- `server.go` の説明に 1 行: 「list_views と save_view はプロジェクトの名前付きビュー (TUI のタブ) を扱い、list_tasks の view で同じ条件の一覧を取れる」。

## 6. 型と置き場所

```go
// readmodel/views.go
type SavedView struct {
	Project   string   `toml:"project" json:"project"`
	Name      string   `toml:"name" json:"name"`
	Mode      string   `toml:"mode,omitempty" json:"mode,omitempty"`
	Status    string   `toml:"status,omitempty" json:"status,omitempty"`
	Tags      []string `toml:"tags,omitempty" json:"tags,omitempty"`
	TagMatch  string   `toml:"tag_match,omitempty" json:"tag_match,omitempty"`
	Fields    []string `toml:"fields,omitempty" json:"fields,omitempty"`
	Assignees []string `toml:"assignees,omitempty" json:"assignees,omitempty"`
	GroupBy   string   `toml:"group_by,omitempty" json:"group_by,omitempty"`
}
func (v SavedView) Spec(today time.Time) FilterSpec // 4 章の status の読み方
func (v SavedView) Same(w SavedView) bool          // 名前を除き、並びを集合で比べる

// app/views.go
type ViewFile interface { // config.ViewFile
	LoadViews() ([]readmodel.SavedView, error)
	UpdateViews(change func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error
}
type Views struct{ File ViewFile }
func (Views) List(project string) ([]readmodel.SavedView, error) // "" なら全部
func (Views) Get(project, name string) (readmodel.SavedView, error)
func (Views) Save(v readmodel.SavedView, overwrite bool) error
func (Views) Remove(project, name string) error
func ValidateView(v readmodel.SavedView) error // 1.1 (キャッシュを読まない形の検査)
func CheckStoredGroupBy(raw string) error         // 1.1 の group_by の形
// 名前を gid に直し、存在を確かめる (CLI・MCP の保存)
func (q Query) ResolveView(ctx context.Context, in readmodel.SavedView, groupBy string) (readmodel.SavedView, error)
```

- 型の名前は `SavedView` (`readmodel.ProjectView` はプロジェクトの表示の型として既にある)。
- エラーは `SearchError` にならい `ViewError{Project, Name, Field, Err}` (名前は termsafe を通して出す)。`ErrViewNotFound`・`ErrViewExists`・`ErrTooManyViews`・`ErrViewsTooLarge`。
- `Same` は名前を除いて比べる。TUI は 3.3 の流し込んだ形どうしで呼ぶ (ファイルの形のまま比べない)。
- wire で `config.ViewFile{}` を TUI の `Deps.Views`・CLI・MCP に渡す (`Searches` と同じ)。

## 7. 決めたこと

| 問い | 決めたこと | 理由 |
|---|---|---|
| 置き場所 | `views.toml` (設定のフォルダ) | 2.1 |
| `searches.toml` と | 別のファイル・別の一覧 | 前の asagao を壊さない、役目が違う |
| 中身 | 表示形式・状態・タグ・項目・担当者・グループ分け | Issue の例。並び順は今の TUI に無い |
| 書く形 | gid (読むときは名前も可) | 名前が変わっても外れない |
| 切り替え | `1`〜`9` とタブの行、`` ` `` の一覧 | タブのように 1 キーで。キーはどの変更ともぶつからない |
| 開いたとき | 自分で選ぶまで流し込まない | サイドバーを動かすだけで絞り込みが変わらないように |
| 「今のビュー」 | 最後に選んだもの (違えば `*`)、無ければ同じ中身の最初のもの | 覚える場所を増やさずに、上書きの対象が 1 つに決まる |
| 削除 | 一覧からどれでも選んで消す (切り替えない) | グループ分けの記憶を書き換えずに済む |
| 消えた gid | TUI は外して知らせ、上書きでも残す。CLI・MCP はエラー | 画面は見られればよい、エージェントは気づくべき |
| MCP の書き込み | 出す (`save_view`・`delete_view`)。承認待ちにせず、監査に残す | TUI・CLI・MCP をそろえる。表示の組だけで Asana は変えない |
| Asana の `default_view` | 入れない | Issue では任意。中身 (絞り込み) が API で取れず、表示形式だけでは足りない |
| 対象 | Asana のプロジェクトだけ | 手元・GitHub は条件とグループ分けの道が違う |

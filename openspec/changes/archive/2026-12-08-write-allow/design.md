# 設計: MCP の書き込みを起動の引数で絞る (Issue #188)

## 1. 今の形と、足すもの

- `asagao mcp --read-only` (`internal/cli/mcp.go` の `mcpCmd`) は `mcpserver.Server.ReadOnly` を立てる。効き方は 3 つ。
  1. 書き込みの道具を登録しない (`register.go` の `New` の `if !s.ReadOnly { ... }` と、`inbox.go` の `mark_notifications`)。
  2. `Remote.RestrictToPull` で、`sync` が取り込むだけになる (`server.go` の `remote`)。
  3. instructions・`sync` の説明・プロンプトの文を読み取り専用の形にし、確認札の必須の段落を出さない。
- 書き込みの道具は 38 個 (2026-12-08 の main)。`create_task`・`update_task`・`move_task`・`delete_task`・`set_parent`・`duplicate_task`・`rename_section`・`create_section`・`move_section`・`delete_section`・`update_tag`・`delete_tag`・`update_project_custom_fields`・`add_time_entry`・`update_time_entry`・`delete_time_entry`・`upload_attachment`・`delete_attachment`・`create_status_update`・`create_project`・`update_project`・`update_project_brief`・`duplicate_project`・`create_task_from_template`・`create_project_from_template`・`resolve_outbox`・`add_comment`・`update_comment`・`delete_comment`・`send_to_asana`・`copy_to_local`・`delete_local_project`・`add_local_comment`・`send_comment_to_asana`・`send_to_github`・`link_pull_request`・`unlink_pull_request`・`mark_notifications`。正確な一覧は実装で `writeTools` (2.4) に持ち、テストで登録と突き合わせる。
- この変更は、`--read-only` と全部許可の間に `--allow-write` を足す。`--read-only` の 1 (道具を出さない) を「許したもの以外を出さない」に広げ、さらに `update_task` の中を引数と欄で絞る。

## 2. 引数の書き方

### 2.1 形

```
--allow-write <道具>                         道具ごと許す (その道具の引数は全部)
--allow-write update_task:<引数>             update_task のその引数だけ
--allow-write update_task:<引数>=<欄>,<欄>   custom_fields・append_custom_fields のその欄だけ (名前か gid)
```

- 何回でも書ける。同じ道具の指定は足し合わせる (和)。`update_task` と `update_task:completed` を両方書けば、道具ごと許す。`custom_fields=PR` と `custom_fields` を両方書けば、欄を問わず許す。
- 引数で絞れるのは `update_task` だけ。ほかの道具は道具ごと (8 章の「やらないこと」)。
- `=` の後ろを書けるのは `custom_fields` と `append_custom_fields` だけ。欄はカンマで区切り、前後の空白は除く (`:`・`=` の前後の空白も除く)。名前にカンマを含む欄は gid で書く。
- 欄の名前は Asana のタスクと手元のタスクの欄に効く。GitHub の Item の欄は、`gh:` を前に付けたときだけ許す (`custom_fields=Status,gh:Status`)。GitHub Projects にはたいてい「Status」があり、Asana のつもりで書いた名前で GitHub まで書けてしまうのを防ぐため。`gh:` を書けるのは `custom_fields` だけ (Item は追記を持たない)。`=` の無い `custom_fields` は、3 つのどれの欄も許す。
- フラグは cobra の `StringArray` で受ける (`StringSlice` はカンマで割ってしまうため)。

### 2.2 例 (Issue の場面)

```sh
# PR の欄への追記と、ステータスの欄の変更だけ
claude mcp add -s user asana -- asagao mcp \
  --allow-write 'update_task:append_custom_fields=PR' \
  --allow-write 'update_task:custom_fields=Status'

# 完了にするのとコメントも許す
asagao mcp --allow-write update_task:completed --allow-write add_comment
```

### 2.3 いつも使える引数・ほかの許可に付いてくる引数

| 引数 | 扱い |
|---|---|
| `gid`・`dry_run`・`confirm` | `update_task` を少しでも許せば使える。指定に書くと起動で断る (書いても意味がないため) |
| `append_separator` | `append_custom_fields` を許せば使える。単独で書くと起動で断る |
| `add_missing_options` | 欄の選択肢を足す (プロジェクトの欄の定義を変える) ので、`update_task:add_missing_options` と書いたときだけ使える。`custom_fields` を許しただけでは使えない。`custom_fields` を許さずに書くと起動で断る |

`custom_fields` と `append_custom_fields` は別々に許す。`append_custom_fields=PR` だけなら PR の欄に足せるが、上書き・消去 (`custom_fields`) はできない (9 章の 2)。

### 2.4 起動のときの確かめ (止めて、理由を出す)

`ParseAllowWrite` が、起動の前にすべて確かめる。1 つでも誤りがあれば起動しない (エラーは `i18n` の組。下は日本語のとき)。

```
$ asagao mcp --allow-write update_tsk
error: --allow-write "update_tsk": 書き込みの道具ではありません。書ける道具: add_comment, add_local_comment, ... (38 個)

$ asagao mcp --allow-write get_task
error: --allow-write "get_task": 読み取りの道具です。読み取りの道具は許さなくても使えます

$ asagao mcp --allow-write sync
error: --allow-write "sync": sync (送るのと取り込むの) は許さなくても使えます

$ asagao mcp --allow-write 'update_task:append_custom_fields=gh:PR'
error: --allow-write "update_task:append_custom_fields=gh:PR": GitHub の Item の欄 (gh:) を書けるのは custom_fields だけです

$ asagao mcp --allow-write update_task:custom_field=PR
error: --allow-write "update_task:custom_field=PR": update_task に custom_field という引数はありません。指定できる引数: completed, name, notes, due_on, ..., custom_fields, add_missing_options, append_custom_fields

$ asagao mcp --allow-write update_task:completed=true
error: --allow-write "update_task:completed=true": "=" の後ろ (欄の名前) を書けるのは custom_fields と append_custom_fields だけです

$ asagao mcp --allow-write add_comment:text
error: --allow-write "add_comment:text": 引数で絞れるのは update_task だけです。add_comment は道具ごと許してください (--allow-write add_comment)

$ asagao mcp --allow-write update_task:gid
error: --allow-write "update_task:gid": gid・dry_run・confirm は update_task を許せばいつも使えます。変える引数を書いてください

$ asagao mcp --allow-write 'update_task:custom_fields=PR,,Status'
error: --allow-write "update_task:custom_fields=PR,,Status": 空の欄の名前があります

$ asagao mcp --read-only --allow-write add_comment
error: --read-only と --allow-write は一緒に使えません
```

- `writeTools` (書き込みの道具の一覧) と、`update_task` の引数の一覧は、1 か所 (`internal/mcpserver/allow.go`) に置く。引数の一覧は `UpdateTaskInput` の json の名前から反射で作る (引数が増えても書き漏れない)。
- 欄の名前は起動の時点では確かめない (キャッシュに無いことも、プロジェクトごとに違うこともある)。instructions にそのまま出す。キャッシュのどのプロジェクトにもその名前・gid の欄が無ければ、標準エラーに 1 行の注意を出して起動は続ける (書き間違いに気づけるように)。
- 空の値 (`--allow-write ''`)、`:` の後ろが空、`=` の後ろが空も断る。

## 3. 効き方

### 3.1 道具を出す・出さない

- `New` は今のとおり全部を登録してから、`writeTools` のうち許していないものを `srv.RemoveTools` で外す。今の `ReadOnly` の分け方 (`if !s.ReadOnly`) はそのまま。
- `writeTools` の正しさはテストで保つ: 「引数なしで登録される道具」−「`--read-only` で登録される道具」=`writeTools`。新しい書き込みの道具を足して一覧に入れ忘れると、このテストが落ちる (入れ忘れたまま許可なしで出てしまう穴を防ぐ)。このテストが守れるのは「`--read-only` で隠す書き込みの道具」だけなので、書き込みの道具は必ず `--read-only` で隠す (今の決まりのまま) ことを `writeTools` の注釈に書く。
- 出していない道具を名前で呼ばれたとき: 受け口のミドルウェア (`desk.go` の `receive`) が、SDK の「知らない道具」より先に、`writeTools` の名前なら 4.1 の文で断る。`writeTools` に無い名前は今のとおり SDK が断る。

### 3.2 `update_task` の引数

- 道具の処理 (`tasks.go` の `updateTask`) の最初、手元・GitHub・Asana に分かれる前に、デコードした `UpdateTaskInput` の、ゼロでない欄を反射で集めて、許可と比べる。生の JSON のキーではなく、デコードした値で見る (Go の JSON はキーの大文字小文字を区別しないので、`"Name"` のようなキーで抜けられないように)。
- JSON の `null` を渡した引数は「渡していない」と同じに扱われる (ポインタ・マップ・スライスは nil になり、何も変えない)。比べるのもデコードした値なので、同じになる。
- 許していない引数が 1 つでもあれば、ほかの引数も書かずに断る。`dry_run` の呼び出しも同じに断る。

### 3.3 欄

- 欄の名前を許したとき (`custom_fields=PR,Status`)、渡された欄を解決した後で、解決した欄 (gid と名前) を許可と比べる。解決の前の渡された文字列では比べない (gid や部分の名前で別の欄を指すすり抜けを防ぐ)。
  - 解決した欄の gid が許可の値と同じか、名前が許可の値と同じ (前後の空白を除き、大文字小文字を区別しない) なら許す。
- 比べる場所は、解決の後・書く前・`dry_run` の計画の前。2 か所で、3 つの道すべてを覆う。
  - Asana のタスクと手元のタスク (`desk:`): `internal/mcpserver/fieldconfirm.go` の `resolveFieldValues` (`ResolveFieldsAdding`・`ResolveAppends` の結果を返す)。`dry_run`・`confirm`・札なしの書き込み、手元のタスクの道 (`tasks.go` の `updateDeskTask`) が、どれもここを通ることをテストで確かめる。
  - GitHub の Item (`gh:`): mcpserver の側には解決の後が無い (`app.GitHubFields.Set` の中の `fieldWrite` が `pick` で解決し、同じ `Set` の中で outbox に積む)。そこで `app.GitHubFields` に `Allow func(fieldID, fieldName string) error` を足し、`Set` が全件を `pick` してから、積む前に全件を `Allow` で確かめる。mcpserver の `updateGitHubItem` (`ghfields.go`) は、許可から作った `Allow` を渡す。
- `updateGitHubItem` の 1 時間 60 回の数え (`githubFieldWrites.takeN`) は、引数の確かめ (3.2) の後で取る。欄で断ったときは、取った回数を戻す (断られた呼び出しで、許した書き込みまで止まらないように)。
- 許していない欄が 1 つでもあれば、何も書かずに断る。
- 値の読み取り (`ParseFieldValue` など) は欄の解決と同じ関数の中にあるので、許していない欄に誤った値を渡すと `invalid_argument` で断られることがある。どちらでも何も書かない。

### 3.4 送ること (`sync` と、書いた直後の送り)

`--allow-write` のサーバーは、`sync` も書いた直後の送り (`PushNow`) も今の全部許可と同じに、outbox 全体を送る。outbox にある利用者が TUI・CLI で積んだ変更も送られる。

- 中身は利用者が決めたもので、エージェントは選べない (競合を上書きする `resolve_outbox` は許さなければ出ない)。
- 送りを道具ごとに分けると、許した書き込みも送れなくなる (`RestrictToPull` は書いた直後の送りも止める)。
- 利用者の変更を送らせたくなければ `--read-only` を使う (文書に書く)。`--allow-write` で手元だけの道具 (`add_local_comment` など) だけを許しても、`sync` は outbox 全体を送ることも書く。

### 3.5 エージェントへの知らせ

- instructions の終わりに、1 段落を足す (`--allow-write` のときだけ)。
  ```
  - This server allows only these writes (set when it was started; tools cannot change them):
    update_task: custom_fields (Status), append_custom_fields (PR). Other writes are refused.
  ```
- `update_task` を引数で絞ったときは、その説明の終わりにも同じ 1 文 (`On this server only: ...`) を足す。
- 欄の名前は利用者が起動の引数に書いたものだが、termsafe を通し、引用符でくくる。
- 確認札の必須 (`--require-confirm`) の段落は、今のとおり `!ReadOnly` のときに出す。`--allow-write` でも出る。
- 共通の instructions・プロンプト (`triage_overdue`・`weekly_review`)・`ask_task` の前置きは、全部書ける前提の文のまま変えない。足した段落が優先することを、その段落に書く (`Other writes are refused`)。断られる呼び出しが目立てば、別の Issue でプロンプトを寄せる。

## 4. 断ったときの応答

### 4.1 出していない道具を呼んだ

ツールの結果のエラー (`isError: true`) で返す。何も書かない。

```json
{"isError": true, "content": [{"type": "text", "text":
 "delete_task is not allowed on this server: it was started with --allow-write, which allows update_task (custom_fields: Status; append_custom_fields: PR) only. Nothing was written. Ask the user if this change is needed."}]}
```

日本語のとき (`Lang`):
```
この MCP サーバーでは delete_task を使えません。起動の引数 --allow-write で許されているのは update_task (custom_fields: Status、append_custom_fields: PR) だけです。何も書いていません。この変更が要るなら、利用者に頼んでください。
```

### 4.2 `update_task` の許していない引数

```
update_task: name, add_projects are not allowed on this server (--allow-write allows custom_fields: Status; append_custom_fields: PR). Nothing was written.
```

許していない引数は全部並べる (エージェントが 1 回で直せるように)。

### 4.3 許していない欄

```
update_task: the custom field "Priority" (1209876543210) is not allowed on this server (--allow-write allows custom_fields: Status). Nothing was written.
```

- 欄の名前は Asana から来た文字列なので termsafe を通す。
- エラーは `app.ErrWriteNotAllowed` を包む型 (`*WriteNotAllowedError`、`i18n.Localizer`) にして、`app.RefusalCode` が `not_allowed` を返すようにする。

## 5. すり抜けの検討

| 道 | 扱い |
|---|---|
| 別の道具で同じ欄を書く (`create_task_from_template`・`duplicate_task`・`send_to_asana` の欄・`update_project_custom_fields`・`resolve_outbox` の `keep_local`) | どれも別の道具。許さなければ出さず、呼べば 4.1 で断る |
| `create_task` | 欄の引数を持たない。道具ごとの許可だけ |
| `update_task` に許していない引数を混ぜる | 1 つでもあれば全部断る (3.2) |
| まとめて書く道具 | 1 回で多くを書く道具は `update_task` 以外も道具ごとの許可なので、許したら全部書ける (文書に書く) |
| `dry_run`・`confirm` | 許可の確かめは、`dry_run`・`confirm` より前。許していない引数・欄の `dry_run` も断る。札は許可を広げない |
| `add_missing_options` | 欄の定義を変えるので、別に書いたときだけ (2.3) |
| 手元のタスク (`desk:`) | 同じ引数と欄の確かめを通す。手元の道具 (`copy_to_local`・`add_local_comment` など) も書き込みの道具として、許さなければ出さない |
| GitHub の Item (`gh:`) | `gh:` を付けて書いた欄だけ (2.1)。`app.GitHubFields` の中で、解決の後・積む前に確かめる (3.3) |
| 欄のエイリアス (gid・部分の名前・大文字小文字) | 解決した欄で比べる (3.3) |
| 引数のエイリアス (キーの大文字小文字・重なったキー) | デコードした値で比べる (3.2)。重なったキーは、値がマップの引数 (`custom_fields` と `CUSTOM_FIELDS` など) なら足し合わされ、ほかは最後が効く。どちらでも確かめと書き込みが同じデコードした値を見る |
| 道具の名前のエイリアス | MCP の道具の名前は完全一致。別名の道具は無い |
| `sync` | outbox を送るだけで、中身は選べない (3.4) |
| `out` (`--out-dir`) | asagao の外のファイルを書くだけで、Asana とキャッシュは変えない。今の `--read-only` と同じく対象外 |
| エージェントが起動の引数を変える | MCP の道具からは変えられない。登録 (`.mcp.json`) をエージェントが書き換えられる所に置くと変えられるので、`-s user` で登録するよう文書に書く (確認札の必須と同じ) |
| CLI・`asagao api` を動かす | この仕組みの外 (7 章)。コンテナには MCP だけを渡し、asagao のコマンドとトークンを渡さないよう文書に書く |

## 6. `--read-only` との関係

- 一緒には使えない (2.4)。`--read-only` は「何も書かない」をはっきり言う形として残す。
- `--read-only` だけが持つ効き目 (`sync` を取り込むだけにする、プロンプトを「提案だけ」にする、確認札の段落を出さない) は、`--allow-write` には付けない。`--allow-write` は「書き込みのある」サーバー。
- `--allow-write` を付けなければ、今と同じく全部許可。

## 7. CLI (`cli:agent`) には入れない

入れない。理由:

- CLI の許可は、呼ぶ側が毎回の引数で決める。エージェントが自分で付ける引数は、エージェントを縛らない。
- 設定ファイルで決める形 (`[write] allow`) にしても、CLI を動かせるエージェントは利用者のホームと同じ権限で動くので、設定を書き換えられる。`cli:agent` の見分けも環境変数 (`CLAUDECODE` など) で、外せる。
- 確認札の必須 (`[write] require_confirm`) を CLI に効かせたのは「うっかりを止める手すり」だから。#188 は「コンテナのエージェントに渡す範囲を決める」ことが目的で、それが成り立つのは、エージェントが asagao のプロセスの起動の引数に触れない MCP だけ。
- 代わりに文書に、絞りたいエージェントには MCP だけを渡し、asagao のコマンド・トークン・データのフォルダを渡さないことを書く。

## 8. タスクの範囲は入れない

Issue の案にある「タスクの範囲」(例: 決まったプロジェクトのタスクにだけ書ける) は、この変更に入れない。理由:

- いま困っているのは、削除やプロジェクトの作成まで呼べること。道具と欄を絞れば、それは止まる。
- 範囲を守るには、呼ぶたびに対象のタスクがどのプロジェクトにあるかを確かめる必要がある。キャッシュの古さ (Asana で移された直後)、複数のプロジェクトにあるタスク、プロジェクトに直に無いサブタスク、手元のタスクと GitHub の Item、`move_task`・`add_projects` で範囲の外へ出す道があり、それぞれに決まりが要る。設計とテストが今の倍ほどに膨らむ。
- 2.1 の形は、あとで範囲を足しても壊れない (例: 別の引数 `--allow-write-project` を足す)。要るとなったら別の Issue にする。

## 9. 利用者に決めてもらう点

1. **タスクの範囲を、いま入れるか** — (A) 入れない (おすすめ、8 章)。(B) プロジェクトの範囲も入れる。
2. **`custom_fields=PR` が追記も許すか** — (A) 別々に許す (おすすめ。追記だけ許せば上書き・消去はできない)。(B) `custom_fields` を許せば `append_custom_fields` も許す (書くのが 1 行減る)。
3. **GitHub の Item の欄** — (A) `gh:` を付けたときだけ許す (おすすめ、2.1)。(B) 欄の名前が Asana・手元・GitHub のどれにも効く (書くのは短いが、「Status」で GitHub の Item まで書ける)。
4. **出していない道具を呼ばれたとき** — (A) 道具の一覧から外し、呼ばれたら理由を返して断る (おすすめ。エージェントが要らない道具を試さない)。(B) 一覧に残して、呼ばれたら断る (何が断られるかが見える)。

## 10. 書き込みの記録 (#190) との関係

- 断った呼び出しは、今の「断ったときを記録する」の決まりのまま `refused` の行にする (Asana・GitHub に書く道具 `remoteWriteTools` で、`dry_run` でなく、手元だけでないもの)。理由のコードに `not_allowed` を足し、`reason.message` は 4 章の英語の文。
- 3.2・3.3 の断りは道具の処理の中なので、今の `auditDone` がそのまま行を書く。3.1 の断りはミドルウェアで返すので、ミドルウェアから `refused` を呼ぶ (`auditCall` と同じ「誰が・どの道具」を付ける)。そのとき `*WriteNotAllowedError` を `err` として渡す (結果だけを渡すと `resultError` の文字列から理由を決めるので、`other` になってしまう)。
- `dry_run` の断りと手元だけの断りは、今の決まりどおり書かない。

## 11. テスト

- `allow_test.go`: `ParseAllowWrite` の表 (2.4 の各エラー、和、`StringArray` のカンマ)。`writeTools` と登録の突き合わせ (3.1)。
- 道具: 許していない道具が `tools/list` に無い。名前で呼ぶと 4.1 の文で、何も積まない (outbox の数が変わらない)。許した道具は今のとおり動く。
- `update_task`: 許していない引数で断る (単独・許した引数と混ぜる・`dry_run`・`confirm`・`null`・大文字のキー `"Name"`)。`append_separator`・`add_missing_options` の扱い。
- 欄: 名前・gid・大文字小文字の違う名前で許す。許していない欄を gid・別の名前で渡すと断る。Asana・手元・GitHub の 3 つの道と、`dry_run`・`confirm`・札なしの 3 つの形。`"custom_fields"` と `"CUSTOM_FIELDS"` を両方渡す。
- GitHub: `custom_fields=Status` だけでは Item の「Status」を断り、`gh:Status` で許す。許していない Item の欄を id で渡すと断られ、outbox も 1 時間の上限の回数も減らない。
- 記録: `refused`・`not_allowed` の行が 1 行 (ミドルウェアと処理の中の両方)。`dry_run` では書かない。
- instructions と `update_task` の説明に許可が出る。付けないときは出ない。
- CLI: `--read-only` と一緒で止まる。`--help` に書く。

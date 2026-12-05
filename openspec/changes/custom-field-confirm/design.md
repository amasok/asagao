# 設計: カスタムフィールドの変更を前後で確かめ、テキストに追記する

## 言葉

- **変更**: 1 つのタスクの 1 つのカスタムフィールドを、設定する (`set`) か、追記する (`append`) こと。
- **前**: 変更する前の、手元の値 (キャッシュ。未送信の変更があればそれを含む)。手元だけのタスク (`desk:`) なら、その手元の値。
- **後**: 変更した後の値。追記なら、前に区切りと足す文字列をつないだもの。
- **確認札** (`confirm`): `dry_run` が返す短い文字列。同じ変更で、前と後が同じなら同じ札になる。

## 0. ねらいと方針

1. 「確かめた前のままなら書く」を、書くとき (手元) と送るとき (Asana) の 2 か所で守る。手元はストアの書き込みのトランザクションで前を比べ、Asana は今も送る直前に読んでいる (`pushCustomField`) ので、そこで比べる。読み直すための要求を増やさない。
2. 前が変わっていたら、送らずに捨てて記録する。利用者に選ばせない (CLAUDE.md「ユーザーに判断を押し付けない」)。エージェントには、その場 (オンライン) か次の同期で分かる。
3. 追記は、送る直前の Asana の値に足す。読んでから送るまでの変更を消さない。
4. 確認札は任意にする。札なしの書き込みは今のまま (送るときは今の競合の決まり)。
5. 札はストアやメモリに持たない (前・後・タスク・アカウントのハッシュ)。CLI のように、確かめる呼び出しと書く呼び出しが別のプロセスでも使える。

## 1. 入り口ごとの形

| | MCP `update_task` | CLI `task field` | TUI 詳細 |
|---|---|---|---|
| 設定 | `custom_fields` (今のまま) | `<gid> <項目> <値>` (今のまま) | 項目で enter (今のまま) |
| 追記 | `append_custom_fields` | `--append <文字列>` | テキストの項目で `+` |
| 前後を見る | `dry_run: true` | `--dry-run` | 入力欄に今の値を出す。保存後に「前 → 後」 |
| 確かめたまま書く | `confirm` | `--confirm <札>` | (人が画面で前を見ている。7 章の 3) |

## 2. MCP

### 2.1 引数

```
update_task {
  gid, custom_fields?, append_custom_fields?, add_missing_options?,
  dry_run?: bool,      // 何も書かず、changes と confirm を返す
  confirm?: string     // dry_run が返した札
}
```

- `append_custom_fields`: `{項目の名前か gid: 足す文字列}`。テキストの項目だけ。
- `custom_fields` と `append_custom_fields` に同じ項目があれば断る。
- `dry_run` と `confirm` は、項目の変更 (`custom_fields`・`append_custom_fields`・`add_missing_options`) だけの呼び出しで使える。ほかの引数 (`name`・`completed` など) があれば断る (「dry_run と confirm は custom_fields と append_custom_fields だけに使えます。ほかの変更は別に呼んでください」)。
- `dry_run` と `confirm` を一緒に渡せば断る。
- GitHub の Item (`gh:`) に `dry_run`・`confirm`・`append_custom_fields` を渡せば断る (やらないこと)。

### 2.2 dry_run の返事

何も書かない。Asana にも要求を出さない (前はキャッシュの値)。

```json
{
  "task_gid": "1209000000000031",
  "dry_run": {
    "changes": [
      {"field": "PR", "field_gid": "1209000000000101", "type": "text", "op": "append",
       "before": "https://github.com/o/r/pull/1",
       "after": "https://github.com/o/r/pull/1 https://github.com/o/r/pull/2"},
      {"field": "優先度", "field_gid": "1209000000000102", "type": "enum", "op": "set",
       "before": "中", "after": "高"},
      {"field": "見積もり", "field_gid": "1209000000000103", "type": "number", "op": "set",
       "before": "3", "after": "3", "unchanged": true}
    ]
  },
  "confirm": "k3v9q2m8x7d4r1t6y0wb",
  "note": "dry run: nothing was written. Show the user each field's before and after, then call update_task again with the same arguments and this confirm (it goes through only while before and after are still these)"
}
```

- `before`・`after` は表示の文字列 (選択肢の名前、人の名前、日付は YYYY-MM-DD)。空は `""`。キャッシュから読むので termsafe を通っている。
- `unchanged: true`: 後が前と同じ (同じ値の設定、すでにある文字列の追記)。書いても何も積まない。全部が `unchanged` なら `confirm` を返さず、note で「変える項目がありません」と言う。
- 項目に未送信の変更があるとき (オフラインや競合)、その項目に `unsent: true` を付け、`confirm` を返さない。note で「未送信の変更があります。sync してから dry_run をやり直してください」と言う。前が Asana にまだ無い値なので、確かめても送るときに比べられないため。
- 選択肢を足す (`add_missing_options`) とき、`after` は足す名前、`new_option: true` を付ける。

### 2.3 confirm 付きの呼び出し

1. dry_run と同じに変更を組み立て、札を計算する。渡された札と違えば断る (`ErrFieldConfirm`:「前か後が確かめたときと違います (誰かが変えたか、引数が違います)。dry_run からやり直してください」)。何も書かない。
2. ストアに、項目ごとの前を添えて書く (`expect`)。ストアは書き込みのトランザクションの中で、今の手元の値が前と同じかを比べ、違えば何も書かずに `ErrFieldConfirm` で断る (1 と 2 の間に TUI などが書いた場合)。
3. 積んだ `set_custom_field` に `confirmed: true` を付ける (3 章)。
4. オンラインなら今すぐ送る (今と同じ)。送る直前に Asana の値を読み、前と違えば送らずに捨てる。返事は次のようにする。

```json
{
  "task_gid": "1209000000000031",
  "sent": false,
  "discarded": [{"id": 412, "task_gid": "1209000000000031", "kind": "set_custom_field",
                 "reason": "確かめたあとで Asana の「優先度」が「低」に変わっていたので送りませんでした"}],
  "note": "not sent: the value in Asana changed after the dry run. Call dry_run again"
}
```

- オフラインなら積むだけ (`sent: false`、今の note)。次の同期で同じく読み直し、前と違えば捨てて記録する。TUI は捨てた変更を今と同じに知らせる。
- 札の比べ方は `crypto/subtle` で、長さの違いも断る。

### 2.4 確認札の中身

```
sha256("asagao-field-confirm/1", タスクの gid, アカウントの gid (手元のタスクは空),
       項目ごと (gid の順) に: 項目の gid, op, 前 (保存の形の JSON), 後 (保存の形の JSON))
```

の先頭 20 文字 (16 進)。期限は持たない (前が変われば札も変わる)。アカウントを入れるのは、ログインし直した別のアカウントで、前の札を使わせないため。

## 3. outbox と送り方

### 3.1 payload

`set_custom_field` の payload に 2 つ足す (どちらも `omitempty`)。

```go
type SetCustomField struct {
	Field, FieldName, Type string
	Value     any    // 今と同じ: 後 (手元で計算した値)
	Display   string
	Append    []string `json:"append,omitempty"`  // 追記なら足す文字列 (畳み込みで増える。足す順)
	Confirmed bool   `json:"confirmed,omitempty"` // 確認札を付けて書いた
}
```

`Value` は今と同じく後を入れておく。新しい項目を知らない古い版が読んでも、今の決まり (base と比べて競合) で送るだけで、壊れない。

### 3.2 送る直前の判断 (`pushCustomField`)

今と同じく、送る前にタスクを読む (`s.API.Task`)。Asana の値を S、base (積んだときの前) を B、後を V とする。

| 場合 | 今 | この変更のあと |
|---|---|---|
| S = B か S = V | 送る (S = V なら済み) | 同じ |
| S ≠ B, S ≠ V, ふつう | 競合 | 同じ |
| S ≠ B, S ≠ V, `confirmed` | — | 送らずに捨て、理由を記録。キャッシュは Asana の値に戻す |
| S ≠ B, 追記で `confirmed` でない | — | S に足し直して送る (S にすでに足す文字列があれば、送らずに済みにする) |

- 追記の足し直しと `confirmed` は、送る直前の値で決めるので、まとめて送る (batch) に入れず、1 件ずつ送る (`batchCustomField` が `false` を返す)。
- 取れなかった欄 (Partial) は今と同じく比べずに送る。`confirmed` のときは比べられないので送らずに待つ (次の同期で読み直す)。

### 3.3 畳み込み

今の決まり (同じ項目の pending の操作に合わせる、base は最初の 1 回) に足す。

- 札なしの変更が、`confirmed` の操作に畳み込まれたら、`confirmed` を外す (後から書いた人は確かめていない)。
- 追記が、未送信の追記に畳み込まれたら、足す文字列を列の後ろに足す (`Append = [a1, a2]`)。足し直すときは 1 つずつ 4 章の決まりで足す。
- 追記が、未送信の設定に畳み込まれたら、設定にする (`Append` を外す、後は手元で計算した値)。
- 設定が、未送信の追記に畳み込まれたら、設定にする。
- 確認札付きの変更は、2.2 のとおり未送信の変更がある項目には書けないので、畳み込まれる側にしかならない。

## 4. 追記の決まり

- テキストの項目だけ。ほかの種類は「追記できるのはテキストの項目だけです」で断る。
- 足す文字列は、前後の空白を取り、空なら断る。1 KiB まで、制御文字 (改行・タブを含む) は断る (エージェントからの入力)。
- 前が空なら、後は足す文字列だけ。前があれば `前 + 区切り + 足す文字列`。区切りは半角空白 (7 章の 2)。
- 前に、足す文字列が区切りで区切られた形ですでにあれば (前と同じ、`a + 区切り` で始まる、`区切り + a` で終わる、`区切り + a + 区切り` を含む)、何もしない (`unchanged`)。エージェントが同じ URL を 2 度足さない。足す文字列が空白を含んでも、まるごとで比べる。
- 手元だけのタスク (`desk:`) の手元の値にも追記できる (送らない)。

## 5. CLI

```
$ asagao task field 1209000000000031 PR --append https://github.com/o/r/pull/2 --dry-run
--dry-run: 次の変更をするところでした
  PR (テキスト) に追記
    前: https://github.com/o/r/pull/1
    後: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
  確認札: k3v9q2m8x7d4r1t6y0wb
  前が変わっていないときだけ書くには、同じ引数に --confirm k3v9q2m8x7d4r1t6y0wb を付けて実行します

$ asagao task field 1209000000000031 PR --append https://github.com/o/r/pull/2 --confirm k3v9q2m8x7d4r1t6y0wb
「PR」に追記しました: https://github.com/o/r/pull/1 https://github.com/o/r/pull/2

$ asagao task field 1209000000000031 優先度 高 --confirm k3v9q2m8x7d4r1t6y0wb
エラー: 前か後が確かめたときと違います (誰かが変えたか、引数が違います)。--dry-run からやり直してください
```

- `--append` は値の引数・`--clear`・`--add-option` と一緒に使えない。
- `--dry-run` は今の写しの上の実行 (write-flow の仕様) のまま、項目の変更のときだけ、前・後・確認札を足して出す。`--json` では `dry_run: true`・`planned` に加えて `changes` と `confirm` を出す (2.2 と同じ形)。
- `--confirm` は `--dry-run` と一緒に使えない。送れなかったとき (2.3 の 4) は、今の CLI の知らせ方 (送れなかった・積んだ) に、捨てた理由を出し、終了コードを 1 にする。

## 6. TUI

詳細の項目の行で `+` を押すと、テキストの項目なら追記の入力欄を開く (ほかの種類なら「追記できるのはテキストの項目だけです」)。

```
┌ 詳細 ─────────────────────────────────────────────┐
│ API の口を決める                                    │
│ 優先度     高                                       │
│ > PR       https://github.com/o/r/pull/1            │
│ 見積もり   3                                        │
├─────────────────────────────────────────────────────┤
│ 今: https://github.com/o/r/pull/1                   │
│ PR に追記: https://github.com/o/r/pull/2█            │
└─────────────────────────────────────────────────────┘
 enter 追記  esc やめる
```

保存したら、状態の行に前と後を出す (設定も追記も)。

```
「PR」: https://github.com/o/r/pull/1 → https://github.com/o/r/pull/1 https://github.com/o/r/pull/2
```

- 前・後が長いときは、それぞれ 40 文字で切って「…」を付ける。
- TUI の書き込みは確認札を使わない (人が画面で前を見て決めている)。送るときは今の決まり (競合なら利用者が選ぶ)。追記は 3.2 のとおり足し直す。
- `+` は詳細の項目の行でだけ効く (一覧の「すべて開く」の `+` とは場面が違う)。ヘルプとキーの一覧に足す。

## 7. 決めること

1. **確認札を必ず要るようにするか**: おすすめは「任意 (今のまま書ける)」。エージェントが 1 項目を変えるたびに 2 回呼ぶことになるため。人が確かめたいときは、MCP の instructions と docs/agents.md で「利用者が確かめたいと言ったら dry_run を見せてから confirm で書く」と案内する。必ず要るようにしたくなったら、あとで設定 (`[mcp] field_confirm`) を足す。
2. **追記の区切り**: おすすめは「半角空白」。Asana のテキストの項目は 1 行で見せるので、改行は見えにくい。ほかの案は「`, `」「改行」。
3. **TUI でも「前が変わっていたら送らない」にするか**: おすすめは「しない (今の競合のまま)」。人がいるので、競合なら手元と Asana のどちらを残すかを選べるほうがよい。
4. **dry_run の前を Asana から読み直すか**: おすすめは「読まない (キャッシュ)」。読み直しは書くとき (送る直前) にするので、守りは変わらない。キャッシュが古ければ、書くときに捨てられ、もう一度 dry_run すれば新しい前が見える。

## 8. テスト

- app: 札が前・後・タスク・アカウント・op で変わり、同じなら同じ。全部 `unchanged` なら札がない。未送信の変更がある項目で札がない。
- store: `expect` が今の値と違えば何も書かずに断る (同じトランザクション)。
- sync: 3.2 の表の各行 (偽 Asana)。`confirmed` で S ≠ B なら PUT が届かず、捨てた変更に理由が残り、キャッシュが Asana の値。追記で S ≠ B なら S に足した値が PUT される。S に同じ文字列があれば PUT が届かない。Partial で `confirmed` なら送らずに残る。batch に入らない。
- 畳み込み: 3.3 の各行。
- MCP: dry_run で outbox もキャッシュも変わらない。札なし・札違い・ほかの引数と一緒・`dry_run` と `confirm` の両方・`gh:` を断る。札付きでオンラインなら送れ、間に偽 Asana の値を変えると `sent: false` と `discarded`。
- CLI: `--append`・`--dry-run` の出力 (文字と `--json`)・`--confirm` の成功と失敗 (終了コード)。
- TUI: `+` で追記の入力欄、テキスト以外は断る、保存後の「前 → 後」。
- 攻撃: 1 KiB を超える・制御文字を含む追記を断る。札の長さ違い・空の札を断る。

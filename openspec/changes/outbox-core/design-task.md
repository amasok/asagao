# 設計: タスクの編集とまとめ書き (段 6a・6b)

## 1. 今の形

タスクの編集は「欄」(`Tasks.UpdateHere` → `store.UpdateTaskLocal`) と「関係とカスタムフィールド」(`Relations.Apply` → タグ・フィールド・依存・フォロワー・プロジェクトを 1 つずつ) に分かれ、それぞれが別のトランザクション。組み合わせているのは次の所。

| 場所 | 組み合わせ |
|---|---|
| `mcpserver/tasks.go` `updateTask` (785・789 行) | `UpdateHere` → `Relations.Apply` |
| `mcpserver/tasks.go` `updateDeskTask` (641・645 行) | 同じ (ローカルだけのタスク) |
| `app/batch.go` `Batch.write` の update (513・518 行) | 同じ |
| `cli/write.go` のタグ・フォロワー・プロジェクト・依存 (285・346・363・529 行)、`app/fieldchange.go` `WriteFields` (337 行) | `Relations.Apply` だけ |
| `tui/edit.go`・`bulk.go`・`deps.go`・`writewindow.go`、`cli/write.go` のほか | `UpdateHere` だけ |

途中で断られると前の分が残る。承認待ちに積むときは、半分だけの承認依頼になりうる。

## 2. 直したあとの形 (段 6a)

`internal/app/task_edit.go` (新規):

```go
type TaskEdit struct { // 解決済み (名前はもう gid)
	Update    TaskUpdate
	Relations RelationEdit
	Fields    []FieldValue
}

// Edit は e の全部を書くか、何も書かない。r は関係とフィールドの書き手で、確認札が必須の設定を持つ。
func (t *Tasks) Edit(ctx context.Context, r *Relations, gid string, e TaskEdit) (WriteResult, error)
```

`internal/store/task_edit.go` (新規):

```go
// EditTaskLocal は e の全部を 1 つのトランザクションで書く。1 つでも断られたら何も書かない。
func (s *Store) EditTaskLocal(ctx context.Context, gid string, e readmodel.TaskEdit, now time.Time) error
```

- 書く順番は今と同じ: 欄 → タグ → カスタムフィールド → 依存 → フォロワー → プロジェクト。outbox の id の順が送る順になるため。
- `readmodel.TaskEdit` は store に渡す形 (欄の変更の `map`、タグ、`FieldWrite`、依存、フォロワー、プロジェクト)。「選択肢を作り、その gid を値にする」のは、もう選択肢の名前 (`NewOptions`) を受ける `SetCustomFieldsLocal` の側に寄せ、`app/fields.go` の `setFieldValue` は使わない。
- 欄だけ・関係だけの呼び出し (上の表の下 2 行) は、名前を残して中身を `EditTaskLocal` にする。`Relations.Apply` も 1 トランザクションになる。`Relations.SetTag` など 1 つだけ書くものは変えない。

`Local` の関数は、トランザクションを受ける関数と、それを包む今の関数に分ける。

| 今の関数 | 取り出す関数 |
|---|---|
| `UpdateTaskLocal` | `updateTaskLocal` (もうある) |
| `SetCustomFieldLocal`・`SetCustomFieldsLocal`・`AddEnumOptionLocal` | `setCustomFieldTx`・`addEnumOptionTx` (もうある) と、追記の分 |
| `AddTagLocal`・`RemoveTagLocal`・`ApplyTagEdit` | `addTagTx`・`removeTagTx`・`applyTagEditTx` (4a の `applyTagTx` を使う) |
| `queueRelation`・`SetFollowerLocal`・`SetProjectLocal` | `queueRelationTx`・`setFollowerTx`・`setProjectTx` |
| `SetDependencyLocal` | `setDependencyTx` |

**注意**: `SetFollowerLocal`・`SetProjectLocal` と `FirstSection` は `s.db` で名前やセクションを読む。トランザクションの中で `s.db` を使うと、同じ編集で書いた分が見えない。取り出した関数は全部 `tx` で読む。`EditTaskLocal` の全部の枝を、接続を 1 本にした store (`SetMaxOpenConns(1)`) で、期限付きの ctx で通す (中で `s.db` を使うと、接続が空かずに失敗する)。

### 役割の分け方

- 入り口に残すもの: `--allow-write` の確かめ、確認札 (dry-run) の流れ、`*FieldError` を引数の名前に直すこと、出力、送信 (ADR 0008)。
- `Tasks.Edit` に入るもの: 長さの上限 (`checkUpdateLens`)、書けない置き場所の拒否、説明の変換、確認札が必須のときの拒否、store への 1 回の呼び出し。全部の確かめを、書く前に行う。
- 確認札の必須は今 `Relations` が持つ (`Guarded`)。`Edit` は `r.required` をそのまま見る。フィールドがあるのに `r` が無ければエラー。`Tasks` に同じ設定を持たせると渡し忘れる場所が増えるので、持たせない。まとめ書きは自分の札を確かめたあとなので、今と同じく `Guarded` でない `Relations` を渡す。
- ローカルだけのタスク (desk) は outbox を通らない。`Tasks.Edit` は desk なら、今の MCP と同じく、先に `Desk.CheckFields` でフィールドの値を全部確かめてから、`updateOnDesk` → `Desk.SetFields` を順に呼ぶ。1 つのトランザクションには**しない** (送信にも承認にも関わらない)。
- MCP のローカルのプロジェクトへの結び付け (`writeLinks`) は、今と同じく先に別に書く。ここで断られたら残りは書かない。

### 変わる動き

**変える**: 途中で断られたら何も残さない。テスト: 欄とタグは正しく、最後のプロジェクトだけ断られる編集で、キャッシュ・outbox・承認の全部の表が元のまま。MCP・まとめ書き・CLI のそれぞれで。まとめ書きは断られた 1 件の中だけが戻り、前の件は残る (承認待ちのときは、今と同じく全体を取り下げる)。

積まれる行、`--json`、エラーの文 (タグの `add tag "…":` の頭も) は変えない。承認の要約と指紋、監査の行は、今は書き込みごと、あとは編集ごとに 1 回書かれる。中身は同じ。

## 3. まとめ書きの 1 件の型 (段 6b)

`app/batch.go` の `batchStep` は 6 つの欄 (`create`・`update`・`cf`・`move`・`parent`・`comment`) のどれかを使う形で、`Batch.write` の `switch` と `batchCheck` の関数が対になっている。

```go
// batchOp は、まとめ書きの 1 件。確かめ終わったものだけが作られる。
type batchOp interface {
	write(ctx context.Context, b *Batch, r refs, confirmed bool) (WriteResult, string, error)
}
var batchOps = map[string]func(c *batchCheck, s *checkedStep) (batchOp, error){ BatchCreateTask: checkCreate, … }
```

- 型は `batchCreate`・`batchUpdate`・`batchMove`・`batchSetParent`・`batchComment`。今の関数の中身をそのまま移す。`batchUpdate.write` は、`ResolveUpdateFor`・`checkedFields` のあと `Tasks.Edit` を呼ぶ。
- `refs` は `$ref` を、作った gid に直す。今は無い `$ref` が空の文字列になる (先の確かめで断っているので、起きないはず)。`refs` はエラーを返す形にし、空のまま書かない。
- 名前の一覧 `BatchOps` は、道具の説明とエラーの文に出る順番なので残し、`batchOps` と同じ集合であることをテストで見る。
- 置き場所は `app/batch_ops.go` (新規)。`batch.go` に残るのは `Run`・`refused`・札・確かめの共通部分。
- 確認札の中身は変えない。直す前に、5 種類の件を含むまとめの札の文字列を固定するテストを足す。

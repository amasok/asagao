# 設計: 承認の編集 (段 4a〜4c と 5)

## 1. 今の形

人が承認の行を直すと、store は、値を確かめる → 今の行の効き目を戻す → 新しい行の効き目を当てる → あとの行を当て直す、を行う。種類ごとの違いが、次の `switch` と一覧に分かれている。

| 場所 | 関数 |
|---|---|
| `store/approvals_edit_fields.go` | `checkEntryTx` (欄の名前の `switch`)、`reselectTx`、`entryKeys`、`presentTx`、`applyEntryTx`、`refreshEntryTx`、`refreshCreatePlaceTx`、`reapplyTaskTx` |
| `store/approvals_edit_objects.go` | `isObjectKind`、`objectKeys`、`checkObjectFieldTx`、`refreshObjectTx`、`reapplyObjectTx` |
| `store/approvals_edit_rows.go` | `rowBaseTx`、`restoreEntryTx` |
| `store/approvals_send.go` | `undoApprovalOpsTx` の当て直しの並び |
| `domain/approval/fields.go` | `kindDoc`・`optional`・`addOnly`・`RowKinds`・`notTask`・`TypeOf` |

`applyEntryTx` のタグの書き込みは、`AddTagLocal`・`RemoveTagLocal` の SQL の写し。

## 2. 種類ごとの登録 (段 4a〜4c)

`internal/store/entry_editors.go` (新規):

```go
type entryEditor struct {
	keys    func(op Op, ks []string) []string // 積み重なりを比べる鍵 (ks は比べる payload の鍵: 全部か、人が触った欄だけ)
	check   func(ctx context.Context, tx *sql.Tx, c *entryCheck, k string) error // 欄 k の値を確かめ、見せる名前を c に入れる
	base    func(ctx context.Context, tx *sql.Tx, op Op, next *Op) error // 対象が変わったときに base を取り直す (nil: そのまま)
	refresh func(ctx context.Context, tx *sql.Tx, a editedApproval, op Op, next *Op, touched []string) error // キャッシュを op から next へ
	apply   func(ctx context.Context, tx *sql.Tx, op Op) error // 積んだときと同じ効き目を当てる
}

var entryEditors = map[Kind]entryEditor{}

func registerEditor(e entryEditor, kinds ...Kind) // 2 回登録したら panic (registerUndo と同じ)
```

- 登録は、その種類の書き込みがあるファイルの `init` に書く (`tags.go`・`relations.go`・`dependencies.go`・`customfields.go`・`order.go`・`taskops.go`・`section_ops.go` など)。種類を足す人の仕事が 1 つのファイルで済む。
- 決まった形の `refresh` を 1 つ用意する: `undoers` で戻す → `base` → `apply` → `reapplyTaskTx`。関係・カスタムフィールド・移動・親はこれを使う。
- 効き目を当てる SQL は、書き込みと同じ関数を使う。`AddTagLocal`・`RemoveTagLocal` から `applyTagTx` を取り出し、`apply` もそれを呼ぶ。ほかは、もう共通の関数がある (`applyRelation`・`applyDependency`・`applyCustomFieldOp`・`reapplyMove`・`setParent`)。
- 「もうある・無い」の確かめ (`presentTx`) は、関係の `apply` の前に置いたまま。書き込みの側は「もうあれば何もしない」なので、確かめは共通にしない。
- 移行の間は、登録があればそれを、無ければ今の `switch` を使う。4c で `switch` を消し、登録が無い種類は `approval.NotEditableError` にする。
- 直せない種類でも、あとに積まれると「同じ物への変更」になるもの (`delete_section`・`delete_time_entry`) は、比べる鍵だけを `registerKeys` で登録する (4c)。

| 段 | 種類 | 消すもの |
|---|---|---|
| 4a | タグ・フォロワー・プロジェクト・依存の、追加と外し (8 つ) | `applyEntryTx`・`entryKeys`・`checkEntryTx` の、関係の枝。`presentTx` は 1 つの種類だけを見る形に |
| 4b | `update_task`・`create_task`・`set_custom_field`・`move_task`・`set_parent`・`add_comment`・`update_story` | `applyEntryTx`、`refreshEntryTx` の `switch`、`checkEntryTx` の残り |
| 4c | 状況報告・プロジェクト・概要・セクション (3 つ)・タグ・選択肢・マイタスク・時間 (2 つ)・GitHub (4 つ) | `isObjectKind`・`objectKeys`・`checkObjectFieldTx`・`refreshObjectTx`・`reapplyObjectTx` の `switch` |

`editEntryBodyTx`・`addRowsTx`・`RestoreApprovalEntries`・`replaceOpTx` の流れ (だれが直せるか、指紋、上限、届いたかもしれない行を断ること) は変えない。変わるのは、中で呼ぶ種類ごとの関数だけ。

### 当て直しの一覧

当て直す関数の並びは 2 つあり、中身が違う。1 つの表にして、どちらで使うかを列に書く。

| 当て直す関数 | 承認を捨てたあと | 行を直したあと |
|---|---|---|
| 欄・タグ・カスタムフィールド・関係・依存 | する | する |
| コメントの編集 | する | しない |
| GitHub の欄 | する | しない |
| 親 | しない | する |

「しない」の 3 つは**変えない**。承認を捨てたときの親は `dropSetParent` が、コメントと GitHub の直しは `applyEditTx` と種類の `refresh` が別に扱っている。違いが 1 つの表で見えるようにするところまでにする。

## 3. domain の一覧を 1 つに (段 4c)

`kindDoc`・`optional`・`addOnly`・`RowKinds` を、1 つの表にする。

```go
type kindSpec struct {
	doc      []string // 直せる欄 (出す順)
	optional []string // 足せる欄
	addOnly  bool     // 足せるが、外せない
	row      bool     // 人が承認に足せる行
}
var kinds = map[outbox.Kind]kindSpec{…}
```

公開の関数 (`DocFields`・`AddableFields`・`Removable`・`EditableFields`・`TypeOf`) の名前と答えは変えない。直す前に、全部の種類の答えを固定するテストを足す。`RowKinds` は並びが画面に出るので一覧のまま残し、`row` と同じ集合であることをテストで見る。

`TargetIsTask` は、`outbox.SubjectOf` が `SubjectTask` か `SubjectNewTask` のとき true にする。答えが変わる種類:

| 種類 | 今 | あと | 決め方 |
|---|---|---|---|
| `delete_section`・`delete_tag`・`mark_notification`・`add_custom_field_setting`・`remove_custom_field_setting` | true | false | **変える**。対象の gid はタスクではない。今は TUI の `+` の一覧に「タスクへの変更を足す」が出るが、store が断る (表と web には、直せる行だけを並べるので出ていない) |
| この版が知らない種類 | true | false | **変える**。何に足すか分からない行に足させない |

使う 5 か所 (`app/webedit.go`、`tui/approval_edit_pick.go`、`tui/approval_table.go` の 2 つ、`webui/edit.go`) は直さない。変わる種類で、TUI と web の足す一覧に行の種類が出ないことをテストで見る。

## 4. `editField` (段 5)

`internal/app/approvals_edit.go` の `editField` は、型 (`approval.TypeOf`) の `switch` のあとに欄の名前の `switch` が続き、どちらにも無い欄は最後の `return nil` で黙って捨てる。`TypeOf` も、知らない欄を `TypeText` にする。`rowRequests` (人が足す行) は欄を先に確かめないので、打ち間違えた欄が黙って落ちる。

`internal/app/approvals_edit_values.go` (新規):

```go
type editInput struct { op outbox.Op; field, value string }
type valueReader func(ctx context.Context, a *Approvals, es ApprovalEditStore, in editInput) (map[string]any, error)

var valueReaders = map[approval.FieldType]valueReader{ approval.TypePerson: readPerson, approval.TypeColor: readColor, … }
```

- `editField` がするのは 3 つだけ: (1) その種類が持ちうる欄 (`kinds` の `doc` にあるか) でなければ `approval.NotEditableError`、(2) 型の関数を呼ぶ、(3) 返った値を `set` に入れる。
- `TypeText`・`TypeLong`・`TypeDate`・`TypeBool` は、今は欄の名前の `switch` にある。`TypeText` は `name`・`title`、`TypeLong` は `notes`・`text`・`body` で変換が違うので、その関数の中で欄の名前で分ける。無い名前はエラー。
- **今と同じに保つこと**: 説明は今ある形 (`html_notes` か `notes`) で書く。コメント・状況報告・概要で変換が違う。GitHub の題と本文は印を取り除いてから長さを見て、印は store が付け直す。時刻は `a.now()`。
- 呼ぶ側は 3 つ: 行の編集 (`entryRequest`)、`rowRequests`、`app/outbox.go` の `Replace`。`rowRequests` は payload の空の行を渡すので、(1) は payload を見る `DocFields` では判定できない (正しい欄まで断る)。domain に `approval.HasField(kind, field)` を足し、`allowedKey` と同じ一覧で見る。

**変える**のは、`rowRequests` に知らない欄を渡したときだけ (黙って捨てる → エラー。何も書かない)。

テスト: `RowKinds` の全部で、要る欄は通り、その種類に無い欄は断られること。全部の `FieldType` に関数があること。全部の種類 × `DocFields` で、直す前と同じ値になる表 (直す前に足す)。

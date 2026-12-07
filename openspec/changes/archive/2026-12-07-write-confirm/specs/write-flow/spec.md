## MODIFIED Requirements

### Requirement: テキストのカスタムフィールドへの追記
TUI・CLI・MCP は、テキストのカスタムフィールドに、今の値を残して後ろに文字列を足す追記を持つ (MUST)。前が空なら後は足す文字列だけ、前があれば区切りでつなぐ。区切りは半角空白 (`space`、既定) か改行 (`newline`) を選べる (MCP の `append_separator`、CLI の `--separator`、TUI の追記の入力欄の `tab`)。前に足す文字列が、空白か改行で区切られた形ですでにあれば (前と同じ、それと空白か改行で始まる、空白か改行とそれで終わる、空白か改行で囲んだそれを含む) 区切りの選び方によらず何もしない。足す文字列は前後の空白を取り、空・1 KiB (バイト) を超える・正しくない UTF-8・制御文字 (C0・DEL・C1。改行・タブを含む)・双方向の書式文字を含むなら断る。区切りに `space`・`newline` 以外を渡す、追記なしで区切りを渡すと断る。テキスト以外の項目への追記は断る。手元だけのタスクの手元の値にも追記できる。
根拠: 実装で書く (design.md 3 章)

#### Scenario: URL を足す
- **WHEN** 「PR」が `https://github.com/o/r/pull/1` のタスクに、MCP の `update_task` で `append_custom_fields: {"PR": "https://github.com/o/r/pull/2"}` を渡す
- **THEN** 「PR」は `https://github.com/o/r/pull/1 https://github.com/o/r/pull/2` になる

#### Scenario: 改行で区切って足す
- **WHEN** 「PR」が `https://github.com/o/r/pull/1` のタスクに、`append_custom_fields: {"PR": "https://github.com/o/r/pull/2"}, append_separator: "newline"` を渡す
- **THEN** 「PR」は `https://github.com/o/r/pull/1\nhttps://github.com/o/r/pull/2` になる

#### Scenario: 同じものを 2 度足す
- **WHEN** 同じ URL をもう一度追記する
- **THEN** 値は変わらず、outbox に何も積まない

#### Scenario: 改行で並んだ値に空白区切りで同じものを足す
- **WHEN** 「PR」が `A\nB` のタスクに、空白区切りで `B` を追記する
- **THEN** 値は変わらず、outbox に何も積まない

#### Scenario: テキスト以外への追記
- **WHEN** CLI で `asagao task field <gid> 優先度 --append 高` を実行する
- **THEN** 「追記できるのはテキストの項目だけです」で断り、何も変えない

#### Scenario: 制御文字を含む追記
- **WHEN** MCP で、改行を含む文字列を `append_custom_fields` に渡す
- **THEN** 断り、キャッシュも outbox も変えない

## ADDED Requirements

### Requirement: コメントを書く前に送る中身を確かめる
MCP の `add_comment`・`update_comment`・`delete_comment` は `dry_run: true` のとき、何も書かず、Asana に要求を出さずに、op (`add`・`edit`・`delete`)・対象のタスクの gid と名前とプロジェクト・送る本文 (Asana の書式に変えたあとの `html_text` と `text`)・`html_text` の中のリンクの一覧 (見える文字と `href`、Asana へのリンクには `asana: true`)・メンションの一覧 (gid と名前)・書き直しと削除なら今の本文・確認札 (`confirm`) を返す (MUST)。scheme が `http`・`https`・`mailto` 以外のリンクには `unsafe_scheme: true` を付ける。手元だけのタスク・コメントにも使え、返事に `local_only: true` を付ける。
根拠: 実装で書く (design.md 2.1・2.2・2.4)

#### Scenario: 追加の前に見る
- **WHEN** `add_comment` を `text: "直しました: [PR #2](https://github.com/o/r/pull/2)", dry_run: true` で呼ぶ
- **THEN** `comment_dry_run` にタスク名・`html_text`・`links: [{"text": "PR #2", "href": "https://github.com/o/r/pull/2"}]` と `confirm` が返り、キャッシュと outbox は変わらず、偽 Asana に要求が届かない

#### Scenario: 危ない scheme とメンション
- **WHEN** `add_comment` を `text: "[x](javascript:alert(1)) [佐藤](asana:user:1201)", dry_run: true` で呼ぶ
- **THEN** `links` に `unsafe_scheme: true` の 1 件、`mentions` に `1201` と名前が出る

#### Scenario: 見える文字と行き先が違うリンク
- **WHEN** `add_comment` を `text: "[公式](https://evil.example)", dry_run: true` で呼ぶ
- **THEN** `links` に `{"text": "公式", "href": "https://evil.example"}` が出る

### Requirement: コメントは確かめた中身のときだけ札で書く
`add_comment`・`update_comment`・`delete_comment` に `confirm` を付けて同じ引数で呼ぶと、asagao は中身を組み立て直して札が一定時間の比較で同じときだけ書き、書き直しと削除は今の本文が、追加はそのタスクの自分のコメントの数と最後の gid が、確かめたときのままかを書き込みのトランザクションの中で比べ、違えば何も書かずに断る (MUST)。このため追加の札は 1 回だけ効く。札は、op・タスク・コメント・アカウント・今の本文・送る `html_text` (追加なら自分のコメントの数と最後の gid も) のハッシュで、期限を持たない。`dry_run` と `confirm` を一緒に渡す、空の `confirm` を渡すと断る。札は人が確かめた証ではないことを説明に書く。
根拠: 実装で書く (design.md 2.3)

#### Scenario: 札を付けて書く
- **WHEN** `dry_run` の札を付けて、同じ引数で `add_comment` を呼ぶ
- **THEN** コメントを書いて送る

#### Scenario: 同じ札で 2 回足す
- **WHEN** 札を付けて `add_comment` を呼んで書けたあと、同じ引数と札でもう一度呼ぶ
- **THEN** 2 回目は断り、コメントは 1 件だけ

#### Scenario: 本文を変えて札を使い回す
- **WHEN** `dry_run` のあと `text` を変えて、前の札で `add_comment` を呼ぶ
- **THEN** 断り、何も書かない

#### Scenario: 間に同期がコメントを変えた
- **WHEN** `update_comment` を `dry_run` したあと、同期で同じコメントの本文が変わり、前の札で `update_comment` を呼ぶ
- **THEN** 断り、コメントは同期の本文のまま、outbox に何も積まない

### Requirement: CLI のコメントの確認札
CLI の `comment add`・`comment edit`・`comment delete` の `--dry-run` は、今の写しの上の実行に加えて、MCP の `dry_run` と同じ中身 (タスク・送る本文・リンク・今の本文) と確認札を出す (MUST)。`--json` では MCP と同じ鍵 (`comment_dry_run`・`confirm`) で出す。`--confirm <札>` を付けると、MCP の `confirm` と同じ決まりで書く。渡したのに空の `--confirm` は断る。`comment delete` は今どおり `--yes` も要る。札は MCP と CLI で同じものになる。
根拠: 実装で書く (design.md 2.5)

#### Scenario: CLI でコメントの前を見る
- **WHEN** `asagao comment add <gid> "直しました" --dry-run` を実行する
- **THEN** タスク名・送る本文・確認札を出し、ストアと outbox は変わらない

#### Scenario: CLI で札を付けて書き直す
- **WHEN** `asagao comment edit <comment-gid> "直しました" --confirm <札>` を、`--dry-run` と同じ引数で実行する
- **THEN** 書き直して送る

### Requirement: 確認札を必須にする
設定 `[write] require_confirm = true` があるとき、CLI と MCP は、`asagao mcp --require-confirm` で起動した MCP サーバーは設定によらず、確認札のない次の書き込みを、何も書かず何も積まずに断る (MUST): Asana のタスクの `custom_fields`・`append_custom_fields` の変更 (MCP の `update_task`、CLI の `task field`)、Asana のタスクへのコメントの追加と、Asana のコメントの書き直し・削除 (MCP の 3 つの道具、CLI の `comment` の 3 つ)。断りの文は、設定の名前と、`dry_run` から始めて同じ引数と札で呼び直すことを言う。`update_task` で項目とほかの引数を一緒に渡したときは、ほかの引数も書かない。`dry_run` と CLI の `--dry-run` は必須でも使える。
根拠: 実装で書く (design-require-confirm.md 4.1-4.3)

#### Scenario: 札なしのコメント
- **WHEN** `asagao mcp --require-confirm` のサーバーで、`add_comment` を `confirm` なしで呼ぶ
- **THEN** 「call with dry_run: true first」を含む文で断り、何も書かない

#### Scenario: 項目と名前を一緒に
- **WHEN** 必須のとき、`update_task` を `name` と `custom_fields` で、`confirm` なしで呼ぶ
- **THEN** 断り、名前も変えない

#### Scenario: 名前だけ
- **WHEN** 必須のとき、`update_task` を `name` だけで呼ぶ
- **THEN** 今どおり書く

### Requirement: 必須の札の対象と限り
確認札の必須は、CLI では書き手 (`cli`・`cli:agent`) によらず効き、環境変数では有効にしない (MUST)。手元だけのタスク・コメント、GitHub の Item の項目、TUI は対象にしない。設定が読めなければ必須として扱う。札は承認の証ではなく、必須にしても利用者に見せたかは asagao には分からないこと、環境変数 (`XDG_CONFIG_HOME`・`HOME`) で設定を外せること、対象の一覧とそれ以外は対象外であることを、説明と文書に書く。
根拠: 実装で書く (design-require-confirm.md 4.2・4.5)

#### Scenario: CLI で人が書く
- **WHEN** 設定 `[write] require_confirm = true` で、書き手が `cli` のまま `asagao task field <gid> PR --append URL` を実行する
- **THEN** `[write] require_confirm` を含む文で断り、何も変えない

#### Scenario: 必須でも CLI の dry-run
- **WHEN** 設定 `[write] require_confirm = true` で `asagao comment add <gid> "x" --dry-run` を実行する
- **THEN** 断らずに中身と札を出し、何も変えない

#### Scenario: 手元だけのタスク
- **WHEN** 必須のとき、`add_comment` を `desk:` のタスクに `confirm` なしで呼ぶ
- **THEN** 今どおり手元に書く

## ADDED Requirements

### Requirement: 選んでいるタスクの URL・リンク・gid をコピーする
TUI は直接押す `y` (space メニューでは `:`、`[keys]` の操作名 `copy_link`) で、`o` と同じ対象のタスク (サイドバーにフォーカスがありプロジェクトを選んでいるときはそのプロジェクト) について、URL・Markdown のリンク `[名前](URL)`・gid の 3 つから選ぶメニューを出さなければならない (MUST)。選んだ中身は、端末の OSC 52 と OS のコマンド (pbcopy・wl-copy・xclip・xsel のうち見つかったもの) の両方で送る。URL の無いもの (ローカルのタスク・プロジェクト、GitHub の下書きの Item) は URL と Markdown を選べない行として理由とともに出し、gid は選べる。確認・承認などの画面が開いているときの `y` は、その画面のものとして扱う。
根拠: 実装で書く (design.md 1〜3 章)

#### Scenario: Asana のタスクの URL をコピーする
- **WHEN** 一覧で Asana のタスクを選んで `y`、続けて `u` を押す
- **THEN** タスクの `permalink_url` が OSC 52 と OS のコマンドに渡り、下の行に「コピーしました: 」と URL の先頭が出る

#### Scenario: ローカルのタスクは gid だけ
- **WHEN** ローカルのタスク (`desk:`) を選んで `y` を押す
- **THEN** URL と Markdown の行は「まだ Asana にありません」と灰色で出て選べず、カーソルは gid の行にあり、`enter` で `desk:` の gid がコピーされる

#### Scenario: 確認の画面の y はそのまま
- **WHEN** 印を付けたタスクをまとめて変える確認が出ているときに `y` を押す
- **THEN** 確認が「はい」として進み、コピーのメニューは開かない

#### Scenario: OS のコマンドが無い
- **WHEN** OS のコマンドが 1 つも見つからない環境でタスクの gid をコピーする
- **THEN** OSC 52 だけを送り、下の行に端末に送ったことと端末によっては入らないことが出る

### Requirement: コピーする名前と URL の形を確かめる
TUI は、コピーする URL を、https で、利用者名とポートを持たず、空白・制御文字・括弧を含まず、2048 バイト以下で、ホストが Asana のものは `app.asana.com`、GitHub のものは `github.com` のときだけ使わなければならない (MUST)。満たさない URL は選べない行にする。Markdown のリンクの名前は、端末の制御文字を除き、改行などの空白を 1 つの空白にし、200 文字で切り、`\` `[` `]` `<` `>` `` ` `` `&` `*` `_` `|` `!` をバックスラッシュでエスケープする。OS のコマンドには中身を標準入力で渡し、決まった環境変数だけを渡し (トークンを渡さない)、2 秒で止める。SSH の先では OS のコマンドを動かさず、OSC 52 だけを送る。
根拠: 実装で書く (design.md 4.2・5 章)

#### Scenario: 名前の括弧と改行
- **WHEN** 名前が `見積もり [v2]` と改行と `先方` の Asana のタスクで Markdown のリンクをコピーする
- **THEN** コピーされる中身は `[見積もり \[v2\] 先方](<URL>)` で、改行も制御文字も含まない

#### Scenario: 名前に HTML や自動リンク
- **WHEN** 名前が `<a href="https://evil.example">見積もり</a>` の Asana のタスクで Markdown のリンクをコピーする
- **THEN** コピーされる中身の `<` `>` はすべて `\<` `\>` になり、貼った先で evil.example へのリンクにならない

#### Scenario: 別のホストの URL
- **WHEN** キャッシュの `permalink_url` が `javascript:` や `https://example.com/` の Asana のタスクで `y` を押す
- **THEN** URL と Markdown の行は「URL の形が正しくありません」と灰色で出て選べない

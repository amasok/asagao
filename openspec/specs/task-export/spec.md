# task-export Specification

## Purpose

タスクの一覧の行の形 (親をたどった `ancestors`、種類の絞り込み、サブタスクを平らに並べること) と、一覧をホストのファイルに書き出す振る舞いの基準。CLI の `task list --output` と、MCP の `list_tasks`・`get_task` の `out` (`asagao mcp --out-dir` で決めたフォルダの中だけ) が、自分だけが読めるファイルに入れ替えで書く。サンドボックスのエージェントが、会話を通さずにホストの書き出したファイルを読めるようにするため。Issue #163・#164・#166・#168 の変更 `export-to-file` (archive) で作った。共有の場に置くために人の名前を役割の言葉に置き換える `--redact`・`redact` は、Issue #169 の変更 `redact-names` (archive) で足した。

## Requirements

### Requirement: 行に親をたどった列を付ける
一覧・検索の行 (MCP の `list_tasks`・`search_tasks`・`get_task` の `task`、CLI の `task list`・`task search` の JSON) は、親のある Asana のタスクのとき、`ancestors` に根から直の親までの `{gid, name}` を根が先の順で持つ (MUST)。キャッシュに親がない段で止め、たどれた所までを返し、そのときは行に `ancestors_partial: true` を付ける (根まで届いたときは出さない)。直の親がキャッシュにないとき、親のない行、ローカルのタスク・GitHub の Item の行には `ancestors` を出さない。深さは 32 段までとし、同じ gid を 2 度通らない。
根拠: Issue #168 (design.md 2 章)

#### Scenario: 3 段の木
- **WHEN** マイルストーン M の下に「設計」、その下に「API」があり、「API」が一覧に出る
- **THEN** 「API」の行の `ancestors` は `[{M}, {設計}]` で、末尾の gid は `parent_gid` と同じ

#### Scenario: 途中の親がキャッシュにない
- **WHEN** 「API」の親「設計」はキャッシュにあるが、「設計」の親がキャッシュにない
- **THEN** 「API」の行の `ancestors` は `[{設計}]` で、`ancestors_partial` が `true` になる

#### Scenario: 親が輪になっている
- **WHEN** キャッシュの中で A の親が B、B の親が A になっている
- **THEN** 一覧は止まらずに返り、`ancestors` に同じ gid が 2 度出ない

### Requirement: 種類で絞る
MCP の `list_tasks` の `type` と CLI の `task list --type` は、`milestone`・`approval`・`task` (Asana の `default_task`) で行を絞る (MUST)。ほかの値は使える値を添えて断る。
根拠: Issue #166 (design.md 3 章)

#### Scenario: 使えない値
- **WHEN** `list_tasks` に `type: "section"` が渡る
- **THEN** `milestone`・`approval`・`task` を添えて断る

### Requirement: サブタスクを平らな行で足す
`include_subtasks` (CLI は `--include-subtasks`) のとき、絞り込みで選ばれた根の行のすぐ後ろに、その下のサブタスク (孫以下も) を同じ形の行として、深さ優先・Asana の並び順で足す (MUST)。サブタスクには `completion` だけが効き、担当者・種類などのほかの絞り込みは効かない。`limit` はサブタスクも含めた行の数で数え、上限で切ったら `note` に書く。`group_by` と一緒のとき、`where` が `asana` 以外のときは断る。
根拠: Issue #166 (design.md 3 章)

#### Scenario: マイルストーンとサブタスク
- **WHEN** `list_tasks` に `{"project": "試作", "type": "milestone", "include_subtasks": true}` が渡る
- **THEN** 未完了のマイルストーンと、それぞれの下の未完了のサブタスクが、担当者によらず `custom_fields`・`memberships`・`ancestors` 付きの行で返る

#### Scenario: プロジェクトで絞るとサブタスクも出る
- **WHEN** `asagao task list --project 試作 --include-subtasks --json` を動かす
- **THEN** プロジェクトのタスクの後ろに、`memberships` が空のサブタスクの行も出る

#### Scenario: 上限で切る
- **WHEN** 根の行とサブタスクが合わせて 120 件あり、`limit` が 100
- **THEN** 100 件を返し、`note` に上限で切ったことを書く

#### Scenario: group_by と一緒
- **WHEN** `list_tasks` に `include_subtasks: true` と `group_by: "section"` が渡る
- **THEN** 一緒に使えないことを伝えて断る

### Requirement: サブタスクの木の切り方と重なり
`include_subtasks` のとき、`completion` は行を出すかどうかだけに効き、木はたどり続ける (終わったサブタスクの下の未完了の孫も出す) (MUST)。根の行どうしが親子のときは、下の方を上の根の行の木の中にだけ出し、同じ gid は 1 回だけ出す (MUST)。
根拠: Issue #166 (design.md 3 章)

#### Scenario: 終わった中間のサブタスク
- **WHEN** 既定の `completion` (open) で、マイルストーンの下の終わったサブタスク S の下に、未完了の孫 G がある
- **THEN** S の行は出ず、G の行は出て、G の `ancestors` に S が入る

#### Scenario: 根の行どうしが親子
- **WHEN** `type: "milestone"` で、マイルストーン M1 と、M1 のサブタスクのマイルストーン M2 が選ばれる
- **THEN** M2 は M1 の木の中に 1 回だけ出て、根の行としては出ない

### Requirement: 自分だけが読めるファイルに入れ替えで書き出す
`asagao local export --output`・`asagao task list --output`・MCP の `out` は、同じ部品で書く (MUST)。書いたファイルは 0600 にする。書き先の名前がシンボリックリンク、またはふつうのファイルでないものなら書かずに断る。同じフォルダの一時ファイル (`O_EXCL`、0600) に書いて同期してから、`rename` で書き先の名前に入れ替え、読み手が書きかけの中身を読まないようにする。失敗したら一時ファイルを消す。前のファイルの中身には書かない (ハードリンクの先を書き換えない)。
根拠: Issue #163・#164 (design.md 4 章)

#### Scenario: 前のファイルが広い権限
- **WHEN** 書き先に 0644 のファイルがあるところへ書き出す
- **THEN** 書き出したファイルは 0600 になる

#### Scenario: 書き先がシンボリックリンク
- **WHEN** 書き先の名前が、ほかのファイルを指すシンボリックリンク
- **THEN** 書かずに断り、リンク先の中身は変わらない

#### Scenario: 書き先がハードリンク
- **WHEN** 書き先のファイルが、ほかの名前とハードリンクでつながっている
- **THEN** 書き先の名前は新しい中身になり、ほかの名前の中身は変わらない

### Requirement: task list の書き出し
`asagao task list --output <ファイル>` は、`--json` を付けたときに標準出力へ出すのと同じ JSON をそのファイルに書き、件数とパスを標準エラーに知らせる (MUST)。`--output -` は標準出力に出す。
根拠: Issue #164 (design.md 6 章)

#### Scenario: ファイルに書く
- **WHEN** `asagao task list --project 試作 --output tasks.json` を動かす
- **THEN** `tasks.json` の中身は `asagao task list --project 試作 --json` の標準出力と同じで、標準エラーに件数とパスが出る

### Requirement: 定期実行の例を文書に書く
docs/sync.md は、同期と `task list --output` を続けて動かすスクリプトと、launchd・cron で 10 分ごとに動かす例を載せる (MUST)。スクリプトは、同期できなかったときは書き出さず (ファイルの更新時刻が最後に同期できた時刻になる)、`asagao` を絶対パスで呼ぶ。別の asagao が同期中なら `sync` が何もせず 0 で終わること、トークンの保存先は画面のない所で読めるものにすること、コンテナにはファイルでなくフォルダごとマウントすることを書く。本体に定期同期の仕組みは足さない。
根拠: Issue #164 (design.md 6 章)

#### Scenario: 例を探す
- **WHEN** 利用者が docs/sync.md を読む
- **THEN** launchd の plist と cron の行の例があり、そのまま書き換えて使える

### Requirement: MCP の書き出しは決めたフォルダの中だけ
`asagao mcp --out-dir <フォルダ>` を付けて起動したときだけ、`list_tasks`・`get_task` の `out` でファイルに書ける (MUST)。`--out-dir` がなければ `out` を断る。書くたびにフォルダを開き直し、開いたフォルダが起動のときに確かめたもの (同じ dev・inode) かを確かめてから、その中にだけ書く (MUST)。
根拠: Issue #163 (design.md 5 章)

#### Scenario: フォルダが決まっていない
- **WHEN** `--out-dir` なしで起動したサーバーの `list_tasks` に `out: "a.json"` が渡る
- **THEN** 何も書かず、`asagao mcp --out-dir` で決めることを伝えて断る

#### Scenario: 起動のあとでフォルダがすり替わる
- **WHEN** 起動のあとで、`--out-dir` のフォルダがほかのフォルダを指すシンボリックリンクに替えられ、`out` が渡る
- **THEN** 何も書かずに断り、リンク先のフォルダには何も増えない

### Requirement: 書き出しのフォルダの検査
`asagao mcp --out-dir` は、フォルダの実パスが `/`・ホーム・ホームの親・asagao の設定とデータとキャッシュのフォルダ (とその下) のとき、持ち主が自分でないとき、ほかの人が書けるとき (`g+w`・`o+w`)、実パスのどこかに `.` で始まるフォルダがあるとき (ほかの道具の設定のフォルダとその中)、`~/Library` とその中のとき、中に `.git` があるときは、サーバーを起動しない (MUST)。
根拠: Issue #163 (design.md 5 章)

#### Scenario: ワークスペースの根を渡す
- **WHEN** `.git` のあるフォルダを `--out-dir` に渡して起動する
- **THEN** 書き出し専用のフォルダを作って渡すよう伝えて、起動しない

### Requirement: out の名前と上書き
`out` はファイル名だけで、`[A-Za-z0-9._-]` の 1〜100 文字、`.json` で終わり、`.` で始まらない (MUST)。`/`・`\`・`..` を含む名前と絶対パスは断り、断る文に名前を出さない。上書きしてよいのは、ふつうのファイルで持ち主が自分・0600 のものだけで、それ以外のファイルがあれば書かずに断る (MUST)。フォルダの中の `.json` が 200 個以上なら、新しい名前では書かない。
根拠: Issue #163 (design.md 5 章)

#### Scenario: フォルダの外へ出る名前
- **WHEN** `out` に `../a.json`・`/tmp/a.json`・`sub/a.json`・`.mcp.json`・`a.txt` のどれかが渡る
- **THEN** 何も書かずに断る

#### Scenario: 利用者のファイルを上書きしない
- **WHEN** `--out-dir` のフォルダに 0644 の `settings.json` があり、`out: "settings.json"` が渡る
- **THEN** 何も書かずに断り、`settings.json` の中身は変わらない

#### Scenario: 前の書き出しを書き直す
- **WHEN** 前に `out: "tasks.json"` で書いた 0600 のファイルがあり、もう一度 `out: "tasks.json"` が渡る
- **THEN** 新しい中身に入れ替わる

### Requirement: MCP の書き出しの返事と上限
`out` を付けた `list_tasks`・`get_task` は、`out` がないときに返す JSON をそのままファイルに書き、返事は件数 (`get_task` は 1)・書いたファイルの絶対パス・`note` だけにする (MUST)。`out` のときの `limit` の上限は 5,000 件とし、書く中身が 64 MiB を超えるときは書かずに断る。`--read-only` で起動していても `out` は使える。
根拠: Issue #163 (design.md 5 章)

#### Scenario: 一覧を書き出す
- **WHEN** `--out-dir /w/out` で起動したサーバーの `list_tasks` に `{"project": "試作", "out": "tasks.json"}` が渡る
- **THEN** `/w/out/tasks.json` に `{tasks, count, …}` が 0600 で書かれ、返事は `{"count": N, "path": "/w/out/tasks.json"}` で、タスクの中身を含まない

#### Scenario: 大きすぎる
- **WHEN** 書く中身が 64 MiB を超える
- **THEN** 何も書かずに断る

### Requirement: 人の名前を伏せた出力
CLI の `task list`・`search`・`task show` の `--redact` と、MCP の `list_tasks`・`search_tasks`・`get_task` の `redact` は、出力の人を表すフィールドの名前を役割の言葉に置き換え、人の gid を空にする (MUST)。対象は、担当者 (`assignee`)・フォロワー (`followers`)・活動とコメントの書き手 (`stories[].created_by`、MCP の `comments[].author`)・`people` のカスタムフィールド・GitHub の Item と PR の作成者・担当者・コメントの書き手・レビュアー。自分 (同期で分かった自分の gid の人) は「自分」、ほかの人は「担当者」「フォロワー」「書いた人」「作成者」「レビュアー」にする。コメントでない活動の文は空にする。説明とコメントの本文、タスクの名前は変えない。`out`・`--output` で書く中身も同じにする。
根拠: Issue #169

#### Scenario: 一覧の担当者
- **WHEN** 自分の担当のタスクと、ほかの人の担当のタスクがあり、`asagao task list --json --redact` を動かす
- **THEN** `assignee` はそれぞれ `{"gid": "", "name": "自分"}` と `{"gid": "", "name": "担当者"}` で、ほかの人の名前と gid は出力のどこにもない

#### Scenario: 詳細のコメント
- **WHEN** ほかの人のコメントが本文に自分の名前を含むタスクで、`get_task` に `redact: true` が渡る
- **THEN** コメントの `author` は「書いた人」で、本文の中の名前はそのまま残る

#### Scenario: 伏せないとき
- **WHEN** `--redact` も `redact` もない
- **THEN** 出力はこれまでと同じ

### Requirement: 名前の入りやすいほかの欄も伏せる
`--redact`・`redact` のとき、PR の `branch` と、個人 (user) のプロジェクトの GitHub の Item の `project.owner` (下書きは `permalink_url` も) を空にする (MUST)。組織のプロジェクトの `project.owner` は残す。ローカルに写したコメント (`copy_to_local`) の頭の書き手の名前は、写すときに本文と別に持った名前で「書いた人」に置き換える。前の版で写したもの、頭の名前を書き換えたものはそのまま。
根拠: Issue #183

#### Scenario: 写したコメントの頭の名前
- **WHEN** ほかの人のコメントがある Asana のタスクを `copy_to_local` で写し、写したタスクの `get_task` に `redact: true` が渡る
- **THEN** コメントの頭の名前は「書いた人」になり、本文はそのまま残る

#### Scenario: PR のブランチと個人のプロジェクトの持ち主
- **WHEN** PR が付いたタスクと、個人のプロジェクトの GitHub の Item を `redact: true` で読む
- **THEN** PR の `branch` と Item の `project.owner` は空で、組織のプロジェクトの `project.owner` は残る

### Requirement: 伏せる出力の組み合わせ
CLI の `--redact` は JSON (`--json`、`task list` は `--output` も) のときだけ使え、JSON でない出力と一緒なら断る (MUST)。CLI の `task list --group-by` と MCP の `list_tasks` の `group_by` は、どちらかの段が担当者 (`assignee`) なら、伏せるときは断る (グループの名前が人の名前になるため)。2 段で分けて伏せるときは、子のグループのタスクも伏せる (`--output`・`out` のファイルも同じ)。
根拠: Issue #169, Issue #241

#### Scenario: 文字の出力
- **WHEN** `asagao task list --redact` を `--json` なしで動かす
- **THEN** `--json` か `--output` と使うことを伝えて断る

#### Scenario: 担当者で分ける
- **WHEN** `list_tasks` に `{"project": "試作", "group_by": "assignee", "redact": true}` が渡る
- **THEN** 一緒に使えないことを伝えて断る

#### Scenario: 2 段目が担当者
- **WHEN** `list_tasks` に `{"project": "試作", "group_by": "section,assignee", "redact": true}` が渡る
- **THEN** 一緒に使えないことを伝えて断る

#### Scenario: 2 段で分けて伏せる
- **WHEN** `task list --project 試作 --group-by section,優先度 --redact --json` を動かす
- **THEN** 子のグループの中のタスクの担当者・フォロワー・作成者も役割の言葉になり、人の gid が出ない

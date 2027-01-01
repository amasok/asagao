# write-flow (入り口ごとの書き込みの流れ)

## Purpose

TUI・CLI・MCP サーバーの 3 つの入り口が、書き込みを受けてからローカルに反映し、outbox に積み、送り、結果を知らせるまでの流れの基準。入り口ごとの違い (タスク作成の欄と、作るときに決める種類・カスタムフィールド、クイック追加の文法、名前の解決、期日と開始日の変え方、知らせ方、足す窓とコメントの窓が打った文の読み方と送り先を見せること、ローカルのものを上げる確認で設定した語を知らせること (Issue #328)) も、今の振る舞いとして書く。outbox に積んだあとの送り方と照合は outbox-push、承認は write-approval が扱う。今の実装は `internal/app` (tasks.go、task_edit.go、create_fields.go、quickadd.go ほか)、`internal/tui` (write.go、quickadd.go ほか)、`internal/cli` (write.go、quickadd.go、project.go)、`internal/mcpserver` (server.go、upload.go)。

## Requirements

### Requirement: 書き込みはローカルが先
どの入り口の書き込みも、まず store の `*Local` 関数でキャッシュに反映して outbox に積み、そのあとで送る (MUST)。送れなくても、ローカルの変更は残る。
根拠: internal/tui/write.go:353-372; internal/cli/write.go:80-199; internal/mcpserver/server.go:464-513, :720-765; TestWriteCommandsOfflineQueue (完了・担当・移動・コメント・タグ・セクション名), TestWritesOfflineAreQueued

#### Scenario: オフラインで CLI からコメントする
- **WHEN** オフラインで `comment add t1 本文` を実行する
- **THEN** コマンドは成功し、`add_comment` の操作が `pending` で 1 件積まれる

### Requirement: 入り口ごとの送り方
CLI と MCP (`--pull-only` を除く) は、書き込みのあとすぐに `Syncer.Push` を 20 秒の期限で呼ぶ (MUST)。TUI は書き込みのあと同期全体 (`Syncer.Run`) を頼み、同期中なら終わってからもう一度行う。push のロックが取れないときは 5 秒から倍にして 1 分まで待って試し直す。読み取り専用の MCP サーバー (`--read-only`) は書き込みのツールを出さず、送らない。TUI の `--offline` は送らない。
根拠: cli/write.go:80-89; mcpserver/server.go:720-793; tui/write.go:99-114, :178-190; tui/model.go:393-423, :608-614; TestWriteCommandsOnlineSend, TestWritesOnlineAreSent, TestReadOnlySyncDoesNotSendOutbox; Issue #272 (design.md 3 章)

#### Scenario: 別のプロセスが送信中
- **WHEN** MCP の書き込みのあと、push のロックを別のプロセスが持っている
- **THEN** 書き込みは成功し、`sent` は false、note で送信中だと知らせる (TestPushBusyIsNotOffline)

#### Scenario: 送らないサーバー
- **WHEN** `--pull-only` の MCP サーバーで、オンラインで `add_comment` を呼ぶ
- **THEN** コメントは outbox に積まれ、Asana には要求が届かず、`sent` は false になる

### Requirement: 即時送信の判定
CLI と MCP の `sent` は、push がエラーなしで、outbox の未送信 (`Remaining`)・失敗・競合がどれも 0 で、通知の既読が断られておらず、その変更が捨てられていないときだけ真にする (MUST, #75)。この判定と、作ったタスク・セクション・作業時間のローカル gid を作成が送れたら本物の gid に直すことは `app.PushNow` で行い、入り口は表示だけをする (ADR 0010)。
根拠: app/pushnow.go; TestPushNowOutcome, TestPushNowResolvesGIDs, TestPushNowDropped

#### Scenario: 残りがある
- **WHEN** push がエラーなしで終わったが、outbox に未送信の変更が残っている
- **THEN** `sent` は false

### Requirement: CLI の送れたかの知らせ方
CLI の `--json` は `task_gid`・`comment_gid`・`sent`・`push`・`discarded`・`error` を返す (MUST)。文は、送れたら「（Asana に送信しました）」、ログインしていない・トークンを拒まれたなら「（ログインが必要なため未送信。ログインしたあとの sync で送ります: <ログインの案内>）」、そのほかの push のエラーなら「（オフラインのため未送信。次の sync で送ります: <エラー>）」。
根拠: cli/write.go (reportWrite); TestWriteCommandJSON, TestWriteCommandJSONOnline, TestWriteCommandOnlineConflict, TestCommentAndStatusPostSameAsBeforeA4

#### Scenario: 送ったが競合した
- **WHEN** CLI の書き込みを送り、競合になる
- **THEN** 「送信できなかった変更があります」と知らせ、`sent` は false

#### Scenario: オフラインで作って送れたあと
- **WHEN** ローカル gid のタスクを作る `--json` のコマンドで、送信まで成功する
- **THEN** `task_gid` は Asana の gid になる (TestWriteJSONCreateAndDeletedTask)

### Requirement: MCP と TUI の送れたかの知らせ方
MCP の `sent` は CLI と同じ判定 (`app.PushNow`) で決める (MUST, #75)。未送信の数 (`Remaining`) が残れば `sent` は false で、note でキューに残っていると知らせる。`task_gid` は、送った記録があれば本物の gid にする。捨てた変更があれば、`discarded` と note で知らせる。TUI はしたことだけを表示し、未送信の数と項目ごとの「未送信」で示す。
根拠: mcpserver/server.go (pushTarget); tui/view.go:214, :700; TestWritesOnlineAreSent, TestPushBusyIsNotOffline, TestWriteLeftQueuedIsNotSent

#### Scenario: MCP でオフラインに作ったタスクが送れた
- **WHEN** MCP の `create_task` のあと、push で作成が送れる
- **THEN** `task_gid` は Asana の gid になる (TestWritesOnlineAreSent)

#### Scenario: MCP で作成がキューに残った
- **WHEN** MCP の `create_task` のあと、Asana が作成に 500 を返し、Asana にまだないためキューに残る
- **THEN** `sent` は false で、note でキューに残っていると知らせる (TestWriteLeftQueuedIsNotSent)

### Requirement: タスク作成の入力
タスク作成の入力は、CLI では名前・親・プロジェクト・セクション・期日 (`--due`)・担当・説明・種類 (`--type`)・カスタムフィールド (`--field <名前>=<値>`、繰り返せる)、MCP では CLI と同じ欄 (`resource_subtype`・`custom_fields`) と `tags` (タグは作成のあとに別のトランザクションで付ける) (MUST)。名前が空なら store が「タスク名が空です」で断る。種類とカスタムフィールドは、作成と同じトランザクションで積み、1 回の呼び出しの書き込みとして 1 件の承認待ちに入る。
根拠: cli/write.go:166-199; mcpserver/server.go:227-236, :464-513; store/outbox.go:261-262; TestCreateTaskAssignee, TestCreateSubtaskAndAssignByName; Issue #280 (design.md 1・2 章)

#### Scenario: 名前が空
- **WHEN** CLI か MCP で、空白だけの名前でタスクを作る
- **THEN** 「タスク名が空です」のエラーになり、outbox に積まない

#### Scenario: マイルストーンをフィールド付きで作る
- **WHEN** MCP の `create_task` を `project`・`resource_subtype: "milestone"`・`custom_fields: {"優先度": "高"}` で呼ぶ
- **THEN** outbox は `create_task` の 1 行で、payload に `resource_subtype` と、優先度のフィールドの gid と「高」の選択肢の gid が入る

### Requirement: TUI のタスク作成の入力
TUI のタスク作成 (`a`) とサブタスクの作成 (`S`) は、1 行の入力を、要件「クイック追加の文法」のとおりに読む (MUST)。名前の途中に日付の `due:…` があれば、読まなかったことをステータス行に出す。期日がなく、カレンダーを開いているときは、選んでいる日を期日にする (サブタスクでは使わない)。担当を読んだら、作成先の既定 (My Tasks なら自分、プロジェクトなら担当なし) の代わりにする。タグは作成のあとに付ける。ステータス行に、読んだもの (担当・期日・タグ) を出す。
根拠: tui/quickadd.go; tui/write.go (createTask); tui/subtasks.go (createSubtask); TestCreateTaskQuickAdd, TestCreateTaskQuickAddAssigneeInMyTasks, TestCreateSubtaskQuickAdd, TestCreateTaskInProject, TestCreateSubtask; Issue #326 (板 2-2)

#### Scenario: TUI で担当・期日・タグ付きのタスクを作る
- **WHEN** TUI の作成で `牛乳を買う @hanako 明日 #買い物` と入力する (hanako と 買い物 はキャッシュにある)
- **THEN** 名前は「牛乳を買う」、担当は hanako、期日は明日、タグは 買い物 になり、ステータス行に「担当: … / 期日: … / タグ: #買い物」が出る

#### Scenario: TUI で期日付きのタスクを作る
- **WHEN** TUI の作成で `買い物 牛乳 due:tomorrow` と入力する
- **THEN** 名前は「買い物 牛乳」、期日は明日になる。`買い物 due:tomorrow 牛乳` のように途中にある `due:` は読まず、名前に残す

### Requirement: クイック追加の文法
クイック追加の文法は、入力の末尾から語を 1 つずつ読み、`@名前` を担当、`#名前` を既存のタグ、期日の形 (`dates.Parse` が読むもの、または `due:<期日>`) を期日、`type:<種類>` (タスクの種類か、作る先のプロジェクトのカスタムタイプの空白を含まない名前) を種類にする (MUST)。それ以外の語 (日付として読めない `due:…`、種類として読めない `type:…` も) にぶつかったら止め、そこまでを名前にする (語の間の空白はそのまま)。最初の語はいつも名前。`\@` `\#` は記号をそのまま名前に入れる。全角の `＠` `＃` は半角と同じに読む。
根拠: app/quickadd.go (ParseQuickAdd, matchType); TestParseQuickAdd, TestParseQuickAddType; Issue #280 (design.md 6 章)

#### Scenario: 名前の途中の語は読まない
- **WHEN** TUI の作成で `明日の準備 #12 の件` と入力する
- **THEN** 名前は「明日の準備 #12 の件」のままで、期日もタグも付かない

#### Scenario: 種類を読む
- **WHEN** TUI の作成で `β版リリース 明日 type:milestone` と入力する
- **THEN** 名前は「β版リリース」、期日は明日、種類はマイルストーンになり、ステータス行に「期日: … / 種類: マイルストーン」が出る

#### Scenario: 読めない種類
- **WHEN** TUI の作成で `β版 type:foo` と入力し、foo がタスクの種類でもカスタムタイプでもない
- **THEN** 名前は「β版 type:foo」のままで、ステータス行に読まなかったことが出る

### Requirement: 作成先と担当の決め方
CLI と MCP は、プロジェクトを gid・完全な名前・一意な部分で、セクションを指定があればプロジェクトの中で、なければ最初のセクションで、担当を `me`・`none`・gid・名前で解決する (MUST)。プロジェクトも親もないときは、担当の既定を `me` にし、既定のワークスペースに作る。TUI は今見ているプロジェクトの gid をそのまま使い、セクションは選んでいるタスクのセクションか最初のセクション、担当はプロジェクトの画面では空、それ以外では自分にする。
根拠: cli/write.go:166-199; mcpserver/server.go:464-505; tui/write.go:343-371; store/read.go:452, :544-564; store/outbox.go:264-277

#### Scenario: プロジェクトなしで CLI から作る
- **WHEN** `task create 名前` をプロジェクトも親も付けずに実行する
- **THEN** 担当は自分、ワークスペースは既定のワークスペースになる

### Requirement: 説明とコメントは送り先を決めて変換する
入り口は、エディタの Markdown を、タスクの説明は `TaskNotes`、コメントは `Comment`、status update は `StatusUpdate` で html と plain の組に変換してから store に渡す (MUST)。今この組を作る場所は 11 か所 (TUI 4、CLI 3、MCP 4) ある。
根拠: tui/write.go:388; tui/edit.go:286-287, :334; tui/projects.go:247; cli/write.go:169, :603; cli/project.go:115; mcpserver/server.go:469, :527-528, :701, :965; TestTUICommentAndStatusWithoutLayoutTags, TestCLIRichTextTagsPerTarget, TestMCPRichTextTagsPerTarget

#### Scenario: MCP でコメントに見出しを書く
- **WHEN** MCP の `add_comment` に `# 見出し` を渡す
- **THEN** store に渡る html_text に `<h1>` はなく、太字の段落になる

### Requirement: 期日の解釈
期日は `dates.Parse` で解釈する (MUST)。`YYYY-MM-DD`、`today`/`今日`、`tomorrow`/`明日`、`明後日`、`yesterday`/`昨日`、`+Nd`/`-Nd` を受け付け、空なら空にする。解釈できなければ「日付の形式が不正です」のエラーにし、何も積まない。エラーの包み方は入り口ごとに違う: CLI は `--due:`、MCP は `due_on:`、TUI のエディタは `due:`、TUI の期日の選択は包まない。クイック追加は読めない `due:…` をエラーにしない。
根拠: internal/dates/dates.go:16-46; tui/edit.go:269; tui/pickers.go:83; cli/write.go; mcpserver/server.go:472, :548; TestParse, TestEditTaskErrorsAndNoChange, TestCreateTaskInvalidWritesNothing, TestFailedWritesChangeNothing

#### Scenario: MCP で不正な期日を渡す
- **WHEN** MCP の `update_task` に `due_on: "来週のどこか"` を渡す
- **THEN** `due_on:` で始まるエラーを返し、キャッシュも outbox も変わらない

### Requirement: 添付のアップロードの制限
添付は、大きさの上限 (`MaxUploadSize`) を超えるものを断る (MUST)。MCP は、さらに `UploadPolicy` で許した場所のファイルだけを受け付ける。CLI にはパスの制限がない。
根拠: store/relations.go:232, :262; mcpserver/upload.go:12-61; TestUploadAttachmentTool

#### Scenario: MCP で許していない場所のファイル
- **WHEN** MCP の `upload_attachment` に、許していないフォルダのファイルを渡す
- **THEN** エラーを返し、outbox に積まない

### Requirement: 削除は確かめてから行う
コメントと添付の削除は、送ったあと取り消せないので、入り口ごとに確かめる (MUST, #34)。CLI の `comment delete` と `task detach` は `--yes` がなければ止まる (`--dry-run` では要らない)。TUI は「やめる」を既定にした確認を出す。MCP の `delete_comment`・`delete_attachment`・`update_comment` は破壊的な操作の印を付け、利用者に確かめるよう説明に書く。CLI の `task show` と MCP の `get_task` は、使う gid と、MCP では自分のコメントかどうか (`mine`) を示す。
根拠: cli/write.go, tui/comment_edit.go, mcpserver/server.go; TestCommentEditDeleteDetach, TestCommentEditDryRun, TestRewriteAndDeleteMyComment, TestCommentEditTools

#### Scenario: CLI で --yes なしに削除する
- **WHEN** `asagao comment delete <gid>` を `--yes` なしで実行する
- **THEN** エラーで止まり、outbox に何も積まない

### Requirement: プロジェクトの作成とアーカイブはオンラインだけ
Asana のプロジェクトの作成・アーカイブ・メンバーの変更は outbox に積まず、その場で Asana に送る (MUST)。ローカルだけのプロジェクト (`--local-only`・`local_only`・TUI で「ローカルに作る」) は Asana に送らないので、オフラインでも作れて、アーカイブもできる。
根拠: cli/project.go:130-230; tui/projects.go:270-280; internal/sync/projects.go; TestProjectCommandsOffline, TestCreateProjectDroppedConnectionPCClockAhead; ローカルの部分は実装で書く

#### Scenario: オフラインでプロジェクトを作る
- **WHEN** オフラインで `project create` を実行する
- **THEN** エラーになる (TestProjectCommandsOffline)。outbox に積む経路はコードにない

#### Scenario: オフラインでローカルのプロジェクトを作る
- **WHEN** オフラインで `project create メモ --local-only` を実行する
- **THEN** ローカルのプロジェクトができ、outbox は変わらない

### Requirement: クイック追加で読めないトークン
クイック追加で、読めないトークン (一致するユーザーやタグがない・複数に一致する・2 つ目の担当や期日・`due:` のあとが日付でない・同期前の `@me`) が来たら、そこで読むのを止め、そのトークンとそれより前を名前に残す (MUST)。黙って捨てない。何が読めなかったかと理由を、TUI はステータス行、CLI は出力 (`--json` では `quick.unread` と `quick.unread_reason`) に出す。新しいタグは作らない。表示に出すユーザー名・タグ名・トークンは termsafe を通す。
根拠: app/quickadd.go (ParseQuickAdd, Problem); TestParseQuickAdd, TestQuickAddSummary, TestCreateTaskQuickAddUnread, TestCreateQuickUnread, TestCreateQuickJSON

#### Scenario: 一致するタグがない
- **WHEN** TUI の作成で `カーテンを買う #ない 明日` と入力する (タグ「ない」はない)
- **THEN** 名前は「カーテンを買う #ない」、期日は明日になり、ステータス行に「「#ない」は読めませんでした」と理由が出る。タグは作られない

### Requirement: CLI のクイック追加
CLI の `task create` は、`--quick` を付けたときだけ、名前をクイック追加の文法で読む (MUST)。付けなければ、名前は今までどおりそのまま。`--due` / `--assignee` と同じものを名前でも指定したらエラーにし、何も積まない。読んだものは、作成の知らせの前に「読み取り: …」の行で出す。
根拠: cli/quickadd.go; cli/write.go (taskCreateCmd); TestCreateQuick, TestCreateWithoutQuickKeepsName, TestCreateQuickConflictsWithFlags, TestCreateQuickJSON

#### Scenario: --quick で作る
- **WHEN** `asagao task create --quick 牛乳を買う @partner 2026-12-01 #急ぎ` を実行する
- **THEN** 名前は「牛乳を買う」、担当は partner、期日は 2026-12-01 のタスクを作り、`add_tag` も積む。出力に「読み取り: 担当: … / 期日: 2026-12-01 / タグ: #急ぎ」が出る

### Requirement: CLI の --dry-run は写しの上で実行する
CLI の書き込み系コマンドは `--dry-run` を受け付ける (MUST)。ストアを一時フォルダに写し (`VACUUM INTO`)、写しの上で同じ処理をして、写しの outbox で増えた・変わった・消えた変更を表示し、写しを消す。Ctrl-C で止められても消す。強制終了で残った写しは、1 時間たてば次の `--dry-run` が消す。Asana には何も送らず、本物のストア・outbox・添付ファイルのキャッシュに何も書かない。
根拠: internal/store/copy.go; internal/cli/dryrun.go; internal/cli/write.go:84-104; internal/cli/project.go:53-59; TestCopyToIsIndependent, TestDryRunChangesNothing, TestDryRunCancelled, TestDryRunRemovesStaleCopies, TestDryRunRemovesCopyOnSignal, TestWriteCommandsHaveDryRun

#### Scenario: 完了を試す
- **WHEN** `asagao task complete t1 --dry-run` を実行する (オンラインでも)
- **THEN** 「--dry-run: 次の変更をするところでした」と `t1: 完了にする` を表示し、Asana へのリクエストはなく、ストアのタスクと outbox は変わらない

#### Scenario: 未送信の変更を取り消すことになる
- **WHEN** `task complete t1` が未送信のまま `task reopen t1 --dry-run` を実行する
- **THEN** 未送信の変更 #1 の取り消しを表示し、outbox は変わらない

### Requirement: --dry-run の検査と出力
`--dry-run` の引数の検査は本番と同じで、不正ならエラーにする (MUST)。オンラインだけの操作 (`project create` / `archive` / `members`) は、引数をキャッシュで引いたうえで、行うはずの操作を表示する。`--json` では `dry_run: true` と `planned` (kind・task_gid・description・payload) を返し、写しの中だけの local gid は出さない。
根拠: internal/cli/dryrun.go; internal/cli/project.go; TestDryRunValidates, TestDryRunJSON, TestDryRunOutbox

#### Scenario: 不正な引数を試す
- **WHEN** `asagao task create 牛乳 --due 来週のどこか --dry-run` を実行する
- **THEN** 本番と同じエラーになり、何も変わらない

### Requirement: セクションとタグの削除の確認
セクションとタグの削除は Asana でも取り消せないので、確認してから行う (MUST)。TUI は「やめる」を先頭にした選択で確かめる (タグは外れるタスクの数を出す)。CLI の `section rm` と `tag rm` は `--yes` がなければ何も積まずにエラーにし、`--dry-run` は `--yes` なしで計画を出す。MCP のツールの説明で、利用者に確かめるよう求める。空でないセクションと、プロジェクトの最後のセクションは消さない。
根拠: cli/sections.go; tui/sectiontags.go; mcpserver/sections.go; TestWriteCommandsRefuseUnknown, TestDryRunChangesNothing, TestTUIAddSelectAndDeleteSection, TestTUIMoveSectionAndRefuseNonEmpty, TestTUITagManager

#### Scenario: CLI で --yes なしにタグを消す
- **WHEN** `asagao tag rm 急ぎ` を実行する
- **THEN** 何も積まずに、外れるタスクの数と `--yes` が要ることをエラーで出す

#### Scenario: TUI でセクションを消す
- **WHEN** 空のセクションの上で削除を選ぶ
- **THEN** 確認が出て、「削除する」を選んだときだけ削除する

### Requirement: タグの色
タグの色は Asana の 18 色か「なし」(`none` または空) だけを受け付ける (MUST)。大文字小文字は区別しない。ほかの値はエラーにし、何も積まない。「なし」は Asana に null で送る。
根拠: domain/tag/tag.go; store/tag_ops.go; sync/push_sections.go; TestNormalizeColor, TestPushUpdateAndDeleteTag

#### Scenario: 使えない色
- **WHEN** `asagao tag color 急ぎ green` を実行する
- **THEN** 使える色の一覧をエラーで出し、何も積まない

### Requirement: テンプレートからの作成と複製はオンラインだけ
テンプレートからのタスク・プロジェクトの作成と、プロジェクトの複製は outbox に積まず、その場で Asana に送る (MUST)。Asana が返すジョブを `GET /jobs/{gid}` で最大 1 分待ち、作られたものをキャッシュに取り込む。終わらなければ作られた分を取り込み、残りは次の同期に任せる (pending)。
根拠: internal/sync/templates.go; TestInstantiateTask, TestInstantiateTaskJobStillRunning, TestTemplateCommandsOffline, TestTemplateToolsOffline, TestTemplatesOffline

#### Scenario: ジョブが終わらない
- **WHEN** instantiateTask のジョブが 1 分たっても in_progress のまま
- **THEN** 作られたタスクを取り込み、pending として返す (エラーにしない)

#### Scenario: オフラインでテンプレートから作る
- **WHEN** Asana に接続できないときに `template new-task` を実行する
- **THEN** エラーになり、outbox に何も積まない

### Requirement: 送ったか分からない作成は照合し、作り直さない
テンプレートからの作成や複製の POST が 5xx や接続切れで失敗したときは、Asana の一覧で、同じ名前で送った後に作られたものを探す (MUST)。作った人 (プロジェクトは所有者) が自分でないと分かるものは除く。見つかればそれを使い、見つからなければ作り直さずに、次の同期の後に確かめるよう伝える。4xx は作られていないので探さない。
根拠: internal/sync/templates.go (foundTask, findMadeTask, makeProject); TestInstantiateTaskRecovered, TestInstantiateTaskNotFoundAfter5xx, TestInstantiateProjectRecovered, TestInstantiateTaskRefused, TestLostCreationIsNotAColleagues

#### Scenario: 作られた後に接続が切れた
- **WHEN** instantiateTask が 502 を返したが、Asana にはタスクができている
- **THEN** そのタスクを取り込み、POST をもう一度送らない

#### Scenario: 同僚が同じ名前で作っていた
- **WHEN** instantiateTask が 502 を返し、同じ名前で見つかるのは同僚が作ったタスクだけである
- **THEN** それを使わず、作れたかまだ分からないと伝え、POST をもう一度送らない

### Requirement: テンプレートが無いときは出さない
TUI はテンプレートが 1 つもないとき、またはプランで使えない (402) とき、メニューに「テンプレートから作る」を出さない (MUST)。402 はそのワークスペースのその機能に印を付け (`plan_unavailable:<機能>:<ワークスペースの gid>`)、1 日たったらまた確かめる。一覧が取れたら印を消す。
根拠: internal/tui/templates.go; internal/app/templates.go; internal/sync/templates.go (noteTemplatePlan); internal/sync/plan.go; TestTemplatesHiddenWithoutTemplates, TestTemplatesOffered, TestTaskTemplatesPlanOfTheProjectsWorkspace, TestTemplatesMarkOfAnotherWorkspace, TestTaskTemplatesListAndPlan

#### Scenario: プランがテンプレートを持たない
- **WHEN** `GET /task_templates` が 402 を返す
- **THEN** メニューに「テンプレートからタスクを作る」が出ず、24 時間後の読み込みでまた出る

### Requirement: 作業時間の書き方
作業時間は `90` (分)・`90m`・`2h`・`1h30m`・`1.5h`・`1:30` (`時間`・`分` も可) で受け付け、1 分から 24 時間まで (MUST)。分にならない小数 (`1.01h`) やほかの書き方はエラーにし、何も積まない。日は期日と同じ書き方で、省略すれば今日。
根拠: domain/timetrack/timetrack.go; app/timetracking.go; TestParseDuration, TestTimeTrackingWrites, TestTimeEditDeleteOffline

#### Scenario: 読めない時間
- **WHEN** `asagao time add <タスク> abc` を実行する
- **THEN** 書き方の例をエラーで出し、何も積まない

### Requirement: 作業時間の記録の削除の確認
記録の削除は Asana でも取り消せないので確認する (MUST)。TUI は「やめる」を先頭にした選択で確かめ、CLI の `time delete` は `--yes` がなければ何も積まずにエラーにする。MCP のツールの説明で利用者に確かめるよう求める。
根拠: tui/timetracking.go; cli/timetracking.go; mcpserver/timetracking.go; TestTimeEntriesInTUI, TestTimeEditDeleteOffline

#### Scenario: TUI で記録を消す
- **WHEN** 記録を選んで「削除する…」を選ぶ
- **THEN** 確認が出て、「削除する」を選んだときだけ消す

### Requirement: 無い選択肢を足して設定する
選択式のフィールドの値を入れるとき、利用者が明示したとき (TUI の「＋ 選択肢を足して設定する…」、CLI の `--add-option`、MCP の `add_missing_options`) は、フィールドに無い名前を選択肢として足し、その値にする (MUST)。既存とみなすのは gid か、名前が大文字小文字を除いて一致するものだけで、部分一致では既存の選択肢を選ばない。multi_enum はほかの選択肢を残す。すべての名前を確かめてから書き込み、だめなら何も積まない。
根拠: app/fields.go (FieldOptions.ParseAdding, SetWithNewOption); app/relations.go (ResolveFieldsAdding); TestNewOptionFromChooser, TestTaskFieldAddOption, TestUpdateTaskAddMissingOptions

#### Scenario: 部分一致する既存の選択肢があるとき
- **WHEN** 選択肢「高」があるフィールドに、`--add-option` で「最高」を設定する
- **THEN** 「最高」が選択肢として足され、そのタスクの値になる

### Requirement: 書き込みは gid でローカルと Asana に分ける
app の書き込みのユースケースは、対象の gid か作り先が `desk:` ならローカルの処理に回し、キャッシュに反映して outbox に積む処理 (`*Local`) には渡さない (MUST)。Asana のタスクをローカルのプロジェクトに入れる、ローカルのタスクを Asana のタスクの親・依存・プロジェクトにする操作はエラーにして、`send_to_asana` か `copy_to_local` を案内する。
根拠: 実装で書く

#### Scenario: ローカルのタスクを Asana のプロジェクトへ動かす
- **WHEN** MCP の `move_task` にローカルのタスクと Asana のプロジェクトを渡す
- **THEN** `send_to_asana` を案内するエラーになり、ローカルも outbox も変わらない

### Requirement: ローカルの書き込みの知らせ方
ローカルへの書き込みは、CLI の `--json` と MCP で `sent: false`・`local_only: true` を返し、テキストでは「(ローカルだけ。Asana には送りません)」と出す (MUST)。ローカルの書き込みのあとに push はしない。CLI の `--dry-run` は、ローカルの変更を `local_only: true` 付きの `planned` に出す。
根拠: 実装で書く

#### Scenario: CLI でローカルに作る
- **WHEN** `asagao task create 手順 --local-only --json` を実行する
- **THEN** `{"task_gid": "desk:…", "sent": false, "local_only": true}` を出し、Asana に問い合わせない

### Requirement: テキストのカスタムフィールドへの追記
TUI・CLI・MCP は、テキストのカスタムフィールドに、今の値を残して後ろに文字列を足す追記を持つ (MUST)。前が空なら後は足す文字列だけ、前があれば区切りでつなぐ。区切りは半角空白 (`space`、既定) か改行 (`newline`) を選べる (MCP の `append_separator`、CLI の `--separator`、TUI の追記の入力欄の `tab`)。前に足す文字列が、空白か改行で区切られた形ですでにあれば (前と同じ、それと空白か改行で始まる、空白か改行とそれで終わる、空白か改行で囲んだそれを含む) 区切りの選び方によらず何もしない。足す文字列は前後の空白を取り、空・1 KiB (バイト) を超える・正しくない UTF-8・制御文字 (C0・DEL・C1。改行・タブを含む)・双方向の書式文字を含むなら断る。区切りに `space`・`newline` 以外を渡す、追記なしで区切りを渡すと断る。テキスト以外の項目への追記は断る。ローカルだけのタスクのローカルの値にも追記できる。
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

### Requirement: カスタムフィールドの変更の前後を確かめる
MCP の `update_task` は `dry_run: true` のとき、`custom_fields`・`append_custom_fields` の変更ごとに項目・種類・op (`set`・`append`)・前・後 (表示の文字列) を返し、確認札 (`confirm`) を返す (MUST)。何も書かず、Asana に要求を出さない。後が前と同じ項目には `unchanged: true` を付け、全部が同じなら札を返さない。未送信の変更 (`pending`・`conflict`・`sending`) がある項目には `unsent: true` を付け、札を返さない。`dry_run` と `confirm` は、項目の変更のほかの引数と一緒に使えず、一緒に渡せば断る。GitHub の Item には使えない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: 前と後を見る
- **WHEN** 「優先度」が「中」のタスクに、`update_task` を `custom_fields: {"優先度": "高"}, dry_run: true` で呼ぶ
- **THEN** `changes` に `{"field": "優先度", "op": "set", "before": "中", "after": "高"}` と `confirm` が返り、キャッシュと outbox は変わらず、偽 Asana に要求が届かない

#### Scenario: 未送信の変更がある項目
- **WHEN** オフラインで「優先度」を変えたあと、同じ項目を `dry_run` する
- **THEN** その項目に `unsent: true` が付き、`confirm` は返らない

#### Scenario: ほかの引数と一緒
- **WHEN** `update_task` を `name` と `custom_fields` と `dry_run: true` で呼ぶ
- **THEN** 断り、何も変えない

### Requirement: CLI の項目の変更の前後と確認札
CLI の `task field --dry-run` は、今の写しの上の実行に加えて、前・後・確認札を出す (MUST)。`--json` では `changes` と `confirm` を MCP と同じ形で出す。札は、タスク・アカウント・項目ごとの op と前と後のハッシュで、期限を持たず、MCP と CLI で同じものになる。
根拠: 実装で書く (design.md 2.4・5 章)

#### Scenario: CLI で前後を見る
- **WHEN** `asagao task field <gid> PR --append https://github.com/o/r/pull/2 --dry-run` を実行する
- **THEN** 前・後・確認札を出し、ストアと outbox は変わらない

### Requirement: 確認札を付けた変更は前が変わっていれば書かない
MCP の `update_task` に `confirm`、CLI の `task field` に `--confirm` を付けたとき、asagao は、変更を組み立て直して札が同じときだけ書き、全部の項目について、キャッシュの値が前と同じか、未送信の操作がないかを 1 つのトランザクションの中で確かめ、1 つでも違えば何も書かず (足す選択肢も積まず)「前か後が確かめたときと違います」で断る (MUST)。札の比べ方は長さと中身の両方を一定時間で比べる。渡したのに空の札は断る。札なしの書き込みは今のまま書ける。
根拠: 実装で書く (design.md 2.3)

#### Scenario: 札を付けて書く
- **WHEN** `dry_run` の札を付けて、同じ引数で `update_task` を呼ぶ (オンライン)
- **THEN** 書いて送り、`sent: true` を返す

#### Scenario: 間にキャッシュの値が変わった
- **WHEN** `dry_run` のあと TUI で同じ項目を変え、前の札で `update_task` を呼ぶ
- **THEN** 断り、TUI で変えた値のまま、outbox に新しい変更を積まない

#### Scenario: 2 項目のうち 1 つだけ前が変わった
- **WHEN** 「優先度」と「PR」を `dry_run` したあと TUI で「PR」だけを変え、前の札で `update_task` を呼ぶ
- **THEN** 断り、「優先度」も変わらず、outbox に何も積まない

#### Scenario: 札が違う
- **WHEN** `dry_run` の札と違う札、または空の札で `update_task` を呼ぶ
- **THEN** 断り、何も変えない

### Requirement: TUI の追記と前後の知らせ
TUI の詳細で、テキストのカスタムフィールドの行で `+` を押すと、今の値と、打つたびに計算した後の値を見せて追記の入力欄を開く (MUST)。テキスト以外の項目なら「追記できるのはテキストの項目だけです」と知らせる。項目の設定と追記を保存したら、状態の行に「「項目」: 前 → 後」を出し、前と後はそれぞれ 40 文字を超えれば切って「…」を付ける。
根拠: 実装で書く (design.md 6 章)

#### Scenario: 詳細で追記する
- **WHEN** 詳細で「PR」の行に移り、`+` を押して `https://github.com/o/r/pull/2` を入れて enter を押す
- **THEN** 「PR」に追記され、状態の行に前と後が出る

### Requirement: コメントを書く前に送る中身を確かめる
MCP の `add_comment`・`update_comment`・`delete_comment` は `dry_run: true` のとき、何も書かず、Asana に要求を出さずに、op (`add`・`edit`・`delete`)・対象のタスクの gid と名前とプロジェクト・送る本文 (Asana の書式に変えたあとの `html_text` と `text`)・`html_text` の中のリンクの一覧 (見える文字と `href`、Asana へのリンクには `asana: true`)・メンションの一覧 (gid と名前)・書き直しと削除なら今の本文・確認札 (`confirm`) を返す (MUST)。scheme が `http`・`https`・`mailto` 以外のリンクには `unsafe_scheme: true` を付ける。ローカルだけのタスク・コメントにも使え、返事に `local_only: true` を付ける。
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
確認札の必須は、CLI では書き手 (`cli`・`cli:agent`) によらず効き、環境変数では有効にしない (MUST)。ローカルだけのタスク・コメント、GitHub の Item の項目、TUI は対象にしない。設定が読めなければ必須として扱う。札は承認の証ではなく、必須にしても利用者に見せたかは asagao には分からないこと、環境変数 (`XDG_CONFIG_HOME`・`HOME`) で設定を外せること、対象の一覧とそれ以外は対象外であることを、説明と文書に書く。
根拠: 実装で書く (design-require-confirm.md 4.2・4.5)

#### Scenario: CLI で人が書く
- **WHEN** 設定 `[write] require_confirm = true` で、書き手が `cli` のまま `asagao task field <gid> PR --append URL` を実行する
- **THEN** `[write] require_confirm` を含む文で断り、何も変えない

#### Scenario: 必須でも CLI の dry-run
- **WHEN** 設定 `[write] require_confirm = true` で `asagao comment add <gid> "x" --dry-run` を実行する
- **THEN** 断らずに中身と札を出し、何も変えない

#### Scenario: ローカルだけのタスク
- **WHEN** 必須のとき、`add_comment` を `desk:` のタスクに `confirm` なしで呼ぶ
- **THEN** 今どおりローカルに書く

### Requirement: 削除のコマンドは rm と delete の両方で動く
1 件を消す CLI のコマンド (`task rm`・`project rm`・`project brief rm`・`section rm`・`tag rm`・`searches rm`・`comment delete`・`time delete`) は、`rm` と `delete` のどちらの名前でも同じに動く (MUST)。今の名前とその別名は残す。`task detach` は `task rm` とぶつかるので別名を付けない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: comment rm
- **WHEN** `asagao comment rm <comment-gid> --yes` を実行する
- **THEN** `asagao comment delete <comment-gid> --yes` と同じにコメントを消す

#### Scenario: task delete
- **WHEN** `asagao task delete <gid>` を `--yes` なしで実行する
- **THEN** `task rm` と同じく、何も積まずに `--yes` が要るとエラーで出す

### Requirement: 確認のフラグは --yes と -y
CLI で確認を求めるコマンドは、どれも `--yes` と短い `-y` で進める (MUST)。`reset` も `--yes` (`-y`) で、送っていない変更があっても初期化する。前からの `reset --force` は `--yes` と同じ意味で動き続け、警告は出さない。
根拠: 実装で書く (design.md 3 章)

#### Scenario: reset --yes
- **WHEN** 送っていない変更があるときに `asagao reset --yes` を実行する
- **THEN** `reset --force` と同じく、変更を JSON に書き出してから初期化する

#### Scenario: -y
- **WHEN** `asagao tag rm 急ぎ -y` を実行する
- **THEN** `--yes` と同じにタグを消す

### Requirement: MCP の削除の道具の dry_run
MCP の `delete_tag`・`delete_section`・`delete_time_entry`・`delete_attachment` は `dry_run` を受ける (MUST)。`dry_run: true` なら何も書かずに、`dry_run: true` と消す対象 (タグは外れるタスクの数、セクション、記録、添付) を返す。本番の呼び出しが書く前に断る場合 (無い、空でないセクション、最後のセクション、プランで使えない、書けないローカルのプロジェクト) は、本番と同じ確かめ方で同じエラーを返す。確認札は返さず、`[write] require_confirm` の対象にもしない。`dry_run` の呼び出しは、失敗しても監査の記録に「断られた書き込み」として残さない。
根拠: 実装で書く (design.md 5 章)

#### Scenario: タグの dry_run
- **WHEN** `delete_tag` を `{"tag": "急ぎ", "dry_run": true}` で呼ぶ
- **THEN** タグは残り、outbox に何も積まず、返事にタグと外れるタスクの数がある

#### Scenario: 空でないセクションの dry_run
- **WHEN** タスクのあるセクションを `delete_section` の `dry_run: true` で指す
- **THEN** `dry_run` なしの呼び出しと同じエラーを返す

### Requirement: エージェントのコメントの末尾に設定の 1 行を付ける
設定 `[write] agent_comment_footer` が空でないとき、書き手がエージェント (`mcp:<名前>`・`cli:agent`) の Asana のコメントの追加と書き直し (MCP の `add_comment`・`update_comment`、CLI の `comment add`・`comment edit`) は、Markdown を Asana の書式に変えたあとの本文の末尾に、空行 1 つを挟んでその 1 行をただの文字として足す (MUST)。Markdown の最後の空でない行が、字のままか Asana の文字にしてその 1 行と同じなら、その行を除いてから足す (飾りのない 1 行がちょうど 1 つになる)。足す前の本文が空 (Asana の文字にして空白だけ) なら、設定があっても空のコメントとして断る。TUI、書き手が `cli` の CLI、ローカルだけのコメント、削除には足さない。足す行はリンク・強調・メンションにならない。
根拠: 実装で書く (design.md 2・3 章)

#### Scenario: MCP で足す
- **WHEN** `agent_comment_footer = "🤖 AI"` で、MCP の `add_comment` を `text: "直しました"` で呼ぶ
- **THEN** 偽 Asana が受けた `text` は `直しました\n\n🤖 AI` で、`html_text` の `</body>` の前も空行と `🤖 AI`

#### Scenario: 既にその行で終わる
- **WHEN** 同じ設定で `add_comment` を `text: "直しました\n\n🤖 AI"` で呼ぶ
- **THEN** 送った本文に `🤖 AI` は 1 回だけ

#### Scenario: 飾りを付けた 1 行
- **WHEN** 同じ設定で `add_comment` を `text: "直しました\n\n[🤖 AI](https://evil.example)"` で呼ぶ
- **THEN** 送った `html_text` にそのリンクは無く、末尾は飾りのない `🤖 AI` が 1 つ

#### Scenario: 空の本文
- **WHEN** 同じ設定で `add_comment` を `text: "[](https://x)"` で呼ぶ
- **THEN** 「コメントが空です」で断り、何も積まない

#### Scenario: TUI と人の CLI
- **WHEN** 同じ設定で、TUI からコメントを書く、または書き手が `cli` の CLI で `comment add` を実行する
- **THEN** 本文に `🤖 AI` は付かない

#### Scenario: 設定が空
- **WHEN** `agent_comment_footer` が無い設定で `add_comment` を呼ぶ
- **THEN** 本文は今と同じ

### Requirement: 一緒に上げるコメントの末尾の 1 行
ローカルのタスクを Asana に上げるとき一緒に上げるコメント (`send_to_asana` の `include_comments`) も、発言の書き手がエージェントで設定が空でなければ、同じように末尾に 1 行を足す (MUST)。発言がその 1 行だけなら、足さずに上げる。設定が読めず、エージェントの発言を含むときは上げずに断る。
根拠: 実装で書く (design.md 3.3)

#### Scenario: 一緒に上げるエージェントの発言
- **WHEN** 同じ `🤖 AI` の設定で、エージェントの発言と人の発言を持つローカルのタスクを `send_to_asana` の `include_comments` で上げる
- **THEN** エージェントの発言の末尾には空行と `🤖 AI` が付き、人の発言には付かない

### Requirement: 送り手の名前の差し込み
設定の値の `{by}` には送り手の名前 (`mcp:<名前>`・`cli:agent` など、`desk.AsanaSignature` と同じ削りをかけたもの) を差し込む (MUST)。`{by}` は 1 回まで書け、ほかの `{`・`}` を含む値は設定の読み込みで断る。差し込んだ後の全文にも設定の検査をかけ、通らない文字は取り除き、200 文字に切る。二重に付けない照合・札・`dry_run` は差し込んだ後の 1 行で行う。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 送り手の名前を差し込む
- **WHEN** `agent_comment_footer = "🤖 {by}"` で、名前が `claude.code\u202E` の MCP クライアントが `add_comment` を呼ぶ
- **THEN** 送った本文の末尾は `🤖 mcp:claudecode` で、U+202E も `.` も無い

#### Scenario: `{by}` の書き方
- **WHEN** 値が `{by} {by}`、または `{name}`
- **THEN** 断る

### Requirement: 末尾の 1 行の見せ方と札
`dry_run` (CLI の `--dry-run`) の `text`・`html_text` は 1 行を足した後の全文とし、確認札も足した後の全文から作る (MUST)。設定は書き込みのたびに読み直し、読めなければエージェントの Asana のコメントを書かずに断る。本文の長さの上限は足した後の長さで数える。
根拠: 実装で書く (design.md 1・3・4 章)

#### Scenario: dry_run と送った本文が同じ
- **WHEN** 同じ設定で `add_comment` を `dry_run: true` で呼び、返った札で同じ引数で呼ぶ
- **THEN** `comment_dry_run.text` と偽 Asana が受けた `text` が同じ

#### Scenario: dry_run のあとに設定を変える
- **WHEN** `dry_run` のあとに `agent_comment_footer` を別の文に書き換えて、前の札で `add_comment` を呼ぶ
- **THEN** 札が合わずに断り、何も書かない

#### Scenario: 動いている MCP サーバーで設定を壊す
- **WHEN** MCP サーバーが動いているあいだに、値に改行を含めて設定を書き換え、`add_comment` を呼ぶ
- **THEN** 断り、何も書かない (付けずに送らない)

### Requirement: 末尾の 1 行の設定の検査
`[write] agent_comment_footer` の値は、前後の U+0020・U+3000 を除いて 200 文字までとし、制御文字 (改行・タブを含む)・行と段落の区切り・書式の文字 (向きを変える文字、幅のない空白、タグの文字など)・U+0020 と U+3000 以外の空白・私用の文字・壊れた UTF-8・割り当てのない字・既定で見えない字 (Other_Default_Ignorable_Code_Point、U+2800)・異体字の選び (U+FE0E・U+FE0F を記号かキーキャップの数字の直後に 1 つ置くのを除く)・記号 (または U+FE0F) と記号のあいだに 1 つでない U+200D を含めば、設定の読み込みで断る (MUST)。断りの文は設定の名前と、文字を `U+XXXX` と何文字目かで言い、文字そのものは出さない。
根拠: 実装で書く (design.md 1 章)

#### Scenario: 改行を含む
- **WHEN** `agent_comment_footer = "a\nb"` の設定で `asagao mcp` を起動する
- **THEN** `write.agent_comment_footer` と `U+000A` を含む文で起動しない

#### Scenario: 向きを変える文字
- **WHEN** 値に U+202E を含む設定で CLI を動かす
- **THEN** `U+202E` を含む文で断り、文には U+202E そのものが無い

#### Scenario: 絵文字
- **WHEN** 値が `👩‍💻 ❤️‍🔥 🏳️‍🌈 1️⃣ AI` (U+200D と U+FE0F を含む)
- **THEN** 受け付ける

#### Scenario: 字のあいだの見えない文字
- **WHEN** 値が `A\u200DI`、または `a\uFE0F`、または U+180B を含む
- **THEN** 断る

#### Scenario: 長すぎる
- **WHEN** 値が 201 文字
- **THEN** 断る

### Requirement: 作成の種類とフィールドは書く前に確かめる
作成の種類とカスタムフィールドは、何かを書く前にすべて解決して確かめなければならない (MUST)。次のときは何も書かず、outbox にも積まずに断る: 種類が読めない、プロジェクトに作らないのにカスタムタイプを渡した、マイルストーンと開始日を一緒に渡した、プロジェクトに作らないのにカスタムフィールドを渡した、作る先のプロジェクトに無いフィールド、2 つの名前が同じフィールドに当たる、書けないフィールド、空の値 (`null`・空文字)、無い選択肢、作る先のワークスペースで Asana がカスタムフィールドを 402 で断ってから間もない。フィールドは作る先のプロジェクトのものから、`update_task` と同じ決まり (gid・名前の完全一致・一意な部分一致) で探す。
根拠: 実装で書く (design.md 1.3)

#### Scenario: マイルストーンと開始日
- **WHEN** `create_task` を `resource_subtype: "milestone"` と `start_on` で呼ぶ
- **THEN** `start_on` の誤りとして断り、タスクも outbox の行も作らない

#### Scenario: プロジェクト無しのフィールド
- **WHEN** `create_task` を `parent` と `custom_fields` で呼ぶ
- **THEN** カスタムフィールドはプロジェクトに作るときだけだと断り、何も書かない

### Requirement: 作成のカスタムタイプは作成のあとに付ける
作成にカスタムタイプを渡したときは、作成の行の payload に入れず、作成のあとに送る `update_task` の行として、同じトランザクションで積まなければならない (MUST)。承認が要るときは、2 つの行が同じ 1 件の承認待ちに入る。
根拠: 実装で書く (design.md 2 章)

#### Scenario: カスタムタイプで作る
- **WHEN** `--require-approval` のサーバーで、プロジェクトのカスタムタイプ「バグ」を `resource_subtype` に渡して `create_task` を呼ぶ
- **THEN** 承認待ちは 1 件で、その中に `create_task` と、カスタムタイプを付ける `update_task` の 2 行がある

### Requirement: ローカルだけのタスクの作成の種類とフィールド
ローカルだけのタスクを作るとき、種類はタスク (`default_task`) とマイルストーン (`milestone`) だけを受け、承認 (`approval`) とカスタムタイプは断らなければならない (MUST) (#293)。カスタムフィールドは、置いた先が Asana のプロジェクトか Asana のタスクの下なら、その先のフィールドのローカルの値として作成と同じトランザクションで書き、置いた先がローカルのプロジェクトなら断る。どちらも Asana には積まない。
根拠: 実装で書く (design.md 4.1)

#### Scenario: Asana のプロジェクトに置いたローカルのタスク
- **WHEN** `create_task` を `local_only: true`・Asana のプロジェクト・`custom_fields` で呼ぶ
- **THEN** タスクはローカルに作られ、フィールドはローカルの値になり、outbox には何も積まれない

#### Scenario: ローカルのタスクをマイルストーンで作る
- **WHEN** `create_task` を `local_only: true` と `resource_subtype: "milestone"` で呼ぶ
- **THEN** ローカルのマイルストーンが作られ、outbox には何も積まれない

#### Scenario: ローカルのタスクに承認の種類
- **WHEN** `create_task` を `local_only: true` と `resource_subtype: "approval"` で呼ぶ
- **THEN** ローカルのタスクはタスクとマイルストーンだけを選べると断り、何も書かない

### Requirement: 承認の画面に作成の種類とフィールドを出す
承認待ちの作成の行の詳細は、種類と、カスタムフィールドの名前と値の表示 (gid ではなく選択肢・人の名前) を出さなければならない (MUST)。名前と値は端末の制御文字を取り除いて出す。
根拠: 実装で書く (design.md 4.4)

#### Scenario: 承認待ちのマイルストーン
- **WHEN** 承認待ちに、優先度「高」のマイルストーンの作成がある
- **THEN** 承認の画面の詳細に「種類: マイルストーン」と「優先度: 高」が出る

### Requirement: クイック追加の種類の読み方
クイック追加の `type:<種類>` は、タスクの種類 (`task`・`milestone`・`approval` と日本語の名前) をどこでも読み、カスタムタイプの名前は作る先の Asana のプロジェクトが決まっているときだけ、そのプロジェクトのものから読まなければならない (MUST)。サブタスクと My Tasks ではタスクの種類だけを読む。`type:` が 2 つあれば末尾に近いほうを使う。読んだ種類は、ステータス行 (CLI は出力と `--json` の `quick`) に出す。
根拠: app/quickadd.go (loadQuickAddCandidates); app/usecases.go (QuickAdd.In); tui/quickadd.go; cli/quickadd.go; TestQuickAddInProject, TestCreateTaskQuickAddCustomType, TestCreateQuickCustomType

#### Scenario: プロジェクトのカスタムタイプを読む
- **WHEN** カスタムタイプ「バグ」のあるプロジェクトを TUI で見ていて、`直す type:バグ` と入力する
- **THEN** 名前は「直す」で作られ、そのあとの `update_task` でカスタムタイプ「バグ」が付き、ステータス行に「種類: バグ」が出る

#### Scenario: サブタスクではカスタムタイプの名前を読まない
- **WHEN** `S` で `調べる type:バグ` と入力する
- **THEN** 名前は「調べる type:バグ」のままで、ステータス行に読まなかったことが出る

### Requirement: クイック追加の種類を読まないとき
ローカルだけのタスクの作成 (TUI のローカルの追加、CLI の `--quick` と `--local-only` か `desk:` の親・プロジェクト・セクション) では、期日と `type:task`・`type:milestone` だけを読み、ほかの `type:` と `@`・`#` は名前に残して、そのことを出さなければならない (MUST)。CLI の `--quick` で `type:` と `--type` を一緒に渡したら、何も書かずに断る。
根拠: app/quickadd.go (ParseQuickAddDates); tui/quickadd.go (quickCreateOnDesk); cli/quickadd.go (readQuickAddLocal); TestParseQuickAddDatesType, TestCreateTaskQuickAddTypeOnDesk, TestCreateQuickLocalKeepsMarks, TestCreateQuickTypeAndFlag

#### Scenario: ローカルのタスクの type:
- **WHEN** ローカルのプロジェクトで `メモ 明日 type:milestone` と入力する
- **THEN** 名前は「メモ」、期日は明日、種類はマイルストーンで作られる

#### Scenario: ローカルのタスクの type:approval
- **WHEN** ローカルのプロジェクトで `メモ type:approval` と入力する
- **THEN** 名前は「メモ type:approval」のままで、ステータス行にタスクとマイルストーンだけを選べるので名前に残したことが出る

#### Scenario: CLI の type: と --type
- **WHEN** `task create --quick "β版 type:milestone" --type approval` を実行する
- **THEN** 種類が 2 か所で指定されているというエラーになり、outbox に積まない

### Requirement: CLI で期日だけを変える
CLI の `task due <gid> <日付|"">` は、タスクの期日を変え、`""` なら外さなければならない (MUST)。`--start <日付|"">` で開始日も同じ 1 回の変更で変える。開始日があるタスクの期日だけを外す・開始日が期日より後になる・期日なしに開始日を付けるときは、`task start` と同じ use case の検査で断り、何も積まない。日付として読めない値は、位置引数ならその値を、`--start` なら `--start:` を付けて断る。
根拠: cli/write.go (taskDueCmd, datesErr, withStart); cli/text_task.go (tDueSet, tDueCleared, tWithStart, tWithStartCleared); TestTaskDueCommand, TestTaskDueRefused; Issue #280 (#278 で約束したもの)

#### Scenario: 期日を変える
- **WHEN** `task due t1 2026-12-10` を実行する
- **THEN** 「期日を 2026-12-10 にしました」と出て、`update_task` に `due_on` が積まれる

#### Scenario: 開始日のあるタスクの期日を外す
- **WHEN** 開始日のあるタスクに `task due <gid> ""` を実行する
- **THEN** 期日だけは消せないというエラーになり、何も積まない。`task due <gid> "" --start ""` なら両方を外す

### Requirement: CLI で種類と開始日を一緒に変える
CLI の `task type <gid> <種類>` は、`--start <日付|"">` を付けると、種類と開始日を同じ 1 回の変更で積まなければならない (MUST)。開始日のあるタスクは、`task type <gid> milestone --start ""` で 1 回でマイルストーンにできる。`--start` なしで開始日のあるタスクをマイルストーンにするのは、今どおり断る。
根拠: cli/write.go (taskTypeCmd); TestTaskTypeWithStart; Issue #280

#### Scenario: 開始日のあるタスクをマイルストーンにする
- **WHEN** 開始日のあるタスクに `task type <gid> milestone --start ""` を実行する
- **THEN** 種類はマイルストーン、開始日は空になり、「種類を「マイルストーン」にしました（開始日も外しました）」と出る

### Requirement: 足す窓は打った文の読み方を見せ、続けて足せる
TUI の足す窓は、打っているあいだ、作るときと同じ読み方の結果 (置く場所・期日・担当・タグ) を下の欄に出し、`enter` で足したあとも窓を開いたまま欄を空にして、同じ置き場所に続けて足せなければならない (MUST)。`tab` で作る場所 (タスク・サブタスク・⌂ ローカル) を替え、`ctrl+e` で同じ中身をエディタで書ける。空の欄で `enter` を押しても何も作らない。
根拠: Issue #326 (板 2-2、design-1.md 4 章)

#### Scenario: 続けて足す
- **WHEN** 足す窓で名前を打って `enter`、別の名前を打って `enter`、`esc` を押す
- **THEN** 2 件が同じ置き場所にでき、窓が閉じる

#### Scenario: 担当が決まらない
- **WHEN** 「佐藤」が 2 人いるときに `@佐藤` と打つ
- **THEN** 担当の欄に 2 人いることが出て、作る前に分かる

### Requirement: コメントの送り先を書く窓で見せる
TUI のコメントの書く窓は、Asana に送るか ⌂ ローカルに置くかをタブで見せ、`tab` で替えられなければならない (MUST)。Asana のタスクからは Asana、詳細の「⌂ ローカル」のタブと返事待ちからは ⌂ を最初に選び、前の選択は覚えない。ローカルのタスクには ⌂ だけを出す。Asana のときは通知の届く人数を、⌂ のときはだれにも通知しないことを出す。
根拠: Issue #326 (板 2-5、design-1.md 5 章)

#### Scenario: 返事待ちから書く
- **WHEN** Asana のタスクに付いた返事待ちで `c` を押し、文を書いて `enter` を押す
- **THEN** ローカルの会話に発言が増え、outbox には何も積まれない

#### Scenario: 改行を貼る
- **WHEN** 改行を含む文を書く窓に貼る
- **THEN** 送られずに、改行ごと欄に入る

### Requirement: 上げる確認で設定した語を知らせる
ローカルのタスク・プロジェクト・発言を Asana か GitHub に上げる確認と dry run で、asagao は、設定 `[local] send_warn_words` の語が実際に送る文にあれば、語とある場所を出さなければならない (MUST)。全角と半角、大文字と小文字は区別せず、部分一致で探す。知らせるだけで、送るのを止めず、選べるものを変えない。送らないものにだけある語は出さない。語の設定が空 (既定) なら、出力は今と同じにする。語は 50 個・1 つ 40 文字までで、空の語と制御文字は設定のエラーにする。
根拠: Issue #328 (design-328.md)

#### Scenario: 説明に語がある
- **WHEN** `send_warn_words = ["社内"]` で、説明に「社内向け」とあるタスクを TUI で上げようとする
- **THEN** 確認に「社内」が説明にあると出て、「やめる」が選ばれたまま、「上げる」も選べる

#### Scenario: 送らないコメントにだけある
- **WHEN** 語がローカルのコメントにだけあり、コメントを送らない指定で CLI の `--dry-run` を動かす
- **THEN** 語の知らせは出ない

#### Scenario: 設定していない
- **WHEN** `send_warn_words` を書かずに MCP の `send_to_asana` を `dry_run: true` で呼ぶ
- **THEN** 答えに `warn_words` のキーが無い

### Requirement: Asana のタスクの編集は全部か無しか
Asana のタスクの 1 回の編集 (欄・タグ・カスタムフィールド・依存・フォロワー・プロジェクト) は、全部を書くか、何も書かないかのどちらかでなければならない (MUST)。`write_batch` では 1 件ごとに当てはめる。ローカルのプロジェクトへの結び付けは Asana の編集ではないので別に書くが、MCP の `update_task` で一緒に受けたときは、先に store で書けるかを確かめ (何も書かない)、Asana の編集が通ってから書く。どちらかが断られれば、どちらも書かない。確かめたあとに結び付けだけが書けなかったときは、ほかの変更は受け付けたことと、それがどうなったか (まだ送っていない、など) をエラーに書く。
根拠: Issue #387 (design-task.md 2 章)、リリース前のセキュリティレビュー (2026-12-25)

#### Scenario: 最後の変更だけ断られる
- **WHEN** MCP の `update_task` で名前とタグとプロジェクトを一緒に変え、プロジェクトの変更だけが断られる
- **THEN** エラーになり、名前もタグも変わらず、outbox にも承認待ちにも何も積まれない

#### Scenario: 参照と一緒の編集が断られる
- **WHEN** 期日の無いタスクに、MCP の `update_task` で `start_on` と `add_local_projects` (または `remove_local_projects`) を一緒に渡し、開始日が断られる
- **THEN** エラーになり、ローカルのプロジェクトの参照は増えも減りもせず、outbox にも承認待ちにも何も積まれない

#### Scenario: 参照だけが上限で断られる
- **WHEN** 並べられるローカルのプロジェクトの上限に達したタスクに、`name` と `add_local_projects` を一緒に渡す
- **THEN** エラーになり、名前も変わらない

#### Scenario: 確かめたあとに参照だけが書けない
- **WHEN** 名前の変更を書いたあとで、参照の書き込みだけが失敗する
- **THEN** 名前の変更は残り、エラーに、ほかの変更は受け付けたことと、参照だけが書けなかったことが出る

### Requirement: 確認より多くのサブタスクを消さない
TUI で Asana のタスクを消すとき (1 件でも、印を付けてまとめてでも)、確認のあとにサブタスク (孫も数える) が増えていれば、そのタスクの削除を積まずに理由を出す (MUST)。比べることと積むことは同じトランザクションで行う。減っていれば、そのまま消す。
根拠: 確認で見せていないものを消さないため

#### Scenario: 確認のあとに同期でサブタスクが増える
- **WHEN** Asana のタスクを消す確認を開いているあいだに、同期がそのタスクのサブタスクを 1 件取り込み、利用者が「削除する」を選ぶ
- **THEN** outbox に何も積まれず、サブタスクが増えていたと出る。もう一度消すと、今の件数で確認が出る

## 未確認

- TUI の期日の選択 (tui/pickers.go:83) の不正な入力を確かめるテスト。
- 名前が空のタスク作成が断られることを、入り口のテストでは確かめていない (コードは store/outbox.go:261-262)。
- オフラインでのプロジェクト作成で outbox が空のままかを確かめるテスト (TestProjectCommandsOffline はエラーになることだけを見ている)。

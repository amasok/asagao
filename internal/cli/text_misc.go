package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of the smaller commands (reset.go, taskops.go, brief.go, timetracking.go,
// sections.go, fields.go, inbox.go, searches.go, context.go, ask.go, tui.go, redact.go,
// quickadd.go, pr.go) (#184, design 3 章).

// mcp.go: --allow-write (Issue #188)
var (
	tMCPReadOnlyAllowWrite = i18n.New("--read-only と --allow-write は一緒に使えません", "--read-only and --allow-write cannot be used together")
	tMCPReadOnlyPullOnly   = i18n.New("--read-only と --pull-only は一緒に使えません。--read-only も何も送りません。書き込みの道具が要るなら --pull-only だけを、要らないなら --read-only だけを付けてください",
		"--read-only and --pull-only cannot be used together: --read-only sends nothing either. Give --pull-only alone to keep the write tools, or --read-only alone to have none")
	tMCPUnknownFields = i18n.New("注意: --allow-write の欄 %s は、キャッシュのどのプロジェクトにもありません (名前の書き間違いかもしれません。まだ取り込んでいないだけなら、そのままで構いません)",
		"warning: --allow-write names fields no project in the local data has: %s (a typo? if they are just not synced yet, this is fine)")
	// --tool-prefix (Issue #258, design.md 1): said once when the server starts with it
	tMCPToolPrefixNotice = i18n.New("asagao mcp: 道具の名前は %[1]s<道具> です (例: %[1]sadd_comment)。許可の決まり (allow・deny・ask) をこの名前に書き直し、asagao hook allow-local-only にも --tool-prefix を渡してください。",
		"asagao mcp: tool names are %[1]s<tool> (e.g. %[1]sadd_comment). Rewrite the permission rules (allow, deny, ask) for them, and pass --tool-prefix to asagao hook allow-local-only.")
	tMCPAllowWritePrefixed = i18n.New("%w (--allow-write には --tool-prefix を付けない名前を書きます: %s)",
		"%w (--allow-write takes the name without --tool-prefix: %s)")
	// --tools (Issue #314, design.md 2.2, 3.2)
	tMCPToolsPrefixed   = i18n.New("--tools には接頭辞を付けない名前を書きます: %s", "--tools takes the name without --tool-prefix: %s")
	tMCPToolsAllowAdded = i18n.New("asagao mcp: --allow-write の %s を一覧に足しました (組 %s)", "asagao mcp: listed %s, as --allow-write names it (group %s)")
	tMCPToolsNoCore     = i18n.New("asagao mcp: core の組を出していません (%s などが無いサーバーです)",
		"asagao mcp: the core group is not listed (this server has no %s and the like)")
	tMCPToolsCoreLacks = i18n.New("asagao mcp: core の組の道具のうち、%s だけを出していません",
		"asagao mcp: the tools of the core group are listed, except %s")
	tMCPToolsSep = i18n.New("・", ", ")
)

// reset.go
var (
	tResetUnsent = i18n.New("Asana に送っていない変更が %d 件あり、初期化すると消えます。"+
		"消した変更の内容は、初期化の後も `asagao outbox discarded` で確認できます（JSON ファイルにも自動でバックアップします）。"+
		"今の内容は `asagao outbox list` で見られます",
		"Changes not sent to Asana yet: %d. A reset deletes them. "+
			"What was deleted can still be seen with `asagao outbox discarded` after the reset (it is also backed up to a JSON file automatically). "+
			"See them now with `asagao outbox list`")
	hResetUnsent   = i18n.New("よろしければ --yes を付けて実行してください", "Run it with --yes to go ahead")
	tResetBusy     = i18n.New("別の asagao が同期・送信中のため初期化できません。終わってからやり直してください", "another asagao is syncing or sending, so it cannot be reset; try again when it is done")
	tResetDone     = i18n.New("キャッシュを初期化しました。次の `asagao sync` で、ログイン中のアカウントのデータを取り込みます", "Reset the local data. The next `asagao sync` brings in the data of the logged-in account")
	tResetBackup   = i18n.New("消す前に、未送信の変更 %d 件と破棄した変更の記録を書き出しました: %s", "Before deleting, wrote out the unsent changes (%d) and the record of discarded changes: %s")
	tResetDiscards = i18n.New("消した変更の内容は `asagao outbox discarded` でも確認できます", "What was deleted can also be seen with `asagao outbox discarded`")
)

// auth.go: what a logout says of the local data
var (
	tLogoutChatsLeft = i18n.New("注意: エージェントとの会話と頼みごとを消せませんでした（%s）。`asagao reset` で消してください（会話だけなら `asagao chat list` で確かめ、`asagao chat delete <id>`）",
		"Note: the conversations with the agent and the requests to it could not be deleted (%s). Delete them with `asagao reset` (the conversations alone: see them with `asagao chat list`, and delete them with `asagao chat delete <id>`)")
	tLogoutStays = i18n.New("タスクのキャッシュ・添付・控え（backups/）は、このコンピューターに残っています。\n"+
		"キャッシュと添付を消すには `asagao reset` を実行してください（未送信の変更の控えは backups/ に書きます）",
		"The cached tasks, the attachments and the backups (backups/) stay on this computer.\n"+
			"To delete the cache and the attachments, run `asagao reset` (the changes not sent yet are written to backups/ first)")
)

// taskops.go
var (
	tDeleteName     = i18n.New("「%s」", "\"%s\"")
	tDeleteSubtasks = i18n.NewN("%sとサブタスク %d 件", "%s and %d subtask", "%s and %d subtasks")
	tDeleteQueued   = i18n.NewN("%s（未送信の変更 %d 件も消えます）", "%s (its %d unsent change goes too)", "%s (its %d unsent changes go too)")
	// (an error of yesError: what it does, and the hint how to go ahead)
	tDeleteDeskAsk   = i18n.New("ローカルの%sを削除します", "this deletes the local %s")
	hDeleteDeskAsk   = i18n.New("よろしければ --yes を付けて実行してください（消したものは TUI の「ローカルの動き」から戻せます）", "run it with --yes to go ahead (it can be put back from \"Local activity\" in the TUI)")
	tDeleteAsk       = i18n.New("%sを削除します", "this deletes %s")
	hDeleteAsk       = i18n.New("よろしければ --yes を付けて実行してください（--dry-run で、積まれる変更を確かめられます）", "run it with --yes to go ahead (--dry-run shows the changes that would be queued)")
	tDeleted         = i18n.New("削除しました: %s", "Deleted: %s")
	tParentOneOf     = i18n.New("親タスクと --none は、どちらか一方だけ指定してください", "give either a parent task or --none, not both")
	tParentWhich     = i18n.New("親タスクの gid か --none を指定してください", "give the parent task's gid or --none")
	tParentSet       = i18n.New("親タスクを付け替えました", "Changed the parent task")
	tParentRemoved   = i18n.New("親タスクから外しました", "Removed it from its parent task")
	tStaleCache      = i18n.New("（Asana から取れなかったため、キャッシュの内容です: %s）", "(could not reach Asana, so this is the cache: %s)")
	tNoChange        = i18n.New("変更はありません", "No changes")
	tFileOrEdit      = i18n.New("--file と --edit は一緒に使えません", "--file and --edit cannot be used together")
	tBriefChanged    = i18n.New("ブリーフを変更しました", "Changed the brief")
	tBriefDeleted    = i18n.New("ブリーフを削除しました", "Deleted the brief")
	tBriefTitle      = i18n.New("タイトル: %s", "Title: %s")
	tBriefForbidden  = i18n.New("このプロジェクトのブリーフは Asana から取得できません（プランにないか、権限がないか、API がプレビューのため）", "this project's brief cannot be fetched from Asana (not in the plan, no permission, or the API is a preview)")
	tBriefNotYet     = i18n.New("ブリーフはまだ取得していません（オンラインで、もう一度実行してください）", "the brief is not fetched yet (run it again online)")
	tBriefNone       = i18n.New("ブリーフはありません（--title・--file・--edit で作れます）", "No brief (--title, --file or --edit makes one)")
	tBriefUnsent     = i18n.New("（ブリーフの変更がまだ Asana に送られていません）", "(the brief's changes are not sent to Asana yet)")
	tEditorFailed    = i18n.New("エディタがエラーで終了しました（内容は %s に残っています）: %w", "the editor ended with an error (the text is kept in %s): %w")
	tBriefDryRunKept = i18n.New("--dry-run なので保存していません。書いた内容は %s に残しました（--file で渡せます）", "--dry-run: not saved. What you wrote is kept in %s (it can be given with --file)")
	tBriefNotSaved   = i18n.New("ブリーフを保存できませんでした（内容は %s に残っています）: %w", "the brief was not saved (the text is kept in %s): %w")
	tTimeLogged      = i18n.New("作業時間を記録しました", "Logged the time")
	tTimeWhich       = i18n.New("--duration か --date を指定してください", "give --duration or --date")
	tTimeEdited      = i18n.New("作業時間を直しました", "Changed the time entry")
	tTimeDeleted     = i18n.New("作業時間の記録を削除しました", "Deleted the time entry")
	tTimeDuration    = i18n.New("%w", "duration: %w") // the Japanese reason already starts with 時間 (#211)
	tTimeNone        = i18n.New("作業時間の記録はありません", "No time entries")
	tTimeColDate     = i18n.New("日付", "Date")
	tTimeColDuration = i18n.New("時間", "Duration")
	tTimeColBy       = i18n.New("記録した人", "By")
	tTimeColProject  = i18n.New("プロジェクト", "Project")
	tTimeUnsent      = i18n.New("未送信", "unsent")
	tTimeTotal       = i18n.New("合計 %s（%d 件）", "Total %s (%d)")
)

// sections.go and fields.go
var (
	tSectionCreated     = i18n.New("セクションを作りました: %s", "Created the section: %s")
	tSectionDeskAsk     = i18n.New("ローカルのセクション「%s」を削除します", "this deletes the local section \"%s\"")
	tSectionAsk         = i18n.New("セクション「%s」を削除します。Asana でも取り消せません", "this deletes the section \"%s\", and Asana cannot undo it either")
	hYesFirst           = i18n.New("よろしければ --yes を付けて実行してください（--dry-run で確かめられます）", "run it with --yes to go ahead (--dry-run shows it first)")
	tSectionDeleted     = i18n.New("セクションを削除しました: %s", "Deleted the section: %s")
	tSectionMoved       = i18n.New("セクションを並べ替えました: %s", "Moved the section: %s")
	tTagRenamed         = i18n.New("タグの名前を変えました: %s", "Renamed the tag: %s")
	tTagRecolored       = i18n.New("タグの色を変えました: %s", "Changed the tag's color: %s")
	tTagAsk             = i18n.NewN("タグ「%s」を削除します（このキャッシュにあるタスクでは %d 件から外れます）。Asana でも取り消せません", "this deletes the tag \"%s\" (it comes off %d task in this cache), and Asana cannot undo it either", "this deletes the tag \"%s\" (it comes off %d tasks in this cache), and Asana cannot undo it either")
	tTagDeleted         = i18n.NewN("タグを削除しました: %s（キャッシュにあるタスク %d 件から外しました）", "Deleted the tag: %s (took it off %d task in the cache)", "Deleted the tag: %s (took it off %d tasks in the cache)")
	tMyTasksSectionsNot = i18n.New("マイタスクのセクションはまだ分かりません（同期のあとに表示します）", "My Tasks' sections are not known yet (shown after a sync)")
	tFieldRemoveAsk     = i18n.New("フィールドを外すと、このプロジェクトのタスクからそのフィールドと値が外れます", "removing a field takes it and its values off this project's tasks")
	hFieldRemoveAsk     = i18n.New("外すには --yes を付けてください（--dry-run で何が変わるか確かめられます）", "add --yes to remove it (--dry-run shows what changes)")
	tFieldAdded         = i18n.New("「%s」を追加しました", "added \"%s\"")
	tFieldRemoved       = i18n.New("「%s」を外しました", "removed \"%s\"")
	tFieldDone          = i18n.New("カスタムフィールド%s", "Custom fields: %s")
	tFieldAddable       = i18n.New("[追加できるフィールド]", "[fields that can be added]")
	tFieldImportant     = i18n.New("[重要]", "[important]")
	tFieldUnsent        = i18n.New("[未送信]", "[unsent]")
	tFieldNone          = i18n.New("カスタムフィールドはありません（--all でワークスペースのフィールドも表示）", "No custom fields (--all shows the workspace's fields too)")
	tFieldNoneAll       = i18n.New("カスタムフィールドはありません", "No custom fields")
	tFieldNonePlan      = i18n.New("無料プランでは、プロジェクトのフィールド設定を読めません（Asana が 402 を返しました）", "A free plan cannot read the project's custom field settings (Asana answered 402)")
)

// inbox.go, searches.go, context.go
var (
	tInboxRecent      = i18n.New("最近の更新（直近 %d 日）:", "Recent updates (the last %d days):")
	tInboxCount       = i18n.New("%d 件（未読 %d 件）", "%d (%d unread)")
	tInboxWhich       = i18n.New("通知の ID を指定してください（すべて既読にするなら --all）", "give the notification IDs (--all to mark them all read)")
	tInboxAlreadyRead = i18n.New("すでに既読です", "Already read")
	tInboxAlreadyNew  = i18n.New("すでに未読です", "Already unread")
	tInboxMarkedRead  = i18n.NewN("%d 件を既読にしました", "Marked %d read", "Marked %d read")
	tInboxMarkedNew   = i18n.NewN("%d 件を未読にしました", "Marked %d unread", "Marked %d unread")
	tInboxNone        = i18n.New("通知はありません", "No notifications")
	tSearchForce      = i18n.New("%w（上書きするには --force）", "%w (--force to overwrite it)")
	tSearchSaved      = i18n.New("保存しました: %s", "Saved: %s")
	tSearchOneOf      = i18n.New("--open・--completed・--all はどれか 1 つだけ指定してください", "give only one of --open, --completed and --all")
	tSearchNone       = i18n.New("保存した検索はありません（asagao searches save <名前> で保存）", "No saved searches (asagao searches save <name> saves one)")
	tSearchNoCond     = i18n.New("（条件なし: 自分の未完了のタスク）", "(no conditions: my open tasks)")
	tSearchDeleted    = i18n.New("削除しました: %s", "Deleted: %s")
	tSearchLimit      = i18n.New("--limit: 0 以上を指定してください", "--limit: give 0 or more")
	tViewNone         = i18n.New("ビューはありません（asagao views save <名前> --project <プロジェクト> で保存）", "No views (asagao views save <name> --project <project> saves one)")
	tViewRenamed      = i18n.New("ビュー「%s」の名前を「%s」に変えました", "Renamed the view “%s” to “%s”")
	tViewNoCond       = i18n.New("（条件なし: 未完了のタスクをセクションごとに）", "(no conditions: open tasks by section)")
	tViewMissing      = i18n.New("(キャッシュに無い)", "(not in the cache)")
	tViewLocal        = i18n.New("(ローカル)", "(local)")
	tViewDeskMissing  = i18n.New("(ありません)", "(not found)")
	tViewDeskSent     = i18n.New("(上げました)", "(sent to Asana)")
	tViewNeedProject  = i18n.New("--project を指定してください（ビューはプロジェクトごと）", "give --project (views belong to a project)")
	tViewWithFilters  = i18n.New("--view は %s と一緒に使えません（条件はビューのもの）", "--view cannot be used with %s (the view has the conditions)")
	tViewSubtasks     = i18n.New("--view と --include-subtasks は一緒に使えません", "--view and --include-subtasks cannot be used together")
	tViewWhere        = i18n.New("--view と --where は一緒に使えません（どのタスクかはビューの where のもの。変えるには、ほかの条件もすべて付けて asagao views save <名前> --where … --force）", "--view cannot be used with --where (the view's where says whose tasks; to change it, save the view again with all its conditions: asagao views save <name> --where … --force)")
	tContextNone      = i18n.New(".asana.json はありません（このフォルダから、リポジトリのルートまで）", "No .asana.json (from this folder up to the repository's root)")
	tContextError     = i18n.New("%s: %s（%s）", "%s: %s (%s)")
	tContextProject   = i18n.New("プロジェクト", "Project")
	tContextSection   = i18n.New("セクション", "Section")
	tContextTask      = i18n.New("タスク", "Task")
	tContextDone      = i18n.New("[完了]", "[done]")
	tContextOpen      = i18n.New("[未完了]", "[open]")
	tContextDue       = i18n.New("期日 %s", "due %s")
)

// ask.go, tui.go, redact.go, quickadd.go, pr.go
var (
	tAskNoQuestion = i18n.New("質問を書いてください (引数か標準入力で)", "write a question (as an argument or on standard input)")
	tAskTooLong    = i18n.New("質問は %d 文字までです", "a question is up to %d characters")
	tAskNoAgent    = i18n.New("[agent] を使えません", "[agent] cannot be used")
	tAskCut        = i18n.New("注意: 答えが大きいので 64 KiB で切りました", "note: the answer was large, so it was cut at 64 KiB")
	tAskStale      = i18n.New("注意: Asana から取れなかったので、キャッシュの内容で聞きます (%s)", "note: could not reach Asana, so the cache is asked about (%s)")
	// the conversations with the agent (Issue #262): ask.go and chat.go
	tChatNoLast     = i18n.New("続ける会話がないので、新しい会話にします", "no conversation to go on with: starting a new one")
	tChatNotKept    = i18n.New("答えは出しましたが、会話に残せませんでした: %s", "the answer was printed, but could not be kept in the conversation: %s")
	tChatMovedGone  = i18n.New("会話 %s は待つあいだに消えていたので、新しい会話にしました", "conversation %s was deleted meanwhile, so a new one was started")
	tChatMovedFull  = i18n.New("会話 %s は待つあいだにいっぱいになったので、新しい会話にしました", "conversation %s got full meanwhile, so a new one was started")
	tChatKept       = i18n.New("会話 %s の %d 回目に残しました (続けるときは --chat %[1]s)", "kept as turn %[2]d of conversation %[1]s (go on with --chat %[1]s)")
	tChatDryRun     = i18n.New("--dry-run なので会話には残しません", "--dry-run: not kept in a conversation")
	tChatNone       = i18n.New("会話はありません", "no conversations")
	tChatTurns      = i18n.New("%d 回", "%d turns")
	tChatMarked     = i18n.New("印の %d 件", "%d marked")
	tChatTurnHead   = i18n.New("── %d 回目 (%s、%s) ──", "── turn %d (%s, %s) ──")
	tChatQuestion   = i18n.New("質問:", "Question:")
	tChatAnswer     = i18n.New("答え:", "Answer:")
	tChatCutNote    = i18n.New("(答えは 64 KiB で切ってあります)", "(the answer was cut at 64 KiB)")
	tChatNoTurn     = i18n.New("会話 %s に %d 回目はありません", "conversation %s has no turn %d")
	tChatDeleted    = i18n.New("会話 %s を消しました", "deleted conversation %s")
	tChatBothKinds  = i18n.New("--task と --project は一緒に使えません", "--task and --project cannot be used together")
	tAgentSharedDir = i18n.New("共有フォルダ", "shared folder")
	tKeysExample    = i18n.New("config.toml の例:\n\n[keys]\ncomplete = \"ctrl+x\"\ndue = [\"D\", \"ctrl+t\"]\n\n使える操作名:", "An example of config.toml:\n\n[keys]\ncomplete = \"ctrl+x\"\ndue = [\"D\", \"ctrl+t\"]\n\nAction names:")
	tKeysConflict   = i18n.New("注意: %s", "note: %s")
	tRedactWith     = i18n.New("--redact は --json か --output と一緒に使ってください", "--redact goes with --json or --output")
	tQuickDue       = i18n.New("--quick: 期日が --due と名前の両方で指定されています", "--quick: the due date is given both by --due and in the name")
	tQuickAssignee  = i18n.New("--quick: 担当が --assignee と名前の両方で指定されています", "--quick: the assignee is given both by --assignee and in the name")
	tQuickMarksKept = i18n.New("ローカルのタスクには担当とタグを付けられないので、@ と # は名前に残しました", "a local task has no assignee or tags, so the @ and # words were kept in its name")
	tQuickTypeKept  = i18n.New("ローカルのタスクはタスクとマイルストーンだけを選べるので、type: は名前に残しました", "a local task can be a task or a milestone only, so type: was kept in its name")
	tQuickType      = i18n.New("--quick: 種類が --type と名前の両方で指定されています", "--quick: the type is given both by --type and in the name")
	tQuickRead      = i18n.New("読み取り: %s", "Read: %s")
	tPRLinked       = i18n.New("PR をタスクに結び付けました", "Linked the PR to the task")
	tPRUnlinked     = i18n.New("PR とタスクの結び付けを外しました", "Unlinked the PR from the task")
	tPRLinkDone     = i18n.New("%s（%s → タスク %s）", "%s (%s → task %s)")
)

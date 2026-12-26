package mcpserver

import "github.com/amasok/asagao/internal/i18n"

// The errors of the tools for wrong arguments and what cannot be done, in the server's
// language (addTool words them with Server.Lang; #184 段 13). The names of the arguments
// (custom_fields, dry_run, ...) stay as they are.

// Arguments that do not go together, or are missing.
var (
	tErrNoTaskGID          = i18n.New("タスクがありません (タスクの gid)", "no task (the task's gid)")
	tErrNoProject          = i18n.New("プロジェクトがありません (プロジェクトの gid か名前)", "no project (the project's gid or name)")
	tErrAskScope           = i18n.New("ask_task の範囲は task か tree です (プロジェクトは ask_project)", "ask_task's scope is task or tree (ask_project asks about a project)")
	tErrApplyTurn          = i18n.New("turn (回の番号、1 から) を指定してください", "give turn (the turn's number, from 1)")
	tErrChatNoLast         = i18n.New("範囲 %s・相手 %s の会話はまだありません (chat を外すと新しく聞けます)", "there is no conversation of scope %s about %s yet (leave chat out to ask a new question)")
	tErrBriefDeleteWith    = i18n.New("delete は title・markdown と一緒には使えません", "delete cannot be given with title or markdown")
	tErrBriefNothing       = i18n.New("変えるものがありません: title・markdown・delete のどれかを渡してください", "nothing to update: pass title, markdown or delete")
	tErrDeskNothing        = i18n.New("変えるものがありません: name・notes・color・archived のどれかを渡してください", "nothing to update: pass name, notes, color or archived")
	tErrFieldsNothing      = i18n.New("変えるものがありません: add か remove を渡してください", "nothing to update: pass add or remove")
	tErrFieldHas           = i18n.New("%s: プロジェクトにはもうカスタムフィールド %q があります", "%s: the project already has the custom field %q")
	tErrFieldHasNot        = i18n.New("%s: プロジェクトにカスタムフィールド %q はありません", "%s: the project does not have the custom field %q")
	tErrGitHubNothing      = i18n.New("変えるものがありません: custom_fields を渡してください", "nothing to update: pass custom_fields")
	tErrGitHubFieldValue   = i18n.New("custom_fields: %q: GitHub のフィールドの値は文字列・数・null のどれかです", "custom_fields: %q: a GitHub field's value is a string, a number or null")
	tErrGitHubOnlyFields   = i18n.New("GitHub の Project の Item (gh:PVTI_…) で変えられるのはプロジェクトのフィールド (custom_fields) だけです。ほかは GitHub で変えてください", "a GitHub project item (gh:PVTI_…) can only have its project fields changed (custom_fields); the rest is changed on GitHub")
	tErrMarkWhich          = i18n.New("gids か all=true を渡してください", "pass gids or all=true")
	tErrNameRequired       = i18n.New("name を渡してください", "name is required")
	tErrViewProject        = i18n.New("project を渡してください (ビューはプロジェクトごと)", "project is required (views belong to a project)")
	tErrViewWith           = i18n.New("view は %s と一緒には使えません (条件はビューのもの)", "view cannot be used with %s (the view has the conditions)")
	tErrViewSubtasks       = i18n.New("view は include_subtasks と一緒には使えません", "view cannot be used with include_subtasks")
	tErrViewWhere          = i18n.New(`view と where は一緒に使えません: どのタスクかはビューの where のものです (変えるには、ほかの条件もすべて付けて save_view の where と overwrite: true で保存し直します)`, `view cannot be used with where: the view's where says whose tasks (to change it, save the view again with save_view, all its conditions, where and overwrite: true)`)
	tErrViewOverwrite      = i18n.New("%w (置き換えるには overwrite: true)", "%w (overwrite: true replaces it)")
	tErrQueryRequired      = i18n.New("query を渡してください", "query is required")
	tErrAwaitingWith       = i18n.New("awaiting_reply は %s と一緒には使えません", "awaiting_reply cannot be used with %s")
	tErrSubtasksGroupBy    = i18n.New("include_subtasks は group_by と一緒には使えません", "include_subtasks cannot be used with group_by")
	tErrSubtasksWhere      = i18n.New(`include_subtasks で挙げるのは Asana のタスクだけです: where を外してください (または "asana")`, `include_subtasks lists Asana's tasks only: leave where out (or "asana")`)
	tErrSubtasksNotAsana   = i18n.New("include_subtasks で挙げるのは Asana のタスクだけです。ローカルだけや GitHub のプロジェクトのものは挙げません", "include_subtasks lists Asana's tasks only, not a local-only or GitHub project's")
	tErrGroupByProject     = i18n.New("group_by には project が要ります", "group_by requires project")
	tErrGroupByAsana       = i18n.New("group_by は Asana のプロジェクトにだけ使えます。%s はローカルだけのものです", "group_by works on Asana projects only; %s is local-only")
	tErrRedactGroupBy      = i18n.New("redact は group_by assignee と一緒には使えません (2 段のどちらでも): まとまりに人の名前が付くためです", "redact cannot be used with group_by assignee (at either level): the groups would be named by people")
	tErrLinkLocalTask      = i18n.New("add_local_projects・remove_local_projects は Asana のタスクのものです。ローカルのタスクは move_task で動かしてください", "add_local_projects and remove_local_projects are for an Asana task: use move_task for a local-only task")
	tErrLinksOnlyFailed    = i18n.New("ほかの変更は受け付けました (もう一度渡さないでください)。add_local_projects・remove_local_projects だけが書けませんでした: %w", "the other changes were taken (do not give them again); only add_local_projects / remove_local_projects could not be written: %w")
	tErrLinksOnlyFailedAnd = i18n.New("ほかの変更は受け付けました (もう一度渡さないでください。%s)。add_local_projects・remove_local_projects だけが書けませんでした: %w", "the other changes were taken (do not give them again; %s); only add_local_projects / remove_local_projects could not be written: %w")
	tErrTaskNothing        = i18n.New("変えるものがありません: 変える項目を 1 つ以上渡してください", "nothing to update: pass at least one field to change")
	tErrMyTasksProject     = i18n.New("my_tasks と project は一緒には使えません", "my_tasks and project cannot be used together")
	tErrMyTasksInsert      = i18n.New("insert_before・insert_after は my_tasks と一緒には使えません", "insert_before / insert_after cannot be used with my_tasks")
	tErrLocalProjectTeam   = i18n.New("team: ローカルだけのプロジェクトはチームに入りません (Asana に作るなら local_only を外してください)", "team: a local-only project is in no team (leave out local_only to create it in Asana)")
	tErrProjectName        = i18n.New("name: Asana のプロジェクトの名前はここでは変えられません (変えられるのはローカルだけのプロジェクトの名前だけです)", "name: an Asana project's name cannot be changed here (only a local-only project's)")
	tErrProjectNothing     = i18n.New("変えるものがありません: notes・owner・start_on・due_on・color・archived・add_members・remove_members のどれかを渡してください", "nothing to update: pass notes, owner, start_on, due_on, color, archived, add_members or remove_members")
	tErrProjectFieldsSaved = i18n.New("フィールドは保存して次の同期で送りますが、アーカイブ・メンバーには Asana が要り、つながりません: %w", "the fields were saved locally and will be sent on the next sync, but archiving / members need Asana, which cannot be reached: %w")
	tErrProjectStepFailed  = i18n.New("%s は済みましたが、%s に失敗しました: %w", "%s was applied, but %s failed: %w")
	// the steps of update_project that tErrProjectStepFailed names
	tStepMembers        = i18n.New("メンバーの変更", "members")
	tStepArchive        = i18n.New("アーカイブ", "archive")
	tStepUnarchive      = i18n.New("アーカイブの解除", "unarchive")
	tStepFields         = i18n.New("フィールドの変更 (送信待ち)", "fields (queued)")
	tErrSyncNotLoggedIn = i18n.New("同期できませんでした: Asana にログインしていません。ログインし直すよう利用者に伝えてください (ターミナルで動かす必要があります): %s", "sync failed: not logged in to Asana. Tell the user to log in again (they must run it in a terminal): %s")
	tErrSyncStopped     = i18n.New("同期を止めました: %s", "sync stopped: %s")
)

// Local-only data: sends and copies (desk.go, desk_github.go, desk_thread.go).
var (
	tErrDeskKept            = i18n.New("%w (渡されたものは %s に控えてあります)", "%w (what was given is kept in %s)")
	tErrSendAsanaNotLocal   = i18n.New("send_to_asana に渡せるのはローカルだけの (desk:) タスクかプロジェクトです。%q は違います", "send_to_asana needs a local-only (desk:) task or project; %q is not one")
	tErrSendTaskTeam        = i18n.New("team はローカルだけのプロジェクトを送るときのものです。タスクの送り先は project・parent・my_tasks です", "team is for sending a local-only project; a task goes to project, parent or my_tasks")
	tErrSendProjectArgs     = i18n.New("project・section・parent・my_tasks はタスクを送るときのものです。ローカルだけのプロジェクトは Asana の新しいプロジェクトとして送ります (チームは team で選びます)", "project, section, parent and my_tasks are for sending a task; a local-only project is sent as a new Asana project (team picks its team)")
	tErrSendChanged         = i18n.New("dry_run で見せたもの (プロジェクトなら、作る先のチームも) と違います。dry_run からやり直してください: %w", "it is not what the dry run told (for a project, the team it is made in too); start again from dry_run: %w")
	tErrSendProjectSubtasks = i18n.New("include_subtasks: ローカルだけのプロジェクトは、タスクとサブタスクをすべて連れて送ります", "include_subtasks: a local-only project is sent with all of its tasks and subtasks")
	tErrSendProjectAsana    = i18n.New("ローカルだけのプロジェクトを送るには Asana が要ります: %w", "sending a local-only project needs Asana: %w")
	tErrCopyLocalAlready    = i18n.New("copy_to_local に渡せるのは Asana のタスクです。%s はもうローカルだけのものです", "copy_to_local needs an Asana task; %s is local-only already")
	tErrCopyGitHub          = i18n.New("copy_to_local に渡せるのは Asana のタスクです。%s は GitHub のもの (読むだけ) です", "copy_to_local needs an Asana task; %s is GitHub's (read only)")
	tErrSendGitHubNotLocal  = i18n.New("send_to_github に渡せるのはローカルだけの (desk:) タスクです。%q は違います", "send_to_github needs a local-only (desk:) task; %q is not one")
	tErrSendGitHubProject   = i18n.New("project を渡してください: 送り先の GitHub の Project (owner/number) です", "project is required: the GitHub project (owner/number) to send it to")
	tErrSendGitHubTaskOnly  = i18n.New("send_to_github で送るのはローカルだけのタスクで、プロジェクトは送れません", "send_to_github sends a local-only task, not a project")
	tErrConfirmNotDryRun    = i18n.New("confirm は送るときのもので、下見 (dry run) には使いません", "confirm is for the send, not for a dry run")
	tErrSendAsanaConfirm    = i18n.New(
		"この confirm では送れません (10 分を過ぎた、別のタスクのもの、または dry_run のときと引数が違います)。何も送っていません。send_to_asana を dry_run: true で呼び直し、送るものを利用者に見せてから、同じ引数と返ってきた confirm で送ってください",
		"this confirm does not let the send through (older than 10 minutes, given for another task, or the arguments are not those of its dry run). Nothing was sent. Call send_to_asana with dry_run: true again, show the user what would be sent, then send with the same arguments and the confirm it returned")
	tErrSendGitHubNothing  = i18n.New("send_to_github: 送るものがありません", "send_to_github: nothing to send")
	tErrConfirmGitHubFirst = i18n.New(
		"先に send_to_github を dry_run: true で呼び、送るものを利用者に見せてから、同じ引数と返ってきた confirm でもう一度呼んでください (confirm は 10 分のあいだ 1 回だけ使え、送るものが変わると使えなくなります)",
		"call send_to_github with dry_run: true first, show the user what would be sent, then call it again with the same arguments and the confirm it returned (a confirm lasts 10 minutes, is used once, and is no longer valid when what would be sent changed)")
	tErrCommentDryRunConfirm = i18n.New("dry_run と confirm は一緒には使えません: 先に dry_run、そのあと返ってきた confirm で送ってください", "dry_run and confirm do not go together: dry_run first, then send with its confirm")
	tErrCommentConfirmFirst  = i18n.New("先に send_comment_to_asana を dry_run で呼び、送るものを利用者に見せてから、返ってきた confirm で送ってください", "call send_comment_to_asana with dry_run first, show the user what would be sent, then send with the confirm it returned")
)

// The confirm of custom field changes (fieldconfirm.go).
var (
	tErrFieldCallOthers = i18n.New("dry_run と confirm に渡せるのは custom_fields と append_custom_fields だけです: ほかの変更は別に呼んでください", "dry_run and confirm take custom_fields and append_custom_fields only: make the other changes in another call")
	tErrDryRunConfirm   = i18n.New("dry_run と confirm は一緒には使えません: 先に dry_run を呼び、返ってきたトークンで confirm してください", "dry_run and confirm cannot be used together: call dry_run first, then confirm with the token it returned")
	tErrConfirmEmpty    = i18n.New("confirm が空です: dry_run が返したトークンを渡してください (確かめずに書くなら confirm を外してください)", "confirm is empty: pass the token dry_run returned (or leave confirm out to write without one)")
	tErrFieldConfirm    = i18n.New(
		"confirm が合いません: フィールドの前か後の値が、下見で見せたものと違います (誰かが変えたか、引数が違います)。何も書いていません。dry_run からやり直してください",
		"confirm does not match: a field's before or after is not what the dry run showed (someone changed it, or the arguments differ). Nothing was written; call dry_run again")
	tErrGitHubFieldCall = i18n.New("dry_run・confirm・append_custom_fields は GitHub の Project の Item (gh:PVTI_…) には使えません", "dry_run, confirm and append_custom_fields are not for a GitHub project item (gh:PVTI_…)")
	tErrFieldNothing    = i18n.New("変えるものがありません: custom_fields か append_custom_fields を渡してください", "nothing to update: pass custom_fields or append_custom_fields")
)

// Files: uploads and out (upload.go, out.go, open_*.go, opened_name_*.go).
var (
	tErrUploadUnconfirmed = i18n.New("upload_attachment: ファイルシステムがファイルの名前とフォルダーを教えなかったので、アップロードできません (先にこの Mac のフォルダーへファイルを写してください)", "upload_attachment: the file system did not tell the name and folder of the file, so it cannot be uploaded (copy the file to a folder on this Mac first)")
	tErrUploadChanged     = i18n.New("upload_attachment: 確かめているあいだにファイルが変わりました。やり直してください", "upload_attachment: the file was changed while it was being checked; try again")
	tErrHardLink          = i18n.New("upload_attachment: ハードリンクが 2 つ以上あるファイルはアップロードできません (代わりにファイルを写してください)", "upload_attachment: files with more than one hard link cannot be uploaded (copy the file instead)")
	tErrUploadAbsolute    = i18n.New("upload_attachment: 絶対パスを渡してください (渡されたのは %q)", "upload_attachment: pass an absolute path (got %q)")
	tErrUploadOwnFiles    = i18n.New("upload_attachment: asagao 自身のファイル (設定・トークン・store・キャッシュ) はアップロードできません", "upload_attachment: files of asagao itself (config, token, store, cache) cannot be uploaded")
	tErrUploadHidden      = i18n.New(`upload_attachment: 隠しファイルと隠しフォルダーの中のファイル (名前が "." で始まるもの) はアップロードできません`, `upload_attachment: hidden files and files in hidden folders (names starting with ".") cannot be uploaded`)
	tErrUploadNotAllowed  = i18n.New(
		"upload_attachment: %s はアップロードを許したフォルダー (%s) にありません。そのどれかへファイルを移すか、asagao の config.toml の [mcp] の upload_dirs にフォルダーを足すよう、利用者に頼んでください",
		"upload_attachment: %s is not in a folder that allows uploads (%s). Ask the user to move the file to one of them, or to add its folder to upload_dirs under [mcp] in asagao's config.toml")
	tErrNoOutDir      = i18n.New("out は使えません: 利用者が asagao mcp --out-dir <フォルダー> (これらのファイル専用のフォルダー) でサーバーを起こす必要があります", "out is not available: the user has to start the server with asagao mcp --out-dir <folder> (a folder only for these files)")
	tErrNotAbsoluteTo = i18n.New("ファイルへの絶対パスではありません", "not an absolute path to a file")
	tErrNotAsanaTask  = i18n.New(
		"gid %s は Asana のタスクのものではありません: ローカルの会話は Asana のタスクに付きます (ローカルだけのタスクのコメントは add_comment で足します)",
		"gid %s is not an Asana task's: a local thread hangs on an Asana task (a local-only task's comments are added with add_comment)")
)

// `asagao mcp --allow-write` (Issue #188, allow.go): the values it refuses when the server
// starts, and the refusal of a write it does not allow.
var (
	tErrAllowEmpty    = i18n.New("--allow-write %q: 空です。書き込みの道具の名前を書いてください", "--allow-write %q: empty; write the name of a write tool")
	tErrAllowNotWrite = i18n.New("--allow-write %q: 書き込みの道具ではありません。書ける道具: %s (%d 個)", "--allow-write %q: not a write tool. Write tools: %s (%d)")
	tErrAllowRead     = i18n.New("--allow-write %q: 読み取りの道具です。読み取りの道具は許さなくても使えます", "--allow-write %q: a read tool; read tools can be used without being allowed")
	tErrAllowSync     = i18n.New("--allow-write %q: sync (送るのと取り込むの) は許さなくても使えます。何も送らせないなら --pull-only で起動してください (呼ぶたびに決めるなら sync の引数 pull_only)",
		"--allow-write %q: sync (sending and fetching) can be used without being allowed; to send nothing, start the server with --pull-only (or give sync pull_only on each call)")
	// --pull-only (Issue #272, design.md 3.2)
	tErrAllowPullOnlyHidden = i18n.New("--allow-write %q: %s は --pull-only では使えません (outbox を通らずにすぐ Asana に書くため)",
		"--allow-write %q: %s cannot be used with --pull-only (it writes Asana at once, not through the outbox)")
	tErrPullOnlyHidden = i18n.New(
		"この MCP サーバー (--pull-only) では %s を使えません。outbox を通らずにすぐ Asana に書く道具で、このサーバーは何も送らないためです。何も書いていません。この変更が要るなら、利用者に頼んでください。",
		"%s cannot be used on this server (--pull-only): it writes Asana at once, not through the outbox, and this server sends nothing. Nothing was written. Ask the user if this change is needed.")
	tErrPullOnlyDrop = i18n.New(
		"この MCP サーバー (--pull-only) では resolve_outbox の %s を使えません。積まれた変更を送らずに捨てるためです。何も変えていません。捨てるかどうかは、利用者が TUI か `asagao outbox` で決めます。",
		"resolve_outbox's %s cannot be used on this server (--pull-only): it drops a queued change without sending it. Nothing was changed. The user decides whether to drop it, in the TUI or with `asagao outbox`.")
	tErrAllowGitHubOnly = i18n.New("--allow-write %q: GitHub の Item の欄 (gh:) を書けるのは custom_fields だけです",
		"--allow-write %q: a GitHub item's field (gh:) can be given to custom_fields only")
	tErrAllowUnknownArg = i18n.New("--allow-write %q: update_task に %q という引数はありません。指定できる引数: %s",
		"--allow-write %q: update_task has no argument %q. Arguments that can be given: %s")
	tErrAllowNoFields = i18n.New(`--allow-write %q: "=" の後ろ (欄の名前) を書けるのは custom_fields と append_custom_fields だけです`,
		`--allow-write %q: only custom_fields and append_custom_fields take field names after "="`)
	tErrAllowArgsUpdateOnly = i18n.New("--allow-write %q: 引数で絞れるのは update_task だけです。%s は道具ごと許してください (--allow-write %s)",
		"--allow-write %q: only update_task can be narrowed to arguments; allow %s whole (--allow-write %s)")
	tErrAllowAlways = i18n.New("--allow-write %q: gid・dry_run・confirm は update_task を許せばいつも使えます。変える引数を書いてください",
		"--allow-write %q: gid, dry_run and confirm can always be used once update_task is allowed; write an argument that changes something")
	// (Issue #313) the references in local projects are written on this computer only
	tErrAllowLocalOnly = i18n.New("--allow-write %q: ローカルだけの引数 (add_local_projects・remove_local_projects) は許可が要りません。update_task のほかの引数を許せば使えます",
		"--allow-write %q: the local-only arguments (add_local_projects, remove_local_projects) need no allowance; they can be used once any argument of update_task is allowed")
	tErrAllowEmptyArg       = i18n.New(`--allow-write %q: ":" の後ろが空です`, `--allow-write %q: nothing after ":"`)
	tErrAllowEmptyFields    = i18n.New(`--allow-write %q: "=" の後ろが空です`, `--allow-write %q: nothing after "="`)
	tErrAllowEmptyField     = i18n.New("--allow-write %q: 空の欄の名前があります", "--allow-write %q: a field name is empty")
	tErrAllowSeparatorAlone = i18n.New("--allow-write %q: append_separator は append_custom_fields を許したときだけ使えます。append_custom_fields も書いてください",
		"--allow-write %q: append_separator works only with append_custom_fields; allow append_custom_fields too")
	tErrAllowMissingAlone = i18n.New("--allow-write %q: add_missing_options は custom_fields を許したときだけ使えます。custom_fields も書いてください",
		"--allow-write %q: add_missing_options works only with custom_fields; allow custom_fields too")
	// A task neither in the cache nor read from Asana: what Asana said too (#236).
	tErrTaskNotFetched = i18n.New("%w。Asana からも読めませんでした: %w", "%w; it could not be read from Asana either: %w")
	// An option an enum field does not have, where options can be added (#236).
	tErrOptionAddMissing = i18n.New("%w（選択肢に足して設定するなら add_missing_options: true）",
		"%w (add_missing_options: true adds it to the field's options and sets it)")
	tErrWriteNotAllowed = i18n.New(
		"この MCP サーバーでは %s を使えません。起動の引数 --allow-write で許されているのは %s だけです。何も書いていません。この変更が要るなら、利用者に頼んでください。",
		"%s is not allowed on this server: it was started with --allow-write, which allows %s only. Nothing was written. Ask the user if this change is needed.")
	tErrArgsNotAllowed = i18n.NewN(
		"%s: この MCP サーバーでは %s を使えません (--allow-write で許されているのは %s)。何も書いていません。",
		"%s: %s is not allowed on this server (--allow-write allows %s). Nothing was written.",
		"%s: %s are not allowed on this server (--allow-write allows %s). Nothing was written.")
	// After tErrArgsNotAllowed, for send_to_asana's include_links (checkIncludeLinks): the
	// values in quotes are --allow-write's, which --tool-prefix does not rename.
	tErrLinksNeed = i18n.New(
		` include_links は並べた Asana のタスクを新しいプロジェクトに入れるので、--allow-write に "move_task"・"update_task:add_projects"・"update_task" のどれかも要ります。要るなら、利用者に頼んでください。`,
		` include_links puts the listed Asana tasks in the new project, so --allow-write must also have one of "move_task", "update_task:add_projects" or "update_task". Ask the user if this is needed.`)
	tErrFieldNotAllowed = i18n.New(
		"%s: この MCP サーバーでは欄 %s (%s) に書けません (--allow-write で許されているのは %s)。何も書いていません。",
		"%s: the custom field %s (%s) is not allowed on this server (--allow-write allows %s). Nothing was written.")
	// --tool-prefix (Issue #258, design.md 1)
	tErrToolPrefixForm = i18n.New("--tool-prefix %q: 使えるのは a-z・0-9・_ だけで、16 文字までです",
		"--tool-prefix %q: use only a-z, 0-9 and _, at most 16 characters")
	tErrToolPrefixCollides = i18n.New("--tool-prefix %[1]q: %[1]s + %[2]s が別の道具の名前 (%[3]s) になります。別の接頭辞にしてください",
		"--tool-prefix %[1]q: %[3]s would also be the name of %[1]s + %[2]s; choose another prefix")
	tAllowNone = i18n.New("なし", "none")
	// how Summary joins the tools, update_task's arguments and their fields
	tAllowListSep  = i18n.New("、", ", ")
	tAllowArgSep   = i18n.New("、", "; ")
	tAllowFieldSep = i18n.New("・", ", ")
)

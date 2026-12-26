package app

import "github.com/amasok/asagao/internal/i18n"

// The words of the desk's use cases (local-only data, sends to Asana and GitHub), in both
// languages (Issue #184). The words for the CLI (CLIText) name its commands and flags; MCP's
// words (English, its tools and arguments) stay as they are.
var (
	tListSep = i18n.New("、", ", ")

	// the words of [local] send_warn_words in what is sent (warnwords.go, Issue #328): the
	// word and where it is
	tWarnWord      = i18n.New("! 「%s」が%sにあります", "! \"%s\" is in %s")
	tWarnMore      = i18n.NewN("。ほか %d 語", "; %d more word", "; %d more words")
	tWarnInName    = i18n.New("名前", "the name")
	tWarnInNotes   = i18n.New("説明", "the notes")
	tWarnInComment = i18n.New("コメント", "a comment")
	tWarnInSection = i18n.New("セクション「%s」の名前", "the name of section \"%s\"")
	tWarnInField   = i18n.New("フィールド「%s」", "the field \"%s\"")
	tWarnOf        = i18n.New("「%s」の%s", "\"%s\": %s")

	// the fields of local-only data, as the CLI says them (cliFields)
	tFieldName             = i18n.New("名前", "name")
	tFieldCompleted        = i18n.New("完了 (complete / reopen)", "completion (complete / reopen)")
	tFieldAssignee         = i18n.New("担当者", "assignee")
	tFieldTags             = i18n.New("タグ", "tags")
	tFieldFollowers        = i18n.New("フォロワー", "followers")
	tFieldLiked            = i18n.New("いいね", "likes")
	tFieldProjects         = i18n.New("ほかのプロジェクト", "other projects")
	tFieldSubtype          = i18n.New("種類", "type")
	tFieldCustomType       = i18n.New("カスタムタイプ", "custom type")
	tFieldCustomTypeStatus = i18n.New("カスタムタイプのステータス", "custom type status")
	tFieldApproval         = i18n.New("承認の状態", "approval status")
	// (both said once: task depend sets both, Issue #296)
	tFieldDependencies = i18n.New("前提 (task depend)", "dependencies (task depend)")
	tFieldDependents   = tFieldDependencies
	tFieldCustomFields = i18n.New("カスタムフィールド", "custom fields")
	tFieldArchived     = i18n.New("アーカイブ (project archive)", "archiving (project archive)")
	tFieldMembers      = i18n.New("メンバー", "members")
	tFlagName          = i18n.New("--name", "--name")
	tFlagNotes         = i18n.New("--notes", "--notes")
	tFlagColor         = i18n.New("--color", "--color")
	tFlagOwner         = i18n.New("--owner", "--owner")
	tFlagDue           = i18n.New("--due", "--due")
	tFlagStart         = i18n.New("--start", "--start")
	tFlagTag           = i18n.New("#タグ", "#tag")

	// the local-only tasks' own assignee (Issue #296)
	tLocalAssigneeWhere = i18n.New("担当の agent・none はローカルのタスクだけの値で、where: %s とは一緒に使えません（where を外すか local・all にしてください）",
		"the assignees agent and none are local-only tasks' own, and cannot be used with where: %s (leave where out, or use local or all)")
	tBlockingWhere = i18n.New("待たれているタスク (blocking・blocking_agent) はローカルのタスクだけを選ぶので、where: %s とは一緒に使えません（where を外すか local・all にしてください）",
		"blocking and blocking_agent select local-only tasks only, and cannot be used with where: %s (leave where out, or use local or all)")
	tBlockingBoth  = i18n.New("blocking と blocking_agent は一緒に使えません（blocking_agent は blocking の一部です）", "blocking and blocking_agent cannot be used together (blocking_agent is a part of blocking)")
	tDepFilterWith = i18n.New("前提の絞り込み (blocked・blocking・blocking_agent) は %s と一緒に使えません", "the dependency filters (blocked, blocking, blocking_agent) cannot be used with %s")

	tDeskTaskFields    = i18n.New("ローカルのタスク %s には %s を設定できません（使えるのは %s）。先に task send で Asana に上げてください", "local-only task %s cannot have %s (it can have %s); send it to Asana with task send first")
	tDeskProjectFields = i18n.New("ローカルのプロジェクト %s には %s を設定できません（使えるのは %s）。先に project send で Asana に上げてください", "local-only project %s cannot have %s (it can have %s); send it to Asana with project send first")
	tDeskAsanaOnly     = i18n.New("この操作は Asana のデータにだけ使えます。%s はローカルだけのデータです（先に task send か project send で Asana に上げてください）", "this works on Asana's data only; %s is local-only (send it to Asana with task send or project send first)")

	tDeskNotSaved      = i18n.New("保存できませんでした (%s)", "could not be saved (%s)")
	tDeskNotSavedKept  = i18n.New("保存できませんでした (%s)。内容は %s に残しました", "could not be saved (%s); what was given was kept in %s")
	tDeskKeepFailed    = i18n.New("上書きされる内容を書き残せなかったため、保存していません: %w", "not saved, as what it would overwrite could not be kept: %w")
	tDeskNotKeptEither = i18n.New("%w (書き残すこともできませんでした: %v)", "%w (it could not be kept either: %v)")

	tDeskNewOption = i18n.New("ローカルのタスクの値のために、Asana のフィールドに選択肢は足せません。今ある選択肢から選んでください", "an option cannot be added to Asana's field for a local-only task's value; choose one of its options")

	// creating a task (desk_route.go)
	tCreateParentProject   = i18n.New("--parent %s は Asana のタスクで、--project %s はローカルのプロジェクトです。両方には入れられません", "--parent %s is an Asana task and --project %s is local-only; a task cannot be in both")
	tCreateParentSection   = i18n.New("--parent %s は Asana のタスクで、--section %s はローカルのセクションです。両方には入れられません", "--parent %s is an Asana task and --section %s is local-only; a task cannot be in both")
	tCreateParentNoLocal   = i18n.New("--parent %s にはローカルのサブタスクを付けられません（付けられるのは、同期した Asana のタスクだけです）", "--parent %s cannot take a local-only subtask (only an Asana task that was synced can)")
	tCreateLocalSubPlace   = i18n.New("--parent %s のローカルのサブタスクには --project・--section を付けません", "a local-only subtask of --parent %s takes no --project nor --section")
	tCreateSectionProject  = i18n.New("--section %s はローカルのセクションで、--project %s は Asana のプロジェクトです。両方には入れられません", "--section %s is local-only and --project %s is in Asana; a task cannot be in both")
	tCreateLocalFields     = i18n.New("ローカルのタスクには %s を設定できません（使えるのは 名前、--notes、--due、--start、--type (タスクかマイルストーン)、--assignee (me・agent・none) と、Asana のプロジェクトかタスクに置くときの --field）。Asana に作るか、作ってから task send で Asana に上げてください", "a local-only task cannot have %s (it can have a name, --notes, --due, --start, --type (task or milestone), --assignee (me, agent or none), and --field when placed in an Asana project or task); create it in Asana, or send it there with task send")
	tCreateSectionNeedsPrj = i18n.New("--section には --project を付けてください（ローカルのセクションや、同期した Asana のセクションの gid なら不要です）", "--section needs --project (unless it is the gid of a local-only section or of a synced Asana section)")
	tCreateSectionNotGID   = i18n.New("--section %q は同期した Asana のセクションの gid ではありません。セクションの名前なら --project を付けてください", "--section %q is not the gid of a synced Asana section; a section name needs --project")
	tCreatePartOfName      = i18n.New("--project: %q に当たるローカルのプロジェクトがありません。Asana のプロジェクトの名前の一部にだけ当たります。Asana のプロジェクトに置くなら、名前をそのまま書くか gid で指定してください", "--project: no local-only project matches %q, and it is only a part of an Asana project's name; give the Asana project's whole name or gid to place the task there")
	tCreateNoProject       = i18n.New("--project: %q に当たるプロジェクトがありません（ローカルのプロジェクトにも、同期した Asana のプロジェクトにも）。project list で確かめてください", "--project: no project matches %q (neither a local-only one nor a synced Asana one); project list shows them")
	tPlacePartOfName       = i18n.New("%q は Asana のプロジェクト「%s」の名前の一部にだけ当たります。ローカルのタスクを置くなら、名前をそのまま書くか gid で指定してください", "%q is only a part of the name of Asana project \"%s\"; give its whole name or gid to place a local-only task there")
	tHereParentProject     = i18n.New("親タスク %s は Asana のタスクで、プロジェクト %s はローカルだけのプロジェクトです。タスクは両方には入れられません", "parent task %s is an Asana task and project %s is local-only; a task cannot be in both")
	tHereNotSentCLI        = i18n.New("%s はまだ Asana に送っていません。送り終えてからローカルのタスクを置いてください", "%s is not in Asana yet; place the local-only task there once it is sent")
	tHereNotSentTUI        = i18n.New("まだ Asana に送っていないところです。同期で送り終えてから、ローカルのタスクを置いてください", "this is not in Asana yet; place the local-only task there once a sync has sent it")
	tHereLocalFields       = i18n.New("ローカルのタスクには %s を付けられません。先に Asana に上げてください", "a local-only task cannot have %s; send it to Asana first")
	tHereSectionProject    = i18n.New("セクション %s はローカルだけのセクションで、プロジェクト %s は Asana のプロジェクトです。タスクは両方には入れられません", "section %s is local-only and project %s is in Asana; a task cannot be in both")
	tHereLocalAssignee     = i18n.New("%s はローカルだけのデータで、Asana のユーザーではありません（担当者は Asana のユーザーにしてください）", "%s is local-only data, not an Asana user (the assignee must be an Asana user)")
	tHereLocalTag          = i18n.New("タグ %s はローカルだけのデータで、Asana のタグではありません", "tag %s is local-only data, not an Asana tag")

	// moving and linking (desk_route.go, relations.go, backends.go)
	tLocalUnderAsana     = i18n.New("ローカルのタスク %s は Asana のタスク %s のサブタスクにできません。task send %s --parent %s で Asana に上げてください", "local-only task %s cannot be a subtask of Asana task %s; send it to Asana with task send %s --parent %s")
	tAsanaUnderLocal     = i18n.New("Asana のタスク %s はローカルのタスク %s のサブタスクにできません。task copy-local でローカルに写してください", "Asana task %s cannot be a subtask of local-only task %s; copy it to the desk with task copy-local")
	tProjectBothPlaces   = i18n.New("プロジェクト %q は Asana のプロジェクトにもローカルのプロジェクトにも当たります: %s（gid で指定してください）", "project %q matches both Asana and local-only projects: %s (give the gid)")
	tDeskDepsHereCLI     = i18n.New("ローカルのタスク %s の前提は asagao task depend で変えてください", "change the dependencies of local-only task %s with asagao task depend")
	tDeskDepsHereTUI     = i18n.New("ローカルのタスクの前提は、まだここでは変えられません (asagao task depend を使ってください)", "the dependencies of a local-only task cannot be changed here yet (use asagao task depend)")
	tSectionNotSentCLI   = i18n.New("セクション %s はまだ Asana に送っていません。送り終えてからローカルのタスクを移してください", "section %s is not in Asana yet; move the local-only task there once it is sent")
	tSectionNotSentTUI   = i18n.New("このセクションはまだ Asana に送っていません。同期で送り終えてから、ローカルのタスクを移してください", "this section is not in Asana yet; move the local-only task there once a sync has sent it")
	tAsanaToLocal        = i18n.New("Asana のタスク %s はローカルの %s に移せません。task copy-local でローカルに写してください", "Asana task %s cannot be moved into local-only %s; copy it to the desk with task copy-local")
	tLocalNextToAsana    = i18n.New("ローカルのタスク %s は Asana のタスク %s の隣に移せません。task send で Asana に上げてください", "local-only task %s cannot be moved next to Asana task %s; send it to Asana with task send")
	tAnchorIsSubtask     = i18n.New("タスク %s はサブタスクです。セクションのタスクの隣に移すか、task parent を使ってください", "task %s is a subtask: move next to a task of a section, or use task parent")
	tBeforeOrAfter       = i18n.New("before と after は片方だけ指定してください", "give only one of before and after")
	tAsanaIntoLocalPrj   = i18n.New("Asana のタスク %s はローカルのプロジェクト %s に入れられません。task copy-local でローカルに写してください", "Asana task %s cannot be put in local-only project %s; copy it to the desk with task copy-local")
	tAsanaDependsOnLocal = i18n.New("Asana のタスク %s とローカルのタスク %s の間に依存関係は付けられません。先に task send で %s を Asana に上げてください", "Asana task %s and local-only task %s cannot depend on each other; send %s to Asana with task send first")
	tLocalToAsana        = i18n.New("ローカルのタスク %s は Asana の %s に移せません。task send で Asana に上げてください", "local-only task %s cannot be moved into Asana %s; send it to Asana with task send")
	tLocalFollower       = i18n.New("%s はローカルだけの gid で、Asana のユーザーではありません。フォロワーには Asana のユーザーを指定してください", "%s is a local-only gid, not an Asana user; a follower must be an Asana user")

	// sending to Asana (desk_send.go, send.go)
	tSendTarget       = i18n.New("行き先は --project・--parent・--my-tasks のどれか 1 つを指定してください", "give one of --project, --parent and --my-tasks as where to send it")
	tSendPlaceGone    = i18n.New("置き先（Asana のプロジェクト・セクション・タスク）が見つからないので、行き先を --project・--parent・--my-tasks で指定してください", "where the task is placed (an Asana project, section or task) is not found; give where to send it with --project, --parent or --my-tasks")
	tSendSectionNeeds = i18n.New("--section には --project を付けてください", "--section needs --project")
	tSendLocalProject = i18n.New("--project %s はローカルのプロジェクトです。Asana のプロジェクトを指定してください（ローカルのプロジェクトごと上げるなら project send）", "--project %s is local-only; give an Asana project (to send the local project itself, use project send)")
	tSendLocalParent  = i18n.New("--parent %s はローカルのタスクです。ローカルのタスクの下に入れるなら task parent を使ってください", "--parent %s is a local-only task; to put the task under it, use task parent")
	tSendNoWorkspace  = i18n.New("--my-tasks にはワークスペースが要ります（ログインして同期してください）: %v", "--my-tasks needs the workspace (log in and sync first): %v")
	tSendNoMe         = i18n.New("--my-tasks には Asana での自分が分かる必要があります（ログインして同期してください）: %v", "--my-tasks needs to know who you are in Asana (log in and sync first): %v")
	tDeskPrjPending   = i18n.New("Asana にプロジェクトができたかを確かめています。次の同期のあとにもう一度試してください", "checking whether the project was made in Asana; try again after the next sync")
	tDeskSendChanged  = i18n.New("確認したあとに中身が変わったので、送っていません。今の中身を確かめてから、もう一度送ってください",
		"it changed after it was checked, so it was not sent; check it as it is now, then send it again")
	tDeskPrjOtherTeam = i18n.New("作った返事が届かなかった Asana のプロジェクトが、別のチームで見つかりました (%s、チーム: %q)。残りはそこに送ることになります: %w",
		"the Asana project whose creation got no answer was found in another team (%s, team: %q), and the rest would go there: %w")
	tDeskPrjNoTeamSaid = i18n.New("作った返事が届かなかった Asana のプロジェクトが見つかりましたが、どのチームのものか分かりません (%s)。残りはそこに送ることになります: %w",
		"the Asana project whose creation got no answer was found, but not which team it is in (%s), and the rest would go there: %w")
	tDeskSendLeft = i18n.New("確認したあとに変わったものは、送らずにローカルに残しました",
		"what changed after it was checked was not sent, and stays local")
	tDeskPrjSending    = i18n.New("このプロジェクトはほかの画面か AI が Asana に上げている途中です", "another screen or an AI is sending this project to Asana right now")
	tMoveNeedsOnline   = i18n.New("ローカルに移すには、オンラインで Asana からタスクの詳細を取り直す必要があります (写すことはできます)", "moving it to the desk needs its details fetched again from Asana, online (copying it can be done)")
	tMoveFetchFailed   = i18n.New("Asana からタスクの詳細を取り直せなかったので、移していません (写すことはできます): %w", "not moved, as the task's details could not be fetched again from Asana (copying it can be done): %w")
	tCopySectionNeeds  = i18n.New("--section には --project を付けてください（ローカルのセクションの gid なら不要です）", "--section needs --project (unless it is a local-only section's gid)")
	tSendUnsupported   = i18n.New("この組み合わせでは送れません", "this cannot be sent between these places")
	tSentToGitHub      = i18n.New("%s はもう GitHub に送ってあります（%s）。Asana には上げられません", "%s was already sent to GitHub (%s); it cannot be sent to Asana")
	tSentToAsana       = i18n.New("%s はもう Asana に上げてあります（%s）。GitHub には送れません", "%s was already sent to Asana (%s); it cannot be sent to GitHub")
	tCommentConfirm    = i18n.New("送る内容が確かめたときと違うか (発言かアカウントが変わりました)、確認札が使用済みです。dry run からやり直してください", "what would be sent differs from what was checked (the comment or the account changed), or the confirmation was already used; start again from the dry run")
	tAgentSendOff      = i18n.New("agent だけで Asana に送ることは設定で止められています ([local] agent_send = false)。利用者に TUI で送ってもらってください", "sending to Asana by an agent alone is turned off in the settings ([local] agent_send = false); ask the user to send it in the TUI")
	tNotOwnComment     = i18n.New("agent だけで送れるのは、自分の発言だけです", "an agent alone can send only its own comments")
	tAnchorGone        = i18n.New("Asana のタスクが見つからないので送れません", "the Asana task is not found, so this cannot be sent")
	tNoMe              = i18n.New("ログインしているユーザーが分かりません。一度同期してから送ってください", "the logged-in user is not known; sync once, then send")
	tGitHubNoComments  = i18n.New("GitHub にはコメントを送りません (ローカルのメモに残します)", "comments are not sent to GitHub (they stay in the local notes)")
	tGitHubRepoNotSeen = i18n.New("Issue を作れるのは、設定の [github] repos にあるリポジトリだけです", "an issue can be made only in a repository of [github] repos in the settings")
	tGitHubNoProject   = i18n.New("その Project は同期していません (config.toml の [github] projects)", "that Project is not synced ([github] projects in config.toml)")
	tGitHubNoStatus    = i18n.New("この Project には Status (単一選択) のフィールドがありません", "this Project has no Status (single select) field")
	tGitHubTitleLong   = i18n.New("名前が空か長すぎます (GitHub のタイトルは %d 字まで)", "the name is empty or too long (a GitHub title is up to %d characters)")
	tGitHubNotesLong   = i18n.New("メモが長すぎます (GitHub に送れるのは %d 字まで)", "the notes are too long (up to %d characters can be sent to GitHub)")
	tGitHubBodyLong    = i18n.New("本文が長すぎます (サブタスクのチェックリストと合わせて %d 字まで)", "the body is too long (up to %d characters, with the checklist of subtasks)")
	tGitHubDryRunFirst = i18n.New("先に --dry-run で送るものを確かめ、利用者に見せてから、同じ引数で送ってください (dry-run は 10 分で切れ、1 回の送信に使えます。中身が変わったら dry-run からやり直します)", "check what would be sent with --dry-run first, show it to the user, then send with the same arguments (a dry run lasts 10 minutes and is good for one send; if what is sent changes, start again from the dry run)")

	// where a local-only task was placed (place.go)
	tPlacedInAsana          = i18n.New("Asana のプロジェクト「%s」にローカルのタスクとして置きました（Asana には送りません）", "placed in Asana project \"%s\" as a local-only task (not sent to Asana)")
	tPlacedInAsanaSection   = i18n.New("Asana のプロジェクト「%s」の「%s」にローカルのタスクとして置きました（Asana には送りません）", "placed in \"%[2]s\" of Asana project \"%[1]s\" as a local-only task (not sent to Asana)")
	tPlacedLocal            = i18n.New("ローカルのプロジェクト「%s」に置きました", "placed in local-only project \"%s\"")
	tPlacedLocalSection     = i18n.New("ローカルのプロジェクト「%s」の「%s」に置きました", "placed in \"%[2]s\" of local-only project \"%[1]s\"")
	tPlacedLocalAlso        = i18n.New("ローカルのプロジェクト「%s」に置きました。同じ名前の Asana のプロジェクトもあります。そちらに置くなら gid で指定してください", "placed in local-only project \"%s\"; an Asana project of the same name exists too: give its gid to place the task there")
	tPlacedLocalSectionAlso = i18n.New("ローカルのプロジェクト「%s」の「%s」に置きました。同じ名前の Asana のプロジェクトもあります。そちらに置くなら gid で指定してください", "placed in \"%[2]s\" of local-only project \"%[1]s\"; an Asana project of the same name exists too: give its gid to place the task there")
	tReadOnlyPlace          = i18n.New("%s のものは読み取りだけです (%s は変えられません)", "%s's data is read-only (%s cannot be changed)")

	// why a send came back to the desk (DeskStatus)
	tReturnDiscarded = i18n.New("送信は破棄されました (利用者が破棄したか、送り先が Asana で消えました)", "the send was discarded (by the user, or what it was sent to is gone in Asana)")
	tReturnReset     = i18n.New("送る前にデータが初期化されました", "the local data was reset before it was sent")
	tReturnRejected  = i18n.New("Asana が受け付けませんでした", "Asana refused it")
	tReturnLost      = i18n.New("送信がなくなりました (送るものが何も残っていませんでした)", "the send was lost (nothing of it was left to send)")
)

// The errors of a read of the local activity (desk_activity.go, Issue #267).
var (
	tActivityLimit    = i18n.New("limit は 1〜%d で指定してください: %d", "limit is 1 to %d: %d")
	tActivityAfterNeg = i18n.New("after は 0 以上で指定してください: %d", "after is 0 or more: %d")
	tActivityBoth     = i18n.New("after と since は一緒に指定できません (since は最初の 1 回だけ、続きは after で読みます)", "after and since cannot go together (since is for the first read only; after reads on)")
	tActivitySinceBad = i18n.New("since は RFC 3339 の時刻で指定してください (例: 2026-12-15T09:00:00+09:00): %q", "since is an RFC 3339 time (e.g. 2026-12-15T09:00:00+09:00): %q")

	// the projects to narrow to (activity_projects.go, Issue #292)
	tActivityProjectsMany = i18n.New("プロジェクトは %d 個まで指定できます: %d 個", "at most %d projects can be given: %d")
	tActivityProjectEmpty = i18n.New("プロジェクトの名前か gid が空です", "a project's name or gid is empty")
	tActivityProjectLong  = i18n.New("プロジェクトの名前か gid は %d バイトまでです: %d バイト", "a project's name or gid is at most %d bytes: %d")
	tActivityProjectBad   = i18n.New("プロジェクトの名前か gid に、制御文字か UTF-8 でない文字があります", "a project's name or gid has a control character or is not UTF-8")
)

// What MCP's notes say of a new local-only task and of a local thread (#184 段 13).
var (
	tPlacedInAsanaNote   = i18n.New("Asana のプロジェクト %q にローカルだけのタスクとして置きました (Asana には送っておらず、誰にも知らせていません)", "placed in Asana project %q as a local-only task (not sent to Asana, nobody is notified)")
	tPlacedLocalNote     = i18n.New("ローカルだけのプロジェクト %q に置きました", "placed in local-only project %q")
	tPlacedAlsoAsanaNote = i18n.New("; 同じ名前の Asana のプロジェクトもあります: そちらに置くなら、その gid を project に渡してください", "; an Asana project of the same name exists too: pass its gid as project to place the task there")
	tErrThreadNotAnchor  = i18n.New("%q は Asana のタスクの gid ではありません (ローカルだけのタスクのコメントは get_task で読みます)", "%q is not an Asana task's gid (a local-only task's comments are read with get_task)")
	tThreadNote          = i18n.NewN(
		"このコメントは Asana に書いたので、プロジェクトのメンバーが見ます。タスク %s には、このコンピューターにだけあるローカルの会話 (%d 件) もあります: そこに書くなら add_local_comment を使ってください",
		"this comment was posted to Asana, where its members see it; task %s also has a local-only thread (%d comment) kept on this computer: use add_local_comment to write there",
		"this comment was posted to Asana, where its members see it; task %s also has a local-only thread (%d comments) kept on this computer: use add_local_comment to write there")
)

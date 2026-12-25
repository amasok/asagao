package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of the local-only data on the screen (desk.go), sending it to Asana or GitHub
// and copying Asana's to it (desksend.go, desksend_github.go) (#184, design 3 章).

// The words the screens use for the desk (desk.go).
var (
	tDeskSectionTitle  = i18n.New("ローカル", "Local")
	tDeskActivityName  = i18n.New("ローカルの動き", "Local activity")
	tDeskSendingDetail = i18n.New("Asana に上げています。次の同期で Asana に作ります（それまでは変えられません）",
		"Sending to Asana: the next sync makes it there (it cannot be changed until then)")
	tDeskMaybeDetail = i18n.New("前に上げたときの結果が分からないので、次の同期で Asana にできているかを確かめています。確かめるまでは上げられません。見つかったら、この画面で書き足した内容は%sに移ります",
		"The result of the last send is unknown, so the next sync checks whether it is in Asana. It cannot be sent until then. If it is found, what was added here moves to %s")
	tDeskMaybeRow   = i18n.New("Asana にあるか確かめ中", "checking Asana")
	tDeskMaybeCard  = i18n.New("確かめ中", "checking") // (a board's card is narrow)
	tDeskMyTasks    = i18n.New("マイタスク", "My Tasks")
	tDeskCreatedBy  = i18n.New("作った人", "Created by")
	tDeskRestoreHnt = i18n.New("(enter で戻す)", "(enter restores)")
	// The comments of a thread on an Asana task in ローカルの動き (design 8 章).
	tDeskSaid       = i18n.New("発言", "commented")
	tDeskSaidEdit   = i18n.New("発言を直す", "edited comment")
	tDeskSaidDelete = i18n.New("発言を消す", "deleted comment")
	tDeskActsNone   = i18n.New("まだ何もありません（AI や CLI がローカルのタスクを変えると、ここに出ます）",
		"Nothing yet (what an AI or the CLI changes on local tasks shows here)")
	tDeskGoneNamed = i18n.New("「%s」はもうローカルにありません", "\"%s\" is no longer here")
)

// What the footer says another front end changed (deskNotice): "AI がローカルのタスクを 2 件、
// CLI が 1 件変えました。同期でローカルのものが 1 件変わりました".
var (
	tDeskNoticeComment    = i18n.New("%s が「%s」に Asana のコメントを送りました", "%s sent an Asana comment on \"%s\"")
	tDeskNoticeFirstTasks = i18n.NewN("%[2]s がローカルのタスクを %[1]d 件", "%[2]s changed %[1]d local task", "%[2]s changed %[1]d local tasks")
	tDeskNoticeFirstDesk  = i18n.NewN("%[2]s がローカルのものを %[1]d 件", "%[2]s changed %[1]d local item", "%[2]s changed %[1]d local items")
	tDeskNoticeMore       = i18n.New("%s が %d 件", "%s %d")
	tDeskNoticeChanged    = i18n.New("%s変えました", "%s")
	tDeskNoticeSyncTasks  = i18n.NewN("同期でローカルのタスクが %d 件変わりました", "The sync changed %d local task", "The sync changed %d local tasks")
	tDeskNoticeSyncDesk   = i18n.NewN("同期でローカルのものが %d 件変わりました", "The sync changed %d local item", "The sync changed %d local items")
	tDeskNoticeOthers     = i18n.New("%s ほか %d 件", "%s and %d more")
	tDeskNoticeSep        = i18n.New("。", ". ")
)

// A local task sent while its detail was open (deskMovedOn): the first argument is "" or
// tDeskMovedName.
var (
	tDeskMovedName       = i18n.New("「%s」は", "\"%s\": ")
	tDeskSentAsanaShown  = i18n.New("%sAsana に上げ終えました（Asana のタスクを表示しています）", "%sSent to Asana (showing the Asana task)")
	tDeskSentAsana       = i18n.New("%sAsana に上げ終えました", "%sSent to Asana")
	tDeskSentGitHubShown = i18n.New("%sGitHub に送り終えました（GitHub の Item を表示しています）", "%sSent to GitHub (showing the GitHub item)")
	tDeskSentGitHub      = i18n.New("%sGitHub に送り終えました", "%sSent to GitHub")
)

// The desk's errors (errText).
var (
	tDeskGone          = i18n.New("もうローカルにありません。ほかの画面か AI が消しました", "It is no longer here: another screen or an AI deleted it")
	tDeskTaskGone      = i18n.New("このタスクはもうローカルにありません。ほかの画面か AI が消しました（消したものは「%s」から戻せます）", "This task is no longer here: another screen or an AI deleted it (it can be put back from \"%s\")")
	tDeskDeleteSending = i18n.New("Asana に上げている途中のものを含むので、消せません。送り終わってから消してください",
		"It includes something being sent to Asana, so it cannot be deleted. Delete it once that is sent")
	tDeskDeleteSendingNamed = i18n.New("「%s」は Asana に上げている途中のものを含むので、消せません。送り終わってから消してください",
		"\"%s\" includes something being sent to Asana, so it cannot be deleted. Delete it once that is sent")
	tDeskSendingNow   = i18n.New("Asana に上げている途中です。同期で送り終わってから試してください", "It is being sent to Asana. Try again once the sync has sent it")
	tDeskNotSaved     = i18n.New("保存できませんでした (%s)", "Could not save it (%s)")
	tDeskNotSavedKept = i18n.New("保存できませんでした (%s)。内容は %s に残しました", "Could not save it (%s). It is kept in %s")
	tDeskSentAlready  = i18n.New("Asana に上げ終えています（これからは Asana のタスクとして変えてください）",
		"It was sent to Asana (change it as the Asana task from now on)")
	tDeskCopySending = i18n.New("ローカルから Asana に上げている途中のタスクです。元のローカルのタスク (%s) がそのまま残っています（写すなら同期で送り終わってから）",
		"This task is being sent from here to Asana. The local task it came from (%s) is still here (to copy it, wait until the sync has sent it)")
	tDeskRestoredAlready = i18n.New("もう戻してあります（ローカルにあります）", "It was put back already (it is here)")
	tDeskUnsupported     = i18n.New("ローカルのデータには使えません", "Not available for local data")
)

// Sending a local task or project to Asana, and what may not be done meanwhile (desksend.go).
var (
	tDeskSendingRefused = i18n.New("Asana に上げている途中です（送り終わると、Asana のタスクとして変えられます）",
		"It is being sent to Asana (once sent, change it as the Asana task)")
	tDeskKeyRefused = i18n.New("ローカルのタスクには使えません。%s で Asana に上げてから設定してください", "Not available for a local task. Send it to Asana with %s first")
	// the words of [local] send_warn_words another answer would send too (Issue #328)
	tDeskWarnComments = i18n.New("! コメントも上げると%sが入ります", "! With its comments, %s goes too")
	tDeskWarnFields   = i18n.New("! サブタスクの値も送ると%sが入ります", "! With the values of its subtasks, %s goes too")
	tDeskWarnAnd      = i18n.NewN("%s (ほか %d 語) ", "%s (and %d more word)", "%s (and %d more words)")
	// tDeskSendChanged is the first red line of a confirmation asked again.
	tDeskSendChanged = i18n.New("! 中身が変わったので、まだ送っていません。今の中身を確かめてください",
		"! It changed, so nothing is sent yet. Check it as it is now")
	tDeskSendVisible = i18n.New("上げると Asana のメンバーに見え、ローカルからは外れます。", "Once sent, the Asana members see it, and it leaves here.")
	// tDeskDeleteKept's argument is where it can be put back (⌂ ローカルの動き).
	tDeskDeleteKept    = i18n.New("Asana には残っていません。消したものは「%s」から戻せます", "It is not in Asana. What is deleted can be put back from \"%s\"")
	tDeskTypeKept      = i18n.New("ローカルのタスクはタスクとマイルストーンだけを選べるので、type: は名前に残しました", "a local task can be a task or a milestone only, so type: was kept in its name")
	tDeskMarksKept     = i18n.New("ローカルのタスクには担当とタグを付けられないので、名前に残しました", "a local task has no assignee or tags, so they were kept in its name")
	tDeskPlacedSub     = i18n.New("「%s」のサブタスク", "subtask of \"%s\"")
	tDeskSendDestTitle = i18n.New("「%s」を上げる先", "Send \"%s\" to")
	tDeskMyTasksHint   = i18n.New("自分に割り当てて", "assigned to you")
	tDeskSectionsTitle = i18n.New("「%s」のセクション", "Section of \"%s\"")
	tDeskArrow         = i18n.New("「%s」→ %s", "\"%s\" → %s")
	// tDeskAlsoMilestones is said when some subtasks are milestones (Issue #293).
	tDeskAlsoMilestones = i18n.NewN("サブタスク %[1]d 件（うちマイルストーン %[2]d 件）も上げます。",
		"Its %[1]d subtask is sent too (milestones: %[2]d).", "Its %[1]d subtasks are sent too (milestones: %[2]d).")
	tDeskSendMilestone = i18n.New("◆ マイルストーンのまま上げます。", "◆ It is sent as a milestone.")
	// tDeskKindsLocal is the help line of the type chooser of a local task (Issue #293).
	tDeskKindsLocal   = i18n.New("ローカルのタスクは、タスクとマイルストーンだけを選べます", "A local task can be a task or a milestone only")
	tDeskCommentsStay = i18n.NewN("コメント %d 件はローカルに残ります。", "Its %d comment stays here.", "Its %d comments stay here.")
	tDeskTwoSentences = i18n.New("%s%s", "%s %s")
	tDeskSend         = i18n.New("上げる", "Send")
	tDeskSendComments = i18n.NewN("コメント %d 件も上げる", "Send it with its %d comment", "Send it with its %d comments")
	// tDeskSendFields' argument is the projects the subtasks go in (tDeskQuoteJoin between).
	tDeskSendFields         = i18n.New("値も送る（サブタスクを「%s」にも入れる）", "Send the values too (put the subtasks in \"%s\" too)")
	tDeskSendCommentsFields = i18n.NewN("コメント %[1]d 件と値も送る（サブタスクを「%[2]s」にも入れる）",
		"Send its %[1]d comment and the values (put the subtasks in \"%[2]s\" too)",
		"Send its %[1]d comments and the values (put the subtasks in \"%[2]s\" too)")
	tDeskQuoteJoin      = i18n.New("」「", "\", \"")
	tDeskSendAsk        = i18n.New("Asana に上げますか？", "Send it to Asana?")
	tDeskDroppedSubs    = i18n.NewN("サブタスク %d 件のローカルの値は送らず、メモに残します。", "The local values of %d subtask are not sent but kept in its notes.", "The local values of %d subtasks are not sent but kept in their notes.")
	tDeskDroppedField   = i18n.New("%s: %s（%s）", "%s: %s (%s)")
	tDeskDroppedLine    = i18n.New("送らないローカルの値（メモに残します）: %s", "Local values not sent (kept in the notes): %s")
	tDeskAndMore        = i18n.New("%s ほか %d 件", "%s and %d more")
	tDeskSending        = i18n.New("Asana に上げます: %s → %s", "Sending to Asana: %s → %s")
	tDeskPlaceGone      = i18n.New("置いたところが見つからないので、上げる先を選んでください", "Where it was placed is gone: choose where to send it")
	tDeskProjectOffline = i18n.New("ローカルのプロジェクトを上げるには、Asana に接続している必要があります（オンラインになって同期が終わってから試してください）",
		"Sending a local project needs Asana (try again once online and synced)")
	tDeskTeamTitle   = i18n.New("「%s」を作るチーム", "Team for \"%s\"")
	tDeskNewProject  = i18n.New("新しい Asana のプロジェクト", "A new Asana project")
	tDeskMadeProject = i18n.New("前に作った Asana のプロジェクト（%s）", "The Asana project made before (%s)")
	tDeskInTeam      = i18n.New("%s（チーム: %s）", "%s (team: %s)")
	tDeskSendTasks   = i18n.NewN("タスク %d 件を上げます。", "%d task is sent.", "%d tasks are sent.")
	tDeskSentProject = i18n.New("Asana に上げました: %s（%s）", "Sent to Asana: %s (%s)")
	tDeskSendAgain   = i18n.New("。上げられなかったタスクがあります（%s）。もう一度 %s で続きから上げます", ". Some tasks could not be sent (%s). %s again sends the rest")
)

// Copying (or moving) an Asana task to the desk (desksend.go).
var (
	tDeskAttachments   = i18n.NewN("添付 %d 件", "%d attachment", "%d attachments")
	tDeskAssignee      = i18n.New("担当者", "assignee")
	tDeskTags          = i18n.New("タグ", "tags")
	tDeskCustomFields  = i18n.New("カスタムフィールド", "custom fields")
	tDeskNotCopied     = i18n.New("写らないもの: %s", "Not copied: %s")
	tDeskCopyOnly      = i18n.New("ローカルに写す (Asana にも残す)", "Copy it here (keep it in Asana)")
	tDeskMoveDeletes   = i18n.New("移すと Asana から削除します。", "Moving it deletes it from Asana.")
	tDeskMoveOthers    = i18n.New("移すと Asana から削除します (ほかのプロジェクト%sからも消えます)。", "Moving it deletes it from Asana (it leaves the other projects %s too).")
	tDeskUndoUntilSent = i18n.New("送る前なら %s で取り消せます。", "Until it is sent, %s takes it back.")
	tDeskMove          = i18n.New("ローカルに移す (Asana からは削除)", "Move it here (delete it from Asana)")
	tDeskMoveOffline   = i18n.New("移すには、オンラインで Asana からタスクを取り直す必要があります (いまは写すことだけできます)。",
		"Moving it needs the task fetched again from Asana online (for now it can only be copied).")
	tDeskCopyAsk      = i18n.New("ローカルに写しますか？", "Copy it here?")
	tDeskCopied       = i18n.New("ローカルに写しました: %s（%s）", "Copied here: %s (%s)")
	tDeskMoved        = i18n.New("ローカルに移しました: %s（%s）。Asana のタスクは削除します", "Moved here: %s (%s). The Asana task is deleted")
	tDeskCopiedNot    = i18n.New("。写らなかったもの: %s", ". Not copied: %s")
	tDeskAndTasks     = i18n.NewN("%sとタスク %d 件", "%s and %d task", "%s and %d tasks")
	tDeskAndSubtasks  = i18n.NewN("%sとサブタスク %d 件", "%s and %d subtask", "%s and %d subtasks")
	tDeskNoRecord     = i18n.New("「%s」を戻すための記録が残っていません（もう戻したか、バックアップのファイルが消されています）", "No record is left to put back \"%s\" (it was put back already, or its backup file was deleted)")
	tDeskCommentOf    = i18n.New("%sのコメント", "a comment on %s")
	tDeskCommentText  = i18n.New("%[1]sのコメント「%[2]s」", "the comment \"%[2]s\" on %[1]s")
	tDeskAnchoredOf   = i18n.New("%[1]sのローカルのサブタスク %[2]d 件と会話の発言 %[3]d 件", "the local subtasks (%[2]d) and the thread's comments (%[3]d) of %[1]s")
	tDeskRestoreWhere = i18n.New("元のプロジェクト（無ければ「%s」）に戻します。", "It goes back to its project (or to \"%s\" when that is gone).")
	tDeskRestoreTask  = i18n.New("元のタスクに戻します。", "It goes back to its task.")
	tDeskRestoreAsana = i18n.New("元の Asana のタスクに戻します。", "They go back to their Asana task.")
	tDeskRestoreAsk   = i18n.New("%sを戻しますか？", "Put back %s?")
	tDeskRestore      = i18n.New("戻す", "Put back")
	tDeskRestored     = i18n.New("戻しました: %s", "Put back: %s")
)

// A new project, and the editor on a local task (desksend.go).
var (
	tDeskMakeLocal      = i18n.New("ローカルに作る", "Make it here")
	tDeskMakeAsana      = i18n.New("Asana に作る", "Make it in Asana")
	tDeskMakeAsanaHint  = i18n.New("すぐ Asana に作られます", "made in Asana right away")
	tDeskNewWhere       = i18n.New("新しいプロジェクトを作る場所", "Where to make the new project")
	tDeskProjectMade    = i18n.New("ローカルのプロジェクトを作りました: %s", "Made the local project: %s")
	tDeskProjectName    = i18n.New("プロジェクト名（ローカルだけ。Asana には送りません）", "Project name (local only: not sent to Asana)")
	tDeskNoAssignee     = i18n.New("ローカルのタスクの担当 (自分 / AI / 未設定) は s a で変えます", "a local task's assignee (me / AI / not set) is changed with s a")
	tDeskSectionNotKept = i18n.New("セクションを変えられませんでした (%s)。内容は %s に残しました", "Could not change the section (%s). It is kept in %s")
	tDeskOverwrote      = i18n.New("。AI の変更を上書きしました (backups に残しました)", ". Overwrote the AI's change (kept in backups)")
)

// Sending a local task to GitHub (desksend_github.go).
var (
	tDeskGitHubVisible  = i18n.New("送ると、この Project を見られる人に見えます。", "Once sent, whoever can see this Project sees it.")
	tDeskGitHubReadOnly = i18n.New("変える権利がありません", "no permission to change it")
	tDeskSendingGitHub  = i18n.New("GitHub に送っている途中です（送り終わると、GitHub の Project の Item になります）",
		"It is being sent to GitHub (once sent, it is an item of the GitHub Project)")
	tDeskSendingGitHubDetail = i18n.New("GitHub に送っています。送り終わると Project の Item になり、ローカルから外れます（それまでは変えられません）",
		"Sending to GitHub: once sent, it is an item of the Project and leaves here (it cannot be changed until then)")
	// tDeskMaybeGitHubRow and tDeskMaybeGitHubDetail: a send to GitHub came back without
	// knowing whether it was made (readmodel.ErrDeskMaybeOnGitHub).
	tDeskMaybeGitHubRow    = i18n.New("GitHub にあるかもしれません", "may be on GitHub")
	tDeskMaybeGitHubDetail = i18n.New("前に GitHub に送ったときの結果が分かりません。前と同じ Project（Issue なら同じリポジトリ）に送り直すと、GitHub を探して確かめてから送ります（二重には作りません）",
		"The result of the last send to GitHub is unknown. Sending it again to the same Project (an issue: to the same repository) looks for it on GitHub first (it is not made twice)")
	tDeskGitHubForm      = i18n.New("形", "Form")
	tDeskGitHubDraft     = i18n.New("下書き", "Draft")
	tDeskGitHubDraftHint = i18n.New("Project の下書き", "a draft in the Project")
	tDeskGitHubNoStatus  = i18n.New("（付けない）", "(none)")
	tDeskGitHubTo        = i18n.New("行き先  %s", "To  %s")
	tDeskGitHubAsIssue   = i18n.New("形  Issue（%s）", "Form  Issue (%s)")
	tDeskGitHubAsDraft   = i18n.New("形  下書き", "Form  Draft")
	tDeskGitHubDue       = i18n.New("期日  %s", "Due  %s")
	tDeskGitHubChecklist = i18n.NewN("サブタスク %d 件は本文のチェックリストにします", "%d subtask becomes a checklist in the body", "%d subtasks become a checklist in the body")
	tDeskGitHubComments  = i18n.NewN("コメント %d 件は送りません（ローカルのメモに残します）", "%d comment is not sent (kept in the local notes)", "%d comments are not sent (kept in the local notes)")
	tDeskGitHubOffline   = i18n.New("（オフラインです。次の同期で GitHub に送ります）", "(Offline: the next sync sends it to GitHub)")
	tDeskGitHubAsk       = i18n.New("GitHub に送りますか？", "Send it to GitHub?")
	tDeskGitHubSend      = i18n.New("送る", "Send")
	tDeskGitHubSending   = i18n.New("GitHub に送ります: %s → %s", "Sending to GitHub: %s → %s")
	tDeskGitHubNow       = i18n.New("GitHub に送ります", "sending to GitHub")
	tDeskGitHubNextSync  = i18n.New("次の同期で GitHub に送ります", "the next sync sends it to GitHub")
)

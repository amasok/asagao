package readmodel

import (
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/i18n"
)

// The errors and display text shared by the store, the sync and the entry points, in both
// languages (Issue #184). The role words of redact are values of the JSON output, not
// display text, and stay as they are (design.md 10.4).
var (
	// Not found says what to do next, without naming a command: it is shown by the CLI,
	// the TUI and MCP alike (#211).
	tNotFound = i18n.New("見つかりません（同期して取り込むか、gid を確かめてください）",
		"not found in local store (sync to fetch it, or check the gid)")
	// Not found by a name (or a gid or name) says to check the name first (#236).
	tNoSuchName = i18n.New("見つかりません（名前か gid を確かめるか、同期して取り込んでください）",
		"not found in local store (check the name or gid, or sync to fetch it)")
	tNoWorkspaceYet = i18n.New("ワークスペースがありません。先に `asagao sync` を実行してください", "there is no workspace; run `asagao sync` first")
	tPushBusy       = i18n.New("別のプロセスが未送信の変更を送信中です", "another process is sending the unsent changes")
	tEnding         = i18n.New("asagao を終えるところなので、送りませんでした (次の同期で送ります)", "asagao is ending, so nothing was sent (the next sync sends it)")
	tAccountChanged = i18n.New("ログイン中の Asana アカウントが、キャッシュを同期したアカウントと違うため送れません",
		"cannot send: the Asana account logged in is not the one the local data was synced with")
	tLoginReplaced = i18n.New("別の場所で別のアカウントにログインし直されました。新しいログインで同期し直します",
		"another account was logged in elsewhere; syncing again with the new login")
	tUnsentChanges = i18n.New("Asana に送っていない変更があります", "there are changes not sent to Asana")
	tOffline       = i18n.New("オンラインのときだけできる操作です", "this can only be done online")
	tNotSettled    = i18n.New("Asana にまだ出ていないかもしれないので、次の同期のあとにもう一度確かめます",
		"it may not be in Asana yet; it is checked again after the next sync")
	tOpSending = i18n.New("この変更は送信中です。送信が終わってからやり直してください",
		"this change is being sent; try again once it is sent")
	tCommentChanged = i18n.New("コメントが確かめたときと変わっているか、確認札が使用済みです。dry run からやり直してください",
		"the comment changed after it was checked, or the confirmation was already used; start again from the dry run")
	tFieldConfirm = i18n.New("前か後が確かめたときと違います（誰かが変えたか、引数が違います）。dry_run からやり直してください",
		"the before or after values are not the ones confirmed (someone changed them, or the arguments differ); start again from dry_run")

	tAgentSendLimit = i18n.New("agent だけで送れるのは 1 時間に %d 回 (1 つのタスクに %d 回) までです。次に送れるのは %s です。急ぐときは利用者に TUI で送ってもらってください",
		"an agent alone can send up to %d times an hour (%d times to one task); the next send is possible at %s. If it is urgent, ask the user to send it in the TUI")
	tMoreSubtasks     = i18n.New("サブタスクが増えていたので消しませんでした", "it has more subtasks than asked about, so it was left")
	tMoreTasks        = i18n.New("タスクが増えていたので消しませんでした", "it has more tasks than asked about, so it was left")
	tDeskPlaceChanged = i18n.New("上げている間にタスクの置き場所が変わったので、上げていません。もう一度試してください",
		"the task was moved while it was being sent, so it was not sent; try again")
	tDeskMoveWhole = i18n.New("ローカルに移すときは、サブタスクとコメントもまとめて写します (Asana のタスクを消すと、それらも消えるため)。一部だけなら写してください",
		"moving to the desk takes the subtasks and comments too (deleting the Asana task deletes them); to take only some, copy instead")
	tDeskMaybeInAsana = i18n.New("Asana にできているかを確かめてから上げます。次の同期のあとにもう一度試してください",
		"whether it was made in Asana is checked first; try again after the next sync")
	tDeskSentTaken = i18n.New("この Asana のタスクは、ほかのローカルのタスクの送り先になっています",
		"this Asana task is where another local task was sent")
	tDeskMaybeOnGitHub = i18n.New("GitHub にできているかもしれません。前と同じ Project (Issue なら同じリポジトリ) に送り直すと、GitHub を探して確かめます (その Project を同期から外したなら、設定に戻してください)",
		"it may be on GitHub already; send it to the same project (the same repository for an issue) again to look for it on GitHub (if that project was taken out of the sync, put it back in the settings)")
	tGitHubProjectNotKept = i18n.New("GitHub と一度同期してから送ってください", "sync with GitHub once before sending")

	tPullLinkLimit     = i18n.New("このタスクに結べる PR は 20 個までです", "up to 20 pull requests can be linked to a task")
	tPullUnlinkedInTUI = i18n.New("利用者が TUI で外した結び付けです。TUI で結び直してください",
		"the user unlinked this in the TUI; link it again in the TUI")
	tPullLinkedInTUI = i18n.New("利用者が TUI で結んだ結び付けです。TUI で外してください",
		"the user linked this in the TUI; unlink it in the TUI")

	// The start of the reason of a confirmed custom field change dropped because Asana's
	// value changed after it was confirmed (stored: both languages are read back).
	tBeforeChanged = i18n.New("確かめたあとで", "After it was confirmed,")
	// The reason of a change dropped because what it changes was deleted in Asana (stored:
	// both languages are read back, Discard.DeletedInAsana).
	tDeletedInAsana = i18n.New("Asana で削除されています (%s)", "deleted in Asana (%s)")
	// tParentNotMade is stored too: its words before the %s must not change either.
	tParentNotMade = i18n.New("移した先のタスクを Asana に作れなかったため、元の場所に戻しました (移した先: %s)",
		"the task it was moved under could not be made in Asana, so it went back to where it was (moved under: %s)")
	// tMovedNotMade and tNotKept are stored too (Issue #472).
	tMovedNotMade = i18n.New("動かしたタスクを Asana に作れなかったため、作った場所に戻しました (タスク: %s)",
		"the moved task could not be made in Asana, so it went back to where it was made (task: %s)")
	tNotKept = i18n.New("Asana に作れなかったタスクに付けていたもので、ローカルには置けません (タスク: %s)",
		"it was on a task that could not be made in Asana, and the desk cannot hold it (task: %s)")
	// The same of a send that was cancelled (Issue #480), stored too.
	tParentCancelled = i18n.New("移した先のタスクの送信を取り消したため、元の場所に戻しました (移した先: %s)",
		"the send of the task it was moved under was cancelled, so it went back to where it was (moved under: %s)")
	tMovedCancelled = i18n.New("動かしたタスクの送信を取り消したため、作った場所に戻しました (タスク: %s)",
		"the send of the moved task was cancelled, so it went back to where it was made (task: %s)")
	tNotKeptCancelled = i18n.New("送信を取り消したタスクに付けていたもので、ローカルには置けません (タスク: %s)",
		"it was on a task whose send was cancelled, and the desk cannot hold it (task: %s)")

	tAttachments  = i18n.New("添付ファイルを取得できませんでした: %w", "could not fetch the attachments: %w")
	tTemplatePlan = i18n.New("このワークスペースのプランでは、%sを API で使えません (Asana が 402 を返しました)",
		"the workspace's plan does not offer %s through the API (Asana answered 402)")
	tPlanUnavailable = i18n.New("このワークスペースのプランでは、%sを API で使えません (Asana が 402 を返しました。1 日たったら、もう一度試します)",
		"the workspace's plan does not offer %s through the API (Asana answered 402; it is tried again after a day)")
)

// The features of domain/plan, as PlanUnavailableMessage names them.
var (
	tPlanSections         = i18n.New("セクションの作成・削除・並べ替え", "creating, deleting and reordering sections")
	tPlanTags             = i18n.New("タグの名前・色の変更と削除", "renaming, recoloring and deleting tags")
	tPlanMySection        = i18n.New("マイタスクのセクション", "the sections of My Tasks")
	tPlanTimeTracking     = i18n.New("タイムトラッキング (作業時間の記録)", "time tracking")
	tPlanSearch           = i18n.New("タスクの検索", "searching tasks")
	tPlanTypeahead        = i18n.New("名前での検索 (typeahead)", "searching by name (typeahead)")
	tPlanCustomID         = i18n.New("タスクの ID (custom ID) での取得", "getting tasks by custom ID")
	tPlanGoals            = i18n.New("ゴール", "goals")
	tPlanPortfolios       = i18n.New("ポートフォリオ", "portfolios")
	tPlanCustomFields     = i18n.New("カスタムフィールドの選択肢の追加とプロジェクトへの追加", "adding options to custom fields and fields to projects")
	tPlanProjectBrief     = i18n.New("プロジェクトブリーフ (概要のページ)", "project briefs")
	tPlanStartOn          = i18n.New("タスクとプロジェクトの開始日", "start dates of tasks and projects")
	tPlanCustomTypes      = i18n.New("カスタムタイプ (タスクの種類とステータス)", "custom types (task types and statuses)")
	tPlanTaskTemplates    = i18n.New("タスクテンプレート", "task templates")
	tPlanProjectTemplates = i18n.New("プロジェクトテンプレート", "project templates")

	planFeatures = map[string]i18n.Text{
		plan.Sections: tPlanSections, plan.Tags: tPlanTags, plan.MySection: tPlanMySection,
		plan.TimeTracking: tPlanTimeTracking, plan.Search: tPlanSearch, plan.Typeahead: tPlanTypeahead,
		plan.CustomID: tPlanCustomID, plan.Goals: tPlanGoals, plan.Portfolios: tPlanPortfolios,
		plan.CustomFields: tPlanCustomFields, plan.ProjectBrief: tPlanProjectBrief, plan.StartOn: tPlanStartOn,
		plan.CustomTypes: tPlanCustomTypes, plan.TaskTemplates: tPlanTaskTemplates,
		plan.ProjectTemplates: tPlanProjectTemplates,
	}
)

// The subtypes of Asana's notifications, as NotificationLabel names them.
var (
	tNoteComment    = i18n.New("コメント", "comment")
	tNoteAssigned   = i18n.New("担当に設定", "assigned")
	tNoteUnassigned = i18n.New("担当から外す", "unassigned")
	tNoteCompleted  = i18n.New("完了", "completed")
	tNoteIncomplete = i18n.New("未完了に戻す", "marked incomplete")
	tNoteDue        = i18n.New("期日", "due date")
	tNoteLiked      = i18n.New("いいね", "liked")
	tNoteFollower   = i18n.New("フォロワーに追加", "added as follower")
	tNoteProject    = i18n.New("プロジェクトに追加", "added to project")
	tNoteMention    = i18n.New("メンション", "mentioned")
	tNoteAttachment = i18n.New("添付", "attachment")
)

// Why GitHub's changes wait (GitHubHeldMessage) and why the inbox shows recent updates
// (InboxUnavailableMessage, InboxReadOnlyMessage). The English words are those of sync's
// output (internal/cli/sync.go).
var (
	tHeldScope   = i18n.New("GitHub に書く権限がありません (docs/github.md の「書き込み」)", "no permission to write to GitHub (see \"Writing (changing fields)\" in docs/en/github.md)")
	tHeldScopeGH = i18n.New("%s。gh を借りているときは gh auth refresh -s project", "%s; with gh's token, run gh auth refresh -s project")
	tHeldAccount = i18n.New("GitHub のアカウントが変わったので、前のアカウントで積んだ変更は送りません", "the GitHub account changed, so the changes queued by the previous account are not sent")
	tHeldPause   = i18n.New("GitHub の上限のため、変更を送るのを %s まで休みます", "GitHub's rate limit is reached, so sending pauses until %s")

	tInboxNotYet    = i18n.New("受信トレイ（Asana の通知）は次の同期で取得します。それまでは最近の更新を表示します", "The inbox (Asana's notifications) is fetched by the next sync. Until then, the inbox shows recent updates")
	tInboxNoScope   = i18n.New("受信トレイ（Asana の通知）を見るには、config.toml の auth.scopes と Asana のアプリ設定に notifications:read と notifications:write を追加し、asagao auth login でログインし直してください。それまでは最近の更新を表示します", "To see the inbox (Asana's notifications), add notifications:read and notifications:write to auth.scopes in config.toml and to the Asana app's settings, then log in again with asagao auth login. Until then, the inbox shows recent updates")
	tInboxForbidden = i18n.New("受信トレイ（Asana の通知）を見る権限がありません。asagao auth login でログインし直してください（Asana のアプリ設定で通知の権限 notifications:read / notifications:write も許可してください）。それまでは最近の更新を表示します", "No permission to see the inbox (Asana's notifications). Log in again with asagao auth login (also allow notifications:read / notifications:write in the Asana app's settings). Until then, the inbox shows recent updates")
	tInboxPayment   = i18n.New("このワークスペースのプランでは Asana の通知を API で取得できません。最近の更新を表示します", "This workspace's plan does not let the API fetch Asana's notifications. The inbox shows recent updates")
	tInboxFailed    = i18n.New("Asana の通知を取得できませんでした（%s）。最近の更新を表示します", "Could not fetch Asana's notifications (%s). The inbox shows recent updates")
	tInboxRONoScope = i18n.New("通知を既読・未読にするには、config.toml の auth.scopes と Asana のアプリ設定に notifications:write を追加し、asagao auth login でログインし直してください（通知を見ることはできます）", "To mark notifications read / unread, add notifications:write to auth.scopes in config.toml and to the Asana app's settings, then log in again with asagao auth login (notifications can still be seen)")
	tInboxROForbid  = i18n.New("通知を既読・未読にする権限がありません。Asana のアプリ設定で notifications:write を許可し、asagao auth login でログインし直してください（通知を見ることはできます）", "No permission to mark notifications read / unread. Allow notifications:write in the Asana app's settings and log in again with asagao auth login (notifications can still be seen)")
)

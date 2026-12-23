package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of a project's screens (projects.go, project_overview.go), the goals and the
// portfolios (goals.go), and what hangs on an Asana task on this computer (anchor.go)
// (#184, design 3 章).

// Shared by these screens.
var (
	tLoading           = i18n.New("読み込んでいます…", "Loading...")
	tFetchOnline       = i18n.New("（オンラインのときに取得します）", "(fetched when online)")
	tSpan              = i18n.New("%s 〜 %s", "%s - %s")
	tDocUnreadable     = i18n.New("読めませんでした（%s）。内容は %s に残っています", "Could not read it (%s). It is kept in %s")
	tOffline           = i18n.New("オフラインのためできません（オンラインになって同期が終わってから試してください）", "Not available offline (try again once online and synced)")
	tLabelOwner        = i18n.New("オーナー", "Owner")
	tLabelTeam         = i18n.New("チーム", "Team")
	tLabelPeriod       = i18n.New("期間", "Period")
	tLabelProgress     = i18n.New("進み具合", "Progress")
	tLabelLatestStatus = i18n.New("最新のステータス", "Latest status")
	tLabelNotes        = i18n.New("説明", "Notes")
	tDueOn             = i18n.New("  期日 %s", "  due %s")
)

// Status updates, creating, archiving and the members (projects.go).
var (
	tStatusesKeys  = i18n.New("j/k スクロール  W 新しいステータスを書く  esc 閉じる", "j/k scroll  W write a new status  esc close")
	tStatusesNone  = i18n.New("ステータス更新はまだありません（W で書く）", "No status updates yet (W writes one)")
	tStatusNotSent = i18n.New("（未送信）", "(not sent)")
	tStatusesTitle = i18n.New("ステータス更新（%s）", "Status updates (%s)")
	tStatusHelp    = i18n.New(`# asagao: プロジェクトのステータス更新です。保存してエディタを閉じると投稿します（空のまま閉じると取り消し）。
# status: on_track（順調）/ at_risk（要注意）/ off_track（遅れ）/ on_hold（保留）/ complete（完了）
# 本文はマークダウンで書けます。`,
		`# asagao: a status update of the project. Save and close the editor to post it (close it empty to cancel).
# status: on_track / at_risk / off_track / on_hold / complete
# The text is Markdown.`)
	// tStatusDefaultTitle is the title a new status update starts with: "12/7 の状況".
	tStatusDefaultTitle = i18n.New("%s の状況", "Status on %s")
	tStatusCancelled    = i18n.New("ステータス更新を取り消しました", "Cancelled the status update")
	tStatusPosted       = i18n.New("ステータスを投稿しました（%s）", "Posted the status (%s)")
	tProjectCreated     = i18n.New("プロジェクトを作りました: %s", "Created the project: %s")
	tArchiveAsk         = i18n.New("「%s」をアーカイブしますか？", "Archive \"%s\"?")
	tArchiveAskAsana    = i18n.New("「%s」をアーカイブしますか？（Asana で元に戻せます）", "Archive \"%s\"? (it can be undone in Asana)")
	tArchiveLocalNote   = i18n.New("%s ローカルのプロジェクトです（Asana には送りません）。サイドバーから外れます。", "%s A local project (not sent to Asana). It leaves the sidebar.")
	tArchiveUndo        = i18n.New("戻すには asagao project archive --undo \"%s\"", "To undo: asagao project archive --undo \"%s\"")
	tArchiveDo          = i18n.New("アーカイブする", "Archive")
	tArchived           = i18n.New("アーカイブしました: %s", "Archived: %s")
	tMembersTitle       = i18n.New("メンバー（%s）  enter / space で追加・外す（すぐ Asana に反映）・esc で閉じる", "Members (%s)  enter / space: add / remove (at once in Asana)  esc: close")
	tMembersFailed      = i18n.New("メンバーを変更できませんでした: %w", "Could not change the members: %w")
)

// The overview of a project and its editing (project_overview.go). The keys' lines fit 76
// columns in English (an 80-column screen's pane).
var (
	tOverviewKeys          = i18n.New("j/k スクロール  e 編集（エディタ）  U ステータス更新  W ステータスを書く  esc 閉じる", "j/k scroll  e edit (editor)  U statuses  W write a status  esc close")
	tOverviewKeysBrief     = i18n.New("j/k スクロール  e 編集（エディタ）  b ブリーフを書く  B ブリーフを削除  U ステータス更新  W ステータスを書く  esc 閉じる", "j/k scroll  e edit  b brief  B delete brief  U statuses  W post  esc close")
	tOverviewTitle         = i18n.New("プロジェクトの概要（%s）", "Project overview (%s)")
	tOverviewFavorite      = i18n.New("お気に入り", "Favorite")
	tOverviewNone          = i18n.New("（なし）", "(none)")
	tOverviewColor         = i18n.New("色", "Color")
	tOverviewPending       = i18n.New("（変更は未送信です）", "(changes not sent yet)")
	tOverviewNoNotes       = i18n.New("（説明はありません。e で書けます）", "(no notes; e writes them)")
	tOverviewBrief         = i18n.New("ブリーフ", "Brief")
	tOverviewBriefNamed    = i18n.New("ブリーフ「%s」", "Brief \"%s\"")
	tOverviewBriefPending  = i18n.New("（ブリーフの変更は未送信です）", "(brief changes not sent yet)")
	tOverviewBriefDeleting = i18n.New("（ブリーフの削除は未送信です）", "(brief deletion not sent yet)")
	tOverviewNoBrief       = i18n.New("（ブリーフはありません。b で書けます）", "(no brief; b writes one)")
	// tProgressTasks follows the bar: "■■□□ 12 / 30 件完了（40%）  マイルストーン 1 / 2".
	tProgressTasks      = i18n.New(" %d / %d 件完了", " %d / %d done")
	tProgressPercent    = i18n.New("（%d%%）", " (%d%%)")
	tProgressMilestones = i18n.New("  マイルストーン %d / %d", "  milestones %d / %d")
	tProjectHelp        = i18n.New(`# asagao: プロジェクトの設定です。保存してエディタを閉じると変更します（オフラインでも積み、同期で送ります）。
# owner: me・ユーザー名・none（外す）
# start_on / due_on: 2026-12-01・today・+3d（空欄で外す。開始日には期日が必要）
# color: dark-… / light-…（pink green blue red teal brown orange purple warm-gray）・none
# 下の --- のあとが説明（マークダウン）です。`,
		`# asagao: the project's settings. Save and close the editor to change them (offline too: sent at the sync).
# owner: me, a user's name, none (removes it)
# start_on / due_on: 2026-12-01, today, +3d (empty removes it; a start date needs a due date)
# color: dark-... / light-... (pink green blue red teal brown orange purple warm-gray), none
# The notes (Markdown) follow the --- below.`)
	tProjectEditKept   = i18n.New("%w（内容は %s に残っています）", "%w (it is kept in %s)")
	tProjectChanged    = i18n.New("プロジェクトを変更しました", "Changed the project")
	tProjectCachedPart = i18n.New("Asana から取れなかったため、一部はキャッシュの内容です: %s", "Asana was not reached: part of it is from the cache: %s")
	tTeamChoice        = i18n.New("「%s」を作るチーム", "The team of \"%s\"")
)

// The goals and the portfolios (goals.go).
var (
	tGoalCached        = i18n.New("Asana から取れなかったため、キャッシュの内容です: %s", "Asana was not reached: from the cache: %s")
	tGoalNotSynced     = i18n.New("プロジェクト「%s」は同期していません", "The project \"%s\" is not synced")
	tGoalTitle         = i18n.New("ゴール（%s）", "Goal (%s)")
	tGoalKeys          = i18n.New("j/k 選ぶ  enter 開く（サブゴール・ポートフォリオ・タスク・プロジェクトへ）  r 取り直す  esc 戻る", "j/k choose  enter open (goal, portfolio, task, project)  r reload  esc back")
	tGoalStatus        = i18n.New("ステータス", "Status")
	tGoalDates         = i18n.New("日付", "Dates")
	tGoalScope         = i18n.New("範囲", "Scope")
	tGoalWorkspace     = i18n.New("ワークスペース全体", "The whole workspace")
	tGoalSupporting    = i18n.New("支えているもの", "Supporting work")
	tGoalNone          = i18n.New("（ありません）", "(none)")
	tPortfolioTitle    = i18n.New("ポートフォリオ（%s）", "Portfolio (%s)")
	tPortfolioKeys     = i18n.New("j/k 選ぶ  enter 開く（プロジェクトへ移る・ポートフォリオを開く）  r 取り直す  esc 戻る", "j/k choose  enter open (project, portfolio)  r reload  esc back")
	tPortfolioOnline   = i18n.New("（中身はオンラインのときに取得します）", "(its items are fetched when online)")
	tPortfolioEmpty    = i18n.New("（中身はありません）", "(no items)")
	tPortfolioArchived = i18n.New("（アーカイブ済み）", " (archived)")
	tGoalsLoading      = i18n.New("ゴール・ポートフォリオ", "Goals and portfolios")
	tGoalsBack         = i18n.New("esc 戻る", "esc back")
	tPortfoliosTitle   = i18n.New("ポートフォリオ（自分がオーナーのもの）", "Portfolios (owned by me)")
	tPortfoliosKeys    = i18n.New("j/k 選ぶ  enter 開く  r 取り直す  esc 閉じる", "j/k choose  enter open  r reload  esc close")
	tPortfoliosKeysTab = i18n.New("j/k 選ぶ  enter 開く  tab ゴール  r 取り直す  esc 閉じる", "j/k choose  enter open  tab goals  r reload  esc close")
	tPortfoliosNone    = i18n.New("（ポートフォリオはありません。Asana の API では自分がオーナーのものだけが見えます）", "(no portfolios: Asana's API shows only those you own)")
	tGoalsTitle        = i18n.New("ゴール", "Goals")
	tGoalsTitleCurrent = i18n.New("ゴール（今日を含む期間）", "Goals (current periods)")
	tGoalsKeys         = i18n.New("j/k 選ぶ  enter 開く  c 今の期間だけ / すべて  r 取り直す  esc 閉じる", "j/k choose  enter open  c current / all  r reload  esc close")
	tGoalsKeysTab      = i18n.New("j/k 選ぶ  enter 開く  c 今の期間だけ / すべて  tab ポートフォリオ  r 取り直す  esc 閉じる", "j/k choose  enter open  c current / all  tab portfolios  r reload  esc close")
	tGoalsNone         = i18n.New("（ゴールはありません）", "(no goals)")
	tKindSubgoal       = i18n.New("サブゴール", "Subgoal")
	tKindProject       = i18n.New("プロジェクト", "Project")
	tKindPortfolio     = i18n.New("ポートフォリオ", "Portfolio")
	tKindTask          = i18n.New("タスク", "Task")
)

// What hangs on an Asana task on this computer (anchor.go).
var (
	// tDeskNotSent is said of what is local only. (desk.go's deskNotSent is the same words,
	// moved in 段 10.)
	tDeskNotSent    = i18n.New("Asana には送りません", "not sent to Asana")
	tAnchorProgress = i18n.New("進み具合", "Progress")
	// the local conversations awaiting the user's reply (awaiting.go, Issue #282)
	tAwaitingScope     = i18n.New("返事待ち", "Awaiting reply")
	tAwaitingNone      = i18n.New("返事待ちはありません", "Nothing awaits your reply")
	tAwaitingHead      = i18n.New("? 返事待ち — %s で返事", "? Awaiting reply — %s to reply")
	tAwaitingThread    = i18n.New("会話", "thread")
	tAnchorMissing     = i18n.New("置き場所が見つからない", "Not found")
	tAnchorMissingMark = i18n.New("(見つかりません)", "(not found)")
	tAnchorTemplate    = i18n.New("<!-- asagao: ローカルの会話の発言をマークダウンで書いて保存してください（Asana には送りません）。空のまま閉じると取り消します。 -->",
		"<!-- asagao: write a comment of the local thread in Markdown and save it (not sent to Asana). Close it empty to cancel. -->")
	tAnchorThreadMark   = i18n.New("%s 会話 %d", "%s thread %d")
	tAnchorBarThread    = i18n.New("会話 %d", "thread %d")
	tAnchorSubtasks     = i18n.New("ローカルのサブタスク", "Local subtasks")
	tAnchorThread       = i18n.New("ローカルの会話", "Local thread")
	tAnchorTitle        = i18n.New("%s に付けたローカルのもの", "Local on %s")
	tAnchorSubtasksHead = i18n.New("ローカルのサブタスク %s", "Local subtasks %s")
	tAnchorNoSubtasks   = i18n.New("  （まだありません。a で足します）", "  (none yet; a adds one)")
	tAnchorThreadHead   = i18n.NewN("会話 %d 件", "Thread: %d comment", "Thread: %d comments")
	tAnchorNoThread     = i18n.New("  （まだありません。c で書きます）", "  (none yet; c writes one)")
	tAnchorMore         = i18n.New(" … 続きがあります（enter で全文）", " ... more (enter: all of it)")
	tAnchorCommentIs    = i18n.New("この発言は %s", "This comment: %s")
	tAnchorSendTo       = i18n.New("行き先: %s", "To: %s")
	tAnchorSendBy       = i18n.New("書いた人: %s   あなたのコメントとして送られ、メンバーに通知が飛びます。", "By: %s   Sent as your comment: the members are notified.")
	tAnchorSendCut      = i18n.NewN("（ほか %d 行は省略。全文は会話の画面で見られます）", "(%d more line left out: the thread's screen shows it all)", "(%d more lines left out: the thread's screen shows it all)")
	tAnchorSendAsk      = i18n.New("Asana のコメントとして送りますか？", "Send it as an Asana comment?")
	tAnchorSend         = i18n.New("送る", "Send")
	tAnchorSendEdited   = i18n.New("直してから送る", "Edit, then send")
	tAnchorSending      = i18n.New("Asana に送ります: %s", "Sending to Asana: %s")
	tAnchorSendLater    = i18n.New("次の同期で Asana に送ります: %s", "Sent to Asana at the next sync: %s")
	tAnchorSubtaskAdded = i18n.New("ローカルのサブタスクを足しました（Asana には送りません）: %s", "Added a local subtask (not sent to Asana): %s")
	tAnchorCommented    = i18n.New("ローカルの会話に書きました（Asana には送りません）", "Wrote in the local thread (not sent to Asana)")
	// (written from the list: a terminal of 80 columns has it whole)
	tAnchorCommentAway  = i18n.New("ローカルに書きました（Asana には送りません）— 詳細の %s ローカル で見られます", "Wrote it locally (not sent to Asana) — see the tab %s Local of its detail")
	tAnchorCompleted    = i18n.New("完了にしました: %s", "Completed: %s")
	tAnchorReopened     = i18n.New("未完了に戻しました: %s", "Reopened: %s")
	tAnchorEditFailed   = i18n.New("編集を開始できませんでした: %s", "Could not start editing: %s")
	tAnchorUnchanged    = i18n.New("発言は変わっていません", "The comment is unchanged")
	tAnchorEdited       = i18n.New("発言を直しました", "Edited the comment")
	tAnchorQuoted       = i18n.New("「%s」", "\"%s\"")
	tAnchorWithSubtasks = i18n.New("（サブタスクも一緒に）", " (with its subtasks)")
	tAnchorCommentOf    = i18n.New("%s の発言", "%s's comment")
	tAnchorSentStays    = i18n.New("Asana に送ったコメントは Asana に残ります。", "The comment sent to Asana stays in Asana.")
	tAnchorDeleteAsk    = i18n.New("消しますか？", "Delete it?")
	tAnchorDelete       = i18n.New("消す", "Delete")
	tAnchorDetached     = i18n.NewN("（カスタムフィールドの値 %d 件は詳細の「外れたフィールド」に残ります）", " (%d custom field value stays in the detail's \"Fields it no longer has\")", " (%d custom field values stay in the detail's \"Fields it no longer has\")")
	tAnchorNoLocal      = i18n.New("動かせるローカルのプロジェクトがありません", "No local project to move it to")
	tAnchorMoveTitle    = i18n.New("「%s」をローカルのプロジェクトに動かす", "Move \"%s\" to a local project")
	tAnchorMoved        = i18n.New("ローカルのプロジェクトに動かしました: %s%s", "Moved to a local project: %s%s")
	// tAnchorDeleted's second argument is where it can be put back (⌂ ローカルの動き).
	tAnchorDeleted      = i18n.New("消しました: %s（「%s」から戻せます）", "Deleted: %s (it can be put back from \"%s\")")
	tAnchorDeletedAll   = i18n.New("消しました: %s のローカルのサブタスクと会話（「%s」からまとめて戻せます）", "Deleted the local subtasks and thread of %s (they can be put back from \"%s\")")
	tAnchorNoneYet      = i18n.New("まだありません（AI が Asana のタスクにローカルのサブタスクや会話を書くと、ここに出ます）", "None yet (the local subtasks and threads AI writes on Asana tasks are shown here)")
	tAnchorNone         = i18n.New("ありません", "None")
	tAnchorNoneIn       = i18n.New("「%s」のものはありません（f で絞り込みを変えます）", "None in \"%s\" (f changes the filter)")
	tAnchorListTitle    = i18n.New("%s %s — ローカルのサブタスクと会話のある Asana のタスク (%d)", "%s %s — Asana tasks with local subtasks or a thread (%d)")
	tAnchorMissingTitle = i18n.New("%s %s — キャッシュに無い Asana のタスクのローカルのもの (%d)", "%s %s — local things of Asana tasks not in the cache (%d)")
	tAnchorNothing      = i18n.New("消すものはありません", "Nothing to delete")
	tAnchorDeleteWhat   = i18n.New("「%s」のローカルのサブタスク %d 件と会話の発言 %d 件", "\"%s\": local subtasks %d, thread comments %d")
	tAnchorDeleteAll    = i18n.New("まとめて消しますか？", "Delete them all?")
)

// How long ago, in a few columns (desk.go's shortAgo): 今, 2分, 3時間, 昨日, 4日.
var (
	tAgoNow       = i18n.New("今", "now")
	tAgoMinutes   = i18n.New("%d分", "%dm")
	tAgoHours     = i18n.New("%d時間", "%dh")
	tAgoYesterday = i18n.New("昨日", "1d")
	tAgoDays      = i18n.New("%d日", "%dd")
)

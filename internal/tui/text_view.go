package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of the frame of the screen: panes, header, list, detail, calendar and the
// state of sync (#184, design 3 章).

// Panes and the header.
var (
	tPaneProjects   = i18n.New("プロジェクト", "Projects")
	tPaneDetail     = i18n.New("詳細", "Detail")
	tPaneDetailZoom = i18n.New("詳細（esc で戻る）", "Detail (esc: back)")
	tPaneBoard      = i18n.New("ボード", "Board")
	tBoardNoSection = i18n.New("セクションがありません", "No sections")
	tBoardEmpty     = i18n.New("（なし）", "(none)")
	tHeadSearch     = i18n.New("検索: %s", "Search: %s")
)

// Under a text too long to be drawn whole (markdownlimit.go): the command shows all of it.
var (
	tMarkdownRest      = i18n.NewN("… あと %d 行", "… %d more line", "… %d more lines")
	tMarkdownRestShown = i18n.New("（全部は %s で）", " (all of it: %s)")
)

// The list (filters, title, empty list).
var (
	tFilterOpen      = i18n.New("未完了", "Open")
	tFilterDueWeek   = i18n.New("7 日以内が期限", "Due in 7 days")
	tFilterOverdue   = i18n.New("期限切れ", "Overdue")
	tFilterCompleted = i18n.New("完了済み", "Completed")
	tFilterAll       = i18n.New("すべて", "All")
	// whose tasks are shown where they mix (Issue #270)
	tWhereAll          = i18n.New("Asana とローカル", "Asana and local")
	tWhereLocal        = i18n.New(markLocal+" ローカルだけ", markLocal+" Local only")
	tWhereAsana        = i18n.New("Asana だけ", "Asana only")
	tWhereProjectsOnly = i18n.New("プロジェクトと検索だけ", "Projects and search only")
	tEmptyWhere        = i18n.New("%s を表示しています (%s で切り替え)", "Showing %s (%s to change)")
	tRemoteLocalOnly   = i18n.New("ローカルだけを表示中です (%s で切り替え)", "Showing local tasks only (%s to change)")
	tSearchHint        = i18n.New("タスク名・説明・コメントを検索", "Search task names, notes and comments")
	tListMarked        = i18n.NewN("  印 %d 件", "  %d marked", "  %d marked")
	tListSearch        = i18n.New("検索 (%d)", "Search (%d)")
	tListTasks         = i18n.New("タスク (%s)", "Tasks (%s)")
	tListEmpty         = i18n.New("該当するタスクはありません", "No matching tasks")
	// Why the list is empty and what to press (emptyListLines, #215).
	tEmptySearch   = i18n.New("検索で絞っています (%s で解除)", "Narrowed by a search (%s to clear)")
	tEmptySaved    = i18n.New("保存した検索を表示しています (%s で変更)", "Showing a saved search (%s to change)")
	tEmptyTag      = i18n.New("タグで絞っています (%s で変更)", "Narrowed by a tag (%s to change)")
	tEmptyField    = i18n.New("フィールドで絞っています (%s で変更)", "Narrowed by a field (%s to change)")
	tEmptyHideDone = i18n.New("完了済みを隠しています (%s で変更)", "Completed tasks are hidden (%s to change)")
	tEmptyFilter   = i18n.New("「%s」だけを表示しています (%s で変更)", "Showing only %q (%s to change)")
	tEmptyAdd      = i18n.New("%s でタスクを追加", "%s to add a task")
	tListSending   = i18n.New(" → %s (上げています)", " → %s (sending)")
	// Under the list's two-line items: how many tasks are below (openspec tui-charm design-2.md 1 章).
	tListMore = i18n.New("↓ あと %d 件", "↓ %d more")
	// The chips of what the user should do (item.go taskChips, design.md 1.2).
	tChipApprove = i18n.New("要承認", "Approve")
	tChipPending = i18n.New("承認待ち", "Pending")
	tChipPRFix   = i18n.New("PR 要修正", "PR to fix")
	tChipReply   = i18n.New("返事待ち", "Reply")
)

// The detail.
var (
	tDetailNone         = i18n.New("タスクを選択してください", "Select a task")
	tDetailBack         = i18n.New("← backspace で戻る", "← backspace: back")
	tDetailAssignee     = i18n.New("担当", "Assignee")
	tDetailUnassigned   = i18n.New("未割り当て", "Unassigned")
	tDetailDue          = i18n.New("期日", "Due")
	tDetailStart        = i18n.New("開始日", "Start")
	tDetailNone2        = i18n.New("なし", "None")
	tDetailAddProject   = i18n.New("＋ プロジェクトに追加 / 外す", "+ Add to / remove from projects")
	tDetailLiked        = i18n.New("（いいね済み）", " (liked)")
	tDetailTags         = i18n.New("タグ", "Tags")
	tDetailFollowers    = i18n.New("フォロワー", "Followers")
	tDetailListSep      = i18n.New("、", ", ")
	tDetailLikes        = i18n.New("いいね", "Likes")
	tDetailNoLikes      = i18n.New("%s なし", "%s none")
	tDetailReadOnly     = i18n.New("  （変更不可）", "  (read only)")
	tDetailDetached     = i18n.New("外れたフィールド（enter で消す）", "Fields it no longer has (enter clears)")
	tDetailOpen         = i18n.New("☐ 未完了", "☐ Open")
	tDetailDone         = i18n.New("☑ 完了", "☑ Complete")
	tDetailState        = i18n.New("状態", "State")
	tDetailKind         = i18n.New("種類", "Kind")
	tDetailKindTask     = i18n.New("タスク", "Task")
	tDetailApproval     = i18n.New("承認", "Approval")
	tDetailStatus       = i18n.New("ステータス", "Status")
	tDetailParent       = i18n.New("親タスク", "Parent")
	tDetailNotes        = i18n.New("説明", "Notes")
	tDetailNoNotes      = i18n.New("  なし（enter で書く）", "  none (enter to write)")
	tDetailSaved        = i18n.New("  ✓保存済み", "  ✓saved")
	tDetailAttach       = i18n.New("＋ ファイルを添付", "+ Attach a file")
	tDetailAddSubtask   = i18n.New("＋ サブタスクを追加", "+ Add a subtask")
	tDetailWaitingOn    = i18n.New("待っているタスク", "Waiting on")
	tDetailWaitedBy     = i18n.New("待たれているタスク", "Waited on by")
	tDetailAddWaitingOn = i18n.New("＋ 待つタスクを追加（依存関係）", "+ Add a task it waits on (dependency)")
	tDetailAddWaitedBy  = i18n.New("＋ このタスクを待つタスクを追加", "+ Add a task waiting on it")
	tDetailAddComment   = i18n.New("＋ コメントを書く（エディタ）", "+ Write a comment (editor)")
	tDetailUnsent       = i18n.New("（未送信）", "(unsent)")
	tDetailNoComments   = i18n.New("コメントは未取得です（オンライン時に自動で取得します）", "Comments are not fetched yet (they are, by themselves, when online)")
)

// Dates.
var (
	tToday     = i18n.New("今日", "Today")
	tTomorrow  = i18n.New("明日", "Tomorrow")
	tYesterday = i18n.New("昨日", "Yesterday")
	tWeekday   = i18n.New("%s曜", "%s")
	tTodayAt   = i18n.New("今日 %s", "Today %s")
	// Yesterday at a time: comments and the desk's activity rows write it alike (#211).
	tYesterdayAt = i18n.New("昨日 %s", "Yesterday %s")
)

// The calendar.
var (
	tCalNoTasks  = i18n.New("%s のタスクはありません（a で追加）", "No tasks on %s (a adds one)")
	tCalDayTasks = i18n.New("%s のタスク", "Tasks on %s")
	tCalToday    = i18n.New(" 今日", " today")
	tCalMore     = i18n.New("他 %d 件", "%d more")
	tCalTitle    = i18n.New("カレンダー %d年%d月", "Calendar %d/%02d")
)

// The state of sync (header) and the status line.
var (
	tSyncing          = i18n.New("%s 同期中", "%s Syncing")
	tSyncBusy         = i18n.New("%s 別の asagao が同期中（少し後にもう一度同期します）", "%s Another asagao is syncing (syncs again shortly)")
	tSyncAccount      = i18n.New("%s アカウントが違うため同期を停止中", "%s Sync stopped: another account")
	tSyncOffline      = i18n.New("%s オフライン", "%s Offline")
	tSyncNotLoggedIn  = i18n.New("%s 未ログイン（asagao auth login --pat）", "%s Not logged in (asagao auth login --pat)")
	tSyncLogInAgain   = i18n.New("%s ログインし直してください（案内は下の行）", "%s Log in again (see the line below)")
	tSyncOfflineErr   = i18n.New("○ オフライン（%s）", "○ Offline (%s)")
	tSyncDone         = i18n.New("● 同期済み %s", "● Synced %s")
	tBrowserFailed    = i18n.New("ブラウザを開けませんでした: %s", "Could not open the browser: %s")
	tBrowserOpened    = i18n.New("ブラウザで開きました", "Opened in the browser")
	tProjectLoadError = i18n.New("プロジェクトの読み込みに失敗: %s", "Could not load the project: %s")
	tSentNotFetched   = i18n.New("%s。まだ取得していません（オンラインなら自動で取得します）", "%s. Not fetched yet (it is, by itself, when online)")
	tTaskNotFetched   = i18n.New("このタスクはまだ取得していません（オンラインなら自動で取得します）", "The task is not fetched yet (it is, by itself, when online)")
	tNotifNotFetched  = i18n.New("通知のタスクはまだ取得していません（オンラインなら自動で取得します）", "The notification's task is not fetched yet (it is, by itself, when online)")
	tDetailOffline    = i18n.New("詳細を取得できませんでした（オフライン表示）: %s", "Could not fetch the details (showing the cache): %s")
	tAttachmentsHint  = i18n.New("（Asana のアプリ設定で attachments:read の権限を追加し、config の scopes にも足してから auth login し直してください）", " (add the attachments:read permission in the Asana app's settings and to scopes in the config, then auth login again)")
)

// The named views of a project (views.go, Issue #242).
var (
	tViewsLoadFailed      = i18n.New("ビューを読み込めませんでした（保存・削除はしません）: %s", "Could not read the views (nothing is saved or deleted): %s")
	tViewsNone            = i18n.New("このプロジェクトにはビューがありません（%s で保存）", "This project has no views (%s to save one)")
	tViewsNoNumber        = i18n.New("ビュー %d はありません", "There is no view %d")
	tViewsProjectOnly     = i18n.New("ビューはプロジェクトで使えます", "Views are for projects")
	tViewChosen           = i18n.New("ビュー「%s」", "View “%s”")
	tViewMissing          = i18n.New("ビュー「%s」の条件のうち、見つからないもの（%s）を外しました", "Left out what view “%s” has that is not found (%s)")
	tViewMissingTags      = i18n.New("タグ %d つ", "%d tag(s)")
	tViewMissingFields    = i18n.New("項目 %d つ", "%d field value(s)")
	tViewMissingPeople    = i18n.New("担当者 %d 人", "%d person(s)")
	tViewMissingColumns   = i18n.New("列 %d つ", "%d column(s)")
	tViewMissingJoin      = i18n.New("、", ", ")
	tViewDeleteAsk        = i18n.New("「%s」を削除しますか", "Delete “%s”?")
	tViewSaved            = i18n.New("ビュー「%s」を保存しました", "Saved view “%s”")
	tViewOverwritten      = i18n.New("「%s」を上書きしました", "Overwrote “%s”")
	tViewDeleted          = i18n.New("ビュー「%s」を削除しました", "Deleted view “%s”")
	tViewGone             = i18n.New("「%s」はもうありません", "“%s” is no longer there")
	tViewSavedSearchShown = i18n.New("保存した検索を出しているあいだは、ビューに保存できません", "A view cannot be saved while a saved search is shown")
	tViewSaveFailed       = i18n.New("ビューを保存できませんでした: %s", "Could not save the view: %s")
	tViewModeList         = i18n.New("リスト", "List")
	tViewModeBoard        = i18n.New("ボード", "Board")
	tViewModeTimeline     = i18n.New("タイムライン", "Timeline")
	tViewModeCalendar     = i18n.New("カレンダー", "Calendar")
	tPromptViewName       = i18n.New("ビューの名前: ", "View name: ")
	tPromptViewNameHint   = i18n.New("今の表示（表示形式・絞り込み・グループ分け）をこの名前で保存", "Saves what is shown (mode, filters, grouping) under this name")
)

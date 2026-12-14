package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of the rest of the TUI (#184 段 10): the list's groups (data.go), the inbox,
// the timeline, images, the pickers of comments, attachments, sections, tags, parents,
// start dates, time tracking, the project's custom fields and brief, saved and remote
// searches, and the reset.

// Shared by these screens.
var (
	tUnsent         = i18n.New("未送信", "unsent")
	tUnsentSuffix   = i18n.New("%s・未送信", "%s · unsent")
	tItemDeleteDots = i18n.New("削除する…", "Delete...")
	tDelAsk         = i18n.New("%sを削除しますか？%s", "Delete %s?%s")
	tDelNoUndo      = i18n.New("（Asana に送ったあとは取り消せません）", " (it cannot be undone once sent to Asana)")
	tDelRestorable  = i18n.New("（「%s」から戻せます）", " (it can be put back from \"%s\")")
	tMoved          = i18n.New("移動しました: %s → %s", "Moved: %s → %s")
)

// The list's groups and headers (data.go, inbox.go, lazy.go).
var (
	tSearchResults      = i18n.New("検索結果 (%d)", "Search results (%d)")
	tSearchResultsAsana = i18n.New("検索結果 (%d・Asana も)", "Search results (%d, Asana too)")
	tGroupToday         = i18n.New("今日", "Today")
	tGroupWeek          = i18n.New("7日以内", "Within 7 days")
	tGroupLater         = i18n.New("それ以降", "Later")
	tDayUnknown         = i18n.New("日時不明", "Unknown date")
	tDayYesterday       = i18n.New("昨日", "Yesterday")
	tDayWeekday         = i18n.New("%s(%s)", "%s (%s)")
	tSectionUnknown     = i18n.New("セクション不明", "Unknown section")
	tInboxName          = i18n.New("受信トレイ", "Inbox")
	tRecentName         = i18n.New("最近の更新", "Recent updates")
	tUnfetchedNote      = i18n.New("このプロジェクトのタスクはまだ取得していません。開くと取得します（オフラインのときは次の同期で）",
		"This project's tasks are not fetched yet. Opening it fetches them (offline: at the next sync)")
	tProjectFetchFailed = i18n.New("プロジェクトのタスクを取得できませんでした（次の同期で取得します）: %s", "Could not fetch the project's tasks (the next sync fetches them): %s")
)

// The inbox (inbox.go).
var (
	tInboxProjectNotSynced = i18n.New("プロジェクト「%s」は同期していません", "The project \"%s\" is not synced")
	tInboxNotTask          = i18n.New("タスク以外の通知です（%s）。Asana で確認してください", "Not about a task (%s): see it in Asana")
	tInboxChoose           = i18n.New("通知を選んでください", "Choose a notification")
	tInboxMarkedRead       = i18n.New("既読にしました", "Marked it read")
	tInboxMarkedUnread     = i18n.New("未読に戻しました", "Marked it unread")
	tInboxNoUnread         = i18n.New("未読の通知はありません", "No unread notifications")
	tInboxAllRead          = i18n.NewN("%d 件を既読にしました", "Marked %d read", "Marked %d read")
)

// The timeline (timeline.go): its marks of dependencies are in the help too (keymap.go).
var (
	tTlTitle     = i18n.New("タイムライン", "Timeline")
	tTlFrom      = i18n.New(" %d/%d/%d〜", " %d/%d/%d-")
	tTlBefore    = i18n.New("前", "B")
	tTlAfter     = i18n.New("後", "A")
	tTlWaiting   = i18n.New("待", "W")
	tTlBothMarks = i18n.New("前 / 後", "B / A")
	// Layouts of time.Format: the first day shown and the first day of each month.
	tTlMonth     = i18n.New("1月", "Jan")
	tTlYearMonth = i18n.New("2006年1月", "Jan 2006")
)

// Images and attachments (images.go, markdown.go, attachments.go).
var (
	tNoAttachments    = i18n.New("添付ファイルを取得できません（オフライン）", "Cannot fetch the attachments (offline)")
	tImgNotFetched    = i18n.New("添付ファイルはまだ取得していません（オンラインでタスクを開くと取得します）", "The attachments are not fetched yet (opening the task online fetches them)")
	tImgNone          = i18n.New("画像はありません", "No images")
	tImgCannotShow    = i18n.New("画像を表示できません", "Cannot show images")
	tImgPreparing     = i18n.NewN("画像を準備しています（%d 件）…", "Preparing %d image...", "Preparing %d images...")
	tImgFetchFailed   = i18n.New("画像を取得できませんでした", "Could not fetch the images")
	tImgSomeFailed    = i18n.New("一部の画像を取得できませんでした: %s", "Could not fetch some images: %s")
	tImgLabel         = i18n.New("[画像%d]", "[image %d]")
	tImgHintShow      = i18n.New("（i で表示）", " (i shows it)")
	tImgHintLoading   = i18n.New("（読み込み中…）", " (loading...)")
	tImgHintError     = i18n.New("（表示できません: %s）", " (cannot show it: %s)")
	tImgHintPreparing = i18n.New("（表示準備中…）", " (preparing...)")
	tImgUnreadable    = i18n.New("画像として読めません（%s）: %w", "cannot read it as an image (%s): %w")
	tImgShowFailed    = i18n.New("画像%d を表示できません: %s", "Cannot show image %d: %s")
)

// A comment's and an attachment's actions (comment_edit.go).
var (
	tItemComment       = i18n.New("コメント「%s」", "Comment \"%s\"")
	tItemRewrite       = i18n.New("書き直す（エディタ）", "Rewrite (editor)")
	tItemAttachment    = i18n.New("添付「%s」", "Attachment \"%s\"")
	tDelThisComment    = i18n.New("このコメント", "this comment")
	tDelThisAttachment = i18n.New("この添付", "this attachment")
	tDelThisImage      = i18n.New("説明に埋め込まれたこの画像", "this image in the notes")
	tCommentDeleted    = i18n.New("コメントを削除しました", "Deleted the comment")
	tAttachmentDeleted = i18n.New("添付を削除しました", "Deleted the attachment")
	tRewriteCancelled  = i18n.New("書き直しを取り消しました（削除は enter →「削除する」）", "Cancelled the rewrite (to delete it: enter, then \"Delete\")")
	tCommentUnchanged  = i18n.New("コメントは変わっていません", "The comment is unchanged")
	tCommentRewritten  = i18n.New("コメントを書き直しました", "Rewrote the comment")
	tClearDetachedAsk  = i18n.New("外れたフィールド「%s」の手元の値を消しますか？（もう書き直せません）", "Clear the local value of the detached field \"%s\"? (it can no longer be changed)")
)

// Sections, tags, the due and start dates, parents (board.go, collapse.go, mysections.go,
// pickers.go, startdate.go, taskops.go, quickadd.go).
var (
	tTagFilterTitle   = i18n.New("タグで絞り込む", "Filter by tag")
	tTagFilterAll     = i18n.New("（すべてのタスク）", "(all tasks)")
	tTagOpen          = i18n.New("未完了 %d", "%d open")
	tMoveNoProject    = i18n.New("どのプロジェクトのセクションに移動するか決められません（プロジェクトを開いてから m を押してください）", "Cannot tell which project's sections to move to (open the project, then press m)")
	tMoveSectionTitle = i18n.New("移動先のセクション（%s）", "Move to section (%s)")
	tNoSections       = i18n.New("このプロジェクトにはセクションがありません", "This project has no sections")
	tMovedLocal       = i18n.New("手元のタスクを「%s」に移しました（Asana には送りません）: %s", "Moved the local task to \"%s\" (not sent to Asana): %s")
	tViewSearching    = i18n.New("検索中は表示を切り替えられません（esc で検索を解除）", "The view cannot change while searching (esc clears the search)")
	tListOnly         = i18n.New("%sはリスト表示だけです", "%s is shown as a list only")
	tRenameNoSection  = i18n.New("名前を変えるセクションが決まりません（プロジェクトのリストかボードで使ってください）", "No section to rename (use it in a project's list or board)")
	tSectionRenamed   = i18n.New("セクション名を変更しました: %s", "Renamed the section: %s")
	tMyMoveTitle      = i18n.New("移動先（マイタスクのセクション）", "Move to (a section of My Tasks)")
	tMovedMy          = i18n.New("移動しました: %s → %s（マイタスク）", "Moved: %s → %s (My Tasks)")
	tDueSet           = i18n.New("期日を %s にしました", "Set the due date to %s")
	tDueCleared       = i18n.New("期日をなしにしました: %s", "Cleared the due date: %s")
	tFilterPickTitle  = i18n.New("絞り込み", "Filter")
	tTagsTitle        = i18n.New("タグ（%s）  enter / space で付け外し・esc で閉じる", "Tags (%s)  enter / space toggles · esc closes")
	tTagNew           = i18n.New("＋ 新しいタグを作る…", "+ New tag...")
	tTagAdded         = i18n.New("タグを付けました: #%s", "Added the tag: #%s")
	tStartNone        = i18n.New("開始日なし", "No start date")
	tStartTitle       = i18n.New("開始日（%s）", "Start date (%s)")
	tStartNeedsDue    = i18n.New("  ※先に期日が必要です", "  * a due date is needed first")
	tStartSet         = i18n.New("開始日を %s にしました", "Set the start date to %s")
	tStartCleared     = i18n.New("開始日をなしにしました: %s", "Cleared the start date: %s")
	tDelLocalNote     = i18n.New("（まだ送っていないタスクなので、すぐ消えます）", " (it is not sent yet, so it goes right away)")
	tDelQueuedNote    = i18n.NewN("（未送信の変更 %d 件も消えます。送るまでは「未送信の変更」から取り消せます）",
		" (its %d unsent change goes too; until it is sent, it can be undone from the unsent changes)",
		" (its %d unsent changes go too; until it is sent, it can be undone from the unsent changes)")
	tDelUndoNote     = i18n.New("（送るまでは「未送信の変更」から取り消せます）", " (until it is sent, it can be undone from the unsent changes)")
	tTaskDeleted     = i18n.New("削除しました: %s", "Deleted: %s")
	tParentTitle     = i18n.New("親タスクを選ぶ（%s をサブタスクにする）", "Choose a parent (%s becomes its subtask)")
	tParentRemove    = i18n.New("（親タスクから外す）", "(no parent)")
	tParentNone      = i18n.New("親にできるタスクがありません", "No task can be the parent")
	tParentRemoved   = i18n.New("親タスクから外しました: %s", "Removed from its parent: %s")
	tParentSet       = i18n.New("「%s」のサブタスクにしました: %s", "Made a subtask of \"%s\": %s")
	tQuickTagsFailed = i18n.New(" エラー: タグを付けられませんでした: %s", " Error: could not add the tags: %s")
	tQuickKept       = i18n.New("（%s）", " (%s)")
)

// Time tracking (timetracking.go).
var (
	tTimeLoadFailed = i18n.New("作業時間を読み込めませんでした: %s", "Could not read the time entries: %s")
	tTimeFromCache  = i18n.New("（Asana から読めなかったため、キャッシュの内容）", " (from the cache: Asana could not be read)")
	tTimeTitle      = i18n.NewN("作業時間（%[2]s）  合計 %[3]s（%[1]d 件）", "Time (%[2]s)  total %[3]s (%[1]d entry)", "Time (%[2]s)  total %[3]s (%[1]d entries)")
	tTimeAdd        = i18n.New("＋ 作業時間を記録する…", "+ Record time...")
	tTimeEntryTitle = i18n.New("作業時間 %s", "Time %s")
	tTimeEdit       = i18n.New("時間・日を直す…", "Change the time or day...")
	tTimeBack       = i18n.New("戻る", "Back")
	tTimeDeleteAsk  = i18n.New("この作業時間の記録を削除しますか？（Asana に送ったあとは取り消せません）", "Delete this time entry? (it cannot be undone once sent to Asana)")
	tTimeDeleted    = i18n.New("作業時間の記録を削除しました", "Deleted the time entry")
	tTimeChanged    = i18n.New("作業時間を直しました", "Changed the time entry")
	tTimeRecorded   = i18n.New("作業時間を記録しました: %s", "Recorded time: %s")
)

// A project's custom fields (projectfields.go).
var (
	tNewOptionPrompt   = i18n.New("新しい選択肢（%s）: ", "New option (%s): ")
	tNewOptionHint     = i18n.New("名前（Enter で選択肢に足して設定する / Esc で取り消し）", "Name (Enter adds the option and sets it / Esc cancels)")
	tFieldSetNewOption = i18n.New("「%s」を「%s」にしました（選択肢「%s」は同期のときに Asana に足します）", "Set \"%s\" to \"%s\" (the option \"%s\" is added in Asana at the sync)")
	tFieldsNotFetched  = i18n.New("このワークスペースのカスタムフィールドがまだ取得されていません（同期すると選べます）", "This workspace's custom fields are not fetched yet (sync to choose them)")
	tFieldsPlan        = i18n.New("無料プランでは、プロジェクトのフィールド設定を読めません（Asana が 402 を返しました）", "A free plan cannot read the project's custom field settings (Asana answered 402)")
	tProjectFieldsKeys = i18n.New("カスタムフィールド（%s）  enter / space で追加・外す・esc で閉じる", "Custom fields (%s)  enter / space adds or removes · esc closes")
	tFieldRemoveAsk    = i18n.New("カスタムフィールド「%s」をこのプロジェクトから外しますか？（このプロジェクトのタスクから、このフィールドと値が外れます）", "Remove the custom field \"%s\" from this project? (its tasks lose the field and their values)")
	tFieldRemove       = i18n.New("外す", "Remove")
	tFieldAdded        = i18n.New("カスタムフィールド「%s」をプロジェクトに追加しました", "Added the custom field \"%s\" to the project")
	tFieldRemoved      = i18n.New("カスタムフィールド「%s」をプロジェクトから外しました", "Removed the custom field \"%s\" from the project")
)

// The project's brief in the editor (project_brief.go). tBriefHelp is the head of the file
// (removed in either language: its lines start with #).
var (
	tBriefHelp = i18n.New(`# asagao: プロジェクトブリーフ（概要のページ）です。保存してエディタを閉じると変更します（オフラインでも積み、同期で送ります）。
# title: ブリーフのタイトル
# 下の --- のあとが本文（マークダウン。見出し・罫線・画像も使えます。| a | b | の表は Asana の表にします）です。
# `+"```"+`asana-html のブロックは、表や埋め込み（Asana の HTML のまま）です。表の文字はその中で直せます。ブロックを消すと、表や埋め込みも消えます。`,
		`# asagao: the project's brief (its overview page). Save and close the editor to change it (offline too: it is sent at the sync).
# title: the brief's title
# The text is after the --- below (Markdown: headings, rules and images too; a | a | b | table becomes an Asana table).
# `+"```"+`asana-html blocks are tables and embeds (Asana's HTML as it is). The text of a table can be changed in it. Deleting a block deletes the table or embed.`)
	tBriefChanged   = i18n.New("ブリーフを変更しました", "Changed the brief")
	tBriefNone      = i18n.New("このプロジェクトにはブリーフがありません", "This project has no brief")
	tBriefDeleteAsk = i18n.New("ブリーフを削除しますか？（Asana に送ったあとは取り消せません）", "Delete the brief? (it cannot be undone once sent to Asana)")
	tBriefDeleted   = i18n.New("ブリーフを削除しました", "Deleted the brief")
)

// Saved and remote searches (searches.go, remotesearch.go).
var (
	tSavedLoadFailed = i18n.New("保存した検索を読み込めませんでした: %s", "Could not read the saved searches: %s")
	tSavedNone       = i18n.New("保存した検索はありません（asagao searches save <名前> で保存）", "No saved searches (save one with asagao searches save <name>)")
	tSavedTitle      = i18n.New("保存した検索", "Saved searches")
	tSavedClear      = i18n.New("（解除）", "(clear)")
	tSavedCurrent    = i18n.New("（現在）", " (current)")
	tSavedHeader     = i18n.New("保存した検索「%s」(%d)", "Saved search \"%s\" (%d)")
	tSavedFoot       = i18n.New("保存: %s", "saved: %s")
	tRemoteNeedQuery = i18n.New("先に / で検索する語を入れてください（Asana でも探します）", "Type a search with / first (then Asana is searched too)")
	tRemoteOffline   = i18n.New("オフラインのため Asana では探せません", "Asana cannot be searched offline")
	tRemoteSearching = i18n.New("Asana で「%s」を探しています…", "Searching Asana for \"%s\"...")
	tRemoteFailed    = i18n.New("Asana では探せませんでした: %s", "Could not search Asana: %s")
	tRemoteFound     = i18n.NewN("Asana で %d 件見つかりました", "Found %d in Asana", "Found %d in Asana")
	tRemoteTypeahead = i18n.New("（プランに検索 API がないため、タスク名の先頭で探しました）", " (the plan has no search API, so the start of task names was matched)")
)

// The reset of the local data (reset.go).
var (
	tResetAsk       = i18n.New("ローカルのデータを初期化しますか？（ログイン情報は残り、次の同期でログイン中のアカウントのデータを取り込みます）", "Reset the local data? (the login stays; the next sync brings in the logged-in account's data)")
	tResetDo        = i18n.New("初期化する", "Reset")
	tResetAskUnsent = i18n.NewN("ローカルのデータを初期化しますか？ Asana に送っていない変更 %d 件も消えます。消した変更の内容は、破棄した変更の一覧（%s）から確認できます（JSON ファイルにも自動でバックアップします）",
		"Reset the local data? %d change not sent to Asana is lost too. It can be seen in the list of discarded changes (%s) (it is backed up to a JSON file too)",
		"Reset the local data? %d changes not sent to Asana are lost too. They can be seen in the list of discarded changes (%s) (they are backed up to a JSON file too)")
	tResetDoUnsent = i18n.NewN("未送信の %d 件ごと初期化する", "Reset with the %d unsent change", "Reset with the %d unsent changes")
	tResetDeskKept = i18n.NewN("手元だけのタスク %d 件は消えません。", "The %d local-only task stays.", "The %d local-only tasks stay.")
	tResetGrew     = i18n.New("未送信の変更が増えたため、何も消さずに初期化をやめました。もう一度確かめてください", "Unsent changes grew, so nothing was reset. Check again")
	tResetBusy     = i18n.New("別の asagao が同期・送信中のため初期化できません。終わってからやり直してください", "Another asagao is syncing or sending, so it cannot be reset. Try again once it is done")
	tResetDone     = i18n.New("ローカルのデータを初期化しました。ログイン中のアカウントで同期します", "Reset the local data. Syncing with the logged-in account")
	tResetBackup   = i18n.NewN("（未送信の変更 %d 件と破棄の記録のバックアップ: %s）", " (the backup of the %d unsent change and the discard records: %s)", " (the backup of the %d unsent changes and the discard records: %s)")
	tResetKey      = i18n.New("%s で初期化", "%s resets")
)

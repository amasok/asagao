package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of writing and editing tasks: the prompts, the editor, the outbox, the field
// list and the choosers of one task (#184, design 3 章).

// Said after many changes.
var (
	tCancelled  = i18n.New("取り消しました", "Cancelled")
	tWriteError = i18n.New("エラー: %s", "Error: %s")
	tCurrent    = i18n.New("現在", "current")
	tUnassigned = i18n.New("（未割り当て）", "(unassigned)")
	tSelfMark   = i18n.New("%s（自分）", "%s (me)")
)

// The prompts (write.go openPrompt) and their placeholders.
var (
	tPromptCreate          = i18n.New("新しいタスク: ", "New task: ")
	tPromptCreateHint      = i18n.New("タスク名  （例: 牛乳を買う @me 明日 #買い物 / +3d / 2026-12-01）", "Task name  (e.g. Buy milk @me tomorrow #shopping / +3d / 2026-12-01)")
	tPromptComment         = i18n.New("コメント: ", "Comment: ")
	tPromptCommentHint     = i18n.New("Enter で投稿 / Esc で取り消し", "Enter: post / Esc: cancel")
	tPromptSectionName     = i18n.New("セクション名: ", "Section name: ")
	tPromptRenameHint      = i18n.New("Enter で変更 / Esc で取り消し", "Enter: rename / Esc: cancel")
	tPromptNewSection      = i18n.New("新しいセクション: ", "New section: ")
	tPromptAddHint         = i18n.New("Enter で追加 / Esc で取り消し", "Enter: add / Esc: cancel")
	tPromptTagName         = i18n.New("タグ名: ", "Tag name: ")
	tPromptTime            = i18n.New("作業時間: ", "Time: ")
	tPromptTimeHint        = i18n.New("1h30m / 45m / 1:30 のあとに日付（昨日 / 2026-11-12。省略で今日）", "1h30m / 45m / 1:30, then a date (yesterday / 2026-11-12; today if left out)")
	tPromptSubtask         = i18n.New("サブタスク: ", "Subtask: ")
	tPromptSubtaskHint     = i18n.New("サブタスク名  （例: 見積もりを取る @me +3d）", "Subtask name  (e.g. Get a quote @me +3d)")
	tPromptDue             = i18n.New("期日: ", "Due: ")
	tPromptDueHint         = i18n.New("2026-12-01 / 明日 / +3d（空欄で期日なし）", "2026-12-01 / tomorrow / +3d (empty: no due date)")
	tPromptStart           = i18n.New("開始日: ", "Start: ")
	tPromptStartHint       = i18n.New("2026-12-01 / 明日 / +3d（空欄で開始日なし。期日より後にはできません）", "2026-12-01 / tomorrow / +3d (empty: no start date; not after the due date)")
	tPromptNewTag          = i18n.New("新しいタグ: ", "New tag: ")
	tPromptNewTagHint      = i18n.New("タグ名", "Tag name")
	tPromptDuplicate       = i18n.New("複製したタスクの名前: ", "Name of the copy: ")
	tPromptNewProject      = i18n.New("新しいプロジェクト: ", "New project: ")
	tPromptProjectHint     = i18n.New("プロジェクト名（すぐ Asana に作られます）", "Project name (made in Asana at once)")
	tPromptTemplateProject = i18n.New("テンプレートから作るプロジェクト: ", "Project from the template: ")
	tPromptCopyProject     = i18n.New("複製したプロジェクトの名前: ", "Name of the project's copy: ")
	tPromptDepSearch       = i18n.New("タスクを検索: ", "Search tasks: ")
	tPromptDepSearchHint   = i18n.New("タスク名の一部", "Part of a task name")
	tPromptAttach          = i18n.New("添付するファイル: ", "File to attach: ")
	tPromptAttachHint      = i18n.New("~/Downloads/見積書.pdf（ファイルのパス）", "~/Downloads/quote.pdf (the file's path)")
	tPromptAddPull         = i18n.New("結び付ける PR: ", "PR to link: ")
	tPromptAddPullHint     = i18n.New("PR の URL か owner/name#番号", "The PR's URL or owner/name#number")
	tPromptLocalSubtask    = i18n.New("ローカルのサブタスク: ", "Local subtask: ")
	tPromptLocalSubHint    = i18n.New("名前（Asana には送りません）", "Name (not sent to Asana)")
	tPromptLocalNote       = i18n.New("ローカルの会話: ", "Local note: ")
	tPromptLocalNoteHint   = i18n.New("Enter で書く（Asana には送りません）/ Esc で取り消し", "Enter: write (not sent to Asana) / Esc: cancel")
	tPromptAsk             = i18n.New("エージェントに聞く: ", "Ask the agent: ")
)

// promptTexts are the prompt and its placeholder of each kind (no placeholder: none).
var promptTexts = map[promptKind][2]*i18n.Text{
	promptCreate:           {&tPromptCreate, &tPromptCreateHint},
	promptComment:          {&tPromptComment, &tPromptCommentHint},
	promptRenameSection:    {&tPromptSectionName, &tPromptRenameHint},
	promptNewSection:       {&tPromptNewSection, &tPromptAddHint},
	promptRenameTag:        {&tPromptTagName, &tPromptRenameHint},
	promptTimeAdd:          {&tPromptTime, &tPromptTimeHint},
	promptTimeEdit:         {&tPromptTime, &tPromptTimeHint},
	promptSubtask:          {&tPromptSubtask, &tPromptSubtaskHint},
	promptDue:              {&tPromptDue, &tPromptDueHint},
	promptStart:            {&tPromptStart, &tPromptStartHint},
	promptBulkStart:        {&tPromptStart, &tPromptStartHint},
	promptNewTag:           {&tPromptNewTag, &tPromptNewTagHint},
	promptDuplicate:        {&tPromptDuplicate, nil},
	promptNewProject:       {&tPromptNewProject, &tPromptProjectHint},
	promptTemplateProject:  {&tPromptTemplateProject, &tPromptProjectHint},
	promptDuplicateProject: {&tPromptCopyProject, &tPromptProjectHint},
	promptDepSearch:        {&tPromptDepSearch, &tPromptDepSearchHint},
	promptAttach:           {&tPromptAttach, &tPromptAttachHint},
	promptAddPull:          {&tPromptAddPull, &tPromptAddPullHint},
	promptAnchorSubtask:    {&tPromptLocalSubtask, &tPromptLocalSubHint},
	promptAnchorComment:    {&tPromptLocalNote, &tPromptLocalNoteHint},
	promptAsk:              {&tPromptAsk, nil},
	promptViewName:         {&tPromptViewName, &tPromptViewNameHint},
	promptProposalName:     {&tPromptProposalName, &tPromptProposalHint},
}

// The task prompt (write.go) and what is said after writing.
var (
	tPromptAskHint   = i18n.New("Enter で送る / Esc でやめる（%s）", "Enter: send / Esc: cancel (%s)")
	tCreateHeadAsana = i18n.New("Asana に追加 ▸ ", "Add to Asana ▸ ")
	tCreateHeadLocal = i18n.New("ローカルに追加 ▸ ", "Add locally ▸ ")
	tCreateHintAsana = i18n.New("タスク名  （例: 牛乳を買う @me 明日 #買い物 / +3d / 2026-12-01）",
		"Task name  (e.g. Buy milk @me tomorrow #shopping / +3d / 2026-12-01)")
	tCreateHintLocal = i18n.New("タスク名  （例: 計測の手順を決める 明日）— Asana には送りません",
		"Task name  (e.g. Decide how to measure tomorrow) — not sent to Asana")
	// the line above the task prompt when tab switches it (Issue #269)
	tCreateGuideHere = i18n.New("tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、このプロジェクトに置く）",
		"tab ⇄ ⌂ switch to local (not sent to Asana; placed in this project)")
	tCreateGuideDefault = i18n.New("tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、ローカルの「%s」に置く）",
		"tab ⇄ ⌂ switch to local (not sent to Asana; placed in the local \"%s\")")
	tCreateGuideUnder = i18n.New("tab ⇄ ⌂ ローカルに切り替え（Asana には送らず、このタスクの下に置く）",
		"tab ⇄ ⌂ switch to local (not sent to Asana; placed under this task)")
	tCreateGuideBack        = i18n.New("tab ⇄ Asana に戻す（今はローカル: Asana には送りません）", "tab ⇄ back to Asana (local now: not sent to Asana)")
	tCreateGuideBackDefault = i18n.New("tab ⇄ Asana に戻す（今はローカル: 「%s」に置きます）", "tab ⇄ back to Asana (local now: placed in \"%s\")")
	tDeskAddedHidden        = i18n.New("ローカルに追加しました（Asana には送りません。この画面には出ません。リストで見られます）: ",
		"Added locally (not sent to Asana; not shown here, see the list): ")
	tPlaceChanged     = i18n.New("置き先が変わったので作りませんでした（打った文は残しています）", "Not created: where it goes has changed (what you typed is kept)")
	tLocalNoPlace     = i18n.New("ここにはローカルのタスクを置けないので作りませんでした（打った文は残しています）", "Not created: a local task cannot go here (what you typed is kept)")
	tDeskAddedDefault = i18n.New("ローカルの「%s」に追加しました（Asana には送りません）: ", "Added to the local \"%s\" (not sent to Asana): ")
	tWriteCreated     = i18n.New("タスクを作成しました: ", "Created a task: ")
	tDeskAddedHere    = i18n.New("ローカルに追加しました（Asana には送りません）: ", "Added locally (not sent to Asana): ")
	// made where the list's where does not show it (Issue #274)
	tWriteCreatedWhereHidden = i18n.New("Asana に追加しました（今の表示では見えません）: ", "Added to Asana (not shown in this view): ")
	tDeskAddedWhereHidden    = i18n.New("ローカルに追加しました（Asana には送りません。今の表示では見えません）: ",
		"Added locally (not sent to Asana; not shown in this view): ")
	tWriteCommented     = i18n.New("コメントしました", "Commented")
	tWriteCompleted     = i18n.New("完了にしました: %s", "Completed: %s")
	tWriteReopened      = i18n.New("未完了に戻しました: %s", "Reopened: %s")
	tWriteDiscardsError = i18n.New("破棄した変更の記録を読み込めませんでした（未送信の変更の一覧は使えます）: %s", "Could not read the dropped changes (the list of unsent changes works): %s")
	tWriteTagsError     = i18n.New("タグを読み込めませんでした: %s", "Could not read the tags: %s")
	tWriteUsersError    = i18n.New("メンバーを読み込めませんでした: %s", "Could not read the members: %s")
	tWriteFieldsError   = i18n.New("フィールドを読み込めませんでした: %s", "Could not read the fields: %s")
	tWriteTasksError    = i18n.New("タスクを読み込めませんでした: %s", "Could not read the tasks: %s")
)

// Editing in $EDITOR (edit.go). The lines of the help start with # (not read back).
var (
	tEditHelp = i18n.New(`# asagao: 保存してエディタを閉じると Asana に反映します（変えた項目だけ）。
# due: YYYY-MM-DD / today / tomorrow / +3d、空欄で期日なし
# assignee: me / メンバーの名前、空欄で未割り当て
# completed: true / false
# 本文はマークダウンで書けます。画像は ![画像](asana:ID) の行を残してください。`,
		`# asagao: save and close the editor to apply it to Asana (only what changed).
# due: YYYY-MM-DD / today / tomorrow / +3d; empty: no due date
# assignee: me / a member's name; empty: unassigned
# completed: true / false
# The notes are Markdown. Keep the lines of images (![...](asana:ID)).`)
	tEditHelpLocal = i18n.New(`# asagao: 保存してエディタを閉じるとローカルに保存します（Asana には送りません。変えた項目だけ）。
# due: YYYY-MM-DD / today / tomorrow / +3d、空欄で期日なし
# completed: true / false
# 本文はマークダウンで書けます。`,
		`# asagao: save and close the editor to save it on this computer (not sent to Asana; only what changed).
# due: YYYY-MM-DD / today / tomorrow / +3d; empty: no due date
# completed: true / false
# The notes are Markdown.`)
	tCommentTemplate = i18n.New("<!-- asagao: コメントをマークダウンで書いて保存してください。空のまま閉じると取り消します。 -->",
		"<!-- asagao: write the comment in Markdown and save. Closing it empty cancels. -->")
	tEditNoStart          = i18n.New("先頭の --- が見つかりません", "the first --- is missing")
	tEditNoEnd            = i18n.New("項目の終わりの --- が見つかりません", "the --- after the fields is missing")
	tEditBadLine          = i18n.New("読めない行があります: %q", "a line cannot be read: %q")
	tEditBadCompleted     = i18n.New("completed は true か false で書いてください: %q", "completed is true or false: %q")
	tEditBadKey           = i18n.New("知らない項目です: %q", "unknown field: %q")
	tEditNoName           = i18n.New("name（タスク名）が空です", "name (the task name) is empty")
	tEditNoEditor         = i18n.New("エディタを起動できません", "Cannot start the editor")
	tEditStartError       = i18n.New("編集を開始できませんでした: %s", "Could not start editing: %s")
	tEditEditorError      = i18n.New("エディタがエラーで終了しました: %s", "The editor ended with an error: %s")
	tEditUnreadable       = i18n.New("編集内容を読めませんでした（%s）。内容は %s に残っています", "Could not read the edit (%s). It is kept in %s")
	tEditNoChange         = i18n.New("変更はありません", "No changes")
	tEditUpdated          = i18n.NewN("タスクを更新しました（%d 項目）", "Updated the task (%d field)", "Updated the task (%d fields)")
	tEditCommentCancelled = i18n.New("コメントを取り消しました", "Cancelled the comment")
)

// The type, approval and dependencies of a task (deps.go).
var (
	tDone              = i18n.New("完了", "complete")
	tDepsKindTitle     = i18n.New("種類（%s）", "Type (%s)")
	tDepsCustomType    = i18n.New("カスタムタイプ", "custom type")
	tDepsStatusTitle   = i18n.New("ステータス（%s）", "Status (%s)")
	tDepsNoStatuses    = i18n.New("この種類のステータスがまだ取得されていません（同期すると取得します）", "The statuses of this type are not fetched yet (a sync fetches them)")
	tDepsApprovalTitle = i18n.New("承認（%s）", "Approval (%s)")
	tDepsOpen          = i18n.New("開く", "Open")
	tDepsStopWaiting   = i18n.New("このタスクを待つのをやめる（依存を外す）", "Stop waiting for this task (remove the dependency)")
	tDepsStopBlocking  = i18n.New("このタスクを待たないようにする（依存を外す）", "Stop this task waiting (remove the dependency)")
	tDepsAdded         = i18n.New("依存関係を追加しました", "Added the dependency")
	tDepsRemoved       = i18n.New("依存関係を外しました", "Removed the dependency")
	tDepsWaitTitle     = i18n.New("待つタスクを選ぶ（%s が待つ）", "Choose the task to wait for (%s waits)")
	tDepsBlockTitle    = i18n.New("待たせるタスクを選ぶ（%s を待つ）", "Choose the task that waits (for %s)")
	tDepsSearched      = i18n.New("  検索: %s", "  search: %s")
	tDepsSearch        = i18n.New("＋ タスク名で検索…", "+ Search by task name…")
	tDepsKindSet       = i18n.New("種類を「%s」にしました", "Set the type to \"%s\"")
	tDepsStatusSet     = i18n.New("ステータスを「%s」にしました", "Set the status to \"%s\"")
	tDepsApprovalSet   = i18n.New("承認の状態を「%s」にしました", "Set the approval to \"%s\"")
	tDepsNotFetched    = i18n.New("（未取得のタスク %s）", "(task %s, not fetched)")
)

// Custom fields of one task, and the filter by them (fields.go).
var (
	// tFieldMultiline refuses to rewrite a text value with line breaks in the one-line
	// prompt (Issue #187).
	tFieldMultiline = i18n.New("「%s」は改行を含むため、1 行の欄では書き直せません（追記は +）",
		"\"%s\" has line breaks, so it cannot be rewritten in the one-line input (+ appends)")
	tFieldReadOnly    = i18n.New("「%s」は変更できません（%s）", "\"%s\" cannot be changed (%s)")
	tFieldHintNumber  = i18n.New("数値（空欄で空にする）", "A number (empty: clear)")
	tFieldHintDate    = i18n.New("2026-12-01 / 明日 / +3d（空欄で空にする）", "2026-12-01 / tomorrow / +3d (empty: clear)")
	tFieldHintPeople  = i18n.New("me / 名前（カンマ区切りで複数。空欄で空にする）", "me / a name (several with commas; empty: clear)")
	tFieldHintText    = i18n.New("テキスト（空欄で空にする）", "Text (empty: clear)")
	tFieldNoOptions   = i18n.New("「%s」の選択肢がまだ取得されていません（同期すると選べます）", "The options of \"%s\" are not fetched yet (sync to choose)")
	tFieldTitle       = i18n.New("%s（%s）", "%s (%s)")
	tFieldMultiKeys   = i18n.New("  enter / space で付け外し・esc で閉じる", "  enter / space: toggle  esc: close")
	tFieldAddOption   = i18n.New("＋ 選択肢を足して設定する…", "+ Add an option and set it…")
	tFieldClear       = i18n.New("（空にする）", "(clear)")
	tFieldNotSent     = i18n.New("（Asana には送りません）", " (not sent to Asana)")
	tFieldNoFilter    = i18n.New("絞り込みに使える選択式のカスタムフィールドがありません", "No custom field with options to filter by")
	tFieldFilterTitle = i18n.New("カスタムフィールドで絞り込む", "Filter by a custom field")
	tFieldFilterOpen  = i18n.New("未完了 %d", "%d open")
	tFieldLoadError   = i18n.New("カスタムフィールドを読み込めませんでした: %s", "Could not read the custom fields: %s")
)

// The keys of a chooser (board.go renderPicker) and the choices of a due date
// (pickers.go dueItems).
var (
	tPickerKeys = i18n.New("j/k 移動   / 絞る   enter 決定   esc 取り消し", "j/k move   / narrow   enter choose   esc cancel")
	tPickerEsc  = i18n.New("   / 絞る   esc 取り消し", "   / narrow   esc cancel")
	// narrowing the items by typing (pickersearch.go, Issue #261)
	tPickerTyping   = i18n.New("   enter 確定   esc 消す", "   enter done   esc clear")
	tPickerSearched = i18n.New("   esc 検索語を消す", "   esc clear the words")
	tPickerNoMatch  = i18n.New("一致するものがありません", "Nothing matches")
	tDueTitle       = i18n.New("期日（%s）", "Due date (%s)")
	tDueToday       = i18n.New("今日", "Today")
	tDueTomorrow    = i18n.New("明日", "Tomorrow")
	tDueDayAfter    = i18n.New("明後日", "In 2 days")
	tDueWeekend     = i18n.New("今週末", "This weekend")
	tDueNextMonday  = i18n.New("来週の月曜", "Next Monday")
	tDueInWeek      = i18n.New("1週間後", "In a week")
	tDueIn2Weeks    = i18n.New("2週間後", "In 2 weeks")
	tDueInMonth     = i18n.New("1か月後", "In a month")
	tDueType        = i18n.New("日付を入力…", "Type a date…")
	tDueNone        = i18n.New("期日なし", "No due date")
)

// The choices of a confirmation.
var (
	tPickCancel = i18n.New("やめる", "Cancel")
	tPickDelete = i18n.New("削除する", "Delete")
)

// Sections and tags (sectiontags.go).
var (
	tSectionOpenProject = i18n.New("セクションはプロジェクトを開いて追加してください", "Open a project to add a section")
	// tSectionsOnlyBySection is said when a section is to be changed from a list or board
	// whose groups are not sections.
	tSectionsOnlyBySection = i18n.New("セクションの操作は、セクションでグループ分けしているときだけ使えます（| で切り替え）", "Sections can be changed only while grouped by section (| switches)")
	tSectionAddAfter       = i18n.New("「%s」の後に追加（Enter で追加 / Esc で取り消し）", "Add after \"%s\" (Enter: add / Esc: cancel)")
	tSectionAdded          = i18n.New("セクションを追加しました: %s", "Added the section: %s")
	tSectionNoneToMove     = i18n.New("動かすセクションが決まりません（プロジェクトのリストかボードで、セクションの上で使ってください）", "No section to move (use it on a section, in a project's list or board)")
	tSectionAtEnd          = i18n.New("これ以上は動かせません: %s", "It cannot move further: %s")
	tSectionMoved          = i18n.New("セクションを動かしました: %s", "Moved the section: %s")
	tSectionNoneToDelete   = i18n.New("削除するセクションが決まりません（プロジェクトのリストかボードで、セクションの上で使ってください）", "No section to delete (use it on a section, in a project's list or board)")
	tSectionDeleteAsk      = i18n.New("セクション「%s」を削除しますか？（空のセクションだけ。Asana でも元に戻せません）", "Delete the section \"%s\"? (empty sections only; Asana cannot undo it)")
	tSectionDeleted        = i18n.New("セクションを削除しました: %s", "Deleted the section: %s")
	tTagNone               = i18n.New("タグがありません", "No tags")
	tTagCount              = i18n.NewN("%d 件", "%d task", "%d tasks")
	tTagManageTitle        = i18n.New("どのタグを変えますか", "Which tag to change?")
	tTagRename             = i18n.New("名前を変える", "Rename")
	tTagRecolor            = i18n.New("色を変える", "Change the color")
	tTagDeleteHint         = i18n.NewN("キャッシュにあるタスク %d 件から外れます", "it leaves %d cached task", "it leaves %d cached tasks")
	tTagNoColor            = i18n.New("色なし", "No color")
	tTagColorShown         = i18n.New("%s（%s）", "%s (%s)")
	tTagColorNow           = i18n.New("いまの色", "current color")
	tTagColorTitle         = i18n.New("#%s の色", "Color of #%s")
	tTagDeleted            = i18n.NewN("タグを削除しました: #%s（キャッシュにあるタスク %d 件から外しました）", "Deleted the tag: #%s (removed from %d cached task)", "Deleted the tag: #%s (removed from %d cached tasks)")
	tTagDeleteAsk          = i18n.NewN("タグ「%s」を削除しますか？（キャッシュにあるタスク %d 件から外れます。Asana でも元に戻せません）", "Delete the tag \"%s\"? (it leaves %d cached task; Asana cannot undo it)", "Delete the tag \"%s\"? (it leaves %d cached tasks; Asana cannot undo it)")
	tTagRecolored          = i18n.New("タグの色を変えました: #%s → %s", "Changed the tag's color: #%s → %s")
	tTagRenamed            = i18n.New("タグの名前を変えました: #%s", "Renamed the tag: #%s")
)

// Grouping (grouping.go).
var (
	tGroupOpenProject = i18n.New("グループ分けはプロジェクトを開いて選んでください", "Open a project to choose its grouping")
	tGroupSearching   = i18n.New("検索中はグループ分けを選べません（esc で検索を解除）", "No grouping while searching (esc clears the search)")
	tGroupByTitle     = i18n.New("グループ分けの基準（リストとボード）", "Group by (list and board)")
	// the two steps of an Asana project's chooser (#241)
	tGroupByTitle1     = i18n.New("グループ分け（1 段目）", "Group by (first level)")
	tGroupByTitle2     = i18n.New("グループ分け（2 段目: %s の中を）", "Group by (second level: inside %s)")
	tGroupNoSecond     = i18n.New("分けない", "No second level")
	tGroupField        = i18n.New("フィールド: %s", "Field: %s")
	tGroupSection      = i18n.New("セクション", "Section")
	tGroupAssignee     = i18n.New("担当者", "Assignee")
	tGroupReadOnlyHint = i18n.New("読み取り専用のため選べません", "read only: not choosable")
	tGroupFieldsPlan   = i18n.New("無料プランでは、プロジェクトのフィールド設定を読めないため、フィールドでは分けられません", "A free plan cannot read the project's custom field settings, so tasks cannot be grouped by a field")
	tGroupReadOnly     = i18n.New("「%s」は読み取り専用なので、グループ分けには使えません", "\"%s\" is read only, so it cannot group")
	tGroupSet          = i18n.New("「%s」でグループ分けします", "Grouped by \"%s\"")
	tGroupNone         = i18n.New("グループに分けずに出します", "Not grouped")
	// m in a list of two axes (#241, design 3.3)
	tMoveAxisTitle = i18n.New("変える項目", "Change which level")
	tMoveAxisLevel = i18n.New("%d 段目: %s", "Level %d: %s")
	tMoveNoTask    = i18n.New("値を変えるタスクの上で m を押してください（印を付けたタスクにも使えます）", "Press m on a task to change its value (or mark tasks)")
)

// Likes, followers, projects, copies and attachments (extras.go), and templates
// (templates.go).
var (
	// tCopyName is the name a copy is given at first: written to Asana in the language of
	// the screen (design 10 章 3).
	tCopyName            = i18n.New("%s のコピー", "Copy of %s")
	tExtraLiked          = i18n.New("いいねしました", "Liked")
	tExtraUnliked        = i18n.New("いいねを取り消しました", "Unliked")
	tExtraFollowersTitle = i18n.New("フォロワー（%s）  enter / space で切り替え・esc で閉じる", "Followers (%s)  enter / space: toggle  esc: close")
	tExtraProjectsTitle  = i18n.New("プロジェクト（%s）  enter / space で追加・外す・esc で閉じる", "Projects (%s)  enter / space: add / remove  esc: close")
	tExtraNoProjects     = i18n.New("プロジェクトがありません", "No projects")
	tExtraDuplicated     = i18n.New("複製しました（サブタスク・添付・フォロワーは送信後に Asana 側でコピーされます）: %s", "Duplicated (Asana copies the subtasks, attachments and followers once it is sent): %s")
	tExtraAttached       = i18n.New("ファイルを添付しました: %s", "Attached the file: %s")
	tExtraOpenError      = i18n.New("開けませんでした: %s", "Could not open it: %s")
	tExtraRevealed       = i18n.New("プログラムとして動く種類のファイルなので、開かずにフォルダで表示しました: %s", "A file that runs as a program: shown in its folder, not opened: %s")
	tExtraOpened         = i18n.New("開きました: %s", "Opened: %s")

	tTmplFetchingTask    = i18n.New("タスクテンプレートを取っています…", "Fetching the task templates…")
	tTmplFetchingProject = i18n.New("プロジェクトテンプレートを取っています…", "Fetching the project templates…")
	tTmplTaskTitle       = i18n.New("テンプレートからタスクを作る", "Make a task from a template")
	tTmplProjectTitle    = i18n.New("テンプレートからプロジェクトを作る", "Make a project from a template")
	tTmplDatesToday      = i18n.New("日付は今日から", "dates from today")
	tTmplHintSep         = i18n.New("・", " · ")
	tTmplMakingTask      = i18n.New("「%s」からタスクを作っています…", "Making a task from \"%s\"…")
	tTmplTaskMade        = i18n.New("タスクを作りました: %s", "Made the task: %s")
	tTmplTaskPending     = i18n.New("（サブタスクは Asana が作っている途中です。タスクを開くと取り込みます）", " (Asana is still making the subtasks; opening the task fetches them)")
	tTmplMakingProject   = i18n.New("「%s」からプロジェクトを作っています…", "Making a project from \"%s\"…")
	tTmplCopyingProject  = i18n.New("プロジェクトを複製しています…", "Duplicating the project…")
	tTmplProjectMade     = i18n.New("プロジェクトを作りました: %s", "Made the project: %s")
	tTmplProjectPending  = i18n.New("（中身は Asana が作っている途中です。次の同期で取り込みます）", " (Asana is still making its contents; the next sync fetches them)")
	tTmplNoTask          = i18n.New("このプロジェクトにはタスクテンプレートがありません", "This project has no task templates")
	tTmplNoProject       = i18n.New("プロジェクトテンプレートがありません（プロジェクトの複製はできます）", "No project templates (a project can be duplicated)")
)

// Asking the agent about a task (ask.go).
var (
	tAskNoAgent       = i18n.New("[agent] がありません。docs/agents.md を見てください", "No [agent] is set: see docs/agents.md")
	tAskStillStopping = i18n.New("前の質問のコマンドを止めています。少し待ってから聞き直してください", "The previous question's command is stopping. Ask again in a moment")
	tAskPlaceError    = i18n.New("置けませんでした: %s", "Could not put it: %s")
	tAskPlaced        = i18n.New("ローカルの会話に置きました（Asana には送っていません）", "Put on the local notes (not sent to Asana)")
	tAskStopped       = i18n.New("エージェントへの質問をやめました", "Stopped asking the agent")
	tAskEmpty         = i18n.New("答えが空なので置けません", "The answer is empty: nothing to put")
	tAskWaiting       = i18n.NewN("%s 待っています… %d 秒", "%s waiting… %d second", "%s waiting… %d seconds")
	tAskLimit         = i18n.New(" (上限 %s)", " (limit %s)")
	tAskQuoted        = i18n.New("「%s」", "\"%s\"")
	tAskWaitKeys      = i18n.New("Esc やめる", "Esc stop")
	tAskWaitTitle     = i18n.New("エージェントに質問中", "Asking the agent")
	tAskConfirmCut    = i18n.New("途中で切れた答えです。置きますか (y/n)", "The answer was cut. Put it? (y/n)")
	tAskStale         = i18n.New("※ Asana に届かなかったので、キャッシュの内容で聞きました", "* Asana was not reached, so the cache was asked about")
	tAskFailedTitle   = i18n.New("エージェントに聞けませんでした (%s)", "Could not ask the agent (%s)")
	tAskTruncated     = i18n.New("※ 答えが大きいので %d KiB で切りました", "* The answer was large: cut at %d KiB")
	tAskCheck         = i18n.New("※ エージェントの答えです。中身を確かめてから使ってください", "* An agent's answer: check it before using it")
	tAskAgent         = i18n.New("エージェント", "agent")
	tAskSeconds       = i18n.New("%d 秒", "%ds")
	tAskMinutes       = i18n.New("%d 分", "%dm")
	tAskMinSec        = i18n.New("%d 分 %d 秒", "%dm %ds")
)

// The conversation with the agent (ask.go, Issue #262 design-tui.md 1・2 章).
var (
	tAskScopeTask     = i18n.New("タスク", "task")
	tAskScopeTree     = i18n.New("木", "tree")
	tAskScopeProject  = i18n.New("プロジェクト", "project")
	tPromptAskScope   = i18n.New("エージェントに聞く [%s ▸ %s%s]: ", "Ask the agent [%s ▸ %s%s]: ")
	tPromptAskGoOn    = i18n.New("続けて聞く (%d 回目) [%s ▸ %s]: ", "Ask on (turn %d) [%s ▸ %s]: ")
	tPromptAskTabHint = i18n.New("tab 範囲 / Enter 送る / Esc やめる（%s）", "tab: scope / Enter: send / Esc: cancel (%s)")
	tAskCountTree     = i18n.NewN(" (サブタスク %d)", " (%d subtask)", " (%d subtasks)")
	tAskCountProject  = i18n.NewN(" (%d 件)", " (%d task)", " (%d tasks)")
	tAskCountOver     = i18n.New(" (%d 件まで)", " (up to %d)")
	tAskChatTitle     = i18n.New("エージェントとの会話 — %s: %s (%d 回目)", "Conversation with the agent — %s: %s (turn %d)")
	tAskTurnFolded    = i18n.New("▸ %d 回目「%s」 (%s)", "▸ Turn %d \"%s\" (%s)")
	tAskTurnOpen      = i18n.New("▾ %d 回目「%s」 %s・%s", "▾ Turn %d \"%s\" %s · %s")
	tAskTurnFailed    = i18n.New("▾ %d 回目「%s」 聞けませんでした", "▾ Turn %d \"%s\" could not be asked")
	tAskAnswerSize    = i18n.New("答え %s", "answer %s")
	tAskFailedShort   = i18n.New("聞けませんでした", "not asked")
	tAskTurnNotKept   = i18n.New("※ この回は会話に保存できませんでした（次の質問には渡しません）", "* This turn could not be kept in the conversation (the next question does not get it)")
	tAskNotKept       = i18n.New("答えを会話に保存できませんでした: %s", "Could not keep the answer in the conversation: %s")
	tAskChatMoved     = i18n.New("会話が消えていたか、いっぱいだったので、新しい会話に保存しました", "The conversation was gone or full: the turn was kept in a new one")
	tAskChatFull      = i18n.New("この会話は %d 回までです。n で新しい会話にしてください", "A conversation holds at most %d turns. Press n for a new one")
)

// The list of the conversations (chatlist.go, Issue #262 design-tui.md 4 章).
var (
	tChatListTitle       = i18n.New("エージェントとの会話 (この相手: %d / 全部: %d)", "Conversations with the agent (this one: %d / all: %d)")
	tChatListTitleAll    = i18n.New("エージェントとの会話 (%d)", "Conversations with the agent (%d)")
	tChatListEmpty       = i18n.New("保存した会話はありません", "No conversation is kept")
	tChatListNote        = i18n.New("30 日使わない会話は消えます（このコンピューターに保存しています）", "A conversation not used for 30 days goes (kept locally on this computer)")
	tChatListTurns       = i18n.NewN("%d 回", "%d turn", "%d turns")
	tChatListError       = i18n.New("会話を読めませんでした: %s", "Could not read the conversations: %s")
	tChatListDeleteAsk   = i18n.NewN("この会話 (%d 回) を消しますか (y/n)", "Delete this conversation (%d turn)? (y/n)", "Delete this conversation (%d turns)? (y/n)")
	tChatListDeleted     = i18n.New("会話を消しました", "Deleted the conversation")
	tChatListDeleteError = i18n.New("消せませんでした: %s", "Could not delete it: %s")
)

// Picking the proposals of a turn (proposals.go, Issue #262 design-tui.md 3 章). What is
// kept only on this computer is called ローカル in the new texts (not 手元).
var (
	tAskProposals         = i18n.NewN("案 %d 件 — p で選んでローカルに作る", "%d proposal — p: pick it and make it locally", "%d proposals — p: pick and make them locally")
	tAskProposalsList     = i18n.NewN("箇条書きから案 %d 件 — p で選んでローカルに作る", "%d proposal from the list — p: pick it and make it locally", "%d proposals from the list — p: pick and make them locally")
	tPropsNone            = i18n.New("この答えに案はありません", "This answer has no proposals")
	tPropsNotKept         = i18n.New("この回は会話に保存していないので、案を作れません", "This turn is not kept in the conversation: its proposals cannot be made")
	tPropsReadError       = i18n.New("案を読めませんでした: %s", "Could not read the proposals: %s")
	tPropsTitle           = i18n.New("案を選ぶ — %d 回目の答えから (%d 件)", "Pick proposals — from turn %d's answer (%d)")
	tPropsTitleList       = i18n.New("案を選ぶ — %d 回目の答えの箇条書きから (%d 件)", "Pick proposals — from the list in turn %d's answer (%d)")
	tPropsKindSubtask     = i18n.New("サブタスク", "subtask")
	tPropsKindMemo        = i18n.New("メモ", "note")
	tPropsMade            = i18n.New("済", "made")
	tPropsTo              = i18n.New("→ %s", "→ %s")
	tPropsToThread        = i18n.New("→ %s のローカルの会話", "→ local notes of %s")
	tPropsToMemoTask      = i18n.New("→ %s に新しいローカルのタスク", "→ a new local task in %s")
	tPropsBeingMade       = i18n.New("いま作っている途中です", "being made now")
	tPropsSkipped         = i18n.New("※ 読み飛ばした行 %d", "* %d lines skipped")
	tPropsBody            = i18n.New("%d の本文", "Proposal %d")
	tPropsNoText          = i18n.New("(説明なし)", "(no notes)")
	tPropsRest            = i18n.New("… 残り %d 文字", "… %d more characters")
	tPropsFullTitle       = i18n.New("案 %d の全文", "Proposal %d in full")
	tPropsCannotPick      = i18n.New("この案は選べません: %s", "This proposal cannot be picked: %s")
	tPropsConfirmSubtasks = i18n.NewN("サブタスク %d 件", "%d subtask", "%d subtasks")
	tPropsConfirmMemos    = i18n.NewN("メモ %d 件", "%d note", "%d notes")
	tPropsConfirmAnd      = i18n.New("と", " and ")
	tPropsConfirm         = i18n.New("%sをローカルに作ります。Asana には送りません。%s (y/n)", "Make %s locally? Nothing is sent to Asana.%s (y/n)")
	tPropsConfirmAgain    = i18n.NewN("もう作りました %d 件も、もう一度作ります。", " %d was made already: it is made again.", " %d were made already: they are made again.")
	tPropsMaking          = i18n.New("作っています…", "Making them…")
	tPropsMadeStatus      = i18n.NewN("作りました %d 件 (%s)", "Made %d (%s)", "Made %d (%s)")
	tPropsNotMade         = i18n.NewN("作れませんでした %d 件: %s", "Could not make %d: %s", "Could not make %d: %s")
	tPropsNotMadeItem     = i18n.New("案 %d: %s", "proposal %d: %s")
	tPropsSep             = i18n.New("。", ". ")
	tPropsApplyError      = i18n.New("作れませんでした: %s", "Could not make them: %s")
	tPromptProposalName   = i18n.New("案の名前: ", "Proposal's name: ")
	tPromptProposalHint   = i18n.New("Enter で直す（説明・本文は作ってから直す）/ Esc でやめる", "Enter: rename (edit the notes once made) / Esc: cancel")
)

// Subtasks and the assignee of one task (subtasks.go).
var (
	tSubtaskPrompt   = i18n.New("サブタスク（%s）: ", "Subtask (%s): ")
	tSubtaskAdded    = i18n.New("サブタスクを追加しました: ", "Added a subtask: ")
	tAssigneeTitle   = i18n.New("担当者（%s）", "Assignee (%s)")
	tAssigneeChanged = i18n.New("担当者を変更しました: %s → %s", "Changed the assignee: %s → %s")
)

// The outbox overlay (write.go).
var (
	tOutboxTitle        = i18n.New("未送信の変更", "Unsent changes")
	tOutboxHere         = i18n.New("こちら", "here")
	tOutboxConflictKeys = i18n.New("l こちら • s %s", "l mine • s %s's")
	tOutboxRetryKey     = i18n.New("R 再送", "R resend")
	tFootOutboxMine     = i18n.New("こちらで上書き", "keep mine")
	tFootOutboxTheirs   = i18n.New("%s を採用", "take %s's")
	tFootOutboxCancel   = i18n.New("取り消し", "cancel")
	tFootOutboxRetry    = i18n.New("再送", "resend")
	tFootOutboxApv      = i18n.New("承認待ち", "approvals")
	tOutboxEmpty        = i18n.New("未送信の変更はありません", "No unsent changes")
	tOutboxDiscards     = i18n.New("最近破棄した変更（Asana で削除されていたもの・初期化で消したもの・Asana が受け付けずローカルに戻したもの・理由付きで取りやめたもの。書いた内容は下に全文があります）", "Changes dropped lately (deleted in Asana, cleared by a reset, refused by Asana and put back, or withdrawn with the reason; what was written is below in full)")
	tOutboxSending      = i18n.New("送信中の変更は操作できません（送信が終わると結果が表示されます）", "A change being sent cannot be touched (its result is shown when it is sent)")
	tOutboxKeptGitHub   = i18n.New("GitHub の値を採りました", "Took GitHub's value")
	tOutboxKeptLocal    = i18n.New("こちらの値で上書きします", "Keeping mine: it will overwrite")
	tOutboxKeptAsana    = i18n.New("Asana の値を採用しました", "Took Asana's value")
	tOutboxRetry        = i18n.New("もう一度送ります", "Sending again")
	tOutboxMoreDiscards = i18n.NewN(" ほか %d 件（%s で一覧）", " and %d more (%s: list)", " and %d more (%s: list)")
)

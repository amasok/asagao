package store

import "github.com/amasok/asagao/internal/i18n"

// The errors of the store, and the words it writes into what it keeps (the name of a
// copy, the reason a send waits), in both languages (Issue #184). What is kept is written
// in i18n.Default(), the language of the moment it is written (design.md 5, 10.3).
var (
	tCopyName = i18n.New("%s のコピー", "Copy of %s")
	// A section not found lists the project's sections (#236).
	tSectionNotFound = i18n.New("セクション %q（このプロジェクトのセクション: %s）: %w", "section %q (the project's sections: %s): %w")
	tSectionNone     = i18n.New("セクション %q: このプロジェクトにはセクションがありません: %w", "section %q: the project has no sections: %w")

	tNotOwnComment     = i18n.New("自分のコメントだけを編集・削除できます", "only your own comments can be edited or deleted")
	tNotComment        = i18n.New("%s はコメントではありません", "%s is not a comment")
	tEmptyComment      = i18n.New("コメントが空です", "the comment is empty")
	tAttachmentNotGone = i18n.New("添付は削除しましたが、このコンピューターのファイル %s を消せませんでした: %w", "the attachment was deleted, but the local file %s could not be removed: %w")
	tCommentNoMark     = i18n.New("コメントに印がありません", "the comment does not have the mark")

	tSelfDependency    = i18n.New("タスクは自分自身を待てません", "a task cannot wait for itself")
	tLocalDependency   = i18n.New("まだ送信されていないタスクの依存関係は、送信後に設定してください", "set the dependencies of a task not sent yet after it is sent")
	tDependencyLimit   = i18n.New("「%s」の依存関係は上限（待つ・待たれる合わせて %d 件）に達しています", "\"%s\" has reached the limit of dependencies (%d, waiting and waited on)")
	tDependencyCycle   = i18n.New("「%s」はすでに「%s」を待っているため、循環します", "\"%s\" already waits for \"%s\": this would make a cycle")
	tLocalGIDExpired   = i18n.New("task %s: %w（オフラインで作ったタスクの一時的な gid は、送信から %d 日ほどで使えなくなります。Asana の gid を使ってください）", "task %s: %w (the temporary gid of a task made offline stops working about %d days after it is sent; use the Asana gid)")
	tLocalProjects     = i18n.New("まだ送信されていないタスクのプロジェクトは、送信後に変更してください", "change the projects of a task not sent yet after it is sent")
	tLocalDuplicate    = i18n.New("まだ送信されていないタスクは複製できません（送信後に複製してください）", "a task not sent yet cannot be duplicated (duplicate it after it is sent)")
	tAttachIsDir       = i18n.New("%s はフォルダです", "%s is a folder")
	tAttachNotRegular  = i18n.New("%s は通常のファイルではありません", "%s is not a regular file")
	tAttachTooLarge    = i18n.New("100MB を超えるファイルは添付できません", "a file over 100MB cannot be attached")
	tCustomTypeMissing = i18n.New("カスタムタイプ %q は、このタスクのプロジェクトにありません（同期すると最新の一覧を取ります）", "custom type %q is not in this task's projects (a sync fetches the latest list)")

	tMySection    = i18n.New("マイタスクのセクション %q: %w", "My Tasks section %q: %w")
	tMySectionGID = i18n.New("マイタスクのセクション %s: %w", "My Tasks section %s: %w")
	tNotMine      = i18n.New("自分が担当のタスクだけ、マイタスクのセクションを移せます", "only tasks assigned to you can be moved between the sections of My Tasks")

	tAddTagEmpty           = i18n.New("add tag %q: タグ名が空です", "add tag %q: the tag name is empty")
	tTagNameEmpty          = i18n.New("タグ名が空です", "the tag name is empty")
	tTagAmbiguous          = i18n.New("tag %q matches %s (gid で指定してください): %w", "tag %q matches %s (give its gid): %w")
	tNotificationIDEmpty   = i18n.New("通知の ID が空です", "the notification ID is empty")
	tNotification          = i18n.New("通知 %s: %w", "notification %s: %w")
	tNotificationAmbiguous = i18n.New("通知 %s に当てはまるものが %d 件あります。もっと長く指定してください", "%[2]d notifications match %[1]s; give more of it")

	tBeforeAndAfter     = i18n.New("前と後は、どちらか一方だけ指定してください", "give only one of before and after")
	tAnchorNotInSection = i18n.New("位置の目印 %s は、移動先のセクションにあるほかのタスクを指定してください", "the position anchor %s must be another task in the section moved to")
	tTaskNotInProject   = i18n.New("タスク %s はこのプロジェクトに入っていません", "task %s is not in this project")
	tTaskNameEmpty      = i18n.New("タスク名が空です", "the task name is empty")
	tCreateTypeBad      = i18n.New("作るタスクの種類 %q は使えません（default_task・milestone・approval、またはカスタムタイプ）", "a task cannot be created with type %q (default_task, milestone, approval, or a custom type)")
	tSendMilestoneStart = i18n.New("ローカルのタスク %s (%s) は開始日のあるマイルストーンです。開始日を消してから上げ直してください: %w", "local task %s (%s) is a milestone with a start date; remove the start date and send it again: %w")
	tCreateFieldEmpty   = i18n.New("作るタスクのカスタムフィールド %s に値がありません", "custom field %s of the task to create has no value")
	tNoWorkspace        = i18n.New("ワークスペースが決まりません（--project または --workspace を指定してください）", "the workspace is not known (give --project or --workspace)")
	tStartOnFormat      = i18n.New("start_on は YYYY-MM-DD で書いてください: %q", "write start_on as YYYY-MM-DD: %q")
	tNoFit              = i18n.New("送り待ちのコメントと status update を今の形に直す変換が渡されていません (Syncer.RichText)", "no conversion was given to bring the waiting comments and status updates to the current form (Syncer.RichText)")

	tBrief            = i18n.New("ブリーフ: %w", "brief: %w")
	tBriefUnavailable = i18n.New("このプロジェクトのブリーフは Asana から取得できないため、変更できません", "this project's brief cannot be fetched from Asana, so it cannot be changed")
	tTeamAmbiguous    = i18n.New("チームを指定してください（%s）: %w", "give the team (%s): %w")
	tTeamSeparator    = i18n.New("、", ", ")
	tStatusType       = i18n.New("status は on_track / at_risk / off_track / on_hold / complete のどれかです（%q）", "status is one of on_track / at_risk / off_track / on_hold / complete (%q)")
	tStatusTextEmpty  = i18n.New("本文が空です", "the text is empty")

	tProjectAmbiguous = i18n.New("プロジェクト %q という名前のものが複数あります (%s)。gid で指定してください: %w", "more than one project is named %q (%s); give its gid: %w")
	tTaskNoProject    = i18n.New("タスク %s はどのプロジェクトにも入っていません", "task %s is in no project")
	tTaskManyProjects = i18n.New("タスク %s は複数のプロジェクトに入っています。project を指定してください", "task %s is in more than one project; give the project")
	tNoWorkspaceYet   = i18n.New("ワークスペースがありません。先に `asagao sync` を実行してください", "there is no workspace; run `asagao sync` first")
	tNoMe             = i18n.New("自分のユーザー情報がキャッシュにありません。`asagao sync` を実行してください", "your user is not in the local store; run `asagao sync`")
	tNewerSchema      = i18n.New("保存したデータが、この asagao より新しい版で作られています。asagao を最新の版に更新してください", "the local store was made by a newer version of asagao; update asagao to the latest version")

	tUnsentCount       = i18n.New("%d 件: %w", "%d unsent: %w")
	tResetBackupFailed = i18n.New("バックアップを書き出せなかったため、初期化をやめました: %w", "the reset was stopped because the backup could not be written: %w")
	tNoBackupDir       = i18n.New("バックアップ先がありません", "there is no place for backups")

	tSectionNotEmpty  = i18n.New("セクションにタスクが残っています。先にタスクを別のセクションへ移してください", "the section still has tasks; move them to another section first")
	tLastSection      = i18n.New("プロジェクトの最後のセクションは削除できません", "the last section of a project cannot be deleted")
	tSectionSelf      = i18n.New("セクションを自分自身の前後には移せません", "a section cannot be moved before or after itself")
	tSectionNameEmpty = i18n.New("セクション名が空です", "the section name is empty")
	tSectionBeforeAft = i18n.New("before と after は片方だけ指定してください", "give only one of before and after")
	tSectionMoveTo    = i18n.New("移動先 (before か after) を 1 つ指定してください", "give one place to move to (before or after)")
	tSectionHasTasks  = i18n.NewN("セクション「%s」(%d 件): %w", "section \"%s\" (%d task): %w", "section \"%s\" (%d tasks): %w")

	tSubtaskSelf      = i18n.New("タスクを自分自身のサブタスクにはできません", "a task cannot be its own subtask")
	tUnparentPosition = i18n.New("親タスクを外すときは、位置 (前・後) を指定できません", "a position (before / after) cannot be given when removing the parent")
	tSubtaskUnderOwn  = i18n.New("タスクを自分のサブタスクの下には移せません", "a task cannot be moved under its own subtask")
	tAnchorNotSibling = i18n.New("位置の目印 %s は、新しい親のほかのサブタスクを指定してください", "the position anchor %s must be another subtask of the new parent")
	tDeleteWithdrawn  = i18n.New("外へ移したサブタスク「%s」がこのタスクの下に戻り、一緒に消えるため、削除を送りません。サブタスクごと消すなら、もう一度削除 (承認待ちなら承認) してください", "the subtask \"%s\", moved out of it, is under this task again and would be deleted with it, so the delete is not sent; delete it again (approve it again, for an approval) to delete the subtask too")
	tTaskDeleting     = i18n.New("タスク %s は削除を送る予定です (取り消すには outbox の削除を取り消してください)", "task %s is to be deleted (to undo, cancel the delete in the outbox)")
	tAnchorNoSection  = i18n.New("位置の目印 %s は、このプロジェクトのセクションに入っていません", "the position anchor %s is not in a section of this project")

	tTimeRange      = i18n.New("時間は 1 分から %s までです", "the time is from 1 minute to %s")
	tEnteredOnShape = i18n.New("日付 %q は YYYY-MM-DD で書いてください", "write the date %q as YYYY-MM-DD")

	// The reason kept on a GitHub send that may have been made already (outbox last_error).
	tGitHubMaybeMade = i18n.New("GitHub にできているかを確かめてから送ります", "checking whether it was made on GitHub before sending it")
)

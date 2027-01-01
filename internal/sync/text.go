package sync

import (
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The errors of the sync and the reasons it keeps with the changes it sends or drops, in
// both languages (Issue #184). What is kept (an entry's last_error, a dropped change's
// reason) is written in i18n.Default(), the language of the moment it is written, and not
// written again later (design.md 5); the errors are written in the language of whoever
// shows them.
var (
	// push: kept with the entries. tAmbiguous is the last_error of an entry that may have
	// reached Asana, when Asana has several candidates for what it created (an older store
	// shows the same in Japanese).
	tAmbiguous           = i18n.New("Asana に届いたか自動で確かめられませんでした（同じ内容のものが複数あります）。Asana で確認して、届いていなければ再送、届いていれば破棄してください", "whether it reached Asana could not be checked automatically (more than one is alike). Check in Asana: send it again if it did not reach it, discard it if it did")
	tSentNotSaved        = i18n.New("Asana には送信済みですが、キャッシュへの反映に失敗しました: %w", "sent to Asana, but recording it locally failed: %w")
	tNotChecked          = i18n.New("Asana に届いたか確かめられませんでした: %s", "whether it reached Asana could not be checked: %s")
	tCheckRefused        = i18n.New("Asana に届いたか確かめる先にアクセスできません: %w", "what would show whether it reached Asana cannot be accessed: %w")
	tWaitingAsana        = i18n.New("Asana への反映を待っています", "waiting for Asana to show it")
	tAnswerCut           = i18n.New("Asana の答えが途中で切れました (次の同期でもう一度試します)", "Asana's answer was cut short (tried again at the next sync)")
	tPlanPrefixed        = i18n.New("%s: %w", "%s: %w")
	tMilestoneStart      = i18n.New("マイルストーンには開始日を付けられないため、開始日 (%s) を外しました (Asana が 400 を返しました)", "a milestone cannot have a start date, so the start date (%s) was taken out (Asana answered 400)")
	tStartOnIgnored      = i18n.New("%s (Asana が開始日 %s を付けませんでした)", "%s (Asana did not set the start date %s)")
	tFailedAttempts      = i18n.New("%d 回送っても Asana がエラーを返しました: %w", "Asana answered with an error %d times: %w")
	tTooManyDropped      = i18n.New("1回の同期で削除済みとして消すタスクの上限 (%d 件) を超えたため、残しました。Asana で確認してください: %w", "kept, as it would pass the limit of tasks one sync removes as deleted (%d); check in Asana: %w")
	tSectionGone         = i18n.New("セクション (または位置の目印のタスク) が Asana で見つからないか、アクセスできません (%s)", "the section (or the task given as the position) is not found in Asana, or cannot be accessed (%s)")
	tParentGone          = i18n.New("親タスク (または位置の目印のタスク) が Asana で見つからないか、アクセスできません (%s)", "the parent task (or the task given as the position) is not found in Asana, or cannot be accessed (%s)")
	tDependencyGone      = i18n.New("依存先のタスクが Asana で見つからないか、アクセスできません (%s)", "the task depended on is not found in Asana, or cannot be accessed (%s)")
	tMilestoneDrops      = i18n.New("Asana ではこのタスクに開始日 (%s) があるため、マイルストーンにしませんでした (マイルストーンにすると、Asana は開始日を消します。開始日も一緒に外せば変えられます)", "the task has a start date (%s) in Asana, so it was not made a milestone (Asana would remove the start date; take the start date out too to change it)")
	tStartNoDue          = i18n.New("Asana でこのタスクの期日が外されたため、開始日 (%s) を付けられませんでした", "the task's due date was removed in Asana, so the start date (%s) could not be set")
	tStartAfterDue       = i18n.New("Asana でこのタスクの期日が %s になり、開始日 (%s) が期日より後になるため付けられませんでした", "the task's due date became %s in Asana, and the start date (%s) would be after it, so it could not be set")
	tDeleteWaits         = i18n.New("サブタスク「%s」を外へ移す変更が Asana に届いていないので、一緒に消えないよう削除を待たせています（届いたら送ります。失敗・承認待ちなら、そちらを先に片付けてください）", "the move of the subtask \"%s\" out of this task has not reached Asana, so the delete waits, not to delete it too (it is sent once the move is; if the move failed or awaits approval, settle that first)")
	tDeleteWaitsMore     = i18n.New("サブタスク「%s」ほか %d 件を外へ移す変更が Asana に届いていないので、一緒に消えないよう削除を待たせています（届いたら送ります。失敗・承認待ちなら、そちらを先に片付けてください）", "the moves of the subtask \"%s\" and %d more out of this task have not reached Asana, so the delete waits, not to delete them too (it is sent once the moves are; if a move failed or awaits approval, settle that first)")
	tDeleteUnsure        = i18n.New("外へ移したサブタスク「%s」が Asana でまだこのタスクの下にあるかを確かめられなかったので、一緒に消えないよう削除を待たせています（次の同期で確かめます。失敗・承認待ちの移動が残っていれば、それを片付けても進みます）", "whether the subtask \"%s\", moved elsewhere here, is still under this task in Asana could not be checked, so the delete waits, not to delete it too (the next sync checks again; settling a move that failed or awaits approval helps too)")
	tCreateFieldsRefused = i18n.New("Asana が作成のカスタムフィールドを受け付けなかったため、外してタスクを作ります: %s", "Asana did not take the custom fields of the create, so the task is created without them: %s")
	tApvCreateFields     = i18n.New("Asana が作成のカスタムフィールド（%s）を受け付けません: %s。この承認待ちを捨てて、フィールドなしで作り直してください", "Asana does not take the custom fields of the create (%s): %s. Discard this approval and create the task again without them")
	tCustomTypeRefused   = i18n.New("Asana がカスタムタイプの設定を受け付けませんでした（API が対応していない可能性があります。Asana の画面で設定してください）", "Asana did not take the custom type (the API may not support it; set it in Asana)")
	tUnknownKind         = i18n.New("この版の asagao では送れない種類の変更です。新しい版で送れるよう、そのまま残しています", "this version of asagao cannot send this kind of change; it is kept for a newer version to send")
	tUnreadable          = i18n.New("変更の内容を読めないため、送らずに残しています (新しい版の asagao なら送れるかもしれません): %s", "the change cannot be read, so it is kept unsent (a newer version of asagao may send it): %s")
	tOptionForbidden     = i18n.New("Asana がこのフィールドへの選択肢の追加を許可しませんでした (選択肢の編集が制限されているか、権限がありません): %w", "Asana did not allow adding an option to this field (editing its options is restricted, or you may not): %w")
	tFieldSettingDenied  = i18n.New("Asana がこのプロジェクトのカスタムフィールドの変更を許可しませんでした (権限がありません): %w", "Asana did not allow changing this project's custom fields (you may not): %w")
	tFieldValueRefused   = i18n.New("Asana が「%v」の値を受け付けませんでした（値の形式が合っていない可能性があります）: %w", "Asana did not take the value of \"%v\" (it may not be in a form it takes): %w")
	tFieldWaits          = i18n.New("Asana のカスタムフィールドの値を読めないので、確かめられるまで送っていません（次の同期でまた確かめます）", "Asana's custom field values cannot be read, so it is not sent until they can be checked (checked again at the next sync)")
	tFieldWaitsBecause   = i18n.New("Asana のカスタムフィールドの値を読めないので、確かめられるまで送っていません（次の同期でまた確かめます）: %s", "Asana's custom field values cannot be read, so it is not sent until they can be checked (checked again at the next sync): %s")
	tEmptyValue          = i18n.New("（空）", "(empty)")
	tFieldChanged        = i18n.New("%s Asana の「%s」が「%s」に変わっていたので送りませんでした", "%s \"%s\" had become \"%s\" in Asana, so it was not sent")

	// attachments
	tOfflineDownload = i18n.New("オフラインのためダウンロードできません", "it cannot be downloaded offline")
	tNotDownloadable = i18n.New("%s はダウンロードできません（%s 上のファイル）", "%s cannot be downloaded (a file on %s)")
	tDownload        = i18n.New("%s のダウンロード: %w", "downloading %s: %w")
	tImageGID        = i18n.New("画像の gid が正しくありません: %q", "not a valid image gid: %q")
	tOfflineImage    = i18n.New("オフラインのため画像を取得できません", "the image cannot be fetched offline")
	tImageFetch      = i18n.New("画像 %s の取得: %w", "fetching image %s: %w")
	tImageOther      = i18n.New("画像 %s の取得: 別の添付 (%s) が返されました", "fetching image %s: another attachment (%s) came back")
	tFileTooLarge    = i18n.New("ファイルが大きすぎます（100MB 超）", "the file is too large (over 100MB)")
	tDownloadRefused = i18n.New("%s: %w", "%s: %w")
	tNotHTTPS        = i18n.New("https でない場所からはダウンロードしません", "nothing is downloaded from a place that is not https")
	tInnerPlace      = i18n.New("このコンピューターや内部のネットワークのアドレスからはダウンロードしません", "nothing is downloaded from an address of this computer or of the internal network")

	// templates and projects
	tTaskNameEmpty     = i18n.New("タスク名が空です", "the task name is empty")
	tProjectNameEmpty  = i18n.New("プロジェクト名が空です", "the project name is empty")
	tMaybeTask         = i18n.New("タスクが作られたか、まだ分かりません。次の同期の後にプロジェクトに無ければ、もう一度作ってください: %w", "it is not known yet whether the task was made; if it is not in the project after the next sync, make it again: %w")
	tMaybeProject      = i18n.New("プロジェクトが作成されたか、まだ分かりません。次の同期の後に一覧に無ければ、もう一度作成してください: %w", "it is not known yet whether the project was created; if it is not listed after the next sync, create it again: %w")
	tJobAccepted       = i18n.New("Asana は作る処理を受け付けましたが、できたものをまだ確かめられません。作り直さないでください (できたものは次の同期で取り込みます): %w", "Asana took the job, but what it made cannot be checked yet; do not make it again (the next sync brings what was made): %w")
	tTaskNotFetched    = i18n.New("タスクは作られましたが、取り込めませんでした (次の同期で取り込みます): %w", "the task was made, but could not be fetched (the next sync fetches it): %w")
	tProjectNotFetched = i18n.New("プロジェクトは作られましたが、取り込めませんでした (次の同期で取り込みます): %w", "the project was made, but could not be fetched (the next sync fetches it): %w")
	tNamedNotInAsana   = i18n.New("%s %q: %w", "%s %q: %w")
	tNotInAsana        = i18n.New("Asana にまだ無いもの (オフラインで作って、まだ送っていないもの) です", "Asana does not have it yet (made offline and not sent yet)")
	tTaskUnchecked     = i18n.New("タスクが作られたか確かめられませんでした (%v): %w", "whether the task was made could not be checked (%v): %w")
	tTasksAlike        = i18n.New("同じ名前のタスクが複数作られています。Asana で確認してください: %w", "more than one task of that name was made; check in Asana: %w")
	tProjectUnchecked  = i18n.New("プロジェクトが作成されたか確かめられませんでした (%v): %w", "whether the project was created could not be checked (%v): %w")
	tProjectsAlike     = i18n.New("同じ名前のプロジェクトが複数あります。Asana で確認してください: %w", "there is more than one project of that name; check in Asana: %w")
	tProjectsNamed     = i18n.New("同じ名前のプロジェクト「%s」が Asana に複数あります。Asana で確認してください", "Asana has more than one project named \"%s\"; check in Asana")
	tJobTimeout        = i18n.New("%v たっても終わりませんでした", "it did not end in %v")
	tJobUnchecked      = i18n.New("Asana の処理の状態を確かめられませんでした: %w", "the state of Asana's job could not be checked: %w")
	tJobFailedTask     = i18n.New("Asana でタスクを作る処理が失敗しました", "Asana's job making the task failed")
	tJobFailedProject  = i18n.New("Asana でプロジェクトを作る処理が失敗しました", "Asana's job making the project failed")
	tJobNoTask         = i18n.New("Asana が作ったタスクを返しませんでした", "Asana did not return the task it made")
	tJobNoProject      = i18n.New("Asana が作ったプロジェクトを返しませんでした", "Asana did not return the project it made")
	tDateFormat        = i18n.New("日付「%s」は YYYY-MM-DD の日付で書いてください: %s", "write the date \"%s\" as YYYY-MM-DD: %s")
	tDateTwice         = i18n.New("日付「%s」に違う値が 2 つあります: %s / %s", "the date \"%s\" is given two values: %s / %s")
	tRoleTwice         = i18n.New("役割「%s」に違う値が 2 つあります: %s / %s", "the role \"%s\" is given two values: %s / %s")
	tNoSuchDate        = i18n.New("テンプレートに日付「%s」はありません", "the template has no date \"%s\"")
	tNoSuchRole        = i18n.New("テンプレートに役割「%s」はありません", "the template has no role \"%s\"")
	tWhoAmI            = i18n.New("Asana で誰が作ったかを確かめられないので、次の同期のあとにもう一度確かめます", "who made it in Asana cannot be checked, so it is checked again after the next sync")

	// search
	tNoSearchText = i18n.New("検索する語がありません", "there is nothing to search for")
	tFoundUnread  = i18n.New("見つけたタスクを読めませんでした: %w", "the tasks found could not be read: %w")
	tCustomID     = i18n.New("タスクの ID %q: %w", "task ID %q: %w")
)

// kept is t with args in i18n.Default(): what is kept with a change (its last error, the
// reason it was dropped) is written in the language of the moment.
func kept(t i18n.Text, args ...any) string { return t.F(i18n.Default(), args...) }

// planWhy is why a feature is not available on the workspace's plan
// (readmodel.PlanUnavailableMessage), as an argument of an error: an error only so that it
// is written in the language of the error it is put in.
type planWhy string

func (p planWhy) Error() string { return p.Localize(i18n.Default()) }

func (p planWhy) Localize(l i18n.Lang) string {
	return readmodel.PlanUnavailableMessage(l, string(p))
}

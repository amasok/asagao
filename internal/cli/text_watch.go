package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of watch (watch.go, watch_state*.go) and task changes (task_changes.go; Issue #279).
var (
	tWatchInterval    = i18n.New("--interval は %s から %s までです: %s", "--interval is %s to %s: %s")
	tWatchAfterNeg    = i18n.New("%s は 0 以上です: %d", "%s is 0 or more: %d")
	tWatchSource      = i18n.New("--source は local か asana です (付けなければ両方): %q", "--source is local or asana (both when not given): %q")
	tWatchAfterSource = i18n.New("%s は --source %s と一緒に使えません", "%s cannot be used with --source %s")
	tWatchSyncRange   = i18n.New("--sync は %s から %s までです: %s", "--sync is %s to %s: %s")
	tWatchWaiting     = i18n.New("変更を待っています (%s の後から。Ctrl-C で終わる)", "Waiting for changes (after %s; Ctrl-C to stop)")
	tWatchFromLocal   = i18n.New("ローカル #%d", "local #%d")
	tWatchFromAsana   = i18n.New("Asana #%d", "Asana #%d")
	tWatchFromSep     = i18n.New("・", ", ")
	tWatchReadFailed  = i18n.New("変更を読めませんでした (次の %s にまた試します): %v", "Could not read the changes (trying again in %s): %v")
	tWatchGiveUp      = i18n.New("変更を %d 回続けて読めなかったので終わります: %v", "Stopped: the changes could not be read %d times in a row: %v")
	tWatchStoreMoved  = i18n.New("store のファイルが入れ替わったので終わります (起動し直してください): %s", "Stopped: the store's file was replaced (start watch again): %s")
	tWatchLineBad     = i18n.New("出す行を JSON にできませんでした", "Could not make the line JSON")
	tWatchGapLine     = i18n.New("-- %s", "-- %s")
	tWatchSyncFailed  = i18n.New("同期できませんでした (次の間にまた試します): %s", "Could not sync (trying again next time): %s")
	tWatchSyncBusy    = i18n.New("ほかの asagao が同期中なので、この回の同期は飛ばしました", "Another asagao is syncing: this sync was skipped")

	tWatchStateBad     = i18n.New("--state のファイル %s を読めません: %v (消すと今から始めます)", "Cannot read the --state file %s: %v (remove it to start from now)")
	tWatchStateNotJSON = i18n.New("watch の続きの番号 ({\"local\": <番号>, \"asana\": <番号>} か数字だけ) ではありません", "not a watch state ({\"local\": <seq>, \"asana\": <seq>} or a bare number)")
	tWatchStateNoKey   = i18n.New("JSON に local も asana もありません (ほかのファイルではありませんか)", "the JSON has neither local nor asana (is it another file?)")
	tWatchStateNeg     = i18n.New("番号が負の数です: %d", "the seq is negative: %d")
	tWatchStateLarge   = i18n.New("--state のファイル %s が %d バイトより大きいです", "The --state file %s is larger than %d bytes")
	tWatchStateLink    = i18n.New("--state のファイル %s はシンボリックリンクです。使えません", "The --state file %s is a symbolic link; it cannot be used")
	tWatchStateNotFile = i18n.New("--state のファイル %s は普通のファイルではありません", "The --state file %s is not a regular file")
	tWatchStateBusy    = i18n.New("ほかの watch がこのファイルを使っています: %s", "Another watch is using this file: %s")
	tWatchStateOS      = i18n.New("--state はこの OS では使えません", "--state cannot be used on this OS")

	// the changes to my Asana tasks (design-asana.md 3 章, 6 章)
	tAsanaChangesGap   = i18n.New("読む前に消えた Asana の変更があります。見ているタスクを読み直してください", "Some changes to Asana tasks were dropped before they were read: read again the tasks you watch")
	tAsanaChangesNone  = i18n.New("新しい変更はありません (続きは --after %d)", "No new changes (go on with --after %d)")
	tAsanaOpAdded      = i18n.New("自分のタスクが増えた", "my task appeared")
	tAsanaOpChanged    = i18n.New("変わった: %s", "changed: %s")
	tAsanaOpRemoved    = i18n.New("手元から消えた", "removed here")
	tAsanaOpDropped    = i18n.New("書き込みの取りやめ (%s。outbox discarded の %d)", "write dropped (%s; %d in outbox discarded)")
	tAsanaChangesActor = i18n.New("Asana", "Asana")
)

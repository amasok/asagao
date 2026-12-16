package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of watch (watch.go, watch_state*.go; Issue #279).
var (
	tWatchInterval   = i18n.New("--interval は %s から %s までです: %s", "--interval is %s to %s: %s")
	tWatchAfterNeg   = i18n.New("--after は 0 以上です: %d", "--after is 0 or more: %d")
	tWatchWaiting    = i18n.New("ローカルの動きを待っています (#%d の後から。Ctrl-C で終わる)", "Waiting for local activity (after #%d; Ctrl-C to stop)")
	tWatchReadFailed = i18n.New("ローカルの動きを読めませんでした (次の %s にまた試します): %v", "Could not read the local activity (trying again in %s): %v")
	tWatchGiveUp     = i18n.New("ローカルの動きを %d 回続けて読めなかったので終わります: %v", "Stopped: the local activity could not be read %d times in a row: %v")
	tWatchStoreMoved = i18n.New("store のファイルが入れ替わったので終わります (起動し直してください): %s", "Stopped: the store's file was replaced (start watch again): %s")
	tWatchLineBad    = i18n.New("出す行を JSON にできませんでした", "Could not make the line JSON")
	tWatchGapLine    = i18n.New("-- %s", "-- %s")

	tWatchStateBad     = i18n.New("--state のファイル %s を読めません: %v (消すと今から始めます)", "Cannot read the --state file %s: %v (remove it to start from now)")
	tWatchStateNotJSON = i18n.New("watch の続きの番号 ({\"local\": <番号>} か数字だけ) ではありません", "not a watch state ({\"local\": <seq>} or a bare number)")
	tWatchStateNoKey   = i18n.New("JSON に local も asana もありません (ほかのファイルではありませんか)", "the JSON has neither local nor asana (is it another file?)")
	tWatchStateNeg     = i18n.New("番号が負の数です: %d", "the seq is negative: %d")
	tWatchStateLarge   = i18n.New("--state のファイル %s が %d バイトより大きいです", "The --state file %s is larger than %d bytes")
	tWatchStateLink    = i18n.New("--state のファイル %s はシンボリックリンクです。使えません", "The --state file %s is a symbolic link; it cannot be used")
	tWatchStateNotFile = i18n.New("--state のファイル %s は普通のファイルではありません", "The --state file %s is not a regular file")
	tWatchStateBusy    = i18n.New("ほかの watch がこのファイルを使っています: %s", "Another watch is using this file: %s")
	tWatchStateOS      = i18n.New("--state はこの OS では使えません", "--state cannot be used on this OS")
)

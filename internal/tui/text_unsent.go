package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of the tab of the changes that have not reached Asana (unsent.go).
var (
	tCmdGoOn       = i18n.New("送る（こちらの値で・送り直す・この 1 件か印の件だけ）", "Send (ours, again, only this one or the marked ones)")
	tCmdSendAll    = i18n.New("未送信を全部送る", "Send everything not sent yet")
	tCmdRewrite    = i18n.New("値を直して送る", "Fix the value and send it")
	tCmdPickUnsent = i18n.New("印を付ける / 外す", "Mark / unmark")
	tCmdPickEvery  = i18n.New("全部に印を付ける / 外す", "Mark / unmark all")

	tFootSendNow = i18n.New("送る", "send")
	tFootRewrite = i18n.New("直す", "fix")
	tFootDrop    = i18n.New("捨てる", "drop")
	tFootMarkIt  = i18n.New("印", "mark")
	tFootSendAll = i18n.New("全部送る", "send all")

	// what sending the one under the cursor (or the marked ones) takes with it (Issue #331)
	tUnsentFirst     = i18n.New("先に送るもの", "Sent first")
	tUnsentFirstMore = i18n.New("ほか %d 件", "and %d more")
	tUnsentRest      = i18n.NewN("残りの %d 件は、次の同期で送ります", "The other %d goes with the next sync", "The other %d go with the next sync")
	tUnsentAfterSync = i18n.New("同期が終わりしだい送ります", "It is sent once the sync ends")
	tUnsentOneGoing  = i18n.New("送っています…", "Sending…")
	tUnsentAsks      = i18n.New("競合の %s は %s で、どの %s も y で確かめてから動きます。", "%s on a conflict asks %s first, and every %s asks y.")
	tUnsentCheck     = i18n.New("送れたか確かめています。次の同期で決まります", "Checking whether it was sent: the next sync settles it")
	tUnsentGoing     = i18n.New("送っています", "Being sent")

	tUnsentDue   = i18n.New("期日を %s に変更", "Set the due date to %s")
	tUnsentStart = i18n.New("開始日を %s に変更", "Set the start date to %s")
	tUnsentOurs  = i18n.New("こちら", "Ours")

	tUnsentSendOurs   = i18n.New("こちらの %s で送る", "Send ours (%s)")
	tUnsentSendMine   = i18n.New("こちらの値で送る", "Send ours")
	tUnsentOtherDay   = i18n.New("別の日にする", "Pick another day")
	tUnsentFixSend    = i18n.New("直して送る", "Fix and send")
	tUnsentKeepTheirs = i18n.New("こちらを捨てて %s を残す", "Drop ours, keep %s")
	tUnsentKeepAll    = i18n.New("こちらを捨てて %s の値を残す", "Drop ours, keep %s's")
	tUnsentAgain      = i18n.New("送り直す", "Send again")
	tUnsentSendOne    = i18n.New("この 1 件を送る", "Send this one")
	tUnsentCancel     = i18n.New("取り消す", "Cancel")
	tUnsentChangedBy  = i18n.New("%s が %s に変更", "changed by %s, %s")

	tUnsentAskOurs    = i18n.New("%s の値を、こちらの値で上書きしますか", "Overwrite %s's value with ours?")
	tUnsentAskTheirs  = i18n.New("こちらの変更を捨てて、%s の値を残しますか", "Drop our change and keep %s's value?")
	tUnsentAskCancel  = i18n.New("この変更を取り消しますか", "Cancel this change?")
	tUnsentAskGoAll   = i18n.NewN("印の %d 件を送りますか", "Send the %d marked change?", "Send the %d marked changes?")
	tUnsentAskDropAll = i18n.NewN("印の %d 件を捨てますか", "Drop the %d marked change?", "Drop the %d marked changes?")
	tUnsentMayBeThere = i18n.New("もう Asana に届いているかもしれません", "It may have reached Asana already")
	tUnsentMayBeOnGH  = i18n.New("もう GitHub に届いているかもしれません", "It may have reached GitHub already")
	tUnsentMadeGoes   = i18n.New("まだ送っていないので、作ったもの自体が消えます", "It was never sent: what it made is deleted")
	tUnsentAlongBack  = i18n.New("上の親のタスクと一緒に、ローカルに戻ります", "goes back to the desk with its parent, above")
	tUnsentAlongOff   = i18n.New("上の親のタスクと一緒に戻れず、外れます", "cannot go back with its task, above: taken off")
	tUnsentAlongGone  = i18n.New("上のものと一緒に取り消されます", "cancelled along with the one above")
	tUnsentRefused    = i18n.New("取り消せません: %s", "cannot be cancelled: %s")
	tUnsentMoreBack   = i18n.New("その中で、ローカルに戻るタスク %d 件、外れるもの %d 件", "of those: %d task(s) go back to the desk, %d thing(s) are taken off")
	tUnsentAnd        = i18n.New("。", "; ")
	tUnsentWentBack   = i18n.New("取り消して、ローカルに戻しました", "Cancelled: back on the desk")
	tUnsentNotOnce    = i18n.New("%s（進められません）", "%s (cannot go on)")
	tUnsentMoreMarked = i18n.New("ほか %d 件 (競合の上書き %d 件)", "and %d more (%d overwrite a conflict)")
	tUnsentMoreDrop   = i18n.New("ほか %d 件", "and %d more")

	tUnsentSending   = i18n.New("未送信を全部送ります", "Sending everything not sent yet")
	tUnsentWaitCheck = i18n.New("送れたか確かめているところです。%s で取り消すことだけできます",
		"Asagao is checking whether it was sent: only %s (cancel) works")
	tUnsentNoFix = i18n.New("この変更は直せません。%s で取り消して、変え直してください",
		"This change cannot be fixed. Cancel it with %s and make it again")
	tUnsentGoneOn = i18n.New("この変更は変わっていたので、何も書いていません。読み直しました",
		"The change was not as shown any more: nothing was written, and it was read again")
	tUnsentSome     = i18n.New("%d 件を進めました。%d 件はそのままです", "%d done, %d left as they were")
	tUnsentFixed    = i18n.New("直した値で送ります", "Sending the new value")
	tUnsentSameText = i18n.New("値は変わっていません", "The value is the same")

	tUnsentFixTitle  = i18n.New("値を直す", "Fix the value")
	tUnsentTypeIt    = i18n.New("新しい値", "New value")
	tUnsentDateHint  = i18n.New("例: 12/26 ・ 2026-12-26 ・ 明日 ・ +3d", "e.g. 12/26 · 2026-12-26 · tomorrow · +3d")
	tUnsentPickDate  = i18n.New("日付を選ぶ（数字を打つと、日付を書けます）", "Choose a day (or type a date)")
	tUnsentFixAfter  = i18n.New("決めると、未送信に戻して送ります", "It goes back in the queue and is sent")
	tUnsentKept      = i18n.New("%s（書いた文は %s に残しました）", "%s (your text is kept in %s)")
	tUnsentFootEnter = i18n.New("決める", "set")

	// a day as Asana writes it in its records (a layout of time.Format, to look for)
	tUnsentLongDay = i18n.New("1月2日", "January 2")
)

package app

import "github.com/amasok/asagao/internal/i18n"

// The words of sending some unsent changes alone (sendonly.go, Issue #331).
var (
	tSendNoSuch  = i18n.New("#%d は、未送信の変更にありません", "#%d is not an unsent change")
	tSendResolve = i18n.New("#%d は「%s」です。送る前に、どうするかを決めてください (asagao outbox resolve・retry・discard)", "#%d is \"%s\": decide what to do with it first (asagao outbox resolve, retry or discard)")
	tSendNotNow  = i18n.New("#%d は「%s」なので、選んで送れません", "#%d is \"%s\": it cannot be chosen to be sent")

	tSendFirstResolve = i18n.New("先に『%s』を片付けてください", "Settle this first: %s")
	tSendFirstApprove = i18n.New("先に『%s』を承認してください", "Approve this first: %s")
	tSendFirstSending = i18n.New("先に要る『%s』を送っている途中です", "What must go first is being sent now: %s")

	tSendDone      = i18n.NewN("%d 件を送りました", "%d change sent", "%d changes sent")
	tSendDoneFirst = i18n.New("%d 件と、先に要る %d 件を送りました", "Sent %d, and %d needed first")
	tSendPart      = i18n.New("%s (一部は送れていません: %s)", "%s (a part was not: %s)")
	tSendLeft      = i18n.New("%s。残り %d 件", "%s; %d left")
	tSendSome      = i18n.New("%d 件のうち %d 件を送りました。残りは: %s", "Of %d chosen, %d sent. The rest: %s")
	tSendDiscarded = i18n.New("送らずに捨てました: %s", "Dropped without being sent: %s")
	tSendNone      = i18n.New("送れませんでした: %s", "Not sent: %s")
	tSendNoneFirst = i18n.New("送れませんでした (先に要る %d 件は送りました): %s", "Not sent (%d needed first went): %s")
	tSendFirstNot  = i18n.New("先に要る『%s』が送れていません: %s", "what must go first (%s) was not sent: %s")

	tSendGone     = i18n.New("もう未送信にありません (ほかの asagao が送ったか、取り消しました)", "no longer unsent (another asagao sent it or cancelled it)")
	tSendAllGone  = i18n.New("もう未送信にありません (同期が送ったか、取り消されています)", "No longer unsent (a sync sent it, or it was cancelled)")
	tSendDropped  = i18n.New("取り消されたか、対象が消えていました", "it was cancelled, or what it changes is gone")
	tSendConflict = i18n.New("%s でも変わっていたので、競合になりました", "it changed in %s too: a conflict")
	tSendApproval = i18n.New("承認し直すまで送りません", "it waits to be approved again")
	tSendBusy     = i18n.New("ほかの asagao が送っています。少し待ってから、もう一度送ってください", "another asagao is sending; try again in a moment")
	tSendWaits    = i18n.New("前の変更を待っています", "it waits for a change before it")
)

package app

import "github.com/amasok/asagao/internal/i18n"

// The errors of waiting for something new (agentwait.go, Issue #361).
var (
	tWaitCursorBad = i18n.New("cursor の形が違います。前の答えの cursor をそのまま渡すか、省いて今から待ってください",
		"cursor is not valid: pass the cursor of the last answer as it is, or leave it out to wait from now")
	tWaitSourceBad = i18n.New("待つ種類 %q を知りません (requests・local・asana)", "unknown source %q (requests, local, asana)")
	tWaitNegative  = i18n.New("待つ長さは 0 以上です", "the time to wait is 0 or more")
	tWaitGiveUp    = i18n.New("動きを %d 回続けて読めなかったので、待つのをやめました: %w",
		"stopped waiting: what is new could not be read %d times in a row: %w")
)

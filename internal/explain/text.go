package explain

import "github.com/amasok/asagao/internal/i18n"

// The errors of running the command of [explain], in both languages (Issue #184).
var (
	tBadGID      = i18n.New("gid の形が正しくありません (数字か desk:…)", "the gid is not of the right form (digits, or desk:…)")
	tBusy        = i18n.New("説明のコマンドが %d 個動いています。終わるのを待ってください", "%d explain commands are running; wait for one to end")
	tEmpty       = i18n.New("[explain] command が空です", "[explain] command is empty")
	tMissing     = i18n.New("%s が見つかりません", "%s is not found")
	tStart       = i18n.New("%s を動かせません: %w", "%s cannot be run: %w")
	tEndedCode   = i18n.New("%s が %d で終わりました", "%s ended with %d")
	tEndedSignal = i18n.New("%s がシグナルで終わりました", "%s was ended by a signal")
	tFailed      = i18n.New("%s が失敗しました: %w", "%s failed: %w")
	tUnsupported = i18n.New("この OS では [explain] command は使えません", "[explain] command is not available on this OS")
)

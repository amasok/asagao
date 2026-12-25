package tui

import "github.com/amasok/asagao/internal/i18n"

// o p 説明を開く (explain.go; Issue #445, explain-command design.md 1.2 章).
var (
	tWinExplain    = i18n.New("説明を開く", "Open the explanation")
	tWinExplainSub = i18n.New("サブタスクの説明を開く", "Open the subtask's explanation")

	// why the row cannot be chosen
	tExplainRefused = i18n.New("設定ファイルをほかの人が書けるので使いません", "not used: others can write the settings file")
	tExplainNotSent = i18n.New("まだ Asana に送っていないタスクです", "a task not sent to Asana yet")
	tExplainGitHub  = i18n.New("GitHub の Item には使えません", "not for GitHub's items")
	tExplainBadGID  = i18n.New("gid の形が正しくありません", "the gid is not of the right form")

	// the status line
	tExplainOpening = i18n.New("説明を開いています…", "Opening the explanation…")
	tExplainFailed  = i18n.New("説明を開けません: %s", "The explanation cannot be opened: %s")
	tExplainStill   = i18n.New("説明のコマンドがまだ動いています (止めません)", "The explain command is still running (it is not stopped)")
)

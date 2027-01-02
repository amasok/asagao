package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of --dry-run (dryrun.go) (#184, design 3 章). The descriptions of the changes
// are in the language of the output, in --json too (as MCP's Note, design 5 章).
var (
	tDryRunSend        = i18n.New("--dry-run では Asana に送りません", "--dry-run sends nothing to Asana")
	tDryRunLocalOnly   = i18n.New("%s（ローカルだけ。Asana には送りません）", "%s (local only; never sent to Asana)")
	tDryRunNone        = i18n.New("--dry-run: 変更はありません", "--dry-run: no changes")
	tDryRunHead        = i18n.New("--dry-run: 次の変更をするところでした（何も変えていません）:", "--dry-run: these changes would have been made (nothing was changed):")
	tDryRunCancel      = i18n.New("  - 未送信の変更 #%d（%s）の取り消し", "  - cancel unsent change #%d (%s)")
	tDryRunResolve     = i18n.New("#%d %s の%s", "#%d %s: %s")
	tResolveKeepLocal  = i18n.New("こちらの値で Asana を上書き", "overwrite Asana with this value")
	tResolveKeepRemote = i18n.New("Asana の値を採用して取り消し", "take Asana's value and cancel it")
	tResolveRetry      = i18n.New("もう一度送信", "send it again")
	tResolveDiscard    = i18n.New("取り消し", "cancel it")
	tListSemicolon     = i18n.New("。", "; ")
)

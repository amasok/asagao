package tui

import "github.com/amasok/asagao/internal/i18n"

// The texts of copying a task's URL, link or gid (copy.go, Issue #287).
var (
	tCopyTitle        = i18n.New("コピー: %s", "Copy: %s")
	tCopyTitleProject = i18n.New("コピー: プロジェクト %s", "Copy: project %s")
	tCopyNote         = i18n.New("u / m / g・enter でコピー   esc でやめる", "u / m / g, enter copy   esc cancel")
	tCopyRowURL       = i18n.New("URL", "URL")
	tCopyRowMarkdown  = i18n.New("Markdown のリンク", "Markdown link")
	tCopyRowGID       = i18n.New("gid", "gid")
	tCopyUntitled     = i18n.New("(名前なし)", "(untitled)")

	tCopyNotInAsana = i18n.New("まだ Asana にありません", "Not in Asana yet")
	tCopyDraftNoURL = i18n.New("下書きには自分の URL がありません", "A draft has no URL of its own")
	tCopyBadURL     = i18n.New("URL の形が正しくありません", "The URL is not well formed")
	tCopyBadGID     = i18n.New("gid の形が正しくありません", "The gid is not well formed")

	tCopied           = i18n.New("コピーしました: %s", "Copied: %s")
	tCopySentOSC52    = i18n.New("端末に送りました (OSC 52): %s。端末によっては入りません", "Sent to the terminal (OSC 52): %s. Some terminals ignore it")
	tCopyOSC52Failed  = i18n.New("端末に送りました (OSC 52)。%s は失敗しました (終了コード %d)", "Sent to the terminal (OSC 52); %s failed (exit status %d)")
	tCopyOSC52Timeout = i18n.New("端末に送りました (OSC 52)。%s が %d 秒で終わりませんでした", "Sent to the terminal (OSC 52); %s did not finish in %d seconds")
	tCopyOSC52Error   = i18n.New("端末に送りました (OSC 52)。%s", "Sent to the terminal (OSC 52); %s")
)

package clipboard

import "github.com/amasok/asagao/internal/i18n"

// The errors of copying, in both languages (Issue #184).
var (
	tNoCommand  = i18n.New("クリップボードのコマンド (pbcopy・wl-copy・xclip・xsel) が見つかりません", "no clipboard command (pbcopy, wl-copy, xclip, xsel) is found")
	tTooLarge   = i18n.New("コピーする中身が %d バイトを超えています", "the text to copy is over %d bytes")
	tTimeout    = i18n.New("%s が %d 秒で終わりませんでした", "%s did not finish in %d seconds")
	tFailedCode = i18n.New("%s は失敗しました (終了コード %d)", "%s failed (exit status %d)")
	tFailed     = i18n.New("%s は失敗しました: %s", "%s failed: %s")
)

package browser

import "github.com/amasok/asagao/internal/i18n"

// The errors of opening a URL, in both languages (Issue #184).
var (
	tNotHTTPS    = i18n.New("https 以外の URL は開きません: %q", "only https URLs are opened: %q")
	tNotLoopback = i18n.New("http://localhost:<port>/ で始まらない URL は開きません: %q", "only URLs that start with http://localhost:<port>/ are opened: %q")
	tNoDisplay   = i18n.New("ブラウザを開ける環境ではありません（DISPLAY が未設定）", "no browser can be opened here (DISPLAY is not set)")
)

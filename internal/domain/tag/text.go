package tag

import "github.com/amasok/asagao/internal/i18n"

// The errors of the tag rules, in both languages (Issue #184).
var tBadColor = i18n.New("タグの色 %q は使えません。次のどれかを指定してください: none, %s（Asana の新しい名前 %s も使えます）",
	"tag color %q cannot be used. Give one of: none, %s (Asana's new names %s can be used too)")

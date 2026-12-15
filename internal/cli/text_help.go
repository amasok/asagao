package cli

import "github.com/amasok/asagao/internal/i18n"

// The names the help (English only, design 10 章 5) and the agent guide quote from what
// asagao prints. They are quoted in both languages, as what is printed follows the
// language (#184).
var (
	tGuideLocalThread  = i18n.New("⌂ ローカルの会話", "⌂ Local thread")
	tGuideToken        = i18n.New("札", "Token")
	tHelpLocalActivity = i18n.New("ローカルの動き", "Local activity")
	tHelpLocalThread   = i18n.New("ローカルの会話", "Local thread")
	tHelpConfirmToken  = i18n.New("確認札", "Confirmation token")
)

// quoteBoth quotes what t says in English, then in Japanese: "Local activity" or "ローカルの動き".
func quoteBoth(t i18n.Text) string {
	return `"` + t.In(i18n.En) + `" or "` + t.In(i18n.Ja) + `"`
}

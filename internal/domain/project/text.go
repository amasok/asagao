package project

import "github.com/amasok/asagao/internal/i18n"

// The errors of the project rules and the names of a project's fields, in both languages
// (Issue #184).
var (
	tColorOneOf    = i18n.New("色は %s のどれかです（Asana の新しい名前 %s も使えます）: %q", "the color is one of %s (Asana's new names %s can be used too): %q")
	tNoChanges     = i18n.New("変更がありません", "there are no changes")
	tDateFormat    = i18n.New("%s は YYYY-MM-DD で書いてください: %q", "write %s as YYYY-MM-DD: %q")
	tStartNeedsDue = i18n.New("開始日を付けるには期日も必要です", "a start date needs a due date")
	tStartAfterDue = i18n.New("開始日 (%s) が期日 (%s) より後です", "the start date (%s) is after the due date (%s)")

	tFieldNotes = i18n.New("説明", "Description")
	tFieldOwner = i18n.New("オーナー", "Owner")
	tFieldStart = i18n.New("開始日", "Start date")
	tFieldDue   = i18n.New("期日", "Due date")
	tFieldColor = i18n.New("色", "Color")
)

var fieldTexts = map[string]i18n.Text{"notes": tFieldNotes, "html_notes": tFieldNotes, "owner": tFieldOwner,
	"start_on": tFieldStart, "due_on": tFieldDue, "color": tFieldColor}

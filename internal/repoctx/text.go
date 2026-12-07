package repoctx

import "github.com/amasok/asagao/internal/i18n"

// The errors of reading a .asana.json, in both languages (Issue #184).
var (
	tAtPath       = i18n.New("%s: %w", "%s: %w")
	tNotRegular   = i18n.New("通常のファイルではありません", "not a regular file")
	tNotMine      = i18n.New("ほかのユーザーのファイルです", "the file belongs to another user")
	tTooLarge     = i18n.New("大きすぎます（%d KB まで）", "too large (up to %d KB)")
	tNotJSON      = i18n.New("JSON として読めません: %w", "not valid JSON: %w")
	tAfterJSON    = i18n.New("JSON のあとに余計なものがあります", "there is more after the JSON")
	tTaskNotGID   = i18n.New(`"task" はタスクの gid（数字）で指定してください: 「%s」`, `give "task" as the task's gid (digits): "%s"`)
	tSectionAlone = i18n.New(`"section" は "project" と一緒に指定してください`, `give "section" together with "project"`)
	tControlChars = i18n.New("%q に制御文字があります", "%q has control characters")
)

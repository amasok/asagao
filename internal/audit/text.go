package audit

import "github.com/amasok/asagao/internal/i18n"

// The words of the record, in both languages (Issue #184): what the entry points tell
// when a line cannot be written (design.md 5).
var (
	tAuditWriteFailed = i18n.New("書き込みの記録を %s に書けませんでした: %w (書き込みはそのまま進めました)", "Could not write the audit log to %s: %w (the write went ahead)")
	tBadFile          = i18n.New("[audit] file %q は使えません。絶対パスか ~/ で始まるパスを書いてください (記録していません)", "[audit] file %q cannot be used: write an absolute path, or one that starts with ~/ (nothing is recorded)")
	tBadText          = i18n.New("[audit] text %q は使えません。cut・hide・full のどれかを書いてください (記録していません)", "[audit] text %q cannot be used: write cut, hide or full (nothing is recorded)")
	tOthersCanWrite   = i18n.New("設定ファイル (またはその置き場所) をほかの人が書けるので [audit] file を使いません (chmod go-w で外し、シンボリックリンクにしないでください。記録していません)", "others can write the settings file (or where it is), so [audit] file is not used (take that away with chmod go-w, and do not make it a symbolic link; nothing is recorded)")
	tNoHome           = i18n.New("[audit] file の ~/ を置き換えるホームフォルダが分かりません: %w (記録していません)", "the home folder for ~/ in [audit] file is not known: %w (nothing is recorded)")
	tConfigUnreadable = i18n.New("設定を読めないため、最後に読めた [audit] を使います: %w", "The settings cannot be read, so the [audit] last read is used: %w")
	tConfigNever      = i18n.New("設定を読めないため、書き込みを記録していません: %w", "The settings cannot be read, so the writes are not recorded: %w")
	tTooLong          = i18n.New("記録の行が長すぎます (%d バイト)", "the line of the audit log is too long (%d bytes)")
	tNewline          = i18n.New("記録の行に改行が入っています", "the line of the audit log has a newline in it")
)

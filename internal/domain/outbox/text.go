package outbox

import "github.com/amasok/asagao/internal/i18n"

// The errors of the outbox rules, in both languages (Issue #184).
var (
	tAppendNotText   = i18n.New("追記できるのはテキストの項目だけです", "only a text field can be appended to")
	tAppendTooLong   = i18n.New("追記する文字列が長すぎます（%d バイトまで）", "the text to append is too long (up to %d bytes)")
	tAppendNotUTF8   = i18n.New("追記する文字列が正しい UTF-8 ではありません", "the text to append is not valid UTF-8")
	tAppendBadRune   = i18n.New("追記する文字列に使えない文字があります（%U）", "the text to append has a character that cannot be used (%U)")
	tAppendEmpty     = i18n.New("追記する文字列が空です", "the text to append is empty")
	tAppendFieldLong = i18n.New("「%s」は追記すると長すぎます（%d 文字まで）", "\"%s\" would be too long with the text appended (up to %d characters)")

	tGitHubCommentEmpty   = i18n.New("コメントが空です", "the comment is empty")
	tGitHubCommentLong    = i18n.New("コメントが長すぎます（60,000 文字まで）", "the comment is too long (up to 60,000 characters)")
	tGitHubCommentControl = i18n.New("コメントに使えない文字があります（改行とタブのほかの制御文字、見えない文字、正しくない UTF-8）",
		"the comment has a character that cannot be used (a control character other than a line break or a tab, an invisible one, or invalid UTF-8)")

	tKindError    = i18n.New("%q: %w", "%q: %w") // the kind, then what is wrong with it
	tUnknownKind  = i18n.New("この版では扱えない種類の変更です", "a kind of change this version cannot handle")
	tPayloadError = i18n.New("%s の内容を読めません: %s", "cannot read the content of %s: %s")
)

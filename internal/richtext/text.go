package richtext

import "github.com/amasok/asagao/internal/i18n"

// The errors of a project brief's rich text, and the words of an image shown (not
// editable) in the Markdown made from Asana's rich text, in both languages (Issue #184).
// The conversions do not take a language: they are written in i18n.Default() (the entry
// points' language).
var (
	tBriefBlock      = i18n.New("%d 番目の %s ブロック: %w", "%[2]s block %[1]d: %[3]w")
	tBriefEmpty      = i18n.New("中身が空です", "it is empty")
	tBriefCDATA      = i18n.New("CDATA はプロジェクトブリーフで使えません", "CDATA cannot be used in a project brief")
	tBriefNotHTML    = i18n.New("HTML として読めません (%v)", "it cannot be read as HTML (%v)")
	tBriefComment    = i18n.New("コメント・<!...>・<?...?> はプロジェクトブリーフで使えません", "comments, <!...> and <?...?> cannot be used in a project brief")
	tBriefTag        = i18n.New("<%s> はプロジェクトブリーフで使えません", "<%s> cannot be used in a project brief")
	tBriefAttr       = i18n.New("<%s> の属性 %s は使えません", "the attribute %[2]s of <%[1]s> cannot be used")
	tBriefImg        = i18n.New("<img> には、ブリーフに添付した画像の data-asana-gid が要ります (Asana は src の画像を受け付けません)", "<img> needs the data-asana-gid of an image attached to the brief (Asana does not take an image by src)")
	tBriefUnclosedIn = i18n.New("</%s> の前に閉じていないタグがあります", "a tag before </%s> is not closed")
	tBriefUnclosed   = i18n.New("<%s> が閉じていません", "<%s> is not closed")

	tImageAlt = i18n.New("[画像: %s]", "[image: %s]")
)

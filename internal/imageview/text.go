package imageview

import "github.com/amasok/asagao/internal/i18n"

// The errors of showing an image and the viewer's caption, in both languages (Issue #184).
var (
	tUnknownSize = i18n.New("この画像形式は端末に表示できません", "this image format cannot be shown in the terminal")
	tBadSize     = i18n.New("画像の大きさが不正です（%d×%d）", "the image size is not valid (%d×%d)")
	tTooLarge    = i18n.New("画像が大きすぎます（%d×%d px、上限 %d 万画素）", "the image is too large (%d×%d px; the limit is %d × 10,000 pixels)")

	tCaption       = i18n.New(" %s  (%d/%d)   n/→ 次  p/← 前  o 外部ビューアで開く  q 戻る", " %s  (%d/%d)   n/→ next  p/← previous  o open in the viewer  q back")
	tCaptionNoOpen = i18n.New(" %s: %v（外部ビューアで開けませんでした: %v）  q 戻る", " %s: %v (could not open it in the viewer: %v)  q back")
	tCaptionOpened = i18n.New(" %s: 端末に表示できない形式なので、外部ビューアで開きました  (%d/%d)   n/→ 次  p/← 前  q 戻る", " %s: the terminal cannot show this format, so it was opened in the viewer  (%d/%d)   n/→ next  p/← previous  q back")
	tCaptionErr    = i18n.New(" %s: %v   o 外部ビューアで開く  q 戻る", " %s: %v   o open in the viewer  q back")
)

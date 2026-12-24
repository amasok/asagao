package chromesetup

import "github.com/amasok/asagao/internal/i18n"

var (
	tBrowser   = i18n.New("--browser %q は使えません (%s のどれか)", "--browser %q cannot be used (one of %s)")
	tNotThisOS = i18n.New("asagao chrome は macOS と Linux だけで使えます", "asagao chrome is for macOS and Linux only")
	tNotAbs    = i18n.New("絶対パスではありません: %q", "not an absolute path: %q")
	tBadPath   = i18n.New("改行か、文字として読めないものを含むパスは使えません: %q", "a path with a newline, or with what is not text, cannot be used: %q")
	tNotDir    = i18n.New("%s はフォルダではありません (シンボリックリンクも使えません)", "%s is not a folder (nor may it be a symbolic link)")
	tOpenDir   = i18n.New("%s はほかの人も書けるフォルダです (chmod go-w で外してください)", "others can write in the folder %s (take that away with chmod go-w)")
	tNotFile   = i18n.New("%s はふつうのファイルではないため、消しません", "%s is not a regular file, so it is not removed")

	tVersioned = i18n.New("今動いている asagao (%s) は、更新すると消えるフォルダにあります。PATH の通った asagao で動かしてください",
		"the asagao that runs now (%s) is in a folder an upgrade removes; run the asagao that is on your PATH")
	tTemporary = i18n.New("今動いている asagao (%s) は一時フォルダにあります (go run など)。インストールした、PATH の通った asagao で動かしてください",
		"the asagao that runs now (%s) is in a temporary folder (go run, for one); run an installed asagao that is on your PATH")
)

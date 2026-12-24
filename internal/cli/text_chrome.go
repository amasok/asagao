package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of chrome install, uninstall and status (chrome.go; Issue #367).
var (
	tChromeInstalled = i18n.New("%s から asagao を呼べるようにしました。呼べるのは、この拡張だけです。",
		"%s can call asagao now. Only this extension can.")
	tChromeExtension = i18n.New("  拡張: %s", "  Extension: %s")
	tChromeFirstTime = i18n.New("初めてのとき:", "The first time:")
	tChromeStepDev   = i18n.New("  1. Chrome で chrome://extensions を開き、「デベロッパー モード」を入れる (切ると拡張も止まるので、入れたままにする)",
		"  1. Open chrome://extensions in Chrome and turn on \"Developer mode\" (leave it on: the extension stops without it)")
	tChromeStepLoad = i18n.New("  2. 「パッケージ化されていない拡張機能を読み込む」で上のフォルダを選ぶ",
		"  2. Choose the folder above with \"Load unpacked\"")
	tChromeStepLoadMac = i18n.New("     (macOS の選ぶ画面では ⌘⇧G を押して、パスを貼る)",
		"     (in the macOS dialog, press ⌘⇧G and paste the path)")
	tChromeNextTime = i18n.New("2 回目から: パネルを開き直し、「読み込み直す」が出たら押す",
		"After that: open the panel again, and press \"Reload\" if it is there")
	// XDG_CONFIG_HOME on Linux: not checked where the browser looks then (design-check.md)
	tChromeConfigHome = i18n.New("注意: XDG_CONFIG_HOME が %s なので、ブラウザは設定をそちらで探すかもしれません。書いたのは %s です。",
		"Note: XDG_CONFIG_HOME is %s, so the browser may look for the setting there. It was written to %s.")

	tChromeRelative = i18n.New("データのフォルダが絶対パスではありません: %s (XDG_DATA_HOME を絶対パスにしてください)",
		"the data folder is not an absolute path: %s (make XDG_DATA_HOME one)")

	tChromeRemoved   = i18n.New("%s から asagao を呼べないようにしました。", "%s cannot call asagao any more.")
	tChromeNotThere  = i18n.New("%s の設定はありませんでした。", "There was no setting for %s.")
	tChromeOthersUse = i18n.New("%s がまだ使うので、拡張のファイルは残しました。", "The extension's files were kept: %s still uses them.")
	tChromeOthersSep = i18n.New("・", ", ")
	tChromeLeft      = i18n.New("asagao が書いていないファイルがあるので、%s は残しました。", "%s was kept: it has files asagao did not write.")
	tChromeElsewhere = i18n.New("設定が指していた %s は、今のデータのフォルダの外なので残しました。XDG_DATA_HOME を install のときと同じにして、もう一度 uninstall すると消えます。",
		"%s, which the setting named, was kept: it is outside the present data folder. Run uninstall again with XDG_DATA_HOME as it was for the install to remove it.")
	tChromeRemoveSelf = i18n.New("拡張そのものは、chrome://extensions で「削除」を押して外してください。",
		"To take the extension itself away, press \"Remove\" in chrome://extensions.")

	tChromeRowSettings  = i18n.New("asagao の設定", "asagao's settings")
	tChromeRowSetting   = i18n.New("ブラウザの設定", "Browser's setting")
	tChromeRowScript    = i18n.New("スクリプト", "Script")
	tChromeRowTarget    = i18n.New("呼ぶ asagao", "asagao it starts")
	tChromeRowExtension = i18n.New("拡張のファイル", "Extension's files")
	tChromeRowStore     = i18n.New("asagao のデータ", "asagao's data")
	tChromeRow          = i18n.New("%s: %s", "%s: %s")
	tChromeRowPath      = i18n.New("%s: %s (%s)", "%s: %s (%s)")

	tChromeOK        = i18n.New("OK", "OK")
	tChromeMissing   = i18n.New("ありません", "missing")
	tChromeWrong     = i18n.New("install が書いたものと違います", "not as install writes it")
	tChromeOldFiles  = i18n.New("ほかの版の asagao のものです", "of another version of asagao")
	tChromeUnknown   = i18n.New("分かりません", "not known")
	tChromeNotRun    = i18n.New("動かせるファイルではありません", "not a file that can be run")
	tChromeOldStore  = i18n.New("この asagao より古い版です", "of an earlier version than this asagao")
	tChromeNewStore  = i18n.New("この asagao より新しい版です", "of a later version than this asagao")
	tChromeUnread    = i18n.New("読めません", "cannot be read")
	tChromeFix       = i18n.New("直すには: %s", "To fix it: %s")
	tChromeFixReload = i18n.New("%s のあと、パネルの「読み込み直す」を押す", "%s, then press \"Reload\" in the panel")
	tChromeFixUpdate = i18n.New("%s のあと、chrome://extensions で asagao の更新のボタン (丸い矢印) を押す",
		"%s, then press the reload button (the round arrow) of asagao in chrome://extensions")
	tChromeFixSync  = i18n.New("asagao を起動して、Asana にログインする", "start asagao and log in to Asana")
	tChromeFixStart = i18n.New("asagao を 1 度起動する", "start asagao once")
	tChromeFixNewer = i18n.New("asagao を新しくする", "upgrade asagao")
	tChromePolicy   = i18n.New("全部 OK でもつながらないときは、会社などの決まりで止められていないか、chrome://policy の NativeMessaging で始まる行を見てください。",
		"If all is OK and it still does not connect, see whether a policy stops it: the lines that start with NativeMessaging in chrome://policy.")
)

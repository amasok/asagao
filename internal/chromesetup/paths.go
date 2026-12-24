// Package chromesetup writes, removes and looks at what lets Chrome call asagao (Issue
// #367, openspec/changes/archive/2026-12-24-chrome-extension-view design.md 2 章): the
// extension's files (in the binary, extension/), the script Chrome starts, and the setting that names the script
// to Chrome (a native messaging host's manifest).
package chromesetup

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// HostName is the name the extension calls asagao by (extension/host.js), and the name of
// the setting's file.
const HostName = "io.github.amasok.asagao"

// Browser is a browser asagao can be called from, as --browser names it.
type Browser string

const (
	Chrome           Browser = "chrome"
	Chromium         Browser = "chromium"
	ChromeForTesting Browser = "chrome-for-testing"
)

// Browsers are all there are: the ones whose folder Chrome's documentation gives.
var Browsers = []Browser{Chrome, Chromium, ChromeForTesting}

// hostDirs are the folders of the settings: on macOS in ~/Library/Application Support, on
// Linux in ~/.config. Each is in the browser's folder of profiles. (Chrome's documentation
// has "ChromeForTesting" for macOS; version 159 reads "Chrome for Testing", its folder of
// profiles, and not that:
// openspec/changes/archive/2026-12-24-chrome-extension-view/design-check.md.)
var hostDirs = map[string]map[Browser]string{
	"darwin": {
		Chrome:           "Library/Application Support/Google/Chrome/NativeMessagingHosts",
		Chromium:         "Library/Application Support/Chromium/NativeMessagingHosts",
		ChromeForTesting: "Library/Application Support/Google/Chrome for Testing/NativeMessagingHosts",
	},
	"linux": {
		Chrome:           ".config/google-chrome/NativeMessagingHosts",
		Chromium:         ".config/chromium/NativeMessagingHosts",
		ChromeForTesting: ".config/google-chrome-for-testing/NativeMessagingHosts",
	},
}

// ParseBrowser is the browser named s.
func ParseBrowser(s string) (Browser, error) {
	if b := Browser(s); slices.Contains(Browsers, b) {
		return b, nil
	}
	names := make([]string, len(Browsers))
	for i, b := range Browsers {
		names[i] = string(b)
	}
	return "", i18n.Errorf(tBrowser, s, strings.Join(names, ", "))
}

// HostFile is where b looks for the setting: in the home folder, whatever the XDG folders
// and the profile are. An error on an OS asagao is not distributed for.
func HostFile(b Browser) (string, error) { return hostFile(runtime.GOOS, b) }

func hostFile(goos string, b Browser) (string, error) {
	dir, ok := hostDirs[goos][b]
	if !ok {
		return "", i18n.Errorf(tNotThisOS)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(home) {
		return "", i18n.Errorf(tNotAbs, home)
	}
	return filepath.Join(home, filepath.FromSlash(dir), HostName+".json"), nil
}

// ConfigHomeMoved is XDG_CONFIG_HOME when it is not ~/.config on Linux: the browser may
// then look for the setting there, not at HostFile. "" otherwise.
func ConfigHomeMoved() string { return configHomeMoved(runtime.GOOS) }

func configHomeMoved(goos string) string {
	v := os.Getenv("XDG_CONFIG_HOME")
	home, err := os.UserHomeDir()
	if goos != "linux" || v == "" || err != nil || filepath.Clean(v) == filepath.Join(home, ".config") {
		return ""
	}
	return v
}

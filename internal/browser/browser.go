// Package browser opens URLs in the user's web browser.
package browser

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"runtime"

	"github.com/amasok/asagao/internal/i18n"
)

// Open opens url in the default browser (macOS: open, Linux: xdg-open). Only https URLs
// are opened: `open` would also run file:// paths and custom schemes (other apps).
func Open(rawURL string) error {
	if u, err := url.Parse(rawURL); err != nil || u.Scheme != "https" || u.Host == "" {
		return i18n.Errorf(tNotHTTPS, rawURL)
	}
	var cmd string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
	case "linux":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return i18n.Errorf(tNoDisplay)
		}
		cmd = "xdg-open"
	default:
		return errors.New("unsupported OS: " + runtime.GOOS)
	}
	return exec.Command(cmd, rawURL).Start()
}

// Package browser opens URLs in the user's web browser.
package browser

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/childenv"
	"github.com/amasok/asagao/internal/i18n"
)

// Open opens url in the default browser (macOS: open, Linux: xdg-open). Only https URLs
// are opened: `open` would also run file:// paths and custom schemes (other apps).
func Open(rawURL string) error {
	if u, err := url.Parse(rawURL); err != nil || u.Scheme != "https" || u.Host == "" {
		return i18n.Errorf(tNotHTTPS, rawURL)
	}
	return start(rawURL)
}

// OpenLoopback opens a page of asagao's own server on this computer (the passkey's
// registration, asagao web; Issue #247): only a URL that starts with
// http://localhost:<port>/ (a port of 1 to 65535 in digits, no user, nothing else before
// the path) is opened.
func OpenLoopback(rawURL string) error {
	if !loopbackURL(rawURL) {
		return i18n.Errorf(tNotLoopback, rawURL)
	}
	return start(rawURL)
}

// loopbackURL reports whether rawURL is http://localhost:<port>/… and nothing that a
// browser or `open` could read otherwise.
func loopbackURL(rawURL string) bool {
	const prefix = "http://localhost:"
	rest, ok := strings.CutPrefix(rawURL, prefix)
	if !ok {
		return false
	}
	port, _, ok := strings.Cut(rest, "/")
	if !ok || port == "" || len(port) > 5 || strings.TrimLeft(port, "0123456789") != "" || port[0] == '0' {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return false
	}
	for _, r := range rawURL {
		if r <= ' ' || r == 0x7f || r == '\\' || r > 0x7e {
			return false
		}
	}
	u, err := url.Parse(rawURL)
	return err == nil && u.Scheme == "http" && u.User == nil && u.Host == "localhost:"+port &&
		strings.HasPrefix(u.EscapedPath(), "/")
}

// start runs the command that opens rawURL; the tests replace it.
var start = func(rawURL string) error {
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
	return command(cmd, rawURL).Start()
}

func command(name, rawURL string) *exec.Cmd {
	cmd := exec.Command(name, rawURL)
	cmd.Env = childenv.Environ()
	return cmd
}

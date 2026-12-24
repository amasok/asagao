package chromesetup

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// Target is the path of asagao to write in the script: one that is still asagao after an
// upgrade (design.md 2.3). That is the asagao on the PATH, its links not followed, when it
// is the one that runs now; else the one that runs now, refused when it is in a folder an
// upgrade removes (Homebrew's, one for each version) or in a temporary one (go run).
func Target() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	onPath, err := exec.LookPath("asagao")
	if err != nil {
		onPath = ""
	}
	return target(onPath, exe)
}

func target(onPath, exe string) (string, error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(onPath) && !versioned(onPath) {
		if r, err := filepath.EvalSymlinks(onPath); err == nil && r == real {
			return filepath.Clean(onPath), nil
		}
	}
	switch {
	case !filepath.IsAbs(exe):
		return "", i18n.Errorf(tNotAbs, exe)
	case versioned(real):
		return "", i18n.Errorf(tVersioned, real)
	case temporary(real):
		return "", i18n.Errorf(tTemporary, real)
	}
	return filepath.Clean(exe), nil
}

// versioned reports whether path is in one of the folders Homebrew makes for each version.
func versioned(path string) bool {
	parts := strings.Split(path, string(filepath.Separator))
	return slices.Contains(parts, "Caskroom") || slices.Contains(parts, "Cellar")
}

// tempFolders are the temporary folders (a test's own is in one of them).
var tempFolders = func() []string { return []string{os.TempDir(), "/tmp"} }

// temporary reports whether path, its links followed, is in a temporary folder or is what
// go run built.
func temporary(path string) bool {
	for _, dir := range tempFolders() {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			dir = r
		}
		if strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/") {
			return true
		}
	}
	return slices.ContainsFunc(strings.Split(path, string(filepath.Separator)), func(part string) bool {
		return strings.HasPrefix(part, "go-build")
	})
}

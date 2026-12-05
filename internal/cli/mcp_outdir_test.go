package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// asagao mcp --out-dir with a folder it does not take stops before the server starts (#163).
func TestMCPOutDirRefused(t *testing.T) {
	writeCLIEnv(t)
	repo := filepath.Join(t.TempDir(), "ws")
	_ = os.MkdirAll(filepath.Join(repo, ".git"), 0o700)
	for _, dir := range []string{"/", repo, filepath.Join(t.TempDir(), "none")} {
		out, err := runCLI(t, "mcp", "--out-dir", dir)
		if err == nil || !strings.Contains(err.Error(), "--out-dir") {
			t.Errorf("%s: %v\n%s", dir, err, out)
		}
	}
}

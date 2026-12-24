//go:build unix

package tokenstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// A token file is read up to 64 KiB, also through a link; a larger one is an error that
// says so and shows nothing of what it holds (#383).
func TestFileLoadSizeLimit(t *testing.T) {
	dir := t.TempDir()
	f := &File{Path: filepath.Join(dir, "token.json")}
	body := `{"refresh_token":"secret-rt"}`
	full := body + strings.Repeat(" ", maxTokenFile-len(body))
	if err := os.WriteFile(f.Path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := f.Load(context.Background()); err != nil || c.RefreshToken != "secret-rt" {
		t.Fatalf("at the limit: %v", err)
	}
	if err := os.WriteFile(f.Path, []byte(full+" "), 0o600); err != nil {
		t.Fatal(err)
	}
	link := &File{Path: filepath.Join(dir, "link.json")}
	if err := os.Symlink(f.Path, link.Path); err != nil {
		t.Fatal(err)
	}
	for _, f := range []*File{f, link} {
		_, err := f.Load(context.Background())
		if err == nil {
			t.Fatal("a file over the limit was read")
		}
		ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err)
		if !strings.Contains(ja, "大きすぎる") || !strings.Contains(en, "too large") || strings.Contains(ja+en, "secret") {
			t.Errorf("%q / %q", ja, en)
		}
	}
}

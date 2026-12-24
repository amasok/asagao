//go:build unix

package tokenstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
)

// Saving removes the copy of a token that a Save stopped long ago left.
func TestFileSaveRemovesOldTemps(t *testing.T) {
	f := &File{Path: filepath.Join(t.TempDir(), "token.json")}
	left := filepath.Join(filepath.Dir(f.Path), privfile.TempPrefix+"1")
	if err := os.WriteFile(left, []byte("secret-rt"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(context.Background(), &Credentials{RefreshToken: "new"}); err != nil {
		t.Fatal(err)
	}
	if ents, err := os.ReadDir(filepath.Dir(f.Path)); err != nil || len(ents) != 1 || ents[0].Name() != "token.json" {
		t.Errorf("files = %v, %v", ents, err)
	}
}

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

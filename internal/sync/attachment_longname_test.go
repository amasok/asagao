package sync

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/imageview"
)

// A name over the limit of the file system is saved under a short one, with its extension;
// two attachments of the same long name keep a file each (Issue #458).
func TestDownloadAttachmentLongName(t *testing.T) {
	long := strings.Repeat("長い名前", 100) + ".pdf"
	s, _, _, _ := attachmentAttackSetup(t, func(w http.ResponseWriter, r *http.Request) {
		gid := filepath.Base(r.URL.Path)
		// (12 is not a cached task's: downloadUnknown saves it by itself)
		parent := map[string]string{"11": "t1", "12": "other", "13": "t1"}[gid]
		fmt.Fprintf(w, `{"data":{"gid":%q,"name":%q,"host":"asana","download_url":"https://files.example/%s","parent":{"gid":%q}}}`, gid, long, gid, parent)
	})
	s.Download = func(_ context.Context, url string) ([]byte, error) { return []byte(url), nil }
	for _, gid := range []string{"11", "12", "13"} {
		for range 2 { // (the second time from the cache)
			path, err := s.DownloadAttachment(context.Background(), "", gid)
			if err != nil {
				t.Fatalf("%s: %v", gid, err)
			}
			base := filepath.Base(path)
			if !strings.HasPrefix(base, gid+"-長い名前") || filepath.Ext(base) != ".pdf" || !utf8.ValidString(base) {
				t.Errorf("%s: saved as %q", gid, base)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != "https://files.example/"+gid {
				t.Errorf("%s: holds %q, %v", gid, b, err)
			}
		}
	}
}

func TestSafeNameLimit(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	for name, want := range map[string]string{
		a(196) + ".png":                a(196) + ".png", // as long as it may be
		a(197) + ".png":                a(196) + ".png",
		a(300):                         a(200),
		a(300) + ".tar.gz":             a(197) + ".gz",
		"x" + strings.Repeat("あ", 90):  "x" + strings.Repeat("あ", 66), // 199 bytes: no half character
		"x." + a(300):                  "x." + a(198),                 // no extension at all
		"x" + strings.Repeat(".", 300): "x",
		strings.Repeat(".", 300):       "file",
	} {
		if got := safeName(name); got != want {
			t.Errorf("safeName(%.20q… %d bytes) = %q, want %q", name, len(name), got, want)
		}
	}
}

// What is not opened by its name is not opened by its short name either.
func TestSafeNameLongStaysRisky(t *testing.T) {
	dir := t.TempDir()
	for _, end := range []string{".command", ".TERMINAL", ".provisionprofile", ".alfredpreferences",
		".command" + strings.Repeat(".", 300), ".png.command", ".command."} {
		name := safeName(strings.Repeat("報告", 100) + end)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if !imageview.Risky(p) {
			t.Errorf("%.30q: %q is opened", end, name)
		}
	}
}

package sync

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/privfile"
)

// Another asagao is downloading the same attachment, with its temporary file half written:
// this download neither writes into that file nor takes it away, and gets its own whole
// (#384; they used to share "<name>.tmp").
func TestDownloadAttachmentLeavesAnothersTemp(t *testing.T) {
	s, st, cache, _ := attachmentAttackSetup(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":{"gid":"11","name":"x.png","host":"asana","download_url":"https://files.example/11","parent":{"gid":"t1"}}}`)
	})
	other := filepath.Join(cache, "11-x.png.tmp")
	if err := os.WriteFile(other, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := s.DownloadAttachment(context.Background(), "t1", "11")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "img" || filepath.Base(path) != "11-x.png" {
		t.Errorf("%s = %q", path, b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode())
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "half" {
		t.Errorf("the other's temporary file = %q, %v", b, err)
	}
	if ents, _ := os.ReadDir(cache); len(ents) != 2 {
		t.Errorf("files = %v", ents)
	}
	if a, err := st.GetAttachment(context.Background(), "11"); err != nil || a.LocalPath != path {
		t.Errorf("recorded %+v, %v", a, err)
	}
}

// What downloads stopped long ago left (an old version's name too) goes with the next one.
func TestDownloadAttachmentRemovesOldTemps(t *testing.T) {
	s, _, cache, _ := attachmentAttackSetup(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":{"gid":"11","name":"x.png","host":"asana","download_url":"https://files.example/11","parent":{"gid":"t1"}}}`)
	})
	old := time.Now().Add(-24 * time.Hour)
	for _, n := range []string{"11-x.png.tmp", privfile.TempPrefix + "1"} {
		if err := os.WriteFile(filepath.Join(cache, n), []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(cache, n), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DownloadAttachment(context.Background(), "t1", "11"); err != nil {
		t.Fatal(err)
	}
	if ents, err := os.ReadDir(cache); err != nil || len(ents) != 1 || ents[0].Name() != "11-x.png" {
		t.Errorf("files = %v, %v", ents, err)
	}
}

package sync

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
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

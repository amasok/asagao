//go:build unix

package mcpserver

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/wire"
)

// #114: the policy checked a path, and the store then opened the path again. A file
// replaced in between by a symlink to ~/.ssh/id_ed25519 was uploaded without the checks.

// The file Open returns is the one checked: replacing the path afterwards changes nothing
// of what is read.
func TestUploadPolicyOpenKeepsCheckedFile(t *testing.T) {
	allowed := t.TempDir()
	secret := write(t, filepath.Join(t.TempDir(), ".ssh", "id_ed25519"))
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	path := filepath.Join(allowed, "receipt.txt")
	must(t, os.WriteFile(path, []byte("public"), 0o600))
	p := UploadPolicy{Allowed: []string{allowed}}
	f, err := p.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	must(t, os.Remove(path))
	must(t, os.Symlink(secret, path))
	got, err := io.ReadAll(f)
	must(t, err)
	if string(got) != "public" {
		t.Errorf("read %q, want the file that was checked", got)
	}
}

// The name itself replaced by a symlink between the check and the open: O_NOFOLLOW.
func TestOpenNoFollowRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	secret := write(t, filepath.Join(dir, "secret"))
	link := filepath.Join(dir, "link")
	must(t, os.Symlink(secret, link))
	if f, err := openNoFollow(link); err == nil {
		f.Close()
		t.Fatal("a symlink was opened")
	}
}

// A folder above the file replaced by a symlink around the open: the file opened is not
// the one at the checked path any more, or the path has a symlink in it now.
func TestUploadCheckOpenedRefusesChangedPath(t *testing.T) {
	allowed := t.TempDir()
	elsewhere := t.TempDir()
	real := write(t, filepath.Join(allowed, "sub", "a.txt"))
	real = mustEval(real)
	write(t, filepath.Join(elsewhere, "a.txt"))

	// Opened through the swapped folder, then the folder put back: another file.
	other, err := os.Open(filepath.Join(elsewhere, "a.txt"))
	must(t, err)
	defer other.Close()
	if err := checkOpened(other, real); err != errUploadChanged {
		t.Errorf("a different file than the one at the path: err = %v", err)
	}

	// Opened, then the folder replaced by a symlink (and left so).
	f, err := os.Open(real)
	must(t, err)
	defer f.Close()
	if err := checkOpened(f, real); err != nil {
		t.Fatalf("unchanged: %v", err)
	}
	sub := filepath.Dir(real)
	must(t, os.Rename(sub, sub+".old"))
	must(t, os.Symlink(elsewhere, sub))
	if err := checkOpened(f, real); err != errUploadChanged {
		t.Errorf("folder replaced by a symlink: err = %v", err)
	}
}

// Through the tool, with the file switching between an ordinary file and a symlink to a
// secret all the while: the secret is never copied (before #114 it was, once the switch
// fell between the check and the copy).
func TestUploadToolSwapRace(t *testing.T) {
	if testing.Short() {
		t.Skip("race loop")
	}
	st := seed(t)
	allowed := t.TempDir()
	cache := t.TempDir()
	secret := write(t, filepath.Join(t.TempDir(), ".ssh", "id_ed25519"))
	must(t, os.WriteFile(secret, []byte("SECRET-KEY"), 0o600))
	cs := connect(t, &Server{app: wire.AgentUseCases(st), CacheDir: cache, Upload: UploadPolicy{Allowed: []string{allowed}}})
	target := filepath.Join(allowed, "notes.txt")
	must(t, os.WriteFile(target, []byte("public"), 0o600))

	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		tmpL, tmpR := filepath.Join(allowed, "l.tmp"), filepath.Join(allowed, "r.tmp")
		for !stop.Load() {
			_ = os.Remove(tmpL)
			if os.Symlink(secret, tmpL) == nil {
				_ = os.Rename(tmpL, target)
			}
			if os.WriteFile(tmpR, []byte("public"), 0o600) == nil {
				_ = os.Rename(tmpR, target)
			}
		}
	}()
	for i := 0; i < 400; i++ {
		_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "upload_attachment",
			Arguments: map[string]any{"task_gid": "t1", "path": target}})
		if err != nil {
			t.Fatal(err)
		}
	}
	stop.Store(true)
	<-done
	entries, err := os.ReadDir(cache)
	must(t, err)
	uploaded := 0
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(cache, e.Name()))
		must(t, err)
		if strings.Contains(string(b), "SECRET") {
			t.Fatalf("the secret behind the symlink was copied for upload (%s)", e.Name())
		}
		uploaded++
	}
	t.Logf("%d of 400 uploads went through", uploaded)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

const apv = "apv_abcdefghijklmnopqrst"

func newKey(t *testing.T) *Key {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "asagao")
	return New(filepath.Join(dir, FileName))
}

func TestSignMakesTheKeyAndVerifies(t *testing.T) {
	k := newKey(t)
	if ok, err := k.Verify([]byte("x"), strings.Repeat("0", 64)); ok || !errors.Is(err, ErrNoKey) {
		t.Fatalf("verify without a key = %v, %v", ok, err)
	}
	if _, err := os.Stat(k.Path()); !os.IsNotExist(err) {
		t.Fatal("Verify made a key")
	}
	sig, err := k.Sign([]byte("msg"))
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(k.Path())
	if err != nil || fi.Size() != Size || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("key = %v, %v", fi, err)
	}
	if ok, err := k.Verify([]byte("msg"), sig); !ok || err != nil {
		t.Fatalf("verify = %v, %v", ok, err)
	}
	if ok, _ := k.Verify([]byte("msg2"), sig); ok {
		t.Fatal("another message verified")
	}
	if ok, _ := k.Verify([]byte("msg"), "zz"); ok {
		t.Fatal("a broken signature verified")
	}
	if err := k.Check(); err != nil {
		t.Fatal(err)
	}
	// a key there is never replaced
	before, _ := os.ReadFile(k.Path())
	if err := k.create(); !errors.Is(err, os.ErrExist) {
		t.Fatalf("create over a key = %v", err)
	}
	if after, _ := os.ReadFile(k.Path()); string(after) != string(before) {
		t.Fatal("the key was replaced")
	}
}

// The key's place (design.md 6.4): a link, a file others may read, another user's, or one
// of the wrong size is not used, and nothing is signed with it.
func TestTheKeysPlaceIsChecked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissions and links are unix's")
	}
	cases := map[string]func(t *testing.T, k *Key){
		"symlink": func(t *testing.T, k *Key) {
			real := filepath.Join(t.TempDir(), "real.key")
			if err := os.WriteFile(real, make([]byte, Size), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, k.Path()); err != nil {
				t.Fatal(err)
			}
		},
		"0644": func(t *testing.T, k *Key) {
			if err := os.WriteFile(k.Path(), make([]byte, Size), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(k.Path(), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"another user's": func(t *testing.T, k *Key) {
			if err := os.WriteFile(k.Path(), make([]byte, Size), 0o600); err != nil {
				t.Fatal(err)
			}
			k.uid = os.Getuid() + 1
		},
		"31 bytes": func(t *testing.T, k *Key) {
			if err := os.WriteFile(k.Path(), make([]byte, Size-1), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"33 bytes": func(t *testing.T, k *Key) {
			if err := os.WriteFile(k.Path(), make([]byte, Size+1), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"folder others may write": func(t *testing.T, k *Key) {
			if err := os.WriteFile(k.Path(), make([]byte, Size), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(filepath.Dir(k.Path()), 0o777); err != nil {
				t.Fatal(err)
			}
		},
		"folder a symlink": func(t *testing.T, k *Key) {
			real := t.TempDir()
			if err := os.WriteFile(filepath.Join(real, FileName), make([]byte, Size), 0o600); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Dir(k.Path())
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, dir); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			k := newKey(t)
			if err := os.MkdirAll(filepath.Dir(k.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			setup(t, k)
			if _, err := k.Sign([]byte("m")); err == nil {
				t.Fatal("signed with a key in the wrong place")
			}
			if ok, err := k.Verify([]byte("m"), strings.Repeat("0", 64)); ok || err == nil {
				t.Fatalf("verify = %v, %v", ok, err)
			}
			if err := k.Check(); err == nil {
				t.Fatal("Check passed")
			}
		})
	}
}

func TestRevokeAndRevoked(t *testing.T) {
	k := newKey(t)
	if r, err := k.Revoked(apv); r || err != nil {
		t.Fatalf("revoked before = %v, %v", r, err)
	}
	if err := k.Revoke(apv + "#1"); err != nil {
		t.Fatal(err)
	}
	if err := k.Revoke(apv); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{apv, apv + "#1"} {
		if r, err := k.Revoked(id); !r || err != nil {
			t.Fatalf("revoked %s = %v, %v", id, r, err)
		}
	}
	if r, _ := k.Revoked(apv + "#2"); r {
		t.Fatal("another entry is revoked")
	}
	if err := k.Revoke("not an id"); err == nil {
		t.Fatal("a line that is not an ID was written")
	}
	if err := k.Revoke(apv + "\n" + apv); err == nil {
		t.Fatal("an ID with a newline was written")
	}
}

// Writing the list drops the lines older than KeepRevoked (design.md 6.4).
func TestRevokeDropsOldLines(t *testing.T) {
	k := newKey(t)
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	k.now = func() time.Time { return now }
	old := "apv_aaaaaaaaaaaaaaaaaaaa"
	if err := k.Revoke(old); err != nil {
		t.Fatal(err)
	}
	now = now.Add(KeepRevoked + time.Hour)
	if err := k.Revoke(apv); err != nil {
		t.Fatal(err)
	}
	if r, _ := k.Revoked(old); r {
		t.Fatal("a line older than 90 days stayed")
	}
	if r, _ := k.Revoked(apv); !r {
		t.Fatal("the new line is not there")
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(k.Path()), RevokedFile))
	if strings.Count(string(b), "\n") != 1 || !strings.HasPrefix(string(b), apv+"\t") {
		t.Fatalf("list = %q", b)
	}
}

// The list is checked as the key is: a link in its place is never read nor written through.
func TestTheRevokedListIsChecked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links are unix's")
	}
	k := newKey(t)
	if err := k.Revoke(apv); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(filepath.Dir(k.Path()), RevokedFile)
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, list); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Revoked(apv); err == nil {
		t.Fatal("a linked list was read")
	}
	if err := k.Revoke(apv); err == nil {
		t.Fatal("a linked list was written")
	}
	if b, _ := os.ReadFile(other); len(b) != 0 {
		t.Fatalf("written through the link: %q", b)
	}
}

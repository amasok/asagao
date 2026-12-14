package approvalkey

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Attacks on the key and the list of the revoked approvals (Issue #246 段 2a, design.md 6.4).

func id(i int) string {
	const alpha = "abcdefghijklmnopqrstuvwxyz234567"
	var b [20]byte
	for j := range b {
		b[j] = alpha[(i+j*7)%len(alpha)]
	}
	b[0] = alpha[i%32]
	b[1] = alpha[(i/32)%32]
	b[2] = alpha[(i/1024)%32]
	return "apv_" + string(b[:])
}

func listPath(k *Key) string { return filepath.Join(filepath.Dir(k.Path()), RevokedFile) }

func skipWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions and links")
	}
}

// Many Revokes at once all land: the lock and the rename never lose a line.
func TestAttackConcurrentRevokeKeepsEveryLine(t *testing.T) {
	k := newKey(t)
	if _, err := k.Sign([]byte("x")); err != nil {
		t.Fatal(err)
	}
	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- New(k.Path()).Revoke(id(i))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("revoke: %v", err)
		}
	}
	for i := 0; i < n; i++ {
		if r, err := k.Revoked(id(i)); err != nil || !r {
			t.Fatalf("line %d lost: %v, %v", i, r, err)
		}
	}
}

// A reader never sees a half-written list or an error while Revoke rewrites it.
func TestAttackRevokedReadDuringRevoke(t *testing.T) {
	k := newKey(t)
	if err := k.Revoke(apv); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	bad := make(chan string, 1)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := New(k.Path())
			for {
				select {
				case <-stop:
					return
				default:
				}
				if ok, err := r.Revoked(apv); err != nil || !ok {
					select {
					case bad <- fmt.Sprintf("revoked = %v, %v", ok, err):
					default:
					}
					return
				}
			}
		}()
	}
	for i := 1; i < 60; i++ {
		if err := k.Revoke(id(i)); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	select {
	case m := <-bad:
		t.Fatal(m)
	default:
	}
}

// Revoke leaves no temporary file behind, and one ID twice is one line.
func TestAttackRevokeIsTidyAndIdempotent(t *testing.T) {
	k := newKey(t)
	for i := 0; i < 3; i++ {
		if err := k.Revoke(apv); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(listPath(k))
	if strings.Count(string(b), apv+"\t") != 1 {
		t.Fatalf("list = %q", b)
	}
	ents, _ := os.ReadDir(filepath.Dir(k.Path()))
	for _, e := range ents {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temporary file left: %s", e.Name())
		}
	}
}

// What is not an approval ID is not written, whatever it carries.
func TestAttackRevokeRefusesBadIDs(t *testing.T) {
	k := newKey(t)
	for _, bad := range []string{
		"", apv + "#0", apv + "#01", apv + "#-1", apv + "#", apv + "#1#2", apv + " ", " " + apv,
		apv + "\r\n", apv + "\t1", strings.ToUpper(apv), apv[:len(apv)-1], apv + "a", "apv_" + strings.Repeat("1", 20),
		apv + "#99999999999999999999", apv + "\x00",
	} {
		if err := k.Revoke(bad); err == nil {
			t.Errorf("Revoke(%q) was written", bad)
		}
	}
	if b, err := os.ReadFile(listPath(k)); err == nil && len(b) != 0 {
		t.Fatalf("list = %q", b)
	}
}

// A line is dropped only once it is older than KeepRevoked: exactly that old stays.
func TestAttackRevokeKeepBoundary(t *testing.T) {
	k := newKey(t)
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	k.now = func() time.Time { return now }
	if err := k.Revoke(id(1)); err != nil {
		t.Fatal(err)
	}
	now = now.Add(KeepRevoked) // exactly
	if err := k.Revoke(id(2)); err != nil {
		t.Fatal(err)
	}
	if r, _ := k.Revoked(id(1)); !r {
		t.Fatal("a line exactly KeepRevoked old was dropped")
	}
	now = now.Add(time.Nanosecond)
	if err := k.Revoke(id(3)); err != nil {
		t.Fatal(err)
	}
	if r, _ := k.Revoked(id(1)); r {
		t.Fatal("a line older than KeepRevoked stayed")
	}
	if r, _ := k.Revoked(id(2)); !r {
		t.Fatal("a newer line was dropped")
	}
}

// Garbage lines in the list never revoke anything and never hide a good one.
func TestAttackRevokedListWithGarbage(t *testing.T) {
	k := newKey(t)
	if err := k.Revoke(apv); err != nil {
		t.Fatal(err)
	}
	recent := fmt.Sprint(time.Now().UnixNano())
	content := "\x00\xff\xfe\n" + strings.Repeat("x", 5000) + "\n\t\n" + id(5) + "\n" + id(6) + "\tnotanumber\n\r\n" +
		apv + "#1\t1\r\n" + id(7) + "\t" + recent + "\n"
	if err := os.WriteFile(listPath(k), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, err := k.Revoked(id(7)); err != nil || !r {
		t.Fatalf("a good line after garbage = %v, %v", r, err)
	}
	for _, g := range []string{id(5), id(6)} {
		if r, _ := k.Revoked(g); r {
			t.Fatalf("a line without a time revoked %s", g)
		}
	}
	// a Revoke rewrites the list: the good lines stay, the garbage goes
	if err := k.Revoke(id(8)); err != nil {
		t.Fatal(err)
	}
	if r, _ := k.Revoked(id(7)); !r {
		t.Fatal("a good line was lost by a rewrite")
	}
}

// A list that is a link, a folder, a FIFO, others-readable, or too large is an error to
// read (nothing is sent) and to write.
func TestAttackRevokedListIsRefused(t *testing.T) {
	skipWindows(t)
	cases := map[string]func(t *testing.T, k *Key){
		"directory": func(t *testing.T, k *Key) {
			if err := os.Mkdir(listPath(k), 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"mode 0644": func(t *testing.T, k *Key) {
			if err := os.WriteFile(listPath(k), []byte(apv+"\t1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(listPath(k), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"mode 0666": func(t *testing.T, k *Key) {
			if err := os.WriteFile(listPath(k), []byte(apv+"\t1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(listPath(k), 0o666); err != nil {
				t.Fatal(err)
			}
		},
		"dangling link": func(t *testing.T, k *Key) {
			if err := os.Symlink(filepath.Join(t.TempDir(), "nowhere"), listPath(k)); err != nil {
				t.Fatal(err)
			}
		},
		"too large": func(t *testing.T, k *Key) {
			line := id(1) + "\t1\n"
			body := strings.Repeat(line, maxRevoked/len(line)+2)
			if err := os.WriteFile(listPath(k), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			k := newKey(t)
			if _, err := k.Sign([]byte("x")); err != nil {
				t.Fatal(err)
			}
			setup(t, k)
			if r, err := k.Revoked(apv); err == nil {
				t.Fatalf("Revoked on a bad list = %v, nil (the caller would send)", r)
			}
			if err := k.Revoke(apv); err == nil {
				t.Fatal("Revoke wrote over a bad list")
			}
		})
	}
}

// A lock file that is a link is not followed (a write through it would be someone else's).
func TestAttackLockFileLink(t *testing.T) {
	skipWindows(t)
	k := newKey(t)
	if _, err := k.Sign([]byte("x")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(other, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(filepath.Dir(k.Path()), "."+RevokedFile+".lock")
	if err := os.Symlink(other, lock); err != nil {
		t.Fatal(err)
	}
	if err := k.Revoke(apv); err == nil {
		t.Fatal("Revoke went through a linked lock file")
	}
	if b, _ := os.ReadFile(other); string(b) != "keep" {
		t.Fatalf("victim = %q", b)
	}
}

// A key folder others may write, or a key of the wrong size, is refused for Revoked too.
func TestAttackFolderAndKeyShapes(t *testing.T) {
	skipWindows(t)
	t.Run("folder 0777", func(t *testing.T) {
		k := newKey(t)
		if err := k.Revoke(apv); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Dir(k.Path()), 0o777); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Revoked(apv); err == nil {
			t.Fatal("Revoked in a folder others may write")
		}
		if err := k.Revoke(id(2)); err == nil {
			t.Fatal("Revoke in a folder others may write")
		}
		if _, err := k.Verify([]byte("x"), strings.Repeat("0", 64)); err == nil {
			t.Fatal("Verify in a folder others may write")
		}
	})
	for name, size := range map[string]int{"empty": 0, "31 bytes": 31, "33 bytes": 33, "4 KiB": 4096} {
		t.Run("key "+name, func(t *testing.T) {
			k := newKey(t)
			if err := os.MkdirAll(filepath.Dir(k.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(k.Path(), make([]byte, size), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := k.Sign([]byte("x")); err == nil {
				t.Fatal("signed with a key of the wrong size")
			}
			if ok, err := k.Verify([]byte("x"), strings.Repeat("0", 64)); ok || err == nil {
				t.Fatalf("verify = %v, %v", ok, err)
			}
			if err := k.Revoke(apv); err == nil {
				t.Fatal("Revoke with a bad key")
			}
		})
	}
}

// A key replaced after signing makes the old signatures invalid.
func TestAttackKeyReplacedInvalidatesSignatures(t *testing.T) {
	k := newKey(t)
	sig, err := k.Sign([]byte("msg"))
	if err != nil {
		t.Fatal(err)
	}
	other := make([]byte, Size)
	other[0] = 1
	if err := os.WriteFile(k.Path(), other, 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := k.Verify([]byte("msg"), sig); ok || err != nil {
		t.Fatalf("verify with another key = %v, %v", ok, err)
	}
}

// Signatures that are not one: no panic, never valid. A signature is of this message only.
func TestAttackVerifyOddSignatures(t *testing.T) {
	k := newKey(t)
	sig, err := k.Sign([]byte("msg"))
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := k.Verify([]byte("msg"), sig); !ok {
		t.Fatal("own signature invalid")
	}
	h := sha256.Sum256([]byte("msg"))
	for _, bad := range []string{"", "0", sig[:63], sig + "0", sig + "00", " " + sig, sig + "\n", strings.Repeat("z", 64),
		strings.Repeat("0", 64), hex.EncodeToString(h[:]), "0x" + sig[2:]} {
		if ok, err := k.Verify([]byte("msg"), bad); ok || err != nil {
			t.Errorf("Verify(%q) = %v, %v", bad, ok, err)
		}
	}
	for _, other := range []string{"msg ", "msg\x00", "Msg", ""} {
		if ok, _ := k.Verify([]byte(other), sig); ok {
			t.Errorf("signature valid for %q", other)
		}
	}
}

// Several processes making the key at once end with one key that all of them use.
func TestAttackConcurrentKeyCreation(t *testing.T) {
	k := newKey(t)
	const n = 16
	sigs := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sigs[i], errs[i] = New(k.Path()).Sign([]byte("m"))
		}()
	}
	wg.Wait()
	for i := range sigs {
		if errs[i] != nil {
			t.Fatalf("sign %d: %v", i, errs[i])
		}
		if sigs[i] != sigs[0] {
			t.Fatalf("two keys were made: %s != %s", sigs[i], sigs[0])
		}
	}
	ents, _ := os.ReadDir(filepath.Dir(k.Path()))
	for _, e := range ents {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temporary file left: %s", e.Name())
		}
	}
}

// A key that is a link is refused, even to a good key file, and a link in the folder's
// place too.
func TestAttackKeyLinks(t *testing.T) {
	skipWindows(t)
	k := newKey(t)
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(t.TempDir(), "real.key")
	b, _ := os.ReadFile(k.Path())
	if err := os.WriteFile(real, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(k.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, k.Path()); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Sign([]byte("m")); err == nil {
		t.Fatal("signed with a linked key")
	}
	// the folder as a link
	k2 := newKey(t)
	if _, err := k2.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(k2.Path())
	moved := dir + ".real"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := k2.Revoked(apv); err == nil {
		t.Fatal("Revoked through a linked folder")
	}
}

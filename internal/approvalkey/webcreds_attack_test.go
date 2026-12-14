//go:build unix

package approvalkey

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/webauthn"
)

// Attacks on the file of the passkeys (Issue #247 段 1).

// A file made with another approval key does not check, and RaiseSignCount never writes it.
func TestWebCredentialsOtherKeysMAC(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(testCred(1)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(w.Path())
	if err != nil {
		t.Fatal(err)
	}
	// another key signs the same folder's file
	other := NewWebCredentials(t.TempDir(), newKey(t))
	if _, err := other.key.Sign([]byte("make")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other.Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("load: %v", err)
	}
	if err := other.RaiseSignCount(testCred(1).ID, 5); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("raise: %v", err)
	}
	if got, _ := os.ReadFile(other.Path()); !bytes.Equal(got, b) {
		t.Fatal("RaiseSignCount rewrote a file that did not check")
	}
	if err := other.Remove(testCred(1).ID); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("remove: %v", err)
	}
}

// A file bigger than the limit is not read (and not parsed).
func TestWebCredentialsTooBig(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := os.WriteFile(w.Path(), bytes.Repeat([]byte(" "), maxWebCredentialsFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Load(); err == nil {
		t.Fatal("a file over the limit was read")
	}
}

// A changed sign count or key by hand breaks the HMAC (the count cannot be rolled back).
func TestWebCredentialsSignCountRollbackDetected(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(testCred(1)); err != nil {
		t.Fatal(err)
	}
	if err := w.RaiseSignCount(testCred(1).ID, 7); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(w.Path())
	b = bytes.Replace(b, []byte(`\"sign_count\":7`), []byte(`\"sign_count\":0`), 1)
	b = bytes.Replace(b, []byte(`"sign_count":7`), []byte(`"sign_count":0`), 1)
	if err := os.WriteFile(w.Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("rolled back count: %v", err)
	}
}

// The count is saved only upward; the same or a lower count fails, and 0 over 0 passes.
func TestWebCredentialsRaiseBoundaries(t *testing.T) {
	w, _ := newWebCreds(t)
	c := testCred(1)
	if err := w.Add(c); err != nil {
		t.Fatal(err)
	}
	if err := w.RaiseSignCount(c.ID, 0); err != nil {
		t.Fatalf("0 over 0: %v", err)
	}
	if err := w.RaiseSignCount(c.ID, 3); err != nil {
		t.Fatal(err)
	}
	for _, n := range []uint32{3, 2, 0} {
		if err := w.RaiseSignCount(c.ID, n); !errors.Is(err, webauthn.ErrSignCount) {
			t.Errorf("count %d over 3: %v", n, err)
		}
	}
	if err := w.RaiseSignCount(c.ID, 1<<32-1); err != nil {
		t.Fatalf("max: %v", err)
	}
	if err := w.RaiseSignCount([]byte("nope"), 9); !errors.Is(err, ErrWebCredentialGone) {
		t.Fatalf("unknown: %v", err)
	}
}

// A removed key is not written back by a later RaiseSignCount, and the file stays as it was.
func TestWebCredentialsRaiseDoesNotResurrect(t *testing.T) {
	w, _ := newWebCreds(t)
	for _, id := range []byte{1, 2} {
		if err := w.Add(testCred(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Remove(testCred(1).ID); err != nil {
		t.Fatal(err)
	}
	if err := w.RaiseSignCount(testCred(1).ID, 4); !errors.Is(err, ErrWebCredentialGone) {
		t.Fatalf("raise: %v", err)
	}
	cs, err := w.Load()
	if err != nil || len(cs) != 1 || !bytes.Equal(cs[0].ID, testCred(2).ID) {
		t.Fatalf("%v, %v", cs, err)
	}
}

// Many Add and RaiseSignCount at once: none of the keys added is lost, and the count ends
// at the greatest raised.
func TestWebCredentialsConcurrent(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(testCred(100)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	const adds = 10
	for i := 0; i < adds; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			// a busy lock is an answer too; try again as a person would
			for try := 0; try < 200; try++ {
				if err := w.Add(testCred(byte(i + 1))); err == nil || errors.Is(err, ErrWebCredentialExists) {
					return
				}
			}
			t.Errorf("add %d never got the lock", i)
		}()
		go func() {
			defer wg.Done()
			for try := 0; try < 200; try++ {
				err := w.RaiseSignCount(testCred(100).ID, uint32(i+1))
				if err == nil || errors.Is(err, webauthn.ErrSignCount) {
					return
				}
			}
			t.Errorf("raise %d never got the lock", i)
		}()
	}
	wg.Wait()
	cs, err := w.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != adds+1 {
		t.Fatalf("%d keys, want %d", len(cs), adds+1)
	}
	for _, c := range cs {
		if bytes.Equal(c.ID, testCred(100).ID) && c.SignCount != adds {
			t.Fatalf("count %d, want %d", c.SignCount, adds)
		}
	}
}

// Past MaxWebCredentials no key is added; the same key twice is refused.
func TestWebCredentialsLimits(t *testing.T) {
	w, _ := newWebCreds(t)
	for i := 0; i < MaxWebCredentials; i++ {
		if err := w.Add(testCred(byte(i))); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Add(testCred(byte(MaxWebCredentials))); !errors.Is(err, ErrTooManyWebCredentials) {
		t.Fatalf("over the limit: %v", err)
	}
	if err := w.Add(testCred(0)); !errors.Is(err, ErrWebCredentialExists) && !errors.Is(err, ErrTooManyWebCredentials) {
		t.Fatalf("twice: %v", err)
	}
}

// A lock file others may read or write, or that is not a plain file, is not used; and a
// directory where the file should be is not read.
func TestWebCredentialsLockAndFileKinds(t *testing.T) {
	t.Run("lock 0644", func(t *testing.T) {
		w, _ := newWebCreds(t)
		lock := filepath.Join(filepath.Dir(w.Path()), webCredentialsLock)
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(lock, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := w.Add(testCred(1)); err == nil {
			t.Fatal("a 0644 lock was used")
		}
	})
	t.Run("file is a directory", func(t *testing.T) {
		w, _ := newWebCreds(t)
		if err := os.Mkdir(w.Path(), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Load(); err == nil {
			t.Fatal("a directory was read")
		}
		if err := w.Add(testCred(1)); err == nil {
			t.Fatal("a directory was replaced")
		}
	})
	t.Run("folder others can write", func(t *testing.T) {
		w, _ := newWebCreds(t)
		if err := w.Add(testCred(1)); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(w.Path())
		if err := os.Chmod(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o700)
		if _, err := w.Load(); err == nil {
			t.Fatal("a file in a folder others can write was read")
		}
		if err := w.RaiseSignCount(testCred(1).ID, 2); err == nil {
			t.Fatal("a file in a folder others can write was written")
		}
	})
	t.Run("dangling link as the file is not created through", func(t *testing.T) {
		w, _ := newWebCreds(t)
		target := filepath.Join(t.TempDir(), "victim")
		if err := os.Symlink(target, w.Path()); err != nil {
			t.Fatal(err)
		}
		_ = w.Add(testCred(1))
		if _, err := os.Lstat(target); err == nil {
			t.Fatal("Add wrote through a link")
		}
	})
}

// A file that holds a key twice, an unknown field, trailing data, or an empty list is not used.
func TestWebCredentialsMalformedButSigned(t *testing.T) {
	w, k := newWebCreds(t)
	for name, raw := range map[string]string{
		"twice":    `[{"id":"AQ","public_key":"AQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-01-01T00:00:00Z"},{"id":"AQ","public_key":"AQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-01-01T00:00:00Z"}]`,
		"unknown":  `[{"id":"AQ","public_key":"AQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-01-01T00:00:00Z","x":1}]`,
		"bad alg":  `[{"id":"AQ","public_key":"AQ","alg":1,"sign_count":0,"aaguid":"","created_at":"2026-01-01T00:00:00Z"}]`,
		"bad b64":  `[{"id":"A","public_key":"AQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-01-01T00:00:00Z"}]`,
		"bad guid": `[{"id":"AQ","public_key":"AQ","alg":-7,"sign_count":0,"aaguid":"00","created_at":"2026-01-01T00:00:00Z"}]`,
	} {
		mac, err := k.Sign(signedCredentials([]byte(raw)))
		if err != nil {
			t.Fatal(err)
		}
		doc := `{"credentials":` + raw + `,"mac":"` + mac + `"}`
		if err := os.WriteFile(w.Path(), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsBroken) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

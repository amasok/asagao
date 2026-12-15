//go:build unix

package approvalkey

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/webauthn"
)

// The file of the passkeys (Issue #247, design.md 3.2): checked like the approval key,
// signed with it, changed under its lock.

func newWebCreds(t *testing.T) (*WebCredentials, *Key) {
	t.Helper()
	k := newKey(t)
	if _, err := k.Sign([]byte("make")); err != nil { // the TUI makes the key before registering
		t.Fatal(err)
	}
	return NewWebCredentials(filepath.Dir(k.Path()), k), k
}

func testCred(id byte) webauthn.Credential {
	// a P-256 SPKI's shape is not checked here (the registration checked it)
	return webauthn.Credential{ID: []byte{id, 1, 2, 3}, PublicKey: []byte("spki"), Alg: webauthn.AlgES256, AAGUID: bytes.Repeat([]byte{7}, 16)}
}

func TestWebCredentialsAddLoadRemove(t *testing.T) {
	w, _ := newWebCreds(t)
	if cs, err := w.Load(); err != nil || len(cs) != 0 {
		t.Fatalf("no file: %v, %v", cs, err)
	}
	if err := w.Add(testCred(1)); err != nil {
		t.Fatal(err)
	}
	if err := w.Add(testCred(2)); err != nil {
		t.Fatal(err)
	}
	if err := w.Add(testCred(1)); !errors.Is(err, ErrWebCredentialExists) {
		t.Fatalf("twice: %v", err)
	}
	cs, err := w.Load()
	if err != nil || len(cs) != 2 || !bytes.Equal(cs[0].ID, testCred(1).ID) || cs[0].CreatedAt.IsZero() {
		t.Fatalf("load = %+v, %v", cs, err)
	}
	fi, err := os.Stat(w.Path())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file = %v, %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(w.Path()), webCredentialsLock)); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if err := w.Remove(testCred(1).ID); err != nil {
		t.Fatal(err)
	}
	if cs, err := w.Load(); err != nil || len(cs) != 1 || !bytes.Equal(cs[0].ID, testCred(2).ID) {
		t.Fatalf("after remove = %+v, %v", cs, err)
	}
}

func TestWebCredentialsSignCount(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(testCred(1)); err != nil {
		t.Fatal(err)
	}
	id := testCred(1).ID
	if err := w.RaiseSignCount(id, 0); err != nil { // both 0 (Apple's passkeys)
		t.Fatal(err)
	}
	if err := w.RaiseSignCount(id, 5); err != nil {
		t.Fatal(err)
	}
	for _, n := range []uint32{5, 4, 0} {
		if err := w.RaiseSignCount(id, n); !errors.Is(err, webauthn.ErrSignCount) {
			t.Fatalf("count %d: %v", n, err)
		}
	}
	if cs, _ := w.Load(); cs[0].SignCount != 5 {
		t.Fatalf("count = %d", cs[0].SignCount)
	}
	// a key removed (in the TUI) is not written back by a sign count
	if err := w.Remove(id); err != nil {
		t.Fatal(err)
	}
	if err := w.RaiseSignCount(id, 9); !errors.Is(err, ErrWebCredentialGone) {
		t.Fatalf("removed: %v", err)
	}
	if cs, err := w.Load(); err != nil || len(cs) != 0 {
		t.Fatalf("written back: %+v, %v", cs, err)
	}
}

// A file changed by something without the approval key, or signed by another key, is
// not used; Add sets it aside and starts again.
func TestWebCredentialsHMAC(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(testCred(1)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(w.Path())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	// another key added by hand, with the old HMAC
	raw := strings.Replace(string(doc["credentials"]), `"sign_count":0`, `"sign_count":0},{"id":"AQID","public_key":"c3BraQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-14T00:00:00Z"`, 1)
	doc["credentials"] = json.RawMessage(raw)
	nb, _ := json.Marshal(doc)
	if err := os.WriteFile(w.Path(), nb, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("changed: %v", err)
	}
	if err := w.RaiseSignCount(testCred(1).ID, 3); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("raise on a changed file: %v", err)
	}
	// a file signed with another approval key
	other := newKey(t)
	w2 := NewWebCredentials(filepath.Dir(other.Path()), other)
	if err := w2.Add(testCred(2)); err != nil {
		t.Fatal(err)
	}
	ob, _ := os.ReadFile(w2.Path())
	if err := os.WriteFile(w.Path(), ob, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Fatalf("another key's file: %v", err)
	}
	// the purpose keeps an approval's signature from being one of the file's
	if string(signedCredentials([]byte("[]"))[:len("asagao-web-credentials/v1")]) != "asagao-web-credentials/v1" {
		t.Fatal("purpose")
	}
	// Add (the user's y) sets the file aside and starts again
	if err := w.Add(testCred(3)); err != nil {
		t.Fatal(err)
	}
	if cs, err := w.Load(); err != nil || len(cs) != 1 || !bytes.Equal(cs[0].ID, testCred(3).ID) {
		t.Fatalf("after reset = %+v, %v", cs, err)
	}
	bad, _ := filepath.Glob(w.Path() + ".bad-*")
	if len(bad) != 1 {
		t.Fatalf("set aside: %v", bad)
	}
}

// The file's place: a link, a file others may read, another user's, are not used.
func TestWebCredentialsPlace(t *testing.T) {
	t.Run("link", func(t *testing.T) {
		w, _ := newWebCreds(t)
		if err := w.Add(testCred(1)); err != nil {
			t.Fatal(err)
		}
		real := w.Path() + ".real"
		if err := os.Rename(w.Path(), real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, w.Path()); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Load(); err == nil {
			t.Fatal("a link was read")
		}
		if err := w.RaiseSignCount(testCred(1).ID, 2); err == nil {
			t.Fatal("a link was written")
		}
	})
	t.Run("0644", func(t *testing.T) {
		w, _ := newWebCreds(t)
		if err := w.Add(testCred(1)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(w.Path(), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Load(); err == nil {
			t.Fatal("a 0644 file was read")
		}
		if err := w.Add(testCred(2)); err == nil {
			t.Fatal("a 0644 file was replaced")
		}
	})
	t.Run("another user's", func(t *testing.T) {
		w, _ := newWebCreds(t)
		if err := w.Add(testCred(1)); err != nil {
			t.Fatal(err)
		}
		w.file.uid = os.Getuid() + 1 // pretend the files are another user's
		if _, err := w.Load(); err == nil {
			t.Fatal("another user's file was read")
		}
		if err := w.Remove(testCred(1).ID); err == nil {
			t.Fatal("another user's file was written")
		}
	})
	t.Run("folder link", func(t *testing.T) {
		w, k := newWebCreds(t)
		if err := w.Add(testCred(1)); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "asagao-link")
		if err := os.Symlink(filepath.Dir(k.Path()), link); err != nil {
			t.Fatal(err)
		}
		wl := NewWebCredentials(link, k)
		if _, err := wl.Load(); err == nil {
			t.Fatal("a folder link was read")
		}
	})
	t.Run("lock link", func(t *testing.T) {
		w, _ := newWebCreds(t)
		lock := filepath.Join(filepath.Dir(w.Path()), webCredentialsLock)
		if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), lock); err != nil {
			t.Fatal(err)
		}
		if err := w.Add(testCred(1)); err == nil {
			t.Fatal("the lock was opened through a link")
		}
	})
}

// A broken file is not used; a bad key is not added.
func TestWebCredentialsBroken(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(webauthn.Credential{ID: []byte{1}, PublicKey: []byte("k"), Alg: 1}); err == nil {
		t.Fatal("an unknown alg was added")
	}
	if err := os.WriteFile(w.Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsBroken) {
		t.Fatalf("broken: %v", err)
	}
}

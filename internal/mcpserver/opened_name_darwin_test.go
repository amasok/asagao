package mcpserver

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// #126: the window of a rename over the name, made on purpose. Open opens the name while it
// is a hard link to the secret; the name is then replaced by a plain file (the secret back
// to one link), and the lookup of the name answers with the replaced file, the secret with
// its one link, as macOS can while the rename is in flight. The open file's own name is the
// secret's, so Open must refuse it.
func TestUploadOpenRefusesStaleLookupOfReplacedHardLink(t *testing.T) {
	allowed := mustEval(t.TempDir())
	secret := filepath.Join(allowed, ".hidden-secret")
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	target := filepath.Join(allowed, "n.txt")
	must(t, os.Link(secret, target))
	expectStaleLookupRefused(t, UploadPolicy{Allowed: []string{allowed}}, secret, target)
}

// The secret has the same name as the path, in another folder (~/.ssh/n.txt linked as
// allowed/n.txt): its own name matches, its folder does not.
func TestUploadOpenRefusesStaleLookupOfSameNameElsewhere(t *testing.T) {
	root := mustEval(t.TempDir())
	allowed, secrets := filepath.Join(root, "allowed"), filepath.Join(root, "secrets")
	must(t, os.MkdirAll(allowed, 0o700))
	must(t, os.MkdirAll(secrets, 0o700))
	secret := filepath.Join(secrets, "n.txt")
	must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
	target := filepath.Join(allowed, "n.txt")
	must(t, os.Link(secret, target))
	expectStaleLookupRefused(t, UploadPolicy{Allowed: []string{allowed}}, secret, target)
}

func expectStaleLookupRefused(t *testing.T, p UploadPolicy, secret, target string) {
	t.Helper()
	origStat, origLstat := statOpened, lstatChecked
	t.Cleanup(func() { statOpened, lstatChecked = origStat, origLstat })
	statOpened = func(f *os.File) (os.FileInfo, error) {
		public := filepath.Join(filepath.Dir(target), "r.tmp")
		must(t, os.WriteFile(public, []byte("public"), 0o600))
		must(t, os.Rename(public, target)) // the secret has one link now
		return f.Stat()
	}
	lstatChecked = func(path string) (os.FileInfo, error) {
		if path != target {
			t.Errorf("Lstat(%s), want %s", path, target)
		}
		return os.Lstat(secret) // the lookup still finds the replaced file
	}
	f, err := p.Open(target)
	if err == nil {
		b, _ := io.ReadAll(f)
		f.Close()
		t.Fatalf("Open returned the file (%q), want refused", b)
	}
	if err != errUploadChanged {
		t.Fatalf("Open = %v, want %v", err, errUploadChanged)
	}
}

// The name and folder of the open file are checked without breaking ordinary uploads: a
// path spelled in another case or Unicode normalization than the stored name (APFS
// answers with the stored one) opens the file.
func TestUploadOpenOtherSpellingOfName(t *testing.T) {
	allowed := mustEval(t.TempDir())
	p := UploadPolicy{Allowed: []string{allowed}}
	stored := map[string]string{
		"a.txt":  "A.TXT",
		"が.txt": "が.txt", // stored NFD (か + ゛), asked NFC (が)
		"が.md":   "が.md",
	}
	for name, asked := range stored {
		must(t, os.WriteFile(filepath.Join(allowed, name), []byte("public"), 0o600))
		if _, err := os.Lstat(filepath.Join(allowed, asked)); err != nil {
			t.Logf("this volume tells %q from %q; skipped", asked, name)
			continue
		}
		f, err := p.Open(filepath.Join(allowed, asked))
		if err != nil {
			t.Fatalf("Open(%q) of the stored %q = %v, want opened", asked, name, err)
		}
		f.Close()
	}
	f, err := p.Open(filepath.Join(allowed, "a.txt"))
	if err != nil {
		t.Fatalf("Open of a plain file = %v", err)
	}
	f.Close()
}

func TestOpenedAttrsOfFile(t *testing.T) {
	dir := mustEval(t.TempDir())
	path := filepath.Join(dir, "a.txt")
	must(t, os.WriteFile(path, []byte("x"), 0o600))
	must(t, os.Link(path, filepath.Join(dir, "b.txt")))
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, err := openedAttrs(f)
	if err != nil {
		t.Fatal(err)
	}
	var st unix.Stat_t
	must(t, unix.Lstat(dir, &st))
	if a.name != "a.txt" || a.parent != st.Ino || a.links != 2 {
		t.Fatalf("openedAttrs = %+v, want a.txt in %d with 2 links", a, st.Ino)
	}
}

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"n.txt", "n.txt", true},
		{"N.TXT", "n.txt", true},
		{"が.txt", "が.txt", true},
		{"Ä.txt", "ä.txt", true},
		{".hidden-secret", "n.txt", false},
		{"id_ed25519", "id_ed25519.txt", false},
		{".n.txt", "n.txt", false},
	} {
		if got := sameName(c.a, c.b); got != c.want {
			t.Errorf("sameName(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// A reply that is short, lacks an attribute, or points its name outside itself is not
// trusted.
func TestParseOpenedAttrsRefusesBadReplies(t *testing.T) {
	good := func() []byte {
		b := make([]byte, 64)
		le := binary.LittleEndian
		name := "n.txt\x00"
		le.PutUint32(b[attrReturnedCommon:], unix.ATTR_CMN_RETURNED_ATTRS|unix.ATTR_CMN_NAME|unix.ATTR_CMN_PARENTID)
		le.PutUint32(b[attrReturnedFile:], unix.ATTR_FILE_LINKCOUNT)
		le.PutUint32(b[attrName:], uint32(attrFixed-attrName))
		le.PutUint32(b[attrName+4:], uint32(len(name)))
		le.PutUint64(b[attrParent:], 7)
		le.PutUint32(b[attrLinks:], 1)
		copy(b[attrFixed:], name)
		le.PutUint32(b, uint32(attrFixed+len(name)))
		return b
	}
	a, err := parseOpenedAttrs(good())
	if err != nil || a != (openedAttr{name: "n.txt", parent: 7, links: 1}) {
		t.Fatalf("parseOpenedAttrs(good) = %+v, %v", a, err)
	}
	le := binary.LittleEndian
	for name, spoil := range map[string]func([]byte) []byte{
		"short":            func(b []byte) []byte { return b[:attrFixed-1] },
		"length too big":   func(b []byte) []byte { le.PutUint32(b, uint32(len(b)+1)); return b },
		"length too small": func(b []byte) []byte { le.PutUint32(b, attrFixed-1); return b },
		"no name":          func(b []byte) []byte { le.PutUint32(b[attrReturnedCommon:], unix.ATTR_CMN_PARENTID); return b },
		"no parent":        func(b []byte) []byte { le.PutUint32(b[attrReturnedCommon:], unix.ATTR_CMN_NAME); return b },
		"no link count":    func(b []byte) []byte { le.PutUint32(b[attrReturnedFile:], 0); return b },
		"name before":      func(b []byte) []byte { le.PutUint32(b[attrName:], uint32(0xffffffff)); return b },
		"name past end":    func(b []byte) []byte { le.PutUint32(b[attrName+4:], 64); return b },
		"name not ended":   func(b []byte) []byte { b[attrFixed+5] = 'x'; return b },
		"empty name":       func(b []byte) []byte { le.PutUint32(b[attrName+4:], 1); return b },
	} {
		if a, err := parseOpenedAttrs(spoil(good())); err == nil {
			t.Errorf("%s: parseOpenedAttrs = %+v, want refused", name, a)
		} else if !strings.Contains(err.Error(), "did not tell") {
			t.Errorf("%s: parseOpenedAttrs = %v", name, err)
		}
	}
}

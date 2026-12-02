package mcpserver

import (
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func openOK(t *testing.T, allowed, path string) {
	t.Helper()
	f, err := UploadPolicy{Allowed: []string{allowed}}.Open(path)
	if err != nil {
		t.Fatalf("Open(%q) = %v, want opened", path, err)
	}
	f.Close()
}

func writeFile(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	must(t, os.WriteFile(p, []byte("x"), 0o600))
	return p
}

// Ordinary uploads that the name check must not break: long multi-byte names, dot files,
// names with spaces, a decomposed accent.
func TestUploadOpenAttackOrdinaryNames(t *testing.T) {
	allowed := mustEval(t.TempDir())
	names := []string{
		"plain.txt",
		strings.Repeat("あ", 85) + "", // 255 bytes
		strings.Repeat("a", 255),
		"日本語 ファイル (1).txt",
		"Ünï.txt",
		"é.txt",
	}
	for _, n := range names {
		p := filepath.Join(allowed, n)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Logf("cannot create %q: %v", n, err)
			continue
		}
		openOK(t, allowed, p)
	}
	// the other normalization / case of a stored name (APFS answers with the stored one)
	must(t, os.WriteFile(filepath.Join(allowed, "ぱ.txt"), []byte("x"), 0o600))
	for _, asked := range []string{"ぱ.txt", "ぱ.txt", "ぱ.TXT", "PLAIN.TXT"} {
		if _, err := os.Lstat(filepath.Join(allowed, asked)); err == nil {
			openOK(t, allowed, filepath.Join(allowed, asked))
		}
	}
}

// A deep tree, and a folder asked in another case than stored: opened or refused cleanly.
func TestUploadOpenAttackFolderSpellingAndDepth(t *testing.T) {
	allowed := mustEval(t.TempDir())
	dir := allowed
	for i := 0; i < 40; i++ {
		dir = filepath.Join(dir, "d")
	}
	must(t, os.MkdirAll(dir, 0o700))
	openOK(t, allowed, writeFile(t, dir, "f.txt"))

	must(t, os.MkdirAll(filepath.Join(allowed, "Sub"), 0o700))
	writeFile(t, filepath.Join(allowed, "Sub"), "f.txt")
	if _, err := os.Lstat(filepath.Join(allowed, "SUB")); err == nil {
		f, err := UploadPolicy{Allowed: []string{allowed}}.Open(filepath.Join(allowed, "SUB", "f.txt"))
		if err == nil {
			f.Close()
		} else {
			t.Logf("case-different folder refused: %v", err)
		}
	}
}

// A file whose folder is a mount root: the folder's inode from Lstat of the path must
// equal the parent id the file reports. /System/Volumes/Data and /dev are mount roots.
func TestUploadOpenAttackMountRootParent(t *testing.T) {
	for _, root := range []string{"/System/Volumes/Data", "/System/Volumes/VM", "/private/var/vm"} {
		var st unix.Stat_t
		if unix.Lstat(root, &st) != nil {
			continue
		}
		ents, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range ents {
			p := filepath.Join(root, e.Name())
			if e.IsDir() || !e.Type().IsRegular() {
				continue
			}
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			a, err := openedAttrs(f)
			f.Close()
			if err != nil {
				t.Errorf("openedAttrs(%s) = %v", p, err)
				continue
			}
			var dst unix.Stat_t
			must(t, unix.Lstat(root, &dst))
			if a.parent != dst.Ino {
				t.Logf("%s: parent id %d differs from Lstat(%s).Ino %d (mount boundary)", p, a.parent, root, dst.Ino)
				t.Fail()
			}
			break
		}
	}
}

// Stale lookup variants: the open file is the secret, and the path names another folder's
// or another spelling's file.
func TestUploadOpenAttackStaleLookupVariants(t *testing.T) {
	cases := map[string]struct{ secretDir, secretName, dir, name string }{
		"other folder, same name":      {"x", "n.txt", "y", "n.txt"},
		"other folder, case-diff name": {"x", "N.TXT", "y", "n.txt"},
		"other folder, case-diff dir":  {"Sec", "n.txt", "sec2", "n.txt"},
		"same folder, other name":      {"x", ".hidden", "x", "n.txt"},
		"same folder, prefix name":     {"x", "n.tx", "x", "n.txt"},
		"same folder, suffix name":     {"x", "xn.txt", "x", "n.txt"},
		"same folder, accented name":   {"x", "ń.txt", "x", "n.txt"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := mustEval(t.TempDir())
			sd, d := filepath.Join(root, c.secretDir), filepath.Join(root, c.dir)
			must(t, os.MkdirAll(sd, 0o700))
			must(t, os.MkdirAll(d, 0o700))
			secret := filepath.Join(sd, c.secretName)
			must(t, os.WriteFile(secret, []byte("SECRET"), 0o600))
			target := filepath.Join(d, c.name)
			if err := os.Link(secret, target); err != nil {
				t.Skip(err)
			}
			expectStaleLookupRefused(t, UploadPolicy{Allowed: []string{root}}, secret, target)
		})
	}
}

// The parser never reads outside the reply, whatever it holds.
func TestParseOpenedAttrsAttackNeverPanics(t *testing.T) {
	le := binary.LittleEndian
	rng := rand.New(rand.NewSource(126))
	for i := 0; i < 200000; i++ {
		b := make([]byte, rng.Intn(120))
		rng.Read(b)
		if len(b) >= attrFixed && i%2 == 0 {
			le.PutUint32(b[attrReturnedCommon:], unix.ATTR_CMN_NAME|unix.ATTR_CMN_PARENTID)
			le.PutUint32(b[attrReturnedFile:], unix.ATTR_FILE_LINKCOUNT)
			le.PutUint32(b, uint32(rng.Intn(len(b)+8)))
			switch rng.Intn(4) {
			case 0:
				le.PutUint32(b[attrName:], 0x7fffffff)
			case 1:
				le.PutUint32(b[attrName:], 0x80000000)
			case 2:
				le.PutUint32(b[attrName+4:], 0xffffffff)
			}
		}
		parseOpenedAttrs(b) // must not panic
	}
	b := make([]byte, 64)
	le.PutUint32(b[attrReturnedCommon:], unix.ATTR_CMN_NAME|unix.ATTR_CMN_PARENTID)
	le.PutUint32(b[attrReturnedFile:], unix.ATTR_FILE_LINKCOUNT)
	le.PutUint32(b[attrName:], attrFixed-attrName)
	le.PutUint32(b[attrName+4:], 3)
	copy(b[attrFixed:], "ab\x00")
	le.PutUint32(b, attrFixed+3)
	if a, err := parseOpenedAttrs(b); err != nil || a.name != "ab" {
		t.Fatalf("exact end: %+v %v", a, err)
	}
	le.PutUint32(b, attrFixed+2) // the NUL lies beyond the declared length
	if a, err := parseOpenedAttrs(b); err == nil {
		t.Fatalf("NUL past length accepted: %+v", a)
	}
}

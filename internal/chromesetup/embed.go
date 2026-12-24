package chromesetup

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"sync"
)

// (_locales is named: a folder's files that start with _ are left out otherwise, as are
// those that start with a dot, which are not to be shipped.)
//
//go:embed extension extension/_locales
var embedded embed.FS

// buildFile is the extension's file that has the hash of the others. Install writes it; the
// repository's says "dev".
const buildFile = "build.js"

// formerFiles are the files an earlier asagao wrote and this one has no more, by their
// paths in the extension's folder: a file taken out of extension/ is added here, so that
// Install and Uninstall remove it.
var formerFiles = []string{}

// Extension is the extension's files, as they are in the repository.
func Extension() fs.FS {
	f, err := fs.Sub(embedded, "extension")
	if err != nil {
		panic(err) // (the name is a constant)
	}
	return f
}

// bundle is the extension's files in this asagao.
type bundle struct {
	names []string // sorted, slash-separated; without buildFile
	files map[string][]byte
	dirs  []string // the folders they are in, the outer ones first; without "."
	hash  string
}

var theBundle = sync.OnceValue(func() bundle {
	b := bundle{files: map[string][]byte{}}
	h := sha256.New()
	err := fs.WalkDir(Extension(), ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || name == "." || name == buildFile:
			return err
		case d.IsDir():
			b.dirs = append(b.dirs, name)
			return nil
		}
		data, err := fs.ReadFile(Extension(), name)
		if err != nil {
			return err
		}
		b.names, b.files[name] = append(b.names, name), data
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		panic(err) // (they are in the binary)
	}
	b.hash = hex.EncodeToString(h.Sum(nil))
	return b
})

// Hash tells the extension's files of this asagao from another's.
func Hash() string { return theBundle().hash }

// buildJS is what Install writes as buildFile.
func buildJS(hash string) []byte {
	return fmt.Appendf(nil, "// Written by \"asagao chrome install\": the hash of the extension's files.\nexport const BUILD = %q;\n", hash)
}

// written are all the files Install may have written, by their paths in the extension's
// folder, and the folders they are in, the inner ones first.
func written() (files, dirs []string) {
	b := theBundle()
	files = append(append(append(files, b.names...), buildFile), formerFiles...)
	seen := map[string]bool{}
	for i := len(b.dirs) - 1; i >= 0; i-- {
		seen[b.dirs[i]] = true
		dirs = append(dirs, b.dirs[i])
	}
	for _, f := range formerFiles {
		for d := path.Dir(f); d != "." && !seen[d]; d = path.Dir(d) {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	return files, dirs
}

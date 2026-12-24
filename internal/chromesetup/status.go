package chromesetup

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// State is how one thing Install wrote is now.
type State string

const (
	OK      State = "ok"
	Missing State = "missing"
	// Wrong: it is there, but not as this Install writes it.
	Wrong State = "wrong"
	// Old: the extension's files are those of another asagao.
	Old State = "old"
	// Unknown: nothing says (the asagao of a script that is not there).
	Unknown State = "unknown"
)

// Item is one thing Status looked at.
type Item struct {
	Path  string `json:"path"`
	State State  `json:"state"`
}

// Report is what Status found.
type Report struct {
	Setting   Item `json:"setting"`
	Script    Item `json:"script"`
	Target    Item `json:"asagao"` // the asagao the script starts
	Extension Item `json:"extension"`
}

// Status looks at what Install wrote for b in dir, and changes nothing.
func Status(b Browser, dir, origin string) (Report, error) {
	var r Report
	file, err := HostFile(b)
	if err != nil {
		return r, err
	}
	r.Setting = Item{file, settingState(file, newSetting(dir, origin))}
	r.Script.Path = filepath.Join(dir, scriptName)
	r.Script.State, r.Target = scriptState(r.Script.Path)
	r.Extension = Item{ExtensionPath(dir), extensionState(ExtensionPath(dir))}
	return r, nil
}

// failed is the State of what could not be read.
func failed(err error) State {
	if errors.Is(err, fs.ErrNotExist) {
		return Missing
	}
	return Wrong
}

func settingState(file string, want setting) State {
	s, err := readSetting(file)
	if err != nil {
		return failed(err)
	}
	if s.Name != want.Name || s.Path != want.Path || s.Type != want.Type || !slices.Equal(s.AllowedOrigins, want.AllowedOrigins) {
		return Wrong
	}
	return OK
}

func scriptState(path string) (State, Item) {
	b, fi, err := readSmall(path)
	if err != nil {
		return failed(err), Item{State: Unknown}
	}
	target, ok := scriptTarget(b)
	if !ok || fi.Mode().Perm() != 0o700 {
		return Wrong, Item{State: Unknown}
	}
	t := Item{target, OK}
	switch fi, err := os.Stat(target); {
	case err != nil:
		t.State = failed(err)
	case !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0:
		t.State = Wrong
	}
	return OK, t
}

func extensionState(dir string) State {
	if fi, err := os.Lstat(dir); err != nil {
		return failed(err)
	} else if !fi.IsDir() {
		return Wrong
	}
	b := theBundle()
	same := func(name string, want []byte) bool {
		p := filepath.Join(dir, filepath.FromSlash(name))
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != int64(len(want)) {
			return false
		}
		got, err := os.ReadFile(p)
		return err == nil && bytes.Equal(got, want)
	}
	if !same(buildFile, buildJS(b.hash)) {
		return Old
	}
	for _, d := range b.dirs { // (Install refuses a link)
		if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(d))); err != nil || !fi.IsDir() {
			return Wrong
		}
	}
	for _, name := range b.names {
		if !same(name, b.files[name]) {
			return Wrong
		}
	}
	return OK
}

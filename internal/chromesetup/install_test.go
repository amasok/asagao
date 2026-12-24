package chromesetup

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/privfile"
)

const origin = "chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/"

// setup is a home folder of its own, <data>/chrome in it, and an asagao to start.
func setup(t *testing.T) (dir, asagao string) {
	t.Helper()
	if _, ok := hostDirs[runtime.GOOS]; !ok {
		t.Skip("asagao chrome is not for this OS")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range scriptEnv {
		t.Setenv(k, "")
	}
	dir = filepath.Join(home, "data", "asagao", "chrome")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir, program(t, filepath.Join(home, "bin", "asagao"))
}

func hostFileOf(t *testing.T, b Browser) string {
	t.Helper()
	f, err := HostFile(b)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// tree is every file under dir, with its mode and what it says.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		var b []byte
		if fi.Mode().IsRegular() {
			if b, err = os.ReadFile(p); err != nil {
				return err
			}
		}
		out[p] = fi.Mode().String() + " " + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func status(t *testing.T, b Browser, dir string) Report {
	t.Helper()
	r, err := Status(b, dir, origin)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHostFile(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_CONFIG_HOME", "/elsewhere")
	for _, tc := range []struct {
		goos string
		b    Browser
		want string
	}{
		{"darwin", Chrome, "/h/Library/Application Support/Google/Chrome/NativeMessagingHosts/io.github.amasok.asagao.json"},
		{"darwin", Chromium, "/h/Library/Application Support/Chromium/NativeMessagingHosts/io.github.amasok.asagao.json"},
		{"darwin", ChromeForTesting, "/h/Library/Application Support/Google/Chrome for Testing/NativeMessagingHosts/io.github.amasok.asagao.json"},
		{"linux", Chrome, "/h/.config/google-chrome/NativeMessagingHosts/io.github.amasok.asagao.json"},
		{"linux", Chromium, "/h/.config/chromium/NativeMessagingHosts/io.github.amasok.asagao.json"},
		{"linux", ChromeForTesting, "/h/.config/google-chrome-for-testing/NativeMessagingHosts/io.github.amasok.asagao.json"},
		{"windows", Chrome, ""},
		{"linux", "edge", ""},
	} {
		if got, err := hostFile(tc.goos, tc.b); got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s %s: %q %v", tc.goos, tc.b, got, err)
		}
	}
	if configHomeMoved("linux") != "/elsewhere" || configHomeMoved("darwin") != "" {
		t.Error("XDG_CONFIG_HOME")
	}
	t.Setenv("XDG_CONFIG_HOME", "/h/.config/")
	if v := configHomeMoved("linux"); v != "" {
		t.Errorf("%q", v)
	}
	for _, s := range []string{"", "Chrome", "edge", "../chrome"} {
		if b, err := ParseBrowser(s); err == nil {
			t.Errorf("%q is %q", s, b)
		}
	}
}

func TestInstall(t *testing.T) {
	dir, asagao := setup(t)
	if err := Install(ChromeForTesting, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	file := hostFileOf(t, ChromeForTesting)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"name": HostName, "description": "asagao, for its Chrome extension", "type": "stdio",
		"path": filepath.Join(dir, "host"), "allowed_origins": []any{origin}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	for p, s := range tree(t, dir) {
		want := "-rw-------"
		switch {
		case s[0] == 'd':
			want = "drwx------"
		case p == filepath.Join(dir, "host"):
			want = "-rwx------"
		}
		if !strings.HasPrefix(s, want+" ") {
			t.Errorf("%s: %.10s, want %s", p, s, want)
		}
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o600 {
		t.Errorf("%v", fi.Mode())
	}
	if js, _ := os.ReadFile(filepath.Join(dir, "extension", "build.js")); !strings.Contains(string(js), `export const BUILD = "`+Hash()+`";`) {
		t.Errorf("%s", js)
	}
	for _, other := range []Browser{Chrome, Chromium} {
		if there(hostFileOf(t, other)) {
			t.Errorf("%s may call it too", other)
		}
	}
	ok := Report{Setting: Item{file, OK}, Script: Item{filepath.Join(dir, "host"), OK}, Target: Item{asagao, OK},
		Extension: Item{filepath.Join(dir, "extension"), OK}}
	before := tree(t, filepath.Dir(filepath.Dir(dir)))
	if r := status(t, ChromeForTesting, dir); r != ok {
		t.Errorf("%+v", r)
	}
	// again: the same
	if err := Install(ChromeForTesting, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	if after := tree(t, filepath.Dir(filepath.Dir(dir))); !reflect.DeepEqual(before, after) {
		t.Error("the second install wrote something else")
	}
}

// The script starts asagao with the origin it is given and the folders of the install,
// whatever letters the paths have, and runs nothing they say.
func TestScriptRuns(t *testing.T) {
	setup(t)
	root := t.TempDir()
	odd := filepath.Join(root, "it's $(touch "+"pwned) `touch pwned` \"a\\ b\"; touch pwned #日本")
	asagao := filepath.Join(odd, "asagao")
	program(t, asagao)
	if err := os.WriteFile(asagao, []byte("#!/bin/sh\nprintf '%s\\n' \"$XDG_DATA_HOME\" \"$XDG_CONFIG_HOME\" \"$#\" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(odd, "asagao-data", "chrome")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", odd)
	t.Setenv("XDG_CONFIG_HOME", "relative/config")
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(dir, "host"), origin, "--x=a b")
	cmd.Dir = root
	cmd.Env = []string{"PATH=/usr/bin:/bin", "XDG_DATA_HOME=/of/the/browser"}
	out, err := cmd.CombinedOutput()
	if want := odd + "\n\n4\nchrome\nhost\n" + origin + "\n--x=a b\n"; err != nil || string(out) != want {
		t.Errorf("%q, want %q (%v)", out, want, err)
	}
	if there(filepath.Join(root, "pwned")) {
		t.Error("a path was run")
	}
	if r := status(t, Chrome, dir); r.Script.State != OK || r.Target != (Item{asagao, OK}) {
		t.Errorf("%+v", r)
	}
}

// What cannot be written in the script is refused before anything is written.
func TestInstallRefusesPaths(t *testing.T) {
	dir, asagao := setup(t)
	for _, tc := range []struct{ name, dir, target, data string }{
		{"a newline in asagao's path", dir, "/a\nb/asagao", ""},
		{"a relative asagao", dir, "asagao", ""},
		{"a newline in XDG_DATA_HOME", dir, asagao, "/a\nb"},
		{"what is not text", dir, "/a\xff/asagao", ""},
		{"a relative folder", "chrome", asagao, ""},
		{"a newline in the folder", dir + "\nx", asagao, ""},
	} {
		t.Setenv("XDG_DATA_HOME", tc.data)
		if err := Install(Chrome, tc.dir, tc.target, origin); err == nil {
			t.Errorf("%s: installed", tc.name)
		}
	}
	if len(tree(t, dir)) != 1 || there(hostFileOf(t, Chrome)) {
		t.Errorf("written: %v", tree(t, dir))
	}
}

// A link, or a folder others write in, where something would be written: refused, and
// without the setting nothing can be called.
func TestInstallRefusesPlaces(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, dir, victim string)
	}{
		{"the extension's folder is a link", func(t *testing.T, dir, victim string) { link(t, victim, filepath.Join(dir, "extension")) }},
		{"a folder in it is a link", func(t *testing.T, dir, victim string) { link(t, victim, filepath.Join(dir, "extension", "icons")) }},
		{"a file of it is a link", func(t *testing.T, dir, victim string) {
			link(t, filepath.Join(victim, "kept"), filepath.Join(dir, "extension", "sw.js"))
		}},
		{"build.js is a link", func(t *testing.T, dir, victim string) {
			link(t, filepath.Join(victim, "kept"), filepath.Join(dir, "extension", "build.js"))
		}},
		{"the script is a link", func(t *testing.T, dir, victim string) {
			link(t, filepath.Join(victim, "kept"), filepath.Join(dir, "host"))
		}},
		{"the script is a folder", func(t *testing.T, dir, _ string) { write(t, filepath.Join(dir, "host", "x"), "") }},
		{"others write in the settings' folder", func(t *testing.T, _, _ string) {
			d := filepath.Dir(hostFileOf(t, Chrome))
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, 0o777); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		dir, asagao := setup(t)
		victim := t.TempDir()
		write(t, filepath.Join(victim, "kept"), "kept")
		tc.make(t, dir, victim)
		before := tree(t, victim)
		if err := Install(Chrome, dir, asagao, origin); err == nil {
			t.Errorf("%s: installed", tc.name)
		}
		if there(hostFileOf(t, Chrome)) {
			t.Errorf("%s: the setting was written", tc.name)
		}
		if !reflect.DeepEqual(tree(t, victim), before) {
			t.Errorf("%s: written through it", tc.name)
		}
	}

	dir, asagao := setup(t)
	kept := filepath.Join(t.TempDir(), "kept")
	write(t, kept, "kept")
	link(t, kept, hostFileOf(t, Chrome))
	if err := Install(Chrome, dir, asagao, origin); err == nil {
		t.Error("the setting is a link: installed")
	}
	if b, _ := os.ReadFile(kept); string(b) != "kept" {
		t.Errorf("written through the setting: %s", b)
	}
}

// The settings' folder: refused when its group or anyone may write in it, and not as macOS
// (0700) and Linux (0755) make it.
func TestInstallSettingsFolderMode(t *testing.T) {
	for mode, ok := range map[os.FileMode]bool{0o700: true, 0o755: true, 0o775: false, 0o720: false, 0o702: false} {
		dir, asagao := setup(t)
		file := hostFileOf(t, Chrome)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Dir(file), mode); err != nil {
			t.Fatal(err)
		}
		if err := Install(Chrome, dir, asagao, origin); (err == nil) != ok || there(file) != ok {
			t.Errorf("%o: %v, written %v", mode, err, there(file))
		}
	}
}

// A folder of another XDG_DATA_HOME is told and left, unless a browser still uses it.
func TestUninstallElsewhere(t *testing.T) {
	dir, asagao := setup(t)
	for _, b := range []Browser{Chrome, Chromium} {
		if err := Install(b, dir, asagao, origin); err != nil {
			t.Fatal(err)
		}
	}
	now := filepath.Join(t.TempDir(), "chrome")
	before := tree(t, dir)
	if r, err := Uninstall(Chrome, now); err != nil || !r.Setting || r.Elsewhere != "" {
		t.Errorf("Chromium still uses it: %+v %v", r, err)
	}
	if r, err := Uninstall(Chromium, now); err != nil || !r.Setting || r.Elsewhere != dir {
		t.Errorf("%+v %v", r, err)
	}
	if !reflect.DeepEqual(tree(t, dir), before) {
		t.Error("it was touched")
	}
	// what a setting says that names no folder of asagao's
	for _, path := range []string{"", "host", "/none/at/all/host", asagao, filepath.Join(t.TempDir(), "host"), filepath.Join(dir, "x\n", "host"), dir + "/../chrome/other"} {
		if err := writeSetting(hostFileOf(t, Chrome), setting{Path: path}); err != nil {
			t.Fatal(err)
		}
		if r, err := Uninstall(Chrome, now); err != nil || !r.Setting || r.Elsewhere != "" {
			t.Errorf("%q: %+v %v", path, r, err)
		}
	}
}

// A file taken out of the extension goes with the next install.
func TestInstallRemovesFormerFiles(t *testing.T) {
	dir, asagao := setup(t)
	defer func(f []string) { formerFiles = f }(formerFiles)
	formerFiles = []string{"old/gone.js"}
	gone := filepath.Join(dir, "extension", "old", "gone.js")
	write(t, gone, "")
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	if there(gone) {
		t.Error("it is still there")
	}
	if r, err := Uninstall(Chrome, dir); err != nil || r.Left != "" || there(dir) {
		t.Errorf("%+v %v", r, err)
	}

	// not through a link, and the files that were written are not said to be the newest
	dir, asagao = setup(t)
	kept := filepath.Join(t.TempDir(), "gone.js")
	write(t, kept, "")
	link(t, filepath.Dir(kept), filepath.Join(dir, "extension", "old"))
	if err := Install(Chrome, dir, asagao, origin); err == nil || !there(kept) {
		t.Errorf("%v %v", err, there(kept))
	}
	if there(filepath.Join(dir, "extension", "build.js")) {
		t.Error("build.js was written first")
	}
}

// Install refuses a folder that is a link: Status does not say it is well.
func TestStatusOfLinkedFolder(t *testing.T) {
	dir, asagao := setup(t)
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	icons := filepath.Join(dir, "extension", "icons")
	moved := filepath.Join(t.TempDir(), "icons")
	if err := os.Rename(icons, moved); err != nil {
		t.Fatal(err)
	}
	link(t, moved, icons)
	if s := status(t, Chrome, dir).Extension.State; s != Wrong {
		t.Error(s)
	}
}

func TestUninstall(t *testing.T) {
	dir, asagao := setup(t)
	// nothing there: no error, nothing made
	home := os.Getenv("HOME")
	before := tree(t, home)
	if r, err := Uninstall(Chrome, filepath.Join(home, "none", "chrome")); err != nil || !reflect.DeepEqual(r, Removed{}) {
		t.Errorf("%+v %v", r, err)
	}
	if !reflect.DeepEqual(tree(t, home), before) {
		t.Error("something changed")
	}

	for _, b := range []Browser{Chrome, Chromium} {
		if err := Install(b, dir, asagao, origin); err != nil {
			t.Fatal(err)
		}
	}
	neighbour := filepath.Join(filepath.Dir(hostFileOf(t, Chrome)), "com.example.other.json")
	write(t, neighbour, "{}")
	store := filepath.Join(filepath.Dir(dir), "store.db")
	write(t, store, "store")

	r, err := Uninstall(Chrome, dir)
	if err != nil || !r.Setting || !reflect.DeepEqual(r.Others, []Browser{Chromium}) || r.Left != "" {
		t.Errorf("%+v %v", r, err)
	}
	if there(hostFileOf(t, Chrome)) || !there(neighbour) {
		t.Error("the settings of Chrome")
	}
	if s := status(t, Chromium, dir); s.Setting.State != OK || s.Script.State != OK || s.Extension.State != OK {
		t.Errorf("Chromium's: %+v", s)
	}

	write(t, filepath.Join(dir, "extension", privfile.TempPrefix+"1"), "cut short")
	if r, err := Uninstall(Chromium, dir); err != nil || !r.Setting || len(r.Others) != 0 || r.Left != "" {
		t.Errorf("%+v %v", r, err)
	}
	if there(dir) || !there(store) || !there(neighbour) || !there(asagao) {
		t.Error("what is left is not what was there")
	}
}

// What asagao did not write stays, and is not reached through a link.
func TestUninstallLeavesOthersFiles(t *testing.T) {
	dir, asagao := setup(t)
	install := func() {
		t.Helper()
		if err := Install(Chrome, dir, asagao, origin); err != nil {
			t.Fatal(err)
		}
	}
	install()
	mine := filepath.Join(dir, "extension", "icons", "mine.png")
	write(t, mine, "mine")
	r, err := Uninstall(Chrome, dir)
	if err != nil || r.Left != filepath.Join(dir, "extension", "icons") || !there(mine) || there(filepath.Join(dir, "host")) {
		t.Errorf("%+v %v", r, err)
	}

	install()
	victim := t.TempDir()
	write(t, filepath.Join(victim, "128.png"), "kept")
	if err := os.Rename(filepath.Join(dir, "extension", "icons"), filepath.Join(victim, "away")); err != nil {
		t.Fatal(err)
	}
	link(t, victim, filepath.Join(dir, "extension", "icons"))
	if _, err := Uninstall(Chrome, dir); err == nil {
		t.Error("went through a link")
	}
	if !there(filepath.Join(victim, "128.png")) {
		t.Error("removed through a link")
	}

	kept := filepath.Join(victim, "kept.json")
	write(t, kept, "{}")
	link(t, kept, hostFileOf(t, Chrome))
	if _, err := Uninstall(Chrome, dir); err == nil || !there(hostFileOf(t, Chrome)) {
		t.Errorf("a link that asagao did not make: %v", err)
	}
}

func TestStatus(t *testing.T) {
	dir, asagao := setup(t)
	if r := status(t, Chrome, dir); r.Setting.State != Missing || r.Script.State != Missing || r.Target != (Item{State: Unknown}) || r.Extension.State != Missing {
		t.Errorf("before install: %+v", r)
	}
	script := filepath.Join(dir, "host")
	file := hostFileOf(t, Chrome)
	for _, tc := range []struct {
		name string
		do   func()
		want [4]State // setting, script, target, extension
	}{
		{"asagao is gone", func() { _ = os.Remove(asagao) }, [4]State{OK, OK, Missing, OK}},
		{"asagao cannot be run", func() { _ = os.Chmod(asagao, 0o600) }, [4]State{OK, OK, Wrong, OK}},
		{"a line added to the script", func() {
			b, _ := os.ReadFile(script)
			_ = os.WriteFile(script, append(b, "touch x\n"...), 0o700)
		}, [4]State{OK, Wrong, Unknown, OK}},
		{"others may write the script", func() { _ = os.Chmod(script, 0o722) }, [4]State{OK, Wrong, Unknown, OK}},
		{"the setting of another folder", func() {
			_ = writeSetting(file, newSetting("/elsewhere/chrome", origin))
		}, [4]State{Wrong, OK, OK, OK}},
		{"the setting lets another extension", func() {
			s := newSetting(dir, origin)
			s.AllowedOrigins = append(s.AllowedOrigins, "chrome-extension://bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/")
			_ = writeSetting(file, s)
		}, [4]State{Wrong, OK, OK, OK}},
		{"the setting is not JSON", func() { write(t, file, "{") }, [4]State{Wrong, OK, OK, OK}},
		{"the setting is a folder", func() { _ = os.Remove(file); _ = os.Mkdir(file, 0o700) }, [4]State{Wrong, OK, OK, OK}},
		{"another asagao's extension", func() {
			write(t, filepath.Join(dir, "extension", "build.js"), string(buildJS("0123")))
		}, [4]State{OK, OK, OK, Old}},
		{"a file of the extension changed", func() { write(t, filepath.Join(dir, "extension", "sw.js"), "x") }, [4]State{OK, OK, OK, Wrong}},
		{"a file of the extension gone", func() { _ = os.Remove(filepath.Join(dir, "extension", "sw.js")) }, [4]State{OK, OK, OK, Wrong}},
	} {
		_ = os.Remove(file)
		program(t, asagao)
		_ = os.Chmod(asagao, 0o700)
		if err := Install(Chrome, dir, asagao, origin); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		tc.do()
		before := tree(t, os.Getenv("HOME"))
		r := status(t, Chrome, dir)
		if got := [4]State{r.Setting.State, r.Script.State, r.Target.State, r.Extension.State}; got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		if !reflect.DeepEqual(tree(t, os.Getenv("HOME")), before) {
			t.Errorf("%s: status changed something", tc.name)
		}
	}
}

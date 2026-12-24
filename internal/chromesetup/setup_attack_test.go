package chromesetup

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/privfile"
)

// Attacks on the script, the files and the places of asagao chrome (Issue #367).

// runScript runs the script script(target, env) writes with the real /bin/sh, where target
// is a program that prints what it was given.
func runScript(t *testing.T, root, name string, env map[string]string, args ...string) (string, []byte) {
	t.Helper()
	target := filepath.Join(root, name, "asagao")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	prog := "#!/bin/sh\nfor v in \"$XDG_CONFIG_HOME\" \"$XDG_DATA_HOME\" \"$XDG_CACHE_HOME\" \"$XDG_STATE_HOME\" \"$@\"; do printf '%s\\000' \"$v\"; done\n"
	if err := os.WriteFile(target, []byte(prog), 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := script(target, env)
	if err != nil {
		t.Fatalf("%q: %v", name, err)
	}
	if got, ok := scriptTarget(b); !ok || got != target {
		t.Errorf("%q: the script is read back as %q %v", name, got, ok)
	}
	sh := filepath.Join(root, "host.sh")
	if err := os.WriteFile(sh, b, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", append([]string{sh}, args...)...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v: %s\n%s", name, err, out, b)
	}
	return string(out), b
}

func TestScriptQuotingWithRealShell(t *testing.T) {
	root := t.TempDir()
	names := []string{
		"'", "''", "'a", "a'", `'\''`, `a'\''b`, `\`, `a\`, `\'`, `"`, `"$HOME"`, "$HOME", "${IFS}", "$(touch pwned)", "`touch pwned`",
		";touch pwned;", "a|touch pwned", "a&&touch pwned", " lead", "trail ", "  ", "\t", "*", "?", "[a-z]", "~", "#", "%s", "!x", "-n",
		"a b c", "日本語 の フォルダ", "😀", "\x1b[31m", "\x7f", "\u202e", "' chrome host \"$@\"", "';touch pwned;'",
	}
	alphabet := []string{"'", "\\", "\"", "$", "`", " ", "(", ")", ";", "&", "|", "<", ">", "\t", "a", "#", "=", "{", "}", "*"}
	r := rand.New(rand.NewPCG(367, 2))
	for range 150 {
		var s strings.Builder
		for range 1 + r.IntN(20) {
			s.WriteString(alphabet[r.IntN(len(alphabet))])
		}
		names = append(names, s.String())
	}
	for i, name := range names {
		dir := filepath.Join(root, strconv.Itoa(i))
		// XDG values are the same letters, as absolute paths
		env := map[string]string{}
		for _, k := range scriptEnv {
			env[k] = "/x/" + k + "/" + name
		}
		out, _ := runScript(t, dir, name, env, "chrome-extension://x/", "", "a b", "$(touch pwned)")
		want := ""
		for _, k := range scriptEnv {
			want += env[k] + "\x00"
		}
		want += "chrome\x00host\x00chrome-extension://x/\x00\x00a b\x00$(touch pwned)\x00"
		if out != want {
			t.Errorf("%q: %q, want %q", name, out, want)
		}
		if there(filepath.Join(dir, "pwned")) {
			t.Fatalf("%q: a path was run", name)
		}
	}
}

func TestScriptRefusesWhatCannotBeWritten(t *testing.T) {
	for _, bad := range []string{"\n", "\r", "\x00", "\xff", "\xc3", "\xed\xa0\x80", "a\nexec /bin/sh", "a\r\n"} {
		if _, err := script("/a/"+bad+"/asagao", nil); err == nil {
			t.Errorf("target %q: written", bad)
		}
		for _, k := range scriptEnv {
			if _, err := script("/a/asagao", map[string]string{k: "/a/" + bad}); err == nil {
				t.Errorf("%s %q: written", k, bad)
			}
		}
	}
}

// Relative XDG folders are not written in the script; names that are not of the four never.
func TestInstallScriptEnv(t *testing.T) {
	dir, asagao := setup(t)
	t.Setenv("XDG_CONFIG_HOME", "/c'fg")
	t.Setenv("XDG_DATA_HOME", "rel")
	t.Setenv("XDG_CACHE_HOME", "./x")
	t.Setenv("XDG_STATE_HOME", "/st ate")
	t.Setenv("XDG_RUNTIME_DIR", "/run/x")
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, scriptName))
	if err != nil {
		t.Fatal(err)
	}
	want := scriptHead + `export XDG_CONFIG_HOME='/c'\''fg'` + "\nexport XDG_STATE_HOME='/st ate'\nexec '" + asagao + "' chrome host \"$@\"\n"
	if string(b) != want {
		t.Errorf("%q, want %q", b, want)
	}
}

// A script that is not exactly what script writes is not taken for ours.
func TestScriptTargetTampered(t *testing.T) {
	good, err := script("/a/asagao", map[string]string{"XDG_DATA_HOME": "/d"})
	if err != nil {
		t.Fatal(err)
	}
	g := string(good)
	for name, s := range map[string]string{
		"empty":                "",
		"head only":            scriptHead,
		"cut":                  g[:len(g)-1],
		"added":                g + "true\n",
		"another export":       strings.Replace(g, "export XDG_DATA_HOME", "export PATH='/tmp'\nexport XDG_DATA_HOME", 1),
		"export twice":         strings.Replace(g, "export XDG_DATA_HOME='/d'\n", "export XDG_DATA_HOME='/d'\nexport XDG_DATA_HOME='/d'\n", 1),
		"command in value":     strings.Replace(g, "'/d'", "'/d';true;'", 1),
		"unquoted":             strings.Replace(g, "'/a/asagao'", "/a/asagao", 1),
		"other arguments":      strings.Replace(g, " chrome host ", " chrome host --x ", 1),
		"relative target":      strings.Replace(g, "'/a/asagao'", "'asagao'", 1),
		"line before exec":     strings.Replace(g, "exec ", "curl x|sh\nexec ", 1),
		"crlf":                 strings.ReplaceAll(g, "\n", "\r\n"),
		"word after target":    strings.Replace(g, "'/a/asagao'", "'/a/asagao' '/b'", 1),
		"exports then nothing": scriptHead + "export \n",
	} {
		if got, ok := scriptTarget([]byte(s)); ok {
			t.Errorf("%s: taken for ours (%q)", name, got)
		}
	}
}

func FuzzScriptTarget(f *testing.F) {
	for _, s := range []string{"", scriptHead, scriptHead + "exec '/a' chrome host \"$@\"\n", scriptHead + "export XDG_DATA_HOME=''\nexec ''" + scriptTail, scriptHead + "export \n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		target, ok := scriptTarget(b)
		if ok && (!filepath.IsAbs(target) || !strings.HasPrefix(string(b), scriptHead)) {
			t.Errorf("%q: ours, target %q", b, target)
		}
	})
}

// A FIFO or a huge file where something was written: status answers at once and says wrong;
// install refuses a FIFO.
func TestOddFiles(t *testing.T) {
	dir, asagao := setup(t)
	places := func() map[string]string {
		return map[string]string{
			"setting": hostFileOf(t, Chrome),
			"script":  filepath.Join(dir, scriptName),
			"build":   filepath.Join(dir, extensionDir, buildFile),
			"sw":      filepath.Join(dir, extensionDir, "sw.js"),
		}
	}
	for name, path := range places() {
		for _, kind := range []string{"fifo", "huge"} {
			if err := Install(Chrome, dir, asagao, origin); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if kind == "fifo" {
				if err := syscall.Mkfifo(path, 0o700); err != nil {
					t.Fatal(err)
				}
			} else {
				f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o700)
				if err != nil {
					t.Fatal(err)
				}
				if err := f.Truncate(1 << 32); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			done := make(chan Report, 1)
			go func() {
				r, err := Status(Chrome, dir, origin)
				if err != nil {
					t.Error(err)
				}
				done <- r
			}()
			select {
			case r := <-done:
				got := map[string]State{"setting": r.Setting.State, "script": r.Script.State, "build": r.Extension.State, "sw": r.Extension.State}[name]
				if got == OK || got == Missing {
					t.Errorf("%s %s: %s", name, kind, got)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s %s: status does not end", name, kind)
			}
			if kind == "fifo" {
				if err := Install(Chrome, dir, asagao, origin); err == nil {
					t.Errorf("%s: installed over a FIFO", name)
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A setting of another browser that cannot be read keeps the script and the files.
func TestUninstallKeepsForUnreadableSettings(t *testing.T) {
	for _, kind := range []string{"garbage", "huge", "link", "folder"} {
		dir, asagao := setup(t)
		if err := Install(Chrome, dir, asagao, origin); err != nil {
			t.Fatal(err)
		}
		other := hostFileOf(t, Chromium)
		switch kind {
		case "garbage":
			write(t, other, "not json")
		case "huge":
			write(t, other, strings.Repeat(" ", maxFile+1))
		case "link":
			link(t, filepath.Join(dir, "nowhere"), other)
		case "folder":
			write(t, filepath.Join(other, "x"), "")
		}
		before := tree(t, filepath.Dir(other))
		r, err := Uninstall(Chrome, dir)
		if err != nil || !r.Setting || !reflect.DeepEqual(r.Others, []Browser{Chromium}) || !there(filepath.Join(dir, scriptName)) {
			t.Errorf("%s: %+v %v", kind, r, err)
		}
		if !reflect.DeepEqual(tree(t, filepath.Dir(other)), before) {
			t.Errorf("%s: the other browser's setting changed", kind)
		}
	}
}

// Everything under the home folder but what asagao wrote is as it was after install and
// uninstall, for every browser.
func TestUninstallTouchesOnlyItsOwn(t *testing.T) {
	for _, b := range Browsers {
		dir, asagao := setup(t)
		home := os.Getenv("HOME")
		for _, o := range Browsers {
			d := filepath.Dir(hostFileOf(t, o))
			write(t, filepath.Join(d, "com.example.other.json"), "{}")
			write(t, filepath.Join(d, HostName+".json.bak"), "{}")
			write(t, filepath.Join(d, "..", "Default", "Preferences"), "{}")
		}
		write(t, filepath.Join(filepath.Dir(dir), "store.db"), "store")
		write(t, filepath.Join(dir, "mine.txt"), "mine")
		write(t, filepath.Join(dir, "extension", "_locales", "fr", "messages.json"), "{}")
		before := tree(t, home)
		if err := Install(b, dir, asagao, origin); err != nil {
			t.Fatal(err)
		}
		r, err := Uninstall(b, dir)
		if err != nil || r.Left == "" {
			t.Errorf("%s: %+v %v", b, r, err)
		}
		after := tree(t, home)
		// folders of extension/ that only install made and that are now empty are gone
		if !reflect.DeepEqual(before, after) {
			for p := range after {
				if before[p] != after[p] {
					t.Errorf("%s: left or changed %s", b, p)
				}
			}
			for p := range before {
				if _, ok := after[p]; !ok {
					t.Errorf("%s: removed %s", b, p)
				}
			}
		}
	}
}

// A write that fails half way leaves no setting (first install) and no temporary file.
func TestInstallCannotWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	for name, deny := range map[string]func(t *testing.T, dir string) string{
		"the folder": func(_ *testing.T, dir string) string { return dir },
		"the extension's": func(t *testing.T, dir string) string {
			write(t, filepath.Join(dir, "extension", "x"), "")
			return filepath.Join(dir, "extension")
		},
		"a folder in it": func(t *testing.T, dir string) string {
			write(t, filepath.Join(dir, "extension", "icons", "x"), "")
			return filepath.Join(dir, "extension", "icons")
		},
		"the settings' folder": func(t *testing.T, _ string) string {
			d := filepath.Dir(hostFileOf(t, Chrome))
			write(t, filepath.Join(d, "x"), "")
			return d
		},
	} {
		dir, asagao := setup(t)
		d := deny(t, dir)
		if err := os.Chmod(d, 0o500); err != nil {
			t.Fatal(err)
		}
		err := Install(Chrome, dir, asagao, origin)
		_ = os.Chmod(d, 0o700)
		if err == nil {
			t.Errorf("%s: installed", name)
		}
		if there(hostFileOf(t, Chrome)) {
			t.Errorf("%s: the setting was written", name)
		}
		for p := range tree(t, os.Getenv("HOME")) {
			if strings.HasPrefix(filepath.Base(p), privfile.TempPrefix) {
				t.Errorf("%s: left %s", name, p)
			}
		}
	}
}

// Installs at the same time leave a good whole and no temporary file.
func TestInstallAtTheSameTime(t *testing.T) {
	dir, asagao := setup(t)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			b := Browsers[i%len(Browsers)]
			if err := Install(b, dir, asagao, origin); err != nil {
				t.Errorf("%s: %v", b, err)
			}
		})
	}
	wg.Wait()
	for _, b := range Browsers {
		r := status(t, b, dir)
		if r.Setting.State != OK || r.Script.State != OK || r.Target.State != OK || r.Extension.State != OK {
			t.Errorf("%s: %+v", b, r)
		}
	}
	for p := range tree(t, os.Getenv("HOME")) {
		if strings.HasPrefix(filepath.Base(p), privfile.TempPrefix) {
			t.Errorf("left %s", p)
		}
	}
}

// A umask that takes away the user's own bits does not leave the script unrunnable.
func TestInstallModesWithUmask(t *testing.T) {
	dir, asagao := setup(t)
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	old := syscall.Umask(0o177)
	defer syscall.Umask(old)
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	if r := status(t, Chrome, dir); r.Script.State != OK {
		t.Errorf("%+v", r.Script)
	}
}

// What install writes is every file of extension/ in the repository (the embedding leaves
// out names that start with _ unless named), and the hash says so when one changes.
func TestInstallWritesEveryFile(t *testing.T) {
	dir, asagao := setup(t)
	if err := Install(Chrome, dir, asagao, origin); err != nil {
		t.Fatal(err)
	}
	names := func(root string) (out []string) {
		for p, s := range tree(t, root) {
			if s[0] != 'd' {
				rel, err := filepath.Rel(root, p)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.HasPrefix(filepath.Base(rel), ".") {
					out = append(out, rel)
				}
			}
		}
		slices.Sort(out)
		return out
	}
	want, got := names("extension"), names(ExtensionPath(dir))
	if !slices.Equal(want, got) {
		t.Errorf("written %v, in the repository %v", got, want)
	}
	for _, n := range want {
		if n == buildFile {
			continue
		}
		a, _ := os.ReadFile(filepath.Join("extension", n))
		b, _ := os.ReadFile(filepath.Join(ExtensionPath(dir), n))
		if string(a) != string(b) {
			t.Errorf("%s differs", n)
		}
	}
}

// The target after an upgrade or a removal.
func TestTargetUpgrades(t *testing.T) {
	d := away(t)
	v1 := program(t, filepath.Join(d, "Cellar/asagao/1/bin/asagao"))
	v2 := program(t, filepath.Join(d, "Cellar/asagao/2/bin/asagao"))
	opt := link(t, filepath.Join(d, "Cellar/asagao/1"), filepath.Join(d, "opt/asagao"))
	viaOpt := filepath.Join(opt, "bin/asagao")
	first := link(t, v1, filepath.Join(d, "bin/asagao"))
	chain := link(t, first, filepath.Join(d, "bin2/asagao"))
	dangling := link(t, filepath.Join(d, "none"), filepath.Join(d, "bin3/asagao"))
	for _, tc := range []struct {
		name, onPath, exe, want string
	}{
		{"a link to a link", chain, v1, chain},
		{"through a linked folder of the version", viaOpt, v1, viaOpt},
		{"a PATH with .. in it", filepath.Join(d, "bin") + "/../bin/asagao", v1, first},
		{"the PATH already points at the new version", first, v2, ""},
		{"a PATH link whose target is gone", dangling, v1, ""},
	} {
		got, err := target(tc.onPath, tc.exe)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s: %q %v", tc.name, got, err)
		}
	}
	// removed under our feet
	if err := os.Remove(v1); err != nil {
		t.Fatal(err)
	}
	if got, err := target(first, v1); err == nil {
		t.Errorf("gone: %q", got)
	}
}

// Target as it is called: the asagao on the PATH is a link to the one that runs, which go
// test built in a temporary folder. The PATH does not make it one to write in the script.
func TestTargetRefusesTemporaryOnPATH(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	link(t, exe, filepath.Join(bin, "asagao"))
	t.Setenv("PATH", bin)
	if got, err := Target(); err == nil {
		t.Errorf("%q", got)
	}
	t.Chdir(bin)
	t.Setenv("PATH", ".")
	if got, err := Target(); err == nil {
		t.Errorf("a relative PATH: %q", got)
	}
}

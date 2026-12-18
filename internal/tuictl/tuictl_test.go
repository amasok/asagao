package tuictl

import (
	"strings"
	"testing"
	"time"
)

// The pure parts: names, keys, the checks of an answer, Choose (Issue #297).

func TestValidLane(t *testing.T) {
	for _, n := range []string{"a", "prj-security", "A.b_c-9", strings.Repeat("x", 64)} {
		if !ValidLane(n) {
			t.Errorf("ValidLane(%q) = false", n)
		}
	}
	for _, n := range []string{"", strings.Repeat("x", 65), "a b", " a", "a/b", "a\x1bb", "a\nb", "日本", "a:b"} {
		if ValidLane(n) {
			t.Errorf("ValidLane(%q) = true", n)
		}
	}
}

func TestNameKeyTellsCaseApart(t *testing.T) {
	k := NameKey("prj")
	if len(k) != 32 || strings.Trim(k, "0123456789abcdef") != "" {
		t.Fatalf("NameKey = %q", k)
	}
	if NameKey("Prj") == k {
		t.Error("Prj and prj have one key")
	}
	if !nameFileRE.MatchString(nameSockName("prj")) || !nameFileRE.MatchString(nameLockName("prj")) {
		t.Error("the named files do not match their pattern")
	}
}

func TestSockFile(t *testing.T) {
	if pid, key, ok := sockFile("123.sock"); !ok || pid != 123 || key != "" {
		t.Errorf("123.sock: %d %q %v", pid, key, ok)
	}
	k := NameKey("x")
	if _, key, ok := sockFile("n-" + k + ".sock"); !ok || key != k {
		t.Errorf("named: %q %v", key, ok)
	}
	for _, b := range []string{"0.sock", "web.sock", "n-" + k + ".lock", "12345678901.sock", "1.sock.bak", "-1.sock", "n-ABC.sock"} {
		if _, _, ok := sockFile(b); ok {
			t.Errorf("sockFile(%q) ok", b)
		}
	}
}

func goodInfo(now time.Time) Info {
	return Info{PID: 42, PPID: 41, Accepts: true, Store: "s", StartedAt: now.Add(-time.Hour),
		LastInputAt: now.Add(-time.Minute), Folder: "/home/u/src"}
}

func TestValidInfo(t *testing.T) {
	now := time.Now()
	if !validInfo(goodInfo(now), "42.sock", "s", now) {
		t.Fatal("a good info is refused")
	}
	named := goodInfo(now)
	named.Name = "prj"
	if !validInfo(named, nameSockName("prj"), "s", now) {
		t.Fatal("a good named info is refused")
	}
	bad := map[string]func(*Info) (base string){
		"another pid":         func(i *Info) string { i.PID = 43; return "42.sock" },
		"a name on <pid>":     func(i *Info) string { i.Name = "prj"; return "42.sock" },
		"another name's key":  func(i *Info) string { i.Name = "Prj"; return nameSockName("prj") },
		"a bad name":          func(i *Info) string { i.Name = "a b"; return nameSockName("a b") },
		"another store":       func(i *Info) string { i.Store = "t"; return "42.sock" },
		"no ppid":             func(i *Info) string { i.PPID = 0; return "42.sock" },
		"input in the future": func(i *Info) string { i.LastInputAt = now.Add(2 * time.Minute); return "42.sock" },
		"start in the future": func(i *Info) string { i.StartedAt = now.Add(2 * time.Minute); return "42.sock" },
		"no start":            func(i *Info) string { i.StartedAt = time.Time{}; return "42.sock" },
		"relative folder":     func(i *Info) string { i.Folder = "src"; return "42.sock" },
		"control in folder":   func(i *Info) string { i.Folder = "/a\x1b[2Jb"; return "42.sock" },
		"newline in folder":   func(i *Info) string { i.Folder = "/a\nb"; return "42.sock" },
		"tab in folder":       func(i *Info) string { i.Folder = "/a\tb"; return "42.sock" },
		"long folder":         func(i *Info) string { i.Folder = "/" + strings.Repeat("a", MaxFolder); return "42.sock" },
		"other file":          func(i *Info) string { return "web.sock" },
	}
	for name, f := range bad {
		in := goodInfo(now)
		base := f(&in)
		if validInfo(in, base, "s", now) {
			t.Errorf("%s: taken", name)
		}
	}
}

func run(pid, ppid int, name, folder string, last int, accepts bool) Running {
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	return Running{Info: Info{PID: pid, PPID: ppid, Name: name, Folder: folder, Accepts: accepts,
		StartedAt: base, LastInputAt: base.Add(time.Duration(last) * time.Second)}}
}

func TestChooseOrder(t *testing.T) {
	a := run(10, 1, "", "/src/a", 5, true)
	ax := run(11, 2, "", "/src/a/.worktrees/x", 1, true)
	b := run(12, 3, "", "/src/b", 9, true)
	named := run(13, 4, "prj", "/src/a/.worktrees/x/sub", 99, true)
	list := []Running{a, ax, b, named}
	cases := []struct {
		name   string
		list   []Running
		caller string
		to     int
		pid    int
		by     string
		kind   Kind
	}{
		{"to the pid", list, "/src/b", 10, 10, ChosenByTo, ""},
		{"to a named TUI", list, "/", 13, 13, ChosenByTo, ""},
		{"to the parent", list, "/", 2, 11, ChosenByTo, ""},
		{"to nothing", list, "/", 99, 0, "", KindNotRunning},
		{"only one (named left out)", []Running{b, named}, "/src/a", 0, 12, ChosenByOnly, ""},
		{"the deepest folder", list, "/src/a/.worktrees/x/sub", 0, 11, ChosenByFolder, ""},
		{"the folder itself", list, "/src/a", 0, 10, ChosenByFolder, ""},
		{"not a prefix of a name", list, "/src/ab", 0, 12, ChosenByRecent, ""},
		{"the most recent", list, "/elsewhere", 0, 12, ChosenByRecent, ""},
		{"named only", []Running{named}, "/", 0, 0, "", KindNotRunning},
		{"none", nil, "/", 0, 0, "", KindNotRunning},
	}
	for _, c := range cases {
		r, by, kind := Choose(c.list, c.caller, c.to)
		if r.Info.PID != c.pid || by != c.by || kind != c.kind {
			t.Errorf("%s: %d %q %q, want %d %q %q", c.name, r.Info.PID, by, kind, c.pid, c.by, c.kind)
		}
	}
}

func TestChooseTies(t *testing.T) {
	x := run(20, 1, "", "/a", 5, true)
	y := run(21, 1, "", "/b", 5, true)
	if r, _, _ := Choose([]Running{x, y}, "/", 0); r.Info.PID != 21 {
		t.Errorf("same times: pid %d, want the larger", r.Info.PID)
	}
	y.Info.StartedAt = y.Info.StartedAt.Add(-time.Hour)
	if r, _, _ := Choose([]Running{x, y}, "/", 0); r.Info.PID != 20 {
		t.Errorf("same input: pid %d, want the one started later", r.Info.PID)
	}
	// the same folder key twice: the most recent
	x2 := run(22, 1, "", "/a", 7, true)
	if r, by, _ := Choose([]Running{x, x2, y}, "/a/z", 0); r.Info.PID != 22 || by != ChosenByFolder {
		t.Errorf("same key: pid %d %s", r.Info.PID, by)
	}
}

func TestChooseOffAndParents(t *testing.T) {
	off := run(30, 1, "", "/a", 5, false)
	if _, _, k := Choose([]Running{off}, "/", 0); k != KindOff {
		t.Errorf("all off: %q", k)
	}
	if _, _, k := Choose([]Running{off}, "/", 30); k != KindOff {
		t.Errorf("to an off TUI: %q", k)
	}
	on := run(31, 1, "", "/b", 1, true)
	if r, by, k := Choose([]Running{off, on}, "/a", 0); r.Info.PID != 31 || by != ChosenByOnly || k != "" {
		t.Errorf("off left out: %d %s %q", r.Info.PID, by, k)
	}
	// two TUIs under one parent: --to the parent names neither
	if _, _, k := Choose([]Running{off, on}, "/", 1); k != KindNotRunning {
		t.Errorf("two by parent: %q", k)
	}
}

func TestKindOf(t *testing.T) {
	cases := map[Answer]Kind{
		{State: StateOpened}:   KindOpened,
		{State: StateHeld}:     KindHeld,
		{State: StateQueued}:   KindQueued,
		{Error: ErrOff}:        KindOff,
		{Error: ErrTooMany}:    KindTooMany,
		{Error: ErrBadTarget}:  KindBadTarget,
		{Error: ErrBadRequest}: KindRefused,
		{State: "weird"}:       KindRefused,
		{}:                     KindRefused,
	}
	for a, want := range cases {
		if got := kindOf(a); got != want {
			t.Errorf("kindOf(%+v) = %q, want %q", a, got, want)
		}
	}
}

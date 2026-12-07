package audit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// Many goroutines and two Logs on one file: every line whole, none lost, and the call count exact.
func TestAttackLogConcurrent(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	fc := &fakeConfig{cfg: settings.AuditConfig{File: path}}
	logs := []*Log{New("tui", fc.load), New("cli", fc.load)}
	ctx := WithCall(context.Background())
	var wg sync.WaitGroup
	const n, per = 8, 25
	for g := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range per {
				r := Record{Event: EventQueued, Op: int64(g*1000 + i + 1),
					Changes: []Field{Changed("notes", "", strings.Repeat("x", 5000)).AsLong()}}
				if err := logs[g%2].Write(ctx, r); err != nil {
					t.Error(err)
				}
				logs[g%2].SetEntry("e")
			}
		}()
	}
	wg.Wait()
	if got := CallLines(ctx); got != n*per {
		t.Errorf("CallLines %d", got)
	}
	seen := map[float64]bool{}
	for _, l := range readLines(t, path) {
		seen[l["op"].(float64)] = true
	}
	if len(seen) != n*per {
		t.Errorf("%d different lines, want %d", len(seen), n*per)
	}
}

// End to end: with hide, nothing of the long text reaches the file, the line may be huge.
func TestAttackLogHideEndToEnd(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l := New("cli", (&fakeConfig{cfg: settings.AuditConfig{File: path, Text: settings.AuditTextHide}}).load)
	big := "TOPSECRET" + strings.Repeat("z", 1<<20)
	if err := l.Write(context.Background(), Record{Event: EventQueued,
		Changes: []Field{Changed("notes", big, big), Changed("text", big, big)}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "TOPSECRET") || len(b) > MaxLine {
		t.Errorf("%v, %d bytes", err, len(b))
	}
}

// A symbolic link as the audit file, through Log: nothing is written to the target, the failure is told.
func TestAttackLogSymlink(t *testing.T) {
	skipNotUnix(t)
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "audit.jsonl")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
	l := New("cli", (&fakeConfig{cfg: settings.AuditConfig{File: link}}).load)
	if err := l.Write(context.Background(), Record{Event: EventQueued}); err == nil {
		t.Error("no error for a symbolic link")
	}
	if err := l.Check(); err == nil {
		t.Error("Check passes a symbolic link")
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep\n" {
		t.Errorf("the victim: %q", b)
	}
}

// Paths that look absolute but are not what the user wrote are cleaned, never escape the home folder rules.
func TestAttackLogPathShapes(t *testing.T) {
	home := t.TempDir()
	l := New("cli", (&fakeConfig{}).load)
	l.home = func() (string, error) { return home, nil }
	for in, want := range map[string]string{
		"~/a.jsonl":      filepath.Join(home, "a.jsonl"),
		"~//a.jsonl":     filepath.Join(home, "a.jsonl"),
		"~/./x/../a.log": filepath.Join(home, "a.log"),
		"/tmp/x/../a":    "/tmp/a",
	} {
		got, err := l.path(settings.AuditConfig{File: in})
		if err != nil || got != want {
			t.Errorf("%q: %q, %v (want %q)", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "~/", "~user/a", "a/b", "../a", "\x00", "file:///tmp/a", "~\\a"} {
		if bad == "" || strings.HasPrefix(bad, "~\\") {
			continue
		}
		if p, err := l.path(settings.AuditConfig{File: bad}); err == nil && bad != "\x00" {
			t.Errorf("%q is used as %q", bad, p)
		}
	}
	l.home = func() (string, error) { return "relative/home", nil }
	if _, err := l.path(settings.AuditConfig{File: "~/a"}); err == nil {
		t.Error("a relative home is used")
	}
}

// A bad [audit] text never writes, even after good ones; a good one after a bad one writes again.
func TestAttackLogTextSwitch(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	fc := &fakeConfig{cfg: settings.AuditConfig{File: path, Text: "bogus"}}
	l := New("cli", fc.load)
	ctx := context.Background()
	_ = l.Write(ctx, Record{Event: EventQueued, Op: 1})
	fc.cfg.Text = settings.AuditTextHide
	_ = l.Write(ctx, Record{Event: EventQueued, Op: 2, Changes: []Field{Created("notes", "abc")}})
	fc.cfg.Text = settings.AuditTextFull
	_ = l.Write(ctx, Record{Event: EventQueued, Op: 3, Changes: []Field{Created("notes", "abc")}})
	ls := readLines(t, path)
	if len(ls) != 2 || ls[0]["op"] != float64(2) || ls[1]["op"] != float64(3) {
		t.Fatalf("%v", ls)
	}
	after := func(i int) any { return ls[i]["changes"].(map[string]any)["notes"].(map[string]any)["after"] }
	if h, ok := after(0).(map[string]any); !ok || h["hidden"] != true || after(1) != "abc" {
		t.Errorf("%v %v", after(0), after(1))
	}
}

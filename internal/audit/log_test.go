package audit

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

// fakeConfig is a [audit] read again at each line, that a test changes.
type fakeConfig struct {
	cfg settings.AuditConfig
	err error
}

func (f *fakeConfig) load() (settings.AuditConfig, error) { return f.cfg, f.err }

func readLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, MaxLine+1)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("not JSON: %v: %s", err, sc.Bytes())
		}
		out = append(out, m)
	}
	return out
}

func skipNotUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
}

func TestLogFillsFromContext(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	fc := &fakeConfig{cfg: settings.AuditConfig{File: path}}
	l := New("tui", fc.load)

	ctx := WithCall(WithWho(context.Background(), Who{By: "mcp:claude-code", Tool: "update_task"}))
	if err := l.Write(ctx, Record{Event: EventQueued, Op: 1}); err != nil {
		t.Fatal(err)
	}
	if err := l.Write(ctx, Record{Event: EventResult, Result: ResultSent, By: "tui", Tool: "push"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Write(context.Background(), Record{Event: EventQueued}); err != nil {
		t.Fatal(err)
	}
	ls := readLines(t, path)
	if len(ls) != 3 {
		t.Fatalf("%d lines", len(ls))
	}
	if ls[0]["by"] != "mcp:claude-code" || ls[0]["tool"] != "update_task" || ls[0]["call"] != CallID(ctx) || len(CallID(ctx)) != callIDLen {
		t.Errorf("queued: %v", ls[0])
	}
	if ls[1]["by"] != "tui" || ls[1]["tool"] != "push" || ls[1]["call"] != nil {
		t.Errorf("result: %v", ls[1])
	}
	if ls[2]["by"] != "tui" || ls[2]["tool"] != ToolUnknown {
		t.Errorf("no Who: %v", ls[2])
	}
	if int(ls[0]["pid"].(float64)) != os.Getpid() {
		t.Errorf("pid %v", ls[0]["pid"])
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", fi.Mode(), err)
	}
	l.SetEntry("mcp:other")
	_ = l.Write(context.Background(), Record{Event: EventQueued})
	if ls := readLines(t, path); ls[3]["by"] != "mcp:other" {
		t.Errorf("SetEntry: %v", ls[3]["by"])
	}
}

func TestCallLines(t *testing.T) {
	ctx := WithCall(context.Background())
	var nilLog *Log
	off := New("cli", (&fakeConfig{}).load)
	_ = nilLog.Write(ctx, Record{Event: EventQueued})
	_ = off.Write(ctx, Record{Event: EventResult})
	_ = off.Write(ctx, Record{Event: EventRefused})
	if n := CallLines(ctx); n != 2 {
		t.Errorf("CallLines = %d, want 2 (queued and result, [audit] on or off; refused not)", n)
	}
	if n := CallLines(context.Background()); n != 0 {
		t.Errorf("no call: %d", n)
	}
	if a, b := CallID(WithCall(ctx)), CallID(WithCall(ctx)); a == b || strings.Trim(a, callAlphabet) != "" {
		t.Errorf("call ids %q %q", a, b)
	}
}

func TestInternal(t *testing.T) {
	if IsInternal(context.Background()) || !IsInternal(Internal(context.Background())) {
		t.Error("Internal")
	}
	if _, ok := WhoFrom(context.Background()); ok {
		t.Error("WhoFrom of nothing")
	}
}

func TestLogReadsSettingsEachTime(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	fc := &fakeConfig{}
	l := New("tui", fc.load)
	ctx := context.Background()
	if err := l.Write(ctx, Record{Event: EventQueued, Op: 1}); err != nil {
		t.Fatal(err)
	}
	fc.cfg.File = path // [audit] added while running
	_ = l.Write(ctx, Record{Event: EventQueued, Op: 2})
	fc.cfg.File = "" // and taken away
	_ = l.Write(ctx, Record{Event: EventQueued, Op: 3})
	ls := readLines(t, path)
	if len(ls) != 1 || ls[0]["op"] != float64(2) {
		t.Errorf("%v", ls)
	}
}

func TestLogBrokenSettingsUseLast(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	fc := &fakeConfig{err: errors.New("parse config.toml: broken")}
	l := New("tui", fc.load)
	ctx := context.Background()
	if err := l.Write(ctx, Record{Event: EventQueued, Op: 1}); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("never read: %v", err)
	}
	fc.cfg, fc.err = settings.AuditConfig{File: path}, nil
	_ = l.Write(ctx, Record{Event: EventQueued, Op: 2})
	fc.cfg, fc.err = settings.AuditConfig{}, errors.New("parse config.toml: broken")
	err := l.Write(ctx, Record{Event: EventQueued, Op: 3})
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("not told: %v", err)
	}
	if ls := readLines(t, path); len(ls) != 2 || ls[1]["op"] != float64(3) {
		t.Errorf("the last [audit] is not used: %v", ls)
	}
}

func TestLogRefusesPaths(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, f := range []string{"audit.jsonl", "./audit.jsonl", "~root/audit.jsonl", "~", "$HOME/audit.jsonl", "/", filepath.Join(dir, "x") + "/"} {
		fc := &fakeConfig{cfg: settings.AuditConfig{File: f}}
		l := New("cli", fc.load)
		l.home = func() (string, error) { return home, nil }
		if err := l.Write(context.Background(), Record{Event: EventQueued}); err == nil {
			t.Errorf("%q is used", f)
		}
		if err := l.Check(); err == nil {
			t.Errorf("%q passes Check", f)
		}
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Errorf("files made: %v", ents)
	}
	if ents, _ := os.ReadDir(home); len(ents) != 0 {
		t.Errorf("files made in home: %v", ents)
	}
}

func TestLogHomePath(t *testing.T) {
	skipNotUnix(t)
	home := t.TempDir()
	fc := &fakeConfig{cfg: settings.AuditConfig{File: "~/audit.jsonl"}}
	l := New("cli", fc.load)
	l.home = func() (string, error) { return home, nil }
	if err := l.Check(); err != nil {
		t.Fatal(err)
	}
	if err := l.Write(context.Background(), Record{Event: EventQueued}); err != nil {
		t.Fatal(err)
	}
	if ls := readLines(t, filepath.Join(home, "audit.jsonl")); len(ls) != 1 {
		t.Errorf("%v", ls)
	}
	// no folder: not made
	fc.cfg.File = "~/state/asagao/audit.jsonl"
	if err := l.Write(context.Background(), Record{Event: EventQueued}); err == nil || !strings.Contains(err.Error(), filepath.Join(home, "state")) {
		t.Errorf("a missing folder: %v", err)
	}
	if err := l.Check(); err == nil {
		t.Error("a missing folder passes Check")
	}
	if _, err := os.Stat(filepath.Join(home, "state")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the folder is made")
	}
}

func TestLogRefusesText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	for _, text := range []string{"CUT", "none", "full "} {
		l := New("cli", (&fakeConfig{cfg: settings.AuditConfig{File: path, Text: text}}).load)
		if err := l.Write(context.Background(), Record{Event: EventQueued}); err == nil || !strings.Contains(err.Error(), "text") {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("written with a wrong text")
	}
}

func TestLogTellsWriteFailure(t *testing.T) {
	skipNotUnix(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l := New("cli", (&fakeConfig{cfg: settings.AuditConfig{File: path}}).load)
	err := l.Write(context.Background(), Record{Event: EventQueued})
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("%v", err)
	}
	if err := l.Check(); err == nil {
		t.Error("Check passes a 0644 file")
	}
}

func TestLogOthersCanWriteSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l := New("cli", (&fakeConfig{cfg: settings.AuditConfig{OthersCanWrite: true}}).load)
	for _, err := range []error{l.Write(context.Background(), Record{Event: EventQueued}), l.Check()} {
		if err == nil || !strings.Contains(err.Error(), "[audit] file") {
			t.Errorf("not told: %v", err)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("written")
	}
}

func TestHideNonStringLongValues(t *testing.T) {
	for name, f := range map[string]Field{
		"marked map":     Changed("custom_fields.9", nil, map[string]any{"text_value": "TOPSECRET"}).AsLong(),
		"raw object":     Changed("notes", nil, json.RawMessage(`{"html":"TOPSECRET"}`)),
		"string slice":   Changed("html_text", nil, []string{"TOPSECRET"}),
		"struct":         Changed("body", nil, struct{ Body string }{"TOPSECRET"}),
		"raw string":     Changed("notes", nil, json.RawMessage(`"TOPSECRET"`)),
		"before, marked": Removed("x", []any{"TOPSECRET"}).AsLong(),
	} {
		_, b := encodeMap(t, Record{Event: EventQueued, Changes: []Field{f}}, settings.AuditTextHide)
		if strings.Contains(string(b), "TOPSECRET") || !strings.Contains(string(b), `"hidden":true`) {
			t.Errorf("%s: %s", name, b)
		}
	}
	// null stays null
	m, _ := encodeMap(t, Record{Event: EventQueued, Changes: []Field{Changed("notes", nil, "x")}}, settings.AuditTextHide)
	if v, ok := m["changes"].(map[string]any)["notes"].(map[string]any)["before"]; !ok || v != nil {
		t.Errorf("null: %v", v)
	}
}

func TestRedactOldPATAndNote(t *testing.T) {
	_, b := encodeMap(t, Record{Event: EventResult, Note: "token 0/0123456789abcdef0123456789abcdef used",
		Reason: &Reason{Code: "other", Message: "Bearer: x"}}, "")
	if strings.Contains(string(b), "0123456789abcdef") {
		t.Errorf("%s", b)
	}
}

func TestNilLog(t *testing.T) {
	var l *Log
	if l.Write(context.Background(), Record{}) != nil || l.Check() != nil || l.Entry() != "" {
		t.Error("nil Log")
	}
	l.SetEntry("x")
}

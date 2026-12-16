package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// asagao watch (Issue #279, design.md 10 章).

// runWatch runs the CLI with watch's hooks, its output into out (a buffer when nil).
func runWatch(t *testing.T, hooks *watchHooks, out ioWriter, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	a := &app{wiring: testWiring(), baseURL: unreachableAsana(t), watch: hooks}
	cmd := newRoot(a)
	var b, errOut bytes.Buffer
	if out == nil {
		out = &b
	}
	cmd.SetOut(out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return b.String(), errOut.String(), err
}

type ioWriter interface{ Write([]byte) (int, error) }

// watchLines reads the --jsonl output, one watchLine a line.
func watchLines(t *testing.T, out string) []watchLine {
	t.Helper()
	var lines []watchLine
	for _, s := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if s == "" {
			continue
		}
		var l watchLine
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			t.Fatalf("line %q: %v", s, err)
		}
		lines = append(lines, l)
	}
	return lines
}

// newestSeq is the newest seq of the local activity.
func newestSeq(t *testing.T) int64 {
	t.Helper()
	out, _ := mustRun(t, "--json", "local", "activity", "--limit", "1")
	return decode[usecase.LocalActivityPage](t, out).NextAfter
}

// 1: --once --after n prints the rows after n, oldest first, with source and no text.
func TestWatchOnceAfter(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "task", "create", "NAME-MARK", "--local-only")
	mustRun(t, "--json", "local", "comment", "t1", "BODY-MARK")
	mustRun(t, "--json", "local", "comment", "t2", "BODY-MARK")
	newest := newestSeq(t)

	out, errOut, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--after", seqText(newest-2))
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	lines := watchLines(t, out)
	if len(lines) != 2 || lines[0].Seq != newest-1 || lines[1].Seq != newest {
		t.Fatalf("lines %+v", lines)
	}
	for _, l := range lines {
		if l.Source != "local" || l.Op != "add_comment" || l.By != "cli" || l.TaskGID == "" || l.After != nil {
			t.Errorf("line %+v", l)
		}
	}
	if strings.Contains(out, "MARK") || errOut != "" {
		t.Errorf("a name or a text is out, or stderr written:\n%s\n%s", out, errOut)
	}

	text, errOut, err := runWatch(t, nil, nil, "watch", "--once", "--after", seqText(newest-1))
	if err != nil || !strings.Contains(text, "#"+seqText(newest)+"  ") || strings.Contains(text, "#"+seqText(newest-1)+" ") ||
		!strings.Contains(text, "コメント") {
		t.Fatalf("as lines: %v\n%s%s", err, text, errOut)
	}
}

// countingSource counts the reads of the activity.
type countingSource struct {
	watchSource
	reads atomic.Int32
}

func (c *countingSource) LocalActivity(ctx context.Context, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
	c.reads.Add(1)
	return c.watchSource.LocalActivity(ctx, in)
}

// 2: a write while waiting comes out at the next look, alone; the activity is not read
// while the revision stays.
func TestWatchWaitsForRevision(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "local", "comment", "t1", "first")
	newest := newestSeq(t)

	src := &countingSource{}
	waits := 0
	hooks := &watchHooks{
		source: func(s watchSource) watchSource { src.watchSource = s; return src },
		wait: func(ctx context.Context, d time.Duration) error {
			waits++
			if d != 2*time.Second {
				t.Errorf("waits %s", d)
			}
			switch waits {
			case 1:
				if n := src.reads.Load(); n != 1 {
					t.Errorf("reads after the first look: %d", n)
				}
			case 2: // nothing changed since the first wait
				if n := src.reads.Load(); n != 1 {
					t.Errorf("read again with the revision unchanged: %d", n)
				}
				mustRun(t, "--json", "local", "comment", "t2", "second")
			default:
				return context.Canceled
			}
			return nil
		},
	}
	out, errOut, err := runWatch(t, hooks, nil, "watch", "--jsonl", "--after", seqText(newest))
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	lines := watchLines(t, out)
	if len(lines) != 1 || lines[0].Seq != newest+1 || lines[0].TaskGID != "t2" {
		t.Fatalf("lines %+v", lines)
	}
	if n := src.reads.Load(); n != 2 || waits != 3 {
		t.Errorf("reads %d, waits %d", n, waits)
	}
}

// 3: rows dropped before they were read: a gap first, then every row kept, once each.
func TestWatchGap(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	g, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, desk.ByTUI, now)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 600 {
		name := "t" + strings.Repeat("x", i%3+1)
		if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{Name: &name}, desk.ByTUI, now.Add(time.Duration(i+1)*time.Second), nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()

	out, errOut, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--after", "1")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	lines := watchLines(t, out)
	if len(lines) != desk.ActivityKept+1 || lines[0].Op != "gap" || lines[0].After == nil || *lines[0].After != 1 ||
		lines[0].Seq != 0 || lines[0].At == "" {
		t.Fatalf("%d lines, first %+v", len(lines), lines[0])
	}
	seen := map[int64]bool{}
	for i, l := range lines[1:] {
		if l.Op == "gap" || seen[l.Seq] || (i > 0 && l.Seq != lines[i].Seq+1) {
			t.Fatalf("line %d %+v after %+v", i+1, l, lines[i])
		}
		seen[l.Seq] = true
	}
	if last := lines[len(lines)-1].Seq; last != newestSeq(t) {
		t.Errorf("last %d", last)
	}

	// pages of 100: has_more is read on (5 pages in one look), the gap first and once
	src := &smallPages{limit: 100}
	hooks := &watchHooks{source: func(s watchSource) watchSource { src.watchSource = s; return src }}
	out2, errOut, err := runWatch(t, hooks, nil, "watch", "--jsonl", "--once", "--after", "1")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	_, rest, _ := strings.Cut(out, "\n") // (the gap's at is the time it was seen)
	first, rest2, _ := strings.Cut(out2, "\n")
	if rest2 != rest || !strings.Contains(first, `"op":"gap"`) || strings.Count(out2, `"gap"`) != 1 || src.reads != 5 {
		t.Errorf("pages of 100: %d reads, the same lines %v", src.reads, rest2 == rest)
	}
}

// smallPages reads the activity in pages of limit, counting the reads.
type smallPages struct {
	watchSource
	limit, reads int
}

func (s *smallPages) LocalActivity(ctx context.Context, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
	s.reads++
	in.Limit = min(in.Limit, s.limit)
	return s.watchSource.LocalActivity(ctx, in)
}

// 4: without a state file, from now, the file written at once; the next run goes on from it.
func TestWatchStateFromNow(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "local", "comment", "t1", "old")
	newest := newestSeq(t)
	state := filepath.Join(t.TempDir(), "w.json")

	out, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state)
	if err != nil || out != "" {
		t.Fatalf("from now: %v %q", err, out)
	}
	if b, err := os.ReadFile(state); err != nil || string(b) != `{"asana":0,"local":`+seqText(newest)+"}\n" {
		t.Fatalf("state %q %v", b, err)
	}
	if fi, _ := os.Stat(state); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	mustRun(t, "--json", "local", "comment", "t1", "new")
	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state)
	if lines := watchLines(t, out); err != nil || len(lines) != 1 || lines[0].Seq != newest+1 {
		t.Fatalf("go on: %v %+v", err, lines)
	}
	if b, _ := os.ReadFile(state); string(b) != `{"asana":0,"local":`+seqText(newest+1)+"}\n" {
		t.Fatalf("state %q", b)
	}
}

// failWriter refuses every write, as a pipe whose reader is gone.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, syscall.EPIPE }

// 5: when the lines cannot be written, where it was is not saved.
func TestWatchWriteFailedNotSaved(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "local", "comment", "t1", "x")
	state := filepath.Join(t.TempDir(), "w.json")
	if err := os.WriteFile(state, []byte(`{"local":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, jsonl := range []bool{true, false} {
		args := []string{"watch", "--once", "--source", "local", "--state", state}
		if jsonl {
			args = append(args, "--jsonl")
		}
		if _, _, err := runWatch(t, nil, failWriter{}, args...); !errors.Is(err, syscall.EPIPE) {
			t.Errorf("jsonl %v: %v", jsonl, err)
		}
		if b, _ := os.ReadFile(state); string(b) != `{"local":0}` {
			t.Errorf("jsonl %v: saved %q", jsonl, b)
		}
	}
}

// 6: a bare number and unknown keys are read, the keys kept; broken files refused.
func TestWatchStateFiles(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "local", "comment", "t1", "x")
	newest := newestSeq(t)
	dir := t.TempDir()

	bare := filepath.Join(dir, "bare")
	must(t, os.WriteFile(bare, []byte(seqText(newest-1)+"\n"), 0o600))
	out, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--state", bare)
	if lines := watchLines(t, out); err != nil || len(lines) != 1 || lines[0].Seq != newest {
		t.Fatalf("bare: %v %+v", err, lines)
	}
	if b, _ := os.ReadFile(bare); string(b) != `{"local":`+seqText(newest)+"}\n" {
		t.Errorf("bare written %q", b)
	}

	keys := filepath.Join(dir, "keys")
	must(t, os.WriteFile(keys, []byte(`{"local":`+seqText(newest-1)+`,"asana":17,"later":{"x":[1]}}`), 0o600))
	if _, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--state", keys); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	b, _ := os.ReadFile(keys)
	if err := json.Unmarshal(b, &got); err != nil || got["asana"] != float64(17) || got["later"] == nil ||
		got["local"] != float64(newest) {
		t.Errorf("keys written %s", b)
	}

	for name, body := range map[string]string{
		"broken": `{"local":`, "neg": `{"local":-1}`, "negbare": "-3", "float": `{"local":1.5}`,
		"str": `{"local":"1"}`, "array": `[1]`, "other": `{"model":"x"}`,
		"asanaobj": `{"asana":{"token":"secret"},"name":"my config"}`, "asanastr": `{"asana":"1"}`, "asananeg": `{"local":1,"asana":-2}`,
		"large": `{"local":1,"x":"` + strings.Repeat("a", watchStateMax) + `"}`,
	} {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(body), 0o600))
		if out, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", p); err == nil || out != "" {
			t.Errorf("%s accepted: %q", name, out)
		}
		if b, _ := os.ReadFile(p); string(b) != body {
			t.Errorf("%s rewritten", name)
		}
		if _, err := os.Lstat(p + ".lock"); err == nil {
			t.Errorf("%s: the lock file made for it is left", name)
		}
	}

	// an unknown key with < > & keeps its size when written back (read again next time)
	html := filepath.Join(dir, "html")
	must(t, os.WriteFile(html, []byte(`{"local":`+seqText(newest-1)+`,"x":"`+strings.Repeat("<", watchStateMax-60)+`"}`), 0o600))
	for range 2 {
		if _, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", html); err != nil {
			t.Fatalf("html: %v", err)
		}
	}
}

// 7: a second watch on the same state file is refused by the lock.
func TestWatchStateLocked(t *testing.T) {
	deskCLIEnv(t)
	state := filepath.Join(t.TempDir(), "w.json")
	s, _, _, err := openWatchState(state)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state)
	if err == nil || !strings.Contains(err.Error(), "ほかの watch") {
		t.Fatalf("second watch: %v", err)
	}
	s.close()
	if _, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state); err != nil {
		t.Fatalf("after the first closed: %v", err)
	}
}

// 8: by with newlines, control characters and a long name stays one line, cleaned and cut.
func TestWatchByCleaned(t *testing.T) {
	path := deskCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	rlo := string(rune(0x202e)) // (right-to-left override)
	by := "mcp:evil\n{\"source\":\"x\"}\u009b31m" + rlo + "\x1b[2J" + strings.Repeat("長", 100)
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "t"}, by, time.Now()); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	out, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--after", "0")
	if err != nil {
		t.Fatal(err)
	}
	// (the task and the local project made for it)
	if strings.Count(out, "\n") != 2 {
		t.Fatalf("not one line each: %q", out)
	}
	for _, r := range []string{"\u009b", rlo, "\x1b"} {
		if strings.Contains(out, r) {
			t.Errorf("%q raw in %q", r, out)
		}
	}
	for _, l := range watchLines(t, out) {
		if n := utf8.RuneCountInString(l.By); n > 64 || !strings.HasPrefix(l.By, "mcp:evil") || l.Source != "local" {
			t.Errorf("by %q (%d)", l.By, n)
		}
	}
}

// 8b: --after with --state replaces local only; links, FIFOs and other JSON are refused.
func TestWatchStateAfterAndRefusals(t *testing.T) {
	deskCLIEnv(t)
	for range 4 {
		mustRun(t, "--json", "local", "comment", "t1", "x")
	}
	newest := newestSeq(t)
	dir := t.TempDir()
	state := filepath.Join(dir, "w.json")
	must(t, os.WriteFile(state, []byte(`{"local":0,"asana":17}`), 0o600))
	out, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--after", seqText(newest-1), "--state", state)
	if lines := watchLines(t, out); err != nil || len(lines) != 1 || lines[0].Seq != newest {
		t.Fatalf("--after over the file: %v %+v", err, lines)
	}
	var got map[string]int64
	b, _ := os.ReadFile(state)
	if err := json.Unmarshal(b, &got); err != nil || got["asana"] != 17 || got["local"] != newest {
		t.Fatalf("state %s", b)
	}

	target := filepath.Join(dir, "target")
	must(t, os.WriteFile(target, []byte(`{"local":1}`), 0o600))
	link := filepath.Join(dir, "link")
	must(t, os.Symlink(target, link))
	fifo := filepath.Join(dir, "fifo")
	must(t, syscall.Mkfifo(fifo, 0o600))
	lockLink := filepath.Join(dir, "ll")
	must(t, os.Symlink(target, lockLink+".lock"))
	for _, p := range []string{link, fifo, dir, lockLink} {
		done := make(chan error, 1)
		go func() {
			_, _, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", p)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s accepted", p)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s hangs", p)
		}
	}
	if b, _ := os.ReadFile(target); string(b) != `{"local":1}` {
		t.Errorf("the link's target was written: %q", b)
	}
}

// 9: a wrong --interval or a negative --after is refused before the store is opened.
func TestWatchFlagsRefused(t *testing.T) {
	deskCLIEnv(t)
	for _, args := range [][]string{{"--interval", "0s"}, {"--interval", "2m"}, {"--interval", "999ms"}, {"--after", "-1"}} {
		w := testWiring()
		w.OpenStore = func(context.Context, string) (*Local, error) {
			t.Errorf("%v opened the store", args)
			return nil, errors.New("no")
		}
		cmd := newRoot(&app{wiring: w, baseURL: unreachableAsana(t)})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"watch", "--once"}, args...))
		if err := cmd.ExecuteContext(context.Background()); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

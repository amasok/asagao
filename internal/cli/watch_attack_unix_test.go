//go:build unix

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// Attack tests of asagao watch (Issue #279 stage 1): failing reads, a replaced store,
// Ctrl-C, paging, hostile text and the --state file.

// fakeWatchSource is a watchSource driven by functions.
type fakeWatchSource struct {
	rev      func(call int) (int64, error)
	activity func(call int, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error)
	revCalls int
	actCalls int
	afters   []int64
	limits   []int
}

func (f *fakeWatchSource) DeskRev(context.Context) (int64, error) {
	f.revCalls++
	return f.rev(f.revCalls)
}

func (f *fakeWatchSource) LocalActivity(_ context.Context, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
	f.actCalls++
	if in.After != nil {
		f.afters = append(f.afters, *in.After)
	}
	f.limits = append(f.limits, in.Limit)
	return f.activity(f.actCalls, in)
}

type watchRig struct {
	w      *watcher
	out    *bytes.Buffer
	errOut *bytes.Buffer
}

func newWatchRig(src watchSource, jsonl, once bool) *watchRig {
	r := &watchRig{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	r.w = &watcher{
		src: src, jsonl: jsonl, once: once, interval: 2 * time.Second,
		lang: i18n.Ja, loc: time.UTC, hooks: &watchHooks{},
		out: r.out, errOut: r.errOut,
	}
	return r
}

var errBoom = errors.New("boom")

func emptyPage(next int64) usecase.LocalActivityPage {
	return usecase.LocalActivityPage{NextAfter: next}
}

// 1: failed reads print one line each and go on; the 30th in a row ends watch.
func TestWatchAttackFailuresGiveUp(t *testing.T) {
	src := &fakeWatchSource{
		rev:      func(int) (int64, error) { return 0, errBoom },
		activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) { return emptyPage(5), nil },
	}
	r := newWatchRig(src, true, false)
	waits := 0
	r.w.hooks.wait = func(context.Context, time.Duration) error { waits++; return nil }
	r.w.cursor = 5
	err := r.w.run(context.Background(), true)
	if err == nil || !strings.Contains(err.Error(), "30") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err %v", err)
	}
	if src.revCalls != watchMaxFailures {
		t.Errorf("reads %d", src.revCalls)
	}
	if n := strings.Count(r.errOut.String(), "\n"); n != watchMaxFailures-1 {
		t.Errorf("stderr lines %d: %q", n, r.errOut.String())
	}
	if waits != watchMaxFailures-1 {
		t.Errorf("waits %d", waits)
	}
	if r.out.Len() != 0 {
		t.Errorf("stdout %q", r.out.String())
	}
}

// 1b: a success in between counts from 0 again (29 + ok + 29 does not end; 30 more does).
func TestWatchAttackFailuresReset(t *testing.T) {
	phase := func(call int) bool { // true: fail
		switch {
		case call <= 29:
			return true
		case call == 30:
			return false
		case call <= 59:
			return true
		case call == 60:
			return false
		}
		return true
	}
	rev := int64(0)
	src := &fakeWatchSource{
		rev: func(call int) (int64, error) {
			if phase(call) {
				return 0, errBoom
			}
			rev++ // a new revision each success: the activity is read
			return rev, nil
		},
		activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) { return emptyPage(5), nil },
	}
	r := newWatchRig(src, true, false)
	r.w.hooks.wait = func(context.Context, time.Duration) error { return nil }
	r.w.cursor = 5
	err := r.w.run(context.Background(), true)
	if err == nil {
		t.Fatal("never gave up")
	}
	// 29 + ok + 29 + ok + 30 failures = 90 reads.
	if src.revCalls != 90 {
		t.Errorf("gave up after %d reads, want 90", src.revCalls)
	}
}

// 1c: a failing activity read (second page) does not move the cursor past what was
// printed, nor the state; the failed page is read again and no seq is lost or doubled.
func TestWatchAttackReadFailureKeepsCursorAndState(t *testing.T) {
	state := filepath.Join(t.TempDir(), "w.json")
	must(t, os.WriteFile(state, []byte(`{"local":5}`), 0o600))
	s, local, found, err := openWatchState(state)
	if err != nil || !found || local != 5 {
		t.Fatalf("open %v %d %v", err, local, found)
	}
	defer s.close()

	src := &fakeWatchSource{rev: func(int) (int64, error) { return 1, nil }}
	src.activity = func(call int, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
		switch call {
		case 1: // page 1 ok, more follow
			return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{{Seq: 7, Op: "a"}, {Seq: 6, Op: "a"}}, NextAfter: 7, HasMore: true}, nil
		case 2:
			return usecase.LocalActivityPage{}, errBoom
		default: // the retry, from 7
			if *in.After != 7 {
				t.Errorf("retry after %d", *in.After)
			}
			return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{{Seq: 8, Op: "a"}}, NextAfter: 8}, nil
		}
	}
	r := newWatchRig(src, true, false)
	r.w.state, r.w.cursor = s, local
	waits := 0
	r.w.hooks.wait = func(context.Context, time.Duration) error {
		waits++
		if waits == 1 {
			if b, _ := os.ReadFile(state); string(b) != `{"local":7}`+"\n" {
				t.Errorf("state after the failed page %q", b)
			}
			if r.w.cursor != 7 {
				t.Errorf("cursor %d", r.w.cursor)
			}
		}
		if waits >= 2 {
			return context.Canceled
		}
		return nil
	}
	if err := r.w.run(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for _, l := range watchLines(t, r.out.String()) {
		seqs = append(seqs, l.Seq)
	}
	if len(seqs) != 3 || seqs[0] != 6 || seqs[1] != 7 || seqs[2] != 8 {
		t.Errorf("seqs %v", seqs)
	}
	if n := strings.Count(r.errOut.String(), "\n"); n != 1 {
		t.Errorf("stderr %q", r.errOut.String())
	}
}

// 1d: a read failing from the very first look leaves the state file as it was.
func TestWatchAttackFailureStateUntouched(t *testing.T) {
	state := filepath.Join(t.TempDir(), "w.json")
	const body = `{"local":5,"asana":3}`
	must(t, os.WriteFile(state, []byte(body), 0o600))
	s, local, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	src := &fakeWatchSource{
		rev: func(int) (int64, error) { return 1, nil },
		activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
			return usecase.LocalActivityPage{}, errBoom
		},
	}
	r := newWatchRig(src, true, false)
	r.w.state, r.w.cursor = s, local
	r.w.hooks.wait = func(context.Context, time.Duration) error { return nil }
	if err := r.w.run(context.Background(), true); err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(state); string(b) != body || r.w.cursor != 5 {
		t.Errorf("state %q cursor %d", b, r.w.cursor)
	}
}

// 1e: --once with a failing read returns the error (it does not report success).
func TestWatchAttackOnceFailure(t *testing.T) {
	src := &fakeWatchSource{rev: func(int) (int64, error) { return 0, errBoom }}
	r := newWatchRig(src, true, true)
	r.w.hooks.wait = func(context.Context, time.Duration) error { return nil }
	done := make(chan error, 1)
	go func() { done <- r.w.run(context.Background(), true) }()
	select {
	case err := <-done:
		// accepted behaviours: end with an error, or give up after 30; it must not return nil.
		if err == nil {
			t.Error("--once returned nil after a failed read")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("--once with a failing source does not end")
	}
}

// 2: the store replaced is noticed at the one-minute check (the clock from hooks.now).
func TestWatchAttackStoreMovedByClock(t *testing.T) {
	src := &fakeWatchSource{
		rev:      func(int) (int64, error) { return 1, nil },
		activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) { return emptyPage(0), nil },
	}
	r := newWatchRig(src, true, false)
	clock := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	r.w.hooks.now = func() time.Time { return clock }
	waits, checks := 0, 0
	r.w.hooks.wait = func(context.Context, time.Duration) error {
		waits++
		clock = clock.Add(30 * time.Second)
		return nil
	}
	r.w.moved = func() error {
		checks++
		if checks == 1 {
			return nil // (not replaced yet)
		}
		return errors.New("moved")
	}
	err := r.w.run(context.Background(), true)
	if err == nil || err.Error() != "moved" {
		t.Fatalf("err %v", err)
	}
	// first check at 60s (after 2 waits), second at 120s (after 4 waits).
	if checks != 2 || waits != 4 {
		t.Errorf("checks %d waits %d", checks, waits)
	}
}

// 2b: through the command, a store file replaced is an error, even when reads succeed.
func TestWatchAttackStoreReplacedEndToEnd(t *testing.T) {
	path := deskCLIEnv(t)
	mustRun(t, "--json", "local", "comment", "t1", "x")
	clock := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	waits := 0
	hooks := &watchHooks{
		now: func() time.Time { return clock },
		wait: func(context.Context, time.Duration) error {
			waits++
			if waits > 10 {
				return context.Canceled
			}
			if waits == 1 {
				b, err := os.ReadFile(path)
				must(t, err)
				must(t, os.Remove(path))
				must(t, os.WriteFile(path, b, 0o600)) // a new file (another inode)
			}
			clock = clock.Add(61 * time.Second)
			return nil
		},
	}
	_, _, err := runWatch(t, hooks, nil, "watch", "--jsonl", "--after", "0")
	if err == nil || !strings.Contains(err.Error(), "store") {
		t.Fatalf("err %v (waits %d)", err, waits)
	}
}

// 2c: no replacement, the clock far ahead: watch goes on.
func TestWatchAttackStoreNotReplaced(t *testing.T) {
	deskCLIEnv(t)
	clock := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	waits := 0
	hooks := &watchHooks{
		now: func() time.Time { return clock },
		wait: func(context.Context, time.Duration) error {
			waits++
			clock = clock.Add(2 * time.Hour)
			if waits > 3 {
				return context.Canceled
			}
			return nil
		},
	}
	if _, _, err := runWatch(t, hooks, nil, "watch", "--jsonl"); err != nil {
		t.Fatalf("err %v", err)
	}
}

// 3: Ctrl-C while paging ends with nil; the pages printed are saved.
func TestWatchAttackCancelDuringPaging(t *testing.T) {
	state := filepath.Join(t.TempDir(), "w.json")
	s, _, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := &fakeWatchSource{rev: func(int) (int64, error) { return 1, nil }}
	src.activity = func(call int, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
		if call == 1 {
			return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{{Seq: 3, Op: "a"}, {Seq: 2, Op: "a"}, {Seq: 1, Op: "a"}}, NextAfter: 3, HasMore: true}, nil
		}
		cancel() // Ctrl-C while the second page is read
		return usecase.LocalActivityPage{}, ctx.Err()
	}
	r := newWatchRig(src, true, false)
	r.w.state = s
	if err := r.w.run(ctx, true); err != nil {
		t.Fatalf("Ctrl-C returned %v", err)
	}
	if b, _ := os.ReadFile(state); string(b) != `{"local":3}`+"\n" {
		t.Errorf("state %q", b)
	}
	if n := len(watchLines(t, r.out.String())); n != 3 {
		t.Errorf("printed %d", n)
	}
	if r.errOut.Len() != 0 {
		t.Errorf("stderr after Ctrl-C: %q", r.errOut.String())
	}
}

// 3b: Ctrl-C during the very first read (from now) is quiet, no state written.
func TestWatchAttackCancelFirstRead(t *testing.T) {
	state := filepath.Join(t.TempDir(), "w.json")
	s, _, found, err := openWatchState(state)
	must(t, err)
	defer s.close()
	ctx, cancel := context.WithCancel(context.Background())
	src := &fakeWatchSource{
		rev: func(int) (int64, error) { return 1, nil },
		activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
			cancel()
			return usecase.LocalActivityPage{}, ctx.Err()
		},
	}
	r := newWatchRig(src, true, false)
	r.w.state = s
	if err := r.w.run(ctx, found); err != nil {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(state); err == nil {
		t.Error("state written")
	}
}

// 3c: Ctrl-C while DeskRev fails is not counted as a failure, and nil comes back.
func TestWatchAttackCancelDuringFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	src := &fakeWatchSource{rev: func(int) (int64, error) { cancel(); return 0, ctx.Err() }}
	r := newWatchRig(src, true, false)
	if err := r.w.run(ctx, true); err != nil {
		t.Fatalf("err %v", err)
	}
	if r.errOut.Len() != 0 {
		t.Errorf("stderr %q", r.errOut.String())
	}
}

// 4: has_more pages are read to the end, each seq once, oldest first; the limit is the
// maximum and each read starts after the last page's NextAfter.
func TestWatchAttackPaging(t *testing.T) {
	const total = 7
	src := &fakeWatchSource{rev: func(int) (int64, error) { return 1, nil }}
	src.activity = func(_ int, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
		from := *in.After
		hi := min(from+3, total)
		var items []usecase.LocalActivityItem
		for s := hi; s > from; s-- { // newest first
			items = append(items, usecase.LocalActivityItem{Seq: s, Op: "update_task", TaskGID: "t"})
		}
		return usecase.LocalActivityPage{Items: items, NextAfter: hi, HasMore: hi < total}, nil
	}
	r := newWatchRig(src, true, true)
	if err := r.w.run(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	lines := watchLines(t, r.out.String())
	if len(lines) != total {
		t.Fatalf("%d lines", len(lines))
	}
	for i, l := range lines {
		if l.Seq != int64(i+1) {
			t.Errorf("line %d seq %d", i, l.Seq)
		}
	}
	if len(src.afters) != 3 || src.afters[0] != 0 || src.afters[1] != 3 || src.afters[2] != 6 {
		t.Errorf("afters %v", src.afters)
	}
	for _, l := range src.limits {
		if l != usecase.LocalActivityMaxLimit {
			t.Errorf("limit %d", l)
		}
	}
	if r.w.cursor != total {
		t.Errorf("cursor %d", r.w.cursor)
	}
}

// 4b: a gap in a middle page prints its gap line where it is, with the page's After.
func TestWatchAttackGapInSecondPage(t *testing.T) {
	src := &fakeWatchSource{rev: func(int) (int64, error) { return 1, nil }}
	src.activity = func(call int, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
		if call == 1 {
			return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{{Seq: 2, Op: "a"}, {Seq: 1, Op: "a"}}, NextAfter: 2, HasMore: true}, nil
		}
		return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{{Seq: 9, Op: "a"}}, NextAfter: 9, Gap: true}, nil
	}
	r := newWatchRig(src, true, true)
	r.w.hooks.now = func() time.Time { return time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC) }
	must(t, r.w.run(context.Background(), true))
	lines := watchLines(t, r.out.String())
	if len(lines) != 4 || lines[2].Op != "gap" || lines[2].After == nil || *lines[2].After != 2 || lines[3].Seq != 9 {
		t.Fatalf("lines %+v", lines)
	}
	if lines[2].At != "2026-12-16T09:00:00Z" {
		t.Errorf("gap at %q", lines[2].At)
	}
}

// 4c: hostile by / gids stay one escaped line each in --jsonl.
func TestWatchAttackJSONLHostileText(t *testing.T) {
	hostile := "a\u0085b\u009b31m‮  \x1b[2J\x07\r\n{\"source\":\"x\"}\x00" + string(rune(0x200b)) + string(rune(0xfeff)) + "\"\\"
	src := &fakeWatchSource{rev: func(int) (int64, error) { return 1, nil }}
	src.activity = func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
		return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{
			{Seq: 2, Op: "op" + hostile, By: hostile, TaskGID: hostile, SectionGID: hostile, ProjectGID: hostile, At: hostile},
			{Seq: 1, Op: "x", By: hostile},
		}, NextAfter: 2}, nil
	}
	r := newWatchRig(src, true, true)
	must(t, r.w.run(context.Background(), true))
	out := r.out.String()
	if n := strings.Count(out, "\n"); n != 2 {
		t.Fatalf("%d newlines in %q", n, out)
	}
	for _, c := range []string{"\u0085", "\u009b", "‮", " ", " ", "\x1b", "\x07", "\r", "\x00"} {
		if strings.Contains(out, c) {
			t.Errorf("%q raw in %q", c, out)
		}
	}
	for _, l := range watchLines(t, out) {
		if l.Source != "local" {
			t.Errorf("source %q", l.Source)
		}
	}
	if r.errOut.Len() != 0 {
		t.Errorf("stderr %q", r.errOut.String())
	}
}

// 5: the lines for a person: items as activity lines, the gap as "-- ...", cleaned.
func TestWatchAttackTextLines(t *testing.T) {
	src := &fakeWatchSource{rev: func(int) (int64, error) { return 1, nil }}
	src.activity = func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
		return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{
			{Seq: 5, Op: "add_comment", TaskGID: "t1", By: "mcp:x\x1b[2J\u009b31m"},
			{Seq: 4, Op: "add_comment", TaskGID: "t1", By: "cli"},
		}, NextAfter: 5, Gap: true}, nil
	}
	r := newWatchRig(src, false, true)
	must(t, r.w.run(context.Background(), true))
	out := r.out.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "-- ") {
		t.Fatalf("lines %q", lines)
	}
	if strings.Index(out, "#4") > strings.Index(out, "#5") || !strings.Contains(out, "#4") {
		t.Errorf("not oldest first: %q", out)
	}
	if strings.ContainsAny(out, "\x1b\u009b") {
		t.Errorf("control characters out: %q", out)
	}
	if r.errOut.Len() != 0 {
		t.Errorf("--once wrote stderr: %q", r.errOut.String())
	}
}

// 5b: the start line goes to stderr only for a person, not --jsonl nor --once.
func TestWatchAttackStartLine(t *testing.T) {
	for _, c := range []struct {
		jsonl, once, want bool
	}{{false, false, true}, {true, false, false}, {false, true, false}, {true, true, false}} {
		src := &fakeWatchSource{
			rev:      func(int) (int64, error) { return 1, nil },
			activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) { return emptyPage(42), nil },
		}
		r := newWatchRig(src, c.jsonl, c.once)
		r.w.cursor = 42
		r.w.hooks.wait = func(context.Context, time.Duration) error { return context.Canceled }
		must(t, r.w.run(context.Background(), true))
		got := r.errOut.String()
		if c.want != (got != "") || (c.want && (!strings.Contains(got, "#42") || strings.Count(got, "\n") != 1)) {
			t.Errorf("%+v: stderr %q", c, got)
		}
		if r.out.Len() != 0 {
			t.Errorf("%+v: stdout %q", c, r.out.String())
		}
	}
}

// 5c: from now (not found) reads the newest row only, sets the cursor, and saves it at once.
func TestWatchAttackFromNowSavesAtOnce(t *testing.T) {
	state := filepath.Join(t.TempDir(), "w.json")
	s, _, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	src := &fakeWatchSource{
		rev: func(int) (int64, error) { return 1, nil },
		activity: func(int, usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
			return usecase.LocalActivityPage{Items: []usecase.LocalActivityItem{{Seq: 77, Op: "a"}}, NextAfter: 77}, nil
		},
	}
	r := newWatchRig(src, true, true)
	r.w.state = s
	must(t, r.w.run(context.Background(), false))
	if b, _ := os.ReadFile(state); string(b) != `{"local":77}`+"\n" {
		t.Errorf("state %q", b)
	}
	if src.limits[0] != 1 {
		t.Errorf("first read limit %d", src.limits[0])
	}
}

// 6: the size of the state file: 4096 bytes are read, 4097 refused and left alone.
func TestWatchAttackStateSizeBoundary(t *testing.T) {
	dir := t.TempDir()
	base := `{"local":9}`
	ok := base + strings.Repeat(" ", watchStateMax-len(base))
	if len(ok) != 4096 {
		t.Fatal("setup")
	}
	p := filepath.Join(dir, "ok")
	must(t, os.WriteFile(p, []byte(ok), 0o600))
	s, local, found, err := openWatchState(p)
	if err != nil || !found || local != 9 {
		t.Fatalf("4096: %v %d %v", err, local, found)
	}
	s.close()

	big := ok + " "
	q := filepath.Join(dir, "big")
	must(t, os.WriteFile(q, []byte(big), 0o600))
	if _, _, _, err := openWatchState(q); err == nil {
		t.Fatal("4097 accepted")
	}
	if b, _ := os.ReadFile(q); string(b) != big {
		t.Error("4097 rewritten")
	}
	// the lock of a refused file is let go.
	must(t, os.WriteFile(q, []byte(`{"local":1}`), 0o600))
	s3, _, _, err := openWatchState(q)
	if err != nil {
		t.Fatalf("lock of the refused file was kept: %v", err)
	}
	s3.close()
}

// 6b: a file saved is 0600 even when it was 0644; the lock file is 0600 too.
func TestWatchAttackStateModes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "w.json")
	must(t, os.WriteFile(p, []byte(`{"local":1}`), 0o644))
	must(t, os.Chmod(p, 0o644))
	s, _, _, err := openWatchState(p)
	must(t, err)
	must(t, s.save(map[string]int64{watchStateLocal: 2}))
	s.close()
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("state mode %v %v", fi.Mode(), err)
	}
	if fi, err := os.Stat(p + ".lock"); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("lock mode %v %v", fi.Mode(), err)
	}
	n := filepath.Join(dir, "n.json")
	s, _, found, err := openWatchState(n)
	if err != nil || found {
		t.Fatalf("new: %v %v", err, found)
	}
	must(t, s.save(map[string]int64{watchStateLocal: 1}))
	s.close()
	if fi, _ := os.Stat(n); fi.Mode().Perm() != 0o600 {
		t.Errorf("new state mode %v", fi.Mode())
	}
}

// 6c: save never writes through a symbolic link put in place after the open.
func TestWatchAttackSaveThroughLink(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "w.json")
	s, _, _, err := openWatchState(p)
	must(t, err)
	defer s.close()
	target := filepath.Join(dir, "target")
	must(t, os.WriteFile(target, []byte("KEEP"), 0o600))
	must(t, os.Symlink(target, p))
	_ = s.save(map[string]int64{watchStateLocal: 5}) // an error or a replaced link are both fine; the target must stay
	if b, _ := os.ReadFile(target); string(b) != "KEEP" {
		t.Errorf("target written: %q", b)
	}
}

// 6d: a lock file that is a folder does not block.
func TestWatchAttackLockNotRegular(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "w.json")
	must(t, os.Mkdir(p+".lock", 0o700))
	done := make(chan error, 1)
	go func() { _, _, _, err := openWatchState(p); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a folder as lock accepted")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("hangs")
	}
}

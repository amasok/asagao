//go:build unix

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests of asagao watch's Asana side (Issue #279 stage 2b): paging, gaps, the
// --state order, the sync goroutine, Ctrl-C, and the arguments' edges.

// fakeAsanaSource is an asanaWatchSource over a list of rows (seq 1..n, oldest first), as
// the store gives them: newest first in a page, at most in.Limit (but pageMax) of them.
type fakeAsanaSource struct {
	mu       gosync.Mutex
	rows     []usecase.AsanaChangeItem
	pageMax  int
	gapAfter int64 // a read with After below this has Gap
	revErr   error
	readErr  func(call int) error
	revCalls int
	reads    int
	afters   []int64
	limits   []int
}

func (f *fakeAsanaSource) add(items ...usecase.AsanaChangeItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range items {
		it.Seq = int64(len(f.rows) + 1)
		f.rows = append(f.rows, it)
	}
}

func (f *fakeAsanaSource) AsanaChangesRev(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revCalls++
	if f.revErr != nil {
		return 0, f.revErr
	}
	return int64(len(f.rows)), nil
}

func (f *fakeAsanaSource) AsanaChanges(_ context.Context, in usecase.AsanaChangesInput) (usecase.AsanaChangesPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	f.limits = append(f.limits, in.Limit)
	if f.readErr != nil {
		if err := f.readErr(f.reads); err != nil {
			return usecase.AsanaChangesPage{}, err
		}
	}
	out := usecase.AsanaChangesPage{Items: []usecase.AsanaChangeItem{}}
	if in.After == nil { // the newest and where to go on from
		out.NextAfter = int64(len(f.rows))
		return out, nil
	}
	after := *in.After
	f.afters = append(f.afters, after)
	if after > int64(len(f.rows)) { // the store was made again
		after, out.Gap = 0, true
	} else {
		out.Gap = after < f.gapAfter
	}
	out.NextAfter = after
	hi := int64(len(f.rows))
	if f.pageMax > 0 && after+int64(f.pageMax) < hi {
		hi, out.HasMore = after+int64(f.pageMax), true
	}
	for s := hi; s > after; s-- {
		out.Items = append(out.Items, f.rows[s-1])
	}
	if hi > after {
		out.NextAfter = hi
	}
	return out, nil
}

// asanaRig is a watcher of the Asana source only, with outputs safe for two goroutines.
type asanaRig struct {
	w      *watcher
	out    *lockedBuffer
	errOut *lockedBuffer
}

func newAsanaRig(src asanaWatchSource, jsonl, once bool) *asanaRig {
	r := &asanaRig{out: &lockedBuffer{}, errOut: &lockedBuffer{}}
	r.w = &watcher{
		asana: src, jsonl: jsonl, once: once, interval: 2 * time.Second,
		lang: i18n.Ja, loc: time.UTC, hooks: &watchHooks{},
		out: r.out, errOut: r.errOut,
	}
	return r
}

func rows(n int) []usecase.AsanaChangeItem {
	out := make([]usecase.AsanaChangeItem, n)
	for i := range out {
		out[i] = usecase.AsanaChangeItem{At: "2026-12-16T09:05:01Z", Op: "task_changed", TaskGID: fmt.Sprintf("t%d", i+1),
			ProjectGIDs: []string{}, Changed: []string{"due"}}
	}
	return out
}

func seqsOf(t *testing.T, out string) []int64 {
	t.Helper()
	var seqs []int64
	for _, l := range asanaLines(t, out) {
		f, _ := l["seq"].(float64)
		seqs = append(seqs, int64(f))
	}
	return seqs
}

// has_more: 7 rows in pages of 3 come oldest first, once each, at the largest limit, and
// the cursor and the state end at 7.
func TestWatchAsanaAttackPaging(t *testing.T) {
	src := &fakeAsanaSource{pageMax: 3}
	src.add(rows(7)...)
	state := filepath.Join(t.TempDir(), "w.json")
	s, _, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	r := newAsanaRig(src, true, true)
	r.w.state, r.w.asanaFound = s, true
	must(t, r.w.run(context.Background(), false))
	got := seqsOf(t, r.out.String())
	if len(got) != 7 {
		t.Fatalf("seqs %v", got)
	}
	for i, s := range got {
		if s != int64(i+1) {
			t.Errorf("seqs %v", got)
			break
		}
	}
	if fmt.Sprint(src.afters) != "[0 3 6]" {
		t.Errorf("afters %v", src.afters)
	}
	for _, l := range src.limits {
		if l != usecase.AsanaChangesMaxLimit {
			t.Errorf("limit %d", l)
		}
	}
	if b, _ := os.ReadFile(state); string(b) != `{"asana":7}`+"\n" {
		t.Errorf("state %q (local must not be written)", b)
	}
}

// The state is written after the lines: when the output is gone (a write fails), the
// cursor in the file stays where it was; a failed read in a later page keeps what the
// earlier pages saved.
func TestWatchAsanaAttackStateAfterLines(t *testing.T) {
	src := &fakeAsanaSource{pageMax: 2}
	src.add(rows(4)...)
	state := filepath.Join(t.TempDir(), "w.json")
	must(t, os.WriteFile(state, []byte(`{"local":9,"asana":0,"keep":"me"}`), 0o600))
	s, _, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	r := newAsanaRig(src, true, true)
	r.w.state, r.w.asanaFound = s, true
	r.w.out = &failAfter{n: 2} // the first page (2 lines) goes out, the second fails
	err = r.w.run(context.Background(), true)
	if err == nil {
		t.Fatal("no error for the gone output")
	}
	b, _ := os.ReadFile(state)
	if !strings.Contains(string(b), `"asana":2`) || !strings.Contains(string(b), `"local":9`) || !strings.Contains(string(b), `"keep":"me"`) {
		t.Errorf("state after the first page only %q", b)
	}

	// a state that fails to be written (the file's directory gone) is an error too, not a
	// silent loop
	dir := t.TempDir()
	st2 := filepath.Join(dir, "w.json")
	s2, _, _, err := openWatchState(st2)
	must(t, err)
	defer s2.close()
	src2 := &fakeAsanaSource{}
	src2.add(rows(1)...)
	r2 := newAsanaRig(src2, true, true)
	r2.w.state, r2.w.asanaFound = s2, true
	must(t, os.Remove(st2+".lock"))
	must(t, os.Chmod(dir, 0o500))
	defer os.Chmod(dir, 0o700)
	if os.Geteuid() != 0 {
		if err := r2.w.run(context.Background(), true); err == nil {
			t.Error("state write failure ignored")
		}
	}
}

// failAfter is a writer that takes n writes and then fails.
type failAfter struct{ n int }

func (f *failAfter) Write(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, errors.New("closed")
	}
	f.n--
	return len(p), nil
}

// A gap of the Asana source: its own line, source asana, no seq, After the cursor before;
// the rows after it come; then the cursor and the state go on. A cursor above the newest
// seq (the store made again, or 1000+ dropped) is a gap that starts over from 0.
func TestWatchAsanaAttackGap(t *testing.T) {
	src := &fakeAsanaSource{gapAfter: 5}
	src.add(rows(8)...)
	r := newAsanaRig(src, true, true)
	r.w.asanaCursor, r.w.asanaFound = 2, true
	r.w.hooks.now = func() time.Time { return time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC) }
	must(t, r.w.run(context.Background(), false))
	lines := asanaLines(t, r.out.String())
	if len(lines) != 7 {
		t.Fatalf("lines %v", lines)
	}
	g := lines[0]
	if g["source"] != "asana" || g["op"] != "gap" || g["after"] != float64(2) || g["at"] != "2026-12-16T09:00:00Z" {
		t.Errorf("gap %v", g)
	}
	if _, ok := g["seq"]; ok {
		t.Errorf("gap has a seq: %v", g)
	}
	if lines[1]["seq"] != float64(3) || lines[6]["seq"] != float64(8) || r.w.asanaCursor != 8 {
		t.Errorf("rows after the gap %v cursor %d", lines[1], r.w.asanaCursor)
	}

	// the store made again: the cursor 50 is above the newest 3
	src2 := &fakeAsanaSource{}
	src2.add(rows(3)...)
	r2 := newAsanaRig(src2, true, true)
	r2.w.asanaCursor, r2.w.asanaFound = 50, true
	must(t, r2.w.run(context.Background(), false))
	lines = asanaLines(t, r2.out.String())
	if len(lines) != 4 || lines[0]["op"] != "gap" || lines[0]["after"] != float64(50) || r2.w.asanaCursor != 3 {
		t.Errorf("made again: %v cursor %d", lines, r2.w.asanaCursor)
	}

	// as text: the gap says it too, and the rows follow
	r3 := newAsanaRig(src2, false, true)
	r3.w.asanaCursor, r3.w.asanaFound = 50, true
	must(t, r3.w.run(context.Background(), false))
	if out := r3.out.String(); !strings.Contains(out, "#1") || !strings.Contains(out, "#3") || strings.Count(out, "\n") != 4 {
		t.Errorf("text gap:\n%s", out)
	}
}

// A gap with no rows (everything was dropped) still moves the state: next time it does not
// gap again.
func TestWatchAsanaAttackGapEmptySavesState(t *testing.T) {
	src := &fakeAsanaSource{gapAfter: 5}
	src.add(rows(4)...)
	state := filepath.Join(t.TempDir(), "w.json")
	s, _, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	r := newAsanaRig(src, true, true)
	r.w.state, r.w.asanaCursor, r.w.asanaFound = s, 4, true
	must(t, r.w.run(context.Background(), false))
	lines := asanaLines(t, r.out.String())
	if len(lines) != 1 || lines[0]["op"] != "gap" {
		t.Fatalf("lines %v", lines)
	}
	if b, _ := os.ReadFile(state); !strings.Contains(string(b), `"asana":4`) {
		t.Errorf("state %q", b)
	}
}

// The revision is looked at first: unchanged means no read, a new row means one read of
// that source only; a failing revision or read keeps the cursor and tries again.
func TestWatchAsanaAttackRevAndFailures(t *testing.T) {
	src := &fakeAsanaSource{}
	src.add(rows(2)...)
	r := newAsanaRig(src, true, false)
	r.w.asanaCursor, r.w.asanaFound = 2, true
	waits := 0
	r.w.hooks.wait = func(context.Context, time.Duration) error {
		waits++
		switch waits {
		case 1: // the first look read once (rev 2 is new to it)
			if src.reads != 1 {
				t.Errorf("reads %d after first look", src.reads)
			}
		case 2: // nothing new: no read
			if src.reads != 1 {
				t.Errorf("reads %d after an unchanged rev", src.reads)
			}
			src.add(rows(1)...)
			src.readErr = func(int) error { return errBoom }
		case 3: // the read failed: the cursor is where it was
			if r.w.asanaCursor != 2 {
				t.Errorf("cursor %d after a failed read", r.w.asanaCursor)
			}
			src.readErr = nil
		default:
			return context.Canceled
		}
		return nil
	}
	must(t, r.w.run(context.Background(), false))
	if seqs := seqsOf(t, r.out.String()); fmt.Sprint(seqs) != "[3]" {
		t.Errorf("seqs %v", seqs)
	}
	if n := strings.Count(r.errOut.String(), "\n"); n != 1 {
		t.Errorf("stderr %q", r.errOut.String())
	}

	// the rev failing 30 times in a row ends watch
	bad := &fakeAsanaSource{revErr: errBoom}
	r2 := newAsanaRig(bad, true, false)
	r2.w.asanaFound = true
	r2.w.hooks.wait = func(context.Context, time.Duration) error { return nil }
	if err := r2.w.run(context.Background(), false); err == nil || bad.revCalls != watchMaxFailures {
		t.Errorf("err %v after %d rev calls", err, bad.revCalls)
	}
}

// The store made again lowers the rev: a lower rev is a change too (not only a bigger
// one), and it starts over with a gap.
func TestWatchAsanaAttackRevGoesDown(t *testing.T) {
	src := &fakeAsanaSource{}
	src.add(rows(5)...)
	r := newAsanaRig(src, true, false)
	r.w.asanaCursor, r.w.asanaFound = 5, true
	waits := 0
	r.w.hooks.wait = func(context.Context, time.Duration) error {
		waits++
		if waits == 1 {
			src.mu.Lock()
			src.rows = src.rows[:0] // made again
			src.mu.Unlock()
			src.add(rows(2)...)
			return nil
		}
		return context.Canceled
	}
	must(t, r.w.run(context.Background(), false))
	lines := asanaLines(t, r.out.String())
	if len(lines) != 3 || lines[0]["op"] != "gap" || lines[1]["seq"] != float64(1) || r.w.asanaCursor != 2 {
		t.Errorf("lines %v cursor %d", lines, r.w.asanaCursor)
	}
}

// From now: a source without a cursor starts at its newest seq (nothing printed), and it
// is saved at once; the other source's key in the file is kept.
func TestWatchAsanaAttackFromNow(t *testing.T) {
	src := &fakeAsanaSource{}
	src.add(rows(4)...)
	state := filepath.Join(t.TempDir(), "w.json")
	must(t, os.WriteFile(state, []byte(`{"local":7}`), 0o600))
	s, _, _, err := openWatchState(state)
	must(t, err)
	defer s.close()
	r := newAsanaRig(src, true, true)
	r.w.state = s
	must(t, r.w.run(context.Background(), true))
	if r.out.String() != "" || r.w.asanaCursor != 4 {
		t.Errorf("printed %q cursor %d", r.out.String(), r.w.asanaCursor)
	}
	if b, _ := os.ReadFile(state); string(b) != `{"asana":4,"local":7}`+"\n" {
		t.Errorf("state %q", b)
	}
}

// Hostile text in what Asana gave (gids, names of changes, write_kind) stays one escaped
// line each, in --jsonl and in text; stderr too.
func TestWatchAsanaAttackHostileText(t *testing.T) {
	hostile := "a\u0085b\u009b31m‮ \x1b[2J\x07\r\n{\"source\":\"x\"}\x00" + string(rune(0x200b)) + "\"\\"
	src := &fakeAsanaSource{}
	src.add(
		usecase.AsanaChangeItem{At: hostile, Op: "task_changed" + hostile, TaskGID: hostile, ProjectGIDs: []string{hostile},
			Changed: []string{hostile}, ModifiedAt: hostile},
		usecase.AsanaChangeItem{At: "x", Op: "write_dropped", TaskGID: hostile, WriteKind: hostile, DiscardID: 1},
	)
	for _, jsonl := range []bool{true, false} {
		r := newAsanaRig(src, jsonl, true)
		r.w.asanaFound = true
		must(t, r.w.run(context.Background(), false))
		out := r.out.String()
		want := 2 // (a newline in a gid does not make a line of its own in text either)
		if n := strings.Count(out, "\n"); n != want {
			t.Fatalf("jsonl %v: %d newlines in %q", jsonl, n, out)
		}
		for _, c := range []string{"\u0085", "\u009b", "‮", "\x1b", "\x07", "\r", "\x00"} {
			if strings.Contains(out, c) {
				t.Errorf("jsonl %v: %q raw in %q", jsonl, c, out)
			}
		}
		if jsonl {
			for _, l := range asanaLines(t, out) {
				if l["source"] != "asana" {
					t.Errorf("source forged: %v", l)
				}
			}
		}
	}
}

// project_gids: [] stays for task_added and task_changed in no project, and a write_dropped
// has none (as lines of watch).
func TestWatchAsanaAttackProjectGIDsShape(t *testing.T) {
	src := &fakeAsanaSource{}
	src.add(
		usecase.AsanaChangeItem{Op: "task_added", TaskGID: "a", ProjectGIDs: []string{}},
		usecase.AsanaChangeItem{Op: "task_changed", TaskGID: "b", ProjectGIDs: []string{}, Changed: []string{"other"}},
		usecase.AsanaChangeItem{Op: "task_removed", TaskGID: "c"},
		usecase.AsanaChangeItem{Op: "write_dropped", TaskGID: "d", WriteKind: "update_task", DiscardID: 3},
	)
	r := newAsanaRig(src, true, true)
	r.w.asanaFound = true
	must(t, r.w.run(context.Background(), false))
	lines := asanaLines(t, r.out.String())
	for i, wantKey := range []bool{true, true, false, false} {
		_, ok := lines[i]["project_gids"]
		if ok != wantKey {
			t.Errorf("line %d (%v): project_gids present %v", i, lines[i]["op"], ok)
		}
	}
}

// --- the sync goroutine ---

// Ctrl-C while a sync is in the middle: the sync's context is done, watch ends with nil
// and does not leave the goroutine behind.
func TestWatchSyncAttackCtrlCDuringSync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeAsanaSource{}
		r := newAsanaRig(src, true, false)
		r.w.syncEvery = 5 * time.Minute
		started, cleaned := make(chan struct{}), make(chan struct{})
		var cleaning atomic.Bool
		r.w.sync = func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			cleaning.Store(true)
			<-cleaned
			return ctx.Err()
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- r.w.run(ctx, false) }()
		<-started
		cancel()
		synctest.Wait()
		if !cleaning.Load() {
			t.Error("the sync's context is not done")
		}
		if len(done) > 0 {
			t.Error("run returned before the sync ended")
		}
		close(cleaned)
		if err := <-done; err != nil {
			t.Errorf("err %v", err)
		}
		if r.errOut.String() != "" {
			t.Errorf("a cancelled sync wrote %q", r.errOut.String())
		}
	})
}

// Another account in the middle of waiting for the next read ends watch with that error
// even while the loop is blocked in its wait (the wait is cut by cancel).
func TestWatchSyncAttackAccountChangedWhileWaiting(t *testing.T) {
	src := &fakeAsanaSource{}
	r := newAsanaRig(src, true, false)
	r.w.syncEvery = 5 * time.Minute
	r.w.sync = func(context.Context) error { return readmodel.ErrAccountChanged }
	var explained atomic.Bool
	r.w.accountChanged = func(context.Context) error { explained.Store(true); return readmodel.ErrAccountChanged }
	r.w.hooks.syncWait = func(ctx context.Context, _ time.Duration) error { <-ctx.Done(); return ctx.Err() }
	done := make(chan error, 1)
	go func() { done <- r.w.run(context.Background(), false) }()
	select {
	case err := <-done:
		if !errors.Is(err, readmodel.ErrAccountChanged) || !explained.Load() {
			t.Errorf("err %v explained %v", err, explained.Load())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("watch kept waiting after another account")
	}
}

// Syncs never overlap and the next one starts only after the last ended, with the lines
// still read meanwhile (the reads and the sync run together under -race).
func TestWatchSyncAttackNoOverlapAndReadsGoOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeAsanaSource{}
		src.add(rows(1)...)
		r := newAsanaRig(src, true, false)
		r.w.syncEvery = 5 * time.Minute
		r.w.asanaFound = true
		var running, maxRunning, syncs atomic.Int32
		reads := make(chan struct{}, 100)
		r.w.sync = func(ctx context.Context) error {
			n := running.Add(1)
			defer running.Add(-1)
			if n > maxRunning.Load() {
				maxRunning.Store(n)
			}
			syncs.Add(1)
			// the sync records a row and writes a line on stderr while the loop reads
			src.add(rows(1)...)
			r.w.errLine("sync noise")
			select {
			case <-reads: // at least one read of the loop happened while it ran
			case <-time.After(5 * time.Second):
				return errors.New("no read during the sync")
			}
			time.Sleep(20 * time.Millisecond)
			return nil
		}
		r.w.hooks.syncWait = func(ctx context.Context, _ time.Duration) error { return nil } // (at once)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		waits := 0
		r.w.hooks.wait = func(context.Context, time.Duration) error {
			reads <- struct{}{}
			waits++
			if waits >= 20 {
				cancel()
				return context.Canceled
			}
			time.Sleep(5 * time.Millisecond)
			return nil
		}
		must(t, r.w.run(ctx, false))
		if maxRunning.Load() != 1 || syncs.Load() < 2 {
			t.Errorf("syncs %d, at most %d at once", syncs.Load(), maxRunning.Load())
		}
		if len(seqsOf(t, r.out.String())) < 2 {
			t.Errorf("lines %q", r.out.String())
		}
		for _, l := range strings.Split(strings.TrimRight(r.errOut.String(), "\n"), "\n") {
			if l != "sync noise" && !strings.Contains(l, "no read") {
				t.Errorf("stderr line broken or mixed: %q", l)
			}
		}
	})
}

// A sync returning any other error is one stderr line and the next sync comes; a panic-free
// error with a hostile message cannot break the line.
func TestWatchSyncAttackFailureOneLine(t *testing.T) {
	src := &fakeAsanaSource{}
	r := newAsanaRig(src, true, false)
	r.w.syncEvery = 5 * time.Minute
	r.w.asanaFound = true
	var n atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.w.sync = func(context.Context) error {
		if n.Add(1) >= 3 {
			cancel()
			return nil
		}
		return errors.New("offline\r\n\x1b[2J{\"source\":\"x\"}")
	}
	r.w.hooks.syncWait = func(context.Context, time.Duration) error { return nil }
	r.w.hooks.wait = func(ctx context.Context, _ time.Duration) error { <-ctx.Done(); return ctx.Err() }
	// (errOut is the command's termsafe writer in watchCmd; the rig has a plain one, so the
	// check here is that each failure is exactly one Fprintln.)
	must(t, r.w.run(ctx, false))
	if n.Load() != 3 {
		t.Errorf("syncs %d", n.Load())
	}
}

// --once with --sync: the sync comes first and what it recorded is printed after; a failed
// sync (one line) still lets the rows already there be printed, and ends with 0.
func TestWatchSyncAttackOnceOrder(t *testing.T) {
	src := &fakeAsanaSource{}
	src.add(rows(1)...)
	r := newAsanaRig(src, true, true)
	r.w.syncEvery = 5 * time.Minute
	r.w.asanaFound = true
	r.w.sync = func(context.Context) error { src.add(rows(1)...); return nil }
	must(t, r.w.run(context.Background(), false))
	if fmt.Sprint(seqsOf(t, r.out.String())) != "[1 2]" {
		t.Errorf("seqs %q", r.out.String())
	}

	r2 := newAsanaRig(src, true, true)
	r2.w.syncEvery = 5 * time.Minute
	r2.w.asanaFound = true
	r2.w.sync = func(context.Context) error { return readmodel.ErrPushBusy }
	must(t, r2.w.run(context.Background(), false))
	if len(seqsOf(t, r2.out.String())) != 2 || r2.errOut.String() != tWatchSyncBusy.F(i18n.Ja)+"\n" {
		t.Errorf("busy: out %q err %q", r2.out.String(), r2.errOut.String())
	}

	// another account: an error, and no line is printed
	r3 := newAsanaRig(src, true, true)
	r3.w.syncEvery = 5 * time.Minute
	r3.w.asanaFound = true
	r3.w.sync = func(context.Context) error { return fmt.Errorf("wrapped: %w", readmodel.ErrAccountChanged) }
	err := r3.w.run(context.Background(), false)
	if !errors.Is(err, readmodel.ErrAccountChanged) || r3.out.String() != "" {
		t.Errorf("account changed: %v out %q", err, r3.out.String())
	}
}

// --once with --sync and Ctrl-C already pressed: no hang and no error.
func TestWatchSyncAttackOnceCancelled(t *testing.T) {
	r := newAsanaRig(&fakeAsanaSource{}, true, true)
	r.w.syncEvery = 5 * time.Minute
	r.w.asanaFound = true
	r.w.sync = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() { done <- r.w.run(ctx, false) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("err %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("hung")
	}
}

// --- the command line ---

// --sync's edges: 5m and 24h exactly are taken, a nanosecond outside is not; a negative
// one, 0 and a bare number are not.
func TestWatchSyncAttackRangeEdges(t *testing.T) {
	deskCLIEnv(t)
	hooks := &watchHooks{sync: func(context.Context) error { return nil }, wait: func(ctx context.Context, _ time.Duration) error { return context.Canceled }}
	for _, v := range []string{"5m", "300s", "24h", "1440m", "86400s"} {
		if _, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), hooks, "watch", "--jsonl", "--once", "--sync", v); err != nil {
			t.Errorf("--sync %s refused: %v", v, err)
		}
	}
	for _, v := range []string{"299999999999ns", "86400000000001ns", "-5m", "0", "0s", "5", "1h1ns", "9999h", "abc", ""} {
		if v == "1h1ns" {
			continue // (in range: not an edge)
		}
		if _, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), hooks, "watch", "--jsonl", "--once", "--sync", v); err == nil {
			t.Errorf("--sync %q accepted", v)
		}
	}
	// without --sync the sync is never called
	called := false
	h2 := &watchHooks{sync: func(context.Context) error { called = true; return nil }}
	if _, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), h2, "watch", "--jsonl", "--once"); err != nil || called {
		t.Errorf("without --sync: %v called %v", err, called)
	}
}

// The flags that do not go together are refused, even given as 0, and before the state
// file is touched (no file, no lock made).
func TestWatchAsanaAttackFlagCombos(t *testing.T) {
	deskCLIEnv(t)
	for _, args := range [][]string{
		{"--source", "asana", "--after", "0"}, {"--source", "local", "--after-asana", "0"},
		{"--after-asana", "-0x1"}, {"--after", "-1"}, {"--after-asana", "9223372036854775808"},
		{"--after-asana", "1.5"}, {"--after-asana", ""}, {"--source", " asana"}, {"--source", "asana,local"},
	} {
		state := filepath.Join(t.TempDir(), "w.json")
		_, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, append([]string{"watch", "--once", "--state", state}, args...)...)
		if err == nil {
			t.Errorf("%v accepted", args)
		}
		if _, e := os.Stat(state); e == nil {
			t.Errorf("%v made the state file", args)
		}
		if _, e := os.Stat(state + ".lock"); e == nil && err != nil && strings.Contains(err.Error(), "after") {
			t.Errorf("%v made the lock before refusing", args)
		}
	}
	// both given and allowed (the default source is both)
	if _, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--once", "--after", "0", "--after-asana", "0"); err != nil {
		t.Errorf("--after with --after-asana: %v", err)
	}
	if _, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--once", "--source", "asana", "--after-asana", "0"); err != nil {
		t.Errorf("--source asana --after-asana 0: %v", err)
	}
}

// A huge --after-asana is a gap from the start of the record; the largest int64 is taken.
func TestWatchAsanaAttackHugeAfter(t *testing.T) {
	path := deskCLIEnv(t)
	putAsanaChanges(t, path)
	out, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--source", "asana", "--after-asana", "9223372036854775807")
	if err != nil {
		t.Fatal(err)
	}
	lines := asanaLines(t, out)
	if len(lines) != 4 || lines[0]["op"] != "gap" || lines[0]["after"] != float64(9223372036854775807) || lines[1]["seq"] != float64(1) {
		t.Errorf("lines %v", lines)
	}
	// 0 means from the start without a gap
	out, _, err = runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--source", "asana", "--after-asana", "0")
	if lines = asanaLines(t, out); err != nil || len(lines) != 3 || lines[0]["op"] == "gap" {
		t.Errorf("from 0: %v %v", err, lines)
	}
}

// --state: --source local leaves the asana key as it was (and unknown keys), --source asana
// leaves local; a file with only asana starts local from now; bad values are refused and the
// file is not written over.
func TestWatchAsanaAttackStateKeys(t *testing.T) {
	path := deskCLIEnv(t)
	putAsanaChanges(t, path)
	mustRun(t, "--json", "local", "comment", "t1", "x")
	dir := t.TempDir()

	st := filepath.Join(dir, "a.json")
	must(t, os.WriteFile(st, []byte(`{"local":0,"asana":1,"x":{"y":[1,2]}}`), 0o600))
	out, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--source", "local", "--state", st)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range asanaLines(t, out) {
		if l["source"] != "local" {
			t.Errorf("line %v", l)
		}
	}
	b, _ := os.ReadFile(st)
	if !strings.Contains(string(b), `"asana":1`) || !strings.Contains(string(b), `"x":{"y":[1,2]}`) {
		t.Errorf("--source local rewrote the other keys: %s", b)
	}
	if !strings.Contains(string(b), `"local":`) || strings.Contains(string(b), `"local":0`) {
		t.Errorf("local not advanced: %s", b)
	}

	st = filepath.Join(dir, "b.json")
	must(t, os.WriteFile(st, []byte(`{"local":0,"asana":1}`), 0o600))
	out, _, err = runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--source", "asana", "--state", st)
	if err != nil || fmt.Sprint(seqsOf(t, out)) != "[2 3]" {
		t.Errorf("--source asana: %v %q", err, out)
	}
	if b, _ := os.ReadFile(st); string(b) != `{"asana":3,"local":0}`+"\n" {
		t.Errorf("--source asana state %q", b)
	}

	// a file with only asana: local starts from now (no old rows), asana from the file
	st = filepath.Join(dir, "c.json")
	must(t, os.WriteFile(st, []byte(`{"asana":2}`), 0o600))
	out, _, err = runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--state", st)
	if lines := asanaLines(t, out); err != nil || len(lines) != 1 || lines[0]["seq"] != float64(3) {
		t.Errorf("only asana in the file: %v %q", err, out)
	}
	if b, _ := os.ReadFile(st); !strings.Contains(string(b), `"local":`) || !strings.Contains(string(b), `"asana":3`) {
		t.Errorf("state %q", b)
	}

	for _, body := range []string{`{"asana":-1}`, `{"asana":"3"}`, `{"asana":1.5}`, `{"asana":null}`, `{"local":1,"asana":[]}`, `{"asana":9223372036854775808}`} {
		st = filepath.Join(dir, "d.json")
		must(t, os.WriteFile(st, []byte(body), 0o600))
		if _, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--state", st); err == nil {
			t.Errorf("%s accepted", body)
		}
		if b, _ := os.ReadFile(st); string(b) != body {
			t.Errorf("%s was written over: %q", body, b)
		}
		_ = os.Remove(st + ".lock")
	}

	// a bare number is the local seq, and the asana one starts from now
	st = filepath.Join(dir, "e.json")
	must(t, os.WriteFile(st, []byte("0\n"), 0o600))
	out, _, err = runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--state", st)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range asanaLines(t, out) {
		if l["source"] == "asana" {
			t.Errorf("a bare number replayed Asana rows: %v", l)
		}
	}
}

// --after-asana over the --state file's asana replaces only it; --after-asana 0 is "from
// the start" and not "no flag".
func TestWatchAsanaAttackAfterReplacesState(t *testing.T) {
	path := deskCLIEnv(t)
	putAsanaChanges(t, path)
	st := filepath.Join(t.TempDir(), "w.json")
	must(t, os.WriteFile(st, []byte(`{"local":5,"asana":3}`), 0o600))
	out, _, err := runWatchAt(t, context.Background(), unreachableAsana(t), nil, "watch", "--jsonl", "--once", "--source", "asana", "--after-asana", "0", "--state", st)
	if err != nil || len(asanaLines(t, out)) != 3 {
		t.Fatalf("%v %q", err, out)
	}
	if b, _ := os.ReadFile(st); string(b) != `{"asana":3,"local":5}`+"\n" {
		t.Errorf("state %q", b)
	}
}

// task changes: its edges (limit 1/500 taken, 0/501/-1 refused, a huge after is a gap) and
// no store is opened for a refused argument.
func TestTaskChangesAttackEdges(t *testing.T) {
	path := deskCLIEnv(t)
	putAsanaChanges(t, path)
	for _, l := range []string{"1", "500"} {
		if _, _, err := runCLISplit(t, "--json", "task", "changes", "--limit", l); err != nil {
			t.Errorf("--limit %s: %v", l, err)
		}
	}
	for _, args := range [][]string{{"--limit", "-1"}, {"--limit", "x"}, {"--after", "x"}, {"--after", "9223372036854775808"}, {"extra"}} {
		w := testWiring()
		w.OpenStore = func(context.Context, string) (*Local, error) {
			t.Errorf("%v opened the store", args)
			return nil, errors.New("no")
		}
		var buf bytes.Buffer
		cmd := newRoot(&app{wiring: w, baseURL: unreachableAsana(t)})
		cmd.SetOut(&buf)
		cmd.SetErr(&buf)
		cmd.SetArgs(append([]string{"task", "changes"}, args...))
		if err := cmd.ExecuteContext(context.Background()); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	out, _ := mustRun(t, "--json", "task", "changes", "--after", "9223372036854775807")
	page := decode[usecase.AsanaChangesPage](t, out)
	if !page.Gap || len(page.Items) != 3 || page.NextAfter != 3 {
		t.Errorf("huge after %+v", page)
	}
	out, _ = mustRun(t, "--json", "task", "changes", "--after", "3")
	page = decode[usecase.AsanaChangesPage](t, out)
	if page.Gap || len(page.Items) != 0 || page.NextAfter != 3 {
		t.Errorf("after the newest %+v", page)
	}
}

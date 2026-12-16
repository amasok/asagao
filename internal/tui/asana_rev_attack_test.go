package tui

import (
	"errors"
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/sync"
)

// Attack tests for Asana's revision in the TUI (Issue #283, design.md 4・6 章).

// When both the desk's revision and Asana's changed, the list is read once, not twice.
func TestAsanaRevAttackBothChangedLoadsListOnce(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	h.tick() // the first read
	cur, _ := h.m.deps.App.Query().Revs(h.m.ctx)
	before := h.m.list.seq
	h.m.onRevs(revsMsg{revs: readmodel.Revs{Desk: cur.Desk + 1, Asana: cur.Asana + 1}})
	if got := h.m.list.seq - before; got != 1 {
		t.Fatalf("loadList called %d times when both changed", got)
	}
}

// Another process's raise reads the detail again too; this process's own does not.
func TestAsanaRevAttackOtherRaiseReloadsDetail(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	h.tick()
	if h.m.detailGID() == "" {
		t.Skip("no task selected in the fixture")
	}
	cur, _ := h.m.deps.App.Query().Revs(h.m.ctx)
	d0, l0, s0 := h.m.detail.seq, h.m.list.seq, h.m.scopesSeq
	h.m.onRevs(revsMsg{revs: readmodel.Revs{Desk: cur.Desk, Asana: cur.Asana + 1}})
	if h.m.detail.seq != d0+1 || h.m.list.seq != l0+1 || h.m.scopesSeq != s0+1 {
		t.Fatalf("other's raise: detail %d list %d scopes %d (from %d %d %d)", h.m.detail.seq, h.m.list.seq, h.m.scopesSeq, d0, l0, s0)
	}
	d0, l0, s0 = h.m.detail.seq, h.m.list.seq, h.m.scopesSeq
	h.m.onRevs(revsMsg{revs: readmodel.Revs{Desk: cur.Desk, Asana: cur.Asana + 2, AsanaMine: true, AsanaStart: cur.Asana + 1}})
	if h.m.detail.seq != d0 || h.m.list.seq != l0 || h.m.scopesSeq != s0 {
		t.Fatalf("own raise read again: detail %d list %d scopes %d", h.m.detail.seq-d0, h.m.list.seq-l0, h.m.scopesSeq-s0)
	}
}

// An error reading the revisions changes nothing and is tried again.
func TestAsanaRevAttackRevsErrorKeepsKnown(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	h.tick()
	known, ok := h.m.desk.asanaRev, h.m.desk.asanaRevKnown
	l0 := h.m.list.seq
	if cmd := h.m.onRevs(revsMsg{err: errors.New("busy"), revs: readmodel.Revs{Asana: known + 9}}); cmd != nil {
		t.Fatal("an error should read nothing")
	}
	if h.m.desk.asanaRev != known || h.m.desk.asanaRevKnown != ok || h.m.list.seq != l0 {
		t.Fatal("an error changed what is known")
	}
}

// A failed sync (not busy) reads the list and the sidebar again; a busy one does not.
func TestAsanaRevAttackFailedSyncReadsAgain(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	h.tick()
	for _, c := range []struct {
		name string
		err  error
		want int
	}{
		{"offline", errors.New("dial tcp: offline"), 1},
		{"canceled", fmt.Errorf("x: %w", errors.New("context canceled")), 1},
		{"busy", fmt.Errorf("x: %w", sync.ErrPushBusy), 0},
	} {
		h.m.syncState.running = true
		l0, s0 := h.m.list.seq, h.m.scopesSeq
		h.m.onSyncDone(syncDoneMsg{err: c.err, at: testNow})
		if got := h.m.list.seq - l0; got != c.want {
			t.Errorf("%s: list read %d times, want %d", c.name, got, c.want)
		}
		if got := h.m.scopesSeq - s0; got != c.want {
			t.Errorf("%s: scopes read %d times, want %d", c.name, got, c.want)
		}
	}
}

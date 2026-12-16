package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
)

// Another process's changes to Asana's cache (Issue #283, openspec asana-rev design.md 3・4・6 章).

// renameInCache renames task g in the cache through a connection of its own, as a sync of
// another process would, without raising Asana's revision.
func renameInCache(t *testing.T, st *store.Store, g, name string) *store.Store {
	t.Helper()
	other, err := openStore(t, context.Background(), st.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	ref := &asana.Ref{GID: "p1"}
	if err := other.UpsertTasks(context.Background(), []asana.Task{{GID: g, Name: name, DueOn: "2026-11-20",
		Assignee:    &asana.Ref{GID: "me", Name: "Me"},
		Memberships: []asana.Membership{{Project: ref, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	return other
}

func TestAsanaRevReadAgainForAnotherProcess(t *testing.T) {
	st := fixtureStore(t)
	h := deskHarness(t, st, 140, 30)
	ctx := context.Background()

	// The first read after the start reads the cache again once.
	renameInCache(t, st, "t1", "起動のあとの名前")
	h.tick()
	if !strings.Contains(h.screen(), "起動のあとの名前") {
		t.Fatalf("the first read should read the cache again:\n%s", h.screen())
	}

	// Raised by this process only: not read again (it read after its own change).
	other := renameInCache(t, st, "t1", "自分の変更")
	if err := other.BumpAsanaRev(ctx); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if strings.Contains(h.screen(), "自分の変更") {
		t.Fatalf("this process's own raise should not read the cache again:\n%s", h.screen())
	}

	// Another process raised it: read again.
	if err := store.BumpAsanaRevAsForTest(ctx, other, "another-process"); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if !strings.Contains(h.screen(), "自分の変更") {
		t.Fatalf("another process's raise should read the cache again:\n%s", h.screen())
	}

	// Another process, then this one: read again (the other's raise is among them).
	renameInCache(t, st, "t1", "挟まった変更")
	if err := store.BumpAsanaRevAsForTest(ctx, other, "another-process"); err != nil {
		t.Fatal(err)
	}
	if err := other.BumpAsanaRev(ctx); err != nil {
		t.Fatal(err)
	}
	h.tick()
	if !strings.Contains(h.screen(), "挟まった変更") {
		t.Fatalf("a raise by another process before this one's should read the cache again:\n%s", h.screen())
	}

	// Nothing raised: nothing read.
	renameInCache(t, st, "t1", "上げていない変更")
	h.tick()
	if strings.Contains(h.screen(), "上げていない変更") {
		t.Fatalf("nothing raised, yet the cache was read again:\n%s", h.screen())
	}
}

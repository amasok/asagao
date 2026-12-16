package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// Two stores on one file, one writing the outbox (raising Asana's revision in the same
// transaction), the other raising it on its own and reading Revs: none fails as busy,
// and every raise is counted (no lost update).
func TestAsanaRevAttackConcurrentWritersNoBusyNoLostRaise(t *testing.T) {
	ctx := context.Background()
	a, b := openPair(t)
	if err := a.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P"}}, "me"); err != nil {
		t.Fatal(err)
	}
	base := revs(t, a).Asana
	const n = 30
	var wg sync.WaitGroup
	errs := make(chan error, 4*n)
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := range n {
			if _, err := a.CreateTaskLocal(ctx, NewTask{ProjectGID: "p1", Name: fmt.Sprint("t", i)}, time.Now()); err != nil {
				errs <- fmt.Errorf("CreateTaskLocal %d: %w", i, err)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := range n {
			if err := b.BumpAsanaRev(ctx); err != nil {
				errs <- fmt.Errorf("BumpAsanaRev %d: %w", i, err)
			}
			if err := BumpAsanaRevAsForTest(ctx, b, "other"); err != nil {
				errs <- fmt.Errorf("BumpAsanaRevAsForTest %d: %w", i, err)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := range n {
			if _, err := b.Revs(ctx); err != nil {
				errs <- fmt.Errorf("Revs %d: %w", i, err)
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	r := revs(t, a)
	// b raised 2n times; a's writes raise at least once each (n or more).
	if r.Asana < base+2*n+n {
		t.Fatalf("lost raises: %d -> %d, wanted at least %d", base, r.Asana, 3*n)
	}
}

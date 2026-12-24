package app_test

import (
	"context"
	"database/sql"
	stdsync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
)

// Attacks on Activity.Wait (Issue #361): rows written while cursors are chained, the edges
// of the pages and the numbers of a cursor.

// writer is one connection that waits for the lock, to write beside a wait.
func (e *waitEnv) writer() *sql.DB {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path+"?_pragma=busy_timeout(5000)&_txlock=immediate")
	e.must(err)
	db.SetMaxOpenConns(1)
	e.t.Cleanup(func() { db.Close() })
	return db
}

func (e *waitEnv) exec(db *sql.DB, q string, args ...any) {
	if _, err := db.ExecContext(e.ctx, q, args...); err != nil {
		e.t.Error(err)
	}
}

const (
	attackLocalRow = `INSERT INTO desk_activity(at, by, lane, action, target_gid, project_gid, name) VALUES('2026-12-23T15:00:00Z', ?, '', 'add_comment', 'desk:1', '', '')`
	attackDeskRev  = `INSERT INTO desk_meta(key, value) VALUES('rev', '1') ON CONFLICT(key) DO UPDATE SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT)`
	attackAsanaRow = `INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES('2026-12-23T15:00:00Z', 'task_changed', 't1', '["p1"]')`
)

// Rows written while the cursors are chained come exactly once each, in both sources, over
// several pages of 100.
func TestAttackWaitChainWhileWriting(t *testing.T) {
	e := newWaitEnv(t)
	e.a.Source = e.uc.Query() // (the fake counts without a lock)
	// a look that found nothing is followed by one after the next row (or the last)
	wrote := make(chan struct{}, 1)
	e.a.Now, e.a.Sleep = time.Now, func(ctx context.Context, _ time.Duration) error {
		select {
		case <-wrote:
		case <-ctx.Done():
		}
		return ctx.Err()
	}
	db := e.writer()
	const n = 400
	var wg stdsync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(wrote)
		for i := range n {
			by := "tui"
			if i%3 == 0 { // its own: left out
				by = deskBy
			}
			// the row and the revision in one transaction, as the store writes them
			tx, err := db.BeginTx(e.ctx, nil)
			if err != nil {
				t.Error(err)
				return
			}
			_, err1 := tx.Exec(attackLocalRow, by)
			_, err2 := tx.Exec(attackDeskRev)
			_, err3 := tx.Exec(attackAsanaRow)
			if err := tx.Commit(); err != nil || err1 != nil || err2 != nil || err3 != nil {
				t.Error(err, err1, err2, err3)
				return
			}
			select {
			case wrote <- struct{}{}:
			default: // (told already)
			}
		}
	}()

	local, asana := map[int64]int{}, map[int64]int{}
	in := app.WaitInput{Cursor: "l0.a0", Wait: 2 * time.Second}
	for end := time.Now().Add(30 * time.Second); (len(local) < n-(n+2)/3 || len(asana) < n) && time.Now().Before(end); {
		res := e.wait(in)
		if res.Local.Gap || res.Asana.Gap {
			t.Fatalf("a gap: %+v", res)
		}
		for i, it := range res.Local.Items {
			local[it.Seq]++
			if i > 0 && it.Seq >= res.Local.Items[i-1].Seq {
				t.Fatal("not newest first")
			}
		}
		for _, it := range res.Asana.Items {
			asana[it.Seq]++
		}
		in.Cursor = res.Cursor
	}
	wg.Wait()
	for i := int64(1); i <= n; i++ {
		want := 1
		if (i-1)%3 == 0 {
			want = 0
		}
		if local[i] != want {
			t.Errorf("local %d came %d times, want %d", i, local[i], want)
		}
		if asana[i] != 1 {
			t.Errorf("asana %d came %d times", i, asana[i])
		}
	}
	// nothing is left: no endless answer at once
	if res := e.wait(app.WaitInput{Cursor: in.Cursor}); res.Status != app.WaitTimeout {
		t.Errorf("still something: %+v", res)
	}
}

// The edges of the hundred and of the page of 500, in both sources.
func TestAttackWaitPageEdges(t *testing.T) {
	for _, n := range []int{99, 100, 101, 200, 500, 501} {
		e := newWaitEnv(t)
		db := e.writer()
		tx, err := db.BeginTx(e.ctx, nil)
		e.must(err)
		for range n {
			_, err := tx.Exec(attackLocalRow, "tui")
			e.must(err)
			_, err = tx.Exec(attackAsanaRow)
			e.must(err)
		}
		_, err = tx.Exec(attackDeskRev)
		e.must(err)
		e.must(tx.Commit())

		var local, asana int
		cursor, calls := "l0.a0", 0
		for {
			res := e.wait(app.WaitInput{Cursor: cursor})
			if res.Status == app.WaitTimeout {
				break
			}
			if calls++; calls > 10 {
				t.Fatalf("%d rows: it goes on returning", n)
			}
			local, asana, cursor = local+len(res.Local.Items), asana+len(res.Asana.Items), res.Cursor
			if res.Local.HasMore != (local < n) || res.Asana.HasMore != (asana < n) {
				t.Errorf("%d rows: has_more %v %v after %d %d", n, res.Local.HasMore, res.Asana.HasMore, local, asana)
			}
		}
		if local != n || asana != n || calls != (n+99)/100 {
			t.Errorf("%d rows: %d local, %d asana in %d calls", n, local, asana, calls)
		}
	}
}

// The largest numbers a cursor takes are a store made again, told once; larger are refused.
func TestAttackWaitCursorLimits(t *testing.T) {
	e := newWaitEnv(t)
	e.row("tui", "", "add_comment", "")
	e.asanaRow("p1")
	res := e.wait(app.WaitInput{Cursor: "l9223372036854775807.a9223372036854775807"})
	if !res.Local.Gap || !res.Asana.Gap || res.Cursor != "l1.a1" {
		t.Errorf("%+v", res)
	}
	if res = e.wait(app.WaitInput{Cursor: res.Cursor}); res.Status != app.WaitTimeout {
		t.Errorf("again: %+v", res)
	}
	for _, c := range []string{"l9223372036854775808.a0", "l0.a9223372036854775808", "l0.a0\x00", "l0.a0.a0"} {
		if _, err := e.a.Wait(e.ctx, app.WaitInput{Cursor: c}); err == nil {
			t.Errorf("cursor %q", c)
		}
	}
}

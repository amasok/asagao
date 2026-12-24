package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// What could not be read is not taken for what is not there (Issue #384).

// breakSyncState makes reading the value of the sync_state keys like glob fail in SQLite
// (the other keys are read as before).
func breakSyncState(t *testing.T, s *Store, glob string) {
	t.Helper()
	execT(t, s, "ALTER TABLE sync_state RENAME TO sync_state_kept")
	execT(t, s, `CREATE VIEW sync_state AS SELECT key,
		CASE WHEN key GLOB '`+glob+`' THEN abs(-9223372036854775807 - 1) ELSE value END AS value FROM sync_state_kept`)
}

func wantOverflow(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Errorf("%s: %v, want the read's error", what, err)
	}
}

func TestScanIfAny(t *testing.T) {
	s := newTestStore(t)
	row := func(q string) *sql.Row { return s.db.QueryRowContext(context.Background(), q) }
	v := "as it was"
	if err := scanIfAny(row("SELECT 'x' WHERE 0"), &v); err != nil || v != "as it was" {
		t.Errorf("no row: %q %v", v, err)
	}
	if err := scanIfAny(row("SELECT 'x'"), &v); err != nil || v != "x" {
		t.Errorf("a row: %q %v", v, err)
	}
	wantOverflow(t, "a row that cannot be read", scanIfAny(row("SELECT abs(-9223372036854775807 - 1)"), &v))
	if err := scanIfAny(row("SELECT NULL"), &v); err == nil {
		t.Error("NULL into a string: no error")
	}
}

// A tag made offline whose gid in Asana cannot be read is not one Asana never had: its
// delete is not lost.
func TestDeleteTagWhoseResultCannotBeRead(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	const tag = "local:tag1"
	execT(t, s, "INSERT INTO tags(gid, name, workspace_gid) VALUES(?, 'x', 'w1')", tag)
	must(t, s.SetSyncState(ctx, resultPrefixTag+tag, "77"))
	breakSyncState(t, s, resultPrefixTag+"*")
	wantOverflow(t, "DeleteTagLocal", s.DeleteTagLocal(ctx, tag, testNow))
	var n int
	must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM tags WHERE gid = ?", tag).Scan(&n))
	if n != 1 || len(allOps(t, s)) != 0 {
		t.Errorf("%d tags, entries %v: want nothing changed", n, allOps(t, s))
	}
}

// An approval is not made without the account it is for.
func TestApprovalWhoseAccountCannotBeRead(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	must(t, s.SetSyncState(ctx, keyMeGID, "me"))
	breakSyncState(t, s, keyMeGID)
	wantOverflow(t, "UpdateTaskLocal", s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "a"}, testNow))
	if _, err := s.GetApprovalRecord(ctx, apvA); !errors.Is(err, ErrNotFound) {
		t.Errorf("the approval: %v, want none", err)
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Errorf("entries: %v", ops)
	}
	_, err := s.ListUsers(ctx)
	wantOverflow(t, "ListUsers", err)
	_, err = s.ListUserContacts(ctx)
	wantOverflow(t, "ListUserContacts", err)
}

// A task whose parent cannot be read is not one of no workspace: a batch would let it by.
func TestBatchTaskWhoseParentCannotBeRead(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	execT(t, s, "INSERT INTO tasks(gid, name, parent_gid) VALUES('c1', 'x', 'c2'), ('c2', 'x', 'c3'), ('c3', 'x', '')")
	if b, err := s.BatchTask(ctx, "c1"); err != nil || b.WorkspaceGID != "" {
		t.Fatalf("%+v %v", b, err)
	}
	// c2's parent fails; the read of c1 itself does not
	execT(t, s, "PRAGMA foreign_keys = 0")
	execT(t, s, "ALTER TABLE tasks RENAME TO tasks_kept")
	execT(t, s, `CREATE VIEW tasks AS SELECT gid, workspace_gid, resource_subtype, due_on, start_on,
		CASE WHEN gid = 'c2' THEN abs(-9223372036854775807 - 1) ELSE parent_gid END AS parent_gid FROM tasks_kept`)
	_, err := s.BatchTask(ctx, "c1")
	wantOverflow(t, "BatchTask", err)
}

// A follower whose name cannot be read is not queued without one; one the cache lacks is.
func TestFollowerWhoseNameCannotBeRead(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	must(t, s.SetFollowerLocal(ctx, "t1", "u1", true, testNow))
	if ops := allOps(t, s); len(ops) != 1 {
		t.Fatalf("entries: %v", ops)
	}
	execT(t, s, "ALTER TABLE users RENAME TO users_kept")
	if err := s.SetFollowerLocal(ctx, "t2", "u1", true, testNow); err == nil {
		t.Error("no error")
	}
	if ops := allOps(t, s); len(ops) != 1 {
		t.Errorf("entries: %v", ops)
	}
}

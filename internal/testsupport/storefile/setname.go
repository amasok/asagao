package storefile

import (
	"database/sql"
	"testing"
)

// SetName writes name to the row gid of table in the store file at path as it is, past the
// checks of the desk's writes: a name of several lines, as a store from before they were
// refused may hold. The test's package must import the store (its SQLite driver).
func SetName(tb testing.TB, path, table, gid, name string) {
	tb.Helper()
	if n := Exec(tb, path, "UPDATE "+table+" SET name = ? WHERE gid = ?", name, gid); n != 1 {
		tb.Fatalf("storefile: %d rows of %s with gid %s", n, table, gid)
	}
}

// Exec runs one statement on the store file at path and gives how many rows it changed.
func Exec(tb testing.TB, path, query string, args ...any) int64 {
	tb.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		tb.Fatalf("storefile: %v", err)
	}
	defer db.Close()
	r, err := db.Exec(query, args...)
	if err != nil {
		tb.Fatalf("storefile: %v", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		tb.Fatalf("storefile: %v", err)
	}
	return n
}

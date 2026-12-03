package wire

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/store"
)

// oldCacheStore makes a store one version behind this build holding only Asana's cache:
// what the newest migration added (undoNewestMigration) is taken away and the version is
// set back. A migration runs with its version in one transaction, so a store is never
// left with a migration done and its version not set.
func oldCacheStore(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if _, ok := undoNewestMigration[v]; !ok {
		t.Fatalf("the store is at migration %d: write how to undo it in undoNewestMigration", v)
	}
	for _, q := range undoNewestMigration[v] {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", v-1)); err != nil {
		t.Fatal(err)
	}
}

// undoNewestMigration takes away what the newest migration (its number, the store's version)
// added; one more migration needs its own here.
var undoNewestMigration = map[int][]string{
	30: { // GitHub's changes in the outbox (Issue #106)
		"DROP INDEX outbox_place",
		"ALTER TABLE outbox DROP COLUMN place",
		"ALTER TABLE discarded_changes DROP COLUMN place",
		"ALTER TABLE gh_projects DROP COLUMN can_update",
	},
}

// The notice about a missing copy is written to stderr through termsafe, even when the
// folder name in it carries terminal control characters.
func TestOpenStoreNoticeIsTermsafe(t *testing.T) {
	var buf bytes.Buffer
	old := noticeOut
	noticeOut = &buf
	t.Cleanup(func() { noticeOut = old })

	dir := filepath.Join(t.TempDir(), "d\x1b[31mred\x07\x9b")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Skipf("cannot make a folder with control characters: %v", err)
	}
	path := filepath.Join(dir, "store.db")
	oldCacheStore(t, path)
	if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	out := buf.String()
	if !strings.HasPrefix(out, "注意:") || !strings.Contains(out, "写しなしで移行しました") {
		t.Fatalf("no notice: %q", out)
	}
	for _, r := range strings.TrimSuffix(out, "\n") {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			t.Fatalf("control character %q in %q", r, out)
		}
	}
}

// No notice when a copy was made, and none for a store that is not old.
func TestOpenStoreSaysNothingWhenCopied(t *testing.T) {
	var buf bytes.Buffer
	old := noticeOut
	noticeOut = &buf
	t.Cleanup(func() { noticeOut = old })

	dir := t.TempDir()
	path := filepath.Join(dir, "store.db")
	oldCacheStore(t, path)
	st, err := OpenStore(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if buf.Len() != 0 {
		t.Errorf("notice %q", buf.String())
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	if len(entries) != 1 {
		t.Errorf("copies %v", entries)
	}
}

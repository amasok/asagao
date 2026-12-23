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
	31: { // the desk's sends move to item_links (Issue #106 段 2); the sends are not moved back
		"DELETE FROM item_links WHERE kind = 'sent'",
		"DROP INDEX item_links_sent",
		"ALTER TABLE item_links DROP COLUMN target",
		"ALTER TABLE item_links DROP COLUMN sent_values",
		"ALTER TABLE item_links DROP COLUMN since",
		"ALTER TABLE item_links DROP COLUMN checks",
		"ALTER TABLE item_links DROP COLUMN sent_at",
		"ALTER TABLE item_links DROP COLUMN returned_at",
		"ALTER TABLE desk_tasks ADD COLUMN sent_to TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_tasks ADD COLUMN sent_at TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_tasks ADD COLUMN send_target TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_tasks ADD COLUMN sent_values TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_tasks ADD COLUMN maybe_in_asana_since TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_tasks ADD COLUMN returned_at TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_comments ADD COLUMN sent_to TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_comments ADD COLUMN maybe_in_asana_since TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_projects ADD COLUMN sent_to TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_projects ADD COLUMN sending_since TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE desk_projects ADD COLUMN send_checks INTEGER NOT NULL DEFAULT 0",
		"CREATE INDEX desk_tasks_sent_to ON desk_tasks(sent_to)",
		"CREATE INDEX desk_comments_sent_to ON desk_comments(sent_to)",
	},
	32: { // where local-only things are placed in Asana (Issue #151)
		"DROP TABLE desk_anchors",
	},
	33: { // the local values of custom fields on local-only tasks (Issue #151 段 3)
		"DROP TABLE desk_field_values",
	},
	34: { // the confirm tokens already used to add a comment (Issue #194)
		"DROP TABLE comment_confirms_used",
	},
	35: { // who wrote the Asana comment a desk comment was copied from (Issue #183)
		"ALTER TABLE desk_comments DROP COLUMN source_by",
	},
	36: { // the approvals of the agents' writes (Issue #246)
		"DROP INDEX outbox_approval",
		"ALTER TABLE outbox DROP COLUMN approval_id",
		"ALTER TABLE outbox DROP COLUMN approval_seq",
		"ALTER TABLE outbox DROP COLUMN approved",
		"ALTER TABLE outbox DROP COLUMN signature",
		"DROP TABLE approvals",
	},
	37: { // the conversations with the agent (Issue #262)
		"DROP TABLE agent_chat_turns",
		"DROP INDEX agent_chats_target",
		"DROP TABLE agent_chats",
	},
	38: { // the changes the sync found to my Asana tasks (Issue #279)
		"DROP TABLE asana_changes",
		"DROP TABLE asana_changes_meta",
		"ALTER TABLE tasks DROP COLUMN local_sent_at",
		"ALTER TABLE tasks DROP COLUMN pulled_at",
	},
	39: { // the projects, the send and the approval of a local activity row (Issue #292)
		"ALTER TABLE desk_activity DROP COLUMN project_gids",
		"ALTER TABLE desk_activity DROP COLUMN sent_to",
		"ALTER TABLE desk_activity DROP COLUMN approval_id",
		"ALTER TABLE desk_activity DROP COLUMN approval_kind",
	},
	40: { // a local task's kind (Issue #293)
		"ALTER TABLE desk_tasks DROP COLUMN resource_subtype",
	},
	41: { // a batch's approval and a person's edits of one (Issue #294)
		"ALTER TABLE approvals DROP COLUMN rationale",
		"ALTER TABLE approvals DROP COLUMN edited_by",
		"ALTER TABLE approvals DROP COLUMN edited_at",
		"ALTER TABLE approvals DROP COLUMN edits",
		"ALTER TABLE approvals DROP COLUMN building",
		"ALTER TABLE desk_activity DROP COLUMN approval_edited",
	},
	42: { // a local task's assignee and the tasks it waits on (Issue #296)
		"DROP INDEX desk_task_deps_dependency",
		"DROP TABLE desk_task_deps",
		"ALTER TABLE desk_tasks DROP COLUMN assignee",
		"ALTER TABLE desk_tasks DROP COLUMN assignee_by",
		"ALTER TABLE desk_tasks DROP COLUMN assignee_at",
	},
	43: { // an approval's lane (Issue #303)
		"ALTER TABLE approvals DROP COLUMN lane",
	},
	44: { // Asana tasks listed in local projects by reference (Issue #313)
		"DROP INDEX desk_links_place",
		"DROP TABLE desk_links",
	},
	45: { // the lane of who wrote an activity row (Issue #315)
		"ALTER TABLE desk_activity DROP COLUMN lane",
	},
	46: { // the local projects listing a row's task (Issue #319)
		"ALTER TABLE asana_changes DROP COLUMN local_project_gids",
		"ALTER TABLE desk_activity DROP COLUMN local_project_gids",
	},
	47: { // the local comment an activity row is about (Issue #324)
		"ALTER TABLE desk_activity DROP COLUMN comment_gid",
	},
	48: { // a local comment that needs no reply (Issue #326)
		"ALTER TABLE desk_comments DROP COLUMN reply_waived_at",
	},
	49: { // the tasks of a conversation about marked ones (Issue #326)
		"ALTER TABLE agent_chats DROP COLUMN marked_gids",
	},
	50: { // what a change to the desk replaced (Issue #329)
		"ALTER TABLE desk_activity DROP COLUMN before",
	},
	51: { // the watching agents and the requests to them (Issue #361)
		"ALTER TABLE agent_chat_turns DROP COLUMN answered_by",
		"DROP TABLE agent_requests",
		"DROP TABLE agent_watchers",
	},
	52: { // why a watcher takes no requests (Issue #361)
		"ALTER TABLE agent_watchers DROP COLUMN read_only",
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

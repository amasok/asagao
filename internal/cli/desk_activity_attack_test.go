package cli

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
)

// Issue #267 attack tests for `local activity`.

func insertActivityRow(t *testing.T, at, by, action, target, project, name string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name) VALUES(?,?,?,?,?,?)`,
		at, by, action, target, project, name); err != nil {
		t.Fatal(err)
	}
}

// Control characters in a writer's name or a gid never reach the terminal as they are, and
// a name never shows.
func TestAttackLocalActivityTerminalSafe(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "task", "create", "x", "--local-only") // makes the store
	insertActivityRow(t, "2026-12-15T00:00:00Z", "mcp:\x1b[31mred\x07", "add_comment", "desk:\x1b]0;pwn\x07t", "desk:p", "NAME-MARK")
	text, _ := mustRun(t, "local", "activity")
	if strings.ContainsAny(text, "\x1b\x07") {
		t.Fatalf("control characters in the lines: %q", text)
	}
	if strings.Contains(text, "NAME-MARK") {
		t.Fatalf("a name is out:\n%s", text)
	}
}

// Omitting --after and giving 0 differ in the CLI; --since with an offset and a bad --since
// next to a good --after; --limit 500 and 1 pass.
func TestAttackLocalActivityFlags(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "task", "create", "x", "--local-only")
	out, _ := mustRun(t, "--json", "local", "activity", "--limit", "500")
	p := decode[usecase.LocalActivityPage](t, out)
	if len(p.Items) == 0 || p.Items == nil {
		t.Fatalf("%+v", p)
	}
	// an after beyond the newest: from the start, gap
	out, _ = mustRun(t, "--json", "local", "activity", "--after", "999999")
	if q := decode[usecase.LocalActivityPage](t, out); !q.Gap || len(q.Items) != len(p.Items) || q.NextAfter != p.NextAfter {
		t.Fatalf("after 999999: %+v", q)
	}
	// since in another zone, in the future: nothing, next_after the newest
	out, _ = mustRun(t, "--json", "local", "activity", "--since", "2999-01-01T00:00:00+09:00")
	if q := decode[usecase.LocalActivityPage](t, out); len(q.Items) != 0 || q.NextAfter != p.NextAfter {
		t.Fatalf("future since: %+v", q)
	}
	// empty items are [] in JSON, not null
	if !strings.Contains(out, `"items": []`) && !strings.Contains(out, `"items":[]`) {
		t.Fatalf("items not []:\n%s", out)
	}
	for _, args := range [][]string{
		{"--after", "abc"}, {"--after", "1.5"}, {"--limit", "-1"}, {"--limit", "x"}, {"--since", ""},
		{"--since", "2026-12-15"}, {"--after", "-1", "--since", "2026-12-15T00:00:00Z"}, {"extra"},
	} {
		if _, _, err := runCLISplit(t, append([]string{"local", "activity"}, args...)...); err == nil {
			t.Errorf("local activity %v accepted", args)
		}
	}
}

// A long writer name is cut to 64 characters in the lines and the JSON.
func TestAttackLocalActivityByCut(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "task", "create", "x", "--local-only")
	insertActivityRow(t, "2026-12-15T00:00:00Z", "mcp:"+strings.Repeat("長", 200), "add_comment", "desk:t", "", "")
	out, _ := mustRun(t, "--json", "local", "activity", "--limit", "1")
	p := decode[usecase.LocalActivityPage](t, out)
	if len(p.Items) != 1 || len([]rune(p.Items[0].By)) != 64 {
		t.Fatalf("json by: %+v", p.Items)
	}
	text, _ := mustRun(t, "local", "activity", "--limit", "1")
	if strings.Contains(text, strings.Repeat("長", 65)) {
		t.Fatalf("lines show more than 64 characters:\n%s", text)
	}
}

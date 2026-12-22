//go:build unix

package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #324 attacked in the CLI: an agent against a person's CLI comment, a hostile
// writer's name in the refusal, and the rows with no comment_gid (from before, gaps).

func TestAttackCLIWritersAndRowsWithoutComment(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	task := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "comment", "add", task, "BODY")
	person := decode[writeResult](t, out).CommentID

	t.Setenv(desk.ActorEnv, "agent")
	for _, args := range [][]string{{"comment", "edit", person, "x"}, {"comment", "delete", person, "--yes"}} {
		if _, _, err := runCLISplit(t, args...); err == nil || !strings.Contains(err.Error(), "written by cli;") {
			t.Errorf("%v by an agent: %v", args, err)
		}
	}
	t.Setenv(desk.ActorEnv, "cli")

	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := wire.UseCases(st).WithDesk("mcp:x\n│ fake\r\x1b[31m", t.TempDir()).Desk(time.Now).AddComment(context.Background(), task, "BODY")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runCLISplit(t, "comment", "delete", bad, "--yes")
	if err == nil {
		t.Fatal("deleted another's")
	}
	if msg := cliMessage(err); strings.IndexFunc(msg, unicode.IsControl) >= 0 || strings.Contains(msg, "│") {
		t.Errorf("the refusal %q", msg)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// a row written before migration 47, and rows dropped before it (a gap)
	for _, q := range []string{
		"UPDATE desk_activity SET comment_gid = '' WHERE comment_gid = '" + person + "'",
		"DELETE FROM desk_activity WHERE id = (SELECT min(id) FROM desk_activity)",
		"INSERT OR REPLACE INTO desk_meta(key, value) SELECT 'activity_dropped', min(id) - 1 FROM desk_activity",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	watched, errOut, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--after", "0")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	gaps, with, without := 0, 0, 0
	for _, l := range strings.Split(strings.TrimSpace(watched), "\n") {
		var v map[string]any
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Fatal(err)
		}
		g, ok := v["comment_gid"]
		switch {
		case v["op"] == "gap":
			gaps++
			if ok {
				t.Errorf("a gap with a comment: %s", l)
			}
		case v["op"] != "add_comment":
		case ok && g == bad:
			with++
		case !ok:
			without++
		default:
			t.Errorf("an unexpected row: %s", l)
		}
	}
	if gaps != 1 || with != 1 || without != 1 {
		t.Errorf("gaps %d, with %d, without %d:\n%s", gaps, with, without, watched)
	}
}

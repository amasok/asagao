package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// add_comment pushed at from the side of the hosts Chrome starts (Issue #436, chrome-inline
// design-write.md 2・6 章).

// atOnce has as many hosts add at once, each with the state of a task with no comment from
// Chrome, the text text(i).
func atOnce(n int, text func(i int) string) []error {
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, n)
	for i := range errs {
		a := &app{wiring: testWiring()}
		wg.Go(func() {
			<-start
			errs[i] = a.chromeAddComment(context.Background(), commentTask, text(i), readmodel.CommentsMine{})
		})
	}
	close(start)
	wg.Wait()
	return errs
}

// The same message in several hosts at once: every one says it worked, one comment.
func TestChromeAddCommentSameAtOnce(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	for i, err := range atOnce(8, func(int) string { return "はい" }) {
		if err != nil {
			t.Errorf("host %d: %v", i, err)
		}
	}
	if _, texts := chromeComments(t, c.dbPath, commentTask); len(texts) != 1 {
		t.Errorf("comments %q", texts)
	}
}

// Other texts on the same state at once: one is written, the others are told that the
// conversation changed, not that they worked.
func TestChromeAddCommentOthersAtOnce(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	wrote := 0
	for i, err := range atOnce(8, func(i int) string { return fmt.Sprint("返事 ", i) }) {
		switch {
		case err == nil:
			wrote++
		case !errors.Is(err, readmodel.ErrCommentChanged):
			t.Errorf("host %d: %v", i, err)
		}
	}
	if _, texts := chromeComments(t, c.dbPath, commentTask); wrote != 1 || len(texts) != 1 {
		t.Errorf("%d worked, comments %q", wrote, texts)
	}
}

// Whatever says that an agent runs the host refuses it, also when ASAGAO_ACTOR says "cli".
func TestChromeAddCommentAgentMarks(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	for _, env := range []map[string]string{
		{desk.ActorEnv: " AI "},
		{desk.ActorEnv: "Agent"},
		{"CLAUDECODE": "true", desk.ActorEnv: "cli"},
		{"GEMINI_CLI": "yes", desk.ActorEnv: "human"},
	} {
		t.Run(fmt.Sprint(env), func(t *testing.T) {
			for _, k := range append([]string{desk.ActorEnv}, desk.AgentEnvs...) {
				t.Setenv(k, env[k])
			}
			err := (&app{wiring: noPull(t)}).chromeAddComment(context.Background(), commentTask, "はい", readmodel.CommentsMine{})
			if !errors.Is(err, chromehost.CodeAgent) {
				t.Errorf("%v", err)
			}
		})
	}
	if _, texts := chromeComments(t, c.dbPath, commentTask); len(texts) != 0 {
		t.Errorf("comments %q", texts)
	}
}

// The 500th comment of a conversation is taken and the next is "full"; the 500th sent again
// worked, and is not "full".
func TestChromeAddCommentFull(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	keepLocal(t, c.dbPath)
	db, err := sql.Open("sqlite", c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n
			WHERE i < ?1 - 1 - (SELECT count(*) FROM desk_comments WHERE task_gid = ?2))
		INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by, changed_at)
		SELECT printf('desk:%016x', 1000 + i), ?2, 'x', '2026-01-01T00:00:00Z', 'tui', '2026-01-01T00:00:00Z' FROM n`,
		desk.MaxThreadComments, commentTask); err != nil {
		t.Fatal(err)
	}
	a := &app{wiring: testWiring()}
	add := func(text string, mine readmodel.CommentsMine) error {
		return a.chromeAddComment(context.Background(), commentTask, text, mine)
	}
	if err := add("五百件目", readmodel.CommentsMine{}); err != nil {
		t.Fatal(err)
	}
	if err := add("五百件目", readmodel.CommentsMine{}); err != nil {
		t.Errorf("sent again: %v", err)
	}
	gids, _ := chromeComments(t, c.dbPath, commentTask)
	if len(gids) != 1 {
		t.Fatalf("%d of chrome", len(gids))
	}
	if err := add("次", readmodel.CommentsMine{Count: 1, Last: gids[0]}); !errors.Is(err, readmodel.ErrDeskFull) {
		t.Errorf("one more: %v", err)
	}
}

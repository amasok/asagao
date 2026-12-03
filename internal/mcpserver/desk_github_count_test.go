package mcpserver

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

func githubSendsUsed(s *Server) int {
	s.githubSends.mu.Lock()
	defer s.githubSends.mu.Unlock()
	return len(s.githubSends.calls)
}

// A send refused when it is queued (here a subtask became maybe in Asana after the dry run)
// does not use one of the hour's sends, and its confirm can be used once the task can be
// sent again (Issue #142).
func TestSendToGitHubCountsOnlyWhatIsQueued(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	rows, err := st.DeskSendRows(context.Background(), g, true)
	if err != nil || len(rows.Tasks) != 2 {
		t.Fatalf("rows %+v %v", rows, err)
	}
	sub := rows.Tasks[1].GID
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, target)
		VALUES('sent', 'desk', ?, 'asana', '', 'maybe', ?, '{"project":"p1"}')`, sub, testNow.Add(-time.Hour).UTC().Format(time.RFC3339))
	if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Fatalf("a subtask maybe in Asana: %v", err)
	}
	if n := githubSendsUsed(s); n != 0 {
		t.Errorf("a send refused used %d of the hour's sends", n)
	}
	if c := githubCreates(t, st); len(c) != 0 {
		t.Fatalf("queued %+v", c)
	}
	exec(`DELETE FROM item_links WHERE src_id = ?`, sub)
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatalf("the confirm is not usable again: %v", err)
	}
	if n := githubSendsUsed(s); n != 1 {
		t.Errorf("one send used %d of the hour's sends", n)
	}
	if c := githubCreates(t, st); len(c) != 1 {
		t.Errorf("creates %+v", c)
	}
}

// A confirm refused for the hour's bound is kept (usable once a send of the hour is free),
// and a confirm that no longer matches what is sent does not use a send of the hour.
func TestSendToGitHubConfirmKeptWhenRefused(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	s.githubSends.mu.Lock()
	for range githubSendsPerHour {
		s.githubSends.calls = append(s.githubSends.calls, testNow.Add(-59*time.Minute))
	}
	s.githubSends.mu.Unlock()
	if _, _, err := s.sendToGitHub(ctx, nil, in); err == nil || errors.Is(err, errConfirmFirst) {
		t.Fatalf("over the hour's bound: %v", err)
	}
	s.Now = func() time.Time { return testNow.Add(2 * time.Minute) }
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatalf("the confirm after the bound: %v", err)
	}
	if c := githubCreates(t, st); len(c) != 1 {
		t.Errorf("creates %+v", c)
	}
}

package store

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Attack tests for PullLinkIndex / linkPairsSQL (Issue #266).

func attackExec(t *testing.T, s *Store, q string, args ...any) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), q, args...)
	must(t, err)
}

func attackLink(t *testing.T, s *Store, pull, task, state, origin, actor string) {
	t.Helper()
	place := "asana"
	if strings.HasPrefix(task, "desk:") {
		place = "desk"
	}
	attackExec(t, s, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, origin, actor)
		VALUES('ref', 'github', ?, ?, ?, ?, ?, ?)`, pull, place, task, state, origin, actor)
}

// A pair whose only row is the text's and is no longer active (the PR stopped naming the
// task) is not a pair: not in the index, not in TaskPulls.
func TestPullLinkIndexInactiveTextRowIsNotAPair(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	attackExec(t, s, `INSERT INTO gh_pulls(id, repo, number, title, author, state) VALUES('gh:A', 'o/r', 1, 't', 'me', 'open')`)
	attackLink(t, s, "gh:A", "1", "removed", "text", "")
	attackLink(t, s, "gh:A", "2", "active", "text", "")
	// text removed + manual removed: still a removed pair (the hand's removal is shown)
	attackLink(t, s, "gh:A", "3", "removed", "text", "")
	attackLink(t, s, "gh:A", "3", "removed", "manual", "tui")
	// text active + manual active: one pair, manual
	attackLink(t, s, "gh:A", "4", "active", "text", "")
	attackLink(t, s, "gh:A", "4", "active", "manual", "mcp:x")
	got, err := s.PullLinkIndex(ctx, nil)
	must(t, err)
	want := []pairKey{
		{"gh:A", "2", "text", "", false},
		{"gh:A", "3", "manual", "tui", true},
		{"gh:A", "4", "manual", "mcp:x", false},
	}
	if k := keysOf(got); !slices.Equal(k, want) {
		t.Fatalf("pairs:\n got %v\nwant %v", k, want)
	}
	tp, err := s.TaskPulls(ctx, []string{"1", "2", "3", "4"})
	must(t, err)
	if len(tp["1"]) != 0 || len(tp["3"]) != 0 || len(tp["2"]) != 1 || len(tp["4"]) != 1 {
		t.Errorf("TaskPulls disagrees: %+v", tp)
	}
}

// A link to a desk task that does not exist at all is not shown (as TaskPulls).
func TestPullLinkIndexGhostDeskTask(t *testing.T) {
	ctx := context.Background()
	s, onDesk := deskForLinks(t)
	attackExec(t, s, `INSERT INTO gh_pulls(id, repo, number, title, author, state) VALUES('gh:A', 'o/r', 1, 't', 'me', 'open')`)
	attackLink(t, s, "gh:A", "desk:ghost-task", "active", "text", "")
	attackLink(t, s, "gh:A", onDesk, "active", "text", "")
	got, err := s.PullLinkIndex(ctx, nil)
	must(t, err)
	for _, p := range got {
		if p.Task == "desk:ghost-task" {
			t.Fatalf("ghost desk task shown: %+v", p)
		}
	}
	tp, err := s.TaskPulls(ctx, []string{"desk:ghost-task", onDesk})
	must(t, err)
	if len(tp["desk:ghost-task"]) != 0 || len(got) != len(tp[onDesk]) {
		t.Errorf("index %d, TaskPulls %+v", len(got), tp)
	}
}

// The order: repository compared without case, then number (numerically, 2 before 10),
// then pull id, then task (as text). Pulls not kept (missing, pending) last by id.
func TestPullLinkIndexOrder(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	attackExec(t, s, `INSERT INTO gh_pulls(id, repo, number, title, author, state) VALUES
		('gh:z1', 'B/x', 1, '', '', 'open'),
		('gh:a10', 'a/y', 10, '', '', 'open'),
		('gh:a2', 'A/y', 2, '', '', 'open'),
		('gh:a2b', 'a/y', 2, '', '', 'open')`)
	attackExec(t, s, `INSERT INTO gh_pulls(id, repo, number, title, author, state, missing) VALUES('gh:m', '', 0, '', '', '', 1)`)
	for _, l := range [][2]string{{"gh:z1", "5"}, {"gh:a10", "7"}, {"gh:a2", "9"}, {"gh:a2", "10"}, {"gh:a2b", "1"},
		{"gh:m", "3"}, {"gh:pend2", "3"}, {"gh:pend1", "4"}} {
		attackLink(t, s, l[0], l[1], "active", "text", "")
	}
	got, err := s.PullLinkIndex(ctx, nil)
	must(t, err)
	var ids []string
	for _, p := range got {
		ids = append(ids, p.Pull.ID+"/"+p.Task)
	}
	want := []string{"gh:a2/10", "gh:a2/9", "gh:a2b/1", "gh:a10/7", "gh:z1/5", "gh:m/3", "gh:pend1/4", "gh:pend2/3"}
	if !slices.Equal(ids, want) {
		t.Fatalf("order\n got %v\nwant %v", ids, want)
	}
}

// repos filter: pending and missing pulls are out; 100 repos work; a repo with a LIKE
// wildcard does not match like a pattern.
func TestPullLinkIndexReposEdges(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	attackExec(t, s, `INSERT INTO gh_pulls(id, repo, number, title, author, state) VALUES
		('gh:a', 'o/r', 1, '', '', 'open'), ('gh:b', 'o/rx', 1, '', '', 'open'), ('gh:c', 'o/r_', 1, '', '', 'open')`)
	attackLink(t, s, "gh:a", "1", "active", "text", "")
	attackLink(t, s, "gh:b", "1", "active", "text", "")
	attackLink(t, s, "gh:c", "1", "active", "text", "")
	attackLink(t, s, "gh:pending", "1", "active", "text", "")
	got, err := s.PullLinkIndex(ctx, []string{"o/r"})
	must(t, err)
	if len(got) != 1 || got[0].Pull.ID != "gh:a" {
		t.Fatalf("o/r: %+v", got)
	}
	got, err = s.PullLinkIndex(ctx, []string{"o/r_"})
	must(t, err)
	if len(got) != 1 || got[0].Pull.ID != "gh:c" {
		t.Fatalf("o/r_: %+v", got)
	}
	many := make([]string, 100)
	for i := range many {
		many[i] = "q/r" + strconv.Itoa(i)
	}
	many[99] = "o/rx"
	got, err = s.PullLinkIndex(ctx, many)
	must(t, err)
	if len(got) != 1 || got[0].Pull.ID != "gh:b" {
		t.Fatalf("100 repos: %+v", got)
	}
}

// Strings from GitHub come out without control characters (title, author, repo).
func TestPullLinkIndexStripsControlCharacters(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	attackExec(t, s, `INSERT INTO gh_pulls(id, repo, number, title, author, state)
		VALUES('gh:A', 'o/r', 1, 'ti' || char(27) || '[31mtle' || char(7), 'al' || char(27) || ']0;x' || char(7) || 'ice', 'op' || char(27) || 'en')`)
	attackLink(t, s, "gh:A", "1", "active", "text", "")
	got, err := s.PullLinkIndex(ctx, nil)
	must(t, err)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	for _, v := range []string{got[0].Pull.Title, got[0].Pull.Author, got[0].Pull.State, got[0].Pull.URL} {
		if strings.ContainsAny(v, "\x1b\x07") {
			t.Errorf("control character in %q", v)
		}
	}
}

// GitHub logged out in the store: the index still reads what is left (the app hides it).
func TestPullLinkIndexEmptyStore(t *testing.T) {
	s := newTestStore(t)
	got, err := s.PullLinkIndex(context.Background(), nil)
	must(t, err)
	if got == nil || len(got) != 0 {
		t.Fatalf("%#v", got)
	}
}

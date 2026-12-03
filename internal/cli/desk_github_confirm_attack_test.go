package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/xdg"
)

func dryRunRecords(t *testing.T) int {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	state, err := st.GitHubState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for k := range state {
		if strings.HasPrefix(k, "dryrun:") {
			n++
		}
	}
	return n
}

// An agent's dry-run record is used up by a send that is refused (the task changed after the
// dry run: compared when the send is queued) and by one that passes; either way a second
// send needs a new dry run (Issue #142).
func TestTaskSendGitHubAttackRecordUsedUpOnce(t *testing.T) {
	for _, change := range []bool{false, true} {
		f, g := sendGitHubEnv(t, "agent")
		answerCreate(f)
		args := []string{"task", "send", g, "--github-project", "amasok/1"}
		if out, err := runPR(t, f, append(append([]string{}, args...), "--dry-run")...); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if n := dryRunRecords(t); n != 1 {
			t.Fatalf("change=%v: %d records after the dry run", change, n)
		}
		if change {
			st, err := store.Open(context.Background(), filepath.Join(xdg.DataDir(), "store.db"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = st.DeskAddComment(context.Background(), g, "あとから足した", desk.ByTUI, time.Now())
			st.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		_, err := runPR(t, f, args...)
		if change && err == nil {
			t.Errorf("a send of a changed task passed")
		}
		if !change && err != nil {
			t.Errorf("a send of what the dry run showed: %v", err)
		}
		if n := dryRunRecords(t); n != 0 {
			t.Errorf("change=%v: %d records kept after the send", change, n)
		}
		if change {
			if c := githubCreatesQueued(t); len(c) != 0 {
				t.Errorf("queued %+v", c)
			}
			if _, err := runPR(t, f, args...); err == nil {
				t.Errorf("a second send without a new dry run passed")
			}
			if c := githubCreatesQueued(t); len(c) != 0 {
				t.Errorf("queued %+v", c)
			}
		}
	}
}

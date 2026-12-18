package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the assignee and the guard of the user's tasks (Issue #296, stage 1,
// openspec/changes/archive/2026-12-18-desk-assignee design.md 4・10 章).

// A change that moves the assignee and completes the task at once is looked at as a
// whole, in any spelling of the assignee, and writes nothing when refused.
func TestAttackAssigneeAndCompleteAtOnce(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	asked, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", Assignee: "me"}, aiBy, testNow)
	must(t, err)
	for _, a := range []string{"agent", "AGENT", " Agent\n", "none", "NONE", "", "me", "ME", " me "} {
		_, err := s.DeskUpdateTask(ctx, asked, desk.TaskChanges{Assignee: ptr(a), Completed: ptr(true)}, aiBy, testNow, nil)
		if !errors.Is(err, desk.ErrProtected) {
			t.Errorf("assignee %q with completed: %v, want ErrProtected", a, err)
		}
	}
	r, err := s.DeskTaskRecord(ctx, asked)
	must(t, err)
	if r.Completed || r.Assignee != "me" || r.AssigneeBy != aiBy {
		t.Errorf("after the refusals: %+v", r)
	}
	// ... and so is the other spelling of "give it to someone else".
	for _, a := range []string{"Agent", "NONE", "\tnone "} {
		if _, err := s.DeskUpdateTask(ctx, asked, desk.TaskChanges{Assignee: ptr(a)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
			t.Errorf("assignee %q: %v, want ErrProtected", a, err)
		}
	}
	// A person's name is refused as a name, and nothing changes.
	if _, err := s.DeskUpdateTask(ctx, asked, desk.TaskChanges{Assignee: ptr("Partner"), Completed: ptr(true)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrAssignee) {
		t.Errorf("a person: %v, want ErrAssignee", err)
	}
	if r2, _ := s.DeskTaskRecord(ctx, asked); r2.Completed || r2.ChangedAt != r.ChangedAt {
		t.Errorf("a refused name changed it: %+v", r2)
	}
}

// What an agent made the user's can be deleted by no road: not through an ancestor many
// levels up, nor through the project when it is in the last section.
func TestAttackProtectedDeepAndOtherSection(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "深い"}, desk.ByTUI, testNow)
	must(t, err)
	top, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "0", ProjectGID: p}, aiBy, testNow)
	must(t, err)
	cur := top
	for i := 1; i <= 6; i++ {
		cur, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "n", ParentGID: cur}, aiBy, testNow)
		must(t, err)
	}
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", ParentGID: cur, Assignee: "me"}, aiBy, testNow)
	must(t, err)
	sec, err := s.DeskCreateSection(ctx, p, "後ろ", Position{}, desk.ByTUI, testNow)
	must(t, err)
	in2, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "後ろの確認", ProjectGID: p, SectionGID: sec, Assignee: "me"}, aiBy, testNow)
	must(t, err)

	before := deskCounts(t, s)
	if _, err := s.DeskDeleteTask(ctx, top, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("delete the top of a deep tree: %v", err)
	}
	if _, err := s.DeskDeleteProject(ctx, p, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("delete the project: %v", err)
	}
	// With the deep one gone (the user did), the one in the other section still holds.
	if _, err := s.DeskDeleteTask(ctx, top, desk.ByTUI, testNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeskDeleteProject(ctx, p, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("delete the project with a task in another section: %v", err)
	}
	if r, err := s.DeskTaskRecord(ctx, in2); err != nil || r.Assignee != "me" {
		t.Errorf("the task in the other section: %+v %v", r, err)
	}
	if after := deskCounts(t, s); after[0] != before[0] {
		t.Errorf("projects %v → %v", before, after)
	}
}

// The user's task that an open task waits on is guarded; one whose waiter is done, gone, or
// that a waiter that is only a task of another agent... is not (the edge counts only while
// the waiter is open).
func TestAttackWaitedOnGuardFollowsTheWaiter(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	waited, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "人の"}, desk.ByTUI, testNow)
	must(t, err)
	waiting, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "待つ"}, aiBy, testNow)
	must(t, err)
	waitOn(t, s, waiting, waited)
	del := func() error { _, err := s.DeskDeleteTask(ctx, waited, aiBy, testNow, nil); return err }
	if err := del(); !errors.Is(err, desk.ErrProtected) {
		t.Fatalf("delete while waited on: %v", err)
	}
	// Reopening the waiter keeps it guarded; completing it (the user: an agent may not end
	// the wait, Issue #296 段 2) frees it; the user reopening guards it again.
	if _, err := s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(true)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("the agent completed the waiter: %v", err)
	}
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(true)}, desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, waiting, desk.TaskChanges{Completed: ptr(false)}, desk.ByTUI, testNow, nil)
	must(t, err)
	if err := del(); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("delete after the waiter reopened: %v", err)
	}
	// An edge with a waiter that is gone guards nothing, nor does one left by a deleted task.
	_, err = s.DeskDeleteTask(ctx, waiting, desk.ByTUI, testNow, nil)
	must(t, err)
	if err := del(); err != nil {
		t.Errorf("delete with its waiter gone: %v", err)
	}
}

// The tasks agents made the user's are counted exactly: any spelling of me counts, a task
// sent to Asana or deleted does not, and many writers at once cannot pass the limit.
func TestAttackAgentAssignedMeLimitCounting(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	spell := []string{"me", "ME", " Me\n", "mE"}
	var gids []string
	for i := range desk.MaxAgentAssignedMe {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認", Assignee: spell[i%len(spell)]}, aiBy, testNow)
		if err != nil {
			t.Fatalf("create %d: %v", i+1, err)
		}
		gids = append(gids, g)
	}
	for _, a := range spell {
		if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "多い", Assignee: a}, aiBy, testNow); !errors.Is(err, desk.ErrAgentAssignedMe) {
			t.Errorf("create as %q past the limit: %v", a, err)
		}
	}
	// Another agent (another name) counts the same: the limit is for all agents.
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "多い", Assignee: "me"}, desk.ByCLIAgent, testNow); !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Errorf("another agent: %v", err)
	}
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "多い", Assignee: "me"}, desk.ByMCP, testNow); !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Errorf("an unnamed MCP client: %v", err)
	}
	// A refused create leaves nothing behind.
	var n int
	must(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM desk_tasks WHERE assignee = 'me'`).Scan(&n))
	if n != desk.MaxAgentAssignedMe {
		t.Errorf("%d tasks are the user's, want %d", n, desk.MaxAgentAssignedMe)
	}
	// The user deleting one makes room for exactly one.
	_, err := s.DeskDeleteTask(ctx, gids[0], desk.ByTUI, testNow, nil)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "1 つ分", Assignee: "me"}, aiBy, testNow)
	must(t, err)
	if _, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "もう無い", Assignee: "me"}, aiBy, testNow); !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Errorf("one more: %v", err)
	}
	// The user may go past the limit, and an agent's own (agent) tasks are not limited.
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "人は", Assignee: "me"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "AI の"}, aiBy, testNow)
	must(t, err)
}

func TestAttackAgentAssignedMeLimitConcurrent(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	var ok, refused, other atomic.Int64
	var wg sync.WaitGroup
	jobs := make(chan struct{}, desk.MaxAgentAssignedMe+40)
	for range cap(jobs) {
		jobs <- struct{}{}
	}
	close(jobs)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認", Assignee: "me"}, aiBy, testNow)
				switch {
				case err == nil:
					ok.Add(1)
				case errors.Is(err, desk.ErrAgentAssignedMe):
					refused.Add(1)
				default:
					other.Add(1)
					t.Errorf("create: %v", err)
				}
			}
		}()
	}
	wg.Wait()
	var n int
	must(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM desk_tasks WHERE assignee = 'me'`).Scan(&n))
	if n != desk.MaxAgentAssignedMe || ok.Load() != int64(desk.MaxAgentAssignedMe) {
		t.Errorf("rows %d, ok %d, refused %d, other %d; want exactly %d", n, ok.Load(), refused.Load(), other.Load(), desk.MaxAgentAssignedMe)
	}
}

// Reopening and re-assigning past the limit through the other roads: the update that
// makes an agent's done task the user's again, one at a time, stops at the limit too.
func TestAttackLimitByReopenAndReassign(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	var done []string
	for range 3 {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "済み", Assignee: "me", Completed: true}, aiBy, testNow)
		must(t, err)
		done = append(done, g)
	}
	for range desk.MaxAgentAssignedMe {
		_, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認", Assignee: "me"}, aiBy, testNow)
		must(t, err)
	}
	for _, g := range done {
		if _, err := s.DeskUpdateTask(ctx, g, desk.TaskChanges{Completed: ptr(false)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrAgentAssignedMe) {
			t.Errorf("reopen %s: %v", g, err)
		}
		// completed and re-assigned together to me: still done, so it does not count
		if _, err := s.DeskUpdateTask(ctx, g, desk.TaskChanges{Name: ptr("名前")}, aiBy, testNow, nil); err != nil {
			t.Errorf("rename %s: %v", g, err)
		}
	}
	// A task of the agent's own, made the user's together with completed: not counted.
	own, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "自分の"}, aiBy, testNow)
	must(t, err)
	_, err = s.DeskUpdateTask(ctx, own, desk.TaskChanges{Assignee: ptr("me"), Completed: ptr(true)}, aiBy, testNow, nil)
	must(t, err)
	// ... and one made the user's and then reopened is.
	if _, err := s.DeskUpdateTask(ctx, own, desk.TaskChanges{Completed: ptr(false)}, aiBy, testNow, nil); !errors.Is(err, desk.ErrAgentAssignedMe) {
		t.Errorf("reopen: %v", err)
	}
}

// A backup is a file one may have edited: what is restored never keeps a control character,
// an assignee that is not one, nor a huge who-decided; and the restored task is guarded by
// what the file says about who decided (it cannot say less than the Go-side rule).
func TestAttackRestoreAssigneeFields(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	p, err := s.DeskCreateProject(ctx, desk.NewProject{Name: "戻す"}, desk.ByTUI, testNow)
	must(t, err)
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", ProjectGID: p, Assignee: "me"}, aiBy, testNow)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, task, desk.ByTUI, testNow, nil)
	must(t, err)
	for _, c := range []struct {
		assignee, by, at string
	}{
		{"me", "mcp:x\n\x1b]0;evil\x07" + strings.Repeat("あ", 5000), "2026\n-12"},
		{"ME", aiBy, ""},
		{"u1234", aiBy, "x"},
		{strings.Repeat("a", 1024), aiBy, ""},
		{"me\x00", "tui\r\nmcp:y", strings.Repeat("9", 4096)},
	} {
		in := rows
		in.Tasks = append([]readmodel.DeskTaskRow(nil), rows.Tasks...)
		in.Tasks[0].Assignee, in.Tasks[0].AssigneeBy, in.Tasks[0].AssigneeAt = c.assignee, c.by, c.at
		if _, err := s.DeskRestore(ctx, in, desk.ByTUI, testNow); err != nil {
			t.Fatalf("restore %+v: %v", c, err)
		}
		r, err := s.DeskTaskRecord(ctx, task)
		must(t, err)
		for _, v := range []string{r.Assignee, r.AssigneeBy, r.AssigneeAt} {
			if strings.ContainsAny(v, "\n\r\x00\x1b\x07") || len([]rune(v)) > 64 {
				t.Errorf("restored %+v: kept %q", c, v)
			}
		}
		if r.Assignee != "" && r.Assignee != "me" && r.Assignee != "agent" {
			t.Errorf("restored %+v: assignee %q", c, r.Assignee)
		}
		if r.Assignee == "" && (r.AssigneeBy != "" || r.AssigneeAt != "") {
			t.Errorf("restored %+v: who decided kept without an assignee: %+v", c, r)
		}
		if _, err := s.DeskDeleteTask(ctx, task, desk.ByTUI, testNow, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// A restore by an agent does not give it a way to take the guard off: a task of the user's
// that an agent made comes back guarded, whoever restores it.
func TestAttackRestoreByAgentKeepsGuard(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	task, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "確認して", Assignee: "me"}, aiBy, testNow)
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, task, desk.ByTUI, testNow, nil)
	must(t, err)
	if _, err := s.DeskRestore(ctx, rows, aiBy, testNow); err != nil {
		t.Fatal(err)
	}
	r, err := s.DeskTaskRecord(ctx, task)
	must(t, err)
	if r.Assignee != "me" || r.AssigneeBy != aiBy {
		t.Fatalf("restored: %+v", r)
	}
	if _, err := s.DeskDeleteTask(ctx, task, aiBy, testNow, nil); !errors.Is(err, desk.ErrProtected) {
		t.Errorf("delete the restored one: %v", err)
	}
}

// A copy (and a returned or restored memo) takes who made it, never the assignee Asana had.
func TestAttackCopyAssignee(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	for _, c := range []struct {
		by, want string
	}{
		{desk.ByTUI, "me"}, {desk.ByCLI, "me"}, {aiBy, "agent"}, {desk.ByCLIAgent, "agent"},
	} {
		out, err := s.DeskCopyTask(ctx, readmodel.DeskCopy{TaskGID: anchorGID, ToMarkdown: func(h string) string { return h }}, c.by, testNow)
		if err != nil {
			t.Fatalf("copy by %s: %v", c.by, err)
		}
		r, err := s.DeskTaskRecord(ctx, out.TaskGID)
		must(t, err)
		if r.Assignee != c.want || r.AssigneeBy != c.by || r.AssigneeAt == "" {
			t.Errorf("copy by %s: %q by %q at %q, want %q", c.by, r.Assignee, r.AssigneeBy, r.AssigneeAt, c.want)
		}
	}
}

// A task made by asagao itself has no assignee and nobody decided it.
func TestAttackSystemTaskHasNoAssignee(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	for _, by := range []string{desk.BySystem} {
		g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "メモ"}, by, testNow)
		must(t, err)
		r, err := s.DeskTaskRecord(ctx, g)
		must(t, err)
		if r.Assignee != "" || r.AssigneeBy != "" || r.AssigneeAt != "" {
			t.Errorf("by %q: %+v", by, r)
		}
	}
}

// A refused assignee says back one line of at most 40 characters, whatever it was.
func TestAttackRefusedAssigneeIsOneShortLine(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "x"}, desk.ByTUI, testNow)
	must(t, err)
	for _, in := range []string{
		strings.Repeat("あ", 1024), strings.Repeat("a", 1<<20), "a\nb\rc\x1b[31mred\x07 \u0085‮",
		"\x00", "\x7f\x9b", "x​", strings.Repeat("\n", 2000) + "y", "\xff\xfe broken utf8 " + strings.Repeat("z", 100),
	} {
		_, e1 := s.DeskCreateTask(ctx, desk.NewTask{Name: "x", Assignee: in}, aiBy, testNow)
		_, e2 := s.DeskUpdateTask(ctx, g, desk.TaskChanges{Assignee: ptr(in)}, aiBy, testNow, nil)
		for _, err := range []error{e1, e2} {
			if !errors.Is(err, desk.ErrAssignee) {
				t.Errorf("%.20q: %v, want ErrAssignee", in, err)
				continue
			}
			msg := err.Error()
			if strings.ContainsAny(msg, "\n\r\x00\x1b\x07\x7f \u0085‮") {
				t.Errorf("%.20q: message has a control character: %q", in, msg)
			}
			if len([]rune(msg)) > 400 {
				t.Errorf("%.20q: message is %d characters", in, len([]rune(msg)))
			}
		}
	}
}

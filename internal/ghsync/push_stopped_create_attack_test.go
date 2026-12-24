package ghsync

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// An approval stopped while GitHub makes what one of its entries asks (a comment, a draft,
// an issue; Issue #387, design-state.md 2.3, 2-4): whatever becomes of the request, and of
// the process, approved again there is one of it.

// midMake is a client whose next create is done by GitHub or not (made), then runs mid,
// then is answered or not (lost).
type midMake struct {
	*fakeClient
	made, lost bool
	mid        func()
}

func (m *midMake) do(call func() (ghmodel.Made, error)) (ghmodel.Made, error) {
	mid := m.mid
	if mid == nil {
		return call()
	}
	m.mid = nil
	var out ghmodel.Made
	var err error
	if m.made {
		out, err = call()
	}
	mid()
	if m.lost {
		return ghmodel.Made{}, lostErr
	}
	return out, err
}

func (m *midMake) AddComment(ctx context.Context, subject, body string) (ghmodel.Made, error) {
	return m.do(func() (ghmodel.Made, error) { return m.fakeClient.AddComment(ctx, subject, body) })
}

func (m *midMake) CreateDraft(ctx context.Context, project, title, body string) (ghmodel.Made, error) {
	return m.do(func() (ghmodel.Made, error) { return m.fakeClient.CreateDraft(ctx, project, title, body) })
}

func (m *midMake) CreateIssue(ctx context.Context, repo, title, body string) (ghmodel.Made, error) {
	return m.do(func() (ghmodel.Made, error) { return m.fakeClient.CreateIssue(ctx, repo, title, body) })
}

func (e *apvEnv) hold(t *testing.T) {
	t.Helper()
	if err := e.st.HoldApproval(context.Background(), apvX, "why"); err != nil {
		t.Error(err)
	}
}

// restartOn goes on with the store at path, as another process.
func (e *apvEnv) restartOn(t *testing.T, path string) {
	t.Helper()
	st, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e.st = st
	e.p = provider(e.f, st, e.p.cfg)
	p := e.p
	e.apv = &app.Approvals{Store: st, Key: e.key, Clock: func() time.Time { return e.now },
		Remote: app.NewRemote(app.RemoteConfig{GitHub: func(context.Context) (app.Provider, error) { return p, nil }})}
}

var madeKinds = []struct {
	name  string
	queue func(t *testing.T, e *apvEnv)
	count func(e *apvEnv, t *testing.T) int
}{
	{"comment", func(t *testing.T, e *apvEnv) {
		e.comment(t, e.agent(apvX), item0, "見ました", "mcp:x")
		if err := e.st.SealApproval(context.Background(), apvX, e.now); err != nil {
			t.Fatal(err)
		}
	}, func(e *apvEnv, _ *testing.T) int { return len(e.comments(issue0)) }},
	{"draft", func(t *testing.T, e *apvEnv) { e.queueSend(t, apvX, "手順書", "") },
		func(e *apvEnv, _ *testing.T) int { return len(e.f.sends().drafts["PVT_1"]) }},
	{"issue", func(t *testing.T, e *apvEnv) { e.queueSend(t, apvX, "不具合", "amasok/asagao") },
		func(e *apvEnv, _ *testing.T) int { return len(e.f.sends().issues["amasok/asagao"]) }},
}

func TestAttackStoppedWhileMadeOnGitHub(t *testing.T) {
	for _, kind := range madeKinds {
		for _, c := range []struct {
			name                string
			made, lost, ends    bool
			approveBeforeAnswer bool
		}{
			{name: "made, answered", made: true},
			{name: "made, no answer", made: true, lost: true},
			{name: "not made, no answer", lost: true},
			{name: "made, the process ends", made: true, lost: true, ends: true},
			{name: "not made, the process ends", lost: true, ends: true},
			{name: "made, approved again before no answer", made: true, lost: true, approveBeforeAnswer: true},
			{name: "made, approved again before the answer", made: true, approveBeforeAnswer: true},
		} {
			t.Run(kind.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				e := newApvEnv(t)
				kind.queue(t, e)
				e.approve(t, apvX)
				left := filepath.Join(t.TempDir(), "left.db")
				client := &midMake{fakeClient: e.f, made: c.made, lost: c.lost}
				client.mid = func() {
					e.hold(t)
					if c.approveBeforeAnswer {
						e.approve(t, apvX)
					}
					if c.ends {
						e.exec(t, "VACUUM INTO ?", left)
					}
				}
				e.p.c = client
				e.pushLoose()
				if client.mid != nil {
					t.Fatal("nothing was made")
				}
				if c.ends {
					e.restartOn(t, left)
				}
				before := kind.count(e, t)
				if !c.approveBeforeAnswer {
					e.now = e.now.Add(2 * time.Minute)
					e.pushLoose() // held: nothing goes
					if n := kind.count(e, t); n != before {
						t.Fatalf("made while the approval is held: %d, was %d", n, before)
					}
					if s, r := e.state(t, apvX); s != approval.StateHeld {
						t.Fatalf("approval %s (%s)", s, r)
					}
					e.approve(t, apvX)
				}
				for range 5 {
					e.now = e.now.Add(2 * time.Minute)
					e.pushLoose()
				}
				if n := kind.count(e, t); n != 1 {
					t.Fatalf("made %d times; entries %+v", n, e.ops(t))
				}
				if s, r := e.state(t, apvX); s != approval.StateDone {
					t.Fatalf("approval %s (%s); entries %+v", s, r, e.ops(t))
				}
			})
		}
	}
}

// midLookFor runs mid when GitHub is asked for the repository, or for what was made.
type midLookFor struct {
	*fakeClient
	mid func()
}

func (m *midLookFor) run() {
	if mid := m.mid; mid != nil {
		m.mid = nil
		mid()
	}
}

func (m *midLookFor) RepoForIssues(ctx context.Context, repo string) (ghmodel.Repo, error) {
	m.run()
	return m.fakeClient.RepoForIssues(ctx, repo)
}

func (m *midLookFor) FindComments(ctx context.Context, subject, marker, after string) (ghmodel.FoundPage, error) {
	m.run()
	return m.fakeClient.FindComments(ctx, subject, marker, after)
}

func (m *midLookFor) FindDrafts(ctx context.Context, project, viewer, marker, before string) (ghmodel.FoundPage, error) {
	m.run()
	return m.fakeClient.FindDrafts(ctx, project, viewer, marker, before)
}

func (m *midLookFor) FindIssues(ctx context.Context, repo, login, marker, after string) (ghmodel.FoundPage, error) {
	m.run()
	return m.fakeClient.FindIssues(ctx, repo, login, marker, after)
}

// The approval is stopped before the create is begun (while GitHub is asked for the
// repository, or for what an unanswered create made): nothing is made.
func TestAttackStoppedBeforeCreateBegins(t *testing.T) {
	for _, kind := range madeKinds {
		for _, lookedFor := range []bool{false, true} {
			if !lookedFor && kind.name != "issue" { // (only an issue asks GitHub before it is made)
				continue
			}
			name := kind.name
			if lookedFor {
				name += "/looked for"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				e := newApvEnv(t)
				kind.queue(t, e)
				e.approve(t, apvX)
				if lookedFor { // the first try gets no answer, and made nothing
					client := &midMake{fakeClient: e.f, lost: true, mid: func() {}}
					e.p.c = client
					e.pushLoose()
					e.now = e.now.Add(2 * time.Minute)
				}
				client := &midLookFor{fakeClient: e.f, mid: func() { e.hold(t) }}
				e.p.c = client
				for range 3 {
					e.pushLoose()
					e.now = e.now.Add(2 * time.Minute)
				}
				if client.mid != nil {
					t.Fatal("GitHub was not asked")
				}
				if n := kind.count(e, t); n != 0 {
					t.Fatalf("made %d times while the approval is held", n)
				}
				e.approve(t, apvX)
				for range 5 {
					e.pushLoose()
					e.now = e.now.Add(2 * time.Minute)
				}
				if n := kind.count(e, t); n != 1 {
					t.Fatalf("made %d times; entries %+v", n, e.ops(t))
				}
			})
		}
	}
}

// Project PVT_1 is refused in the request before. The next ten hold several of its entries,
// of approvals and of none, and entries of PVT_2: those of PVT_1 all fail, an approval with
// one of them sends nothing more, the others are sent, and each is counted once.
func TestAttackRefusedProjectAmongApprovalsAndOthers(t *testing.T) {
	const apvY, apvZ = "apv_bbbbbbbbbbbbbbbbbbbb", "apv_zzzzzzzzzzzzzzzzzzzz"
	e := newApvEnvN(t, 14)
	e.f.project("amasok/2", "PVT_2", 3, t0)
	pr := e.f.projects["amasok/2"]
	pr.CanUpdate = true
	e.f.projects["amasok/2"] = pr
	e.p.cfg.Projects = []string{"amasok/1", "amasok/2"}
	syncAt(t, e.p, &e.now, t0.Add(time.Hour), true)
	for i := range 10 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	two := func(i int) string { return "PVTI_PVT_2_" + string(rune('0'+i)) }
	write := func(project, item string) readmodel.GitHubFieldWrite {
		return readmodel.GitHubFieldWrite{Item: "gh:" + item, Project: "gh:" + project, Field: "F_status", FieldName: "Status",
			Type: "single_select", Value: "o_done", ItemName: "t", By: "mcp:x", Viewer: "U_me"}
	}
	approvals := func(id string, ws ...readmodel.GitHubFieldWrite) {
		if _, err := e.st.QueueGitHubFields(e.agent(id), ws, e.now); err != nil {
			t.Fatal(err)
		}
		if err := e.st.SealApproval(context.Background(), id, e.now); err != nil {
			t.Fatal(err)
		}
	}
	approvals(apvX, write("PVT_2", two(0)), write("PVT_1", itemN(10))) // the other project's first
	e.queue(t, "PVT_1", itemN(11), "o_done", "U_me")
	approvals(apvY, write("PVT_1", itemN(12)), write("PVT_1", itemN(13)))
	approvals(apvZ, write("PVT_2", two(1)))
	e.queue(t, "PVT_2", two(2), "o_done", "U_me")
	for _, id := range []string{apvX, apvY, apvZ} {
		e.approve(t, id)
	}
	e.f.setFail[item0] = refusedErr{"FORBIDDEN", "Resource not accessible"}
	res, _ := e.p.Push(context.Background())
	// item0 (GitHub's answer), then PVT_1's 10, 11 and 12; 13 stopped with 12
	if res.Sent != 11 || res.Failed != 5 {
		t.Errorf("sent %d failed %d, want 11 and 5 (%+v)", res.Sent, res.Failed, res)
	}
	for i := 10; i <= 13; i++ {
		if n := e.setsOf(itemN(i)); n != 0 {
			t.Errorf("item %d of the refused project was sent %d times", i, n)
		}
	}
	for i, want := range []int{0, 1, 1} {
		if n := e.setsOf(two(i)); n != want {
			t.Errorf("PVT_2's item %d was sent %d times, want %d", i, n, want)
		}
	}
	for id, want := range map[string]approval.State{apvX: approval.StateFailed, apvY: approval.StateFailed, apvZ: approval.StateDone} {
		if s, r := e.state(t, id); s != want {
			t.Errorf("approval %s: %s (%s), want %s", id, s, r, want)
		}
	}
	if rows := e.rows(t, apvX); rows["gh:"+two(0)] != "awaiting_approval" || rows["gh:"+itemN(10)] != "awaiting_approval" {
		t.Errorf("entries of the first: %v", rows)
	}
	e.now = e.now.Add(time.Hour)
	e.pushLoose()
	if n := e.setsOf(two(0)); n != 0 {
		t.Errorf("an entry of a failed approval was sent later")
	}
}

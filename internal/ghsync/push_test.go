package ghsync

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

func (f *fakeClient) ItemValues(ctx context.Context, ids []string) (ghmodel.ItemValuesAnswer, error) {
	if err := f.next("values " + strings.Join(ids, ",")); err != nil {
		return ghmodel.ItemValuesAnswer{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := ghmodel.ItemValuesAnswer{Items: map[string]ghmodel.ItemValues{}, Viewer: f.viewer, Rate: f.rate}
	for _, id := range ids {
		found := false
		for pid, its := range f.items {
			for _, it := range its {
				if it.ID == id {
					out.Items[id] = ghmodel.ItemValues{ID: id, Project: pid, Values: maps.Clone(it.Values)}
					found = true
				}
			}
		}
		if !found {
			out.Missing = append(out.Missing, id)
		}
	}
	return out, nil
}

func (f *fakeClient) SetFields(ctx context.Context, sets []ghmodel.FieldSet) ([]error, error) {
	if err := f.next("set"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, sets)
	if len(f.setsFail) > 0 {
		e := f.setsFail[0]
		f.setsFail = f.setsFail[1:]
		if e != nil {
			return nil, e
		}
	}
	errs := make([]error, len(sets))
	for i, s := range sets {
		if e := f.setFail[s.Item]; e != nil {
			errs[i] = e
			continue
		}
		for j, it := range f.items[s.Project] {
			if it.ID != s.Item {
				continue
			}
			it.Values = maps.Clone(it.Values)
			if fv, ok := ghmodel.FieldValueOf(s.Type, s.Value); ok {
				it.Values[s.Field] = fv
			} else {
				delete(it.Values, s.Field)
			}
			f.items[s.Project][j] = it
		}
	}
	return errs, nil
}

// gqlErr is a GraphQL error of GitHub's answer (as *github.APIError is).
type gqlErr struct{ typ, msg string }

func (e gqlErr) Error() string          { return e.msg }
func (e gqlErr) GraphQLType() string    { return e.typ }
func (e gqlErr) GraphQLMessage() string { return e.msg }

// secondaryErr is GitHub's secondary rate limit without a time.
type secondaryErr struct{}

func (secondaryErr) Error() string        { return "secondary rate limit" }
func (secondaryErr) SecondaryLimit() bool { return true }

type pushEnv struct {
	f     *fakeClient
	st    *store.Store
	p     *Provider
	now   time.Time
	slept time.Duration
}

// newPushEnv syncs project amasok/1 (PVT_1, n items, Status "o_todo") the viewer may change.
func newPushEnv(t *testing.T, n int) *pushEnv {
	t.Helper()
	e := &pushEnv{st: openStore(t), f: newFake(), now: t0}
	e.f.project("amasok/1", "PVT_1", n, t0)
	pr := e.f.projects["amasok/1"]
	pr.CanUpdate = true
	e.f.projects["amasok/1"] = pr
	e.f.setFail = map[string]error{}
	e.p = provider(e.f, e.st, Config{Projects: []string{"amasok/1"}, Now: func() time.Time { return e.now },
		Sleep: func(ctx context.Context, d time.Duration) error { e.slept += d; e.now = e.now.Add(d); return nil }})
	syncAt(t, e.p, &e.now, t0, true)
	return e
}

func (e *pushEnv) queue(t *testing.T, project, item, option, viewer string) int64 {
	t.Helper()
	var v any
	if option != "" {
		v = option
	}
	q, err := e.st.QueueGitHubFields(context.Background(), []readmodel.GitHubFieldWrite{{Item: "gh:" + item, Project: "gh:" + project,
		Field: "F_status", FieldName: "Status", Type: outbox.FieldSingleSelect, Value: v, ItemName: "t " + item, By: "tui", Viewer: viewer}}, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return q[0].ID
}

func (e *pushEnv) push(t *testing.T) readmodel.PushResult {
	t.Helper()
	res, err := e.p.Push(context.Background())
	if err != nil {
		t.Fatalf("push: %v (%+v)", err, res)
	}
	return res
}

// fakeStatus is the fake GitHub's Status of item of project.
func (e *pushEnv) fakeStatus(project, item string) string {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	for _, it := range e.f.items[project] {
		if it.ID == item {
			return it.Values["F_status"].Option
		}
	}
	return "(none)"
}

func (e *pushEnv) setFake(project, item, option string) {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	for j, it := range e.f.items[project] {
		if it.ID == item {
			it.Values = map[string]ghmodel.FieldValue{"F_status": {Option: option}}
			e.f.items[project][j] = it
		}
	}
}

func (e *pushEnv) ops(t *testing.T) []store.Op {
	t.Helper()
	ops, err := e.st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

const item0 = "PVTI_PVT_1_0"

// A change is read first, then sent; the entry goes.
func TestPushSendsField(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	before := e.f.requests
	res := e.push(t)
	if res.Sent != 1 || res.Remaining != 0 || e.fakeStatus("PVT_1", item0) != "o_done" || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v, GitHub %q, ops %v", res, e.fakeStatus("PVT_1", item0), e.ops(t))
	}
	if q := e.f.queries[before:]; len(q) != 2 || !strings.HasPrefix(q[0], "values ") || q[1] != "set" {
		t.Errorf("requests %v", q)
	}
	// Nothing left: nothing asked.
	before = e.f.requests
	e.push(t)
	if e.f.requests != before {
		t.Error("a send without entries asked GitHub")
	}
}

// A value GitHub already has is not sent again; one GitHub changed meanwhile is a conflict.
func TestPushReadsFirst(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.queue(t, "PVT_1", "PVTI_PVT_1_1", "o_done", "U_me")
	e.setFake("PVT_1", item0, "o_done")
	e.setFake("PVT_1", "PVTI_PVT_1_1", "o_other")
	res := e.push(t)
	if res.Sent != 1 || res.Conflicts != 1 || len(e.f.sets) != 0 {
		t.Fatalf("result %+v, sets %v", res, e.f.sets)
	}
	ops := e.ops(t)
	if len(ops) != 1 || ops[0].State != outbox.StateConflict || ops[0].Conflict["value"] != "o_other" {
		t.Errorf("ops %+v", ops)
	}
}

// Eleven changes go in two requests at least a second apart.
func TestPushBatches(t *testing.T) {
	e := newPushEnv(t, 11)
	for i := range 11 {
		e.queue(t, "PVT_1", itemN(i), "o_done", "U_me")
	}
	res := e.push(t)
	if res.Sent != 11 || len(e.f.sets) != 2 || len(e.f.sets[0]) != 10 || len(e.f.sets[1]) != 1 {
		t.Fatalf("result %+v, sets %d", res, len(e.f.sets))
	}
	if e.slept < WriteGap {
		t.Errorf("slept %v between the writes", e.slept)
	}
}

func itemN(i int) string { return "PVTI_PVT_1_" + strconv.Itoa(i) }

// A secondary limit pauses the sends (60 s, then doubling); the entries wait unsent.
func TestPushSecondaryLimit(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setsFail = []error{secondaryErr{}, secondaryErr{}}
	res := e.push(t)
	if res.Held != HeldPause || res.Remaining != 1 {
		t.Fatalf("result %+v", res)
	}
	if ops := e.ops(t); ops[0].State != outbox.StatePending || ops[0].Attempts != 0 {
		t.Fatalf("entry %+v", ops[0])
	}
	before := e.f.requests
	e.now = e.now.Add(30 * time.Second)
	if res := e.push(t); res.Held != HeldPause || e.f.requests != before {
		t.Fatalf("sent during the pause: %+v", res)
	}
	e.now = e.now.Add(31 * time.Second)
	res = e.push(t)
	until, _ := time.Parse(time.RFC3339, res.HeldUntil)
	if res.Held != HeldPause || until.Sub(e.now) < 119*time.Second {
		t.Fatalf("second pause %+v (now %v)", res, e.now)
	}
	e.now = until
	if res := e.push(t); res.Sent != 1 {
		t.Fatalf("after the pause %+v", res)
	}
}

// Without the scope, GitHub's writes stop until a change is queued again (or the user asks).
func TestPushScopeHolds(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setFail[item0] = gqlErr{"INSUFFICIENT_SCOPES", "Your token has not been granted the required scopes"}
	if res := e.push(t); res.Held != HeldScope || res.Remaining != 1 {
		t.Fatalf("result %+v", res)
	}
	before := e.f.requests
	if res := e.push(t); res.Held != HeldScope || e.f.requests != before {
		t.Fatalf("tried again: %+v", res)
	}
	delete(e.f.setFail, item0)
	e.queue(t, "PVT_1", "PVTI_PVT_1_1", "o_done", "U_me")
	if res := e.push(t); res.Sent != 2 || res.Held != "" {
		t.Fatalf("after a change queued %+v", res)
	}
}

// A project refused fails its own entries only, and is taken as read-only.
func TestPushForbiddenProject(t *testing.T) {
	e := newPushEnv(t, 1)
	e.f.project("amasok/2", "PVT_2", 1, t0)
	pr := e.f.projects["amasok/2"]
	pr.CanUpdate = true
	e.f.projects["amasok/2"] = pr
	e.p.cfg.Projects = []string{"amasok/1", "amasok/2"}
	syncAt(t, e.p, &e.now, e.now.Add(time.Minute), true)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.queue(t, "PVT_2", "PVTI_PVT_2_0", "o_done", "U_me")
	e.f.setFail[item0] = gqlErr{"FORBIDDEN", "Resource not accessible by integration"}
	res := e.push(t)
	if res.Sent != 1 || res.Failed != 1 || e.fakeStatus("PVT_2", "PVTI_PVT_2_0") != "o_done" {
		t.Fatalf("result %+v", res)
	}
	can, err := e.st.GitHubProjectCanUpdate(context.Background(), "gh:PVT_1")
	if err != nil || can {
		t.Errorf("can_update %v %v", can, err)
	}
}

// An item gone from the project: its change is dropped, the item goes from the cache.
func TestPushItemGone(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.mu.Lock()
	e.f.items["PVT_1"] = e.f.items["PVT_1"][1:]
	e.f.mu.Unlock()
	res := e.push(t)
	if len(res.Discarded) != 1 || res.Discarded[0].Reason != ReasonItemGone || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v", res)
	}
	if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 1 {
		t.Errorf("items kept %v", ids)
	}
}

// Changes queued for another account are not sent with this one.
func TestPushOtherAccountHeld(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_other")
	res := e.push(t)
	if res.Held != HeldAccount || len(e.f.sets) != 0 || res.Remaining != 1 {
		t.Fatalf("result %+v", res)
	}
}

// No answer: the entry is read again first next time, and sent once.
func TestPushNoAnswer(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setsFail = []error{errors.New("connection reset")}
	if _, err := e.p.Push(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if ops := e.ops(t); len(ops) != 1 || ops[0].State != outbox.StatePending || !ops[0].Verify {
		t.Fatalf("entry %+v", ops)
	}
	if res := e.push(t); res.Sent != 1 || len(e.f.sets) != 2 {
		t.Fatalf("result %+v, sets %d", res, len(e.f.sets))
	}
}

// A sync sends first: the value fetched after is GitHub's new one, not the old one back.
func TestSyncPushesFirst(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	res := syncAt(t, e.p, &e.now, e.now.Add(time.Minute), true)
	if res.Push == nil || res.Push.Sent != 1 || e.fakeStatus("PVT_1", item0) != "o_done" {
		t.Fatalf("result %+v", res)
	}
}

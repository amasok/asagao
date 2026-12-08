package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// wantStore is a ProjectOpenStore answering state (or err), counting the calls.
type wantStore struct {
	state string
	err   error
	wants []string
}

func (w *wantStore) WantProject(_ context.Context, g string) (string, error) {
	w.wants = append(w.wants, g)
	return w.state, w.err
}

// openPort is an Asana port whose OpenProject answers res (or err), keeping what it was asked.
type openPort struct {
	fakePort
	res         readmodel.OpenResult
	err         error
	asked       []string
	completed   []bool
	hadDeadline bool
}

func (p *openPort) OpenProject(ctx context.Context, g string, withCompleted bool) (readmodel.OpenResult, error) {
	p.asked = append(p.asked, g)
	p.completed = append(p.completed, withCompleted)
	_, p.hadDeadline = ctx.Deadline()
	return p.res, p.err
}

func openRemote(p *openPort) *Remote {
	return NewRemote(RemoteConfig{Connect: func(context.Context) (AsanaPort, error) { return p, nil }})
}

func TestOpenProject(t *testing.T) {
	ctx := context.Background()
	errReach := errors.New("offline")
	errFetch := errors.New("boom")
	fetchedAll := readmodel.OpenResult{State: readmodel.TasksAll, Fetched: true, Tasks: 5, Requests: 2}
	cases := []struct {
		name      string
		state     string
		wantErr   error
		reach     error
		res       readmodel.OpenResult
		fetchErr  error
		asked     bool
		missing   bool
		done      bool
		err       error
		fetched   bool
		withTasks int
	}{
		{name: "already all cached", state: readmodel.TasksAll},
		{name: "recording failed", state: readmodel.TasksWanted, wantErr: errors.New("db")},
		{name: "fetched all", state: readmodel.TasksWanted, res: fetchedAll, asked: true, fetched: true, withTasks: 5},
		{name: "unreachable", state: readmodel.TasksWanted, reach: errReach, missing: true, err: errReach},
		{name: "unreachable, completed missing", state: readmodel.TasksOpen, reach: errReach, missing: true, done: true, err: errReach},
		{name: "fetch failed keeps the recorded state", state: readmodel.TasksOpen, fetchErr: errFetch, asked: true,
			missing: true, done: true, err: errFetch},
		{name: "fetched the incomplete ones only", state: readmodel.TasksWanted,
			res: readmodel.OpenResult{State: readmodel.TasksOpen, Fetched: true, Tasks: 3}, asked: true,
			missing: true, done: true, fetched: true, withTasks: 3},
		{name: "answered without fetching", state: readmodel.TasksWanted,
			res: readmodel.OpenResult{State: readmodel.TasksWanted}, asked: true, missing: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := &wantStore{state: c.state, err: c.wantErr}
			p := &openPort{res: c.res, err: c.fetchErr}
			u := NewUseCases(Ports{ProjectOpen: w}, nil)
			reached := 0
			got := u.OpenProject(ctx, openRemote(p), "P1", 0, func(context.Context) error { reached++; return c.reach })
			if len(w.wants) != 1 || w.wants[0] != "P1" {
				t.Errorf("WantProject calls = %v", w.wants)
			}
			// Asana is reached for only when the tasks are not all cached.
			if wantReach := c.wantErr == nil && c.state != readmodel.TasksAll; (reached == 1) != wantReach || reached > 1 {
				t.Errorf("reach called %d times, want it %v", reached, wantReach)
			}
			if asked := len(p.asked) > 0; asked != c.asked {
				t.Errorf("asked Asana = %v, want %v", asked, c.asked)
			}
			if c.asked && (p.asked[0] != "P1" || !p.completed[0]) {
				t.Errorf("OpenProject(%v, %v), want P1 with the completed ones", p.asked, p.completed)
			}
			if got.Missing != c.missing || got.DoneMissing != c.done || !errors.Is(got.Err, c.err) || (c.err == nil) != (got.Err == nil) {
				t.Errorf("got %+v, want missing=%v done=%v err=%v", got, c.missing, c.done, c.err)
			}
			if (got.Fetched != nil) != c.fetched || c.fetched && got.Fetched.Tasks != c.withTasks {
				t.Errorf("Fetched = %+v, want fetched=%v tasks=%d", got.Fetched, c.fetched, c.withTasks)
			}
		})
	}
}

// A nil reach asks Asana; a timeout bounds the fetch, none leaves it unbounded.
func TestOpenProjectReachAndTimeout(t *testing.T) {
	ctx := context.Background()
	u := NewUseCases(Ports{ProjectOpen: &wantStore{state: readmodel.TasksWanted}}, nil)
	p := &openPort{res: readmodel.OpenResult{State: readmodel.TasksAll}}
	if got := u.OpenProject(ctx, openRemote(p), "P1", time.Minute, nil); got.Missing || len(p.asked) != 1 || !p.hadDeadline {
		t.Errorf("got %+v, asked %v, deadline %v", got, p.asked, p.hadDeadline)
	}
	p = &openPort{res: readmodel.OpenResult{State: readmodel.TasksAll}}
	if u.OpenProject(ctx, openRemote(p), "P1", 0, nil); p.hadDeadline {
		t.Error("no timeout set a deadline")
	}
	// The timeout bounds the fetch only, not reaching Asana (the MCP connects unbounded).
	p = &openPort{res: readmodel.OpenResult{State: readmodel.TasksAll}}
	u.OpenProject(ctx, openRemote(p), "P1", time.Minute, func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); ok {
			t.Error("reach got the fetch's deadline")
		}
		return nil
	})
}

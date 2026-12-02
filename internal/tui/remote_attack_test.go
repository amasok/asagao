package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// rejectedPort is an Asana service whose token Asana rejects on every call.
type rejectedPort struct {
	app.AsanaPort
	err error
}

func (p *rejectedPort) FetchDetails(context.Context, string) error { return p.err }
func (p *rejectedPort) SearchTasks(context.Context, string, *bool, int) (readmodel.RemoteSearchResult, error) {
	return readmodel.RemoteSearchResult{}, p.err
}
func (p *rejectedPort) RunWith(context.Context, readmodel.SyncOptions) (readmodel.SyncResult, error) {
	return readmodel.SyncResult{}, p.err
}

func rejected() error {
	hint := (&auth.Source{Method: "personal_access_token"}).UnauthorizedHint()
	return fmt.Errorf("x: %w", &asana.Error{Status: 401, Hint: hint})
}

// A 401 on the detail fetch (not a sync) drops the connection: the next call connects
// again, so a login made meanwhile is picked up without waiting for a sync.
func TestAttackTUIDetailFetch401Reconnects(t *testing.T) {
	calls := 0
	m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow },
		Remote: connecting(func(context.Context) (app.AsanaPort, error) {
			calls++
			return &rejectedPort{err: rejected()}, nil
		})}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 220, Height: 30})
	goOnline(m, &rejectedPort{err: rejected()})
	m.detail.fetchingFor = ""
	h.run(m.fetchDetails("123"))
	if m.asana() != nil {
		t.Fatal("a 401 on the detail fetch kept the connection")
	}
	if err := m.deps.Remote.Connect(context.Background(), gid.PlaceAsana); err != nil || calls != 1 {
		t.Fatalf("Connect = %v after %d connections", err, calls)
	}
}

// A 401 on Asana search drops the connection too, and says how to log in.
func TestAttackTUISearch401Reconnects(t *testing.T) {
	calls := 0
	m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow },
		Remote: connecting(func(context.Context) (app.AsanaPort, error) {
			calls++
			return &rejectedPort{err: rejected()}, nil
		})}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 220, Height: 30})
	m.search.query = "x"
	h.run(m.searchAsana()) // connects, then 401
	if calls != 1 {
		t.Fatalf("connected %d times", calls)
	}
	if m.asana() != nil {
		t.Fatal("online after a 401")
	}
	if !strings.Contains(m.status, "Asana では探せませんでした") {
		t.Fatalf("status %q", m.status)
	}
	h.run(m.searchAsana())
	if calls != 2 {
		t.Fatalf("the search after a 401 connected %d times in all, want 2", calls)
	}
}

// A Deps with no Remote and a Connect that gives a typed nil never panic the screen: syncing
// fails quietly and Asana stays offline.
func TestAttackTUINoRemoteAndTypedNil(t *testing.T) {
	var nilPort *rejectedPort
	for name, remote := range map[string]*app.Remote{
		"nil Remote": nil,
		"typed nil":  connecting(func(context.Context) (app.AsanaPort, error) { return nilPort, nil }),
	} {
		t.Run(name, func(t *testing.T) {
			m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow }, Remote: remote}))
			h := &harness{t: t, m: m}
			h.send(tea.WindowSizeMsg{Width: 220, Height: 30})
			h.run(m.Init())
			h.run(m.startSync())
			m.search.query = "x"
			h.run(m.searchAsana())
			h.run(m.fetchDetails("1"))
			if m.asana() != nil || m.nameFinder() != nil {
				t.Fatal("online without a connection")
			}
			_ = m.View()
		})
	}
}

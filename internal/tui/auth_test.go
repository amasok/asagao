package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
)

// Not logged in, or a token Asana rejects: the TUI says how to log in, and the next sync
// connects again so a login made meanwhile in another terminal is picked up.
func TestSyncLoginProblemRebuildsSyncer(t *testing.T) {
	calls := 0
	nextErr := error(auth.ErrNotLoggedIn)
	m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow },
		Remote: connecting(func(context.Context) (app.AsanaPort, error) {
			calls++
			return nil, nextErr
		})}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 220, Height: 30})
	h.run(m.Init())
	h.run(m.startSync())
	if calls == 0 {
		t.Fatal("the Remote should have connected")
	}
	if s := h.screen(); !strings.Contains(s, "未ログイン") || !strings.Contains(s, "auth login --pat") {
		t.Fatalf("not logged in should be shown with the PAT login:\n%s", s)
	}

	// A sync whose token is rejected (e.g. a revoked PAT) drops the connection.
	hint := (&auth.Source{Method: "personal_access_token"}).UnauthorizedHint()
	built := &failingPort{err: fmt.Errorf("ユーザー情報の取得: %w", &asana.Error{Status: 401, Hint: hint})}
	goOnline(m, built)
	h.run(m.startSync())
	if m.asana() != nil {
		t.Fatal("the connection should be dropped after a 401")
	}
	if s := h.screen(); !strings.Contains(s, "ログインし直してください") || !strings.Contains(s, "auth login --pat") {
		t.Fatalf("a 401 should say how to log in again:\n%s", s)
	}
	before := calls
	h.run(m.startSync())
	if calls != before+1 {
		t.Fatalf("the next sync should connect again (connections %d -> %d)", before, calls)
	}

	// Other errors (Asana down) keep the connection: nothing about the login changed.
	built.err = &asana.Error{Status: 503}
	goOnline(m, built)
	h.run(m.startSync())
	if m.asana() == nil {
		t.Fatal("a 5xx should keep the connection")
	}
	if s := h.screen(); strings.Contains(s, "ログインし直して") || strings.Contains(s, "未ログイン") {
		t.Fatalf("a 5xx is not a login problem:\n%s", s)
	}
	built.err = errors.New("boom")
	h.run(m.startSync())
	if m.asana() == nil {
		t.Fatal("an unrelated error should keep the connection")
	}
}

// A login as someone else made in another terminal (auth.ErrLoginReplaced): the TUI syncs
// again at once with a new connection, so the account check applies without waiting.
func TestLoginReplacedSyncsAgainAtOnce(t *testing.T) {
	calls := 0
	m := New(context.Background(), onStore(fixtureStore(t), Deps{Now: func() time.Time { return testNow },
		Remote: connecting(func(context.Context) (app.AsanaPort, error) {
			calls++
			return nil, errors.New("offline")
		})}))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 220, Height: 30})
	built := &failingPort{err: fmt.Errorf("push: %w", auth.ErrLoginReplaced)}
	goOnline(m, built)
	h.run(m.startSync())
	if m.asana() != nil {
		t.Fatal("the connection should be dropped")
	}
	if calls != 1 {
		t.Fatalf("a new connection should be made right away (connected %d times)", calls)
	}
}

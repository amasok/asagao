package sync

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// FindSentTask looks for a task a send of a local-only task may have made (Issue #99):
// the one of that name, made by the user since the send; not found is trusted only some
// time after the send.
func TestFindSentTask(t *testing.T) {
	created := now.Add(time.Minute).Format(time.RFC3339)
	later := now.Add(3 * time.Minute).Format(time.RFC3339)
	earliest := now.Add(30 * time.Second).Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/users/me":
			_, _ = w.Write([]byte(`{"data":{"gid":"me"}}`))
		case "/tasks":
			if r.URL.Query().Get("project") != "p1" {
				t.Errorf("listed %s", r.URL)
			}
			_, _ = w.Write([]byte(`{"data":[
				{"gid":"1","name":"上げた","created_at":"` + created + `","created_by":{"gid":"me"}},
				{"gid":"2","name":"上げた","created_at":"` + created + `","created_by":{"gid":"someone"}},
				{"gid":"3","name":"古い","created_at":"2020-01-01T00:00:00Z","created_by":{"gid":"me"}},
				{"gid":"4","name":"二つ","created_at":"` + created + `"},
				{"gid":"5","name":"二つ","created_at":"` + created + `"},
				{"gid":"6","name":"三つ","created_at":"` + later + `","created_by":{"gid":"me"}},
				{"gid":"7","name":"三つ","created_at":"` + created + `","created_by":{"gid":"me"}},
				{"gid":"8","name":"三つ","created_at":"` + earliest + `","created_by":{"gid":"someone"}}]}`))
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	c := asana.NewClient(srv.Client())
	c.BaseURL = srv.URL
	clock := now.Add(time.Hour)
	s := &Syncer{API: c, Store: st, now: func() time.Time { return clock }}
	q := func(name string) readmodel.SentTaskQuery {
		return readmodel.SentTaskQuery{Project: "p1", Name: name, Since: now}
	}
	if f, err := s.FindSentTask(ctx, q("上げた")); err != nil || f.GID != "1" || f.Several {
		t.Fatalf("found %+v %v", f, err)
	}
	taken := q("上げた")
	taken.Taken = []string{"1"}
	if f, err := s.FindSentTask(ctx, taken); err != nil || f.GID != "" {
		t.Fatalf("taken: %+v %v", f, err)
	}
	if f, err := s.FindSentTask(ctx, q("古い")); err != nil || f.GID != "" {
		t.Fatalf("made before the send: %+v %v", f, err)
	}
	// several made by the user since the send: one of them is the send's, so the earliest
	// is taken (made twice, the first is the one the send made), not left waiting for ever
	if f, err := s.FindSentTask(ctx, q("三つ")); err != nil || f.GID != "7" || !f.Several {
		t.Fatalf("several: %+v %v", f, err)
	}
	if f, err := s.FindSentTask(ctx, q("二つ")); err != nil || f.GID != "4" || !f.Several {
		t.Fatalf("several made at once: %+v %v", f, err)
	}
	taken = q("三つ")
	taken.Taken = []string{"7"}
	if f, err := s.FindSentTask(ctx, taken); err != nil || f.GID != "6" || f.Several {
		t.Fatalf("the other taken: %+v %v", f, err)
	}
	clock = now.Add(10 * time.Second) // right after the send: not found is not trusted yet
	if f, err := s.FindSentTask(ctx, q("無い")); !errors.Is(err, ErrNotSettled) || f.GID != "" {
		t.Fatalf("too soon: %+v %v", f, err)
	}
	if _, err := s.FindSentTask(ctx, readmodel.SentTaskQuery{Name: "どこにも"}); err != nil {
		t.Fatalf("nowhere to look: %v", err)
	}
}

// Where a send was to go is gone from Asana (its project, parent or workspace answers
// 404): what was made there went with it, so the task is not in Asana, and the check says
// so instead of failing for ever. A 403 (not allowed to look) is still not known.
func TestFindSentTaskWhereGone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/users/me":
			_, _ = w.Write([]byte(`{"data":{"gid":"me"}}`))
		case r.URL.Path == "/tasks" && r.URL.Query().Get("project") == "hidden":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":[{"message":"forbidden"}]}`))
		case r.URL.Path == "/tasks", r.URL.Path == "/tasks/gone/subtasks":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[{"message":"not found"}]}`))
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetMeGID(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	c := asana.NewClient(srv.Client())
	c.BaseURL = srv.URL
	c.MaxRetries = 0
	s := &Syncer{API: c, Store: st, now: func() time.Time { return now.Add(10 * time.Second) }} // even right after the send
	for _, q := range []readmodel.SentTaskQuery{
		{Project: "gone", Name: "上げた", Since: now},
		{Parent: "gone", Name: "上げた", Since: now},
		{Assignee: "me", Workspace: "gone", Name: "上げた", Since: now},
	} {
		if f, err := s.FindSentTask(ctx, q); err != nil || f.GID != "" {
			t.Errorf("%+v: %+v %v", q, f, err)
		}
	}
	if f, err := s.FindSentTask(ctx, readmodel.SentTaskQuery{Project: "hidden", Name: "上げた", Since: now}); err == nil || f.GID != "" {
		t.Errorf("403 taken as not there: %+v %v", f, err)
	}
}

// A 404 to another account (logged in as someone else) only says that account cannot
// see where the send was to go: the task may be there, so it stays not known (Issue
// #118), and so does a list without the task. Before the first sync (or after a reset)
// there is no other account: the logged-in one's answer counts, as for Push.
func TestFindSentTaskNotFoundToAnotherAccount(t *testing.T) {
	for _, tc := range []struct {
		name, synced, asana string
		empty               bool // a list without the task (200), not a 404
		known               bool // not found is trusted
	}{
		{"another account", "me", "other", false, false},
		{"another account, an empty list", "me", "other", true, false},
		{"nothing synced", "", "other", false, true},
		{"the same account", "me", "me", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/users/me":
					_, _ = w.Write([]byte(`{"data":{"gid":"` + tc.asana + `"}}`))
				case "/tasks", "/tasks/p/subtasks":
					if tc.empty {
						_, _ = w.Write([]byte(`{"data":[]}`))
						return
					}
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"errors":[{"message":"not found"}]}`))
				default:
					t.Errorf("unexpected %s", r.URL)
				}
			}))
			defer srv.Close()
			ctx := context.Background()
			st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if tc.synced != "" {
				if err := st.SetMeGID(ctx, tc.synced); err != nil {
					t.Fatal(err)
				}
			}
			c := asana.NewClient(srv.Client())
			c.BaseURL = srv.URL
			c.MaxRetries = 0
			s := &Syncer{API: c, Store: st, now: func() time.Time { return now.Add(time.Hour) }}
			for _, q := range []readmodel.SentTaskQuery{
				{Project: "p", Name: "上げた", Since: now},
				{Parent: "p", Name: "上げた", Since: now},
				{Assignee: "me", Workspace: "w", Name: "上げた", Since: now},
			} {
				f, err := s.FindSentTask(ctx, q)
				if f.GID != "" || (err == nil) != tc.known {
					t.Errorf("%+v: %+v %v, want known %v", q, f, err, tc.known)
				}
			}
		})
	}
}

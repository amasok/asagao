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
				{"gid":"5","name":"二つ","created_at":"` + created + `"}]}`))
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
	if g, found, err := s.FindSentTask(ctx, q("上げた")); err != nil || !found || g != "1" {
		t.Fatalf("found %q %v %v", g, found, err)
	}
	taken := q("上げた")
	taken.Taken = []string{"1"}
	if _, found, err := s.FindSentTask(ctx, taken); err != nil || found {
		t.Fatalf("taken: %v %v", found, err)
	}
	if _, found, err := s.FindSentTask(ctx, q("古い")); err != nil || found {
		t.Fatalf("made before the send: %v %v", found, err)
	}
	if _, _, err := s.FindSentTask(ctx, q("二つ")); err == nil {
		t.Fatal("two candidates taken for one")
	}
	clock = now.Add(10 * time.Second) // right after the send: not found is not trusted yet
	if _, found, err := s.FindSentTask(ctx, q("無い")); !errors.Is(err, ErrNotSettled) || found {
		t.Fatalf("too soon: %v %v", found, err)
	}
	if _, _, err := s.FindSentTask(ctx, readmodel.SentTaskQuery{Name: "どこにも"}); err != nil {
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
		if g, found, err := s.FindSentTask(ctx, q); err != nil || found || g != "" {
			t.Errorf("%+v: %q %v %v", q, g, found, err)
		}
	}
	if _, found, err := s.FindSentTask(ctx, readmodel.SentTaskQuery{Project: "hidden", Name: "上げた", Since: now}); err == nil || found {
		t.Errorf("403 taken as not there: %v %v", found, err)
	}
}

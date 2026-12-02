package sync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// A 404 for where a send was to go is trusted as "not there" only when Asana answers as the
// synced account. When who we are cannot be told (Me fails, answers null), it stays not
// known; when it matches, it is "not there" and /users/me is asked once.
func TestAttackFindSentTask404Accounts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		me        func(w http.ResponseWriter)
		wantKnown bool
	}{
		{"same account", func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"data":{"gid":"me"}}`)) }, true},
		{"me 500", func(w http.ResponseWriter) {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"errors":[{"message":"x"}]}`))
		}, false},
		{"me 401", func(w http.ResponseWriter) {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"errors":[{"message":"x"}]}`))
		}, false},
		{"me null", func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"data":null}`)) }, false},
		{"me empty gid", func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"data":{"gid":""}}`)) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/users/me" {
					meCalls.Add(1)
					tc.me(w)
					return
				}
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"errors":[{"message":"not found"}]}`))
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
			s := &Syncer{API: c, Store: st, now: func() time.Time { return now.Add(10 * time.Second) }}
			q := readmodel.SentTaskQuery{Project: "gone", Name: "上げた", Since: now}
			for i := 0; i < 3; i++ {
				f, err := s.FindSentTask(ctx, q)
				if tc.wantKnown && (err != nil || f.GID != "") {
					t.Fatalf("call %d: %+v %v", i, f, err)
				}
				if !tc.wantKnown && (err == nil || f.GID != "") {
					t.Fatalf("call %d: taken as not there: %+v %v", i, f, err)
				}
			}
			if tc.wantKnown && meCalls.Load() > 2 {
				t.Errorf("/users/me asked %d times over 3 lookups of a confirmed account", meCalls.Load())
			}
		})
	}
}

// 403 and 5xx on the listing stay not known whatever the account is, and a found task is
// still found without asking who we are.
func TestAttackFindSentTaskOtherStatuses(t *testing.T) {
	for _, status := range []int{403, 429, 500, 502} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/users/me" {
				_, _ = w.Write([]byte(`{"data":{"gid":"me"}}`))
				return
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"errors":[{"message":"x"}]}`))
		}))
		ctx := context.Background()
		st, err := store.Open(ctx, filepath.Join(t.TempDir(), "store.db"))
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetMeGID(ctx, "me"); err != nil {
			t.Fatal(err)
		}
		c := asana.NewClient(srv.Client())
		c.BaseURL = srv.URL
		c.MaxRetries = 0
		s := &Syncer{API: c, Store: st, now: func() time.Time { return now.Add(time.Hour) }}
		f, err := s.FindSentTask(ctx, readmodel.SentTaskQuery{Project: "p", Name: "上げた", Since: now})
		if err == nil || f.GID != "" {
			t.Errorf("%d taken as not there: %+v %v", status, f, err)
		}
		st.Close()
		srv.Close()
	}
}

package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	stdsync "sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// A server with no Remote (offline only), or one whose Connect gives a nil *Syncer, never
// panics: writes stay queued, and sync and a remote search say why.
func TestAttackMCPNoRemoteAndTypedNil(t *testing.T) {
	var typedNil *sync.Syncer
	for name, remote := range map[string]*Server{
		"nil Remote": {},
		"typed nil": {Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			return typedNil, nil
		}, nil)},
	} {
		t.Run(name, func(t *testing.T) {
			st := seed(t)
			remote.app = wire.AgentUseCases(st)
			cs := connect(t, remote)
			var w WriteOutput
			call(t, cs, "update_task", map[string]any{"gid": "t1", "completed": true}, &w)
			if w.Sent {
				t.Fatalf("sent without a connection: %+v", w)
			}
			if n, _ := st.UnsentCount(context.Background()); n != 1 {
				t.Fatalf("queued %d, want 1", n)
			}
			if msg := toolError(call(t, cs, "sync", nil, nil)); msg == "" {
				t.Fatal("sync without a connection said nothing")
			}
			var out SearchOutput
			call(t, cs, "search_tasks", map[string]any{"query": "ソファ", "remote": true}, &out)
			if out.Count == 0 {
				t.Fatalf("the cache's matches were lost: %+v", out)
			}
		})
	}
}

// Many writes at once connect once, send them all, and race nothing.
func TestAttackMCPConcurrentWritesConnectOnce(t *testing.T) {
	st := seed(t)
	var mu stdsync.Mutex
	puts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/users/me":
			fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
		case r.Method == http.MethodPut:
			mu.Lock()
			puts++
			mu.Unlock()
			fmt.Fprint(w, `{"data":{"gid":"x","name":"x"}}`)
		default:
			fmt.Fprint(w, `{"data":{"gid":"x","name":"x"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	var builds atomic.Int32
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		builds.Add(1)
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		api.MaxRetries = 0
		return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
	}, nil)})
	var wg stdsync.WaitGroup
	for _, g := range []string{"t1", "t2", "t3", "t1", "t2", "t3"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			call(t, cs, "update_task", map[string]any{"gid": g, "completed": true}, nil)
		}()
	}
	wg.Wait()
	if builds.Load() != 1 {
		t.Fatalf("connected %d times", builds.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if puts == 0 {
		t.Fatal("nothing was sent")
	}
}

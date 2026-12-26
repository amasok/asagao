package sync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// A project made in Asana that could not be stored here is one that may have been made
// (Issue #458): told as "not made", the next send would make it a second time.
func TestCreateProjectUncheckedMadeButNotStored(t *testing.T) {
	ctx := context.Background()
	made := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/projects" && r.Method == http.MethodPost {
			made++
			fmt.Fprint(w, `{"data":{"gid":"P1","name":"新規","workspace":{"gid":"w1"}}}`)
			return
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "store.db")
	st, err := openStore(t, ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1"}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_p1 BEFORE INSERT ON projects WHEN NEW.gid = 'P1'
		BEGIN SELECT RAISE(ABORT, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	api := asana.NewClient(srv.Client())
	api.BaseURL = srv.URL
	api.MaxRetries = 0
	s := &Projects{API: api, Store: st}
	if _, unknown, err := s.CreateProjectUnchecked(ctx, "新規", ""); err == nil || !unknown || made != 1 {
		t.Errorf("made %d, unknown %v, err %v; want 1, true, an error", made, unknown, err)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER fail_p1"); err != nil {
		t.Fatal(err)
	}
	if p, unknown, err := s.CreateProjectUnchecked(ctx, "新規", ""); err != nil || unknown || p.GID != "P1" {
		t.Errorf("stored: %+v, unknown %v, err %v", p, unknown, err)
	}
}

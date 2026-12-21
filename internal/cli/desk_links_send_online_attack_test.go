package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// `project send --include-links` online reaches the fake Asana: the new project is made and
// the Asana tasks listed by reference are put in it (addProject), and without the flag
// they are not (Issue #313 stage 2 handover).
func TestLinksSendOnlineIncludeLinksReachesAsana(t *testing.T) {
	for _, include := range []bool{false, true} {
		t.Run(fmt.Sprint("include=", include), func(t *testing.T) {
			path := deskCLIEnv(t)
			t.Setenv(auth.EnvToken, "test-pat")
			st, err := openStore(t, context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertWorkspaces(context.Background(), []asana.Workspace{{GID: "w1", Name: "家"}}); err != nil {
				t.Fatal(err)
			}
			if err := st.ReplaceTeams(context.Background(), "w1", []asana.Team{{GID: "tm1", Name: "開発"}}); err != nil {
				t.Fatal(err)
			}
			st.Close()

			srv := fakeasana.New(t)
			srv.Me("me", "Me")
			srv.DataFunc("POST /projects", func(r *http.Request) string {
				return fmt.Sprintf(`{"gid":"p77","name":%q,"workspace":{"gid":"w1"}}`, fakeasana.Body(r)["name"])
			})
			srv.Handle("/", func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sections"):
					fakeasana.WriteData(w, `{"gid":"s77","name":"x"}`)
				case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/") && strings.Count(r.URL.Path, "/") == 2:
					fakeasana.WriteData(w, fmt.Sprintf(`{"gid":%q,"name":"task","workspace":{"gid":"w1"}}`, strings.TrimPrefix(r.URL.Path, "/tasks/")))
				case r.Method == http.MethodGet:
					fakeasana.WriteData(w, `[]`)
				default:
					fakeasana.WriteData(w, `{}`)
				}
			})
			run := func(args ...string) (string, string, error) {
				cmd := newTestRoot(srv.URL)
				var out, errOut bytes.Buffer
				cmd.SetOut(&out)
				cmd.SetErr(&errOut)
				cmd.SetArgs(args)
				err := cmd.ExecuteContext(context.Background())
				return out.String(), errOut.String(), err
			}
			must := func(args ...string) {
				t.Helper()
				if out, errOut, err := run(args...); err != nil {
					t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
				}
			}
			must("project", "create", "窓口", "--local-only")
			must("task", "create", "手元のメモ", "--local-only", "--project", "窓口")
			must("task", "link", "t1", "--project", "窓口")
			args := []string{"project", "send", "窓口", "--team", "開発"}
			if include {
				args = append(args, "--include-links")
			}
			out, errOut, err := run(args...)
			if err != nil {
				t.Fatalf("send: %v\n%s%s\nrequests %v", err, out, errOut, srv.Paths())
			}
			reqs := srv.Paths()
			if !containsPath(reqs, "POST /projects") {
				t.Fatalf("no project made: %v", reqs)
			}
			added := false
			for _, r := range reqs {
				if strings.Contains(r, "/tasks/t1/addProject") {
					added = true
				}
			}
			if added != include {
				t.Errorf("include=%v: t1 addProject reached Asana = %v; requests %v\nout:\n%s", include, added, reqs, out)
			}
			for _, r := range reqs {
				if strings.Contains(r, "desk:") {
					t.Errorf("a request names local-only data: %s", r)
				}
			}
		})
	}
}

func containsPath(reqs []string, want string) bool {
	for _, r := range reqs {
		if r == want || strings.HasPrefix(r, want+" ") || strings.HasPrefix(r, want+"?") {
			return true
		}
	}
	return false
}

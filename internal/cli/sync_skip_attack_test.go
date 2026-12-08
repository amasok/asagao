package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/auth"
)

// A project that Asana refuses (403) is skipped by `asagao sync`: the command succeeds, the
// line about it is in English, names the project without its control characters, and --json
// has it in "skipped".
func TestAttackSyncSkippedProjectLine(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		authTestEnv(t, "[sync]\nall_projects = true\n")
		t.Setenv(auth.EnvToken, "pat")
		asana := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			switch {
			case r.URL.Path == "/users/me":
				fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
			case r.URL.Path == "/workspaces":
				fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
			case r.URL.Path == "/projects":
				fmt.Fprint(w, `{"data":[{"gid":"p1","name":"Good","members":[{"gid":"me"}]},
					{"gid":"p2","name":"Bad\u001b[31m\nname","members":[{"gid":"me"}]}]}`)
			case r.URL.Path == "/events":
				w.WriteHeader(http.StatusPreconditionFailed)
				fmt.Fprintf(w, `{"errors":[{"message":"Sync token invalid or too old"}],"sync":"T-%s"}`, q.Get("resource"))
			case r.URL.Path == "/projects/p2/sections" || (r.URL.Path == "/tasks" && q.Get("project") == "p2"):
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"errors":[{"message":"no"}]}`)
			default:
				fmt.Fprint(w, `{"data":[]}`)
			}
		}))
		cmd := newRoot(&app{wiring: testWiring(), baseURL: asana.URL})
		var o, e bytes.Buffer
		cmd.SetOut(&o)
		cmd.SetErr(&e)
		args := []string{"sync"}
		if asJSON {
			args = []string{"--json", "sync"}
		}
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		asana.Close()
		if err != nil {
			t.Fatalf("json=%v: %v\n%s%s", asJSON, err, o.String(), e.String())
		}
		out := o.String()
		if strings.Contains(out, "\x1b") {
			t.Errorf("json=%v: escape in the output: %q", asJSON, out)
		}
		if asJSON {
			if !strings.Contains(out, `"skipped"`) || !strings.Contains(out, `"p2"`) || !strings.Contains(out, "forbidden") {
				t.Errorf("--json lacks the skipped project:\n%s", out)
			}
			continue
		}
		want := "Could not sync 1 project (the next sync tries again): Bad[31m name (no access)"
		if !strings.Contains(out, want) {
			t.Errorf("no line %q in:\n%s", want, out)
		}
		if strings.Count(out, "Could not sync") != 1 {
			t.Errorf("the line is not once:\n%s", out)
		}
		if strings.Contains(e.String(), "Could not sync") {
			t.Errorf("the skipped line on stderr: %q", e.String())
		}
	}
}

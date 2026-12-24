package mcpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/ghsync"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/wire"
)

// githubKey is get_task's "github" key, as an agent reads it.
type githubKey struct {
	CanUpdate *bool `json:"can_update"`
	Fields    []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Value   string `json:"value"`
		Options []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"options"`
	} `json:"fields"`
}

// A change GitHub refused fails; resolve_outbox's retry sends it to GitHub (not Asana).
func TestResolveOutboxRetryGitHub(t *testing.T) {
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	s, st := githubServerStore(t, f)
	cs := connect(t, s)
	f.Fail("SetFields", http.StatusOK, "Something went wrong")
	var out WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, &out)
	ops, err := st.ListOps(context.Background())
	if err != nil || out.Sent || len(ops) != 1 || ops[0].State != store.OpFailed {
		t.Fatalf("refused: %+v, ops %+v %v", out, ops, err)
	}
	f.Clear("SetFields")
	out = WriteOutput{}
	call(t, cs, "resolve_outbox", map[string]any{"id": ops[0].ID, "action": "retry"}, &out)
	if !out.Sent || !strings.Contains(out.Note, "GitHub に送りました") {
		t.Errorf("retry %+v", out)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_D" {
		t.Errorf("GitHub %v", v)
	}
}

// resolve_outbox's retry of a GitHub field's change counts in the hour's bound of field
// writes (#149): repeating it on a change GitHub keeps refusing is refused at the bound,
// with the entry left failed and nothing more sent to GitHub.
func TestResolveOutboxRetryGitHubPerHour(t *testing.T) {
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	s, st := githubServerStore(t, f)
	cs := connect(t, s)
	f.Fail("SetFields", http.StatusOK, "Something went wrong")
	var out WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, &out)
	ctx := context.Background()
	ops, err := st.ListOps(ctx)
	if err != nil || len(ops) != 1 || ops[0].State != store.OpFailed {
		t.Fatalf("refused: %+v, ops %+v %v", out, ops, err)
	}
	id := ops[0].ID
	// Other writes of the hour (a push to GitHub takes about a second here): update_task
	// took one, these all but three, the retries the last two.
	if !s.githubFieldWrites.takeN(s.Now(), githubFieldWritesPerHour, githubFieldWritesPerHour-3) {
		t.Fatal("the hour's writes")
	}
	for i := range 2 {
		if _, _, err := s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "retry"}); err != nil {
			t.Fatalf("retry %d: %v", i, err)
		}
	}
	_, _, err = s.resolveOutbox(ctx, nil, ResolveOutboxInput{ID: id, Action: "retry"})
	if err == nil || !strings.Contains(err.Error(), "1 時間に GitHub に書ける回数") {
		t.Fatalf("the retry over the bound: %v", err)
	}
	if ops, err := st.ListOps(ctx); err != nil || len(ops) != 1 || ops[0].State != store.OpFailed {
		t.Errorf("after the refusal: %+v %v", ops, err)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_T" {
		t.Errorf("GitHub %v", v)
	}
}

// githubServer is projectsServer with GitHub's real provider against fake GitHub f.
func githubServer(t *testing.T, f *fakegithub.Server) *Server {
	s, _ := githubServerStore(t, f)
	return s
}

func githubServerStore(t *testing.T, f *fakegithub.Server) (*Server, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st := projectsSeed(t)
	gen, err := st.GitHubGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c, err := github.New("github_pat_TESTTEST123", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	if err != nil {
		t.Fatal(err)
	}
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil))
	return &Server{app: uc.ForAgents(), Remote: withGitHub(ghsync.New(c, st, ghsync.Config{Generation: gen}))}, st
}

// get_task gives an agent every field of the item's project with its id and choices, and
// whether it can change them; update_task then changes one through GitHub's GraphQL (one
// mutation, the option's id from the cache), and what get_task did not offer is refused
// before GitHub is asked.
func TestGitHubFieldsEndToEnd(t *testing.T) {
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	items.Set("PVTI_1", "F_D", map[string]any{"date": "2026-11-15"})
	s := githubServer(t, f)
	cs := connect(t, s)

	var got struct {
		Task struct {
			GitHub githubKey `json:"github"`
		} `json:"task"`
	}
	call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true}, &got)
	g := got.Task.GitHub
	if g.CanUpdate == nil || !*g.CanUpdate || len(g.Fields) != 2 {
		t.Fatalf("github %+v", g)
	}
	if st := g.Fields[0]; st.ID != "F_S" || st.Value != "Todo" || len(st.Options) != 2 || st.Options[1].ID != "O_D" || st.Options[1].Name != "Done" {
		t.Errorf("Status %+v", st)
	}
	if due := g.Fields[1]; due.ID != "F_D" || due.Options != nil {
		t.Errorf("Due date %+v", due)
	}

	var out WriteOutput
	call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"F_S": "done", "Due date": nil}}, &out)
	if !out.Sent || !strings.Contains(out.Note, "GitHub に送りました") {
		t.Errorf("update_task %+v", out)
	}
	if v := items.Value("PVTI_1", "F_S"); v["optionId"] != "O_D" {
		t.Errorf("GitHub's Status %v", v)
	}
	if v := items.Value("PVTI_1", "F_D"); v != nil {
		t.Errorf("GitHub's Due date %v", v)
	}
	if n := len(f.Queries()); n != 2 { // the read before, one mutation
		t.Errorf("%d requests: %+v", n, f.Queries())
	}

	for _, fields := range []map[string]any{{"Status": "Nope"}, {"Status": "O_X"}, {"Nope": "Todo"}, {"Due date": "someday"}} {
		if res := call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": fields}, nil); !res.IsError {
			t.Errorf("%v: not refused", fields)
		}
	}
	if res := call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_2", "name": "x", "custom_fields": map[string]any{"Status": "Done"}}, nil); !res.IsError {
		t.Error("a name for a GitHub item: not refused")
	}
	if n := len(items.Sets()); n != 2 || len(f.Queries()) != 2 {
		t.Errorf("GitHub was asked %d sets, %d requests", n, len(f.Queries()))
	}
}

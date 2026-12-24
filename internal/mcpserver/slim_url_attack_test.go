package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// Attack tests of Issue #239.

// hasKey reports whether JSON value v holds an object key k at any depth, with its path.
func hasKey(v any, k, path string) []string {
	var found []string
	switch x := v.(type) {
	case map[string]any:
		for key, c := range x {
			if key == k {
				found = append(found, path+"."+key)
			}
			found = append(found, hasKey(c, k, path+"."+key)...)
		}
	case []any:
		for i, c := range x {
			found = append(found, hasKey(c, k, fmt.Sprintf("%s[%d]", path, i))...)
		}
	}
	return found
}

func slimSeed(t *testing.T) (*Server, string) {
	t.Helper()
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "k1", Name: "k", Notes: "UNIQ-NOTES", HTMLNotes: "<body>UNIQ-NOTES</body>",
		Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	by := &asana.Ref{GID: "u2", Name: "Other-Person"}
	if err := st.ReplaceStories(ctx, "k1", []asana.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "UNIQ-COMMENT", HTMLText: "<body>UNIQ-COMMENT</body>", CreatedBy: by, CreatedAt: at},
		{GID: "a1", Type: "system", ResourceSubtype: "", Text: "UNIQ-ACT-NOSUB", CreatedBy: nil, CreatedAt: at.Add(time.Minute)},
		{GID: "a2", Type: "system", ResourceSubtype: "assigned", Text: "UNIQ-ACT-SAME", CreatedBy: by, CreatedAt: at.Add(2 * time.Minute)},
		{GID: "a3", Type: "system", ResourceSubtype: "assigned", Text: "UNIQ-ACT-SAME2", CreatedBy: by, CreatedAt: at.Add(2 * time.Minute)},
	}, at); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, d := outServer(t)
	_ = d
	s.app = wire.AgentUseCases(st)
	return s, "k1"
}

// The text content of the reply (what a client without structuredContent reads) and the
// out file do not hold the notes or the stories either.
func TestGetTaskSlimAllSurfaces(t *testing.T) {
	s, g := slimSeed(t)
	cs := connect(t, s)
	res := call(t, cs, "get_task", map[string]any{"gid": g, "offline": true, "include_activity": true}, nil)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	sc, _ := json.Marshal(res.StructuredContent)
	all := append(texts, string(sc))
	for _, s := range all {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatalf("not JSON: %s", s)
		}
		for _, k := range []string{"notes", "html_notes", "stories"} {
			if f := hasKey(v, k, ""); len(f) > 0 {
				t.Errorf("%v in %s", f, s)
			}
		}
		if n := strings.Count(s, "UNIQ-NOTES"); n != 1 {
			t.Errorf("notes %d times in %s", n, s)
		}
		if n := strings.Count(s, "UNIQ-COMMENT"); n != 1 {
			t.Errorf("comment %d times in %s", n, s)
		}
	}
	// the same through out
	var out GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true, "include_activity": true, "out": "k.json"}, &out)
	b, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"notes", "html_notes", "stories"} {
		if f := hasKey(v, k, ""); len(f) > 0 {
			t.Errorf("out file: %v", f)
		}
	}
	if n := strings.Count(string(b), "UNIQ-NOTES"); n != 1 {
		t.Errorf("out file: notes %d times", n)
	}
	if !strings.Contains(string(b), "UNIQ-ACT-SAME") {
		t.Errorf("out file has no activity")
	}
}

// Activity: a story without a subtype falls back to its type, one without an author has none,
// a comment is never in it, and the order of equal times is the reverse of the cache's.
func TestGetTaskActivityShape(t *testing.T) {
	s, g := slimSeed(t)
	cs := connect(t, s)
	var out GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true, "include_activity": true}, &out)
	if activityTotal(out) != 3 || len(out.Activity) != 3 {
		t.Fatalf("activity %+v total %d", out.Activity, activityTotal(out))
	}
	var texts []string
	for _, a := range out.Activity {
		texts = append(texts, a.Text)
	}
	if !slices.Equal(texts, []string{"UNIQ-ACT-SAME2", "UNIQ-ACT-SAME", "UNIQ-ACT-NOSUB"}) {
		t.Errorf("order %v", texts)
	}
	last := out.Activity[2]
	if last.Type != "system" || last.Author != "" {
		t.Errorf("no subtype / author: %+v", last)
	}
	// without include_activity the keys are absent, even activity_total
	res := call(t, cs, "get_task", map[string]any{"gid": g, "offline": true}, nil)
	b, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(b), "activity") {
		t.Errorf("activity keys without the flag: %s", b)
	}
}

// Exactly MaxActivity entries: all of them, total the same; none: no keys; only comments: none.
func TestGetTaskActivityBoundaries(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	mk := func(g string, n int, comment bool) {
		if err := st.UpsertTasks(ctx, []asana.Task{{GID: g, Name: g, Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1")}}}}); err != nil {
			t.Fatal(err)
		}
		var ss []asana.Story
		for i := range n {
			s := asana.Story{GID: fmt.Sprintf("%s-%d", g, i), Type: "system", ResourceSubtype: "x", Text: "t", CreatedAt: at.Add(time.Duration(i) * time.Minute)}
			if comment {
				s.Type = "comment"
			}
			ss = append(ss, s)
		}
		if err := st.ReplaceStories(ctx, g, ss, at); err != nil {
			t.Fatal(err)
		}
	}
	mk("e30", MaxActivity, false)
	mk("e31", MaxActivity+1, false)
	mk("e0", 0, false)
	mk("ec", 5, true)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	get := func(g string) GetTaskOutput {
		var out GetTaskOutput
		mustCall(t, cs, "get_task", map[string]any{"gid": g, "offline": true, "include_activity": true}, &out)
		return out
	}
	if o := get("e30"); len(o.Activity) != MaxActivity || activityTotal(o) != MaxActivity {
		t.Errorf("e30: %d of %d", len(o.Activity), activityTotal(o))
	}
	if o := get("e31"); len(o.Activity) != MaxActivity || activityTotal(o) != MaxActivity+1 {
		t.Errorf("e31: %d of %d", len(o.Activity), activityTotal(o))
	}
	if o := get("e0"); len(o.Activity) != 0 || activityTotal(o) != 0 {
		t.Errorf("e0: %+v", o)
	}
	if o := get("ec"); len(o.Activity) != 0 || activityTotal(o) != 0 || len(o.Comments) != 5 {
		t.Errorf("only comments: activity %+v, comments %d", o.Activity, len(o.Comments))
	}
}

// A desk: task: its comments are in comments only (no stories), no activity.
func TestGetTaskDeskSlim(t *testing.T) {
	st := seed(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var created map[string]any
	mustCall(t, cs, "create_task", map[string]any{"name": "https://app.asana.com/0/1/2", "notes": "UNIQ-DESK-NOTES", "local_only": true}, &created)
	g, _ := created["task_gid"].(string)
	if g == "" {
		t.Fatalf("no task_gid in %v", created)
	}
	mustCall(t, cs, "add_comment", map[string]any{"gid": g, "text": "https://app.asana.com/0/1/2"}, nil)
	res := call(t, cs, "get_task", map[string]any{"gid": g, "include_activity": true}, nil)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	var v any
	_ = json.Unmarshal(b, &v)
	for _, k := range []string{"notes", "html_notes", "stories", "activity", "activity_total"} {
		if f := hasKey(v, k, ""); len(f) > 0 {
			t.Errorf("desk: %v in %s", f, b)
		}
	}
	if n := strings.Count(string(b), "UNIQ-DESK-NOTES"); n != 1 {
		t.Errorf("desk notes %d times: %s", n, b)
	}
	// text arguments that are Asana URLs are kept as written
	if n := strings.Count(string(b), "https://app.asana.com/0/1/2"); n != 2 { // the name and the comment
		t.Errorf("URL texts rewritten? %d: %s", n, b)
	}
}

// The middleware leaves everything it cannot read, and the values that are not strings, as
// they are, and does not panic.
func TestAsanaURLArgsMalformed(t *testing.T) {
	u := "https://app.asana.com/0/1210000000000001/1210000000000002"
	for _, raw := range []string{
		``, `null`, `[]`, `"x"`, `123`, `{`, `{"gid":null}`, `{"gid":5}`, `{"gid":["` + u + `",5,null]}`,
		`{"gid":{"a":"` + u + `"}}`, `{"add_projects":"` + u + `"}`, `{"gid":"` + u + `","gid":"2"}`,
	} {
		p := &mcp.CallToolParamsRaw{Name: "get_task", Arguments: json.RawMessage(raw)}
		asanaURLArgs(p) // must not panic
		var before, after any
		_ = json.Unmarshal([]byte(raw), &before)
		_ = json.Unmarshal(p.Arguments, &after)
		if raw == `{"gid":"`+u+`","gid":"2"}` {
			continue
		}
		m, isObj := before.(map[string]any)
		if _, str := m["gid"].(string); !isObj || (!str && m["add_projects"] == nil) {
			if string(p.Arguments) != raw {
				t.Errorf("%s: rewritten to %s", raw, p.Arguments)
			}
		}
	}
	// a list: only the Asana URLs are rewritten; ["gid"] where a task is named by a URL with a trailing newline
	p := &mcp.CallToolParamsRaw{Arguments: json.RawMessage(`{"gid":"` + u + `\nhttps://evil.example"}`)}
	asanaURLArgs(p)
	if !strings.Contains(string(p.Arguments), "evil.example") {
		t.Errorf("two lines read as one URL: %s", p.Arguments)
	}
}

// A URL where a text is asked stays: the tools' name, notes and comment text.
func TestURLInTextArgumentsKept(t *testing.T) {
	u := "https://app.asana.com/0/1210000000000001/1210000000000002"
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))})
	var created map[string]any
	mustCall(t, cs, "create_task", map[string]any{"name": u, "notes": u, "local_only": true}, &created)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": created["task_gid"]}, &got)
	if got.Task == nil || got.Task.Name != u || got.DescriptionMarkdown != u {
		t.Errorf("name/notes rewritten: %+v %q", got.Task, got.DescriptionMarkdown)
	}
}

// --- ProbePlan ---

// A server that never answers: the start is not held beyond planProbeTimeout and the tools are not listed.
func TestPlanProbeHangs(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the probe's timeout")
	}
	st := seed(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	s := &Server{app: wire.AgentUseCases(st), ProbePlan: true, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		api.MaxRetries = 0
		return &sync.Syncer{API: api, Store: st}, nil
	}, nil)}
	start := time.Now()
	got := listed(t, s)
	if d := time.Since(start); d > 2*planProbeTimeout+5*time.Second {
		t.Errorf("start took %v", d)
	}
	for _, n := range goalToolNames {
		if slices.Contains(got, n) {
			t.Errorf("%s listed while Asana never answered", n)
		}
	}
	if slices.Contains(got, "list_tasks") == false {
		t.Errorf("the other tools are missing: %v", got)
	}
}

// 5xx and 429 are not a refusal of the plan: not listed now, and asked again at the next start.
func TestPlanProbeServerErrorsAreNotRemembered(t *testing.T) {
	for _, code := range []int{http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusUnauthorized, http.StatusForbidden} {
		st := seed(t)
		var n atomic.Int32 // goals and portfolios are asked at once
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(code)
			fmt.Fprint(w, `{"errors":[{"message":"x"}]}`)
		}))
		mk := func() *Server {
			return &Server{app: wire.AgentUseCases(st), ProbePlan: true, Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
				api := asana.NewClient(srv.Client())
				api.BaseURL = srv.URL
				api.MaxRetries = 0
				return &sync.Syncer{API: api, Store: st}, nil
			}, nil)}
		}
		got := listed(t, mk())
		for _, name := range goalToolNames {
			if slices.Contains(got, name) {
				t.Errorf("%d: %s listed", code, name)
			}
		}
		before := n.Load()
		listed(t, mk())
		if n.Load() == before {
			t.Errorf("%d: remembered as known (not asked at the next start)", code)
		}
		srv.Close()
	}
}

// --read-only does not stop the probe: the goal tools are reads.
func TestPlanProbeReadOnly(t *testing.T) {
	st := seed(t)
	f := &planAsana{paid: true}
	s := planServer(t, st, f)
	s.ReadOnly = true
	got := listed(t, s)
	for _, n := range goalToolNames {
		if !slices.Contains(got, n) {
			t.Errorf("read-only: %s not listed on a plan with it: %v", n, got)
		}
	}
	for _, w := range []string{"create_task", "update_task", "add_comment"} {
		if slices.Contains(got, w) {
			t.Errorf("read-only lists %s", w)
		}
	}
}

// Without ProbePlan nothing is asked and tools are listed (the library's default).
func TestPlanProbeOffByDefault(t *testing.T) {
	st := seed(t)
	f := &planAsana{}
	s := planServer(t, st, f)
	s.ProbePlan = false
	got := listed(t, s)
	if len(f.asked()) != 0 || !slices.Contains(got, "list_goals") {
		t.Errorf("asked %v, listed %v", f.asked(), got)
	}
}

// Goals are known and portfolios are not: only the unknown one is asked.
func TestPlanProbeAsksOnlyWhatIsUnknown(t *testing.T) {
	st := seed(t)
	if err := st.SetGoalsFetchedAt(context.Background(), "w1", time.Now()); err != nil {
		t.Fatal(err)
	}
	f := &planAsana{}
	got := listed(t, planServer(t, st, f))
	if !slices.Contains(got, "list_goals") || slices.Contains(got, "list_portfolios") {
		t.Errorf("listed %v", got)
	}
	if a := f.asked(); slices.Contains(a, "/goals") || !slices.Contains(a, "/portfolios") {
		t.Errorf("asked %v", a)
	}
}

// tools/list carries no outputSchema, for any tool.
func TestNoOutputSchemaAnywhere(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t))})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		b, _ := json.Marshal(tool)
		if strings.Contains(string(b), "outputSchema") || tool.OutputSchema != nil {
			t.Errorf("%s has an outputSchema", tool.Name)
		}
	}
}

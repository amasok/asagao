package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// These tests pin what the tools say before the entry points stop holding a *sync.Syncer
// (Issue #121, openspec place-providers 4 章). The expected text is what the tools said
// when they were written. How the server gets its Asana client is in pinServer only.

// pinServer is a server over st whose Asana is at srv (the way cli/mcp.go builds it:
// wire.Syncer over the client). It counts how many times the Asana client was made.
func pinServer(t *testing.T, st *store.Store, srv *httptest.Server, readOnly bool) (*Server, func() int) {
	t.Helper()
	var mu stdsync.Mutex
	made := 0
	return &Server{app: wire.AgentUseCases(st), ReadOnly: readOnly,
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			mu.Lock()
			made++
			mu.Unlock()
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			api.MaxRetries = 0
			return wire.Syncer(api, st, settings.Default()), nil
		}, func() *sync.Syncer { return wire.Syncer(nil, st, settings.Default()) })}, func() int {
		mu.Lock()
		defer mu.Unlock()
		return made
	}
}

var (
	pinTimeRe     = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z`)
	pinDurationRe = regexp.MustCompile(`"duration_ns": \d+`)
	pinDeskRe     = regexp.MustCompile(`(desk|local):[0-9a-f]{16}`)
	pinConfirmRe  = regexp.MustCompile(`"confirm": "[a-z2-7]{22}"`)
)

// pinNorm replaces the values that differ from run to run.
func pinNorm(s string) string {
	s = pinDurationRe.ReplaceAllString(s, `"duration_ns": 0`)
	s = pinTimeRe.ReplaceAllString(s, "TIME")
	s = pinConfirmRe.ReplaceAllString(s, `"confirm": "CONFIRM"`)
	seen := map[string]string{}
	count := map[string]int{}
	return pinDeskRe.ReplaceAllStringFunc(s, func(g string) string {
		if _, ok := seen[g]; !ok {
			prefix, _, _ := strings.Cut(g, ":")
			count[prefix]++
			seen[g] = fmt.Sprintf("%s:#%d", prefix, count[prefix])
		}
		return seen[g]
	})
}

// pinTool calls a tool and returns what it said: its structured output as JSON (keys in
// order), or "ERROR: " and its message.
func pinTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "PROTOCOL ERROR: " + err.Error()
	}
	if res.IsError {
		return "ERROR: " + toolError(res)
	}
	b, err := json.MarshalIndent(res.StructuredContent, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return pinNorm(string(b))
}

func pinEq(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s changed:\n--- got\n%s\n--- want\n%s", what, got, want)
	}
}

// pinAsana records every request and answers the sync's with an empty Asana of one
// workspace, task t1 as it is, and any change of it.
type pinAsana struct {
	mu   stdsync.Mutex
	reqs []string
}

func (f *pinAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	switch {
	case r.URL.Path == "/users/me":
		fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
	case r.URL.Path == "/workspaces":
		fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/tasks/t1":
		fmt.Fprint(w, `{"data":{"gid":"t1","name":"ソファを買う","notes":"3 人掛け","workspace":{"gid":"w1"}}}`)
	case r.Method == http.MethodGet && strings.Count(r.URL.Path, "/") == 2 && strings.HasPrefix(r.URL.Path, "/tasks/"):
		fmt.Fprintf(w, `{"data":{"gid":%q,"name":"x","workspace":{"gid":"w1"}}}`, strings.TrimPrefix(r.URL.Path, "/tasks/"))
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/tasks/"):
		fmt.Fprintf(w, `{"data":{"gid":%q,"name":"x","completed":true,"workspace":{"gid":"w1"}}}`, strings.TrimPrefix(r.URL.Path, "/tasks/"))
	case r.Method == http.MethodGet:
		fmt.Fprint(w, `{"data":[]}`)
	default:
		fmt.Fprint(w, `{"data":{}}`)
	}
}

func (f *pinAsana) count(req string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if r == req {
			n++
		}
	}
	return n
}

func (f *pinAsana) writes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var w []string
	for _, r := range f.reqs {
		if !strings.HasPrefix(r, "GET ") {
			w = append(w, r)
		}
	}
	return w
}

// sync_status, sync (the first is a full sync, the next one only the changes), and
// get_task refreshed from Asana.
func TestPinSyncAndGetTask(t *testing.T) {
	st := seed(t)
	f := &pinAsana{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s, made := pinServer(t, st, srv, false)
	cs := connectEn(t, s)

	const emptyStatus = `  "conflicts": 0,
  "failed": 0,
  "last_sync": "TIME",
  "local_only": {
    "open_tasks": 0,
    "projects": 0,
    "returned": [],
    "sending": 0,
    "tasks": 0
  },
  "open_tasks": 0,
  "outbox": [],
  "pending": 0,
  "skipped": [],
  "tasks": 0`
	// the same status, as the "status" of a sync's output (one level deeper)
	indented := strings.ReplaceAll(emptyStatus, "\n", "\n  ")
	pinEq(t, "sync_status before", pinTool(t, cs, "sync_status", nil), `{
  "conflicts": 0,
  "failed": 0,
  "local_only": {
    "open_tasks": 0,
    "projects": 0,
    "returned": [],
    "sending": 0,
    "tasks": 0
  },
  "open_tasks": 3,
  "outbox": [],
  "pending": 0,
  "tasks": 3
}`)
	if made() != 0 {
		t.Errorf("sync_status made the Asana client")
	}
	pinEq(t, "sync (full)", pinTool(t, cs, "sync", nil), `{
  "result": {
    "duration_ns": 0,
    "events": 0,
    "full": true,
    "listed": 0,
    "poll": true,
    "projects": 0,
    "pruned": 3,
    "push": {
      "conflicts": 0,
      "failed": 0,
      "remaining": 0,
      "sent": 0
    },
    "requests": 11,
    "tasks": 0,
    "workspaces": 1
  },
  "status": {
  `+indented+`
  }
}`)
	pinEq(t, "sync_status after", pinTool(t, cs, "sync_status", nil), "{\n"+emptyStatus+"\n}")
	pinEq(t, "sync (changes)", pinTool(t, cs, "sync", nil), `{
  "result": {
    "duration_ns": 0,
    "events": 0,
    "full": false,
    "listed": 0,
    "poll": false,
    "projects": 0,
    "pruned": 0,
    "push": {
      "conflicts": 0,
      "failed": 0,
      "remaining": 0,
      "sent": 0
    },
    "requests": 5,
    "tasks": 0,
    "workspaces": 1
  },
  "status": {
  `+indented+`
  }
}`)
	if got := made(); got != 1 {
		t.Errorf("the Asana client was made %d times for two syncs, want 1", got)
	}
	if n := f.count("GET /users/me"); n > 2 {
		t.Errorf("/users/me asked %d times for two syncs", n)
	}
	pinEq(t, "get_task", pinTool(t, cs, "get_task", map[string]any{"gid": "t1"}), `{
  "comments": [],
  "description_markdown": "3 人掛け",
  "task": {
    "assignee": null,
    "attachments": [],
    "completed": false,
    "created_at": "",
    "dependencies": [],
    "dependents": [],
    "details_fetched_at": "TIME",
    "followers": [],
    "gid": "t1",
    "liked": false,
    "memberships": [],
    "modified_at": "",
    "name": "ソファを買う",
    "num_likes": 0,
    "num_subtasks": 0,
    "parent": null,
    "pending": false,
    "permalink_url": "",
    "resource_subtype": "default_task",
    "subtasks": [],
    "tags": []
  }
}`)
	if w := f.writes(); len(w) != 0 {
		t.Errorf("wrote to Asana: %v", w)
	}
}

// Two writes through the same connection ask who the user is once.
func TestPinWritesAskTheAccountOnce(t *testing.T) {
	st := seed(t)
	f := &pinAsana{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s, made := pinServer(t, st, srv, false)
	cs := connectEn(t, s)
	for _, g := range []string{"t1", "t2", "t3"} {
		var w WriteOutput
		mustCall(t, cs, "update_task", map[string]any{"gid": g, "completed": true}, &w)
		if !w.Sent {
			t.Fatalf("update_task %s: %+v", g, w)
		}
	}
	if n := f.count("GET /users/me"); n != 1 {
		t.Errorf("/users/me asked %d times for three writes, want 1", n)
	}
	if made() != 1 {
		t.Errorf("the Asana client was made %d times", made())
	}
	if n := f.count("PUT /tasks/t1") + f.count("PUT /tasks/t2") + f.count("PUT /tasks/t3"); n != 3 {
		t.Errorf("writes %v", f.writes())
	}
}

// list_goals after the goals are fetched, from goalsServer's Asana.
func TestPinListGoals(t *testing.T) {
	s, _ := goalsServer(t)
	cs := connect(t, s)
	pinEq(t, "list_goals", pinTool(t, cs, "list_goals", nil), `{
  "fetched_at": "TIME",
  "goals": [
    {
      "gid": "g1",
      "name": "売上を伸ばす",
      "notes": "説明",
      "status": "green",
      "time_period": {
        "display_name": "Q4 FY26",
        "end_on": "2026-12-31",
        "gid": "tp1",
        "start_on": "2026-10-01"
      }
    }
  ],
  "periods": [
    {
      "display_name": "Q4 FY26",
      "end_on": "2026-12-31",
      "gid": "tp1",
      "period": "Q4",
      "start_on": "2026-10-01"
    }
  ]
}`)
	pinEq(t, "list_goals (period)", pinTool(t, cs, "list_goals", map[string]any{"period": "来年"}),
		`ERROR: 期間 "来年" はありません（Q4 FY26、または current）`)
}

// send_to_asana online: what it says for the dry run and the send, and what it asked
// Asana to write.
func TestPinSendToAsana(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAsEn(t, s, "pin")
	var top WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "家具を選ぶ", "local_only": true}, &top)
	var sub WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "寸法を測る", "parent": top.TaskGID, "local_only": true}, &sub)
	mustCall(t, cs, "add_comment", map[string]any{"gid": top.TaskGID, "text": "メモ"}, nil)
	args := map[string]any{"gid": top.TaskGID, "project": "新居", "section": "家具"}
	dry := map[string]any{"dry_run": true}
	for k, v := range args {
		dry[k] = v
	}
	pinEq(t, "send_to_asana dry_run", pinTool(t, cs, "send_to_asana", dry), `{
  "confirm": "CONFIRM",
  "dry_run": {
    "assignee": "not_sent",
    "comments": [
      {
        "gid": "desk:#1",
        "head": "メモ",
        "task_gid": "desk:#2"
      }
    ],
    "comments_sent": false,
    "tasks": [
      {
        "gid": "desk:#2",
        "name": "家具を選ぶ",
        "resource_subtype": "default_task"
      },
      {
        "gid": "desk:#3",
        "name": "寸法を測る",
        "resource_subtype": "default_task"
      }
    ]
  },
  "kept_local": [],
  "moved": [],
  "note": "dry run: nothing was sent. Show the user what would be sent, then send it with the same arguments and this confirm (within 10 minutes; refused when what would be sent changed meanwhile)",
  "sent": false
}`)
	if w := pinRequests(fake.requests(), true); len(w) != 0 {
		t.Errorf("the dry run wrote to Asana: %v", w)
	}
	pinEq(t, "send_to_asana", pinTool(t, cs, "send_to_asana", args), `{
  "kept_local": [
    "desk:#1"
  ],
  "moved": [
    {
      "from": "desk:#2",
      "to": "5001"
    },
    {
      "from": "desk:#3",
      "to": "5002"
    }
  ],
  "note": "sent to Asana as 5001; desk:#2 is no longer local-only, use 5001 from now on; 1 item(s) stay on this computer (kept_local); comments not sent go to a local-only memo task",
  "sent": true,
  "task_gid": "5001"
}`)
	want := []string{
		`POST /tasks {"data":{"name":"家具を選ぶ","projects":["p1"],"workspace":"w1"}}`,
		`POST /sections/s1/addTask {"data":{"task":"5001"}}`,
		`POST /tasks/5001/subtasks {"data":{"name":"寸法を測る"}}`,
	}
	if w := pinRequests(fake.requests(), true); fmt.Sprint(w) != fmt.Sprint(want) {
		t.Errorf("writes to Asana: %q\nwant %q", w, want)
	}
	pinEq(t, "send_to_asana again", pinTool(t, cs, "send_to_asana", args), `{
  "kept_local": [
    "desk:#1"
  ],
  "moved": [
    {
      "from": "desk:#2",
      "to": "5001"
    },
    {
      "from": "desk:#3",
      "to": "5002"
    }
  ],
  "note": "already sent: desk:#2 is Asana task 5001; use that gid",
  "sent": true,
  "task_gid": "5001"
}`)
}

// pinRequests are the requests of deskAsana ("METHOD URL BODY") as "METHOD /path BODY";
// only the writes with onlyWrites.
func pinRequests(reqs []string, onlyWrites bool) []string {
	var out []string
	for _, r := range reqs {
		if onlyWrites && strings.HasPrefix(r, "GET ") {
			continue
		}
		method, rest, _ := strings.Cut(r, " ")
		url, body, _ := strings.Cut(rest, " ")
		path, _, _ := strings.Cut(url, "?")
		out = append(out, strings.TrimSpace(method+" "+path+" "+body))
	}
	return out
}

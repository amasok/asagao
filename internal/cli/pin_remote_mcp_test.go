package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/auth"
)

// pinMCP runs `asagao mcp <args>` with its real wiring (the command builds the server),
// over pipes in place of stdin and stdout, and returns a client of it.
func pinMCP(t *testing.T, base string, args ...string) *mcp.ClientSession {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cmd := newTestRoot(base)
	cmd.SetArgs(append([]string{"mcp"}, args...))
	go func() { done <- cmd.ExecuteContext(ctx) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "pin", Version: "0"}, nil).
		Connect(ctx, &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		cancel()
		os.Stdin, os.Stdout = oldIn, oldOut
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cs.Close()
		cancel()
		inW.Close()
		<-done
		os.Stdin, os.Stdout = oldIn, oldOut
		inR.Close()
		outR.Close()
		outW.Close()
	})
	return cs
}

// pinTool calls a tool and returns what it said: its structured output as JSON (keys in
// order, run-to-run values replaced), or "ERROR: " and its message.
func pinTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	return pinNorm(pinToolRaw(t, cs, name, args))
}

// pinToolRaw is pinTool without the replacing.
func pinToolRaw(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "PROTOCOL ERROR: " + err.Error()
	}
	if res.IsError {
		msg := ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				msg += tc.Text
			}
		}
		return "ERROR: " + msg
	}
	b, err := json.MarshalIndent(res.StructuredContent, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pinOutboxAsana is a fake Asana that takes the change of a completed task t1 (what
// writeCLIEnv has).
func pinOutboxAsana() *pinRecorder {
	return &pinRecorder{h: func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/workspaces":
			fmt.Fprint(w, `{"data":[{"gid":"w1","name":"WS"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/t1":
			fmt.Fprint(w, `{"data":{"gid":"t1","name":"ソファを買う","completed":false,"workspace":{"gid":"w1"},"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/tasks/t1":
			fmt.Fprint(w, `{"data":{"gid":"t1","name":"ソファを買う","completed":true,"workspace":{"gid":"w1"},"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}}`)
		case r.Method == http.MethodGet:
			fmt.Fprint(w, `{"data":[]}`)
		default:
			fmt.Fprint(w, `{"data":{}}`)
		}
		return true
	}}
}

// The read-only server (the real `asagao mcp --read-only`): sync only pulls, so a change
// waiting in the outbox is not sent; create_project is not offered, and nothing is written
// to Asana. Without --read-only, the same sync sends it.
func TestPinMCPReadOnlySyncDoesNotSend(t *testing.T) {
	path := writeCLIEnv(t)
	if out, errOut, err := runCLISplit(t, "task", "complete", "t1"); err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	if n := len(cliOps(t, path)); n != 1 {
		t.Fatalf("queued %d", n)
	}
	t.Setenv(auth.EnvToken, "test-pat")
	f := pinOutboxAsana()
	srv := httptest.NewServer(f)
	defer srv.Close()

	ro := pinMCP(t, srv.URL, "--read-only")
	out := pinTool(t, ro, "sync", nil)
	for _, want := range []string{`"sent": 0`, `"conflicts": 0`, `"failed": 0`, `"pending": 1`} {
		if !strings.Contains(out, want) {
			t.Errorf("read-only sync lacks %s:\n%s", want, out)
		}
	}
	if w := f.writes(); len(w) != 0 {
		t.Errorf("the read-only server wrote to Asana: %v", w)
	}
	if n := len(cliOps(t, path)); n != 1 {
		t.Errorf("the read-only sync sent the outbox: %d left", n)
	}
	if got := pinTool(t, ro, "create_project", map[string]any{"name": "引っ越し"}); !strings.HasPrefix(got, "PROTOCOL ERROR: ") && !strings.HasPrefix(got, "ERROR: ") {
		t.Errorf("create_project on a read-only server: %s", got)
	}
	if w := f.writes(); len(w) != 0 {
		t.Errorf("create_project wrote to Asana: %v", w)
	}
	tools, err := ro.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "create_project" || tool.Name == "update_task" || tool.Name == "send_to_asana" {
			t.Errorf("a read-only server offers %s", tool.Name)
		}
	}

	rw := pinMCP(t, srv.URL)
	out = pinTool(t, rw, "sync", nil)
	if !strings.Contains(out, `"sent": 1`) {
		t.Errorf("sync should send the change:\n%s", out)
	}
	if w := f.writes(); len(w) != 1 || w[0] != "PUT /tasks/t1" {
		t.Errorf("writes %v", w)
	}
	if n := len(cliOps(t, path)); n != 0 {
		t.Errorf("not sent: %d left", n)
	}
}

// Not logged in, sync says so and sends nothing; once a token is there (no restart of the
// server), the next sync sends the change. A local project cannot be sent without a login.
func TestPinMCPLoginAfterStart(t *testing.T) {
	path := deskCLIEnv(t)
	if out, errOut, err := runCLISplit(t, "task", "complete", "t1"); err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	mustRun(t, "project", "create", "下書き", "--local-only")
	f := pinOutboxAsana()
	srv := httptest.NewServer(f)
	defer srv.Close()

	cs := pinMCP(t, srv.URL)
	got := pinTool(t, cs, "sync", nil)
	if got != "ERROR: "+pinNoLogin {
		t.Errorf("sync without a login:\n%s", got)
	}
	got = pinToolRaw(t, cs, "list_projects", nil)
	var lp struct {
		Projects []struct {
			GID  string `json:"gid"`
			Name string `json:"name"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(got), &lp); err != nil || len(lp.Projects) < 2 {
		t.Fatalf("list_projects: %v\n%s", err, got)
	}
	local := lp.Projects[len(lp.Projects)-1].GID
	got = pinTool(t, cs, "send_to_asana", map[string]any{"gid": local})
	pinEq(t, "send_to_asana of a local project, no login", got, "ERROR: sending a local-only project needs Asana: "+pinNoLogin)
	if n := len(cliOps(t, path)); n != 1 {
		t.Fatalf("queued %d", n)
	}
	if len(f.all()) != 0 {
		t.Errorf("asked Asana without a login: %v", f.all())
	}

	t.Setenv(auth.EnvToken, "test-pat")
	got = pinTool(t, cs, "sync", nil)
	if !strings.Contains(got, `"sent": 1`) {
		t.Errorf("sync after the login:\n%s", got)
	}
	if n := len(cliOps(t, path)); n != 0 {
		t.Errorf("not sent: %d left", n)
	}
}

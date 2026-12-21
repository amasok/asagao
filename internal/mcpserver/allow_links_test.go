package mcpserver

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// linksSend is a server started with --allow-write values, online to a fake Asana, whose
// local project p lists the Asana task t1 by reference. send calls send_to_asana and
// checks that a refused call queued no add_project and asked Asana nothing.
func linksSend(t *testing.T, values ...string) (p, path string, cs *mcp.ClientSession, send func(args map[string]any) (bool, string)) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, values...)
	fa := fakeasana.New(t)
	fa.Me("me", "Me")
	s.Remote = remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(fa.Client())
		api.BaseURL = fa.URL
		return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
	}, nil)
	p, _ = linkProject(t, st)
	if _, err := st.DeskLink(context.Background(), []string{"t1"}, p, "", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	cs = connectAsEn(t, s, "claude-code")
	send = func(args map[string]any) (bool, string) {
		t.Helper()
		before := len(fa.Requests())
		res := call(t, cs, "send_to_asana", args, nil)
		if !res.IsError {
			return false, ""
		}
		if n := len(fa.Requests()) - before; n != 0 {
			t.Errorf("%v: refused, but Asana was asked %d time(s)", args, n)
		}
		ops, err := st.PendingOps(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range ops {
			if op.Kind == outbox.KindAddProject {
				t.Errorf("%v: an add_project was queued: %+v", args, op)
			}
		}
		text := ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text += tc.Text
			}
		}
		return true, text
	}
	return p, path, cs, send
}

// send_to_asana's include_links puts existing Asana tasks in the new Asana project: a
// server whose --allow-write allows send_to_asana but neither move_task nor update_task's
// add_projects refuses it, dry run or not, and records the refusal (the security review
// before v0.15.0, after #313).
func TestAllowWriteIncludeLinksRefused(t *testing.T) {
	p, path, cs, send := linksSend(t, "send_to_asana", "update_task:completed")
	// one more reference, as an agent makes it: add_local_projects is local only, allowed
	// whatever --allow-write says
	mustCall(t, cs, "update_task", map[string]any{"gid": "t2", "add_local_projects": []any{p}}, nil)
	for _, dry := range []bool{true, false} {
		isErr, text := send(map[string]any{"gid": p, "include_links": true, "dry_run": dry})
		if !isErr || !strings.Contains(text, "include_links") || !strings.Contains(text, "not allowed") {
			t.Errorf("dry_run=%v: include_links was not refused: %q", dry, text)
		}
		// and says what would allow it
		if !strings.Contains(text, `one of "move_task", "update_task:add_projects" or "update_task"`) {
			t.Errorf("dry_run=%v: the refusal does not say what to allow: %q", dry, text)
		}
	}
	refused := 0
	for _, l := range auditLines(t, path) {
		if l["event"] == "refused" && l["tool"] == "send_to_asana" {
			if r, _ := l["reason"].(map[string]any); r["code"] != "not_allowed" {
				t.Errorf("reason %v", l["reason"])
			}
			refused++
		}
	}
	if refused != 2 {
		t.Errorf("%d refused line(s) recorded, want 2", refused)
	}
	// the project alone is still allowed (a dry run here)
	if isErr, text := send(map[string]any{"gid": p, "dry_run": true}); isErr {
		t.Errorf("a dry run without include_links was refused: %q", text)
	}
}

// With move_task, update_task's add_projects or all of update_task allowed, include_links
// goes through.
func TestAllowWriteIncludeLinksAllowed(t *testing.T) {
	for _, allow := range [][]string{{"send_to_asana", "move_task"}, {"send_to_asana", "update_task:add_projects"}, {"send_to_asana", "update_task"}} {
		t.Run(strings.Join(allow, "+"), func(t *testing.T) {
			p, _, _, send := linksSend(t, allow...)
			if isErr, text := send(map[string]any{"gid": p, "include_links": true, "dry_run": true}); isErr {
				t.Errorf("include_links was refused: %q", text)
			}
		})
	}
}

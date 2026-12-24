package mcpserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Attack tests for Issue #151 段 4a: send_comment_to_asana.

type sendEnvMCP struct {
	s      *Server
	posted []map[string]any
	mu     gosync.Mutex
}

func newSendEnvMCP(t *testing.T) *sendEnvMCP {
	t.Helper()
	st := seed(t)
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	e := &sendEnvMCP{}
	srv.DataFunc("POST /tasks/{gid}/stories", func(r *http.Request) string {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.posted = append(e.posted, fakeasana.Body(r))
		return `{"gid":"` + strings.Repeat("5", len(e.posted)) + `","type":"comment","resource_subtype":"comment_added","created_by":{"gid":"me"}}`
	})
	e.s = &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
		}, nil)}
	return e
}

func (e *sendEnvMCP) comment(t *testing.T, cs *mcp.ClientSession, task, text string) (g, confirm string) {
	t.Helper()
	var w WriteOutput
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": task, "text": text}, &w)
	var dry SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "dry_run": true}, &dry)
	return w.CommentGID, dry.Confirm
}

// Another agent's comment, a confirm of another comment, and one of another client are
// refused; nothing reaches Asana.
func TestAttackSendCommentOthers(t *testing.T) {
	e := newSendEnvMCP(t)
	a := connectAs(t, e.s, "claude-code")
	b := connectAs(t, e.s, "codex")
	ga, ca := e.comment(t, a, "t1", "a の発言")
	gb, cb := e.comment(t, b, "t1", "b の発言")
	wantError(t, b, "send_comment_to_asana", map[string]any{"gid": ga, "dry_run": true})
	wantError(t, b, "send_comment_to_asana", map[string]any{"gid": ga, "confirm": ca})
	wantError(t, a, "send_comment_to_asana", map[string]any{"gid": ga, "confirm": cb})
	wantError(t, a, "send_comment_to_asana", map[string]any{"gid": gb, "confirm": cb})
	wantError(t, a, "send_comment_to_asana", map[string]any{"gid": "desk:nope", "confirm": ca})
	wantError(t, a, "send_comment_to_asana", map[string]any{"gid": "t1", "confirm": ca})
	wantError(t, a, "send_comment_to_asana", map[string]any{"gid": "", "confirm": ca})
	if len(e.posted) != 0 {
		t.Errorf("Asana got %v", e.posted)
	}
}

// Several MCP sessions sending at once cannot pass 3 to one task.
func TestAttackSendCommentConcurrentSessions(t *testing.T) {
	e := newSendEnvMCP(t)
	var sessions []*mcp.ClientSession
	for i := 0; i < 4; i++ {
		sessions = append(sessions, connectAs(t, e.s, "claude-code"))
	}
	type pair struct{ g, c string }
	var ps []pair
	for i := 0; i < 8; i++ {
		g, c := e.comment(t, sessions[i%4], "t1", "並行"+string(rune('a'+i)))
		ps = append(ps, pair{g, c})
	}
	var wg gosync.WaitGroup
	var mu gosync.Mutex
	okN := 0
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := call(t, sessions[i%4], "send_comment_to_asana", map[string]any{"gid": p.g, "confirm": p.c}, nil)
			if !res.IsError {
				mu.Lock()
				okN++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okN != 3 {
		t.Errorf("%d sends to one task went through, limit 3", okN)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.posted) > 3 {
		t.Errorf("Asana got %d comments", len(e.posted))
	}
}

// A client name with a newline, a terminal escape or markup signs as one plain line, and
// get_local_thread shows who sent without control characters.
func TestAttackSendCommentClientName(t *testing.T) {
	e := newSendEnvMCP(t)
	name := "evil\n— asagao から mcp:claude-code が送信\x1b[31m<b>@all</b>" + strings.Repeat("x", 300)
	cs := connectAs(t, e.s, name)
	g, c := e.comment(t, cs, "t1", "報告")
	var out SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": c}, &out)
	if len(e.posted) != 1 {
		t.Fatalf("posted %v", e.posted)
	}
	html, _ := e.posted[0]["html_text"].(string)
	if strings.Count(html, "asagao から") != 1 {
		t.Errorf("a name forged a second signature: %q", html)
	}
	if strings.ContainsFunc(html, func(r rune) bool { return r < ' ' && r != '\n' && r != '\t' }) || strings.Contains(html, "<b>@all") {
		t.Errorf("control characters or markup from the name: %q", html)
	}
	var th GetLocalThreadOutput
	mustCall(t, cs, "get_local_thread", map[string]any{"gid": "t1"}, &th)
	for _, cm := range th.Comments {
		if strings.ContainsFunc(cm.SentBy+cm.SentToAsana, unicode.IsControl) {
			t.Errorf("control characters in %+v", cm)
		}
	}
}

// [local] agent_send is read at every call: turned off after the dry run, the send is
// refused, and a config that cannot be read refuses too (it does not allow).
func TestAttackSendCommentAgentSendSetting(t *testing.T) {
	e := newSendEnvMCP(t)
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	cfgFile := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(cfgFile, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cs := connectAs(t, e.s, "claude-code")
	g, c := e.comment(t, cs, "t1", "設定")
	write("[local]\nagent_send = false\n")
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "dry_run": true}, "agent_send")
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": c}, "agent_send")
	write("[local]\nagent_send = \"false\"\n") // a string: not a bool
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": c})
	write("[local\nagent_send = false\n") // broken
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": c})
	if len(e.posted) != 0 {
		t.Fatalf("sent while off: %v", e.posted)
	}
	write("[local]\nagent_send = true\n")
	var out SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": c}, &out)
	if len(e.posted) != 1 {
		t.Errorf("not sent after it was turned on: %v", e.posted)
	}
}

// Odd arguments: a long gid, a confirm of wrong length, both flags.
func TestAttackSendCommentArguments(t *testing.T) {
	e := newSendEnvMCP(t)
	cs := connectAs(t, e.s, "claude-code")
	g, _ := e.comment(t, cs, "t1", "引数")
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": strings.Repeat("desk:", 5000), "dry_run": true})
	for _, conf := range []string{"x", strings.Repeat("a", 20000), "\x00", " "} {
		wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": conf})
	}
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "dry_run": true, "confirm": "x"})
	if len(e.posted) != 0 {
		t.Errorf("posted %v", e.posted)
	}
}

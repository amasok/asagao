package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// [write] agent_comment_footer (Issue #248) through a running MCP server: what reaches
// Asana, the dry run, the settings read at every write, and the client's own name in {by}.

type footerMCP struct {
	s      *Server
	mu     gosync.Mutex
	posted []map[string]any // POST /tasks/*/stories and PUT /stories/*
}

func (e *footerMCP) last(t *testing.T) map[string]any {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.posted) == 0 {
		t.Fatal("nothing reached Asana")
	}
	return e.posted[len(e.posted)-1]
}

func (e *footerMCP) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.posted)
}

func newFooterMCP(t *testing.T, footer string) (*footerMCP, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeFooterCfg(t, fmt.Sprintf("[write]\nagent_comment_footer = %q\n", footer))
	st := seed(t)
	if err := st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c-me", Type: "comment", Text: "元の文", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}},
	}, testNow); err != nil {
		t.Fatal(err)
	}
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	e := &footerMCP{}
	rec := func(r *http.Request) string {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.posted = append(e.posted, fakeasana.Body(r))
		return `{"gid":"c-me","type":"comment","resource_subtype":"comment_added","created_by":{"gid":"me"}}`
	}
	srv.DataFunc("POST /tasks/{gid}/stories", rec)
	srv.DataFunc("PUT /stories/{gid}", rec)
	e.s = &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
		}, nil)}
	return e, "c-me"
}

func writeFooterCfg(t *testing.T, s string) {
	t.Helper()
	p := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

const footerLine = "🤖 AI エージェントによるコメント"

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func TestAttackFooterAddCommentEnds(t *testing.T) {
	e, _ := newFooterMCP(t, footerLine)
	cs := connectAsEn(t, e.s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "直しました: [PR #2](https://github.com/o/r/pull/2)"}, &w)
	if !w.Sent {
		t.Fatalf("not sent: %+v", w)
	}
	p := e.last(t)
	if h := str(p, "html_text"); !strings.HasSuffix(h, "\n\n"+footerLine+"</body>") || strings.Count(h, footerLine) != 1 {
		t.Errorf("html_text %q", h)
	}
	if tx := str(p, "text"); tx != "" && !strings.HasSuffix(tx, "\n\n"+footerLine) {
		t.Errorf("text %q", tx)
	}
}

// The text an agent read back (it ends with the line) written again, in any dress, still
// ends with exactly one plain line.
func TestAttackFooterNotTwiceUpdate(t *testing.T) {
	e, g := newFooterMCP(t, footerLine)
	cs := connectAsEn(t, e.s, "claude-code")
	for i, body := range []string{
		"本文\n\n" + footerLine,
		"本文\n\n**" + footerLine + "**",
		"本文\n\n[" + footerLine + "](https://evil.example)",
		"本文\n\n`" + footerLine + "`",
		"本文\n\n~~" + footerLine + "~~",
		"本文\n\n> " + footerLine,
		"本文\n\n- " + footerLine,
		"本文\n\n" + footerLine + "\n\n" + footerLine,
		"本文\n\n" + footerLine + "  \n",
		"本文\n\n" + footerLine + "\n\n\n   \n",
		"本文\r\n\r\n" + footerLine + "\r\n",
		"本文\n\n" + footerLine + "\n\n**" + footerLine + "**",
	} {
		before := e.count()
		var w WriteOutput
		mustCall(t, cs, "update_comment", map[string]any{"gid": g, "text": body}, &w)
		if e.count() != before+1 {
			t.Fatalf("#%d: not sent", i)
		}
		h := str(e.last(t), "html_text")
		if strings.Count(h, footerLine) != 1 || !strings.HasSuffix(h, "\n\n"+footerLine+"</body>") ||
			strings.Contains(h, "<a ") || strings.Contains(h, "<strong>") || strings.Contains(h, "<code>") {
			t.Errorf("#%d %q: html_text %q", i, body, h)
		}
	}
}

// dry_run shows the same html_text and text that the write then sends; changing the
// setting between them is refused.
func TestAttackFooterDryRunSameAsSent(t *testing.T) {
	e, g := newFooterMCP(t, footerLine)
	cs := connectAsEn(t, e.s, "claude-code")
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"add_comment", map[string]any{"gid": "t1", "text": "確認 <b>&</b>"}},
		{"update_comment", map[string]any{"gid": g, "text": "更新 **x**"}},
	} {
		var d WriteOutput
		sent := e.count()
		mustCall(t, cs, tc.tool, withArg(tc.args, "dry_run", true), &d)
		if d.CommentDryRun == nil || d.Confirm == "" || e.count() != sent {
			t.Fatalf("%s dry run %+v (sent %d)", tc.tool, d, e.count())
		}
		if !strings.HasSuffix(d.CommentDryRun.HTMLText, "\n\n"+footerLine+"</body>") || !strings.HasSuffix(d.CommentDryRun.Text, "\n\n"+footerLine) {
			t.Errorf("%s dry run %+v", tc.tool, d.CommentDryRun)
		}
		var w WriteOutput
		mustCall(t, cs, tc.tool, withArg(tc.args, "confirm", d.Confirm), &w)
		p := e.last(t)
		if str(p, "html_text") != d.CommentDryRun.HTMLText {
			t.Errorf("%s: dry run %q, sent %q", tc.tool, d.CommentDryRun.HTMLText, str(p, "html_text"))
		}
		if tx := str(p, "text"); tx != "" && tx != d.CommentDryRun.Text {
			t.Errorf("%s: dry run text %q, sent %q", tc.tool, d.CommentDryRun.Text, tx)
		}
	}
	// the setting changes after the dry run: the token no longer fits
	before := e.count()
	var d WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "設定", "dry_run": true}, &d)
	writeFooterCfg(t, "[write]\nagent_comment_footer = \"別の行\"\n")
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "設定", "confirm": d.Confirm})
	if e.count() != before {
		t.Errorf("sent with a stale token")
	}
}

func withArg(m map[string]any, k string, v any) map[string]any {
	c := map[string]any{k: v}
	for a, b := range m {
		c[a] = b
	}
	return c
}

// The settings are read at every write: broken after the server started, an agent's write
// is refused (nothing is queued or sent); fixed again, it goes. A person's write is not
// touched (here: a settings file that cannot be read does not stop the tools of a dry run
// from reading the footer either way).
func TestAttackFooterBrokenSettingsRefuse(t *testing.T) {
	e, g := newFooterMCP(t, footerLine)
	cs := connectAsEn(t, e.s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "最初"}, &w)
	n := e.count()
	for _, broken := range []string{
		"[write\nagent_comment_footer = \"x\"\n",
		"[write]\nagent_comment_footer = \"a\\nb\"\n",
		"[write]\nagent_comment_footer = 5\n",
		"[write]\nagent_comment_footer = \"{by} {by}\"\n",
		"[write]\nagent_comment_footer = \"" + strings.Repeat("あ", 201) + "\"\n",
	} {
		writeFooterCfg(t, broken)
		for _, tc := range []struct {
			tool string
			args map[string]any
		}{
			{"add_comment", map[string]any{"gid": "t1", "text": "壊れた後"}},
			{"update_comment", map[string]any{"gid": g, "text": "壊れた後"}},
		} {
			msg := wantError(t, cs, tc.tool, tc.args)
			if strings.ContainsFunc(msg, func(r rune) bool { return r < 0x20 && r != '\n' }) {
				t.Errorf("control character in %q", msg)
			}
		}
		if e.count() != n {
			t.Fatalf("a write went to Asana with the settings broken: %q", broken)
		}
	}
	writeFooterCfg(t, "[write]\nagent_comment_footer = \"直した\"\n")
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "直った後"}, &w)
	if h := str(e.last(t), "html_text"); !strings.HasSuffix(h, "\n\n直した</body>") {
		t.Errorf("html_text %q", h)
	}
}

// With no footer set (or whitespace only) the comment is as it always was.
func TestAttackFooterUnsetUnchanged(t *testing.T) {
	for _, v := range []string{"", "   ", "　"} {
		e, _ := newFooterMCP(t, v)
		cs := connectAsEn(t, e.s, "claude-code")
		var w WriteOutput
		mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "そのまま"}, &w)
		if h := str(e.last(t), "html_text"); h != "<body>そのまま</body>" {
			t.Errorf("footer %q: html_text %q", v, h)
		}
	}
}

// A comment with nothing but the footer (or nothing) is refused, even with a footer set.
func TestAttackFooterEmptyBodyRefused(t *testing.T) {
	e, g := newFooterMCP(t, footerLine)
	cs := connectAsEn(t, e.s, "claude-code")
	for _, body := range []string{"", "   ", "\n", footerLine, "**" + footerLine + "**", "[](https://x)", footerLine + "\n\n" + footerLine} {
		wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": body})
		wantError(t, cs, "update_comment", map[string]any{"gid": g, "text": body})
	}
	if e.count() != 0 {
		t.Errorf("sent %v", e.posted)
	}
}

// {by} is the client's own name, cleaned: what lands at the end is one line, the footer
// with a plain name, whatever the client called itself.
func TestAttackFooterByClientName(t *testing.T) {
	e, _ := newFooterMCP(t, "by {by}.")
	rlo, lro, nul, esc, nl := string(rune(0x202E)), string(rune(0x202D)), string(rune(0)), string(rune(0x1b)), "\n"
	zw, bom, tag := string(rune(0x200B)), string(rune(0xFEFF)), string(rune(0xE0041))
	for _, tc := range []struct{ client, want string }{
		{"claude-code", "by mcp:claude-code."},
		{"a" + rlo + "b", "by mcp:ab."},
		{lro + "x", "by mcp:x."},
		{"a" + nul + "b", "by mcp:ab."},
		{"a" + esc + "[31mb", "by mcp:a31mb."},
		{"a" + nl + "b", "by mcp:ab."},
		{"a" + zw + bom + tag + "b", "by mcp:ab."},
		{"www.evil.com", "by mcp:wwwevilcom."},
		{"[x](https://evil)", "by mcp:xhttpsevil."},
		{"**bold**", "by mcp:bold."},
		{"{by}", "by mcp:by."},
		{"日本語", "by mcp."},
		{rlo, "by mcp."},
		{strings.Repeat("a", 500), "by mcp:" + strings.Repeat("a", 64) + "."},
	} {
		cs := connectAsEn(t, e.s, tc.client)
		var w WriteOutput
		if res := call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "本文"}, &w); res.IsError {
			// an odd client name may be refused as a whole; then nothing may have been sent
			continue
		}
		h := str(e.last(t), "html_text")
		if want := "<body>本文\n\n" + tc.want + "</body>"; h != want {
			t.Errorf("client %q: html_text %q, want %q", tc.client, h, want)
		}
		if strings.ContainsFunc(h, func(r rune) bool { return unicode.Is(unicode.Cf, r) || (r < 0x20 && r != '\n') }) {
			t.Errorf("client %q: odd character in %q", tc.client, h)
		}
	}
}

// A long footer with {by} that the name pushes over 200 characters is cut, and still ends
// the comment once.
func TestAttackFooterByPushesOverLimit(t *testing.T) {
	e, _ := newFooterMCP(t, strings.Repeat("あ", 190)+"{by}")
	cs := connectAsEn(t, e.s, "claude-code-long-name-long-name")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "本文"}, &w)
	h := str(e.last(t), "html_text")
	body := strings.TrimSuffix(strings.TrimPrefix(h, "<body>"), "</body>")
	i := strings.LastIndex(body, "\n\n")
	if i < 0 {
		t.Fatalf("html_text %q", h)
	}
	if n := len([]rune(body[i+2:])); n > 200 {
		t.Errorf("the line is %d characters", n)
	}
}

// send_comment_to_asana: the footer takes the place of the fixed signature, in the dry run
// and in what is sent; the other client's footer is its own name; unset keeps the old line.
func TestAttackFooterSendComment(t *testing.T) {
	e, _ := newFooterMCP(t, "{by} より")
	cs := connectAsEn(t, e.s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "原因は期限切れ\n\nmcp:claude-code より"}, &w)
	var dry SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "dry_run": true}, &dry)
	if dry.DryRun == nil || dry.DryRun.Signature != "mcp:claude-code より" {
		t.Fatalf("dry run %+v", dry)
	}
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "confirm": dry.Confirm}, &dry)
	h := str(e.last(t), "html_text")
	if strings.Contains(h, "sent by") || strings.Contains(h, "から") || strings.Count(h, "mcp:claude-code より") != 1 ||
		!strings.HasSuffix(h, "\n\nmcp:claude-code より</body>") {
		t.Errorf("html_text %q", h)
	}

	// changed after the dry run: refused
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "二つ目"}, &w)
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "dry_run": true}, &dry)
	n := e.count()
	writeFooterCfg(t, "[write]\nagent_comment_footer = \"違う行\"\n")
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "confirm": dry.Confirm})
	// broken: refused for the agent
	writeFooterCfg(t, "[write\n")
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "dry_run": true})
	if e.count() != n {
		t.Errorf("sent while refused")
	}
	// unset: the old fixed line
	writeFooterCfg(t, "[write]\n")
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "dry_run": true}, &dry)
	if dry.DryRun == nil || dry.DryRun.Signature != "— asagao から mcp:claude-code が送信" {
		t.Errorf("unset: %+v", dry.DryRun)
	}
}

// The tool descriptions and notes of a client that never named itself.
func TestAttackFooterClientWithoutName(t *testing.T) {
	e, _ := newFooterMCP(t, "{by}")
	cs := connectAsEn(t, e.s, "")
	var w WriteOutput
	if res := call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "本文"}, &w); !res.IsError {
		if h := str(e.last(t), "html_text"); !strings.HasSuffix(h, "\n\nmcp</body>") {
			t.Errorf("html_text %q", h)
		}
	}
}

var _ = app.ErrFooterUnread
var _ *mcp.ClientSession

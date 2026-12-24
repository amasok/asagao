package mcpserver

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #151 段 4: send_comment_to_asana sends the agent's own thread comment, dry run
// first, then with its confirm; online it is sent at once and stays in the thread as sent.
func TestSendCommentToAsana(t *testing.T) {
	st := seed(t)
	srv := fakeasana.New(t)
	srv.Me("me", "Me")
	var posted []map[string]any
	srv.DataFunc("POST /tasks/t1/stories", func(r *http.Request) string {
		posted = append(posted, fakeasana.Body(r))
		return `{"gid":"5001","type":"comment","resource_subtype":"comment_added","created_by":{"gid":"me"}}`
	})
	s := &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(srv.Client())
			api.BaseURL = srv.URL
			return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
		}, nil)}
	cs := connectAsEn(t, s, "claude-code")
	other := connectAsEn(t, s, "codex")

	var w WriteOutput
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "原因はセッションの期限切れでした"}, &w)
	g := w.CommentGID

	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g}, "dry_run first")
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "dry_run": true, "confirm": "x"}, "do not go together")
	wantError(t, other, "send_comment_to_asana", map[string]any{"gid": g, "dry_run": true})

	var dry SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "dry_run": true}, &dry)
	if dry.DryRun == nil || dry.Confirm == "" || dry.DryRun.TaskName != "ソファを買う" ||
		dry.DryRun.Signature != "— asagao から mcp:claude-code が送信" || len(posted) != 0 {
		t.Fatalf("dry run %+v (posted %v)", dry, posted)
	}
	wantError(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": "0123456789abcdef0123"})

	var out SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": dry.Confirm}, &out)
	if !out.Sent || out.StoryGID != "5001" || out.TaskGID != "t1" {
		t.Fatalf("send %+v", out)
	}
	if len(posted) != 1 || !strings.Contains(posted[0]["html_text"].(string), "— asagao から mcp:claude-code が送信") {
		t.Errorf("Asana got %v", posted)
	}
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": g, "confirm": dry.Confirm}, &out)
	if len(posted) != 1 {
		t.Errorf("sent twice: %v", posted)
	}

	var th GetLocalThreadOutput
	mustCall(t, cs, "get_local_thread", map[string]any{"gid": "t1"}, &th)
	if len(th.Comments) != 1 || th.Comments[0].SentToAsana != "done" || th.Comments[0].SentBy != "mcp:claude-code" {
		t.Errorf("the thread after the send: %+v", th.Comments)
	}
	if _, ok := LocalOnlyHookRules["send_comment_to_asana"]; ok {
		t.Error("send_comment_to_asana is allowed by the local-only hook")
	}
}

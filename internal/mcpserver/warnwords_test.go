package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// The dry runs of the sends list the words of [local] send_warn_words in what is sent
// (Issue #328).
func TestSendWarnWordsMCP(t *testing.T) {
	want := func(what string, got []app.WarnWord, word, where string) {
		t.Helper()
		if len(got) != 1 || got[0].Word != word || got[0].Where != where {
			t.Errorf("%s: %+v", what, got)
		}
	}
	const cfg = "[local]\nsend_warn_words = [\"社内\", \"極秘\"]\n"
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeFooterCfg(t, cfg)
	ctx := context.Background()
	st := seed(t)
	s := deskServer(t, st)
	p, err := st.DeskCreateProject(ctx, desk.NewProject{Name: "窓口"}, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.DeskCreateTask(ctx, desk.NewTask{ProjectGID: p, Name: "手順", NotesMD: "社内だけ"}, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskAddComment(ctx, g, "極秘", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, s, "claude-code")

	var out SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": g, "project": "p1", "dry_run": true}, &out)
	want("task", out.DryRun.WarnWords, "社内", app.WarnInNotes)
	out = SendToAsanaOutput{}
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": p, "dry_run": true}, &out)
	want("project", out.DryRun.WarnWords, "社内", app.WarnInNotes)
	out = SendToAsanaOutput{}
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": p, "include_comments": true, "dry_run": true}, &out)
	if len(out.DryRun.WarnWords) != 2 {
		t.Errorf("project with comments: %+v", out.DryRun.WarnWords)
	}

	var w WriteOutput
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "極秘です"}, &w)
	var c SendCommentToAsanaOutput
	mustCall(t, cs, "send_comment_to_asana", map[string]any{"gid": w.CommentGID, "dry_run": true}, &c)
	want("comment", c.DryRun.WarnWords, "極秘", app.WarnInComment)
}

func TestSendWarnWordsMCPGitHub(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeFooterCfg(t, "[local]\nsend_warn_words = [\"下調べ\", \"残す\"]\n")
	s, _, _, ctx, g := sendToGitHubEnv(t)
	out := dryRunToGitHub(t, s, ctx, SendToGitHubInput{GID: g, Project: "amasok/1"})
	if ws := out.DryRun.WarnWords; len(ws) != 1 || ws[0].Word != "下調べ" || ws[0].Name != "下調べ" {
		t.Errorf("%+v", out.DryRun)
	}
}

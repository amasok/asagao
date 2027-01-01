package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// deskToGitHub is ghFieldsEnv's store with a desk task (due 12/24, a subtask, a comment) and
// the desk of by, watching amasok/asagao.
func deskToGitHub(t *testing.T, readOnly bool, by string) (*store.Store, *app.Desk, string) {
	t.Helper()
	ctx := context.Background()
	st, _ := ghFieldsEnv(t, readOnly)
	g, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "手順を書く", NotesMD: "メモ", DueOn: "2026-12-24"}, desk.ByTUI, ghNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "下調べ"}, desk.ByTUI, ghNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskAddComment(ctx, g, "残すコメント", desk.ByTUI, ghNow); err != nil {
		t.Fatal(err)
	}
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil)).WithDesk(by, t.TempDir())
	return st, uc.Desk(func() time.Time { return ghNow }), g
}

// A draft is queued with its body, an agent's signature, the Status and the due date.
func TestSendDeskToGitHubDraft(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, "mcp:claude-code")
	out, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Target: app.DeskGitHubTarget{Project: "amasok/1", Status: "done"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !gid.IsGitHubNew(out.TaskGID) {
		t.Fatalf("out %+v", out)
	}
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var create outbox.GitHubCreate
	fields := map[string]any{}
	for _, op := range ops {
		switch op.Kind {
		case outbox.KindGitHubCreateDraft:
			create, _ = outbox.PayloadOf[outbox.GitHubCreate](op)
		case outbox.KindGitHubSetField:
			p, _ := outbox.PayloadOf[outbox.GitHubSetField](op)
			fields[p.Field] = p.Value
			if op.TaskGID != out.TaskGID {
				t.Errorf("a field waits on %q", op.TaskGID)
			}
		}
	}
	if create.Title != "手順を書く" || !strings.HasPrefix(create.Body, "メモ\n\n- [ ] 下調べ\n\n— asagao から `mcp:claude-code` が作成") || !strings.Contains(create.Body, "`mcp:claude-code`") ||
		!outbox.HasGitHubMarker(create.Body, create.Marker) || strings.Contains(create.Body, "残すコメント") {
		t.Errorf("create %+v", create)
	}
	if fields["F_status"] != "O_done" || fields["F_due"] != "2026-12-24" {
		t.Errorf("fields %v", fields)
	}
}

// A task whose notes or whose subtask's name would hide an agent's signature on GitHub is
// kept on the desk, but its send by an agent is refused, dry run and all; the user's own
// send has no signature to hide.
func TestSendDeskToGitHubSignatureShown(t *testing.T) {
	ctx := context.Background()
	for _, by := range []string{desk.ByCLIAgent, "mcp:claude"} {
		for name, c := range map[string]struct {
			notes, sub string
			hides      bool
		}{
			"fence":           {notes: "```\nx", hides: true},
			"comment":         {notes: "x\n\n<!--", hides: true},
			"style":           {notes: "<style>", hides: true},
			"element":         {notes: "<details><summary>x</summary>", hides: true},
			"subtask":         {notes: "x", sub: "a <details> b", hides: true},
			"subtask comment": {notes: "x", sub: "<!-- x -->", hides: true},
			"subtask text":    {notes: "x", sub: "<!-- x", hides: true},
			"subtask type":    {notes: "x", sub: "List<String> を直す", hides: true},
			"tab":             {notes: "x\n\n<div\ttitle=\"", hides: true},           // (text for goldmark)
			"selector":        {notes: "<!-- asagao:send:\ufe0f```\nx", hides: true}, // (gone once its marker is)
			"closed":          {notes: "```\n<!--\n```\n\n<details>\n\nx\n\n</details>", sub: "`<style>` を消す"},
		} {
			t.Run(by+" "+name, func(t *testing.T) {
				st, d, _ := deskToGitHub(t, false, by)
				g, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "調べる", NotesMD: c.notes}, by, ghNow)
				if err != nil {
					t.Fatalf("the desk's task: %v", err)
				}
				if c.sub != "" {
					if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: c.sub}, by, ghNow); err != nil {
						t.Fatalf("the desk's subtask: %v", err)
					}
				}
				for _, repo := range []string{"", "amasok/asagao"} {
					in := app.SendInput{From: g, To: gid.PlaceGitHub, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1", Repo: repo}}
					if _, err := d.SendTo(ctx, in, nil); errors.Is(err, app.ErrGitHubSignHidden) != c.hides || !c.hides && err != nil {
						t.Errorf("repo %q: dry run: %v", repo, err)
					}
					if !c.hides {
						continue
					}
					in.DryRun = false
					if _, err := d.SendTo(ctx, in, nil); !errors.Is(err, app.ErrGitHubSignHidden) {
						t.Errorf("repo %q: send: %v", repo, err)
					}
				}
				if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 {
					t.Errorf("queued %+v", ops)
				}
			})
		}
	}
	st, d, g := deskToGitHub(t, false, desk.ByTUI)
	notes := "```\nx"
	if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{NotesMD: &notes}, desk.ByTUI, ghNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil); err != nil {
		t.Errorf("the user's: %v", err)
	}
}

// An issue only of a repository watched; a project read only, a Status not an option, and
// the comments asked for are refused, writing nothing.
func TestSendDeskToGitHubRefused(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByTUI)
	for name, in := range map[string]app.SendInput{
		"repo":     {Target: app.DeskGitHubTarget{Project: "amasok/1", Repo: "other/repo"}},
		"status":   {Target: app.DeskGitHubTarget{Project: "amasok/1", Status: "Someday"}},
		"project":  {Target: app.DeskGitHubTarget{Project: "amasok/9"}},
		"comments": {Target: app.DeskGitHubTarget{Project: "amasok/1"}, Comments: true},
	} {
		in.From, in.To = g, gid.PlaceGitHub
		if _, err := d.SendTo(ctx, in, nil); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 {
		t.Errorf("queued %+v", ops)
	}
	_, ro, g2 := deskToGitHub(t, true, desk.ByTUI)
	if _, err := ro.SendTo(ctx, app.SendInput{From: g2, To: gid.PlaceGitHub, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil); !errors.Is(err, app.ErrGitHubReadOnly) {
		t.Errorf("read only: %v", err)
	}
}

// An issue of a repository watched is queued; a dry run queues nothing and shows what stays.
func TestSendDeskToGitHubIssueAndDryRun(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByTUI)
	pv, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1", Repo: "Amasok/Asagao"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pv.GitHub == nil || pv.GitHub.Kind != "issue" || len(pv.GitHub.Checklist) != 1 || len(pv.GitHub.KeptComments) != 1 || pv.GitHub.Due != "2026-12-24" {
		t.Fatalf("dry run %+v", pv.GitHub)
	}
	if ops, _ := st.PendingGitHubOps(ctx); len(ops) != 0 {
		t.Fatalf("a dry run queued %+v", ops)
	}
	if _, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Target: app.DeskGitHubTarget{Project: "amasok/1", Repo: "amasok/asagao"}}, nil); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.PendingGitHubOps(ctx)
	if len(ops) != 2 || ops[0].Kind != outbox.KindGitHubCreateIssue {
		t.Errorf("queued %+v", ops)
	}
	if p, _ := outbox.PayloadOf[outbox.GitHubCreate](ops[0]); p.Repo != "amasok/asagao" || strings.Contains(p.Body, "asagao から") {
		t.Errorf("issue %+v", p)
	}
}

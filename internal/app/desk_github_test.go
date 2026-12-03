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

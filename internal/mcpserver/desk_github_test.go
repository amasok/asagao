package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// sendToGitHubEnv is projectsServer with a desk task (a subtask, a comment) and the context
// of an MCP client "claude-code".
func sendToGitHubEnv(t *testing.T) (*Server, *store.Store, *ghProvider, context.Context, string) {
	t.Helper()
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	ctx := context.WithValue(context.Background(), actorKey{}, "mcp:claude-code")
	g := newDeskTask(t, st, "手順を書く")
	if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "下調べ"}, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeskAddComment(ctx, g, "残すコメント", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	return s, st, gh, ctx, g
}

func newDeskTask(t *testing.T, st *store.Store, name string) string {
	t.Helper()
	g, err := st.DeskCreateTask(context.Background(), desk.NewTask{Name: name, NotesMD: "メモ"}, desk.ByTUI, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// githubCreates are the creates of drafts and issues queued.
func githubCreates(t *testing.T, st *store.Store) []outbox.GitHubCreate {
	t.Helper()
	ops, err := st.PendingGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubCreate
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft || op.Kind == outbox.KindGitHubCreateIssue {
			p, err := outbox.PayloadOf[outbox.GitHubCreate](op)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
	}
	return out
}

func dryRunToGitHub(t *testing.T, s *Server, ctx context.Context, in SendToGitHubInput) SendToGitHubOutput {
	t.Helper()
	in.DryRun = true
	_, out, err := s.sendToGitHub(ctx, nil, in)
	if err != nil {
		t.Fatalf("dry run %+v: %v", in, err)
	}
	return out
}

// send_to_github sends only with the confirm of a dry run of the same send: none, a wrong
// one, one of other arguments or another task, and one used already are refused, and
// nothing is queued; the right one queues the draft, signed by the client, and pushes it.
func TestSendToGitHubConfirm(t *testing.T) {
	s, st, gh, ctx, g := sendToGitHubEnv(t)
	in := SendToGitHubInput{GID: g, Project: "amasok/1", Status: "Todo"}
	dry := dryRunToGitHub(t, s, ctx, in)
	if len(dry.Confirm) != confirmLen || dry.DryRun == nil || dry.DryRun.Title != "手順を書く" || dry.DryRun.Status != "Todo" ||
		len(dry.DryRun.Checklist) != 1 || len(dry.DryRun.KeptComments) != 1 || !dry.DryRun.Signed {
		t.Fatalf("dry run %+v %+v", dry, dry.DryRun)
	}
	if b, _ := json.Marshal(dry.DryRun); strings.Contains(string(b), dry.DryRun.Digest) {
		t.Errorf("the digest is shown: %s", b)
	}
	other := newDeskTask(t, st, "別のタスク")
	for name, bad := range map[string]SendToGitHubInput{
		"no confirm":    in,
		"wrong confirm": {GID: g, Project: "amasok/1", Status: "Todo", Confirm: strings.Repeat("a", confirmLen)},
		"other status":  {GID: g, Project: "amasok/1", Status: "Done", Confirm: dry.Confirm},
		"no status":     {GID: g, Project: "amasok/1", Confirm: dry.Confirm},
		"an issue":      {GID: g, Project: "amasok/1", IssueRepo: "amasok/asagao", Status: "Todo", Confirm: dry.Confirm},
		"other task":    {GID: other, Project: "amasok/1", Status: "Todo", Confirm: dry.Confirm},
		"cut confirm":   {GID: g, Project: "amasok/1", Status: "Todo", Confirm: dry.Confirm[:confirmLen-1]},
	} {
		if _, _, err := s.sendToGitHub(ctx, nil, bad); !errors.Is(err, errConfirmFirst) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if c := githubCreates(t, st); len(c) != 0 || gh.pushes != 0 {
		t.Fatalf("refused sends queued %+v, pushes %d", c, gh.pushes)
	}
	in.Confirm = dry.Confirm
	_, out, err := s.sendToGitHub(ctx, nil, in)
	if err != nil {
		t.Fatal(err)
	}
	if !gid.IsGitHubNew(out.TaskGID) || gh.pushes != 1 {
		t.Errorf("out %+v, pushes %d", out, gh.pushes)
	}
	c := githubCreates(t, st)
	if len(c) != 1 || !strings.Contains(c[0].Body, "— asagao から `mcp:claude-code` が作成") || c[0].Title != "手順を書く" {
		t.Fatalf("queued %+v", c)
	}
	if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, errConfirmFirst) {
		t.Errorf("a confirm used again: %v", err)
	}
}

// A confirm is no longer valid when what would be sent changed since the dry run (the notes,
// a subtask), or 10 minutes later.
func TestSendToGitHubConfirmStale(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	notes := "書き換えたメモ"
	for name, change := range map[string]func(){
		"notes": func() {
			if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{NotesMD: &notes}, desk.ByTUI, testNow, nil); err != nil {
				t.Fatal(err)
			}
		},
		"subtask": func() {
			if _, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "足したサブタスク"}, desk.ByTUI, testNow); err != nil {
				t.Fatal(err)
			}
		},
		"expired": func() { s.Now = func() time.Time { return testNow.Add(app.GitHubDryRunTTL) } },
	} {
		s.Now = func() time.Time { return testNow }
		in.Confirm = ""
		in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
		change()
		if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, errConfirmFirst) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if c := githubCreates(t, st); len(c) != 0 {
		t.Fatalf("queued %+v", c)
	}
	// Just within 10 minutes it is still valid.
	s.Now = func() time.Time { return testNow }
	in.Confirm = ""
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	s.Now = func() time.Time { return testNow.Add(app.GitHubDryRunTTL - time.Second) }
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
}

// One server process sends at most 10 tasks to GitHub an hour; the eleventh is refused and
// nothing of it is queued (its confirm stays usable after the hour).
func TestSendToGitHubPerHour(t *testing.T) {
	s, st, _, ctx, _ := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	var last SendToGitHubInput
	for i := range githubSendsPerHour + 1 {
		in := SendToGitHubInput{GID: newDeskTask(t, st, "タスク"+string(rune('A'+i))), Project: "amasok/1"}
		in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
		_, _, err := s.sendToGitHub(ctx, nil, in)
		if i < githubSendsPerHour && err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
		if i == githubSendsPerHour && (err == nil || !strings.Contains(err.Error(), "1 時間に GitHub に送れる回数")) {
			t.Fatalf("send %d: %v", i, err)
		}
		last = in
	}
	if c := githubCreates(t, st); len(c) != githubSendsPerHour {
		t.Fatalf("queued %d", len(c))
	}
	// The field changes are counted apart.
	if _, _, err := s.updateTask(ctx, nil, UpdateTaskInput{GID: "gh:PVTI_1", CustomFields: map[string]any{"Status": "Done"}}); err != nil {
		t.Errorf("a field change: %v", err)
	}
	s.Now = func() time.Time { return testNow.Add(time.Hour) }
	last.Confirm = dryRunToGitHub(t, s, ctx, SendToGitHubInput{GID: last.GID, Project: last.Project}).Confirm
	if _, _, err := s.sendToGitHub(ctx, nil, last); err != nil {
		t.Fatalf("an hour later: %v", err)
	}
}

// The confirms kept are bounded: an agent calling dry_run in a loop does not grow them.
func TestSendToGitHubConfirmsBounded(t *testing.T) {
	s, _, _, ctx, g := sendToGitHubEnv(t)
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	first := dryRunToGitHub(t, s, ctx, in).Confirm
	for range maxConfirms * 2 {
		dryRunToGitHub(t, s, ctx, in)
	}
	s.githubConfirms.mu.Lock()
	n := len(s.githubConfirms.m)
	s.githubConfirms.mu.Unlock()
	if n > maxConfirms {
		t.Errorf("%d confirms kept", n)
	}
	in.Confirm = first
	if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, errConfirmFirst) {
		t.Errorf("the oldest confirm: %v", err)
	}
}

// send_to_github refuses what is not a desk task, a project not synced or not changeable, a
// repository not of [github] repos, and comments are never asked (no such argument); a
// dry run with a confirm is refused.
func TestSendToGitHubRefuses(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	for name, in := range map[string]SendToGitHubInput{
		"asana task":      {GID: "t1", Project: "amasok/1", DryRun: true},
		"github item":     {GID: "gh:PVTI_1", Project: "amasok/1", DryRun: true},
		"no project":      {GID: g, DryRun: true},
		"not synced":      {GID: g, Project: "amasok/2", DryRun: true},
		"asana project":   {GID: g, Project: "p1", DryRun: true},
		"repo not kept":   {GID: g, Project: "amasok/1", IssueRepo: "other/lib", DryRun: true},
		"bad repo":        {GID: g, Project: "amasok/1", IssueRepo: "../x", DryRun: true},
		"unknown status":  {GID: g, Project: "amasok/1", Status: "Nope", DryRun: true},
		"dry and confirm": {GID: g, Project: "amasok/1", DryRun: true, Confirm: strings.Repeat("a", confirmLen)},
	} {
		if _, _, err := s.sendToGitHub(ctx, nil, in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if c := githubCreates(t, st); len(c) != 0 {
		t.Fatalf("queued %+v", c)
	}
}

// send_to_github takes desk: ids (it is among deskTools), yet the hook never allows it,
// whatever its arguments.
func TestSendToGitHubToolsAndHook(t *testing.T) {
	s, _, _, ctx, g := sendToGitHubEnv(t)
	args, _ := json.Marshal(map[string]any{"gid": g, "project": "amasok/1"})
	if err := s.refuseDesk(ctx, &mcp.CallToolParamsRaw{Name: "send_to_github", Arguments: args}); err != nil {
		t.Errorf("refused as a desk: id: %v", err)
	}
	if _, ok := LocalOnlyHookRules["send_to_github"]; ok {
		t.Error("send_to_github is among the hook's rules")
	}
	for _, input := range []map[string]any{
		{"gid": g, "project": "amasok/1"},
		{"gid": g, "project": "desk:x", "local_only": true, "dry_run": true},
		{"gid": g, "project": "amasok/1", "confirm": strings.Repeat("a", confirmLen)},
	} {
		if AllowLocalOnlyCall("asana", ToolPrefix{}, "mcp__asana__send_to_github", input) {
			t.Errorf("the hook allows %v", input)
		}
	}
}

// The MCP client's name in the signature keeps letters, digits and "._-" only: no mention,
// link or end of the marker's comment reaches the public body.
func TestSendToGitHubSignatureName(t *testing.T) {
	s, st, _, _, g := sendToGitHubEnv(t)
	ctx := context.WithValue(context.Background(), actorKey{}, "mcp:@octocat [x](http://e) --> <b>")
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
	c := githubCreates(t, st)
	if len(c) != 1 {
		t.Fatalf("queued %+v", c)
	}
	body := c[0].Body
	for _, bad := range []string{"@octocat", "](", "--> <b>", "<b>"} {
		if strings.Contains(body, bad) {
			t.Errorf("body has %q: %q", bad, body)
		}
	}
	if !strings.Contains(body, "— asagao から `mcp:octocatxhttpe--b` が作成") {
		t.Errorf("signature: %q", body)
	}
}

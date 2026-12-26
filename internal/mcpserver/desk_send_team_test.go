package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// The dry run of a local project's send_to_asana tells the team its Asana project is made
// in, and the send with its confirm makes it in no other (Issue #453).

// teamRig is a server with a local project of one task; the fake Asana makes projects, and
// made is the team of each. Offline when online is false.
type teamRig struct {
	st      *store.Store
	cs      *mcp.ClientSession
	project string
	made    func() []string
}

func newTeamRig(t *testing.T, online bool, teams ...asana.Team) *teamRig {
	t.Helper()
	st := seed(t)
	if err := st.ReplaceTeams(context.Background(), "w1", teams); err != nil {
		t.Fatal(err)
	}
	fa := fakeasana.New(t)
	fa.Me("me", "Me")
	made := make(chan string, 10)
	fa.DataFunc("POST /projects", func(r *http.Request) string {
		b := fakeasana.Body(r)
		made <- fmt.Sprint(b["team"])
		return fmt.Sprintf(`{"gid":"77","name":%q,"workspace":{"gid":"w1"}}`, b["name"])
	})
	fa.Handle("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sections"):
			fakeasana.WriteData(w, `{"gid":"770","name":"x"}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/projects"): // (what a lost create made)
			fakeasana.WriteData(w, fmt.Sprintf(`[{"gid":"77","name":"引っ越しの下書き","created_at":%q,"owner":{"gid":"me"},`+
				`"workspace":{"gid":"w1"},"team":{"gid":"901","name":"Sales"}}]`, time.Now().UTC().Format(time.RFC3339)))
		case r.Method == http.MethodGet:
			fakeasana.WriteData(w, `[]`)
		default:
			fakeasana.WriteData(w, `{}`)
		}
	})
	s := deskServer(t, st)
	if online {
		s.Remote = remoteFor(func(context.Context) (*sync.Syncer, error) {
			api := asana.NewClient(fa.Client())
			api.BaseURL, api.MaxRetries = fa.URL, 0
			return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
		}, nil)
	}
	cs := connectAsEn(t, s, "test")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "引っ越しの下書き", "local_only": true}, &p)
	mustCall(t, cs, "create_task", map[string]any{"name": "箱を買う", "local_only": true, "project": p.ProjectGID}, nil)
	return &teamRig{st: st, cs: cs, project: p.ProjectGID, made: func() []string {
		var out []string
		for {
			select {
			case team := <-made:
				out = append(out, team)
			default:
				return out
			}
		}
	}}
}

func (r *teamRig) args(more ...any) map[string]any {
	m := map[string]any{"gid": r.project}
	for i := 0; i+1 < len(more); i += 2 {
		m[more[i].(string)] = more[i+1]
	}
	return m
}

func (r *teamRig) dryRun(t *testing.T, more ...any) SendToAsanaOutput {
	t.Helper()
	var out SendToAsanaOutput
	mustCall(t, r.cs, "send_to_asana", r.args(append(more, "dry_run", true)...), &out)
	if out.DryRun == nil || len(out.Confirm) != confirmLen {
		t.Fatalf("dry run = %+v", out)
	}
	return out
}

func TestSendProjectDryRunTellsTeam(t *testing.T) {
	r := newTeamRig(t, true, asana.Team{GID: "901", Name: "Sales"}, asana.Team{GID: "902", Name: "Dev"})
	for _, team := range []string{"Dev", "de", "902"} {
		out := r.dryRun(t, "team", team)
		if out.DryRun.Team == nil || *out.DryRun.Team != (readmodel.TeamView{GID: "902", Name: "Dev"}) || !strings.Contains(out.Note, `"Dev" (902)`) {
			t.Errorf("team %q: dry run = %+v, note %q", team, out.DryRun.Team, out.Note)
		}
	}
	// what the send would refuse is refused at once: a typo, and none given of several
	wantError(t, r.cs, "send_to_asana", r.args("dry_run", true, "team", "Devv"), "Devv")
	wantError(t, r.cs, "send_to_asana", r.args("dry_run", true), "ambiguous name")
	mustCall(t, r.cs, "send_to_asana", r.args("team", "Dev", "confirm", r.dryRun(t, "team", "Dev").Confirm), nil)
	if made := r.made(); len(made) != 1 || made[0] != "902" {
		t.Errorf("projects made in %v, want the team told (902)", made)
	}
}

// Another team than the one told, by default or by the same name, is refused with nothing
// made, until a dry run tells it.
func TestSendProjectConfirmOtherTeam(t *testing.T) {
	for what, tc := range map[string]struct {
		before, after []asana.Team
		more          []any
	}{
		"the default":       {[]asana.Team{{GID: "901", Name: "Sales"}}, []asana.Team{{GID: "902", Name: "Dev"}}, nil},
		"the name":          {[]asana.Team{{GID: "901", Name: "Dev"}}, []asana.Team{{GID: "902", Name: "Dev"}}, []any{"team", "Dev"}},
		"none, then a team": {nil, []asana.Team{{GID: "902", Name: "Dev"}}, nil},
	} {
		t.Run(what, func(t *testing.T) {
			r := newTeamRig(t, true, tc.before...)
			tok := r.dryRun(t, tc.more...).Confirm
			if err := r.st.ReplaceTeams(context.Background(), "w1", tc.after); err != nil {
				t.Fatal(err)
			}
			wantError(t, r.cs, "send_to_asana", r.args(append(tc.more, "confirm", tok)...), "start again from dry_run")
			if made := r.made(); len(made) != 0 {
				t.Fatalf("refused, but made in %v", made)
			}
			mustCall(t, r.cs, "send_to_asana", r.args(append(tc.more, "confirm", r.dryRun(t, tc.more...).Confirm)...), nil)
			if made := r.made(); len(made) != 1 || made[0] != "902" {
				t.Errorf("made in %v, want 902", made)
			}
		})
	}
}

// A project made in Asana before needs no team: neither its dry run nor its send is
// refused for one, whatever the teams are now.
func TestSendProjectMadeAlreadyNeedsNoTeam(t *testing.T) {
	r := newTeamRig(t, true, asana.Team{GID: "901", Name: "Sales"}, asana.Team{GID: "902", Name: "Dev"})
	if err := r.st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "77", Name: "引っ越しの下書き"}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.DeskProjectSent(context.Background(), r.project, "77", desk.ByTUI, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := r.dryRun(t)
	if out.DryRun.Team != nil || !strings.Contains(out.Note, "made before (77)") {
		t.Errorf("dry run = %+v, note %q", out.DryRun, out.Note)
	}
	var sent SendToAsanaOutput
	mustCall(t, r.cs, "send_to_asana", r.args("confirm", out.Confirm), &sent)
	if sent.ProjectGID != "77" || len(sent.Moved) != 1 || len(r.made()) != 0 {
		t.Errorf("send = %+v", sent)
	}
}

// Another entry point makes the project after the dry run: its confirm sends the rest there
// when it is in the team told, and is refused in another (Issue #458).
func TestSendProjectMadeElsewhereAfterDryRun(t *testing.T) {
	for team, refused := range map[string]bool{"901": true, "902": false} {
		t.Run(team, func(t *testing.T) {
			ctx := context.Background()
			r := newTeamRig(t, true, asana.Team{GID: "901", Name: "Sales"}, asana.Team{GID: "902", Name: "Dev"})
			args := r.args("team", "Dev", "confirm", r.dryRun(t, "team", "Dev").Confirm)
			made := asana.Project{GID: "77", Name: "引っ越しの下書き", Team: &asana.Ref{GID: team}}
			if err := r.st.UpsertProjects(ctx, "w1", []asana.Project{made}, "me"); err != nil {
				t.Fatal(err)
			}
			if err := r.st.DeskProjectSent(ctx, r.project, "77", desk.ByTUI, time.Now()); err != nil {
				t.Fatal(err)
			}
			if refused {
				wantError(t, r.cs, "send_to_asana", args, "start again from dry_run")
				if ops, err := r.st.PendingOps(ctx); err != nil || len(ops) != 0 {
					t.Fatalf("refused, but queued %+v (%v)", ops, err)
				}
				out := r.dryRun(t, "team", "Dev")
				if !strings.Contains(out.Note, "made before (77)") || strings.Contains(out.Note, "is made in Asana") {
					t.Fatalf("note %q", out.Note)
				}
				args["confirm"] = out.Confirm
			}
			var sent SendToAsanaOutput
			mustCall(t, r.cs, "send_to_asana", args, &sent)
			if sent.ProjectGID != "77" || len(sent.Moved) != 1 || len(r.made()) != 0 {
				t.Errorf("send = %+v", sent)
			}
		})
	}
}

// A project whose earlier create had no answer is found in Asana: nothing is sent to it
// when it is in another team than the dry run told, until a dry run tells that it is made.
func TestSendProjectFoundInOtherTeam(t *testing.T) {
	for _, tc := range []struct {
		team    string
		refused bool
	}{{"Dev", true}, {"Sales", false}} {
		t.Run(tc.team, func(t *testing.T) {
			ctx := context.Background()
			r := newTeamRig(t, true, asana.Team{GID: "901", Name: "Sales"}, asana.Team{GID: "902", Name: "Dev"})
			since := time.Now().Add(-time.Minute)
			if _, err := r.st.DeskClaimProjectSend(ctx, r.project, desk.ByTUI, since); err != nil {
				t.Fatal(err)
			}
			if err := r.st.DeskProjectSendFailed(ctx, r.project, since, true, desk.ByTUI, since); err != nil {
				t.Fatal(err)
			}
			older := r.dryRun(t, "team", tc.team).Confirm
			args := r.args("team", tc.team, "confirm", r.dryRun(t, "team", tc.team).Confirm)
			if tc.refused {
				wantError(t, r.cs, "send_to_asana", args, "start again from dry_run")
				// nor with the same confirm again, or an older one that told the other team
				wantError(t, r.cs, "send_to_asana", args, "this confirm does not let the send through")
				wantError(t, r.cs, "send_to_asana", r.args("team", tc.team, "confirm", older), "this confirm does not let the send through")
				if ops, err := r.st.PendingOps(ctx); err != nil || len(ops) != 0 {
					t.Fatalf("refused, but queued %+v (%v)", ops, err)
				}
				out := r.dryRun(t, "team", tc.team)
				if out.DryRun.Team != nil || !strings.Contains(out.Note, "made before (77)") {
					t.Fatalf("dry run = %+v, note %q", out.DryRun, out.Note)
				}
				args["confirm"] = out.Confirm
			}
			var sent SendToAsanaOutput
			mustCall(t, r.cs, "send_to_asana", args, &sent)
			if sent.ProjectGID != "77" || len(sent.Moved) != 1 || len(r.made()) != 0 {
				t.Errorf("send = %+v", sent)
			}
		})
	}
}

// Before the first sync the dry run works too, telling that the team is not known; its
// confirm does not send to a team known by then.
func TestSendProjectDryRunBeforeSync(t *testing.T) {
	cs := connectAsEn(t, deskServer(t, openNewStore(t, filepath.Join(t.TempDir(), "store.db"))), "test")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "下書き", "local_only": true}, &p)
	for _, team := range []string{"", "Dev"} {
		var out SendToAsanaOutput
		mustCall(t, cs, "send_to_asana", map[string]any{"gid": p.ProjectGID, "team": team, "dry_run": true}, &out)
		if out.DryRun == nil || out.DryRun.Team != nil || !strings.Contains(out.Note, "not known before the first sync") {
			t.Errorf("team %q: %+v, note %q", team, out.DryRun, out.Note)
		}
	}
}

// The dry run works offline, and in a workspace without teams.
func TestSendProjectDryRunOfflineAndNoTeams(t *testing.T) {
	if out := newTeamRig(t, false, asana.Team{GID: "901", Name: "Sales"}).dryRun(t); out.DryRun.Team == nil || out.DryRun.Team.GID != "901" {
		t.Errorf("offline: %+v", out.DryRun)
	}
	r := newTeamRig(t, true)
	out := r.dryRun(t)
	if out.DryRun.Team != nil || !strings.Contains(out.Note, "without a team") {
		t.Errorf("no teams: %+v, note %q", out.DryRun, out.Note)
	}
	mustCall(t, r.cs, "send_to_asana", r.args("confirm", out.Confirm), nil)
	if n := len(r.made()); n != 1 {
		t.Errorf("made %d projects, want 1", n)
	}
}

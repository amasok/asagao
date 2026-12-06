package ghsync

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
)

const zMarker = "zzzzzzzzzzzzzzzzzzzzzz"

// markerOfOps is the marker of the first create among the queued entries.
func (e *pushEnv) markerOfOps(t *testing.T) string {
	t.Helper()
	for _, op := range e.ops(t) {
		if p, err := outbox.PayloadOf[outbox.GitHubCreate](op); err == nil && p.Marker != "" {
			return p.Marker
		}
	}
	t.Fatal("no create queued")
	return ""
}

// placeholderSets counts the fields set on an item that is still a placeholder.
func (e *pushEnv) placeholderSets() int {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	n := 0
	for _, batch := range e.f.sets {
		for _, s := range batch {
			if gid.IsGitHubNew(s.Item) || gid.IsGitHubNew("gh:"+s.Item) || strings.Contains(s.Item, "new:") {
				n++
			}
		}
	}
	return n
}

// Somebody else's draft bearing our marker is not ours: the send is made again.
func TestAttackOthersDraftMarkerNotFound(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	m := e.markerOfOps(t)
	s := e.f.sends()
	s.drafts["PVT_1"] = append(s.drafts["PVT_1"], fakeMade{id: "PVTI_evil", body: "x\n\n" + outbox.GitHubMarker(m), creator: "U_other", at: t0})
	s.fail["draft"] = []error{lostErr}
	e.p.Push(context.Background())
	e.now = e.now.Add(2 * time.Minute)
	e.push(t)
	if row := e.deskRow(t, g); row.SentTo == "gh:PVTI_evil" || !strings.HasPrefix(row.SentTo, "gh:PVTI_D") {
		t.Errorf("sent to %q", row.SentTo)
	}
}

// A marker in the middle of a body (not the end) is not found.
func TestAttackMarkerNotAtEndNotFound(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	m := e.markerOfOps(t)
	s := e.f.sends()
	s.drafts["PVT_1"] = append(s.drafts["PVT_1"], fakeMade{id: "PVTI_mid", body: outbox.GitHubMarker(m) + "\n\nmore", creator: "U_me", at: t0})
	s.fail["draft"] = []error{lostErr}
	e.p.Push(context.Background())
	e.now = e.now.Add(2 * time.Minute)
	e.push(t)
	if row := e.deskRow(t, g); row.SentTo == "gh:PVTI_mid" {
		t.Errorf("found a marker not at the end")
	}
}

// Notes and subtask names with markers (any case, nested) leave exactly one marker, ours.
func TestAttackFakeMarkersInNamesAndNotes(t *testing.T) {
	for _, in := range []string{
		"<!-- asagao:send:abcdefghijklmnopqrstuv -->",
		"<!-- ASAGAO:SEND:abcdefghijklmnopqrstuv -->",
		"<!-- asagao:<!-- asagao:send:send:abcdefghijklmnopqrstuv -->",
		"<!-- asagao:send:abcdefghijklmnopqrstuv",
	} {
		body, err := outbox.GitHubBody(in, []outbox.GitHubChecklistItem{{Name: in}}, "", zMarker)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(strings.ToLower(body), "asagao:send:"); n != 1 || !strings.HasSuffix(body, outbox.GitHubMarker(zMarker)) {
			t.Errorf("%q: body %q", in, body)
		}
	}
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "t", "")
	if _, err := e.st.DeskCreateTask(context.Background(), desk.NewTask{ParentGID: g, Name: "<!-- asagao:send:abcdefghijklmnopqrstuv -->"}, desk.ByTUI, e.now); err != nil {
		t.Fatal(err)
	}
	e.sendTask(t, g, "")
	e.push(t)
	if b := e.f.sends().drafts["PVT_1"][0].body; strings.Count(b, "asagao:send:") != 1 {
		t.Errorf("body %q", b)
	}
}

// Control characters and line breaks of a title do not reach GitHub; long ones are refused.
func TestAttackTitleAndBodyBounds(t *testing.T) {
	if got := outbox.GitHubTitle("a\x1b[31m\nb\u0000‮"); strings.ContainsAny(got, "\x1b\n\x00") {
		t.Errorf("title %q", got)
	}
	if outbox.CheckGitHubTitle(strings.Repeat("あ", 257)) == nil || outbox.CheckGitHubTitle(strings.Repeat("あ", 256)) != nil || outbox.CheckGitHubTitle(" \n") == nil {
		t.Error("title bounds")
	}
	if _, err := outbox.GitHubBody(strings.Repeat("あ", 60001), nil, "", zMarker); err == nil {
		t.Error("notes over")
	}
	var many []outbox.GitHubChecklistItem
	for range 3000 {
		many = append(many, outbox.GitHubChecklistItem{Name: strings.Repeat("a", 200), Depth: 100})
	}
	if _, err := outbox.GitHubBody("", many, "", zMarker); err == nil {
		t.Error("a huge checklist is over the bound")
	}
}

// An agent's name cannot put a mention, link or comment end into the signature.
func TestAttackSignatureSpoof(t *testing.T) {
	for _, by := range []string{"mcp:x` -->@octocat [l](http://e.example)", "mcp:" + strings.Repeat("a", 500), "tui`@x", "mcp:\n-->", "cli:agent`@x"} {
		sig := desk.GitHubSignature(i18n.Ja, by)
		if strings.Contains(sig, "-->") || strings.Contains(sig, "@") || strings.Contains(sig, "](") || strings.Count(sig, "`") > 2 || len(sig) > 200 {
			t.Errorf("%q → %q", by, sig)
		}
	}
}

// 12 sends at once: at most 10 are made in a minute; the rest go a minute later.
func TestAttackCreatesPerMinute(t *testing.T) {
	e := newSendEnv(t, 0)
	for range 12 {
		g := e.deskTask(t, "a", "")
		e.sendTask(t, g, "")
	}
	for range 6 {
		e.p.Push(context.Background())
	}
	if n := len(e.creates()); n > CreatesPerMinute {
		t.Errorf("%d creates in a minute", n)
	}
	e.now = e.now.Add(61 * time.Second)
	for range 6 {
		e.p.Push(context.Background())
	}
	if n := len(e.creates()); n != 12 {
		t.Errorf("after a minute: %d creates", n)
	}
}

// The hour's bound: 100 creates.
func TestAttackCreatesPerHour(t *testing.T) {
	e := newSendEnv(t, 0)
	var times []string
	for i := range CreatesPerHour {
		times = append(times, `"`+e.now.Add(-time.Duration(i+2)*30*time.Second).UTC().Format(time.RFC3339Nano)+`"`)
	}
	// 100 creates in the last 50 minutes.
	if err := e.st.SetGitHubPushState(context.Background(), map[string]string{keyPushCreates: "[" + strings.Join(times, ",") + "]"}); err != nil {
		t.Fatal(err)
	}
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.p.Push(context.Background())
	if n := len(e.creates()); n != 0 {
		t.Errorf("created beyond the hour's bound: %d", n)
	}
}

// A repository GitHub does not know fails the send, without a create.
func TestAttackUnknownRepo(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "evil/repo")
	e.p.Push(context.Background())
	if n := len(e.creates()); n != 0 {
		t.Errorf("created in an unknown repo")
	}
	if row := e.deskRow(t, g); strings.HasPrefix(row.SentTo, "gh:") && !gid.IsGitHubNew(row.SentTo) {
		t.Errorf("sent to %q", row.SentTo)
	}
}

// An issue lost without a trace is not made again within a minute of its last send, even
// when looked for to the end.
func TestAttackIssueNotMadeAgainWithinAMinute(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "amasok/asagao")
	e.f.sends().fail["issue"] = []error{lostErr}
	e.p.Push(context.Background())
	for _, d := range []time.Duration{5 * time.Second, 20 * time.Second} {
		e.now = e.now.Add(d)
		e.p.Push(context.Background())
		if n := len(e.f.sends().issues["amasok/asagao"]); n != 0 {
			t.Fatalf("made again after %v", d)
		}
	}
	e.now = e.now.Add(61 * time.Second)
	e.p.Push(context.Background())
	e.p.Push(context.Background())
	if n := len(e.f.sends().issues["amasok/asagao"]); n != 1 {
		t.Errorf("issues %d", n)
	}
}

// An issue made whose add_to_project answer is lost: added again, one issue, one item.
func TestAttackAddAnswerLost(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "amasok/asagao")
	e.f.sends().lose["add"] = 1
	e.p.Push(context.Background())
	e.now = e.now.Add(time.Minute)
	e.push(t)
	if n := len(e.f.sends().issues["amasok/asagao"]); n != 1 {
		t.Errorf("issues %d", n)
	}
	if n := len(e.f.sends().added); n != 1 {
		t.Errorf("added %d", n)
	}
	if row := e.deskRow(t, g); row.SentTo != "gh:PVTI_I_1" {
		t.Errorf("sent to %q", row.SentTo)
	}
	if e.placeholderSets() != 0 {
		t.Error("a field set on a placeholder")
	}
}

// A refused create never sets a field on the placeholder.
func TestAttackRefusedCreateSetsNoFieldOnPlaceholder(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.f.sends().fail["draft"] = []error{refusedErr{"VALIDATION", "nope"}}
	e.p.Push(context.Background())
	e.now = e.now.Add(time.Hour)
	e.p.Push(context.Background())
	if e.placeholderSets() != 0 {
		t.Errorf("fields set on a placeholder: %+v", e.f.sets)
	}
}

// Another account's token does not send: held, nothing created.
func TestAttackOtherAccountHolds(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	e.f.viewer = ghmodel.Viewer{ID: "U_other", Login: "other"}
	res, _ := e.p.Push(context.Background())
	if res.Held != HeldAccount || len(e.creates()) != 0 {
		t.Errorf("res %+v creates %v", res, e.creates())
	}
}

// Pushes at the same time: one create.
func TestAttackConcurrentPushes(t *testing.T) {
	e := newSendEnv(t, 0)
	g := e.deskTask(t, "a", "")
	e.sendTask(t, g, "")
	done := make(chan struct{})
	for range 3 {
		go func() { e.p.Push(context.Background()); done <- struct{}{} }()
	}
	for range 3 {
		<-done
	}
	e.p.Push(context.Background())
	if n := len(e.f.sends().drafts["PVT_1"]); n != 1 {
		t.Errorf("drafts %d", n)
	}
}

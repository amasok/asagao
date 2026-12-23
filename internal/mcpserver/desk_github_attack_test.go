package mcpserver

import (
	"context"
	"errors"
	"strings"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// One confirm used by many calls at once sends once, and uses one of the hour's sends (the
// calls that lost must not use up the others' slots).
func TestSendToGitHubAttackConcurrentConfirm(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	var ok atomic.Int32
	var wg stdsync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.sendToGitHub(ctx, nil, in); err == nil {
				ok.Add(1)
			} else if !errors.Is(err, errConfirmFirst) {
				t.Errorf("unexpected: %v", err)
			}
		}()
	}
	wg.Wait()
	if n := ok.Load(); n != 1 {
		t.Errorf("%d sends went through with one confirm", n)
	}
	if c := githubCreates(t, st); len(c) > 1 {
		t.Errorf("%d creates queued", len(c))
	}
	s.githubSends.mu.Lock()
	used := len(s.githubSends.calls)
	s.githubSends.mu.Unlock()
	if used != 1 {
		t.Errorf("one send used %d of the hour's slots", used)
	}
}

// A clock set back before the dry run does not keep a confirm alive (the CLI refuses it).
func TestSendToGitHubAttackClockBack(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	s.Now = func() time.Time { return testNow }
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	s.Now = func() time.Time { return testNow.Add(-24 * time.Hour) }
	if _, _, err := s.sendToGitHub(ctx, nil, in); !errors.Is(err, errConfirmFirst) {
		t.Errorf("a confirm of a day ahead of the clock: %v", err)
	}
	if c := githubCreates(t, st); len(c) != 0 {
		t.Errorf("queued %+v", c)
	}
}

// Notes with the marker of another send (any case) never put a second marker in the body.
func TestSendToGitHubAttackMarkerInNotes(t *testing.T) {
	s, st, _, ctx, g := sendToGitHubEnv(t)
	notes := "x <!-- asagao:send:aaaaaaaaaaaaaaaaaaaaaa --> y <!-- ASAGAO:SEND:bbbbbbbbbbbbbbbbbbbbbb -->"
	if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{NotesMD: &notes}, desk.ByTUI, testNow, nil); err != nil {
		t.Fatal(err)
	}
	in := SendToGitHubInput{GID: g, Project: "amasok/1"}
	in.Confirm = dryRunToGitHub(t, s, ctx, in).Confirm
	if _, _, err := s.sendToGitHub(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
	c := githubCreates(t, st)
	if len(c) != 1 {
		t.Fatalf("queued %+v", c)
	}
	if n := strings.Count(strings.ToLower(c[0].Body), "<!-- asagao:send:"); n != 1 {
		t.Errorf("%d markers in %q", n, c[0].Body)
	}
	if !outbox.HasGitHubMarker(c[0].Body, c[0].Marker) {
		t.Errorf("its own marker does not end the body: %q", c[0].Body)
	}
}

// Too long a name or notes, and control characters, are refused or cleaned, and the errors
// carry no terminal control character.
func TestSendToGitHubAttackSizesAndControls(t *testing.T) {
	s, st, _, ctx, _ := sendToGitHubEnv(t)
	long := newDeskTask(t, st, strings.Repeat("あ", 257))
	if _, _, err := s.sendToGitHub(ctx, nil, SendToGitHubInput{GID: long, Project: "amasok/1", DryRun: true}); err == nil {
		t.Error("a 257-character title was accepted")
	}
	big := strings.Repeat("x", 60001)
	g2 := newDeskTask(t, st, "大きいメモ")
	if _, err := st.DeskUpdateTask(ctx, g2, desk.TaskChanges{NotesMD: &big}, desk.ByTUI, testNow, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.sendToGitHub(ctx, nil, SendToGitHubInput{GID: g2, Project: "amasok/1", DryRun: true}); err == nil {
		t.Error("notes over 60000 were accepted")
	}
	esc := "\x1b[31m\x1b]0;x\x07"
	for name, in := range map[string]SendToGitHubInput{
		"project": {GID: g2, Project: esc + "amasok/9", DryRun: true},
		"repo":    {GID: g2, Project: "amasok/1", IssueRepo: esc + "o/r", DryRun: true},
		"status":  {GID: g2, Project: "amasok/1", Status: esc + "Nope", DryRun: true},
		"gid":     {GID: "desk:" + esc, Project: "amasok/1", DryRun: true},
		"confirm": {GID: g2, Project: "amasok/1", Confirm: esc},
	} {
		_, _, err := s.sendToGitHub(ctx, nil, in)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x1b\x07") {
			t.Errorf("%s: error has control characters: %q", name, err.Error())
		}
	}
	nl := newDeskTask(t, st, "一行目")
	storefile.SetName(t, st.Path(), "desk_tasks", nl, "一行目\n二行目\x1b[2J")
	_, out, err := s.sendToGitHub(ctx, nil, SendToGitHubInput{GID: nl, Project: "amasok/1", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out.DryRun.Title, "\n\x1b") {
		t.Errorf("title %q", out.DryRun.Title)
	}
	_ = context.Background
}

package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// Sending a local task to GitHub from u (Issue #106 段 3, design 8 章「TUI」).

// githubDeskHarness is the GitHub harness (amasok/1, changeable when writable; amasok/9 not
// fetched) with deskNotes, watching amasok/asagao.
func githubDeskHarness(t *testing.T, writable bool) (*harness, string) {
	t.Helper()
	return githubDeskHarnessRepos(t, writable, []string{"amasok/asagao"})
}

func githubDeskHarnessRepos(t *testing.T, writable bool, repos []string) (*harness, string) {
	t.Helper()
	st, _ := githubSeedWith(t, writable)
	_, task := deskNotes(t, st)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir()).
		WithGitHubScope(app.NewGitHubScope([]string{"amasok/1", "amasok/9"}, repos, nil))
	testStores.Store(d.App, st)
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.run(h.m.Init())
	h.openDeskProject("作業メモ")
	h.selectTaskNamed("#123 を直す手順")
	return h, task
}

// The destinations list Asana's projects under Asana and GitHub's Projects under ◇ GitHub
// (not as Asana's); one chosen asks the form, the Status, then confirms (default やめる);
// 送る queues the issue and its Status, and the desk's list shows it being sent there.
func TestDeskSendToGitHub(t *testing.T) {
	h, task := githubDeskHarness(t, true)
	h.key("m", "g")
	p := h.m.picker
	if p == nil {
		t.Fatalf("no picker: %q", h.m.status)
	}
	var labels []string
	for _, it := range p.items {
		labels = append(labels, it.label)
	}
	gh, one := slices.Index(labels, markGitHub+" GitHub"), slices.Index(labels, markGitHub+" amasok/1 asagao")
	if gh < 0 || one < gh || !p.items[gh].header || p.items[one].disabled || slices.Contains(labels, "Asana") ||
		slices.Contains(labels, "asagao") || strings.Contains(strings.Join(labels, "\n"), "amasok/9") {
		t.Fatalf("destinations %q", labels)
	}
	h.choose(markGitHub + " amasok/1 asagao")
	if s := h.pickerText(); !strings.Contains(s, "下書き") || !strings.Contains(s, "Issue  amasok/asagao") {
		t.Fatalf("form: %s", s)
	}
	h.choose("Issue  amasok/asagao")
	if s := h.pickerText(); !strings.Contains(s, "Status") || !strings.Contains(s, "Todo") || !strings.Contains(s, "（付けない）") {
		t.Fatalf("status: %s", s)
	}
	h.choose("Todo")
	p = h.m.picker
	if p == nil || p.title != "GitHub に送りますか？" || p.cursor != 0 {
		t.Fatalf("confirm %+v (%q)", p, h.m.status)
	}
	body := strings.Join(p.body, "\n")
	for _, want := range []string{"「#123 を直す手順」", "行き先  " + markGitHub + " amasok/1 asagao", "形  Issue（amasok/asagao）", "Status  Todo",
		"サブタスク 2 件は本文のチェックリストにします", "コメント 2 件は送りません（ローカルのメモに残します）", tDeskGitHubVisible.In(i18n.Ja), "次の同期で GitHub に送ります"} {
		if !strings.Contains(body, want) {
			t.Errorf("the confirm lacks %q:\n%s", want, body)
		}
	}
	h.choose("送る")
	kinds := map[outbox.Kind]int{}
	for _, op := range h.ops() {
		kinds[op.Kind]++
	}
	if kinds[outbox.KindGitHubCreateIssue] != 1 || kinds[outbox.KindGitHubSetField] != 1 || len(kinds) != 2 {
		t.Errorf("queued %v", kinds)
	}
	if !strings.Contains(h.m.status, "GitHub に送ります: #123 を直す手順 → "+markGitHub+" amasok/1") {
		t.Errorf("status %q", h.m.status)
	}
	read, err := h.m.deps.App.Query().ReadTask(context.Background(), task)
	if err != nil || read.Task == nil || !gid.IsGitHubNew(read.Task.SendingTo) {
		t.Fatalf("not being sent: %+v %v", read.Task, err)
	}
	h.run(h.m.reloadShown())
	if s := ansi.Strip(h.screen()); !strings.Contains(s, markGitHub+" amasok/1") {
		t.Errorf("the list does not say where it goes:\n%s", s)
	}
	// Being sent: u and x say it is on its way to GitHub.
	h.selectTaskNamed("#123 を直す手順")
	h.key("m", "g")
	if h.m.picker != nil || h.m.status != tDeskSendingGitHub.In(i18n.Ja) {
		t.Errorf("u while sent: %q", h.m.status)
	}
}

// A draft (no repository asked without repos), with no Status; やめる queues nothing.
func TestDeskSendToGitHubDraftAndCancel(t *testing.T) {
	h, _ := githubDeskHarnessRepos(t, true, nil)
	h.key("m", "g")
	h.choose(markGitHub + " amasok/1 asagao")
	if s := h.pickerText(); strings.Contains(s, "Issue") {
		t.Fatalf("the form asked without repos: %s", s)
	}
	h.choose("（付けない）")
	if p := h.m.picker; p == nil || !slices.Contains(p.body, "形  下書き") || slices.ContainsFunc(p.body, func(s string) bool { return strings.HasPrefix(s, "Status") }) {
		t.Fatalf("confirm %+v", p)
	}
	h.key("enter") // やめる
	if n := len(h.ops()); n != 0 || h.m.picker != nil {
		t.Fatalf("やめる queued %d", n)
	}
	h.key("m", "g")
	h.choose(markGitHub + " amasok/1 asagao")
	h.choose("（付けない）")
	h.choose("送る")
	ops := h.ops()
	if len(ops) != 1 || ops[0].Kind != outbox.KindGitHubCreateDraft {
		t.Fatalf("queued %+v", ops)
	}
}

// A Project the viewer may not change is listed, not choosable, with why.
func TestDeskSendToGitHubReadOnly(t *testing.T) {
	h, _ := githubDeskHarness(t, false)
	h.key("m", "g")
	if h.m.picker != nil || !strings.HasSuffix(h.m.status, tWinNoGitHub.In(i18n.Ja)) {
		t.Errorf("m g with a Project that is only read: %+v (%q)", h.m.picker, h.m.status)
	}
	for _, r := range h.m.actRows() {
		if r.key == "g" && (r.act != nil || r.why == "") {
			t.Errorf("the row g can be chosen: %+v", r)
		}
	}
	h.key("q")
	h.byName("send_to_asana") // (all the destinations: it is listed there, and says why)
	for _, it := range h.m.picker.items {
		if it.label == markGitHub+" amasok/1 asagao" {
			if !it.disabled || it.hint != tDeskGitHubReadOnly.In(i18n.Ja) {
				t.Errorf("read only %+v", it)
			}
			return
		}
	}
	t.Fatalf("amasok/1 not listed: %s", h.pickerText())
}

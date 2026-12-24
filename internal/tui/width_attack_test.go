package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on stage 9 of #184: the wording of the project, goal and GitHub screens in both
// languages, the files of the editors, and the texts that take a language.

// githubFieldsSaid, in each language, for one item and several, set / cleared / unchanged.
func TestAttackGitHubFieldsSaid(t *testing.T) {
	q := func(n int, unchanged bool, value string) []readmodel.GitHubFieldQueued {
		var out []readmodel.GitHubFieldQueued
		for i := 0; i < n; i++ {
			out = append(out, readmodel.GitHubFieldQueued{ID: int64(i + 1), Unchanged: unchanged, Field: "Status", Value: value})
		}
		return out
	}
	cases := []struct {
		name   string
		q      []readmodel.GitHubFieldQueued
		ja, en string
	}{
		{"set one", q(1, false, "Done"), "Status を Done にしました", "Set Status to Done"},
		{"set 12", q(12, false, "Done"), "12 件の Status を Done にしました", "12 items: Set Status to Done"},
		{"cleared one", q(1, false, ""), "Status を消しました", "Cleared Status"},
		{"cleared 2", q(2, false, ""), "2 件の Status を消しました", "2 items: Cleared Status"},
		{"already one", q(1, true, "Done"), "Status はもう Done です", "Status is Done already"},
		{"already 3", q(3, true, "Done"), "3 件の Status はもう Done です", "3 items: Status is Done already"},
		{"empty already", q(1, true, ""), "Status はもう空です", "Status is empty already"},
		{"empty already 2", q(2, true, ""), "2 件の Status はもう空です", "2 items: Status is empty already"},
		{"newline in value", q(1, false, "Do\nne"), "Status を Do ne にしました", "Set Status to Do ne"},
	}
	for _, c := range cases {
		if got := githubFieldsSaid(i18n.Ja, c.q); got != c.ja {
			t.Errorf("%s (ja): %q, want %q", c.name, got, c.ja)
		}
		if got := githubFieldsSaid(i18n.En, c.q); got != c.en {
			t.Errorf("%s (en): %q, want %q", c.name, got, c.en)
		}
	}
	if githubFieldsSaid(i18n.En, nil) != "" || githubFieldsSaid(i18n.Ja, nil) != "" {
		t.Error("nothing queued should say nothing")
	}
	// one change among unchanged ones is a change, not "already"
	mixed := append(q(2, true, "Done"), q(1, false, "Done")...)
	if got := githubFieldsSaid(i18n.En, mixed); got != "3 items: Set Status to Done" {
		t.Errorf("mixed: %q", got)
	}
	mixedClear := append(q(1, true, ""), q(1, false, "")...)
	if got := githubFieldsSaid(i18n.En, mixedClear); got != "2 items: Cleared Status" {
		t.Errorf("mixed clear: %q", got)
	}
}

// The bulk chooser of a GitHub field's value says the count of the marked items still in
// the list, in either language, when some leave the list (retitle).
func TestAttackGitHubBulkChooserRetitle(t *testing.T) {
	for _, c := range []struct {
		l                 i18n.Lang
		three, two, one   string
		noNewLanguageMark func(string) bool
	}{
		{i18n.En, "3 items: Status", "2 items: Status", "1 item: Status", func(s string) bool { return !i18n.HasJapanese(s) }},
		{i18n.Ja, "3 件のStatus", "2 件のStatus", "1 件のStatus", func(string) bool { return true }},
	} {
		h, _, _ := newGitHubHarnessWith(t, 160, 40, true)
		h.m.lang = c.l
		h.openGitHubProject("amasok/1")
		var ids []string
		for _, g := range h.visibleGIDs() {
			if strings.HasPrefix(g, "gh:") {
				ids = append(ids, g)
			}
		}
		if len(ids) < 3 {
			t.Fatalf("few GitHub items: %v", ids)
		}
		ids = ids[:3]
		h.markRows(ids...)
		h.byName("edit_fields")
		if h.m.picker == nil {
			t.Fatalf("%v: no field chooser (%s)", c.l, h.m.status)
		}
		h.pickLabel("Status")
		if h.m.picker == nil || h.m.picker.kind != pickGitHubField {
			t.Fatalf("%v: no value chooser (%s)", c.l, h.m.status)
		}
		if !strings.Contains(h.m.picker.title, c.three) {
			t.Fatalf("%v: title %q lacks %q", c.l, h.m.picker.title, c.three)
		}
		h.dropFromList(ids[2])
		if !strings.Contains(h.m.picker.title, c.two) || strings.Contains(h.m.picker.title, c.three) {
			t.Fatalf("%v: after one left: title %q, want %q", c.l, h.m.picker.title, c.two)
		}
		h.dropFromList(ids[1])
		if !strings.Contains(h.m.picker.title, c.one) {
			t.Fatalf("%v: after two left: title %q, want %q", c.l, h.m.picker.title, c.one)
		}
		if !c.noNewLanguageMark(h.m.picker.title) {
			t.Errorf("%v: Japanese in %q", c.l, h.m.picker.title)
		}
		// the question after choosing is in the same language and counts the same items
		h.pickLabel("Done")
		if h.m.bulkAsk == nil {
			t.Fatalf("%v: no question (%s)", c.l, h.m.status)
		}
		q := h.m.bulkAsk.question(len(h.m.bulkAsk.tasks))
		if c.l == i18n.En && (i18n.HasJapanese(q) || !strings.HasPrefix(q, "Set Status of 1 item to Done")) {
			t.Errorf("question %q", q)
		}
		if c.l == i18n.Ja && !strings.HasPrefix(q, "1 件の Status を Done にします") {
			t.Errorf("question %q", q)
		}
	}
}

// The GitHub question's skipped Asana tasks and the seconds, at the edges (0 skipped, 10
// and 11 items, one item).
func TestAttackGitHubAskSendSeconds(t *testing.T) {
	h, _, _ := newGitHubHarnessWith(t, 160, 40, true)
	h.m.lang = i18n.En
	item := readmodel.TaskSummary{GID: "gh:PVTI_1", GitHub: &readmodel.GitHubItem{Project: readmodel.GitHubProjectRef{ID: "PVT_1"}}}
	h.m.changeGitHubField([]readmodel.TaskSummary{item}, readmodel.GitHubFieldValue{ID: "F_S", Name: "Status"}, "", "", true, 0)
	if h.m.bulkAsk == nil {
		t.Fatalf("no question (%s)", h.m.status)
	}
	for n, want := range map[int]string{
		1:  "Clear Status of 1 item. Sends 1 change to GitHub (about 1 s)",
		10: "Clear Status of 10 items. Sends 10 changes to GitHub (about 1 s)",
		11: "Clear Status of 11 items. Sends 11 changes to GitHub (about 2 s)",
	} {
		if got := h.m.bulkAsk.question(n); got != want {
			t.Errorf("question(%d) = %q, want %q", n, got, want)
		}
	}
	// the field's name is one line even with a newline in it
	h.m.bulkAsk = nil
	h.m.changeGitHubField([]readmodel.TaskSummary{item}, readmodel.GitHubFieldValue{ID: "F_S", Name: "Sta\ntus"}, "x", "Do\nne", true, 0)
	if got := h.m.bulkAsk.question(1); strings.Contains(got, "\n") {
		t.Errorf("a newline in the question: %q", got)
	}
}

// dropAnchorTemplate removes the editor's first line, written in either language, and
// keeps the user's words, even those that look like the template of the other language
// (only the first of each is dropped).
func TestAttackDropAnchorTemplate(t *testing.T) {
	ja, en := tAnchorTemplate.In(i18n.Ja), tAnchorTemplate.In(i18n.En)
	if ja == en {
		t.Fatal("the two templates are the same")
	}
	cases := []struct{ name, in, want string }{
		{"ja", ja + "\n\nhello\n", "hello"},
		{"en", en + "\n\nhello\n", "hello"},
		{"ja then edited text", ja + "\n\n手元のメモ\n2 行目\n", "手元のメモ\n2 行目"},
		{"empty after ja", ja + "\n\n", ""},
		{"empty after en", en + "\n\n", ""},
		{"no template", "just words", "just words"},
		{"crlf-less user text with comment", en + "\n\n<!-- mine -->\nbody", "<!-- mine -->\nbody"},
		{"template kept in the middle by the user is dropped once", "a\n" + en + "\nb\n" + en, "a\n\nb\n" + en},
	}
	for _, c := range cases {
		if got := dropAnchorTemplate(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// what the editor writes in each language is dropped by the model in the other
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		content := tAnchorTemplate.In(l) + "\n\n"
		if got := dropAnchorTemplate(content); got != "" {
			t.Errorf("%v: an empty thread left %q", l, got)
		}
	}
}

// shortAgo and deskWho in each language: the words, the boundaries, and the width (an
// English row is never wider than the Japanese one).
func TestAttackShortAgoBoth(t *testing.T) {
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	cases := []struct {
		ago    time.Duration
		ja, en string
	}{
		{0, "今", "now"},
		{59 * time.Second, "今", "now"},
		{time.Minute, "1分", "1m"},
		{59 * time.Minute, "59分", "59m"},
		{time.Hour, "1時間", "1h"},
		{14 * time.Hour, "14時間", "14h"},
		{16 * time.Hour, "昨日", "1d"}, // yesterday's date
		{40 * time.Hour, "2日", "2d"},
		{6 * 24 * time.Hour, "7日", "7d"},
		{30 * 24 * time.Hour, "10/31", "10/31"},
		{400 * 24 * time.Hour, "25/10/26", "25/10/26"},
	}
	for _, c := range cases {
		at := now.Add(-c.ago)
		ja, en := shortAgo(i18n.Ja, at, now), shortAgo(i18n.En, at, now)
		if ja != c.ja || en != c.en {
			t.Errorf("%v ago: ja %q en %q, want %q %q", c.ago, ja, en, c.ja, c.en)
		}
		if ansi.StringWidth(en) > ansi.StringWidth(ja)+1 { // now is 3 cells, 今 is 2
			t.Errorf("%v ago: en %q is more than a cell wider than ja %q", c.ago, en, ja)
		}
	}
	// a future time (the clock is behind) is not negative
	if got := shortAgo(i18n.En, now.Add(time.Hour), now); got != "now" {
		t.Errorf("future: %q", got)
	}

	at := now.Add(-2 * time.Minute)
	ts := func(by string) *readmodel.TaskSummary {
		return &readmodel.TaskSummary{ChangedBy: by, ChangedAt: at.Format(time.RFC3339Nano)}
	}
	for _, c := range []struct {
		l           i18n.Lang
		by, want    string
		wantRecent  bool
		wantNothing bool
	}{
		{i18n.Ja, "mcp:claude-code", "AI·2分", true, false},
		{i18n.En, "mcp:claude-code", "AI·2m", true, false},
		{i18n.En, desk.ByCLI, "CLI·2m", false, false},
		{i18n.Ja, desk.ByCLI, "CLI·2分", false, false},
		{i18n.En, desk.ByTUI, "", false, true},
	} {
		got, recent := deskWho(c.l, ts(c.by), now)
		if got != c.want || recent != c.wantRecent {
			t.Errorf("%v %s: %q %v, want %q %v", c.l, c.by, got, recent, c.want, c.wantRecent)
		}
	}
	bad := &readmodel.TaskSummary{ChangedBy: "mcp:x", ChangedAt: "garbage"}
	if got, recent := deskWho(i18n.En, bad, now); got != "AI" || recent {
		t.Errorf("a bad time: %q %v", got, recent)
	}
}

// The editor's files of a project and of a status update are read back in either
// language, whatever the explanation's text, and an edited file keeps its words.
func TestAttackEditorFilesBothLanguages(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		d := projectDoc{Owner: "me", StartOn: "2026-11-01", DueOn: "2026-12-31", Color: "dark-green", Body: "Move by\nthe end"}
		got, err := parseProjectDoc(d.Text(l))
		if err != nil || got != d {
			t.Errorf("%v: project %+v, %v; want %+v", l, got, err, d)
		}
		empty := projectDoc{}
		if got, err := parseProjectDoc(empty.Text(l)); err != nil || got != empty {
			t.Errorf("%v: empty project %+v, %v", l, got, err)
		}
		// every line of the explanation is a comment
		for _, line := range strings.Split(tProjectHelp.In(l), "\n") {
			if !strings.HasPrefix(line, "#") {
				t.Errorf("%v: project help line is not a comment: %q", l, line)
			}
		}
		for _, line := range strings.Split(tStatusHelp.In(l), "\n") {
			if !strings.HasPrefix(line, "#") {
				t.Errorf("%v: status help line is not a comment: %q", l, line)
			}
		}
		doc := "---\n" + tStatusHelp.In(l) + "\nstatus: at_risk\ntitle: Week 3\n---\n\nIt slipped.\n"
		status, title, body, err := parseStatusDoc(doc)
		if err != nil || status != "at_risk" || title != "Week 3" || body != "It slipped." {
			t.Errorf("%v: status %q %q %q %v", l, status, title, body, err)
		}
		// the wrong files are refused, with a message in the language
		if _, err := parseProjectDoc("no front matter"); err == nil || i18n.HasJapanese(i18n.Message(i18n.En, err)) {
			t.Errorf("no front matter: %v", err)
		}
		if _, err := parseProjectDoc("---\nowner: me\n"); err == nil {
			t.Error("no end accepted")
		}
		if _, err := parseProjectDoc("---\nowner me\n---\n"); err == nil || strings.Contains(i18n.Message(i18n.En, err), "読め") {
			t.Errorf("bad line: %v", err)
		}
		if _, err := parseProjectDoc("---\nflavor: x\n---\n"); err == nil || i18n.HasJapanese(i18n.Message(i18n.En, err)) {
			t.Errorf("bad key: %v", err)
		}
		if _, _, _, err := parseStatusDoc("---\nstatus: x\n"); err == nil || i18n.HasJapanese(i18n.Message(i18n.En, err)) {
			t.Errorf("status without an end: %v", err)
		}
	}
}

// In English, W writes a status update file (with English explanation) and the written
// update is posted; e writes the project's file and the edited one is applied.
func TestAttackEnglishEditorsEndToEnd(t *testing.T) {
	st := projectStore(t)
	var seen []string

	// status update
	hs := englishHarness(t, st, 100, 30)
	hs.m.deps.RunEditor = fakeEditor(t, func(s string) string {
		seen = append(seen, s)
		return strings.Replace(s, "status: on_track", "status: at_risk", 1) + "It slipped a week.\n"
	})
	hs.do("write_status")
	if len(seen) != 1 {
		t.Fatalf("the editor ran %d times (%s)", len(seen), hs.m.status)
	}
	if strings.Contains(seen[0], "プロジェクト") || i18n.HasJapanese(seen[0]) {
		t.Errorf("Japanese in the English status file:\n%s", seen[0])
	}
	if got := hs.footer(); i18n.HasJapanese(got) || !strings.Contains(got, "Posted") {
		t.Errorf("after posting: footer %q (status %q)", got, hs.m.status)
	}
	hs.do("statuses")
	if s := hs.screen(); !strings.Contains(s, "It slipped a week.") {
		t.Errorf("the posted update is not listed:\n%s", s)
	}

	// an empty body cancels
	seen = nil
	hs = englishHarness(t, st, 100, 30)
	hs.m.deps.RunEditor = fakeEditor(t, func(s string) string { return s })
	hs.do("write_status")
	if hs.m.status == "" || i18n.HasJapanese(hs.m.status) {
		t.Errorf("cancelled: %q", hs.m.status)
	}

	// the project's file
	hs = englishHarness(t, st, 100, 30)
	hs.m.deps.RunEditor = fakeEditor(t, func(s string) string {
		seen = append(seen, s)
		if i18n.HasJapanese(s) {
			t.Errorf("Japanese in the English project file:\n%s", s)
		}
		return strings.Replace(s, "due_on: 2026-12-31", "due_on: 2027-01-15", 1)
	})
	hs.do("overview")
	hs.key("e", "i")
	if got := hs.footer(); i18n.HasJapanese(got) || strings.Contains(got, "unreadable") {
		t.Errorf("after editing the project: footer %q", got)
	}
	o, err := hs.m.deps.App.Query().ProjectOverview(context.Background(), "p1")
	if err != nil || o.DueOn != "2027-01-15" {
		t.Errorf("due %q, %v (status %q)", o.DueOn, err, hs.m.status)
	}

	// a file written in Japanese (before the language was changed) is still read
	hs = englishHarness(t, st, 100, 30)
	hs.m.deps.RunEditor = fakeEditor(t, func(string) string {
		return projectDoc{Owner: "me", StartOn: "2026-11-01", DueOn: "2027-02-01", Color: "dark-green", Body: "Move by the end of the year"}.Text(i18n.Ja)
	})
	hs.do("overview")
	hs.key("e", "i")
	o, err = hs.m.deps.App.Query().ProjectOverview(context.Background(), "p1")
	if err != nil || o.DueOn != "2027-02-01" {
		t.Errorf("a Japanese file: due %q, %v (status %q)", o.DueOn, err, hs.m.status)
	}
}

// With English, no screen made of a project's data leaks Japanese when the data is empty
// (no goals, no portfolios, no pull requests, nothing local).
func TestAttackEnglishEmptyProjectScreens(t *testing.T) {
	st := asciiStore(t)
	for _, c := range []struct {
		name string
		keys []string
	}{
		{"overview", []string{" ", "O"}},
		{"statuses", []string{" ", "O", "U"}},
		{"goals", []string{" ", "Q"}},
		{"portfolios", []string{" ", "Q", "tab"}},
		{"anchor of a task", []string{"enter", ";"}},
	} {
		hs := englishHarness(t, st, 80, 24)
		hs.key(c.keys...)
		s := hs.screen()
		checkScreen(t, c.name, s, 80)
		noJapanese(t, c.name, s)
	}
}

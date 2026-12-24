package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/clipboard"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func TestCopyURLOK(t *testing.T) {
	asanaOK := "https://app.asana.com/0/1209/1210512345678901"
	for _, tt := range []struct {
		place localgid.Place
		u     string
		ok    bool
	}{
		{localgid.PlaceAsana, asanaOK, true},
		{localgid.PlaceAsana, "https://APP.Asana.com/0/0/1", true},
		{localgid.PlaceAsana, "http://app.asana.com/0/0/1", false},
		{localgid.PlaceAsana, "javascript:alert(1)", false},
		{localgid.PlaceAsana, "https://example.com/0/0/1", false},
		{localgid.PlaceAsana, "https://app.asana.com.evil.example/0", false},
		{localgid.PlaceAsana, "https://user@app.asana.com/0/0/1", false},
		{localgid.PlaceAsana, "https://app.asana.com:8443/0/0/1", false},
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1)", false},
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1(x", false},
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1 x", false},
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1\x1b]52;c;x\a", false},
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1<x>", false},
		{localgid.PlaceAsana, "https://app.asana.com/" + strings.Repeat("a", 2048), false},
		{localgid.PlaceAsana, "https://github.com/o/r/issues/1", false},
		{localgid.PlaceGitHub, "https://github.com/o/r/issues/1", true},
		{localgid.PlaceGitHub, "https://app.asana.com/0/0/1", false},
		{localgid.PlaceAsana, "", false},
		// the shapes of Asana's and GitHub's real URLs still pass without ; $ ! * ' (#289)
		{localgid.PlaceAsana, "https://app.asana.com/0/1209/1209", true},
		{localgid.PlaceAsana, "https://app.asana.com/0/1209/1210512345678901/f", true},
		{localgid.PlaceAsana, "https://app.asana.com/1/1201/project/1209/task/1210512345678901?focus=true", true},
		{localgid.PlaceAsana, "https://app.asana.com/0/inbox/1201/1210/1211", true},
		{localgid.PlaceAsana, "https://app.asana.com/0/search?q=a%20b&child=1210#x", true},
		{localgid.PlaceGitHub, "https://github.com/my-org/my.repo_x/pull/12", true},
		{localgid.PlaceGitHub, "https://github.com/o/r/pull/12#issuecomment-345", true},
		{localgid.PlaceGitHub, "https://github.com/orgs/my-org/projects/3/views/1?pane=issue&itemId=123", true},
		{localgid.PlaceGitHub, "https://github.com/users/me/projects/1", true},
		{localgid.PlaceGitHub, "https://github.com/o/r/issues/1+x,y=z~w@v:u", true},
		{localgid.PlaceAsana, "https://app.asana.com/0/0/1;curl$IFS-o$IFS/tmp/x", false},
	} {
		if got := copyURLOK(tt.place, tt.u); got != tt.ok {
			t.Errorf("copyURLOK(%v, %q) = %v, want %v", tt.place, tt.u, got, tt.ok)
		}
	}
}

func TestMarkdownLinkEscapes(t *testing.T) {
	u := "https://app.asana.com/0/0/1"
	ja := i18n.Ja
	for _, tt := range []struct{ name, want string }{
		{"見積もり [v2]\n先方", `[見積もり \[v2\] 先方](` + u + `)`},
		{`<a href="https://evil.example">見積もり</a>`, `[\<a href="https://evil.example"\>見積もり\</a\>](` + u + `)`},
		{"<https://evil.example/>", `[\<https://evil.example/\>](` + u + `)`},
		{"a `b` c", "[a \\`b\\` c](" + u + ")"},
		{`a\b & *c* _d_ | ![e]`, `[a\\b \& \*c\* \_d\_ \| \!\[e\]](` + u + `)`},
		{"x y\x1b]52;c;AAAA\az", "[x y]52;c;AAAAz](" + u + ")"},
		{"", "[(名前なし)](" + u + ")"},
		{" \n\t ", "[(名前なし)](" + u + ")"},
	} {
		got := markdownLink(tt.name, u, ja)
		// (the OSC 52 sequence's ] is escaped too)
		if tt.name == "x y\x1b]52;c;AAAA\az" {
			tt.want = `[x y\]52;c;AAAAz](` + u + `)`
		}
		if got != tt.want {
			t.Errorf("markdownLink(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := markdownLink("", u, i18n.En); got != "[(untitled)]("+u+")" {
		t.Errorf("English untitled: %q", got)
	}
}

func TestLinkNameCut(t *testing.T) {
	ja := i18n.Ja
	if got := linkName(strings.Repeat("あ", 200), ja); got != strings.Repeat("あ", 200) {
		t.Errorf("200 runes were cut: %d", len([]rune(got)))
	}
	got := linkName(strings.Repeat("あ", 201), ja)
	if want := strings.Repeat("あ", 199) + "…"; got != want {
		t.Errorf("201 runes: %q", got)
	}
	// cut before escaping: a \ at the edge is not split from what it escapes
	got = linkName(strings.Repeat("a", 199)+"]]", ja)
	if want := strings.Repeat("a", 199) + "…"; got != want {
		t.Errorf("cut at ]: %q", got)
	}
	got = linkName(strings.Repeat("a", 198)+"]]", ja)
	if want := strings.Repeat("a", 198) + `\]\]`; got != want {
		t.Errorf("200 with ]: %q", got)
	}
}

func TestCopyGIDAndFallback(t *testing.T) {
	for g, ok := range map[string]bool{"1210512345678901": true, "desk:3f9a0c1e": true, "gh:PVTI_lADO": true,
		"": false, "a b": false, "x\x1b": false, "日本": false, strings.Repeat("1", 129): false} {
		if copyGIDOK(g) != ok {
			t.Errorf("copyGIDOK(%q) != %v", g, ok)
		}
	}
	if got := asanaFallbackURL("123", false); got != "https://app.asana.com/0/0/123" {
		t.Errorf("task: %q", got)
	}
	if got := asanaFallbackURL("123", true); got != "https://app.asana.com/0/123" {
		t.Errorf("project: %q", got)
	}
	if got := asanaFallbackURL("local:abc", false); got != "" {
		t.Errorf("not digits: %q", got)
	}
	u, why := copyTarget{gid: "1210", name: "n"}.urlState(i18n.Ja)
	if u != "https://app.asana.com/0/0/1210" || why != "" {
		t.Errorf("empty permalink: %q %q", u, why)
	}
}

// fakeCopy is Deps.CopyText that records what it got.
type fakeCopy struct {
	mu   sync.Mutex
	got  []string
	name string
	err  error
}

func (f *fakeCopy) copy(_ context.Context, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, text)
	return f.name, f.err
}

func (f *fakeCopy) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

const copyTaskGID = "1210512345678901"
const copyTaskURL = "https://app.asana.com/0/1209/1210512345678901"

// copyHarness is the fixture with an Asana task that has a permalink (selected), and p1's.
func copyHarness(t *testing.T, d Deps) *harness {
	t.Helper()
	st := fixtureStore(t)
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: copyTaskGID, Name: "見積もり [v2]\n先方", DueOn: "2026-11-09",
		PermalinkURL: copyTaskURL, Assignee: &asana.Ref{GID: "me", Name: "Me"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "新居プロジェクト", PermalinkURL: "https://app.asana.com/0/p1x",
		Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	if d.Now == nil {
		d.Now = func() time.Time { return testNow }
	}
	m := New(context.Background(), onStore(st, d))
	h := &harness{t: t, m: m}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(m.Init())
	for i := 0; i < 10 && h.selected() != copyTaskGID; i++ {
		h.key("j")
	}
	if h.selected() != copyTaskGID {
		t.Fatalf("the task is not in the list: %q", h.selected())
	}
	return h
}

// clipboardOf runs cmd (and the commands it batches) and reports whether one of them is
// tea.SetClipboard(want).
func clipboardOf(cmd tea.Cmd, want string) bool {
	if cmd == nil {
		return false
	}
	wantMsg := tea.SetClipboard(want)()
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			if clipboardOf(c, want) {
				return true
			}
		}
	default:
		return reflect.DeepEqual(msg, wantMsg)
	}
	return false
}

// copyMenu opens the menu of what to copy, by its name.
func (h *harness) copyMenu() {
	h.t.Helper()
	h.byName("copy_link")
	if !copyMenuOpen(h) {
		h.t.Fatalf("no copy menu (status %q)", h.m.status)
	}
}

func TestCopyMenuRowsAndKeys(t *testing.T) {
	link := `[見積もり \[v2\] 先方](` + copyTaskURL + `)`
	for _, tt := range []struct {
		keys []string
		want string
	}{
		{[]string{"menu", "u"}, copyTaskURL},
		{[]string{"menu", "m"}, link},
		{[]string{"menu", "g"}, copyTaskGID},
		{[]string{"menu", "y"}, copyTaskURL},
		{[]string{"menu", "j", "enter"}, link},
		{[]string{"o", "u"}, copyTaskURL}, // (the window of o copies at once)
		{[]string{"o", "l"}, link},
		{[]string{"o", "g"}, copyTaskGID},
	} {
		fc := &fakeCopy{name: "pbcopy"}
		h := copyHarness(t, Deps{CopyText: fc.copy})
		if tt.keys[0] == "menu" {
			h.copyMenu()
			h.key(tt.keys[1 : len(tt.keys)-1]...)
		} else {
			h.key(tt.keys[0])
		}
		last := keyMsg(tt.keys[len(tt.keys)-1])
		if tt.keys[len(tt.keys)-1] == "enter" {
			last = tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		_, cmd := h.m.Update(last)
		if !clipboardOf(cmd, tt.want) {
			t.Errorf("%v: no tea.SetClipboard(%q)", tt.keys, tt.want)
		}
		h.run(cmd)
		if got := fc.texts(); len(got) != 1 || got[0] != tt.want {
			t.Errorf("%v: CopyText got %q, want %q", tt.keys, got, tt.want)
		}
		if h.m.picker != nil || h.m.act != nil {
			t.Errorf("%v: the menu stayed open", tt.keys)
		}
		if !strings.HasPrefix(h.m.status, "コピーしました: ") {
			t.Errorf("%v: status %q", tt.keys, h.m.status)
		}
	}
}

func TestCopyMenuEscCopiesNothing(t *testing.T) {
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	h.copyMenu()
	h.key("esc")
	if h.m.picker != nil || len(fc.texts()) != 0 {
		t.Fatalf("esc: picker %v, copied %q", h.m.picker, fc.texts())
	}
	h.copyMenu()
	h.key("G", "/")
	if h.m.picker == nil || h.m.picker.search.typing || h.m.picker.cursor != 0 {
		t.Fatalf("G and / should do nothing in the copy menu")
	}
}

func TestCopyLocalTaskOnlyGID(t *testing.T) {
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	tk := h.m.selectedTask()
	tk.GID, tk.Place, tk.PermalinkURL = "desk:3f9a0c1e7b2d4a68", localgid.PlaceDesk, ""
	h.copyMenu()
	p := h.m.picker
	if p == nil || !p.items[0].disabled || !p.items[1].disabled || p.items[2].disabled || p.cursor != 2 {
		t.Fatalf("rows: %+v cursor %d", p.items, p.cursor)
	}
	if !strings.Contains(p.items[0].hint, "まだ Asana にありません") || !strings.Contains(p.title, markLocal) {
		t.Errorf("hint %q title %q", p.items[0].hint, p.title)
	}
	h.key("u")
	if h.m.picker == nil || h.m.status != "まだ Asana にありません" || len(fc.texts()) != 0 {
		t.Fatalf("u on a grey row: picker %v status %q copied %q", h.m.picker, h.m.status, fc.texts())
	}
	h.key("enter")
	if got := fc.texts(); len(got) != 1 || got[0] != "desk:3f9a0c1e7b2d4a68" {
		t.Fatalf("copied %q", got)
	}
}

func TestCopyGitHubDraftAndBadURL(t *testing.T) {
	h := copyHarness(t, Deps{})
	tk := h.m.selectedTask()
	tk.PermalinkURL = "https://example.com/x"
	h.copyMenu()
	if p := h.m.picker; !p.items[0].disabled || p.items[0].hint != "URL の形が正しくありません" {
		t.Fatalf("bad URL: %+v", p.items[0])
	}
	h.key("esc")
	tk.PermalinkURL = "javascript:alert(1)"
	h.copyMenu()
	if p := h.m.picker; !p.items[1].disabled {
		t.Fatalf("javascript: %+v", p.items[1])
	}
	h.key("esc")
	if got := (copyTarget{gid: "gh:PVTI_x", url: "https://github.com/orgs/o/projects/1", place: localgid.PlaceGitHub, draft: true}).copyText(copyURL, i18n.Ja); got != "" {
		t.Errorf("draft URL copied: %q", got)
	}
	items := copyItems(copyTarget{gid: "gh:PVTI_x", place: localgid.PlaceGitHub, draft: true}, i18n.Ja)
	if !items[0].disabled || items[0].hint != "下書きには自分の URL がありません" || items[2].disabled {
		t.Errorf("draft rows: %+v", items)
	}
	items = copyItems(copyTarget{gid: "gh:PVTI_x", name: "Fix", url: "https://github.com/o/r/issues/3", place: localgid.PlaceGitHub}, i18n.Ja)
	if items[0].disabled || items[1].disabled {
		t.Errorf("issue rows: %+v", items)
	}
}

func TestCopyStatusLines(t *testing.T) {
	for _, tt := range []struct {
		name   string
		d      func(*fakeCopy) Deps
		err    error
		want   string
		copied bool
	}{
		{"nil", func(*fakeCopy) Deps { return Deps{} }, nil, "端末に送りました (OSC 52): 1210512345678901。端末によっては入りません", false},
		{"ssh", func(f *fakeCopy) Deps { return Deps{CopyText: f.copy, RemoteSession: true} }, nil, "端末に送りました (OSC 52): 1210512345678901。", false},
		{"none", func(f *fakeCopy) Deps { return Deps{CopyText: f.copy} }, clipboard.ErrNoCommand, "端末に送りました (OSC 52): 1210512345678901。", true},
		{"failed", func(f *fakeCopy) Deps { return Deps{CopyText: f.copy} }, &clipboard.RunError{Command: "pbcopy", Code: 1}, "端末に送りました (OSC 52)。pbcopy は失敗しました (終了コード 1)", true},
		{"timeout", func(f *fakeCopy) Deps { return Deps{CopyText: f.copy} }, &clipboard.RunError{Command: "pbcopy", Code: -1, Timeout: true}, "端末に送りました (OSC 52)。pbcopy が 2 秒で終わりませんでした", true},
		{"other", func(f *fakeCopy) Deps { return Deps{CopyText: f.copy} }, errors.New("boom"), "端末に送りました (OSC 52)。boom", true},
	} {
		fc := &fakeCopy{err: tt.err}
		h := copyHarness(t, tt.d(fc))
		h.key("o", "g")
		if !strings.HasPrefix(h.m.status, tt.want) {
			t.Errorf("%s: status %q, want %q", tt.name, h.m.status, tt.want)
		}
		if got := len(fc.texts()) > 0; got != tt.copied {
			t.Errorf("%s: the command ran = %v", tt.name, got)
		}
	}
}

func TestCopyKeepsTargetAndLastResult(t *testing.T) {
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	tk := h.m.selectedTask()
	h.copyMenu()
	tk.GID = "999" // the list read again while the menu is open
	h.key("g")
	if got := fc.texts(); len(got) != 1 || got[0] != copyTaskGID {
		t.Fatalf("copied %q, want the task of when the menu was opened", got)
	}
	// two copies whose results come back in the opposite order: the last one stays
	h.m.copySeq = 5
	h.m.Update(copyDoneMsg{seq: 5, head: "second"})
	h.m.Update(copyDoneMsg{seq: 4, head: "first"})
	if h.m.status != "コピーしました: second" {
		t.Fatalf("status %q", h.m.status)
	}
}

func TestCopyKeysRebound(t *testing.T) {
	h := copyHarness(t, Deps{KeyBindings: map[string][]string{"complete": {"y"}}})
	var onY []string
	for _, a := range h.m.available() {
		if slices.Contains(a.shortcut, "y") {
			onY = append(onY, a.id)
		}
	}
	if !slices.Equal(onY, []string{"complete"}) {
		t.Fatalf("y is bound to %v, want only complete", onY)
	}
	if KeyConflicts(i18n.Ja, map[string][]string{"complete": {"y"}}) != nil {
		t.Errorf("a conflict was told for y")
	}
	h = copyHarness(t, Deps{KeyBindings: map[string][]string{"copy_link": {"Y"}}})
	h.key("Y")
	if h.m.picker == nil || h.m.picker.kind != pickCopy {
		t.Fatalf("[keys] copy_link = Y did not open the menu")
	}
	h.key("esc", "y")
	if h.m.picker != nil {
		t.Fatalf("y opens the menu after copy_link was bound to Y")
	}
}

func TestCopySidebarProjects(t *testing.T) {
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	h.key("h")
	if offered(h.m, "copy_link") {
		t.Errorf("offered on My Tasks in the sidebar")
	}
	for i := 0; i < 10 && h.m.currentScope().project != "p1"; i++ {
		h.key("j")
	}
	if got := h.m.currentScope().permalink; got != "https://app.asana.com/0/p1x" {
		t.Fatalf("the project's permalink_url is not in its scope: %q", got)
	}
	h.m.scopes[h.m.scopeCursor].permalink = "https://app.asana.com/0/1209"
	h.copyMenu()
	p := h.m.picker
	if p == nil || !strings.Contains(p.title, "プロジェクト") || p.items[0].disabled {
		t.Fatalf("sidebar project menu: %+v", p)
	}
	h.key("u")
	if got := fc.texts(); len(got) != 1 || got[0] != "https://app.asana.com/0/1209" {
		t.Fatalf("copied %q", got)
	}
	// a local project: only its gid
	h.m.scopes[h.m.scopeCursor].local = true
	h.m.scopes[h.m.scopeCursor].project = "desk:abc"
	h.copyMenu()
	if p := h.m.picker; !p.items[0].disabled || p.items[2].disabled {
		t.Fatalf("local project rows: %+v", p.items)
	}
	h.key("esc")
	// GitHub's: its URL
	h.m.scopes[h.m.scopeCursor].local = false
	h.m.scopes[h.m.scopeCursor].project = "gh:PVT_x"
	h.m.scopes[h.m.scopeCursor].gh = &readmodel.GitHubProjectInfo{URL: "https://github.com/orgs/o/projects/1"}
	h.copyMenu()
	h.key("u")
	if got := fc.texts(); len(got) != 2 || got[1] != "https://github.com/orgs/o/projects/1" {
		t.Fatalf("copied %q", got)
	}
}

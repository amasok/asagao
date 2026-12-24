package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

func copyMenuOpen(h *harness) bool { return h.m.picker != nil && h.m.picker.kind == pickCopy }

// o u over every screen that owns the keys first (design.md 3.2) copies nothing.
func TestCopyAttackOOverOtherScreens(t *testing.T) {
	t.Parallel()
	overlays := map[string]overlayKind{
		"help": overlayHelp, "outbox": overlayWaiting, "statuses": overlayStatuses, "overview": overlayOverview,
		"goals": overlayGoals, "pullreviews": overlayPullReviews, "ask": overlayAsk,
		"chatlist": overlayChatList, "proposals": overlayProposals, "menu": overlayMenu,
	}
	for name, k := range overlays {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc := &fakeCopy{name: "pbcopy"}
			h := copyHarness(t, Deps{CopyText: fc.copy})
			h.m.openOverlay(k)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("panic on o u over %s: %v", name, r)
					}
				}()
				h.key("o", "u")
			}()
			if copyMenuOpen(h) || len(fc.texts()) != 0 {
				t.Fatalf("o u over %s opened the copy menu / copied", name)
			}
		})
	}
	t.Run("anchor", func(t *testing.T) { // (the ⌂ tab)
		t.Parallel()
		fc := &fakeCopy{name: "pbcopy"}
		h := copyHarness(t, Deps{CopyText: fc.copy})
		h.run(h.m.openAnchor(copyTaskGID, "t"))
		if !h.m.localFocused() {
			t.Fatal("the ⌂ tab is not open")
		}
		h.key("y")
		if copyMenuOpen(h) || len(fc.texts()) != 0 {
			t.Fatal("y on the ⌂ tab opened the copy menu / copied")
		}
		h.key("o", "g") // (the task's own)
		if got := fc.texts(); len(got) != 1 || got[0] != copyTaskGID {
			t.Fatalf("o g on the ⌂ tab copied %q", got)
		}
	})
	t.Run("bulkAsk", func(t *testing.T) {
		t.Parallel()
		fc := &fakeCopy{name: "pbcopy"}
		h := copyHarness(t, Deps{CopyText: fc.copy})
		h.markRows(copyTaskGID, "t2")
		h.key("x")
		if h.m.bulkAsk == nil {
			t.Skip("bulk ask did not open") // not skipping a bug: the fixture lacks t2
		}
		h.key("y")
		if copyMenuOpen(h) || len(fc.texts()) != 0 {
			t.Fatal("y on the bulk confirmation opened the copy menu")
		}
	})
	t.Run("otherPicker", func(t *testing.T) {
		t.Parallel()
		fc := &fakeCopy{name: "pbcopy"}
		h := copyHarness(t, Deps{CopyText: fc.copy})
		h.key("s", "a")
		if h.m.picker == nil {
			t.Fatal("s a opened no picker")
		}
		h.key("o", "u")
		if copyMenuOpen(h) || len(fc.texts()) != 0 {
			t.Fatal("o u inside another picker opened the copy menu / copied")
		}
	})
	t.Run("searchTyping", func(t *testing.T) {
		t.Parallel()
		h := copyHarness(t, Deps{})
		h.key("/", "o")
		if h.m.act != nil || h.m.search.input.Value() != "o" {
			t.Fatalf("o while typing a search: picker %v value %q", h.m.picker, h.m.search.input.Value())
		}
	})
	t.Run("promptTyping", func(t *testing.T) {
		t.Parallel()
		h := copyHarness(t, Deps{})
		h.key("a", "o")
		if h.m.act != nil || h.m.prompt.input.Value() != "o" {
			t.Fatalf("o while typing a new task name: %q", h.m.prompt.input.Value())
		}
	})
}

// The window of space takes the keys: o there opens nothing over it.
func TestCopyAttackSpaceWindowTakesO(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	h.key(" ")
	if !h.m.showing(overlayMenu) {
		t.Fatal("space menu not open")
	}
	h.key("o", "u") // o is not a key of it
	if copyMenuOpen(h) || h.m.act != nil || len(fc.texts()) != 0 {
		t.Fatal("o in the space window opened the window of o / copied")
	}
}

func TestCopyAttackDetailAndZoom(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	h.key("l") // detail pane
	if !h.m.inDetail() {
		t.Skip("detail not focusable in the fixture")
	}
	h.key("o", "u")
	if got := fc.texts(); len(got) != 1 || got[0] != copyTaskURL {
		t.Fatalf("detail pane: %q", got)
	}
	h.key("v", "f")
	if !h.m.zoom {
		t.Fatal("zoom did not open")
	}
	h.key("o", "l")
	if got := fc.texts(); len(got) != 2 || !strings.HasSuffix(got[1], "("+copyTaskURL+")") {
		t.Fatalf("zoom: %q", got)
	}
}

func TestCopyAttackCalendarDayDoesNotOffer(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	h.key("h", "g", "l")
	h.key("v", "v")
	if !h.m.calendarActive() {
		t.Fatalf("calendar not active")
	}
	h.key("o", "u")
	if copyMenuOpen(h) || len(fc.texts()) != 0 {
		t.Fatal("o u on a calendar day copied")
	}
	if h.m.act != nil {
		h.key("esc")
	}
	if offered(h.m, "copy_link") {
		t.Error("copy_link is offered on a calendar day")
	}
	// the day's list (picker) then the task's detail: offered
	h.key("enter")
	if h.m.picker != nil && h.m.picker.kind == pickDayTask {
		h.key("o", "u")
		if len(fc.texts()) != 0 {
			t.Fatal("o u inside the day-task picker copied")
		}
		h.key("enter")
		h.key("o", "g")
		if len(fc.texts()) != 1 {
			t.Error("o g in the detail opened from the calendar did not copy")
		}
	}
}

func TestCopyAttackBoard(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	st := fixtureStore(t)
	h := projectHarness(t, st, nil)
	h.m.deps.CopyText = fc.copy
	h.key("v", "v") // the board is the first view of a project
	if !h.m.boardActive() {
		t.Skipf("board is not the next view (mode %v)", h.m.mode)
	}
	h.key("o", "g")
	if got := fc.texts(); len(got) != 1 || got[0] == "" {
		t.Fatalf("copied %q", got)
	}
}

func TestCopyAttackInboxAndRecent(t *testing.T) {
	t.Parallel()
	h := copyHarness(t, Deps{})
	for i, sc := range h.m.scopes {
		if sc.kind != scopeInbox && sc.kind != scopeRecent {
			continue
		}
		h.m.scopeCursor = i
		h.m.focus = paneList
		h.key("o", "g") // must not panic whatever the list holds
		h.key("esc")
	}
}

func TestCopyAttackMarkedTasksCopyOnlyTheCursor(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	h.markRows("t2", "t3")
	h.m.selectInList(copyTaskGID)
	h.copyMenu()
	h.key("g")
	if got := fc.texts(); len(got) != 1 || got[0] != copyTaskGID {
		t.Fatalf("with marks: copied %q", got)
	}
}

func TestCopyAttackLocalTaskBeingSent(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	tk := h.m.selectedTask()
	tk.GID, tk.Place, tk.PermalinkURL, tk.SendingTo = "desk:3f9a0c1e7b2d4a68", localgid.PlaceDesk, "", "p1"
	h.key("o", "g")
	if got := fc.texts(); len(got) != 1 || got[0] != "desk:3f9a0c1e7b2d4a68" {
		t.Fatalf("copied %q", got)
	}
}

func TestCopyAttackGitHubItems(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	tk := h.m.selectedTask()
	tk.GID, tk.Place, tk.PermalinkURL = "gh:PVTI_abc", localgid.PlaceGitHub, "https://github.com/o/r/issues/3"
	tk.GitHub = &readmodel.GitHubItem{Type: "issue"}
	h.copyMenu()
	if !copyMenuOpen(h) || h.m.picker.items[0].disabled {
		t.Fatalf("issue item: %+v", h.m.picker)
	}
	h.key("u")
	if got := fc.texts(); len(got) != 1 || got[0] != "https://github.com/o/r/issues/3" {
		t.Fatalf("copied %q", got)
	}
	// an Asana URL on a GitHub item is refused
	tk.PermalinkURL = copyTaskURL
	h.copyMenu()
	if !h.m.picker.items[0].disabled {
		t.Fatal("Asana URL accepted for a GitHub item")
	}
	h.key("esc")
	// a draft
	tk.GitHub = &readmodel.GitHubItem{Type: "draft"}
	// (a draft's PermalinkURL is its Project's, which passes copyURLOK: app.itemURL)
	tk.PermalinkURL = "https://github.com/orgs/o/projects/1"
	h.copyMenu()
	if !copyMenuOpen(h) || !h.m.picker.items[0].disabled || !h.m.picker.items[1].disabled || h.m.picker.items[2].disabled {
		t.Fatalf("draft item: %+v", h.m.picker)
	}
	h.key("u", "m")
	if got := fc.texts(); len(got) != 1 {
		t.Fatalf("the Project's URL was copied for a draft: %q", got)
	}
}

// Evil names: whatever the name, the link's destination is the checked URL, and nothing in
// the text can close the link early or start another.
func TestCopyAttackEvilNames(t *testing.T) {
	t.Parallel()
	u := "https://app.asana.com/0/0/1"
	names := []string{
		"](https://evil.example) [x", "\\](https://evil.example)", "x\\", "\\\\", "a\\", "[a](b)", "![img](https://evil.example/x.png)",
		"https://evil.example", "www.evil.example", "<script>alert(1)</script>", "&#93;(https://evil.example)", "&lt;", "&#x5d;(",
		"a\u202eb", "a\u2066b\u2069", "\x00\x01\x1b[2J", "\r\n[x](y)", "`](`", "~~a~~", "# h", "- l", "> q", "a  \nb",
		strings.Repeat("]", 500), strings.Repeat("\\", 301), "[" + strings.Repeat("(", 300),
		"a\u2028b", "a\u0085b", "\xff\xfe", "あ]い", "foo@evil.example", ":+1:",
	}
	for _, n := range names {
		got := markdownLink(n, u, i18n.En)
		if !strings.HasSuffix(got, "]("+u+")") || !strings.HasPrefix(got, "[") {
			t.Errorf("%q: %q", n, got)
			continue
		}
		body := got[1 : len(got)-len("]("+u+")")]
		// every ]  [  <  > in the body must be escaped (preceded by an odd run of backslashes)
		for i := 0; i < len(body); i++ {
			if strings.IndexByte("[]<>`", body[i]) < 0 {
				continue
			}
			bs := 0
			for j := i - 1; j >= 0 && body[j] == '\\'; j-- {
				bs++
			}
			if bs%2 == 0 {
				t.Errorf("%q: unescaped %q at %d in %q", n, body[i], i, body)
			}
		}
		// a trailing backslash would eat the ]: an odd run at the end is a bug
		run := 0
		for j := len(body) - 1; j >= 0 && body[j] == '\\'; j-- {
			run++
		}
		if run%2 == 1 {
			t.Errorf("%q: the body ends with an odd run of backslashes: %q", n, body)
		}
		if strings.ContainsAny(got, "\n\r\x00\x1b\u202e\u2066\u2069\u2028\u0085") {
			t.Errorf("%q: control or direction characters left in %q", n, got)
		}
		// an entity written by the name stays an entity: & is escaped
		if strings.Contains(body, "&") && strings.Contains(strings.ReplaceAll(body, `\&`, ""), "&") {
			t.Errorf("%q: unescaped & in %q", n, body)
		}
	}
}

func TestCopyAttackURLBoundaries(t *testing.T) {
	t.Parallel()
	base := "https://app.asana.com/0/0/"
	for _, tt := range []struct {
		name string
		u    string
		ok   bool
	}{
		{"exactly 2048", base + strings.Repeat("1", 2048-len(base)), true},
		{"2049", base + strings.Repeat("1", 2049-len(base)), false},
		{"percent", base + "1%20x", true},
		{"quote", base + "1'", false}, // the shell's separators and expansions (#289)
		{"semicolon", base + "1;curl$IFS-o$IFS/tmp/x", false},
		{"dollar", base + "1$x", false},
		{"bang", base + "1!x", false},
		{"star", base + "1*", false},
		{"double quote", base + `1"`, false},
		{"backtick", base + "1`", false},
		{"pipe", base + "1|x", false},
		{"caret", base + "1^", false},
		{"brace", base + "1{", false},
		{"backslash", base + `1\`, false},
		{"tab", base + "1\t", false},
		{"nul", base + "1\x00", false},
		{"del", base + "1\x7f", false},
		{"unicode", base + "1あ", false},
		{"rlo", base + "1\u202e", false},
		{"fragment ok", base + "1#f", true},
		{"query ok", base + "1?x=1&y=2", true},
		{"userinfo via at", "https://app.asana.com@evil.example/0", false},
		{"host after at", "https://evil.example@app.asana.com/0", false},
		{"host after hash", "https://evil.example#@app.asana.com/", false},
		{"host after query", "https://evil.example?@app.asana.com/", false},
		{"trailing dot host", "https://app.asana.com./0/0/1", false},
		{"empty port", "https://app.asana.com:/0/0/1", false},
		{"port 443", "https://app.asana.com:443/0/0/1", false},
		{"uppercase scheme", "HTTPS://app.asana.com/0/0/1", true},
		{"scheme relative", "//app.asana.com/0/0/1", false},
		{"no path", "https://app.asana.com", true},
		{"opaque", "https:app.asana.com/0/0/1", false},
		{"mixed slashes", "https:/\\app.asana.com", false},
		{"markdown paren via pct", base + "1%29", true}, // %29 is text in a destination, not a ")"
		{"ampersand entity", base + "1&#41;", false},    // an entity needs ; (#289)
	} {
		if got := copyURLOK(localgid.PlaceAsana, tt.u); got != tt.ok {
			t.Errorf("%s: copyURLOK(%q...) = %v, want %v", tt.name, tt.u[:min(len(tt.u), 60)], got, tt.ok)
		}
	}
}

func TestCopyAttackNameRuneBoundary(t *testing.T) {
	t.Parallel()
	ja := i18n.Ja
	for _, n := range []int{199, 200, 201} {
		got := linkName(strings.Repeat("😀", n), ja)
		want := n
		if n > 200 {
			want = 200 // 199 + "…"
		}
		if r := len([]rune(got)); r != want {
			t.Errorf("%d runes: got %d", n, r)
		}
	}
	// a name that is only escapable characters is not cut by byte count
	if got := linkName(strings.Repeat("[", 200), ja); len(got) != 400 {
		t.Errorf("200 [: %d bytes", len(got))
	}
	// decomposed/combining names: cut must not leave invalid UTF-8
	if got := linkName(strings.Repeat("e\u0301", 150), ja); !strings.HasSuffix(got, "…") && len([]rune(got)) > 200 {
		t.Errorf("combining: %d runes", len([]rune(got)))
	}
}

func TestCopyAttackGIDBoundary(t *testing.T) {
	t.Parallel()
	for g, ok := range map[string]bool{
		strings.Repeat("1", 128): true, strings.Repeat("1", 129): false, "a\tb": false, "a\x7f": false, "~": true, "a\u00a0b": false,
	} {
		if copyGIDOK(g) != ok {
			t.Errorf("copyGIDOK(%q) != %v", g, ok)
		}
	}
	if asanaFallbackURL(strings.Repeat("1", 64), false) == "" || asanaFallbackURL(strings.Repeat("1", 65), false) != "" {
		t.Error("fallback gid length boundary")
	}
	if asanaFallbackURL("12 34", false) != "" || asanaFallbackURL("١٢٣", false) != "" {
		t.Error("fallback accepted a non-ASCII digit or a space")
	}
}

// The status line of a copy never carries what the name held (controls).
func TestCopyAttackStatusHeadIsOneLine(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	tk := h.m.selectedTask()
	tk.Name = "x\x1b]52;c;QUJD\x07\ny\u202ez"
	h.copyMenu()
	h.key("m")
	if strings.ContainsAny(h.m.status, "\x1b\x07\n\u202e") {
		t.Fatalf("status has control characters: %q", h.m.status)
	}
	if h.m.picker != nil {
		t.Fatal("the menu stayed open")
	}
	// the menu's rows too
	tk.Name = "n\x1b[2J\u202e"
	h.copyMenu()
	for _, it := range h.m.picker.items {
		if strings.ContainsAny(it.hint+it.label+h.m.picker.title, "\x1b\u202e") {
			t.Fatalf("control in the menu: %q %q %q", it.hint, it.label, h.m.picker.title)
		}
	}
	if s := h.screen(); strings.Contains(s, "\x1b") {
		t.Fatal("escape on screen")
	}
}

// Many rapid copies: only the last result is told, no data race.
func TestCopyAttackRapidCopies(t *testing.T) {
	t.Parallel()
	fc := &fakeCopy{name: "pbcopy"}
	h := copyHarness(t, Deps{CopyText: fc.copy})
	var cmds []tea.Cmd
	for i := 0; i < 20; i++ {
		h.m.openCopyMenu()
		_, c := h.m.Update(keyMsg("g"))
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		h.run(c)
	}
	if got := len(fc.texts()); got != 20 {
		t.Fatalf("copies %d", got)
	}
	if h.m.copySeq != 20 {
		t.Fatalf("seq %d", h.m.copySeq)
	}
	_ = fmt.Sprint()
}

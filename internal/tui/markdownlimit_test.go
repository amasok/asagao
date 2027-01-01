package tui

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// inTime fails when what began at start took far longer than it should. Not with -race,
// which takes over ten times as long and says nothing of what a user waits.
func inTime(t *testing.T, what string, start time.Time) {
	t.Helper()
	took := time.Since(start)
	t.Logf("%s: %v", what, took)
	if !raceEnabled && took > 5*time.Second { // (some 0.5 s on a free machine)
		t.Errorf("%s took %v", what, took)
	}
}

// No block of code is given to a lexer, nor to the guess of its language: glamour does both
// only for a style with colors or a theme. It is in one color, apart from the text around it.
func TestMarkdownCodeIsNotLexed(t *testing.T) {
	for _, dark := range []bool{true, false} {
		if cfg := markdownStyle(dark); cfg.CodeBlock.Chroma != nil || cfg.CodeBlock.Theme != "" {
			t.Errorf("dark %v: code is given to a lexer", dark)
		}
		m := &Model{dark: dark}
		code := "func main() { return \"x\" + 12 } // y"
		for _, form := range []string{"```go\n%s\n```", "```\n%s\n```", "    %s"} {
			out := m.markdown("text\n\n"+fmt.Sprintf(form, code)+"\n\ntext", 60)
			lines := strings.Split(out, "\n")
			at := -1
			for i, l := range lines {
				if strings.Contains(l, code) { // (no sequence inside it)
					at = i
				}
			}
			if at < 0 {
				t.Errorf("dark %v: %q is not in one color: %q", dark, form, out)
				continue
			}
			if !strings.HasPrefix(ansi.Strip(lines[at]), "  func") {
				t.Errorf("dark %v: %q is not indented: %q", dark, form, lines[at])
			}
			color := regexp.MustCompile(`\x1b\[([0-9;]+)m(?:func|text)`)
			if c, x := color.FindStringSubmatch(lines[at]), color.FindStringSubmatch(lines[0]); c == nil || x == nil || c[1] == x[1] {
				t.Errorf("dark %v: %q looks as the text does: %q and %q", dark, form, lines[at], lines[0])
			}
		}
	}
}

var (
	restNote = regexp.MustCompile(`… あと (\d+) 行（全部は ?asagao ?x ?show ?1 ?で）`) // (a line may end at a space)
	lineMark = regexp.MustCompile(`n(\d+)n`)
)

// Of a text of very many blocks the start is drawn, in time, and how much is left is said:
// nothing goes missing without a word.
func TestMarkdownVeryLong(t *testing.T) {
	const n = 9000
	for name, form := range map[string]struct{ head, line, foot string }{
		"paragraphs":               {"", "n%dn\n\n", ""},
		"list":                     {"", "- n%dn\n", ""},
		"headings":                 {"", "# n%dn\n", ""},
		"bold":                     {"", "**n%dn**\n\n", ""},
		"quotes":                   {"", "> n%dn\n\n", ""},
		"code":                     {"```go\n", "n%dn\n", "```"},
		"table":                    {"|a|\n|-|\n", "|n%dn|\n", ""},
		"lines of an item":         {"- ", "n%dn\n", ""},
		"lines deep":               {"- - > ", "n%dn\n", ""},
		"bold lines":               {"- **", "n%dn\n", "**"},
		"lines of code in an item": {"- a `", "n%dn\n", "`"},
		"lines of a definition":    {"a\n: ", "n%dn\n", ""},
		"code in a list":           {"- a\n\n  ```\n", "  n%dn\n", "  ```"},
	} {
		var md strings.Builder
		md.WriteString(form.head)
		for i := range n {
			fmt.Fprintf(&md, form.line, i)
		}
		md.WriteString(form.foot)
		for _, width := range []int{40, 200} {
			if raceEnabled && width > 40 { // (only its time differs)
				continue
			}
			m := &Model{}
			start := time.Now()
			out := ansi.Strip(m.markdown(md.String(), width, "asagao x show", "1"))
			inTime(t, fmt.Sprintf("%s at %d", name, width), start)
			shown := lineMark.FindAllStringSubmatch(out, -1)
			for i, s := range shown {
				if s[1] != strconv.Itoa(i) {
					t.Fatalf("%s: %s is drawn in the place of %d", name, s[1], i)
				}
			}
			note := restNote.FindStringSubmatch(strings.ReplaceAll(out, "\n", ""))
			if note == nil {
				t.Fatalf("%s at %d: what is left out is not said: %q", name, width, out[max(0, len(out)-300):])
			}
			if rest, _ := strconv.Atoi(note[1]); len(shown) < 300 || len(shown)+rest != n && (form.foot == "" || len(shown)+rest != n+1) { // (the foot may be a line)
				t.Errorf("%s at %d: %d drawn and %s left of %d", name, width, len(shown), note[1], n)
			}
		}
	}
}

// Blank lines of code, and markers in one another without end on a line, are in time too.
func TestMarkdownHeavyForms(t *testing.T) {
	for name, md := range map[string]string{
		"blank code":     "```\na" + strings.Repeat("\n", 60000) + "b\n```",
		"quote markers":  strings.Repeat("> ", 30000) + "end",
		"mixed markers":  strings.Repeat("> - ", 15000) + "end",
		"numbered lists": strings.Repeat("1. > ", 12000) + "end",
		"HTML":           "<div>\n" + strings.Repeat("a\n", 30000) + "</div>",
	} {
		m := &Model{lang: i18n.En}
		start := time.Now()
		out := ansi.Strip(m.markdown(md, 40))
		inTime(t, name, start)
		if !strings.Contains(out, "end") && !strings.Contains(out, "more line") {
			t.Errorf("%s: what is left out is not said", name)
		}
	}
}

// A text of an ordinary length is drawn whole, as it is without a limit.
func TestMarkdownOrdinaryIsWhole(t *testing.T) {
	var md strings.Builder
	for i := range 100 {
		fmt.Fprintf(&md, "## h%d\n\ntext **%d**\n\n- a\n  - b\n\n> q\n\n```\nx\n\ny\n```\n\n", i, i)
	}
	prose := strings.Repeat("長い文章の一つの段落です。", 5000)
	for _, s := range []string{md.String(), prose} {
		if got, want := (&Model{}).markdown(s, 60), (&Model{}).markdownWhole(s, 60); got != want || strings.Contains(got, "あと") {
			t.Errorf("a text of %d bytes is not drawn whole", len(s))
		}
	}
}

// Only the markers past the limit become text; no character of it goes.
func TestBoundMarkers(t *testing.T) {
	for _, s := range []string{"", "> a\n- b\n", strings.Repeat("> ", maxLineMarkers) + "a", strings.Repeat("a", 9000) + "\n> b"} {
		if got := boundMarkers(s); got != s {
			t.Errorf("%.20q changed", s)
		}
	}
	s := "a\n" + strings.Repeat("> ", maxLineMarkers+5) + "b\nc"
	want := "a\n" + strings.Repeat("> ", maxLineMarkers-1) + ">\u200b" + strings.Repeat(" >", 5) + " b\nc"
	if got := boundMarkers(s); got != want {
		t.Errorf("got %q", got[len(got)-40:])
	}
}

// The TUI starts with a task of such texts in its description and its comments; the newest
// comments are drawn whole first, and drawing them again draws nothing anew. What the editor
// gets is never cut.
func TestLongTextsOfATask(t *testing.T) {
	st := fixtureStore(t)
	ctx := context.Background()
	ref := func(gid, name string) *asana.Ref { return &asana.Ref{GID: gid, Name: name} }
	notes := `<body>はじめ<pre data-language="go">` + strings.Repeat("x\n", 30000) + `</pre></body>`
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "e1", Name: "長い", HTMLNotes: notes, Notes: "x", DueOn: "2026-11-01",
		Assignee: ref("me", "Me"), Memberships: []asana.Membership{{Project: ref("p1", ""), Section: ref("s1", "")}}}}); err != nil {
		t.Fatal(err)
	}
	comments := 400
	if raceEnabled {
		comments = 20
	}
	var ss []asana.Story
	for i := range comments {
		ss = append(ss, asana.Story{GID: fmt.Sprintf("c%03d", i), Type: "comment", CreatedBy: ref("u2", "Partner"),
			HTMLText:  fmt.Sprintf("<body><ul>%s</ul></body>", strings.Repeat(fmt.Sprintf("<li>c%03d</li>", i), 600)),
			CreatedAt: testNow.Add(time.Duration(i-comments) * time.Minute)})
	}
	if err := st.ReplaceStories(ctx, "e1", ss, testNow); err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, m: New(ctx, onStore(st, Deps{Now: func() time.Time { return testNow }}))}
	start := time.Now()
	h.send(tea.WindowSizeMsg{Width: 160, Height: 50})
	h.run(h.m.Init())
	if s := h.screen(); !strings.Contains(s, "はじめ") {
		t.Fatalf("the task is not shown:\n%s", s)
	}
	inTime(t, "the start", start)
	if all := ansi.Strip(h.m.renderDetail(60)); !strings.Contains(all, "asagao task show e1") {
		t.Error("the description does not say that it is cut")
	}

	start = time.Now()
	entries := h.m.talkEntries(60)
	inTime(t, "the comments", start)
	if len(entries) != comments || entries[0].story != 0 {
		t.Fatalf("%d comments, the first is %d", len(entries), entries[0].story)
	}
	for _, i := range []int{0, comments - 1} {
		body := ansi.Strip(strings.Join(entries[i].body, "\n"))
		n, cut := strings.Count(body, fmt.Sprintf("c%03d", i)), strings.Contains(body, "… あと")
		if whole := i > 0; whole && (n != 600 || cut) || !whole && (n < 5 || !cut) {
			t.Errorf("comment %d has %d lines of 600, cut: %v", i, n, cut)
		}
	}
	size := h.m.cache.md.size
	start = time.Now()
	h.m.talkEntries(60)
	inTime(t, "the comments again", start)
	if h.m.cache.md.size != size {
		t.Error("the comments were drawn anew")
	}

	if got := editableBody(notes, "", nil); strings.Count(got, "x\n") != 30000 {
		t.Errorf("the editor gets %d lines", strings.Count(got, "x\n"))
	}
}

// A proposal is looked at whole before it is taken.
func TestProposalIsDrawnWhole(t *testing.T) {
	m := &Model{}
	md := strings.Repeat("- a\n", 2000)
	if got := ansi.Strip(m.markdownWhole(md, 60)); strings.Count(got, "• a") != 2000 {
		t.Errorf("%d of 2000", strings.Count(got, "• a"))
	}
	if got := m.markdown(md, 60); !strings.Contains(got, "あと") { // (not the whole one of the cache)
		t.Error("the limit is not kept after the whole was drawn")
	}
}

// A table whose short rows would be filled up to very many cells is left as text, all of
// it; one whose rows are whole is a table whatever its size.
func TestMarkdownTableCells(t *testing.T) {
	table := func(columns, rows int, row string) string {
		return strings.Repeat("|a", columns) + "|\n" + strings.Repeat("|-", columns) + "|\n" + strings.Repeat(row+"\n", rows)
	}
	for name, c := range map[string]struct {
		md    string
		table bool
	}{
		"filled up":      {table(1000, 5000, "b"), false},
		"many filled up": {strings.Repeat(table(300, 100, "b")+"\n", 20), true}, // (the first ones)
		"ordinary":       {table(8, 1000, strings.Repeat("|b", 8)+"|"), true},
		"long":           {table(1, 15000, "|b|"), true},
	} {
		cells, tables := 0, 0
		_ = ast.Walk(newMarkdown().Parser().Parse(text.NewReader([]byte(c.md))), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if entering && n.Kind() == extast.KindTableCell {
				cells++
			}
			if entering && n.Kind() == extast.KindTable {
				tables++
			}
			return ast.WalkContinue, nil
		})
		if cells > maxCells || (tables > 0) != c.table {
			t.Errorf("%s: %d cells in %d tables", name, cells, tables)
		}
	}
	md := table(1000, 5000, "b")
	if out := (&Model{}).markdown(md, 100); strings.Count(out, "b") != 5000 {
		t.Errorf("%d rows of 5000", strings.Count(out, "b"))
	}
}

// A text whose last block goes over the limit is found in the cache as the others are.
func TestMarkdownAtTheLimitIsCached(t *testing.T) {
	for n := 998; n <= 1000; n++ {
		m, md := &Model{}, strings.Repeat("- a\n", n)+"\nend"
		first := m.markdown(md, 20)
		size := m.cache.md.size
		if m.markdown(md, 20) != first || m.cache.md.size != size {
			t.Errorf("%d items are drawn anew", n)
		}
	}
}

// When the newest comments took all there is, of an older one of a single long line a start
// is drawn, and what is left is said.
func TestBudgetBoundsLongLines(t *testing.T) {
	m, b := &Model{}, &blockBudget{}
	out := ansi.Strip(b.markdown(m, strings.Repeat("あ", 20000)+"\nb\n", 60, ""))
	if n := strings.Count(out, "あ"); n < 1000 || n > 1400 || !strings.Contains(out, "… あと 2 行") {
		t.Errorf("%d characters: %q", n, out[max(0, len(out)-100):])
	}
	if out := ansi.Strip(b.markdown(m, "短い\n\nコメント", 60, "")); !strings.Contains(out, "コメント") || strings.Contains(out, "あと") {
		t.Errorf("an ordinary one is cut: %q", out)
	}
	b = newBlockBudget()
	for range 100 {
		b.markdown(m, strings.Repeat("**a** ", 10000), 60, "")
	}
	if b.left > 0 {
		t.Errorf("long texts take nothing: %d left", b.left)
	}
}

// The status updates of a project share the time of a screen too.
func TestStatusUpdatesShareTheLimit(t *testing.T) {
	h := newHarness(t, 120, 40)
	for i := range 100 {
		h.m.statusView.updates = append(h.m.statusView.updates, readmodel.StatusUpdateView{Title: fmt.Sprint(i), Text: strings.Repeat("- a\n", 3000)})
	}
	start := time.Now()
	h.m.renderStatuses(120, 40)
	inTime(t, "the updates", start)
}

// What is still shown stays in the cache when it turns over.
func TestDrawnCacheTurnsOver(t *testing.T) {
	var c drawnCache
	big := drawnMarkdown{out: strings.Repeat("x", agedKeep/4)}
	shown := mdKey{text: "shown", limit: 5}
	c.put(shown, drawnMarkdown{out: "s", rest: 1})
	for i := range 40 {
		c.put(mdKey{text: fmt.Sprint(i)}, big)
		if d, ok := c.get(shown); !ok || d.out != "s" {
			t.Fatalf("lost after %d", i)
		}
	}
	if len(c.now)+len(c.before) > 15 {
		t.Errorf("%d and %d are kept", len(c.now), len(c.before))
	}
	if _, ok := c.get(mdKey{text: "shown"}); ok {
		t.Error("a text that was cut is taken for a whole one")
	}
}

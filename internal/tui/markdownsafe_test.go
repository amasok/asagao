package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/termsafe"
)

// testSGR matches a style with parameters Markdown is drawn with; testOSC8 a hyperlink.
var (
	testSGR  = regexp.MustCompile("\x1b\\[(?:(?:[0-479]|2[2-479]|3[0-79]|4[0-79]|9[0-7]|10[0-7]|[34]8;5;[0-9]+|[34]8;2;[0-9]+;[0-9]+;[0-9]+)?;?)*m")
	testOSC8 = regexp.MustCompile("\x1b\\]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")
)

// undrawn is what of rendered text out would do more than draw it ("" when nothing would).
func undrawn(out string) string {
	s := testSGR.ReplaceAllString(out, "")
	for _, m := range testOSC8.FindAllStringSubmatch(s, -1) {
		if m[1] != "" && !clickableURI(m[1]) {
			return fmt.Sprintf("a link to %q", m[1])
		}
	}
	for _, r := range testOSC8.ReplaceAllString(s, "") {
		if !termsafe.Safe(string(r)) {
			return fmt.Sprintf("%U", r)
		}
	}
	return ""
}

// controlRefs are sequences written with character references, in every form of them.
var controlRefs = []string{
	"&#27;_Ga=d&#27;\\", "&#27;Pq&#27;\\", "&#27;Xs&#27;\\", "&#27;^p&#27;\\", "&#27;]52;c;eA==&#7;", "&#27;]8;;file:///x&#7;y",
	"&#27;[8mz", "&#27;[2J", "&#x1b;[8mz", "&#X1B;[8mz", "&#0000027;[8mz", "&#x00001b[8mz", "&#27[8mz", "&#033;[8mz",
	"&#4294967323;[8mz", "&#x9b;8mz", "&#x202e;abc", "&#8238;abc", "&#x2028;", "&#127;", "&#xe0041;", "&#0;", "&#13;",
	"&amp;#27;[8mz", "&amp;amp;#27;[8mz", "&#38;#27;[8mz", "&#x26;#27;[8mz", "&#35;27;[8mz", "&&#35;27;[8mz", "&#2&#55;;[8mz",
	"&&#35;50;7;[8mz", "&\\#27;[8mz",
}

// controlPlaces are the places of Markdown with text.
var controlPlaces = []string{
	"%s", "`%s`", "```\n%s\n```", "    %s", "> %s", "- %s", "1. %s", "# %s", "**%s**", "*%s*", "~~%s~~", "[%s](https://a.example/)",
	"[a](https://a.example/%s)", "[a](<%s>)", "[a](https://a.example/ \"%s\")", "![%s](https://a.example/b.png)", "<https://a.example/%s>",
	"|a|b|\n|-|-|\n|%s|`%s`|\n|~~%s~~|[%s](https://a.example/%s \"%s\")|\n|![%s](https://a.example/%s)|**%s**|",
	"~~<https://a.example/%s>~~", "~~https://a.example/%s~~", "~~www.a.example/%s~~", "~~[%s](https://a.example/%s) ![%s](b.png) `%s`~~",
	"<!--\n--> %s", "<script>\n</script> %s", "<pre>\n</pre> %s", "<?a\n?> %s", "<![CDATA[\n]]> %s",
	"<div>%s</div>", "<b title=\"%s\">%s</b>", "a\n: %s", "- [x] %s", "あ%sい", "[a]: https://a.example/%s\n\n[a]",
}

// No text makes a control sequence by being drawn, wherever it is and however the
// references are written.
func TestMarkdownControlReferences(t *testing.T) {
	m := &Model{}
	for _, ref := range controlRefs {
		for _, place := range controlPlaces {
			md := strings.ReplaceAll(place, "%s", ref)
			for _, width := range []int{12, 60} {
				out := m.markdown(md, width)
				if s := undrawn(out); s != "" {
					t.Errorf("%q at %d draws %s: %q", md, width, s, out)
				}
				if strings.Contains(out, "\x1b[8m") {
					t.Errorf("%q hides text: %q", md, out)
				}
			}
		}
	}
	// nor a style, which onlyDrawn would let through
	for _, ref := range []string{"&#27;[35;45mz", "&#x1b;[35;45mz", "&#27[35;45mz", "&amp;#27;[35;45mz", "&&#35;27;[35;45mz"} {
		for _, place := range controlPlaces {
			md := strings.ReplaceAll(place, "%s", ref)
			if out := m.markdown(md, 60); strings.Contains(out, "\x1b[35;45m") {
				t.Errorf("%q styles the text: %q", md, out)
			}
		}
	}
	html := "<body><s><a href=\"https://e.example/&amp;#27;[35;45mX\">https://e.example/&amp;#27;[35;45mX</a></s></body>"
	if out := m.markdown(textMarkdown(html, ""), 60); strings.Contains(out, "\x1b[35;45m") {
		t.Errorf("%q styles the text: %q", html, out)
	}
	// a reference in pieces that are drawn as one
	for _, md := range []string{"~~&*#27;*[31mz~~", "~~&#\n27;[31mz~~", "~~&#**2**7;[31mz~~", "`&#\n27;[31mz`", "&*#27;*[31mz", "<p>&#<!-- -->27;[31mz</p>",
		"|a|\n|-|\n|[&*#27;*[31mz](https://a.example/)|", "&#27;[31mz", "`&#27;[31mz`"} {
		if out := m.markdown(md, 40); strings.Contains(out, "\x1b[31m") || undrawn(out) != "" {
			t.Errorf("%q styles the text: %q", md, out)
		}
	}
}

// What is no control character is drawn as before.
func TestMarkdownReferencesDrawn(t *testing.T) {
	m := &Model{}
	for md, want := range map[string]string{
		"a &lt;b&gt; &amp; c":        "a <b> & c",
		"`a &amp; &lt;b&gt;`":        "a & <b>",
		"&#12354;&#x3044; &#x1f600;": "あい 😀",
		"R&D & AT&T &copy; &nosuch;": "R&D & AT&T © &nosuch;",
		"~~a &amp; b~~":              "a & b",
		"<div>a &amp; b</div>":       "a & b",
		"あ&#27;い":                    "あ\ufffdい",
		"&amp;#27; と &amp;lt;":       "&#27; と &lt;",
		"```\n&#27;[31m &lt;\n```":   "&#27;[31m &lt;", // (code is drawn as it is)
		"    &#x202e;":               "&#x202e;",
		"<div>a&#27;b</div>":         "a\ufffdb",
		"x <b>a&#27;b</b>":           "a\ufffdb",
	} {
		if got := ansi.Strip(m.markdown(md, 60)); !strings.Contains(got, want) {
			t.Errorf("%q is drawn as %q, want %q", md, got, want)
		}
	}
	out := ansi.Strip(m.markdown("| a | b |\n|-|-|\n| x &amp; y | &lt;z&gt; |", 60))
	if !strings.Contains(out, "x & y") || !strings.Contains(out, "<z>") {
		t.Errorf("a table: %q", out)
	}
	for _, md := range []string{"~~see https://a.example/?b=1&c=2 now~~", "|a|\n|-|\n|~~https://a.example/?b=1&c=2~~|"} {
		if out := ansi.Strip(m.markdown(md, 80)); !strings.Contains(out, "https://a.example/?b=1&c=2") {
			t.Errorf("%q is drawn as %q", md, out)
		}
	}
}

// The same with texts at random.
func TestMarkdownControlReferencesRandom(t *testing.T) {
	m := &Model{}
	toks := append([]string{"あ", "、", "a", " ", "\n", "\n\n", "> ", "- ", "1. ", "**", "*", "_", "`", "```\n", "[", "](https://e.example/a)", "](file:///x)",
		"<https://b.example>", "\\", "&", "&#", "#", "2", "7", "27", ";", "x1b", "amp;", "&amp;", "&#38;", "&#35;", "[8m", "[2J", "]0;", "_G", "P", "|", "|-|-|\n", "~~", "# ",
		"![", "<b>", "</b>", "<div>", "<!--", "-->", "&lt;", "\uf8fa", "\uf8f9", "\uf8f8", "\uf8f7", "\uf8fe", "https://c.example/あ;b", ": ",
		"&#27;[35;45m", "[35;45m", "<!--\n", "</pre>", "<pre>\n", "www.d.example/"}, controlRefs...)
	r := rand.New(rand.NewSource(1))
	for range 6000 {
		var b strings.Builder
		for range 1 + r.Intn(20) {
			b.WriteString(toks[r.Intn(len(toks))])
		}
		out := m.markdown(b.String(), 5+r.Intn(50))
		if s := undrawn(out); s != "" {
			t.Fatalf("%q draws %s: %q", b.String(), s, out)
		}
		if strings.Contains(out, "\x1b[35;45m") {
			t.Fatalf("%q styles the text: %q", b.String(), out)
		}
	}
}

// onlyDrawn is the last guard: whatever glamour would let through goes, and how it draws
// stays to the letter.
func TestOnlyDrawn(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[38;5;203;48;5;236m`a`\x1b[m":                   "\x1b[38;5;203;48;5;236m`a`\x1b[m",
		"\x1b[1;38;2;1;2;3mb\x1b[0m\n c":                     "\x1b[1;38;2;1;2;3mb\x1b[0m\n c",
		"\x1b[8mhid\x1b[28m":                                 "hid",
		"\x1b[38;5;8;8mhid\x1b[5mb":                          "hidb",
		"\x1b[38;5mx\x1b[38;5;mx\x1b[99999999999999999999mx": "xxx",
		"\x1b_Ga=d\x1b\\":                                    "_Ga=d\\",
		"\x1bPq\x1b\\\x1bXs\x1b\\\x1b^p\x1b\\":               "Pq\\Xs\\^p\\",
		"\x1b]52;c;eA==\x07\x1b[2J\x1b[?1049h":               "]52;c;eA==[2J[?1049h",
		"\x1b\x1b[1m_G":                                      "\x1b[1m_G",
		"a\u202eb\u009b8mc\x7f\r\x08":                        "ab8mc",
		"\x1b]8;;https://a.example/\u202ex\x07y":             "y",
		"\x1b":                                               "",
	} {
		if got := onlyDrawn(in); got != want {
			t.Errorf("onlyDrawn(%q) = %q, want %q", in, got, want)
		}
	}
}

// drawOnce is a program that draws s and ends.
type drawOnce struct{ s string }

func (d drawOnce) Init() tea.Cmd                       { return tea.Quit }
func (d drawOnce) Update(tea.Msg) (tea.Model, tea.Cmd) { return d, nil }
func (d drawOnce) View() tea.View                      { return tea.NewView(d.s) }

// Nothing of what a description and a comment write reaches the terminal as a sequence:
// from the store, through the screen, as Bubble Tea writes it.
func TestDescriptionControlReferencesToTerminal(t *testing.T) {
	var notes strings.Builder
	for _, ref := range controlRefs {
		if strings.Contains(ref, "\\#") { // (Markdown's, not HTML's)
			continue
		}
		notes.WriteString("p" + ref + " <code>c" + ref + "</code> <s>s" + ref + "</s>\n") // as HTML
		twice := strings.ReplaceAll(ref, "&", "&amp;")
		notes.WriteString("p" + twice + " <code>c" + twice + "</code> <s>s" + twice + "</s>\n") // as text
	}
	st := fixtureStore(t)
	if err := st.UpsertTasks(context.Background(), []asana.Task{{GID: "t1", Name: "ソファを買う", Notes: "plain", DueOn: "2026-11-20",
		HTMLNotes: "<body>" + notes.String() + "</body>", Assignee: &asana.Ref{GID: "me"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	h := projectHarness(t, st, nil)
	h.send(tea.WindowSizeMsg{Width: 140, Height: 400})
	view := h.m.View().Content
	if !strings.Contains(ansi.Strip(view), "Ga=d") {
		t.Fatalf("the description is not on the screen:\n%q", view)
	}
	var out bytes.Buffer
	in, w := io.Pipe()
	defer w.Close()
	if _, err := tea.NewProgram(drawOnce{view}, tea.WithContext(context.Background()), tea.WithInput(in), tea.WithOutput(&out),
		tea.WithWindowSize(140, 400), tea.WithoutSignals()).Run(); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"the view": view, "the terminal": out.String()} {
		for _, bad := range []string{"\x1b_", "\x1bP", "\x1bX", "\x1b^", "\x1b]52", "\x1b[8m", "file:///x\x07", "\u202e", "\u2028", "\u009b", "\U000e0041", "\x7f"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s gets %q", name, bad)
			}
		}
	}
	if !strings.Contains(out.String(), "Ga=d") {
		t.Errorf("the program drew nothing of it: %q", out.String())
	}
}

// The editors' files have no control characters a rich text writes as references.
func TestEditableBodyControlReferences(t *testing.T) {
	got := editableBody("<body>a&#27;[8mb&#x202e;c&#13;\nd &lt;e&gt; &amp;#27;</body>", "", nil)
	if !termsafe.Safe(got) || !strings.Contains(got, "a\ufffd\\[8mb\ufffdc") || !strings.Contains(got, "&#27;") {
		t.Errorf("the editor gets %q", got)
	}
}

// A text in very many quotes or lists is drawn in time, all of it.
func TestMarkdownDeepNesting(t *testing.T) {
	m := &Model{}
	long, lines := strings.Repeat("あ", 5000), strings.Repeat("あ\n", 5000)
	in := func(open, end string, n int, s string) string {
		return richtext.ToMarkdown("<body>" + strings.Repeat(open, n) + s + strings.Repeat(end, n) + "</body>")
	}
	for name, md := range map[string]string{
		"quotes":           in("<blockquote>", "</blockquote>", 60, long),
		"lines in quotes":  in("<blockquote>", "</blockquote>", 60, lines),
		"more quotes":      strings.Repeat("> ", 1500) + long,
		"lists":            in("<ul><li>", "</li></ul>", 60, long),
		"lines in lists":   in("<ul><li>", "</li></ul>", 60, lines),
		"quotes and lists": strings.Repeat("> - ", 60) + long,
		"lists on a line":  strings.Repeat(strings.Repeat("- ", 20)+strings.Repeat("あ", 20)+"\n", 250),
	} {
		for _, width := range []int{20, 60} {
			// (drawn in 0.1 to 0.5 s; seconds before. With -race it takes over ten times as
			// long, which says nothing of what a user waits: only the text is looked at)
			start := time.Now()
			out := m.markdownWhole(md, width) // (longer ones than are drawn whole)
			took := time.Since(start)
			t.Logf("%s at %d: %v", name, width, took)
			if !raceEnabled && took > 5*time.Second {
				t.Errorf("%s at %d took %v", name, width, took)
			}
			if n := strings.Count(out, "あ"); n != 5000 {
				t.Errorf("%s at %d: %d characters of 5000", name, width, n)
			}
			if len(out) > 6<<20 {
				t.Errorf("%s at %d is %d KB", name, width, len(out)>>10)
			}
		}
	}
}

// What is nested too deeply keeps its lines, its order and its markers.
func TestMarkdownDeepNestingKeepsItems(t *testing.T) {
	m := &Model{}
	var md strings.Builder
	for i := range 16 {
		fmt.Fprintf(&md, "%s- item%d\n", strings.Repeat("  ", i), i)
	}
	pad := strings.Repeat("  ", 16)
	md.WriteString(pad + "1. one\n" + pad + "2. two\n\n" + pad + "- [x] done\n" + pad + "- [ ] open\n" + pad + "  > quoted\n- last\n")
	var got []string
	for l := range strings.SplitSeq(ansi.Strip(m.markdown(md.String(), 60)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			got = append(got, l)
		}
	}
	var want []string
	for i := range 16 {
		want = append(want, fmt.Sprintf("• item%d", i))
	}
	want = append(want, "1. one", "2. two", "[✓] done", "[ ] open", "quoted", "• last")
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("drawn as\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if limit := maxNesting("", ast.NewDocument(), 60); limit != 12 {
		t.Errorf("maxNesting = %d", limit)
	}
	items := ast.NewDocument() // (many on few lines are as many lines)
	for range 5000 {
		items.AppendChild(items, ast.NewListItem(0))
	}
	if limit := maxNesting("", items, 60); limit != 2 {
		t.Errorf("maxNesting of 5000 items = %d", limit)
	}
}
